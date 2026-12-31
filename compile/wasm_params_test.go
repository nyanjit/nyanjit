package compile_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmLocals counts the locals a Wasm listing declares, over its groups.
func wasmLocals(listing string) int {
	total := 0
	for _, line := range strings.Split(listing, "\n") {
		s := strings.TrimSpace(line)
		if !strings.HasPrefix(s, "(local ") {
			continue
		}
		count := len(strings.Fields(s)) - 1
		if k := strings.Index(s, ";; "); k >= 0 {
			fmt.Sscanf(s[k+3:], "%d", &count)
		}
		total += count
	}
	return total
}

// atMost checks that a listing declares at most locals locals and has at
// most sets local.sets.
func atMost(locals, sets int) func(t *testing.T, listing string) {
	return func(t *testing.T, listing string) {
		got, set := wasmLocals(listing), strings.Count(listing, "local.set ")+strings.Count(listing, "local.tee ")
		if got > locals {
			t.Errorf("%d locals, want at most %d", got, locals)
		}
		if set > sets {
			t.Errorf("%d local.sets and local.tees, want at most %d", set, sets)
		}
		if got > locals || set > sets {
			t.Logf("%s", listing)
		}
	}
}

// TestWasmSameParams checks that block parameters that receive one value on
// every edge, as cross-block threading makes them, read that value's local:
// no local and no copy per block. nyanheft's reproducer (a value defined at
// the entry and read after n branches) needs one local for v and reads x
// and y from the function's parameters. The other shapes run in node
// against irinterp: a value read after a chain of blocks whose code reuses
// released locals, the same around a loop and after a switch, and in raw
// IR, a parameter passed through an irreducible pair of blocks.
func TestWasmSameParams(t *testing.T) {
	built := func(build func(b *n.Builder, x, y n.Value)) *ir.SealedProgram {
		b := n.NewBuilder()
		x, y := b.ParamBits(64), b.ParamBits(64)
		build(b, x, y)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	c64 := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	// x selects the branches; y is an address in the module's page.
	operands := func(count int) [][2]uint64 {
		var out [][2]uint64
		for _, x := range []uint64{0, 1, uint64(count) / 2, uint64(count) - 1, uint64(count), 1 << 40} {
			for _, y := range []uint64{0, 64, 4096} {
				out = append(out, [2]uint64{x, y})
			}
		}
		return out
	}
	var cases []wasmCase
	for _, count := range []int{1, 10, 100} {
		// nyanheft's reproducer: only v's definition sets a local.
		cases = append(cases, wasmCase{name: fmt.Sprintf("reproducer%d", count), program: built(func(b *n.Builder, x, y n.Value) {
			v := b.Mul(x, y)
			for i := range count {
				l := b.NewLabel()
				b.Branch(b.Compare(x, ir.BranchEqual, c64(b, uint64(i))), l)
				b.Store64(y, x)
				b.Bind(l)
			}
			b.Return(v)
		}), operands: operands(count), listing: atMost(1, 1), f: func(f *compile.Func) { f.SkipDeadVarInitializers = true }})
	}
	// Each arm's temporaries take locals that the blocks before released;
	// v and w, defined at the entry, are read at the end.
	chain := built(func(b *n.Builder, x, y n.Value) {
		v, w := b.Mul(x, y), b.Xor(x, c64(b, 0x5a5a))
		acc := b.Var(c64(b, 0))
		for i := range 12 {
			l := b.NewLabel()
			b.Branch(b.Compare(b.And(x, c64(b, 15)), ir.BranchEqual, c64(b, uint64(i))), l)
			t1 := b.Add(b.Mul(y, c64(b, uint64(i)+3)), x)
			t2 := b.Xor(b.RotateLeft(t1, uint8(i+1)), b.Sub(y, t1))
			b.Set(acc, b.Add(b.Get(acc), b.Mul(t1, t2)))
			b.Bind(l)
		}
		b.Return(b.Add(b.Xor(v, b.Get(acc)), w))
	})
	// The same around a loop, whose header passes v and w to itself.
	loop := built(func(b *n.Builder, x, y n.Value) {
		v, w := b.Mul(x, y), b.Add(x, c64(b, 77))
		i, acc := b.Var(c64(b, 0)), b.Var(y)
		head, done := b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.CompareImmediate(b.Get(i), ir.BranchAboveEqual, 5), done)
		t1 := b.Mul(b.Get(acc), c64(b, 3))
		t2 := b.Xor(t1, b.RotateLeft(b.Get(i), 7))
		b.Set(acc, b.Add(b.Add(t1, t2), v))
		b.Set(i, b.Add(b.Get(i), c64(b, 1)))
		b.Jump(head)
		b.Bind(done)
		b.Return(b.Xor(b.Add(b.Get(acc), v), w))
	})
	// A switch of twelve cases (a br_table) whose cases read v and x.
	switched := built(func(b *n.Builder, x, y n.Value) {
		v := b.Mul(x, y)
		var labels []n.Label
		for range 12 {
			labels = append(labels, b.NewLabel())
		}
		otherwise := b.NewLabel()
		b.Switch(b.And(y, c64(b, 15)), labels, otherwise)
		for k, l := range labels {
			b.Bind(l)
			t1 := b.Add(b.Mul(x, c64(b, uint64(k)+2)), c64(b, uint64(k)))
			b.Return(b.Xor(b.Mul(t1, t1), v))
		}
		b.Bind(otherwise)
		b.Return(b.Add(v, x))
	})
	// v is read once where it is defined, by the branch, and again after
	// the arms: RegStackify must count the later reads.
	readOnce := built(func(b *n.Builder, x, y n.Value) {
		v := b.Mul(x, y)
		l, join := b.NewLabel(), b.NewLabel()
		b.Branch(b.Compare(v, ir.BranchAbove, c64(b, 1000)), l)
		t1 := b.Add(b.Mul(y, c64(b, 3)), x)
		b.Return(b.Xor(t1, b.RotateLeft(t1, 9)))
		b.Bind(l)
		b.Branch(b.Compare(b.And(x, c64(b, 1)), ir.BranchEqual, c64(b, 0)), join)
		b.Return(b.Xor(b.Mul(x, c64(b, 7)), y))
		b.Bind(join)
		b.Return(b.Add(v, x))
	})
	// v copies a Var, which an arm then sets: v keeps the value before.
	copied := built(func(b *n.Builder, x, y n.Value) {
		acc := b.Var(x)
		v := b.Get(acc)
		l := b.NewLabel()
		b.Branch(b.Compare(y, ir.BranchBelow, c64(b, 9)), l)
		b.Set(acc, b.Mul(y, c64(b, 5)))
		b.Bind(l)
		b.Return(b.Xor(b.Mul(v, c64(b, 3)), b.Get(acc)))
	})
	// Raw IR: A and B enter each other, and the entry enters both; both
	// pass v on (the same as v around the cycle), and their counts change.
	irreducible := wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		s64 := ir.Scalar(64)
		a, bb, exit := pb.NewBlock(s64, s64), pb.NewBlock(s64, s64), pb.NewBlock(s64)
		v := wasmBinary(pb, entry, ir.OpMul, x, y)
		k := wasmBinary(pb, entry, ir.OpAdd, wasmBinary(pb, entry, ir.OpAnd, y, wasmConst(pb, entry, 7)), wasmConst(pb, entry, 1))
		odd := wasmBinary(pb, entry, ir.OpAnd, x, wasmConst(pb, entry, 1))
		pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: odd}, a, []int{v, k}, bb, []int{v, k})
		step := func(from, to ir.Block, c uint64) {
			pv, count := pb.BlockParam(from, 0), pb.BlockParam(from, 1)
			left := wasmBinary(pb, from, ir.OpSub, count, wasmConst(pb, from, 1))
			pb.Branch(from, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: left}, exit, []int{wasmBinary(pb, from, ir.OpAdd, pv, wasmConst(pb, from, c))}, to, []int{pv, left})
		}
		step(a, bb, 3)
		step(bb, a, 5)
		pb.Return(exit, wasmBinary(pb, exit, ir.OpXor, pb.BlockParam(exit, 0), x))
	})
	// Raw IR: a loop header's p, which the latch passes on (a threaded
	// parameter that is the same as p) or increments. p and its pass-through
	// form a cycle with two outer values, so p is its own value and the
	// pass-through, found by a second round on the cycle's inner parameters,
	// is the same as p.
	phiLoop := wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		s64 := ir.Scalar(64)
		head, body, exit := pb.NewBlock(s64), pb.NewBlock(), pb.NewBlock(s64)
		limit := wasmBinary(pb, entry, ir.OpAdd, wasmBinary(pb, entry, ir.OpAnd, y, wasmConst(pb, entry, 15)), wasmConst(pb, entry, 1))
		pb.Jump(entry, head, wasmBinary(pb, entry, ir.OpAnd, x, wasmConst(pb, entry, 7)))
		p := pb.BlockParam(head, 0)
		pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchAboveEqual, Value: p, WithValue: true, Other: limit},
			exit, []int{wasmBinary(pb, head, ir.OpMul, p, wasmConst(pb, head, 3))}, body, nil)
		next := wasmBinary(pb, body, ir.OpAdd, p, wasmConst(pb, body, 1))
		pb.Branch(body, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: p, WithValue: true, Other: limit},
			head, []int{next}, head, []int{p})
		pb.Return(exit, wasmBinary(pb, exit, ir.OpXor, pb.BlockParam(exit, 0), limit))
	})
	cases = append(cases,
		wasmCase{name: "phi-loop", program: phiLoop, operands: wasmOperands(), listing: atMost(4, 5)},
		wasmCase{name: "chain", program: chain, operands: wasmOperands(), listing: atMost(8, 27)},
		wasmCase{name: "loop", program: loop, operands: wasmOperands(), listing: atMost(5, 7)},
		wasmCase{name: "switch", program: switched, operands: wasmOperands(), listing: atMost(3, 14)},
		wasmCase{name: "read-once", program: readOnce, operands: wasmOperands(), listing: atMost(2, 2)},
		wasmCase{name: "copied", program: copied, operands: wasmOperands(), listing: atMost(2, 3)},
		wasmCase{name: "irreducible", program: irreducible, operands: wasmOperands(), listing: atMost(7, 18)},
	)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		wasmCheck(t, tier, cases)
	}
}

