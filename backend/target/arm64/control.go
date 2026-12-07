package arm64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// localAddressReach bounds OpLocalAddress's offset: ADR's signed 21-bit
// byte offset, ±1 MiB.
const localAddressReach = 1 << 20

// isControl reports whether op is one of the operations Control encodes.
func isControl(op machine.Opcode) bool {
	switch op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true
	}
	return false
}

// controlWord encodes a control operation, reading only the fields its
// opcode uses. A is never register 31, which these fields would read as SP
// or XZR. None of the forms writes NZCV.
func controlWord(ins *machine.Instruction) (uint32, bool) {
	a := uint32(ins.A)
	if ins.Op != machine.OpTrap && !validRegister(xn, a) {
		return 0, false
	}
	switch ins.Op {
	case machine.OpStackPointer:
		return 0x910003e0 | a, true // ADD Xa, SP, #0
	case machine.OpSetStackPointer:
		return 0x9100001f | a<<5, true // ADD SP, Xa, #0
	case machine.OpLocalAddress:
		offset := int64(ins.Imm)
		if offset < -localAddressReach || offset >= localAddressReach {
			return 0, false
		}
		// ADR Xa, #offset: immlo in bits 29-30, immhi in bits 5-23.
		return 0x10000000 | uint32(offset&3)<<29 | uint32(offset>>2&0x7ffff)<<5 | a, true
	case machine.OpJumpRegister:
		return 0xd61f0000 | a<<5, true // BR Xa
	case machine.OpTrap:
		if ins.Imm > 0xffff {
			return 0, false
		}
		return 0xd4200000 | uint32(ins.Imm)<<5, true // BRK #Imm
	}
	return 0, false
}

// Control implements OpStackPointer (MOV Xa, SP), OpSetStackPointer (MOV
// SP, Xa), OpLocalAddress (ADR Xa, #Imm), OpJumpRegister (BR Xa) and
// OpTrap (BRK #Imm), each one instruction word, and the split prologue's
// OpStackCheck and OpMoreStack (split.go).
func (e *ByteAssembler) Control(ins machine.Instruction) error {
	if !isControl(ins.Op) && !isSplit(ins.Op) {
		return machine.ErrUnsupportedOperation
	}
	if !e.require(validVisitFields(&ins)) {
		return e.err
	}
	if isSplit(ins.Op) {
		if !e.require(validInstructionRegisters(&ins)) {
			return e.err
		}
		words, ok := splitWords(&ins, e.pc, true)
		if !e.require(ok) {
			return e.err
		}
		e.words = append(e.words, words...)
		return nil
	}
	if ins.Op != machine.OpTrap && !e.requireRegister(xn, uint32(ins.A)) {
		return e.err
	}
	if !e.require(validInstructionRegisters(&ins)) {
		return e.err
	}
	word, _ := controlWord(&ins)
	e.words = append(e.words, word)
	return nil
}

func (e *TextAssembler) Control(ins machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Control(ins) }); err != nil {
		return err
	}
	clearUnused(&ins)
	if isSplit(ins.Op) {
		e.splitText(ins)
		return nil
	}
	a := registerName(xn, uint32(ins.A), 64)
	switch ins.Op {
	case machine.OpStackPointer:
		e.line("mov %s, SP", a)
	case machine.OpSetStackPointer:
		e.line("mov SP, %s", a)
	case machine.OpLocalAddress:
		e.line("adr %s, %#x", a, int64(e.pc)+int64(ins.Imm))
	case machine.OpJumpRegister:
		e.line("br %s", a)
	case machine.OpTrap:
		e.line("brk #%#x", ins.Imm)
	}
	return nil
}
