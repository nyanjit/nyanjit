package arm64

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"golang.org/x/arch/arm64/arm64asm"
)

// wordFormsDecode returns arm64asm's spelling of each word of code.
func wordFormsDecode(t *testing.T, code []byte) string {
	t.Helper()
	var out []string
	for pc := 0; pc+4 <= len(code); pc += 4 {
		in, err := arm64asm.Decode(code[pc : pc+4])
		if err != nil {
			t.Fatalf("decode %#08x: %v", binary.LittleEndian.Uint32(code[pc:]), err)
		}
		out = append(out, in.String())
	}
	return strings.Join(out, "; ")
}

// TestWordMovNConstants checks the constants a W-form MOVN builds: the
// words, the listing, the size, and arm64asm's reading of the words, which
// spells each MOVZ or MOVN as the MOV of the value it gives the register.
func TestWordMovNConstants(t *testing.T) {
	for _, tc := range []struct {
		value  uint64
		words  []uint32
		text   string
		decode string
	}{
		{0xffffffff, []uint32{0x12800005}, "movn W5, #0x0", "MOV W5, #0xffffffff"},
		{0xffff1234, []uint32{0x129db965}, "movn W5, #0xedcb", "MOV W5, #0xffff1234"},
		{0x1234ffff, []uint32{0x12bdb965}, "movn W5, #0xedcb, lsl #16", "MOV W5, #0x1234ffff"},
		// One MOVZ stays one MOVZ.
		{0xffff, []uint32{0xd29fffe5}, "movz X5, #0xffff", "MOV X5, #0xffff"},
		{0xffff0000, []uint32{0xd2bfffe5}, "movz X5, #0xffff, lsl #16", "MOV X5, #0xffff0000"},
		// 64-bit values keep the X forms.
		{^uint64(0), []uint32{0x92800005}, "movn X5, #0x0", "MOV X5, #0xffffffffffffffff"},
		{0x1ffffffff, []uint32{0x92dfffc5, 0xf2e00005}, "movn X5, #0xfffe, lsl #32\nmovk X5, #0x0, lsl #48", "MOV X5, #0xffff0001ffffffff; MOVK X5, #0x0, LSL #48"},
	} {
		a := NewByteAssembler(abi.StackNoUse, 0)
		a.Constant(5, tc.value)
		if err := a.Err(); err != nil {
			t.Fatalf("%#x: %v", tc.value, err)
		}
		code := a.Bytes()
		var words []uint32
		for pc := 0; pc+4 <= len(code); pc += 4 {
			words = append(words, binary.LittleEndian.Uint32(code[pc:]))
		}
		if len(words) != len(tc.words) {
			t.Fatalf("%#x: words %#x, want %#x", tc.value, words, tc.words)
		}
		for i := range words {
			if words[i] != tc.words[i] {
				t.Errorf("%#x: words %#x, want %#x", tc.value, words, tc.words)
			}
		}
		if got := wordFormsDecode(t, code); got != tc.decode {
			t.Errorf("%#x: decodes as %s, want %s", tc.value, got, tc.decode)
		}
		x := NewTextAssembler(abi.StackNoUse, 0)
		x.Constant(5, tc.value)
		var lines []string
		for _, line := range strings.Split(strings.TrimSpace(x.Text()), "\n") {
			lines = append(lines, line[len("0000  "):])
		}
		if got := strings.Join(lines, "\n"); got != tc.text {
			t.Errorf("%#x: text %q, want %q", tc.value, got, tc.text)
		}
		if n := immediateCount(tc.value); n != len(tc.words) {
			t.Errorf("%#x: count %d, want %d", tc.value, n, len(tc.words))
		}
	}
}
