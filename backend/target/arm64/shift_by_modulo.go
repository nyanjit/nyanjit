package arm64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/op"
)

// shiftByModuloPlan shifts by count modulo width. LSLV, LSRV and ASRV take
// the count modulo their register width, so 32- and 64-bit shifts are one
// instruction; narrower ones mask the count into X17 first. A narrow
// source is zero-extended, as the shift-by plan assumes.
func shiftByModuloPlan(operation op.Opcode, width uint8, dst, src, count backend.Register, text bool) []shiftByInstruction {
	if !validModuloShift(operation) || !(Policy{}).CanShiftBy(width) {
		return nil
	}
	var out []shiftByInstruction
	emit := func(word uint32, format string, args ...any) {
		out = append(out, shiftByInstruction{word: word})
		if text {
			out[len(out)-1].text = fmt.Sprintf(format, args...)
		}
	}
	base, mnemonic := shiftVariable(operation)
	if width == 64 || width == 32 {
		r := "X"
		if width == 32 {
			base &^= 1 << 31
			r = "W"
		}
		emit(base|uint32(count)<<16|uint32(src)<<5|uint32(dst), "%s %s, %s, %s", mnemonic, registerNameFor(r, uint32(dst)), registerNameFor(r, uint32(src)), registerNameFor(r, uint32(count)))
		return out
	}
	// AND W17, Wcount, #width-1: a run of log2(width) ones.
	ones := uint32(3)
	if width == 16 {
		ones = 4
	}
	emit(0x12000000|(ones-1)<<10|uint32(count)<<5|17, "and W17, %s, #%#x", registerName(xnOrZR, uint32(count), 32), width-1)
	if operation == op.OpShiftRightArithmetic {
		emit(0x93400000|uint32(width-1)<<10|uint32(src)<<5|16, "sbfm X16, %s, #0, #%d", registerName(xnOrZR, uint32(src), 64), width-1)
		src = 16
	}
	emit(base|17<<16|uint32(src)<<5|uint32(dst), "%s %s, %s, X17", mnemonic, registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64))
	if operation != op.OpShiftRight {
		emit(0xD3400000|uint32(width-1)<<10|uint32(dst)<<5|uint32(dst), "ubfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(dst), 64), width-1)
	}
	return out
}

func validModuloShift(operation op.Opcode) bool {
	return operation == op.OpShiftLeft || operation == op.OpShiftRight || operation == op.OpShiftRightArithmetic
}

// ShiftByModulo writes dst from src shifted by count modulo width.
func (e *ByteAssembler) ShiftByModulo(operation op.Opcode, width uint8, dst, src, count backend.Register) {
	if !e.requireRegister(xn, uint32(count)) {
		return
	}
	if !e.require(validGeneralRegisters(dst, src, count) && validWidth(width) && validModuloShift(operation) && (Policy{}).CanShiftBy(width)) {
		return
	}
	for _, i := range shiftByModuloPlan(operation, width, dst, src, count, false) {
		e.words = append(e.words, i.word)
	}
}

// ShiftByModulo renders exactly the plan used by native emission.
func (e *TextAssembler) ShiftByModulo(operation op.Opcode, width uint8, dst, src, count backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.ShiftByModulo(operation, width, dst, src, count) }) {
		return
	}
	for _, i := range shiftByModuloPlan(operation, width, dst, src, count, true) {
		e.line("%s", i.text)
	}
}
