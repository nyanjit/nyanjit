package riscv64

import (
	"strings"
	"testing"
)

func TestFPStoreWordText(t *testing.T) {
	// fsw f3, -12(x2), and fsd f3, -12(x2).
	for _, tc := range []struct {
		word uint32
		want string
	}{
		{0xfe312a27, "fsw f3, -12(x2)"},
		{0xfe313a27, "fsd f3, -12(x2)"},
	} {
		if got := decodeWord(tc.word, 0); !strings.EqualFold(got, tc.want) {
			t.Errorf("word %#x: got %q, want %q", tc.word, got, tc.want)
		}
	}
}
