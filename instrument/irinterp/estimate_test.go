package irinterp

import (
	"math"
	"testing"
)

// The Q14 mantissa is constant across each bucket. Relative error is
// monotone between its endpoints. Test both exponent parities for rsqrt.
func TestEstimateBuckets(t *testing.T) {
	for _, root := range []bool{false, true} {
		for _, base := range []uint32{0x3f800000, 0x40000000} {
			for bucket := range uint32(1 << 14) {
				for _, tail := range []uint32{0, 511} {
					bits := base | bucket<<9 | tail
					x := float64(math.Float32frombits(bits))
					if root {
						x = math.Sqrt(x)
					}
					y := float64(math.Float32frombits(estimateLane(bits, root)))
					if !(math.Abs(x*y-1) <= 1.5/4096) {
						t.Fatalf("rsqrt=%t x=%08x y=%g", root, bits, y)
					}
				}
			}
		}
	}
}
