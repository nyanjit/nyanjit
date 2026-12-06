package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes arm64 to the shared checkpoint sequences: X16 and X17,
// the baseline engine's transit and cycle registers, as scratch, X0 as the
// result and X0-X7 as the arguments, X29 as the frame pointer and X30 as the
// link register. Size is PhysicalSize with a platform stack.
func Sequences() sequence.Target {
	return sequence.Target{
		Architecture: "arm64",
		Scratch:      [2]backend.Register{16, 17},
		Result:       0,
		Arguments:    []backend.Register{0, 1, 2, 3, 4, 5, 6, 7},
		FramePointer: 29,
		LinkRegister: 30,
		EntryAlign:   16,
		Size:         func(ins machine.Instruction) int { return PhysicalSize(ins, abi.StackPlatform, 0) },
	}
}
