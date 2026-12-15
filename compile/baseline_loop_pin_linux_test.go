//go:build linux && (arm64 || amd64 || loong64 || ppc64le || riscv64)

package compile_test

import (
	"math/bits"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// loopPinWant runs loopPinBuild's program in Go: its result and buf.
func loopPinWant(shape string, buf []uint64, count uint64) uint64 {
	heavy := append([]uint64(nil), buf[:9]...)
	lights := append([]uint64(nil), buf[10:16]...)
	acc := uint64(0)
	for range count {
		for j := range uint64(4) {
			for _, h := range heavy {
				acc = (acc ^ h) + j
			}
		}
	}
	light := func(ls []uint64) {
		if shape == "skip" {
			ls[0]++
			if count < 8 {
				return
			}
		}
		for i := uint64(0); i < count; i++ {
			at := 40 + i%4
			mix := func() {
				v := buf[at]
				for _, l := range ls {
					v = bits.RotateLeft64(v, 7) + l
				}
				buf[at] = v
			}
			if shape == "nested" {
				for range 3 {
					mix()
				}
			} else {
				mix()
			}
			switch shape {
			case "write":
				ls[1] += 3
			case "skip":
				ls[0] += 5
			case "ownerwrite":
				if i&7 == 0 {
					heavy[0] += i
				}
			case "exit":
				if i == 50 {
					return
				}
				buf[at+8] = ls[2] + i
			}
		}
	}
	light(lights[:3])
	if shape == "twice" {
		light(lights[3:])
	}
	for _, h := range heavy {
		acc += h
	}
	for _, l := range lights {
		acc += l
	}
	buf[79] = acc
	return acc
}

// TestBaselineLoopPinRun runs each shape of loopPinBuild at both tiers, with
// a callee that writes the caller-saved registers, against the Go model.
func TestBaselineLoopPinRun(t *testing.T) {
	requireForeign(t)

	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	for _, shape := range loopPinShapes {
		b := n.NewBuilder()
		loopPinBuild(shape)(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, count := range []uint64{0, 7, 30, 100} {
				buf := onHeap(make([]uint64, 80))
				for i := range buf {
					buf[i] = uint64(i)*0x9e3779b97f4a7c15 + 1
				}
				want := append([]uint64(nil), buf...)
				wantResult := loopPinWant(shape, want, count)
				lo, hi, err := code.CallPair(execution.Words(uintptr(unsafe.Pointer(&buf[0])), uintptr(count), uintptr(callee))...)
				if err != nil {
					t.Fatal(err)
				}
				got := uint64(lo)
				if unsafe.Sizeof(uintptr(0)) == 4 {
					got |= uint64(hi) << 32
				}
				if got != wantResult {
					t.Errorf("%s %v count %d: result %#x, want %#x", shape, tier, count, got, wantResult)
				}
				for i := range buf {
					if buf[i] != want[i] {
						t.Errorf("%s %v count %d: buf[%d] = %#x, want %#x", shape, tier, count, i, buf[i], want[i])
						break
					}
				}
			}
			code.Close()
		}
	}
}
