package compile_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/cryptotest"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// identityTwin builds a program twice: with native parameters widened by
// CastUnsigned(x, 64), and with 64-bit parameters, which need no cast.
type identityTwin struct {
	*nyanjit.Builder
	native bool
}

func (b identityTwin) param() nyanjit.Value {
	if b.native {
		return b.ParamNative()
	}
	return b.ParamBits(64)
}

func (b identityTwin) wide(x nyanjit.Value) nyanjit.Value {
	if b.native {
		return b.CastUnsigned(x, 64)
	}
	return x
}

// identityTwins read the cast in every kind of reader: arithmetic, the
// result, a branch, a later block, a store, a Var, a call argument, and a
// native load result widened.
var identityTwins = []struct {
	name  string
	build func(b identityTwin)
}{
	{"add", func(b identityTwin) { b.Return(b.Add(b.wide(b.param()), b.ConstBits(64, 1))) }},
	{"result", func(b identityTwin) { b.Return(b.wide(b.param())) }},
	{"later-block", func(b identityTwin) {
		x := b.param()
		y := b.wide(x)
		l := b.NewLabel()
		b.Branch(b.IsZero(x), l)
		b.Return(b.Add(y, b.ConstBits(64, 3)))
		b.Bind(l)
		b.Return(b.Load64(x))
	}},
	{"both-live", func(b identityTwin) {
		x := b.param()
		y := b.wide(x)
		b.Return(b.Add(b.Add(y, b.Load64(x)), b.Load64(x)))
	}},
	{"store", func(b identityTwin) {
		x := b.param()
		b.Store64(x, b.wide(x))
		b.Return(b.Load64(x))
	}},
	{"var", func(b identityTwin) {
		y := b.wide(b.param())
		v := b.Var(y)
		top, done := b.NewLabel(), b.NewLabel()
		b.Jump(top)
		b.Bind(top)
		b.Set(v, b.Add(b.Get(v), y))
		b.Branch(b.CompareImmediate(b.Get(v), ir.BranchBelow, 100), top)
		b.Jump(done)
		b.Bind(done)
		b.Return(b.Get(v))
	}},
	{"call", func(b identityTwin) {
		y := b.wide(b.param())
		b.Return(b.Add(b.CallC(b.Symbol("f"), y), y))
	}},
	{"compare", func(b identityTwin) {
		x, z := b.param(), b.param()
		l := b.NewLabel()
		b.Branch(b.Compare(b.wide(x), ir.BranchLess, b.wide(z)), l)
		b.Return(b.ConstBits(64, 0))
		b.Bind(l)
		b.Return(b.ConstBits(64, 1))
	}},
}

// TestNativeIdentityCasts checks that CastUnsigned(native, 64), the only
// way to widen a native value, costs nothing on a 64-bit target: the
// program lowers byte for byte as its twin built with 64-bit values, in
// every reader, at both tiers, through the SSA pipeline, with and without
// hardening, and from a bound Builder.
func TestNativeIdentityCasts(t *testing.T) {
	lower := func(t *testing.T, arch string, tier compile.Tier, ssa, harden, bound bool, build func(identityTwin), native bool) string {
		cryptotest.SetGlobalRandom(t, 1)
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{ABI: abi.C, Harden: harden, Context: compile.ContextForeign, Stack: nativePlatform}
		var unit *compile.Unit
		if bound {
			b := nyanjit.NewBuilderFor(target, f)
			build(identityTwin{b, native})
			unit, err = b.Lower()
		} else {
			b := nyanjit.NewBuilder()
			build(identityTwin{b, native})
			p, ferr := b.Finish()
			if ferr != nil {
				t.Fatal(ferr)
			}
			unit, err = compile.Lower(target, p, f)
		}
		if err != nil {
			return "ERR " + err.Error()
		}
		listing, err := unit.ListingSymbolic()
		if err != nil {
			t.Fatal(err)
		}
		return listing
	}
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, ssa := range []bool{false, true} {
				if ssa && tier == compile.TierBaseline {
					continue
				}
				t.Run(fmt.Sprintf("%s/%d/ssa=%t", arch, tier, ssa), func(t *testing.T) {
					if ssa {
						compile.WithSSAPipeline(t)
					}
					for _, c := range identityTwins {
						for _, harden := range []bool{false, true} {
							for _, bound := range []bool{false, true} {
								got := lower(t, arch, tier, ssa, harden, bound, c.build, true)
								want := lower(t, arch, tier, ssa, harden, bound, c.build, false)
								if got != want {
									t.Errorf("%s harden=%t bound=%t: native\n%s\n64-bit\n%s", c.name, harden, bound, got, want)
								}
							}
						}
					}
				})
			}
		}
	}
}

