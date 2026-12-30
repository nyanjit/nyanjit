package compile

import (
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// TestBaselineCallPlans checks the engine's call plans (callPlan) against
// what they stand for, on every baseline target: the effect is
// baselineCall's, the clobber mask and argument registers are its register
// names in the architecture's numbers, and a plan found again, after other
// signatures have replaced some, is the same.
func TestBaselineCallPlans(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64", "ebpf"} {
		target, err := NewTarget(TargetSpec{Architecture: arch, Tier: TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		e, err := newBaselineEngine(target.resolved(), Func{ABI: abi.C, Context: ContextExternal})
		if err != nil {
			t.Fatal(err)
		}
		for round := 0; round < 2; round++ {
			for _, kind := range []abi.CallKind{abi.FunctionCall, abi.SystemCall} {
				for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
					for count := 0; count <= 18; count++ {
						for _, floats := range []floatPassing{0, 1, 5} {
							want, wantErr := baselineCall(arch, kind, flavor, count, floats)
							effect, plan, err := e.callPlan(kind, flavor, count, floats)
							if (err == nil) != (wantErr == nil) {
								t.Fatalf("%s %v %v %d %#x: error %v, want %v", arch, kind, flavor, count, floats, err, wantErr)
							}
							if err != nil {
								if plan != nil {
									t.Errorf("%s %v %v %d %#x: plan with error %v", arch, kind, flavor, count, floats, err)
								}
								continue
							}
							if !slices.Equal(effect.ArgumentRegisters, want.ArgumentRegisters) || !slices.Equal(effect.ClobberedRegisters, want.ClobberedRegisters) || !slices.Equal(effect.ClobberedFPRegisters, want.ClobberedFPRegisters) {
								t.Fatalf("%s %v %v %d %#x: effect %+v, want %+v", arch, kind, flavor, count, floats, effect, want)
							}
							if (plan == nil) != (count > 16) {
								t.Fatalf("%s %v %v %d %#x: plan %v", arch, kind, flavor, count, floats, plan != nil)
							}
							if plan == nil {
								continue
							}
							clobbers := uint64(0)
							for _, list := range [2][]string{want.ClobberedRegisters, want.ClobberedFPRegisters} {
								for _, name := range list {
									if reg, ok := e.arch.register(name); ok {
										clobbers |= regBit(reg)
									}
								}
							}
							if plan.clobbers != clobbers {
								t.Errorf("%s %v %v %d %#x: clobbers %#x, want %#x", arch, kind, flavor, count, floats, plan.clobbers, clobbers)
							}
							argsOK := len(want.ArgumentRegisters) <= len(plan.args)
							for k, name := range want.ArgumentRegisters {
								reg, ok := e.arch.register(name)
								if !argsOK || !ok {
									argsOK = false
									break
								}
								if plan.args[k] != reg {
									t.Errorf("%s %v %v %d %#x: argument %d is %d, want %d (%s)", arch, kind, flavor, count, floats, k, plan.args[k], reg, name)
								}
							}
							if plan.argsOK != argsOK {
								t.Errorf("%s %v %v %d %#x: argsOK %v, want %v", arch, kind, flavor, count, floats, plan.argsOK, argsOK)
							}
						}
					}
				}
			}
		}
		e.recycle()
	}
}
