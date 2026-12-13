package compile_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFPLoadClobberReport: an FP register written only by an FP load must
// appear in Report().ClobberedFPRegisters ("the FP registers the code modifies").
func TestFPLoadClobberReport(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, width := range []uint8{32, 64} {
			pb := ir.NewProgramBuilder()
			entry := pb.Entry()
			ptrbits := uint8(64)
			if arch == "386" {
				ptrbits = 32
			}
			ptr := pb.Param(entry, abi.Word{Bits: ptrbits})
			load := ir.OpLoad64
			if width == 32 {
				load = ir.OpLoad32
			}
			x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: ptr, Aligned: width == 32})
			c := pb.Append(entry, ir.Instruction{Op: ir.OpFCompare, Bits: width, A: x, B: x, Imm: uint64(ir.FloatUnordered)})
			pb.Return(entry, c)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Errorf("%s/%d: %v", arch, width, err)
				continue
			}
			if len(u.Report().ClobberedFPRegisters()) == 0 {
				t.Errorf("%s/%d: FP load missing from clobber report", arch, width)
			}
		}
	}
}

func TestIndexedFPLoadClobber(t *testing.T) {
	compile.WithSSAPipeline(t)
	for _, width := range []uint8{32, 64} {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		base := pb.Param(entry, abi.Word{Bits: 64})
		index := pb.Param(entry, abi.Word{Bits: 64})
		addr := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: base, B: index})
		load := ir.OpLoad64
		if width == 32 {
			load = ir.OpLoad32
		}
		x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: addr, Aligned: width == 32})
		pb.Return(entry, pb.Append(entry, ir.Instruction{Op: ir.OpFCompare, Bits: width, A: x, B: x, Imm: uint64(ir.FloatUnordered)}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		u, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64"}, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		reg := "D"
		if width == 32 {
			reg = "S"
		}
		match := regexp.MustCompile(`ldr ` + reg + `([0-9]+), \[X[0-9]+, X[0-9]+\]`).FindStringSubmatch(l)
		if len(match) == 0 || !slices.Contains(u.Report().ClobberedFPRegisters(), "V"+match[1]) {
			t.Errorf("width %d: expected indexed FP load and its clobber, reported %v\n%s", width, u.Report().ClobberedFPRegisters(), l)
		}
	}
}
