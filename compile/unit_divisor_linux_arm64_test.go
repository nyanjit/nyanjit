package compile_test

import (
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

func TestUnitDivisor(t *testing.T) {
	requireForeign(t)
	divide := regexp.MustCompile(`(?i)\b[su]div\b`)
	for _, policy := range []ir.DivisionSemantics{ir.DivisionZero, ir.DivisionAllOnes, ir.DivisionUnchecked} {
		for _, width := range []uint8{8, 16, 32, 64} {
			for _, signed := range []bool{false, true} {
				// Make the input the signed minimum at each width using the
				// runtime argument (37). Both quotients must keep that exact image.
				minBit := uint64(1) << (width - 1)
				listing := dispatchRun(t, func(b *n.Builder) {
					x := b.CastUnsigned(b.Xor(b.Param(), b.Const(37^minBit)), width)
					b.SetDivisionSemantics(policy)
					one := b.ConstBits(width, 1)
					var y n.Value
					if signed {
						y = b.DivSigned(x, one)
					} else {
						y = b.Div(x, one)
					}
					b.Return(b.CastUnsigned(y, 64))
				}, uintptr(minBit))
				if divide.MatchString(listing) {
					t.Fatalf("policy %v width %d signed %t: %s", policy, width, signed, listing)
				}
			}
		}
	}
}

func TestUnitDivisorGuards(t *testing.T) {
	requireForeign(t)
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		b.Return(b.DivSigned(x, b.Const(2)))
	}, 18)
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		b.Return(b.Div(b.Const(74), x))
	}, 2)
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		b.SetDivisionSemantics(ir.DivisionAllOnes)
		b.Return(b.Div(x, b.Const(0)))
	}, ^uintptr(0))
}
