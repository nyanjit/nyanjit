package ir_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// entryProgram is f(a uint64, b uint32) returning a value of bits.
func entryProgram(bits uint8) *ir.Program {
	return &ir.Program{Result: 2, Instructions: []ir.Instruction{
		{Op: ir.OpParam}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpCastUnsigned, A: 1, Bits: bits},
	}}
}

// TestEntrySignatureDerivation checks the nil lists a SealedProgram derives:
// WordUnsigned words of the IR widths, a WordPointer for a parameter with
// a ParameterTypes entry, and a 128-bit result's two halves.
func TestEntrySignatureDerivation(t *testing.T) {
	sealed, err := ir.Seal(entryProgram(16))
	if err != nil {
		t.Fatal(err)
	}
	want := abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 32}}, Results: []abi.Word{{Bits: 16}}}
	if got := sealed.Signature(); !got.Equal(want) || sealed.Arity() != 2 {
		t.Fatalf("derived %+v arity %d, want %+v", got, sealed.Arity(), want)
	}
	got := sealed.Signature()
	got.Params[0].Bits = 8
	if sealed.Signature().Params[0].Bits != 64 {
		t.Fatal("Signature shares storage with the program")
	}
	p := entryProgram(64)
	p.ParameterTypes = []reflect.Type{reflect.TypeFor[*[4]byte](), nil}
	p.HostPointerBits = 64
	p.Signature.Results = []abi.Word{{Kind: abi.WordSigned, Bits: 64}}
	if sealed, err = ir.Seal(p); err != nil {
		t.Fatal(err)
	}
	want = abi.Signature{Params: []abi.Word{{Kind: abi.WordPointer, Bits: 64}, {Bits: 32}}, Results: []abi.Word{{Kind: abi.WordSigned, Bits: 64}}}
	if got := sealed.Signature(); !got.Equal(want) {
		t.Fatalf("derived parameters %+v, want %+v", got, want)
	}
	pair := &ir.Program{Result: 1, ResultParts: []int{1, 2}, Instructions: []ir.Instruction{
		{Op: ir.OpParam}, {Op: ir.OpConst, Imm: 1}, {Op: ir.OpConst, Imm: 2},
	}}
	if sealed, err = ir.Seal(pair); err != nil {
		t.Fatal(err)
	}
	want = abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Bits: 64}}}
	if got := sealed.Signature(); !got.Equal(want) {
		t.Fatalf("derived pair %+v, want %+v", got, want)
	}
}

// TestEntrySignatureValidation checks listed words against the IR widths.
func TestEntrySignatureValidation(t *testing.T) {
	float := func(bits uint8) abi.Word { return abi.Word{Kind: abi.WordFloat, Bits: bits} }
	for name, sig := range map[string]abi.Signature{
		"listed":         {Params: []abi.Word{float(64), float(32)}, Results: []abi.Word{float(32)}},
		"signed":         {Params: []abi.Word{{Kind: abi.WordSigned, Bits: 64}, {Kind: abi.WordSigned, Bits: 32}}},
		"results only":   {Results: []abi.Word{{Kind: abi.WordSigned, Bits: 32}}},
		"pointer":        {Params: []abi.Word{{Kind: abi.WordPointer, Bits: 64}, {Bits: 32}}},
		"32-bit pointer": {Params: []abi.Word{{Bits: 64}, {Kind: abi.WordPointer, Bits: 32}}},
	} {
		p := entryProgram(32)
		p.Signature = sig
		if err := p.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, sig := range map[string]abi.Signature{
		"too few params":   {Params: []abi.Word{{Bits: 64}}},
		"too many params":  {Params: []abi.Word{{Bits: 64}, {Bits: 32}, {Bits: 8}}},
		"param width":      {Params: []abi.Word{{Bits: 64}, {Bits: 64}}},
		"narrow float":     {Params: []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 16}}},
		"narrow pointer":   {Params: []abi.Word{{Bits: 64}, {Kind: abi.WordPointer, Bits: 16}}},
		"unknown kind":     {Params: []abi.Word{{Kind: 4, Bits: 64}, {Bits: 32}}},
		"result width":     {Results: []abi.Word{{Bits: 64}}},
		"float width":      {Results: []abi.Word{float(64)}},
		"no result":        {Results: []abi.Word{}},
		"two results":      {Results: []abi.Word{{Bits: 32}, {Bits: 32}}},
		"pair for scalar":  {Results: []abi.Word{{Bits: 64}, {Bits: 64}}},
		"zero-width param": {Params: []abi.Word{{}, {Bits: 32}}},
	} {
		p := entryProgram(32)
		p.Signature = sig
		if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: Validate = %v, want ErrInvalidProgram", name, err)
		}
	}
	// A parameter with a ParameterTypes entry is a WordPointer.
	p := entryProgram(32)
	p.ParameterTypes = []reflect.Type{reflect.TypeFor[*[4]byte](), nil}
	p.HostPointerBits = 64
	p.Signature.Params = []abi.Word{{Bits: 64}, {Bits: 32}}
	if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("integer word for a ParameterTypes entry: %v", err)
	}
	// Every return of a control program matches the listed results.
	pb := ir.NewProgramBuilder()
	x := pb.Param(pb.Entry(), abi.Word{Kind: abi.WordFloat, Bits: 64})
	pb.Results(abi.Word{Kind: abi.WordFloat, Bits: 64})
	other := pb.NewBlock()
	narrow := pb.Append(other, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: 32})
	pb.Branch(pb.Entry(), &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x, Immediate: 0}, other, nil, other, nil)
	pb.Return(other, narrow)
	if _, err := pb.Seal(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("a 32-bit return of a 64-bit float result: %v", err)
	}
}

