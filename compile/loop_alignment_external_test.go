package compile_test

import (
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

func TestLoopAlignmentRealPrograms(t *testing.T) {
	programs := []struct {
		name    string
		program *ir.SealedProgram
	}{{"loops", workload.Loops(12)}, {"nested", workload.NestedLoops(8)}}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, alignment := range []int{1, 16, 32, 64} {
				for _, program := range programs {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier, LoopAlignment: alignment})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, program.program, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}, AssumePointerFree: true})
					if err != nil {
						t.Errorf("%s/%d/%d/%s lower: %v", arch, tier, alignment, program.name, err)
						continue
					}
					if _, err := u.Listing(); err != nil {
						t.Errorf("%s/%d/%d/%s listing: %v", arch, tier, alignment, program.name, err)
					}
				}
			}
		}
	}
}

func TestLoopAlignmentExecution(t *testing.T) {
	requireForeign(t)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n := pb.Param(entry, abi.Word{Bits: 64})
	loop, done := pb.NewBlock(ir.Scalar(64)), pb.NewBlock(ir.Scalar(64))
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: n}, done, []int{n}, loop, []int{n})
	v := pb.BlockParam(loop, 0)
	one := pb.Append(loop, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	next := pb.Append(loop, ir.Instruction{Op: ir.OpSub, Bits: 64, A: v, B: one})
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: next}, loop, []int{next}, done, []int{next})
	pb.Return(done, pb.BlockParam(done, 0))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, alignment := range []int{1, 16, 32, 64} {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier, LoopAlignment: alignment})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatalf("%d/%d lower: %v", tier, alignment, err)
			}
			template, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range []uintptr{0, 1, 2, 17, 1000} {
				args := []uintptr{n}
				if runtime.GOARCH == "386" {
					args = append(args, 0)
				}
				got, err := code.Call(args...)
				if err != nil || got != 0 {
					t.Errorf("%d/%d n=%d: got %d, %v", tier, alignment, n, got, err)
				}
			}
			code.Close()
		}
	}
}
