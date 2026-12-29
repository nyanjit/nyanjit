package integration

import (
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// A Switch of exactly ir.MaxPredicateNodes cases is within the budget on
// both tiers.
func TestSwitchAtPredicateLimit(t *testing.T) {
	b := nyanjit.NewBuilder()
	switchOverSameLabel(b, ir.MaxPredicateNodes, false)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(target, program, compile.Func{}); err != nil {
			t.Errorf("tier %d: %v", tier, err)
		}
		bound := nyanjit.NewBuilderFor(target, compile.Func{})
		switchOverSameLabel(bound, ir.MaxPredicateNodes, false)
		if _, err := bound.Lower(); err != nil {
			t.Errorf("tier %d bound: %v", tier, err)
		}
	}
}

// switchOverSameLabel switches over n cases that all continue at one label;
// branch adds a one-node predicate before it.
func switchOverSameLabel(b *nyanjit.Builder, n int, branch bool) {
	x := b.Param()
	l := b.NewLabel()
	if branch {
		b.Branch(b.IsZero(x), l)
	}
	list := make([]nyanjit.Label, n)
	for i := range list {
		list[i] = l
	}
	b.Switch(x, list, l)
	b.Bind(l)
	b.Return(x)
}
