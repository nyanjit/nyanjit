package target_test

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/backend/target/i386"
	"github.com/moriyoshi/nyanjit/backend/target/loong64"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/backend/target/riscv64"
)

// onesCountCase is one OnesCount encoding: the bytes both assemblers must
// produce and a fragment the text assembler must render.
type onesCountCase struct {
	target string
	w      uint8
	d, s   backend.Register
	want   string // hex
	text   string
}

func le32(words ...uint32) string {
	b := make([]byte, 4*len(words))
	for i, w := range words {
		binary.LittleEndian.PutUint32(b[4*i:], w)
	}
	return hex.EncodeToString(b)
}

// onesCountCases are written from the ISA manuals' field layouts, not from
// the assemblers' code: POPCNT F3 [REX] 0F B8 /r; AArch64 FMOV (general),
// CNT, ADDV; RISC-V Zbb CPOP/CPOPW (OP-IMM, funct12 0x602); Power ISA X-form
// POPCNTD (XO 506) and POPCNTW (XO 378); LoongArch MOVGR2FR.D, VPCNT.D,
// MOVFR2GR.D.
func onesCountCases() []onesCountCase {
	var cases []onesCountCase
	add := func(target string, w uint8, d, s backend.Register, want, text string) {
		cases = append(cases, onesCountCase{target, w, d, s, want, text})
	}
	add("amd64", 64, 0, 3, "f3480fb8c3", "popcnt RAX, RBX")
	add("amd64", 64, 10, 9, "f34d0fb8d1", "popcnt R10, R9")
	add("amd64", 32, 0, 3, "f30fb8c3", "popcnt EAX, EBX")
	add("amd64", 16, 10, 9, "f3450fb8d1", "popcnt R10D, R9D")
	add("amd64", 8, 7, 15, "f3410fb8ff", "popcnt EDI, R15D")
	add("i386", 32, 0, 3, "f30fb8c3", "popcnt EAX, EBX")
	add("i386", 16, 1, 2, "f30fb8ca", "popcnt ECX, EDX")
	add("i386", 8, 7, 6, "f30fb8fe", "popcnt EDI, ESI")
	fmovD, fmovS, cnt, addv, fmovW := uint32(0x9e670000), uint32(0x1e270000), uint32(0x0e205800), uint32(0x0e31b800), uint32(0x1e260000)
	v31 := uint32(31)
	add("arm64", 64, 0, 1, le32(fmovD|1<<5|v31, cnt|v31<<5|v31, addv|v31<<5|v31, fmovW|v31<<5|0), "cnt V31.8B")
	add("arm64", 32, 5, 9, le32(fmovS|9<<5|v31, cnt|v31<<5|v31, addv|v31<<5|v31, fmovW|v31<<5|5), "fmov S31, W9")
	add("arm64", 8, 30, 2, le32(fmovS|2<<5|v31, cnt|v31<<5|v31, addv|v31<<5|v31, fmovW|v31<<5|30), "fmov W30, S31")
	opImm := func(funct12, rs1, funct3, rd, opcode uint32) uint32 {
		return funct12<<20 | rs1<<15 | funct3<<12 | rd<<7 | opcode
	}
	add("riscv64", 64, 10, 11, le32(opImm(0x602, 11, 1, 10, 0x13)), "cpop")
	add("riscv64", 32, 5, 31, le32(opImm(0x602, 31, 1, 5, 0x1b)), "cpopw")
	add("riscv64", 16, 1, 2, le32(opImm(0x602, 2, 1, 1, 0x1b)), "cpopw")
	xForm := func(rs, ra, xo uint32) uint32 { return 31<<26 | rs<<21 | ra<<16 | xo<<1 }
	add("ppc64", 64, 3, 4, le32(xForm(4, 3, 506)), "popcntd")
	add("ppc64", 32, 9, 31, le32(xForm(31, 9, 378)), "popcntw")
	add("ppc64", 8, 0, 14, le32(xForm(14, 0, 378)), "popcntw")
	gr2fr, vpcntd, fr2gr := uint32(0x0114a800), uint32(0x729c2c00), uint32(0x0114b800)
	add("loong64", 64, 4, 5, le32(gr2fr|5<<5, vpcntd, fr2gr|4), "vpcnt.d")
	add("loong64", 16, 12, 30, le32(gr2fr|30<<5, vpcntd, fr2gr|12), "movgr2fr.d")
	return cases
}

type onesCountAssemblers struct {
	byteAsm interface {
		OnesCount(uint8, backend.Register, backend.Register)
	}
	bytes   func() ([]byte, error)
	textAsm interface {
		OnesCount(uint8, backend.Register, backend.Register)
	}
	text func() (string, error)
}

