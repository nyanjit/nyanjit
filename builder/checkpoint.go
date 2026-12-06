package builder

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/ir"
)

// builderResume ends a block with ir.TermResume.
const builderResume = builderTerm(ir.TermResume)

// checkpointOperands materializes the native-width scalar operands of a
// checkpoint operation, whose last operand is the key, and returns their IDs.
// The key must not be a compile-time constant.
func (b *Builder) checkpointOperands(name string, values ...Value) ([]int, error) {
	if err := requireScalars(name, values...); err != nil {
		return nil, err
	}
	values, err := b.materializeValues(values)
	if err != nil {
		return nil, err
	}
	ids := make([]int, len(values))
	for i, v := range values {
		if !b.valid(v) || v.Type().LaneBits != NativeBits {
			return nil, fmt.Errorf("%s: operand value %d has width %d (want native width): %w", name, v.id, v.Type().LaneBits, ErrInvalidFunction)
		}
		ids[i] = v.id
	}
	if key := ids[len(ids)-1]; b.instructionOp(key) == ir.OpConst {
		return nil, fmt.Errorf("%s: key value %d is a compile-time constant; load it at run time: %w", name, key, ErrInvalidFunction)
	}
	return ids, nil
}

// Checkpoint fills the resume record at native-width address record with
// key and returns 0. A later Resume of the record with the same key returns
// from the Checkpoint a second time, with the Resume's value, unchanged. It
// writes memory, and Vars set after it have unspecified values after such a
// second return. key, a secret the program supplies at run time, must not be
// a compile-time constant; see docs/ir.md for the record, the targets and
// the contract the program keeps.
func (b *Builder) Checkpoint(record, key Value) (Value, error) {
	ids, err := b.checkpointOperands("Checkpoint", record, key)
	if err != nil {
		return Value{}, err
	}
	return b.append(instruction{Op: ir.OpCheckpoint, A: ids[0], B: ids[1], Bits: NativeBits}), nil
}

// CheckpointStart fills the resume record at record so that a Resume of it
// with the same key enters the C function at native address entry, on a
// fresh stack below stackTop, with the Resume's value as its one
// native-width argument. The function must never return. key must not be a
// compile-time constant.
func (b *Builder) CheckpointStart(record, stackTop, entry, key Value) error {
	ids, err := b.checkpointOperands("CheckpointStart", record, stackTop, entry, key)
	if err != nil {
		return err
	}
	b.append(instruction{Op: ir.OpCheckpointStart, Args: ids})
	return nil
}

// Resume ends the current block by resuming the resume record at record,
// which a Checkpoint or CheckpointStart filled with the same key, delivering
// value. It never falls through. A key that differs from the record's traps.
// Like Return, it must be called at the root scope.
func (b *Builder) Resume(record, value, key Value) error {
	if !b.canAppend() || len(b.scopes) != 1 {
		return fmt.Errorf("Resume: current block is closed or nested scope is still open: %w", ErrInvalidFunction)
	}
	ids, err := b.checkpointOperands("Resume", record, value, key)
	if err != nil {
		return err
	}
	if b.control == nil {
		// A terminator needs a control program. newLabel creates one with
		// the implicit entry label; the label it adds is dropped again.
		if b.newLabel() < 0 {
			return fmt.Errorf("Resume: %w", ErrInvalidFunction)
		}
		b.dropLastLabel()
	}
	if s := b.seg; s != nil {
		for _, id := range ids {
			s.use(id, -1)
		}
	}
	_, err = b.endControl(controlEnd{term: builderResume, result: -1, args: ids, to: -1, other: -1})
	return err
}
