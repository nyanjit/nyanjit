package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// innerLoopBuilder wraps a Builder whose errors fail t.
type innerLoopBuilder struct {
	t *testing.T
	b *builder.Builder
}

func (m innerLoopBuilder) val(v builder.Value, err error) builder.Value {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
	return v
}

func (m innerLoopBuilder) ok(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

func (m innerLoopBuilder) pred(p builder.Predicate, err error) builder.Predicate {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
	return p
}

func (m innerLoopBuilder) newVar(v builder.Value) builder.Var {
	m.t.Helper()
	x, err := m.b.Var(v)
	m.ok(err)
	return x
}

// innerCopyLoop builds an outer loop over count iterations whose first Var,
// a table decoder's state, each iteration loads from the table at the last
// state, and whose iterations each run a nested loop without calls, four
// times, over cursors Vars that it reads three times and sets once. A rare
// path of the outer loop calls a function.
func innerCopyLoop(t *testing.T, cursors int) *ir.SealedProgram {
	t.Helper()
	m := innerLoopBuilder{t, builder.NewBuilder()}
	b := m.b
	table, count := m.val(b.Param()), m.val(b.Param())
	state := m.newVar(m.val(b.Const(1)))
	i := m.newVar(m.val(b.Const(0)))
	j := m.newVar(m.val(b.Const(0)))
	cs := make([]builder.Var, cursors)
	for k := range cs {
		cs[k] = m.newVar(m.val(b.Xor(count, m.val(b.Const(uint64(k)*0x9e37)))))
	}
	loop, inner, innerDone, join, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	m.ok(b.Bind(loop))
	m.ok(b.Branch(m.pred(b.Compare(m.val(b.Get(i)), ir.BranchAboveEqual, count)), done))
	index := m.val(b.ShiftLeft(m.val(b.And(m.val(b.Get(state)), m.val(b.Const(255)))), 3))
	m.ok(b.Set(state, m.val(b.Xor(m.val(b.Load64(m.val(b.Add(table, index)))), m.val(b.Get(i))))))
	m.ok(b.Set(j, m.val(b.Const(0))))
	m.ok(b.Bind(inner))
	m.ok(b.Branch(m.pred(b.Compare(m.val(b.Get(j)), ir.BranchAboveEqual, m.val(b.Const(4)))), innerDone))
	for _, c := range cs {
		m.ok(b.Set(c, m.val(b.Add(m.val(b.Get(c)), m.val(b.Xor(m.val(b.Get(c)), m.val(b.ShiftRight(m.val(b.Get(c)), 1))))))))
	}
	m.ok(b.Set(j, m.val(b.Add(m.val(b.Get(j)), m.val(b.Const(1))))))
	m.ok(b.Jump(inner))
	m.ok(b.Bind(innerDone))
	m.ok(b.Branch(m.pred(b.Compare(m.val(b.And(m.val(b.Get(i)), m.val(b.Const(1023)))), ir.BranchNotEqual, m.val(b.Const(0)))), join))
	m.val(b.CallC(m.val(b.ConstNative(0x1000)), m.val(b.Get(i))))
	m.ok(b.Bind(join))
	m.ok(b.Set(i, m.val(b.Add(m.val(b.Get(i)), m.val(b.Const(1))))))
	m.ok(b.Jump(loop))
	m.ok(b.Bind(done))
	s := m.val(b.Get(state))
	for _, c := range cs {
		s = m.val(b.Add(s, m.val(b.Get(c))))
	}
	m.ok(b.Return(s))
	p, err := b.Finish()
	m.ok(err)
	return p
}

// TestInnerDiscountPinsOuterState checks that on arm64 the cursors of a
// nested loop without calls, which enter it in registers anyway, do not
// take every pinned register from the outer loop's load-carried state:
// counted eight times per level, ten cursors would outweigh it. arm64 is
// the target whose caller-saved registers hold the inner loop's eleven
// parts (innerDiscount's room) while the cursors outnumber the pinnable
// registers.
func TestInnerDiscountPinsOuterState(t *testing.T) {
	e, _ := lowerEngine(t, "arm64", innerCopyLoop(t, 10))
	a := &e.alloc
	if state := e.vars[0].part; a.pinReg[state] < 0 {
		t.Errorf("the outer loop's load-carried state is not pinned; pins %v", a.pinReg)
	}
}

// TestLoopHeavyParts checks that where a function that calls has more
// scalar Var parts than lparts can hold, the parts its loop accesses get
// bits, although straight-line code declared 70 others first: they enter
// the loop in registers (fixState) and innerDiscount weighs them.
func TestLoopHeavyParts(t *testing.T) {
	m := innerLoopBuilder{t, builder.NewBuilder()}
	b := m.b
	x, count := m.val(b.Param()), m.val(b.Param())
	early := make([]builder.Var, 70)
	for k := range early {
		early[k] = m.newVar(m.val(b.Xor(x, m.val(b.Const(uint64(k)+1)))))
	}
	acc := m.newVar(m.val(b.Const(0)))
	for _, v := range early {
		m.ok(b.Set(acc, m.val(b.Add(m.val(b.Get(acc)), m.val(b.Get(v))))))
	}
	i := m.newVar(m.val(b.Const(0)))
	late := make([]builder.Var, 4)
	for k := range late {
		late[k] = m.newVar(m.val(b.Xor(count, m.val(b.Const(uint64(k))))))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	m.ok(b.Bind(loop))
	m.ok(b.Branch(m.pred(b.Compare(m.val(b.Get(i)), ir.BranchAboveEqual, count)), done))
	for _, v := range late {
		m.ok(b.Set(v, m.val(b.Add(m.val(b.Get(v)), m.val(b.Get(i))))))
	}
	m.ok(b.Set(i, m.val(b.Add(m.val(b.Get(i)), m.val(b.Const(1))))))
	m.ok(b.Jump(loop))
	m.ok(b.Bind(done))
	r := m.val(b.CallC(m.val(b.ConstNative(0x1000)), m.val(b.Get(acc))))
	for _, v := range late {
		r = m.val(b.Add(r, m.val(b.Get(v))))
	}
	m.ok(b.Return(r))
	p, err := b.Finish()
	m.ok(err)
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		e, _ := lowerEngine(t, arch, p)
		a := &e.alloc
		if len(a.lparts) != 64 {
			t.Errorf("%s: %d lparts, want 64", arch, len(a.lparts))
		}
		// Vars: 70 early, acc, i, then the late ones.
		for k, v := range []int{71, 72, 73, 74, 75} {
			if p := e.vars[v].part; a.lbit[p] == 0 {
				t.Errorf("%s: loop Var %d (part %d, %d of i and late) has no lparts bit", arch, v, p, k)
			}
		}
	}
}
