package ebpf

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Atomic operations are the BPF_ATOMIC forms, which compile asks for only
// with the "atomics" CPU extension: without it the target runs one thread
// and compile makes atomics plain accesses before selection. Every form is
// fully ordered, whatever the memory order in Imm, as the value-returning
// atomics of the kernel's memory model are:
//   - 32- and 64-bit read-modify-writes are one atomic with fetch, the
//     operand first moved into A, which receives the old value; a load is
//     a fetch-or of 0 and a store an exchange through r0;
//   - compare-and-swap is cmpxchg, which compares with r0 and returns the
//     old value there;
//   - 8- and 16-bit read-modify-writes and compare-and-swap are a cmpxchg
//     loop on the aligned 32-bit word that contains them, with the address
//     in r9, the field's bit offset in A, and r0, r4 and r5 as temporaries;
//   - 8- and 16-bit loads and stores are plain accesses between two fences,
//     each a fetch-or of 0 on the frame's top word through r0.
//
// The atomic is at B + Disp, Disp a signed 16-bit offset.

const (
	// atomicTemp0 and atomicTemp1 are the narrow loops' temporaries beside
	// r0 and r9.
	atomicTemp0 = r4
	atomicTemp1 = r5
)

// atomicOps maps the read-modify-writes to an atomic STX's imm.
var atomicOps = map[op.Opcode]int32{
	op.OpAtomicAdd: aluAdd | atomicFetch, op.OpAtomicOr: aluOr | atomicFetch,
	op.OpAtomicAnd: aluAnd | atomicFetch, op.OpAtomicXor: aluXor | atomicFetch,
	op.OpAtomicSwap: atomicXchg,
}

// atomicTemporaries returns the registers the expansion of OpAtomic ins
// writes besides A and r9.
func atomicTemporaries(ins machine.Instruction) []backend.Register {
	switch {
	case ins.Bits >= 32 && (ins.Arithmetic == op.OpAtomicStore || ins.Arithmetic == op.OpAtomicCompareSwap):
		return []backend.Register{r0}
	case ins.Bits >= 32:
		return nil
	case ins.Arithmetic == op.OpAtomicLoad || ins.Arithmetic == op.OpAtomicStore:
		return []backend.Register{r0}
	}
	return []backend.Register{r0, atomicTemp0, atomicTemp1}
}

// atomicInsn is an atomic STX of size at base+off with src and imm.
func atomicInsn(size uint8, base, src backend.Register, off int16, imm int32) insn {
	return insn{op: classSTX | modeATOMIC | size, dst: uint8(base), src: uint8(src), off: off, imm: imm}
}

// fence emits a fully ordered fetch-or of 0 on the frame's top word, with
// reg as its operand.
func (e *ByteAssembler) fence(reg backend.Register) {
	e.emit(alu64K(aluMov, reg, 0))
	e.emit(atomicInsn(sizeDW, framePointer, reg, -8, aluOr|atomicFetch))
}

// Atomic emits OpAtomic (see the comment above atomicOps).
func (e *ByteAssembler) Atomic(i machine.Instruction) error {
	if !e.require(i.Op == machine.OpAtomic && (i.ByteOrder == op.ByteOrderNative || i.ByteOrder == op.ByteOrderLittleEndian) &&
		validWidth(i.Bits) && i.Bits != 0 && fitsInt16(int64(i.Disp))) {
		return e.err
	}
	d, b, c, r := i.A, i.B, i.C, i.D
	off := int16(int64(i.Disp))
	o := i.Arithmetic
	size := uint8(sizeDW)
	switch i.Bits {
	case 8:
		size = sizeB
	case 16:
		size = sizeH
	case 32:
		size = sizeW
	}
	if !e.require(addressing(b)) {
		return e.err
	}
	if i.Bits >= 32 {
		switch o {
		case op.OpAtomicLoad:
			if e.require(general(d) && d != b) {
				e.emit(alu64K(aluMov, d, 0))
				e.emit(atomicInsn(size, b, d, off, aluOr|atomicFetch))
			}
		case op.OpAtomicStore:
			if e.require(general(c) && b != r0) {
				e.move(r0, c)
				e.emit(atomicInsn(size, b, r0, off, atomicXchg))
			}
		case op.OpAtomicCompareSwap:
			if e.require(general(d, c, r) && b != r0 && r != r0) {
				e.move(r0, c)
				e.emit(atomicInsn(size, b, r, off, atomicCmpxchg))
				e.move(d, r0)
			}
		default:
			if e.require(general(d, c) && d != b) {
				e.move(d, c)
				e.emit(atomicInsn(size, b, d, off, atomicOps[o]))
			}
		}
		return e.err
	}
	switch o {
	case op.OpAtomicLoad:
		if e.require(general(d) && d != r0 && b != r0) {
			e.fence(r0)
			e.memory(false, size, d, b, off)
			e.fence(r0)
		}
		return e.err
	case op.OpAtomicStore:
		if e.require(general(c) && c != r0 && b != r0) {
			e.fence(r0)
			e.memory(true, size, c, b, off)
			e.fence(r0)
		}
		return e.err
	}
	e.narrowAtomic(o, i.Bits, d, b, c, r, off)
	return e.err
}

