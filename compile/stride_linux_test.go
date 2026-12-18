//go:build linux && arm64

package compile_test

import (
	"fmt"
	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
	"strings"
	"testing"
)

func strideRaw(w uint8, k uint64, same bool) *ir.Program {
	idx := 1
	if same {
		idx = 0
	}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w}, {Op: ir.OpParam, Bits: w},
		{Op: ir.OpAddScaled, Bits: w, A: 0, B: idx, Imm: k},
	}, Result: 2}
}

func TestStrideListing(t *testing.T) {
	for _, tc := range []struct {
		k      uint64
		op     string
		n, low int
	}{
		{56, "sub", 3, 3}, {24, "sub", 2, 3}, {72, "add", 3, 3}, {120, "sub", 4, 3}, {80, "add", 2, 4}, {3, "sub", 2, 0}, {5, "add", 2, 0}, {1<<63 + 1, "add", 63, 0}, {1<<63 - 1, "sub", 63, 0}, {3 << 62, "sub", 2, 62},
	} {
		p := strideRaw(64, tc.k, false)
		for _, mode := range []string{"optimized", "baseline", "harden"} {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
			if mode == "baseline" {
				spec.Tier = compile.TierBaseline
			}
			l, err := lowerListing(p, spec, compile.Func{Harden: mode == "harden"})
			if err != nil {
				t.Fatalf("%d %s %v", tc.k, mode, err)
			}
			if mode == "optimized" {
				a := fmt.Sprintf("%s X16, X1, X1, lsl #%d", tc.op, tc.n)
				b := fmt.Sprintf("%s X0, X0, X16, lsl #%d", tc.op, tc.low)
				if !strings.Contains(l, a) || !strings.Contains(l, b) || strings.Contains(l, "madd") {
					t.Errorf("%d: %s", tc.k, l)
				}
			} else if mode == "harden" {
				if !strings.Contains(l, "mul ") || !strings.Contains(l, "eor ") {
					t.Errorf("harden %d: %s", tc.k, l)
				}
			} else if !strings.Contains(l, "madd") {
				t.Errorf("%d %s: %s", tc.k, mode, l)
			}
		}
	}
	for _, w := range []uint8{8, 16, 32, 64} {
		for _, k := range []uint64{11, 56, ^uint64(0)} {
			if w == 64 && k == 56 || w < 64 && k > 255 {
				continue
			}
			l, err := lowerListing(strideRaw(w, k, false), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
			if err != nil || !strings.Contains(l, "madd") {
				t.Errorf("w=%d k=%d: %v %s", w, k, err, l)
			}
		}
	}
}

func TestStrideRun(t *testing.T) {
	requireForeign(t)
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, k := range []uint64{0, 1, 2, 3, 5, 7, 11, 12, 20, 24, 40, 48, 56, 72, 80, 120, 1 << 63, 1<<63 - 1, 1<<63 + 1, 3 << 62, ^uint64(0)} {
		for _, same := range []bool{false, true} {
			p := strideRaw(64, k, same)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				c, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatalf("%d: %v", k, err)
				}
				for _, b := range []uint64{0, 1, 1 << 63, ^uint64(0), 0x123456789abcdef0} {
					for _, x := range []uint64{0, 1, 1 << 63, ^uint64(0), 0x8765432112345678} {
						got, err := c.Call(uintptr(b), uintptr(x))
						want := b + k*x
						if same {
							want = b + k*b
						}
						if err != nil || uint64(got) != want {
							t.Fatalf("tier %v k=%d b=%x x=%x same=%v: %x, %v want %x", tier, k, b, x, same, got, err, want)
						}
					}
				}
				c.Close()
			}
		}
	}
}
