package arm64

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// TestNotImmediate checks that an XOR with all ones is MVN, X or W, while
// an XOR with 0xffffffff below 64 bits keeps its EOR immediate and OR and
// AND with all ones stay invalid.
func TestNotImmediate(t *testing.T) {
	for _, tc := range []struct {
		operation op.Opcode
		width     uint8
		value     uint64
		decode    string
		text      string
	}{
		{op.OpXor, 64, ^uint64(0), "MVN X2, X3", "mvn X2, X3"},
		{op.OpXor, 32, ^uint64(0), "MVN W2, W3", "mvn W2, W3"},
		{op.OpXor, 16, ^uint64(0), "MVN W2, W3", "mvn W2, W3"},
		{op.OpXor, 8, ^uint64(0), "MVN W2, W3", "mvn W2, W3"},
		{op.OpXor, 32, 0xffffffff, "EOR X2, X3, #0xffffffff", "eor X2, X3, #0xffffffff"},
		{op.OpXor, 64, 0xffffffff, "EOR X2, X3, #0xffffffff", "eor X2, X3, #0xffffffff"},
		{op.OpOr, 64, ^uint64(0), "", ""},
		{op.OpAnd, 32, ^uint64(0), "", ""},
		{op.OpXor, 64, 0x12345678, "", ""},
	} {
		for _, flags := range []bool{true, false} {
			a := NewByteAssembler(abi.StackNoUse, 0)
			if flags {
				a.BinaryImmediate(tc.operation, tc.width, 2, 3, tc.value)
			} else {
				a.BinaryImmediateNoFlags(tc.operation, tc.width, 2, 3, tc.value)
			}
			if tc.decode == "" {
				if a.Err() == nil {
					t.Errorf("%v %d %#x: accepted", tc.operation, tc.width, tc.value)
				}
				continue
			}
			if err := a.Err(); err != nil {
				t.Fatalf("%v %d %#x: %v", tc.operation, tc.width, tc.value, err)
			}
			if got := wordFormsDecode(t, a.Bytes()); got != tc.decode {
				t.Errorf("%v %d %#x: decodes as %s, want %s", tc.operation, tc.width, tc.value, got, tc.decode)
			}
			x := NewTextAssembler(abi.StackNoUse, 0)
			x.BinaryImmediate(tc.operation, tc.width, 2, 3, tc.value)
			if got := strings.TrimSpace(x.Text()); got != "0000  "+tc.text {
				t.Errorf("%v %d %#x: text %q, want %q", tc.operation, tc.width, tc.value, got, tc.text)
			}
		}
		if got := (Policy{}).CanBinaryImmediate(tc.operation, tc.width, tc.value); got != (tc.decode != "") {
			t.Errorf("%v %d %#x: CanBinaryImmediate %v", tc.operation, tc.width, tc.value, got)
		}
	}
	if !(Policy{}).BinaryImmediateZeroExtends(op.OpXor, 32, ^uint64(0)) {
		t.Errorf("MVN W does not zero-extend")
	}
}
