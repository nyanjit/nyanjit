package target_test

import (
	"encoding/binary"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/ppc64"
)

// TestBitFieldExtractEncodings checks the words of the bit-field extract and
// the 32-bit sign extension against encodings computed by hand.
func TestBitFieldExtractEncodings(t *testing.T) {
	byName := map[string]formTarget{}
	for _, ft := range formTargets(t) {
		byName[ft.dir] = ft
	}
	word := func(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
	check := func(target string, ins machine.Instruction, want uint32) {
		t.Helper()
		b, err := byName[target].assemble(ins)
		if err != nil || len(b) != 4 {
			t.Fatalf("%s %+v: %x, %v", target, ins, b, err)
		}
		if got := word(b); got != want {
			t.Errorf("%s %+v: got %#08x want %#08x", target, ins, got, want)
		}
	}
	// UBFM Xd, Xn, #lsb, #lsb+width-1.
	check("arm64", machine.Instruction{Op: machine.OpNarrow, A: 0, B: 1, Imm: 27, Disp: 12}, 0xD3400000|12<<16|38<<10|1<<5)
	check("arm64", machine.Instruction{Op: machine.OpNarrow, A: 3, B: 4, Imm: 1, Disp: 63}, 0xD3400000|63<<16|63<<10|4<<5|3)
	check("arm64", machine.Instruction{Op: machine.OpNarrow, A: 3, B: 4, Imm: 64}, 0xD3400000|63<<10|4<<5|3)
	// BSTRPICK.D rd, rj, msb, lsb.
	check("loong64", machine.Instruction{Op: machine.OpNarrow, A: 4, B: 5, Imm: 27, Disp: 12}, 0x00c00000|38<<16|12<<10|5<<5|4)
	check("loong64", machine.Instruction{Op: machine.OpNarrow, A: 4, B: 5, Imm: 1, Disp: 63}, 0x00c00000|63<<16|63<<10|5<<5|4)
	// MOVSX r32, r8 and r16 with a REX prefix.
	for _, c := range []struct {
		ins  machine.Instruction
		want []byte
	}{
		{machine.Instruction{Op: machine.OpSignExtend, Bits: 32, A: 0, B: 1, Imm: 8}, []byte{0x40, 0x0f, 0xbe, 0xc1}},
		{machine.Instruction{Op: machine.OpSignExtend, Bits: 32, A: 8, B: 9, Imm: 16}, []byte{0x45, 0x0f, 0xbf, 0xc1}},
		{machine.Instruction{Op: machine.OpSignExtend, Bits: 32, A: 3, B: 7, Imm: 8}, []byte{0x40, 0x0f, 0xbe, 0xdf}},
	} {
		b, err := byName["amd64"].assemble(c.ins)
		if err != nil || string(b) != string(c.want) {
			t.Errorf("amd64 %+v: %x, %v, want %x", c.ins, b, err, c.want)
		}
	}
	// rldicl A, B, 64-Disp, 64-Imm.
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]uint64{{27, 12}, {1, 63}, {32, 1}} {
		seq, err := emitter.Expand(machine.Instruction{Op: machine.OpNarrow, A: 3, B: 4, Imm: c[0], Disp: c[1]}, 0)
		if err != nil || len(seq) != 1 {
			t.Fatalf("ppc64 %v: %v, %v", c, seq, err)
		}
		got := seq[0]
		if got.Op != ppc64.Rldicl || got.A != 3 || got.B != 4 || uint64(got.Shift) != (64-c[1])%64 || uint64(got.Mask) != 64-c[0] {
			t.Errorf("ppc64 %v: got %+v", c, got)
		}
	}
}
