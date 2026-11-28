package compile_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// A native population count works in an FP/vector temporary on arm64 (V31)
// and loong64 (F0). Both tiers must list it in ClobberedFPRegisters, and no
// other target or inline profile may list any. The 386 baseline is compared
// only with what it always reports: its expansions may use XMM0-XMM2 (and a
// 64-bit value XMM3) for every operation.
func TestOnesCountFPClobbersAgreeAcrossTiers(t *testing.T) {
	profiles := []struct {
		arch, cpu string
		want      []string
	}{
		{"arm64", "", []string{"V31"}},
		{"arm64", "armv8.0-a+lse", []string{"V31"}},
		{"loong64", "la64v1.0+lsx", []string{"F0"}},
		{"loong64", "la64v1.0", nil},
		{"amd64", "x86-64-v1", nil},
		{"amd64", "x86-64-v3", nil},
		{"386", "i686", nil},
		{"386", "i686+popcnt", nil},
		{"riscv64", "rv64gc", nil},
		{"riscv64", "rv64gc+zbb", nil},
		{"ppc64le", "power8", nil},
		{"ppc64le", "power10", nil},
	}
	funcs := []compile.Func{
		{ABI: abi.C, Context: compile.ContextExternal},
		{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}},
		{ABI: abi.Go, Context: compile.ContextExternal},
	}
	for _, p := range profiles {
		for _, w := range []uint8{8, 16, 32, 64} {
			program, err := ir.Seal(&ir.Program{Arity: 1, Result: 1, Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: w}, {Op: ir.OpOnesCount, Bits: w, A: 0}}})
			if err != nil {
				t.Fatal(err)
			}
			for k, f := range funcs {
				var got [2][]string
				for tier := range 2 {
					spec := compile.TargetSpec{Architecture: p.arch, Tier: compile.Tier(tier)}
					if p.cpu != "" {
						parts := strings.Split(p.cpu, "+")
						spec.CPU = abi.CPUProfile{Level: parts[0], Extensions: parts[1:]}
					}
					target, err := compile.NewTarget(spec)
					if err != nil {
						t.Fatal(err)
					}
					unit, err := compile.Lower(target, program, f)
					if err != nil {
						t.Fatalf("%s %s w%d func%d tier%d: %v", p.arch, p.cpu, w, k, tier, err)
					}
					got[tier] = slices.Sorted(slices.Values(unit.Report().ClobberedFPRegisters()))
				}
				where := fmt.Sprintf("%s %s w%d func%d", p.arch, p.cpu, w, k)
				if p.arch == "386" {
					// The baseline engine reports its XMM0-XMM3 scratch for
					// every 386 operation: more than it writes, never less.
					for tier := range got {
						got[tier] = slices.DeleteFunc(got[tier], func(r string) bool { return r == "XMM0" || r == "XMM1" || r == "XMM2" || r == "XMM3" })
					}
				}
				if !slices.Equal(got[0], got[1]) {
					t.Errorf("%s: optimized tier reports %v, baseline %v", where, got[0], got[1])
				}
				if !slices.Equal(got[0], p.want) {
					t.Errorf("%s: optimized tier reports %v, want %v", where, got[0], p.want)
				}
			}
		}
	}
}
