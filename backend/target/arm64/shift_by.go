package arm64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// A single plan feeds both assemblers and PC accounting. X16/X17 are reserved
// expansion temporaries. Read the full count before writing an aliased output.
type shiftByInstruction struct {
	word uint32
	text string
}

func shiftByPlan(operation op.Opcode, width uint8, dst, src, count backend.Register, text bool) []shiftByInstruction {
	if !(Policy{}).CanShiftBy(width) {
		return nil
	}

	var out []shiftByInstruction
	emit := func(word uint32) { out = append(out, shiftByInstruction{word: word}) }
	narrow := func(d, s backend.Register, w uint8) {
		emit(0xD3400000 | uint32(w-1)<<10 | uint32(s)<<5 | uint32(d))
		if text {
			out[len(out)-1].text = fmt.Sprintf("ubfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(d), 64), registerName(xnOrZR, uint32(s), 64), w-1)
		}
	}
	sign := func(d, s backend.Register, w uint8) {
		emit(0x93400000 | uint32(w-1)<<10 | uint32(s)<<5 | uint32(d))
		if text {
			out[len(out)-1].text = fmt.Sprintf("sbfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(d), 64), registerName(xnOrZR, uint32(s), 64), w-1)
		}
	}
	if operation == op.OpRotateLeft || operation == op.OpRotateRight {
		if width < 32 {
			// Replicate into a 32-bit word so hardware rotation has the requested period.
			emit(0x2A0003E0 | uint32(src)<<16 | 16)
			if text {
				out[len(out)-1].text = fmt.Sprintf("mov W16, %s", registerName(xnOrZR, uint32(src), 32))
			}
			for s := width; s < 32; s *= 2 {
				emit(0x2A000000 | 16<<16 | uint32(s)<<10 | 16<<5 | 16)
				if text {
					out[len(out)-1].text = fmt.Sprintf("orr W16, W16, W16, lsl #%d", s)
				}
			}
			src = 16
		}
		if operation == op.OpRotateLeft {
			emit(0xCB0003E0 | uint32(count)<<16 | 17)
			if text {
				out[len(out)-1].text = fmt.Sprintf("neg X17, %s", registerName(xnOrZR, uint32(count), 64))
			}
			count = 17
		}
		base := uint32(0x9AC02C00)
		r := "X"
		if width <= 32 {
			base &^= 1 << 31
			r = "W"
		}
		emit(base | uint32(count)<<16 | uint32(src)<<5 | uint32(dst))
		if text {
			out[len(out)-1].text = fmt.Sprintf("rorv %s, %s, %s", registerNameFor(r, uint32(dst)), registerNameFor(r, uint32(src)), registerNameFor(r, uint32(count)))
		}
		if width < 32 {
			narrow(dst, dst, width)
		}
		return out
	}
	fill := backend.Register(31)
	if operation == op.OpShiftRightArithmetic {
		if width < 64 {
			sign(16, src, width)
			src = 16
		}
		emit(0x9340FC00 | 63<<16 | uint32(src)<<5 | 17)
		if text {
			out[len(out)-1].text = fmt.Sprintf("asr X17, %s, #63", registerName(xnOrZR, uint32(src), 64))
		}
		fill = 17
	}
	emit(0xF100001F | uint32(width)<<10 | uint32(count)<<5)
	if text {
		out[len(out)-1].text = fmt.Sprintf("cmp %s, #%d", registerName(xnOrSP, uint32(count), 64), width)
	}
	base, mnemonic := shiftVariable(operation)
	emit(base | uint32(count)<<16 | uint32(src)<<5 | uint32(dst))
	if text {
		out[len(out)-1].text = fmt.Sprintf("%s %s, %s, %s", mnemonic, registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64), registerName(xnOrZR, uint32(count), 64))
	}
	emit(0x9A800000 | uint32(fill)<<16 | 3<<12 | uint32(dst)<<5 | uint32(dst))
	if text {
		out[len(out)-1].text = fmt.Sprintf("csel %s, %s, %s, lo", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(fill), 64))
	}
	if width < 64 {
		narrow(dst, dst, width)
	}
	return out
}

// ShiftBy implements saturating shifts and modulo-width rotations.
func (e *ByteAssembler) ShiftBy(op op.Opcode, width uint8, dst, src, count backend.Register) {
	if shiftBySaturates(op) && !e.requireRegister(xn, uint32(count)) {
		return
	}
	if !e.require((validGeneralRegisters(dst, src, count)) && (validWidth(width)) && (validShift(op))) {
		return
	}

	if !e.require((Policy{}).CanShiftBy(width)) {
		return
	}

	for _, i := range shiftByPlan(op, width, dst, src, count, false) {
		e.words = append(e.words, i.word)
	}
}

func shiftBySaturates(operation op.Opcode) bool {
	return operation != op.OpRotateLeft && operation != op.OpRotateRight
}

// ShiftBy renders exactly the plan used by native emission.
func (e *TextAssembler) ShiftBy(op op.Opcode, width uint8, dst, src, count backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.ShiftBy(op, width, dst, src, count) }) {
		return
	}
	for _, i := range shiftByPlan(op, width, dst, src, count, true) {
		e.line("%s", i.text)
	}
}
func (Policy) CanShiftBy(width uint8) bool {
	return width == 8 || width == 16 || width == 32 || width == 64
}

// shiftVariable is the 64-bit LSLV, LSRV or ASRV word and its mnemonic.
func shiftVariable(operation op.Opcode) (uint32, string) {
	switch operation {
	case op.OpShiftLeft:
		return 0x9AC02000, "lslv"
	case op.OpShiftRight:
		return 0x9AC02400, "lsrv"
	case op.OpShiftRightArithmetic:
		return 0x9AC02800, "asrv"
	}
	return 0, ""
}
