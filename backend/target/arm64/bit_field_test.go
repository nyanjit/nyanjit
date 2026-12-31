package arm64

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestBitFieldInsertWords checks OpBitFieldInsert against words from GNU as
// 2.42 (objdump spellings in the listings), through machine.Visit on both
// assemblers, PhysicalSize and ImplicitWrites.
func TestBitFieldInsertWords(t *testing.T) {
	cases := []struct {
		a, b, c    backend.Register
		imm, disp  uint64
		bits       uint8
		words      []uint32
		text       string
		implicitly []backend.Register
	}{
		{2, 2, 1, 4, 4, 8, []uint32{0x331c0c22}, "bfi W2, W1, #4, #4", nil},
		{0, 0, 1, 3, 0, 32, []uint32{0x33000820}, "bfxil W0, W1, #0, #3", nil},
		{0, 0, 1, 12, 20, 32, []uint32{0x330c2c20}, "bfi W0, W1, #20, #12", nil},
		{5, 5, 6, 31, 1, 32, []uint32{0x331f78c5}, "bfi W5, W6, #1, #31", nil},
		{0, 0, 1, 8, 40, 64, []uint32{0xb3581c20}, "bfi X0, X1, #40, #8", nil},
		{0, 0, 1, 1, 63, 64, []uint32{0xb3410020}, "bfi X0, X1, #63, #1", nil},
		{3, 3, 4, 64, 0, 64, []uint32{0xb340fc83}, "bfxil X3, X4, #0, #64", nil},
		{0, 0, 31, 4, 4, 32, []uint32{0x331c0fe0}, "bfi W0, WZR, #4, #4", nil},
		{0, 2, 1, 4, 4, 32, []uint32{0xaa0203e0, 0x331c0c20}, "mov X0, X2\nbfi W0, W1, #4, #4", nil},
		{1, 2, 1, 4, 4, 32, []uint32{0xaa0103f0, 0xaa0203e1, 0x331c0e01}, "mov X16, X1\nmov X1, X2\nbfi W1, W16, #4, #4", []backend.Register{16}},
		{1, 16, 1, 4, 4, 32, []uint32{0xaa0103f1, 0xaa1003e1, 0x331c0e21}, "mov X17, X1\nmov X1, X16\nbfi W1, W17, #4, #4", []backend.Register{17}},
		{16, 1, 16, 4, 4, 32, []uint32{0xaa1003f1, 0xaa0103f0, 0x331c0e30}, "mov X17, X16\nmov X16, X1\nbfi W16, W17, #4, #4", []backend.Register{17}},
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
		if w := ImplicitWrites(ins); !slices.Equal(w, c.implicitly) {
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
}

// TestBitFieldInsertRejects covers the fields the encoder checks.
func TestBitFieldInsertRejects(t *testing.T) {
	for _, ins := range []machine.Instruction{
		{A: 0, B: 0, C: 1, Imm: 0, Disp: 4, Bits: 32},
		{A: 0, B: 0, C: 1, Imm: 33, Disp: 0, Bits: 32},
		{A: 0, B: 0, C: 1, Imm: 8, Disp: 25, Bits: 32},
		{A: 0, B: 0, C: 1, Imm: 1, Disp: 8, Bits: 8},
		{A: 0, B: 0, C: 1, Imm: 9, Disp: 0, Bits: 8},
		{A: 0, B: 0, C: 1, Imm: 17, Disp: 0, Bits: 16},
		{A: 0, B: 0, C: 1, Imm: 2, Disp: 63, Bits: 64},
		{A: 0, B: 0, C: 1, Imm: 4, Disp: 4, Bits: 0},
		{A: 0, B: 0, C: 1, Imm: 4, Disp: 4, Bits: 24},
		{A: 0, B: 0, C: backend.VectorRegister(1), Imm: 4, Disp: 4, Bits: 32},
		{A: 32, B: 0, C: 1, Imm: 4, Disp: 4, Bits: 32},
		{A: 17, B: 16, C: 17, Imm: 4, Disp: 4, Bits: 32}, // no scratch register left
	} {
		ins.Op = machine.OpBitFieldInsert
		if err := machine.Visit(ins, NewByteAssembler(abi.StackPlatform, 0)); err == nil {
			t.Errorf("%+v assembled", ins)
		}
		if err := machine.Visit(ins, NewTextAssembler(abi.StackPlatform, 0)); err == nil {
			t.Errorf("%+v listed", ins)
		}
		if n := PhysicalSize(ins, abi.StackPlatform, 0); n != 0 {
			t.Errorf("%+v: PhysicalSize %d", ins, n)
		}
	}
}
