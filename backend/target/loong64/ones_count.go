package loong64

import (
	"github.com/moriyoshi/nyanjit/backend"
)

func validOnesCount(w uint8, d, s backend.Register) bool {
	return validWidth(w) && validGeneralRegisters(d, s)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// LA64 has no scalar population count. This is the LSX form: movgr2fr.d
// f0, s; vpcnt.d vr0, vr0; movfr2gr.d d, f0. It writes f0/vr0, an expansion
// temporary. The assembler does not check the CPU profile; compile selects
// the form only when the Target's vector lowering uses LSX, so a profile
// without "lsx", or VectorsOff(), counts inline instead.
// TextAssembler embeds ByteAssembler and renders the plan.
func (e *ByteAssembler) OnesCount(w uint8, d, s backend.Register) {
	if !e.require(validOnesCount(w, d, s)) {
		return
	}
	e.emit(0x452a<<10 | uint32(s)<<5)
	if !e.sizeOnly {
		e.describe("movgr2fr.d %s, %s", registerSpelling(uint32(fieldFP)<<5), registerSpelling(s))
	}
	e.emit(0x729c2c00)
	if !e.sizeOnly {
		e.describe("vpcnt.d %s, %s", registerSpelling(uint32(fieldVR)<<5), registerSpelling(uint32(fieldVR)<<5))
	}
	e.emit(0x452e<<10 | uint32(d))
	if !e.sizeOnly {
		e.describe("movfr2gr.d %s, %s", registerSpelling(d), registerSpelling(uint32(fieldFP)<<5))
	}
}
