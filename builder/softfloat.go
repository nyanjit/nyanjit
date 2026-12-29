package builder

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// Software floating point: IEEE 754 binary32 and binary64 arithmetic in
// 64-bit integer operations, for targets that lack the operation (all of
// floating point on eBPF, fused multiply-add on WebAssembly; see
// .agents/docs/softfloat-intrinsics-design.md). Every recipe is
// straight-line IR: special cases are chosen with Select, and division and
// square root take a fixed number of steps, so a recipe expands within one
// block like the math functions.
//
// The algorithms are ported from nyanheft's internal/softfloat (f862c89,
// Apache-2.0). Division and square root there were bit-by-bit loops; here
// they take their quotients from the target's 64-bit unsigned division:
// division several bits a step, and square root by Newton's method and one
// step of Zimmermann's Karatsuba square root.
//
// Rounding is to nearest, ties to even, and no status flags are kept. A NaN
// operand comes out quietened, the first of them if there are more, and an
// invalid operation gives the positive default NaN; the IR leaves both to the
// target. Conversions between the formats keep a NaN's payload. Operands and
// results are bit patterns in 64-bit words, zero-extended.

// softOp is an operation of a software floating-point recipe.
type softOp uint8

const (
	softAdd softOp = iota + 1
	softSub
	softMul
	softDiv
	softSqrt
	softFMA
	softMin // IEEE 754-2019 minimum, as OpFMin
	softMax // IEEE 754-2019 maximum, as OpFMax
	softCompare
	softConvert      // from and to are 32 or 64
	softFromSigned   // from is the integer's width, to the format
	softFromUnsigned // as softFromSigned
	softToSigned     // from is the format, to the integer's width; saturating, NaN gives 0
	softToUnsigned   // as softToSigned
)

// softFunc names one recipe: an operation at its widths.
type softFunc struct {
	op       softOp
	from, to uint8             // the format, or what is converted
	cond     ir.FloatCondition // of softCompare
}

func (f softFunc) String() string {
	names := [...]string{"", "add", "sub", "mul", "div", "sqrt", "fma", "min", "max", "compare",
		"convert", "fromsigned", "fromunsigned", "tosigned", "tounsigned"}
	name := "softfloat?"
	if int(f.op) < len(names) {
		name = names[f.op]
	}
	return fmt.Sprintf("%s %d %d %d", name, f.from, f.to, f.cond)
}

// params is how many operands the recipe takes.
func (f softFunc) params() int {
	switch f.op {
	case softFMA:
		return 3
	case softSqrt, softConvert, softFromSigned, softFromUnsigned, softToSigned, softToUnsigned:
		return 1
	}
	return 2
}

// valid reports whether f names a recipe.
func (f softFunc) valid() bool {
	fl := func(w uint8) bool { return w == 32 || w == 64 }
	switch f.op {
	case softConvert:
		return fl(f.from) && fl(f.to) && f.from != f.to
	case softFromSigned, softFromUnsigned, softToSigned, softToUnsigned:
		return fl(f.from) && fl(f.to)
	case softCompare:
		return fl(f.from) && f.cond <= ir.FloatUnorderedEqual
	case softAdd, softSub, softMul, softDiv, softSqrt, softFMA, softMin, softMax:
		return fl(f.from)
	}
	return false
}

// expandSoftfloat appends f's recipe for args, 64-bit bit patterns, and
// returns its result.
func (b *Builder) expandSoftfloat(f softFunc, args []Value) (result Value, err error) {
	if !f.valid() || len(args) != f.params() {
		return Value{}, fmt.Errorf("softfloat %v: %w", f, ErrInvalidFunction)
	}
	defer func() {
		if p := recover(); p != nil {
			failure, ok := p.(mathFailure)
			if !ok {
				panic(p)
			}
			result, err = Value{}, failure.err
		}
	}()
	a := &softEmitter{b: b}
	x := args
	switch f.op {
	case softAdd, softSub:
		return a.add(formatOf(f.from), x[0], x[1], f.op == softSub), nil
	case softMul:
		return a.mul(formatOf(f.from), x[0], x[1]), nil
	case softDiv:
		return a.div(formatOf(f.from), x[0], x[1]), nil
	case softSqrt:
		return a.sqrt(formatOf(f.from), x[0]), nil
	case softFMA:
		return a.fma(formatOf(f.from), x[0], x[1], x[2]), nil
	case softMin, softMax:
		return a.minMax(formatOf(f.from), x[0], x[1], f.op == softMax), nil
	case softCompare:
		return a.compare(formatOf(f.from), f.cond, x[0], x[1]), nil
	case softConvert:
		return a.convert(formatOf(f.from), formatOf(f.to), x[0]), nil
	case softFromSigned, softFromUnsigned:
		return a.fromInt(formatOf(f.to), x[0], f.from, f.op == softFromSigned), nil
	}
	return a.toInt(formatOf(f.from), x[0], f.to, f.op == softToSigned), nil
}

