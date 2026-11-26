//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// clobberFPBuild builds a C callee that keeps many FP values live at once,
// so that its code writes most caller-saved FP registers.
func clobberFPBuild(b *n.Builder) {
	x := b.FFromSigned(b.Param(), 64)
	var vs []n.Value
	for k := range 28 {
		vs = append(vs, b.FMul(x, b.Float64(float64(k)+1.5)))
	}
	s := vs[len(vs)-1]
	for k := len(vs) - 2; k >= 0; k-- {
		s = b.FAdd(s, vs[k])
	}
	b.Return(b.FToSigned(s, 64))
}

// TestBaselinePinnedConsts runs loops reading pinned FP constants at both
// tiers and compares the results: more constants than registers, FP
// parameters whose registers pinning must not take, and a call in the loop
// to a callee that writes the caller-saved FP registers.
func TestBaselinePinnedConsts(t *testing.T) {
	// The baseline keeps the values in program order, all of them live.
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberFPBuild))
	fpArgs := min(6, abi.MaxArgumentsFor(runtime.GOARCH)-2) // the caller takes the target
	if runtime.GOARCH == "386" {
		fpArgs = 2 // on the stack: bfCaller's frame holds no more
	}
	for _, c := range []struct {
		name           string
		consts, fpArgs int
		callee         uintptr
	}{
		{"fp", 10, 0, 0},
		{"many", 40, 0, 0},
		{"fp-args", 30, fpArgs, 0},
		{"call", 12, 0, callee},
	} {
		build := pinnedConstBuild(c.consts, c.fpArgs, c.callee)
		var floats abi.FloatPassing
		bits := []uint8{64}
		for k := range c.fpArgs {
			floats |= abi.FloatArgument(1 + k)
			bits = append(bits, 64)
		}
		// The loops' frames exceed bfStack's 386 allowance.
		f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, Floats: floats}
		if c.callee != 0 {
			f.Context = compile.ContextForeign
		}
		run := func(tier compile.Tier, in []uint64) uint64 {
			code := bfCode(t, tier, f, build)
			if c.fpArgs == 0 {
				got, err := code.Call(execution.Words(in[0])...)
				if err != nil {
					t.Fatal(err)
				}
				return uint64(got)
			}
			return bfCall(t, bfCaller(t, compile.TierOptimized, floats, bits), bfEntry(t, code), bits, in...)
		}
		for _, count := range []uint64{0, 1, 7, 100} {
			in := []uint64{count}
			for k := range c.fpArgs {
				in = append(in, bf64(float64(k)+0.5))
			}
			want, got := run(compile.TierOptimized, in), run(compile.TierBaseline, in)
			if got != want {
				t.Errorf("%s count %d: baseline %#x, optimized %#x", c.name, count, got, want)
			}
		}
	}
}
