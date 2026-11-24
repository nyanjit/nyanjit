package compile

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/ir"
	"testing"
)

func TestFPDataMemoryResidency(t *testing.T) {
	for _, tc := range []struct {
		name string
		ints int
		want backend.Class
	}{{"fp-majority", 0, backend.Float}, {"mixed-tie", 1, backend.General}, {"integer-majority", 2, backend.General}} {
		t.Run(tc.name, func(t *testing.T) {
			p := machineProgram{DiscardResult: true, Values: []machineValue{{Bits: 64, Words: 1}, {Bits: 32, Words: 1}, {Bits: 32, Words: 1}}, Instructions: []machineInstruction{
				{Op: mLoad32, Dst: 1, A: 0, Bits: 32}, {Op: mFloatBinary, Dst: 2, A: 1, B: 1, Bits: 32, Arithmetic: ir.OpFAdd},
				{Op: mStore32, Dst: -1, A: 0, B: 2, Bits: 32}}}
			for n := 0; n < tc.ints; n++ {
				p.Instructions = append(p.Instructions, machineInstruction{Op: mStore32, Dst: -1, A: 0, B: 1, Bits: 32})
			}
			q := assignFloatResidency(p, 64, nil)
			if q.Values[1].Class != tc.want {
				t.Fatalf("class %v want %v", q.Values[1].Class, tc.want)
			}
			for _, i := range q.Instructions {
				if i.Op == mStore32 && i.B == 2 && q.Values[i.B].Class != backend.Float {
					t.Fatal("FP store was converted")
				}
			}
		})
	}
}
