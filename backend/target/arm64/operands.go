package arm64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// operandField names a machine.Instruction field that an opcode reads.
type operandField uint32

const (
	fieldA operandField = 1 << iota
	fieldB
	fieldC
	fieldD
	fieldE
	fieldHighA
	fieldHighB
	fieldHighC
	fieldImm
	fieldDisp
	fieldBits
	fieldArithmetic
	fieldCondition
	fieldComparison
	fieldBarrier
	fieldCarryMode
	fieldFlagRequest
	fieldSlot
	fieldCallArea
	fieldLong
	fieldFar
	fieldIndexed
	fieldPreserveFlags
	fieldSymbol
	fieldData
	fieldTable
)

const (
	fieldsAB   = fieldA | fieldB
	fieldsABC  = fieldA | fieldB | fieldC
	fieldsABCD = fieldA | fieldB | fieldC | fieldD
)

// operandFields lists the fields each opcode reads; FORMS.md documents them.
// Size functions and encoders ignore every other field, so a stray value
// there changes neither the size nor the bytes, while an invalid value in a
// listed field makes both reject the instruction. Byte order is checked for
// every opcode, as machine.Visit does.
var operandFields = [...]operandField{
	machine.OpConst:            fieldA | fieldImm | fieldBits,
	machine.OpCallSymbol:       fieldSymbol,
	machine.OpSymbol:           fieldA | fieldSymbol,
	machine.OpMove:             fieldsAB,
	machine.OpBinary:           fieldsABC | fieldBits | fieldArithmetic | fieldPreserveFlags,
	machine.OpBinaryImmediate:  fieldsAB | fieldBits | fieldImm | fieldArithmetic | fieldPreserveFlags,
	machine.OpBinaryCarry:      fieldsABC | fieldArithmetic,
	machine.OpInc:              fieldsAB | fieldPreserveFlags,
	machine.OpDec:              fieldsAB | fieldPreserveFlags,
	machine.OpNarrow:           fieldsAB | fieldImm | fieldDisp,
	machine.OpSignExtend:       fieldsAB | fieldImm | fieldBits,
	machine.OpShift:            fieldsAB | fieldBits | fieldImm | fieldArithmetic,
	machine.OpScaled:           fieldsABC | fieldBits | fieldImm | fieldDisp | fieldArithmetic,
	machine.OpMulAdd:           fieldsABCD,
	machine.OpSelect:           fieldsABCD,
	machine.OpSelectFlags:      fieldA | fieldC | fieldD | fieldCondition,
	machine.OpLoad64:           fieldsAB,
	machine.OpStore64:          fieldsAB,
	machine.OpLoad8:            fieldsAB,
	machine.OpStore8:           fieldsAB,
	machine.OpLoadAddress:      fieldsABC | fieldImm | fieldDisp | fieldBits | fieldArithmetic,
	machine.OpStoreAddress:     fieldsABC | fieldImm | fieldDisp | fieldBits | fieldArithmetic,
	machine.OpLoadOffset:       fieldsAB | fieldDisp | fieldBits | fieldArithmetic,
	machine.OpStoreOffset:      fieldsAB | fieldDisp | fieldBits | fieldArithmetic,
	machine.OpSaveLink:         fieldSlot,
	machine.OpRestoreLink:      fieldSlot,
	machine.OpSpill:            fieldA | fieldSlot,
	machine.OpReload:           fieldA | fieldSlot,
	machine.OpLoadIncoming:     fieldA | fieldImm,
	machine.OpFrameEnter:       fieldImm | fieldCallArea,
	machine.OpFrameLeave:       fieldImm,
	machine.OpCompareImmediate: fieldA | fieldImm | fieldBits | fieldComparison,
	machine.OpCompareRegister:  fieldsAB | fieldBits | fieldComparison | fieldArithmetic | fieldImm,
	machine.OpJump:             fieldImm,
	machine.OpJumpIf:           fieldImm | fieldCondition | fieldLong,
	machine.OpBranchZero:       fieldA | fieldImm | fieldBits | fieldCondition | fieldLong,
	machine.OpBranchBit:        fieldA | fieldImm | fieldDisp | fieldBits | fieldCondition | fieldLong,
	machine.OpLoop:             fieldImm,
	machine.OpMulWide:          fieldA,
	machine.OpSaveCFloat:       fieldA | fieldSlot,
	machine.OpRestoreCFloat:    fieldA | fieldSlot,
	machine.OpSaveCVector:      fieldA | fieldSlot,
	machine.OpRestoreCVector:   fieldA | fieldSlot,
	machine.OpSaveCondition:    fieldA | fieldSlot,
	machine.OpRestoreCondition: fieldA | fieldSlot,
	machine.OpFloatBinary:      fieldsABC | fieldBits | fieldArithmetic,
	machine.OpFloatFMA:         fieldsABCD | fieldBits,
	machine.OpFloatUnary:       fieldsAB | fieldBits | fieldArithmetic,
	machine.OpSetCount:         fieldA,
	machine.OpShiftBy:          fieldsABC | fieldBits | fieldArithmetic,
	machine.OpShiftByModulo:    fieldsABC | fieldBits | fieldArithmetic,
	machine.OpMulHigh:          fieldsABC | fieldBits,
	machine.OpCarryBit:         fieldsABC | fieldBits | fieldArithmetic | fieldCarryMode,
	machine.OpWordCarry:        fieldsABC | fieldD | fieldE | fieldBits | fieldArithmetic | fieldCarryMode,
	machine.OpVector:           fieldsABCD | fieldBits | fieldImm | fieldDisp | fieldArithmetic | fieldIndexed,
	machine.OpVectorMove:       fieldsAB,
	machine.OpVectorSpill:      fieldA | fieldSlot,
	machine.OpVectorReload:     fieldA | fieldSlot,
	machine.OpCountZeros:       fieldsAB | fieldBits | fieldArithmetic,
	machine.OpOnesCount:        fieldsAB | fieldBits,
	machine.OpAndNot:           fieldsABC | fieldBits,
	machine.OpFloatMove:        fieldsAB | fieldBits,
	machine.OpLiteralLoad:      fieldA | fieldBits | fieldDisp | fieldLong,
	machine.OpLiteralData:      fieldData,
	machine.OpFloatSpill:       fieldA | fieldBits | fieldSlot,
	machine.OpFloatReload:      fieldA | fieldBits | fieldSlot,
	machine.OpFloatBits:        fieldsAB | fieldBits | fieldArithmetic,
	machine.OpLoad16:           fieldsAB,
	machine.OpStore16:          fieldsAB,
	machine.OpLoad32:           fieldsAB,
	machine.OpStore32:          fieldsAB,
	machine.OpBarrier:          fieldBarrier,
	machine.OpDivide:           fieldsABC | fieldBits | fieldImm | fieldArithmetic,
	machine.OpIntToFloat:       fieldsAB | fieldBits | fieldImm | fieldArithmetic,
	machine.OpFloatToInt:       fieldsAB | fieldBits | fieldImm | fieldDisp | fieldArithmetic,
	machine.OpMulHighSigned:    fieldsABC | fieldBits,
	machine.OpFloatCompare:     fieldsABC | fieldBits | fieldImm,
	machine.OpSlotAddress:      fieldA | fieldSlot,
	// Float passing: 386 only; the entry keeps the table total.
	machine.OpX87Result: 0,
	// Prefetch (§10).
	machine.OpPrefetch: fieldA | fieldImm,
	// Tail calls (§9).
	machine.OpTailCall:  fieldImm | fieldSymbol,
	machine.OpJumpTable: fieldsAB | fieldTable,
	// w7 cmp
	machine.OpCompareSet:   fieldsABC | fieldBits | fieldCondition,
	machine.OpReverseBytes: fieldsAB | fieldBits,
	machine.OpAtomic:       fieldsABCD | fieldBits | fieldImm | fieldArithmetic,
	// Data and Imm place the bytes in the pool; the encoders read Disp.
	machine.OpLiteralAddress: fieldA | fieldDisp | fieldLong,
	// Control operations.
	machine.OpStackPointer:    fieldA,
	machine.OpSetStackPointer: fieldA,
	machine.OpLocalAddress:    fieldA | fieldImm,
	machine.OpJumpRegister:    fieldA,
	machine.OpTrap:            fieldImm,
	// Split prologue operations: Disp is OpStackCheck's branch target.
	machine.OpStackCheck: fieldImm | fieldDisp,
	machine.OpMoreStack:  fieldA,
	// Hints: Imm is the op.HintKind.
	machine.OpHint: fieldImm,
	// Bit-field insert: Imm bits at bit Disp.
	machine.OpBitFieldInsert: fieldsABC | fieldImm | fieldDisp | fieldBits,
}

