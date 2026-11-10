package ppc64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// onesCountInstruction selects POPCNTD at 64 bits and POPCNTW below, which
// counts a zero-extended narrow value: its high word count is zero.
func onesCountInstruction(w uint8, d, s backend.Register) (Instruction, bool) {
	if w != 8 && w != 16 && w != 32 && w != 64 || d > 31 || s > 31 {
		return Instruction{}, false
	}
	native := Instruction{Op: popcntd, A: d, B: s}
	if w < 64 {
		native.Op = popcntw
	}
	return native, true
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// POPCNTD and POPCNTW are in the POWER8 floor, so the profile always has
// them. The assembler keeps no error state otherwise, so an invalid width or
// register is recorded and returned by the next Visit or Data, and Bytes
// returns nil until Reset.
func (e *ByteAssembler) OnesCount(w uint8, d, s backend.Register) {
	native, ok := onesCountInstruction(w, d, s)
	if !ok {
		e.fail(machine.ErrUnsupportedOperation)
		return
	}
	if err := e.Visit(native); err != nil {
		e.fail(err)
	}
}

// OnesCount writes the number of set bits of the w-bit value in s to d.
// w is 8, 16, 32 or 64 and s is zero-extended from w. It records an error
// (ErrUnsupportedOperation) when the assembler's CPU profile lacks the
// instruction it needs.
//
// An invalid width or register is returned by the next Visit or Data.
func (e *TextAssembler) OnesCount(w uint8, d, s backend.Register) {
	native, ok := onesCountInstruction(w, d, s)
	if !ok {
		e.fail(machine.ErrUnsupportedOperation)
		return
	}
	native.PC = e.size
	if err := e.Visit(native); err != nil {
		e.fail(err)
	}
}

func (e *ByteAssembler) fail(err error) {
	if e.err == nil {
		e.err = err
	}
}

func (e *TextAssembler) fail(err error) {
	if e.err == nil {
		e.err = err
	}
}
