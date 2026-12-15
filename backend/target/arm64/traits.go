package arm64

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// ReturnAddress identifies the architectural resource holding the return PC.
func (Policy) ReturnAddress() machine.ReturnAddress {
	return machine.ReturnAddress{Resource: machine.Resource{Class: machine.ResourceGeneralRegister, Number: 30}}
}

// NativeByteOrder reports the target's memory order, independent of the host.
func (Policy) NativeByteOrder() op.ByteOrder         { return op.ByteOrderLittleEndian }
func (*ByteAssembler) NativeByteOrder() op.ByteOrder { return op.ByteOrderLittleEndian }
func (*TextAssembler) NativeByteOrder() op.ByteOrder { return op.ByteOrderLittleEndian }

// Integer128Result returns ABI registers in logical low/high word order.
func (p Policy) Integer128Result() ([2]backend.Register, bool) {
	return [2]backend.Register{0, 1}, p.ABIFlavor() == abi.C
}

func validCompareShift(i machine.Instruction) bool {
	return i.Arithmetic == 0 && i.Imm == 0 || i.Arithmetic == op.OpShiftRightArithmetic && i.Bits == 64 && i.Imm < 64
}

// Compare consumes a comparison whose scalar operands have already been
// normalized to the comparison width: 64 bits (Bits 0 or 64), or 32 bits,
// which compares the registers' low words as 32-bit values.
func (e *ByteAssembler) Compare(ins machine.Instruction) error {
	if !e.require((validInstructionRegisters(&ins))) {
		return e.err
	}

	if ins.Op == machine.OpCompareRegister {
		if !validCompareShift(ins) {
			return machine.ErrUnsupportedOperation
		}
		if ins.Arithmetic == op.OpShiftRightArithmetic {
			e.words = append(e.words, 0xeb80001f|uint32(ins.B)<<16|uint32(ins.Imm)<<10|uint32(ins.A)<<5)
			return nil
		}
	}
	if ins.Bits != 0 && ins.Bits != 32 && ins.Bits != 64 {
		return machine.ErrUnsupportedOperation
	}
	if ins.Bits == 32 {
		switch ins.Op {
		case machine.OpCompareImmediate:
			e.compareWordImmediate(ins.A, int64(ins.Imm))
		case machine.OpCompareRegister:
			e.compareWordRegister(ins.A, ins.B)
		default:
			return machine.ErrUnsupportedOperation
		}
		return e.err
	}
	if ins.Op == machine.OpCompareImmediate {
		e.CompareImmediate(ins.A, int64(ins.Imm))
	} else if ins.Op == machine.OpCompareRegister {
		e.CompareRegister(ins.A, ins.B)
	} else {
		return machine.ErrUnsupportedOperation
	}
	return nil
}
func (e *TextAssembler) Compare(ins machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Compare(ins) }); err != nil {
		return err
	}
	if ins.Bits == 32 {
		if ins.Op == machine.OpCompareImmediate {
			e.compareWordImmediate(ins.A, int64(ins.Imm))
		} else {
			e.compareWordRegister(ins.A, ins.B)
		}
		return nil
	}
	if ins.Op == machine.OpCompareImmediate {
		e.CompareImmediate(ins.A, int64(ins.Imm))
	} else if ins.Op == machine.OpCompareRegister {
		if ins.Arithmetic == op.OpShiftRightArithmetic {
			e.line("cmp %s, %s, asr #%d", registerName(xnOrZR, uint32(ins.A), 64), registerName(xnOrZR, uint32(ins.B), 64), ins.Imm)
		} else {
			e.CompareRegister(ins.A, ins.B)
		}
	} else {
		return machine.ErrUnsupportedOperation
	}
	return nil
}
