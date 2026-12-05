package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// compareWordRegister emits CMP Wleft, Wright (SUBS WZR): the low 32 bits
// of both registers compared as 32-bit values.
func (e *ByteAssembler) compareWordRegister(left, right backend.Register) {
	if !e.require(validGeneralRegisters(left, right)) {
		return
	}
	e.words = append(e.words, 0x6B00001F|uint32(right)<<16|uint32(left)<<5)
}

// compareWordImmediate emits CMP Wreg, #value, or CMN for a negative value,
// with the same immediate forms as CompareImmediate; register 31 is WSP.
func (e *ByteAssembler) compareWordImmediate(reg backend.Register, value int64) {
	if !e.require(validGeneralRegisters(reg)) {
		return
	}
	operation, immediate, shift, ok := addSubImmediate(op.OpSub, 32, uint64(value))
	if !e.require(ok) {
		return
	}
	base := uint32(0x7100001F)
	if operation == op.OpAdd {
		base = 0x3100001F
	}
	if shift == 12 {
		base |= 1 << 22
	}
	e.words = append(e.words, base|immediate<<10|uint32(reg)<<5)
}

func (e *TextAssembler) compareWordRegister(left, right backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.compareWordRegister(left, right) }) {
		return
	}
	e.line("cmp %s, %s", registerName(xnOrZR, uint32(left), 32), registerName(xnOrZR, uint32(right), 32))
}

func (e *TextAssembler) compareWordImmediate(reg backend.Register, value int64) {
	if !e.valid(func(enc *ByteAssembler) { enc.compareWordImmediate(reg, value) }) {
		return
	}
	operation, immediate, shift, _ := addSubImmediate(op.OpSub, 32, uint64(value))
	mnemonic := "cmp"
	if operation == op.OpAdd {
		mnemonic = "cmn"
	}
	if shift == 12 {
		e.line("%s %s, #%d, lsl #12", mnemonic, registerName(xnOrSP, uint32(reg), 32), immediate)
	} else {
		e.line("%s %s, #%d", mnemonic, registerName(xnOrSP, uint32(reg), 32), immediate)
	}
}
