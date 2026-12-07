package ppc64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// The control operations write no CR field and no XER bit:
//
//	OpStackPointer     mr a, r1
//	OpSetStackPointer  mr r1, a
//	OpLocalAddress     mflr r12; bcl 20, 31, $+4; mflr a; mtlr r12;
//	                   addis a, a, ha(Imm-8); addi a, a, lo(Imm-8)
//	OpJumpRegister     mtctr a; bctr
//	OpTrap             trap (tw 31, 0, 0)
//
// OpLocalAddress has no PC-relative add on POWER8, so it reads the PC that
// BCL leaves in LR, as OpLiteralAddress does: r12 holds LR meanwhile, and LR
// is restored. ADDIS or ADDI is left out when its half of Imm-8 is zero.
// OpJumpRegister writes CTR.

// isControl reports whether op is one of the operations Control encodes.
func isControl(op machine.Opcode) bool {
	switch op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true
	}
	return false
}

// control expands a control operation. A is a GPR other than r1, and for
// OpLocalAddress also other than r0, r2, r12 and r13 (see
// validLiteralAddressDestination).
func (p *expansion) control(ins machine.Instruction, pc int) error {
	if isSplit(ins.Op) {
		return p.split(ins, pc)
	}
	a := ins.A
	switch ins.Op {
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpJumpRegister:
		if a > 31 || a == 1 {
			return machine.ErrUnsupportedOperation
		}
	case machine.OpLocalAddress:
		if !validLiteralAddressDestination(a) {
			return machine.ErrUnsupportedOperation
		}
	}
	switch ins.Op {
	case machine.OpStackPointer:
		p.emit(Instruction{Op: Or, A: a, B: 1, C: 1})
	case machine.OpSetStackPointer:
		p.emit(Instruction{Op: Or, A: 1, B: a, C: a})
	case machine.OpLocalAddress:
		// LR receives the address of the MFLR after the BCL, 8 bytes in.
		delta := int64(ins.Imm) - 8
		if delta < -(1<<31) || delta > (1<<31)-32769 {
			return machine.ErrInvalidInstruction
		}
		hi := (delta + 32768) >> 16
		lo := delta - hi*65536
		p.emit(Instruction{Op: Mflr, A: 12})
		p.emit(Instruction{Op: Bc, BO: 20, BI: 31, Imm: 4, Link: true})
		p.emit(Instruction{Op: Mflr, A: a})
		p.emit(Instruction{Op: Mtlr, A: 12})
		if hi != 0 {
			p.emit(Instruction{Op: Addis, A: a, B: a, Imm: hi})
		}
		if lo != 0 {
			p.emit(Instruction{Op: Addi, A: a, B: a, Imm: lo})
		}
	case machine.OpJumpRegister:
		p.emit(Instruction{Op: Mtctr, A: a})
		p.emit(Instruction{Op: Bctr})
	case machine.OpTrap:
		if ins.Imm != 0 {
			return machine.ErrInvalidInstruction
		}
		p.emit(Instruction{Op: trap})
	default:
		return machine.ErrUnsupportedOperation
	}
	return nil
}

// controlSequence expands a control operation at PC pc, or reports why it
// has no encoding.
func controlSequence(ins machine.Instruction, pc int) ([]Instruction, error) {
	if !isControl(ins.Op) && !isSplit(ins.Op) || ins.ByteOrder != op.ByteOrderNative {
		return nil, machine.ErrUnsupportedOperation
	}
	clearUnused(&ins)
	var p expansion
	if err := p.control(ins, pc); err != nil {
		return nil, err
	}
	for i := range p.instructions {
		p.instructions[i].PC = pc + i*4
		if _, err := Encode(p.instructions[i]); err != nil {
			return nil, err
		}
	}
	return p.instructions, nil
}

// Control encodes OpStackPointer, OpSetStackPointer, OpLocalAddress,
// OpJumpRegister and OpTrap, and the split prologue's OpStackCheck and
// OpMoreStack (split.go), as Emitter expands them, and returns
// ErrUnsupportedOperation for any other operation.
func (e *ByteAssembler) Control(ins machine.Instruction) error {
	if e.err != nil {
		return e.err
	}
	sequence, err := controlSequence(ins, e.AssembledSize())
	if err != nil {
		return err
	}
	for _, native := range sequence {
		if err := e.Visit(native); err != nil {
			return err
		}
	}
	return nil
}

// Control renders OpStackPointer, OpSetStackPointer, OpLocalAddress,
// OpJumpRegister and OpTrap, and the split prologue's OpStackCheck and
// OpMoreStack (split.go), as Emitter expands them, and returns
// ErrUnsupportedOperation for any other operation.
func (e *TextAssembler) Control(ins machine.Instruction) error {
	if e.err != nil {
		return e.err
	}
	sequence, err := controlSequence(ins, e.size)
	if err != nil {
		return err
	}
	for _, native := range sequence {
		if err := e.Visit(native); err != nil {
			return err
		}
	}
	return nil
}
