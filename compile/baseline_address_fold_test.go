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

// TestBaselineAddressFoldListing checks that on arm64 the baseline folds
// each single-use address into its access: 20 accesses address a base plus
// a displacement or an index, and only the displacement beyond every form
// (40000) keeps its add.
func TestBaselineAddressFoldListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, addressFoldProgram(t), compile.Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	folded := regexp.MustCompile(`\s(ldu?r[bh]?|stu?r[bh]?) [XW]\d+, \[X\d+, (#-?\d+|X\d+)\]$`)
	n := 0
	for _, line := range strings.Split(listing, "\n") {
		if folded.MatchString(line) {
			n++
		}
	}
	if n != 20 {
		t.Errorf("%d folded accesses, want 20:\n%s", n, listing)
	}
}
