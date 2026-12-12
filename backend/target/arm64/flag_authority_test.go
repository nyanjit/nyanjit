package arm64

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// legacyWritesFlags is the independent pre-consolidation boolean oracle.
func legacyWritesFlags(ins machine.Instruction) bool {
	switch ins.Op {
	case machine.OpCarryBit, machine.OpWordCarry, machine.OpShiftBy, machine.OpDec, machine.OpSelect, machine.OpSyscall, machine.OpCallSymbol, machine.OpCallC, machine.OpCallGo, machine.OpStackCheck, machine.OpMoreStack, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpFloatCompare,
		machine.OpJumpTable, machine.OpCompareSet:
		return true
	case machine.OpDivide:
		return divisionWritesFlags(ins)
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
							if !(ins.Op == machine.OpBinary || ins.Op == machine.OpBinaryImmediate || ins.Op == machine.OpDec && ins.PreserveFlags || ins.Op == machine.OpCountZeros || ins.Op == machine.OpCarryBit && ins.CarryMode == machine.CarryFlags || ins.Op == machine.OpShiftBy && (ins.Arithmetic == op.OpRotateLeft || ins.Arithmetic == op.OpRotateRight)) {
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
