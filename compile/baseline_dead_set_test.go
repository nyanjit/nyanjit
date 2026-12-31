package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// deadSetDepth builds nyancc's lowering of
//
//	struct n { struct n *parent; };
//	#define READ(p) ({ typeof(p) v = *(volatile typeof(p) *)&(p); v; })
//	unsigned long depth(struct n *from, struct n *to) {
//		unsigned long d = 0;
//		while (READ(to->parent) && to != from) { d++; to = READ(to->parent); }
//		return d;
//	}
//
// Each READ sets its local v and then a temporary to v; nothing reads v
// after, so the Set of v, pinned in the loop, is dead in its block.
func deadSetDepth(b *n.Builder) {
	from, to := b.Var(b.Param()), b.Var(b.Param())
	d := b.Var(b.Const(0))
	v1, v2, t1, t2 := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Set(d, b.Const(0))
	top, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Jump(top)
	b.Bind(top)
	b.Set(v1, b.Load64(b.Get(to)))
	b.Set(t1, b.Get(v1))
	b.Branch(b.IsZero(b.Get(t1)), done)
	b.Branch(b.Compare(b.Get(to), ir.BranchEqual, b.Get(from)), done)
	b.Jump(body)
	b.Bind(body)
	b.Set(d, b.Add(b.Get(d), b.Const(1)))
	b.Set(v2, b.Load64(b.Get(to)))
	b.Set(t2, b.Get(v2))
	b.Set(to, b.Get(t2))
	b.Jump(top)
	b.Bind(done)
	b.Return(b.Get(d))
}

// TestBaselineDeadSetListing checks on arm64, at both tiers, that a Set of
// a pinned Var part that nothing reads is dead outside the entry block too:
// neither load is copied into the pinned register of the READ's v (main
// had mov X11, X13 and mov X10, X12).
func TestBaselineDeadSetListing(t *testing.T) {
	want := strings.Join([]string{
		"0000  mov X9, X0",
		"0004  mov X15, X1",
		"0008  movz X14, #0x0",
		"000c  .byte 1f 20 03 d5",
		"0010  ldr X13, [X15]",
		"0014  cbz X13, 0x30",
		"0018  cmp X15, X9",
		"001c  b.eq 0x30",
		"0020  add X14, X14, #1",
		"0024  ldr X12, [X15]",
		"0028  mov X15, X12",
		"002c  b 0x10",
		"0030  mov X0, X14",
		"0034  ret",
	}, "\n") + "\n"
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		if got := nyanccBodyListing(t, "arm64", tier, deadSetDepth); got != want {
			t.Errorf("tier %v:\n%s\nwant:\n%s", tier, got, want)
		}
	}
}
