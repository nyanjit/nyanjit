package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// deadInitialVars is the number of Vars deadInitialBuild sets on every
// path before reading them.
const deadInitialVars = 12

// deadInitialBuild builds f(x, m), whose Vars all start from one constant
// zero, as a Wasm front end declares locals: deadInitialVars of them are set
// on both arms of a branch before any read; maybe is set on one arm only, so
// the other reads its zero; acc is read before it is set in a loop of m
// iterations (pinned Vars in a loop without calls). It returns acc ^ maybe,
// where acc sums the Vars once per iteration.
func deadInitialBuild(b *n.Builder) {
	x, m := b.Param(), b.Param()
	zero := b.Const(0)
	vs := make([]n.Var, deadInitialVars)
	for k := range vs {
		vs[k] = b.Var(zero)
	}
	maybe, acc := b.Var(zero), b.Var(zero)
	i := b.Var(m)
	other, join := b.NewLabel(), b.NewLabel()
	b.Branch(b.IsZero(x), other)
	for k, v := range vs {
		b.Set(v, b.Add(x, b.Const(uint64(k+1))))
	}
	b.Set(maybe, b.Const(7))
	b.Jump(join)
	b.Bind(other)
	for k, v := range vs {
		b.Set(v, b.Const(uint64(3*k+1)))
	}
	b.Jump(join)
	b.Bind(join)
	top, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Jump(top)
	b.Bind(top)
	b.Branch(b.Compare(b.Get(i), ir.BranchNotEqual, b.Const(0)), body)
	b.Jump(done)
	b.Bind(body)
	s := b.Get(acc)
	for _, v := range vs {
		s = b.Add(s, b.Get(v))
	}
	b.Set(acc, s)
	b.Set(i, b.Sub(b.Get(i), b.Const(1)))
	b.Jump(top)
	b.Bind(done)
	b.Return(b.Xor(b.Get(acc), b.Get(maybe)))
}

// deadInitialModel is deadInitialBuild in Go.
func deadInitialModel(x, m uint64) uint64 {
	sum, maybe := uint64(0), uint64(0)
	for k := range uint64(deadInitialVars) {
		if x != 0 {
			sum += x + k + 1
		} else {
			sum += 3*k + 1
		}
	}
	if x != 0 {
		maybe = 7
	}
	return m*sum ^ maybe
}

// TestBaselineDeadInitialListing checks on arm64 that the zeros of Vars
// set on every path before a read are neither moved into their pinned
// registers nor stored to their homes before the first branch, while the
// Vars that may read their zero keep it.
func TestBaselineDeadInitialListing(t *testing.T) {
	l := callJoinListing(t, deadInitialBuild)
	zero := regexp.MustCompile(`^\s*[0-9a-f]+  movz [XW]\d+, #0x0$`)
	branch := regexp.MustCompile(`^\s*[0-9a-f]+  (b\.|b |cbn?z |tbn?z |ret)`)
	zeros := 0
	for _, s := range strings.Split(l, "\n") {
		if branch.MatchString(s) {
			break
		}
		if zero.MatchString(s) {
			zeros++
		}
	}
	// maybe and acc, and at most one shared transit zero.
	if zeros > 3 {
		t.Errorf("%d zeros before the first branch, want at most 3 (maybe, acc):\n%s", zeros, l)
	}
}
