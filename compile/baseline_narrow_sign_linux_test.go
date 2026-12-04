package compile_test

import (
	"errors"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineNarrowSignRun runs every narrowSignShapes shape at both
// tiers, hardened (where the target supports it) and not, against
// narrowSignModel, with each narrow width's
// sign bit set and clear and garbage above the narrow values.
func TestBaselineNarrowSignRun(t *testing.T) {
	values := []uint64{0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 0x1234_5678_9abc_de80, 0xffff_ffff_7fff_ff7f}
	for _, shape := range narrowSignShapes {
		p, err := narrowSignBuild(shape)
		if err != nil {
			t.Fatal(shape, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, harden := range []bool{false, true} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Harden: harden})
				if harden && errors.Is(err, compile.ErrUnsupported) {
					continue // no speculation barrier for hardened control flow
				}
				if err != nil {
					t.Fatalf("%s tier %v harden %v: %v", shape, tier, harden, err)
				}
				for _, x := range values {
					for _, y := range values[:6] {
						lo, hi, err := code.CallPair(execution.Words(x, y)...)
						if got, want := execution.Wide(lo, hi), narrowSignModel(shape, x, y); err != nil || got != want {
							t.Errorf("%s tier %v harden %v f(%#x, %#x) = %#x, %v; want %#x", shape, tier, harden, x, y, got, err, want)
						}
					}
				}
				code.Close()
			}
		}
	}
}
