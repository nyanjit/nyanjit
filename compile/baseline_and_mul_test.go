package compile_test

import (
	"math/bits"
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// andTest is a function of x and y at width bits that tests v = x&m against
// zero, where m is y when mask is 0. It returns 1 when the test holds and 2
// otherwise; keep adds v<<8 on the second path, sel returns
// Select(v, 10, 20) instead of branching, and clobber computes v+1 between
// the AND and the branch, returned on the second path.
type andTest struct {
	bits                   uint8
	mask                   uint64
	ne, keep, sel, clobber bool
}

func (c andTest) build(t testing.TB) *ir.SealedProgram {
	b := nyanjit.NewBuilder()
	x, y := b.ParamBits(c.bits), b.ParamBits(c.bits)
	m := y
	if c.mask != 0 {
		m = b.ConstBits(c.bits, c.mask)
	}
	v := b.And(x, m)
	if c.sel {
		b.Return(b.CastUnsigned(b.Select(v, b.ConstBits(c.bits, 10), b.ConstBits(c.bits, 20)), 64))
		return finishBuild(t, b)
	}
	var w nyanjit.Value
	if c.clobber {
		w = b.Add(v, b.ConstBits(c.bits, 1))
	}
	p := b.IsZero(v)
	if c.ne {
		p = p.Not()
	}
	taken := b.NewLabel()
	b.Branch(p, taken)
	r := b.Const(2)
	if c.keep {
		r = b.Add(r, b.ShiftLeft(b.CastUnsigned(v, 64), 8))
	}
	if c.clobber {
		r = b.Add(r, b.ShiftLeft(b.CastUnsigned(w, 64), 16))
	}
	b.Return(r)
	b.Bind(taken)
	b.Return(b.Const(1))
	return finishBuild(t, b)
}

// want is c's result for x and y.
func (c andTest) want(x, y uint64) uint64 {
	m := y
	if c.mask != 0 {
		m = c.mask
	}
	v := x & m
	if c.bits == 32 {
		v = uint64(uint32(v))
	}
	if c.sel {
		if v != 0 {
			return 10
		}
		return 20
	}
	if (v == 0) != c.ne {
		return 1
	}
	r := uint64(2)
	if c.keep {
		r += v << 8
	}
	if c.clobber {
		w := v + 1
		if c.bits == 32 {
			w = uint64(uint32(w))
		}
		r += w << 16
	}
	return r
}

// mulBuild returns x*k at width bits, extended to 64 bits.
func mulBuild(t testing.TB, bits uint8, k uint64) *ir.SealedProgram {
	b := nyanjit.NewBuilder()
	x := b.ParamBits(bits)
	b.Return(b.CastUnsigned(b.Mul(x, b.ConstBits(bits, k)), 64))
	return finishBuild(t, b)
}

func finishBuild(t testing.TB, b *nyanjit.Builder) *ir.SealedProgram {
	t.Helper()
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// andTests covers the masks of an immediate AND and a register one, both
// widths and both tests, and the shapes around the AND.
func andTests() []andTest {
	var cs []andTest
	for _, bits := range []uint8{64, 32} {
		for _, mask := range []uint64{0, 1, 0xff00, 0x80000000} {
			for _, ne := range []bool{false, true} {
				cs = append(cs, andTest{bits: bits, mask: mask, ne: ne}, andTest{bits: bits, mask: mask, ne: ne, keep: true}, andTest{bits: bits, mask: mask, ne: ne, clobber: true})
			}
			cs = append(cs, andTest{bits: bits, mask: mask, sel: true})
		}
	}
	return cs
}

// mulFactors are the multipliers of the run test: 2^k+1 for several k, and
// others that stay multiplications.
var mulFactors = []uint64{0, 1, 2, 3, 5, 7, 9, 17, 33, 1<<31 + 1, 1<<32 + 1, 1<<63 + 1, 6, 1 << 40, ^uint64(0)}

// TestBaselineAndMulListing checks the arm64 shapes at the baseline tier: a
// test of an AND against zero branches or selects on the flags of ANDS, and
// a 32- or 64-bit multiplication by 2^k+1 is one shifted ADD.
func TestBaselineAndMulListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	listing := func(p ir.Input, harden bool) string {
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Harden: harden})
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	ands := regexp.MustCompile(`\sands [XW]\d+, [XW]\d+, (?:#0x[0-9a-f]+|[XW]\d+)\n`)
	// A zero test that reads no flags branches on the register (CBZ, CBNZ).
	zeroTest := regexp.MustCompile(`\s(?:cmp [XW]\d+, #0|cbn?z [XW]\d+,[^\n]*)\n`)
	tbit := regexp.MustCompile(`\stbn?z [XW]\d+, #\d+, `)
	for _, c := range andTests() {
		l := listing(c.build(t), false)
		// clobber's ADD sets no flags but ends the fusion; nothing else does.
		want := !c.clobber
		if !c.sel && bits.OnesCount64(c.mask) == 1 {
			// A single bit tests with TBZ or TBNZ on the register.
			if ands.MatchString(l) || !tbit.MatchString(l) {
				t.Errorf("%+v: want TBZ or TBNZ and no ANDS:\n%s", c, l)
			}
			if l := listing(c.build(t), true); strings.Contains(l, "ands ") {
				t.Errorf("%+v hardened: ands:\n%s", c, l)
			}
			continue
		}
		if got := ands.MatchString(l); got != want || zeroTest.MatchString(l) == want {
			t.Errorf("%+v: ands %v, want %v:\n%s", c, got, want, l)
		}
		if l := listing(c.build(t), true); strings.Contains(l, "ands ") {
			t.Errorf("%+v hardened: ands:\n%s", c, l)
		}
	}
	shifted := regexp.MustCompile(`\sadd X\d+, X(\d+), X(\d+), lsl #(\d+)\n`)
	for _, k := range []uint64{2, 3, 5, 9, 1<<32 + 1, 1<<63 + 1} {
		l := listing(mulBuild(t, 64, k), false)
		m := shifted.FindStringSubmatch(l)
		if m == nil || m[1] != m[2] || strings.Contains(l, "mul ") || strings.Contains(l, "movz") {
			t.Errorf("x*%#x: want one shifted ADD:\n%s", k, l)
		}
	}
	// At 32 bits the ADD is the W form, which zero-extends its result.
	shiftedW := regexp.MustCompile(`\sadd W\d+, W(\d+), W(\d+), lsl #(\d+)\n`)
	for _, k := range []uint64{3, 5, 9, 1<<31 + 1} {
		l := listing(mulBuild(t, 32, k), false)
		m := shiftedW.FindStringSubmatch(l)
		if m == nil || m[1] != m[2] || strings.Contains(l, "mul ") || strings.Contains(l, "movz") {
			t.Errorf("32-bit x*%#x: want one shifted ADD W:\n%s", k, l)
		}
	}
	for _, c := range []struct {
		bits uint8
		k    uint64
	}{{64, 7}, {64, 6}, {32, 7}, {32, 6}} {
		if l := listing(mulBuild(t, c.bits, c.k), false); !strings.Contains(l, "mul ") {
			t.Errorf("%d-bit x*%d: want MUL:\n%s", c.bits, c.k, l)
		}
	}
}
