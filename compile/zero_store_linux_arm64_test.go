package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// TestARM64ZeroStoreRun runs zeroStoreProgram at both tiers: each store
// zeroes exactly its own bytes and 5 lands at p+40.
func TestARM64ZeroStoreRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	p := zeroStoreProgram()
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		const index = 12
		data := onHeap(new([256]byte))
		for i := range data {
			data[i] = 0xa5
		}
		got, err := code.Call(uintptr(unsafe.Pointer(data)), index, 0)
		runtime.KeepAlive(data)
		code.Close()
		if err != nil || got != 0 {
			t.Fatalf("tier %v: got %d, %v", tier, got, err)
		}
		want := [256]byte{}
		for i := range want {
			want[i] = 0xa5
		}
		zero := func(at, n int) {
			for k := range n {
				want[at+k] = 0
			}
		}
		zero(0, 8)
		zero(8, 4)
		zero(12, 2)
		zero(14, 1)
		zero(17, 8)
		zero(8*index, 8)
		zero(4*index, 4)
		zero(2*index, 2)
		zero(index, 1)
		zero(48, 8)
		zero(56, 8)
		zero(64, 4)
		zero(72, 8)
		zero(80, 4)
		copy(want[40:48], []byte{5, 0, 0, 0, 0, 0, 0, 0})
		if *data != want {
			t.Errorf("tier %v:\n got %x\nwant %x", tier, data[:], want[:])
		}
	}
}
