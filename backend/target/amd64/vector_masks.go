package amd64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Masks (FORMS batch B): a compare yields lanes of all ones or zero, which
// OpSelect takes as a bit-select mask and OpVMaskBits packs into a scalar.
// SSE2 is two-address, so each plan reads B, C and D and writes A and the
// expansion temporary XMM0 by actual register numbers: every aliasing of A
// with the sources is correct. An operand may be XMM0 only when the plan does
// not write it.

// maskStep is one SSE2 instruction of a mask plan: an sseStep and how its
// text reads.
type maskStep struct {
	sseStep
	form uint8
}

const (
	maskForm2     = iota // name dst, src
	maskForm3            // name dst, src, imm
	maskFormShift        // name src, imm (dst is the opcode extension)
	maskFormGP           // name dst32, src (dst is a GP register)
)

// maskSteps is a fixed-capacity step list, so sizing does not allocate.
type maskSteps struct {
	steps [12]maskStep
	n     int
}

func (p *maskSteps) add(form uint8, prefix, opcode byte, dst, src uint8, imm int, name string) {
	p.steps[p.n] = maskStep{sseStep{prefix, opcode, dst, src, int16(imm), name}, form}
	p.n++
}
func (p *maskSteps) op(prefix, opcode byte, dst, src uint8, name string) {
	p.add(maskForm2, prefix, opcode, dst, src, -1, name)
}
func (p *maskSteps) move(dst, src uint8) {
	if dst != src {
		p.op(0x66, 0x6f, dst, src, "movdqa")
	}
}

// binary writes op(x, y) of a destructive two-operand instruction to a;
// commutative operations swap rather than build in XMM0.
func (p *maskSteps) binary(prefix, opcode byte, imm int, name string, commutative bool, a, x, y uint8) {
	form := uint8(maskForm2)
	if imm >= 0 {
		form = maskForm3
	}
	switch {
	case a == x:
		p.add(form, prefix, opcode, a, y, imm, name)
	case a == y && commutative:
		p.add(form, prefix, opcode, a, x, imm, name)
	case a != y:
		p.move(a, x)
		p.add(form, prefix, opcode, a, y, imm, name)
	default:
		p.move(0, x)
		p.add(form, prefix, opcode, 0, y, imm, name)
		p.move(a, 0)
	}
}

// not inverts a through XMM0.
func (p *maskSteps) not(a uint8) {
	p.op(0x66, 0x76, 0, 0, "pcmpeqd")
	p.op(0x66, 0xef, a, 0, "pxor")
}

// planMask plans compare, float compare, mask select or mask packing ins
// with vector operands a, b, c and d.
func planMask(ins machine.Instruction, a, b, c, d uint8) (maskSteps, bool) {
	var p maskSteps
	ok := true
	operands := [4]uint8{a, b, c, d}
	switch ins.Arithmetic {
	case op.OpVCompare:
		ok = p.compare(ins.Bits, op.BranchCondition(ins.Imm), a, b, c)
	case op.OpVFCompare:
		ok = p.floatCompare(ins.Bits, op.FloatCondition(ins.Imm), a, b, c)
	case op.OpSelect:
		// A = D ^ (B & (C ^ D)): C where mask B is set, else D.
		p.move(0, c)
		p.op(0x66, 0xef, 0, d, "pxor")
		p.op(0x66, 0xdb, 0, b, "pand")
		p.move(a, d)
		p.op(0x66, 0xef, a, 0, "pxor")
	case op.OpVMaskBits:
		// a is the GP destination; Imm is the mask's lane width.
		switch ins.Imm {
		case 0, 8:
			p.add(maskFormGP, 0x66, 0xd7, a, b, -1, "pmovmskb")
		case 16:
			p.move(0, b)
			p.op(0x66, 0x63, 0, 0, "packsswb")
			p.add(maskFormGP, 0x66, 0xd7, a, 0, -1, "pmovmskb")
		case 32:
			p.add(maskFormGP, 0, 0x50, a, b, -1, "movmskps")
		case 64:
			p.add(maskFormGP, 0x66, 0x50, a, b, -1, "movmskpd")
		default:
			return p, false
		}
		// a is a GP register; c and d are unused.
		operands = [4]uint8{b, b, b, b}
	default:
		return p, false
	}
	// XMM0 may be an operand only of a plan that does not write it.
	for _, step := range p.steps[:p.n] {
		written := step.dst
		switch step.form {
		case maskFormShift:
			written = step.src
		case maskFormGP:
			continue
		}
		if written == 0 && (operands[0] == 0 || operands[1] == 0 || operands[2] == 0 || ins.Arithmetic == op.OpSelect && operands[3] == 0) {
			return p, false
		}
	}
	return p, ok
}

