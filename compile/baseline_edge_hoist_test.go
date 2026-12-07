package compile_test

import (
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// edgeHoistBuild builds f(x, y): x < y goes to block B, which branches to
// join with y*3 when y != 7 and otherwise returns from R; x >= y goes
// through A, which jumps to join with x+1 first, fixing join's entry state,
// so B's taken edge must move y*3 into x+1's register. join returns its
// parameter ^ 5. With live, R returns x+1 - y, so x+1's register is still
// read on B's other path and the move cannot run before B's branch.
func edgeHoistBuild(live bool) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	k := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	a := add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: x, B: k(e, 1)})
	c := add(e, ir.Instruction{Op: ir.OpMul, Bits: 64, A: y, B: k(e, 3)})
	blkA, blkB, blkR := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	join := pb.NewBlock(ir.Scalar(64))
	pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: x, WithValue: true, Other: y}, blkB, nil, blkA, nil)
	pb.Jump(blkA, join, a)
	pb.Branch(blkB, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: y, Immediate: 7}, join, []int{c}, blkR, nil)
	r := x
	if live {
		r = a
	}
	pb.Return(blkR, add(blkR, ir.Instruction{Op: ir.OpSub, Bits: 64, A: r, B: y}))
	pb.Return(join, add(join, ir.Instruction{Op: ir.OpXor, Bits: 64, A: pb.BlockParam(join, 0), B: k(join, 5)}))
	return pb.Seal()
}

// edgeHoistModel is edgeHoistBuild in Go.
func edgeHoistModel(live bool, x, y uint64) uint64 {
	if int64(x) >= int64(y) {
		return (x + 1) ^ 5
	}
	if y != 7 {
		return (y * 3) ^ 5
	}
	if live {
		return x + 1 - y
	}
	return x - y
}

// edgeHoistLoopBuild is a counted loop whose back edge is the taken edge of
// a branch: header h(d, c0, c1, ..., acc, i) runs while i != 0 and passes
// (i-1, c0, c1, ..., acc, i-1). The exit reads h's own i, so the location
// the back edge writes i-1 to still holds a live value on the other path.
// With more parameters than registers, i, last, lives in a slot, and d,
// never read, gives the body its register, so the store to i's slot is the
// back edge's only move.
func edgeHoistLoopBuild(extra int) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	k := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	types := []ir.Type{ir.Scalar(64)}
	args := []int{x}
	for j := range extra {
		types = append(types, ir.Scalar(64))
		args = append(args, add(e, ir.Instruction{Op: ir.OpMul, Bits: 64, A: y, B: k(e, uint64(2*j+3))}))
	}
	types = append(types, ir.Scalar(64), ir.Scalar(64))
	args = append(args, y, x)
	h := pb.NewBlock(types...)
	body, exit := pb.NewBlock(), pb.NewBlock()
	pb.Jump(e, h, args...)
	acc, i := pb.BlockParam(h, extra+1), pb.BlockParam(h, extra+2)
	pb.Branch(h, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: i, Immediate: 0}, exit, nil, body, nil)
	i1 := add(body, ir.Instruction{Op: ir.OpSub, Bits: 64, A: i, B: k(body, 1)})
	next := []int{i1}
	for j := range extra {
		next = append(next, pb.BlockParam(h, 1+j))
	}
	next = append(next, acc, i1)
	pb.Branch(body, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: i1, Immediate: 0}, h, next, exit, nil)
	r := add(exit, ir.Instruction{Op: ir.OpXor, Bits: 64, A: acc, B: add(exit, ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: i, Imm: 17})})
	for j := range extra {
		r = add(exit, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: add(exit, ir.Instruction{Op: ir.OpMul, Bits: 64, A: r, B: k(exit, 0x9E3779B97F4A7C15)}), B: pb.BlockParam(h, 1+j)})
	}
	pb.Return(exit, r)
	return pb.Seal()
}

// edgeHoistLoopModel is edgeHoistLoopBuild in Go: the exit sees i = 0 when
// x is 0 and i = 1 otherwise.
func edgeHoistLoopModel(extra int, x, y uint64) uint64 {
	i := min(x, 1)
	r := y ^ (i<<17 | i>>47)
	for j := range extra {
		r = r*0x9E3779B97F4A7C15 + y*uint64(2*j+3)
	}
	return r
}

// edgeHoistFloatBuild builds f(x, y): x >= 1 goes to Q, which computes q = -(6.375 / x) as an
// integer XOR of the quotient's sign (so q lives in a general register) and
// branches on q < 0 (a deferred FP compare) to join with 10.0; otherwise R
// returns 7. x < 1 jumps to join with float(y), fixing join's parameter in
// an FP register that is free in Q. join returns its parameter's bits. On
// arm64 the compare's operand is copied to that FP register unbound, so the
// taken edge's move of 10.0 must not run before the compare (2026-12-06,
// found by nyancc's expression fuzzer).
func edgeHoistFloatBuild() (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	k := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	kf := add(e, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: y})
	P, Q, R := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	join := pb.NewBlock(ir.Scalar(64))
	pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchGreaterEqual, Value: x, Immediate: 1}, Q, nil, P, nil)
	pb.Jump(P, join, kf)
	fq := add(Q, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: x})
	d := add(Q, ir.Instruction{Op: ir.OpFDiv, Bits: 64, A: k(Q, math.Float64bits(6.375)), B: fq})
	q := add(Q, ir.Instruction{Op: ir.OpXor, Bits: 64, A: d, B: k(Q, 1<<63)})
	c := add(Q, ir.Instruction{Op: ir.OpFCompare, Bits: 64, A: q, B: k(Q, 0), Imm: uint64(ir.FloatLess)})
	pb.Branch(Q, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: c, Immediate: 0}, join, []int{k(Q, math.Float64bits(10))}, R, nil)
	pb.Return(R, k(R, 7))
	pb.Return(join, pb.BlockParam(join, 0))
	return pb.Seal()
}

