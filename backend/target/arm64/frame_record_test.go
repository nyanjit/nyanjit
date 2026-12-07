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
	for _, frame := range []int{0, 8, 16, 24, 32, 240, 256, 480, 496, 7, 1<<20 + 16} {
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

// TestFrameRecordLarge checks that frames above the STP and LDP reach move SP
// first and then store the record at the frame's bottom (never below SP,
// where a signal frame or a callee's frame would overwrite it), and that the
// size functions match the encodings.
func TestFrameRecordLarge(t *testing.T) {
	for _, frame := range []int{512, 1024, 4080, 4096, 9000 &^ 15, 1 << 20} {
		e, x := NewByteAssembler(abi.StackPlatform, 0), NewTextAssembler(abi.StackPlatform, 0)
		e.FrameRecordEnter(frame)
		x.FrameRecordEnter(frame)
		if e.Err() != nil || x.Err() != nil {
			t.Fatalf("enter %d: %v, %v", frame, e.Err(), x.Err())
		}
		if len(e.Bytes()) != FrameRecordEnterSize(frame) {
			t.Errorf("enter %d: %d bytes, size %d", frame, len(e.Bytes()), FrameRecordEnterSize(frame))
		}
		text := x.Text()
		// Above 4096 bytes, the frame is built in X17 with stack probes,
		// and SP moves once.
		move := "sub SP, SP, #"
		if frame > 4096 {
			move = "mov SP, X17"
		}
		for _, want := range []string{move, "stp X29, X30, [SP]\n", "mov X29, SP"} {
			if !strings.Contains(text, want) {
				t.Errorf("enter %d: text lacks %q:\n%s", frame, want, text)
			}
		}
		if strings.Contains(text, "#-") || strings.Index(text, "stp") < strings.LastIndex(text, "sub SP") || strings.Index(text, "stp") < strings.LastIndex(text, "mov SP") {
			t.Errorf("enter %d: stores the record before SP has moved past it:\n%s", frame, text)
		}
		e, x = NewByteAssembler(abi.StackPlatform, 0), NewTextAssembler(abi.StackPlatform, 0)
		e.FrameRecordLeave(frame)
		x.FrameRecordLeave(frame)
		if len(e.Bytes()) != FrameRecordLeaveSize(frame) || !strings.HasPrefix(x.Text(), "0000  ldp X29, X30, [SP]\n") {
			t.Errorf("leave %d: %d bytes (size %d)\n%s", frame, len(e.Bytes()), FrameRecordLeaveSize(frame), x.Text())
		}
		e = NewByteAssembler(abi.StackPlatform, 0)
		e.TailCallRecord(frame)
		if len(e.Bytes()) != FrameRecordLeaveSize(frame)+4 {
			t.Errorf("tail %d: %d bytes", frame, len(e.Bytes()))
		}
	}
}
