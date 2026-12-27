package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// loadCarriedCursors is the number of cursor Vars loadCarriedLoop updates,
// more than the callee-saved registers pinning can give them on any target.
const loadCarriedCursors = 20

// loadCarriedLoop builds a loop over count iterations whose first Var, a
// table decoder's state, each iteration loads from the table at the last
// state, read and set once per iteration, through a third Var that holds
// the table entry within the iteration. Each of loadCarriedCursors
// cursors is read three times and set once, from its own last value
// without a load. A rare path calls callee. With dispatch, the state's
// update is one case of an eight-way switch on the counter.
func loadCarriedLoop(t *testing.T, dispatch bool) *ir.SealedProgram {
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
	entry, err := b.Var(val(b.Const(0)))
	ok(err)
	cursors := make([]builder.Var, loadCarriedCursors)
	for k := range cursors {
		cursors[k], err = b.Var(val(b.Xor(count, val(b.Const(uint64(k)*0x9e37)))))
		ok(err)
	}
	loop, join, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
	ok(b.Bind(loop))
	ok(b.Branch(val2(t)(b.Compare(val(b.Get(i)), ir.BranchAboveEqual, count)), done))
	next := b.NewLabel()
	if dispatch {
		cases := make([]builder.Label, 8)
		for k := range cases {
			cases[k] = b.NewLabel()
		}
		ok(b.Switch(val(b.And(val(b.Get(i)), val(b.Const(7)))), cases, next))
		for k := len(cases) - 1; k > 0; k-- {
			ok(b.Bind(cases[k]))
			ok(b.Set(i, val(b.Add(val(b.Get(i)), val(b.Const(uint64(k)))))))
			ok(b.Jump(next))
		}
		ok(b.Bind(cases[0]))
	}
	index := val(b.ShiftLeft(val(b.And(val(b.Get(state)), val(b.Const(255)))), 3))
	ok(b.Set(entry, val(b.Load64(val(b.Add(table, index))))))
	ok(b.Set(state, val(b.Xor(val(b.Get(entry)), val(b.Get(i))))))
	ok(b.Bind(next))
	for _, c := range cursors {
		x := val(b.Add(val(b.Get(c)), val(b.Xor(val(b.Get(c)), val(b.ShiftRight(val(b.Get(c)), 1))))))
		ok(b.Set(c, x))
	}
	ok(b.Branch(val2(t)(b.Compare(val(b.And(val(b.Get(i)), val(b.Const(1023)))), ir.BranchNotEqual, val(b.Const(0)))), join))
	val(b.CallC(val(b.ConstNative(0x1000)), val(b.Get(i))))
	ok(b.Bind(join))
	ok(b.Set(i, val(b.Add(val(b.Get(i)), val(b.Const(1))))))
	ok(b.Jump(loop))
	ok(b.Bind(done))
	s := val(b.Get(state))
	for _, c := range cursors {
		s = val(b.Add(s, val(b.Get(c))))
	}
	ok(b.Return(s))
	p, err := b.Finish()
	ok(err)
	return p
}

// val2 unwraps a predicate.
func val2(t *testing.T) func(builder.Predicate, error) builder.Predicate {
	return func(p builder.Predicate, err error) builder.Predicate {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
}

// TestLoadCarriedStatePinned checks that the state of loadCarriedLoop, on
// a load-carried recurrence, takes a pinned register from the cursors that
// outnumber the registers, although they are read more often: unpinned,
// its store and reload would join the chain each iteration waits for. The
// cursors, whose next values wait for no load, are not load-carried, and
// the table entry, on the cycle but set before it is read in each
// iteration, takes no bonus.
func TestLoadCarriedStatePinned(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		e, _ := lowerEngine(t, arch, loadCarriedLoop(t, false))
		a := &e.alloc
		state := e.vars[0].part
		if a.pinReg[state] < 0 {
			t.Errorf("%s: the load-carried state is not pinned", arch)
		}
		if len(a.carried) != len(e.partVar) {
			t.Errorf("%s: loadCarried did not run (%d of %d parts)", arch, len(a.carried), len(e.partVar))
			continue
		}
		for p := range e.partVar {
			if want := int32(p) == state; (a.carried[p] != 0) != want {
				t.Errorf("%s: part %d (Var %d) load-carried %t, want %t", arch, p, e.partVar[p], a.carried[p] != 0, want)
			}
		}
	}
}

// TestLoadCarriedDispatch checks that a loop holding a wide dispatch
// contributes no load-carried part: there each iteration runs one case.
func TestLoadCarriedDispatch(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		e, _ := lowerEngine(t, arch, loadCarriedLoop(t, true))
		for p, c := range e.alloc.carried {
			if c != 0 {
				t.Errorf("%s: part %d (Var %d) is load-carried in a dispatch loop", arch, p, e.partVar[p])
			}
		}
	}
}
