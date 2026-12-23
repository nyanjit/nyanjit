package compile_test

import (
	"encoding/binary"
	"math"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// Each store writes only its own element: the bytes around both stored
// elements keep their fill.
func TestARM64IndexedStoreRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	var value uint64 = 0x8123456789abcdef
	for _, kind := range []string{"h", "w", "x", "s", "d"} {
		size, want := 4, make([]byte, 8)
		switch kind {
		case "h":
			size = 2
			binary.LittleEndian.PutUint16(want, uint16(value))
		case "w":
			binary.LittleEndian.PutUint32(want, uint32(value))
		case "x":
			size = 8
			binary.LittleEndian.PutUint64(want, value)
		case "s":
			binary.LittleEndian.PutUint32(want, math.Float32bits(float32(uint32(value))))
		case "d":
			size = 8
			binary.LittleEndian.PutUint64(want, math.Float64bits(float64(uint64(value))))
		}
		p, err := ir.Seal(indexedStoreProgram(kind))
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, index := range []int{0, 3, 6} {
				data := onHeap(new([96]byte))
				for i := range data {
					data[i] = 0xa5
				}
				_, err := code.Call(uintptr(unsafe.Pointer(data)), uintptr(index), uintptr(value))
				runtime.KeepAlive(data)
				if err != nil {
					t.Fatal(err)
				}
				for i, b := range data {
					w := byte(0xa5)
					if k := i - index*size; k >= 0 && k < 2*size {
						w = want[k%size]
					}
					if b != w {
						t.Fatalf("%s tier %v index %d: byte %d is %#x, want %#x", kind, tier, index, i, b, w)
					}
				}
			}
			code.Close()
		}
	}
}
