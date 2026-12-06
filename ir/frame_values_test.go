package ir

import (
	"errors"
	"testing"
)

func TestFrameValueValidation(t *testing.T) {
	for _, o := range []Opcode{OpReturnAddress, OpFrameAddress} {
		if !o.ProducesValue() {
			t.Errorf("%v defines no value", o)
		}
		if got := (Instruction{Op: o}).Inputs(); len(got) != 0 {
			t.Errorf("%v inputs %v", o, got)
		}
		program := func(ins Instruction) *Program {
			return &Program{Arity: 1, Instructions: []Instruction{{Op: OpParam}, ins}, Result: 1}
		}
		for _, bits := range []uint8{0, 32, 64} {
			if err := program(Instruction{Op: o, Bits: bits}).Validate(); err != nil {
				t.Errorf("%v of %d bits: %v", o, bits, err)
			}
		}
		if err := program(Instruction{Op: o, Bits: 64, Type: Scalar(64)}).Validate(); err != nil {
			t.Errorf("%v with a scalar Type: %v", o, err)
		}
		for name, ins := range map[string]Instruction{
			"8 bits":      {Op: o, Bits: 8},
			"16 bits":     {Op: o, Bits: 16},
			"A":           {Op: o, A: 1},
			"B":           {Op: o, B: 1},
			"Imm":         {Op: o, Imm: 1},
			"Args":        {Op: o, Args: []int{0}},
			"vector Type": {Op: o, Type: Vec(2, 64)},
			"wide Type":   {Op: o, Bits: 32, Type: Scalar(64)},
		} {
			if err := program(ins).Validate(); !errors.Is(err, ErrInvalidProgram) {
				t.Errorf("%v with %s: got %v", o, name, err)
			}
		}
	}
}
