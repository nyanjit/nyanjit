package loong64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// validBitFieldInsert reports whether OpBitFieldInsert i has a valid width
// and field, and, when A is C and not B, a scratch register other than B
// and C to hold C.
func validBitFieldInsert(i machine.Instruction) bool {
	if i.A == i.C && i.A != i.B && bitFieldScratch(i) == 0 {
		return false
	}
	return validWidth(i.Bits) && i.Imm >= 1 && i.Imm <= uint64(i.Bits) && i.Disp <= uint64(i.Bits)-i.Imm
}

// bitFieldScratch is the register that holds C when A is C and not B: r20,
// or r19 when B or C is r20, or 0 (none) when B and C are r20 and r19.
func bitFieldScratch(i machine.Instruction) backend.Register {
	for _, t := range [2]backend.Register{20, 19} {
		if t != i.B && t != i.C {
			return t
		}
	}
	return 0
}

// BitFieldInsert encodes OpBitFieldInsert i (bstrins.d A, C, Disp+Imm-1,
// Disp, for every Bits: bstrins.w would sign-extend bit 31). When A differs
// from B, or A, B, r0 comes first; when A is C and not B, C is first copied
// to r20 (r19 when B or C is r20).
func (e *ByteAssembler) BitFieldInsert(i machine.Instruction) {
	if !e.require(validGeneralRegisters(i.A, i.B, i.C) && validBitFieldInsert(i)) {
		return
	}
	c := i.C
	if i.A != i.B {
		if i.A == i.C {
			c = bitFieldScratch(i)
			e.rrr(0x00150000, "or", c, i.C, 0)
		}
		e.rrr(0x00150000, "or", i.A, i.B, 0)
	}
	msb, lsb := i.Disp+i.Imm-1, i.Disp
	e.emit(0x00800000 | uint32(msb)<<16 | uint32(lsb)<<10 | uint32(c)<<5 | uint32(i.A))
	if e.listing {
		e.describe("bstrins.d %s, %s, %d, %d", registerSpelling(i.A), registerSpelling(c), msb, lsb)
	}
}
