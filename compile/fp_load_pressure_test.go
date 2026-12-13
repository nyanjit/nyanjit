package compile_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFPLoadPressureClobbers keeps many FP loads live, so the loads write
// several FP registers that the report must list.
func TestFPLoadPressureClobbers(t *testing.T) {
	checkFPLoadPressure(t, false)
}

func TestSSAFPLoadPressureClobbers(t *testing.T) {
	compile.WithSSAPipeline(t)
	checkFPLoadPressure(t, true)
}

func checkFPLoadPressure(t *testing.T, ssa bool) {
	t.Helper()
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
			if ssa && tier == compile.TierBaseline {
				continue
			}
			tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Errorf("%s tier %d: %v", arch, tier, err)
				continue
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			reported := u.Report().ClobberedFPRegisters()
			if len(reported) < 2 {
				t.Errorf("%s: pressure report has only %v", arch, reported)
			}
			// Outside arm64 the shared engine may load through GP registers.
			if !ssa && arch != "arm64" {
				continue
			}
			pattern, prefix := `ldr D([0-9]+),`, "V"
			switch arch {
			case "loong64":
				pattern, prefix = `fld\.d f([0-9]+),`, "F"
			case "riscv64":
				pattern, prefix = `fld f([0-9]+),`, "F"
			case "ppc64le":
				pattern, prefix = `lfd f([0-9]+),`, "F"
			case "amd64", "386":
				pattern, prefix = `movsd xmm([0-9]+), qword ptr \[`, "XMM"
			}
			loads := regexp.MustCompile(pattern).FindAllStringSubmatch(l, -1)
			for _, load := range loads {
				// D8-D15 are callee-saved: a load into one is reported, or
				// the function saves the register and restores it.
				name := prefix + load[1]
				if n, _ := strconv.Atoi(load[1]); arch == "arm64" && n >= 8 && n <= 15 && regexp.MustCompile(`(str|stp) [^\n]*\bD`+load[1]+`\b`).MatchString(l) {
					continue
				}
				if !slices.Contains(reported, name) {
					t.Errorf("%s: %s load is missing from %s", arch, name, strings.Join(reported, ","))
				}
			}
			if len(loads) < 8 {
				t.Errorf("%s: pressure case produced only %d FP loads", arch, len(loads))
			}
		}
	}
}
