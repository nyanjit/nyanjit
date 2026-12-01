package amd64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Float lanes (FORMS batch B) with SSE2: binary32 (PS forms) or binary64 (PD
// forms, prefix 66) by Bits. Plans read B and C and write A and XMM0 by
// actual register numbers, as mask plans do (planMask), so every aliasing
// is correct. Conversions between float and integer lanes exist in SSE2 only
// for 32-bit signed lanes; the other conversions are not encoded and the
// engine scalarizes them.

// planFloat plans float lane operation ins with vector operands a, b and c.
func planFloat(ins machine.Instruction, a, b, c uint8) (maskSteps, bool) {
	var p maskSteps
	prefix, ps := byte(0), true
	switch ins.Bits {
	case 32:
	case 64:
		prefix, ps = 0x66, false
	default:
		return p, false
	}
	name := func(s string) string {
		if ps {
			return s + "ps"
		}
		return s + "pd"
	}
	if b == 0 || c == 0 && !isUnaryFloat(ins.Arithmetic) || a == 0 {
		return p, false
	}
	switch ins.Arithmetic {
	case op.OpFAdd:
		p.binary(prefix, 0x58, -1, name("add"), true, a, b, c)
	case op.OpFMul:
		p.binary(prefix, 0x59, -1, name("mul"), true, a, b, c)
	case op.OpFSub:
		p.binary(prefix, 0x5c, -1, name("sub"), false, a, b, c)
	case op.OpFDiv:
		p.binary(prefix, 0x5e, -1, name("div"), false, a, b, c)
	case op.OpFSqrt:
		p.op(prefix, 0x51, a, b, name("sqrt"))
	case op.OpFMin, op.OpFMax:
		p.minMax(ins.Arithmetic == op.OpFMax, prefix, name, a, b, c)
	case op.OpFFromSigned:
		if !ps {
			return p, false
		}
		p.op(0, 0x5b, a, b, "cvtdq2ps")
	case op.OpFFromUnsigned:
		if !ps {
			return p, false
		}
		// The low halfwords convert exactly, and so do the high ones
		// halved; doubling is exact and the one ADDPS rounds once.
		p.move(0, b)
		p.add(maskFormShift, 0x66, 0x72, 6, 0, 16, "pslld")
		p.add(maskFormShift, 0x66, 0x72, 2, 0, 16, "psrld")
		p.move(a, b)
		p.op(0x66, 0xfa, a, 0, "psubd")
		p.op(0, 0x5b, 0, 0, "cvtdq2ps")
		p.add(maskFormShift, 0x66, 0x72, 2, a, 1, "psrld")
		p.op(0, 0x5b, a, a, "cvtdq2ps")
		p.op(0, 0x58, a, a, "addps")
		p.op(0, 0x58, a, 0, "addps")
	case op.OpFToSigned:
		if !ps || ins.Imm > uint64(op.ConversionNative) {
			return p, false
		}
		if op.ConversionSemantics(ins.Imm) == op.ConversionNative {
			// CVTTPS2DQ's own result: 0x80000000 for NaN and out of range.
			p.op(0xf3, 0x5b, a, b, "cvttps2dq")
			break
		}
		// NaN lanes to zero, then lanes that were not negative but convert
		// negative (positive overflow) to 0x7fffffff.
		p.move(a, b)
		p.move(0, a)
		p.add(maskForm3, 0, 0xc2, 0, 0, 0, "cmpps")
		p.op(0, 0x54, a, 0, "andps")
		p.op(0x66, 0xef, 0, a, "pxor")
		p.op(0xf3, 0x5b, a, a, "cvttps2dq")
		p.op(0x66, 0xdb, 0, a, "pand")
		p.add(maskFormShift, 0x66, 0x72, 4, 0, 31, "psrad")
		p.op(0x66, 0xef, a, 0, "pxor")
	default:
		return p, false
	}
	return p, true
}

// isUnaryFloat reports whether float lane operation o reads only B.
func isUnaryFloat(o op.Opcode) bool {
	switch o {
	case op.OpFSqrt, op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned:
		return true
	}
	return false
}

// minMax plans the IEEE 754-2019 minimum or maximum of b and c into a.
// MINPS and MAXPS return their second operand when either is a NaN or both
// are zeros, so the plan takes both orders. A minimum ORs them, which keeps
// -0 and a NaN; a maximum XORs them, ORs that in and subtracts it, which
// turns -0 and +0 into +0 and keeps a NaN. NaN lanes then become the
// default quiet NaN (all ones but the low 22 or 51 bits).
func (p *maskSteps) minMax(max bool, prefix byte, name func(string) string, a, b, c uint8) {
	opcode, mnemonic := byte(0x5d), name("min")
	if max {
		opcode, mnemonic = 0x5f, name("max")
	}
	// XMM0 takes one order while both operands are intact; then a the
	// other.
	if a == c && a != b {
		p.move(0, b)
		p.op(prefix, opcode, 0, c, mnemonic)
		p.op(prefix, opcode, a, b, mnemonic)
	} else {
		p.move(0, c)
		p.op(prefix, opcode, 0, b, mnemonic)
		p.move(a, b)
		p.op(prefix, opcode, a, c, mnemonic)
	}
	if max {
		p.op(prefix, 0x57, a, 0, name("xor"))
		p.op(prefix, 0x56, 0, a, name("or"))
		p.op(prefix, 0x5c, 0, a, name("sub"))
	} else {
		p.op(prefix, 0x56, 0, a, name("or"))
	}
	// a has no NaN where XMM0 has none.
	p.add(maskForm3, prefix, 0xc2, a, 0, 3, name("cmp"))
	p.op(prefix, 0x56, 0, a, name("or"))
	if prefix == 0 {
		p.add(maskFormShift, 0x66, 0x72, 2, a, 10, "psrld")
	} else {
		p.add(maskFormShift, 0x66, 0x73, 2, a, 13, "psrlq")
	}
	p.op(prefix, 0x55, a, 0, name("andn"))
}
