package irconform

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"math"
	"slices"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// homeCases exercise where the optimized tier keeps values across blocks:
// label parameters listed in a different order by each label, values that
// pass through more labels than there are registers, and a two-part loop
// condition with a constant outside the immediate range.
func homeCases() []Case {
	var cases []Case
	for _, float := range []bool{false, true} {
		for _, k := range []int{3, 14, 20} {
			name := "control/rotated-labels-" + itoa(int64(k))
			if float {
				name += "-float"
			}
			perm := make([]int, k)
			for i := range perm {
				perm[i] = (i + 1) % k
			}
			cases = append(cases, Case{Name: name, Inputs: [][]uint64{{0}, {1}, {2}, {7}}, Build: rotatedLabels(perm, float)})
		}
	}
	for _, values := range []int{8, 40} {
		cases = append(cases, Case{Name: "control/label-chain-" + itoa(int64(values)), Inputs: unary(64), Build: labelChain(values, 6)})
	}
	for _, bound := range []uint64{4096, 65536, 0x12345678, 1 << 40} {
		cases = append(cases, Case{Name: "control/two-part-bound-" + itoa(int64(bound)), Inputs: [][]uint64{{bound - 1, 3}, {bound - 4, 5}, {bound - 9, 1 << 33}},
			Build: twoPartBound(bound)})
		cases = append(cases, Case{Name: "control/var-two-part-bound-" + itoa(int64(bound)), Inputs: [][]uint64{{bound - 1, 3, 7}, {bound - 6, 5, 1 << 40}, {bound - 11, 1 << 33, 9}},
			Build: built(varTwoPartBound(bound))})
	}
	for _, bits := range []uint8{32, 64} {
		for _, values := range []int{8, 20, 40} {
			for _, step := range []int{1, 3, values - 1} {
				cases = append(cases, Case{Name: "control/slot-permutation-" + itoa(int64(bits)) + "-" + itoa(int64(values)) + "-" + itoa(int64(step)),
					Inputs: [][]uint64{{0, 0}, {1, 1}, {2, 0x123456789abcdef}, {7, ^uint64(0)}, {19, 0x8000000080000000}},
					Build:  slotPermutation(bits, values, step)})
			}
		}
	}
	return cases
}

// rotatedLabels loops n (the input) times over k values; the loop body
// takes the head's values in the order perm and adds neighbours.
func rotatedLabels(perm []int, float bool) func() (*ir.SealedProgram, error) {
	return func() (*ir.SealedProgram, error) {
		k := len(perm)
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		add := ir.OpAdd
		if float {
			add = ir.OpFAdd
		}
		x := pb.Param(entry, abi.Word{Bits: 64})
		types := make([]ir.Type, k+1)
		for i := range types {
			types[i] = ir.Scalar(64)
		}
		head, body, exit := pb.NewBlock(types...), pb.NewBlock(types...), pb.NewBlock(ir.Scalar(64))
		initial := []int{x}
		for i := range k {
			bits := uint64(i + 1)
			if float {
				bits = math.Float64bits(float64(i+1) / 4)
			}
			initial = append(initial, pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: bits}))
		}
		pb.Jump(entry, head, initial...)
		n := pb.BlockParam(head, 0)
		args := []int{n}
		for _, from := range perm {
			args = append(args, pb.BlockParam(head, 1+from))
		}
		result := pb.BlockParam(head, 1)
		for i := 2; i <= k; i++ {
			result = pb.Append(head, ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: pb.BlockParam(head, i)})
		}
		pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: n}, exit, []int{result}, body, args)
		values := make([]int, k)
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
		return pb.Seal()
	}
}

// labelChain passes values values through blocks blocks, each taking all
// of them as parameters (and swapping two), and returns a hash of them.
func labelChain(values, blocks int) func() (*ir.SealedProgram, error) {
	return func() (*ir.SealedProgram, error) {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		x := pb.Param(entry, abi.Word{Bits: 64})
		types := make([]ir.Type, values)
		args := make([]int, values)
		for i := range args {
			types[i] = ir.Scalar(64)
			c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(i)*0x9e3779b97f4a7c15 + 1})
			args[i] = pb.Append(entry, ir.Instruction{Op: ir.OpMul, Bits: 64, A: x, B: c})
		}
		from := entry
		for block := range blocks {
			next := pb.NewBlock(types...)
			pb.Jump(from, next, slices.Clone(args)...)
			for i := range args {
				args[i] = pb.BlockParam(next, i)
			}
			i, j := block%values, (3*block+1)%values
			args[i], args[j] = args[j], args[i]
			args[i] = pb.Append(next, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: args[i], B: args[j]})
			from = next
		}
		sum := args[0]
		for i, v := range args[1:] {
			scaled := pb.Append(from, ir.Instruction{Op: ir.OpMul, Bits: 64, A: v, B: pb.Append(from, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(2*i + 3)})})
			sum = pb.Append(from, ir.Instruction{Op: ir.OpXor, Bits: 64, A: sum, B: scaled})
		}
		pb.Return(from, sum)
		return pb.Seal()
	}
}

