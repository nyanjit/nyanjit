package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineWordCompareRun runs every word-compare shape at both tiers
// against its Go model, with operands on both sides of each sign boundary.
func TestBaselineWordCompareRun(t *testing.T) {
	values := []uint32{0, 1, 2, 41, 42, 43, 4095, 4096, 100000, 1<<31 - 1, 1 << 31, 1<<31 + 1, 1<<32 - 5, 1<<32 - 1}
	for _, s := range wordCompareShapes() {
		p, err := wordCompareBuild(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range values {
				for _, y := range values {
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if got, want := execution.Wide(lo, hi), wordCompareModel(s, x, y); err != nil || got != want {
						t.Errorf("%+v tier %v f(%#x, %#x) = %#x, %v; want %#x", s, tier, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
}
