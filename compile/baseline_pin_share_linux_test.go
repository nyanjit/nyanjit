//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"strconv"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselinePinShare runs pinShareBuild at both tiers and compares the
// results: Vars that share a pinned register must not overwrite each other,
// including across the outer loop's back edge and within one block, and
// calls that store the pinned registers must keep the shared ones.
func TestBaselinePinShare(t *testing.T) {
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
	for _, loops := range []int{12, 40} {
		for _, fp := range []bool{false, true} {
			for _, calls := range []int{0, 2} {
				var codes [2]*execution.Code
				for k, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					codes[k] = bfCode(t, tier, f, pinShareBuild(loops, fp, callee, calls))
				}
				for _, x := range []uint64{0, 1, 2, 7, 0x8000_0001, 1<<63 | 0x2a} {
					if got, want := call(codes[1], x), call(codes[0], x); got != want {
						t.Errorf("%d loops, fp %v, %d calls, x %#x: baseline %#x, optimized %#x", loops, fp, calls, x, got, want)
					}
				}
			}
		}
	}
}
