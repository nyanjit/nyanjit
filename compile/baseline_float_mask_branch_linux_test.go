//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"math"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// TestFloatMaskBranchRuns runs floatMaskBranch at both tiers against Go,
// over orderings, zeros, infinities and NaNs.
func TestFloatMaskBranchRuns(t *testing.T) {
	values := []float64{-1, 0, math.Copysign(0, -1), 1, 1.5, math.Inf(1), math.Inf(-1), math.NaN()}
	var cell [2]uint64
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, width := range []uint8{32, 64} {
			for _, mask := range floatMaskBranchMasks {
				for _, equal := range []bool{false, true} {
					code, err := nyanjit.Compile(floatMaskBranch(t, 64, width, mask, equal), compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range values {
						for _, y := range values {
							if width == 32 {
								cell[0], cell[1] = uint64(math.Float32bits(float32(x))), uint64(math.Float32bits(float32(y)))
							} else {
								cell[0], cell[1] = math.Float64bits(x), math.Float64bits(y)
							}
							got, err := code.Call(uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
							if err != nil {
								t.Fatal(err)
							}
							bit := uint64(0)
							if x > y {
								bit = 1
							}
							want := uintptr(0)
							if (bit&mask != 0) != equal {
								want = 1
							}
							if uint32(got) != uint32(want) {
								t.Errorf("tier %v f%d mask %#x equal=%v: (%v > %v) = %d, want %d", tier, width, mask, equal, x, y, uint32(got), want)
							}
						}
					}
					code.Close()
				}
			}
		}
	}
}
