package ir

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// faultProgram is f(address, x): x+x, then a guarded Load64 of address
// (TermAccess); the continuation returns the load plus x+x, the handler the
// fault address plus x+x. edit adjusts it before validation.
func faultProgram(edit func(p *Program)) *Program {
	p := &Program{Instructions: []Instruction{
		{Op: OpParam, Bits: NativeWidth}, {Op: OpParam, Bits: 64},
		{Op: OpAdd, A: 1, B: 1, Bits: 64},
		{Op: OpLoad64, A: 0, Bits: 64},
		{Op: OpAdd, A: 3, B: 2, Bits: 64},
		{Op: OpFaultAddress, Bits: NativeWidth},
		{Op: OpCastUnsigned, A: 5, Bits: 64},
		{Op: OpAdd, A: 6, B: 2, Bits: 64},
	}, Control: &Control{
		Labels: []bool{true, true, true}, LabelScopes: []int{0, 0, 0}, Params: []int{0, 0, 0}, ParamBits: [][]uint8{nil, nil, nil},
		Steps: []ControlStep{
			{IsLabel: true, Label: 0},
			{Term: TermAccess, Start: 0, End: 4, Arity: 2, To: 1, Other: 2, Result: -1},
			{IsLabel: true, Label: 1},
			{Term: TermReturn, Start: 4, End: 5, Result: 4, To: -1, Other: -1},
			{IsLabel: true, Label: 2},
			{Term: TermReturn, Start: 5, End: 8, Result: 7, To: -1, Other: -1},
		},
	}}
	if edit != nil {
		edit(p)
	}
	return p
}

func TestFaultAccessValidation(t *testing.T) {
	if err := faultProgram(nil).Validate(); err != nil {
		t.Fatalf("valid program: %v", err)
	}
	// Every plain access may end the segment.
	for _, o := range []Opcode{OpLoad8, OpLoad16, OpLoad32, OpLoad64} {
		p := faultProgram(func(p *Program) {
			p.Instructions[3] = Instruction{Op: o, A: 0, Bits: 64}
			if o == OpLoad16 || o == OpLoad32 {
				p.Instructions[3].Bits = uint8(map[Opcode]int{OpLoad16: 16, OpLoad32: 32}[o])
				p.Instructions[4] = Instruction{Op: OpCastUnsigned, A: 3, Bits: 64}
				p.Control.Steps[3].Result = 4
			}
			if o == OpLoad8 {
				p.Instructions[3].Bits = 8
				p.Instructions[4] = Instruction{Op: OpCastUnsigned, A: 3, Bits: 64}
			}
		})
		if err := p.Validate(); err != nil {
			t.Errorf("%v: %v", o, err)
		}
	}
	store := faultProgram(func(p *Program) {
		p.Instructions[3] = Instruction{Op: OpStore64, A: 0, B: 2}
		p.Instructions[4] = Instruction{Op: OpAdd, A: 2, B: 2, Bits: 64}
	})
	if err := store.Validate(); err != nil {
		t.Errorf("store: %v", err)
	}
	for _, o := range []Opcode{OpAtomicLoad, OpAtomicStore, OpAtomicAdd, OpAtomicAnd, OpAtomicOr, OpAtomicXor, OpAtomicSwap, OpAtomicCompareSwap} {
		atomic := faultProgram(func(p *Program) {
			p.Instructions[3] = Instruction{Op: o, A: 0, Bits: 64}
			switch o {
			case OpAtomicLoad:
			case OpAtomicCompareSwap:
				p.Instructions[3].B, p.Instructions[3].C = 2, 2
			default:
				p.Instructions[3].B = 2
			}
			if o == OpAtomicStore {
				p.Instructions[4] = Instruction{Op: OpAdd, A: 2, B: 2, Bits: 64}
			}
		})
		if err := atomic.Validate(); err != nil {
			t.Errorf("%v: %v", o, err)
		}
	}
	for name, c := range map[string]struct {
		edit func(p *Program)
		rule string
	}{
		"no access": {func(p *Program) {
			p.Instructions[3] = Instruction{Op: OpAdd, A: 1, B: 2, Bits: 64}
		}, "must end with a load, store or atomic operation"},
		"pointer store": {func(p *Program) {
			p.Instructions[1].Bits = 64
			p.Instructions[3] = Instruction{Op: OpStorePointer, A: 0, B: 1}
			p.Instructions[4] = Instruction{Op: OpAdd, A: 2, B: 2, Bits: 64}
		}, "must end with a load, store or atomic operation"},
		"fence": {func(p *Program) {
			p.Instructions[3] = Instruction{Op: OpFence}
			p.Instructions[4] = Instruction{Op: OpAdd, A: 2, B: 2, Bits: 64}
		}, "must end with a load, store or atomic operation"},
		"value on the fault edge": {func(p *Program) {
			p.Control.Steps[1].OtherArgs = []int{3}
			p.Control.Params[2], p.Control.ParamBits[2] = 1, []uint8{64}
		}, "not defined on its fault edge"},
		"value in the handler": {func(p *Program) {
			p.Instructions[7].B = 3
		}, "an access's value"},
		"same edges": {func(p *Program) {
			p.Control.Steps[1].Other = 1
		}, "no other incoming edge"},
		"continuation entered twice": {func(p *Program) {
			// The handler jumps to the continuation.
			p.Control.Steps[5] = ControlStep{Term: TermJump, Start: 5, End: 8, To: 1, Other: -1, Result: -1}
		}, "no other incoming edge"},
		"predicate": {func(p *Program) {
			p.Control.Steps[1].Predicate = &PredicateExpr{Kind: PredicateCompare, Value: 2, Condition: BranchEqual}
			p.Control.Steps[1].Values = []int{2}
		}, "predicate or Result on an access step"},
		"result": {func(p *Program) {
			p.Control.Steps[1].Result = 2
		}, "predicate or Result on an access step"},
		"fault address not first": {func(p *Program) {
			p.Instructions[5], p.Instructions[6] = Instruction{Op: OpAdd, A: 2, B: 2, Bits: 64}, Instruction{Op: OpFaultAddress, Bits: NativeWidth}
			p.Instructions[7] = Instruction{Op: OpCastUnsigned, A: 6, Bits: 64}
		}, "first instruction"},
		"fault address after a jump": {func(p *Program) {
			p.Control.Steps[1].To, p.Control.Steps[1].Other = 2, 1
		}, "OpFaultAddress"},
		"fault address width": {func(p *Program) {
			p.Instructions[5].Bits = 16
		}, "pointer width"},
	} {
		err := faultProgram(c.edit).Validate()
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: got %v, want %q", name, err, c.rule)
		}
	}
	straight := &Program{Instructions: []Instruction{{Op: OpFaultAddress, Bits: 64}}, Result: 0}
	if err := straight.Validate(); err == nil || !strings.Contains(err.Error(), "OpFaultAddress") {
		t.Errorf("OpFaultAddress without control: %v", err)
	}
}

