package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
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
