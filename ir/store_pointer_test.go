package ir

import (
	"errors"
	"testing"
)

// storePointerProgram is f(address, value): StorePointer, then return the
// address; edit adjusts it before validation.
func storePointerProgram(edit func(p *Program)) *Program {
	p := &Program{Arity: 2, Result: 0, Instructions: []Instruction{
		{Op: OpParam}, {Op: OpParam},
		{Op: OpStorePointer, A: 0, B: 1},
	}}
	if edit != nil {
		edit(p)
	}
	return p
}

func TestStorePointerValidation(t *testing.T) {
	if op := OpStorePointer; op.ProducesValue() || op.String() != "OpStorePointer" {
		t.Fatalf("OpStorePointer: value %v, name %q", op.ProducesValue(), op.String())
	}
	for name, edit := range map[string]func(*Program){
		"plain":            nil,
		"Bits 64":          func(p *Program) { p.Instructions[2].Bits = 64 },
		"32-bit address":   func(p *Program) { p.Instructions[0].Bits = 32 },
		"constant nil":     func(p *Program) { p.Arity, p.Instructions[1] = 1, Instruction{Op: OpConst} },
		"symbol value":     func(p *Program) { p.Arity, p.Instructions[1] = 1, Instruction{Op: OpConst, Symbol: "x"} },
		"same operand":     func(p *Program) { p.Instructions[2].B = 0 },
		"loaded pointer":   func(p *Program) { p.Arity, p.Instructions[1] = 1, Instruction{Op: OpLoad64, A: 0, Bits: 64} },
		"explicit scalars": func(p *Program) { p.Instructions[0].Type, p.Instructions[1].Type = Scalar(64), Scalar(64) },
	} {
		if err := storePointerProgram(edit).Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, edit := range map[string]func(*Program){
		"Bits 32":         func(p *Program) { p.Instructions[2].Bits = 32 },
		"typed":           func(p *Program) { p.Instructions[2].Type = Scalar(64) },
		"32-bit value":    func(p *Program) { p.Instructions[1].Bits = 32 },
		"8-bit address":   func(p *Program) { p.Instructions[0].Bits = 8 },
		"later address":   func(p *Program) { p.Instructions[2].A = 2 },
		"later value":     func(p *Program) { p.Instructions[2].B = 3 },
		"negative value":  func(p *Program) { p.Instructions[2].B = -1 },
		"byte order":      func(p *Program) { p.Instructions[2].ByteOrder = ByteOrderBigEndian },
		"aligned":         func(p *Program) { p.Instructions[2].Aligned = true },
		"C operand":       func(p *Program) { p.Instructions[2].C = 1 },
		"immediate":       func(p *Program) { p.Instructions[2].Imm = 1 },
		"vector value":    func(p *Program) { p.Arity, p.Instructions[1] = 1, Instruction{Op: OpVZero, Type: Vec(2, 64), Bits: 64} },
		"no value":        func(p *Program) { p.Instructions = append(p.Instructions, Instruction{Op: OpStorePointer, A: 0, B: 2}) },
		"used as a value": func(p *Program) { p.Instructions = append(p.Instructions, Instruction{Op: OpAdd, A: 2, B: 0}) },
	} {
		err := storePointerProgram(edit).Validate()
		if !errors.Is(err, ErrInvalidProgram) {
			t.Errorf("%s: got %v, want ErrInvalidProgram", name, err)
		}
	}
}
