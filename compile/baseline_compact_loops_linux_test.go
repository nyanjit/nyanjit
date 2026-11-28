//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
)

// TestBaselineCompactLoops runs compactLoops at the baseline tier, with
// and without PreferCompactLoops and, where control flow hardens, hardened,
// against the IR interpreter: the sum and the counter after the loop.
func TestBaselineCompactLoops(t *testing.T) {
	for _, c := range compactLoops() {
		p := c.program()
		for _, compact := range []bool{false, true} {
			for _, harden := range []bool{false, true} {
				if harden && !hardensControl() {
					continue
				}
				code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C, PreferCompactLoops: compact, Harden: harden})
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				for _, x := range []uint64{0, 1, 2, 3, 4, 5, 6, 17, 1000} {
					if c.step2 && x%2 != 0 {
						continue // it would count down through 2^64
					}
					want, err := irinterp.Run(p, []uint64{x}, nil)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(uintptr(x))
					if err != nil {
						t.Fatal(err)
					}
					if uint64(lo) != want.Lo || uint64(hi) != want.Hi {
						t.Errorf("%s compact=%v harden=%v x=%d: (%d, %d), want (%d, %d)", c.name, compact, harden, x, lo, hi, want.Lo, want.Hi)
					}
				}
				code.Close()
			}
		}
	}
}
