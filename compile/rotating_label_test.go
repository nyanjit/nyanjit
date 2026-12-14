package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// rotatingLabels joins all data parameters into one class through the
// back edge. Each trip rotates them by one position.
func rotatingLabels(t *testing.T, width, blocks int) *ir.SealedProgram {
	t.Helper()
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	types := make([]ir.Type, width+1)
	args := make([]int, len(types))
	types[0] = ir.Scalar(32)
	args[0] = pb.Param(entry, abi.Word{Bits: 32})
	for i := range width {
		types[i+1] = ir.Scalar(64)
		args[i+1] = pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(i+1) * 0x100000001})
	}
	head := pb.NewBlock(types...)
	pb.Jump(entry, head, args...)
	cur := head
	for range blocks - 1 {
		next := pb.NewBlock(types...)
		pass := make([]int, len(types))
		for i := range pass {
			pass[i] = pb.BlockParam(cur, i)
		}
		pb.Jump(cur, next, pass...)
		cur = next
	}
	exit := pb.NewBlock(ir.Scalar(64))
	n := pb.BlockParam(cur, 0)
	one := pb.Append(cur, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 1})
	back := make([]int, len(types))
	back[0] = pb.Append(cur, ir.Instruction{Op: ir.OpSub, Bits: 32, A: n, B: one})
	for i := range width {
		back[i+1] = pb.BlockParam(cur, 1+(i+1)%width)
	}
	pb.Branch(cur, &ir.PredicateExpr{Condition: ir.BranchEqual, Value: n}, exit, []int{pb.BlockParam(cur, 1)}, head, back)
	pb.Return(exit, pb.BlockParam(exit, 0))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRotatingLabelFrames(t *testing.T) {
	compile.WithSSAPipeline(t)
	for _, tc := range []struct{ width, blocks int }{{16, 1024}, {32, 256}} {
		short := rotatingLabels(t, tc.width, 2)
		long := rotatingLabels(t, tc.width, tc.blocks)
		for _, arch := range []string{"amd64", "arm64"} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierOptimized})
			if err != nil {
				t.Fatal(err)
			}
			frame := func(p *ir.SealedProgram) int {
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}})
				if err != nil {
					t.Fatalf("%s width %d: %v", arch, tc.width, err)
				}
				return u.Report().StackBytes()
			}
			if a, b := frame(short), frame(long); a != b {
				t.Errorf("%s width %d: frame grew from %d to %d", arch, tc.width, a, b)
			}
		}
	}
}
