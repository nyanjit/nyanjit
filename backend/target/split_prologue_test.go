package target_test

import (
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/backend/target/loong64"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/backend/target/riscv64"
)

// TestSplitPrologueBytes pins the exact bytes of each OpStackCheck class and
// of OpMoreStack, which FORMS.md rows check only by size. Each check branches
// to PC 0x100; x is Imm-128 (1496 and 0x122c5 here). The sequences were read
// back with golang.org/x/arch's disassemblers when they were written.
func TestSplitPrologueBytes(t *testing.T) {
	small := machine.Instruction{Op: machine.OpStackCheck, Imm: 100, Disp: 0x100}
	medium := machine.Instruction{Op: machine.OpStackCheck, Imm: 1624, Disp: 0x100}
	large := machine.Instruction{Op: machine.OpStackCheck, Imm: 0x12345, Disp: 0x100}
	more := func(a uint8) machine.Instruction {
		return machine.Instruction{Op: machine.OpMoreStack, A: backend.Register(a)}
	}
	cases := map[string][]struct {
		ins  machine.Instruction
		want string
	}{
		"amd64": {
			{small, "493b6610 0f86f6000000"},                                    // cmp rsp, [r14+16]; jbe
			{medium, "4c8d9c2428faffff 4d3b5e10 0f86ee000000"},                  // lea r11, [rsp-x]; cmp; jbe
			{large, "4989e3 4981ebc5220100 0f82f0000000 4d3b5e10 0f86e6000000"}, // mov; sub; jb; cmp; jbe
			{more(12), "41ffd4"},                                                // call r12
			{more(0), "ffd0"},                                                   // call rax
		},
		"i386": {
			{small, "658b0d00000000 8b49fc 3b6108 0f86ed000000"},                 // g; cmp esp, [ecx+8]; jbe
			{medium, "658b0d00000000 8b49fc 8d842428faffff 3b4108 0f86e6000000"}, // g; lea; cmp; jbe
			{large, "658b0d00000000 8b49fc 89e0 2dc5220100 0f82e9000000 3b4108 0f86e0000000"},
			{more(1), "ffd1"}, // call ecx
		},
		"arm64": {
			{small, "900b40f9 ff6330eb c9070054"},                                     // ldr x16; cmp sp, x16; b.ls
			{medium, "900b40f9 f16317d1 3f0210eb a9070054"},                           // ldr; sub x17, sp, #x; cmp; b.ls
			{large, "900b40f9 b15884d2 3100a0f2 f16331eb 83070054 3f0210eb 49070054"}, // ldr; movz; movk; subs; b.lo; cmp; b.ls
			{more(12), "e3031eaa 80013fd6"},                                           // mov x3, x30; blr x12
		},
		"riscv64": {
			{small, "03b30d01 63642300 6f00800f"},                                     // ld x6; bltu x6, x2, +8; j
			{medium, "03b30d01 930381a2 63647300 6f00400f"},                           // ld; addi x7, x2, -x; bltu; j
			{large, "03b30d01 b7230100 9383532c b3037140 63647100 63647300 6f00800e"}, // ld; lui; addi; sub; bltu (wrap); bltu; j
			{more(12), "e7020600"},                                                    // jalr x5, 0(x12)
		},
		"loong64": {
			{small, "cc42c028 8c8d1200 80f90040"},           // ld.d r12; sltu; beqz
			{medium, "cc42c028 6da0e802 8cb51200 80f50040"}, // ld.d; addi.d r13; sltu; beqz
			{large, "4d020014 ad158b03 6db41100 6cb41200 80f10044 cc42c028 8cb51200 80e50040"},
			{more(12), "3f001500 8101004c"}, // or r31, r1, r0; jirl r1, r12, 0
		},
		"ppc64": {
			{small, "10007ee9 40082b7c 08008041 f4000048"},           // ld r11; cmpld r11, r1; blt +8; b
			{medium, "10007ee9 28fa8139 40602b7c 08008041 f0000048"}, // ld; addi r12; cmpld; blt; b
			{large, "0100803d c5228c61 4060217c 14008041 50088c7d 10007ee9 40602b7c 08008041 e0000048"},
			{more(12), "a602a87c a603897d 2104804e"}, // mflr r5; mtctr r12; bctrl
		},
	}
	for _, target := range formTargets(t) {
		for _, c := range cases[target.dir] {
			code, err := target.assemble(c.ins)
			if err != nil {
				t.Errorf("%s %+v: %v", target.dir, c.ins, err)
				continue
			}
			if got, want := hex.EncodeToString(code), strings.ReplaceAll(c.want, " ", ""); got != want {
				t.Errorf("%s %+v:\n got %s\nwant %s", target.dir, c.ins, got, want)
			}
			if size := target.size(c.ins); size != len(code) {
				t.Errorf("%s %+v: size %d, encoded %d", target.dir, c.ins, size, len(code))
			}
			// The size does not depend on the branch target.
			far := c.ins
			far.Disp = 1 << 40
			if size := target.size(far); size != len(code) && c.ins.Op == machine.OpStackCheck {
				t.Errorf("%s %+v: size %d with a far target, %d near", target.dir, c.ins, size, len(code))
			}
		}
	}
}

// TestSplitPrologueImplicitWrites checks that the targets that report
// implicit register writes list the split prologue's: the check's scratch
// registers (one for a small frame) and OpMoreStack's link moves.
func TestSplitPrologueImplicitWrites(t *testing.T) {
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
	if err != nil {
		t.Fatal(err)
	}
	stack := abi.StackPlatform
	for _, target := range []struct {
		name               string
		scratch            func(machine.Instruction) []backend.Register
		small, large, more []backend.Register
		moreA              backend.Register
	}{
		{"arm64", arm64.ImplicitWrites, []backend.Register{16}, []backend.Register{16, 17}, []backend.Register{3, 30}, 16},
		{"riscv64", func(i machine.Instruction) []backend.Register { return riscv64.ImplicitWrites(i, stack, 0) },
			[]backend.Register{6}, []backend.Register{6, 7}, []backend.Register{5}, 6},
		{"loong64", func(i machine.Instruction) []backend.Register { return loong64.ImplicitWrites(i, stack, 0) },
			[]backend.Register{12}, []backend.Register{12, 13}, []backend.Register{1, 31}, 12},
		{"ppc64le", emitter.ImplicitWrites, []backend.Register{11}, []backend.Register{11, 12}, []backend.Register{5}, 12},
	} {
		sorted := func(rs []backend.Register) []backend.Register {
			rs = slices.Clone(rs)
			slices.Sort(rs)
			return rs
		}
		for _, c := range []struct {
			ins  machine.Instruction
			want []backend.Register
		}{
			{machine.Instruction{Op: machine.OpStackCheck, Imm: 64, Disp: 64}, target.small},
			{machine.Instruction{Op: machine.OpStackCheck, Imm: 1000, Disp: 64}, target.large},
			{machine.Instruction{Op: machine.OpStackCheck, Imm: 1 << 16, Disp: 64}, target.large},
			{machine.Instruction{Op: machine.OpMoreStack, A: target.moreA}, target.more},
		} {
			if got := sorted(target.scratch(c.ins)); !slices.Equal(got, sorted(c.want)) {
				t.Errorf("%s %v Imm=%d: implicit writes %v, want %v", target.name, c.ins.Op, c.ins.Imm, got, c.want)
			}
		}
	}
}