// TestNative386Compares checks what native widths buy 386 when a program
// is built on a 64-bit host: a signed comparison of 32-bit values is one
// 32-bit CMP, with no register pair, SSE or sign extension; one of 8-bit
// values compares 32-bit sign extensions; a large immediate is compared in
// general registers; and a branch on a spilled checkpoint result reloads it
// with a plain 32-bit load.
func TestNative386Compares(t *testing.T) {
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		if arch != "386" {
			return
		}
		listing := func(build func(b *nyanjit.Builder), f compile.Func) string {
			b := nyanjit.NewBuilder()
			build(b)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			return strings.ToLower(nativeListing(t, target, p, f))
		}
		f := compile.Func{ABI: abi.C, Stack: nativePlatform}
		for _, w := range []uint8{8, 16, 32} {
			for _, c := range []ir.BranchCondition{ir.BranchLess, ir.BranchGreaterEqual, ir.BranchLessEqual, ir.BranchGreater} {
				got := listing(func(b *nyanjit.Builder) {
					x, y := b.ParamBits(w), b.ParamBits(w)
					l := b.NewLabel()
					b.Branch(b.Compare(x, c, y), l)
					b.Return(b.ConstBits(32, 0))
					b.Bind(l)
					b.Return(b.ConstBits(32, 1))
				}, f)
				if strings.Contains(got, "xmm") || strings.Contains(got, "adc") || strings.Contains(got, "sbb") || strings.Count(got, "cmp e") != 1 {
					t.Errorf("tier %d: signed %d-bit compare (%d) is not one 32-bit CMP:\n%s", tier, w, c, got)
				}
			}
		}
		// An immediate beyond a compare's encoding goes to a register: a
		// general one, which the operand's reload into EAX survives (a
		// constant reaches an XMM register through EAX).
		for _, imm := range []int64{100000, -100000} {
			got := listing(func(b *nyanjit.Builder) {
				x := b.ParamBits(32)
				l := b.NewLabel()
				b.Branch(b.CompareImmediate(x, ir.BranchLess, imm), l)
				b.Return(b.ConstBits(32, 0))
				b.Bind(l)
				b.Return(b.ConstBits(32, 1))
			}, f)
			if strings.Contains(got, "xmm") || strings.Count(got, "cmp e") != 1 {
				t.Errorf("tier %d: a compare with immediate %d is not one 32-bit CMP of general registers:\n%s", tier, imm, got)
			}
		}
		got := listing(func(b *nyanjit.Builder) {
			record, value, top, entry := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
			k := b.CastNative(b.Load64(b.ConstNative(0x1000)))
			returned := b.Checkpoint(record, k)
			b.CheckpointStart(record, top, entry, k)
			second := b.NewLabel()
			b.Branch(b.CompareImmediate(returned, ir.BranchNotEqual, 0), second)
			b.Resume(record, value, k)
			b.Bind(second)
			b.Return(returned)
		}, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: nativePlatform})
		if strings.Contains(got, "movsd xmm0, [esp") || strings.Contains(got, "movd eax, xmm0") {
			t.Errorf("tier %d: the checkpoint result is reloaded through SSE:\n%s", tier, got)
		}
	})
}
