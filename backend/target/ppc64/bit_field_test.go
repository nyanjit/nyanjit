package ppc64

import (
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestBitFieldInsertWords checks the OpBitFieldInsert expansion against
// words from Go's ppc64 assembler (RLDIMI, OR), and Size.
func TestBitFieldInsertWords(t *testing.T) {
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := NewEmitter(profile, abi.StackPlatform)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		a, b, c   backend.Register
		imm, disp uint64
		bits      uint8
		words     []uint32
	}{
		{3, 3, 4, 4, 4, 8, []uint32{0x7883262c}},
		{3, 3, 4, 4, 4, 32, []uint32{0x7883262c}},
		{3, 3, 4, 8, 40, 64, []uint32{0x7883440e}},
		{3, 5, 4, 8, 40, 64, []uint32{0x7ca32b78, 0x7883440e}},
		{4, 5, 4, 4, 4, 32, []uint32{0x7c8b2378, 0x7ca42b78, 0x7964262c}},
		{4, 11, 4, 4, 4, 32, []uint32{0x7c8c2378, 0x7d645b78, 0x7984262c}},
		{11, 5, 11, 4, 4, 32, []uint32{0x7d6c5b78, 0x7cab2b78, 0x798b262c}},
	}
	for _, c := range cases {
		ins := machine.Instruction{Op: machine.OpBitFieldInsert, A: c.a, B: c.b, C: c.c, Imm: c.imm, Disp: c.disp, Bits: c.bits}
		seq, err := emitter.Expand(ins, 0)
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		var got []uint32
		for _, native := range seq {
			w, err := Encode(native)
			if err != nil {
				t.Errorf("%+v: %v", c, err)
			}
			got = append(got, w)
		}
		if !slices.Equal(got, c.words) {
			t.Errorf("%+v: words %08x, want %08x", c, got, c.words)
		}
		if n := emitter.Size(ins); n != 4*len(c.words) {
			t.Errorf("%+v: Size %d, want %d", c, n, 4*len(c.words))
		}
	}
	for _, ins := range []machine.Instruction{
		{A: 3, B: 3, C: 4, Imm: 0, Disp: 4, Bits: 32},
		{A: 3, B: 3, C: 4, Imm: 8, Disp: 25, Bits: 32},
		{A: 3, B: 3, C: 4, Imm: 4, Disp: 4, Bits: 0},
		{A: 3, B: 3, C: backend.VectorRegister(1), Imm: 4, Disp: 4, Bits: 32},
		{A: 12, B: 11, C: 12, Imm: 4, Disp: 4, Bits: 32}, // no scratch register left
	} {
		ins.Op = machine.OpBitFieldInsert
		if _, err := emitter.Expand(ins, 0); err == nil {
			t.Errorf("%+v expanded", ins)
		}
		if n := emitter.Size(ins); n != 0 {
			t.Errorf("%+v: Size %d", ins, n)
		}
	}
}
