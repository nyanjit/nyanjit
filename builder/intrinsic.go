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
	ids := make([]int, len(args))
	for k, arg := range args {
		v, err := b.materialize(arg)
		if err != nil {
			return Value{}, err
		}
		if !b.valid(v) {
			return Value{}, fmt.Errorf("%s: argument %d out of scope: %w", id, k, ErrInvalidFunction)
		}
		ids[k] = v.id
	}
	return b.append(instruction{Op: ir.OpIntrinsic, Imm: uint64(id), Args: ids, Type: result, Bits: result.LaneBits}), nil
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
