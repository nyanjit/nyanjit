package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// narrowStoreProgram stores, through its first parameter p, narrowings and
// sign extensions of d = a - b (its 32-bit parameters a and b) and of its
// 64-bit parameter x, in each store width, native and big-endian. It
// returns e, the low byte of a + b, which it also stores.
func narrowStoreProgram() *ir.Program {
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpSub, Bits: 32, A: 1, B: 2},
	}
	const p, x, d = 0, 3, 4
	at := func(in ir.Instruction) int { ops = append(ops, in); return len(ops) - 1 }
	offset := func(disp uint64) int {
		if disp == 0 {
			return p
		}
		return at(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: at(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: disp})})
	}
	cast := func(bits uint8, v int) int { return at(ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: v}) }
	sext := func(bits uint8, from uint64, v int) int {
		return at(ir.Instruction{Op: ir.OpSignExtend, Bits: bits, A: v, Imm: from})
	}
	store := func(o ir.Opcode, bits uint8, disp uint64, v int, order ir.ByteOrder) {
		at(ir.Instruction{Op: o, Bits: bits, A: offset(disp), B: v, ByteOrder: order})
	}
	// The narrowings the stores make redundant: nyancc's *p = a - b, and
	// the 16- and 32-bit forms.
	store(ir.OpStore8, 8, 0, cast(8, d), 0)
	store(ir.OpStore16, 16, 2, cast(16, d), 0)
	store(ir.OpStore32, 32, 4, cast(32, x), 0)
	// A sign extension from the store's width or more, and a chain.
	store(ir.OpStore8, 8, 8, sext(32, 8, d), 0)
	store(ir.OpStore16, 16, 10, cast(16, sext(64, 32, d)), 0)
	// Narrower than the store: the extension from 8 bits and the 8-bit
	// cast under STRH, and the 4-bit mask under STRB, stay.
	store(ir.OpStore16, 16, 12, sext(16, 8, d), 0)
	store(ir.OpStore16, 16, 14, cast(16, cast(8, d)), 0)
	store(ir.OpStore8, 8, 28, at(ir.Instruction{Op: ir.OpAnd, Bits: 32, A: d, B: at(ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 0xf})}), 0)
	// Big-endian stores read only their low bits too.
	store(ir.OpStore16, 16, 16, cast(16, d), ir.ByteOrderBigEndian)
	store(ir.OpStore32, 32, 20, cast(32, x), ir.ByteOrderBigEndian)
	// A narrowing with another use: the store reads a + b, the result
	// its low byte.
	e := cast(8, at(ir.Instruction{Op: ir.OpAdd, Bits: 32, A: 1, B: 2}))
	store(ir.OpStore8, 8, 24, e, 0)
	return &ir.Program{Instructions: ops, Result: cast(64, e)}
}

// TestARM64NarrowStoreListing checks that an 8-, 16- or 32-bit store on
// arm64 reads the value from before a narrowing or sign extension that keeps
// at least its width, at both tiers, and that narrowings below the store's
// width, and those another reader needs, stay.
func TestARM64NarrowStoreListing(t *testing.T) {
	skipForcedSSA(t)
	t.Run("nyancc", func(t *testing.T) {
		// void narrow(unsigned char *p, unsigned a, unsigned b) { *p = a - b; }
		p := &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 32},
			{Op: ir.OpSub, Bits: 32, A: 1, B: 2},
			{Op: ir.OpCastUnsigned, Bits: 8, A: 3},
			{Op: ir.OpStore8, Bits: 8, A: 0, B: 4},
			{Op: ir.OpConst, Bits: 64},
		}, Result: 6}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			l, err := lowerListing(p, compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			if want := "0000  sub W1, W1, W2\n0004  strb W1, [X0]\n0008  movz X0, #0x0\n000c  ret\n"; l != want {
				t.Errorf("tier %v:\n%s\nwant\n%s", tier, l, want)
			}
		}
	})
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		l, err := lowerListing(narrowStoreProgram(), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		count := func(re string) int { return len(regexp.MustCompile(`(?m)  `+re+`$`).FindAllString(l, -1)) }
		sub := regexp.MustCompile(`(?m)  sub W(\d+), W1, W2$`).FindStringSubmatch(l)
		if sub == nil {
			t.Fatalf("tier %v: no sub in\n%s", tier, l)
		}
		d := sub[1]
		for _, c := range []struct {
			re   string
			want int
		}{
			// The kept narrowings: e for the result, the 8-bit cast
			// and the extension from 8 bits (masked to 16) under
			// STRH, and the 4-bit mask under STRB.
			{`ubfm X\d+, X\d+, #0, #7`, 2},
			{`sbfm X\d+, X\d+, #0, #7`, 1},
			{`ubfm X\d+, X\d+, #0, #15`, 1},
			{`and W\d+, W` + d + `, #0xf`, 1},
			// Gone: the other narrowings and extensions; the stores
			// read d and x (W3) themselves.
			{`ubfm X\d+, X\d+, #0, #31`, 0},
			{`sbfm X\d+, X\d+, #0, #31`, 0},
			{`mov W\d+, W\d+`, 0},
			{`strb W` + d + `, \[X0\]`, 1},
			{`strh W` + d + `, \[X0, #2\]`, 1},
			{`str W3, \[X0, #4\]`, 1},
			{`strb W` + d + `, \[X0, #8\]`, 1},
			{`strh W` + d + `, \[X0, #10\]`, 1},
			// The big-endian stores' bytes come from d and x.
			{`lsr X17, X` + d + `, #8`, 1},
			{`strb W` + d + `, \[X16\]`, 1},
			{`lsr X17, X3, #24`, 1},
			{`strb W3, \[X16\]`, 1},
			// The store of e reads a + b, the result its low byte.
			{`strb W1, \[X0, #24\]`, 1},
		} {
			if got := count(c.re); got != c.want {
				t.Errorf("tier %v: %d of %s, want %d, in\n%s", tier, got, c.re, c.want, l)
			}
		}
		if strings.Contains(l, "uxt") || strings.Contains(l, "sxt") {
			t.Errorf("tier %v: an extension alias in\n%s", tier, l)
		}
	}
}
