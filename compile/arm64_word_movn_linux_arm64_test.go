package compile_test

import (
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestARM64WordMovNRun runs arm64ConstantProgram for each of
// arm64WordMovNValues at both tiers against irinterp: returned, and added
// to a 64-bit parameter, so that the W form's zeroed upper half shows.
func TestARM64WordMovNRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	for _, c := range arm64WordMovNValues {
		for _, bits := range []uint8{32, 64} {
			if bits == 32 && c.value>>32 != 0 {
				continue
			}
			for _, add := range []bool{false, true} {
				p, err := ir.Seal(arm64ConstantProgram(c.value, bits, add))
				if err != nil {
					t.Fatal(err)
				}
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range []uint64{0, 1, 0xffffffff00000000, ^uint64(0)} {
						want, err := irinterp.Run(p, []uint64{x}, nil)
						if err != nil {
							t.Fatal(err)
						}
						got, err := code.Call(uintptr(x))
						if err != nil || !want.Matches(uint64(got), 0) {
							t.Errorf("%#x, %d bits, add %v, tier %v, x %#x: got %#x %v, want %v", c.value, bits, add, tier, x, got, err, want)
						}
					}
					code.Close()
				}
			}
		}
	}
}
