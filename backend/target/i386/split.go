package i386

import (
	"encoding/binary"
	"math"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// The split prologue operations (OpStackCheck, OpMoreStack) follow Go's
// stacksplit (cmd/internal/obj/x86/obj6.go) on linux/386: g is read through
// GS, from the word below the thread's TLS block, into ECX, g.stackguard0 is
// at 8(ECX), and EAX holds SP-(Imm-128). Both are scratch in the C ABI.

// stackCheckLimit bounds OpStackCheck's frame, as frame adjustments are.
const stackCheckLimit = 1 << 20

// isSplit reports whether op is a split prologue operation.
func isSplit(op machine.Opcode) bool {
	return op == machine.OpStackCheck || op == machine.OpMoreStack
}

// splitCode appends the encoding of a split prologue operation at pc to
// code. The size of OpStackCheck depends on Imm alone; with reach, its
// branches to Disp must reach it, which sizing does not ask.
func splitCode(code []byte, ins machine.Instruction, pc int, reach bool) ([]byte, bool) {
	clearUnused(&ins)
	if ins.Op == machine.OpMoreStack {
		a := byte(ins.A)
		if !validGeneralRegisters(ins.A) || a == 4 {
			return code, false
		}
		return append(code, 0xff, 0xd0|a), true // CALL a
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
	// MOV ECX, GS:[0]; MOV ECX, [ECX-4]: g.
	code = append(code, 0x65, 0x8b, 0x0d, 0, 0, 0, 0, 0x8b, 0x49, 0xfc)
	switch {
	case ins.Imm <= 128:
		code = append(code, 0x3b, 0x61, 0x08) // CMP ESP, [ECX+8]
	case ins.Imm <= 4096:
		code = append(code, 0x8d, 0x84, 0x24) // LEA EAX, [ESP-x]
		code = binary.LittleEndian.AppendUint32(code, uint32(int32(-x)))
		code = append(code, 0x3b, 0x41, 0x08) // CMP EAX, [ECX+8]
	default:
		code = append(code, 0x89, 0xe0, 0x2d) // MOV EAX, ESP; SUB EAX, x
		code = binary.LittleEndian.AppendUint32(code, uint32(x))
		jump(0x2) // JB: the subtraction wrapped
		code = append(code, 0x3b, 0x41, 0x08)
	}
	jump(0x6) // JBE
	return code, ok
}

// splitSize is the byte size of a valid split prologue operation, or zero.
func splitSize(ins machine.Instruction) int {
	var buf [32]byte
	code, ok := splitCode(buf[:0], ins, 0, false)
	if !ok {
		return 0
	}
	return len(code)
}

// splitText renders a split prologue operation, one line per instruction.
func (e *TextAssembler) splitText(ins machine.Instruction) {
	clearUnused(&ins)
	if ins.Op == machine.OpMoreStack {
		e.record("call %s", name(ins.A))
		return
	}
	x := int64(ins.Imm) - 128
	e.record("mov ECX, dword ptr gs:[0]")
	e.record("mov ECX, dword ptr [ECX - 4]")
	switch {
	case ins.Imm <= 128:
		e.record("cmp ESP, dword ptr [ECX + 8]")
	case ins.Imm <= 4096:
		e.record("lea EAX, [ESP - %d]", x)
		e.record("cmp EAX, dword ptr [ECX + 8]")
	default:
		e.record("mov EAX, ESP")
		e.record("sub EAX, %d", x)
		e.record("jb %#x", ins.Disp)
		e.record("cmp EAX, dword ptr [ECX + 8]")
	}
	e.record("jbe %#x", ins.Disp)
}
