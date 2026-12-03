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

// TestBaselineExtendRun runs every extendShapes shape at both tiers
// against extendModel, with bytes and operands on both sides of each
// sign bit.
func TestBaselineExtendRun(t *testing.T) {
	values := []uint64{0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 32, 0x8000000000000000, ^uint64(0), 0x0123456789abcdef, 0xfedcba9876543280}
	for _, c := range extendShapes {
		p, err := extendBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s tier %v: %v", c.shape, tier, err)
			}
			for _, b := range []uint16{0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0x8081, 0xffff} {
				buf := [2]byte{byte(b), byte(b >> 8)}
				onHeap(&buf)
				for _, x := range values {
					for _, y := range values[:5] {
						lo, hi, err := code.CallPair(execution.Words(uint64(uintptr(unsafe.Pointer(&buf[0]))), x, y)...)
						runtime.KeepAlive(&buf)
						if got, want := execution.Wide(lo, hi), extendModel(c.shape, b, x, y); err != nil || got != want {
							t.Errorf("%s tier %v byte %#x f(%#x, %#x) = %#x, %v; want %#x", c.shape, tier, b, x, y, got, err, want)
						}
					}
				}
			}
			code.Close()
		}
	}
}
