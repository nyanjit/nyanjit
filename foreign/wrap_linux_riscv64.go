package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetriscv64 "github.com/nyanjit/nyanjit/backend/target/riscv64"
)

// hostWrapTarget is riscv64's: the psABI preserves s0-s11 (X8, X9,
// X18-X27) and fs0-fs11 (F8, F9, F18-F27) and fixes gp (X3) and tp (X4).
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   31,
		general:      numbered("X", plain, append([]int{8, 9}, span(18, 27)...)...),
		float:        numbered("F", plain, append([]int{8, 9}, span(18, 27)...)...),
		unrestorable: []string{"X2", "X3", "X4"},
		frameBytes:   func(slots int, _ backend.RegisterSet) int { return targetriscv64.FrameBytes(slots, true) },
		assemble: func(ins []machine.Instruction, _ backend.RegisterSet) ([]byte, error) {
			return visitAll(targetriscv64.NewByteAssembler(abi.StackPlatform, 0), ins, nil)
		},
	}
}
