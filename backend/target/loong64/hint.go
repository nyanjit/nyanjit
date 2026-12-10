package loong64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hints are the OpHint words. LoongArch has no pause hint: HintSpinPause is
// IBAR 0, as Rust's spin_loop and Go's procyield use. Like arm64 ISB, its
// pipeline refill delays the next poll without ordering memory (DBAR 0
// would). NOP is ANDI r0, r0, 0.
var hints = [...]struct {
	word uint32
	text string
}{
	op.HintSpinPause: {0x38728000, "ibar 0"},
	op.HintNop:       {0x03400000, "nop"},
}

func validHint(i machine.Instruction) bool {
	return i.Imm <= 0xff && op.HintKind(i.Imm).Valid()
}

// Hint implements OpHint: one word for the op.HintKind in Imm. It reads and
// writes no register, flag or memory.
func (e *ByteAssembler) Hint(i machine.Instruction) error {
	if !e.require(validInstructionRegisters(i) && validHint(i)) {
		return e.err
	}
	e.emit(hints[i.Imm].word)
	if !e.sizeOnly {
		e.describe("%s", hints[i.Imm].text)
	}
	return nil
}
