package compile_test

import (
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestZeroExtendedNarrowRun checks the promise at both tiers: callees
// compiled with Func.ZeroExtendedNarrow compute right from zero-extended
// arguments and leave their 32-bit result zero-extended; a caller whose
// CallEffect promises gets the right results from them; and garbage above
// a 32-bit argument, which breaks the promise, is the only way to change a
// promised callee's result: the same callee compiled without the promise
// extends it away.
func TestZeroExtendedNarrowRun(t *testing.T) {
	requireForeign(t)
	if runtime.GOARCH == "386" {
		t.Skip("386 extends no 32-bit parameter")
	}
	words := []uint64{0, 1, 7, 0x7fffffff, 0x80000000, 0xfffffffe, 0xffffffff}
	model := func(wide bool, a, b uint32) uint64 {
		if wide {
			return uint64(a) + uint64(b)
		}
		return uint64(a*b + 7)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		var callees [2]*execution.Code
		var addresses [2]uint64
		broken := false
		for k, wide := range []bool{false, true} {
			p, err := zeroExtendedCallee(wide)
			if err != nil {
				t.Fatal(err)
			}
			for _, promised := range []bool{true, false} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, ZeroExtendedNarrow: promised})
				if err != nil {
					t.Fatal(err)
				}
				for _, a := range words {
					for _, b := range words {
						want := model(wide, uint32(a), uint32(b))
						got, err := code.Call(execution.Words(a, b)...)
						if err != nil || uint64(got) != want {
							t.Errorf("tier %v wide %v promised %v f(%#x, %#x) = %#x, %v; want %#x", tier, wide, promised, a, b, got, err, want)
						}
						// Garbage above the low word.
						dirty, err := code.Call(execution.Words(a|0xdead_0000_0000_0000, b|0x1_0000_0000)...)
						if err != nil {
							t.Fatal(err)
						}
						switch {
						case !promised && uint64(dirty) != want:
							t.Errorf("tier %v wide %v unpromised f(dirty %#x, dirty %#x) = %#x, want %#x", tier, wide, a, b, dirty, want)
						case promised && uint64(dirty) != want:
							broken = true
						}
					}
				}
				if promised {
					callees[k] = code
					entry, err := code.EntryAddress()
					if err != nil {
						t.Fatal(err)
					}
					addresses[k] = uint64(entry)
				} else {
					code.Close()
				}
			}
		}
		if (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64") && !broken {
			t.Errorf("tier %v: garbage upper bits never changed a promised callee's result", tier)
		}
		for _, promised := range []bool{true, false} {
			p, err := zeroExtendedCaller("", addresses[1], addresses[0], promised)
			if err != nil {
				t.Fatal(err)
			}
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			tp, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			caller, err := tp.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range words {
				for _, y := range words {
					// The caller narrows x and y itself: dirty them.
					got, err := caller.Call(execution.Words(x|0xbeef_0000_0000, y|0x8000_0000_0000_0000)...)
					want := model(true, uint32(x), uint32(y)) + model(false, uint32(x), uint32(y))
					if err != nil || uint64(got) != want {
						t.Errorf("tier %v caller promised %v (%#x, %#x) = %#x, %v; want %#x", tier, promised, x, y, got, err, want)
					}
				}
			}
			caller.Close()
		}
		for _, c := range callees {
			c.Close()
		}
	}
}
