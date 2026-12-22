package compile_test

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// unmarkedSegments computes 40+2 in two segments. Each exit list is that
// segment's ScopeExits; the second segment's code comes first when given.
func unmarkedSegments(first, second []ir.ScopeExit, code ...ir.Instruction) []ir.Segment {
	k := func(v uint64) ir.Instruction { return ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v} }
	tail := append(code, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: 1})
	return []ir.Segment{
		{Code: []ir.Instruction{k(40), k(2)}, ScopeExits: first,
			Step: ir.ControlStep{Term: ir.TermJump, End: 2, LeaveEnd: len(first), To: 0, Other: -1, Result: -1}},
		{Base: 2, Labels: []ir.Label{0}, Code: tail, ScopeExits: second,
			Step: ir.ControlStep{Term: ir.TermReturn, Start: 2, End: 2 + len(tail), LeaveStart: len(first), LeaveEnd: len(first) + len(second), Result: 1 + len(tail), Other: -1}},
	}
}

// TestUnmarkedScopeExits checks that both tiers and every Stream accept the
// exits Seal accepts without OpScopeEnter and OpScopeLeave, and that a
// checked Stream rejects what Seal rejects.
func TestUnmarkedScopeExits(t *testing.T) {
	f := compile.Func{ABI: abi.C}
	valid := unmarkedSegments([]ir.ScopeExit{{ID: 1, Enter: 0, Position: 2, Exports: []int{1}}}, nil)
	nested := unmarkedSegments([]ir.ScopeExit{{ID: 2, Parent: 1, Enter: 1, Position: 2}}, []ir.ScopeExit{{ID: 1, Enter: 0, Position: 3}})
	// No Var belongs to an unmarked scope, not even a capture never read.
	capture := unmarkedSegments([]ir.ScopeExit{{ID: 1, Enter: 1, Position: 2}}, nil)
	capture[0].Variables = []ir.Variable{{Type: ir.Scalar(64), Region: 1, Declaration: 1, Initial: []int{0}, Immutable: true}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, check := range []bool{false, true} {
			for name, segs := range map[string][]ir.Segment{"valid": valid, "nested": nested} {
				if err := checkedStream(target, f, segs, check); err != nil {
					t.Errorf("tier %v check=%v %s: %v", tier, check, name, err)
				}
			}
		}
		// The engine still needs a positive ID and no mark.
		for name, segs := range map[string][]ir.Segment{
			"repeated": unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2}, {ID: 1, Position: 2}}, nil),
			"marked":   unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2, AsyncSafe: true}}, nil),
			"empty":    unmarkedSegments([]ir.ScopeExit{{ID: 1, Enter: 1, Position: 1}}, nil),
		} {
			if err := checkedStream(target, f, segs, false); !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("tier %v unchecked %s: %v", tier, name, err)
			}
		}
	}
	baseline, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		segs  []ir.Segment
		valid bool
	}{
		{"valid", valid, true},
		{"parent after child", nested, true},
		{"not nested", unmarkedSegments([]ir.ScopeExit{{ID: 2, Parent: 1, Enter: 0, Position: 2}}, []ir.ScopeExit{{ID: 1, Enter: 1, Position: 3}}), false},
		{"empty", unmarkedSegments([]ir.ScopeExit{{ID: 1, Enter: 1, Position: 1}}, nil), false},
		{"capture", capture, false},
		{"missing parent", unmarkedSegments([]ir.ScopeExit{{ID: 2, Parent: 1, Enter: 0, Position: 2}}, nil), false},
		{"repeated in a segment", unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2}, {ID: 1, Position: 2}}, nil), false},
		{"repeated across segments", unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2}}, []ir.ScopeExit{{ID: 1, Enter: 2, Position: 3}}), false},
		{"AsyncSafe", unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2, AsyncSafe: true}}, nil), false},
		{"entered later", unmarkedSegments([]ir.ScopeExit{{ID: 1, Position: 2}}, nil, ir.Instruction{Op: ir.OpScopeEnter, Imm: 1}, ir.Instruction{Op: ir.OpScopeLeave, Imm: 1}), false},
		{"at its segment's start", unmarkedSegments(nil, []ir.ScopeExit{{ID: 1, Position: 2}}), false},
	} {
		sealed := compile.SealSegmentsAt(copySegments(tc.segs), 64)
		if tc.valid != (sealed == nil) {
			t.Errorf("%s: Seal %v, want valid=%v", tc.name, sealed, tc.valid)
		}
		if err := checkAgainstSeal(baseline, f, tc.segs); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
