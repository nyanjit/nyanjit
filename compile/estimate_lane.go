package compile

import "github.com/nyanjit/nyanjit/ir"

// estimateLane implements the packed estimate error contract with integer
// operations only. This avoids rounding modes, FP exceptions and traps even
// on exceptional lanes. Normalize the significand m to [1,2) in Q14. For
// rsqrt, make the unbiased exponent even by doubling m when necessary.
// Newton iteration starts at 1 and estimates 2/m or 2/sqrt(m). Products
// stay below 2^32. A result of 2 carries into the encoded exponent.
func (l *vectorLegalizer) estimateLane(x int, root bool) int {
	c := func(n uint64) int { return l.constant(32, n) }
	shift := func(op ir.Opcode, a int, n uint64) int { return l.emit(ir.Instruction{Op: op, Bits: 32, A: a, Imm: n}) }
	shr := func(a int, n uint64) int { return shift(ir.OpShiftRight, a, n) }
	shl := func(a int, n uint64) int { return shift(ir.OpShiftLeft, a, n) }
	add := func(a, b int) int { return l.binary(ir.OpAdd, 32, a, b) }
	sub := func(a, b int) int { return l.binary(ir.OpSub, 32, a, b) }
	mul := func(a, b int) int { return l.binary(ir.OpMul, 32, a, b) }
	or := func(a, b int) int { return l.binary(ir.OpOr, 32, a, b) }
	and := func(a, b int) int { return l.binary(ir.OpAnd, 32, a, b) }
	pick := func(cond, yes, no int) int {
		return l.emit(ir.Instruction{Op: ir.OpSelect, Bits: 32, A: cond, B: yes, C: no})
	}
	zero, one, inf := c(0), c(1), c(0x7f800000)
	sign := and(x, c(0x80000000))
	mag := and(x, c(0x7fffffff))
	e := shr(mag, 23)
	frac := and(x, c(0x7fffff))
	y := c(1 << 14)
	m := or(shr(frac, 9), y)
	var exp int
	if root {
		odd := add(e, one)
		m = pick(and(odd, one), add(m, m), m)
		exp = sub(c(189), shr(odd, 1))
		three := c(3 << 14)
		for range 5 {
			// y * (3 - m*y*y/4) / 2
			yy := shr(mul(shr(mul(m, y), 14), y), 16)
			y = shr(mul(y, sub(three, yy)), 15)
		}
	} else {
		exp = sub(c(252), e)
		two := c(2 << 14)
		for range 5 {
			// y * (2 - m*y/2)
			y = shr(mul(y, sub(two, shr(mul(m, y), 15))), 14)
		}
	}
	v := add(shl(exp, 23), shl(y, 9))
	if !root {
		// Values above 2^126 have a tiny reciprocal. Exact 2^126 maps
		// to the smallest normal, including at the exponent boundary.
		v = pick(l.compare(32, ir.BranchAbove, mag, c(0x7e800000)), zero, v)
	}
	v = pick(sub(e, c(255)), v, zero)
	if root {
		v = pick(sign, c(0xffc00000), v)
	} else {
		v = or(v, sign)
	}
	v = pick(e, v, or(sign, inf))
	return pick(l.compare(32, ir.BranchAbove, mag, inf), or(x, c(0x400000)), v)
}
