package riscv64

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
	if backend.IsVectorRegister(d) {
		r := uint32(backend.VectorNumber(d))
		if load {
			e.words = append(e.words, iWord(0, uint32(a), 2, r, 7))
		} else {
			e.words = append(e.words, sWord(0, r, uint32(a), 2)^4)
		}
		return nil
	}
	if load {
		f := uint32(5)
		if bits == 32 {
			f = 6
		}
		e.words = append(e.words, iWord(0, uint32(a), f, uint32(d), 3))
	} else {
		f := uint32(1)
		if bits == 32 {
			f = 2
		}
		e.words = append(e.words, sWord(0, uint32(d), uint32(a), f))
	}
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
	if int64(i.Disp) < -2048 || int64(i.Disp) > 2047 {
		return machine.ErrUnsupportedOperation
	}
	if indexed {
		if i.Imm != 1 && index == 30 {
			return machine.ErrUnsupportedOperation
		}
		if !load && data == 30 || i.Imm != 1 && base == 30 {
			return machine.ErrUnsupportedOperation
		}
		if i.Imm != 1 && i.Imm != uint64(i.Bits/8) {
			return machine.ErrUnsupportedOperation
		}
		e.Scaled(30, base, index, i.Imm, 0)
		base = 30
	}
	if backend.IsVectorRegister(data) {
		r := uint32(backend.VectorNumber(data))
		if load {
			e.words = append(e.words, iWord(int64(i.Disp), uint32(base), 2, r, 7))
		} else {
			e.words = append(e.words, sWord(int64(i.Disp), r, uint32(base), 2)^4)
		}
		return nil
	}
	f := uint32(0)
	if i.Bits == 16 {
		f = 1
	}
	if i.Bits == 32 {
		f = 2
	}
	if load && !signed {
		f += 4
	}
	if load {
		e.words = append(e.words, iWord(int64(i.Disp), uint32(base), f, uint32(data), 3))
	} else {
		e.words = append(e.words, sWord(int64(i.Disp), uint32(data), uint32(base), f))
	}
	return nil
}
