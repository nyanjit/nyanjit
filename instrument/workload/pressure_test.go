package workload

import (
	"testing"

	"github.com/moriyoshi/nyanjit/instrument/irinterp"
)

func TestPressureSmallSizes(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3} {
		got, err := irinterp.Run(Pressure(n), []uint64{6, 7}, nil)
		if err != nil || !got.Matches(42, 0) {
			t.Fatalf("size %d: got %v, %v", n, got, err)
		}
	}
}
