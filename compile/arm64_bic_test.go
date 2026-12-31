package compile_test

import (
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// arm64BicProgram returns a & (b ^ ones) for its parameters a and b of the
// given width, zero-extended to 64 bits, where ones is all ones in that
// width. swap writes the XOR and the AND with their operands the other way
// round; keep also stores b ^ ones through its third parameter; a nonzero
// constant replaces a.
func arm64BicProgram(bits uint8, swap, keep bool, constant uint64) *ir.Program {
	ones := ^uint64(0)
	if bits < 64 {
		ones = 1<<bits - 1
	}
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Bits: bits, Imm: ones},
	}
	a := 0
	if constant != 0 {
		ops = append(ops, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: constant})
		a = len(ops) - 1
	}
	at := func(in ir.Instruction) int { ops = append(ops, in); return len(ops) - 1 }
	x := at(ir.Instruction{Op: ir.OpXor, Bits: bits, A: 1, B: 3})
	and := ir.Instruction{Op: ir.OpAnd, Bits: bits, A: a, B: x}
	if swap {
		ops[x].A, ops[x].B = 3, 1
		and.A, and.B = x, a
	}
	result := at(and)
	if bits < 64 {
		result = at(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
	}
	if keep {
		o := map[uint8]ir.Opcode{8: ir.OpStore8, 16: ir.OpStore16, 32: ir.OpStore32, 64: ir.OpStore64}[bits]
		at(ir.Instruction{Op: o, Bits: bits, A: 2, B: x})
	}
	return &ir.Program{Instructions: ops, Result: result}
}

// TestARM64BicListing checks that arm64 lowers an AND of an XOR with all
// ones as one BIC at both tiers, in either operand order and at every
// width, with neither the XOR nor its constant left when nothing else reads
// them; that a stored XOR stays for its store; and that an AND with a
// constant it can encode as an immediate stays an AND.
func TestARM64BicListing(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		lower := func(p *ir.Program) string {
			l, err := lowerListing(p, compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
		for _, swap := range []bool{false, true} {
			if l, want := lower(arm64BicProgram(64, swap, false, 0)), "0000  bic X0, X0, X1\n0004  ret\n"; l != want {
				t.Errorf("tier %v, swap %v:\n%s\nwant\n%s", tier, swap, l, want)
			}
			for _, bits := range []uint8{8, 16, 32} {
				// The parameters' extensions, then one BIC W.
				l := lower(arm64BicProgram(bits, swap, false, 0))
				want := regexp.MustCompile(`^0000  ubfm X0, X0, #0, #\d+\n0004  ubfm X1, X1, #0, #\d+\n0008  bic W0, W0, W1\n000c  ret\n$`)
				if !want.MatchString(l) {
					t.Errorf("tier %v, swap %v, %d bits:\n%s", tier, swap, bits, l)
				}
			}
		}
		for _, bits := range []uint8{32, 64} {
			l := lower(arm64BicProgram(bits, false, true, 0))
			for re, want := range map[string]int{`bic [XW]0, [XW]0, [XW]1`: 1, `(mvn|eor) [XW]\d+, [XW]1`: 1, `str [XW]\d+, \[X2\]`: 1, `and `: 0, `movn `: 0} {
				if got := len(regexp.MustCompile(`(?m)  `+re).FindAllString(l, -1)); got != want {
					t.Errorf("tier %v, %d bits, kept XOR: %d of %s, want %d, in\n%s", tier, bits, got, re, want, l)
				}
			}
			// A constant AND encodes keeps its AND in either order,
			// as an immediate when second. One it does not encode is
			// materialized either way, and BIC reads it.
			for _, c := range []struct {
				swap     bool
				constant uint64
				want     map[string]int
			}{
				{true, 0xf0, map[string]int{`bic `: 0, `and [XW]0, [XW]\d+, #0xf0`: 1, `movz `: 0}},
				{false, 0xf0, map[string]int{`bic `: 0, `and `: 1}},
				{false, 0x12345, map[string]int{`bic [XW]0, [XW]\d+, [XW]1`: 1, `(mvn|eor|and) `: 0}},
				{true, 0x12345, map[string]int{`bic [XW]0, [XW]\d+, [XW]1`: 1, `(mvn|eor|and) `: 0}},
			} {
				l = lower(arm64BicProgram(bits, c.swap, false, c.constant))
				for re, want := range c.want {
					if got := len(regexp.MustCompile(`(?m)  `+re).FindAllString(l, -1)); got != want {
						t.Errorf("tier %v, %d bits, constant %#x, swap %v: %d of %s, want %d, in\n%s", tier, bits, c.constant, c.swap, got, re, want, l)
					}
				}
			}
		}
	}
}

// TestARM64BicSSA checks that the SSA pipeline, the optimized tier's
// fallback, selects BIC through CanAndNot at 32 and 64 bits.
func TestARM64BicSSA(t *testing.T) {
	compile.WithSSAPipeline(t)
	for _, bits := range []uint8{32, 64} {
		l, err := lowerListing(arm64BicProgram(bits, true, false, 0), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`(?m)  bic [XW]\d+, [XW]\d+, [XW]\d+$`).MatchString(l) || regexp.MustCompile(`  (eor|mvn|and|movn) `).MatchString(l) {
			t.Errorf("%d bits:\n%s", bits, l)
		}
	}
}
