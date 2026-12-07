//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
)

// signedManaged runs body for the Go-managed C and Go entries at both tiers,
// through the engine and then through the SSA pipeline, as bridgeRun does.
func signedManaged(t *testing.T, body func(t *testing.T, f compile.Func)) {
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	run := func(t *testing.T) {
		for name, f := range managedFuncs() {
			if runtime.GOARCH == "ppc64le" && name == "C" && !compile.SplitPrologues {
				continue // the managed C frame exceeds the managed-frame limit
			}
			t.Run(name, func(t *testing.T) { body(t, f) })
		}
	}
	t.Run("engine", run)
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		run(t)
	})
}

// TestSignedManagedCArguments checks the argument words a C callee
// receives through the managed C gateway: the extension happens before the
// gateway, which passes words as they are.
func TestSignedManagedCArguments(t *testing.T) {
	arch := runtime.GOARCH
	signedManaged(t, func(t *testing.T, f compile.Func) {
		for p, pattern := range signedPatterns {
			for k := range 3 {
				raw := signedStub(t, fmt.Sprintf("raw%d", k))
				codes, _ := managedTiers(t, f, rawCall(raw, pattern, func(b *n.Builder, target n.Value, sig abi.Signature, args ...n.Value) []n.Value {
					return b.Call(abi.C, target, sig, args...)
				}))
				for tier, code := range codes {
					if code == nil {
						continue
					}
					for i, x := range signedValues {
						y, z := signedValues[(i+3)%len(signedValues)], signedValues[(i+8)%len(signedValues)]
						in := [3]uint64{x, y, z}
						want := signedArgumentWord(arch, pattern[k].Kind, pattern[k].Bits, in[k])
						if got := callWide(t, code, x, y, z); got != want {
							t.Errorf("tier %d pattern %d argument %d (%+v): x, y, z = %#x, %#x, %#x: callee got %#x, want %#x", tier, p, k, pattern[k], x, y, z, got, want)
						}
					}
					code.Close()
				}
			}
		}
	})
}

// TestSignedAreaBridgeArguments checks the same through the area bridge: a
// C call that also passes a stack address copies the area for the callee,
// and passes its WordSigned arguments extended.
func TestSignedAreaBridgeArguments(t *testing.T) {
	arch := runtime.GOARCH
	bridged := 0
	compile.SetAreaBridgeHook(t, func(event int, buffer []byte) {
		if event == compile.AreaFresh || event == compile.AreaPooled {
			bridged++
		}
	})
	signed := func(w uint8) abi.Word { return abi.Word{Kind: abi.WordSigned, Bits: w} }
	sig := abi.Signature{Params: []abi.Word{{Bits: builder.NativeBits}, signed(8), signed(16)}, Results: []abi.Word{{Bits: 64}}}
	signedManaged(t, func(t *testing.T, f compile.Func) {
		for k := 1; k < 3; k++ {
			raw := signedStub(t, fmt.Sprintf("raw%d", k))
			codes, _ := managedTiers(t, f, func(b *n.Builder) {
				x, y := b.Param(), b.Param()
				area := n.StackData[[2]uint64](b)
				area.At("[0]").Store(x)
				r := b.Call(abi.C, b.ConstNative(raw), sig, area.Addr(), b.CastUnsigned(x, 8), b.CastUnsigned(y, 16))[0]
				b.Return(b.Add(r, b.Sub(area.At("[0]").Load(), x)))
			})
			for tier, code := range codes {
				if code == nil {
					continue
				}
				for i, x := range signedValues {
					y := signedValues[(i+4)%len(signedValues)]
					in := [3]uint64{0, x, y}
					want := signedArgumentWord(arch, abi.WordSigned, sig.Params[k].Bits, in[k])
					before := bridged
					if got := callWide(t, code, x, y); got != want {
						t.Errorf("tier %d argument %d: x, y = %#x, %#x: callee got %#x, want %#x", tier, k, x, y, got, want)
					}
					if bridged == before {
						t.Fatalf("tier %d: the call did not take the area bridge", tier)
					}
				}
				code.Close()
			}
		}
	})
}