// edgeHoistFloatModel is edgeHoistFloatBuild in Go.
func edgeHoistFloatModel(x int64, y uint64) uint64 {
	if x < 1 {
		return math.Float64bits(float64(int64(y)))
	}
	if -(6.375 / float64(x)) < 0 {
		return math.Float64bits(10)
	}
	return 7
}

// TestBaselineEdgeHoistListing checks on every target that the taken edge's
// move runs before the branch, with no stub after the body, when its
// register is free on the other path, and keeps its stub when that path
// reads it. On arm64 it also checks that the move precedes the compare.
func TestBaselineEdgeHoistListing(t *testing.T) {
	moveBeforeCompare := regexp.MustCompile(`(?m)\smov X\d+, X\d+\n\s*[0-9a-f]+  cmp X\d+, #7\n`)
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, live := range []bool{false, true} {
			p, err := edgeHoistBuild(live)
			if err != nil {
				t.Fatal(err)
			}
			l := edgeHoistListing(t, target, p)
			stub := !endsInReturn(l)
			hoisted := !stub
			if arch == "arm64" {
				hoisted = moveBeforeCompare.MatchString(l)
			}
			if hoisted == live || stub != live {
				t.Errorf("%s: other path reads the register %v: move before the branch %v, stub %v:\n%s", arch, live, hoisted, stub, l)
			}
		}
	}
}

// edgeHoistListing lowers p for target at the C ABI and returns its listing.
func edgeHoistListing(t *testing.T, target compile.Target, p *ir.SealedProgram) string {
	t.Helper()
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// endsInReturn reports whether listing l's last instruction is a return,
// not the jump back of an edge stub.
func endsInReturn(l string) bool {
	lines := strings.Split(strings.TrimSpace(l), "\n")
	// 386 listings have no address column.
	last := " " + strings.TrimSpace(lines[len(lines)-1])
	for _, ret := range []string{" ret", " blr", " jirl r0, r1, 0"} {
		if strings.HasSuffix(last, ret) {
			return true
		}
	}
	return false
}

// edgeHoistFlagsBuild builds f(x, y): x < y goes to block B, which computes
// s = y-7 and branches on s != 0, from the subtraction's flags where the
// target keeps them, to join with the constant 9, and otherwise returns
// s*3 from R; x >= y jumps to join with x, fixing join's entry state in x's
// register, which is free in B. join returns its parameter ^ 5.
func edgeHoistFlagsBuild() (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	k := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	blkA, blkB, blkR := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	join := pb.NewBlock(ir.Scalar(64))
	pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: x, WithValue: true, Other: y}, blkB, nil, blkA, nil)
	pb.Jump(blkA, join, x)
	s := add(blkB, ir.Instruction{Op: ir.OpSub, Bits: 64, A: y, B: k(blkB, 7)})
	pb.Branch(blkB, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: s, Immediate: 0}, join, []int{k(blkB, 9)}, blkR, nil)
	pb.Return(blkR, add(blkR, ir.Instruction{Op: ir.OpMul, Bits: 64, A: s, B: k(blkR, 3)}))
	pb.Return(join, add(join, ir.Instruction{Op: ir.OpXor, Bits: 64, A: pb.BlockParam(join, 0), B: k(join, 5)}))
	return pb.Seal()
}

// edgeHoistFlagsModel is edgeHoistFlagsBuild in Go.
func edgeHoistFlagsModel(x, y uint64) uint64 {
	if int64(x) >= int64(y) {
		return x ^ 5
	}
	if y-7 != 0 {
		return 9 ^ 5
	}
	return (y - 7) * 3
}

// TestBaselineEdgeHoistFlags checks on amd64 and 386 that a constant the
// taken edge needs stays in its stub when the branch reads the flags of
// the block's subtraction: materializing it before the branch could write
// the flags (XOR) and cost the branch its own compare.
func TestBaselineEdgeHoistFlags(t *testing.T) {
	p, err := edgeHoistFlagsBuild()
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "386"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		l := edgeHoistListing(t, target, p)
		if endsInReturn(l) {
			t.Errorf("%s: no stub:\n%s", arch, l)
		}
		if strings.Contains(l, "test ") || strings.Count(l, "cmp ") != 1 {
			t.Errorf("%s: the branch on s != 0 does not reuse the subtraction's flags:\n%s", arch, l)
		}
	}
}
