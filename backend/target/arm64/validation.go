package arm64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// require records an encoding error; invalid assemblers expose no machine bytes.
func (e *ByteAssembler) require(ok bool) bool {
	if !ok && e.err == nil {
		e.err = machine.ErrInvalidInstruction
	}
	return ok && e.err == nil
}

func (e *ByteAssembler) displacement(from, to, bits, alignment int) bool {
	if from < 0 || to < 0 {
		return e.require(false)
	}
	delta := int64(to) - int64(from)
	return e.require(delta%int64(alignment) == 0 && delta >= -(int64(1)<<(bits-1)) && delta < int64(1)<<(bits-1))
}

// Complete GP views use the table extent as their domain. This folds to the
// ISA bound without loading spelling/storage records on byte and size paths.
func validGeneralRegisters(regs ...backend.Register) bool {
	for _, r := range regs {
		if r >= backend.Register(len(registerViews[xnOrZR][0])) {
			return false
		}
	}
	return true
}
func validVectorRegister(r backend.Register) bool {
	return backend.IsVectorRegister(r) && backend.VectorNumber(r) < uint8(len(registerViews[vq][0]))
}
func validFloatRegisters(regs ...backend.Register) bool {
	for _, r := range regs {
		if r&^64 >= backend.Register(len(registerViews[xnOrZR][0])) {
			return false
		}
	}
	return true
}
func validWidth(w uint8) bool { return w == 8 || w == 16 || w == 32 || w == 64 }
func validBinary(operation op.Opcode) bool {
	return operation == op.OpAdd || operation == op.OpSub || operation == op.OpMul || operation == op.OpAnd || operation == op.OpOr || operation == op.OpXor
}
func validShift(operation op.Opcode) bool {
	return operation == op.OpShiftLeft || operation == op.OpShiftRight || operation == op.OpShiftRightArithmetic || operation == op.OpRotateLeft || operation == op.OpRotateRight
}

// Bound slot arithmetic before any addition/multiplication or narrowing to an
// ISA displacement. Expanded address materialization still accepts large slots.
func validSlot(slot, homes int) bool {
	limit := uint64(^uint(0)>>1) / 16
	return slot >= 0 && homes >= 0 && uint64(homes)+2 <= limit && uint64(slot) <= limit-uint64(homes)-2
}

// validInstructionRegisters clears the fields i's opcode does not read (see
// operandFields), then checks the register banks of the others.
func validInstructionRegisters(i *machine.Instruction) bool {
	clearUnused(i)
	if !i.ByteOrder.Valid() {
		return false
	}
	switch i.Op {
	case machine.OpLiteralData:
		return true
	case machine.OpLoad32, machine.OpLoad64:
		return validFloatRegisters(i.A) && validGeneralRegisters(i.B)
	case machine.OpStore32, machine.OpStore64:
		return validGeneralRegisters(i.A) && validFloatRegisters(i.B)
	case machine.OpLoadOffset, machine.OpLoadAddress:
		return (validGeneralRegisters(i.A) || (i.Bits == 32 || i.Bits == 64 || i.Bits == 0) && validVectorRegister(i.A)) && validGeneralRegisters(i.B, i.C)
	case machine.OpStoreOffset:
		return validGeneralRegisters(i.A) && (validGeneralRegisters(i.B) || (i.Bits == 32 || i.Bits == 64 || i.Bits == 0) && validVectorRegister(i.B))
	case machine.OpStoreAddress:
		return validGeneralRegisters(i.A, i.B) && (validGeneralRegisters(i.C) || (i.Bits == 32 || i.Bits == 64 || i.Bits == 0) && validVectorRegister(i.C))
	case machine.OpVector, machine.OpVectorMove, machine.OpVectorSpill, machine.OpVectorReload:
		return validVectorOperands(i)
	case machine.OpFloatSpill, machine.OpFloatReload:
		return validVectorRegister(i.A) && (i.Bits == 0 || i.Bits == 32 || i.Bits == 64) && validSlot(i.Slot, 0)
	case machine.OpLiteralLoad:
		return validVectorRegister(i.A) && (i.Bits == 32 || i.Bits == 64 || i.Bits == 128)
	case machine.OpLiteralAddress:
		// Register 31 would be XZR.
		return validGeneralRegisters(i.A) && i.A != 31
	case machine.OpFloatMove:
		return validFloatRegisters(i.A, i.B) && (validVectorRegister(i.A) || validVectorRegister(i.B))
	case machine.OpFloatBits, machine.OpFloatUnary:
		return validFloatRegisters(i.A, i.B)
	case machine.OpFloatBinary:
		return validFloatRegisters(i.A, i.B, i.C)
	case machine.OpFloatFMA:
		return validFloatRegisters(i.A, i.B, i.C, i.D)
	case machine.OpIntToFloat, machine.OpFloatToInt:
		return validFloatConvert(i)
	case machine.OpFloatCompare:
		return validFloatCompare(i)
	case machine.OpJumpTable:
		return validJumpTableOperands(i)
	case machine.OpCompareSet:
		return validCompareSet(i.Condition, i.Bits, i.A, i.B, i.C)
	case machine.OpReverseBytes:
		return validReverseBytes(i.Bits, i.A, i.B)
	case machine.OpOnesCount:
		return validOnesCount(i.Bits, i.A, i.B)
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		_, ok := controlWord(i)
		return ok
	case machine.OpStackCheck, machine.OpMoreStack:
		return splitSize(i) != 0
	case machine.OpAtomic:
		return validAtomic(i)
	case machine.OpCarryBit, machine.OpWordCarry:
		return validGeneralRegisters(i.A, i.B, i.C, i.D, i.E) && i.CarryMode <= machine.CarryFlags && (i.Arithmetic == op.OpAdd || i.Arithmetic == op.OpSub) && (i.Bits == 32 || i.Bits == 64)
	}
	return validGeneralRegisters(i.A, i.B, i.C, i.D, i.E)
}

