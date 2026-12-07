package compile_test

import (
	"errors"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestErrorWording checks that refusals name what they refuse: compile's
// ErrUnsupported errors do not end with ErrUnsupported's own text, which
// speaks of native execution on the host, and ErrBackendLimit errors name
// the limit; errors.Is still matches the sentinels.
func TestErrorWording(t *testing.T) {
	lower := func(arch string, tier compile.Tier, ssa bool, f compile.Func, build func(b *n.Builder)) error {
		if ssa {
			compile.WithSSAPipeline(t)
		}
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		_, err = lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: tier}, f)
		return err
	}
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}
	goManaged := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: stack}
	foreign := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: stack}
	twoWords := func(b *n.Builder) {
		u := abi.Word{Bits: 64}
		x := b.ParamWord(u)
		b.Results(u, u)
		b.Return(x, b.Add(x, b.Const(1)))
	}
	eightWords := func(b *n.Builder) {
		u := abi.Word{Bits: 64}
		x := b.ParamWord(u)
		words := make([]abi.Word, 8)
		values := make([]n.Value, 8)
		for i := range words {
			words[i], values[i] = u, x
		}
		b.Results(words...)
		b.Return(values...)
	}
	cNative := compile.Func{ABI: abi.C, Stack: stack}
	for _, c := range []struct {
		name, arch string
		f          compile.Func
		build      func(b *n.Builder)
		want       error
		text       string
	}{
		{"Go-ABI eight integer results", "amd64", goManaged, eightWords, mrGateError, mrGateText},
		{"386 C pair result", "386", cNative, twoWords, compile.ErrBackendLimit, "128-bit result"},
		{"ContextForeign pair result", "arm64", foreign, twoWords, compile.ErrBackendLimit, "128-bit result (two result words) in a ContextForeign function"},
		{"hardened riscv64 control flow", "riscv64", compile.Func{ABI: abi.C, Harden: true}, func(b *n.Builder) {
			x := b.Param()
			l := b.NewLabel()
			b.Branch(b.IsZero(x), l)
			b.Return(x)
			b.Bind(l)
			b.Return(b.Const(1))
		}, compile.ErrUnsupported, "hardening control flow on riscv64"},
	} {
		for _, tier := range []struct {
			name string
			tier compile.Tier
			ssa  bool
		}{{"baseline", compile.TierBaseline, false}, {"optimized", compile.TierOptimized, false}, {"ssa", compile.TierOptimized, true}} {
			t.Run(c.name+"/"+c.arch+"/"+tier.name, func(t *testing.T) {
				err := lower(c.arch, tier.tier, tier.ssa, c.f, c.build)
				if !errors.Is(err, c.want) {
					t.Fatalf("err = %v, want %v", err, c.want)
				}
				msg := err.Error()
				if c.want == compile.ErrUnsupported && (strings.Contains(msg, execution.ErrUnsupported.Error()) || !strings.HasSuffix(msg, ": nyanjit: unsupported")) {
					t.Errorf("%q reads as a host refusal", msg)
				}
				if c.want == compile.ErrBackendLimit && (msg == compile.ErrBackendLimit.Error() || !strings.Contains(msg, c.text)) {
					t.Errorf("%q does not name the limit (%q)", msg, c.text)
				}
			})
		}
	}
}
