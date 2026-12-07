package compile_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// callOverLimit returns a program whose one call (op, with flavor's limit
// plus one arguments) sits in a straight-line body, in a loop with a Var, or
// in a block of a control program without Vars.
func callOverLimit(op ir.Opcode, count int, shape string) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	call := func(block ir.Block, base int) int {
		args := []int{base}
		for range count {
			args = append(args, base)
		}
		return pb.Append(block, ir.Instruction{Op: op, Bits: 64, Args: args})
	}
	switch shape {
	case "straight":
		pb.Return(entry, call(entry, x))
	case "loop":
		v := pb.Var(entry, ir.Scalar(64), x)
		head, done := pb.NewBlock(), pb.NewBlock()
		pb.Jump(entry, head)
		get := pb.Append(head, ir.Instruction{Op: ir.OpGet, Bits: 64, Variable: v})
		r := call(head, get)
		pb.Append(head, ir.Instruction{Op: ir.OpSet, Bits: 64, Variable: v, A: r})
		pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: r, Condition: ir.BranchEqual}, done, nil, head, nil)
		pb.Return(done, pb.Append(done, ir.Instruction{Op: ir.OpGet, Bits: 64, Variable: v}))
	case "blocks":
		next, done := pb.NewBlock(), pb.NewBlock()
		pb.Jump(entry, next)
		r := call(next, x)
		pb.Branch(next, &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: r, Condition: ir.BranchEqual}, done, nil, done, nil)
		pb.Return(done, x)
	}
	program, err := pb.Seal()
	if err != nil {
		panic(err)
	}
	return program
}

// TestLimitErrorCallArgumentsBothTiers checks that a call with one argument
// more than the target's ABI takes fails with the same *LimitError of kind
// LimitArguments in both tiers, on every target, in each program shape.
func TestLimitErrorCallArgumentsBothTiers(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"} {
		for _, c := range []struct {
			op   ir.Opcode
			spec abi.CallSpec
		}{
			{ir.OpCallC, abi.CallSpec{Kind: abi.FunctionCall, ABI: abi.C}},
			{ir.OpCallGo, abi.CallSpec{Kind: abi.FunctionCall, ABI: abi.Go}},
			{ir.OpSyscall, abi.CallSpec{Kind: abi.SystemCall, ABI: abi.C}},
		} {
			c.spec.Architecture = arch
			// Find the limit: PreflightCall's LimitError at a large count.
			c.spec.Signature = wordsSignature(64, 64)
			_, err := compile.PreflightCall(c.spec)
			want := limitError(t, err, compile.LimitArguments)
			count := want.Limit + 1
			for _, shape := range []string{"straight", "loop", "blocks"} {
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					_, err = compile.Lower(target, callOverLimit(c.op, count, shape), compile.Func{ABI: c.spec.ABI, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
					var got *compile.LimitError
					if !errors.As(err, &got) || !errors.Is(err, compile.ErrBackendLimit) || got.Kind != compile.LimitArguments ||
						got.Needed != count || got.Limit != want.Limit || got.Arch != arch {
						t.Errorf("%s %v %s tier %d: %v, want needed %d, limit %d", arch, c.op, shape, tier, err, count, want.Limit)
					}
				}
			}
		}
	}
}
