//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"fmt"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

func scenarioProgram19(seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	meta := scenarioMeta{Shape: 19, Seed: seed, Reach: map[string]int{}}
	sum := b.Xor(b.CastUnsigned(z, 64), b.ShiftLeft(b.CastUnsigned(w, 64), 32))
	// A wide value whose bits above 8 and 16 are set in the register image.
	xz := b.Mul(x, b.Or(z, b.ConstBits(32, 0x10001)))
	var trace []n.Value
	for _, width := range []uint8{8, 16} {
		a := b.CastUnsigned(x, width)
		c := b.CastUnsigned(y, width)
		values := []n.Value{
			b.Add(a, c), b.Sub(a, c), b.Mul(a, c),
			b.ShiftLeft(a, 3), b.ShiftRight(c, 2), b.ShiftRightArithmetic(a, 1),
			b.CompareValue(a, ir.BranchLess, c),
			b.CompareValue(a, ir.BranchBelow, c),
		}
		for i, value := range values {
			// a remains live after subtraction. A second-operand reuse for an
			// x86 MOV-dst-left expansion would destroy c before it is read.
			zero := b.CastUnsigned(value, 32)
			signed := b.SignExtend(b.CastUnsigned(value, 64), width)
			sum = b.Add(b.RotateLeft(sum, uint8(5+i)), b.Xor(b.CastUnsigned(zero, 64), signed))
			sum = b.Xor(sum, b.CastUnsigned(a, 64))
			trace = append(trace, zero)
			meta.Reach[fmt.Sprintf("narrow%d_unsigned32", width)]++
			meta.Reach[fmt.Sprintf("narrow%d_signed64", width)]++
		}
		for _, operation := range []string{"add", "sub", "mul", "shl", "shr", "sar", "compare_signed", "compare_unsigned"} {
			meta.Reach[fmt.Sprintf("narrow%d_%s", width, operation)]++
		}
		// Each input is a wide result narrowed just before the narrow
		// operation, so only that narrowing clears its upper register bits.
		// A producer wrongly taken as zero-extended at width leaves them set
		// in the input, and in a result whose own narrowing was dropped.
		product := b.CastUnsigned(b.Mul(x, y), width)
		sum32 := b.CastUnsigned(b.Add(xz, y), width)
		extracted := b.ExtractBits(xz, 9, width)
		wide := []n.Value{b.Mul(product, c), b.Mul(c, sum32), b.Sub(extracted, c), b.Add(sum32, product)}
		folded := b.CastUnsigned(extracted, 32)
		for i, value := range wide {
			zero := b.CastUnsigned(value, 32)
			folded = b.Add(b.RotateLeft(folded, uint8(9+i)), zero)
			trace = append(trace, zero)
		}
		sum = b.Xor(sum, b.CastUnsigned(folded, 64))
		for _, operation := range []string{"mul_product", "mul_sum", "sub_extracted", "add_sum_product"} {
			meta.Reach[fmt.Sprintf("narrow%d_wide_%s", width, operation)]++
		}
		left := b.CastUnsigned(b.Add(x, b.ConstBits(32, 37+uint64(seed))), width)
		right := b.CastUnsigned(b.Xor(y, b.ConstBits(32, 0x9357+uint64(seed))), width)
		difference := b.Sub(left, right)
		trace = append(trace, b.CastUnsigned(difference, 32))
		sum = b.Xor(sum, b.CastUnsigned(difference, 64))
		sum = b.Add(sum, b.CastUnsigned(left, 64))
		meta.Reach[fmt.Sprintf("narrow%d_sub_left_live", width)]++
	}
	// The trace contains operation results independently from the final sum.
	args := make([]n.Value, len(env.widths[0]))
	args[0] = ctx
	for i := 1; i < len(args); i++ {
		id := (i - 1 + int(seed)*7) % len(trace)
		if i == len(args)-1 {
			id = len(trace) - 1 // The isolated 16-bit subtraction reaches every trace.
		}
		args[i] = b.CastUnsigned(trace[id], env.widths[0][i])
	}
	target := b.Xor(ctx, b.ConstNative(0x5555))
	var called n.Value
	if env.goCall {
		called = b.CallGo(b.ConstNative(uintptr(env.targets[0])), args...)
	} else {
		called = b.CallCWithFloats(target, env.floats[0], args...)
	}
	meta.Calls = 1
	sum = b.Xor(sum, b.CastUnsigned(called, 64))
	sum = b.Add(sum, b.CastUnsigned(count, 64))
	b.Return(sum)
	p, err := b.Finish()
	if err == nil {
		raw := p.Clone()
		meta.Instructions, meta.Vars = len(raw.Instructions), len(raw.Variables)
	}
	return p, meta, err
}
