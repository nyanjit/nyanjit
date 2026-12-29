package ebpf

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// widthMask is the mask of a narrow width's bits.
func widthMask(bits uint8) int32 { return int32(1)<<bits - 1 }

// BinaryImmediate emits dst = src operation imm for an imm that fits 32
// bits, sign-extended. eBPF has no flags, so BinaryImmediateNoFlags is the
// same.
func (e *ByteAssembler) BinaryImmediate(operation op.Opcode, bits uint8, dst, src backend.Register, imm uint64) {
	code, ok := binaryOps[operation]
	if !e.require(ok && validWidth(bits) && general(dst, src) && fitsInt32(imm)) {
		return
	}
	e.move(dst, src)
	e.emit(insn{op: aluClass(bits) | code | sourceK, dst: uint8(dst), imm: int32(imm)})
}

func (e *ByteAssembler) BinaryImmediateNoFlags(operation op.Opcode, bits uint8, dst, src backend.Register, imm uint64) {
	e.BinaryImmediate(operation, bits, dst, src, imm)
}

// MulAdd emits dst = addend + a*b, the product in the scratch register.
func (e *ByteAssembler) MulAdd(dst, addend, a, b backend.Register) {
	if !e.require(general(dst, addend, a, b) && unscratched(addend, b)) {
		return
	}
	e.move(scratch, a)
	e.emit(alu64(aluMul, scratch, b))
	e.Binary(op.OpAdd, 64, dst, addend, scratch)
}

// ShiftByInstruction emits OpShiftBy (counts of Bits or more give 0, or the
// sign for an arithmetic shift) and OpShiftByModulo (the count modulo Bits),
// with the count in C. Narrow sources are zero-extended and narrow results
// zero-extended. Rotations by a register are not taken.
func (e *ByteAssembler) ShiftByInstruction(i machine.Instruction) {
	bits := i.Bits
	if bits == 0 {
		bits = 64
	}
	dst, src, count := i.A, i.B, i.C
	if !e.require(validWidth(bits) && general(dst, src, count) && unscratched(src)) {
		return
	}
	var code uint8
	switch i.Arithmetic {
	case op.OpShiftLeft:
		code = aluLsh
	case op.OpShiftRight:
		code = aluRsh
	case op.OpShiftRightArithmetic:
		code = aluArsh
	default:
		e.unsupported()
		return
	}
	modulo := i.Op == machine.OpShiftByModulo
	// The count in the scratch register, clamped (an arithmetic OpShiftBy)
	// or masked (a narrow modulo); 64- and 32-bit shifts mask it themselves.
	e.move(scratch, count)
	switch {
	case modulo && bits < 32:
		e.emit(alu64K(aluAnd, scratch, int32(bits-1)))
	case !modulo && code == aluArsh:
		e.emit(insn{op: classJMP | jmpJLT | sourceK, dst: uint8(scratch), imm: int32(bits), off: 1})
		e.emit(alu64K(aluMov, scratch, int32(bits-1)))
	}
	e.move(dst, src)
	narrowArsh := code == aluArsh && bits < 32
	if narrowArsh {
		e.emit(alu64K(aluLsh, dst, int32(64-bits)))
		e.emit(alu64K(aluArsh, dst, int32(64-bits)))
	}
	if bits == 32 {
		e.emit(alu32(code, dst, scratch))
	} else {
		e.emit(alu64(code, dst, scratch))
	}
	if !modulo && code != aluArsh {
		// A count of Bits or more gives 0.
		e.emit(insn{op: classJMP | jmpJLT | sourceK, dst: uint8(scratch), imm: int32(bits), off: 1})
		e.emit(alu64K(aluMov, dst, 0))
	}
	if bits < 32 && (code != aluRsh || narrowArsh) {
		e.emit(alu64K(aluAnd, dst, widthMask(bits)))
	}
}

