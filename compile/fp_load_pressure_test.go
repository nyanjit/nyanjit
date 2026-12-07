package compile_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestFPLoadPressureClobbers keeps many FP loads live, so the loads write
// several FP registers that the report must list.
func TestFPLoadPressureClobbers(t *testing.T) {
	for _, arch := range []string{"arm64", "loong64", "riscv64", "ppc64le", "amd64", "386"} {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		ptrbits := uint8(64)
		if arch == "386" {
			ptrbits = 32
		}
		ptr := pb.Param(entry, abi.Word{Bits: ptrbits})
		var xs []int
		for i := 0; i < 28; i++ {
			c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: ptrbits, Imm: uint64(8 * i)})
			a := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: ptrbits, A: ptr, B: c})
			xs = append(xs, pb.Append(entry, ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: a}))
		}
		acc := xs[len(xs)-1]
		for i := len(xs) - 2; i >= 0; i-- {
			acc = pb.Append(entry, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: acc, B: xs[i]})
			acc = pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: acc, B: xs[i]})
		}
		pb.Append(entry, ir.Instruction{Op: ir.OpStore64, Bits: 64, A: ptr, B: acc})
		pb.Return(entry, acc)
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Errorf("%s tier %d: %v", arch, tier, err)
				continue
			}
			l, _ := u.Listing()
			reported := u.Report().ClobberedFPRegisters()
			if len(reported) < 2 {
				t.Errorf("%s: pressure report has only %v", arch, reported)
			}
			if arch == "arm64" {
				loads := regexp.MustCompile(`ldr D([0-9]+),`).FindAllStringSubmatch(l, -1)
				for _, load := range loads {
					// D8-D15 are callee-saved: a load into one is reported, or
					// the function saves the register and restores it.
					name := "V" + load[1]
					if n, _ := strconv.Atoi(load[1]); n >= 8 && n <= 15 && regexp.MustCompile(`(str|stp) [^\n]*\bD`+load[1]+`\b`).MatchString(l) {
						continue
					}
					if !slices.Contains(reported, name) {
						t.Errorf("%s load is missing from %s", name, strings.Join(reported, ","))
					}
				}
				if len(loads) < 8 {
					t.Errorf("pressure case produced only %d FP loads", len(loads))
				}
			}
		}
	}
}
