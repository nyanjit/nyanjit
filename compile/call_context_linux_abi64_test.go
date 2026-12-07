//go:build linux && (amd64 || arm64 || riscv64)

package compile

import (
	"runtime"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestManagedCEntryCallPreservesEntryABI(t *testing.T) {
	program := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Imm: 1},
		{Op: ir.OpCallGo, Args: []int{1, 0}},
	}, Arity: 1, Result: 2}
	stackBytes := 240
	if runtime.GOARCH == "riscv64" {
		stackBytes = 512
	}
	report, err := lowerReport(program, TargetSpec{}, Func{ABI: abi.C, Context: ContextGoManaged, AssumePointerFree: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: stackBytes}})
	if err != nil {
		t.Fatal(err)
	}
	if report.ABI() != abi.C || !report.GoManaged() || !report.HasFunctionCalls() || report.StackBytes() == 0 {
		t.Fatalf("mixed context report = %+v", report.Snapshot())
	}
	var preserved []string
	if runtime.GOARCH == "amd64" {
		preserved = []string{"RBX", "RBP", "R12", "R13", "R14", "R15"}
	} else if runtime.GOARCH == "arm64" {
		preserved = []string{"X19", "X20", "X21", "X22", "X23", "X24", "X25", "X26", "X27", "X28", "X29"}
	} else {
		preserved = []string{"X8", "X9", "X18", "X19", "X20", "X21", "X22", "X23", "X24", "X25", "X26", "X27"}
	}
	// The entry saves the C-preserved registers, but its split prologue's
	// slow path runs Go code (morestack) before the saves: the report lists
	// those Go code may clobber and keeps the others (g, the frame pointer).
	effect, err := cachedCallEffect(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.Go})
	if err != nil {
		t.Fatal(err)
	}
	if !splitPrologues {
		// Without the slow path the entry preserves them all.
		effect = abi.CallEffect{}
	}
	for _, name := range preserved {
		listed := slices.Contains(report.ClobberedRegisters(), name)
		if listed != slices.Contains(effect.ClobberedRegisters, name) {
			t.Fatalf("preserved %s: reported %t", name, listed)
		}
	}
	for _, name := range []string{"V8", "V15", "F8", "F9", "F18", "F27"} {
		listed := slices.Contains(report.ClobberedFPRegisters(), name)
		if listed != slices.Contains(effect.ClobberedFPRegisters, name) {
			t.Fatalf("saved C ABI FP register %s: reported %t", name, listed)
		}
	}
}

func TestManagedCBridgePreflightUsesGoRegisters(t *testing.T) {
	program := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpConst, Imm: 1},
		{Op: ir.OpConst, Imm: 2},
		{Op: ir.OpCallC, Args: []int{0, 1}},
	}, Result: 2}
	u, err := lowerUnit(program, TargetSpec{}, Func{ABI: abi.C, Context: ContextGoManaged, AssumePointerFree: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := u.RegisterScopes()
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) == 0 {
		t.Fatal("no root scope")
	}
	want := []string{"RAX", "RBX"}
	if runtime.GOARCH == "arm64" {
		want = []string{"X0", "X1"}
	} else if runtime.GOARCH == "riscv64" {
		want = []string{"X10", "X11"}
	}
	for id, register := range want {
		found := false
		for _, use := range scopes[0].FixedUses {
			if use.Value == id && use.Register == register {
				found = true
			}
		}
		if !found {
			t.Fatalf("value %d lacks Go argument register %s: %+v", id, register, scopes[0].FixedUses)
		}
	}
	wantFP := "XMM8"
	if runtime.GOARCH == "arm64" {
		wantFP = "V8"
	} else if runtime.GOARCH == "riscv64" {
		wantFP = "F8"
	}
	foundFP := false
	for _, name := range scopes[0].ClobberedFPRegisters {
		if name == wantFP {
			foundFP = true
		}
	}
	if !foundFP {
		t.Fatalf("managed C bridge preflight lacks %s: %+v", wantFP, scopes[0].ClobberedFPRegisters)
	}
}
