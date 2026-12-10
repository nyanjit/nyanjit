package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetloong64 "github.com/nyanjit/nyanjit/backend/target/loong64"
)

// hostWrapTarget is loong64's: the psABI preserves R22-R31 (fp and s0-s8)
// and F24-F31 and fixes tp (R2).
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   20,
		general:      numbered("R", plain, span(22, 31)...),
		float:        numbered("F", plain, span(24, 31)...),
		unrestorable: []string{"R3", "R2"},
		frameBytes:   func(slots int, _ backend.RegisterSet) int { return targetloong64.FrameBytes(slots, true) },
		assemble: func(ins []machine.Instruction, _ backend.RegisterSet) ([]byte, error) {
			return visitAll(targetloong64.NewByteAssembler(abi.StackPlatform, 0), ins, nil)
		},
	}
}
