package i386

import (
	"bytes"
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
		code []byte
	}{
		{machine.Instruction{Op: machine.OpLoad32, A: f, B: 2}, []byte{0xf3, 0x0f, 0x10, 0x0a}},
		{machine.Instruction{Op: machine.OpStore32, A: 2, B: f}, []byte{0xf3, 0x0f, 0x11, 0x0a}},
		{machine.Instruction{Op: machine.OpLoad64, A: f, B: 2}, []byte{0xf2, 0x0f, 0x10, 0x0a}},
		{machine.Instruction{Op: machine.OpStore64, A: 2, B: f}, []byte{0xf2, 0x0f, 0x11, 0x0a}},
		{machine.Instruction{Op: machine.OpLoadOffset, A: f, B: 2, Bits: 32, Disp: 4}, []byte{0xf3, 0x0f, 0x10, 0x4a, 0x04}},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: f, Bits: 64, Disp: 8}, []byte{0xf2, 0x0f, 0x11, 0x4a, 0x08}},
		{machine.Instruction{Op: machine.OpLoadAddress, A: f, B: 2, C: 3, Bits: 32, Imm: 4}, []byte{0xf3, 0x0f, 0x10, 0x0c, 0x9a}},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: f, Bits: 64, Imm: 8}, []byte{0xf2, 0x0f, 0x11, 0x0c, 0xda}},
	} {
		e := NewByteAssembler(abi.StackNoUse)
		if err := machine.Visit(tc.ins, e); err != nil {
			t.Errorf("%+v: %v", tc.ins, err)
			continue
		}
		if got := e.Bytes(); !bytes.Equal(got, tc.code) {
			t.Errorf("%+v: got %x want %x", tc.ins, got, tc.code)
		}
		if got := PhysicalSize(tc.ins, abi.StackNoUse, 0); got != len(tc.code) {
			t.Errorf("%+v: size %d want %d", tc.ins, got, len(tc.code))
		}
		tc.ins.ByteOrder = op.ByteOrderBigEndian
		if err := machine.Visit(tc.ins, NewByteAssembler(abi.StackNoUse)); err == nil {
			t.Errorf("%+v: big endian accepted", tc.ins)
		}
	}
}

func TestFPDataMemoryIgnoresUnusedDisplacement(t *testing.T) {
	i := machine.Instruction{Op: machine.OpLoad32, A: backend.VectorRegister(1), B: 2}
	a := NewByteAssembler(abi.StackNoUse)
	if err := machine.Visit(i, a); err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), a.Bytes()...)
	i.Disp = 12345
	b := NewByteAssembler(abi.StackNoUse)
	if err := machine.Visit(i, b); err != nil || !bytes.Equal(want, b.Bytes()) || PhysicalSize(i, abi.StackNoUse, 0) != len(want) {
		t.Fatalf("unused displacement affected encoding: %x %x %v", want, b.Bytes(), err)
	}
}

func TestFPDataMemoryTextIgnoresUnusedDisplacement(t *testing.T) {
	i := machine.Instruction{Op: machine.OpLoad32, A: backend.VectorRegister(1), B: 2}
	a := NewTextAssembler(abi.StackNoUse)
	b := NewTextAssembler(abi.StackNoUse)
	if err := machine.Visit(i, a); err != nil {
		t.Fatal(err)
	}
	i.Disp = 12345
	if err := machine.Visit(i, b); err != nil || a.Text() != b.Text() {
		t.Fatalf("unused field changed listing: %q %q %v", a.Text(), b.Text(), err)
	}
}
