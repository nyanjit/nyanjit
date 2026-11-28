//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"strconv"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
)

// TestBaselineFlagBranch runs flagBranchCases at the baseline tier, plain
// and, where control flow hardens, hardened, against the IR interpreter, on
// values at the edges of carry, overflow, sign and zero.
func TestBaselineFlagBranch(t *testing.T) {
	inputs := []uint64{0, 1, 2, 5, 7, 8, 9, 10, 0x7fffffff, 0x80000000, 0xfffffffb, 0xffffffff, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(4), ^uint64(0)}
	for _, c := range flagBranchCases() {
		p := c.program(t)
		mask := ^uint64(0) >> (64 - c.bits)
		for _, harden := range []bool{false, true} {
			if harden && !hardensControl() {
				continue
			}
			code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C, Harden: harden})
			if err != nil {
				t.Fatalf("%v: %v", c, err)
			}
			for _, x := range inputs {
				for _, y := range inputs {
					x, y := x&mask, y&mask
					want, err := irinterp.Run(p, []uint64{x, y}, nil)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if err != nil {
						t.Fatal(err)
					}
					got := uint64(lo)
					if strconv.IntSize == 32 {
						got |= uint64(hi) << 32
					}
					if got != want.Lo {
						t.Errorf("%v harden=%v (%#x, %#x) = %d, want %d", c, harden, x, y, got, want.Lo)
					}
				}
			}
			code.Close()
		}
	}
}
