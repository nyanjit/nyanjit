package ppc64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations follow Go's stacksplit
// (cmd/internal/obj/ppc64/obj9.go): g is R30, g.stackguard0 is at 16(R30).
// R11 holds the guard and R12 SP-(Imm-128); both are scratch in the Go and
// the C ABI (Go uses R22 and R23, which C preserves). They write CR0:
//
//	OpStackCheck, Imm <= 128:   ld r11, 16(r30); cmpld r11, r1; blt +8; b Label
//	OpStackCheck, Imm <= 4096:  ld r11, 16(r30); addi r12, r1, -x;
//	                            cmpld r11, r12; blt +8; b Label
//	OpStackCheck, larger:       lis r12, x>>16; ori r12, r12, x&0xffff;
//	                            cmpld r1, r12; blt +20 (wrapped, to the b);
//	                            subf r12, r12, r1; ld r11, 16(r30);
//	                            cmpld r11, r12; blt +8; b Label
//	OpMoreStack:                mflr r5; mtctr a; bctrl
//
// x is Imm-128, and Label the PC in Disp, which B reaches within ±32 MiB.
// Go places its slow path inline; OpStackCheck skips a B to Label instead,
// so that Label may be out of line.

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

// split expands a split prologue operation at pc.
func (p *expansion) split(ins machine.Instruction, pc int) error {
	if ins.Op == machine.OpMoreStack {
		if a := ins.A; a > 31 || a == 0 || a == 1 || a == 5 {
			return machine.ErrUnsupportedOperation
		}
		p.emit(Instruction{Op: Mflr, A: 5})
		p.emit(Instruction{Op: Mtctr, A: ins.A})
		p.emit(Instruction{Op: Bctrl})
		return nil
	}
	if ins.Imm > stackCheckLimit {
		return machine.ErrInvalidInstruction
	}
	x := int64(ins.Imm) - 128
	start := len(p.instructions)
	load := Instruction{Op: Ld, A: 11, B: 30, Imm: 16}
	switch {
	case ins.Imm <= 128:
		p.emit(load)
		p.emit(Instruction{Op: Cmpl, B: 11, C: 1, Bits: 64})
	case ins.Imm <= 4096:
		p.emit(load)
		p.emit(Instruction{Op: Addi, A: 12, B: 1, Imm: -x})
		p.emit(Instruction{Op: Cmpl, B: 11, C: 12, Bits: 64})
	default:
		p.emit(Instruction{Op: Addis, A: 12, Imm: x >> 16})
		p.emit(Instruction{Op: Ori, A: 12, B: 12, Imm: x & 0xffff})
		p.emit(Instruction{Op: Cmpl, B: 1, C: 12, Bits: 64})
		p.emit(Instruction{Op: Bc, BO: 12, BI: 0, Imm: 20}) // blt: the subtraction wraps
		p.emit(Instruction{Op: Subf, A: 12, B: 1, C: 12})
		p.emit(load)
		p.emit(Instruction{Op: Cmpl, B: 11, C: 12, Bits: 64})
	}
	p.emit(Instruction{Op: Bc, BO: 12, BI: 0, Imm: 8}) // blt: the frame fits
	at := pc + 4*(len(p.instructions)-start)
	p.emit(Instruction{Op: B, Imm: int64(ins.Disp) - int64(at)})
	return nil
}
