package compile_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

var codegenTargets = []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"}

// twoPartBackEdge is a loop with four loop-carried values whose back edge
// tests i != bound && g != 7, wao's loop condition with its preemption poll.
func twoPartBackEdge(bound uint64) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	y := pb.Param(entry, abi.Word{Bits: 64})
	s64 := ir.Scalar(64)
	head, exit := pb.NewBlock(s64, s64, s64, s64), pb.NewBlock(s64)
	zero := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64})
	pb.Jump(entry, head, zero, x, y, zero)
	i, a, b, c := pb.BlockParam(head, 0), pb.BlockParam(head, 1), pb.BlockParam(head, 2), pb.BlockParam(head, 3)
	one := pb.Append(head, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	i2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: i, B: one})
	a2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: a, B: b})
	b2 := pb.Append(head, ir.Instruction{Op: ir.OpXor, Bits: 64, A: b, B: c})
	c2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: c, B: i2})
	g := pb.Append(head, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: a2, B: one})
	predicate := &ir.PredicateExpr{Kind: ir.PredicateAnd,
		Left:  &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: i2, Immediate: int64(bound)},
		Right: &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: g, Immediate: 7}}
	pb.Branch(head, predicate, head, []int{i2, a2, b2, c2}, exit, []int{a2})
	r := pb.BlockParam(exit, 0)
	pb.Return(exit, pb.Append(exit, ir.Instruction{Op: ir.OpXor, Bits: 64, A: r, B: x}))
	program, err := pb.Seal()
	if err != nil {
		panic(err)
	}
	return program
}

// TestTwoPartBranchLargeImmediate checks that a two-part branch condition
// with a constant outside -4095..4095 keeps its edge values in their
// register homes, as a constant inside the range does, instead of
// allocating the block again with the values staged through stack slots.
func TestTwoPartBranchLargeImmediate(t *testing.T) {
	for _, arch := range codegenTargets {
		for _, harden := range []bool{false, true} {
			stats := func(bound uint64) (abi.LoweringStats, bool) {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, twoPartBackEdge(bound), compile.Func{ABI: abi.C, Harden: harden,
					Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
				if harden && errors.Is(err, compile.ErrUnsupported) {
					return abi.LoweringStats{}, false
				}
				if err != nil {
					t.Fatalf("%s bound %d: %v", arch, bound, err)
				}
				if _, err := u.Listing(); err != nil {
					t.Fatalf("%s bound %d listing: %v", arch, bound, err)
				}
				return u.Report().LoweringStats(), true
			}
			small, ok := stats(100)
			if !ok {
				continue
			}
			for _, bound := range []uint64{4096, 65536, 0x12345678} {
				if large, _ := stats(bound); large.Retries != small.Retries {
					t.Errorf("%s harden %v bound %#x: %d allocation retries, %d with bound 100", arch, harden, bound, large.Retries, small.Retries)
				}
			}
		}
	}
}

// rotatedLoop is a loop whose head passes its k values to the body in the
// order perm (body parameter j is head parameter perm[j]), as threading
// orders parameters differently per label. The body adds neighbours and
// jumps back with the values in head order. With float, the values are
// float64 bit patterns and the body adds them with OpFAdd.
func rotatedLoop(perm []int, float bool) *ir.SealedProgram {
	k := len(perm)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	typ := ir.Scalar(64)
	add := ir.OpAdd
	if float {
		add = ir.OpFAdd
	}
	x := pb.Param(entry, abi.Word{Bits: 64})
	types := make([]ir.Type, k)
	for i := range types {
		types[i] = typ
	}
	head, body, exit := pb.NewBlock(append([]ir.Type{ir.Scalar(64)}, types...)...), pb.NewBlock(append([]ir.Type{ir.Scalar(64)}, types...)...), pb.NewBlock(typ)
	initial := []int{x}
	for i := range k {
		bits := uint64(i + 1)
		if float {
			bits = math.Float64bits(float64(i + 1))
		}
		initial = append(initial, pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: bits}))
	}
	pb.Jump(entry, head, initial...)
	n := pb.BlockParam(head, 0)
	args := []int{n}
	for _, from := range perm {
		args = append(args, pb.BlockParam(head, 1+from))
	}
	pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: n}, exit, []int{pb.BlockParam(head, 1)}, body, args)
	values := make([]int, k) // body's values in head order
	for j, from := range perm {
		values[from] = pb.BlockParam(body, 1+j)
	}
	one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	next := []int{pb.Append(body, ir.Instruction{Op: ir.OpSub, Bits: 64, A: pb.BlockParam(body, 0), B: one})}
	for i := range k {
		next = append(next, pb.Append(body, ir.Instruction{Op: add, Bits: 64, A: values[i], B: values[(i+k-1)%k]}))
	}
	pb.Jump(body, head, next...)
	pb.Return(exit, pb.BlockParam(exit, 0))
	program, err := pb.Seal()
	if err != nil {
		panic(err)
	}
	return program
}