// clearUnused zeroes the fields i's opcode does not read.
func clearUnused(i *machine.Instruction) {
	if int(i.Op) >= len(operandFields) {
		return
	}
	used := operandFields[i.Op]
	if used&fieldA == 0 {
		i.A = 0
	}
	if used&fieldB == 0 {
		i.B = 0
	}
	if used&fieldC == 0 {
		i.C = 0
	}
	if used&fieldD == 0 {
		i.D = 0
	}
	if used&fieldE == 0 {
		i.E = 0
	}
	if used&fieldHighA == 0 {
		i.HighA = 0
	}
	if used&fieldHighB == 0 {
		i.HighB = 0
	}
	if used&fieldHighC == 0 {
		i.HighC = 0
	}
	if used&fieldImm == 0 {
		i.Imm = 0
	}
	if used&fieldDisp == 0 {
		i.Disp = 0
	}
	if used&fieldBits == 0 {
		i.Bits = 0
	}
	if used&fieldArithmetic == 0 {
		i.Arithmetic = 0
	}
	if used&fieldCondition == 0 {
		i.Condition = 0
	}
	if used&fieldComparison == 0 {
		i.Comparison = 0
	}
	if used&fieldBarrier == 0 {
		i.Barrier = 0
	}
	if used&fieldCarryMode == 0 {
		i.CarryMode = 0
	}
	if used&fieldFlagRequest == 0 {
		i.FlagRequest = 0
	}
	if used&fieldSlot == 0 {
		i.Slot = 0
	}
	if used&fieldCallArea == 0 {
		i.CallAreaBytes = 0
	}
	if used&fieldLong == 0 {
		i.Long = false
	}
	if used&fieldFar == 0 {
		i.Far = false
	}
	if used&fieldIndexed == 0 {
		i.Indexed = false
	}
	if used&fieldPreserveFlags == 0 {
		i.PreserveFlags = false
	}
	if used&fieldSymbol == 0 {
		i.Symbol = ""
	}
	if used&fieldData == 0 {
		i.Data = nil
	}
	if used&fieldTable == 0 {
		i.Table = nil
	}
	i.VectorType = abi.ValueType{} // no encoder reads it
}

