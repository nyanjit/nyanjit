package arm64

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"golang.org/x/arch/arm64/arm64asm"
)

// TestFrameRecord checks the AAPCS64 frame-record forms against the
// decoder and the text form, and the frame sizes they reject.
func TestFrameRecord(t *testing.T) {
	decode := func(raw []byte) string {
		var out []string
		for i := 0; i+4 <= len(raw); i += 4 {
			ins, err := arm64asm.Decode(raw[i : i+4])
			if err != nil {
				t.Fatalf("%x: %v", raw[i:i+4], err)
			}
			out = append(out, arm64asm.GNUSyntax(ins))
		}
		return strings.Join(out, "; ")
	}
	for _, frame := range []int{0, 8, 16, 24, 32, 240, 256, 480, 496, 512, 1024} {
		ok := frame >= 16 && frame <= 496 && frame%16 == 0
		for _, c := range []struct {
			name      string
			byteForm  func(*ByteAssembler)
			textForm  func(*TextAssembler)
			gnu, text string
		}{
			{"enter", func(e *ByteAssembler) { e.FrameRecordEnter(frame) }, func(e *TextAssembler) { e.FrameRecordEnter(frame) },
				fmt.Sprintf("stp x29, x30, [sp,#-%d]!; mov x29, sp", frame), fmt.Sprintf("0000  stp X29, X30, [SP, #-%d]!\n0004  mov X29, SP\n", frame)},
			{"leave", func(e *ByteAssembler) { e.FrameRecordLeave(frame) }, func(e *TextAssembler) { e.FrameRecordLeave(frame) },
				fmt.Sprintf("ldp x29, x30, [sp],#%d", frame), fmt.Sprintf("0000  ldp X29, X30, [SP], #%d\n", frame)},
			{"tail", func(e *ByteAssembler) { e.TailCallRecord(frame) }, func(e *TextAssembler) { e.TailCallRecord(frame) },
				fmt.Sprintf("ldp x29, x30, [sp],#%d; br x16", frame), fmt.Sprintf("0000  ldp X29, X30, [SP], #%d\n0004  br X16\n", frame)},
		} {
			e, x := NewByteAssembler(abi.StackPlatform, 0), NewTextAssembler(abi.StackPlatform, 0)
			c.byteForm(e)
			c.textForm(x)
			if !ok {
				if e.Err() == nil || len(e.Bytes()) != 0 || x.Err() == nil {
					t.Errorf("%s %d: accepted %x", c.name, frame, e.Bytes())
				}
				continue
			}
			if e.Err() != nil || x.Err() != nil {
				t.Fatalf("%s %d: %v, %v", c.name, frame, e.Err(), x.Err())
			}
			if got := decode(e.Bytes()); got != c.gnu {
				t.Errorf("%s %d: decoded %q, want %q", c.name, frame, got, c.gnu)
			}
			if got := x.Text(); got != c.text {
				t.Errorf("%s %d: text %q, want %q", c.name, frame, got, c.text)
			}
		}
	}
}
