package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmOperands are two-operand inputs for the shapes, of up to 64 bits.
func wasmOperands() [][2]uint64 {
	var out [][2]uint64
	for _, x := range []uint64{0, 1, 2, 7, 0x80, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 63, ^uint64(0), 0x0123456789abcdef} {
		for _, y := range []uint64{0, 1, 3, 9, 15, 16, 0x101, 0x8000_0000_0000_0001, ^uint64(0), 0xfedcba9876543210} {
			out = append(out, [2]uint64{x, y})
		}
	}
	return out
}

// contains checks that a listing has every one of want.
func contains(want ...string) func(t *testing.T, listing string) {
	return func(t *testing.T, listing string) {
		for _, w := range want {
			if !strings.Contains(listing, w) {
				t.Errorf("no %q in\n%s", w, listing)
			}
		}
	}
}

// wasmPB is a ProgramBuilder program of two 64-bit parameters.
func wasmPB(t *testing.T, build func(pb *ir.ProgramBuilder, entry ir.Block, x, y int)) *ir.SealedProgram {
	t.Helper()
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x, y := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
	build(pb, entry, x, y)
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wasmConst(pb *ir.ProgramBuilder, b ir.Block, v uint64) int {
	return pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v})
}

func wasmBinary(pb *ir.ProgramBuilder, b ir.Block, o ir.Opcode, x, y int) int {
	return pb.Append(b, ir.Instruction{Op: o, Bits: 64, A: x, B: y})
}

