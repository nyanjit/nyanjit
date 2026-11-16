package compile

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/moriyoshi/nyanjit/backend/machine"
	targetarm64 "github.com/moriyoshi/nyanjit/backend/target/arm64"
)

var arm64FrameBytes = targetarm64.FrameBytes
var arm64ModifiedFlags = targetarm64.ModifiedFlags
var arm64PhysicalSize = targetarm64.PhysicalSize

type arm64TextAdapter struct {
	*targetarm64.TextAssembler
	wordForms map[int]machine.Instruction
}

func (e *arm64TextAdapter) emitInstruction(ins machine.Instruction) error {
	if arm64WordForm(ins) {
		if e.wordForms == nil {
			e.wordForms = make(map[int]machine.Instruction)
		}
		e.wordForms[e.AssembledSize()] = ins
		var data [4]byte
		binary.LittleEndian.PutUint32(data[:], arm64WordEncoding(ins))
		return e.TextAssembler.Literal(machine.Instruction{Op: machine.OpLiteralData, Data: data[:]})
	}
	return machine.Visit(ins, e.TextAssembler)
}

func (e *arm64TextAdapter) artifact() emissionArtifact {
	text := e.Text()
	if len(e.wordForms) != 0 {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			var pc int
			if _, err := fmt.Sscanf(line, "%x  .byte", &pc); err != nil {
				continue
			}
			if ins, ok := e.wordForms[pc]; ok {
				if ins.Op == machine.OpSignExtend {
					lines[i] = fmt.Sprintf("%04x  sbfm W%d, W%d, #0, #%d", pc, ins.A, ins.B, ins.Imm-1)
				} else {
					lines[i] = fmt.Sprintf("%04x  madd W%d, W%d, W%d, W%d", pc, ins.A, ins.C, ins.D, ins.B)
				}
			}
		}
		text = strings.Join(lines, "\n")
	}
	return emissionArtifact{assembly: text}
}
