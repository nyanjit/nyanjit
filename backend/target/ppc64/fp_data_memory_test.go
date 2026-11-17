package ppc64_test

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"slices"
	"testing"
)

func TestFPDataMemoryEncoding(t *testing.T) {
	e := emitterFor(t, "ppc64le", abi.StackNoUse)
	f := backend.VectorRegister(11)
	for _, tc := range []struct {
		ins     machine.Instruction
		word    uint32
		size    int
		scratch bool
	}{
		{machine.Instruction{Op: machine.OpLoad32, A: f, B: 2}, 0xc1620000, 4, false},
		{machine.Instruction{Op: machine.OpStore32, A: 2, B: f}, 0xd1620000, 4, false},
		{machine.Instruction{Op: machine.OpLoad64, A: f, B: 2}, 0xc9620000, 4, false},
		{machine.Instruction{Op: machine.OpStore64, A: 2, B: f}, 0xd9620000, 4, false},
		{machine.Instruction{Op: machine.OpLoadOffset, A: f, B: 2, Bits: 32, Disp: 4}, 0xc1620004, 4, false},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 2, B: f, Bits: 64, Disp: 8}, 0xd9620008, 4, false},
		{machine.Instruction{Op: machine.OpLoadAddress, A: f, B: 2, C: 3, Bits: 32, Imm: 1}, 0x7d621c2e, 4, false},
		{machine.Instruction{Op: machine.OpStoreAddress, A: 2, B: 3, C: f, Bits: 64, Imm: 1}, 0x7d621dae, 4, false},
		{machine.Instruction{Op: machine.OpLoadAddress, A: f, B: 2, C: 3, Bits: 32, Imm: 4}, 0x7d625c2e, 8, true},
	} {
		seq, err := e.Expand(tc.ins, 0)
		if err != nil || len(seq) == 0 {
			t.Errorf("%+v: %v", tc.ins, err)
			continue
		}
		got, err := ppc64.Encode(seq[len(seq)-1])
		if err != nil || got != tc.word {
			t.Errorf("%+v: %08x want %08x: %v", tc.ins, got, tc.word, err)
		}
		if got := e.Size(tc.ins); got != tc.size {
			t.Errorf("%+v: size %d want %d", tc.ins, got, tc.size)
		}
		writes := e.ImplicitWrites(tc.ins)
		if slices.Contains(writes, backend.Register(11)) != tc.scratch {
			t.Errorf("%+v: GP writes %v", tc.ins, writes)
		}
		tc.ins.ByteOrder = op.ByteOrderBigEndian
		if e.Size(tc.ins) != 0 {
			t.Errorf("%+v: byte swap accepted", tc.ins)
		}
	}
}
