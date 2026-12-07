package riscv64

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

// controlWords encodes a control operation, reading only the fields its
// opcode uses. A is never x0, which reads as zero, or x2, the stack pointer.
//
// OpLocalAddress is AUIPC a, hi20 then ADDI a, a, lo12, both relative to
// the AUIPC, which is the instruction's own address: hi20 rounds Imm to the
// nearest 4 KiB so that the signed lo12 covers the rest.
func controlWords(ins *machine.Instruction) ([]uint32, bool) {
	a := uint32(ins.A)
	if ins.Op != machine.OpTrap && (!validGeneralRegisters(ins.A) || a == 0 || a == 2) {
		return nil, false
	}
	switch ins.Op {
	case machine.OpStackPointer:
		return []uint32{0x00010013 | a<<7}, true // ADDI a, x2, 0
	case machine.OpSetStackPointer:
		return []uint32{0x00000113 | a<<15}, true // ADDI x2, a, 0
	case machine.OpLocalAddress:
		offset := int64(ins.Imm)
		if offset < -(1<<31)-0x800 || offset > (1<<31)-0x801 {
			return nil, false
		}
		hi := (offset + 0x800) >> 12
		lo := offset - hi<<12
		return []uint32{
			0x00000017 | a<<7 | uint32(hi)<<12,               // AUIPC a, hi20
			0x00000013 | a<<7 | a<<15 | uint32(lo)&0xfff<<20, // ADDI a, a, lo12
		}, true
	case machine.OpJumpRegister:
		return []uint32{0x00000067 | a<<15}, true // JALR x0, 0(a)
	case machine.OpTrap:
		if ins.Imm != 0 {
			return nil, false
		}
		return []uint32{0x00100073}, true // EBREAK
	}
	return nil, false
}

// controlSize is the byte size of a valid control operation, or zero.
func controlSize(ins *machine.Instruction) int {
	words, _ := controlWords(ins)
	return len(words) * 4
}

// Control implements OpStackPointer (MV a, SP), OpSetStackPointer (MV SP,
// a), OpLocalAddress (AUIPC and ADDI), OpJumpRegister (JR a) and OpTrap
// (EBREAK, SIGTRAP on Linux), and the split prologue's OpStackCheck and
// OpMoreStack (split.go).
func (e *ByteAssembler) Control(ins machine.Instruction) error {
	if !isControl(ins.Op) && !isSplit(ins.Op) {
		return machine.ErrUnsupportedOperation
	}
	if !e.require(validVisitFields(&ins) && validInstructionRegisters(&ins)) {
		return e.err
	}
	if isSplit(ins.Op) {
		words, ok := splitWords(&ins, e.pc, true)
		if !e.require(ok) {
			return e.err
		}
		e.words = append(e.words, words...)
		return nil
	}
	words, ok := controlWords(&ins)
	if !e.require(ok) {
		return e.err
	}
	e.words = append(e.words, words...)
	return nil
}

// Control renders a control operation as ByteAssembler.Control encodes it.
func (e *TextAssembler) Control(ins machine.Instruction) error {
	return e.ByteAssembler.Control(ins)
}
