package riscv64

import (
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// literalAddressAt assembles OpLiteralAddress at pc with both assemblers and
// returns the byte assembler's words, or ok false when it rejects the form.
func literalAddressAt(t *testing.T, a backend.Register, pc int, disp uint64) ([]uint32, bool) {
	t.Helper()
	ins := machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: disp}
	bytes := NewByteAssembler(abi.StackNoUse, 0)
	bytes.SetPC(pc)
	err := machine.Visit(ins, bytes)
	if err == nil {
		err = bytes.Err()
	}
	text := NewTextAssembler(abi.StackNoUse, 0)
	text.SetPC(pc)
	textErr := machine.Visit(ins, text)
	if textErr == nil {
		textErr = text.Err()
	}
	if (err == nil) != (textErr == nil) {
		t.Fatalf("A=%d pc=%#x Disp=%#x: byte error %v, text error %v", a, pc, disp, err, textErr)
	}
	if err != nil {
		return nil, false
	}
	if size := PhysicalSize(ins, abi.StackNoUse, 0); size != 4*len(bytes.words) || size != 8 {
		t.Fatalf("A=%d Disp=%#x: size %d, encoded %d bytes", a, disp, size, 4*len(bytes.words))
	}
	listing := text.Text()
	if strings.Count(listing, "\n") != 2 || !strings.Contains(listing, "auipc "+registerName(gp, uint32(a))) || !strings.Contains(listing, "addi "+registerName(gp, uint32(a))) {
		t.Fatalf("A=%d Disp=%#x: listing %q", a, disp, listing)
	}
	return bytes.words, true
}

func TestLiteralAddressReachesDisp(t *testing.T) {
	const limit = 1<<31 - 2049 // the farthest forward delta AUIPC+ADDI reach
	for _, test := range []struct {
		pc    int64
		delta int64
	}{
		{0, 0}, {0, 64}, {0, 0x7ff}, {0, 0x800}, {0, 0xfff}, {0, 0x1000}, {0, 0x17ff}, {0, 0x1800},
		{0, limit}, {1 << 32, -(1 << 31)}, {1 << 32, -0x800}, {1 << 32, -0x801}, {4096, -4096},
	} {
		if int64(int(test.pc)) != test.pc {
			continue // beyond a 32-bit int
		}
		disp := uint64(int64(test.pc) + test.delta)
		for _, a := range []backend.Register{5, 10, 31} {
			words, ok := literalAddressAt(t, a, int(test.pc), disp)
			if !ok {
				t.Fatalf("pc=%#x delta=%d: rejected", int(test.pc), test.delta)
			}
			auipc, addi := words[0], words[1]
			if auipc&0x7f != 0x17 || backend.Register(auipc>>7&31) != a {
				t.Fatalf("delta=%d: first word %#08x is not AUIPC x%d", test.delta, auipc, a)
			}
			if addi&0x707f != 0x13 || backend.Register(addi>>7&31) != a || backend.Register(addi>>15&31) != a {
				t.Fatalf("delta=%d: second word %#08x is not ADDI x%d, x%d", test.delta, addi, a, a)
			}
			got := int64(int32(auipc&^0xfff)) + int64(int32(addi)>>20)
			if got != test.delta {
				t.Fatalf("pc=%#x: AUIPC+ADDI reach %d, want %d", int(test.pc), got, test.delta)
			}
		}
	}
	for _, test := range []struct {
		a     backend.Register
		pc    int64
		delta int64
	}{
		{10, 0, limit + 1}, {10, 1 << 32, -(1 << 31) - 1}, {0, 0, 64}, {backend.VectorRegister(1), 0, 64}, {32, 0, 64},
	} {
		if int64(int(test.pc)) != test.pc {
			continue // beyond a 32-bit int
		}
		if _, ok := literalAddressAt(t, test.a, int(test.pc), uint64(int64(test.pc)+test.delta)); ok {
			t.Fatalf("A=%d pc=%#x delta=%d: accepted", test.a, int(test.pc), test.delta)
		}
	}
}

func TestLiteralAddressImplicitWrites(t *testing.T) {
	for a, want := range map[backend.Register]int{10: 0, 30: 1, 31: 1} {
		got := ImplicitWrites(machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: 64}, abi.StackNoUse, 0)
		if len(got) != want || want == 1 && got[0] != a {
			t.Fatalf("A=%d: ImplicitWrites %v", a, got)
		}
	}
}
