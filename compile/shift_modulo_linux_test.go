//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// maskedShift is a shift whose count is masked, the shape
// moduloCount recognizes.
type maskedShift struct {
	op    string // "shl", "shr" or "sar"
	width uint8
	mask  uint64
	// countBits is the width of the count parameter and its mask; a count
	// narrower than width is zero-extended to it.
	countBits uint8
	// shared also returns the masked count, so the And stays live.
	shared bool
}

func (m maskedShift) String() string {
	return fmt.Sprintf("%s%d&%#x/%d shared=%v", m.op, m.width, m.mask, m.countBits, m.shared)
}

func (m maskedShift) build(b *nyanjit.Builder) {
	v, n := b.ParamBits(m.width), b.ParamBits(m.countBits)
	count := b.And(n, b.ConstBits(m.countBits, m.mask))
	wide := count
	if m.countBits != m.width {
		wide = b.CastUnsigned(count, m.width)
	}
	var r nyanjit.Value
	switch m.op {
	case "shl":
		r = b.ShiftLeftBy(v, wide)
	case "shr":
		r = b.ShiftRightBy(v, wide)
	default:
		r = b.ShiftRightArithmeticBy(v, wide)
	}
	if m.shared {
		r = b.Xor(r, wide)
	}
	if m.width < 64 {
		// Widening trusts the register image, so it shows stray upper bits.
		r = b.CastUnsigned(r, 64)
	}
	b.Return(r)
}

// want is the IR result: counts of the width or more saturate.
func (m maskedShift) want(v, n uint64) uint64 {
	w := uint64(m.width)
	all := ^uint64(0) >> (64 - w)
	v &= all
	c := n & m.mask & (^uint64(0) >> (64 - uint64(m.countBits)))
	var r uint64
	switch m.op {
	case "shl":
		if c < w {
			r = v << c & all
		}
	case "shr":
		if c < w {
			r = v >> c
		}
	default:
		s := int64(v<<(64-w)) >> (64 - w)
		r = uint64(s>>min(c, w-1)) & all
	}
	if m.shared {
		r ^= c
	}
	return r
}

func maskedShifts() []maskedShift {
	var out []maskedShift
	for _, op := range []string{"shl", "shr", "sar"} {
		for _, w := range []uint8{8, 16, 32, 64} {
			for _, mask := range []uint64{uint64(w) - 1, uint64(w)/2 - 1, 0, 2*uint64(w) - 1} {
				for _, countBits := range []uint8{w, 32} {
					for _, shared := range []bool{false, true} {
						out = append(out, maskedShift{op, w, mask, countBits, shared})
					}
				}
			}
		}
	}
	return out
}

func callShiftWords(code *execution.Code, result uint8, args [][2]uint64) (uint64, error) {
	var words []any
	for _, a := range args {
		if a[1] == 64 {
			words = append(words, a[0])
		} else {
			words = append(words, uintptr(a[0]))
		}
	}
	lo, hi, err := code.CallPair(execution.Words(words...)...)
	if result == 64 {
		return execution.Wide(lo, hi), err
	}
	return uint64(lo) & (1<<result - 1), err
}

// TestMaskedShiftCounts runs shifts by masked counts against the IR's
// saturating semantics on both tiers: masks below the width take the
// modulo shift (with the And skipped for width-1 at 32 and 64 bits), wider
// masks keep the saturation.
func TestMaskedShiftCounts(t *testing.T) {
	values := []uint64{1, 0x80, 0x8000_0001, 0xdead_beef_cafe_f00d, ^uint64(0), 0x7f}
	var counts []uint64
	for n := uint64(0); n < 140; n++ {
		counts = append(counts, n)
	}
	counts = append(counts, 1<<31|3, 1<<40|5, ^uint64(0))
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, m := range maskedShifts() {
			b := nyanjit.NewBuilder()
			m.build(b)
			p, err := testFinishRaw(b)
			if err != nil {
				t.Fatal(m, err)
			}
			code, err := nyanjit.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(m, err)
			}
			for _, v := range values {
				for _, n := range counts {
					got, err := callShiftWords(code, 64, [][2]uint64{{v & (^uint64(0) >> (64 - m.width)), uint64(m.width)}, {n & (^uint64(0) >> (64 - m.countBits)), uint64(m.countBits)}})
					if err != nil {
						t.Fatal(err)
					}
					if want := m.want(v, n); got != want {
						t.Errorf("tier %v %v (%#x, %d): %#x, want %#x", tier, m, v, n, got, want)
					}
				}
			}
			code.Close()
		}
	}
}

// TestModuloShiftPlans runs every target's modulo shift (ShiftByModulo,
// machine.OpShiftByModulo) through the baseline engine at counts up to and
// beyond the width, which moduloCount never lets reach it: the result is the
// shift by the count modulo the width, zero-extended.
func TestModuloShiftPlans(t *testing.T) {
	compile.WithModuloShifts(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		if tier == compile.TierOptimized && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
			continue // the SSA pipeline keeps the saturating shift
		}
		for _, op := range []string{"shl", "shr", "sar"} {
			for _, w := range []uint8{8, 16, 32, 64} {
				b := nyanjit.NewBuilder()
				v, n := b.ParamBits(w), b.ParamBits(64)
				var r nyanjit.Value
				switch op {
				case "shl":
					r = b.ShiftLeftBy(v, b.CastUnsigned(n, w))
				case "shr":
					r = b.ShiftRightBy(v, b.CastUnsigned(n, w))
				default:
					r = b.ShiftRightArithmeticBy(v, b.CastUnsigned(n, w))
				}
				if w < 64 {
					r = b.CastUnsigned(r, 64)
				}
				b.Return(r)
				p, err := testFinishRaw(b)
				if err != nil {
					t.Fatal(err)
				}
				code, err := nyanjit.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				all := ^uint64(0) >> (64 - w)
				for _, x := range []uint64{1, 0x81, 0x8000_0001, 0xdead_beef_cafe_f00d, ^uint64(0)} {
					x &= all
					for c := uint64(0); c < 3*uint64(w)+2; c++ {
						got, err := callShiftWords(code, 64, [][2]uint64{{x, uint64(w)}, {c, 64}})
						if err != nil {
							t.Fatal(err)
						}
						k := c % uint64(w)
						want := x << k & all
						switch op {
						case "shr":
							want = x >> k
						case "sar":
							want = uint64(int64(x<<(64-w))>>(64-w)>>k) & all
						}
						if got != want {
							t.Errorf("tier %v %s%d(%#x, %d): %#x, want %#x", tier, op, w, x, c, got, want)
						}
					}
				}
				code.Close()
			}
		}
	}
}
