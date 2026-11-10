package ir_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

// OpOnesCount validates as OpLeadingZeros does: a same-width scalar input of
// a scalar width.
func TestOnesCountValidation(t *testing.T) {
	program := func(op ir.Opcode, ins ir.Instruction) *ir.Program {
		ins.Op = op
		return &ir.Program{Arity: 2, Result: 2, Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 64}, ins}}
	}
	for _, valid := range []ir.Instruction{{Bits: 32, A: 0}, {Bits: 64, A: 1}, {A: 1}} {
		for _, op := range []ir.Opcode{ir.OpOnesCount, ir.OpLeadingZeros} {
			if err := program(op, valid).Validate(); err != nil {
				t.Fatalf("%v %+v: %v", op, valid, err)
			}
		}
	}
	for _, width := range []uint8{8, 16} {
		p := &ir.Program{Arity: 1, Result: 1, Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: width}, {Op: ir.OpOnesCount, Bits: width, A: 0}}}
		if err := p.Validate(); err != nil {
			t.Fatalf("width %d: %v", width, err)
		}
	}
	broken := []ir.Instruction{
		{Bits: 64, A: 0},              // input narrower than the result
		{Bits: 32, A: 1},              // input wider than the result
		{Bits: 1, A: 0},               // not a scalar width
		{Bits: 33, A: 0},              // not a scalar width
		{Bits: 32, A: 2},              // itself
		{Bits: 32, A: 3},              // a later instruction
		{Bits: 32, A: -1},             // no input
		{Bits: 32, A: 0, B: 1},        // an unused operand
		{Bits: 32, A: 0, Imm: 1},      // an unused immediate
		{Bits: 32, A: 0, Variable: 1}, // unused metadata
		{Type: ir.Vec(2, 32), Bits: 32, A: 0},
	}
	for _, ins := range broken {
		ones := program(ir.OpOnesCount, ins)
		if err := ones.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("accepted %+v: %v", ones.Instructions[2], err)
		}
		leading := program(ir.OpLeadingZeros, ins)
		if err := leading.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("OpLeadingZeros accepts %+v, which OpOnesCount rejects: %v", leading.Instructions[2], err)
		}
	}
	// A vector operand.
	p := &ir.Program{Arity: 1, Result: 2, Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 32}, {Op: ir.OpVSplat, Type: ir.Vec(4, 32), Bits: 32, A: 0}, {Op: ir.OpOnesCount, Bits: 32, A: 1}}}
	if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("accepted a vector operand: %v", err)
	}
	if !ir.OpOnesCount.ProducesValue() || ir.OpOnesCount.String() != "OpOnesCount" {
		t.Errorf("OpOnesCount: ProducesValue %v, String %q", ir.OpOnesCount.ProducesValue(), ir.OpOnesCount.String())
	}
	if ir.OpOnesCount != ir.OpTrailingZeros+1 {
		t.Errorf("OpOnesCount = %d, want OpTrailingZeros+1", ir.OpOnesCount)
	}
}
