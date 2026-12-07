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
	record    bool // frames take the AAPCS64 frame record (arm64FrameRecord)
}

func (e *arm64TextAdapter) emitInstruction(ins machine.Instruction) error {
	if e.record {
		if handled, err := arm64RecordFrame(e.TextAssembler, ins); handled {
			return err
		}
	}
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
				lines[i] = fmt.Sprintf("%04x  madd W%d, W%d, W%d, W%d", pc, ins.A, ins.C, ins.D, ins.B)
			}
		}
		text = strings.Join(lines, "\n")
	}
	return emissionArtifact{assembly: text}
}
