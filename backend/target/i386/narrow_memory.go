package i386

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// NarrowMemory emits a 16/32-bit scalar access. Addresses on strict-alignment
// ISAs must be naturally aligned; the compiler legalizes arbitrary alignment.
// Loads zero-extend, or for 8 and 16 bits sign-extend to the register when the
// folded forms' Arithmetic is op.OpSignExtend; stores truncate. A/B are
// dst/address or address/value.
func (e *ByteAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require(validInstructionRegisters(i)) {
		return e.err
	}

	if _, _, fp := fpMemoryData(i); fp {
		if i.Arithmetic != 0 && i.Op != machine.OpLoad32 && i.Op != machine.OpStore32 {
			return machine.ErrUnsupportedOperation
		}
		var ok bool
		e.code, ok = fpMemoryCode(e.code, i)
		if !ok {
			return machine.ErrUnsupportedOperation
		}
		return nil
	}
	if i.Op == machine.OpLoadOffset || i.Op == machine.OpStoreOffset || i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress {
		return e.foldedNarrowMemory(i)
	}
	if !i.ByteOrder.Valid() || i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	load := i.Op == machine.OpLoad16 || i.Op == machine.OpLoad32
	bits := uint8(16)
	switch i.Op {
	case machine.OpLoad16, machine.OpStore16:
	case machine.OpLoad32, machine.OpStore32:
		bits = 32
	default:
		return machine.ErrUnsupportedOperation
	}
	d, a := i.A, i.B
	if !load {
		d, a = i.B, i.A
	}
	opcode := byte(0x89)
	if load {
		opcode = 0x8b
		if bits == 16 {
			e.code = append(e.code, 0x0f)
			opcode = 0xb7
		}
	} else if bits == 16 {
		e.code = append(e.code, 0x66)
	}
	e.code = appendBase(e.code, opcode, d, a, 0)
	return nil
}

func (e *ByteAssembler) foldedNarrowMemory(i machine.Instruction) error {
	if i.Bits != 8 && i.Bits != 16 && i.Bits != 32 {
		return machine.ErrUnsupportedOperation
	}
	if !i.ByteOrder.Valid() || i.Bits != 8 && i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	load := i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	data, base, index := i.A, i.B, i.C
	if !load {
		base, data, index = i.A, i.B, i.B
		if indexed {
			data = i.C
		}
	}
	signed := i.Arithmetic == op.OpSignExtend
	if i.Arithmetic != 0 && (!signed || !load || i.Bits == 32) {
		return machine.ErrUnsupportedOperation
	}
	if indexed {
		if !validIndexed(index, i.Imm, i.Disp) || i.Imm != 1 && i.Imm != uint64(i.Bits/8) {
			return machine.ErrUnsupportedOperation
		}
	} else if !fitsWord(i.Disp) {
		return machine.ErrUnsupportedOperation
	}
	if !load && i.Bits == 8 && data >= 4 {
		return machine.ErrUnsupportedOperation
	}
	opcode := byte(0x89)
	if signed {
		e.code = append(e.code, 0x0f)
		opcode = 0xbe | byte(i.Bits/16)
	} else if load {
		if i.Bits == 8 {
			e.code = append(e.code, 0x0f)
			opcode = 0xb6
		} else if i.Bits == 16 {
			e.code = append(e.code, 0x0f)
			opcode = 0xb7
		} else {
			opcode = 0x8b
		}
	} else if i.Bits == 8 {
		opcode = 0x88
	} else if i.Bits == 16 {
		e.code = append(e.code, 0x66)
	}
	if indexed {
		e.code = appendIndexed(e.code, opcode, data, base, index, i.Imm, i.Disp)
	} else {
		e.code = appendBase(e.code, opcode, data, base, i.Disp)
	}
	return nil
}

func (e *TextAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require(validInstructionRegisters(i)) {
		return e.err
	}

	if err := e.ByteAssembler.NarrowMemory(i); err != nil {
		return err
	}
	if e.fpMemoryRecord(i) {
		return nil
	}
	if i.Op == machine.OpLoadOffset || i.Op == machine.OpStoreOffset || i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress {
		load := i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
		indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
		data, base, index := i.A, i.B, i.C
		if !load {
			base, data, index = i.A, i.B, i.B
			if indexed {
				data = i.C
			}
		}
		mem := offset(base, i.Disp)
		if indexed {
			mem = address(base, index, i.Imm, i.Disp)
		}
		size := "byte"
		if i.Bits == 16 {
			size = "word"
		}
		if i.Bits == 32 {
			size = "dword"
		}
		if load {
			mnemonic := "movzx"
			if i.Bits == 32 {
				mnemonic = "mov"
			}
			if i.Arithmetic == op.OpSignExtend {
				mnemonic = "movsx"
			}
			e.record("%s %s, %s ptr %s", mnemonic, name(data), size, mem)
		} else {
			value := name(data)
			if i.Bits == 8 {
				value = registerName(gp8, uint32(data))
			}
			if i.Bits == 16 {
				value = i386RegisterNames16[data]
			}
			e.record("mov %s ptr %s, %s", size, mem, value)
		}
		return nil
	}
	load := i.Op == machine.OpLoad16 || i.Op == machine.OpLoad32
	bits := 16
	if i.Op == machine.OpLoad32 || i.Op == machine.OpStore32 {
		bits = 32
	}
	size := "word"
	if bits == 32 {
		size = "dword"
	}
	if load {
		mnemonic := "movzx"
		if bits == 32 {
			mnemonic = "mov"
		}
		e.record("%s %s, %s ptr [%s]", mnemonic, name(i.A), size, name(i.B))
	} else {
		value := name(i.B)
		if bits == 16 {
			value = []string{"AX", "CX", "DX", "BX", "SP", "BP", "SI", "DI"}[i.B]
		}
		e.record("mov %s ptr [%s], %s", size, name(i.A), value)
	}
	return nil
}
