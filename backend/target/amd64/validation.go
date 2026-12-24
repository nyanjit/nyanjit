package amd64

import (
	"math"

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

// literalDisplacement checks the rel32 from the end of a size-byte
// instruction at pc to the literal at disp. It works in int64, so a 32-bit
// host truncates neither disp nor pc+size.
func (e *ByteAssembler) literalDisplacement(pc, size int, disp uint64) bool {
	if pc < 0 || disp > math.MaxInt64 {
		return e.require(false)
	}
	delta := int64(disp) - (int64(pc) + int64(size))
	return e.require(delta >= math.MinInt32 && delta <= math.MaxInt32)
}

// Complete GP views use the table extent as their domain. This folds to the
// ISA bound without loading spelling/storage records on byte and size paths.
func validGeneralRegisters(regs ...backend.Register) bool {
	for _, r := range regs {
		if r >= backend.Register(len(registerViews[gp32])) {
			return false
		}
	}
	return true
}
func validVectorRegister(r backend.Register) bool {
	return backend.IsVectorRegister(r) && backend.VectorNumber(r) < uint8(len(registerViews[xmm]))
}
func validFloatRegisters(regs ...backend.Register) bool {
	for _, r := range regs {
		if !validGeneralRegisters(r) && !validVectorRegister(r) {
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
	limit := uint64(1<<31-1) / 8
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
		return validGeneralRegisters(i.A) && i.A != 4
	case machine.OpFloatMove:
		return validFloatRegisters(i.A, i.B) && (validVectorRegister(i.A) || validVectorRegister(i.B))
	case machine.OpFloatBits, machine.OpFloatUnary:
		return validFloatRegisters(i.A, i.B)
	case machine.OpFloatBinary:
		return validFloatRegisters(i.A, i.B, i.C)
	case machine.OpFloatFMA:
		return validFloatRegisters(i.A, i.B, i.C, i.D)
	case machine.OpIntToFloat:
		return validVectorRegister(i.A) && validGeneralRegisters(i.B, i.C, i.D, i.E)
	case machine.OpFloatToInt:
		return validGeneralRegisters(i.A, i.C, i.D, i.E) && validVectorRegister(i.B)
	case machine.OpFloatCompare:
		return validGeneralRegisters(i.A, i.D, i.E) && validVectorRegister(i.B) && validVectorRegister(i.C)
	case machine.OpAtomic:
		return true // validAtomic checks the registers each form reads
	case machine.OpCarryBit, machine.OpWordCarry:
		return validGeneralRegisters(i.A, i.B, i.C, i.D, i.E) && i.CarryMode <= machine.CarryFlags && (i.Arithmetic == op.OpAdd || i.Arithmetic == op.OpSub) && (i.Bits == 64)
	}
	return validGeneralRegisters(i.A, i.B, i.C, i.D, i.E)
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
		if i.Indexed || i.Disp != 0 {
			return false
		}
		return vec(i.A) && gp(i.B) && (!i.Indexed || gp(i.C))
	case op.OpVStore:
		if i.Indexed || i.Disp != 0 {
			return false
		}
		return gp(i.A) && vec(i.B) && (!i.Indexed || gp(i.C))
	case op.OpVZero:
		return vec(i.A)
	case op.OpVMaskBits:
		// Imm is the mask's lane width; 0 is bytes.
		return gp(i.A) && vec(i.B) && (i.Imm == 0 || i.Imm <= 64 && validWidth(uint8(i.Imm)))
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
	case op.OpVShuffle:
		return vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVExtendUnsigned, op.OpVExtendSigned:
		return vec(i.A) && vec(i.B)
	case op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpOr, op.OpXor, op.OpVCompare:
		return vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVFCompare:
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpSelect:
		return vec(i.A) && vec(i.B) && vec(i.C) && vec(i.D)
	case op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax:
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned:
		return vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpVNarrowSigned, op.OpVNarrowUnsigned:
		// Bits is the narrow lane width.
		return i.Bits <= 32 && vec(i.A) && vec(i.B) && vec(i.C)
	case op.OpFSqrt, op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned:
		return (i.Bits == 32 || i.Bits == 64) && vec(i.A) && vec(i.B)
	}
	return false
}

// validSizeFields protects the public size/plan entry points before they enter
// expansions or narrow an immediate. Zero width is the legacy native default.
func validSizeFields(i *machine.Instruction) bool {
	if !i.Op.Valid() || !validVisitFields(i) || !validInstructionRegisters(i) {
		return false
	}
	switch i.Op {
	case machine.OpBinary, machine.OpBinaryImmediate, machine.OpInc, machine.OpDec:
		if i.PreserveFlags {
			if _, ok := noFlagsForm(*i); !ok {
				return false
			}
		}
	}
	switch i.Op {
	case machine.OpBarrier:
		return (Policy{}).Barrier(i.Barrier) != machine.BarrierUnavailable
	case machine.OpPrefetch:
		return validPrefetch(*i)
	case machine.OpHint:
		return validHint(*i)
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return controlSize(i) != 0
	case machine.OpStackCheck, machine.OpMoreStack:
		return splitSize(i) != 0
	case machine.OpBinaryImmediate:
		return (Policy{}).CanBinaryImmediate(i.Arithmetic, i.Bits, i.Imm)
	case machine.OpBinary:
		return (i.Bits == 0 || validWidth(i.Bits)) && validBinary(i.Arithmetic)
	case machine.OpShift:
		return validWidth(i.Bits) && validShift(i.Arithmetic) && i.Imm < uint64(i.Bits)
	case machine.OpShiftBy:
		return validWidth(i.Bits) && validShift(i.Arithmetic)
	case machine.OpShiftByModulo:
		return validWidth(i.Bits) && validModuloShift(i.Arithmetic)
	case machine.OpNarrow, machine.OpSignExtend:
		if i.Op == machine.OpSignExtend && i.Bits != 0 && i.Bits != 64 && (i.Bits != 32 || i.Imm != 8 && i.Imm != 16) {
			return false
		}
		return i.Imm <= 64 && validWidth(uint8(i.Imm))
	case machine.OpCountZeros:
		return validWidth(i.Bits) && (i.Arithmetic == op.OpLeadingZeros || i.Arithmetic == op.OpTrailingZeros)
	case machine.OpMulHigh, machine.OpAndNot, machine.OpOnesCount:
		return validWidth(i.Bits)
	case machine.OpMulHighSigned:
		return validMulHighSigned(i.Bits, i.A, i.B, i.C)
	case machine.OpDivide:
		return validDivide(*i)
	case machine.OpAtomic:
		return validAtomic(*i)
	case machine.OpIntToFloat, machine.OpFloatToInt:
		return validFloatConvert(*i)
	case machine.OpFloatCompare:
		return i.Imm <= 0xff && validFloatCompare(op.FloatCondition(i.Imm), i.Bits, i.A, i.B, i.C)
	case machine.OpJumpTable:
		return validJumpTableOperands(i)
	case machine.OpJumpIf:
		_, ok := conditionCode(i.Condition)
		return ok
	case machine.OpSelectFlags:
		return validSelectFlags(i.A, i.C, i.D, i.Condition)
	case machine.OpCompareSet:
		return validCompareSet(i.Condition, i.Bits, i.A, i.B, i.C)
	case machine.OpReverseBytes:
		return validReverseBytes(i.Bits, i.A, i.B)
	case machine.OpFrameEnter:
		return i.Imm <= 1<<20 && i.CallAreaBytes == 0 // no outgoing area form
	case machine.OpFrameLeave:
		return i.Imm <= 1<<20
	case machine.OpCompareImmediate:
		return i.Comparison <= machine.CompareUnsigned && (i.Bits == 0 || i.Bits == 32 || i.Bits == 64) && int64(i.Imm) >= -1<<31 && int64(i.Imm) <= 1<<31-1
	case machine.OpCompareRegister:
		return i.Comparison <= machine.CompareUnsigned && (i.Bits == 0 || i.Bits == 32 || i.Bits == 64)
	case machine.OpBranchZero:
		return i.A == 1 && i.Bits == 64 && i.Condition == op.BranchEqual // JRCXZ
	case machine.OpScaled, machine.OpLoadAddress:
		return validIndexed(i.C, i.Imm, i.Disp)
	case machine.OpStoreAddress:
		return validIndexed(i.B, i.Imm, i.Disp)
	case machine.OpLoadOffset, machine.OpStoreOffset:
		return int64(i.Disp) >= -1<<31 && int64(i.Disp) <= 1<<31-1
	case machine.OpSaveLink, machine.OpRestoreLink, machine.OpSpill, machine.OpReload, machine.OpSaveCFloat, machine.OpRestoreCFloat:
		return validSlot(i.Slot, 0)
	}
	return true
}
