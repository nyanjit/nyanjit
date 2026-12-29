package ebpf

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Registers. r0-r9 are general; r10 is the read-only frame pointer.
const (
	r0 backend.Register = iota
	r1
	r2
	r3
	r4
	r5
	r6
	r7
	r8
	r9
	r10

	// scratch is the one register expansions use; the allocator never
	// assigns it.
	scratch = r9
	// framePointer addresses the frame from its top: slot n of a frame of
	// f bytes is at 8*n - f, so slots ascend in memory as on every target.
	framePointer = r10
)

// maxFrame is the stack an eBPF function may use below r10.
const maxFrame = 512

// ByteAssembler encodes allocated instructions as eBPF (RFC 9669),
// little-endian. It implements machine.Assembler.
type ByteAssembler struct {
	stack   abi.StackPractice
	goHomes int

	code        []byte
	relocations []machine.Relocation
	err         error

	// pc is the PC SetPC gave, which mark is the code length at.
	pc, mark int

	// The pair OpCompareRegister or OpCompareImmediate recorded for the
	// next OpJumpIf: eBPF branches compare as they jump. compareImm is set
	// when the right side is the immediate compareValue.
	compareLeft, compareRight backend.Register
	compareImm                bool
	compareValue              int32

	// signed makes the load memory emits sign-extending (NarrowMemory).
	signed bool

	// frame is the size FrameEnter gave, which slots are addressed in;
	// before one, the largest frame. Instructions are sized alone, so a
	// slot's size never depends on it.
	frame int
}

// NewByteAssembler returns an assembler for a frame on the platform stack.
// eBPF has no Go ABI, so goHomes must be 0.
func NewByteAssembler(stack abi.StackPractice, goHomes int) *ByteAssembler {
	e := &ByteAssembler{stack: stack, goHomes: goHomes}
	e.require(goHomes == 0 && (stack == abi.StackNoUse || stack == abi.StackPlatform))
	return e
}

// Reset discards the encoded instructions, relocations and error, keeping
// the storage.
func (e *ByteAssembler) Reset() {
	*e = ByteAssembler{stack: e.stack, goHomes: e.goHomes, code: e.code[:0], relocations: e.relocations[:0]}
}

// Err returns the first encoding error.
func (e *ByteAssembler) Err() error { return e.err }

// Bytes returns a copy of the encoded instructions, which a Reset and later
// encoding leave alone, as on every target, or nil after an error.
func (e *ByteAssembler) Bytes() []byte {
	if e.err != nil {
		return nil
	}
	return slices.Clone(e.code)
}

// Relocations returns the symbol sites of the encoded instructions.
func (e *ByteAssembler) Relocations() []machine.Relocation { return e.relocations }

// SetPC sets the PC of the next instruction, a multiple of 8.
func (e *ByteAssembler) SetPC(pc int) {
	if !e.require(pc >= 0 && pc%8 == 0) {
		return
	}
	e.pc, e.mark = pc, len(e.code)
}

// AssembledSize returns the encoded size in bytes.
func (e *ByteAssembler) AssembledSize() int { return len(e.code) }

// here is the PC of the next instruction slot.
func (e *ByteAssembler) here() int { return e.pc + len(e.code) - e.mark }

func (e *ByteAssembler) require(ok bool) bool {
	if !ok && e.err == nil {
		e.err = machine.ErrInvalidInstruction
	}
	return ok && e.err == nil
}

func (e *ByteAssembler) unsupported() {
	if e.err == nil {
		e.err = machine.ErrUnsupportedOperation
	}
}

func (e *ByteAssembler) emit(i insn) { e.code = i.append(e.code) }

// general reports whether every r is a register a value may be in.
func general(rs ...backend.Register) bool {
	for _, r := range rs {
		if r > r9 {
			return false
		}
	}
	return true
}

