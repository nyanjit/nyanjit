package arm64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hints are the OpHint words. HintSpinPause is ISB SY, as PostgreSQL's
// spin_delay and Rust's spin_loop use: YIELD runs as a NOP on cores without
// SMT, which most arm64 cores are, while ISB's pipeline refill delays the
// next poll.
var hints = [...]struct {
	word uint32
	text string
}{
	op.HintSpinPause: {0xd5033fdf, "isb"},
	op.HintNop:       {0xd503201f, "nop"},
}

// Hint implements OpHint: one word for the op.HintKind in Imm. It reads and
// writes no register, flag or memory.
func (e *ByteAssembler) Hint(i machine.Instruction) error {
	if !e.require(validVisitFields(&i) && validInstructionRegisters(&i)) {
		return e.err
	}
	e.words = append(e.words, hints[i.Imm].word)
	return nil
}

func (e *TextAssembler) Hint(i machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Hint(i) }); err != nil {
		return err
	}
	e.line("%s", hints[i.Imm].text)
	return nil
}