// validVisitFields repeats the target-independent checks of machine.Visit,
// which rejects these instructions before an assembler sees them. Byte
// order may be anything for single bytes, the native little-endian order
// for other memory accesses, and only the native default elsewhere.
func validVisitFields(i *machine.Instruction) bool {
	switch i.Op {
	case machine.OpLoadOffset, machine.OpLoadAddress:
		if i.Arithmetic != 0 && (i.Arithmetic != op.OpSignExtend || i.Bits == 0 || i.Bits == 64 || backend.IsVectorRegister(i.A)) {
			return false
		}
	case machine.OpStoreOffset, machine.OpStoreAddress:
		if i.Arithmetic != 0 {
			return false
		}
	case machine.OpNarrow, machine.OpSignExtend, machine.OpShift:
		if i.Imm > 255 {
			return false
		}
	case machine.OpBranchBit:
		if i.Disp > 63 || i.Bits == 0 || i.Disp >= uint64(i.Bits) || i.Condition != op.BranchEqual && i.Condition != op.BranchNotEqual {
			return false
		}
	case machine.OpBranchZero:
		if i.Condition != op.BranchEqual && i.Condition != op.BranchNotEqual {
			return false
		}
	case machine.OpJump, machine.OpJumpIf, machine.OpLoop, machine.OpLoadIncoming:
		if i.Imm > uint64(^uint(0)>>1) {
			return false
		}
	case machine.OpFrameEnter:
		if i.CallAreaBytes < 0 || i.CallAreaBytes > 1<<20 {
			return false
		}
		fallthrough
	case machine.OpFrameLeave:
		if i.Imm > 1<<20 {
			return false
		}
	case machine.OpCompareImmediate, machine.OpCompareRegister:
		if i.Op == machine.OpCompareRegister && !validCompareShift(*i) {
			return false
		}
		if i.Comparison > machine.CompareUnsigned {
			return false
		}
	case machine.OpFloatCompare:
		if i.Imm > uint64(op.FloatUnorderedEqual) {
			return false
		}
	case machine.OpPrefetch:
		if i.Imm > uint64(op.PrefetchWrite) {
			return false
		}
	case machine.OpHint:
		if i.Imm > 0xff || !op.HintKind(i.Imm).Valid() {
			return false
		}
	case machine.OpTailCall:
		if i.Imm > 1<<20 {
			return false
		}
	case machine.OpCompareSet:
		if i.Condition > op.BranchAbove {
			return false
		}
	}
	switch {
	case i.ByteOrder == op.ByteOrderNative:
		return true
	case !i.ByteOrder.Valid():
		return false
	}
	switch i.Op {
	case machine.OpLoad8, machine.OpStore8:
		return true
	case machine.OpLoadAddress, machine.OpStoreAddress, machine.OpLoadOffset, machine.OpStoreOffset:
		return i.Bits == 8 || i.ByteOrder == op.ByteOrderLittleEndian
	case machine.OpLoad64, machine.OpStore64,
		machine.OpLoad16, machine.OpStore16, machine.OpLoad32, machine.OpStore32:
		return i.ByteOrder == op.ByteOrderLittleEndian
	}
	return false
}

// registerMask keeps a register field that used names and clears it otherwise.
func registerMask(used, field operandField) backend.Register {
	if used&field == 0 {
		return 0
	}
	return 0xff
}
