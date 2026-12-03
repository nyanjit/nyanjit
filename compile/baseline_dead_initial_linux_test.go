package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineDeadInitialRun runs deadInitialBuild at both tiers against
// deadInitialModel: the path that never sets maybe, and acc in the loop,
// must read their zeros.
func TestBaselineDeadInitialRun(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code := bfCode(t, tier, compile.Func{ABI: abi.C, Stack: bfStack()}, deadInitialBuild)
		for _, x := range []uint64{0, 1, 5, 1 << 40} {
			for _, m := range []uint64{0, 1, 3} {
				lo, hi, err := code.CallPair(execution.Words(x, m)...)
				if got, want := execution.Wide(lo, hi), deadInitialModel(x, m); err != nil || got != want {
					t.Errorf("tier %v f(%d, %d) = %#x, %v; want %#x", tier, x, m, got, err, want)
				}
			}
		}
		code.Close()
	}
}
