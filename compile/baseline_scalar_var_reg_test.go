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

// scalarVarShapes are scalarVarBuild's shapes with the light Vars their
// loop reads: "one" and "three" read 1 and 3, "many" 20; "set" also writes
// one of its 3; "exit" leaves the loop from a second block; "merge" writes
// them after the loop on one of two paths that join; "call" calls in the
// loop, so its Vars stay in their homes.
var scalarVarShapes = []struct {
	shape string
	light int
}{{"one", 1}, {"three", 3}, {"many", 20}, {"set", 3}, {"exit", 3}, {"merge", 3}, {"call", 3}}

// scalarVarBuild builds f(buf, count, callee) over the uint64 words at buf:
// ten heavy Vars, read in a loop nested two deep, take the pinned registers;
// the light Vars of shape's loop (scalarVarShapes), read once per iteration,
// do not. Every Var is set from buf at entry and read at the end, so each
// spans the whole function, as a Wasm local does. Calls at entry and after
// the light loop keep the pins to callee-saved registers, and send the
// light Vars back to their homes.
func scalarVarBuild(shape string, light int) func(*n.Builder) {
	return func(b *n.Builder) {
		buf, count, callee := b.Param(), b.Param(), b.Param()
		word := func(k int) n.Value { return b.Add(buf, b.Const(uint64(8*k))) }
		heavy := make([]n.Var, 10)
		for k := range heavy {
			heavy[k] = b.Var(b.Load64(word(k)))
		}
		lights := make([]n.Var, light)
		for k := range lights {
			lights[k] = b.Var(b.Load64(word(10 + k)))
		}
		acc, i, j := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
		b.CallC(callee, count)
		// The heavy loop: count x 4 iterations reading every heavy Var.
		outer, inner, innerDone, outerDone := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(outer)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), outerDone)
		b.Set(j, b.Const(0))
		b.Bind(inner)
		b.Branch(b.CompareImmediate(b.Get(j), ir.BranchAboveEqual, 4), innerDone)
		sum := b.Get(acc)
		for _, h := range heavy {
			sum = b.Add(b.Xor(sum, b.Get(h)), b.Get(j))
		}
		b.Set(acc, sum)
		b.Set(j, b.Add(b.Get(j), b.Const(1)))
		b.Jump(inner)
		b.Bind(innerDone)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(outer)
		b.Bind(outerDone)
		// The light loop: buf[40 + i%4] += the light Vars.
		b.Set(i, b.Const(0))
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		at := b.Add(buf, b.ShiftLeft(b.Add(b.And(b.Get(i), b.Const(3)), b.Const(40)), 3))
		v := b.Load64(at)
		for _, l := range lights {
			v = b.Add(b.RotateLeft(v, 7), b.Get(l))
		}
		b.Store64(at, v)
		switch shape {
		case "set":
			b.Set(lights[1], b.Add(b.Get(lights[1]), b.Const(3)))
		case "exit":
			b.Branch(b.CompareImmediate(b.Get(i), ir.BranchEqual, 50), done)
			b.Store64(b.Add(at, b.Const(64)), b.Add(b.Get(lights[2]), b.Get(i)))
		case "call":
			b.CallC(callee, b.Get(i))
		}
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		if shape == "merge" {
			join := b.NewLabel()
			b.Branch(b.CompareImmediate(count, ir.BranchBelow, 8), join)
			for _, l := range lights {
				b.Set(l, b.Add(b.Get(l), b.Const(5)))
			}
			b.Bind(join)
		}
		// The Vars cross a call to the end: a stale home shows.
		b.CallC(callee, count)
		total := b.Get(acc)
		for _, h := range heavy {
			total = b.Add(total, b.Get(h))
		}
		for _, l := range lights {
			total = b.Add(total, b.Get(l))
		}
		// buf stays live across the call, taking a callee-saved register.
		b.Store64(b.Add(buf, b.Const(8*79)), total)
		b.Return(total)
	}
}

// scalarStackLoads counts the arm64 loads and stores of the stack in the
// light loop:
// the last backward branch's range, apart from runs that call.
func scalarStackLoads(listing string) int {
	line := regexp.MustCompile(`^\s*([0-9a-f]+):?\s+(.*)$`)
	branch := regexp.MustCompile(`^(?:b|b\.\w+) 0x([0-9a-f]+)$`)
	type l struct {
		at   int64
		text string
	}
	var lines []l
	for _, s := range strings.Split(listing, "\n") {
		if m := line.FindStringSubmatch(s); m != nil {
			at, _ := strconv.ParseInt(m[1], 16, 64)
			lines = append(lines, l{at, m[2]})
		}
	}
	var lo, hi int64 = -1, -1
	for _, x := range lines {
		if m := branch.FindStringSubmatch(x.text); m != nil {
			to, _ := strconv.ParseInt(m[1], 16, 64)
			if to <= x.at && to > lo {
				lo, hi = to, x.at
			}
		}
	}
	count := 0
	run, calls := 0, false
	for _, x := range lines {
		if x.at < lo || x.at > hi {
			continue
		}
		if strings.HasPrefix(x.text, "blr ") {
			calls = true
		}
		if regexp.MustCompile(`^(?:ldr|str) X\d+, \[SP`).MatchString(x.text) {
			run++
		}
		if branch.MatchString(x.text) || strings.HasPrefix(x.text, "b.") || strings.HasPrefix(x.text, "cb") {
			if !calls {
				count += run
			}
			run, calls = 0, false
		}
	}
	if !calls {
		count += run
	}
	return count
}

// TestBaselineScalarVarListing checks that a call-free loop's light Vars
// enter it in registers on arm64: no stack access inside the loop,
// but for those of "many" beyond the free registers. The loop that calls
// keeps loading them.
func TestBaselineScalarVarListing(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("the Builder checks the 64-bit call target against a 32-bit host")
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range scalarVarShapes {
		b := n.NewBuilder()
		scalarVarBuild(c.shape, c.light)(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		got := scalarStackLoads(listing)
		if c.shape == "call" {
			if got == 0 {
				t.Errorf("%s: no stack access in the loop, want the Vars loaded:\n%s", c.shape, listing)
			}
			continue
		}
		// Of "many"'s 20, those beyond the free registers (all but pinFree)
		// stay in their homes, and the register pressure spills the loop
		// counter too, as it does without the rule.
		want := 0
		if c.shape == "many" {
			want = c.light - 2
		}
		if got > want {
			t.Errorf("%s: %d stack accesses in the loop, want at most %d:\n%s", c.shape, got, want, listing)
		}
	}
}