// wasmCycleProgram is the review's program on which sameParams's first,
// optimistic fixpoint never settled: blocks 1 to 6 pass one parameter
// around cycles. Block 2 receives x*y and block 4's, block 4 x*y, block 2's
// and block 5's sum, so both are values of their own; block 1 is the same
// as block 4, and blocks 3, 5 and 6, which pass only each other and block
// 2's, are the same as block 2.
func wasmCycleProgram(t *testing.T) *ir.SealedProgram {
	return wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		s64 := ir.Scalar(64)
		b := make([]ir.Block, 7)
		b[0] = entry
		for i := 1; i < 7; i++ {
			b[i] = pb.NewBlock(s64)
		}
		p := func(i int) int { return pb.BlockParam(b[i], 0) }
		cmp := func(v int, imm int64) *ir.PredicateExpr {
			return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: v, Immediate: imm}
		}
		a := wasmBinary(pb, entry, ir.OpMul, x, y)
		br := func(from, to1 int, a1 int, to2 int, a2 int) {
			pb.Branch(b[from], cmp(a1, 3), b[to1], []int{a1}, b[to2], []int{a2})
		}
		pb.Branch(entry, cmp(x, 1), b[4], []int{a}, b[2], []int{a})
		pb.Return(b[1], p(1))
		br(2, 4, p(2), 3, p(2))
		br(3, 5, p(3), 6, p(3))
		br(4, 1, p(4), 2, p(4))
		w := wasmBinary(pb, b[5], ir.OpAdd, p(5), wasmConst(pb, b[5], 1))
		pb.Branch(b[5], cmp(p(5), 3), b[4], []int{w}, b[3], []int{p(5)})
		br(6, 5, p(6), 6, p(6))
	})
}

// TestWasmSameParamsEnd lowers wasmCycleProgram, which must finish (it
// looped forever before), with four locals: x*y, the parameters of blocks
// 2 and 4, and the irreducible graph's state. The program itself need not
// end, so it does not run.
func TestWasmSameParamsEnd(t *testing.T) {
	p := wasmCycleProgram(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		type lowered struct {
			listing string
			err     error
		}
		target := wasmTarget(t, tier)
		done := make(chan lowered, 1)
		go func() {
			l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{"f", p})
			done <- lowered{l.listing, err}
		}()
		select {
		case l := <-done:
			if l.err != nil {
				t.Fatal(l.err)
			}
			if got := wasmLocals(l.listing); got != 4 {
				t.Errorf("tier %d: %d locals, want 4\n%s", tier, got, l.listing)
			}
		case <-time.After(20 * time.Second):
			// The lowering goroutine is left running: the test fails.
			t.Fatalf("tier %d: lowering did not finish in 20 s", tier)
		}
	}
}
