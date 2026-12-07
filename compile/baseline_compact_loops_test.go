package compile_test

import (
	"slices"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// compactLoop is a countdown loop for PreferCompactLoops: it returns the
// loop's sum and its counter after the loop.
type compactLoop struct {
	name string
	// bits is the counter's width; body the number of additions in the
	// loop; use adds the counter to the sum.
	bits      uint8
	body      int
	use, exit bool
	// nested runs the loop inside an outer countdown of 3; side enters the
	// latch from outside the loop for odd counts; again goes back to the
	// header without the decrement once the sum is 3.
	nested, side, again bool
	// step2 counts down by two (from an even x): no compact branch.
	step2 bool
}

// program builds the loop in raw IR, the counter and sum as block
// parameters. exit leaves the loop early once the sum reaches 5.
func (c compactLoop) program() *ir.SealedProgram {
	r := newRawIR()
	pb := r.pb
	entry := pb.Entry()
	w, word := ir.Scalar(c.bits), ir.Scalar(64)
	x := pb.Param(entry, abi.Word{Bits: w.LaneBits})
	outer := entry
	outerN := -1
	if c.nested {
		outer = pb.NewBlock(word, word)
		pb.Jump(entry, outer, r.constant(entry, 64, 3), r.constant(entry, 64, 0))
		outerN = pb.BlockParam(outer, 0)
	}
	loop, done := pb.NewBlock(w, word), pb.NewBlock(word, w)
	start := r.constant(outer, 64, 0)
	step := uint64(1)
	if c.step2 {
		step = 2
	}
	if c.nested {
		start = pb.BlockParam(outer, 1)
	}
	var latch ir.Block
	if c.side {
		// The latch follows the loop, and the entry branches into it.
		latch = pb.NewBlock(w, word)
		mid := pb.NewBlock()
		pb.Branch(outer, rawIsZero(x), done, []int{start, x}, mid, nil)
		odd := r.op(mid, ir.OpAnd, c.bits, x, r.constant(mid, c.bits, 1))
		pb.Branch(mid, rawIsZero(odd), loop, []int{x, start}, latch, []int{x, start})
	} else {
		pb.Branch(outer, rawIsZero(x), done, []int{start, x}, loop, []int{x, start})
	}
	counter, sum := pb.BlockParam(loop, 0), pb.BlockParam(loop, 1)
	for i := 0; i < c.body; i++ {
		sum = r.op(loop, ir.OpAdd, 64, sum, r.constant(loop, 64, 1))
	}
	if c.use {
		wide := counter
		if c.bits < 64 {
			wide = pb.Append(loop, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: counter})
		}
		sum = r.op(loop, ir.OpAdd, 64, sum, wide)
	}
	switch {
	case c.side:
		pb.Jump(loop, latch, counter, sum)
		counter, sum = pb.BlockParam(latch, 0), pb.BlockParam(latch, 1)
	case c.exit, c.again:
		to, args, limit := done, []int{sum, counter}, uint64(5)
		if c.again {
			to, args, limit = loop, []int{counter, sum}, 3
		}
		latch = pb.NewBlock()
		pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: sum, WithValue: true, Other: r.constant(loop, 64, limit)},
			to, args, latch, nil)
	default:
		latch = loop
	}
	next := r.op(latch, ir.OpSub, c.bits, counter, r.constant(latch, c.bits, step))
	pb.Branch(latch, &ir.PredicateExpr{Kind: ir.PredicateNot, Left: rawIsZero(next)}, loop, []int{next, sum}, done, []int{sum, next})
	result := r.params(done, 2)
	if c.bits < 64 {
		result[1] = pb.Append(done, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result[1]})
	}
	if !c.nested {
		pb.Return(done, result[0], result[1])
		return r.seal()
	}
	after := pb.NewBlock(word, word)
	m := r.op(done, ir.OpSub, 64, outerN, r.constant(done, 64, 1))
	pb.Branch(done, rawIsZero(m), after, []int{result[0], m}, outer, []int{m, result[0]})
	ends := r.params(after, 2)
	pb.Return(after, ends[0], ends[1])
	return r.seal()
}

// ctr reports whether ppc64le makes the loop a CTR loop.
func (c compactLoop) ctr() bool {
	return c.bits == 64 && !c.use && !c.exit && !c.side && !c.again && !c.step2
}

func compactLoops() []compactLoop {
	return []compactLoop{
		{name: "count", bits: 64, body: 1},
		{name: "count32", bits: 32, body: 1},
		{name: "use", bits: 64, body: 1, use: true},
		{name: "exit", bits: 64, body: 1, exit: true},
		{name: "nested", bits: 64, body: 2, nested: true},
		{name: "side", bits: 64, body: 1, side: true},
		{name: "again", bits: 64, body: 1, again: true},
		{name: "step2", bits: 64, body: 1, step2: true},
		{name: "long", bits: 64, body: 9000},
	}
}

