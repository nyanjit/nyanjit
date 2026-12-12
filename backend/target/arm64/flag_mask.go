package arm64

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// ModifiedFlags reports the ARMv8.0 baseline modified Sign/Zero/Carry mask
// without constructing arithmetic provenance. CAS conservatively reports
// NZCV writes; an LSE caller can select its flag-preserving atomic mask.
func ModifiedFlags(ins machine.Instruction) machine.FlagMask {
	all := machine.FlagSign | machine.FlagZero | machine.FlagCarry
	switch ins.Op {
	case machine.OpBinary, machine.OpBinaryImmediate, machine.OpDec:
		if ins.PreserveFlags {
			return 0
		}
		if ins.Op == machine.OpDec || ins.Arithmetic == op.OpAdd || ins.Arithmetic == op.OpSub || ins.Arithmetic == op.OpAnd {
			return all
		}
	case machine.OpWordCarry:
		return all
	case machine.OpCarryBit:
		if ins.CarryMode != machine.CarryFlags {
			return all
		}
	case machine.OpCountZeros:
		if ins.Arithmetic == op.OpTrailingZeros && ins.Bits < 32 {
			return all
		}
	case machine.OpDivide:
		if divisionWritesFlags(ins) {
			return all
		}
	case machine.OpAtomic:
		if atomicWritesFlags(ins) {
			return all
		}
	case machine.OpShiftBy:
		if ins.Arithmetic != op.OpRotateLeft && ins.Arithmetic != op.OpRotateRight {
			return all
		}
	case machine.OpSelect, machine.OpCallSymbol, machine.OpCallC, machine.OpCallGo, machine.OpStackCheck, machine.OpMoreStack, machine.OpSyscall, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpFloatCompare, machine.OpJumpTable, machine.OpCompareSet:
		return all
	}
	return 0
}
