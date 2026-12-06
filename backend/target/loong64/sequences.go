package loong64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes loong64 to the shared checkpoint sequences: R12 and
// R18, the baseline engine's transit and cycle registers, as scratch, R4 as
// the result and R4-R11 as the arguments, and R1 as the link register. Frames
// keep no frame pointer. Size is PhysicalSize with a platform stack.
func Sequences() sequence.Target {
	return sequence.Target{
		Architecture: "loong64",
		Scratch:      [2]backend.Register{12, 18},
		Result:       4,
		Arguments:    []backend.Register{4, 5, 6, 7, 8, 9, 10, 11},
		FramePointer: backend.NoRegister,
		LinkRegister: 1,
		EntryAlign:   16,
		Size:         func(ins machine.Instruction) int { return PhysicalSize(ins, abi.StackPlatform, 0) },
	}
}
