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

// TestARM64NotRun runs arm64NotProgram at each width and both tiers
// against irinterp.
func TestARM64NotRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	values := []uint64{0, 1, 0x80, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 0x123456789abcdef0, ^uint64(0), 1 << 63}
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, store := range []bool{false, true} {
			p, err := ir.Seal(arm64NotProgram(bits, store))
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatal(err)
				}
				for _, v := range values {
					if bits < 64 {
						v &= 1<<bits - 1
					}
					want, got := onHeap(new(uint64)), onHeap(new(uint64))
					r, err := irinterp.Run(p, []uint64{v, uint64(uintptr(unsafe.Pointer(want)))}, nil)
					if err != nil {
						t.Fatal(err)
					}
					x, err := code.Call(uintptr(v), uintptr(unsafe.Pointer(got)))
					if err != nil || !r.Matches(uint64(x), 0) || *got != *want {
						t.Errorf("%d bits, store %v, tier %v, %#x: got %#x %v (stored %#x), want %v (stored %#x)", bits, store, tier, v, x, err, *got, r, *want)
					}
					runtime.KeepAlive(want)
					runtime.KeepAlive(got)
				}
				code.Close()
			}
		}
	}
}
