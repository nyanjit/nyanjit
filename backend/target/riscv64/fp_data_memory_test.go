package riscv64

import (
	"encoding/binary"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"testing"
)

func TestFPDataMemoryEncoding(t *testing.T) {
	f := backend.VectorRegister(1)
	for _, tc := range []struct {
		ins  machine.Instruction
		word uint32
	}{
		{machine.Instruction{Op: machine.OpLoad32, A: f, B: 2}, 0x00012087},
		{machine.Instruction{Op: machine.OpStore32, A: 2, B: f}, 0x00112027},
		{machine.Instruction{Op: machine.OpLoad64, A: f, B: 2}, 0x00013087},
		{machine.Instruction{Op: machine.OpStore64, A: 2, B: f}, 0x00113027},
		{machine.Instruction{Op: machine.OpLoadOffset, A: f, B: 2, Bits: 32, Disp: 4}, 0x00412087},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: f, Bits: 64, Disp: 8}, 0x00113427},
		{machine.Instruction{Op: machine.OpLoadAddress, A: f, B: 2, C: 3, Bits: 32, Imm: 4}, 0x000f2087},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: f, Bits: 64, Imm: 8}, 0x001f3027},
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
		tc.ins.ByteOrder = op.ByteOrderBigEndian
		if err := machine.Visit(tc.ins, NewByteAssembler(abi.StackNoUse, 0)); err == nil {
			t.Errorf("%+v: byte swap accepted", tc.ins)
		}
	}
}
