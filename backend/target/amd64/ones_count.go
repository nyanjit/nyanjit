package amd64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func validOnesCount(w uint8, d, s backend.Register) bool {
	return validWidth(w) && validGeneralRegisters(d, s)
}

// onesCountCode is POPCNT d, s: F3 [REX] 0F B8 /r, 64-bit for w == 64 and
// 32-bit otherwise, which counts a zero-extended narrow value and
// zero-extends the count. It writes ZF (set when s is zero) and clears CF,
// OF, SF, AF and PF.
func onesCountCode(w uint8, d, s backend.Register) []byte {
	return append([]byte{0xf3}, gpRR(w == 64, uint8(d), uint8(s), false, 0x0f, 0xb8)...)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
func (e *ByteAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.require(validOnesCount(w, d, s)) {
		return
	}
	if !e.profile.Has("popcnt") {
		if e.err == nil {
			e.err = machine.ErrUnsupportedOperation
		}
		return
	}
	e.code = append(e.code, onesCountCode(w, d, s)...)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
func (e *TextAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.OnesCount(w, d, s) }) {
		return
	}
	names := gpNames(w == 64)
	e.line(len(onesCountCode(w, d, s)), "popcnt %s, %s", names(uint8(d)), names(uint8(s)))
}