// softFormat is binary32 or binary64.
type softFormat struct {
	bits, frac uint8
}

func formatOf(bits uint8) softFormat {
	if bits == 32 {
		return softFormat{32, 23}
	}
	return softFormat{64, 52}
}

func (f softFormat) signBit() uint64 { return 1 << (f.bits - 1) }
func (f softFormat) abs() uint64     { return f.signBit() - 1 }
func (f softFormat) emax() uint64    { return 1<<(f.bits-1-f.frac) - 1 }
func (f softFormat) inf() uint64     { return f.emax() << f.frac }
func (f softFormat) quiet() uint64   { return 1 << (f.frac - 1) }
func (f softFormat) nan() uint64     { return f.inf() | f.quiet() }
func (f softFormat) bias() uint64    { return f.emax() >> 1 }

// softEmitter appends 64-bit integer operations and stops the expansion at
// the first construction error. Conditions are words of 0 or 1.
type softEmitter struct{ b *Builder }

func (a *softEmitter) take(v Value, err error) Value {
	if err != nil {
		panic(mathFailure{err})
	}
	return v
}

func (a *softEmitter) k(v uint64) Value                  { return a.take(a.b.Const(v)) }
func (a *softEmitter) and(x, y Value) Value              { return a.take(a.b.And(x, y)) }
func (a *softEmitter) or(x, y Value) Value               { return a.take(a.b.Or(x, y)) }
func (a *softEmitter) xor(x, y Value) Value              { return a.take(a.b.Xor(x, y)) }
func (a *softEmitter) add64(x, y Value) Value            { return a.take(a.b.Add(x, y)) }
func (a *softEmitter) sub(x, y Value) Value              { return a.take(a.b.Sub(x, y)) }
func (a *softEmitter) mulLow(x, y Value) Value           { return a.take(a.b.Mul(x, y)) }
func (a *softEmitter) mulHigh(x, y Value) Value          { return a.take(a.b.MulHigh(x, y)) }
func (a *softEmitter) andk(x Value, v uint64) Value      { return a.and(x, a.k(v)) }
func (a *softEmitter) not(c Value) Value                 { return a.xor(c, a.k(1)) }
func (a *softEmitter) shl(x Value, n uint8) Value        { return a.take(a.b.ShiftLeft(x, n)) }
func (a *softEmitter) shr(x Value, n uint8) Value        { return a.take(a.b.ShiftRight(x, n)) }
func (a *softEmitter) sar(x Value, n uint8) Value        { return a.take(a.b.ShiftRightArithmetic(x, n)) }
func (a *softEmitter) shlBy(x, n Value) Value            { return a.take(a.b.ShiftLeftBy(x, n)) }
func (a *softEmitter) shrBy(x, n Value) Value            { return a.take(a.b.ShiftRightBy(x, n)) }
func (a *softEmitter) sel(c, x, y Value) Value           { return a.take(a.b.Select(c, x, y)) }
func (a *softEmitter) leadingZeros(x Value) Value        { return a.take(a.b.LeadingZeros(x)) }
func (a *softEmitter) signExtend(x Value, w uint8) Value { return a.take(a.b.SignExtend(x, w)) }

// divRem divides by a divisor the caller keeps nonzero, so the bare
// instruction serves on every target.
func (a *softEmitter) divRem(x, y Value) (Value, Value) {
	return a.take(a.b.DivWith(ir.DivisionUnchecked, x, y)), a.take(a.b.RemWith(ir.DivisionUnchecked, x, y))
}

func (a *softEmitter) is(x Value, c ir.BranchCondition, y Value) Value {
	return a.take(a.b.CompareValue(x, c, y))
}