// unscratched reports whether no r is the scratch register, which the
// expansions that use it would overwrite before reading.
func unscratched(rs ...backend.Register) bool {
	for _, r := range rs {
		if r == scratch {
			return false
		}
	}
	return true
}

// NativeByteOrder is little-endian: explicitly little-endian accesses are
// native ones.
func (e *ByteAssembler) NativeByteOrder() op.ByteOrder { return op.ByteOrderLittleEndian }

// addressing reports whether every r may be an address base: a general
// register or the frame pointer.
func addressing(rs ...backend.Register) bool {
	for _, r := range rs {
		if r > r10 {
			return false
		}
	}
	return true
}

func alu64(operation uint8, dst, src backend.Register) insn {
	return insn{op: classALU64 | operation | sourceX, dst: uint8(dst), src: uint8(src)}
}

func alu64K(operation uint8, dst backend.Register, imm int32) insn {
	return insn{op: classALU64 | operation | sourceK, dst: uint8(dst), imm: imm}
}

func alu32(operation uint8, dst, src backend.Register) insn {
	return insn{op: classALU | operation | sourceX, dst: uint8(dst), src: uint8(src)}
}

func alu32K(operation uint8, dst backend.Register, imm int32) insn {
	return insn{op: classALU | operation | sourceK, dst: uint8(dst), imm: imm}
}

// aluClass is ALU64 for 64-bit operations and ALU for narrower ones: the
// 32-bit forms zero the upper half, and bits above a narrow width are not
// part of the result.
func aluClass(bits uint8) uint8 {
	if bits == 0 || bits == 64 {
		return classALU64
	}
	return classALU
}

func validWidth(bits uint8) bool {
	return bits == 0 || bits == 8 || bits == 16 || bits == 32 || bits == 64
}

// move emits dst = src, nothing when they are the same.
func (e *ByteAssembler) move(dst, src backend.Register) {
	if dst != src {
		e.emit(alu64(aluMov, dst, src))
	}
}

// Constant loads value: a sign-extended 32-bit immediate, a zero-extended
// one, or lddw.
func (e *ByteAssembler) Constant(dst backend.Register, value uint64) {
	if !e.require(general(dst)) {
		return
	}
	switch {
	case fitsInt32(value):
		e.emit(alu64K(aluMov, dst, int32(value)))
	case value <= 0xffffffff:
		e.emit(alu32K(aluMov, dst, int32(uint32(value))))
	default:
		e.lddw(dst, value)
	}
}

func (e *ByteAssembler) lddw(dst backend.Register, value uint64) {
	e.emit(insn{op: classLD | sizeDW | modeIMM, dst: uint8(dst), imm: int32(uint32(value))})
	e.emit(insn{imm: int32(uint32(value >> 32))})
}

// Symbol loads name's 64-bit value with lddw and a RelocEBPFImm64.
func (e *ByteAssembler) Symbol(dst backend.Register, name string) {
	if !e.require(general(dst) && name != "") {
		return
	}
	e.relocations = append(e.relocations, machine.Relocation{Symbol: name, Offset: len(e.code), Encoding: machine.RelocEBPFImm64})
	e.lddw(dst, 0)
}

// Move copies src to dst.
func (e *ByteAssembler) Move(dst, src backend.Register) {
	if !e.require(general(dst, src)) {
		return
	}
	e.move(dst, src)
}

var binaryOps = map[op.Opcode]uint8{
	op.OpAdd: aluAdd, op.OpSub: aluSub, op.OpMul: aluMul,
	op.OpAnd: aluAnd, op.OpOr: aluOr, op.OpXor: aluXor,
}

