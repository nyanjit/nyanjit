package arm64

import (
	"errors"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestLiteralNearFarPlansAndRange(t *testing.T) {
	for _, w := range []uint8{32, 64, 128} {
		for _, far := range []bool{false, true} {
			for _, pc := range []int{0, 2 << 20} {
				disp := uint64(pc + 16)
				if far {
					disp = 0
					if pc == 0 {
						disp = 2 << 20
					}
				}
				i := machine.Instruction{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: w, Disp: disp, Long: far}
				bytes := NewByteAssembler(abi.StackNoUse, 0)
				bytes.SetPC(pc)
				text := NewTextAssembler(abi.StackNoUse, 0)
				text.SetPC(pc)
				if err := bytes.Literal(i); err != nil {
					t.Fatal(err)
				}
				if err := text.Literal(i); err != nil {
					t.Fatal(err)
				}
				if bytes.AssembledSize() != LiteralSize(i) || text.AssembledSize() != pc+LiteralSize(i) {
					t.Fatal("literal size differs from visitors")
				}
				if far && !strings.Contains(text.Text(), "sxtw") {
					t.Fatal("far offset is not sign extended")
				}
			}
		}
	}
	for _, i := range []machine.Instruction{
		{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: 64, Disp: 1 << 20},
		{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: 64, Disp: 1 << 31, Long: true},
		{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: 64, Disp: ^uint64(0), Long: true},
	} {
		for _, emit := range []func(machine.Instruction) error{NewByteAssembler(abi.StackNoUse, 0).Literal, NewTextAssembler(abi.StackNoUse, 0).Literal} {
			if err := emit(i); !errors.Is(err, backend.ErrBackendLimit) {
				t.Fatalf("range error=%v, want ErrBackendLimit", err)
			}
		}
	}
}

func TestFarLiteralEncoding(t *testing.T) {
	i := machine.Instruction{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: 64, Disp: 0x234560, Long: true}
	p, err := literalPlan(i, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	// Independent GNU as encodings for ADR ., MOVZ/MOVK, ADD SXTW and LDR D.
	want := []uint32{0x10000010, 0x5288ac11, 0x72a00471, 0x8b31c210, 0xfd400203}
	for n, i := range p.parts[:p.n] {
		if i.word != want[n] {
			t.Fatalf("instruction%d: %#x want%#x", n, i.word, want[n])
		}
	}
}

// decodeLiteralAddress returns the address an OpLiteralAddress plan forms
// when its first instruction is at pc, and its destination register.
func decodeLiteralAddress(t *testing.T, words []uint32, pc int64) (int64, uint32) {
	t.Helper()
	adr := func(w uint32) int64 {
		if w&0x9f000000 != 0x10000000 {
			t.Fatalf("%#08x is not ADR", w)
		}
		imm := int64(w>>5&0x7ffff)<<2 | int64(w>>29&3)
		return imm << 43 >> 43
	}
	switch len(words) {
	case 1:
		return pc + adr(words[0]), words[0] & 31
	case 2:
		// ADR Xd, low; ADD or SUB (immediate) Xd, Xd, #pages, LSL #12.
		d := words[0] & 31
		if words[1]&0xbfc00000 != 0x91400000 || words[1]&31 != d || words[1]>>5&31 != d {
			t.Fatalf("far form %#08x", words)
		}
		pages := int64(words[1]>>10&0xfff) << 12
		if words[1]>>30&1 == 1 {
			pages = -pages
		}
		return pc + adr(words[0]) + pages, d
	}
	t.Fatalf("%d words", len(words))
	return 0, 0
}

func TestLiteralAddressFormsAndRange(t *testing.T) {
	for _, test := range []struct {
		pc   int64
		disp uint64
		long bool
	}{
		{0, 8, false}, {0, 6, false}, {0, 1<<20 - 1, false}, {1 << 20, 0, false}, {4, 1 << 20, false},
		{0, 1 << 20, true}, {0, 4095<<12 + 4095, true}, {4095 << 12, 0, true}, {0x1234, 0x7f001, true},
		{0x5000, 0x4fff, true}, {0x5000, 0x4000, true}, {0, 0xfff, true},
	} {
		if int64(int(test.pc)) != test.pc {
			continue // beyond a 32-bit int
		}
		for _, a := range []backend.Register{0, 16, 17, 30} {
			i := machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: test.disp, Long: test.long, Data: []byte{1, 2}, Imm: 8}
			bytes := NewByteAssembler(abi.StackNoUse, 0)
			bytes.SetPC(int(test.pc))
			text := NewTextAssembler(abi.StackNoUse, 0)
			text.SetPC(int(test.pc))
			if err := bytes.Literal(i); err != nil {
				t.Fatalf("%+v: %v", test, err)
			}
			if err := text.Literal(i); err != nil {
				t.Fatalf("%+v: %v", test, err)
			}
			want := 4
			if test.long {
				want = 8
			}
			if LiteralSize(i) != want || PhysicalSize(i, abi.StackNoUse, 0) != want || bytes.AssembledSize() != want || text.AssembledSize() != int(test.pc)+want {
				t.Fatalf("%+v: sizes %d %d %d %d, want %d", test, LiteralSize(i), PhysicalSize(i, abi.StackNoUse, 0), bytes.AssembledSize(), text.AssembledSize()-int(test.pc), want)
			}
			if lines := strings.Count(strings.TrimSpace(text.Text()), "\n") + 1; lines != want/4 {
				t.Fatalf("%+v: %d text lines for %d bytes:\n%s", test, lines, want, text.Text())
			}
			words := make([]uint32, 0, 4)
			code := bytes.Bytes()
			for n := 0; n < len(code); n += 4 {
				words = append(words, uint32(code[n])|uint32(code[n+1])<<8|uint32(code[n+2])<<16|uint32(code[n+3])<<24)
			}
			address, dst := decodeLiteralAddress(t, words, int64(test.pc))
			if address != int64(test.disp) || dst != uint32(a) {
				t.Fatalf("%+v A=%d: decoded %#x into X%d", test, a, address, dst)
			}
			if implicit := ImplicitWrites(i); len(implicit) != 0 {
				t.Fatalf("%+v: implicit writes %v", test, implicit)
			}
			if ModifiedFlags(i) != 0 {
				t.Fatalf("%+v: writes flags", test)
			}
		}
	}
	for _, test := range []struct {
		pc   int64
		disp uint64
		long bool
	}{
		{0, 1 << 20, false}, {1<<20 + 4, 0, false}, {0, 4095<<12 + 4096, true}, {4095<<12 + 4, 0, true}, {0, ^uint64(0), true},
	} {
		if int64(int(test.pc)) != test.pc {
			continue // beyond a 32-bit int
		}
		i := machine.Instruction{Op: machine.OpLiteralAddress, A: 3, Disp: test.disp, Long: test.long}
		for _, emit := range []interface {
			SetPC(int)
			Literal(machine.Instruction) error
		}{NewByteAssembler(abi.StackNoUse, 0), NewTextAssembler(abi.StackNoUse, 0)} {
			emit.SetPC(int(test.pc))
			if err := emit.Literal(i); !errors.Is(err, backend.ErrBackendLimit) {
				t.Fatalf("%+v: range error=%v, want ErrBackendLimit", test, err)
			}
		}
	}
	for _, a := range []backend.Register{31, backend.VectorRegister(0)} {
		i := machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: 8}
		if LiteralSize(i) != 0 || NewByteAssembler(abi.StackNoUse, 0).Literal(i) == nil {
			t.Fatalf("A=%d accepted", a)
		}
	}
}
