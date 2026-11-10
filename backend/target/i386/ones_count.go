package i386

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// WithCPU selects an immutable contract for 386 (or the zero baseline), which
// decides the optional instructions the assembler accepts: POPCNT needs
// "popcnt". It panics if p was resolved for another architecture.
func (e *ByteAssembler) WithCPU(p abi.ResolvedCPU) *ByteAssembler {
	if p.Architecture() != "" && p.Architecture() != "386" {
		panic("i386: foreign CPU architecture")
	}
	e.profile = p
	return e
}

// WithCPU selects an immutable contract for 386 (or the zero baseline), which
// decides the optional instructions the assembler accepts: POPCNT needs
// "popcnt". It panics if p was resolved for another architecture.
func (e *TextAssembler) WithCPU(p abi.ResolvedCPU) *TextAssembler {
	e.ByteAssembler.WithCPU(p)
	return e
}

func validOnesCount(w uint8, d, s backend.Register) bool {
	return (w == 8 || w == 16 || w == 32) && validGeneralRegisters(d, s)
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// On 386 w is at most 32: it is POPCNT d, s at 32 bits, which counts a
// zero-extended narrow value. POPCNT writes ZF (set when s is zero) and
// clears CF, OF, SF, AF and PF.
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
	e.code = append(e.code, 0xf3, 0x0f, 0xb8, modRM(3, byte(d), byte(s)))
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
func (e *TextAssembler) OnesCount(w uint8, d, s backend.Register) {
	before := len(e.code)
	e.ByteAssembler.OnesCount(w, d, s)
	if len(e.code) != before {
		e.record("popcnt %s, %s", name(d), name(s))
	}
}
