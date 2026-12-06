package nyanjit_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestBuilderFrameValues(t *testing.T) {
	b := nyanjit.NewBuilder()
	b.Return(b.Xor(b.ReturnAddress(), b.FrameAddress()))
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	var ops []ir.Opcode
	for _, ins := range program.Instructions() {
		if ins.Op == ir.OpReturnAddress || ins.Op == ir.OpFrameAddress {
			if ins.Bits != builder.NativeBits {
				t.Errorf("%v of %d bits", ins.Op, ins.Bits)
			}
			ops = append(ops, ins.Op)
		}
	}
	if len(ops) != 2 || ops[0] != ir.OpReturnAddress || ops[1] != ir.OpFrameAddress {
		t.Errorf("frame values %v", ops)
	}
	// After the function is finished, both record the misuse.
	if v := b.ReturnAddress(); v != (nyanjit.Value{}) {
		t.Error("ReturnAddress after Finish returned a value")
	}
}
