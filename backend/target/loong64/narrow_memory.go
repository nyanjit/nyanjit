package loong64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// NarrowMemory emits a 16/32-bit scalar access. Addresses on strict-alignment
// ISAs must be naturally aligned; the compiler legalizes arbitrary alignment.
// Loads zero-extend, or sign-extend to 64 bits when the folded forms' Arithmetic
// is op.OpSignExtend; stores truncate. A/B are dst/address or address/value.
func (e *ByteAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require((validInstructionRegisters(i))) {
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
	e.memory(load, bits, d, a, 0)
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
	if i.Arithmetic != 0 && (!signed || !load || backend.IsVectorRegister(data)) {
		return machine.ErrUnsupportedOperation
	}
	// The sign-extending forms are the zero-extending ones less these bits.
	unsigned := uint32(0x02000000)
	if indexed {
		unsigned = 0x00200000
	}
	if !indexed {
		if int64(i.Disp) < -2048 || int64(i.Disp) > 2047 {
			return machine.ErrUnsupportedOperation
		}
		if signed {
			code, name := uint32(0x2a000000)-unsigned, "ld.b"
			if i.Bits == 16 {
				code, name = 0x2a400000-unsigned, "ld.h"
			}
			if i.Bits == 32 {
				code, name = 0x2a800000-unsigned, "ld.w"
			}
			e.emit(code | (uint32(i.Disp)&4095)<<10 | uint32(base)<<5 | uint32(data))
			if !e.sizeOnly {
				e.describe("%s %s, %d(%s)", name, registerSpelling(data), int64(i.Disp), registerSpelling(base))
			}
			return nil
		}
		e.memory(load, i.Bits, data, base, i.Disp)
		return nil
	}
	if i.Disp != 0 || i.Imm != 1 && i.Imm != uint64(i.Bits/8) {
		return machine.ErrUnsupportedOperation
	}
	if i.Imm != 1 {
		if index == 19 {
			return machine.ErrUnsupportedOperation
		}
		if base == 19 || !load && data == 19 {
			return machine.ErrUnsupportedOperation
		}
		e.shift(op.OpShiftLeft, 19, index, uint8(log2(i.Imm)))
		index = 19
	}
	if backend.IsVectorRegister(data) {
		e.fpIndexed(load, i.Bits, data, base, index)
		return nil
	}
	code, name := uint32(0x38200000), "ldx.bu"
	if load {
		if i.Bits == 16 {
			code, name = 0x38240000, "ldx.hu"
		}
		if i.Bits == 32 {
			code, name = 0x38280000, "ldx.wu"
		}
		if signed {
			code, name = code-unsigned, name[:len(name)-1]
		}
	} else {
		code, name = 0x38100000, "stx.b"
		if i.Bits == 16 {
			code, name = 0x38140000, "stx.h"
		}
		if i.Bits == 32 {
			code, name = 0x38180000, "stx.w"
		}
	}
	e.rrr(code, name, data, base, index)
	return nil
}
