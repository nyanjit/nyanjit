package riscv64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/op"
)

// shiftByModuloWords shifts by count modulo width. SLL, SRL and SRA take the
// count modulo 64 and their W forms modulo 32, so only narrower shifts mask
// the count, into X30. W results are sign-extended and narrowed again. A
// narrow source is zero-extended, as the shift-by plan assumes.
func shiftByModuloWords(operation op.Opcode, width uint8, dst, src, count backend.Register) []uint32 {
	if !validModuloShift(operation) || !(Policy{}).CanShiftBy(width) {
		return nil
	}
	var out []uint32
	emit := func(w uint32) { out = append(out, w) }
	f7, f3 := uint32(0), uint32(1)
	switch operation {
	case op.OpShiftRight:
		f3 = 5
	case op.OpShiftRightArithmetic:
		f7, f3 = 0x20, 5
	}
	narrow := func() {
		emit(shiftWord(dst, dst, 64-width, false, false))
		emit(shiftWord(dst, dst, 64-width, true, false))
	}
	switch width {
	case 64:
		emit(rWord(f7, uint32(count), uint32(src), f3, uint32(dst), 0x33))
	case 32:
		emit(rWord(f7, uint32(count), uint32(src), f3, uint32(dst), 0x3b))
		narrow()
	default:
		emit(iWord(int64(width-1), uint32(count), 7, 30, 0x13)) // andi X30, count, width-1
		if operation == op.OpShiftRightArithmetic {
			emit(shiftWord(src, 31, 64-width, false, false))
			emit(shiftWord(31, 31, 64-width, true, true))
			src = 31
		}
		emit(rWord(f7, 30, uint32(src), f3, uint32(dst), 0x33))
		if operation != op.OpShiftRight {
			narrow()
		}
	}
	return out
}

func validModuloShift(operation op.Opcode) bool {
	return operation == op.OpShiftLeft || operation == op.OpShiftRight || operation == op.OpShiftRightArithmetic
}

// ShiftByModulo writes dst from src shifted by count modulo width.
func (e *ByteAssembler) ShiftByModulo(operation op.Opcode, width uint8, dst, src, count backend.Register) {
	if !e.require(validGeneralRegisters(dst, src, count) && validWidth(width) && validModuloShift(operation) && (Policy{}).CanShiftBy(width)) {
		return
	}
	e.words = append(e.words, shiftByModuloWords(operation, width, dst, src, count)...)
}
