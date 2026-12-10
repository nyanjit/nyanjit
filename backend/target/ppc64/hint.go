package ppc64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// hintOpcodes are the OpHint instructions. HintSpinPause is or 27,27,27, the
// yield hint (glibc's __ppc_yield), on every POWER level. Linux's cpu_relax
// pairs or 1,1,1 (low priority) with or 2,2,2 (medium), and Go's procyield
// brackets its loop with or 1,1,1 and or 6,6,6: one instruction of either
// would leave the thread's priority changed after the loop. POWER10's
// pause_short (wait 2,0) is illegal before ISA 3.1. HintNop is ori 0,0,0.
var hintOpcodes = [...]Opcode{
	op.HintSpinPause: yieldHint,
	op.HintNop:       nopHint,
}

// hint expands OpHint (Imm = the op.HintKind) to one instruction.
func (p *expansion) hint(ins machine.Instruction) error {
	if ins.Imm > 0xff || !op.HintKind(ins.Imm).Valid() {
		return machine.ErrInvalidInstruction
	}
	p.emit(Instruction{Op: hintOpcodes[ins.Imm]})
	return nil
}
