package ir

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// callResultProgram returns x + f(x)'s first result, and the call's other
// two results: f returns (uint64, float32, int8).
func callResultProgram() *Program {
	sig := &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordSigned, Bits: 8}}}
	return &Program{Instructions: []Instruction{
		{Op: OpParam},
		{Op: OpConst, Imm: 0x1000},
		{Op: OpCallGo, Args: []int{1, 0}, Signature: sig},
		{Op: OpCallResult, A: 2, Imm: 1, Bits: 32},
		{Op: OpCallResult, A: 2, Imm: 2, Bits: 8},
		{Op: OpAdd, A: 2, B: 0},
	}, Result: 5, ResultParts: []int{5, 3, 4}}
}

func TestCallResultValidation(t *testing.T) {
	if err := callResultProgram().Validate(); err != nil {
		t.Fatal(err)
	}
	if got := entrySignature(callResultProgram()).Results; len(got) != 3 || got[1] != (abi.Word{Bits: 32}) || got[2] != (abi.Word{Bits: 8}) {
		t.Fatalf("derived results %+v", got)
	}
	for name, mutate := range map[string]func(p *Program){
		"missing projection": func(p *Program) { p.Instructions[4] = Instruction{Op: OpConst, Bits: 8} },
		"projection order": func(p *Program) {
			p.Instructions[3].Imm, p.Instructions[4].Imm = 2, 1
			p.Instructions[3].Bits, p.Instructions[4].Bits = 8, 32
		},
		"projection width":   func(p *Program) { p.Instructions[3].Bits = 64 },
		"projection call":    func(p *Program) { p.Instructions[3].A = 1 },
		"index zero":         func(p *Program) { p.Instructions[3].Imm = 0 },
		"index past results": func(p *Program) { p.Instructions[4].Imm = 3; p.Instructions[4].A = 1 },
		"projection of a call of one result": func(p *Program) {
			p.Instructions[2].Signature = &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}}}
		},
		"projection of a call without a Signature": func(p *Program) { p.Instructions[2].Signature = nil },
		"C call of three results":                  func(p *Program) { p.Instructions[2].Op = OpCallC },
		"projection after another instruction": func(p *Program) {
			p.Instructions[3], p.Instructions[5] = Instruction{Op: OpConst, Bits: 32}, p.Instructions[3]
		},
		"result count":    func(p *Program) { p.Signature.Results = []abi.Word{{Bits: 64}, {Bits: 32}} },
		"result width":    func(p *Program) { p.Signature.Results = []abi.Word{{Bits: 64}, {Bits: 32}, {Bits: 16}} },
		"33 result parts": func(p *Program) { p.ResultParts = make([]int, 33); p.ResultParts[0] = 5 },
		"parts not Result": func(p *Program) {
			p.ResultParts = []int{3, 5, 4}
		},
	} {
		p := callResultProgram()
		mutate(p)
		if err := p.Validate(); !errors.Is(err, ErrInvalidProgram) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A C call's 128-bit result is two 64-bit WordUnsigned words.
	pair := &Program{Instructions: []Instruction{
		{Op: OpParam},
		{Op: OpCallC, Args: []int{0, 0}, Signature: &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Bits: 64}}}},
		{Op: OpCallResult, A: 1, Imm: 1},
	}, Result: 1, ResultParts: []int{1, 2}}
	if err := pair.Validate(); err != nil {
		t.Fatal(err)
	}
	pair.Instructions[1].Signature.Results[1].Kind = abi.WordSigned
	if err := pair.Validate(); !errors.Is(err, ErrInvalidProgram) {
		t.Fatalf("C call of two signed words: %v", err)
	}
	// A projection belongs to its call's block.
	pb := NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	call := pb.Append(entry, Instruction{Op: OpCallGo, Args: []int{x, x}, Signature: &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Bits: 64}}}})
	next := pb.NewBlock()
	pb.Jump(entry, next)
	r := pb.Append(next, Instruction{Op: OpCallResult, A: call, Imm: 1})
	pb.Return(next, call, r)
	if _, err := pb.Seal(); !errors.Is(err, ErrInvalidProgram) {
		t.Fatalf("projection in another block: %v", err)
	}
	// Every return returns as many values.
	pb = NewProgramBuilder()
	entry = pb.Entry()
	x = pb.Param(entry, abi.Word{Bits: 64})
	other := pb.NewBlock()
	pb.Branch(entry, &PredicateExpr{Kind: PredicateCompare, Value: x, Condition: BranchEqual}, other, nil, other, nil)
	pb.Return(other, x, x, x)
	sealed, err := pb.Seal()
	if err != nil || len(sealed.Signature().Results) != 3 {
		t.Fatalf("three results: %v", err)
	}
}
