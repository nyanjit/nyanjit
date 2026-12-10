package riscv64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hintWords are the OpHint words. Zihintpause PAUSE is FENCE with pred = W
// and succ = 0, which orders nothing, so a core without Zihintpause runs it
// as a no-op and no CPU profile is needed. NOP is ADDI x0, x0, 0.
var hintWords = [...]uint32{
	op.HintSpinPause: 0x0100000f,
	op.HintNop:       0x00000013,
}

func validHint(i machine.Instruction) bool {
	return i.Imm <= 0xff && op.HintKind(i.Imm).Valid()
}

// Hint implements OpHint: one word for the op.HintKind in Imm. It reads and
// writes no register, flag or memory. The TextAssembler spells it from the
// word (text.go decodes PAUSE and NOP).
func (e *ByteAssembler) Hint(i machine.Instruction) error {
	if !e.require(validInstructionRegisters(&i) && validHint(i)) {
		return e.err
	}
	e.words = append(e.words, hintWords[i.Imm])
	return nil
}
