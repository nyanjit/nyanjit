package ppc64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"testing"
)

func TestFPDataMemoryLoopScratch(t *testing.T) {
	f := backend.VectorRegister(11)
	for _, i := range []machine.Instruction{
		{Op: machine.OpLoadAddress, A: f, B: 4, C: 5, Bits: 32, Imm: 4},
		{Op: machine.OpStoreAddress, A: 4, B: 5, C: f, Bits: 32, Imm: 4},
		{Op: machine.OpLoadOffset, A: f, B: 4, Bits: 64, Disp: 32768},
	} {
		if !touchesPPCRegister(i, 11) {
			t.Errorf("missing R11 for %+v", i)
		}
	}
	i := machine.Instruction{Op: machine.OpLoadOffset, A: f, B: 11, Bits: 64, Disp: 32768}
	if !touchesPPCRegister(i, 12) {
		t.Errorf("missing R12 for %+v", i)
	}
}
