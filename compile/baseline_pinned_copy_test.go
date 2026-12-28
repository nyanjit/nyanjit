package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// pinnedCopyLoop builds a loop over count iterations that copies its first
// Var, a state on a load-carried recurrence, into a third Var, prev, before
// a branch. The block after the branch sets the state to the table entry
// at its last value, xored with the counter, and then stores prev to the
// table. Each of cursors cursors is read three times and set once, and a
// rare path calls callee.
func pinnedCopyLoop(t *testing.T, cursors int) *ir.SealedProgram {
	t.Helper()
	val := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	b := builder.NewBuilder()
	table, count := val(b.Param()), val(b.Param())
	state, err := b.Var(val(b.Const(1)))
	ok(err)
	i, err := b.Var(val(b.Const(0)))
	ok(err)
	prev, err := b.Var(val(b.Const(0)))
	ok(err)
	cs := make([]builder.Var, cursors)
	for k := range cs {
		cs[k], err = b.Var(val(b.Xor(count, val(b.Const(uint64(k)*0x9e37)))))
		ok(err)
	}
	loop, mid, join, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	ok(b.Bind(loop))
	ok(b.Branch(val2(t)(b.Compare(val(b.Get(i)), ir.BranchAboveEqual, count)), done))
	ok(b.Set(prev, val(b.Get(state))))
	ok(b.Branch(val2(t)(b.Compare(val(b.Get(i)), ir.BranchEqual, val(b.Const(7)))), mid))
	ok(b.Bind(mid))
	index := val(b.ShiftLeft(val(b.And(val(b.Get(state)), val(b.Const(255)))), 3))
	ok(b.Set(state, val(b.Xor(val(b.Load64(val(b.Add(table, index)))), val(b.Get(i))))))
	slot := val(b.Add(table, val(b.ShiftLeft(val(b.And(val(b.Get(i)), val(b.Const(255)))), 3))))
	ok(b.Store64(slot, val(b.Get(prev))))
	for _, c := range cs {
		ok(b.Set(c, val(b.Add(val(b.Get(c)), val(b.Xor(val(b.Get(c)), val(b.ShiftRight(val(b.Get(c)), 1))))))))
	}
	ok(b.Branch(val2(t)(b.Compare(val(b.And(val(b.Get(i)), val(b.Const(1023)))), ir.BranchNotEqual, val(b.Const(0)))), join))
	val(b.CallC(val(b.ConstNative(0x1000)), val(b.Get(i))))
	ok(b.Bind(join))
	ok(b.Set(i, val(b.Add(val(b.Get(i)), val(b.Const(1))))))
	ok(b.Jump(loop))
	ok(b.Bind(done))
	s := val(b.Get(state))
	for _, c := range cs {
		s = val(b.Add(s, val(b.Get(c))))
	}
	ok(b.Return(s))
	p, err := b.Finish()
	ok(err)
	return p
}

// TestPinnedCopyKeepsRegister checks that a Var holding a copy of a pinned
// Var's content, live across an edge into a block that sets the pinned
// Var, crosses the edge in a free register: stored to its home on the
// edge, it would be reloaded after the Set on every iteration. The copy,
// set anew in each iteration, then never needs a home. Each target gets
// enough cursors that the state's pin is contested, and few enough that a
// register is free at the edge.
func TestPinnedCopyKeepsRegister(t *testing.T) {
	for arch, cursors := range map[string]int{"amd64": 4, "arm64": 12, "riscv64": 8, "loong64": 8, "ppc64le": 12} {
		e, _ := lowerEngine(t, arch, pinnedCopyLoop(t, cursors))
		a := &e.alloc
		if a.pinReg[e.vars[0].part] < 0 {
			t.Errorf("%s: the state is not pinned", arch)
			continue
		}
		if h := a.varHome[e.vars[2].part]; h >= 0 {
			t.Errorf("%s: the copy of the pinned state has a home (slot %d)", arch, h)
		}
	}
}