// Divide emits A = B op C for OpDiv, OpRem and Imm a DivisionSemantics.
// eBPF's division gives 0 for x/0 and x for x%0, DivisionZero's results, so
// only DivisionAllOnes guards. OpDivSigned and OpRemSigned at 32 and 64
// bits are the cpu v4 sdiv and smod, which divide MIN by -1 to MIN and
// remainder 0; compile asks for them only with the "v4" extension. Narrower
// signed division reads zero-extended operands, so it is not taken.
func (e *ByteAssembler) Divide(i machine.Instruction) {
	bits := i.Bits
	if bits == 0 {
		bits = 64
	}
	dst, a, b := i.A, i.B, i.C
	var code uint8
	var off int16
	switch i.Arithmetic {
	case op.OpDiv:
		code = aluDiv
	case op.OpRem:
		code = aluMod
	case op.OpDivSigned, op.OpRemSigned:
		if bits != 32 && bits != 64 {
			e.unsupported()
			return
		}
		code, off = aluDiv, offSigned
		if i.Arithmetic == op.OpRemSigned {
			code = aluMod
		}
	}
	if !e.require(code != 0 && validWidth(bits) && general(dst, a, b) && unscratched(a) && i.Imm <= uint64(op.DivisionUnchecked)) {
		return
	}
	class := aluClass(bits)
	guard := code == aluDiv && op.DivisionSemantics(i.Imm) == op.DivisionAllOnes
	divisor := b
	if guard || dst == b && dst != a {
		e.move(scratch, b)
		divisor = scratch
	}
	e.move(dst, a)
	e.emit(insn{op: class | code | sourceX, dst: uint8(dst), src: uint8(divisor), off: off})
	if guard {
		// x/0 gives all ones at the width.
		e.emit(insn{op: classJMP | jmpJNE | sourceK, dst: uint8(scratch), off: 1})
		if bits == 64 {
			e.emit(alu64K(aluMov, dst, -1))
		} else if bits == 32 {
			e.emit(alu32K(aluMov, dst, -1))
		} else {
			e.emit(alu64K(aluMov, dst, widthMask(bits)))
		}
	}
}

// BranchZero branches when reg is zero, or nonzero with nz; it tests the
// whole register. The long form is the inverted test over a gotol (cpu v4).
func (e *ByteAssembler) BranchZero(reg backend.Register, bits uint8, nz bool, target int, long bool) {
	if !e.require(general(reg) && bits != 0 && validWidth(bits)) {
		return
	}
	code := uint8(jmpJEQ)
	if nz {
		code = jmpJNE
	}
	if long {
		off, ok := e.longOffset(target, 1)
		if !e.require(ok) {
			return
		}
		e.emit(insn{op: classJMP | (code ^ jmpJEQ ^ jmpJNE) | sourceK, dst: uint8(reg), off: 1})
		e.emit(insn{op: classJMP32 | jmpJA, imm: off})
		return
	}
	off, ok := e.branchOffset(target)
	if !e.require(ok) {
		return
	}
	e.emit(insn{op: classJMP | code | sourceK, dst: uint8(reg), off: off})
}

// CompareSet emits dst = 1 when a and b satisfy condition at bits, else 0.
// 32-bit compares use JMP32. Narrower ones compare the zero-extended
// operands; a signed 8- or 16-bit condition is the unsigned one on the
// operands with their sign bit flipped, a copy of a in the scratch register
// and b flipped in place and back on both paths.
func (e *ByteAssembler) CompareSet(condition op.BranchCondition, bits uint8, dst, a, b backend.Register) {
	if !e.require(int(condition) < len(jumpOps) && jumpOps[condition] != 0 && bits != 0 && validWidth(bits) && general(dst, a, b)) {
		return
	}
	signed := condition >= op.BranchLess && condition <= op.BranchGreater
	if signed && bits < 32 {
		if !e.require(unscratched(a, b)) {
			return
		}
		flip := alu64K(aluXor, b, int32(1)<<(bits-1))
		e.move(scratch, a)
		e.emit(alu64K(aluXor, scratch, int32(1)<<(bits-1)))
		e.emit(flip)
		e.emit(insn{op: classJMP | jumpOps[unsignedCondition(condition)] | sourceX, dst: uint8(scratch), src: uint8(b), off: 3})
		e.emit(flip)
		e.emit(alu64K(aluMov, dst, 0))
		e.emit(insn{op: classJMP | jmpJA, off: 2})
		e.emit(flip)
		e.emit(alu64K(aluMov, dst, 1))
		return
	}
	class := uint8(classJMP)
	if bits == 32 {
		class = classJMP32
	}
	e.emit(insn{op: class | jumpOps[condition] | sourceX, dst: uint8(a), src: uint8(b), off: 2})
	e.emit(alu64K(aluMov, dst, 0))
	e.emit(insn{op: classJMP | jmpJA, off: 1})
	e.emit(alu64K(aluMov, dst, 1))
}

