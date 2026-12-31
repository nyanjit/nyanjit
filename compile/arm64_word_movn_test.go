package compile_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// arm64WordMovNValues are constants around the W-form MOVN: 32-bit values
// with an all-ones half, the single-MOVZ ones, and 64-bit neighbors.
var arm64WordMovNValues = []struct {
	value uint64
	want  string // the listing's moves into X0 (W0)
}{
	{0xffffffff, "movn W0, #0x0"},
	{0xffff1234, "movn W0, #0xedcb"},
	{0x1234ffff, "movn W0, #0xedcb, lsl #16"},
	{0xffff0000, "movz X0, #0xffff, lsl #16"},
	{0x0000ffff, "movz X0, #0xffff"},
	{0xffffffffffffffff, "movn X0, #0x0"},
	{0x1ffffffff, "movn X0, #0xfffe, lsl #32\nmovk X0, #0x0, lsl #48"},
	{0x12345678, "movz X0, #0x5678\nmovk X0, #0x1234, lsl #16"},
}

// arm64ConstantProgram returns value, a constant of bits, zero-extended to
// 64 bits; with add, it returns its 64-bit parameter plus the constant.
func arm64ConstantProgram(value uint64, bits uint8, add bool) *ir.Program {
	ops := []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpConst, Bits: bits, Imm: value}}
	v := 1
	if bits < 64 {
		ops = append(ops, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
		v = len(ops) - 1
	}
	if add {
		ops = append(ops, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: v})
		v = len(ops) - 1
	}
	return &ir.Program{Instructions: ops, Result: v}
}

// TestARM64WordMovNListing checks that arm64 builds a 32-bit constant with
// an all-ones half (nyancc's return -1 of an int) with one W-form MOVN at
// both tiers, and the others as before.
func TestARM64WordMovNListing(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, c := range arm64WordMovNValues {
			bits := uint8(32)
			if c.value>>32 != 0 {
				bits = 64
			}
			l, err := lowerListing(arm64ConstantProgram(c.value, bits, false), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			var want string
			pc := 0
			for _, line := range strings.Split(c.want+"\nret", "\n") {
				want += fmt.Sprintf("%04x  %s\n", pc, line)
				pc += 4
			}
			if l != want {
				t.Errorf("tier %v, %#x:\n%s\nwant\n%s", tier, c.value, l, want)
			}
		}
	}
}
