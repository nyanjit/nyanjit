package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestARM64BicRun runs every arm64BicProgram shape at each width and both
// tiers against irinterp.
func TestARM64BicRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	values := []uint64{0, 1, 0x80, 0xff, 0xf0f0, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 0x123456789abcdef0, ^uint64(0), 1 << 63}
	for _, bits := range []uint8{8, 16, 32, 64} {
		for shape := range 12 {
			// No constant, one AND encodes, and one it does not
			// (0x12345, 0x2345 and 0x45 are no logical immediates).
			constant := []uint64{0, 0xf0, 0x12345}[shape/4] & (uint64(1)<<bits - 1)
			p, err := ir.Seal(arm64BicProgram(bits, shape&1 != 0, shape&2 != 0, constant))
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range values {
					for _, b := range values {
						if bits < 64 {
							a &= 1<<bits - 1
							b &= 1<<bits - 1
						}
						want, got := onHeap(new(uint64)), onHeap(new(uint64))
						r, err := irinterp.Run(p, []uint64{a, b, uint64(uintptr(unsafe.Pointer(want)))}, nil)
						if err != nil {
							t.Fatal(err)
						}
						x, err := code.Call(uintptr(a), uintptr(b), uintptr(unsafe.Pointer(got)))
						if err != nil || !r.Matches(uint64(x), 0) || *got != *want {
							t.Errorf("%d bits, shape %d, tier %v, %#x, %#x: got %#x %v (stored %#x), want %v (stored %#x)", bits, shape, tier, a, b, x, err, *got, r, *want)
						}
						runtime.KeepAlive(want)
						runtime.KeepAlive(got)
					}
				}
				code.Close()
			}
		}
	}
}
