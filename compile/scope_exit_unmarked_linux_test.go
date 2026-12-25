//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestUnmarkedScopeExitsRun runs functions with exits and no scope markers,
// lowered from a Program and from a Stream, at both tiers.
func TestUnmarkedScopeExitsRun(t *testing.T) {
	f := compile.Func{ABI: abi.C}
	exits := map[string][2][]ir.ScopeExit{
		"one":    {{{ID: 1, Enter: 0, Position: 2, Exports: []int{1}}}, nil},
		"nested": {{{ID: 2, Parent: 1, Enter: 1, Position: 2, Exports: []int{1}}}, {{ID: 1, Enter: 0, Position: 3, Exports: []int{2}}}},
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for name, x := range exits {
			segs := unmarkedSegments(x[0], x[1])
			var p ir.Program
			p.Result = -1
			p.Control = &ir.Control{Labels: []bool{true, true}, LabelScopes: []int{0, 0}, Params: []int{0, 0}, ParamBits: make([][]uint8, 2), ParamTypes: make([][]ir.Type, 2)}
			for i, seg := range segs {
				p.Instructions = append(p.Instructions, seg.Code...)
				p.ScopeExits = append(p.ScopeExits, seg.ScopeExits...)
				p.Control.Steps = append(p.Control.Steps, ir.ControlStep{IsLabel: true, Label: 1 - i}, seg.Step)
			}
			// The first segment jumps to label 0, bound to the second.
			p.Control.Steps[0].Label, p.Control.Steps[2].Label = 1, 0
			u, err := compile.Lower(target, &p, f)
			if err != nil {
				t.Fatalf("tier %v %s: Lower: %v", tier, name, err)
			}
			if got := callWords(t, u, nil); got != 42 {
				t.Errorf("tier %v %s: Lower result %d", tier, name, got)
			}
			for _, check := range []bool{false, true} {
				s, err := compile.NewStream(target, compile.Func{ABI: abi.C, CheckSegments: check})
				if err != nil {
					t.Fatal(err)
				}
				for i := range segs {
					seg := copySegment(&segs[i])
					if err := s.Segment(&seg); err != nil {
						t.Fatalf("tier %v %s check=%v: %v", tier, name, check, err)
					}
				}
				u, err := s.Unit()
				if err != nil {
					t.Fatalf("tier %v %s check=%v: %v", tier, name, check, err)
				}
				if got := callWords(t, u, nil); got != 42 {
					t.Errorf("tier %v %s check=%v: Stream result %d", tier, name, check, got)
				}
			}
		}
	}
}