// Binary emits dst = a operation b. eBPF's ALU is two-address: dst = dst op
// src, so a destination that is b, for a subtraction, goes through the
// scratch register.
func (e *ByteAssembler) Binary(operation op.Opcode, bits uint8, dst, a, b backend.Register) {
	code, ok := binaryOps[operation]
	if !e.require(ok && validWidth(bits) && general(dst, a, b)) {
		return
	}
	class := aluClass(bits)
	two := func(d, s backend.Register) insn {
		return insn{op: class | code | sourceX, dst: uint8(d), src: uint8(s)}
	}
	switch {
	case dst == a:
		e.emit(two(dst, b))
	case dst == b && operation != op.OpSub:
		e.emit(two(dst, a))
	case dst == b:
		if !e.require(unscratched(a)) {
			return
		}
		e.move(scratch, b)
		e.move(dst, a)
		e.emit(two(dst, scratch))
	default:
		e.move(dst, a)
		e.emit(two(dst, b))
	}
}

// BinaryNoFlags is Binary: eBPF has no flags to preserve.
func (e *ByteAssembler) BinaryNoFlags(operation op.Opcode, bits uint8, dst, a, b backend.Register) {
	e.Binary(operation, bits, dst, a, b)
}

// DecrementNoFlags is Decrement.
func (e *ByteAssembler) DecrementNoFlags(dst, src backend.Register) { e.Decrement(dst, src) }

// Decrement emits dst = src - 1.
func (e *ByteAssembler) Decrement(dst, src backend.Register) {
	if !e.require(general(dst, src)) {
		return
	}
	e.move(dst, src)
	e.emit(alu64K(aluAdd, dst, -1))
}

// Narrow zero-extends the low bits of src into dst.
func (e *ByteAssembler) Narrow(dst, src backend.Register, bits uint8) {
	if !e.require(general(dst, src) && bits >= 1 && bits <= 64) {
		return
	}
	switch bits {
	case 64:
		e.move(dst, src)
	case 32:
		e.emit(alu32(aluMov, dst, src))
	case 8, 16:
		e.move(dst, src)
		e.emit(alu64K(aluAnd, dst, int32(1)<<bits-1))
	default:
		e.move(dst, src)
		e.emit(alu64K(aluLsh, dst, int32(64-bits)))
		e.emit(alu64K(aluRsh, dst, int32(64-bits)))
	}
}

// SignExtend sign-extends the low bits of src into dst with two shifts.
func (e *ByteAssembler) SignExtend(dst, src backend.Register, bits uint8) {
	if !e.require(general(dst, src) && bits >= 1 && bits <= 64) {
		return
	}
	e.move(dst, src)
	if bits < 64 {
		e.emit(alu64K(aluLsh, dst, int32(64-bits)))
		e.emit(alu64K(aluArsh, dst, int32(64-bits)))
	}
}

// Shift emits a shift or rotation by a constant count below bits. Logical
// right shifts and narrow rotations read a zero-extended source.
func (e *ByteAssembler) Shift(operation op.Opcode, bits uint8, dst, src backend.Register, count uint8) {
	if bits == 0 {
		bits = 64
	}
	if !e.require(validWidth(bits) && count < bits && general(dst, src)) {
		return
	}
	class := aluClass(bits)
	k := func(code uint8, d backend.Register, n uint8) insn {
		return insn{op: class | code | sourceK, dst: uint8(d), imm: int32(n)}
	}
	switch operation {
	case op.OpShiftLeft:
		e.move(dst, src)
		e.emit(k(aluLsh, dst, count))
	case op.OpShiftRight:
		e.move(dst, src)
		e.emit(k(aluRsh, dst, count))
	case op.OpShiftRightArithmetic:
		e.move(dst, src)
		switch bits {
		case 64, 32:
			e.emit(k(aluArsh, dst, count))
		default:
			e.emit(alu64K(aluLsh, dst, int32(64-bits)))
			e.emit(alu64K(aluArsh, dst, int32(64-bits+count)))
		}
	case op.OpRotateLeft, op.OpRotateRight:
		if operation == op.OpRotateRight && count != 0 {
			count = bits - count
		}
		if count == 0 {
			e.move(dst, src)
			return
		}
		// scratch = src >> (bits-count); dst = src << count | scratch.
		if !e.require(unscratched(src)) {
			return
		}
		e.move(scratch, src)
		e.emit(k(aluRsh, scratch, bits-count))
		e.move(dst, src)
		e.emit(k(aluLsh, dst, count))
		if bits < 32 {
			e.emit(alu64K(aluAnd, dst, int32(1)<<bits-1))
		}
		e.emit(insn{op: class | aluOr | sourceX, dst: uint8(dst), src: uint8(scratch)})
	default:
		e.require(false)
	}
}

