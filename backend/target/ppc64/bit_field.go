package ppc64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// bitFieldInsert expands OpBitFieldInsert ins: A is B with its Imm bits
// from bit Disp replaced by the low Imm bits of C, as rldimi A, C, Disp,
// 64-Disp-Imm for every Bits. When A differs from B, mr A, B comes first;
// when A is C and not B, C is first copied to r11 (r12 when B or C is r11;
// rejected when B and C are r11 and r12).
func (p *expansion) bitFieldInsert(ins machine.Instruction) error {
	switch ins.Bits {
	case 8, 16, 32, 64:
	default:
		return machine.ErrUnsupportedOperation
	}
	if ins.A >= 32 || ins.B >= 32 || ins.C >= 32 || ins.Imm < 1 || ins.Imm > uint64(ins.Bits) || ins.Disp > uint64(ins.Bits)-ins.Imm {
		return machine.ErrUnsupportedOperation
	}
	c := ins.C
	if ins.A != ins.B {
		if ins.A == ins.C {
			c = 0
			for _, t := range [2]backend.Register{11, 12} {
				if t != ins.B && t != ins.C {
					c = t
					break
				}
			}
			if c == 0 {
				return machine.ErrUnsupportedOperation
			}
			p.move(c, ins.C)
		}
		p.move(ins.A, ins.B)
	}
	p.emit(Instruction{Op: rldimi, A: ins.A, B: c, Shift: uint8(ins.Disp), Mask: uint8(64 - ins.Disp - ins.Imm)})
	return nil
}
