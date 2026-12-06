package amd64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes amd64 to the shared checkpoint sequences: R11 and R10,
// the baseline engine's transit and cycle registers, as scratch, RAX as the
// result and RDI, RSI, RDX, RCX, R8 and R9 as the arguments. Frames keep no
// frame pointer, the return address is at [RSP] at entry, and Size is
// PhysicalSize with a platform stack.
func Sequences() sequence.Target {
	return sequence.Target{
		Architecture: "amd64",
		Scratch:      [2]backend.Register{11, 10},
		Result:       0,
		Arguments:    []backend.Register{7, 6, 2, 1, 8, 9},
		FramePointer: backend.NoRegister,
		LinkRegister: backend.NoRegister,
		EntryAlign:   16,
		ReturnSlot:   true,
		Size:         func(ins machine.Instruction) int { return PhysicalSize(ins, abi.StackPlatform, 0) },
	}
}