// Scaled emits dst = base + index*scale; disp must be 0.
func (e *ByteAssembler) Scaled(dst, base, index backend.Register, scale, disp uint64) {
	if !e.require(general(dst, base, index) && disp == 0 && scale != 0 && fitsInt32(scale)) {
		return
	}
	if scale == 1 {
		e.Binary(op.OpAdd, 64, dst, base, index)
		return
	}
	if !e.require(unscratched(base)) {
		return
	}
	e.scaleIndex(index, scale)
	e.Binary(op.OpAdd, 64, dst, base, scratch)
}

// scaleIndex leaves index*scale in the scratch register.
func (e *ByteAssembler) scaleIndex(index backend.Register, scale uint64) {
	e.move(scratch, index)
	if scale&(scale-1) == 0 {
		n := 0
		for scale>>n != 1 {
			n++
		}
		if n != 0 {
			e.emit(alu64K(aluLsh, scratch, int32(n)))
		}
		return
	}
	e.emit(alu64K(aluMul, scratch, int32(scale)))
}

// SelectValue emits dst = condition != 0 ? ifTrue : ifFalse.
func (e *ByteAssembler) SelectValue(dst, condition, ifTrue, ifFalse backend.Register) {
	if !e.require(general(dst, condition, ifTrue, ifFalse)) {
		return
	}
	e.emit(insn{op: classJMP | jmpJEQ | sourceK, dst: uint8(condition), off: 2})
	e.emit(alu64(aluMov, dst, ifTrue))
	e.emit(insn{op: classJMP | jmpJA, off: 1})
	e.emit(alu64(aluMov, dst, ifFalse))
}

// memory emits one access of size at base+off: a load into reg, or a store
// of reg.
func (e *ByteAssembler) memory(store bool, size uint8, reg, base backend.Register, off int16) {
	if store {
		e.emit(insn{op: classSTX | modeMEM | size, dst: uint8(base), src: uint8(reg), off: off})
		return
	}
	mode := uint8(modeMEM)
	if e.signed {
		mode = modeMEMSX
	}
	e.emit(insn{op: classLDX | mode | size, dst: uint8(reg), src: uint8(base), off: off})
}

// access emits an access at base+disp. A displacement beyond 16 bits is
// added to base in the scratch register.
func (e *ByteAssembler) access(store bool, size uint8, reg, base backend.Register, disp uint64) {
	if fitsInt16(int64(disp)) {
		e.memory(store, size, reg, base, int16(int64(disp)))
		return
	}
	if !e.require(reg != scratch && base != scratch) {
		return
	}
	e.Constant(scratch, disp)
	e.emit(alu64(aluAdd, scratch, base))
	e.memory(store, size, reg, scratch, 0)
}

func (e *ByteAssembler) Load64(dst, address backend.Register) { e.LoadOffset(dst, address, 0) }
func (e *ByteAssembler) Store64(address, value backend.Register) {
	e.StoreOffset(address, value, 0)
}

// Load8 loads a byte, zero-extended.
func (e *ByteAssembler) Load8(dst, address backend.Register) {
	if !e.require(general(dst) && addressing(address)) {
		return
	}
	e.access(false, sizeB, dst, address, 0)
}

// Store8 stores the low byte of value.
func (e *ByteAssembler) Store8(address, value backend.Register) {
	if !e.require(general(value) && addressing(address)) {
		return
	}
	e.access(true, sizeB, value, address, 0)
}

