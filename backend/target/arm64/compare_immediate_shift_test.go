package arm64

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestCompareImmediateShift(t *testing.T) {
	for _, tc := range []struct {
		value int64
		word  uint32
		text  string
	}{
		{4096, 0xf140041f, "cmp X0, #1, lsl #12"},
		{8192, 0xf140081f, "cmp X0, #2, lsl #12"},
		{4095 << 12, 0xf17ffc1f, "cmp X0, #4095, lsl #12"},
		{-4096, 0xb140041f, "cmn X0, #1, lsl #12"},
		{-(4095 << 12), 0xb17ffc1f, "cmn X0, #4095, lsl #12"},
		{4097, 0, ""}, {4096 << 12, 0, ""}, {-(4096 << 12), 0, ""}, {0x1001000, 0, ""}, {-1 << 63, 0, ""},
	} {
		t.Run(fmt.Sprint(tc.value), func(t *testing.T) {
			b := NewByteAssembler(abi.StackNoUse, 0)
			x := NewTextAssembler(abi.StackNoUse, 0)
			b.CompareImmediate(0, tc.value)
			x.CompareImmediate(0, tc.value)
			size := PhysicalSize(machine.Instruction{Op: machine.OpCompareImmediate, A: 0, Bits: 64, Imm: uint64(tc.value)}, abi.StackNoUse, 0)
			if tc.word == 0 {
				if b.Err() == nil || x.Err() == nil || size != 0 {
					t.Fatalf("invalid %d: byte=%v text=%v size=%d", tc.value, b.Err(), x.Err(), size)
				}
				return
			}
			if b.Err() != nil || x.Err() != nil || len(b.Bytes()) != 4 || size != len(b.Bytes()) || x.AssembledSize() != size {
				t.Fatalf("byte=%v text=%v bytes=%x sizes=%d/%d", b.Err(), x.Err(), b.Bytes(), size, x.AssembledSize())
			}
			if got := binary.LittleEndian.Uint32(b.Bytes()); got != tc.word {
				t.Fatalf("got %08x want %08x", got, tc.word)
			}
			if !strings.Contains(x.Text(), tc.text) {
				t.Fatalf("got %q want %q", x.Text(), tc.text)
			}
		})
	}
}
