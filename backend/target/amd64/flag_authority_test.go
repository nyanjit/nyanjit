package amd64

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// legacyWritesFlags is the independent pre-consolidation boolean oracle.
func legacyWritesFlags(ins machine.Instruction) bool {
	switch ins.Op {
	case machine.OpVector:
		return false // integer SIMD and MOVZX preserve scalar arithmetic flags
	case machine.OpBinary, machine.OpBinaryImmediate, machine.OpInc, machine.OpDec:
		return !ins.PreserveFlags // LEA
	case machine.OpCarryBit, machine.OpWordCarry, machine.OpMulHigh, machine.OpMulHighSigned, machine.OpDivide, machine.OpShiftBy, machine.OpShiftByModulo, machine.OpShift, machine.OpSelect, machine.OpSyscall, machine.OpCallSymbol, machine.OpCallC, machine.OpCallGo, machine.OpFrameEnter, machine.OpFrameLeave, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpFloatCompare,
		machine.OpJumpTable, machine.OpCompareSet:
		return true
	case machine.OpOnesCount:
		return true // POPCNT writes all six arithmetic flags
	case machine.OpTailCall, machine.OpStackCheck, machine.OpMoreStack:
		return true
	case machine.OpIntToFloat, machine.OpFloatToInt:
		return convertWritesFlags(ins)
	case machine.OpReverseBytes:
		return reverseBytesWritesFlags(ins)
	case machine.OpAtomic:
		return atomicWritesFlags(ins)
	default:
		return false
	}
}
func TestModifiedMaskMatchesTargetFactsAndLegacyWriters(t *testing.T) {
	mismatches := map[machine.Opcode]int{}

	for code := machine.Opcode(0); code < 128; code++ {
		for arithmetic := op.Opcode(0); arithmetic < 180; arithmetic++ {
			for _, width := range []uint8{0, 8, 16, 32, 64} {
				for _, preserved := range []bool{false, true} {
					for _, imm := range []uint64{0, 1, 2, 7, 8, 15, 16, 31, 32, 63, 64, 0x80, ^uint64(0)} {
						ins := machine.Instruction{Op: code, Arithmetic: arithmetic, Bits: width, PreserveFlags: preserved, Imm: imm, A: 3, B: 4, C: 5, D: 6, E: 7, CarryMode: machine.CarryMode(imm % 4)}
						if (ins.Op == machine.OpNarrow || ins.Op == machine.OpSignExtend) && !preserved {
							ins.FlagRequest = machine.FlagZero
						}
						got := ModifiedFlags(ins)
						if got & ^(machine.FlagSign|machine.FlagZero|machine.FlagCarry|machine.FlagOther) != 0 {
							t.Fatalf("unknown writer bit: %v", got)
						}
						if want := FlagFacts(ins).Modified; got & ^machine.FlagOther != want {
							t.Fatalf("%+v: mask %v, precise facts %v", ins, got, want)
						}
						// The former boolean missed some writers and overclaimed some flag-free
						// forms. Preserve its behavior where it was accurate, and explicitly
						// bound the corrections instead of hiding them in a broad exemption.
						if (got != 0) != legacyWritesFlags(ins) {
							if !(ins.Op == machine.OpCountZeros || ins.Op == machine.OpShift && ins.Imm == 0 || ins.Op == machine.OpCarryBit && ins.CarryMode == machine.CarryFlags) {
								t.Fatalf("unexplained legacy difference: %+v mask %v", ins, got)
							}
							mismatches[code]++
						}
					}
				}
			}
		}
	}

	t.Logf("legacy boolean corrections by opcode: %v", mismatches)
}
