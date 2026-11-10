package irinterp_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

// OpOnesCount counts the set bits of its width, checked against a bit loop.
// Arguments with bits above the width are truncated to it first.
func TestOnesCount(t *testing.T) {
	for _, w := range []uint8{8, 16, 32, 64} {
		p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: w}, {Op: ir.OpOnesCount, Bits: w, A: 0}}, Arity: 1, Result: 1}
		x := uint64(0x9e3779b97f4a7c15)
		for k := 0; k < 4096; k++ {
			input := x
			switch k % 8 {
			case 0:
				input = 0
			case 1:
				input = ^uint64(0)
			case 2:
				input = 1 << (k / 8 % 64)
			}
			want := uint64(0)
			for i := uint8(0); i < w; i++ {
				want += input >> i & 1
			}
			if r := run(t, p, []uint64{input}, nil); r.Lo != want || r.Hi != 0 {
				t.Fatalf("width %d: OnesCount(%#x) = %v, want %d", w, input, r, want)
			}
			x = x*6364136223846793005 + 1442695040888963407
		}
	}
}
