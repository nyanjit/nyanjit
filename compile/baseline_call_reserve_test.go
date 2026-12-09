package compile_test

import (
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
)

// hotCallBuild builds a loop over vars Vars and a counter that calls
// callee in every iteration, with keep values computed before the call and
// used after it.
func hotCallBuild(callee uintptr, vars, keep int) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		vs := make([]n.Var, vars)
		for k := range vs {
			vs[k] = b.Var(b.Xor(x, b.Const(uint64(k)*0x9e37+5)))
		}
		i := b.Var(b.And(x, b.Const(7)))
		top, done := b.NewLabel(), b.NewLabel()
		b.Bind(top)
		b.Branch(b.IsZero(b.Get(i)), done)
		ks := make([]n.Value, keep)
		for k := range ks {
			ks[k] = b.Add(b.Get(vs[k%vars]), b.Const(uint64(k)<<4|1))
		}
		s := b.CallC(b.ConstNative(uint64(callee)), b.Get(vs[0]))
		for _, v := range ks {
			s = b.Xor(b.ShiftLeft(s, 1), v)
		}
		b.Set(vs[0], s)
		for k := 1; k < vars; k++ {
			b.Set(vs[k], b.Add(b.Get(vs[k]), b.Get(vs[k-1])))
		}
		b.Set(i, b.Sub(b.Get(i), b.Const(1)))
		b.Jump(top)
		b.Bind(done)
		s = b.Get(vs[0])
		for _, v := range vs[1:] {
			s = b.Add(b.ShiftLeft(s, 3), b.Get(v))
		}
		b.Return(s)
	}
}

// TestBaselineCallReserveListing checks on arm64 that a function calling
// in its loop pins Vars to all but one of the callee-saved registers.
func TestBaselineCallReserveListing(t *testing.T) {
	l := callJoinListing(t, hotCallBuild(0x1000, 8, 0))
	if saved := calleeSavedStores(l); saved != 8 {
		t.Errorf("%d callee-saved registers saved, want 8 pinned Vars:\n%s", saved, l)
	}
}

// calleeSavedStores counts the stores of X19-X28 in an arm64 listing, two
// for an STP.
func calleeSavedStores(l string) int {
	k := 0
	for _, s := range strings.Split(l, "\n") {
		f := strings.Fields(s)
		if len(f) < 3 || f[1] != "str" && f[1] != "stp" {
			continue
		}
		regs := f[2:3]
		if f[1] == "stp" && len(f) >= 4 {
			regs = f[2:4]
		}
		for _, x := range regs {
			if !strings.HasPrefix(x, "X") {
				continue
			}
			if r, err := strconv.Atoi(strings.TrimSuffix(x[1:], ",")); err == nil && r >= 19 && r <= 28 {
				k++
			}
		}
	}
	return k
}
