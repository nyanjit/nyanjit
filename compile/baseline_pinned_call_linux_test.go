//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// pinnedCallBuild builds a pseudo-random function from seed in the shape of
// nyancc's expression fuzzer output: a dozen or more Vars initialized to
// constants, and a hash Var updated by a few statements of the form
// h = h*K + call(expression of Var reads and constants), outside any loop,
// then a loop over the Vars. The calls move live values out of the
// caller-saved registers they clobber, and arm64 pins Vars to such
// registers around cold calls; a register pinned to a Var must not return
// to the scratch set when a call moves a value away, or a constant
// materialized after the call lands in it and the Var reads back that
// constant (nyancc: a never-written variable returned 20).
func pinnedCallBuild(callee uintptr, seed uint64) func(*n.Builder) {
	return func(b *n.Builder) {
		rng := seed*0x9e3779b97f4a7c15 + 1
		next := func(m int) int {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			return int(rng>>33) % m
		}
		x := b.Param()
		vars := 6 + next(12)
		vs := make([]n.Var, vars)
		for k := range vs {
			vs[k] = b.Var(b.Const(uint64(next(100) + 1)))
		}
		h := b.Var(b.Const(14695981039346656037))
		var expr func(depth int) n.Value
		expr = func(depth int) n.Value {
			if depth == 0 || next(4) == 0 {
				switch next(3) {
				case 0:
					return b.Const(uint64(next(100)))
				case 1:
					return x
				}
				return b.Get(vs[next(vars)])
			}
			a, c := expr(depth-1), expr(depth-1)
			switch next(5) {
			case 0:
				return b.Add(a, c)
			case 1:
				return b.Xor(a, c)
			case 2:
				return b.Sub(a, c)
			case 3:
				return b.And(a, c)
			}
			return b.Or(a, c)
		}
		for range 1 + next(4) {
			if next(3) == 0 {
				b.Set(vs[next(vars)], expr(2))
			}
			m := b.Mul(b.Get(h), b.Const(1099511628211))
			var r n.Value
			if next(2) == 0 {
				r = b.CallC(b.ConstNative(uint64(callee)), expr(1+next(4)))
			} else {
				// The integer argument the callee reads first, then a float:
				// on ppc64le a float argument takes its position's integer
				// register too, so an integer after it would not be the
				// callee's first.
				fl := b.FFromUnsigned(expr(1+next(3)), 64)
				r = floatCall(b, abi.C, b.ConstNative(uint64(callee)), fArg(1), expr(1+next(4)), fl)
			}
			b.Set(h, b.Add(m, r))
		}
		// Reads before the last call stay live across it; many temporaries
		// afterwards drain the scratch registers down to the pinned ones.
		if next(2) == 0 {
			gs := make([]n.Value, 0, vars)
			for _, v := range vs {
				gs = append(gs, b.Get(v))
			}
			r := b.CallC(b.ConstNative(uint64(callee)), x)
			temps := make([]n.Value, 6+next(12))
			for k := range temps {
				temps[k] = b.Xor(r, b.Const(uint64(20+k)))
			}
			for _, g := range gs {
				b.Set(h, b.Xor(b.Get(h), g))
			}
			for _, v := range temps {
				b.Set(h, b.Add(b.ShiftLeft(b.Get(h), 1), v))
			}
		}
		i := b.Var(b.Const(2))
		top, done := b.NewLabel(), b.NewLabel()
		b.Bind(top)
		b.Branch(b.IsZero(b.Get(i)), done)
		for _, v := range vs {
			b.Set(h, b.Add(b.ShiftLeft(b.Get(h), 1), b.Get(v)))
		}
		b.Set(i, b.Sub(b.Get(i), b.Const(1)))
		b.Jump(top)
		b.Bind(done)
		b.Return(b.Get(h))
	}
}

// TestBaselinePinnedRegisterAcrossCall compares pinnedCallBuild at both
// tiers, with a callee that writes the caller-saved registers.
func TestBaselinePinnedRegisterAcrossCall(t *testing.T) {
	requireForeign(t)
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	call := func(c *execution.Code, x uint64) uint64 {
		lo, hi, err := c.CallPair(execution.Words(x)...)
		if err != nil {
			t.Fatal(err)
		}
		if strconv.IntSize == 32 {
			return uint64(lo) | uint64(hi)<<32
		}
		return uint64(lo)
	}
	const seeds = 2000
	// The SSA pipeline is the reference; the baseline engine under test
	// lowers both of the other configurations.
	ref := make([]*execution.Code, seeds+1)
	t.Run("reference", func(st *testing.T) {
		compile.WithSSAPipeline(st)
		for seed := uint64(1); seed <= seeds; seed++ {
			ref[seed] = bfCode(t, compile.TierOptimized, f, pinnedCallBuild(callee, seed))
		}
	})
	for seed := uint64(1); seed <= seeds; seed++ {
		codes := [2]*execution.Code{ref[seed], bfCode(t, compile.TierOptimized, f, pinnedCallBuild(callee, seed))}
		for _, x := range []uint64{0, 1, 7, 0x8000_0001, 1<<63 | 0x2a} {
			if got, want := call(codes[1], x), call(codes[0], x); got != want {
				t.Errorf("seed %d, x %#x: baseline %#x, optimized %#x", seed, x, got, want)
			}
		}
	}
}
