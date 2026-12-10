package arm64

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"golang.org/x/arch/arm64/arm64asm"
)

var hintCases = []struct {
	kind      op.HintKind
	code      string
	gnu, text string
}{
	{op.HintSpinPause, "\xdf\x3f\x03\xd5", "isb", "isb"},
	{op.HintNop, "\x1f\x20\x03\xd5", "nop", "nop"},
}

// TestHintEncodings assembles each OpHint kind through machine.Visit,
// compares the bytes with the FORMS.md row, decodes them with
// golang.org/x/arch, checks PhysicalSize and the TextAssembler's spelling,
// and checks that undefined kinds are rejected.
func TestHintEncodings(t *testing.T) {
	for _, c := range hintCases {
		ins := machine.Instruction{Op: machine.OpHint, Imm: uint64(c.kind)}
		b := NewByteAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(ins, b); err != nil || b.Err() != nil {
			t.Fatalf("kind %d: %v %v", c.kind, err, b.Err())
		}
		code := b.Bytes()
		if string(code) != c.code {
			t.Fatalf("kind %d: % x, want % x", c.kind, code, c.code)
		}
		i, err := arm64asm.Decode(code)
		got, size := strings.TrimSpace(arm64asm.GNUSyntax(i)), 4
		if err != nil || got != c.gnu || size != len(code) {
			t.Fatalf("kind %d: x/arch decodes % x as %q (%d bytes, %v), want %q", c.kind, code, got, size, err, c.gnu)
		}
		if n := PhysicalSize(ins, abi.StackPlatform, 0); n != len(code) {
			t.Fatalf("kind %d: PhysicalSize %d, assembled %d", c.kind, n, len(code))
		}
		ta := NewTextAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(ins, ta); err != nil {
			t.Fatalf("kind %d text: %v", c.kind, err)
		}
		if text := ta.Text(); !strings.Contains(text, c.text) {
			t.Fatalf("kind %d: text %q, want %q", c.kind, text, c.text)
		}
	}
	for _, kind := range []uint64{0, 3, 255, 0x101} {
		ins := machine.Instruction{Op: machine.OpHint, Imm: kind}
		b := NewByteAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(ins, b); err == nil && b.Err() == nil {
			t.Fatalf("kind %d accepted", kind)
		}
		b = NewByteAssembler(abi.StackPlatform, 0)
		if err := b.Hint(ins); err == nil {
			t.Fatalf("kind %d accepted by Hint", kind)
		}
		if n := PhysicalSize(ins, abi.StackPlatform, 0); n != 0 {
			t.Fatalf("kind %d: PhysicalSize %d", kind, n)
		}
	}
}
