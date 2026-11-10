//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"math/bits"
	"runtime"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// OnesCount runs at every width on both tiers, on the host CPU and on the
// architecture's baseline CPU, against math/bits. The second operand keeps
// the count's operands and temporaries in competition with a live value.
func TestOnesCountWidthsAndTiers(t *testing.T) {
	inputs := []uint64{0, 1, 2, 3, 0x80, 0x8000, 0x80000000, 1 << 63, ^uint64(0), 0x5555555555555555, 0xaaaaaaaaaaaaaaaa, 0x0012304000200010}
	x := uint64(0x243f6a8885a308d3)
	for range 256 {
		x = x*6364136223846793005 + 1442695040888963407
		inputs = append(inputs, x, x&(x>>7)&(x>>13), x|x<<9|x>>21)
	}
	for _, w := range []uint8{8, 16, 32, 64} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, baseline := range []bool{false, true} {
				t.Run(fmt.Sprintf("width%d/tier%d/baselinecpu%v", w, tier, baseline), func(t *testing.T) {
					b := nyanjit.NewBuilder()
					x := b.ParamBits(w)
					y := b.ParamBits(w)
					b.Return(b.Xor(b.OnesCount(x), y))
					p := finishCrossAssembly(t, b)
					spec := compile.TargetSpec{Tier: tier}
					if baseline {
						spec.CPU, _ = (abi.CPUProfile{}).Resolve(runtime.GOARCH)
					}
					code, err := nyanjit.Compile(p, spec, compile.Func{Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					mask := ^uint64(0) >> (64 - w)
					for k, x := range inputs {
						y := inputs[(k*7+5)%len(inputs)] & mask
						want := uint64(bits.OnesCount64(x&mask)) ^ y
						args := []uintptr{uintptr(x & mask), uintptr(y)}
						if w == 64 {
							args = execution.Words(x, y)
						}
						lo, hi, err := code.CallPair(args...)
						got := uint64(lo)
						if w == 64 && bits.UintSize == 32 {
							got = execution.Wide(lo, hi)
						}
						if err != nil || got != want {
							t.Fatalf("input %#x, %#x: %#x, %v, want %#x", x&mask, y, got, err, want)
						}
					}
				})
			}
		}
	}
}
