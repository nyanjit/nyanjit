package compile_test

import (
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// coldCallBuild builds a loop over four Vars, which pinVars pins, followed
// by as many conditional calls of callee as calls, outside the loop, each
// setting the first Var from its result while the other three stay live
// across it.
func coldCallBuild(callee uintptr, calls int) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		vs := make([]n.Var, 4)
		for k := range vs {
			vs[k] = b.Var(b.Xor(x, b.Const(uint64(k)*0x9e37+5)))
		}
		i := b.Var(b.And(x, b.Const(15)))
		top, done := b.NewLabel(), b.NewLabel()
		b.Bind(top)
		b.Branch(b.IsZero(b.Get(i)), done)
		b.Set(vs[0], b.Add(b.Mul(b.Get(vs[0]), b.Const(3)), b.Get(i)))
		b.Set(vs[1], b.Xor(b.Get(vs[1]), b.Get(vs[0])))
		b.Set(vs[2], b.Add(b.Get(vs[2]), b.Get(vs[1])))
		b.Set(vs[3], b.Xor(b.ShiftLeft(b.Get(vs[3]), 1), b.Get(vs[2])))
		b.Set(i, b.Sub(b.Get(i), b.Const(1)))
		b.Jump(top)
		b.Bind(done)
		for k := range calls {
			skip := b.NewLabel()
			b.Branch(b.Compare(b.And(b.ShiftRight(b.Get(vs[0]), uint8(k)), b.Const(1)), ir.BranchNotEqual, b.Const(0)), skip)
			r := b.CallC(b.ConstNative(callee), b.Add(b.Get(vs[0]), b.Const(uint64(k))))
			b.Set(vs[0], b.Xor(r, b.Const(uint64(k)<<8)))
			b.Bind(skip)
		}
		s := b.Get(vs[0])
		for _, v := range vs[1:] {
			s = b.Add(b.ShiftLeft(s, 3), b.Get(v))
		}
		b.Return(s)
	}
}

// TestBaselineColdCallListing checks on arm64 that a function whose calls
// are few and outside loops pins its Vars to caller-saved registers, saving
// no callee-saved register in the prologue, and stores and reloads them
// around each call; with more calls they stay in callee-saved registers.
func TestBaselineColdCallListing(t *testing.T) {
	saves := func(l string) int {
		k := 0
		for _, s := range strings.Split(l, "\n") {
			if f := strings.Fields(s); len(f) >= 3 && f[1] == "str" && f[2] >= "X19," && f[2] <= "X28," {
				k++
			}
		}
		return k
	}
	l := callJoinListing(t, coldCallBuild(0x1000, 1))
	if k := saves(l); k != 0 {
		t.Errorf("one call: %d callee-saved registers saved, want 0:\n%s", k, l)
	}
	if !strings.Contains(l, "blr X16\n") || !strings.Contains(l[strings.Index(l, "blr X16"):], "ldr X1") {
		t.Errorf("one call: no pinned register reloaded after the call:\n%s", l)
	}
	l = callJoinListing(t, coldCallBuild(0x1000, 5))
	if k := saves(l); k < 4 {
		t.Errorf("five calls: %d callee-saved registers saved, want the four Vars':\n%s", k, l)
	}
}