// unsignedCondition is the unsigned condition that orders as signed
// condition does once both operands have their sign bit flipped.
func unsignedCondition(condition op.BranchCondition) op.BranchCondition {
	switch condition {
	case op.BranchLess:
		return op.BranchBelow
	case op.BranchGreaterEqual:
		return op.BranchAboveEqual
	case op.BranchLessEqual:
		return op.BranchBelowEqual
	case op.BranchGreater:
		return op.BranchAbove
	}
	return condition
}

// WordCarry emits OpCarryBit at 64 bits: A = 1 when B+C carries, or B-C
// borrows, else 0. OpWordCarry is not taken.
func (e *ByteAssembler) WordCarry(i machine.Instruction) {
	if i.Op != machine.OpCarryBit {
		e.unsupported()
		return
	}
	dst, a, b := i.A, i.B, i.C
	if !e.require((i.Bits == 64 || i.Bits == 0) && i.CarryMode == 0 && general(dst, a, b) && unscratched(a, b)) {
		return
	}
	switch i.Arithmetic {
	case op.OpAdd:
		// The sum is below a exactly when it carried.
		e.move(scratch, a)
		e.emit(alu64(aluAdd, scratch, b))
		e.emit(insn{op: classJMP | jmpJLT | sourceX, dst: uint8(scratch), src: uint8(a), off: 2})
	case op.OpSub:
		e.emit(insn{op: classJMP | jmpJLT | sourceX, dst: uint8(a), src: uint8(b), off: 2})
	default:
		e.require(false)
		return
	}
	e.emit(alu64K(aluMov, dst, 0))
	e.emit(insn{op: classJMP | jmpJA, off: 1})
	e.emit(alu64K(aluMov, dst, 1))
}

// ReverseBytes emits dst = src with its low bits bytes reversed, zero-extended:
// END to big-endian on this little-endian target.
func (e *ByteAssembler) ReverseBytes(bits uint8, dst, src backend.Register) {
	if !e.require((bits == 16 || bits == 32 || bits == 64) && general(dst, src)) {
		return
	}
	e.move(dst, src)
	e.emit(insn{op: classALU | aluEnd | endBE, dst: uint8(dst), imm: int32(bits)})
}

// SlotAddress loads the address of a frame slot.
func (e *ByteAssembler) SlotAddress(dst backend.Register, slot int) {
	off, ok := e.slotOffset(slot)
	if !e.require(general(dst) && ok) {
		return
	}
	e.emit(alu64(aluMov, dst, framePointer))
	e.emit(alu64K(aluAdd, dst, int32(off)))
}

// Barrier emits nothing for ordering barriers: without the atomics
// extension the target runs one thread (Policy.Barrier). Instruction and
// speculation barriers have no form.
func (e *ByteAssembler) Barrier(kind machine.Barrier) error {
	if !e.require(kind.Valid()) {
		return e.err
	}
	switch kind {
	case machine.BarrierMemory, machine.BarrierLoad, machine.BarrierStore:
		return nil
	}
	e.unsupported()
	return e.err
}

// Hint and Prefetch emit nothing: eBPF has no hints.
func (e *ByteAssembler) Hint(machine.Instruction) error     { return e.err }
func (e *ByteAssembler) Prefetch(machine.Instruction) error { return e.err }
