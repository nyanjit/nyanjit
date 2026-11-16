package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestRegisterImageFlagsSignExtensionWidth(t *testing.T) {
	for _, tc := range []struct {
		bits, registerBits uint8
		keep               bool
	}{{32, 64, false}, {64, 64, true}, {32, 32, true}} {
		program := machineProgram{Values: make([]machine.SelectedValue, 1), Instructions: []machine.SelectedInstruction{{Op: machine.SelectedSignExtend, Dst: 0, Bits: tc.bits}}}
		flags := flagState{Sign: machine.FlagFact{Valid: true, Width: 8, Value: 0}}
		if got := registerImageFlags(flags, program, tc.registerBits).Sign.Valid; got != tc.keep {
			t.Errorf("bits=%d register=%d: got %v, want %v", tc.bits, tc.registerBits, got, tc.keep)
		}
	}
}
