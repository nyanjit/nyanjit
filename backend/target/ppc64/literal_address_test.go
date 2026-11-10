package ppc64_test

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
)

func literalAddressEmitter(t *testing.T, level abi.PPC64CPU) *ppc64.Emitter {
	t.Helper()
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, level)
	if err != nil {
		t.Fatal(err)
	}
	return emitter
}

// assembleLiteralAddress expands ins at pc and returns its bytes and its
// listing, or the first error.
func assembleLiteralAddress(emitter *ppc64.Emitter, ins machine.Instruction, pc int) ([]byte, string, error) {
	sequence, err := emitter.Expand(ins, pc)
	if err != nil {
		return nil, "", err
	}
	bytes, text := ppc64.NewByteAssembler(), ppc64.NewTextAssembler()
	for _, native := range sequence {
		if err := bytes.Visit(native); err != nil {
			return nil, "", err
		}
		if err := text.Visit(native); err != nil {
			return nil, "", err
		}
	}
	if bytes.AssembledSize() != text.AssembledSize() {
		return nil, "", machine.ErrInvalidInstruction
	}
	return bytes.Bytes(), text.Text(), nil
}

// literalAddressTarget decodes the expansion at pc and returns the address
// it leaves in A, checking each word's role.
func literalAddressTarget(t *testing.T, code []byte, a backend.Register, pc int) int64 {
	t.Helper()
	if len(code) != 24 {
		t.Fatalf("expansion has %d bytes, want 24", len(code))
	}
	word := func(n int) uint32 { return binary.LittleEndian.Uint32(code[4*n:]) }
	rt := uint32(a) << 21
	want := []uint32{0x7d8802a6, 0x429f0005, 0x7c0802a6 | rt, 0x7d8803a6}
	for n, w := range want {
		if word(n) != w {
			t.Fatalf("word %d = %#08x, want %#08x", n, word(n), w)
		}
	}
	addis, addi := word(4), word(5)
	if addis>>26 != 15 || addi>>26 != 14 || addis>>16&0x3ff != uint32(a)<<5|uint32(a) || addi>>16&0x3ff != uint32(a)<<5|uint32(a) {
		t.Fatalf("addis %#08x, addi %#08x do not add to r%d", addis, addi, a)
	}
	return int64(pc+8) + int64(int16(addis))<<16 + int64(int16(addi))
}

func TestLiteralAddressEveryLevel(t *testing.T) {
	for _, level := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		emitter := literalAddressEmitter(t, level)
		for _, test := range []struct {
			a    backend.Register
			pc   int64
			disp uint64
		}{
			{3, 0, 0x100}, {31, 0x40, 0x48}, {11, 0x1000, 0x10}, {4, 0x7ffc, 0x18000},
			{5, 0x100, 0x8100 + 8}, {6, 0x100, 0x7ff0 + 0x108}, // ha rounding
			// The reach of ADDIS/ADDI from the PC after the BCL.
			{7, 0, 8 + 1<<31 - 32769},
			{8, 1 << 31, 1<<31 + 8 - 1<<31},
		} {
			if int64(int(test.pc)) != test.pc {
				continue // beyond a 32-bit int
			}
			ins := machine.Instruction{Op: machine.OpLiteralAddress, A: test.a, Disp: test.disp, Imm: 8, Data: make([]byte, 16)}
			if size := emitter.Size(ins); size != 24 {
				t.Fatalf("%v: Size = %d, want 24", level, size)
			}
			code, text, err := assembleLiteralAddress(emitter, ins, int(test.pc))
			if err != nil {
				t.Fatalf("%v r%d pc %#x disp %#x: %v", level, test.a, int(test.pc), test.disp, err)
			}
			if got := literalAddressTarget(t, code, test.a, int(test.pc)); got != int64(test.disp) {
				t.Fatalf("%v pc %#x: address %#x, want %#x", level, int(test.pc), got, test.disp)
			}
			if lines := strings.Count(text, "\n"); lines != 6 || !strings.Contains(text, "mflr r12") || !strings.Contains(text, "mtlr r12") {
				t.Fatalf("%v listing:\n%s", level, text)
			}
			// LR is restored and r12 is the only temporary.
			writes := emitter.ImplicitWrites(ins)
			if !slices.Contains(writes, 12) || !slices.Contains(writes, test.a) || len(writes) != 2 {
				t.Fatalf("%v ImplicitWrites = %v, want r%d and r12", level, writes, test.a)
			}
			if special := emitter.SpecialWrites(ins); len(special) != 0 {
				t.Fatalf("%v SpecialWrites = %v, want none", level, special)
			}
		}
	}
}

func TestLiteralAddressRejects(t *testing.T) {
	emitter := literalAddressEmitter(t, abi.PPC64Power10)
	for _, test := range []struct {
		name string
		a    backend.Register
		pc   int64
		disp uint64
	}{
		{"forward reach", 3, 0, 8 + 1<<31 - 32768},
		{"backward reach", 3, 1 << 31, 1<<31 + 8 - 1<<31 - 1},
		{"r0", 0, 0, 0x100},
		{"r1", 1, 0, 0x100},
		{"r2", 2, 0, 0x100},
		{"r12", 12, 0, 0x100},
		{"r13", 13, 0, 0x100},
		{"vector", backend.VectorRegister(3), 0, 0x100},
	} {
		if int64(int(test.pc)) != test.pc {
			continue // beyond a 32-bit int
		}
		ins := machine.Instruction{Op: machine.OpLiteralAddress, A: test.a, Disp: test.disp}
		if _, _, err := assembleLiteralAddress(emitter, ins, int(test.pc)); err == nil {
			t.Errorf("%s: expansion succeeded", test.name)
		}
	}
}