// TestBaselineCompactLoopsListing checks the baseline tier's countdown
// branches with PreferCompactLoops: CBZ or CBNZ without SUBS on arm64, where
// the countdown keeps SUBS without the option, BEQZ or BNEZ on loong64 with
// or without it, and on ppc64le CTR loops (MTCTR, BDNZ, or BDZ over a B out of
// BC's reach) where the body leaves the counter and CTR alone and has no
// early exit; amd64 and riscv64 keep their code (386 returns no pair).
func TestBaselineCompactLoopsListing(t *testing.T) {
	for _, c := range compactLoops() {
		p := c.program()
		for _, arch := range []string{"arm64", "loong64", "ppc64le", "amd64", "riscv64"} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
			if err != nil {
				t.Fatal(err)
			}
			var listings [2]string
			for k, compact := range []bool{false, true} {
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, PreferCompactLoops: compact})
				if err != nil {
					t.Fatalf("%s %s: %v", c.name, arch, err)
				}
				if listings[k], err = u.Listing(); err != nil {
					t.Fatal(err)
				}
				ctr := slices.Contains(u.Report().ClobberedSpecialRegisters(), "CTR")
				if want := compact && arch == "ppc64le" && c.ctr(); ctr != want {
					t.Errorf("%s %s compact=%v: CTR clobbered %v, want %v", c.name, arch, compact, ctr, want)
				}
			}
			plain, l := listings[0], listings[1]
			has := func(s string) bool { return strings.Contains(l, s) }
			switch {
			case c.step2:
				if l != plain {
					t.Errorf("%s %s: PreferCompactLoops changed the code:\n%s", c.name, arch, l)
				}
			case arch == "arm64":
				// Other zero tests branch with CBZ or CBNZ either way
				// (zeroTestBranch); without the option the countdown keeps
				// the flags of its SUBS.
				if !has("cbnz ") && !has("cbz ") || has("subs ") || !strings.Contains(plain, "subs ") {
					t.Errorf("%s arm64: want CBZ or CBNZ and no SUBS with PreferCompactLoops, SUBS without:\n%s\nwithout:\n%s", c.name, l, plain)
				}
			case arch == "loong64":
				// LA64 has no flags: every zero test branches with BEQZ or
				// BNEZ (zeroTestBranch), with or without the option.
				zero := func(s string) int { return strings.Count(s, "bnez ") + strings.Count(s, "beqz ") }
				if zero(l) == 0 || zero(l) != zero(plain) {
					t.Errorf("%s loong64: want BEQZ or BNEZ with and without PreferCompactLoops:\n%s\nwithout:\n%s", c.name, l, plain)
				}
			case arch == "ppc64le":
				ctr := c.ctr()
				if n := strings.Count(l, "mtctr "); ctr && n != 1 || !ctr && n != 0 || strings.Contains(plain, "mtctr ") {
					t.Errorf("%s ppc64le: %d MTCTR:\n%s", c.name, n, l)
				}
				back := "bdnz "
				if c.body > 1000 {
					back = "bdz "
				}
				if ctr && (!has(back) || strings.Count(l, "cmpdi ") != strings.Count(plain, "cmpdi ")-1) {
					t.Errorf("%s ppc64le: want %q in place of the latch's compare:\n%s", c.name, back, l)
				}
			default:
				if l != plain {
					t.Errorf("%s %s: PreferCompactLoops changed the code:\n%s", c.name, arch, l)
				}
			}
		}
	}
}

// TestBaselineCompactLoopsKeepCallsAndCounters checks that ppc64le keeps
// the compare of a countdown whose body calls (which writes CTR) or whose
// Var counter the body reads.
func TestBaselineCompactLoopsKeepCallsAndCounters(t *testing.T) {
	for _, call := range []bool{false, true} {
		b := n.NewBuilder()
		x := b.Param()
		counter, sum := b.Var(x), b.Var(b.Const(0))
		top := b.NewLabel()
		b.Bind(top)
		v := b.Const(3)
		if call {
			v = b.CallC(b.ConstNative(0x1000), b.Get(sum))
		} else {
			v = b.Get(counter)
		}
		b.Set(sum, b.Add(b.Get(sum), v))
		b.Set(counter, b.Sub(b.Get(counter), b.Const(1)))
		b.Branch(b.IsZero(b.Get(counter)).Not(), top)
		b.Return(b.Get(sum))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}, PreferCompactLoops: true})
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(l, "bdnz ") || strings.Contains(l, "bdz ") {
			t.Errorf("call=%v: CTR loop:\n%s", call, l)
		}
	}
}
