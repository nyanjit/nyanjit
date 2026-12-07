package compile_test

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
	"math"
	"testing"
)

func loopLiteralCmp(c ir.BranchCondition, v int) *ir.PredicateExpr {
	return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v}
}
func loopLiteralSeal(t testing.TB, b *ir.ProgramBuilder) *ir.SealedProgram {
	p, err := b.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func loopLiteralProgram(t testing.TB, n, extra int, pre ...int) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	w := ir.Scalar(64)
	c := pb.Param(e, abi.Word{Bits: w.LaneBits})
	k := func(b ir.Block, v uint64) int { return pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	op := func(b ir.Block, o ir.Opcode, x, y int) int {
		return pb.Append(b, ir.Instruction{Op: o, Bits: 64, A: x, B: y})
	}
	L, X := pb.NewBlock(w, w), pb.NewBlock(w)
	init := k(e, 5)
	if len(pre) > 1 {
		for j := 0; j < pre[1]; j++ {
			init = op(e, ir.OpXor, init, op(e, ir.OpAdd, c, k(e, uint64(j+7))))
		}
	}
	pb.Branch(e, loopLiteralCmp(ir.BranchEqual, c), X, []int{c}, L, []int{c, init})
	i, a := pb.BlockParam(L, 0), pb.BlockParam(L, 1)
	a2 := op(L, ir.OpAdd, a, i)
	i2 := op(L, ir.OpSub, i, k(L, 1))
	pb.Branch(L, loopLiteralCmp(ir.BranchNotEqual, i2), L, []int{i2, a2}, X, []int{a2})
	v := pb.BlockParam(X, 0)
	if len(pre) != 0 {
		for j := 0; j < pre[0]; j++ {
			v = op(X, ir.OpXor, v, k(X, uint64(j+3)))
		}
	}
	f := pb.Append(X, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: v})
	g := pb.Append(X, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: f, B: k(X, math.Float64bits(1.2345678901234))})
	r := pb.Append(X, ir.Instruction{Op: ir.OpFToSigned, Bits: 64, A: g})
	Y, Z := pb.NewBlock(w, w), pb.NewBlock(w)
	pb.Branch(X, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: r, Other: c, WithValue: true}, Z, []int{v}, Y, []int{v, r})
	acc, rr := pb.BlockParam(Y, 0), pb.BlockParam(Y, 1)
	for j := 0; j < n; j++ {
		acc = op(Y, ir.OpAdd, acc, k(Y, uint64(j*37+1)&0x3ff))
		s := pb.Append(Y, ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: acc, Imm: 3})
		acc = op(Y, ir.OpXor, acc, s)
	}
	for j := 0; j < extra; j++ {
		acc = op(Y, ir.OpAdd, acc, k(Y, uint64(j+1)))
	}
	pb.Return(Y, op(Y, ir.OpAdd, acc, rr))
	pb.Return(Z, pb.BlockParam(Z, 0))
	return loopLiteralSeal(t, pb)
}

func loopLiteralLower(arch string, tier compile.Tier, align int, p *ir.SealedProgram) (*compile.Unit, error) {
	tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier, LoopAlignment: align})
	if err != nil {
		return nil, err
	}
	u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}, AssumePointerFree: true})
	if err != nil {
		return nil, err
	}
	_, err = u.Template() // encodes
	return u, err
}

func TestLoopAlignmentLiteralTrimIR(t *testing.T) {
	if testing.Short() {
		t.Skip("large literal-reach program")
	}
	p := loopLiteralProgram(t, 87406, 0, 3, 1)
	for _, align := range []int{0, 16, 32, 64} {
		if _, err := loopLiteralLower("arm64", compile.TierOptimized, align, p); err != nil {
			t.Errorf("alignment %d: %v", align, err)
		}
	}
}
