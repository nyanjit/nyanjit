//go:build darwin && arm64 && !cgo && nyanjit_no_fakecgo && !nyanjit_no_goregister

package compile_test

import (
	"errors"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// TestManagedCBridgesUnsupported checks that on darwin without a cgo
// runtime, whose libSystem call path has no callbacks, a Go-managed C call
// fails with ErrUnsupported at both tiers, when it is lowered or when its
// template is made.
func TestManagedCBridgesUnsupported(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		b := n.NewBuilderFor(target, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
		x := b.ParamNative()
		b.Return(b.CallC(b.ConstNative(0x1000), x))
		u, err := b.Lower()
		if err == nil {
			_, err = u.Template()
		}
		if !errors.Is(err, compile.ErrUnsupported) {
			t.Fatalf("tier %d: a Go-managed C call: %v; want ErrUnsupported", tier, err)
		}
	}
}
