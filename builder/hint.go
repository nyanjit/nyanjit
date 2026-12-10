package builder

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// Hint emits the processor hint kind (ir.HintSpinPause or ir.HintNop) at this
// point of the program: one instruction, chosen per target, that reads and
// writes no register, flag or memory the program can observe. A spin-wait
// loop gives one ir.HintSpinPause per poll. A hint is never removed, runs
// once each time control reaches it, and stays in program order with memory
// operations, calls and the other ordered instructions. Pure values may be
// computed on either side of it. It orders no memory; use atomics or Fence
// for that.
func (b *Builder) Hint(kind ir.HintKind) error {
	if !kind.Valid() {
		return fmt.Errorf("Hint: kind %d is not an ir.HintKind: %w", kind, ErrInvalidFunction)
	}
	if b == nil || !b.canAppend() {
		return ErrInvalidFunction
	}
	b.append(instruction{Op: ir.OpHint, Imm: uint64(kind)})
	return nil
}
