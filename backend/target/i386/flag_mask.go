package i386

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// ModifiedFlags reports the same modified Sign/Zero/Carry mask as FlagFacts
// without constructing arithmetic provenance. It follows FlagFacts for all
// instruction forms; operand acceptance remains the encoder's responsibility.
func ModifiedFlags(ins machine.Instruction) machine.FlagMask {
	if !flagForms[ins.Op] {
		return 0
	}
	if ins.PreserveFlags {
		if modified, ok := preservedModified(ins); ok {
			return modified
		}
	}
	all := machine.FlagSign | machine.FlagZero | machine.FlagCarry
	switch ins.Op {
	case machine.OpInc, machine.OpDec:
		return machine.FlagSign | machine.FlagZero
	case machine.OpNarrow, machine.OpSignExtend:
		if ins.Imm != 8 && ins.Imm != 16 {
			return 0
		}
	case machine.OpCarryBit:
		if ins.CarryMode == machine.CarryFlags {
			return 0
		}
	case machine.OpShift:
		return shiftFlags(ins)
	case machine.OpIntToFloat, machine.OpFloatToInt:
		if !convertWritesFlags(ins) {
			return 0
		}
	case machine.OpShiftBy:
		if (ins.Arithmetic == op.OpRotateLeft || ins.Arithmetic == op.OpRotateRight) && ins.Bits == 32 {
			return machine.FlagCarry
		}
	case machine.OpAtomic:
		if ins.Bits == 64 && (ins.Arithmetic == op.OpAtomicSwap || ins.Arithmetic == op.OpAtomicCompareSwap) {
			return machine.FlagZero
		}
		if !atomicWritesFlags(ins) {
			return 0
		}
	case machine.OpReverseBytes:
		if ins.Bits == 16 {
			return machine.FlagCarry
		}
		return 0
	}
	return all
}
