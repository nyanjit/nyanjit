package arm64

import (
	"encoding/binary"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestNarrowMemoryEncoding(t *testing.T) {
	ops := []machine.Opcode{machine.OpLoad16, machine.OpStore16, machine.OpLoad32, machine.OpStore32}
	want := []uint32{0x79400041, 0x79000022, 0xb9400041, 0xb9000022}
	for k, operation := range ops {
		e := NewByteAssembler(abi.StackNoUse, 0)
		i := machine.Instruction{Op: operation, A: 1, B: 2}
		if err := machine.Visit(i, e); err != nil {
			t.Fatal(err)
		}
		code := e.Bytes()
		if len(code) != 4 || binary.LittleEndian.Uint32(code) != want[k] {
			t.Fatalf("op%d got%x want%08x", operation, code, want[k])
		}
		i.ByteOrder = op.ByteOrderBigEndian
		if err := machine.Visit(i, e); err == nil {
			t.Fatal("big endian must be legalized")
		}
	}
}

func TestFoldedNarrowMemory(t *testing.T) {
	for _, tc := range []struct {
		ins  machine.Instruction
		word uint32
	}{
		{machine.Instruction{Op: machine.OpLoadOffset, A: 1, B: 2, Bits: 8, Disp: 15}, 0x39403c41},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: 1, Bits: 16, Disp: 6}, 0x79000c41},
		{machine.Instruction{Op: machine.OpLoadOffset, A: 1, B: 2, Bits: 32, Disp: ^uint64(0)}, 0xb85ff041},
		{machine.Instruction{Op: machine.OpLoadAddress, A: 1, B: 2, C: 3, Bits: 32, Imm: 4}, 0xb8637841},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: 1, Bits: 16, Imm: 1}, 0x78236841},
	} {
		e := NewByteAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(tc.ins, e); err != nil {
			t.Fatalf("%+v: %v", tc.ins, err)
		}
		if got := binary.LittleEndian.Uint32(e.Bytes()); got != tc.word {
			t.Errorf("%+v: got %08x want %08x", tc.ins, got, tc.word)
		}
		if n := PhysicalSize(tc.ins, abi.StackNoUse, 0); n != 4 {
			t.Errorf("%+v: size %d", tc.ins, n)
		}
	}
}
