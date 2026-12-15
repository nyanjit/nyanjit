package compile_test

import (
	"math"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func TestARM64IndexedLoadRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	t.Run("constant", func(t *testing.T) {
		// Use raw IR because the Builder folds constant indices earlier.
		// The two byte offsets are 3*8 and 5*4, never 3 and 5.
		p, err := ir.Seal(&ir.Program{Result: 9, Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 64},
			{Op: ir.OpConst, Bits: 64, Imm: 3},
			{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: 8},
			{Op: ir.OpLoad64, Bits: 64, A: 2},
			{Op: ir.OpConst, Bits: 64, Imm: 5},
			{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 4, Imm: 4},
			{Op: ir.OpLoad32, Bits: 32, A: 5},
			{Op: ir.OpCastUnsigned, Bits: 64, A: 6},
			{Op: ir.OpShiftLeft, Bits: 64, A: 7, Imm: 32},
			{Op: ir.OpXor, Bits: 64, A: 3, B: 8},
		}})
		if err != nil {
			t.Fatal(err)
		}
		data := onHeap(new([4]uint64))
		for i := range data {
			data[i] = uint64(i)*0x0101010101010101 + 0x1000
		}
		base := uintptr(unsafe.Pointer(data))
		want, err := irinterp.Run(p, []uint64{uint64(base)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			got, err := code.Call(base)
			code.Close()
			if err != nil || !want.Matches(uint64(got), 0) {
				t.Errorf("tier %v got %#x (%v), want %v", tier, got, err, want)
			}
		}
		runtime.KeepAlive(data)
	})
	for _, kind := range []string{"w", "sw", "x", "reuse", "s", "d"} {
		t.Run(kind, func(t *testing.T) {
			data := onHeap(new([41]uint64))
			data[0] = 0x8000000300000001
			data[1] = 0xabcdef0087654321
			count := 1
			want := data[1]
			switch kind {
			case "w":
				want = 0x80000003
			case "sw":
				want = 0xffffffff80000003
			case "reuse":
				want += 8
			case "s", "d":
				count = 40
				*data = [41]uint64{}
				for i := 1; i <= count; i++ {
					if kind == "s" {
						data[i/2] |= uint64(math.Float32bits(float32(i))) << (32 * (i % 2))
					} else {
						data[i] = math.Float64bits(float64(i))
					}
				}
				want = math.Float64bits(820)
				if kind == "s" {
					want = uint64(math.Float32bits(820))
				}
			}
			code, err := n.Compile(indexedLoadProgram(t, kind, count), compile.TargetSpec{Tier: compile.TierOptimized}, f)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			got, err := code.Call(uintptr(unsafe.Pointer(data)), 1)
			runtime.KeepAlive(data)
			if err != nil || uint64(got) != want {
				t.Fatalf("got %#x (%v), want %#x", got, err, want)
			}
		})
	}
}