// newOnesCountAssemblers returns both assemblers of target, with the CPU
// extensions OnesCount needs when native is set and the zero profile
// otherwise.
func newOnesCountAssemblers(t *testing.T, target string, native bool) onesCountAssemblers {
	t.Helper()
	profile := func(arch string, extensions ...string) abi.ResolvedCPU {
		if !native {
			extensions = nil
		}
		p, err := (abi.CPUProfile{Extensions: extensions}).Resolved(arch)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	stack := abi.StackPlatform
	switch target {
	case "amd64":
		p := profile("amd64", "popcnt")
		b, x := amd64.NewByteAssembler(stack, 0).WithCPU(p), amd64.NewTextAssembler(stack, 0).WithCPU(p)
		return onesCountAssemblers{b, func() ([]byte, error) { return b.Bytes(), b.Err() }, x, func() (string, error) { return x.Text(), x.Err() }}
	case "i386":
		p := profile("386", "popcnt")
		b, x := i386.NewByteAssembler(stack).WithCPU(p), i386.NewTextAssembler(stack).WithCPU(p)
		return onesCountAssemblers{b, func() ([]byte, error) { return b.Bytes(), b.Err() }, x, func() (string, error) { return x.Text(), x.Err() }}
	case "arm64":
		b, x := arm64.NewByteAssembler(stack, 0), arm64.NewTextAssembler(stack, 0)
		return onesCountAssemblers{b, func() ([]byte, error) { return b.Bytes(), b.Err() }, x, func() (string, error) { return x.Text(), x.Err() }}
	case "riscv64":
		p := profile("riscv64", "zbb")
		b, x := riscv64.NewByteAssembler(stack, 0).WithCPU(p), riscv64.NewTextAssembler(stack, 0)
		x.WithCPU(p)
		return onesCountAssemblers{b, func() ([]byte, error) { return b.Bytes(), b.Err() }, x, func() (string, error) { return x.Text(), x.Err() }}
	case "ppc64":
		b, x := ppc64.NewByteAssembler(), ppc64.NewTextAssembler()
		// The ppc64 assemblers report a recorded error from the next Visit.
		probe := func(visit func(ppc64.Instruction) error) error {
			return visit(ppc64.Instruction{Op: ppc64.Ori, A: 0, B: 0})
		}
		return onesCountAssemblers{b, func() ([]byte, error) {
			code := b.Bytes()
			if err := probe(b.Visit); err != nil {
				return nil, err
			}
			return code, nil
		}, x, func() (string, error) {
			text := x.Text()
			if err := probe(x.Visit); err != nil {
				return "", err
			}
			return text, nil
		}}
	case "loong64":
		b, x := loong64.NewByteAssembler(stack, 0), loong64.NewTextAssembler(stack, 0)
		return onesCountAssemblers{b, func() ([]byte, error) { return b.Bytes(), b.Err() }, x, func() (string, error) { return x.Text(), x.Err() }}
	}
	t.Fatalf("unknown target %s", target)
	return onesCountAssemblers{}
}

// TestOnesCountEncodings encodes each case through both assemblers. With
// ZZONESCOUNT_DUMP set, it also writes "target width hex" lines for an
// independent disassembler.
func TestOnesCountEncodings(t *testing.T) {
	var dump strings.Builder
	for _, c := range onesCountCases() {
		a := newOnesCountAssemblers(t, c.target, true)
		a.byteAsm.OnesCount(c.w, c.d, c.s)
		code, err := a.bytes()
		if err != nil || hex.EncodeToString(code) != c.want {
			t.Errorf("%s OnesCount(%d, %d, %d) = %x, %v; want %s", c.target, c.w, c.d, c.s, code, err, c.want)
		}
		a.textAsm.OnesCount(c.w, c.d, c.s)
		text, err := a.text()
		if err != nil || !strings.Contains(text, c.text) {
			t.Errorf("%s text OnesCount(%d, %d, %d) = %q, %v; want %q", c.target, c.w, c.d, c.s, text, err, c.text)
		}
		if lines := strings.Count(strings.TrimSpace(text), "\n") + 1; c.target != "amd64" && c.target != "i386" && lines != len(c.want)/8 {
			t.Errorf("%s text has %d lines for %d words: %q", c.target, lines, len(c.want)/8, text)
		}
		fmt.Fprintf(&dump, "%s %d %s\n", c.target, c.w, c.want)
	}
	if path := os.Getenv("ZZONESCOUNT_DUMP"); path != "" {
		if err := os.WriteFile(path, []byte(dump.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestOnesCountRejections checks that both assemblers reject a bad width or
// register, and the profile-gated targets the zero profile.
func TestOnesCountRejections(t *testing.T) {
	type bad struct {
		w    uint8
		d, s backend.Register
	}
	for _, target := range []string{"amd64", "i386", "arm64", "riscv64", "ppc64", "loong64"} {
		cases := []bad{{12, 0, 1}, {0, 0, 1}, {64, 0, 40}, {64, 40, 0}, {64, backend.VectorRegister(1), 0}}
		if target == "i386" {
			cases = append(cases, bad{64, 0, 1}, bad{32, 0, 8})
		}
		for _, c := range cases {
			a := newOnesCountAssemblers(t, target, true)
			a.byteAsm.OnesCount(c.w, c.d, c.s)
			if code, err := a.bytes(); err == nil {
				t.Errorf("%s OnesCount(%d, %d, %d) assembled % x", target, c.w, c.d, c.s, code)
			}
			a.textAsm.OnesCount(c.w, c.d, c.s)
			if text, err := a.text(); err == nil {
				t.Errorf("%s text OnesCount(%d, %d, %d) rendered %q", target, c.w, c.d, c.s, text)
			}
		}
		gated := target == "amd64" || target == "i386" || target == "riscv64"
		a := newOnesCountAssemblers(t, target, false)
		a.byteAsm.OnesCount(32, 0, 1)
		_, err := a.bytes()
		a.textAsm.OnesCount(32, 0, 1)
		_, textErr := a.text()
		if gated && (!errors.Is(err, machine.ErrUnsupportedOperation) || !errors.Is(textErr, machine.ErrUnsupportedOperation)) {
			t.Errorf("%s without the extension: %v, %v; want ErrUnsupportedOperation", target, err, textErr)
		}
		if !gated && (err != nil || textErr != nil) {
			t.Errorf("%s with the zero profile: %v, %v", target, err, textErr)
		}
	}
}
