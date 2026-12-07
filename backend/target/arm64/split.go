package arm64

import (
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations (OpStackCheck, OpMoreStack) follow Go's
// stacksplit (cmd/internal/obj/arm64/obj7.go): g is X28, g.stackguard0 is
// at [X28, #16], X16 holds the guard and X17 SP-(Imm-128). X16 and X17 are
// scratch in both the Go and the C ABI.

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

const (
	loadGuard     = 0xf9400b90 // LDR X16, [X28, #16]
	compareSP     = 0xeb3063ff // CMP SP, X16 (SUBS XZR, SP, X16, UXTX)
	compareFrame  = 0xeb10023f // CMP X17, X16
	subtractFrame = 0xeb3163f1 // SUBS X17, SP, X17, UXTX
	saveLink      = 0xaa1e03e3 // MOV X3, X30
	conditionLS   = 9
	conditionLO   = 3
)

// splitWords encodes a split prologue operation at pc. The size of
// OpStackCheck depends on Imm alone; with reach, the branches to Disp must
// reach it (B.cond's ±1 MiB), which sizing does not ask.
func splitWords(ins *machine.Instruction, pc int, reach bool) ([]uint32, bool) {
	if ins.Op == machine.OpMoreStack {
		a := uint32(ins.A)
		if !validRegister(xn, a) || a == 3 || a == 30 {
			return nil, false
		}
		return []uint32{saveLink, 0xd63f0000 | a<<5}, true // MOV X3, X30; BLR Xa
	}
	if ins.Op != machine.OpStackCheck || ins.Imm > stackCheckLimit {
		return nil, false
	}
	words := make([]uint32, 0, 7)
	ok := true
	branch := func(condition uint32) {
		at := pc + 4*len(words)
		distance := int64(ins.Disp) - int64(at)
		if reach && (ins.Disp > math.MaxInt64/2 || distance%4 != 0 || distance < -(1<<20) || distance >= 1<<20) {
			ok = false
		}
		words = append(words, 0x54000000|uint32(distance/4)&0x7ffff<<5|condition)
	}
	x := uint32(ins.Imm) - 128
	words = append(words, loadGuard)
	switch {
	case ins.Imm <= 128:
		words = append(words, compareSP)
	case ins.Imm <= 4096:
		words = append(words, 0xd1000000|x<<10|31<<5|17, compareFrame) // SUB X17, SP, #x
	default:
		words = append(words,
			0xd2800000|(x&0xffff)<<5|17, // MOVZ X17, #x[0:16]
			0xf2a00000|(x>>16)<<5|17,    // MOVK X17, #x[16:32], LSL #16
			subtractFrame)
		branch(conditionLO) // the subtraction wrapped
		words = append(words, compareFrame)
	}
	branch(conditionLS)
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

// splitText renders a split prologue operation, one line per word.
func (e *TextAssembler) splitText(ins machine.Instruction) {
	if ins.Op == machine.OpMoreStack {
		e.line("mov X3, X30")
		e.line("blr %s", registerName(xn, uint32(ins.A), 64))
		return
	}
	x := ins.Imm - 128
	e.line("ldr X16, [X28, #16]")
	switch {
	case ins.Imm <= 128:
		e.line("cmp SP, X16")
	case ins.Imm <= 4096:
		e.line("sub X17, SP, #%d", x)
		e.line("cmp X17, X16")
	default:
		e.line("movz X17, #0x%x", x&0xffff)
		e.line("movk X17, #0x%x, lsl #16", x>>16)
		e.line("subs X17, SP, X17")
		e.line("b.lo 0x%x", ins.Disp)
		e.line("cmp X17, X16")
	}
	e.line("b.ls 0x%x", ins.Disp)
}
