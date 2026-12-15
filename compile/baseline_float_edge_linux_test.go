//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"math"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// floatEdgeBuild builds a pseudo-random function from seed in the shape of
// nyancc's fuzzer finding `v *= (-(6.375f / u)) ? 10 : e`: a branch on a
// floating-point compare of a value computed just before it, whose last use
// is that compare, with Vars set on the two arms and read after the join.
// When a taken edge's moves run before the branch (hoistableMoves) they must
// not write a register the compare, still deferred, reads: the move into
// the quotient's register made the branch test the wrong value.
func floatEdgeBuild(seed uint64) func(*n.Builder) {
	return func(b *n.Builder) {
		rng := seed*0x9e3779b97f4a7c15 + 1
		next := func(m int) int {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			return int(rng>>33) % m
		}
		x := b.Param()
		vars := 2 + next(6)
		vs := make([]n.Var, vars)
		for k := range vs {
			vs[k] = b.Var(b.Xor(x, b.Const(uint64(k*7+1))))
		}
		consts := []uint64{math.Float64bits(6.375), math.Float64bits(-1), math.Float64bits(0), math.Float64bits(17.625)}
		// Warm up the register file so the move targets vary.
		for range next(5) {
			k := next(vars)
			b.Set(vs[k], b.Add(b.Get(vs[k]), b.Const(uint64(next(9)))))
		}
		// Float Vars set on the arms: edge moves into FP registers.
		fvs := make([]n.Var, 1+next(8))
		for k := range fvs {
			fvs[k] = b.Var(b.FFromUnsigned(b.Add(x, b.Const(uint64(k+1))), 64))
		}
		for _, fv := range fvs {
			if next(2) == 0 {
				b.Set(fv, b.FMul(b.Get(fv), b.ConstBits(64, consts[next(len(consts))])))
			}
		}
		taken, join := b.NewLabel(), b.NewLabel()
		keep := b.Get(vs[next(vars)])
		if next(3) == 0 {
			// An integer compare whose operand dies at the branch: its
			// register looks free to an edge move hoisted before the branch.
			b.Branch(b.IsZero(b.And(b.Add(x, b.Const(uint64(next(3)))), b.Const(3))), taken)
		} else {
			d := b.FFromUnsigned(b.And(x, b.Const(uint64(next(4)+1))), 64)
			q := b.FDiv(b.ConstBits(64, consts[next(len(consts))]), d)
			if next(2) == 0 {
				q = b.FNeg(q)
			}
			cond := ir.FloatNotEqual
			if next(2) == 0 {
				cond = ir.FloatLess
			}
			b.Branch(b.FComparePredicate(q, cond, b.ConstBits(64, 0)), taken)
		}
		for range 1 + next(3) {
			b.Set(vs[next(vars)], b.Add(keep, b.Const(uint64(next(100)))))
		}
		for _, fv := range fvs[:next(len(fvs)+1)] {
			b.Set(fv, b.FAdd(b.Get(fv), b.ConstBits(64, consts[next(len(consts))])))
		}
		b.Jump(join)
		b.Bind(taken)
		for range 1 + next(3) {
			b.Set(vs[next(vars)], b.Xor(keep, b.Const(uint64(next(100)+100))))
		}
		for _, fv := range fvs[:next(len(fvs)+1)] {
			b.Set(fv, b.FMul(b.Get(fv), b.ConstBits(64, consts[next(len(consts))])))
		}
		b.Bind(join)
		r := b.Get(vs[0])
		for _, v := range vs[1:] {
			r = b.Add(b.ShiftLeft(r, 1), b.Get(v))
		}
		for _, fv := range fvs {
			r = b.Add(b.ShiftLeft(r, 1), b.FToSigned(b.Get(fv), 64))
		}
		b.Return(b.Xor(r, keep))
	}
}

// TestBaselineFloatCompareEdgeMoves compares floatEdgeBuild under the
// baseline engine with the SSA pipeline.
func TestBaselineFloatCompareEdgeMoves(t *testing.T) {
	requireForeign(t)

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
	const seeds = 4000
	ref := make([]*execution.Code, seeds+1)
	t.Run("reference", func(st *testing.T) {
		compile.WithSSAPipeline(st)
		for seed := uint64(1); seed <= seeds; seed++ {
			ref[seed] = bfCode(t, compile.TierOptimized, f, floatEdgeBuild(seed))
		}
	})
	for seed := uint64(1); seed <= seeds; seed++ {
		c := bfCode(t, compile.TierOptimized, f, floatEdgeBuild(seed))
		for _, x := range []uint64{0, 1, 2, 3, 4, 7, 0x8000_0001} {
			if got, want := call(c, x), call(ref[seed], x); got != want {
				t.Errorf("seed %d, x %#x: baseline %#x, SSA %#x", seed, x, got, want)
			}
		}
	}
}
