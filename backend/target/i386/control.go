package i386

import (
	"encoding/binary"
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// localAddressCall is the length of the CALL rel32 that starts
// OpLocalAddress; the address it pushes is that many bytes past the
// instruction's own.
const localAddressCall = 5

// isControl reports whether op is one of the operations Control encodes.
func isControl(op machine.Opcode) bool {
	switch op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true
	}
	return false
}

// controlCode appends the encoding of a control operation to code, reading
// only the fields its opcode uses. A is never ESP. None of the forms writes
// the flags.
//
// OpLocalAddress has no EIP-relative form: CALL to the next instruction
// pushes its address, POP takes it into A, and LEA adds the rest of Imm.
// The pushed word is popped again, so ESP ends unchanged, but the word below
// ESP is overwritten.
func controlCode(code []byte, ins machine.Instruction) ([]byte, bool) {
	clearUnused(&ins)
	a := byte(ins.A)
	if ins.Op != machine.OpTrap && (!validGeneralRegisters(ins.A) || a == 4) {
		return code, false
	}
	switch ins.Op {
	case machine.OpStackPointer:
		return append(code, 0x89, 0xe0|a), true // MOV a, ESP
	case machine.OpSetStackPointer:
		return append(code, 0x89, 0xc4|a<<3), true // MOV ESP, a
	case machine.OpLocalAddress:
		disp := int64(ins.Imm) - localAddressCall
		if disp < math.MinInt32 || disp > math.MaxInt32 {
			return code, false
		}
		code = append(code, 0xe8, 0, 0, 0, 0, 0x58|a) // CALL $+5; POP a
		if disp >= math.MinInt8 && disp <= math.MaxInt8 {
			return append(code, 0x8d, 0x40|a<<3|a, byte(disp)), true // LEA a, [a+disp8]
		}
		code = append(code, 0x8d, 0x80|a<<3|a) // LEA a, [a+disp32]
		return binary.LittleEndian.AppendUint32(code, uint32(disp)), true
	case machine.OpJumpRegister:
		return append(code, 0xff, 0xe0|a), true // JMP a
	case machine.OpTrap:
		if ins.Imm != 0 {
			return code, false
		}
		return append(code, 0x0f, 0x0b), true // UD2
	}
	return code, false
}

// Control implements OpStackPointer (MOV a, ESP), OpSetStackPointer (MOV
// ESP, a), OpLocalAddress (CALL $+5; POP a; LEA a, [a+Imm-5]),
// OpJumpRegister (JMP a) and OpTrap (UD2), and the split prologue's
// OpStackCheck and OpMoreStack (split.go).
func (e *ByteAssembler) Control(ins machine.Instruction) error {
	if !isControl(ins.Op) && !isSplit(ins.Op) {
		return machine.ErrUnsupportedOperation
	}
	if !e.require(validInstructionRegisters(ins)) {
		return e.err
	}
	if isSplit(ins.Op) {
		code, ok := splitCode(e.code, ins, e.pc, true)
		if !e.require(ok) {
			return e.err
		}
		e.code = code
		return nil
	}
	code, ok := controlCode(e.code, ins)
	if !e.require(ok) {
		return e.err
	}
	e.code = code
	return nil
}

func (e *TextAssembler) Control(ins machine.Instruction) error {
	if isSplit(ins.Op) {
		if _, ok := splitCode(nil, ins, e.pc, true); !e.require(validInstructionRegisters(ins) && ok) {
			return e.err
		}
		e.splitText(ins)
		return e.ByteAssembler.Control(ins)
	}
	if !isControl(ins.Op) {
		return machine.ErrUnsupportedOperation
	}
	if _, ok := controlCode(nil, ins); !e.require(validInstructionRegisters(ins) && ok) {
		return e.err
	}
	clearUnused(&ins)
	a := name(ins.A)
	switch ins.Op {
	case machine.OpStackPointer:
		e.record("mov %s, ESP", a)
	case machine.OpSetStackPointer:
		e.record("mov ESP, %s", a)
	case machine.OpLocalAddress:
		e.record("call $+5; pop %s; lea %s, [%s%+d]", a, a, a, int64(ins.Imm)-localAddressCall)
	case machine.OpJumpRegister:
		e.record("jmp %s", a)
	case machine.OpTrap:
		e.record("ud2")
	}
	return e.ByteAssembler.Control(ins)
}
