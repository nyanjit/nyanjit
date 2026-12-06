package irinterp_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestFrameValuesUnsupported checks that the interpreter rejects the frame
// values, which need a native frame.
func TestFrameValuesUnsupported(t *testing.T) {
	for _, o := range []ir.Opcode{ir.OpReturnAddress, ir.OpFrameAddress} {
		p := &ir.Program{Result: 0, Instructions: []ir.Instruction{{Op: o}}}
		if _, err := irinterp.Run(p, nil, nil); !errors.Is(err, irinterp.ErrUnsupported) {
			t.Errorf("%v: got %v, want ErrUnsupported", o, err)
		}
	}
}
