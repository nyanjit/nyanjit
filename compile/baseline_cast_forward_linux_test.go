package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineCastForwardRun runs every castForwardShapes shape at both
// tiers against castForwardModel, with words and operands on both sides of
// each sign bit.
func TestBaselineCastForwardRun(t *testing.T) {
	values := []uint64{0, 1, 4, 8, 12, 0x7f, 0x80, 0xff, 0x7fffffff, 0x80000000, 0xfffffff4, 0xffffffff, 1 << 32, 0x8000000000000004, ^uint64(0)}
	words := [][4]uint32{{0, 0, 0, 0}, {0x7fffffff, 0x80000000, 0xffffffff, 12}, {4, 8, 0x80000004, 0xfffffffc}}
	for _, c := range castForwardShapes {
		if c.shape == "far" {
			continue // its address is outside the words
		}
		p, err := castForwardBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s tier %v: %v", c.shape, tier, err)
			}
			for _, w := range words {
				for _, x := range values {
					for _, y := range values {
						// A shape may store: each call starts from w.
						m, want := w, w
						onHeap(&m)
						expect := castForwardModel(c.shape, &want, x, y)
						lo, hi, err := code.CallPair(execution.Words(uint64(uintptr(unsafe.Pointer(&m[0]))), x, y)...)
						runtime.KeepAlive(&m)
						if got := execution.Wide(lo, hi); err != nil || got != expect || m != want {
							t.Errorf("%s tier %v words %#x f(%#x, %#x) = %#x, %v, memory %#x; want %#x, %#x", c.shape, tier, w, x, y, got, err, m, expect, want)
						}
					}
				}
			}
			code.Close()
		}
	}
}