func (a *softEmitter) eq(x, y Value) Value         { return a.is(x, ir.BranchEqual, y) }
func (a *softEmitter) eqk(x Value, v uint64) Value { return a.eq(x, a.k(v)) }
func (a *softEmitter) nonzero(x Value) Value       { return a.is(x, ir.BranchNotEqual, a.k(0)) }
func (a *softEmitter) slt(x, y Value) Value        { return a.is(x, ir.BranchLess, y) }
func (a *softEmitter) ult(x, y Value) Value        { return a.is(x, ir.BranchBelow, y) }

func (a *softEmitter) isNaN(f softFormat, x Value) Value {
	return a.ult(a.k(f.inf()), a.andk(x, f.abs()))
}
func (a *softEmitter) isInf(f softFormat, x Value) Value  { return a.eqk(a.andk(x, f.abs()), f.inf()) }
func (a *softEmitter) isZero(f softFormat, x Value) Value { return a.eqk(a.andk(x, f.abs()), 0) }
func (a *softEmitter) sign(f softFormat, x Value) Value   { return a.andk(a.shr(x, f.bits-1), 1) }

// signed is the value of the sign alone.
func (a *softEmitter) signed(f softFormat, sign Value) Value { return a.shl(sign, f.bits-1) }

// propagate is r, or the first of the operands that is a NaN, quietened.
func (a *softEmitter) propagate(f softFormat, r Value, operands ...Value) Value {
	for i := len(operands) - 1; i >= 0; i-- {
		v := operands[i]
		r = a.sel(a.isNaN(f, v), a.or(v, a.k(f.quiet())), r)
	}
	return r
}

// unpack splits a finite value into an exponent, biased, and a significand
// with its leading bit at 62, subnormals normalised: the value is
// m * 2^(e - bias - 62). A zero gives a zero significand and an exponent
// below every other.
func (a *softEmitter) unpack(f softFormat, x Value) (e, m Value) {
	exp := a.andk(a.shr(x, f.frac), f.emax())
	frac := a.andk(x, 1<<f.frac-1)
	sub := a.eqk(exp, 0)
	sig := a.sel(sub, frac, a.or(frac, a.k(1<<f.frac)))
	lz := a.sub(a.leadingZeros(sig), a.k(uint64(63-f.frac)))
	return a.sub(a.sel(sub, a.k(1), exp), lz), a.shl(a.shlBy(sig, lz), 62-f.frac)
}

// jam shifts x right by n, below 64, and sets bit 0 if any bit was lost.
func (a *softEmitter) jam(x, n Value) Value {
	lost := a.and(x, a.sub(a.shlBy(a.k(1), n), a.k(1)))
	return a.or(a.shrBy(x, n), a.nonzero(lost))
}

func (a *softEmitter) minimum(x, y Value) Value { return a.sel(a.slt(x, y), x, y) }

// pack rounds and encodes sign * m * 2^(e-bias-62): m has its leading bit at
// 62, or is zero, and bit 0 stands for anything below it.
func (a *softEmitter) pack(f softFormat, sign, e, m Value) Value {
	// Below the normal range, shift to the subnormal exponent.
	under := a.slt(e, a.k(1))
	m = a.sel(under, a.jam(m, a.minimum(a.sub(a.k(1), e), a.k(63))), m)
	e = a.sel(under, a.k(1), e)
	rs := 62 - f.frac
	low := a.andk(m, 1<<rs-1)
	q := a.shr(m, rs)
	half := a.k(1 << (rs - 1))
	up := a.or(a.ult(half, low), a.and(a.eq(low, half), a.andk(q, 1)))
	q = a.add64(q, up)
	// q holds the leading one of a normal number, which adds one to the
	// exponent field, as a carry out of rounding does.
	r := a.add64(a.shl(a.sub(e, a.k(1)), f.frac), q)
	over := a.or(a.not(a.slt(e, a.k(f.emax()))), a.not(a.ult(r, a.k(f.inf()))))
	r = a.sel(over, a.k(f.inf()), r)
	r = a.sel(a.eqk(m, 0), a.k(0), r)
	return a.or(r, a.signed(f, sign))
}

