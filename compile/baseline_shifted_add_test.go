package compile_test

import (
	"regexp"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// shiftedAddBuild builds f(out, x, y), which stores seven 64-bit results to
// out: 32-bit results zero-extended, so a W form that left the upper half
// set shows; a 16-bit sum, which the W form would not narrow. arm64 lowers the shifts that one add reads into ADD with a
// shifted register, and the multiply by 9 into ADD W, LSL #3; the shift
// that two operations read stays.
func shiftedAddBuild(b *n.Builder) {
	out, x64, y64 := b.Param(), b.Param(), b.Param()
	x, y := b.CastUnsigned(x64, 32), b.CastUnsigned(y64, 32)
	store := func(k int, v n.Value) {
		if v.Type().Bits() == 32 {
			v = b.CastUnsigned(v, 64)
		}
		b.Store64(b.Add(out, b.Const(uint64(8*k))), v)
	}
	store(0, b.Add(y, b.ShiftLeft(x, 3)))
	store(1, b.Add(b.ShiftLeft(x64, 5), y64))
	store(2, b.Mul(x, b.ConstBits(32, 9)))
	s := b.ShiftLeft(x, 2)
	store(3, b.Xor(b.Add(y, s), s))
	store(4, b.Add(b.ShiftLeft(x, 31), y))
	store(5, b.Mul(x64, b.Const(17)))
	x16, y16 := b.CastUnsigned(x64, 16), b.CastUnsigned(y64, 16)
	store(6, b.CastUnsigned(b.Add(y16, b.ShiftLeft(x16, 3)), 64))
	b.Return(b.Const(0))
}

// shiftedAddWant is shiftedAddBuild's results.
func shiftedAddWant(x, y uint64) [7]uint64 {
	x32, y32 := uint32(x), uint32(y)
	return [7]uint64{
		uint64(y32 + x32<<3),
		x<<5 + y,
		uint64(x32 * 9),
		uint64((y32 + x32<<2) ^ x32<<2),
		uint64(x32<<31 + y32),
		x * 17,
		uint64(uint16(y) + uint16(x)<<3),
	}
}

// shiftedAddRaw is a 32-bit OpAddScaled by 4 of the two parameters, the
// form a front end emits for an index scaled into a 32-bit address.
func shiftedAddRaw(t *testing.T) ir.Input {
	p := &ir.Program{Arity: 2, Result: 2, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 32},
		{Op: ir.OpAddScaled, Bits: 32, A: 0, B: 1, Imm: 4},
	}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestBaselineShiftedAddListing checks the arm64 forms: two LSLs left (the
// shift that two operations read, and the 16-bit one), and an ADD with a shifted register for
// each other shift, the multiplies and the 32-bit OpAddScaled.
func TestBaselineShiftedAddListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	b := n.NewBuilder()
	shiftedAddBuild(b)
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	line := func(pattern string) *regexp.Regexp {
		return regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+` + pattern + `$`)
	}
	for _, c := range []struct {
		p                          ir.Input
		shifts, shiftedW, shiftedX int
	}{
		{p, 2, 3, 2},
		{shiftedAddRaw(t), 0, 1, 0},
	} {
		u, err := compile.Lower(target, c.p, f)
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		shifts := len(line(`lsl [WX]\d+, [WX]\d+, #\d+`).FindAllString(listing, -1))
		shiftedW := len(line(`add W\d+, W\d+, W\d+, lsl #\d+`).FindAllString(listing, -1))
		shiftedX := len(line(`add X\d+, X\d+, X\d+, lsl #\d+`).FindAllString(listing, -1))
		if shifts != c.shifts || shiftedW != c.shiftedW || shiftedX != c.shiftedX {
			t.Errorf("shifts %d, W adds %d, X adds %d; want %d, %d, %d:\n%s", shifts, shiftedW, shiftedX, c.shifts, c.shiftedW, c.shiftedX, listing)
		}
	}
}
