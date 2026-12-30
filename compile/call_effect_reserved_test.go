//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// effectReserved are, per target, the registers a call's effect may not
// clobber in any context: the stack, thread and global pointers, g, the
// frame pointer and the registers lowering reserves.
var effectReserved = map[string][]string{
	"amd64":   {"RSP", "RBP", "R14"},
	"386":     {"ESP", "EBP"},
	"arm64":   {"SP", "X28", "X29"},
	"riscv64": {"X2", "X3", "X4", "X8", "X9", "X27"},
	"loong64": {"R3", "R2", "R22", "R23", "R29", "R30"},
	"ppc64le": {"R1", "R13", "R29", "R30", "R31"},
}

// TestCallEffectReservedClobbers lowers, for every target, in every context
// that makes C calls and at both tiers and through the SSA pipeline, a
// call whose effect clobbers a register of effectReserved: Lower returns
// ErrInvalidFunction naming it. An ordinary preserved register in the same
// place lowers, and the function saves it (TestCallEffectSavedRegisters
// runs those).
func TestCallEffectReservedClobbers(t *testing.T) {
	ordinary := map[string]string{"amd64": "RBX", "386": "EBX", "arm64": "X19", "riscv64": "X18", "loong64": "R24", "ppc64le": "R14"}
	contexts := []struct {
		name string
		f    compile.Func
	}{
		{"foreign", compile.Func{ABI: abi.C, Context: compile.ContextForeign}},
		{"external", compile.Func{ABI: abi.C, Context: compile.ContextExternal}},
		{"external-go", compile.Func{ABI: abi.Go, Context: compile.ContextExternal}},
		{"managed-c", compile.Func{ABI: abi.C, Context: compile.ContextGoManaged, AssumePointerFree: true}},
		{"managed-go", compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true}},
	}
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		signature := abi.Signature{Params: []abi.Word{{Bits: abi.NativeWidth}}, Results: []abi.Word{{Bits: abi.NativeWidth}}}
		base, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: signature})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range contexts {
			for _, name := range append(slices.Clone(effectReserved[arch]), ordinary[arch]) {
				effect := base.Clone()
				effect.ClobberedRegisters = append(effect.ClobberedRegisters, name)
				refused := slices.Contains(effectReserved[arch], name)
				t.Run(fmt.Sprintf("%s/%s/%s", arch, c.name, name), func(t *testing.T) {
					signedTiers(t, func(t *testing.T, tier compile.Tier) {
						target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
						if err != nil {
							t.Fatal(err)
						}
						f := c.f
						f.Stack = compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}
						b := n.NewBuilderFor(target, f)
						p := b.ParamNative()
						b.Return(b.Add(b.CallWithEffect(b.ConstNative(0x1000), effect, p)[0], b.ConstNative(10)))
						_, err = b.Lower()
						switch {
						case refused:
							if !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(fmt.Sprint(err), "clobbers "+name+" (") {
								t.Errorf("Lower: %v; want ErrInvalidFunction naming %s", err, name)
							}
						case err != nil:
							t.Errorf("Lower: %v", err)
						}
					})
				})
			}
		}
	}
}
