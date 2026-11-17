package arm64

import (
	"encoding/binary"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"strings"
	"testing"
)

func TestFPDataMemoryEncoding(t *testing.T) {
	fp := backend.VectorRegister(1)
	cases := []struct {
		ins  machine.Instruction
		word uint32
	}{
		{machine.Instruction{Op: machine.OpLoad32, A: fp, B: 2}, 0xbd400041},
		{machine.Instruction{Op: machine.OpStore32, A: 2, B: fp}, 0xbd000041},
		{machine.Instruction{Op: machine.OpLoad64, A: fp, B: 2}, 0xfd400041},
		{machine.Instruction{Op: machine.OpStore64, A: 2, B: fp}, 0xfd000041},
		{machine.Instruction{Op: machine.OpLoadOffset, A: fp, B: 2, Bits: 32, Disp: 4}, 0xbd400441},
		{machine.Instruction{Op: machine.OpLoadOffset, A: fp, B: 2, Bits: 64, Disp: 8}, 0xfd400441},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: fp, Bits: 32, Disp: ^uint64(0)}, 0xbc1ff041},
		{machine.Instruction{Op: machine.OpLoadAddress, A: fp, B: 2, C: 3, Bits: 32, Imm: 4}, 0xbc637841},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: fp, Bits: 64, Imm: 8}, 0xfc237841},
	}
	for _, c := range cases {
		e := NewByteAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(c.ins, e); err != nil {
			t.Errorf("%+v: %v", c.ins, err)
			continue
		}
		if got := binary.LittleEndian.Uint32(e.Bytes()); got != c.word {
			t.Errorf("%+v: got %08x want %08x", c.ins, got, c.word)
		}
		text := NewTextAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(c.ins, text); err != nil || strings.Contains(text.Text(), "ldr ,") || strings.Contains(text.Text(), "str ,") || strings.Contains(text.Text(), "ldur ,") || strings.Contains(text.Text(), "stur ,") {
			t.Errorf("%+v: invalid listing %q: %v", c.ins, text.Text(), err)
		}
		if got := PhysicalSize(c.ins, abi.StackNoUse, 0); got != 4 {
			t.Errorf("%+v: size %d", c.ins, got)
		}
		c.ins.ByteOrder = op.ByteOrderBigEndian
		if err := machine.Visit(c.ins, NewByteAssembler(abi.StackNoUse, 0)); err == nil {
			t.Errorf("%+v: big-endian accepted", c.ins)
		}
	}
}
