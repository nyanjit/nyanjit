package loong64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/op"
)

func validModuloShift(operation op.Opcode) bool {
	return operation == op.OpShiftLeft || operation == op.OpShiftRight || operation == op.OpShiftRightArithmetic
}

// ShiftByModulo writes dst from src shifted by count modulo width. SLL.D,
// SRL.D and SRA.D take the count modulo 64 and the W forms modulo 32, so
// only narrower shifts mask the count, into R19. W results are
// sign-extended and narrowed again. A narrow source is zero-extended, as
// for ShiftBy.
func (e *ByteAssembler) ShiftByModulo(operation op.Opcode, w uint8, d, a, c backend.Register) {
	if !e.require(validGeneralRegisters(d, a, c) && validWidth(w) && validModuloShift(operation) && (Policy{}).CanShiftBy(w)) {
		return
	}
	codes, names := [2]uint32{0x00188000, 0x00170000}, [2]string{"sll.d", "sll.w"}
	switch operation {
	case op.OpShiftRight:
		codes, names = [2]uint32{0x00190000, 0x00178000}, [2]string{"srl.d", "srl.w"}
	case op.OpShiftRightArithmetic:
		codes, names = [2]uint32{0x00198000, 0x00180000}, [2]string{"sra.d", "sra.w"}
	}
	switch w {
	case 64:
		e.rrr(codes[0], names[0], d, a, c)
	case 32:
		e.rrr(codes[1], names[1], d, a, c)
		e.Narrow(d, d, w)
	default:
		e.ri(0x03400000, "andi", 19, c, int64(w-1))
		if operation == op.OpShiftRightArithmetic {
			e.SignExtend(20, a, w)
			a = 20
		}
		e.rrr(codes[0], names[0], d, a, 19)
		if operation != op.OpShiftRight {
			e.Narrow(d, d, w)
		}
	}
}
