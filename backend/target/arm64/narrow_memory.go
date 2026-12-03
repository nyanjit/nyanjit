package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"math/bits"
)

// NarrowMemory emits a 16/32-bit scalar access. Addresses on strict-alignment
// ISAs must be naturally aligned; the compiler legalizes arbitrary alignment.
// Loads zero-extend, or sign-extend to 64 bits when the folded forms' Arithmetic
// is op.OpSignExtend; stores truncate. A/B are dst/address or address/value.
func (e *ByteAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require((validInstructionRegisters(&i))) {
		return e.err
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
	code := uint32(0x79000000)
	if bits == 32 {
		code = 0xb9000000
	}
	if load {
		code |= 0x00400000
	}
	if backend.IsVectorRegister(d) {
		code ^= 0x04000000
		d = backend.Register(backend.VectorNumber(d))
	}
	e.words = append(e.words, code|uint32(a)<<5|uint32(d))
	return nil
}

// foldedNarrowMemory emits an unsigned scaled, signed unscaled or indexed
// byte/halfword/word access without changing flags. A sign-extending load
// is LDRSB, LDRSH or LDRSW of the X register.
func (e *ByteAssembler) foldedNarrowMemory(i machine.Instruction) error {
	if i.Bits != 8 && i.Bits != 16 && i.Bits != 32 {
		return machine.ErrUnsupportedOperation
	}
	if !i.ByteOrder.Valid() || i.Bits != 8 && i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	load := i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
	address := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	data, base, index := i.A, i.B, i.C
	if !load {
		base, data, index = i.A, i.B, i.B
		if address {
			data = i.C
		}
	}
	signed := i.Arithmetic == op.OpSignExtend
	if i.Arithmetic != 0 && (!signed || !load || backend.IsVectorRegister(data)) {
		return machine.ErrUnsupportedOperation
	}
	loadBit := uint32(0x00400000)
	if signed {
		loadBit = 0x00800000
	}
	size := uint64(i.Bits / 8)
	var word uint32
	if address {
		if i.Disp != 0 || i.Imm != 1 && i.Imm != size {
			return machine.ErrUnsupportedOperation
		}
		word = 0x38206800
		if load {
			word |= loadBit
		}
		if i.Imm != 1 {
			word |= 1 << 12
		}
		word |= uint32(index) << 16
	} else {
		offset := int64(i.Disp)
		if offset >= 0 && uint64(offset) <= 4095*size && uint64(offset)%size == 0 {
			word = 0x39000000 | uint32(uint64(offset)/size)<<10
		} else if offset >= -256 && offset <= 255 {
			word = 0x38000000 | (uint32(offset)&0x1ff)<<12
		} else {
			return machine.ErrUnsupportedOperation
		}
		if load {
			word |= loadBit
		}
	}
	if i.Bits == 16 {
		word |= 0x40000000
	} else if i.Bits == 32 {
		word |= 0x80000000
	}
	if backend.IsVectorRegister(data) {
		word ^= 0x04000000
		data = backend.Register(backend.VectorNumber(data))
	}
	e.words = append(e.words, word|uint32(base)<<5|uint32(data))
	return nil
}

func (e *TextAssembler) NarrowMemory(i machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.NarrowMemory(i) }); err != nil {
		return err
	}
	if i.Op == machine.OpLoadOffset || i.Op == machine.OpStoreOffset || i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress {
		load := i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
		address := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
		data, base, index := i.A, i.B, i.C
		if !load {
			base, data, index = i.A, i.B, i.B
			if address {
				data = i.C
			}
		}
		signed := i.Arithmetic == op.OpSignExtend
		name, width := "str", uint8(32)
		if load {
			name = "ldr"
		}
		if signed {
			name, width = "ldrs", 64
		}
		if i.Bits == 8 {
			name += "b"
		}
		if i.Bits == 16 {
			name += "h"
		}
		if signed && i.Bits == 32 {
			name += "w"
		}
		if address {
			if i.Imm != 1 {
				e.line("%s %s, [%s, %s, lsl #%d]", name, memoryDataName(data, width), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64), bits.TrailingZeros64(i.Imm))
			} else {
				e.line("%s %s, [%s, %s]", name, memoryDataName(data, width), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64))
			}
		} else {
			size := uint64(i.Bits / 8)
			off := int64(i.Disp)
			if off < 0 || uint64(off) > 4095*size || uint64(off)%size != 0 {
				name = name[:2] + "u" + name[2:]
			}
			e.line("%s %s, [%s, #%d]", name, memoryDataName(data, width), registerName(xnOrSP, uint32(base), 64), off)
		}
		return nil
	}
	if !i.ByteOrder.Valid() || i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	switch i.Op {
	case machine.OpLoad16, machine.OpLoad32, machine.OpStore16, machine.OpStore32:
	default:
		return machine.ErrUnsupportedOperation
	}
	load := i.Op == machine.OpLoad16 || i.Op == machine.OpLoad32
	name := "strh"
	if load {
		name = "ldrh"
	}
	if i.Op == machine.OpLoad32 {
		name = "ldr"
	}
	if i.Op == machine.OpStore32 {
		name = "str"
	}
	d, a := i.A, i.B
	if !load {
		d, a = i.B, i.A
	}
	e.line("%s %s, [%s]", name, memoryDataName(d, 32), registerName(xnOrSP, uint32(a), 64))
	return nil
}
