package amd64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hints are the OpHint encodings: PAUSE (F3 90, which cores before PAUSE run
// as REP NOP) for HintSpinPause and the one-byte NOP for HintNop.
var hints = [...]struct {
	code []byte
	text string
}{
	op.HintSpinPause: {[]byte{0xf3, 0x90}, "pause"},
	op.HintNop:       {[]byte{0x90}, "nop"},
}

func validHint(i machine.Instruction) bool {
	return i.Imm <= 0xff && op.HintKind(i.Imm).Valid()
}

// hintSize is the byte size of OpHint, or 0 for an undefined kind.
func hintSize(i machine.Instruction) int {
	if !validHint(i) {
		return 0
	}
	return len(hints[i.Imm].code)
}

// Hint implements OpHint: one instruction for the op.HintKind in Imm. It
// reads and writes no register, flag or memory.
func (e *ByteAssembler) Hint(i machine.Instruction) error {
	if !e.require(validInstructionRegisters(&i) && validHint(i)) {
		return e.err
	}
	e.code = append(e.code, hints[i.Imm].code...)
	return nil
}

func (e *TextAssembler) Hint(i machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Hint(i) }); err != nil {
		return err
	}
	e.line(hintSize(i), "%s", hints[i.Imm].text)
	return nil
}