// compare plans integer lanes x cond y into a.
func (p *maskSteps) compare(bits uint8, cond op.BranchCondition, a, x, y uint8) bool {
	if bits != 8 && bits != 16 && bits != 32 && bits != 64 || cond > op.BranchAbove {
		return false
	}
	if x == y && cond > op.BranchNotEqual {
		// The orderings are constant on equal operands (and their plans
		// need two registers).
		switch cond {
		case op.BranchGreaterEqual, op.BranchLessEqual, op.BranchAboveEqual, op.BranchBelowEqual:
			p.op(0x66, 0x76, a, a, "pcmpeqd")
		default:
			p.op(0x66, 0xef, a, a, "pxor")
		}
		return true
	}
	size := laneSize(bits)
	if cond <= op.BranchNotEqual {
		p.binary(0x66, []byte{0x74, 0x75, 0x76, 0x76}[size], -1, []string{"pcmpeqb", "pcmpeqw", "pcmpeqd", "pcmpeqd"}[size], true, a, x, y)
		if bits == 64 {
			// Both halves of each quadword must be equal.
			p.add(maskForm3, 0x66, 0x70, 0, a, 0xb1, "pshufd")
			p.op(0x66, 0xdb, a, 0, "pand")
		}
		if cond == op.BranchNotEqual {
			p.not(a)
		}
		return true
	}
	// The rest are greater(u, v), possibly negated: Less is greater(y, x),
	// GreaterEqual its negation; LessEqual negates greater(x, y).
	u, v := x, y
	switch cond {
	case op.BranchLess, op.BranchGreaterEqual, op.BranchBelow, op.BranchAboveEqual:
		u, v = y, x
	}
	signed := cond <= op.BranchGreater
	if bits == 64 {
		p.greater64(signed, a, u, v)
	} else if signed {
		p.binary(0x66, []byte{0x64, 0x65, 0x66}[size], -1, []string{"pcmpgtb", "pcmpgtw", "pcmpgtd"}[size], false, a, u, v)
	} else {
		// Flip the sign bits of both and compare signed. XMM0 holds the
		// bias, then one operand.
		p.op(0x66, 0x76, 0, 0, "pcmpeqd")
		if bits == 32 {
			p.add(maskFormShift, 0x66, 0x72, 6, 0, 31, "pslld")
		} else {
			p.add(maskFormShift, 0x66, 0x71, 6, 0, 15, "psllw")
		}
		if bits == 8 {
			p.op(0x66, 0x63, 0, 0, "packsswb")
		}
		gt, name := []byte{0x64, 0x65, 0x66}[size], []string{"pcmpgtb", "pcmpgtw", "pcmpgtd"}[size]
		if a == v {
			p.op(0x66, 0xef, a, 0, "pxor")
			p.op(0x66, 0xef, 0, u, "pxor")
			p.op(0x66, gt, 0, a, name)
			p.move(a, 0)
		} else {
			p.move(a, u)
			p.op(0x66, 0xef, a, 0, "pxor")
			p.op(0x66, 0xef, 0, v, "pxor")
			p.op(0x66, gt, a, 0, name)
		}
	}
	switch cond {
	case op.BranchGreaterEqual, op.BranchLessEqual, op.BranchAboveEqual, op.BranchBelowEqual:
		p.not(a)
	}
	return true
}

