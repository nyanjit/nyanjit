//go:build linux || darwin

package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
)

// hostWrapTarget is arm64's: AAPCS64 preserves X19-X29 and D8-D15, and
// nyanjit's C callers X18 too (on darwin, Apple's reserved platform
// register, which a wrapper restores as it found it); a wrapper frame takes
// the frame record (FP, LR) at its bottom, which restores X29, and its
// slots above it.
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   16,
		general:      numbered("X", plain, span(18, 28)...),
		float:        numbered("V", plain, span(8, 15)...),
		framed:       []string{"X29"},
		unrestorable: []string{"SP"},
		frameBytes:   func(slots int, _ backend.RegisterSet) int { return targetarm64.FrameBytes(slots+1, true) },
		assemble: func(ins []machine.Instruction, _ backend.RegisterSet) ([]byte, error) {
			a := targetarm64.NewByteAssembler(abi.StackPlatform, 1)
			return visitAll(a, ins, func(i machine.Instruction) bool {
				switch i.Op {
				case machine.OpFrameEnter:
					a.FrameRecordEnter(int(i.Imm))
				case machine.OpFrameLeave:
					a.FrameRecordLeave(int(i.Imm))
				default:
					return false
				}
				return true
			})
		},
	}
}
