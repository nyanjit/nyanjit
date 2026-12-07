package ir_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// oneWordSignature is one 64-bit argument and result word.
var oneWordSignature = abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}}}

// A custom call effect must describe a function call that some target could
// accept. Lowering matches the remaining fields against the chosen target.
func TestValidateCallEffect(t *testing.T) {
	valid, err := abi.PreflightCall(abi.CallSpec{Architecture: "amd64", Kind: abi.FunctionCall, ABI: abi.C, Signature: oneWordSignature})
	if err != nil {
		t.Fatal(err)
	}
	program := func(op ir.Opcode, effect *abi.CallEffect) *ir.Program {
		return &ir.Program{Result: 2, Instructions: []ir.Instruction{
			{Op: ir.OpParam}, {Op: ir.OpParam}, {Op: op, Args: []int{0, 1}, Effect: effect},
		}}
	}
	if err := program(ir.OpCallC, &valid).Validate(); err != nil {
		t.Fatalf("preflight effect rejected: %v", err)
	}
	for _, callABI := range []abi.Flavor{abi.C, abi.Go} {
		// 386 results live in ResultLocations, not a single result register.
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", Kind: abi.FunctionCall, ABI: callABI, Signature: oneWordSignature})
		if err != nil {
			t.Fatal(err)
		}
		op := ir.OpCallC
		if callABI == abi.Go {
			op = ir.OpCallGo
		}
		if err := program(op, &effect).Validate(); err != nil {
			t.Fatalf("386 %v preflight effect rejected: %v", callABI, err)
		}
	}
	// A 386 cdecl float result arrives in x87 ST0, which no clobber list
	// names.
	x87Signature := abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}
	x87, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", Kind: abi.FunctionCall, ABI: abi.C, Signature: x87Signature})
	if err != nil {
		t.Fatal(err)
	}
	x87Program := program(ir.OpCallC, &x87)
	x87Program.Instructions[2].Signature = &x87Signature
	if err := x87Program.Validate(); err != nil {
		t.Fatalf("386 x87 result effect rejected: %v", err)
	}
	if err := program(ir.OpCallC, nil).Validate(); err != nil {
		t.Fatalf("call without effect rejected: %v", err)
	}
	mutate := func(f func(*abi.CallEffect)) *abi.CallEffect {
		e := valid.Clone()
		f(&e)
		return &e
	}
	for name, c := range map[string]struct {
		op     ir.Opcode
		effect *abi.CallEffect
	}{
		"zero":            {ir.OpCallC, &abi.CallEffect{}},
		"syscall":         {ir.OpSyscall, &valid},
		"kind":            {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.Kind = abi.SystemCall })},
		"abi":             {ir.OpCallGo, &valid},
		"architecture":    {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.Architecture = "" })},
		"number register": {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.NumberRegister = "RAX" })},
		"result":          {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.ResultRegisters, e.ResultLocations = nil, nil })},
		"signature":       {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.Signature.Params[0].Kind = abi.WordSigned })},
		"result clobber":  {ir.OpCallC, mutate(func(e *abi.CallEffect) { e.ClobberedRegisters = nil })},
	} {
		if err := program(c.op, c.effect).Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: Validate = %v, want ErrInvalidProgram", name, err)
		}
	}
}