// greater64 plans u > v of 64-bit lanes into a without SSE4.2's PCMPGTQ:
// v < u has the sign bit of d = v - u, unless v and u differ in sign, when
// it has v's (signed) or u's (unsigned). Bitwise, with keep the operand a
// does not overwrite, that is ((v^d) & (u^d)) ^ keep when keep is v and
// the compare signed or keep is u and it unsigned, else ((v^d) | (u^d)) ^
// keep. PSRAD and PSHUFD then spread each quadword's sign bit.
func (p *maskSteps) greater64(signed bool, a, u, v uint8) {
	p.move(0, v)
	p.op(0x66, 0xfb, 0, u, "psubq")
	// a takes one operand xor d; XMM0 then the other (keep) xor d.
	keep := v
	switch a {
	case u:
	case v:
		keep = u
	default:
		p.move(a, u)
	}
	p.op(0x66, 0xef, a, 0, "pxor")
	p.op(0x66, 0xef, 0, keep, "pxor")
	if signed == (keep == v) {
		p.op(0x66, 0xdb, a, 0, "pand")
	} else {
		p.op(0x66, 0xeb, a, 0, "por")
	}
	p.op(0x66, 0xef, a, keep, "pxor")
	p.add(maskFormShift, 0x66, 0x72, 4, a, 31, "psrad")
	p.add(maskForm3, 0x66, 0x70, a, a, 0xf5, "pshufd")
}

// floatCompare plans float lanes x cond y into a with CMPPS or CMPPD.
func (p *maskSteps) floatCompare(bits uint8, cond op.FloatCondition, a, x, y uint8) bool {
	prefix, name := byte(0), "cmpps"
	switch bits {
	case 32:
	case 64:
		prefix, name = 0x66, "cmppd"
	default:
		return false
	}
	const eq, lt, le, unord, neq, nlt, nle, ord = 0, 1, 2, 3, 4, 5, 6, 7
	cmp := func(predicate int, dst, u, v uint8) {
		symmetric := predicate == eq || predicate == unord || predicate == neq || predicate == ord
		p.binary(prefix, 0xc2, predicate, name, symmetric, dst, u, v)
	}
	switch cond {
	case op.FloatEqual, op.FloatNotEqual, op.FloatOrdered, op.FloatUnordered:
		cmp([]int{eq, neq, -1, -1, -1, -1, -1, -1, -1, -1, ord, unord}[cond], a, x, y)
	case op.FloatLess, op.FloatUnorderedGreaterEqual, op.FloatLessEqual, op.FloatUnorderedGreater:
		cmp([]int{lt, nlt, le, nle}[cond-op.FloatLess], a, x, y)
	case op.FloatGreater, op.FloatUnorderedLessEqual, op.FloatGreaterEqual, op.FloatUnorderedLess:
		cmp([]int{lt, nlt, le, nle}[cond-op.FloatGreater], a, y, x)
	case op.FloatOrderedNotEqual, op.FloatUnorderedEqual:
		// Two predicates: XMM0 first, while x and y are intact.
		first, second, join, joinName := ord, neq, byte(0xdb), "pand"
		if cond == op.FloatUnorderedEqual {
			first, second, join, joinName = unord, eq, 0xeb, "por"
		}
		p.move(0, x)
		p.add(maskForm3, prefix, 0xc2, 0, y, first, name)
		cmp(second, a, x, y)
		p.op(0x66, join, a, 0, joinName)
	default:
		return false
	}
	return true
}

// appendMask appends plan's code, and its text lines when lines is not nil.
func appendMask(code []byte, plan maskSteps, lines *[]vectorLine) []byte {
	for _, step := range plan.steps[:plan.n] {
		mark := len(code)
		code = appendSSE(code, step.sseStep)
		if lines == nil {
			continue
		}
		x := func(n uint8) string { return registerName(xmm, uint32(n)) }
		var text string
		switch step.form {
		case maskForm2:
			text = fmt.Sprintf("%s %s, %s", step.name, x(step.dst), x(step.src))
		case maskForm3:
			text = fmt.Sprintf("%s %s, %s, %#x", step.name, x(step.dst), x(step.src), step.imm)
		case maskFormShift:
			text = fmt.Sprintf("%s %s, %d", step.name, x(step.src), step.imm)
		case maskFormGP:
			text = fmt.Sprintf("%s %s, %s", step.name, amd64RegisterNames32[step.dst], x(step.src))
		}
		*lines = append(*lines, vectorLine{len(code) - mark, text})
	}
	return code
}
