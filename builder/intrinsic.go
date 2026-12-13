package builder

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// Intrinsic returns an inline operation with no call boundary or side effects.
func (b *Builder) Intrinsic(id intrinsic.ID, args ...Value) (Value, error) {
	var types [3]ir.Type
	if len(args) > len(types) {
		return Value{}, fmt.Errorf("%s: too many arguments: %w", id, ErrInvalidFunction)
	}
	for k, v := range args {
		types[k] = v.Type()
	}
	result, ok := id.Result(types[:len(args)]...)
	if !ok {
		return Value{}, fmt.Errorf("%s: invalid intrinsic or argument types: %w", id, ErrInvalidFunction)
	}
	var tmp [3]int
	for k, arg := range args {
		v, err := b.materialize(arg)
		if err != nil {
			return Value{}, err
		}
		if !b.valid(v) {
			return Value{}, fmt.Errorf("%s: argument %d out of scope: %w", id, k, ErrInvalidFunction)
		}
		tmp[k] = v.id
	}
	ids := b.intrinsicOperands(len(args))
	copy(ids, tmp[:len(args)])
	return b.append(instruction{Op: ir.OpIntrinsic, Imm: uint64(id), Args: ids, Type: result, Bits: result.LaneBits}), nil
}

// Allocate after materializing every argument. Appending the next
// instruction can flush a staged branch and reset its operand slab.
func (b *Builder) intrinsicOperands(n int) []int {
	if b.seg != nil && b.storageOwner == b && !b.seg.staged && n > 0 {
		return b.seg.allocInts(n)
	}
	return make([]int, n)
}

// VZeroUpper clears the upper lanes of amd64 vector registers, preserving XMM values.
// Requires AVX.
func (b *Builder) VZeroUpper() error {
	if b == nil || !b.canAppend() {
		return ErrInvalidFunction
	}
	b.append(instruction{Op: ir.OpVZeroUpper})
	return nil
}

// VZeroAll clears amd64 vector registers, spilling live values as needed.
// Requires AVX.
func (b *Builder) VZeroAll() error {
	if b == nil || !b.canAppend() {
		return ErrInvalidFunction
	}
	b.append(instruction{Op: ir.OpVZeroAll})
	return nil
}