// TestFaultAccessUseAfter checks the value rule across blocks: the access's
// value is usable where the continuation dominates, not where only the
// access's block does.
func TestFaultAccessUseAfter(t *testing.T) {
	pb := NewProgramBuilder()
	entry := pb.Entry()
	address := pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: NativeWidth})
	x := pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: 64})
	next, handler, join := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	v := pb.Append(entry, Instruction{Op: OpLoad64, A: address, Bits: 64})
	pb.Access(entry, next, nil, handler, nil)
	pb.Jump(next, join)
	pb.Jump(handler, join)
	pb.Return(join, pb.Append(join, Instruction{Op: OpAdd, A: v, B: x, Bits: 64}))
	if _, err := pb.Seal(); err == nil || !strings.Contains(err.Error(), "access's value") {
		t.Errorf("use after the join: %v", err)
	}
	pb = NewProgramBuilder()
	entry = pb.Entry()
	address = pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: NativeWidth})
	x = pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: 64})
	next, handler = pb.NewBlock(), pb.NewBlock()
	later := pb.NewBlock()
	v = pb.Append(entry, Instruction{Op: OpLoad64, A: address, Bits: 64})
	pb.Access(entry, next, nil, handler, nil)
	pb.Jump(next, later)
	pb.Return(later, pb.Append(later, Instruction{Op: OpAdd, A: v, B: x, Bits: 64}))
	fault := pb.Append(handler, Instruction{Op: OpFaultAddress, Bits: NativeWidth})
	pb.Return(handler, pb.Append(handler, Instruction{Op: OpCastUnsigned, A: fault, Bits: 64}))
	if _, err := pb.Seal(); err != nil {
		t.Errorf("use in a block the continuation dominates: %v", err)
	}
}
