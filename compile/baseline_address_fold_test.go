package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// addressFoldProgram loads and stores at base+constant and base+index
// addresses of every width, with displacements that fit the scaled, the
// unscaled and neither form, and returns a mix of the loaded values.
func addressFoldProgram(t *testing.T) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	p, i := b.Param(), b.Param()
	at := func(base nyanjit.Value, disp int64) nyanjit.Value { return b.Add(base, b.Const(uint64(disp))) }
	wide := func(v nyanjit.Value) nyanjit.Value { return b.CastUnsigned(v, 64) }
	x := b.Load64(at(p, 8))
	x = b.Xor(x, wide(b.Load32(at(p, 20))))
	x = b.Xor(x, wide(b.Load16(at(p, 6))))
	x = b.Xor(x, wide(b.Load8(at(p, 3))))
	mid := at(p, 64)
	x = b.Xor(x, b.Load64(at(mid, -8)))
	x = b.Xor(x, wide(b.Load32(at(mid, -3))))
	x = b.Xor(x, b.Load64(at(p, 4096)))
	x = b.Xor(x, b.Load64(at(p, 40000)))
	i8 := b.ShiftLeft(i, 3)
	x = b.Xor(x, b.Load64(b.Add(p, i8)))
	x = b.Xor(x, wide(b.Load32(b.Add(p, i))))
	x = b.Xor(x, wide(b.Load8(b.Add(p, i))))
	out := at(p, 48000)
	x32, x16, x8, x1, w := b.CastUnsigned(x, 32), b.CastUnsigned(x, 16), b.CastUnsigned(x, 8), b.Add(x, b.Const(1)), b.Load32(at(p, 12))
	b.Store64(at(out, 8), x)
	b.Store32(at(out, 20), x32)
	b.Store16(at(out, 26), x16)
	b.Store8(at(out, 29), x8)
	b.Store64(at(out, -16), x)
	b.Store64(b.Add(out, i8), x1)
	b.Store32(b.Add(out, i), w)
	b.Store8(b.Add(out, i), x8)
	b.Return(b.Xor(x, b.Load64(at(out, 8))))
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// scaledFoldProgram loads and stores at OpAddScaled addresses, which wao
// builds for every access: by 1 with an index or a constant, which fold,
// and by 8, or read twice, or not just before the access, which do not.
func scaledFoldProgram() *ir.Program {
	return &ir.Program{Arity: 2, Result: 19, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 1},
		{Op: ir.OpLoad64, Bits: 64, A: 2},
		{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 1},
		{Op: ir.OpLoad32, Bits: 32, A: 4},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 5},
		{Op: ir.OpXor, Bits: 64, A: 3, B: 6},
		{Op: ir.OpConst, Bits: 64, Imm: 24}, {Op: ir.OpAddScaled, Bits: 64, A: 0, B: 8, Imm: 1},
		{Op: ir.OpLoad16, Bits: 16, A: 9},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 10},
		{Op: ir.OpXor, Bits: 64, A: 7, B: 11},
		{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 8},
		{Op: ir.OpLoad64, Bits: 64, A: 13},
		{Op: ir.OpXor, Bits: 64, A: 12, B: 14},
		{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 1},
		{Op: ir.OpLoad8, Bits: 8, A: 16},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 17},
		{Op: ir.OpXor, Bits: 64, A: 15, B: 18},
		{Op: ir.OpConst, Bits: 64, Imm: 4000}, {Op: ir.OpAddScaled, Bits: 64, A: 0, B: 20, Imm: 1},
		{Op: ir.OpStore64, Bits: 64, A: 21, B: 19},
		{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 1},
		{Op: ir.OpStore32, Bits: 32, A: 23, B: 5},
		{Op: ir.OpStore8, Bits: 8, A: 16, B: 17},
	}}
}

// TestBaselineAddressFoldListing checks that the baseline folds each
// single-use address into its access. Of the 21 accesses, the ones whose
// displacement the target cannot encode keep their add: on arm64 40000, on
// loong64 4096 and 40000 (a signed 12-bit field). Of scaledFoldProgram's
// eight accesses, five fold, and on loong64 the store at 4000 does not. The
// pattern's groups capture the base register; the stack pointer's accesses
// are the frame's.
func TestBaselineAddressFoldListing(t *testing.T) {
	for _, c := range []struct {
		arch, sp     string
		folded       *regexp.Regexp
		want, scaled int
	}{
		{"arm64", "SP", regexp.MustCompile(`\s(?:ldu?r[bh]?|stu?r[bh]?) [XW]\d+, \[(\w+), (?:#-?\d+|X\d+)\]$`), 20, 5},
		{"amd64", "RSP", regexp.MustCompile(`\s(?:mov|movzx) .*ptr \[(\w+) (?:[+-] [1-9]\d*|\+ \w+\*1)\]`), 21, 5},
		{"loong64", "r3", regexp.MustCompile(`\s(?:ld|st)x?\.[bhwd]u? r\d+, (?:-?[1-9]\d*\((r\d+)\)|(r\d+), r\d+)$`), 19, 4},
	} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
		for _, p := range []struct {
			name    string
			program ir.Input
			want    int
		}{{"addressFoldProgram", addressFoldProgram(t), c.want}, {"scaledFoldProgram", scaledFoldProgram(), c.scaled}} {
			u, err := compile.Lower(target, p.program, f)
			if err != nil {
				t.Fatal(err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, line := range strings.Split(listing, "\n") {
				m := c.folded.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				if base := strings.Join(m[1:], ""); base != c.sp {
					n++
				}
			}
			if n != p.want {
				t.Errorf("%s, %s: %d folded accesses, want %d:\n%s", c.arch, p.name, n, p.want, listing)
			}
		}
	}
}
