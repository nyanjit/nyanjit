package loong64

import (
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations (OpStackCheck, OpMoreStack) follow Go's
// stacksplit (cmd/internal/obj/loong64/obj.go): g is R22, g.stackguard0 is
// at 16(R22), R12 holds the guard and R13 SP-(Imm-128). Go uses R20, R24 and
// R30, which the C ABI preserves; R12 and R13 are scratch in both ABIs.
// LoongArch has no flags: SLTU and BEQZ/BNEZ decide.

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

// validSplit checks the fields a split prologue operation reads: Imm up to
// 1 MiB, and an OpMoreStack target that the link moves leave intact (not
// r0, r1, r3 or r31).
func validSplit(i machine.Instruction) bool {
	if i.Op == machine.OpMoreStack {
		return validGeneralRegisters(i.A) && i.A != 0 && i.A != 1 && i.A != 3 && i.A != 31
	}
	return i.Op == machine.OpStackCheck && i.Imm <= stackCheckLimit && i.Disp <= math.MaxInt64/2
}

// split encodes a split prologue operation. OpStackCheck's size depends on
// Imm alone; BEQZ and BNEZ reach Disp within ±4 MiB.
func (e *ByteAssembler) split(i machine.Instruction) {
	if i.Op == machine.OpMoreStack {
		e.rrr(0x00150000, "or", 31, 1, 0) // R31 = R1, the caller's PC
		e.emit(0x4c000001 | uint32(i.A)<<5)
		if !e.sizeOnly {
			e.describe("jirl r1, %s, 0", registerSpelling(i.A))
		}
		return
	}
	start := len(e.plan)
	branch := func(op uint32, name string) {
		from := e.pc + 4*(len(e.plan)-start)
		to := int(i.Disp)
		if !e.displacement(from, to, 23, 4) {
			return
		}
		v := uint32((to - from) >> 2)
		e.emit(op | (v&0xffff)<<10 | 12<<5 | (v >> 16 & 31))
		if !e.sizeOnly {
			e.describe("%s %s, 0x%x", name, registerSpelling(12), to)
		}
	}
	x := int64(i.Imm) - 128
	switch {
	case i.Imm <= 128:
		e.ri(0x28c00000, "ld.d", 12, 22, 16)
		e.rrr(0x00128000, "sltu", 12, 12, 3)
	case x <= 2048:
		e.ri(0x28c00000, "ld.d", 12, 22, 16)
		e.ri(0x02c00000, "addi.d", 13, 3, -x)
		e.rrr(0x00128000, "sltu", 12, 12, 13)
	default:
		e.upper(0x14000000, "lu12i.w", 13, uint64(x>>12))
		e.ri(0x03800000, "ori", 13, 13, x&0xfff)
		e.rrr(0x00118000, "sub.d", 13, 3, 13)
		e.rrr(0x00128000, "sltu", 12, 3, 13) // the subtraction wrapped
		branch(0x44000000, "bnez")
		e.ri(0x28c00000, "ld.d", 12, 22, 16)
		e.rrr(0x00128000, "sltu", 12, 12, 13)
	}
	branch(0x40000000, "beqz")
}
