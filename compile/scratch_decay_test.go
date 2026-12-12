package compile_test

import (
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

// One large compile followed by a steady trickle of tiny compiles: the large
// scratch is reused by every tiny compile and therefore never ages out. Both
// tiers shed it: the Target scratch pool and the baseline engine pool.
func TestGiantCompileScratchDecays(t *testing.T) {
	if !compile.HostBackend() {
		t.Skip("native compiler target required")
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 24}}
	tiny := workload.Tiny(0)
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		spec := compile.TargetSpec{Tier: tier}
		steady := func() uint64 {
			for round := 0; round < 10; round++ {
				for i := 0; i < 200; i++ {
					if _, err := lowerUnit(tiny, spec, f); err != nil {
						t.Fatal(err)
					}
				}
				runtime.GC()
			}
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			return m.HeapAlloc
		}
		base := steady()
		big := workload.Scopes(10000)
		if _, err := lowerUnit(big, spec, f); err != nil {
			t.Fatal(err)
		}
		big = nil
		after := steady()
		if delta := int64(after) - int64(base); delta > 4<<20 {
			t.Errorf("tier %d: scratch retained %d B after tiny compiles; want <=4 MiB", tier, delta)
		}
		t.Logf("tier %d: heap after steady tiny compiles: before giant %d B, after giant %d B, delta %d B", tier, base, after, int64(after)-int64(base))
	}
}

// TestBaselineEngineKeepsRecurringDemand checks the baseline engine pool's
// decay: a large lowering that recurs within 15 smaller ones reuses its
// engine, and one after 40 smaller ones builds a new engine. The Target's
// spec is one other tests do not use, so its pool holds only this test's
// engine, and no collection empties the pool meanwhile.
func TestBaselineEngineKeepsRecurringDemand(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 24}}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierBaseline, LoopAlignment: 64})
	if err != nil {
		t.Fatal(err)
	}
	big, tiny := workload.Scopes(10000), workload.Tiny(0)
	lower := func(p *ir.SealedProgram) {
		if _, err := compile.Lower(target, p, f); err != nil {
			t.Fatal(err)
		}
	}
	allocated := func(gap int) uint64 {
		lower(big)
		for range gap {
			lower(tiny)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		lower(big)
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	kept, dropped := allocated(15), allocated(40)
	// The allocation checker adds its own allocations to both.
	// Under -race sync.Pool randomly discards puts even with GC off.
	// Still exercise the lowerings. TestScratchBufferDemandDecays checks
	// the engine retention decision directly in both builds.
	if !scratchRaceEnabled && 2*kept > dropped {
		t.Errorf("a large lowering after 15 small ones allocated %d B, after 40 %d B; want the engine kept after 15 and rebuilt after 40", kept, dropped)
	}
	t.Logf("after 15: %d B, after 40: %d B", kept, dropped)
}
