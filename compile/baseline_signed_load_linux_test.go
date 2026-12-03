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

// TestBaselineSignedLoadRun runs every signedLoadShapes shape at both tiers
// against signedLoadModel, with each byte on both sides of its sign bit.
func TestBaselineSignedLoadRun(t *testing.T) {
	patterns := []uint64{0, 0x7f7f7f7f7f7f7f7f, 0x8080808080808080, 0xffffffffffffffff, 0x0123456789abcdef, 0xfedcba9876543210, 0x80017f02ff037e04, 0x7fff8000ffff0001}
	for _, c := range signedLoadShapes {
		p, err := signedLoadBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s tier %v: %v", c.shape, tier, err)
			}
			var mem [2]uint64
			onHeap(&mem)
			bytes := unsafe.Slice((*byte)(unsafe.Pointer(&mem[0])), 16)
			for _, m0 := range patterns {
				for _, m1 := range patterns[:4] {
					for _, y := range []uint64{0, 4, 8} {
						// A shape may store: each call starts from m0 and m1.
						mem[0], mem[1] = m0, m1
						x := m0 ^ 0x5555
						want := signedLoadModel(c.shape, bytes, x, y)
						lo, hi, err := code.CallPair(execution.Words(uint64(uintptr(unsafe.Pointer(&mem[0]))), x, y)...)
						runtime.KeepAlive(&mem)
						if got := execution.Wide(lo, hi); err != nil || got != want {
							t.Errorf("%s tier %v memory %#x %#x y %d = %#x, %v; want %#x", c.shape, tier, m0, m1, y, got, err, want)
						}
					}
				}
			}
			code.Close()
		}
	}
}
