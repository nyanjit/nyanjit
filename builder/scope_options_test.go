package builder

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

// asyncScopes builds scope 1 (marked when outer) around scope 2 (marked
// when inner) and returns the exits.
func asyncScopes(t *testing.T, b *Builder, outer, inner bool) {
	t.Helper()
	options := func(mark bool) []ScopeOption {
		if mark {
			return []ScopeOption{AsyncSafe}
		}
		return nil
	}
	x, err := b.Const(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Enter(options(outer)...); err != nil {
		t.Fatal(err)
	}
	if err := b.Enter(options(inner)...); err != nil {
		t.Fatal(err)
	}
	y, _ := b.Add(x, x)
	if err := b.Leave(y); err != nil {
		t.Fatal(err)
	}
	if err := b.Leave(y); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(y); err != nil {
		t.Fatal(err)
	}
}

// TestEnterAsyncSafe checks that Enter(AsyncSafe) marks exactly its
// scope's exit, from a Builder and from a segment Builder.
func TestEnterAsyncSafe(t *testing.T) {
	for _, test := range []struct{ outer, inner bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		b := NewBuilder()
		asyncScopes(t, b, test.outer, test.inner)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		got := map[int]bool{}
		for _, x := range p.ScopeExits() {
			got[x.ID] = x.AsyncSafe
		}
		if got[1] != test.outer || got[2] != test.inner {
			t.Errorf("%+v: exits %v", test, got)
		}

		var exits []ir.ScopeExit
		s := NewSegmentBuilder(func(seg *ir.Segment) error {
			exits = append(exits, seg.ScopeExits...)
			return nil
		})
		asyncScopes(t, s, test.outer, test.inner)
		if err := s.End(); err != nil {
			t.Fatal(err)
		}
		got = map[int]bool{}
		for _, x := range exits {
			got[x.ID] = x.AsyncSafe
		}
		if got[1] != test.outer || got[2] != test.inner {
			t.Errorf("%+v: segment exits %v", test, got)
		}
	}
}

func TestEnterNilOption(t *testing.T) {
	b := NewBuilder()
	if err := b.Enter(nil); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("Enter(nil) = %v, want ErrInvalidFunction", err)
	}
	if err := b.Enter(); err != nil {
		t.Fatalf("Enter after a refused option: %v", err)
	}
}
