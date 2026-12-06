package i386

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes 386 to the shared checkpoint sequences: ECX and EDX,
// which the baseline engine never allocates, as scratch and EAX as the
// result. C arguments go on the stack, frames keep no frame pointer, the
// return address is at [ESP] at entry, and Size is PhysicalSize with a
// platform stack.
func Sequences() sequence.Target {
	return sequence.Target{
		Architecture: "386",
		Scratch:      [2]backend.Register{1, 2},
		Result:       0,
		FramePointer: backend.NoRegister,
		LinkRegister: backend.NoRegister,
		EntryAlign:   16,
		ReturnSlot:   true,
		Size:         func(ins machine.Instruction) int { return PhysicalSize(ins, abi.StackPlatform, 0) },
	}
}
