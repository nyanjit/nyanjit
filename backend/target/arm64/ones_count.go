package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
)

// onesCountScratch is the vector register the population count works in.
// The allocator never assigns V30 or V31; shuffles use them too.
const onesCountScratch = 31

func validOnesCount(w uint8, d, s backend.Register) bool {
	return validWidth(w) && validGeneralRegisters(d, s)
}

// onesCountWords is FMOV D31, Xs (FMOV S31, Ws below 64 bits), CNT V31.8B,
// ADDV B31 and FMOV Wd, S31: AdvSIMD, which every arm64 profile has. The
// count zero-extends into d. NZCV is not written; V31 is.
func onesCountWords(w uint8, d, s backend.Register) [4]uint32 {
	move := uint32(0x9e670000) // FMOV Dd, Xn
	if w < 64 {
		move = 0x1e270000 // FMOV Sd, Wn
	}
	return [4]uint32{
		move | uint32(s)<<5 | onesCountScratch,
		0x0e205800 | onesCountScratch<<5 | onesCountScratch, // CNT V31.8B, V31.8B
		0x0e31b800 | onesCountScratch<<5 | onesCountScratch, // ADDV B31, V31.8B
		0x1e260000 | onesCountScratch<<5 | uint32(d),        // FMOV Wd, S31
	}
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// Every arm64 profile has the AdvSIMD form, which writes V31.
func (e *ByteAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.require(validOnesCount(w, d, s)) {
		return
	}
	words := onesCountWords(w, d, s)
	e.words = append(e.words, words[:]...)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
func (e *TextAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.OnesCount(w, d, s) }) {
		return
	}
	if w == 64 {
		e.line("fmov D31, %s", registerName(xnOrZR, uint32(s), 64))
	} else {
		e.line("fmov S31, %s", registerName(xnOrZR, uint32(s), 32))
	}
	e.line("cnt V31.8B, V31.8B")
	e.line("addv B31, V31.8B")
	e.line("fmov %s, S31", registerName(xnOrZR, uint32(d), 32))
}
