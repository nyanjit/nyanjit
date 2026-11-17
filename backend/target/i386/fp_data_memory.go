package i386

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func fpMemoryData(i machine.Instruction) (backend.Register, bool, bool) {
	switch i.Op {
	case machine.OpLoad32, machine.OpLoad64, machine.OpLoadOffset, machine.OpLoadAddress:
		return i.A, true, backend.IsVectorRegister(i.A)
	case machine.OpStore32, machine.OpStore64, machine.OpStoreOffset:
		return i.B, false, backend.IsVectorRegister(i.B)
	case machine.OpStoreAddress:
		return i.C, false, backend.IsVectorRegister(i.C)
	}
	return 0, false, false
}
func fpMemoryCode(code []byte, i machine.Instruction) ([]byte, bool) {
	clearUnused(&i)
	data, load, ok := fpMemoryData(i)
	if !ok || !validFloatRegisters(data) || !i.ByteOrder.Valid() || i.ByteOrder == op.ByteOrderBigEndian {
		return code, false
	}
	width := i.Bits
	if i.Op == machine.OpLoad32 || i.Op == machine.OpStore32 {
		width = 32
	}
	if width == 0 {
		width = 64
	}
	if width != 32 && width != 64 {
		return code, false
	}
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	base, index := i.B, i.C
	if !load {
		base, index = i.A, i.B
	}
	if !validGeneralRegisters(base) || indexed && (!validGeneralRegisters(index) || !validIndexed(index, i.Imm, i.Disp) || width == 32 && i.Imm != 1 && i.Imm != 4) || !indexed && !fitsWord(i.Disp) {
		return code, false
	}
	data = backend.Register(backend.VectorNumber(data))
	if width == 32 {
		code = append(code, 0xf3, 0x0f)
	} else {
		code = append(code, 0xf2, 0x0f)
	}
	opcode := byte(0x10)
	if !load {
		opcode = 0x11
	}
	if indexed {
		code = appendIndexed(code, opcode, data, base, index, i.Imm, i.Disp)
	} else {
		code = appendBase(code, opcode, data, base, i.Disp)
	}
	return code, true
}
func (e *TextAssembler) fpMemoryRecord(i machine.Instruction) bool {
	clearUnused(&i)
	data, load, ok := fpMemoryData(i)
	if !ok {
		return false
	}
	width := i.Bits
	if i.Op == machine.OpLoad32 || i.Op == machine.OpStore32 {
		width = 32
	}
	if width == 0 {
		width = 64
	}
	mnemonic, size := "movsd", "qword"
	if width == 32 {
		mnemonic, size = "movss", "dword"
	}
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	base, index := i.B, i.C
	if !load {
		base, index = i.A, i.B
	}
	mem := offset(base, i.Disp)
	if indexed {
		mem = address(base, index, i.Imm, i.Disp)
	}
	reg := registerName(xmmField, uint32(backend.VectorNumber(data)))
	if load {
		e.record("%s %s, %s ptr %s", mnemonic, reg, size, mem)
	} else {
		e.record("%s %s ptr %s, %s", mnemonic, size, mem, reg)
	}
	return true
}
