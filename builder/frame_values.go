package builder

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/ir"
)

// frameValue appends the frame value operation o, a native-width value
// without operands.
func (b *Builder) frameValue(name string, o ir.Opcode) (Value, error) {
	if b == nil || !b.canAppend() {
		return Value{}, fmt.Errorf("%s: current block is closed: %w", name, ErrInvalidFunction)
	}
	return b.appendScalar(o, NativeBits, 0, 0, 0, 0), nil
}

// ReturnAddress returns the native-width address the function returns to.
// It is allowed in every ABI and context: in a function entered through the
// Code.Call gateway it points into the gateway, and in Go-ABI code it is a Go
// return PC. See docs/ir.md.
func (b *Builder) ReturnAddress() (Value, error) {
	return b.frameValue("ReturnAddress", ir.OpReturnAddress)
}

// FrameAddress returns the function's canonical frame address (DWARF's
// CFA): the stack pointer at its call site just before the call
// instruction. Lowering allows it only where checkpoints are allowed: in
// C-ABI functions of ContextForeign or ContextExternal with a platform
// stack. See docs/ir.md.
func (b *Builder) FrameAddress() (Value, error) {
	return b.frameValue("FrameAddress", ir.OpFrameAddress)
}
