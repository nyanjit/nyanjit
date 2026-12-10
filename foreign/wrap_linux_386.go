package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	target386 "github.com/nyanjit/nyanjit/backend/target/i386"
)

// wrap386CallArea is the outgoing area of a 386 wrapper: the most argument
// words a C call takes, two per 64-bit word.
const wrap386CallArea = 4 * 2 * 8

// hostWrapTarget is 386's: cdecl preserves EBX, ESI, EDI and EBP, which a
// wrapper frame pushes when fn's effect clobbers them (FrameEnterSaved). The
// wrapper copies the argument words to its outgoing area, where fn finds
// them as cdecl puts them.
func hostWrapTarget() wrapTarget {
	return wrapTarget{
		callTarget:   0,
		pushed:       map[string]backend.Register{"EBX": 3, "EBP": 5, "ESI": 6, "EDI": 7},
		unrestorable: []string{"ESP"},
		stackWords:   true,
		frameBytes: func(_ int, pushed backend.RegisterSet) int {
			return target386.FrameBytesSaved(0, true, wrap386CallArea, pushed)
		},
		assemble: func(ins []machine.Instruction, pushed backend.RegisterSet) ([]byte, error) {
			a := target386.NewByteAssembler(abi.StackPlatform)
			return visitAll(a, ins, func(i machine.Instruction) bool {
				switch i.Op {
				case machine.OpFrameEnter:
					a.FrameEnterSaved(int(i.Imm), wrap386CallArea, pushed)
				case machine.OpFrameLeave:
					a.FrameLeaveSaved(int(i.Imm), pushed)
				default:
					return false
				}
				return true
			})
		},
	}
}
