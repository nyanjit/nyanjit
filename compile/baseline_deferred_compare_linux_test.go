//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"math"
	"runtime"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestBaselineDeferredCompares runs the deferred-compare loops at both
// tiers for every FP condition and compares the results.
func TestBaselineDeferredCompares(t *testing.T) {
	f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for shape := range deferredCompareShapes {
		if shape >= 5 && runtime.GOARCH == "386" {
			continue // the pressure shapes' frames exceed Code.Call's 386 stack
		}
		for cond := ir.FloatEqual; cond <= ir.FloatUnorderedEqual; cond++ {
			build := deferredCompareBuild(shape, cond)
			opt, base := bfCode(t, compile.TierOptimized, f, build), bfCode(t, compile.TierBaseline, f, build)
			for _, in := range deferredCompareInputs {
				words := execution.Words(uint64(8), in[0], in[1])
				want, err := opt.Call(words...)
				if err != nil {
					t.Fatal(err)
				}
				got, err := base.Call(words...)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("shape %d %v x %#x y %#x: baseline %#x, optimized %#x", shape, cond, in[0], in[1], got, want)
				}
			}
		}
	}
}

// deferredCompareInputs are x and y bit patterns: ordered, equal, signed
// zeros, infinities and NaNs.
var deferredCompareInputs = [][2]uint64{
	{bf64(1.25), bf64(2)}, {bf64(2), bf64(2)}, {bf64(-3), bf64(0.25)}, {bf64(0), bf64(math.Copysign(0, -1))},
	{bf64(math.Inf(1)), bf64(4)}, {bf64(-7), bf64(math.Inf(-1))}, {bf64(math.NaN()), bf64(1)}, {bf64(1), bf64(math.NaN())},
	{0x7ff8000000000123, 0xfff0000000000001},
}
