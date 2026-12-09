package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
)

// pinShareBuild builds an outer loop around loops scoped inner loops, each
// with a counter and a value of its own, more Vars than the registers that
// pinning may take. The inner loops' Vars are live in different blocks.
// Two others are live past them:
//   - v, set and read in a block of its own at the outer loop's start, so
//     that only the back edge keeps it live across the inner loops;
//   - c, declared in a scope of its own after an inner loop and read in
//     the next block, after the next inner loop's counter is set there,
//     and on a path from there that skips that loop.
//
// With fp, the inner loops' values and an accumulator are float64, read
// with constants that pinning keeps in registers too. calls C calls to
// callee run before the outer loop, outside every loop.
func pinShareBuild(loops int, fp bool, callee uintptr, calls int) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		acc := b.Var(x)
		facc := b.Var(b.Float64(0.5))
		v := b.Var(b.Const(5))
		o := b.Var(b.Add(b.And(x, b.Const(1)), b.Const(2)))
		for range calls {
			b.Set(acc, b.Xor(b.Get(acc), b.CallC(b.ConstNative(uint64(callee)), b.Get(acc))))
		}
		top, end := b.NewLabel(), b.NewLabel()
		b.Jump(top)
		b.Bind(top)
		b.Branch(b.IsZero(b.Get(o)), end)
		b.Set(acc, b.Xor(b.ShiftLeft(b.Get(acc), 1), b.Get(v)))
		b.Set(v, b.Add(b.Get(acc), b.Get(o)))
		first := b.NewLabel()
		b.Jump(first)
		b.Bind(first)
		for i := range loops {
			var c n.Var
			if i > 0 {
				b.Enter()
				c = b.Var(b.Xor(b.Get(acc), b.Const(uint64(i)<<8)))
				mid := b.NewLabel()
				b.Jump(mid)
				b.Bind(mid)
			}
			b.Enter()
			k := b.Var(b.Const(uint64(i%3 + 1)))
			if i > 0 {
				b.Set(acc, b.Add(b.Get(acc), b.Get(c)))
			}
			var t n.Var
			if fp {
				t = b.Var(b.FAdd(b.Get(facc), b.Float64(float64(i))))
			} else {
				t = b.Var(b.Xor(b.Get(acc), b.Const(uint64(i)*0x9e37)))
			}
			head, done := b.NewLabel(), b.NewLabel()
			if i > 0 {
				// Some paths skip the loop and read c once more.
				skip := b.NewLabel()
				b.Branch(b.IsZero(b.And(b.Get(acc), b.Const(4))), skip)
				b.Jump(head)
				b.Bind(skip)
				b.Set(acc, b.Xor(b.Get(acc), b.Get(c)))
				b.Jump(done)
			} else {
				b.Jump(head)
			}
			b.Bind(head)
			b.Branch(b.IsZero(b.Get(k)), done)
			if fp {
				b.Set(facc, b.FAdd(b.FMul(b.Get(facc), b.Float64(0.75)), b.Get(t)))
				b.Set(t, b.FAdd(b.Get(t), b.Float64(1.25)))
				b.Set(acc, b.Add(b.Get(acc), b.Get(k)))
			} else {
				b.Set(acc, b.Add(b.Mul(b.Get(acc), b.Const(3)), b.Get(t)))
				b.Set(t, b.Xor(b.Get(t), b.Get(k)))
			}
			b.Set(k, b.Sub(b.Get(k), b.Const(1)))
			b.Jump(head)
			b.Bind(done)
			b.Leave()
			if i > 0 {
				b.Leave()
			}
		}
		b.Set(o, b.Sub(b.Get(o), b.Const(1)))
		b.Jump(top)
		b.Bind(end)
		if fp {
			b.Return(b.Xor(b.Get(acc), b.Get(facc)))
		} else {
			b.Return(b.Get(acc))
		}
	}
}

// stackAccess matches an arm64 listing line that loads or stores a
// register at the stack, with its offset.
var stackAccess = regexp.MustCompile(`\s(ldr|str|ldur|stur) [XD]\d+, \[SP(, #(-?\d+))?\]`)

// bodyStackAccesses counts the stack accesses of an arm64 listing other
// than those at the slots its prologue (the leading stores and the frame
// pointer's setup) saves registers in.
func bodyStackAccesses(l string) int {
	saved := map[string]bool{}
	prologue, k := true, 0
	for _, line := range strings.Split(l, "\n") {
		m := stackAccess.FindStringSubmatch(line)
		if prologue && (m == nil && !strings.Contains(line, "X29") || m != nil && m[1] != "str" && m[1] != "stur") {
			prologue = false
		}
		switch {
		case m == nil:
		case prologue || strings.Contains(line, "]!") || strings.Contains(line, "], #"):
			saved[m[3]] = true
		case !saved[m[3]]:
			k++
		}
	}
	return k
}

// TestBaselinePinShareListing checks on arm64 that Vars live in different
// blocks share pinned registers where there are more of them than
// registers: none of pinShareBuild's Vars waits in memory.
func TestBaselinePinShareListing(t *testing.T) {
	for _, fp := range []bool{false, true} {
		// Constant initial values stay unstored, as the test counts the
		// stack accesses pinning removes (SkipDeadVarInitializers).
		l := deadInitialLower(t, pinShareBuild(40, fp, 0, 0), true, false)
		if k := bodyStackAccesses(l); k != 0 {
			t.Errorf("fp %v: %d stack accesses, want 0:\n%s", fp, k, l)
		}
	}
}
