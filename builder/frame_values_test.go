package builder

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

func TestFrameValueBuilder(t *testing.T) {
	b := NewBuilder()
	ra, err := b.ReturnAddress()
	if err != nil || ra.Type() != ir.Native() {
		t.Fatalf("ReturnAddress: type %v, %v", ra.Type(), err)
	}
	cfa, err := b.FrameAddress()
	if err != nil || cfa.Type() != ir.Native() {
		t.Fatalf("FrameAddress: type %v, %v", cfa.Type(), err)
	}
	sum, err := b.Add(ra, cfa)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Return(sum); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReturnAddress(); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("ReturnAddress after Return: %v", err)
	}
	if _, err := b.FrameAddress(); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("FrameAddress after Return: %v", err)
	}
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	var ops []ir.Opcode
	for _, ins := range program.Instructions() {
		if ins.Op == ir.OpReturnAddress || ins.Op == ir.OpFrameAddress {
			if ins.Bits != ir.NativeWidth {
				t.Errorf("%v of %d bits", ins.Op, ins.Bits)
			}
			ops = append(ops, ins.Op)
		}
	}
	if len(ops) != 2 || ops[0] != ir.OpReturnAddress || ops[1] != ir.OpFrameAddress {
		t.Errorf("frame values %v", ops)
	}
}
