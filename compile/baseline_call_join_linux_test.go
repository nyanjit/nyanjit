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

// clobberGPBuild builds a C callee that keeps many integer values live at
// once, so that its code writes most caller-saved general registers.
func clobberGPBuild(b *n.Builder) {
	x := b.Param()
	var vs []n.Value
	for k := range 24 {
		vs = append(vs, b.Xor(b.Mul(x, b.Const(uint64(2*k+3))), b.Const(uint64(k)<<20)))
	}
	s := vs[len(vs)-1]
	for k := len(vs) - 2; k >= 0; k-- {
		s = b.Add(b.ShiftLeft(s, 1), vs[k])
	}
	b.Return(s)
}

// TestBaselineCallJoins runs callJoinBuild and callJoinStraightBuild at
// both tiers, with a callee that writes the caller-saved registers, and
// compares the results.
func TestBaselineCallJoins(t *testing.T) {
	requireForeign(t)

	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	call := func(c *execution.Code, args ...any) uint64 {
		lo, hi, err := c.CallPair(execution.Words(args...)...)
		if err != nil {
			t.Fatal(err)
		}
		if strconv.IntSize == 32 {
			return uint64(lo) | uint64(hi)<<32
		}
		return uint64(lo)
	}
	loop := callJoinBuild(callee)
	opt, base := bfCode(t, compile.TierOptimized, f, loop), bfCode(t, compile.TierBaseline, f, loop)
	for _, count := range []uint64{0, 1, 5, 17} {
		for sel := range uint64(5) { // 4 never matches: no call
			if got, want := call(base, count, sel), call(opt, count, sel); got != want {
				t.Errorf("loop count %d sel %d: baseline %#x, optimized %#x", count, sel, got, want)
			}
		}
	}
	straight := callJoinStraightBuild(callee)
	opt, base = bfCode(t, compile.TierOptimized, f, straight), bfCode(t, compile.TierBaseline, f, straight)
	for _, x := range []uint64{0, 1, 6, 7, 1 << 62, 1<<63 | 5} {
		if got, want := call(base, x), call(opt, x); got != want {
			t.Errorf("straight x %#x: baseline %#x, optimized %#x", x, got, want)
		}
	}
}