func (a *softEmitter) add(f softFormat, x, y Value, subtract bool) Value {
	x0, y0 := x, y // the NaNs to propagate
	if subtract {
		y = a.xor(y, a.k(f.signBit()))
	}
	swap := a.ult(a.andk(x, f.abs()), a.andk(y, f.abs()))
	big, small := a.sel(swap, y, x), a.sel(swap, x, y)
	eb, mb := a.unpack(f, big)
	es, ms := a.unpack(f, small)
	sb := a.sign(f, big)
	same := a.eq(sb, a.sign(f, small))
	ms = a.jam(ms, a.minimum(a.sub(eb, es), a.k(63)))
	sum := a.sel(same, a.add64(mb, ms), a.sub(mb, ms))
	// Bring the leading bit back to 62.
	carry := a.shr(sum, 63)
	lz := a.sub(a.leadingZeros(sum), a.k(1))
	m := a.sel(carry, a.jam(sum, a.k(1)), a.shlBy(sum, lz))
	e := a.sel(carry, a.add64(eb, a.k(1)), a.sub(eb, lz))
	// A sum of zero is positive, unless both are negative zeros.
	sign := a.sel(a.eqk(sum, 0), a.and(same, sb), sb)
	r := a.pack(f, sign, e, m)
	// Infinities.
	bad := a.and(a.isInf(f, small), a.not(same))
	r = a.sel(a.isInf(f, big), a.sel(bad, a.k(f.nan()), big), r)
	return a.propagate(f, r, x0, y0)
}

// product is the exact product of two significands: hi has its leading bit
// at 61 or 62.
func (a *softEmitter) product(mx, my Value) (hi, lo Value) {
	my = a.shl(my, 1)
	return a.mulHigh(mx, my), a.mulLow(mx, my)
}

func (a *softEmitter) mul(f softFormat, x, y Value) Value {
	ex, mx := a.unpack(f, x)
	ey, my := a.unpack(f, y)
	sign := a.xor(a.sign(f, x), a.sign(f, y))
	hi, lo := a.product(mx, my)
	top := a.shr(hi, 62)
	m := a.or(a.sel(top, hi, a.shl(hi, 1)), a.nonzero(lo))
	e := a.add64(a.sub(a.add64(ex, ey), a.k(f.bias())), top)
	r := a.pack(f, sign, e, m)
	zero := a.or(a.isZero(f, x), a.isZero(f, y))
	inf := a.or(a.isInf(f, x), a.isInf(f, y))
	s := a.signed(f, sign)
	r = a.sel(zero, s, r)
	r = a.sel(inf, a.sel(zero, a.k(f.nan()), a.or(a.k(f.inf()), s)), r)
	return a.propagate(f, r, x, y)
}

// div divides the significands with the target's 64-bit division. They are
// frac+1-bit integers A and B; a remainder below B shifted left by
// 64-(frac+1) still fits 64 bits, so each step gives that many quotient bits,
// and the steps continue until the quotient has frac+3 bits, with the last
// remainder as the sticky bit.
func (a *softEmitter) div(f softFormat, x, y Value) Value {
	ex, mx := a.unpack(f, x)
	ey, my := a.unpack(f, y)
	sign := a.xor(a.sign(f, x), a.sign(f, y))
	width := f.frac + 1
	step := 64 - width
	n := (uint(f.frac) + 3 + uint(step) - 1) / uint(step)
	dividend := a.shr(mx, 62-f.frac)
	// A zero divisor is a special case below; any nonzero one keeps the
	// division defined.
	divisor := a.shr(my, 62-f.frac)
	divisor = a.sel(a.eqk(divisor, 0), a.k(1), divisor)
	q, r := a.divRem(a.shl(dividend, step), divisor)
	for i := uint(1); i < n; i++ {
		d, rem := a.divRem(a.shl(r, step), divisor)
		q, r = a.or(a.shl(q, step), d), rem
	}
	// The quotient has its leading bit at 63-lz; bring it to 62.
	lz := a.leadingZeros(q)
	m := a.or(a.shlBy(q, a.sub(lz, a.k(1))), a.nonzero(r))
	// x/y = q * 2^(ex-ey-step*n), and q = m * 2^(1-lz).
	e := a.sub(a.add64(a.sub(ex, ey), a.k(f.bias()+62+1-uint64(step)*uint64(n))), lz)
	res := a.pack(f, sign, e, m)
	s := a.signed(f, sign)
	inf := a.or(a.k(f.inf()), s)
	xz, yz := a.isZero(f, x), a.isZero(f, y)
	xi, yi := a.isInf(f, x), a.isInf(f, y)
	res = a.sel(xz, s, res)
	res = a.sel(yz, inf, res)
	res = a.sel(yi, s, res)
	res = a.sel(xi, inf, res)
	bad := a.or(a.and(xz, yz), a.and(xi, yi))
	res = a.sel(bad, a.k(f.nan()), res)
	return a.propagate(f, res, x, y)
}

