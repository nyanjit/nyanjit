package arm64

import (
	"encoding/binary"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func TestShiftCompare(t *testing.T) {
	i := machine.Instruction{Op: machine.OpCompareRegister, A: 0, B: 1, Bits: 64, Arithmetic: op.OpShiftRightArithmetic, Imm: 63}
	a := NewByteAssembler(abi.StackPlatform, 0)
	if err := a.Compare(i); err != nil || binary.LittleEndian.Uint32(a.Bytes()) != 0xeb81fc1f {
		t.Fatalf("cmp: %x, %v", a.Bytes(), err)
	}
	for _, alter := range []func(*machine.Instruction){
		func(j *machine.Instruction) { j.Imm = 64 },
		func(j *machine.Instruction) { j.Bits = 32 },
		func(j *machine.Instruction) { j.Arithmetic = 0 },
		func(j *machine.Instruction) { j.Arithmetic = op.OpAdd },
	} {
		j := i
		alter(&j)
		a.Reset()
		if PhysicalSize(j, abi.StackPlatform, 0) != 0 || a.Compare(j) == nil {
			t.Errorf("accepted invalid compare %+v", j)
		}
	}
}
