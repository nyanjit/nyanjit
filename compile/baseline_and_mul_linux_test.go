//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

var andMulInputs = []uint64{0, 1, 2, 3, 0xff, 0x100, 0xff00, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 32, 1 << 63, 0x123456789abcdef0, ^uint64(0)}

// TestBaselineAndMul runs the tests of ANDs against zero and the
// multiplications by constants at both tiers against Go.
func TestBaselineAndMul(t *testing.T) {
	f := compile.Func{ABI: abi.C}
	compiled := func(p ir.Input, tier compile.Tier) *execution.Code {
		code, err := nyanjit.Compile(p, compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { code.Close() })
		return code
	}
	call := func(code *execution.Code, args ...any) uint64 {
		got, err := code.Call(execution.Words(args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return uint64(got)
	}
	for _, c := range andTests() {
		p := c.build(t)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code := compiled(p, tier)
			for _, x := range andMulInputs {
				for _, y := range andMulInputs[:8] {
					x, y := x, y
					if c.bits == 32 {
						x, y = uint64(uint32(x)), uint64(uint32(y))
					}
					if got, want := call(code, x, y), c.want(x, y); got != want {
						t.Errorf("%+v tier %v: (%#x, %#x) = %#x, want %#x", c, tier, x, y, got, want)
					}
				}
			}
		}
	}
	for _, bits := range []uint8{64, 32} {
		for _, k := range mulFactors {
			p := mulBuild(t, bits, k)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code := compiled(p, tier)
				for _, x := range andMulInputs {
					if bits == 32 {
						x = uint64(uint32(x))
					}
					want := x * k
					if bits == 32 {
						want = uint64(uint32(want))
					}
					if got := call(code, x); got != want {
						t.Errorf("%d-bit x*%#x tier %v: x=%#x: %#x, want %#x", bits, k, tier, x, got, want)
					}
				}
			}
		}
	}
}
