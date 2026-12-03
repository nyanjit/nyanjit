package arm64

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"golang.org/x/arch/arm64/arm64asm"
)

// TestSignedLoad32 checks the W-form sign-extending loads against the
// decoder and the text form, and the instructions SignedLoad32 rejects.
func TestSignedLoad32(t *testing.T) {
	load := func(o machine.Opcode, bits uint8, disp, scale uint64) machine.Instruction {
		return machine.Instruction{Op: o, Bits: bits, A: 3, B: 1, C: 2, Disp: disp, Imm: scale, Arithmetic: op.OpSignExtend}
	}
	for _, c := range []struct {
		i         machine.Instruction
		gnu, text string
	}{
		{load(machine.OpLoadOffset, 8, 0, 0), "ldrsb w3, [x1]", "ldrsb W3, [X1, #0]"},
		{load(machine.OpLoadOffset, 8, 4095, 0), "ldrsb w3, [x1,#4095]", "ldrsb W3, [X1, #4095]"},
		{load(machine.OpLoadOffset, 16, 6, 0), "ldrsh w3, [x1,#6]", "ldrsh W3, [X1, #6]"},
		{load(machine.OpLoadOffset, 16, 1, 0), "ldursh w3, [x1,#1]", "ldursh W3, [X1, #1]"},
		{load(machine.OpLoadOffset, 8, ^uint64(255), 0), "ldursb w3, [x1,#-256]", "ldursb W3, [X1, #-256]"},
		{load(machine.OpLoadAddress, 8, 0, 1), "ldrsb w3, [x1,x2]", "ldrsb W3, [X1, X2]"},
		{load(machine.OpLoadAddress, 16, 0, 2), "ldrsh w3, [x1,x2,lsl #1]", "ldrsh W3, [X1, X2, lsl #1]"},
	} {
		e, x := NewByteAssembler(abi.StackPlatform, 0), NewTextAssembler(abi.StackPlatform, 0)
		if err := e.SignedLoad32(c.i); err != nil || len(e.Bytes()) != 4 {
			t.Errorf("%s: %x, %v", c.gnu, e.Bytes(), err)
			continue
		}
		ins, err := arm64asm.Decode(e.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if got := arm64asm.GNUSyntax(ins); got != c.gnu {
			t.Errorf("decoded %q, want %q", got, c.gnu)
		}
		if err := x.SignedLoad32(c.i); err != nil || x.Text() != "0000  "+c.text+"\n" {
			t.Errorf("text %q, %v; want %q", x.Text(), err, c.text)
		}
		// NarrowMemory loads the X register from the same address.
		n := NewByteAssembler(abi.StackPlatform, 0)
		if err := n.NarrowMemory(c.i); err != nil || len(n.Bytes()) != 4 || e.Bytes()[2]&0x40 == 0 || n.Bytes()[2]&0x40 != 0 {
			t.Errorf("%s: W %x, X %x, %v", c.gnu, e.Bytes(), n.Bytes(), err)
		}
	}
	for name, i := range map[string]machine.Instruction{
		"a 32-bit load":        load(machine.OpLoadOffset, 32, 0, 0),
		"a 64-bit load":        load(machine.OpLoadOffset, 64, 0, 0),
		"a zero-extending one": {Op: machine.OpLoadOffset, Bits: 8, A: 3, B: 1},
		"a store":              {Op: machine.OpStoreOffset, Bits: 8, A: 1, B: 3, Arithmetic: op.OpSignExtend},
		"an unfolded load":     {Op: machine.OpLoad16, A: 3, B: 1, Arithmetic: op.OpSignExtend},
		"a vector register":    {Op: machine.OpLoadOffset, Bits: 8, A: backend.VectorRegister(3), B: 1, Arithmetic: op.OpSignExtend},
		"big-endian halfword":  {Op: machine.OpLoadOffset, Bits: 16, A: 3, B: 1, Arithmetic: op.OpSignExtend, ByteOrder: op.ByteOrderBigEndian},
		"a misaligned index":   load(machine.OpLoadAddress, 16, 0, 4),
	} {
		e, x := NewByteAssembler(abi.StackPlatform, 0), NewTextAssembler(abi.StackPlatform, 0)
		if err := e.SignedLoad32(i); err == nil || len(e.Bytes()) != 0 {
			t.Errorf("%s: accepted %x", name, e.Bytes())
		}
		if err := x.SignedLoad32(i); err == nil || x.Text() != "\n" && x.Text() != "" {
			t.Errorf("%s: text accepted %q", name, x.Text())
		}
	}
}
