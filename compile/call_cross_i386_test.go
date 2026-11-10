package compile_test

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

func TestCross386CallNativeTarget(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, parameter := range []bool{false, true} {
			for _, control := range []bool{false, true} {
				b := n.NewBuilder()
				var target n.Value
				if parameter {
					target = b.ParamNative()
				} else {
					target = b.ConstNative(0x12345678)
				}
				if control {
					body := b.NewLabel()
					b.Jump(body)
					b.Bind(body)
				}
				b.Return(b.CallC(target, b.ConstBits(32, 7)))
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				u, err := lowerUnit(p, compile.TargetSpec{Architecture: "386", Tier: tier}, compile.Func{
					ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096},
				})
				if err != nil {
					t.Fatalf("tier %d parameter %v control %v: %v", tier, parameter, control, err)
				}
				listing, err := u.Listing()
				if err != nil || !strings.Contains(listing, "call EAX") {
					t.Fatalf("tier %d parameter %v control %v: missing call EAX (%v):\n%s", tier, parameter, control, err, listing)
				}
				if _, err := u.Template(); err != nil && !((runtime.GOOS != "linux" || runtime.GOARCH != "386") && errors.Is(err, compile.ErrUnsupported)) {
					t.Fatalf("tier %d parameter %v control %v: template: %v", tier, parameter, control, err)
				}
			}
		}
	}
}

func TestCross386DirectGoCalleeStillNarrows(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, context := range []compile.Context{compile.ContextGoManaged} {
			b := n.NewBuilder()
			x := b.Param()
			b.Return(b.CallGo(b.ConstNative(0x7000), x))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			u, err := lowerUnit(p, compile.TargetSpec{Architecture: "386", Tier: tier}, compile.Func{ABI: abi.C, Context: context, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatalf("tier %d context %v: %v", tier, context, err)
			}
			if _, err := u.ListingSymbolic(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
