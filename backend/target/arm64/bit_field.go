package arm64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// validBitFieldInsert reports whether OpBitFieldInsert i has a valid width,
// field and registers. Register 31 is WZR/XZR in every field. When A is C
// and not B, a scratch register other than B and C must hold C.
func validBitFieldInsert(i *machine.Instruction) bool {
	switch i.Bits {
	case 8, 16, 32, 64:
	default:
		return false
	}
	if i.A == i.C && i.A != i.B && bitFieldScratch(i) == 0 {
		return false
	}
	return validGeneralRegisters(i.A, i.B, i.C) && i.Imm >= 1 && i.Imm <= uint64(i.Bits) && i.Disp <= uint64(i.Bits)-i.Imm
}

// bitFieldInsertSize is the size of a valid OpBitFieldInsert: the insert,
// a move of B to A when they differ, and a copy of C to the scratch
// register (bitFieldScratch) when A is C.
func bitFieldInsertSize(i *machine.Instruction) int {
	switch {
	case i.A == i.B:
		return 4
	case i.A == i.C:
		return 12
	}
	return 8
}

// bitFieldScratch is the register that holds C when A is C and not B: X16,
// or X17 when B or C is X16, or 0 (none) when B and C are X16 and X17.
func bitFieldScratch(i *machine.Instruction) backend.Register {
	for _, t := range [2]backend.Register{16, 17} {
		if t != i.B && t != i.C {
			return t
		}
	}
	return 0
}

// bitFieldInsertWord is BFM A, C of a field Imm bits wide at bit Disp: BFI,
// or BFXIL when Disp is 0.
func bitFieldInsertWord(bits uint8, a, c backend.Register, imm, disp uint64) uint32 {
	if bits == 64 {
		return 0xB3400000 | uint32(-disp&63)<<16 | uint32(imm-1)<<10 | uint32(c)<<5 | uint32(a)
	}
	return 0x33000000 | uint32(-disp&31)<<16 | uint32(imm-1)<<10 | uint32(c)<<5 | uint32(a)
}

// BitFieldInsert encodes OpBitFieldInsert i: A is B with its Imm bits from
// bit Disp replaced by the low Imm bits of C (BFI, a BFM alias; BFXIL when
// Disp is 0). Bits 8, 16 and 32 use the W form and 64 the X form. When A
// differs from B a MOV A, B comes first; when A is C and not B, C is first
// copied to X16 (X17 when B or C is X16).
func (e *ByteAssembler) BitFieldInsert(i machine.Instruction) {
	if !e.require(validBitFieldInsert(&i)) {
		return
	}
	c := i.C
	if i.A != i.B {
		if i.A == i.C {
			c = bitFieldScratch(&i)
			e.words = append(e.words, 0xAA0003E0|uint32(i.C)<<16|uint32(c))
		}
		e.words = append(e.words, 0xAA0003E0|uint32(i.B)<<16|uint32(i.A))
	}
	e.words = append(e.words, bitFieldInsertWord(i.Bits, i.A, c, i.Imm, i.Disp))
}

// BitFieldInsert encodes OpBitFieldInsert i: A is B with its Imm bits from
// bit Disp replaced by the low Imm bits of C (BFI, a BFM alias; BFXIL when
// Disp is 0). Bits 8, 16 and 32 use the W form and 64 the X form. When A
// differs from B a MOV A, B comes first; when A is C and not B, C is first
// copied to X16 (X17 when B or C is X16).
func (e *TextAssembler) BitFieldInsert(i machine.Instruction) {
	if !e.valid(func(enc *ByteAssembler) { enc.BitFieldInsert(i) }) {
		return
	}
	c := uint32(i.C)
	if i.A != i.B {
		if i.A == i.C {
			c = uint32(bitFieldScratch(&i))
			e.line("mov %s, %s", registerName(xnOrZR, c, 64), registerName(xnOrZR, uint32(i.C), 64))
		}
		e.line("mov %s, %s", registerName(xnOrZR, uint32(i.A), 64), registerName(xnOrZR, uint32(i.B), 64))
	}
	w := uint8(32)
	if i.Bits == 64 {
		w = 64
	}
	if i.Disp == 0 {
		e.line("bfxil %s, %s, #0, #%d", registerName(xnOrZR, uint32(i.A), w), registerName(xnOrZR, c, w), i.Imm)
		return
	}
	e.line("bfi %s, %s, #%d, #%d", registerName(xnOrZR, uint32(i.A), w), registerName(xnOrZR, c, w), i.Disp, i.Imm)
}