// TestLabelHomesFollowValues checks that the order in which a label lists
// its parameters does not change the code: a value keeps its home across
// the labels it passes through, so a body whose parameters are the head's
// rotated by one compiles to the same size as one in the head's order.
func TestLabelHomesFollowValues(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's label homes
	for _, arch := range codegenTargets {
		for _, float := range []bool{false, true} {
			for _, k := range []int{6, 14} {
				identity, rotated := make([]int, k), make([]int, k)
				for i := range identity {
					identity[i], rotated[i] = i, (i+1)%k
				}
				size := func(perm []int) int {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, rotatedLoop(perm, float), compile.Func{ABI: abi.C,
						Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
					if err != nil {
						t.Fatalf("%s float %v k %d: %v", arch, float, k, err)
					}
					return u.Report().CodeBytes()
				}
				if a, b := size(identity), size(rotated); a != b {
					t.Errorf("%s float %v, %d values: %d code bytes in head order, %d rotated", arch, float, k, a, b)
				}
			}
		}
	}
}

// labelChain passes values 64-bit values through blocks labels, each block
// taking all of them as parameters, and returns their sum.
func labelChain(values, blocks int) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	types := make([]ir.Type, values)
	args := make([]int, values)
	for i := range args {
		types[i] = ir.Scalar(64)
		args[i] = pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: x, B: pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(i)})})
	}
	from := entry
	for range blocks {
		next := pb.NewBlock(types...)
		pb.Jump(from, next, slices.Clone(args)...)
		for i := range args {
			args[i] = pb.BlockParam(next, i)
		}
		from = next
	}
	sum := args[0]
	for _, v := range args[1:] {
		sum = pb.Append(from, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: v})
	}
	pb.Return(from, sum)
	program, err := pb.Seal()
	if err != nil {
		panic(err)
	}
	return program
}

// TestLabelSlotsShared checks that a value passed through many labels keeps
// one slot when the registers run out, so the frame does not grow with the
// labels: before, 40 values through 300 blocks needed a new slot per block
// and parameter past the registers (two words each for 386 pairs), more than
// the spill storage limit.
func TestLabelSlotsShared(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has sibling label slot sharing (TODO.md)
	for _, arch := range codegenTargets {
		frame := func(blocks int) int {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, labelChain(40, blocks), compile.Func{ABI: abi.C,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}})
			if err != nil {
				t.Fatalf("%s, %d blocks: %v", arch, blocks, err)
			}
			return u.Report().StackBytes()
		}
		if short, long := frame(2), frame(300); short != long {
			t.Errorf("%s: %d frame bytes with 2 blocks, %d with 300", arch, short, long)
		}
	}
}

// Moving an unchanged pair through another label needs neither an
// export copy nor an edge copy, even when every argument is a pair.
func Test386ForwardedLabelPairs(t *testing.T) {
	compile.WithSSAPipeline(t)
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "386", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	size := func(blocks int) int {
		u, err := compile.Lower(target, labelChain(40, blocks), compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
		if err != nil {
			t.Fatal(err)
		}
		return u.Report().CodeBytes()
	}
	if short, long := size(2), size(100); short != long {
		t.Fatalf("forwarding 40 pairs grew code from %d to %d bytes", short, long)
	}
}