// narrowAtomic emits an 8- or 16-bit read-modify-write or compare-and-swap
// as a cmpxchg loop on the aligned word at r9: A holds the field's bit
// offset, r0 the word, r4 the field's new value in place (then the word
// expected) and r5 the new word.
func (e *ByteAssembler) narrowAtomic(o op.Opcode, bits uint8, d, b, c, r backend.Register, off int16) {
	cas := o == op.OpAtomicCompareSwap
	reserved := func(x backend.Register) bool {
		return x == r0 || x == atomicTemp0 || x == atomicTemp1 || x == scratch
	}
	if !cas {
		r = c
	}
	if !e.require(general(d, c, r) && b != r0 && b != atomicTemp0 && b != atomicTemp1 &&
		!reserved(d) && !reserved(c) && !reserved(r) && d != c && d != r) {
		return
	}
	t, u := atomicTemp0, atomicTemp1
	mask := widthMask(bits)
	e.move(scratch, b)
	if off != 0 {
		e.emit(alu64K(aluAdd, scratch, int32(off)))
	}
	e.emit(alu64(aluMov, d, scratch))
	e.emit(alu64K(aluAnd, d, 3))
	e.emit(alu64K(aluLsh, d, 3))
	e.emit(alu64K(aluAnd, scratch, -4))
	e.emit(insn{op: classLDX | modeMEM | sizeW, dst: uint8(r0), src: uint8(scratch)})
	loop := len(e.code)
	// t = the old field.
	e.emit(alu64(aluMov, t, r0))
	e.emit(alu64(aluRsh, t, d))
	e.emit(alu64K(aluAnd, t, mask))
	exit := -1
	switch o {
	case op.OpAtomicCompareSwap:
		exit = len(e.code)
		e.emit(insn{op: classJMP | jmpJNE | sourceX, dst: uint8(t), src: uint8(c)})
		e.emit(alu64(aluMov, t, r))
	case op.OpAtomicSwap:
		e.emit(alu64(aluMov, t, c))
	case op.OpAtomicAdd:
		e.emit(alu64(aluAdd, t, c))
	case op.OpAtomicAnd:
		e.emit(alu64(aluAnd, t, c))
	case op.OpAtomicOr:
		e.emit(alu64(aluOr, t, c))
	case op.OpAtomicXor:
		e.emit(alu64(aluXor, t, c))
	default:
		e.require(false)
		return
	}
	// t = the new field in place; u = the word with it.
	e.emit(alu64K(aluAnd, t, mask))
	e.emit(alu64(aluLsh, t, d))
	e.emit(alu64(aluMov, u, r0))
	e.emit(alu64(aluRsh, u, d))
	e.emit(alu64K(aluAnd, u, mask))
	e.emit(alu64(aluLsh, u, d))
	e.emit(alu64(aluXor, u, r0))
	e.emit(alu64(aluOr, u, t))
	e.emit(alu64(aluMov, t, r0))
	e.emit(atomicInsn(sizeW, scratch, u, 0, atomicCmpxchg))
	e.emit(insn{op: classJMP | jmpJNE | sourceX, dst: uint8(r0), src: uint8(t), off: int16((loop - len(e.code) - 8) / 8)})
	if exit >= 0 {
		// A mismatch leaves with the word in r0.
		patch := insn{op: classJMP | jmpJNE | sourceX, dst: uint8(t), src: uint8(c), off: int16((len(e.code) - exit - 8) / 8)}
		copy(e.code[exit:], patch.append(nil))
	}
	e.emit(alu64(aluRsh, r0, d))
	e.emit(alu64K(aluAnd, r0, mask))
	e.emit(alu64(aluMov, d, r0))
}
