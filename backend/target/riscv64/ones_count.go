package riscv64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func validOnesCount(w uint8, d, s backend.Register) bool {
	return validWidth(w) && validGeneralRegisters(d, s)
}

// onesCountWord is Zbb CPOP d, s at 64 bits and CPOPW at 32 bits and below,
// which counts a zero-extended narrow value.
func onesCountWord(w uint8, d, s backend.Register) uint32 {
	opcode := uint32(0x13)
	if w <= 32 {
		opcode = 0x1b
	}
	return iWord(0x602, uint32(s), 1, uint32(d), opcode)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// It is Zbb CPOP or CPOPW, so the profile needs "zbb". TextAssembler embeds
// ByteAssembler and renders the word.
func (e *ByteAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.require(validOnesCount(w, d, s)) {
		return
	}
	if !e.profile.Has("zbb") {
		if e.err == nil {
			e.err = machine.ErrUnsupportedOperation
		}
		return
	}
	e.words = append(e.words, onesCountWord(w, d, s))
}
