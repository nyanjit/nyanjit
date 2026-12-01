package amd64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Saturating narrow and integer minimum and maximum (FORMS batch B) with
// SSE2. Only what SSE2 has, or builds from PCMPGT with XMM0 alone, is
// encoded: narrowing to bytes (signed and unsigned) and signed to
// halfwords, PMINSW/PMAXSW and PMINUB/PMAXUB, and the signed minimum and
// maximum of bytes and words through a compare. The rest (SSE4.1's PACKUSDW,
// PMINSB/D, PMINUW/D and their maxima, 64-bit lanes) is not encoded and the
// engine scalarizes it.

// planNarrowMinMax plans ins with vector operands a, b and c.
func planNarrowMinMax(ins machine.Instruction, a, b, c uint8) (maskSteps, bool) {
	var p maskSteps
	if a == 0 || b == 0 || c == 0 {
		return p, false
	}
	switch ins.Arithmetic {
	case op.OpVNarrowSigned, op.OpVNarrowUnsigned:
		// Bits is the narrow width; PACK puts A's lanes low, C's high.
		switch {
		case ins.Bits == 8 && ins.Arithmetic == op.OpVNarrowSigned:
			p.binary(0x66, 0x63, -1, "packsswb", false, a, b, c)
		case ins.Bits == 8:
			p.binary(0x66, 0x67, -1, "packuswb", false, a, b, c)
		case ins.Bits == 16 && ins.Arithmetic == op.OpVNarrowSigned:
			p.binary(0x66, 0x6b, -1, "packssdw", false, a, b, c)
		default:
			return p, false
		}
	case op.OpMinSigned, op.OpMaxSigned, op.OpMinUnsigned, op.OpMaxUnsigned:
		signed := ins.Arithmetic == op.OpMinSigned || ins.Arithmetic == op.OpMaxSigned
		minimum := ins.Arithmetic == op.OpMinSigned || ins.Arithmetic == op.OpMinUnsigned
		switch {
		case ins.Bits == 16 && signed:
			opcode, name := byte(0xea), "pminsw"
			if !minimum {
				opcode, name = 0xee, "pmaxsw"
			}
			p.binary(0x66, opcode, -1, name, true, a, b, c)
		case ins.Bits == 8 && !signed:
			opcode, name := byte(0xda), "pminub"
			if !minimum {
				opcode, name = 0xde, "pmaxub"
			}
			p.binary(0x66, opcode, -1, name, true, a, b, c)
		case signed && (ins.Bits == 8 || ins.Bits == 32):
			p.selectGreater(minimum, ins.Bits, a, b, c)
		default:
			return p, false
		}
	default:
		return p, false
	}
	return p, true
}

// selectGreater plans the signed minimum (or maximum) of x and y into a:
// XMM0 = x > y, then x ^ ((x ^ y) & XMM0) (y where x is greater), or for a
// maximum x where it is greater. Whichever operand a does not hold stays
// readable, so a recovers the other by XOR with it.
func (p *maskSteps) selectGreater(minimum bool, bits uint8, a, x, y uint8) {
	if x == y {
		p.move(a, x)
		return
	}
	gt, name := byte(0x64), "pcmpgtb"
	if bits == 32 {
		gt, name = 0x66, "pcmpgtd"
	}
	p.move(0, x)
	p.op(0x66, gt, 0, y, name)
	// The result takes the operand where XMM0 is set: y for a minimum,
	// x for a maximum. With a holding keep, the result is
	// keep ^ ((x ^ y) & m), m = XMM0 or its complement.
	keep, other := x, y
	if a == y {
		keep, other = y, x
	}
	// Take XMM0 as is where the result leaves keep: keep is x and the
	// result y (a minimum), or keep is y and the result x (a maximum).
	asIs := (keep == x) == minimum
	p.move(a, keep)
	p.op(0x66, 0xef, a, other, "pxor")
	if asIs {
		p.op(0x66, 0xdb, 0, a, "pand")
	} else {
		p.op(0x66, 0xdf, 0, a, "pandn")
	}
	p.op(0x66, 0xef, a, other, "pxor")
	p.op(0x66, 0xef, a, 0, "pxor")
}
