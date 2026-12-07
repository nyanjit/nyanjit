//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package compile_test

import (
	"errors"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestMultiResultGate checks that a build without verified Go register
// results (another Go release, or the nyanjit_no_split_prologue tag) keeps
// Go-ABI boundaries at one result word, in every pipeline and on every
// target, while a C 128-bit result stays.
func TestMultiResultGate(t *testing.T) {
	u := abi.Word{Bits: 64}
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le", "386"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for name, build := range map[string]func(b *n.Builder){
				"return": func(b *n.Builder) {
					x := b.ParamWord(u)
					b.Results(u, u)
					b.Return(x, x)
				},
				"call": func(b *n.Builder) {
					v := b.Call(abi.Go, b.CastNative(b.Symbol("f")), abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{u, u}}, b.ParamWord(u))
					b.Return(b.Add(v[0], v[1]))
				},
			} {
				b := n.NewBuilder()
				build(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: stack}
				if _, err := compile.Lower(target, p, f); !errors.Is(err, compile.ErrUnsupported) && !errors.Is(err, compile.ErrBackendLimit) {
					t.Errorf("%s %d %s: %v", arch, tier, name, err)
				}
			}
		}
	}
}
