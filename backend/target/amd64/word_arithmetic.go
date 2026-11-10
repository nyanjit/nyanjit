package amd64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func (Policy) CanMulHigh(w uint8) bool   { return w == 8 || w == 16 || w == 32 || w == 64 }
func (Policy) CanWordCarry(w uint8) bool { return w == 64 }
func mulHighCPUPlan(w uint8, d, a, b backend.Register, profile abi.ResolvedCPU, text bool) []shiftByInstruction {
	var out []shiftByInstruction
	move := func(d, s backend.Register) {
		if d != s {
			out = append(out, shiftByInstruction{code: appendMovReg(nil, uint8(d), uint8(s))})
			if text {
				out[len(out)-1].text = fmt.Sprintf("mov %s, %s", amd64Name(d), amd64Name(s))
			}
		}
	}
	if w == 64 {
		if profile.Has("bmi2") {
			move(2, a)
			out = append(out, shiftByInstruction{code: vexBMI(d, b, 11, 3, 0xf6)})
			if text {
				out[len(out)-1].text = fmt.Sprintf("mulx %s, R11, %s", amd64Name(d), amd64Name(b))
			}
			return out
		}
		move(0, a)
		out = append(out, shiftByInstruction{code: []byte{0x48 | byte(b>>3), 0xf7, 0xe0 | byte(b&7)}})
		if text {
			out[len(out)-1].text = "mul " + amd64Name(b)
		}
		move(d, 2)
	} else {
		move(d, a)
		out = append(out, shiftByInstruction{code: appendBinary(nil, op.OpMul, uint8(d), uint8(d), uint8(b))})
		if text {
			out[len(out)-1].text = fmt.Sprintf("imul %s, %s", amd64Name(d), amd64Name(b))
		}
		out = append(out, shiftByInstruction{code: appendShift(nil, op.OpShiftRight, 64, d, d, w)})
		if text {
			out[len(out)-1].text = fmt.Sprintf("shr %s, %d", amd64Name(d), w)
		}
	}
	return out
}

func (e *ByteAssembler) MulHigh(w uint8, d, a, b backend.Register) {
	if !e.require((validGeneralRegisters(d, a, b)) && (validWidth(w))) {
		return
	}

	for _, i := range mulHighCPUPlan(w, d, a, b, e.profile, false) {
		e.code = append(e.code, i.code...)
	}
}
func (e *TextAssembler) MulHigh(w uint8, d, a, b backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.MulHigh(w, d, a, b) }) {
		return
	}
	for _, i := range mulHighCPUPlan(w, d, a, b, e.profile, true) {
		e.line(len(i.code), "%s", i.text)
	}
}

// CanMulHighSigned reports native signed high products for every width.
func (Policy) CanMulHighSigned(w uint8) bool { return validWidth(w) }

// validMulHighSigned reports whether the operands fit the expansion: the
// 64-bit form loads B into RAX before IMUL reads C, and narrower forms
// sign-extend C into R11 before B.
func validMulHighSigned(w uint8, d, a, b backend.Register) bool {
	if !validGeneralRegisters(d, a, b) || !validWidth(w) {
		return false
	}
	if w == 64 {
		return b != 0 || a == 0
	}
	return a != 11
}

// mulHighSignedPlan forms the high Bits of signed B*C in A. 64 bits use the
// one-operand IMUL into RDX:RAX. Narrower widths multiply the sign-extended
// operands in 64 bits, where the product is exact, and shift its high half
// down; SHR zero-extends a 32-bit result and MOVZX a narrower one.
func mulHighSignedPlan(w uint8, d, a, b backend.Register, text bool) []shiftByInstruction {
	var out []shiftByInstruction
	emit := func(code []byte) { out = append(out, shiftByInstruction{code: code}) }
	describe := func(format string, args ...any) { out[len(out)-1].text = fmt.Sprintf(format, args...) }
	move := func(dst, src backend.Register) {
		if dst != src {
			emit(appendMovReg(nil, uint8(dst), uint8(src)))
			if text {
				describe("mov %s, %s", amd64Name(dst), amd64Name(src))
			}
		}
	}
	if w == 64 {
		move(0, a)
		emit([]byte{0x48 | byte(b>>3), 0xf7, 0xe8 | byte(b&7)})
		if text {
			describe("imul %s", amd64Name(b))
		}
		move(d, 2)
		return out
	}
	extend := func(dst, src backend.Register) {
		emit(appendSignExtend(nil, dst, src, w))
		if text {
			switch w {
			case 32:
				describe("movsxd %s, %s", amd64Name(dst), amd64RegisterNames32[src])
			case 16:
				describe("movsx %s, %s", amd64Name(dst), amd64RegisterNames16[src])
			default:
				describe("movsx %s, %s", amd64Name(dst), amd64RegisterNames8[src])
			}
		}
	}
	extend(11, b)
	extend(d, a)
	emit(appendBinary(nil, op.OpMul, uint8(d), uint8(d), 11))
	if text {
		describe("imul %s, R11", amd64Name(d))
	}
	emit(appendShift(nil, op.OpShiftRight, 64, d, d, w))
	if text {
		describe("shr %s, %d", amd64Name(d), w)
	}
	if w == 8 || w == 16 {
		emit(appendNarrow(nil, d, d, w))
		if text {
			name := amd64RegisterNames8[d]
			if w == 16 {
				name = amd64RegisterNames16[d]
			}
			describe("movzx %s, %s", amd64RegisterNames32[d], name)
		}
	}
	return out
}