// twoPartBound counts i up from its first input until i == bound or
// (a & 7) == 7, wao's loop condition with its poll folded in.
func twoPartBound(bound uint64) func() (*ir.SealedProgram, error) {
	return func() (*ir.SealedProgram, error) {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		x, y := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
		s := ir.Scalar(64)
		head, exit := pb.NewBlock(s, s, s, s), pb.NewBlock(s, s)
		pb.Jump(entry, head, x, y, x, y)
		i, a, b, c := pb.BlockParam(head, 0), pb.BlockParam(head, 1), pb.BlockParam(head, 2), pb.BlockParam(head, 3)
		one := pb.Append(head, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
		seven := pb.Append(head, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 7})
		i2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: i, B: one})
		a2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: a, B: b})
		b2 := pb.Append(head, ir.Instruction{Op: ir.OpXor, Bits: 64, A: b, B: c})
		c2 := pb.Append(head, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: c, B: i2})
		g := pb.Append(head, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: a2, B: seven})
		predicate := &ir.PredicateExpr{Kind: ir.PredicateAnd,
			Left:  &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: i2, Immediate: int64(bound)},
			Right: &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: g, Immediate: 7}}
		pb.Branch(head, predicate, head, []int{i2, a2, b2, c2}, exit, []int{i2, pb.Append(head, ir.Instruction{Op: ir.OpXor, Bits: 64, A: a2, B: c2})})
		pb.Return(exit, pb.Append(exit, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: pb.BlockParam(exit, 0), B: pb.BlockParam(exit, 1)}))
		return pb.Seal()
	}
}

// varTwoPartBound keeps Vars in their homes across a loop whose back edge
// tests i != bound && (a & 0xff) != 0x55. Where the target cannot compare
// bound in one instruction, the comparison loads it into a free register,
// which must not be a Var's home.
func varTwoPartBound(bound uint64) func(b *nyanjit.Builder) {
	return func(b *nyanjit.Builder) {
		start, y, z := b.Param(), b.Param(), b.Param()
		i, a, c, d := b.Var(start), b.Var(y), b.Var(z), b.Var(b.Xor(y, z))
		loop := b.NewLabel()
		b.Bind(loop)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Set(a, b.Add(b.Mul(b.Get(a), b.Const(3)), b.Get(i)))
		b.Set(c, b.Xor(b.Get(c), b.Get(a)))
		b.Set(d, b.Add(b.Get(d), b.Get(c)))
		b.Branch(b.CompareImmediate(b.Get(i), ir.BranchNotEqual, int64(bound)).And(
			b.CompareImmediate(b.And(b.Get(a), b.Const(0xff)), ir.BranchNotEqual, 0x55)), loop)
		b.Return(b.Xor(b.Xor(b.Get(a), b.Get(c)), b.Add(b.Get(d), b.Get(i))))
	}
}

// slotPermutation rotates distinct values through a loop's parameter homes.
// Repeated rotations join a crowded class; wide 386 values use paired slots.
// The ordered hash observes each position independently, unlike a sum.
func slotPermutation(bits uint8, values, step int) func() (*ir.SealedProgram, error) {
	return func() (*ir.SealedProgram, error) {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		n := pb.Param(entry, abi.Word{Bits: 64})
		x := pb.Param(entry, abi.Word{Bits: 64})
		if bits == 32 {
			x = pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})
		}
		counterBits := uint8(64)
		if bits == 32 && step == values-1 {
			// Keep this edge on the single-word path on 386 too.
			counterBits = 32
			n = pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: n})
		}
		types := make([]ir.Type, values+1)
		types[0] = ir.Scalar(counterBits)
		args := []int{n}
		for i := range values {
			types[i+1] = ir.Scalar(bits)
			c := uint64(i+1) * 0x9e3779b97f4a7c15
			if bits == 32 {
				c &= 0xffffffff
			}
			k := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: c})
			args = append(args, pb.Append(entry, ir.Instruction{Op: ir.OpXor, Bits: bits, A: x, B: k}))
		}
		head, body, exit := pb.NewBlock(types...), pb.NewBlock(types...), pb.NewBlock(types[1:]...)
		pb.Jump(entry, head, args...)
		hp, bp := make([]int, values), make([]int, values)
		for i := range hp {
			hp[i], bp[i] = pb.BlockParam(head, i+1), pb.BlockParam(body, i+1)
		}
		hn, bn := pb.BlockParam(head, 0), pb.BlockParam(body, 0)
		pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: hn}, exit, hp, body, append([]int{hn}, hp...))
		one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: counterBits, Imm: 1})
		next := []int{pb.Append(body, ir.Instruction{Op: ir.OpSub, Bits: counterBits, A: bn, B: one})}
		for i := range values {
			next = append(next, bp[(i+step)%values])
		}
		pb.Jump(body, head, next...)
		hash := pb.BlockParam(exit, 0)
		for i := 1; i < values; i++ {
			hash = pb.Append(exit, ir.Instruction{Op: ir.OpRotateLeft, Bits: bits, A: hash, Imm: 7})
			hash = pb.Append(exit, ir.Instruction{Op: ir.OpXor, Bits: bits, A: hash, B: pb.BlockParam(exit, i)})
		}
		if bits == 32 {
			hash = pb.Append(exit, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: hash})
		}
		pb.Return(exit, hash)
		return pb.Seal()
	}
}
