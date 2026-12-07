package amd64

import (
	"encoding/binary"
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// localAddressSize is the length of LEA r64, [RIP+disp32].
const localAddressSize = 7

// isControl reports whether op is one of the operations Control encodes.
func isControl(op machine.Opcode) bool {
	switch op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true
	}
	return false
}

// controlCode appends the encoding of a control operation to code, reading
// only the fields its opcode uses. A is never RSP. None of the forms writes
// the flags.
func controlCode(code []byte, ins *machine.Instruction) ([]byte, bool) {
	a := byte(ins.A)
	if ins.Op != machine.OpTrap && (!validGeneralRegisters(ins.A) || a == 4) {
		return code, false
	}
	switch ins.Op {
	case machine.OpStackPointer:
		return append(code, 0x48|a>>3, 0x89, 0xe0|a&7), true // MOV ra, RSP
	case machine.OpSetStackPointer:
		return append(code, 0x48|a>>3<<2, 0x89, 0xc4|(a&7)<<3), true // MOV RSP, ra
	case machine.OpLocalAddress:
		// RIP-relative addressing counts from the next instruction.
		disp := int64(ins.Imm) - localAddressSize
		if disp < math.MinInt32 || disp > math.MaxInt32 {
			return code, false
		}
		code = append(code, 0x48|a>>3<<2, 0x8d, 0x05|(a&7)<<3) // LEA ra, [RIP+disp32]
		return binary.LittleEndian.AppendUint32(code, uint32(disp)), true
	case machine.OpJumpRegister:
		if a >= 8 {
			code = append(code, 0x41)
		}
		return append(code, 0xff, 0xe0|a&7), true // JMP ra
	case machine.OpTrap:
		if ins.Imm != 0 {
			return code, false
		}
		return append(code, 0x0f, 0x0b), true // UD2
	}
	return code, false
}

// controlSize is the byte size of a valid control operation, or zero.
func controlSize(ins *machine.Instruction) int {
	var buf [localAddressSize]byte
	code, ok := controlCode(buf[:0], ins)
	if !ok {
		return 0
	}
	return len(code)
}

// Control implements OpStackPointer (MOV ra, RSP), OpSetStackPointer (MOV
// RSP, ra), OpLocalAddress (LEA ra, [RIP+disp32] with disp32 = Imm-7),
// OpJumpRegister (JMP ra) and OpTrap (UD2), and the split prologue's
// OpStackCheck and OpMoreStack (split.go).
func (e *ByteAssembler) Control(ins machine.Instruction) error {
	if !isControl(ins.Op) && !isSplit(ins.Op) {
		return machine.ErrUnsupportedOperation
	}
	if !e.require(validVisitFields(&ins) && validInstructionRegisters(&ins)) {
		return e.err
	}
	if isSplit(ins.Op) {
		code, ok := splitCode(e.code, &ins, e.pc, true)
		if !e.require(ok) {
			return e.err
		}
		e.code = code
		return nil
	}
	code, ok := controlCode(e.code, &ins)
	if !e.require(ok) {
		return e.err
	}
	e.code = code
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
	size := controlSize(&ins)
	a := amd64Name(ins.A)
	switch ins.Op {
	case machine.OpStackPointer:
		e.line(size, "mov %s, RSP", a)
	case machine.OpSetStackPointer:
		e.line(size, "mov RSP, %s", a)
	case machine.OpLocalAddress:
		e.line(size, "lea %s, [rip + %d] # %#x", a, int64(ins.Imm)-localAddressSize, int64(e.pc)+int64(ins.Imm))
	case machine.OpJumpRegister:
		e.line(size, "jmp %s", a)
	case machine.OpTrap:
		e.line(size, "ud2")
	}
	return nil
}