// isqrt is the integer square root of n, nonzero, by Newton's method from
// above: x = (x + n/x)/2, keeping the least x. From above, every step stays
// at or over the root and moves down to it, so no correction follows. The
// start is at most twice the root, so the relative error goes 1, 1/4, 1/40,
// 3e-4, 5e-8, 1e-15: five steps leave less than one unit of a 32-bit root
// (four leave about 200, which the tests catch), and the sixth is margin.
func (a *softEmitter) isqrt(n Value) Value {
	// 2^ceil(bits/2) is at least the root.
	x := a.shlBy(a.k(1), a.shr(a.sub(a.k(65), a.leadingZeros(n)), 1))
	for range 6 {
		q, _ := a.divRem(n, x)
		y := a.shr(a.add64(x, q), 1)
		x = a.sel(a.ult(y, x), y, x)
	}
	return x
}

// sqrt takes the root of the significand, scaled to a radicand in [1, 4),
// as an integer. Binary32 roots come from the 64-bit radicand directly;
// binary64 ones need 112 bits of radicand, so one step of Zimmermann's
// Karatsuba square root extends a root of its upper 56 bits by 28 more,
// with one 64-bit division and one correction, after which the remainder is
// exact and gives the sticky bit.
func (a *softEmitter) sqrt(f softFormat, x Value) Value {
	ex, mx := a.unpack(f, x)
	exponent := a.sub(ex, a.k(f.bias()))
	odd := a.andk(exponent, 1)
	half := a.sar(a.sub(exponent, odd), 1)
	// The radicand R/2^62 in [1, 4); R keeps a nonzero value for a zero
	// operand, whose result is chosen below.
	radicand := a.shlBy(mx, odd)
	radicand = a.sel(a.eqk(radicand, 0), a.k(1<<62), radicand)
	var m Value
	if f.bits == 32 {
		// root = sqrt(R) in [2^31, 2^32), which is the result's root times
		// 2^31.
		root := a.isqrt(radicand)
		rem := a.sub(radicand, a.mulLow(root, root))
		m = a.or(a.shl(root, 31), a.nonzero(rem))
	} else {
		// N = R * 2^48 has 112 bits; in base B = 2^28 its upper half
		// a3*B + a2 is R >> 8, a1 is the next 28 bits, and a0 is 0.
		const k = 28
		top := a.shr(radicand, 2*k-48)
		a1 := a.andk(a.shl(radicand, 48-k), 1<<k-1)
		s := a.isqrt(top)
		r := a.sub(top, a.mulLow(s, s))
		q, u := a.divRem(a.or(a.shl(r, k), a1), a.shl(s, 1))
		s = a.add64(a.shl(s, k), q)
		r = a.sub(a.shl(u, k), a.mulLow(q, q))
		// One correction makes the remainder nonnegative.
		neg := a.slt(r, a.k(0))
		r = a.sel(neg, a.add64(r, a.sub(a.shl(s, 1), a.k(1))), r)
		s = a.sel(neg, a.sub(s, a.k(1)), s)
		// s = sqrt(N) in [2^55, 2^56) is the result's root times 2^55.
		m = a.or(a.shl(s, 7), a.nonzero(r))
	}
	res := a.pack(f, a.k(0), a.add64(half, a.k(f.bias())), m)
	// Zeroes of either sign and positive infinity are their own roots, and
	// nothing else negative has one.
	res = a.sel(a.sign(f, x), a.k(f.nan()), res)
	res = a.sel(a.or(a.isZero(f, x), a.eqk(x, f.inf())), x, res)
	return a.propagate(f, res, x)
}

// shl128 shifts hi:lo left by n, below 128.
func (a *softEmitter) shl128(hi, lo, n Value) (Value, Value) {
	low := a.ult(n, a.k(64))
	// A shift by 64 or more gives 0, as lo >> 64 does when n is 0.
	h := a.or(a.shlBy(hi, n), a.shrBy(lo, a.sub(a.k(64), n)))
	return a.sel(low, h, a.shlBy(lo, a.sub(n, a.k(64)))), a.sel(low, a.shlBy(lo, n), a.k(0))
}

