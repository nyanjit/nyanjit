package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// zeroStoreProgram stores zero through its first parameter p in each width
// and address form arm64 has, with its second parameter i as the index; a
// 64-bit widening of a 32-bit zero; a big-endian zero; 5; and zero at
// address 0 when its third parameter is nonzero. It returns 0.
func zeroStoreProgram() *ir.Program {
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Bits: 64}, {Op: ir.OpConst, Bits: 32}, {Op: ir.OpConst, Bits: 16}, {Op: ir.OpConst, Bits: 8},
	}
	const z64, z32, z16, z8 = 3, 4, 5, 6
	at := func(in ir.Instruction) int { ops = append(ops, in); return len(ops) - 1 }
	offset := func(disp uint64) int {
		return at(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: at(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: disp})})
	}
	scaled := func(scale uint64) int {
		return at(ir.Instruction{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: scale})
	}
	// Immediate offsets: STR X, STR W, STRH, STRB and STUR X.
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: 0, B: z64})
	at(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: offset(8), B: z32})
	at(ir.Instruction{Op: ir.OpStore16, Bits: 16, A: offset(12), B: z16})
	at(ir.Instruction{Op: ir.OpStore8, Bits: 8, A: offset(14), B: z8})
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: offset(17), B: z64})
	// Register offsets at p + i*size, then p + i.
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: scaled(8), B: z64})
	at(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: scaled(4), B: z32})
	at(ir.Instruction{Op: ir.OpStore16, Bits: 16, A: scaled(2), B: z16})
	at(ir.Instruction{Op: ir.OpStore8, Bits: 8, A: at(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: 1}), B: z8})
	// A 32-bit zero widened to 64 bits, at p+48.
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: offset(48), B: at(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: z32})})
	// Big-endian zeros at p+56 and p+64.
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: offset(56), B: z64, ByteOrder: ir.ByteOrderBigEndian})
	at(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: offset(64), B: z32, ByteOrder: ir.ByteOrderBigEndian})
	// Release stores of zero at p+72 and p+80.
	at(ir.Instruction{Op: ir.OpAtomicStore, Bits: 64, A: offset(72), B: z64, Imm: uint64(ir.MemoryOrderRelease)})
	at(ir.Instruction{Op: ir.OpAtomicStore, Bits: 32, A: offset(80), B: z32, Imm: uint64(ir.MemoryOrderRelease)})
	// Not a zero: 5 at p+40.
	at(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: offset(40), B: at(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 5})})
	return &ir.Program{Instructions: ops, Result: z64}
}

// TestARM64ZeroStoreListing checks that arm64 stores a constant zero from
// XZR or WZR, register 31 in the data field, in every store form at both
// tiers, with no zero materialized for it, while a nonzero constant and a
// zero address still take a register: register 31 is SP as a base.
func TestARM64ZeroStoreListing(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		l, err := lowerListing(zeroStoreProgram(), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			`str XZR, \[X0\]`, `str WZR, \[X0, #8\]`, `strh WZR, \[X0, #12\]`, `strb WZR, \[X0, #14\]`,
			`stur XZR, \[X0, #17\]`, `strb WZR, \[X0, X1\]`, `str XZR, \[X0, #48\]`, `str X\d+, \[X0, #40\]`,
			`stlr XZR, \[X\d+\]`, `stlr WZR, \[X\d+\]`,
		}
		if tier == compile.TierOptimized {
			want = append(want, `str XZR, \[X0, X1, lsl #3\]`, `str WZR, \[X0, X1, lsl #2\]`, `strh WZR, \[X0, X1, lsl #1\]`)
		} else {
			want = append(want, `str XZR, \[X\d+\]`, `str WZR, \[X\d+\]`, `strh WZR, \[X\d+\]`)
		}
		for _, w := range want {
			if !regexp.MustCompile(`(?m)  ` + w + `$`).MatchString(l) {
				t.Errorf("tier %v: no %s in\n%s", tier, w, l)
			}
		}
		// The result, and the big-endian stores' zero in a register.
		if n := len(regexp.MustCompile(`movz X\d+, #0x0\n`).FindAllString(l, -1)); n > 3 {
			t.Errorf("tier %v: %d zeros materialized, want at most 3, in\n%s", tier, n, l)
		}
		if strings.Contains(l, "ZR, [X0, #40]") || strings.Contains(l, "[SP") || strings.Contains(l, "[XZR") {
			t.Errorf("tier %v: register 31 for 5 or as a base in\n%s", tier, l)
		}
	}
}

// zeroAddressProgram stores 0 at address 0 when its parameter is nonzero.
func zeroAddressProgram() *ir.Program {
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpConst, Bits: 64},
		{Op: ir.OpStore64, Bits: 64, A: 1, B: 1},
		{Op: ir.OpStore8, Bits: 8, A: 1, B: 0},
	}, Result: 1}
}

// TestARM64ZeroStoreAddress checks that a zero address, though its store's
// data folds, is a register: register 31 as the base would be SP.
func TestARM64ZeroStoreAddress(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		l, err := lowerListing(zeroAddressProgram(), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`str XZR, \[X\d+\]`).MatchString(l) || !regexp.MustCompile(`strb W0, \[X\d+\]`).MatchString(l) || strings.Contains(l, "[SP") {
			t.Errorf("tier %v: want STR XZR and STRB W0 at a register holding 0 in\n%s", tier, l)
		}
	}
}
