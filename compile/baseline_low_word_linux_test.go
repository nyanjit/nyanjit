//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineLowWordRun runs a branch on casts of 64-bit values to 32 bits
// and on the sign extensions of such casts, for every condition, and a
// 32-bit Compare of them, with garbage in the upper half of every register,
// against the interpreter. A signed condition on the zero-extended casts
// orders their images, which is unsigned.
func TestBaselineLowWordRun(t *testing.T) {
	values := []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 0x100000000, 0x180000000, 0xdeadbeef80000001, 0xffffffffffffffff, 0x1234567800000fff}
	consts := []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 0x100000001, 0xffffffff80000000}
	build := func(kind string, c ir.BranchCondition, k uint64) (*ir.SealedProgram, error) {
		pb := ir.NewProgramBuilder()
		e := pb.Entry()
		add := func(ins ir.Instruction) int { return pb.Append(e, ins) }
		x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
		cast := func(v int) int { return add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: v}) }
		sext := func(v int) int { return add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: v, Imm: 32}) }
		var left, right int
		switch kind {
		case "cast":
			left, right = cast(x), cast(y)
		case "castconst":
			left, right = cast(x), cast(add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: k}))
		case "sext":
			left, right = sext(cast(x)), sext(cast(y))
		case "sextconst":
			left, right = sext(cast(x)), sext(add(ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: k & 0xffffffff}))
		case "value":
			cmp := add(ir.Instruction{Op: ir.OpCompare, Bits: 32, Imm: uint64(c), A: cast(x), B: cast(y)})
			pb.Return(e, add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cmp}))
			return pb.Seal()
		}
		t1, f1 := pb.NewBlock(), pb.NewBlock()
		pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: left, WithValue: true, Other: right}, t1, nil, f1, nil)
		pb.Return(t1, pb.Append(t1, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}))
		pb.Return(f1, pb.Append(f1, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
		return pb.Seal()
	}
	for _, kind := range []string{"cast", "castconst", "sext", "sextconst", "value"} {
		for c := ir.BranchEqual; c <= ir.BranchAbove; c++ {
			for _, k := range consts {
				if kind != "castconst" && kind != "sextconst" && k != consts[0] {
					continue
				}
				p, err := build(kind, c, k)
				if err != nil {
					t.Fatal(err)
				}
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range values {
						for _, y := range values {
							want, err := irinterp.Run(p, []uint64{x, y}, nil)
							if err != nil {
								t.Fatal(err)
							}
							got, err := code.Call(execution.Words(x, y)...)
							if err != nil || uint64(got) != want.Lo {
								t.Fatalf("%s cond %d const %#x tier %v f(%#x, %#x) = %#x, %v; want %#x", kind, c, k, tier, x, y, uint64(got), err, want.Lo)
							}
						}
					}
					code.Close()
				}
			}
		}
	}
}
