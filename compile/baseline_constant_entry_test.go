package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
)

// constantEntryJoin builds nyancc's lowering of
//
//	int b1(int c) { int r = 0; if (c) r = 1; return r; }
//
// The first edge into the join, the branch that skips the Set, has r's
// constant initializer as its content, in no register.
func constantEntryJoin(b *n.Builder) {
	c := b.Var(b.ParamBits(32))
	r := b.Var(b.ConstBits(32, 0))
	b.Set(r, b.ConstBits(32, 0))
	join := b.NewLabel()
	b.Branch(b.IsZero(b.Get(c)), join)
	b.Set(r, b.ConstBits(32, 1))
	b.Jump(join)
	b.Bind(join)
	b.Return(b.Get(r))
}

// TestBaselineConstantEntryListing checks on arm64, at both tiers, that a
// Var part whose content is a constant on the first edge into a join
// enters the join in a free register: each edge materializes its constant
// there, and the join reads it, instead of each edge storing to the
// part's home and the join loading it (main had a frame, two stores and a
// load).
func TestBaselineConstantEntryListing(t *testing.T) {
	want := strings.Join([]string{
		"0000  ubfm X0, X0, #0, #31",
		"0004  movz X1, #0x0",
		"0008  cbz W0, 0x10",
		"000c  movz X1, #0x1",
		"0010  mov X0, X1",
		"0014  ret",
	}, "\n") + "\n"
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		if got := nyanccBodyListing(t, "arm64", tier, constantEntryJoin); got != want {
			t.Errorf("tier %v:\n%s\nwant:\n%s", tier, got, want)
		}
	}
}
