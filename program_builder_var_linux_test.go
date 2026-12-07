//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package nyanjit_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// buildVarLoop builds f(n, x) with ir.ProgramBuilder Vars: a, b and i merge
// through a loop and a diamond without block parameters.
//
//	a, b := x, 1
//	for i := 0; i != n; i++ {
//		if i&1 != 0 { a += b } else { a ^= b }
//		b = b*3 + i
//	}
//	return a + b
func buildVarLoop(t *testing.T) *ir.SealedProgram {
	t.Helper()
	s64 := ir.Scalar(64)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n, x := pb.Param(entry, abi.Word{Bits: s64.LaneBits}), pb.Param(entry, abi.Word{Bits: s64.LaneBits})
	constant := func(b ir.Block, v uint64) int {
		return pb.Append(b, ir.Instruction{Op: ir.OpConst, Imm: v, Bits: 64})
	}
	binary := func(b ir.Block, o ir.Opcode, l, r int) int {
		return pb.Append(b, ir.Instruction{Op: o, A: l, B: r, Bits: 64})
	}
	get := func(b ir.Block, v int) int {
		return pb.Append(b, ir.Instruction{Op: ir.OpGet, Variable: v, Type: s64, Bits: 64})
	}
	set := func(b ir.Block, v, value int) {
		pb.Append(b, ir.Instruction{Op: ir.OpSet, Variable: v, A: value, Type: s64, Bits: 64})
	}
	one := constant(entry, 1)
	a, b, i := pb.Var(entry, s64, x), pb.Var(entry, s64, one), pb.Var(entry, s64, constant(entry, 0))
	loop, body, odd, even, latch, done := pb.NewBlock(), pb.NewBlock(), pb.NewBlock(), pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	pb.Jump(entry, loop)
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: get(loop, i), Other: n, WithValue: true}, done, nil, body, nil)
	pb.Branch(body, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: binary(body, ir.OpAnd, get(body, i), one)}, even, nil, odd, nil)
	set(odd, a, binary(odd, ir.OpAdd, get(odd, a), get(odd, b)))
	pb.Jump(odd, latch)
	set(even, a, binary(even, ir.OpXor, get(even, a), get(even, b)))
	pb.Jump(even, latch)
	iv := get(latch, i)
	set(latch, b, binary(latch, ir.OpAdd, binary(latch, ir.OpMul, get(latch, b), constant(latch, 3)), iv))
	set(latch, i, binary(latch, ir.OpAdd, iv, one))
	pb.Jump(latch, loop)
	pb.Return(done, binary(done, ir.OpAdd, get(done, a), get(done, b)))
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func varLoopWant(n, x uint64) uint64 {
	a, b := x, uint64(1)
	for i := uint64(0); i != n; i++ {
		if i&1 != 0 {
			a += b
		} else {
			a ^= b
		}
		b = b*3 + i
	}
	return a + b
}

// TestProgramBuilderVarExecution runs the Var loop in both tiers against Go
// and irinterp.
func TestProgramBuilderVarExecution(t *testing.T) {
	program := buildVarLoop(t)
	compared := 0
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		code, err := nyanjit.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatalf("tier %d: %v", tier, err)
		}
		for _, n := range []uint64{0, 1, 2, 3, 8, 17, 64, 1000} {
			for _, x := range []uint64{0, 7, 0x8000_0000_0000_0001, ^uint64(0)} {
				want := varLoopWant(n, x)
				interp, err := irinterp.Run(program, []uint64{n, x}, nil)
				if err != nil || !interp.Matches(want, 0) {
					t.Fatalf("irinterp f(%d, %#x) = %v, %v; want %#x", n, x, interp, err, want)
				}
				got, err := code.Call(uintptr(n), uintptr(x))
				if err != nil || uint64(got) != want {
					t.Errorf("tier %d: f(%d, %#x) = %#x, %v; want %#x", tier, n, x, got, err, want)
				}
				compared++
			}
		}
		code.Close()
	}
	if compared != 64 {
		t.Fatalf("compared %d inputs, want 64", compared)
	}
}
