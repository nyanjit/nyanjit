//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// compareWidthPatterns are boundary operands: zero, one, minus one, the
// signed minimum and maximum at each width and their neighbours, and sign
// bit patterns. Each is masked to the width under test.
var compareWidthPatterns = []uint64{
	0, 1, 2, ^uint64(0), ^uint64(0) - 1,
	0x7f, 0x80, 0x81, 0xff, 0x7fff, 0x8000, 0x8001, 0xffff,
	0x7fffffff, 0x80000000, 0x80000001, 0xffffffff,
	1<<63 - 1, 1 << 63, 1<<63 + 1, 0x8080808080808080, 0x7f7f7f7f7f7f7f7f,
}

// compareWidthReference is the condition on x and y at width bits: signed
// conditions read them as bits-wide two's complement.
func compareWidthReference(c ir.BranchCondition, bits uint8, x, y uint64) bool {
	sx, sy := int64(x<<(64-bits))>>(64-bits), int64(y<<(64-bits))>>(64-bits)
	switch c {
	case ir.BranchEqual:
		return x == y
	case ir.BranchNotEqual:
		return x != y
	case ir.BranchLess:
		return sx < sy
	case ir.BranchGreaterEqual:
		return sx >= sy
	case ir.BranchLessEqual:
		return sx <= sy
	case ir.BranchGreater:
		return sx > sy
	case ir.BranchBelow:
		return x < y
	case ir.BranchAboveEqual:
		return x >= y
	case ir.BranchBelowEqual:
		return x <= y
	}
	return x > y
}

// TestCompareWidthDifferential runs Builder comparisons of 8-, 16-, 32-,
// 64-bit and native operands under every condition, as a branch, as a
// PredicateValue and against an immediate, at both tiers and through the
// SSA pipeline, on boundary operands, against irinterp and a Go reference.
// Signed comparisons of narrow operands compare native sign extensions,
// which are 32-bit registers on 386 and no-ops for 32-bit operands there.
func TestCompareWidthDifferential(t *testing.T) {
	requireForeign(t)
	type mode struct {
		name string
		tier compile.Tier
		ssa  bool
	}
	modes := []mode{{"baseline", compile.TierBaseline, false}, {"optimized", compile.TierOptimized, false}, {"ssa", compile.TierOptimized, true}}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			if m.ssa {
				compile.WithSSAPipeline(t)
			}
			for _, width := range []uint8{8, 16, 32, 64, ir.NativeWidth} {
				bits := width
				if width == ir.NativeWidth {
					bits = strconv.IntSize
				}
				mask := ^uint64(0) >> (64 - bits)
				param := func(b *n.Builder) n.Value {
					if width == ir.NativeWidth {
						return b.ParamNative()
					}
					return b.ParamBits(width)
				}
				// arg passes x as the parameter's word or words, with the
				// bits above a narrow width set: the entry zero-extends.
				arg := func(x uint64) []uintptr {
					if bits == 64 {
						return execution.Words(x)
					}
					if width != ir.NativeWidth {
						x |= ^mask
					}
					return []uintptr{uintptr(x)}
				}
				for c := ir.BranchEqual; c <= ir.BranchAbove; c++ {
					name := fmt.Sprintf("%d/%d", width, c)
					compile1 := func(form string, build func(b *n.Builder)) (*ir.SealedProgram, *execution.Code) {
						b := n.NewBuilder()
						build(b)
						p, err := b.Finish()
						if err != nil {
							t.Fatalf("%s %s: %v", name, form, err)
						}
						tpl, err := lowerTemplate(p, compile.TargetSpec{Tier: m.tier}, f)
						if err != nil {
							t.Fatalf("%s %s: %v", name, form, err)
						}
						code, err := tpl.Bind(nil)
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { code.Close() })
						return p, code
					}
					check := func(form string, p *ir.SealedProgram, code *execution.Code, want bool, xs ...uint64) {
						t.Helper()
						var words []uintptr
						args := make([]uint64, len(xs))
						for k, x := range xs {
							words = append(words, arg(x)...)
							args[k] = x & mask
						}
						lo, hi, err := code.CallPair(words...)
						if err != nil {
							t.Fatal(err)
						}
						got := execution.Wide(lo, hi) & 0xffffffff
						ref, err := irinterp.Run(p, args, nil)
						if err != nil {
							t.Fatal(err)
						}
						w := uint64(0)
						if want {
							w = 1
						}
						if got != w || ref.Lo != w {
							t.Errorf("%s %s %#x: native %d, interpreter %d, want %d", name, form, xs, got, ref.Lo, w)
						}
					}
					branch, branchCode := compile1("branch", func(b *n.Builder) {
						x, y := param(b), param(b)
						yes := b.NewLabel()
						b.Branch(b.Compare(x, c, y), yes)
						b.Return(b.ConstBits(32, 0))
						b.Bind(yes)
						b.Return(b.ConstBits(32, 1))
					})
					value, valueCode := compile1("value", func(b *n.Builder) {
						x, y := param(b), param(b)
						b.Return(b.PredicateValue(b.Compare(x, c, y), 32))
					})
					for _, x := range compareWidthPatterns {
						for _, y := range compareWidthPatterns {
							want := compareWidthReference(c, bits, x&mask, y&mask)
							check("branch", branch, branchCode, want, x, y)
							check("value", value, valueCode, want, x, y)
						}
					}
					signed := c >= ir.BranchLess && c <= ir.BranchGreater
					for _, k := range compareWidthPatterns {
						imm := int64(k & mask)
						if signed || bits < 64 && imm>>(bits-1) != 0 {
							// The immediate as a bits-wide signed value,
							// which every condition accepts.
							imm = int64(k<<(64-bits)) >> (64 - bits)
						}
						p, code := compile1(fmt.Sprintf("immediate %d", imm), func(b *n.Builder) {
							x := param(b)
							yes := b.NewLabel()
							b.Branch(b.CompareImmediate(x, c, imm), yes)
							b.Return(b.ConstBits(32, 0))
							b.Bind(yes)
							b.Return(b.ConstBits(32, 1))
						})
						for _, x := range compareWidthPatterns {
							check(fmt.Sprintf("immediate %d", imm), p, code, compareWidthReference(c, bits, x&mask, uint64(imm)&mask), x)
						}
					}
				}
			}
		})
	}
}
