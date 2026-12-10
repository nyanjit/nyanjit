package foreign

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetppc64 "github.com/nyanjit/nyanjit/backend/target/ppc64"
)

// hostWrapTarget is ppc64le's: ELFv2 preserves R14-R31, F14-F31, V20-V31
// and CR2-CR4 and fixes the thread pointer R13. VRSAVE, which no machine
// operation saves, is not restorable. The wrapper encodes for POWER8.
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   12,
		general:      numbered("R", plain, span(14, 31)...),
		float:        numbered("F", plain, span(14, 31)...),
		vector:       numbered("V", plain, span(20, 31)...),
		condition:    []string{"CR2", "CR3", "CR4"},
		unrestorable: []string{"R1", "R13", "VRSAVE"},
		frameBytes: func(slots int, _ backend.RegisterSet) int {
			e, err := ppc64WrapEmitter()
			if err != nil {
				return 0
			}
			return e.FrameBytes(slots, true)
		},
		assemble: func(ins []machine.Instruction, _ backend.RegisterSet) ([]byte, error) {
			e, err := ppc64WrapEmitter()
			if err != nil {
				return nil, err
			}
			a := targetppc64.NewByteAssembler()
			for _, i := range ins {
				sequence, err := e.Expand(i, a.AssembledSize())
				if err != nil {
					return nil, err
				}
				for _, native := range sequence {
					if err := a.Visit(native); err != nil {
						return nil, err
					}
				}
			}
			return slices.Clone(a.Bytes()), nil
		},
	}
}

func ppc64WrapEmitter() (*targetppc64.Emitter, error) {
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		return nil, err
	}
	return targetppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
}