// LoadOffset loads 64 bits from base+disp.
func (e *ByteAssembler) LoadOffset(dst, base backend.Register, disp uint64) {
	if !e.require(general(dst) && addressing(base)) {
		return
	}
	e.access(false, sizeDW, dst, base, disp)
}

// StoreOffset stores 64 bits at base+disp.
func (e *ByteAssembler) StoreOffset(base, value backend.Register, disp uint64) {
	if !e.require(general(value) && addressing(base)) {
		return
	}
	e.access(true, sizeDW, value, base, disp)
}

// indexed emits an access at base + index*scale + disp, the address built in
// the scratch register.
func (e *ByteAssembler) indexed(store bool, size uint8, reg, base, index backend.Register, scale, disp uint64) {
	if !e.require(general(reg, index) && addressing(base) && unscratched(reg, base) && scale != 0 && fitsInt32(scale)) {
		return
	}
	e.scaleIndex(index, scale)
	e.emit(alu64(aluAdd, scratch, base))
	if !fitsInt16(int64(disp)) {
		if !e.require(fitsInt32(disp)) {
			return
		}
		e.emit(alu64K(aluAdd, scratch, int32(disp)))
		disp = 0
	}
	e.memory(store, size, reg, scratch, int16(int64(disp)))
}

func (e *ByteAssembler) LoadAddress(dst, base, index backend.Register, scale, disp uint64) {
	e.indexed(false, sizeDW, dst, base, index, scale, disp)
}

func (e *ByteAssembler) StoreAddress(base, index, value backend.Register, scale, disp uint64) {
	e.indexed(true, sizeDW, value, base, index, scale, disp)
}

// Syscall, CallC, CallGo, SaveLink and RestoreLink have no eBPF form: calls
// are direct (CallSymbol) and there is no link register.
func (e *ByteAssembler) Syscall()        { e.unsupported() }
func (e *ByteAssembler) CallC()          { e.unsupported() }
func (e *ByteAssembler) CallGo()         { e.unsupported() }
func (e *ByteAssembler) SaveLink(int)    { e.unsupported() }
func (e *ByteAssembler) RestoreLink(int) { e.unsupported() }

// CallSymbol calls a function of the program, with a RelocEBPFCall.
func (e *ByteAssembler) CallSymbol(name string) {
	if !e.require(name != "") {
		return
	}
	e.relocations = append(e.relocations, machine.Relocation{Symbol: name, Offset: len(e.code), Encoding: machine.RelocEBPFCall})
	e.emit(insn{op: classJMP | jmpCall, src: pseudoCall})
}

// slotOffset is the frame-pointer offset of slot: 8*slot - frame, with
// the slot inside the frame.
func (e *ByteAssembler) slotOffset(slot int) (int16, bool) {
	frame := e.frame
	if frame == 0 {
		frame = maxFrame
	}
	if slot < 0 || (slot+1)*8 > frame {
		return 0, false
	}
	return int16(8*slot - frame), true
}

// Spill stores src in a frame slot below r10.
func (e *ByteAssembler) Spill(src backend.Register, slot int) {
	off, ok := e.slotOffset(slot)
	if !e.require(general(src) && ok) {
		return
	}
	e.memory(true, sizeDW, src, framePointer, off)
}

// Reload loads a frame slot.
func (e *ByteAssembler) Reload(dst backend.Register, slot int) {
	off, ok := e.slotOffset(slot)
	if !e.require(general(dst) && ok) {
		return
	}
	e.memory(false, sizeDW, dst, framePointer, off)
}

// FrameEnter and FrameLeave emit nothing: the frame below r10 is the VM's.
// FrameEnter sets the frame size slots are addressed in.
func (e *ByteAssembler) FrameEnter(frame int) {
	if e.require(frame >= 0 && frame <= maxFrame && frame%8 == 0) && frame != 0 {
		e.frame = frame
	}
}
func (e *ByteAssembler) FrameLeave(frame int) { e.require(frame >= 0 && frame <= maxFrame) }

