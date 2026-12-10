package compile

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// OpHint (docs/ir.md §4.12) is ordered and defines no value. The SSA
// pipeline schedules it at its position (select.go) as one SelectedHint; the
// baseline engine lowers its record in place (lowerHint) to one physical
// record that each target encodes through its Hint method. Neither path
// treats it as a call, a memory access or a flag write.

// hint emits OpHint of the ir.HintKind in kind. It reads and writes no
// register, flag or memory, so flag facts survive it.
func (e *physicalEmitter) hint(kind uint64) {
	e.append(physicalInsn{Op: machine.OpHint, Imm: kind})
}

// lowerHint puts the physical record of OpHint record r: no operands, no
// result.
func (e *baselineEngine) lowerHint(r *bRec) {
	e.put(bPhys{k: pkOp, sub: uint8(ir.OpHint), w: r.bits, a: noReg, b: noReg, c: noReg, d: noReg, imm: r.imm})
}

// baselineHint encodes OpHint of the ir.HintKind in kind through a target
// encoder.
func baselineHint(a any, kind uint64) error {
	encoder, ok := a.(interface {
		Hint(machine.Instruction) error
	})
	if !ok {
		return unsupportedf("baseline tier: hint")
	}
	return encoder.Hint(machine.Instruction{Op: machine.OpHint, Imm: kind})
}
