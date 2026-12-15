//go:build linux && arm64

package compile_test

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

func TestSignedIndexRun(t *testing.T) {
	requireForeign(t)
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	data := &[5]uint64{1, 0x98765432abcdef12, 3, 0xabcdef0187654321, 5}
	onHeap(data)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(data)), unsafe.Sizeof(*data))
	base := uintptr(unsafe.Pointer(&data[2]))
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, width := range []uint8{0, 16, 32, 64} {
			scale := uint64(4)
			if width == 16 {
				scale = 1
			}
			if width == 64 {
				scale = 8
			}
			code, err := n.Compile(signedIndexProgram(scale, width), compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, index := range []int64{-2, -1, 0, 1, 2, -1 << 31, 1<<31 - 1} {
				if width != 0 && (index < -2 || index > 2) {
					continue
				}
				want := base + uintptr(index)*uintptr(scale)
				switch width {
				case 16:
					want = uintptr(binary.LittleEndian.Uint16(raw[16+index:]))
				case 32:
					want = uintptr(uint32(data[2+(index>>1)] >> (32 * (index & 1))))
				case 64:
					want = uintptr(data[2+index])
				}
				got, err := code.Call(base, 0xdeadbeef00000000|uintptr(uint32(index)))
				if err != nil || got != want {
					t.Fatalf("tier %v width %d index %d: got %#x (%v), want %#x", tier, width, index, got, err, want)
				}
			}
			code.Close()
		}
	}
	runtime.KeepAlive(data)
}
