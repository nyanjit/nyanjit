package i386

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hints are the OpHint encodings: PAUSE (F3 90, which processors before the
// Pentium 4 run as REP NOP) for HintSpinPause and the one-byte NOP for
// HintNop.
var hints = [...]struct {
	code []byte
	text string
}{
	op.HintSpinPause: {[]byte{0xf3, 0x90}, "pause"},
	op.HintNop:       {[]byte{0x90}, "nop"},
}

func validHint(i machine.Instruction) bool {
	return validInstructionRegisters(i) && i.Imm <= 0xff && op.HintKind(i.Imm).Valid()
}

// Hint implements OpHint: one instruction for the op.HintKind in Imm. It
// reads and writes no register, flag or memory.
func (e *ByteAssembler) Hint(i machine.Instruction) error {
	if !e.require(validHint(i)) {
		return e.err
	}
	e.code = append(e.code, hints[i.Imm].code...)
	return nil
}

func (e *TextAssembler) Hint(i machine.Instruction) error {
	if !e.require(validHint(i)) {
		return e.err
	}
	e.record("%s", hints[i.Imm].text)
	return e.ByteAssembler.Hint(i)
}
