package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

// The header reads part 1 every iteration. Block 2, inside the layout
// interval but unable to reach the backedge,
// reads the pinned part 0 only on exit.
func TestLoopPinExitPath(t *testing.T) {
	e := baselineEngine{
		target: &resolvedTarget{spec: TargetSpec{Tier: TierOptimized}},
		archID: archARM64,
		blocks: []bBlock{
			{reach: true, term: ir.TermJump, to: 1},
			{reach: true, depth: 1, term: ir.TermBranch, to: 2, other: 3, end: 1},
			{reach: true, depth: 1, term: ir.TermJump, to: 4, first: 1, end: 2},
			{reach: true, depth: 1, term: ir.TermJump, to: 1, first: 2, end: 2},
			{reach: true, first: 2, end: 2},
		},
		recs:    []bRec{{op: ir.OpGet, x: 1}, {op: ir.OpGet, x: 0}},
		vars:    []bVar{{part: 0, bits: 64}, {part: 1, bits: 64}},
		partVar: []int32{0, 1},
	}
	a := &e.alloc
	a.preds = []int32{0, 3, 1, 1, 2}
	a.predStart = []int32{0, 0, 2, 3, 4, 5}
	a.pinReg = []int8{19, noReg}
	a.fpVotes = []int32{0, 0}
	a.pwords = 1
	a.partIn = []uint64{3, 3, 1, 3, 0}
	a.spanLo = []int32{0, 0}
	a.spanHi = []int32{3, 3}
	for _, tc := range []struct {
		name   string
		arch   uint8
		tier   Tier
		harden bool
		want   int8
	}{
		{"optimized", archARM64, TierOptimized, false, 19},
		{"baseline", archARM64, TierBaseline, false, noReg},
		{"hardened", archARM64, TierOptimized, true, noReg},
		{"amd64", archAMD64, TierOptimized, false, noReg},
		{"reuse", archARM64, TierOptimized, false, 19},
	} {
		e.archID, e.target.spec.Tier, e.options.Harden = tc.arch, tc.tier, tc.harden
		e.loopPins([]int8{19}, 1)
		for b := range int32(len(e.blocks)) {
			want := int8(noReg)
			if b >= 1 && b <= 3 {
				want = tc.want
			}
			if got := e.pinAt(1, b); got != want {
				t.Errorf("%s: part 1 in block %d pinned to %d, want %d", tc.name, b, got, want)
			}
		}
	}
}

func TestLoopPinLiveTransfers(t *testing.T) {
	var e baselineEngine
	e.alloc.pwords = 1
	e.alloc.partIn = []uint64{1, 2, 0}
	var edges loopPinEdges
	edges.add(0, 1)
	edges.add(1, 0)
	edges.add(2, 2)
	for p, want := range []uint32{8, 1, 0} {
		if got := e.loopPinCost(&edges, int32(p)); got != want {
			t.Errorf("part %d transfer cost %d, want %d", p, got, want)
		}
	}
	for edges.n < len(edges.targets) {
		edges.add(2, 0)
	}
	edges.add(2, 1)
	if got := e.loopPinCost(&edges, 2); got != 8 {
		t.Errorf("overflow edge cost %d, want 8", got)
	}
}
