package irinterp_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestCheckpointsUnsupported checks that the interpreter rejects every
// checkpoint form before it runs anything, with Contract's use counts too.
func TestCheckpointsUnsupported(t *testing.T) {
	control := func(n int, step ir.ControlStep) *ir.Control {
		step.End, step.Arity, step.To, step.Other = n, 4, -1, -1
		return &ir.Control{Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
			Steps: []ir.ControlStep{{IsLabel: true}, step}}
	}
	params := []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam}, {Op: ir.OpParam}, {Op: ir.OpParam}}
	for name, p := range map[string]*ir.Program{
		"Checkpoint":      {Arity: 4, Result: 4, Instructions: append(params[:4:4], ir.Instruction{Op: ir.OpCheckpoint, A: 0, B: 1})},
		"CheckpointStart": {Arity: 4, Result: 0, Instructions: append(params[:4:4], ir.Instruction{Op: ir.OpCheckpointStart, Args: []int{0, 1, 2, 3}})},
		"Resume":          {Arity: 4, Result: -1, Instructions: params, Control: control(4, ir.ControlStep{Term: ir.TermResume, Result: -1, Args: []int{0, 1, 2}})},
	} {
		for _, contract := range []bool{false, true} {
			if _, err := irinterp.Run(p, []uint64{1, 2, 3, 4}, &irinterp.Options{Contract: contract}); !errors.Is(err, irinterp.ErrUnsupported) {
				t.Errorf("%s: got %v, want ErrUnsupported", name, err)
			}
		}
	}
}
