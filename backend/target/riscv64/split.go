package riscv64

import (
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations (OpStackCheck, OpMoreStack) follow Go's
// stacksplit (cmd/internal/obj/riscv/obj.go): g is X27, g.stackguard0 is at
// 16(X27), X6 holds the guard and X7 SP-(Imm-128). X6 and X7 are scratch in
// both the Go and the C ABI. Go places its slow path inline; OpStackCheck
// instead skips a JAL to Label, so that Label may be out of line.

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

// splitWords encodes a split prologue operation at pc. The size of
// OpStackCheck depends on Imm alone; with reach, the JAL must reach Disp
// (±1 MiB), which sizing does not ask.
func splitWords(ins *machine.Instruction, pc int, reach bool) ([]uint32, bool) {
	if ins.Op == machine.OpMoreStack {
		a := uint32(ins.A)
		if !validGeneralRegisters(ins.A) || a == 0 || a == 2 {
			return nil, false
		}
		return []uint32{iWord(0, a, 0, 5, 0x67)}, true // JALR X5, 0(a)
	}
	if ins.Op != machine.OpStackCheck || ins.Imm > stackCheckLimit {
		return nil, false
	}
	x := int64(ins.Imm) - 128
	words := make([]uint32, 0, 7)
	words = append(words, iWord(16, 27, 3, 6, 0x03)) // LD X6, 16(X27)
	switch {
	case ins.Imm <= 128:
		words = append(words, bWord(8, 2, 6, 6)) // BLTU X6, X2, +8
	case x <= 2048:
		words = append(words,
			iWord(-x, 2, 0, 7, 0x13), // ADDI X7, X2, -x
			bWord(8, 7, 6, 6))        // BLTU X6, X7, +8
	default:
		hi := (x + 0x800) >> 12
		words = append(words,
			0x37|7<<7|uint32(hi)<<12,       // LUI X7, hi
			iWord(x-hi<<12, 7, 0, 7, 0x13), // ADDI X7, X7, lo
			rWord(0x20, 7, 2, 0, 7, 0x33),  // SUB X7, X2, X7
			bWord(8, 7, 2, 6),              // BLTU X2, X7, +8: wrapped, to the JAL
			bWord(8, 7, 6, 6))              // BLTU X6, X7, +8
	}
	at := pc + 4*len(words)
	distance := int64(ins.Disp) - int64(at)
	ok := !reach || ins.Disp <= math.MaxInt64/2 && distance%2 == 0 && distance >= -(1<<20) && distance < 1<<20
	words = append(words, jWord(int(distance), 0)) // JAL X0, Label
	return words, ok
}

// splitSize is the byte size of a valid split prologue operation, or zero.
func splitSize(ins *machine.Instruction) int {
	words, ok := splitWords(ins, 0, false)
	if !ok {
		return 0
	}
	return 4 * len(words)
}
