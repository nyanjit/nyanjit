package compile

import (
	"slices"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
)

// TestBaselineCallEffectSavesCalleeSaved checks that a C entry whose call's
// effect clobbers a callee-saved register the engine allocates saves and
// restores it: the report does not list it, and on arm64 the listing stores
// and reloads it.
func TestBaselineCallEffectSavesCalleeSaved(t *testing.T) {
	for _, c := range []struct{ arch, reg string }{
		{"arm64", "X19"}, {"amd64", "RBX"}, {"riscv64", "X18"}, {"loong64", "R23"}, {"ppc64le", "R14"},
	} {
		base, err := abi.PreflightCall(abi.CallSpec{Architecture: c.arch, Kind: abi.FunctionCall, ABI: abi.C, ArgumentCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		effect := base.Clone()
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, c.reg)
		b := builder.NewBuilder()
		x := must(b.Param())
		mustDo(b.Return(must(b.CallCWithEffect(must(b.ConstNative(0x1234)), effect, x))))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		f := Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		u, err := lowerUnit(p, TargetSpec{Architecture: c.arch, Tier: TierBaseline}, f)
		if err != nil {
			t.Fatalf("%s: %v", c.arch, err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(u.Report().ClobberedRegisters(), c.reg) {
			t.Errorf("%s: callee-saved %s reported as clobbered: %v\n%s", c.arch, c.reg, u.Report().ClobberedRegisters(), listing)
		}
		if c.arch == "arm64" && (!strings.Contains(listing, "str X19,") || !strings.Contains(listing, "ldr X19,")) {
			t.Errorf("arm64: X19 not saved and restored:\n%s", listing)
		}
	}
}
