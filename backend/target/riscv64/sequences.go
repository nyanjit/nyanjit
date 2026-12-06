package riscv64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes riscv64 to the shared checkpoint sequences: X28 and
// X29, the baseline engine's transit and cycle registers, as scratch, X10 as
// the result and X10-X17 as the arguments, and X1 as the link register.
// Frames keep no frame pointer. Size is PhysicalSize with a platform stack and
// the base profile, whose rotates expand through X30 and X31, the encoders'
// expansion temporaries.
func Sequences() sequence.Target {
	return sequence.Target{
		Architecture: "riscv64",
		Scratch:      [2]backend.Register{28, 29},
		Result:       10,
		Arguments:    []backend.Register{10, 11, 12, 13, 14, 15, 16, 17},
		FramePointer: backend.NoRegister,
		LinkRegister: 1,
		EntryAlign:   16,
		Size:         func(ins machine.Instruction) int { return PhysicalSize(ins, abi.StackPlatform, 0) },
	}
}
