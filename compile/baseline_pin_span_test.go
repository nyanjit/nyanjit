package compile

import "testing"

// TestPinSpanBits checks spanFree and spanMark against a bit-by-bit model
// for spans within and across words.
func TestPinSpanBits(t *testing.T) {
	spans := [][2]int32{{0, 0}, {0, 63}, {63, 63}, {63, 64}, {1, 62}, {64, 64}, {60, 130}, {127, 128}, {0, 191}, {190, 191}}
	for _, first := range spans {
		for _, second := range spans {
			occ := make([]uint64, 3)
			spanMark(occ, first[0], first[1])
			for b := range int32(192) {
				if got, want := occ[b/64]&(1<<(b%64)) != 0, first[0] <= b && b <= first[1]; got != want {
					t.Fatalf("spanMark %v: block %d marked %v, want %v", first, b, got, want)
				}
			}
			want := second[1] < first[0] || first[1] < second[0]
			if got := spanFree(occ, second[0], second[1]); got != want {
				t.Errorf("spanFree %v after %v = %v, want %v", second, first, got, want)
			}
		}
	}
}
