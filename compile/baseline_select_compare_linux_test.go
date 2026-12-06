package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineSelectCompareRun runs every select-of-compare shape at both
// tiers against its Go model, with x on both sides of y and of the sign
// boundaries.
func TestBaselineSelectCompareRun(t *testing.T) {
	xs := []uint64{0, 1, 90, 91, 92, 1<<31 - 1, 1 << 31, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, 1<<64 - 1}
	for _, s := range selectCompareShapes() {
		p, err := selectCompareBuild(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range xs {
				for _, y := range []uint64{0, 91, 1 << 31, 1<<64 - 1} {
					const pv, qv = 0x1234_5678_9abc_def0, 0x0fed_cba9_8765_4321
					x, y, p, q := x, y, uint64(pv), uint64(qv)
					var args []uintptr
					if s.bits == 32 {
						x, y, p, q = uint64(uint32(x)), uint64(uint32(y)), uint64(uint32(p)), uint64(uint32(q))
						args = execution.Words(uint32(x), uint32(y), uint32(p), uint32(q))
					} else {
						args = execution.Words(x, y, p, q)
					}
					lo, hi, err := code.CallPair(args...)
					got := execution.Wide(lo, hi)
					if s.bits == 32 {
						got = uint64(uint32(lo))
					}
					if want := selectCompareModel(s, x, y, p, q); err != nil || got != want {
						t.Errorf("%+v tier %v f(%#x, %#x) = %#x, %v; want %#x", s, tier, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
}
