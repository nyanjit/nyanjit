package amd64

import (
	"encoding/binary"
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations (OpStackCheck, OpMoreStack) follow Go's
// stacksplit (cmd/internal/obj/x86/obj6.go): g is R14, g.stackguard0 is at
// 16(R14), and R11, scratch in both the Go and the C ABI, holds SP-(Imm-128).

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

// splitCode appends the encoding of a split prologue operation at pc to
// code. The size of OpStackCheck depends on Imm alone; with reach, the
// branches to Disp must reach it, which sizing does not ask.
func splitCode(code []byte, ins *machine.Instruction, pc int, reach bool) ([]byte, bool) {
	if ins.Op == machine.OpMoreStack {
		a := byte(ins.A)
		if !validGeneralRegisters(ins.A) || a == 4 {
			return code, false
		}
		if a >= 8 {
			code = append(code, 0x41)
		}
		return append(code, 0xff, 0xd0|a&7), true // CALL a
	}
	if ins.Op != machine.OpStackCheck || ins.Imm > stackCheckLimit {
		return code, false
	}
	start := len(code)
	ok := true
	jump := func(cc byte) {
		end := pc + len(code) - start + 6
		rel := int64(ins.Disp) - int64(end)
		if reach && (ins.Disp > math.MaxInt32 || rel < math.MinInt32 || rel > math.MaxInt32) {
			ok = false
		}
		code = binary.LittleEndian.AppendUint32(append(code, 0x0f, 0x80|cc), uint32(int32(rel)))
	}
	x := int64(ins.Imm) - 128
	compare := []byte{0x4d, 0x3b, 0x5e, 0x10} // CMP R11, [R14+16]
	switch {
	case ins.Imm <= 128:
		code = append(code, 0x49, 0x3b, 0x66, 0x10) // CMP RSP, [R14+16]
	case ins.Imm <= 4096:
		code = append(code, 0x4c, 0x8d, 0x9c, 0x24) // LEA R11, [RSP-x]
		code = binary.LittleEndian.AppendUint32(code, uint32(int32(-x)))
		code = append(code, compare...)
	default:
		code = append(code, 0x49, 0x89, 0xe3, 0x49, 0x81, 0xeb) // MOV R11, RSP; SUB R11, x
		code = binary.LittleEndian.AppendUint32(code, uint32(x))
		jump(0x2) // JB: the subtraction wrapped
		code = append(code, compare...)
	}
	jump(0x6) // JBE
	return code, ok
}

// splitSize is the byte size of a valid split prologue operation, or zero.
func splitSize(ins *machine.Instruction) int {
	var buf [32]byte
	code, ok := splitCode(buf[:0], ins, 0, false)
	if !ok {
		return 0
	}
	return len(code)
}

// splitText renders a split prologue operation at pc, one line per
// instruction.
func (e *TextAssembler) splitText(ins machine.Instruction) {
	if ins.Op == machine.OpMoreStack {
		e.line(splitSize(&ins), "call %s", amd64Name(ins.A))
		return
	}
	x := int64(ins.Imm) - 128
	switch {
	case ins.Imm <= 128:
		e.line(4, "cmp RSP, qword ptr [R14 + 16]")
	case ins.Imm <= 4096:
		e.line(8, "lea R11, [RSP - %d]", x)
		e.line(4, "cmp R11, qword ptr [R14 + 16]")
	default:
		e.line(3, "mov R11, RSP")
		e.line(7, "sub R11, %d", x)
		e.line(6, "jb %#x", ins.Disp)
		e.line(4, "cmp R11, qword ptr [R14 + 16]")
	}
	e.line(6, "jbe %#x", ins.Disp)
}