// jam128 shifts hi:lo right by n, below 128, keeping a sticky bit.
func (a *softEmitter) jam128(hi, lo, n Value) (Value, Value) {
	low := a.ult(n, a.k(64))
	// Below 64 the bits of hi move into lo.
	l := a.or(a.shrBy(lo, n), a.shlBy(hi, a.sub(a.k(64), n)))
	lost := a.and(lo, a.sub(a.shlBy(a.k(1), n), a.k(1)))
	l = a.or(l, a.nonzero(lost))
	// From 64, hi moves to lo, and all of lo is lost.
	far := a.or(a.jam(hi, a.andk(n, 63)), a.nonzero(lo))
	return a.sel(low, a.shrBy(hi, n), a.k(0)), a.sel(low, l, far)
}

func (a *softEmitter) fma(f softFormat, x, y, z Value) Value {
	ex, mx := a.unpack(f, x)
	ey, my := a.unpack(f, y)
	ez, mz := a.unpack(f, z)
	sp := a.xor(a.sign(f, x), a.sign(f, y))
	sz := a.sign(f, z)

	// The exact product, leading bit at 62 of ph.
	ph, pl := a.product(mx, my)
	top := a.shr(ph, 62)
	ph = a.sel(top, ph, a.or(a.shl(ph, 1), a.shr(pl, 63)))
	pl = a.sel(top, pl, a.shl(pl, 1))
	ep := a.add64(a.sub(a.add64(ex, ey), a.k(f.bias())), top)

	// The larger of the product and the addend, both nonzero, and the other
	// shifted to it.
	pBig := a.or(a.slt(ez, ep), a.and(a.eq(ez, ep), a.not(a.ult(ph, mz))))
	bh, bl := a.sel(pBig, ph, mz), a.sel(pBig, pl, a.k(0))
	sh, sl := a.sel(pBig, mz, ph), a.sel(pBig, a.k(0), pl)
	eb, es := a.sel(pBig, ep, ez), a.sel(pBig, ez, ep)
	sb := a.sel(pBig, sp, sz)
	sh, sl = a.jam128(sh, sl, a.minimum(a.sub(eb, es), a.k(127)))

	same := a.eq(sp, sz)
	addLo := a.add64(bl, sl)
	addHi := a.add64(a.add64(bh, sh), a.ult(addLo, bl))
	subLo := a.sub(bl, sl)
	subHi := a.sub(a.sub(bh, sh), a.ult(bl, sl))
	hi, lo := a.sel(same, addHi, subHi), a.sel(same, addLo, subLo)

	// Normalise to a leading bit at 62 of hi: one place right after a
	// carry, else left.
	zero := a.eqk(a.or(hi, lo), 0)
	lz := a.sel(a.eqk(hi, 0), a.add64(a.k(64), a.leadingZeros(lo)), a.leadingZeros(hi))
	carry := a.eqk(lz, 0)
	n := a.sub(lz, a.k(1))
	lh, ll := a.shl128(hi, lo, a.andk(n, 127))
	hi, lo = a.sel(carry, a.shr(hi, 1), lh), a.sel(carry, a.or(lo, a.andk(hi, 1)), ll)
	e := a.sel(carry, a.add64(eb, a.k(1)), a.sub(eb, n))
	sum := a.pack(f, a.sel(zero, a.k(0), sb), e, a.or(hi, a.nonzero(lo)))

	// A zero product or addend leaves the other.
	pz := a.or(a.isZero(f, x), a.isZero(f, y))
	zz := a.isZero(f, z)
	alone := a.pack(f, sp, ep, a.or(ph, a.nonzero(pl)))
	both := a.signed(f, a.and(sp, sz)) // zeroes of one sign keep it
	r := a.sel(zz, alone, sum)
	r = a.sel(pz, a.sel(zz, both, z), r)

	// Infinities.
	pi := a.or(a.isInf(f, x), a.isInf(f, y))
	zi := a.isInf(f, z)
	r = a.sel(zi, z, r)
	r = a.sel(pi, a.or(a.k(f.inf()), a.signed(f, sp)), r)
	bad := a.or(a.and(pi, pz), a.and(a.and(pi, zi), a.not(same)))
	r = a.sel(bad, a.k(f.nan()), r)
	return a.propagate(f, r, x, y, z)
}

// key orders numbers as integers do: a negative one by the complement of its
// magnitude, so that -0 is below +0.
func (a *softEmitter) key(f softFormat, x Value) Value {
	abs := a.andk(x, f.abs())
	return a.sel(a.sign(f, x), a.xor(abs, a.k(^uint64(0))), abs)
}

