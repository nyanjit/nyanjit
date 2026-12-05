package compile_test

import (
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
	x, y := pb.Param(e, ir.Scalar(64)), pb.Param(e, ir.Scalar(64))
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
	x, y := pb.Param(e, ir.Scalar(64)), pb.Param(e, ir.Scalar(64))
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

// TestBaselineEdgeHoistListing checks on arm64 that the taken edge's move
// runs before the branch, with no stub after the body, when its register is
// free on the other path, and keeps its stub when that path reads it.
func TestBaselineEdgeHoistListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	moveBeforeCompare := regexp.MustCompile(`(?m)\smov X\d+, X\d+\n\s*[0-9a-f]+  cmp X\d+, #7\n`)
	for _, live := range []bool{false, true} {
		p, err := edgeHoistBuild(live)
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(l), "\n")
		stub := !strings.HasSuffix(lines[len(lines)-1], "  ret")
		if hoisted := moveBeforeCompare.MatchString(l); hoisted == live || stub != live {
			t.Errorf("other path reads the register %v: move before the branch %v, stub %v:\n%s", live, hoisted, stub, l)
		}
	}
}
