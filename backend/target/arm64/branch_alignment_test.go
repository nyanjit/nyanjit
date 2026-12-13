package arm64_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/backend/target/arm64"
)

func TestBranchTargetAlignment(t *testing.T) {
	for _, kind := range []machine.Opcode{machine.OpBranchZero, machine.OpBranchBit} {
		for _, long := range []bool{false, true} {
			for pc := uint64(8); pc < 12; pc++ {
				ins := machine.Instruction{Op: kind, Condition: op.BranchEqual, Bits: 32, Imm: pc, Long: long}
				enc := arm64.NewByteAssembler(abi.StackPlatform, 0)
				err := machine.Visit(ins, enc)
				size := arm64.PhysicalSize(ins, abi.StackPlatform, 0)
				if (err == nil) != (pc%4 == 0) || size != len(enc.Bytes()) {
					t.Errorf("op %v long %v target %d: size %d, emitted %d bytes, error %v", kind, long, pc, size, len(enc.Bytes()), err)
				}
			}
		}
	}
}
