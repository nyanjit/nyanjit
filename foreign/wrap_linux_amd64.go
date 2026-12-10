package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetamd64 "github.com/nyanjit/nyanjit/backend/target/amd64"
)

// hostWrapTarget is amd64's: the System V ABI preserves RBX, RBP and
// R12-R15, and no XMM register; the call sets AL to its XMM argument count.
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   11,
		general:      map[string]backend.Register{"RBX": 3, "RBP": 5, "R12": 12, "R13": 13, "R14": 14, "R15": 15},
		unrestorable: []string{"RSP"},
		floatCount:   true,
		frameBytes:   func(slots int, _ backend.RegisterSet) int { return targetamd64.FrameBytes(slots, true) },
		assemble: func(ins []machine.Instruction, _ backend.RegisterSet) ([]byte, error) {
			return visitAll(targetamd64.NewByteAssembler(abi.StackPlatform, 0), ins, nil)
		},
	}
}
