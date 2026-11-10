package amd64

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// TestLiteralAddress checks LEA A, [RIP + rel32] through the byte and text
// assemblers at several PCs, including both ends of rel32's reach.
func TestLiteralAddress(t *testing.T) {
	const size = 7
	for _, test := range []struct {
		pc, disp int64
		a        backend.Register
		ok       bool
	}{
		{0, 64, 0, true},
		{100, 16, 13, true},
		{0, 1<<31 - 1 + size, 7, true},
		{0, 1<<31 + size, 7, false},
		{1<<31 - size, 0, 3, true},
		{1<<31 - size + 1, 0, 3, false},
		// Disp beyond 32 bits must not truncate on a 32-bit host.
		{0, 1 << 32, 0, false},
		{0, 1<<32 + 16, 0, false},
		{0, -1 << 63, 0, false},
		{1<<31 - 64, 1<<31 + 64, 3, true},
	} {
		if test.pc > int64(int(^uint(0)>>1)-32) {
			continue // beyond SetPC's range on a 32-bit host
		}
		pc := int(test.pc)
		ins := machine.Instruction{Op: machine.OpLiteralAddress, A: test.a, Disp: uint64(test.disp)}
		b := NewByteAssembler(abi.StackPlatform, 0)
		b.SetPC(pc)
		err := b.Literal(ins)
		if (err == nil) != test.ok {
			t.Fatalf("pc %#x disp %#x: err %v, want ok %v", test.pc, test.disp, err, test.ok)
		}
		text := NewTextAssembler(abi.StackPlatform, 0)
		text.SetPC(pc)
		if terr := text.Literal(ins); (terr == nil) != test.ok {
			t.Fatalf("pc %#x disp %#x: text err %v, want ok %v", test.pc, test.disp, terr, test.ok)
		}
		if !test.ok {
			continue
		}
		code := b.Bytes()
		if len(code) != size || LiteralSize(ins) != size || PhysicalSize(ins, abi.StackPlatform, 0) != size {
			t.Fatalf("pc %#x: %d bytes, sizes %d and %d", test.pc, len(code), LiteralSize(ins), PhysicalSize(ins, abi.StackPlatform, 0))
		}
		rex, reg := code[0], backend.Register(code[2]>>3&7)
		if rex&^4 != 0x48 || code[1] != 0x8d || code[2]&0xc7 != 0x05 || reg|backend.Register(rex>>2&1)<<3 != test.a {
			t.Fatalf("pc %#x: % x is not LEA %d, [RIP + rel32]", test.pc, code, test.a)
		}
		if got := test.pc + size + int64(int32(binary.LittleEndian.Uint32(code[3:]))); got != test.disp {
			t.Fatalf("pc %#x: address %#x, want %#x", test.pc, got, test.disp)
		}
		if line := text.Text(); !strings.Contains(line, "  lea "+amd64Name(test.a)+", [rip + ") {
			t.Fatalf("pc %#x: text %q", test.pc, line)
		}
	}
	if FlagFacts(machine.Instruction{Op: machine.OpLiteralAddress, A: 1, Disp: 64}).Modified != 0 ||
		ModifiedFlags(machine.Instruction{Op: machine.OpLiteralAddress, A: 1, Disp: 64}) != 0 {
		t.Fatal("LEA writes no flags")
	}
}
