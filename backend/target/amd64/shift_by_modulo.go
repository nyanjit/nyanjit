package amd64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// shiftByModuloCPUPlan shifts by count modulo width. SHL, SHR and SAR by CL
// and SHLX, SHRX and SARX take the count modulo 32 or 64, so 32- and 64-bit
// shifts need no mask; narrower ones mask the count first. Without BMI2 the
// count goes through RCX, which the allocator frees, as for ShiftBy; with
// BMI2 a masked count goes through R11. A narrow source is zero-extended.
func shiftByModuloCPUPlan(operation op.Opcode, width uint8, dst, src, count backend.Register, profile abi.ResolvedCPU, text bool) []shiftByInstruction {
	if !validModuloShift(operation) || !(Policy{}).CanShiftBy(width) {
		return nil
	}
	var out []shiftByInstruction
	emit := func(code []byte, format string, args ...any) {
		out = append(out, shiftByInstruction{code: code})
		if text {
			out[len(out)-1].text = fmt.Sprintf(format, args...)
		}
	}
	narrow := func() {
		if width < 32 && operation != op.OpShiftRight {
			name := amd64RegisterNames8[dst]
			if width == 16 {
				name = amd64RegisterNames16[dst]
			}
			emit(appendNarrow(nil, dst, dst, width), "movzx %s, %s", amd64RegisterNames32[dst], name)
		}
	}
	if bmiShift(operation, width, profile) {
		if width < 32 {
			if count != 11 {
				emit(appendMovReg(nil, 11, uint8(count)), "mov R11, %s", amd64Name(count))
			}
			emit([]byte{0x41, 0x83, 0xe3, width - 1}, "and R11D, %d", width-1)
			count = 11
		}
		pp, mnemonic := byte(1), "shlx"
		switch operation {
		case op.OpShiftRight:
			pp, mnemonic = 3, "shrx"
		case op.OpShiftRightArithmetic:
			pp, mnemonic = 2, "sarx"
		}
		code := vexBMI(dst, src, count, pp, 0xf7)
		names := amd64RegisterNames[:]
		if width < 64 {
			code[2] &^= 0x80 // VEX.W0: the 32-bit form
			names = amd64RegisterNames32[:]
		}
		emit(code, "%s %s, %s, %s", mnemonic, names[dst], names[src], names[count])
		narrow()
		return out
	}
	if count != 1 {
		emit(appendMovReg(nil, 1, uint8(count)), "mov RCX, %s", amd64Name(count))
	}
	if dst != src {
		emit(appendMovReg(nil, uint8(dst), uint8(src)), "mov %s, %s", amd64Name(dst), amd64Name(src))
	}
	if width < 32 {
		emit([]byte{0x83, 0xe1, width - 1}, "and ECX, %d", width-1)
		if operation == op.OpShiftRightArithmetic {
			name := amd64RegisterNames8[dst]
			if width == 16 {
				name = amd64RegisterNames16[dst]
			}
			emit(appendSignExtend(nil, dst, dst, width), "movsx %s, %s", amd64Name(dst), name)
		}
	}
	rex := byte(0x40) | byte(dst>>3)
	name := amd64RegisterNames32[dst]
	if width == 64 {
		rex |= 8
		name = amd64Name(dst)
	}
	group, mnemonic := shiftByGroup(operation)
	code := []byte{0xd3, 0xc0 | group<<3 | byte(dst&7)}
	if rex != 0x40 {
		code = append([]byte{rex}, code...)
	}
	emit(code, "%s %s, CL", mnemonic, name)
	narrow()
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
	for _, i := range shiftByModuloCPUPlan(operation, width, dst, src, count, e.profile, false) {
		e.code = append(e.code, i.code...)
	}
}

// ShiftByModulo renders exactly the plan used by native emission.
func (e *TextAssembler) ShiftByModulo(operation op.Opcode, width uint8, dst, src, count backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.ShiftByModulo(operation, width, dst, src, count) }) {
		return
	}
	for _, i := range shiftByModuloCPUPlan(operation, width, dst, src, count, e.profile, true) {
		e.line(len(i.code), "%s", i.text)
	}
}
