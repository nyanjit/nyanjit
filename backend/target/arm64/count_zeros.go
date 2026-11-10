package arm64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func (Policy) CanCountZeros(op op.Opcode, w uint8) bool {
	return w == 8 || w == 16 || w == 32 || w == 64
}
func countZerosPlan(operation op.Opcode, w uint8, d, s backend.Register, text bool) []shiftByInstruction {
	var out []shiftByInstruction
	emit := func(word uint32) { out = append(out, shiftByInstruction{word: word}) }
	base := uint32(0xdac00000)
	r := "X"
	if w < 64 {
		base &^= 1 << 31
		r = "W"
	}
	if operation == op.OpTrailingZeros {
		emit(base | uint32(s)<<5 | uint32(d))
		if text {
			out[len(out)-1].text = fmt.Sprintf("rbit %s, %s", registerNameFor(r, uint32(d)), registerNameFor(r, uint32(s)))
		}
		s = d
	}
	emit(base | 0x1000 | uint32(s)<<5 | uint32(d))
	if text {
		out[len(out)-1].text = fmt.Sprintf("clz %s, %s", registerNameFor(r, uint32(d)), registerNameFor(r, uint32(s)))
	}
	if w < 32 {
		if operation == op.OpLeadingZeros {
			emit(0x51000000 | uint32(32-w)<<10 | uint32(d)<<5 | uint32(d))
			if text {
				out[len(out)-1].text = fmt.Sprintf("sub %s, %s, #%d", registerName(xnOrSP, uint32(d), 32), registerName(xnOrSP, uint32(d), 32), 32-w)
			}
		} else {
			emit(0x7100001f | uint32(w)<<10 | uint32(d)<<5)
			if text {
				out[len(out)-1].text = fmt.Sprintf("cmp %s, #%d", registerName(xnOrSP, uint32(d), 32), w)
			}
			emit(0x52800010 | uint32(w)<<5)
			if text {
				out[len(out)-1].text = fmt.Sprintf("mov W16, #%d", w)
			}
			emit(0x1a800000 | 16<<16 | 3<<12 | uint32(d)<<5 | uint32(d))
			if text {
				out[len(out)-1].text = fmt.Sprintf("csel %s, %s, W16, lo", registerName(xnOrZR, uint32(d), 32), registerName(xnOrZR, uint32(d), 32))
			}
		}
	}
	return out
}
func (e *ByteAssembler) CountZeros(operation op.Opcode, w uint8, d, s backend.Register) {
	if w < 32 && !e.requireRegister(xn, uint32(d)) {
		return
	}
	if !e.require((validGeneralRegisters(d, s)) && (validWidth(w)) && (operation == op.OpLeadingZeros || operation == op.OpTrailingZeros)) {
		return
	}

	for _, i := range countZerosPlan(operation, w, d, s, false) {
		e.words = append(e.words, i.word)
	}
}
func (e *TextAssembler) CountZeros(op op.Opcode, w uint8, d, s backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.CountZeros(op, w, d, s) }) {
		return
	}
	for _, i := range countZerosPlan(op, w, d, s, true) {
		e.line("%s", i.text)
	}
}