func (a *softEmitter) minMax(f softFormat, x, y Value, max bool) Value {
	less := a.slt(a.key(f, x), a.key(f, y))
	if max {
		less = a.not(less)
	}
	return a.propagate(f, a.sel(less, x, y), x, y)
}

func (a *softEmitter) compare(f softFormat, c ir.FloatCondition, x, y Value) Value {
	un := a.or(a.isNaN(f, x), a.isNaN(f, y))
	// The zeroes are equal.
	zeroes := a.and(a.isZero(f, x), a.isZero(f, y))
	kx := a.sel(zeroes, a.k(0), a.key(f, x))
	ky := a.sel(zeroes, a.k(0), a.key(f, y))
	eq, lt, gt := a.eq(kx, ky), a.slt(kx, ky), a.slt(ky, kx)
	ordered := a.not(un)
	// The conditions come in pairs, each the negation of the other.
	var r Value
	switch c &^ 1 {
	case ir.FloatEqual:
		r = a.and(ordered, eq)
	case ir.FloatLess:
		r = a.and(ordered, lt)
	case ir.FloatLessEqual:
		r = a.and(ordered, a.or(lt, eq))
	case ir.FloatGreater:
		r = a.and(ordered, gt)
	case ir.FloatGreaterEqual:
		r = a.and(ordered, a.or(gt, eq))
	case ir.FloatOrdered:
		r = ordered
	default: // FloatOrderedNotEqual
		r = a.and(ordered, a.not(eq))
	}
	if c&1 != 0 {
		r = a.not(r)
	}
	return r
}

func (a *softEmitter) convert(from, to softFormat, x Value) Value {
	e, m := a.unpack(from, x)
	sign := a.sign(from, x)
	e = a.add64(e, a.k(to.bias()-from.bias()))
	r := a.pack(to, sign, e, m)
	s := a.signed(to, sign)
	r = a.sel(a.isInf(from, x), a.or(a.k(to.inf()), s), r)
	// The payload keeps its place below the quiet bit.
	payload := a.andk(x, 1<<from.frac-1)
	if to.frac > from.frac {
		payload = a.shl(payload, to.frac-from.frac)
	} else {
		payload = a.shr(payload, from.frac-to.frac)
	}
	nan := a.or(a.or(a.k(to.nan()), payload), s)
	return a.sel(a.isNaN(from, x), nan, r)
}

func (a *softEmitter) fromInt(to softFormat, x Value, width uint8, signed bool) Value {
	if width == 32 {
		if signed {
			x = a.signExtend(x, 32)
		} else {
			x = a.andk(x, 0xffffffff)
		}
	}
	neg := a.k(0)
	if signed {
		neg = a.shr(x, 63)
	}
	mag := a.sel(neg, a.sub(a.k(0), x), x)
	lz := a.leadingZeros(mag)
	m := a.sel(a.eqk(lz, 0), a.jam(mag, a.k(1)), a.shlBy(mag, a.sub(lz, a.k(1))))
	e := a.sub(a.k(to.bias()+63), lz)
	return a.pack(to, neg, e, m)
}

func (a *softEmitter) toInt(from softFormat, x Value, width uint8, signed bool) Value {
	e, m := a.unpack(from, x)
	e = a.sub(e, a.k(from.bias()))
	sign := a.sign(from, x)
	// The magnitude truncated, where it fits 64 bits.
	small := a.slt(e, a.k(0))
	big := a.not(a.slt(e, a.k(64)))
	mag := a.sel(a.eqk(e, 63), a.shl(m, 1), a.shrBy(m, a.sub(a.k(62), e)))
	mag = a.sel(small, a.k(0), mag)
	var r Value
	if signed {
		limit := uint64(1) << (width - 1) // the most negative's magnitude
		top := a.sel(sign, a.k(limit), a.k(limit-1))
		over := a.or(big, a.ult(top, mag))
		mag = a.sel(over, top, mag)
		r = a.sel(sign, a.sub(a.k(0), mag), mag)
	} else {
		top := a.k(^uint64(0) >> (64 - width))
		r = a.sel(a.or(big, a.ult(top, mag)), top, mag)
		r = a.sel(sign, a.k(0), r)
	}
	r = a.andk(r, ^uint64(0)>>(64-width))
	return a.sel(a.isNaN(from, x), a.k(0), r)
}
