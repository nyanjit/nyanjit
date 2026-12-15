//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"strconv"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineColdCalls runs coldCallBuild at both tiers, with a callee
// that writes the caller-saved registers, each through a baseline-tier
// caller that keeps values across its call (keepAcrossBuild), and compares
// the results: each call must keep the Vars pinned to the registers it
// writes, and leave the caller's callee-saved registers intact.
func TestBaselineColdCalls(t *testing.T) {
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
	for _, calls := range []int{1, 2, 4, 5} {
		var codes [2]*execution.Code
		for k, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			inner := bfEntry(t, bfCode(t, tier, f, coldCallBuild(callee, calls)))
			codes[k] = bfCode(t, compile.TierBaseline, f, keepAcrossBuild(inner))
		}
		for _, x := range []uint64{0, 1, 2, 7, 15, 0x8000_0001, 1<<63 | 0x2a} {
			if got, want := call(codes[1], x), call(codes[0], x); got != want {
				t.Errorf("%d calls, x %#x: baseline %#x, optimized %#x", calls, x, got, want)
			}
		}
	}
}
