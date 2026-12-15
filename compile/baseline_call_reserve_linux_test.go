//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"strconv"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineCallReserve runs hotCallBuild at both tiers, with a callee
// that writes the caller-saved registers, each through a baseline-tier
// caller that keeps values across its call (keepAcrossBuild), and compares
// the results: values live across the call must reach a free callee-saved
// register or memory once the pinned Vars take the others.
func TestBaselineCallReserve(t *testing.T) {
	requireForeign(t)

	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	call := func(c *execution.Code, x uint64) uint64 {
		lo, hi, err := c.CallPair(execution.Words(x)...)
		if err != nil {
			t.Fatal(err)
		}
		if strconv.IntSize == 32 {
			return uint64(lo) | uint64(hi)<<32
		}
		return uint64(lo)
	}
	for _, vars := range []int{4, 7, 8, 9, 12} {
		for _, keep := range []int{0, 1, 2, 4} {
			var codes [2]*execution.Code
			for k, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				inner := bfEntry(t, bfCode(t, tier, f, hotCallBuild(callee, vars, keep)))
				codes[k] = bfCode(t, compile.TierBaseline, f, keepAcrossBuild(inner))
			}
			for _, x := range []uint64{0, 1, 2, 7, 15, 0x8000_0001, 1<<63 | 0x2a} {
				if got, want := call(codes[1], x), call(codes[0], x); got != want {
					t.Errorf("%d Vars, %d kept, x %#x: baseline %#x, optimized %#x", vars, keep, x, got, want)
				}
			}
		}
	}
}
