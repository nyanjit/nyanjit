//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineDeadInitialRun runs deadInitialBuild at both tiers, with and
// without SkipDeadVarInitializers, against deadInitialModel: the path that
// never sets maybe, and acc in the loop, must read their zeros.
func TestBaselineDeadInitialRun(t *testing.T) {
	for _, skip := range []bool{false, true} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			deadInitialRun(t, bfCode(t, tier, compile.Func{ABI: abi.C, Stack: bfStack(), SkipDeadVarInitializers: skip}, deadInitialBuild), tier)
		}
	}
}

// deadInitialRun calls deadInitialBuild's code against deadInitialModel.
func deadInitialRun(t *testing.T, code *execution.Code, tier compile.Tier) {
	t.Helper()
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
