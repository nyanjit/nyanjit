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

// scalarVarWant runs scalarVarBuild's program in Go: its result and buf.
func scalarVarWant(shape string, light int, buf []uint64, count uint64) uint64 {
	heavy := append([]uint64(nil), buf[:10]...)
	lights := append([]uint64(nil), buf[10:10+light]...)
	acc := uint64(0)
	for range count {
		for j := range uint64(4) {
			for _, h := range heavy {
				acc = (acc ^ h) + j
			}
		}
	}
	for i := uint64(0); i < count; i++ {
		at := 40 + i%4
		v := buf[at]
		for _, l := range lights {
			v = bits.RotateLeft64(v, 7) + l
		}
		buf[at] = v
		if shape == "set" {
			lights[1] += 3
		}
		if shape == "exit" {
			if i == 50 {
				break
			}
			buf[at+8] = lights[2] + i
		}
	}
	if shape == "merge" && count >= 8 {
		for k := range lights {
			lights[k] += 5
		}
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

// TestBaselineScalarVarRun runs each shape of scalarVarBuild at both tiers,
// with a callee that writes the caller-saved registers, against the Go
// model, for trip counts that do and do not take "exit"'s early exit.
func TestBaselineScalarVarRun(t *testing.T) {
	requireForeign(t)
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	for _, c := range scalarVarShapes {
		b := n.NewBuilder()
		scalarVarBuild(c.shape, c.light)(b)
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
				wantResult := scalarVarWant(c.shape, c.light, want, count)
				lo, hi, err := code.CallPair(execution.Words(uintptr(unsafe.Pointer(&buf[0])), uintptr(count), uintptr(callee))...)
				if err != nil {
					t.Fatal(err)
				}
				got := uint64(lo)
				if unsafe.Sizeof(uintptr(0)) == 4 {
					got |= uint64(hi) << 32
				}
				if got != wantResult {
					t.Errorf("%s %v count %d: result %#x, want %#x", c.shape, tier, count, got, wantResult)
				}
				for i := range buf {
					if buf[i] != want[i] {
						t.Errorf("%s %v count %d: buf[%d] = %#x, want %#x", c.shape, tier, count, i, buf[i], want[i])
						break
					}
				}
			}
			code.Close()
		}
	}
}
