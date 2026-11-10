package builder

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/ir"
)

// OnesCount returns the number of set bits. Zero returns zero. The result
// retains the input's scalar width.
func (b *Builder) OnesCount(v Value) (Value, error) {
	v, err := b.materialize(v)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(v) || v.Type().Kind != ir.ScalarKind || v.Bits() > 64 {
		return Value{}, fmt.Errorf("ones count requires an in-scope scalar of at most 64 bits: %w", ErrInvalidFunction)
	}
	return b.append(instruction{Op: ir.OpOnesCount, Type: v.Type(), Bits: v.Type().LaneBits, A: v.id}), nil
}
