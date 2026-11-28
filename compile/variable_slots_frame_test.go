package compile_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

//go:embed testdata/variable_slots_sib612.json
var variableSlotFrameRepro []byte

func TestVariableSlotsFrameBudget(t *testing.T) {
	for _, promotion := range []bool{true, false} {
		name := "promoted"
		if !promotion {
			name = "homes"
		}
		t.Run(name, func(t *testing.T) {
			if !promotion {
				compile.WithoutVarPromotion(t)
			}
			var source ir.Program
			if err := json.Unmarshal(variableSlotFrameRepro, &source); err != nil {
				t.Fatal(err)
			}
			p, err := ir.Seal(&source)
			if err != nil {
				t.Fatal(err)
			}
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: compile.TierOptimized})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 128}})
			if err != nil {
				t.Fatal(err)
			}
			if bytes := u.Report().Snapshot().StackBytes; bytes > 128 {
				t.Fatalf("frame grew past the 128-byte budget: %d", bytes)
			}
		})
	}
}

//go:embed testdata/variable_slots_managed_feat.json
var variableSlotManagedFeat []byte

//go:embed testdata/variable_slots_managed_featflat.json
var variableSlotManagedFlat []byte

func TestVariableSlotsManagedFrame(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has sibling Var slot sharing (TODO.md)
	for _, c := range []struct {
		source    []byte
		arch      string
		flavor    abi.Flavor
		promotion bool
		max       int
	}{
		{variableSlotManagedFeat, "riscv64", abi.Go, false, 144},
		{variableSlotManagedFeat, "riscv64", abi.C, false, 336},
		{variableSlotManagedFeat, "loong64", abi.C, false, 336},
		{variableSlotManagedFeat, "riscv64", abi.C, true, 320},
		{variableSlotManagedFlat, "ppc64le", abi.Go, false, 176},
		{variableSlotManagedFlat, "ppc64le", abi.C, false, 656},
	} {
		t.Run(fmt.Sprintf("%s/%v/promotion=%v", c.arch, c.flavor, c.promotion), func(t *testing.T) {
			if !c.promotion {
				compile.WithoutVarPromotion(t)
			}
			var source ir.Program
			if err := json.Unmarshal(c.source, &source); err != nil {
				t.Fatal(err)
			}
			p, err := ir.Seal(&source)
			if err != nil {
				t.Fatal(err)
			}
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: compile.TierOptimized})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: c.flavor, Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}, AssumePointerFree: true})
			if err != nil {
				t.Fatal(err)
			}
			if bytes := u.Report().Snapshot().StackBytes; bytes > c.max {
				t.Fatalf("managed call frame grew: got %d, maximum %d", bytes, c.max)
			}
		})
	}
}
