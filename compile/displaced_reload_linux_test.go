//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestReloadDifferential runs the programs of TestBaselineReloadListing at
// both tiers on the host against irinterp, with the word at p+16 zero and
// not (the join's two paths): the result must match, so that a dropped read
// never returns a stale register and a kept one the memory's value.
func TestReloadDifferential(t *testing.T) {
	requireForeign(t)
	programs := map[string]*ir.SealedProgram{"fault": reloadFaultProgram()}
	for _, kind := range reloadKinds {
		programs[kind] = reloadProgram(kind)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for name, p := range programs {
			f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("tier%d/%s: lower: %v", tier, name, err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatalf("tier%d/%s: %v", tier, name, err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatalf("tier%d/%s: %v", tier, name, err)
			}
			for _, cond := range []uint64{0, 1} {
				mem := make([]uint64, 8)
				for i := range mem {
					mem[i] = 0x0123456789abcdef * uint64(i+3)
				}
				mem[2] = cond
				var pin runtime.Pinner
				pin.Pin(&mem[0])
				at := uintptr(unsafe.Pointer(&mem[0]))
				want, err := irinterp.Run(p, []uint64{uint64(at)}, nil)
				if err != nil {
					t.Fatalf("tier%d/%s: irinterp: %v", tier, name, err)
				}
				lo, hi, err := code.CallPair(at)
				pin.Unpin()
				if err != nil {
					t.Fatalf("tier%d/%s: call: %v", tier, name, err)
				}
				if !want.Matches(resultWord(lo, hi), 0) {
					t.Errorf("tier%d/%s/cond=%d: result %#x, irinterp %v", tier, name, cond, resultWord(lo, hi), want)
				}
			}
			code.Close()
		}
	}
}
