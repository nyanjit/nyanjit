package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// TestLeafTailFault lowers, for arm64 at both tiers and in both C contexts,
// a binary translator's block: a guarded load, a tail call to a target
// loaded from a table with the loaded value plus one as an argument, and a
// handler that reads the fault address and tail-calls a fixed exit. Without
// calls or slots it needs no frame: the handler takes the fault address
// from the carrier X16 (faultCarrierDirect), the indirect tail branches
// through the target's own register, and the argument is computed in place.
func TestLeafTailFault(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, ctx := range []compile.Context{compile.ContextForeign, compile.ContextExternal} {
			b := n.NewBuilder()
			cpu, mem, g := b.ParamNative(), b.ParamNative(), b.Param()
			h := b.NewLabel()
			v := b.Load64(b.Add(mem, b.CastNative(b.Add(g, b.Const(8)))))
			b.OnFault(h)
			target := b.Load64(b.Add(cpu, b.ConstNative(344)))
			b.TailCallC(target, b.CastUnsigned(cpu, 64), b.CastUnsigned(mem, 64), b.Add(v, b.Const(1)))
			b.Bind(h)
			address := b.FaultAddress()
			b.TailCallC(b.ConstNative(0x7b2660), b.CastUnsigned(cpu, 64), b.CastUnsigned(address, 64), g)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			target2, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target2, p, compile.Func{ABI: abi.C, Context: ctx, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 2048}})
			if err != nil {
				t.Fatal(err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			table, err := u.FaultTable()
			if err != nil || len(table.Entries) != 1 {
				t.Fatalf("fault table %+v, %v", table, err)
			}
			switch {
			case u.Report().StackBytes() != 0 || strings.Contains(l, "X29") || strings.Contains(l, "SP"):
				t.Errorf("tier %v context %v: a frame or a stack access:\n%s", tier, ctx, l)
			case !strings.Contains(l, "mov X1, X16"):
				t.Errorf("tier %v context %v: the handler does not take the fault address from X16:\n%s", tier, ctx, l)
			case !regexp.MustCompile(`br X([0-9]|1[0-5])\n`).MatchString(l):
				t.Errorf("tier %v context %v: the indirect tail goes through X16:\n%s", tier, ctx, l)
			case !regexp.MustCompile(`add X2, X\d+, #1\n`).MatchString(l):
				t.Errorf("tier %v context %v: the argument is not computed in X2:\n%s", tier, ctx, l)
			}
		}
	}
}
