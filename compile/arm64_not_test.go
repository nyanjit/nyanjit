package compile_test

import (
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// arm64NotProgram returns x ^ ones for its parameter x of the given width,
// zero-extended to 64 bits, where ones is all ones in that width; with
// store, it also stores ones through its second parameter.
func arm64NotProgram(bits uint8, store bool) *ir.Program {
	ones := ^uint64(0)
	if bits < 64 {
		ones = 1<<bits - 1
	}
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpConst, Bits: bits, Imm: ones},
		{Op: ir.OpXor, Bits: bits, A: 0, B: 2},
	}
	result := 3
	if bits < 64 {
		ops = append(ops, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 3})
		result = 4
	}
	if store {
		o := map[uint8]ir.Opcode{8: ir.OpStore8, 16: ir.OpStore16, 32: ir.OpStore32, 64: ir.OpStore64}[bits]
		ops = append(ops, ir.Instruction{Op: o, Bits: bits, A: 1, B: 2})
	}
	return &ir.Program{Instructions: ops, Result: result}
}

// TestARM64NotListing checks that a 64-bit XOR with all ones is one MVN at
// both tiers, with no all-ones constant materialized unless something else
// reads it, and that narrower ones keep their EOR immediate.
func TestARM64NotListing(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, c := range []struct {
			bits  uint8
			store bool
			want  string
		}{
			{64, false, "0000  mvn X0, X0\n0004  ret\n"},
			{32, false, "0000  ubfm X0, X0, #0, #31\n0004  eor X0, X0, #0xffffffff\n0008  ret\n"},
			{8, false, "0000  ubfm X0, X0, #0, #7\n0004  eor W0, W0, #0xff\n0008  ret\n"},
		} {
			l, err := lowerListing(arm64NotProgram(c.bits, c.store), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			if l != c.want {
				t.Errorf("tier %v, %d bits:\n%s\nwant\n%s", tier, c.bits, l, c.want)
			}
		}
		// The store reads all ones from a register; the XOR still does
		// not.
		l, err := lowerListing(arm64NotProgram(64, true), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		for re, want := range map[string]int{`movn X\d+, #0x0`: 1, `mvn X0, X0`: 1, `str X\d+, \[X1\]`: 1, `eor `: 0} {
			if got := len(regexp.MustCompile(`(?m)  `+re).FindAllString(l, -1)); got != want {
				t.Errorf("tier %v, store: %d of %s, want %d, in\n%s", tier, got, re, want, l)
			}
		}
	}
}

// TestARM64NotSSA checks that the SSA pipeline, the optimized tier's
// fallback, takes MVN for a 64-bit XOR with all ones (CanBinaryImmediate).
func TestARM64NotSSA(t *testing.T) {
	compile.WithSSAPipeline(t)
	l, err := lowerListing(arm64NotProgram(64, false), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)  mvn X\d+, X0$`).MatchString(l) || regexp.MustCompile(`  (eor|movn) `).MatchString(l) {
		t.Errorf("listing:\n%s", l)
	}
}
