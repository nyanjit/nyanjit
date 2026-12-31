package arm64

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestAndNot checks OpAndNot's BIC: the X form at 64 bits and the W form
// below, through machine.Visit, with its listing, size and no flags.
func TestAndNot(t *testing.T) {
	for _, tc := range []struct {
		bits   uint8
		decode string
		text   string
	}{
		{64, "BIC X2, X3, X4", "bic X2, X3, X4"},
		{32, "BIC W2, W3, W4", "bic W2, W3, W4"},
		{16, "BIC W2, W3, W4", "bic W2, W3, W4"},
		{8, "BIC W2, W3, W4", "bic W2, W3, W4"},
		{0, "", ""},
		{24, "", ""},
	} {
		ins := machine.Instruction{Op: machine.OpAndNot, Bits: tc.bits, A: 2, B: 3, C: 4}
		a := NewByteAssembler(abi.StackNoUse, 0)
		err := machine.Visit(ins, a)
		size := PhysicalSize(ins, abi.StackNoUse, 0)
		if tc.decode == "" {
			if err == nil && a.Err() == nil || size != 0 {
				t.Errorf("Bits %d: accepted, size %d", tc.bits, size)
			}
			continue
		}
		if err != nil || a.Err() != nil {
			t.Fatalf("Bits %d: %v %v", tc.bits, err, a.Err())
		}
		if got := wordFormsDecode(t, a.Bytes()); got != tc.decode || size != 4 {
			t.Errorf("Bits %d: decodes as %s, size %d, want %s, 4", tc.bits, got, size, tc.decode)
		}
		x := NewTextAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(ins, x); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(x.Text()); got != "0000  "+tc.text {
			t.Errorf("Bits %d: text %q, want %q", tc.bits, got, tc.text)
		}
		if m := ModifiedFlags(ins); m != 0 {
			t.Errorf("Bits %d: modifies flags %v", tc.bits, m)
		}
	}
	// Register 31 is XZR in every field.
	a := NewByteAssembler(abi.StackNoUse, 0)
	a.AndNot(64, 31, 31, 31)
	if got := wordFormsDecode(t, a.Bytes()); a.Err() != nil || got != "BIC XZR, XZR, XZR" {
		t.Errorf("register 31: %s, %v", got, a.Err())
	}
}
