package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestBaselinePredicateLazyDominators(t *testing.T) {
	for _, shared := range []bool{false, true} {
		b := n.NewBuilder()
		x := b.Param()
		producer, test, yes, no := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Jump(producer)
		b.Bind(producer)
		left, right := b.Add(x, b.Const(3)), b.Xor(x, b.Const(7))
		b.Jump(test)
		b.Bind(test)
		b.CallC(b.ConstNative(0x8000), x)
		p := b.CompareImmediate(left, ir.BranchEqual, 3)
		q := b.CompareImmediate(right, ir.BranchEqual, 7)
		predicate := p.And(q)
		if shared {
			predicate = predicate.Or(p).And(q)
		}
		b.Branch(predicate, yes)
		b.Jump(no)
		b.Bind(yes)
		b.Return(b.Const(1))
		b.Bind(no)
		b.Return(b.Const(0))
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
			for _, context := range []compile.Context{compile.ContextExternal, compile.ContextGoManaged} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{ABI: abi.C, Context: context, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
				if _, err := compile.Lower(target, program, f); err != nil {
					t.Fatalf("%s context %v shared %v: %v", arch, context, shared, err)
				}
				stream, err := compile.NewStream(target, f)
				if err != nil {
					t.Fatal(err)
				}
				if err := compile.ProgramSegments(sealedView(program), stream.Segment); err != nil {
					t.Fatal(err)
				}
				if _, err := stream.Unit(); err != nil {
					t.Fatalf("stream %s: %v", arch, err)
				}
			}
		}
	}
}
