package amd64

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
	if !ok || !validVectorRegister(data) || !i.ByteOrder.Valid() || i.ByteOrder == op.ByteOrderBigEndian {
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
	if !validGeneralRegisters(base) || indexed && (!validGeneralRegisters(index) || !validIndexed(index, i.Imm, i.Disp) || width == 32 && i.Imm != 1 && i.Imm != 4) || !indexed && (int64(i.Disp) < -1<<31 || int64(i.Disp) > 1<<31-1) {
		return code, false
	}
	data = backend.Register(backend.VectorNumber(data))
	if width == 32 {
		code = append(code, 0xf3)
	} else {
		code = append(code, 0xf2)
	}
	rex := byte(0x40)
	if data >= 8 {
		rex |= 4
	}
	if base >= 8 {
		rex |= 1
	}
	if indexed && index >= 8 {
		rex |= 2
	}
	if rex != 0x40 {
		code = append(code, rex)
	}
	opcode := byte(0x10)
	if !load {
		opcode = 0x11
	}
	code = append(code, 0x0f, opcode)
	mode := byte(0)
	if i.Disp != 0 || base&7 == 5 {
		if int64(i.Disp) >= -128 && int64(i.Disp) <= 127 {
			mode = 0x40
		} else {
			mode = 0x80
		}
	}
	if indexed || base&7 == 4 {
		code = append(code, mode|byte(data&7)<<3|4)
		sib := byte(0x20) | byte(base&7)
		if indexed {
			scale := byte(0)
			switch i.Imm {
			case 2:
				scale = 1
			case 4:
				scale = 2
			case 8:
				scale = 3
			}
			sib = scale<<6 | byte(index&7)<<3 | byte(base&7)
		}
		code = append(code, sib)
	} else {
		code = append(code, mode|byte(data&7)<<3|byte(base&7))
	}
	if mode == 0x40 {
		code = append(code, byte(i.Disp))
	} else if mode == 0x80 {
		code = appendDisp32(code, uint32(i.Disp))
	}
	return code, true
}
func (e *TextAssembler) fpMemory(i machine.Instruction) bool {
	clearUnused(&i)
	data, load, ok := fpMemoryData(i)
	if !ok {
		return false
	}
	var buf [32]byte
	code, valid := fpMemoryCode(buf[:0], i)
	if !valid {
		e.valid(func(enc *ByteAssembler) { enc.require(false) })
		return true
	}
	width := i.Bits
	if i.Op == machine.OpLoad32 || i.Op == machine.OpStore32 {
		width = 32
	}
	if width == 0 {
		width = 64
	}
	name, size := "movsd", "qword"
	if width == 32 {
		name, size = "movss", "dword"
	}
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	base, index := i.B, i.C
	if !load {
		base, index = i.A, i.B
	}
	mem := amd64Address(base, index, i.Imm, i.Disp, indexed)
	reg := registerName(xmm, uint32(backend.VectorNumber(data)))
	if load {
		e.line(len(code), "%s %s, %s ptr %s", name, reg, size, mem)
	} else {
		e.line(len(code), "%s %s ptr %s, %s", name, size, mem, reg)
	}
	return true
}
