package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineZeroBranchRun runs every zeroBranchShapes shape at both tiers
// against zeroBranchModel, with operands at zero and on both sides of each
// sign bit.
func TestBaselineZeroBranchRun(t *testing.T) {
	values := []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 32, 0x7fffffffffffffff, 0x8000000000000000, ^uint64(0)}
	for _, c := range zeroBranchShapes {
		p, err := zeroBranchBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s tier %v: %v", c.shape, tier, err)
			}
			for _, x := range values {
				for _, y := range values {
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if got, want := execution.Wide(lo, hi), zeroBranchModel(c.shape, x, y); err != nil || got != want {
						t.Errorf("%s tier %v f(%#x, %#x) = %#x, %v; want %#x", c.shape, tier, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
}
