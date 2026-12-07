//go:build go1.27 && !go1.28 && !nyanjit_no_split_prologue

package compile

import (
	"fmt"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// splitWrites are, per target, the registers a Go-managed function's split
// prologue writes before its frame exists: the check's scratch registers,
// morestack's address, the slow path's link moves and the link register its
// call writes. SP and g (absent) are never written.
var splitWrites = map[string]struct {
	written, special, absent []string
}{
	"amd64":   {[]string{"R11"}, nil, []string{"RSP", "R14"}},
	"386":     {[]string{"EAX", "ECX"}, nil, []string{"ESP"}},
	"arm64":   {[]string{"X16", "X17", "X3", "X30"}, nil, []string{"X28"}},
	"riscv64": {[]string{"X6", "X7", "X5", "X1"}, nil, []string{"X2", "X27"}},
	"loong64": {[]string{"R12", "R13", "R31", "R1"}, []string{"FCSR0"}, []string{"R3", "R22"}},
	"ppc64le": {[]string{"R11", "R12", "R5", "R2"}, []string{"CTR", "CR0", "LR"}, []string{"R1", "R30", "R13"}},
}

// TestSplitReportClobbers checks that the Report of a Go-managed leaf, which
// writes no register of its own beyond its result, lists everything its
// split prologue and slow path can change for a caller (what a Go call may
// clobber), at both tiers and in the SSA pipeline,
// for Go and C entries on every target.
func TestSplitReportClobbers(t *testing.T) {
	p := &ir.Program{Arity: 1, Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpConst, Bits: 64, Imm: 1}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 1}}, Result: 2}
	for arch, want := range splitWrites {
		effect, err := cachedCallEffect(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.Go})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name string
			tier Tier
			ssa  bool
		}{{"baseline", TierBaseline, false}, {"optimized", TierOptimized, false}, {"ssa", TierOptimized, true}} {
			for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
				t.Run(fmt.Sprint(arch, "/", c.name, "/", flavor), func(t *testing.T) {
					if c.ssa {
						WithSSAPipeline(t)
					}
					f := Func{ABI: flavor, Context: ContextGoManaged, AssumePointerFree: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
					u, err := lowerUnit(p, TargetSpec{Architecture: arch, Tier: c.tier}, f)
					if err != nil {
						t.Fatal(err)
					}
					r := u.Report()
					gp, special := r.ClobberedRegisters(), r.ClobberedSpecialRegisters()
					for _, name := range want.written {
						if !slices.Contains(gp, name) {
							t.Errorf("%s is missing from %v", name, gp)
						}
					}
					for _, name := range want.special {
						if !slices.Contains(special, name) {
							t.Errorf("%s is missing from %v", name, special)
						}
					}
					for _, name := range want.absent {
						if slices.Contains(gp, name) || slices.Contains(special, name) {
							t.Errorf("%s is listed: %v %v", name, gp, special)
						}
					}
					for _, name := range effect.ClobberedRegisters {
						if !slices.Contains(gp, name) {
							t.Errorf("%s, which morestack may clobber, is missing from %v", name, gp)
						}
					}
					for _, name := range effect.ClobberedSpecialRegisters {
						if !slices.Contains(special, name) {
							t.Errorf("%s is missing from %v", name, special)
						}
					}
					for _, name := range effect.ClobberedFPRegisters {
						if !slices.Contains(r.ClobberedFPRegisters(), name) {
							t.Errorf("%s is missing from %v", name, r.ClobberedFPRegisters())
						}
					}
					if !r.FlagsClobbered() {
						t.Error("the stack check's flags are not reported")
					}
				})
			}
		}
	}
}