// Ret returns r0.
func (e *ByteAssembler) Ret() { e.emit(insn{op: classJMP | jmpExit}) }

// CompareImmediate records reg against value for the next JumpIf, through
// the scratch register when value does not fit 32 bits.
func (e *ByteAssembler) CompareImmediate(reg backend.Register, value int64) {
	if !e.require(general(reg)) {
		return
	}
	// A negative immediate goes through the scratch register too: RFC 9669
	// sign-extends a 64-bit jump's immediate, but rbpf 0.4.3 zero-extends it
	// for the equality and unsigned conditions (TestEBPFRBPFInstructions),
	// so only a register compare means the same on both.
	if fitsInt32(uint64(value)) && value >= 0 {
		e.compareLeft, e.compareImm, e.compareValue = reg, true, int32(value)
		return
	}
	if !e.require(reg != scratch) {
		return
	}
	e.Constant(scratch, uint64(value))
	e.compareLeft, e.compareRight, e.compareImm = reg, scratch, false
}

// Compare records an OpCompareImmediate or OpCompareRegister of any
// comparison mode: the branch's condition chooses signed or unsigned. The
// operands are compared whole, so Bits is 0 or 64.
func (e *ByteAssembler) Compare(i machine.Instruction) error {
	if !e.require(i.Bits == 0 || i.Bits == 64) {
		return e.err
	}
	if i.Op == machine.OpCompareImmediate {
		e.CompareImmediate(i.A, int64(i.Imm))
	} else {
		e.CompareRegister(i.A, i.B)
	}
	return e.err
}

// CompareRegister records left against right for the next JumpIf.
func (e *ByteAssembler) CompareRegister(left, right backend.Register) {
	if !e.require(general(left, right)) {
		return
	}
	e.compareLeft, e.compareRight, e.compareImm = left, right, false
}

var jumpOps = [...]uint8{
	op.BranchEqual: jmpJEQ, op.BranchNotEqual: jmpJNE,
	op.BranchLess: jmpJSLT, op.BranchGreaterEqual: jmpJSGE,
	op.BranchLessEqual: jmpJSLE, op.BranchGreater: jmpJSGT,
	op.BranchBelow: jmpJLT, op.BranchAboveEqual: jmpJGE,
	op.BranchBelowEqual: jmpJLE, op.BranchAbove: jmpJGT,
}

// branchOffset is the instruction offset of target from the slot after the
// branch at here.
func (e *ByteAssembler) branchOffset(target int) (int16, bool) {
	d := int64(target) - int64(e.here()+8)
	if target < 0 || target%8 != 0 || !fitsInt16(d/8) {
		return 0, false
	}
	return int16(d / 8), true
}

// longOffset is the 32-bit instruction offset of target from the slot
// after a gotol that follows skip slots at here.
func (e *ByteAssembler) longOffset(target, skip int) (int32, bool) {
	d := int64(target) - int64(e.here()+8*(skip+1))
	if target < 0 || target%8 != 0 || d/8 != int64(int32(d/8)) {
		return 0, false
	}
	return int32(d / 8), true
}

// JumpForm is Jump, or with long the cpu v4 gotol, which reaches 32 bits of
// instructions.
func (e *ByteAssembler) JumpForm(target int, long bool) {
	if !long {
		e.Jump(target)
		return
	}
	off, ok := e.longOffset(target, 0)
	if !e.require(ok) {
		return
	}
	e.emit(insn{op: classJMP32 | jmpJA, imm: off})
}

// JumpIfRange is JumpIf, or with long the inverted condition over a gotol
// (cpu v4). There is no far form.
func (e *ByteAssembler) JumpIfRange(condition op.BranchCondition, target int, long, far bool) {
	if !e.require(!far) {
		return
	}
	if !long {
		e.JumpIf(condition, target)
		return
	}
	if !e.require(int(condition) < len(jumpOps) && jumpOps[condition^1] != 0 && (condition == op.BranchEqual || jumpOps[condition] != 0)) {
		return
	}
	off, ok := e.longOffset(target, 1)
	if !e.require(ok) {
		return
	}
	e.emit(e.compareBranch(condition^1, 1))
	e.emit(insn{op: classJMP32 | jmpJA, imm: off})
}

