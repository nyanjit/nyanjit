package amd64

import "github.com/moriyoshi/nyanjit/backend/machine"

// ModifiedFlags reports the baseline modified Sign/Zero/Carry mask without
// constructing arithmetic provenance. Operand validation belongs to encoding.
func ModifiedFlags(ins machine.Instruction) machine.FlagMask {
	if !flagForms[ins.Op] {
		return 0
	}
	all := machine.FlagSign | machine.FlagZero | machine.FlagCarry
	switch ins.Op {
	case machine.OpBinary, machine.OpBinaryImmediate, machine.OpInc, machine.OpDec:
		if ins.PreserveFlags {
			return 0
		}
		if ins.Op == machine.OpInc || ins.Op == machine.OpDec {
			return machine.FlagSign | machine.FlagZero
		}
	case machine.OpCarryBit:
		if ins.CarryMode == machine.CarryFlags {
			return 0
		}
	case machine.OpShift:
		if ins.Imm == 0 {
			return 0
		}
	case machine.OpIntToFloat, machine.OpFloatToInt:
		if !convertWritesFlags(ins) {
			return 0
		}
	case machine.OpAtomic:
		if !atomicWritesFlags(ins) {
			return 0
		}
	case machine.OpReverseBytes:
		if !reverseBytesWritesFlags(ins) {
			return 0
		}
	}
	return all
}
