package amd64

import "github.com/moriyoshi/nyanjit/backend"

// compareWordSize returns the encoded size of a 32-bit compare of reg with
// right (a register) or with value: CMP r32, r32 (39 /r) is 2 bytes, and an
// immediate CMP r32, imm8 (83 /7 ib) 3 or CMP r32, imm32 (81 /7 id) 6; R8 to
// R15 add a REX byte.
func compareWordSize(reg, right backend.Register, value int64, immediate bool) int {
	if immediate {
		n := 6
		if value >= -128 && value <= 127 {
			n = 3
		}
		if reg >= 8 {
			n++
		}
		return n
	}
	if reg >= 8 || right >= 8 {
		return 3
	}
	return 2
}

// compareWordRegister emits CMP left32, right32: the low 32 bits of both
// registers compared as 32-bit values.
func (e *ByteAssembler) compareWordRegister(left, right backend.Register) {
	if !e.require(validGeneralRegisters(left, right)) {
		return
	}
	if left >= 8 || right >= 8 {
		e.code = append(e.code, 0x40|byte(right>>3)<<2|byte(left>>3))
	}
	e.code = append(e.code, 0x39, 0xC0|byte(right&7)<<3|byte(left&7))
}

// compareWordImmediate emits CMP reg32, imm8 when value fits a signed byte,
// and CMP reg32, imm32 otherwise.
func (e *ByteAssembler) compareWordImmediate(reg backend.Register, value int64) {
	if !e.require(validGeneralRegisters(reg) && value >= -1<<31 && value <= 1<<31-1) {
		return
	}
	if reg >= 8 {
		e.code = append(e.code, 0x41)
	}
	if value >= -128 && value <= 127 {
		e.code = append(e.code, 0x83, 0xF8|byte(reg&7), byte(value))
		return
	}
	e.code = appendDisp32(append(e.code, 0x81, 0xF8|byte(reg&7)), uint32(value))
}

func (e *TextAssembler) compareWordRegister(left, right backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.compareWordRegister(left, right) }) {
		return
	}
	e.line(compareWordSize(left, right, 0, false), "cmp %s, %s", amd64RegisterNames32[left], amd64RegisterNames32[right])
}

func (e *TextAssembler) compareWordImmediate(reg backend.Register, value int64) {
	if !e.valid(func(enc *ByteAssembler) { enc.compareWordImmediate(reg, value) }) {
		return
	}
	e.line(compareWordSize(reg, 0, value, true), "cmp %s, %d", amd64RegisterNames32[reg], value)
}
