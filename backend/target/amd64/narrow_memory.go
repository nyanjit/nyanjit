package amd64

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// NarrowMemory emits a 16/32-bit scalar access. Addresses on strict-alignment
// ISAs must be naturally aligned; the compiler legalizes arbitrary alignment.
// Loads zero-extend, or sign-extend to 64 bits when the folded forms' Arithmetic
// is op.OpSignExtend; stores truncate. A/B are dst/address or address/value.
func (e *ByteAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require((validInstructionRegisters(&i))) {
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
		var ok bool
		e.code, ok = foldedNarrowCode(e.code, i)
		if !ok {
			return machine.ErrUnsupportedOperation
		}
		return nil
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
	if !load && bits == 16 {
		e.code = append(e.code, 0x66)
	}
	rex := byte(0x40)
	if d >= 8 {
		rex |= 4
	}
	if a >= 8 {
		rex |= 1
	}
	if rex != 0x40 {
		e.code = append(e.code, rex)
	}
	opcode := byte(0x89)
	if load {
		opcode = 0x8b
		if bits == 16 {
			e.code = append(e.code, 0x0f)
			opcode = 0xb7
		}
	}
	e.code = append(e.code, opcode)
	base := byte(a & 7)
	mod := byte(0)
	if base == 5 {
		mod = 0x40
	}
	e.code = append(e.code, mod|byte(d&7)<<3|base)
	if base == 4 {
		e.code = append(e.code, 0x24)
	}
	if base == 5 {
		e.code = append(e.code, 0)
	}
	return nil
}

func (e *TextAssembler) NarrowMemory(i machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.NarrowMemory(i) }); err != nil {
		return err
	}
	if e.fpMemory(i) {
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
		var tmp [32]byte
		code, _ := foldedNarrowCode(tmp[:0], i)
		mem := amd64Address(base, index, i.Imm, i.Disp, indexed)
		size := "byte"
		if i.Bits == 16 {
			size = "word"
		}
		if i.Bits == 32 {
			size = "dword"
		}
		if load {
			name, dst := "movzx", amd64RegisterNames32[data]
			if i.Bits == 32 {
				name = "mov"
			}
			if i.Arithmetic == op.OpSignExtend {
				name, dst = "movsx", amd64Name(data)
				if i.Bits == 32 {
					name = "movsxd"
				}
			}
			e.line(len(code), "%s %s, %s ptr %s", name, dst, size, mem)
		} else {
			value := amd64RegisterNames8[data]
			if i.Bits == 16 {
				value = amd64RegisterNames16[data]
			}
			if i.Bits == 32 {
				value = amd64RegisterNames32[data]
			}
			e.line(len(code), "mov %s ptr %s, %s", size, mem, value)
		}
		return nil
	}
	sizeBytes := narrowMemorySize(i)
	if sizeBytes == 0 {
		return machine.ErrUnsupportedOperation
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
		e.line(sizeBytes, "%s %s, %s ptr [%s]", mnemonic, amd64RegisterNames32[i.A], size, amd64Name(i.B))
	} else {
		value := amd64RegisterNames16[i.B]
		if bits == 32 {
			value = amd64RegisterNames32[i.B]
		}
		e.line(sizeBytes, "mov %s ptr [%s], %s", size, amd64Name(i.A), value)
	}
	return nil
}

func narrowMemorySize(i machine.Instruction) int {
	if !i.ByteOrder.Valid() || i.ByteOrder == op.ByteOrderBigEndian {
		return 0
	}
	switch i.Op {
	case machine.OpLoad16, machine.OpLoad32, machine.OpStore16, machine.OpStore32:
	default:
		return 0
	}
	address, data := i.A, i.B
	if i.Op == machine.OpLoad16 || i.Op == machine.OpLoad32 {
		address, data = i.B, i.A
	}
	size := MemorySize(address)
	if address < 8 && data < 8 {
		size--
	} // no REX is needed for 16/32-bit registers
	if i.Op == machine.OpLoad16 || i.Op == machine.OpStore16 {
		size++
	} // MOVZX opcode or operand-size prefix
	return size
}

// foldedNarrowCode appends a MOVZX, MOV, MOVSX, MOVSXD or narrow store with a
// memory operand.
func foldedNarrowCode(code []byte, i machine.Instruction) ([]byte, bool) {
	if i.Bits != 8 && i.Bits != 16 && i.Bits != 32 {
		return code, false
	}
	if !i.ByteOrder.Valid() || i.Bits != 8 && i.ByteOrder == op.ByteOrderBigEndian {
		return code, false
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
	if i.Arithmetic != 0 && (!signed || !load) {
		return code, false
	}
	if indexed {
		if !validIndexed(index, i.Imm, i.Disp) || i.Imm != 1 && i.Imm != uint64(i.Bits/8) {
			return code, false
		}
	} else if int64(i.Disp) < -1<<31 || int64(i.Disp) > 1<<31-1 {
		return code, false
	}
	if !load && i.Bits == 16 {
		code = append(code, 0x66)
	}
	rex := byte(0x40)
	if signed {
		rex |= 8
	}
	if data >= 8 {
		rex |= 4
	}
	if base >= 8 {
		rex |= 1
	}
	if indexed && index >= 8 {
		rex |= 2
	}
	if rex != 0x40 || !load && i.Bits == 8 && data >= 4 {
		code = append(code, rex)
	}
	opcode := byte(0x89)
	if signed {
		if i.Bits == 32 {
			opcode = 0x63
		} else {
			code = append(code, 0x0f)
			opcode = 0xbe | byte(i.Bits/16)
		}
	} else if load {
		if i.Bits == 8 {
			code = append(code, 0x0f)
			opcode = 0xb6
		} else if i.Bits == 16 {
			code = append(code, 0x0f)
			opcode = 0xb7
		} else {
			opcode = 0x8b
		}
	} else if i.Bits == 8 {
		opcode = 0x88
	}
	mode := byte(0)
	if i.Disp == 0 && base&7 != 5 {
		mode = 0
	} else if int64(i.Disp) >= -128 && int64(i.Disp) <= 127 {
		mode = 0x40
	} else {
		mode = 0x80
	}
	if indexed || base&7 == 4 {
		code = append(code, opcode, mode|byte(data&7)<<3|4)
		sib := byte(0x20) | byte(base&7)
		if indexed {
			scale := byte(0)
			if i.Imm == 2 {
				scale = 1
			}
			if i.Imm == 4 {
				scale = 2
			}
			sib = scale<<6 | byte(index&7)<<3 | byte(base&7)
		}
		code = append(code, sib)
	} else {
		code = append(code, opcode, mode|byte(data&7)<<3|byte(base&7))
	}
	if mode == 0x40 {
		code = append(code, byte(i.Disp))
	} else if mode == 0x80 {
		code = appendDisp32(code, uint32(i.Disp))
	}
	return code, true
}
