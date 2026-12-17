package compile

import (
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// The high part shares X12 with an unrelated, dead Var. Only one
// successor reads it. The low part is read between the two calls,
// then overwritten before it reaches the successor.
func TestColdCallPartMasks(t *testing.T) {
	e := baselineEngine{
		target: &resolvedTarget{spec: TargetSpec{Tier: TierOptimized}}, archID: archARM64,
		blocks:  []bBlock{{reach: true, calls: true, vars: true, end: 4, term: ir.TermBranch, to: 1, other: 2}, {reach: true}, {reach: true}},
		vars:    []bVar{{parts: 1, bits: 64}, {part: 1, parts: 2, bits: 64}},
		partVar: []int32{0, 1, 1},
		recs:    []bRec{{op: ir.OpCallC}, {op: ir.OpGet, x: 1}, {op: ir.OpCallC}, {op: ir.OpSet, x: 1}},
	}
	a := &e.alloc
	a.pinAround = true
	a.pinReg = []int8{12, 13, 12}
	a.pinned = regBit(12) | regBit(13)
	a.partIn = []uint64{0, 2, 4, 0, 0, 0}
	for _, tc := range []struct {
		name          string
		tier          Tier
		harden, fault bool
		words         int
	}{
		{"optimized", TierOptimized, false, false, 1},
		{"liveFirst", TierOptimized, false, false, 1},
		{"baseline", TierBaseline, false, false, 1},
		{"hardened", TierOptimized, true, false, 1},
		{"fault", TierOptimized, false, true, 1},
		{"noLiveness", TierOptimized, false, false, 0},
		{"large", TierOptimized, false, false, 2},
	} {
		e.target.spec.Tier, e.options.Harden, e.fault.any, a.pwords = tc.tier, tc.harden, tc.fault, tc.words
		e.recs[0].c, e.recs[2].c = noValue, noValue
		// Reverse which owner of X12 survives on the second edge.
		a.partIn[2] = 1 << 2
		if tc.name == "liveFirst" {
			a.partIn[2] = 1 << 0
		}
		e.markLiveCallPins(0)
		want := [2]uint32{noValue, noValue}
		if tc.name == "optimized" || tc.name == "liveFirst" {
			want = [2]uint32{1<<12 | 1<<13, 1 << 12}
		}
		if got := [2]uint32{e.recs[0].c, e.recs[2].c}; got != want {
			t.Errorf("%s: live masks %#x, want %#x", tc.name, got, want)
		}
	}
}

// Only v[0] is live as a Var across the call. v[1] supplies the
// argument, v[2] supplies a snapshot used after the call, and the
// result replaces v[3]. The loop makes all four pin candidates.
func TestColdCallPinTransfers(t *testing.T) {
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	b := builder.NewBuilder()
	x := must(b.Param())
	var v [4]builder.Var
	for i := range v {
		a, err := b.Var(must(b.Add(x, must(b.Const(uint64(i+1))))))
		check(err)
		v[i] = a
	}
	head, done, taken := b.NewLabel(), b.NewLabel(), b.NewLabel()
	check(b.Bind(head))
	z, err := b.CompareImmediate(must(b.Get(v[3])), ir.BranchEqual, 0)
	check(err)
	check(b.Branch(z, done))
	for _, a := range v {
		check(b.Set(a, must(b.Sub(must(b.Get(a)), must(b.Const(1))))))
	}
	check(b.Jump(head))
	check(b.Bind(done))
	saved := must(b.Get(v[2]))
	result := must(b.CallC(must(b.ConstNative(0x2000)), must(b.Get(v[1]))))
	check(b.Set(v[3], must(b.Add(result, saved))))
	z, err = b.CompareImmediate(result, ir.BranchEqual, 0)
	check(err)
	check(b.Branch(z, taken))
	check(b.Return(must(b.Get(v[3]))))
	check(b.Bind(taken))
	check(b.Return(must(b.Get(v[0]))))
	p, err := b.Finish()
	check(err)
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		e, err := lateEngine(p, TargetSpec{Architecture: "arm64", Tier: tier}, checkpointForeign)
		check(err)
		defer e.recycle()
		a := &e.alloc
		if !a.pinAround || len(a.pinReg) != 4 || slices.Contains(a.pinReg, noReg) {
			t.Fatalf("unexpected cold pins %v", a.pinReg)
		}
		var spills, reloads uint64
		var call, arg, snapshot bool
		for _, ph := range a.main {
			switch ph.k {
			case pkCall:
				call = true
			case pkMove:
				if !call {
					arg = arg || ph.a == 0 && ph.b == a.pinReg[1]
					snapshot = snapshot || ph.b == a.pinReg[2] && slices.Contains(e.m.calleeSavedGP, ph.a)
				}
			case pkSpill:
				if !call {
					spills |= regBit(ph.a) & a.pinned
				}
			case pkReload:
				if call {
					reloads |= regBit(ph.a) & a.pinned
				}
			}
		}
		want := a.pinned
		if tier == TierOptimized {
			want = regBit(a.pinReg[0])
		}
		if !call || !arg || !snapshot || spills != want || reloads != want {
			t.Errorf("tier %v: call %t argument %t snapshot %t spills %#x reloads %#x want %#x, pins %v records %+v", tier, call, arg, snapshot, spills, reloads, want, a.pinReg, a.main)
		}
	}
}