// Jump branches to target, within 16 bits of instructions.
func (e *ByteAssembler) Jump(target int) {
	off, ok := e.branchOffset(target)
	if !e.require(ok) {
		return
	}
	e.emit(insn{op: classJMP | jmpJA, off: off})
}

// JumpIf branches on the recorded pair.
func (e *ByteAssembler) JumpIf(condition op.BranchCondition, target int) {
	if !e.require(int(condition) < len(jumpOps) && (condition == op.BranchEqual || jumpOps[condition] != 0)) {
		return
	}
	off, ok := e.branchOffset(target)
	if !e.require(ok) {
		return
	}
	e.emit(e.compareBranch(condition, off))
}

// compareBranch is the conditional branch by off on the recorded pair.
func (e *ByteAssembler) compareBranch(condition op.BranchCondition, off int16) insn {
	i := insn{op: classJMP | jumpOps[condition], dst: uint8(e.compareLeft), off: off}
	if e.compareImm {
		i.op |= sourceK
		i.imm = e.compareValue
	} else {
		i.op |= sourceX
		i.src = uint8(e.compareRight)
	}
	return i
}

// NarrowMemory handles 16- and 32-bit accesses and narrow offset or indexed
// ones. Loads zero-extend, or with Arithmetic op.OpSignExtend are the cpu
// v4 sign-extending loads, which compile asks for only with the "v4"
// extension. Only the native (little-endian) order is accepted.
func (e *ByteAssembler) NarrowMemory(i machine.Instruction) error {
	if !e.require(i.ByteOrder == op.ByteOrderNative || i.ByteOrder == op.ByteOrderLittleEndian) {
		return e.err
	}
	load := i.Op == machine.OpLoad16 || i.Op == machine.OpLoad32 || i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
	if i.Arithmetic != 0 && (i.Arithmetic != op.OpSignExtend || !load) {
		e.unsupported()
		return e.err
	}
	bits := i.Bits
	switch i.Op {
	case machine.OpLoad16, machine.OpStore16:
		bits = 16
	case machine.OpLoad32, machine.OpStore32:
		bits = 32
	}
	var size uint8
	switch bits {
	case 8:
		size = sizeB
	case 16:
		size = sizeH
	case 32:
		size = sizeW
	case 0, 64:
		size = sizeDW
	default:
		e.require(false)
		return e.err
	}
	if i.Arithmetic == op.OpSignExtend {
		if !e.require(size != sizeDW) {
			return e.err
		}
		e.signed = true
		defer func() { e.signed = false }()
	}
	switch i.Op {
	case machine.OpLoad16, machine.OpLoad32:
		if e.require(general(i.A) && addressing(i.B)) {
			e.access(false, size, i.A, i.B, 0)
		}
	case machine.OpStore16, machine.OpStore32:
		if e.require(general(i.B) && addressing(i.A)) {
			e.access(true, size, i.B, i.A, 0)
		}
	case machine.OpLoadOffset:
		if e.require(general(i.A) && addressing(i.B)) {
			e.access(false, size, i.A, i.B, i.Disp)
		}
	case machine.OpStoreOffset:
		if e.require(general(i.B) && addressing(i.A)) {
			e.access(true, size, i.B, i.A, i.Disp)
		}
	case machine.OpLoadAddress:
		e.indexed(false, size, i.A, i.B, i.C, i.Imm, i.Disp)
	case machine.OpStoreAddress:
		e.indexed(true, size, i.C, i.A, i.B, i.Imm, i.Disp)
	default:
		e.require(false)
	}
	return e.err
}