// TestWasmShapes lowers control flow shapes for Wasm (loops, nested
// loops, an irreducible graph, switches, Vars across blocks, label
// parameters with cycles in their parallel copies) and compares node's
// results with irinterp's.
func TestWasmShapes(t *testing.T) {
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
	var cases []wasmCase
	add := func(name string, p *ir.SealedProgram, listing func(t *testing.T, listing string), f func(*compile.Func)) {
		cases = append(cases, wasmCase{name: name, program: p, operands: wasmOperands(), listing: listing, f: f})
	}
	add("loop", built(func(b *n.Builder, x, y n.Value) {
		// s = sum of i*x ^ i for i < y & 31, in Vars.
		i, s := b.Var(c64(b, 0)), b.Var(c64(b, 0))
		limit := b.And(y, c64(b, 31))
		head, done := b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, limit), done)
		b.Set(s, b.Add(b.Get(s), b.Xor(b.Mul(b.Get(i), x), b.Get(i))))
		b.Set(i, b.Add(b.Get(i), c64(b, 1)))
		b.Jump(head)
		b.Bind(done)
		b.Return(b.Add(b.Get(s), limit))
	}), contains("loop", "br 1"), nil)
	add("nested", built(func(b *n.Builder, x, y n.Value) {
		i, j, s := b.Var(c64(b, 0)), b.Var(c64(b, 0)), b.Var(x)
		outer, inner, next, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(outer)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, b.And(y, c64(b, 7))), done)
		b.Set(j, c64(b, 0))
		b.Bind(inner)
		b.Branch(b.Compare(b.Get(j), ir.BranchAboveEqual, b.Get(i)), next)
		b.Set(s, b.Xor(b.Mul(b.Get(s), c64(b, 3)), b.Add(b.Get(j), y)))
		b.Set(j, b.Add(b.Get(j), c64(b, 1)))
		b.Jump(inner)
		b.Bind(next)
		b.Set(i, b.Add(b.Get(i), c64(b, 1)))
		b.Jump(outer)
		b.Bind(done)
		b.Return(b.Get(s))
	}), contains("loop", "loop"), nil)
	add("irreducible", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// A and B enter each other, and the entry enters both.
		s64 := ir.Scalar(64)
		a, bb := pb.NewBlock(s64, s64), pb.NewBlock(s64, s64)
		k := wasmBinary(pb, entry, ir.OpAdd, wasmBinary(pb, entry, ir.OpAnd, y, wasmConst(pb, entry, 15)), wasmConst(pb, entry, 1))
		odd := wasmBinary(pb, entry, ir.OpAnd, x, wasmConst(pb, entry, 1))
		pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: odd}, a, []int{x, k}, bb, []int{y, k})
		step := func(from, to ir.Block, op ir.Opcode, c uint64) {
			acc, count := pb.BlockParam(from, 0), pb.BlockParam(from, 1)
			next := wasmBinary(pb, from, op, wasmBinary(pb, from, ir.OpMul, acc, wasmConst(pb, from, c)), count)
			left := wasmBinary(pb, from, ir.OpSub, count, wasmConst(pb, from, 1))
			exit := pb.NewBlock(s64)
			pb.Branch(from, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: left}, exit, []int{next}, to, []int{next, left})
			pb.Return(exit, pb.BlockParam(exit, 0))
		}
		step(a, bb, ir.OpAdd, 3)
		step(bb, a, ir.OpXor, 5)
	}), func(t *testing.T, listing string) {
		// The dispatch loop's.
		if n := strings.Count(listing, "br_table"); n != 1 {
			t.Errorf("%d br_tables, want 1:\n%s", n, listing)
		}
	}, nil)
	add("cycle", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// L(a, b, c, i) loops to L(b, c, a, i+1) and L(c, a, b, i+2): the
		// parallel copies are cycles.
		s64 := ir.Scalar(64)
		l, exit := pb.NewBlock(s64, s64, s64, s64), pb.NewBlock(s64, s64)
		pb.Jump(entry, l, x, y, wasmBinary(pb, entry, ir.OpXor, x, y), wasmConst(pb, entry, 0))
		a, b, c, i := pb.BlockParam(l, 0), pb.BlockParam(l, 1), pb.BlockParam(l, 2), pb.BlockParam(l, 3)
		mix := wasmBinary(pb, l, ir.OpAdd, wasmBinary(pb, l, ir.OpMul, a, wasmConst(pb, l, 7)), b)
		limit := wasmBinary(pb, l, ir.OpAnd, y, wasmConst(pb, l, 15))
		again, other := pb.NewBlock(), pb.NewBlock()
		pb.Branch(l, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: i, WithValue: true, Other: limit}, again, nil, exit, []int{mix, c})
		odd := wasmBinary(pb, again, ir.OpAnd, i, wasmConst(pb, again, 1))
		one := wasmBinary(pb, again, ir.OpAdd, i, wasmConst(pb, again, 1))
		two := wasmBinary(pb, again, ir.OpAdd, i, wasmConst(pb, again, 2))
		pb.Branch(again, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: odd}, l, []int{b, c, mix, one}, other, nil)
		pb.Jump(other, l, []int{c, a, b, two}...)
		pb.Return(exit, wasmBinary(pb, exit, ir.OpXor, pb.BlockParam(exit, 0), wasmBinary(pb, exit, ir.OpMul, pb.BlockParam(exit, 1), wasmConst(pb, exit, 3))))
	}), nil, nil)
	add("swap", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// L(a, b, c, i, n) loops to itself as L(b, c, a, i+1, n): the
		// parallel copy of its own parameters is a cycle.
		s64 := ir.Scalar(64)
		l, exit := pb.NewBlock(s64, s64, s64, s64, s64), pb.NewBlock(s64, s64, s64)
		pb.Jump(entry, l, x, y, wasmBinary(pb, entry, ir.OpXor, x, y), wasmConst(pb, entry, 0), wasmBinary(pb, entry, ir.OpAnd, y, wasmConst(pb, entry, 15)))
		a, b, c, i, limit := pb.BlockParam(l, 0), pb.BlockParam(l, 1), pb.BlockParam(l, 2), pb.BlockParam(l, 3), pb.BlockParam(l, 4)
		one := wasmBinary(pb, l, ir.OpAdd, i, wasmConst(pb, l, 1))
		pb.Branch(l, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: i, WithValue: true, Other: limit},
			l, []int{b, c, a, one, limit}, exit, []int{a, b, c})
		ea, eb, ec := pb.BlockParam(exit, 0), pb.BlockParam(exit, 1), pb.BlockParam(exit, 2)
		pb.Return(exit, wasmBinary(pb, exit, ir.OpAdd, wasmBinary(pb, exit, ir.OpMul, ea, wasmConst(pb, exit, 7)),
			wasmBinary(pb, exit, ir.OpXor, wasmBinary(pb, exit, ir.OpMul, eb, wasmConst(pb, exit, 3)), ec)))
	}), nil, nil)
	switchShape := func(selector func(b *n.Builder, x n.Value) n.Value) *ir.SealedProgram {
		return built(func(b *n.Builder, x, y n.Value) {
			var cases []n.Label
			for range 12 {
				cases = append(cases, b.NewLabel())
			}
			other := b.NewLabel()
			b.Switch(selector(b, x), cases, other)
			for k, l := range cases {
				b.Bind(l)
				b.Return(b.Add(y, c64(b, uint64(k*7+1))))
			}
			b.Bind(other)
			b.Return(x)
		})
	}
	tables := func(f *compile.Func) { f.MinJumpTableRanges, f.MinValueTableCases = 1, 1 }
	add("switch", switchShape(func(b *n.Builder, x n.Value) n.Value { return b.And(x, c64(b, 15)) }), contains("br_table"), tables)
	add("switch64", switchShape(func(b *n.Builder, x n.Value) n.Value { return b.Xor(x, c64(b, 1<<32)) }), contains("br_table", "i64.le_u"), tables)
	cases[len(cases)-1].operands = append(cases[len(cases)-1].operands, [][2]uint64{{1<<32 + 3, 1}, {1<<32 + 11, 2}, {1<<32 + 12, 3}, {3<<32 + 2, 4}, {1 << 32, 5}}...)
	add("switch32", switchShape(func(b *n.Builder, x n.Value) n.Value { return b.CastUnsigned(x, 32) }), contains("br_table"), tables)
	cases[len(cases)-1].operands = append(cases[len(cases)-1].operands, [][2]uint64{{1<<32 + 3, 1}, {1<<32 + 11, 2}, {1<<32 + 12, 3}, {3<<32 + 2, 4}, {1 << 32, 5}}...)
	add("switch-tree", switchShape(func(b *n.Builder, x n.Value) n.Value { return b.And(x, c64(b, 15)) }), func(t *testing.T, listing string) {
		if strings.Contains(listing, "br_table") {
			t.Errorf("a compare tree has a br_table:\n%s", listing)
		}
	}, func(f *compile.Func) { f.MinJumpTableRanges = 1000 })
	add("switch-args", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		s64 := ir.Scalar(64)
		var blocks []ir.Block
		for k := range 9 {
			bk := pb.NewBlock(s64, s64)
			blocks = append(blocks, bk)
			pb.Return(bk, wasmBinary(pb, bk, ir.OpAdd, wasmBinary(pb, bk, ir.OpMul, pb.BlockParam(bk, 0), wasmConst(pb, bk, uint64(k+2))), pb.BlockParam(bk, 1)))
		}
		cases := append(append([]ir.Block(nil), blocks[:8]...), blocks[3], blocks[3], blocks[0])
		pb.Switch(entry, wasmBinary(pb, entry, ir.OpAnd, x, wasmConst(pb, entry, 15)), cases, blocks[8], y, x)
	}), contains("br_table"), tables)
	add("vars", built(func(b *n.Builder, x, y n.Value) {
		// Vars set on some paths and read after joins.
		v, w := b.Var(x), b.Var(y)
		l1, l2, l3 := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Branch(b.Compare(x, ir.BranchBelow, y), l1)
		b.Set(v, b.Mul(b.Get(v), c64(b, 5)))
		b.Jump(l2)
		b.Bind(l1)
		b.Set(w, b.Sub(b.Get(w), b.Get(v)))
		b.Bind(l2)
		b.Branch(b.CompareImmediate(b.And(b.Get(w), c64(b, 3)), ir.BranchEqual, 0), l3)
		b.Set(v, b.Xor(b.Get(v), b.Get(w)))
		b.Bind(l3)
		b.Return(b.Add(b.Get(v), b.Mul(b.Get(w), c64(b, 3))))
	}), nil, nil)
	add("capture", built(func(b *n.Builder, x, y n.Value) {
		// A nested scope reads, after a loop of its own, values of an
		// earlier block: its captures, which its OpScopeEnter sets.
		a, c := b.Mul(x, c64(b, 3)), b.Xor(y, c64(b, 0x55))
		b.Enter()
		v, i := b.Var(c64(b, 0)), b.Var(c64(b, 0))
		head, done := b.NewLabel(), b.NewLabel()
		b.Jump(head)
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, b.And(y, c64(b, 3))), done)
		b.Set(i, b.Add(b.Get(i), c64(b, 1)))
		b.Jump(head)
		b.Bind(done)
		b.Set(v, b.Add(b.Mul(a, b.Get(i)), c))
		r := b.Get(v)
		b.Leave(r)
		b.Return(b.Add(r, a))
	}), nil, nil)
	add("narrow-vars", built(func(b *n.Builder, x, y n.Value) {
		// 8- and 16-bit values across blocks stay zero-extended.
		v := b.Var(b.CastUnsigned(x, 8))
		w := b.Var(b.CastUnsigned(y, 16))
		l := b.NewLabel()
		b.Branch(b.CompareImmediate(b.Get(v), ir.BranchBelow, 100), l)
		b.Set(v, b.Add(b.Get(v), b.ConstBits(8, 200)))
		b.Set(w, b.Mul(b.Get(w), b.ConstBits(16, 999)))
		b.Bind(l)
		b.Return(b.Add(b.CastUnsigned(b.Get(v), 64), b.CastUnsigned(b.Get(w), 64)))
	}), nil, nil)
	add("float-loop", built(func(b *n.Builder, x, y n.Value) {
		// A float carried around a loop keeps a float local.
		s, i := b.Var(b.FFromUnsigned(x, 64)), b.Var(c64(b, 0))
		head, done := b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, b.And(y, c64(b, 7))), done)
		b.Set(s, b.FMul(b.FAdd(b.Get(s), c64(b, 0x3ff8000000000000)), c64(b, 0x3fe0000000000000)))
		b.Set(i, b.Add(b.Get(i), c64(b, 1)))
		b.Jump(head)
		b.Bind(done)
		b.Return(b.Get(s))
	}), contains("(local f64", "f64.add"), nil)
	add("irreducible-switch", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// A switch enters both blocks of a cycle: the dispatch loop's
		// switch branches through one Wasm block per target.
		s64 := ir.Scalar(64)
		a, bb, exit := pb.NewBlock(s64, s64), pb.NewBlock(s64, s64), pb.NewBlock(s64)
		k := wasmBinary(pb, entry, ir.OpAdd, wasmBinary(pb, entry, ir.OpAnd, y, wasmConst(pb, entry, 7)), wasmConst(pb, entry, 1))
		pb.Switch(entry, wasmBinary(pb, entry, ir.OpAnd, x, wasmConst(pb, entry, 3)), []ir.Block{a, bb, a}, bb, x, k)
		step := func(from, to ir.Block, op ir.Opcode, c uint64) {
			acc, count := pb.BlockParam(from, 0), pb.BlockParam(from, 1)
			next := wasmBinary(pb, from, op, wasmBinary(pb, from, ir.OpMul, acc, wasmConst(pb, from, c)), count)
			left := wasmBinary(pb, from, ir.OpSub, count, wasmConst(pb, from, 1))
			pb.Branch(from, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: left}, exit, []int{next}, to, []int{next, left})
		}
		step(a, bb, ir.OpAdd, 3)
		step(bb, a, ir.OpXor, 5)
		pb.Return(exit, pb.BlockParam(exit, 0))
	}), func(t *testing.T, listing string) {
		// The dispatch loop's and the switch's.
		if n := strings.Count(listing, "br_table"); n != 2 {
			t.Errorf("%d br_tables, want 2:\n%s", n, listing)
		}
	}, tables)
	add("predicates", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// And, Or and Not of comparisons, narrow and wide.
		x8 := pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: x})
		y32 := pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: y})
		compare := func(value int, c ir.BranchCondition, other int, imm int64) *ir.PredicateExpr {
			return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: value, WithValue: other >= 0, Other: other, Immediate: imm}
		}
		p := &ir.PredicateExpr{Kind: ir.PredicateOr,
			Left: &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: compare(x, ir.BranchLess, y, 0),
				Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: compare(x8, ir.BranchEqual, -1, 7)}},
			Right: compare(y32, ir.BranchGreater, -1, -5)}
		yes, no := pb.NewBlock(), pb.NewBlock()
		pb.Branch(entry, p, yes, nil, no, nil)
		pb.Return(yes, wasmConst(pb, yes, 1))
		pb.Return(no, wasmConst(pb, no, 2))
	}), nil, nil)
	add("var128", wasmPB(t, func(pb *ir.ProgramBuilder, entry ir.Block, x, y int) {
		// A 128-bit Var: two parts.
		v := pb.Var(entry, ir.Scalar(128), x, y)
		get := func(b ir.Block, part uint64) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpGet, Variable: v, Imm: part, Bits: 64, Type: ir.Scalar(64)})
		}
		set := func(b ir.Block, part uint64, value int) {
			pb.Append(b, ir.Instruction{Op: ir.OpSet, Variable: v, Imm: part, Bits: 64, Type: ir.Scalar(64), A: value})
		}
		next := pb.NewBlock()
		lo, hi := get(entry, 0), get(entry, 1)
		set(entry, 0, hi)
		set(entry, 1, wasmBinary(pb, entry, ir.OpAdd, lo, hi))
		pb.Jump(entry, next)
		pb.Return(next, wasmBinary(pb, next, ir.OpXor, get(next, 0), wasmBinary(pb, next, ir.OpMul, get(next, 1), wasmConst(pb, next, 3))))
	}), nil, nil)
	wasmCheck(t, compile.TierOptimized, cases)
}