// TestCallSignatureValidation checks OpCallC and OpCallGo Signatures
// against the arguments and the call's width, and the use of a call whose
// Signature lists no result.
func TestCallSignatureValidation(t *testing.T) {
	call := func(op ir.Opcode, bits uint8, sig *abi.Signature) *ir.Program {
		return &ir.Program{Result: 3, Instructions: []ir.Instruction{
			{Op: ir.OpParam}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpConst, Imm: 0x1000},
			{Op: op, Bits: bits, Args: []int{2, 0, 1}, Signature: sig},
		}}
	}
	words := func(results ...abi.Word) *abi.Signature {
		return &abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordSigned, Bits: 32}}, Results: results}
	}
	for name, p := range map[string]*ir.Program{
		"nil":          call(ir.OpCallC, 0, nil),
		"float":        call(ir.OpCallC, 32, words(abi.Word{Kind: abi.WordFloat, Bits: 32})),
		"narrow":       call(ir.OpCallGo, 8, words(abi.Word{Kind: abi.WordSigned, Bits: 8})),
		"Go pointer":   call(ir.OpCallGo, 0, words(abi.Word{Kind: abi.WordPointer, Bits: 64})),
		"unused value": {Result: 0, Instructions: call(ir.OpCallC, 0, words()).Instructions},
	} {
		if err := p.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, p := range map[string]*ir.Program{
		"count":         call(ir.OpCallC, 0, &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}}}),
		"argument":      call(ir.OpCallC, 0, &abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 64}}, Results: []abi.Word{{Bits: 64}}}),
		"result width":  call(ir.OpCallC, 32, words(abi.Word{Bits: 64})),
		"two results":   call(ir.OpCallC, 0, words(abi.Word{Bits: 64}, abi.Word{Bits: 64})),
		"C pointer":     call(ir.OpCallC, 0, words(abi.Word{Kind: abi.WordPointer, Bits: 64})),
		"used no value": call(ir.OpCallC, 0, words()),
		"syscall":       {Result: 3, Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam}, {Op: ir.OpConst, Imm: 1}, {Op: ir.OpSyscall, Args: []int{2, 0}, Signature: words()}}},
		"immediate":     {Result: 3, Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpConst, Imm: 1}, {Op: ir.OpCallC, Imm: 2, Args: []int{2, 0, 1}}}},
	} {
		if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: Validate = %v, want ErrInvalidProgram", name, err)
		}
	}
	// An effect lists the call's Signature, or none for an integer call.
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "amd64", Signature: *words(abi.Word{Bits: 64})})
	if err != nil {
		t.Fatal(err)
	}
	p := call(ir.OpCallC, 0, words(abi.Word{Bits: 64}))
	p.Instructions[3].Effect = &effect
	if err := p.Validate(); err != nil {
		t.Errorf("matching effect: %v", err)
	}
	unlisted := effect.Clone()
	unlisted.Signature = abi.Signature{}
	p.Instructions[3].Effect = &unlisted
	if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("effect without the float call's Signature: %v", err)
	}
	p = call(ir.OpCallC, 0, nil)
	p.Instructions[3].Effect = &effect
	if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("float effect on an integer call: %v", err)
	}
}
