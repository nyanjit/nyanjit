//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// keepAcrossBuild builds a caller of callee that keeps ten values, more
// than any target's callee-saved registers, across the call: in
// callee-saved registers and in its frame.
func keepAcrossBuild(callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		vs := make([]n.Value, 10)
		for k := range vs {
			vs[k] = b.Xor(b.Mul(x, b.Const(uint64(2*k+5))), b.Const(uint64(k)<<12))
		}
		s := b.CallC(b.ConstNative(uint64(callee)), x)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%3+1)), v)
		}
		b.Return(s)
	}
}

// TestBaselineInlineEpilogues runs earlyReturnBuild and loopReturnBuild at
// both tiers, with a callee that writes the caller-saved registers, each
// through a baseline-tier caller that keeps values in callee-saved
// registers and in its frame, and compares the results: each return must
// restore the callee-saved registers and leave the frame.
func TestBaselineInlineEpilogues(t *testing.T) {
	requireForeign(t)

	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	pair := func(build func(*n.Builder)) (opt, base *execution.Code) {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			inner := bfEntry(t, bfCode(t, tier, f, build))
			outer := bfCode(t, compile.TierBaseline, f, keepAcrossBuild(inner))
			if tier == compile.TierOptimized {
				opt = outer
			} else {
				base = outer
			}
		}
		return opt, base
	}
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
	for _, c := range [][2]int{{1, 0}, {3, 0}, {8, 0}, {9, 0}, {10, 0}, {8, 4}, {64, 0}, {66, 0}, {70, 0}} {
		live, floats := c[0], c[1]
		opt, base := pair(earlyReturnFloatsBuild(callee, live, floats))
		for _, x := range []uint64{0, 1, 2, 0x8000_0001, 1<<63 | 3} {
			if got, want := call(base, x), call(opt, x); got != want {
				t.Errorf("%d values and %d floats across the call, x %#x: baseline %#x, optimized %#x", live, floats, x, got, want)
			}
		}
	}
	opt, base := pair(loopReturnBuild(callee))
	for _, x := range []uint64{0, 1, 2, 9} {
		if got, want := call(base, x), call(opt, x); got != want {
			t.Errorf("loop x %d: baseline %#x, optimized %#x", x, got, want)
		}
	}
}
