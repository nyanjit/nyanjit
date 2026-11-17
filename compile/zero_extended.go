package compile

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

// zeroExtended64 covers complete expansions shared by the 64-bit targets.
// A shift's nominal width alone is insufficient: immediate RISC-V/LoongArch
// word rotations sign-extend, while every variable-count expansion explicitly
// normalizes its result. CompareSet includes its own full boolean extension.
func zeroExtended64(ins physicalInsn) uint8 {
	// Narrow FP loads leave the target's FP representation, not a
	// zero-extended integer, in the destination register.
	if backend.IsVectorRegister(ins.A) {
		switch ins.Op {
		case pLoadAddress, pLoadOffset, pLoad8, pLoad16, pLoad32:
			return 0
		}
	}
	switch ins.Op {
	case pLoadAddress, pLoadOffset:
		if ins.Bits == 8 || ins.Bits == 16 || ins.Bits == 32 {
			return ins.Bits
		}
	case pLoad8:
		return 8
	case pLoad16:
		return 16
	case pLoad32:
		return 32
	case pNarrow:
		return uint8(ins.Imm)
	case machine.OpCompareSet:
		return 1
	case machine.OpShiftBy:
		if ins.Bits < 64 {
			return ins.Bits
		}
	}
	return 0
}

func amd64ZeroExtended(ins physicalInsn) uint8 {
	if (ins.Op == pBinary || ins.Op == pBinaryImmediate || ins.Op == pShift) && ins.Bits == 32 {
		return 32 // every write to a 32-bit x86 GPR clears its upper half
	}
	return zeroExtended64(ins)
}

func arm64ZeroExtended(ins physicalInsn) uint8 {
	if (ins.Op == pBinary || ins.Op == pBinaryImmediate || ins.Op == pShift || ins.Op == pMulAdd) && ins.Bits == 32 {
		return 32 // W-register arithmetic and shifts define the whole X register
	}
	if ins.Op == machine.OpFloatCompare && ins.A != 31 {
		return 1 // FCMP followed by CSET (and possibly CSINC) yields 0 or 1 in W
	}
	return zeroExtended64(ins)
}

func ppc64ZeroExtended(ins physicalInsn) uint8 {
	if ins.Op == pShift && ins.Imm != 0 && ins.Bits < 64 &&
		(ins.Arithmetic == ir.OpRotateLeft || ins.Arithmetic == ir.OpRotateRight) {
		return ins.Bits // word rotates clear the high half; narrower ones mask
	}
	return zeroExtended64(ins)
}