func (e *ByteAssembler) MulHighSigned(w uint8, d, a, b backend.Register) {
	if !e.require(validMulHighSigned(w, d, a, b)) {
		return
	}
	for _, i := range mulHighSignedPlan(w, d, a, b, false) {
		e.code = append(e.code, i.code...)
	}
}

func (e *TextAssembler) MulHighSigned(w uint8, d, a, b backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.MulHighSigned(w, d, a, b) }) {
		return
	}
	for _, i := range mulHighSignedPlan(w, d, a, b, true) {
		e.line(len(i.code), "%s", i.text)
	}
}

func wordCarryPlan(ins machine.Instruction, text bool) []shiftByInstruction {
	var out []shiftByInstruction
	emit := func(code []byte) { out = append(out, shiftByInstruction{code: code}) }
	describe := func(format string, args ...any) { out[len(out)-1].text = fmt.Sprintf(format, args...) }
	move := func(d, s backend.Register) {
		if d != s {
			emit(appendMovReg(nil, uint8(d), uint8(s)))
			if text {
				describe("mov %s, %s", amd64Name(d), amd64Name(s))
			}
		}
	}
	flags := func(a, b backend.Register) {
		move(11, a)
		operation := "add"
		if ins.Arithmetic == op.OpSub {
			operation = "sub"
		}
		emit(appendBinary(nil, ins.Arithmetic, 11, 11, uint8(b)))
		if text {
			describe("%s R11, %s", operation, amd64Name(b))
		}
	}
	if ins.Op == machine.OpCarryBit {
		if ins.CarryMode != machine.CarryFlags {
			flags(ins.B, ins.C)
		}
		emit(appendMovImm64(nil, uint8(ins.A), 0))
		if text {
			describe("mov %s, 0", amd64RegisterNames32[ins.A])
		}
		emit([]byte{0x40 | byte(ins.A>>3), 0x0f, 0x92, 0xc0 | byte(ins.A&7)})
		if text {
			describe("setb %s", amd64RegisterNames8[ins.A])
		}
		return out
	}
	switch ins.CarryMode {
	case machine.CarryOperands:
		flags(ins.D, ins.E)
	case machine.CarryValue, machine.CarryBitValue:
		emit([]byte{0x48 | byte(ins.D>>3), 0x0f, 0xba, 0xe0 | byte(ins.D&7), 0})
		if text {
			describe("bt %s, 0", amd64Name(ins.D))
		}
	}
	move(ins.A, ins.B)
	opcode := byte(0x11)
	operation := "adc"
	if ins.Arithmetic == op.OpSub {
		opcode = 0x19
		operation = "sbb"
	}
	emit([]byte{0x48 | byte(ins.C>>3)<<2 | byte(ins.A>>3), opcode, 0xc0 | byte(ins.C&7)<<3 | byte(ins.A&7)})
	if text {
		describe("%s %s, %s", operation, amd64Name(ins.A), amd64Name(ins.C))
	}
	return out
}
func (e *ByteAssembler) WordCarry(ins machine.Instruction) {
	if !e.require(ins.Op == machine.OpCarryBit || ins.Op == machine.OpWordCarry) {
		return
	}
	if !e.require((validInstructionRegisters(&ins))) {
		return
	}

	for _, i := range wordCarryPlan(ins, false) {
		e.code = append(e.code, i.code...)
	}
}
func (e *TextAssembler) WordCarry(ins machine.Instruction) {
	if !e.valid(func(enc *ByteAssembler) { enc.WordCarry(ins) }) {
		return
	}
	for _, i := range wordCarryPlan(ins, true) {
		e.line(len(i.code), "%s", i.text)
	}
}
