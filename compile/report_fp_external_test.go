package compile_test

import (
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/workload"
)

// TestDirectFPReportsWorkloads checks that arm64's direct FP report gives
// the FloatWrites result, in the same order, for every workload.
func TestDirectFPReportsWorkloads(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
	compared := 0
	for _, w := range workload.All() {
		p := w.Build(w.Size)
		report := func() []string {
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("%s: %v", w.Name, err)
			}
			return u.Report().ClobberedFPRegisters()
		}
		direct := report()
		t.Run(w.Name, func(t *testing.T) {
			compile.WithoutDirectFPReports(t)
			if general := report(); !slices.Equal(direct, general) {
				t.Errorf("direct FP report %v, FloatWrites %v", direct, general)
			}
			if len(direct) != 0 {
				compared++
			}
		})
	}
	if compared == 0 {
		t.Fatal("no workload clobbers an FP register")
	}
}
