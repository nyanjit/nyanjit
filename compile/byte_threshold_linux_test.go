//go:build linux && arm64

package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func TestARM64ByteThresholdRun(t *testing.T) {
	requireForeign(t)
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	byteThresholdCases(t, func(t *testing.T, c byteThresholdCase) {
		prog := c.program(t, true)
		data, out := onHeap(new(uint16)), onHeap(new(uint64))
		defer runtime.KeepAlive(data)
		defer runtime.KeepAlive(out)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(prog, compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			// Include bytes with bit 7 clear above 255 and both signs of a halfword.
			for i := range 65536 {
				if !c.halfword() && i > 255 {
					break
				}
				if i >= 512 && i != 32767 && i != 32768 && i != 65535 {
					continue
				}
				*data, *out = uint16(i), 0xdeadbeef
				signed := int64(int8(i))
				if c.halfword() {
					signed = int64(int16(i))
				}
				v := int64(i)
				switch c.view {
				case "signed8", "signed8extend32", "signed8cast32", "load16":
					v = signed

				}
				want := uintptr(i)<<8 | 1
				if (v < int64(c.limit)) == (c.cond == ir.BranchLess) {
					want++
				}
				got, err := code.Call(uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(out)))
				if err != nil || got != want || *out != uint64(signed) {
					t.Fatalf("tier %v input %#x: got %#x/%#x (%v), want %#x/%#x", tier, i, got, *out, err, want, uint64(signed))
				}
			}
		}
	})
}
