package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// callJoinVars is the number of Vars callJoinBuild updates, more than the
// callee-saved registers pinning can give them on any target.
const callJoinVars = 20

// callJoinBuild builds a loop over count iterations that adds to
// callJoinVars Vars, calls callee with the counter when the counter's low
// bits match sel, and then joins in a block that reads only the counter;
// the loop's next iteration and the result read every Var.
func callJoinBuild(callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		count, sel := b.Param(), b.Param()
		i, acc := b.Var(b.Const(0)), b.Var(b.Const(0))
		vs := make([]n.Var, callJoinVars)
		for k := range vs {
			vs[k] = b.Var(b.Const(uint64(k) * 3))
		}
		loop, join, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		for k, v := range vs {
			b.Set(v, b.Add(b.Get(v), b.Xor(b.Get(i), b.Const(uint64(k)+1))))
		}
		b.Branch(b.Compare(b.And(b.Get(i), b.Const(3)), ir.BranchNotEqual, sel), join)
		r := b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
		b.Set(acc, b.Add(b.Get(acc), r))
		b.Bind(join)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		s := b.Get(acc)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%7+1)), b.Get(v))
		}
		b.Return(s)
	}
}

// callJoinStraightBuild builds straight-line code that sets callJoinVars
// Vars, calls callee with x when x is odd, and joins in a block that reads
// Var 5 and branches; the result, in a later block, reads every Var.
// Outside loops no Var is pinned.
func callJoinStraightBuild(callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		acc := b.Var(b.Const(0))
		vs := make([]n.Var, callJoinVars)
		for k := range vs {
			vs[k] = b.Var(b.Xor(x, b.Const(uint64(k)*0x9e37)))
		}
		join, tail := b.NewLabel(), b.NewLabel()
		b.Branch(b.IsZero(b.And(x, b.Const(1))), join)
		b.Set(acc, b.CallC(b.ConstNative(uint64(callee)), x))
		b.Bind(join)
		b.Set(acc, b.Add(b.Get(acc), b.Get(vs[5])))
		b.Branch(b.IsZero(b.ShiftRight(x, 62)), tail)
		b.Set(acc, b.Add(b.Get(acc), b.Const(7)))
		b.Bind(tail)
		s := b.Get(acc)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%7+1)), b.Get(v))
		}
		b.Return(s)
	}
}

// callJoinListing lowers build for arm64 at the baseline tier.
func callJoinListing(t *testing.T, build func(*n.Builder)) string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return listing
}

// stackLoad matches an arm64 listing line that loads a register from the
// stack, and jump one that branches, with its target.
var (
	stackLoad = regexp.MustCompile(`\sldr X\d+, \[SP`)
	jump      = regexp.MustCompile(`\s(?:b(\.\w+)?|cbn?z [XW]\d+,|tbn?z [XW]\d+, #\d+,) 0x([0-9a-f]+)$`)
)

// TestBaselineCallJoinListing checks that on arm64 a block joining a path
// that calls keeps out of caller-saved registers the Vars it does not read
// first: after the call, the path reloads only what the join reads. In
// the loop every Var the join could read is pinned, so the path reloads
// none of the Vars; in straight-line code the join reads Var 5, which the
// call path reloads and the join reads from a register.
func TestBaselineCallJoinListing(t *testing.T) {
	type line struct {
		pc   uint64
		text string
	}
	parse := func(l string) []line {
		var out []line
		for _, s := range strings.Split(l, "\n") {
			s = strings.TrimSpace(s)
			pc, err := strconv.ParseUint(strings.Fields(s + " x")[0], 16, 64)
			if err == nil && len(s) > 6 {
				out = append(out, line{pc, s})
			}
		}
		return out
	}
	// loads counts the stack loads from index i up to the next branch.
	loads := func(ls []line, i int) int {
		n := 0
		for ; i < len(ls) && !jump.MatchString(ls[i].text); i++ {
			if stackLoad.MatchString(ls[i].text) {
				n++
			}
		}
		return n
	}
	at := func(ls []line, pc uint64) int {
		for i := range ls {
			if ls[i].pc == pc {
				return i
			}
		}
		t.Fatalf("no instruction at %#x", pc)
		return 0
	}
	target := func(text string) uint64 {
		pc, _ := strconv.ParseUint(jump.FindStringSubmatch(text)[2], 16, 64)
		return pc
	}
	call := func(ls []line) int {
		for i := range ls {
			if strings.Contains(ls[i].text, " blr ") {
				return i
			}
		}
		t.Fatal("no call")
		return 0
	}

	l := callJoinListing(t, callJoinBuild(0x1000))
	ls := parse(l)
	if n := loads(ls, call(ls)+1); n > 1 {
		t.Errorf("loop: the call path reloads %d registers from the stack, want at most 1:\n%s", n, l)
	}

	l = callJoinListing(t, callJoinStraightBuild(0x1000))
	ls = parse(l)
	// The odd test skips the call: its target is the join, or a stub that
	// jumps there.
	skip := -1
	for i := range ls {
		if jump.MatchString(ls[i].text) {
			skip = at(ls, target(ls[i].text))
			break
		}
	}
	join := skip
	for i := skip; i < len(ls); i++ {
		if jump.MatchString(ls[i].text) {
			if strings.Contains(ls[i].text, " b 0x") {
				join = at(ls, target(ls[i].text))
			}
			break
		}
	}
	c := call(ls)
	path := 0
	for i := c + 1; i < join; i++ {
		if stackLoad.MatchString(ls[i].text) {
			path++
		}
	}
	if path > 1 || join <= c {
		t.Errorf("straight: the call path reloads %d registers from the stack before the join at %#x, want at most 1:\n%s", path, ls[join].pc, l)
	}
	if n := loads(ls, join); n > 1 {
		t.Errorf("straight: the join at %#x loads %d registers from the stack, want at most 1 (Var 5 stays in a register):\n%s", ls[join].pc, n, l)
	}
}
