package ppc64

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"golang.org/x/arch/ppc64/ppc64asm"
)

var hintCases = []struct {
	kind      op.HintKind
	code      string
	gnu, text string
}{
	{op.HintSpinPause, "\x78\xdb\x7b\x7f", "or r27,r27,r27", "or r27, r27, r27"},
	{op.HintNop, "\x00\x00\x00\x60", "nop", "nop"},
}

func hintEmitter(t *testing.T, level abi.PPC64CPU) *Emitter {
	t.Helper()
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEmitterForCPU(profile, abi.StackPlatform, false, level)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestHintEncodings expands each OpHint kind on every POWER level, compares
// the word with the FORMS.md row, decodes it with golang.org/x/arch, checks
// Size and the text, and checks that undefined kinds are rejected.
func TestHintEncodings(t *testing.T) {
	for _, level := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		emitter := hintEmitter(t, level)
		for _, c := range hintCases {
			ins := machine.Instruction{Op: machine.OpHint, Imm: uint64(c.kind)}
			sequence, err := emitter.Expand(ins, 0)
			if err != nil || len(sequence) != 1 {
				t.Fatalf("kind %d: %v %v", c.kind, sequence, err)
			}
			b, ta := NewByteAssembler(), NewTextAssembler()
			if err := b.Visit(sequence[0]); err != nil {
				t.Fatal(err)
			}
			if err := ta.Visit(sequence[0]); err != nil {
				t.Fatal(err)
			}
			code := b.Bytes()
			if string(code) != c.code {
				t.Fatalf("kind %d: % x, want % x", c.kind, code, c.code)
			}
			i, err := ppc64asm.Decode(code, binary.LittleEndian)
			if got := ppc64asm.GNUSyntax(i, 0); err != nil || got != c.gnu {
				t.Fatalf("kind %d: x/arch decodes % x as %q (%v), want %q", c.kind, code, got, err, c.gnu)
			}
			if text := ta.Text(); !strings.Contains(text, c.text) {
				t.Fatalf("kind %d: text %q, want %q", c.kind, text, c.text)
			}
			if sequence[0].writesGeneral() {
				t.Fatalf("kind %d writes a general register", c.kind)
			}
			if n := emitter.Size(ins); n != 4 {
				t.Fatalf("kind %d: Size %d", c.kind, n)
			}
		}
		for _, kind := range []uint64{0, 3, 255, 0x101} {
			ins := machine.Instruction{Op: machine.OpHint, Imm: kind}
			if _, err := emitter.Expand(ins, 0); err == nil {
				t.Fatalf("kind %d accepted", kind)
			}
			if n := emitter.Size(ins); n != 0 {
				t.Fatalf("kind %d: Size %d", kind, n)
			}
		}
	}
}
