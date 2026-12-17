//go:build linux && arm64

package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

func TestARM64HalfwordIndexRun(t *testing.T) {
	requireForeign(t)
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	const mid = 65537
	data := onHeap(make([]uint16, 2*mid+1))
	for i := range data {
		data[i] = uint16(i*317 + 0x8001)
	}
	base := uintptr(unsafe.Pointer(&data[mid]))
	defer runtime.KeepAlive(data)
	for _, kind := range []string{"unsigned", "signed32", "signed64"} {
		t.Run(kind, func(t *testing.T) {
			p := halfwordIndexProgram(kind)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatal(err)
				}
				defer code.Close()
				for _, offset := range []int{-mid, 1 - mid, -1, 0, 1, mid - 1, mid} {
					x := data[mid+offset]
					want := uintptr(x)
					switch kind {
					case "signed32":
						want = uintptr(uint32(int32(int16(x))))
					case "signed64":
						want = uintptr(int64(int16(x)))
					}
					// Bias the integer base in the opposite direction so even an index
					// with high bits set addresses the same in-bounds halfword.
					for _, bias := range []int64{0, 1 << 32, -1 << 32} {
						index := int64(offset) + bias
						got, err := code.Call(base-uintptr(2*bias), uintptr(index))
						if err != nil || got != want {
							t.Fatalf("tier %v index %d: got %#x (%v), want %#x", tier, index, got, err, want)
						}
					}
				}
			}
		})
	}
}