// validVectorDisp reports whether a vector load or store's Disp has a form:
// zero, or without an index a multiple of 16 up to 65520 (the scaled
// unsigned offset of LDR and STR Q).
func validVectorDisp(i *machine.Instruction) bool {
	return i.Disp == 0 || !i.Indexed && i.Disp%16 == 0 && i.Disp <= 4095*16
}

func validVectorOperands(i *machine.Instruction) bool {
	gp, vec := validGeneralRegisters, validVectorRegister
	switch i.Op {
	case machine.OpVectorMove:
		return vec(i.A) && vec(i.B)
	case machine.OpVectorSpill, machine.OpVectorReload:
		return vec(i.A) && validSlot(i.Slot, 0)
	case machine.OpVector:
	default:
		return false
	}
	switch i.Arithmetic {
	case op.OpVLoad:
		if !validVectorDisp(i) {
			return false
		}
		return vec(i.A) && gp(i.B) && (!i.Indexed || gp(i.C))
	case op.OpVStore:
		if !validVectorDisp(i) {
			return false
		}
		return gp(i.A) && vec(i.B) && (!i.Indexed || gp(i.C))
	case op.OpVZero:
		return vec(i.A)
	case op.OpVMaskBits:
		// Imm is the mask's lane width; 0 is bytes.
		return gp(i.A) && vec(i.B) && (i.Imm == 0 || i.Imm <= 64 && validWidth(uint8(i.Imm)))
	case op.OpVShuffle, op.OpVExtendUnsigned, op.OpVExtendSigned:
		return validLaneMove(i, vec)
	}
	if !validWidth(i.Bits) {
		return false
	}
	switch i.Arithmetic {
	case op.OpVSplat:
		return vec(i.A) && gp(i.B)
	case op.OpVExtract:
		return gp(i.A) && vec(i.B) && i.Imm < uint64(128/i.Bits)
	case op.OpVInsert, op.OpVInsertZero:
		return vec(i.A) && vec(i.B) && gp(i.C) && i.Imm < uint64(128/i.Bits)
	case op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight:
		return vec(i.A) && vec(i.B)
	case op.OpShiftLeftBy, op.OpShiftRightBy, op.OpShiftRightArithmeticBy, op.OpRotateLeftBy, op.OpRotateRightBy:
		return vec(i.A) && vec(i.B) && (vec(i.C) || gp(i.C))
	case op.OpVCarrylessMul:
		return i.Bits == 64 && i.Imm < 4 && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVCompare:
		if i.Disp == 1 {
			// Against zero: signed conditions, no C.
			return vec(i.A) && vec(i.B) && i.Imm <= uint64(op.BranchGreater)
		}
		return i.Disp == 0 && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpOr, op.OpXor:
		return vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVFCompare:
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax:
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned:
		return vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVNarrowSigned, op.OpVNarrowUnsigned:
		// Bits is the narrow lane width.
		return i.Bits <= 32 && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpFSqrt, op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned:
		// Imm of a conversion to integers is its ConversionSemantics.
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B) && (i.Imm <= 1 || i.Arithmetic != op.OpFToSigned && i.Arithmetic != op.OpFToUnsigned)
	case op.OpSelect:
		return vec(i.A) && vec(i.B) && vec(i.C) && vec(i.D)
	}
	return false
}
