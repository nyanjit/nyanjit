package ppc64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/sequence"
)

// Sequences describes ppc64le to the shared checkpoint sequences: R11 and
// R12, the baseline engine's cycle and transit registers, as scratch, R3 as
// the result and R3-R10 as the arguments. The order matters: OpLocalAddress
// keeps LR in R12 and so takes Scratch[0], and Resume jumps through
// Scratch[1], leaving the address in R12 as an ELFv2 global entry expects.
// Frames keep no frame pointer and LR is not a general register. Size is the
// Size of a POWER8 Emitter for the C ABI with a platform stack.
func Sequences() sequence.Target {
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		panic(err)
	}
	emitter, err := NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
	if err != nil {
		panic(err)
	}
	return sequence.Target{
		Architecture: "ppc64le",
		Scratch:      [2]backend.Register{11, 12},
		Result:       3,
		Arguments:    []backend.Register{3, 4, 5, 6, 7, 8, 9, 10},
		FramePointer: backend.NoRegister,
		LinkRegister: backend.NoRegister,
		EntryAlign:   16,
		Size:         emitter.Size,
	}
}
