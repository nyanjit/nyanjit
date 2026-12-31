package loong64

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestBitFieldInsertWords checks OpBitFieldInsert against words from Go's
// loong64 assembler (BSTRINSV, MOVV), with PhysicalSize, ImplicitWrites
// and the listing.
func TestBitFieldInsertWords(t *testing.T) {
	cases := []struct {
		a, b, c    backend.Register
		imm, disp  uint64
		bits       uint8
		words      []uint32
		text       string
		implicitly []backend.Register
	}{
		{4, 4, 5, 4, 4, 8, []uint32{0x008710a4}, "bstrins.d r4, r5, 7, 4", nil},
		{4, 4, 5, 4, 4, 32, []uint32{0x008710a4}, "bstrins.d r4, r5, 7, 4", nil},
		{4, 4, 5, 8, 40, 64, []uint32{0x00afa0a4}, "bstrins.d r4, r5, 47, 40", nil},
		{4, 6, 5, 4, 4, 32, []uint32{0x001500c4, 0x008710a4}, "or r4, r6, r0\nbstrins.d r4, r5, 7, 4", nil},
		{5, 6, 5, 4, 4, 32, []uint32{0x001500b4, 0x001500c5, 0x00871285}, "or r20, r5, r0\nor r5, r6, r0\nbstrins.d r5, r20, 7, 4", []backend.Register{20}},
		{5, 20, 5, 4, 4, 32, []uint32{0x001500b3, 0x00150285, 0x00871265}, "or r19, r5, r0\nor r5, r20, r0\nbstrins.d r5, r19, 7, 4", []backend.Register{19}},
		{20, 5, 20, 4, 4, 32, []uint32{0x00150293, 0x001500b4, 0x00871274}, "or r19, r20, r0\nor r20, r5, r0\nbstrins.d r20, r19, 7, 4", []backend.Register{19, 20}},
	}
	for _, c := range cases {
		ins := machine.Instruction{Op: machine.OpBitFieldInsert, A: c.a, B: c.b, C: c.c, Imm: c.imm, Disp: c.disp, Bits: c.bits}
		b := NewByteAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(ins, b); err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		var got []uint32
		for p := b.Bytes(); len(p) >= 4; p = p[4:] {
			got = append(got, binary.LittleEndian.Uint32(p))
		}
		if !slices.Equal(got, c.words) {
			t.Errorf("%+v: words %08x, want %08x", c, got, c.words)
		}
		if n := PhysicalSize(ins, abi.StackPlatform, 0); n != 4*len(c.words) {
			t.Errorf("%+v: PhysicalSize %d, want %d", c, n, 4*len(c.words))
		}
		if w := ImplicitWrites(ins, abi.StackPlatform, 0); !slices.Equal(w, c.implicitly) {
			t.Errorf("%+v: ImplicitWrites %v, want %v", c, w, c.implicitly)
		}
		x := NewTextAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(ins, x); err != nil {
			t.Errorf("%+v: text: %v", c, err)
			continue
		}
		var lines []string
		for _, l := range strings.Split(strings.TrimSpace(x.Text()), "\n") {
			lines = append(lines, strings.TrimSpace(l[strings.Index(l, " "):]))
		}
		if text := strings.Join(lines, "\n"); text != c.text {
			t.Errorf("%+v: listing %q, want %q", c, text, c.text)
		}
	}
	for _, ins := range []machine.Instruction{
		{A: 4, B: 4, C: 5, Imm: 0, Disp: 4, Bits: 32},
		{A: 4, B: 4, C: 5, Imm: 8, Disp: 25, Bits: 32},
		{A: 4, B: 4, C: 5, Imm: 1, Disp: 8, Bits: 8},
		{A: 4, B: 4, C: 5, Imm: 4, Disp: 4, Bits: 0},
		{A: 4, B: 4, C: backend.VectorRegister(1), Imm: 4, Disp: 4, Bits: 32},
		{A: 19, B: 20, C: 19, Imm: 4, Disp: 4, Bits: 32}, // no scratch register left
	} {
		ins.Op = machine.OpBitFieldInsert
		if err := machine.Visit(ins, NewByteAssembler(abi.StackPlatform, 0)); err == nil {
			t.Errorf("%+v assembled", ins)
		}
		if n := PhysicalSize(ins, abi.StackPlatform, 0); n != 0 {
			t.Errorf("%+v: PhysicalSize %d", ins, n)
		}
	}
}
