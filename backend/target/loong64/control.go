package loong64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// isControl reports whether op is one of the operations Control encodes.
func isControl(op machine.Opcode) bool {
	switch op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true
	}
	return false
}

// validControl checks the fields a control operation reads. A is never r0,
// which reads as zero, or r3, the stack pointer. OpLocalAddress reaches
// PCADDU12I's ±2 GiB, OpTrap takes code 0 only.
func validControl(i machine.Instruction) bool {
	if i.Op != machine.OpTrap && (!validGeneralRegisters(i.A) || i.A == 0 || i.A == 3) {
		return false
	}
	switch i.Op {
	case machine.OpLocalAddress:
		offset := int64(i.Imm)
		return offset >= -(1<<31) && offset <= (1<<31)-2049
	case machine.OpTrap:
		return i.Imm == 0
	}
	return isControl(i.Op)
}

// shortLocalAddress reports whether PCADDI alone reaches offset: a multiple
// of 4 within ±2 MiB.
func shortLocalAddress(offset int64) bool {
	return offset%4 == 0 && offset >= -(1<<21) && offset < 1<<21
}

// Control implements OpStackPointer (OR a, r3, r0), OpSetStackPointer (OR
// r3, a, r0), OpLocalAddress (PCADDI a, Imm/4 when Imm is a multiple of 4
// within ±2 MiB, else PCADDU12I and ADDI.D), OpJumpRegister (JIRL r0, a, 0)
// and OpTrap (BREAK 0, SIGTRAP on Linux). None of them writes a register
// other than A, or r3 for OpSetStackPointer. It also encodes the split
// prologue's OpStackCheck and OpMoreStack (split.go).
func (e *ByteAssembler) Control(i machine.Instruction) error {
	if isSplit(i.Op) {
		if e.require(validInstructionRegisters(i) && validSplit(i)) {
			e.split(i)
		}
		return e.err
	}
	if !isControl(i.Op) {
		return machine.ErrUnsupportedOperation
	}
	if !e.require(validInstructionRegisters(i) && validControl(i)) {
		return e.err
	}
	switch i.Op {
	case machine.OpStackPointer:
		e.rrr(0x00150000, "or", i.A, 3, 0)
	case machine.OpSetStackPointer:
		e.rrr(0x00150000, "or", 3, i.A, 0)
	case machine.OpLocalAddress:
		offset := int64(i.Imm)
		if shortLocalAddress(offset) {
			e.emit(0x18000000 | uint32(offset>>2)&0xfffff<<5 | uint32(i.A))
			if !e.sizeOnly {
				e.describe("pcaddi %s, %d", registerSpelling(i.A), offset>>2)
			}
			break
		}
		hi := (offset + 2048) >> 12
		e.upper(0x1c000000, "pcaddu12i", i.A, uint64(hi))
		e.ri(0x02c00000, "addi.d", i.A, i.A, offset-hi*4096)
	case machine.OpJumpRegister:
		e.emit(0x4c000000 | uint32(i.A)<<5)
		if !e.sizeOnly {
			e.describe("jirl r0, %s, 0", registerSpelling(i.A))
		}
	case machine.OpTrap:
		e.emit(0x002a0000)
		if !e.sizeOnly {
			e.describe("break 0")
		}
	}
	return e.err
}

// Control renders a control operation as ByteAssembler.Control encodes it.
func (e *TextAssembler) Control(i machine.Instruction) error {
	return e.ByteAssembler.Control(i)
}
