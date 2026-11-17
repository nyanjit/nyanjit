package loong64

import (
	"encoding/binary"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"testing"
)

func TestFPDataMemoryEncoding(t *testing.T) {
	f := backend.VectorRegister(19)
	for _, tc := range []struct {
		ins  machine.Instruction
		word uint32
	}{
		{machine.Instruction{Op: machine.OpLoad32, A: f, B: 2}, 0x2b000053},
		{machine.Instruction{Op: machine.OpStore32, A: 2, B: f}, 0x2b400053},
		{machine.Instruction{Op: machine.OpLoad64, A: f, B: 2}, 0x2b800053},
		{machine.Instruction{Op: machine.OpStore64, A: 2, B: f}, 0x2bc00053},
		{machine.Instruction{Op: machine.OpLoadOffset, A: f, B: 2, Bits: 32, Disp: 4}, 0x2b001053},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: f, Bits: 64, Disp: 8}, 0x2bc02053},
		{machine.Instruction{Op: machine.OpLoadAddress, A: f, B: 2, C: 3, Bits: 32, Imm: 1}, 0x38300c53},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: f, Bits: 64, Imm: 1}, 0x383c0c53},
	} {
		e := NewByteAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(tc.ins, e); err != nil {
			t.Errorf("%+v: %v", tc.ins, err)
			continue
		}
		code := e.Bytes()
		if got := binary.LittleEndian.Uint32(code[len(code)-4:]); got != tc.word {
			t.Errorf("%+v: got %08x want %08x", tc.ins, got, tc.word)
		}
		if got := PhysicalSize(tc.ins, abi.StackNoUse, 0); got != len(code) {
			t.Errorf("%+v: size %d, bytes %d", tc.ins, got, len(code))
		}
		if got := ImplicitWrites(tc.ins, abi.StackNoUse, 0); len(got) != 0 {
			t.Errorf("%+v: unexpected GP writes %v", tc.ins, got)
		}
		tc.ins.ByteOrder = op.ByteOrderBigEndian
		if err := machine.Visit(tc.ins, NewByteAssembler(abi.StackNoUse, 0)); err == nil {
			t.Errorf("%+v: byte swap accepted", tc.ins)
		}
	}
}
