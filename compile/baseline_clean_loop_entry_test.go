package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

// cleanEntryBuild builds a loop over count iterations that reads
// callJoinVars Vars it never sets, adds them to acc, and calls callee when
// the counter's low bits match sel; the other path skips the call and
// both join in a block that increments the counter.
func cleanEntryBuild(callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		count, sel := b.Param(), b.Param()
		i, acc := b.Var(b.Const(0)), b.Var(b.Const(0))
		vs := make([]n.Var, callJoinVars)
		for k := range vs {
			vs[k] = b.Var(b.Xor(count, b.Const(uint64(k)*0x9e37)))
		}
		loop, join, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		s := b.Get(acc)
		for _, v := range vs {
			s = b.Add(b.ShiftLeft(s, 1), b.Get(v))
		}
		b.Set(acc, s)
		b.Branch(b.Compare(b.And(b.Get(i), b.Const(3)), ir.BranchNotEqual, sel), join)
		b.Set(acc, b.Add(b.Get(acc), b.CallC(b.ConstNative(uint64(callee)), b.Get(i))))
		b.Bind(join)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		b.Return(b.Get(acc))
	}
}

// stackStore matches an arm64 listing line that stores a register to the
// stack.
var stackStore = regexp.MustCompile(`\s(?:str|stp) [XW]\d+, (?:[XW]\d+, )?\[SP`)

// TestBaselineCleanLoopEntry checks that on arm64 the Vars a loop with a
// call reads but never sets enter it with their homes valid: the loop
// stores only the Vars it sets (the counter and acc), not, on every
// iteration, each read-only Var that a caller-saved register holds when the
// call or the join after it evicts it.
func TestBaselineCleanLoopEntry(t *testing.T) {
	l := callJoinListing(t, cleanEntryBuild(0x1000))
	type line struct {
		pc   uint64
		text string
	}
	var ls []line
	for _, s := range strings.Split(l, "\n") {
		s = strings.TrimSpace(s)
		pc, err := strconv.ParseUint(strings.Fields(s + " x")[0], 16, 64)
		if err == nil && len(s) > 6 {
			ls = append(ls, line{pc, s})
		}
	}
	// The loop runs from the back edge's target to the back edge, and its
	// stubs follow the body's last jump back.
	head, back := uint64(0), uint64(0)
	for _, x := range ls {
		if m := jump.FindStringSubmatch(x.text); m != nil {
			if to, _ := strconv.ParseUint(m[2], 16, 64); to < x.pc && x.pc > back {
				head, back = to, x.pc
			}
		}
	}
	if back == 0 {
		t.Fatalf("no back edge:\n%s", l)
	}
	stores := 0
	for _, x := range ls {
		if x.pc >= head && x.pc <= back && stackStore.MatchString(x.text) {
			stores++
		}
	}
	// Each of the two paths to the join may store the counter and acc,
	// and the call path may store them before the call.
	if stores > 6 {
		t.Errorf("the loop at %#x-%#x stores %d registers to the stack, want at most 6 (only the Vars it sets):\n%s", head, back, stores, l)
	}
}
