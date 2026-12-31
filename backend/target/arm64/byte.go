package arm64

import (
	"encoding/binary"
	"math/bits"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func NewByteAssembler(stack abi.StackPractice, goHomes int) *ByteAssembler {
	e := &ByteAssembler{stack: stack, goHomes: goHomes}
	e.require(goHomes >= 0 && goHomes <= 4094 && (stack == abi.StackNoUse || stack == abi.StackPlatform))
	return e
}

type ByteAssembler struct {
	crypto      cryptoCPU
	words       []uint32
	relocations []machine.Relocation
	stack       abi.StackPractice
	goHomes     int
	pc          int
	err         error
	lse         bool // encode OpAtomic with FEAT_LSE instead of exclusives
	rcpc        bool // encode acquire loads as FEAT_LRCPC LDAPR instead of LDAR
}

func (e *ByteAssembler) Constant(dst backend.Register, value uint64) {
	if !e.require((validGeneralRegisters(dst))) {
		return
	}

	// Appending in place writes only the length unless the slice grows.
	w, n := immediateWords(uint32(dst), value)
	for i := range n {
		e.words = append(e.words, w[i])
	}
}
func (e *ByteAssembler) Symbol(dst backend.Register, name string) {
	if !e.require((validGeneralRegisters(dst))) {
		return
	}

	e.relocations = append(e.relocations, machine.Relocation{Symbol: name, Offset: len(e.words) * 4, Encoding: machine.RelocARM64WideMoves})
	e.words = append(e.words,
		0xD2800000|uint32(dst),
		0xF2800000|1<<21|uint32(dst),
		0xF2800000|2<<21|uint32(dst),
		0xF2800000|3<<21|uint32(dst),
	)
}

func (e *ByteAssembler) Move(dst, src backend.Register) {
	if !e.require((validGeneralRegisters(dst, src))) {
		return
	}

	if dst != src {
		e.words = append(e.words, 0xAA0003E0|uint32(src)<<16|uint32(dst))
	}
}

func (e *ByteAssembler) Binary(operation op.Opcode, width uint8, dst, left, right backend.Register) {
	e.binary(operation, width, dst, left, right, true)
}

// BinaryNoFlags is selected only after flag liveness proves NZCV dead: it
// encodes ADD, SUB and AND without the S bit.
func (e *ByteAssembler) BinaryNoFlags(operation op.Opcode, width uint8, dst, left, right backend.Register) {
	e.binary(operation, width, dst, left, right, false)
}

func (e *ByteAssembler) binary(operation op.Opcode, width uint8, dst, left, right backend.Register, setFlags bool) {
	if !e.require((validGeneralRegisters(dst, left, right)) && (width == 0 || validWidth(width)) && (validBinary(operation))) {
		return
	}

	word := binaryWord(operation, width, uint32(dst), uint32(left), uint32(right))
	if setFlags {
		word |= binaryFlagBits(operation)
	}
	e.words = append(e.words, word)
}

// binaryFlagBits turns ADD, SUB and AND (shifted register or immediate)
// into ADDS, SUBS and ANDS.
func binaryFlagBits(operation op.Opcode) uint32 {
	switch operation {
	case op.OpAdd, op.OpSub:
		return 1 << 29
	case op.OpAnd:
		return 3 << 29
	}
	return 0
}

func (e *ByteAssembler) BinaryImmediate(operation op.Opcode, width uint8, dst, left backend.Register, value uint64) {
	e.binaryImmediate(operation, width, dst, left, value, true)
}

// BinaryImmediateNoFlags is selected only after flag liveness proves NZCV
// dead. Immediate destinations that name SP cannot encode a write to XZR.
func (e *ByteAssembler) BinaryImmediateNoFlags(operation op.Opcode, width uint8, dst, left backend.Register, value uint64) {
	e.binaryImmediate(operation, width, dst, left, value, false)
}

func immediateDestinationSP(operation op.Opcode, setFlags bool) bool {
	return operation == op.OpOr || operation == op.OpXor || !setFlags && binaryFlagBits(operation) != 0
}

func (e *ByteAssembler) binaryImmediate(operation op.Opcode, width uint8, dst, left backend.Register, value uint64, setFlags bool) {
	if !e.require(operation != op.OpMul) {
		return
	}
	if !e.require((validGeneralRegisters(dst, left)) && (width == 0 || validWidth(width)) && (validBinary(operation))) {
		return
	}
	if dst == overlaidGPRegister && immediateDestinationSP(operation, setFlags) && !e.requireRegister(xn, uint32(dst)) {
		return
	}

	var base uint32
	switch operation {
	case op.OpAnd:
		base = 0x92000000
	case op.OpOr:
		base = 0xB2000000
	case op.OpXor:
		base = 0xD2000000
	}
	if base != 0 {
		encoding, dataWidth, ok := logicalImmediatePlan(width, value)
		if !ok && notImmediate(operation, width, value) {
			e.words = append(e.words, notWord(width, uint32(dst), uint32(left)))
			return
		}
		if !ok {
			e.err = machine.ErrInvalidInstruction
			return
		}
		if dataWidth == 32 {
			base &^= 1 << 31
		}
		if setFlags {
			base |= binaryFlagBits(operation)
		}
		e.words = append(e.words, base|encoding|uint32(left)<<5|uint32(dst))
		return
	}
	effective, immediate, shift, ok := addSubImmediate(operation, width, value)
	if !ok {
		e.err = machine.ErrInvalidInstruction
		return
	}
	base = uint32(0x91000000)
	if effective == op.OpSub {
		base = 0xD1000000
	}
	if width < 64 {
		base &^= 1 << 31
	}
	if setFlags {
		base |= 1 << 29
	}
	e.words = append(e.words, base|(shift/12)<<22|immediate<<10|uint32(left)<<5|uint32(dst))
}
func (e *ByteAssembler) Narrow(dst, src backend.Register, width uint8) {
	if !e.require((validGeneralRegisters(dst, src)) && (width >= 1 && width <= 64)) {
		return
	}

	e.words = append(e.words, 0xD3400000|uint32(width-1)<<10|uint32(src)<<5|uint32(dst))
}

// NarrowInstruction encodes OpNarrow i: A is the Imm bits of B starting at
// bit Disp, zero-extended (UBFX, the UBFM alias). Imm is 1..64 and
// Disp+Imm at most 64; Disp 0 is Narrow.
func (e *ByteAssembler) NarrowInstruction(i machine.Instruction) {
	if !e.require(validGeneralRegisters(i.A, i.B) && i.Imm >= 1 && i.Imm <= 64 && i.Disp <= 64-i.Imm) {
		return
	}

	e.words = append(e.words, 0xD3400000|uint32(i.Disp)<<16|uint32(i.Disp+i.Imm-1)<<10|uint32(i.B)<<5|uint32(i.A))
}
func (e *ByteAssembler) SignExtend(dst, src backend.Register, width uint8) {
	if !e.require((validGeneralRegisters(dst, src)) && (width >= 1 && width <= 64)) {
		return
	}

	e.words = append(e.words, 0x93400000|uint32(width-1)<<10|uint32(src)<<5|uint32(dst))
}

// SignExtendInstruction encodes OpSignExtend i: Bits 32 is SBFM of the W
// registers, which zeroes bits 32-63, from Imm 1..31 bits; Bits 0 or 64 is
// SignExtend.
func (e *ByteAssembler) SignExtendInstruction(i machine.Instruction) {
	if i.Bits != 32 {
		if !e.require(i.Bits == 0 || i.Bits == 64) {
			return
		}
		e.SignExtend(i.A, i.B, uint8(i.Imm))
		return
	}
	if !e.require((validGeneralRegisters(i.A, i.B)) && (i.Imm >= 1 && i.Imm < 32)) {
		return
	}

	e.words = append(e.words, 0x13000000|uint32(i.Imm-1)<<10|uint32(i.B)<<5|uint32(i.A))
}
func (e *ByteAssembler) Decrement(dst, src backend.Register) {
	if !e.require((validGeneralRegisters(dst, src))) {
		return
	}

	e.words = append(e.words, 0xF1000400|uint32(src)<<5|uint32(dst))
}
func (e *ByteAssembler) Shift(operation op.Opcode, width uint8, dst, src backend.Register, count uint8) {
	if !e.require((validGeneralRegisters(dst, src)) && (validWidth(width)) && (count < width) && (validShift(operation))) {
		return
	}

	if !e.require((width == 8 || width == 16 || width == 32 || width == 64) && count < width) {
		return
	}
	base, registerWidth := uint32(0xD3400000), uint32(64)
	if width < 64 {
		base, registerWidth = 0x53000000, 32
	}
	immr, imms := uint32(count), registerWidth-1
	switch operation {
	case op.OpShiftLeft:
		immr = (registerWidth - uint32(count)) % registerWidth
		imms = registerWidth - 1 - uint32(count)
	case op.OpShiftRight:
		// LSR is the UBFM alias with all source bits available.
	case op.OpShiftRightArithmetic:
		base, imms = 0x93400000, uint32(width-1)
		if width == 32 {
			base = 0x13000000
		}
	case op.OpRotateLeft, op.OpRotateRight:
		if operation == op.OpRotateLeft {
			immr = (registerWidth - uint32(count)) % registerWidth
		}
		base = 0x93C00000
		if width == 32 {
			base = 0x13800000
		}
		e.words = append(e.words, base|uint32(src)<<16|immr<<10|uint32(src)<<5|uint32(dst))
		return
	}
	e.words = append(e.words, base|immr<<16|imms<<10|uint32(src)<<5|uint32(dst))
}

func (e *ByteAssembler) Scaled(dst, base, index backend.Register, scale, disp uint64) {
	if !e.require((disp == 0) && (validGeneralRegisters(dst, base, index)) && (scale != 0 && (scale&(scale-1)) == 0)) {
		return
	}

	shift := uint32(bits.TrailingZeros64(scale))
	e.words = append(e.words, 0x8B000000|uint32(index)<<16|shift<<10|uint32(base)<<5|uint32(dst))
}

// scaledOperations are the 32-bit base words and mnemonics of OpScaled's
// operations with a shifted register (LSL): ADD, X-only SUB and logical AND, ORR
// and EOR; bit 31 selects the X form.
var scaledOperations = map[op.Opcode]struct {
	word     uint32
	mnemonic string
}{
	op.OpSub: {0x4B000000, "sub"},
	op.OpAdd: {0x0B000000, "add"}, op.OpAnd: {0x0A000000, "and"}, op.OpOr: {0x2A000000, "orr"}, op.OpXor: {0x4A000000, "eor"},
}

// scaledOperation returns OpScaled's operation: Arithmetic, where unset
// (OpParam) means OpAdd.
func scaledOperation(i *machine.Instruction) (op.Opcode, bool) {
	o := i.Arithmetic
	if o == op.OpParam {
		o = op.OpAdd
	}
	_, ok := scaledOperations[o]
	return o, ok && (o != op.OpSub || i.Bits != 32)
}

// signedIndexWord encodes ADD with an extended register or LDR with
// a signed register offset. ADD treats register 31 as SP in
// the base and destination, unlike the ordinary shifted ADD.
func signedIndexWord(i *machine.Instruction) (uint32, bool) {
	if i.Disp != 0 || !validGeneralRegisters(i.A, i.B, i.C) || !i.ByteOrder.Valid() {
		return 0, false
	}
	regs := uint32(i.C)<<16 | uint32(i.B)<<5 | uint32(i.A)
	switch i.Op {
	case machine.OpScaled:
		if i.ByteOrder == op.ByteOrderNative && i.Bits == 64 && i.A != 31 && i.B != 31 && (i.Arithmetic == 0 || i.Arithmetic == op.OpAdd) && i.Imm > 0 && i.Imm <= 16 && i.Imm&(i.Imm-1) == 0 {
			return 0x8b20c000 | regs | uint32(bits.TrailingZeros64(i.Imm))<<10, true
		}
	case machine.OpLoadAddress:
		if i.Arithmetic != 0 || i.ByteOrder == op.ByteOrderBigEndian {
			return 0, false
		}
		if i.Bits == 16 && i.Imm == 1 {
			return 0x7860c800 | regs, true
		}
		if i.Bits == 32 && i.Imm == 4 {
			return 0xb860d800 | regs, true
		}
		if i.Bits == 64 && i.Imm == 8 {
			return 0xf860d800 | regs, true
		}
	}
	return 0, false
}

// validScaled reports whether OpScaled i encodes: an operation of
// scaledOperations, Bits 0, 32 or 64, a power-of-two Imm (at most 1<<31 in
// the W form), no displacement and general registers.
func validScaled(i *machine.Instruction) bool {
	_, ok := scaledOperation(i)
	return ok && i.Disp == 0 && i.Imm != 0 && i.Imm&(i.Imm-1) == 0 &&
		(i.Bits == 0 || i.Bits == 64 || i.Bits == 32 && i.Imm <= 1<<31) && validGeneralRegisters(i.A, i.B, i.C)
}

// ScaledInstruction encodes OpScaled i: A = B op (C << log2(Imm)), Imm a
// power of two, as ADD, X-only SUB, AND, ORR or EOR with a shifted register
// (Arithmetic; unset is ADD). Bits 32 is the W form, whose result is
// zero-extended; Bits 0 or 64 is the X form. SignedIndex selects ADD
// or OpLoadAddress with a sign-extended W index (signedIndexWord).
func (e *ByteAssembler) ScaledInstruction(i machine.Instruction) {
	if i.SignedIndex {
		word, ok := signedIndexWord(&i)
		if e.require(ok) {
			e.words = append(e.words, word)
		}
		return
	}
	if !e.require(validScaled(&i)) {
		return
	}
	o, _ := scaledOperation(&i)
	word := scaledOperations[o].word | uint32(i.C)<<16 | uint32(bits.TrailingZeros64(i.Imm))<<10 | uint32(i.B)<<5 | uint32(i.A)
	if i.Bits != 32 {
		word |= 1 << 31
	}
	e.words = append(e.words, word)
}

func (e *ByteAssembler) MulAdd(dst, base, index, factor backend.Register) {
	if !e.require((validGeneralRegisters(dst, base, index, factor))) {
		return
	}

	e.words = append(e.words, 0x9B000000|uint32(factor)<<16|uint32(base)<<10|uint32(index)<<5|uint32(dst))
}

func (e *ByteAssembler) SelectValue(dst, condition, ifTrue, ifFalse backend.Register) {
	if !e.requireRegister(xn, uint32(condition)) {
		return
	}
	if !e.require((validGeneralRegisters(dst, condition, ifTrue, ifFalse))) {
		return
	}

	e.words = append(e.words, 0xF100001F|uint32(condition)<<5) // CMP condition, #0
	e.words = append(e.words, 0x9A800000|uint32(ifTrue)<<5|uint32(ifFalse)<<16|1<<12|uint32(dst))
}

func (e *ByteAssembler) SelectFlags(dst, ifTrue, ifFalse backend.Register, condition op.BranchCondition) {
	if !e.require((validGeneralRegisters(dst, ifTrue, ifFalse)) && validBranchCondition(condition)) {
		return
	}

	code, _ := branchConditionCode(condition)
	e.words = append(e.words, 0x9A800000|uint32(ifFalse)<<16|code<<12|uint32(ifTrue)<<5|uint32(dst))
}

func (e *ByteAssembler) Load64(dst, address backend.Register) {
	if !e.require((validFloatRegisters(dst) && validGeneralRegisters(address))) {
		return
	}

	var fp uint32
	if backend.IsVectorRegister(dst) {
		fp = 0x04000000
		dst = backend.Register(backend.VectorNumber(dst))
	}
	e.words = append(e.words, fp^0xF9400000|uint32(address)<<5|uint32(dst))
}

func (e *ByteAssembler) Store64(address, value backend.Register) {
	if !e.require((validGeneralRegisters(address) && validFloatRegisters(value))) {
		return
	}

	var fp uint32
	if backend.IsVectorRegister(value) {
		fp = 0x04000000
		value = backend.Register(backend.VectorNumber(value))
	}
	e.words = append(e.words, fp^0xF9000000|uint32(address)<<5|uint32(value))
}

func (e *ByteAssembler) Load8(dst, address backend.Register) {
	if !e.require((validGeneralRegisters(dst, address))) {
		return
	}

	e.words = append(e.words, 0x39400000|uint32(address)<<5|uint32(dst))
}

func (e *ByteAssembler) Store8(address, value backend.Register) {
	if !e.require((validGeneralRegisters(address, value))) {
		return
	}

	e.words = append(e.words, 0x39000000|uint32(address)<<5|uint32(value))
}

func (e *ByteAssembler) LoadAddress(dst, base, index backend.Register, scale, disp uint64) {
	if !e.require((disp == 0) && (validFloatRegisters(dst) && validGeneralRegisters(base, index)) && (scale == 1 || scale == 8)) {
		return
	}

	shift := uint32(0)
	if scale == 8 {
		shift = 1 << 12
	}
	var fp uint32
	if backend.IsVectorRegister(dst) {
		fp = 0x04000000
		dst = backend.Register(backend.VectorNumber(dst))
	}
	e.words = append(e.words, fp^0xF8606800|uint32(index)<<16|shift|uint32(base)<<5|uint32(dst))
}

func (e *ByteAssembler) StoreAddress(base, index, value backend.Register, scale, disp uint64) {
	if !e.require((disp == 0) && (validGeneralRegisters(base, index) && validFloatRegisters(value)) && (scale == 1 || scale == 8)) {
		return
	}

	shift := uint32(0)
	if scale == 8 {
		shift = 1 << 12
	}
	var fp uint32
	if backend.IsVectorRegister(value) {
		fp = 0x04000000
		value = backend.Register(backend.VectorNumber(value))
	}
	e.words = append(e.words, fp^0xF8206800|uint32(index)<<16|shift|uint32(base)<<5|uint32(value))
}

func (e *ByteAssembler) LoadOffset(dst, base backend.Register, disp uint64) {
	if !e.require((validFloatRegisters(dst) && validGeneralRegisters(base))) {
		return
	}

	if !e.require(int64(disp) >= -256 && int64(disp) <= 255 || disp <= 4095*8 && disp%8 == 0) {
		return
	}
	scaled, unscaled := uint32(0xF9400000), uint32(0xF8400000)
	if backend.IsVectorRegister(dst) {
		scaled ^= 0x04000000
		unscaled ^= 0x04000000
		dst = backend.Register(backend.VectorNumber(dst))
	}
	e.words = append(e.words, arm64BaseOffsetWord(scaled, unscaled, dst, base, disp))
}

func (e *ByteAssembler) StoreOffset(base, value backend.Register, disp uint64) {
	if !e.require((validGeneralRegisters(base) && validFloatRegisters(value))) {
		return
	}

	if !e.require(int64(disp) >= -256 && int64(disp) <= 255 || disp <= 4095*8 && disp%8 == 0) {
		return
	}
	scaled, unscaled := uint32(0xF9000000), uint32(0xF8000000)
	if backend.IsVectorRegister(value) {
		scaled ^= 0x04000000
		unscaled ^= 0x04000000
		value = backend.Register(backend.VectorNumber(value))
	}
	e.words = append(e.words, arm64BaseOffsetWord(scaled, unscaled, value, base, disp))
}

func arm64BaseOffsetWord(scaledOpcode, unscaledOpcode uint32, data, base backend.Register, disp uint64) uint32 {
	offset := int64(disp)
	if offset >= 0 && offset <= 4095*8 && offset%8 == 0 {
		return scaledOpcode | uint32(offset/8)<<10 | uint32(base)<<5 | uint32(data)
	}
	return unscaledOpcode | (uint32(offset)&0x1FF)<<12 | uint32(base)<<5 | uint32(data)
}

func (e *ByteAssembler) Syscall() {
	e.words = append(e.words, 0xD4000001) // SVC #0
}

func (e *ByteAssembler) CallC() {
	e.words = append(e.words, 0xD63F0200) // BLR X16
}
func (e *ByteAssembler) CallGo() { e.CallC() }
func (e *ByteAssembler) SetPC(pc int) {
	if !e.require(pc >= 0 && pc <= int(^uint(0)>>1)-32 && pc%4 == 0) {
		return
	}
	e.pc = pc
}
func (e *ByteAssembler) AssembledSize() int { return len(e.words) * 4 }

// Bytes returns encoded bytes, valid until the next assembler mutation.
// Treat the result as read-only; copy it to retain or modify it.
func (e *ByteAssembler) Bytes() []byte {
	if e.err != nil {
		return nil
	}
	return encodeWords(e.words)
}

// Err returns the first encoding error. An invalid assembler yields no Bytes.
func (e *ByteAssembler) Err() error { return e.err }

func (e *ByteAssembler) validSlot(reg backend.Register, slot int) bool {
	if !validGeneralRegisters(reg) || slot < 0 || slot > 4095 {
		e.err = machine.ErrInvalidInstruction
		return false
	}
	return e.err == nil
}

// Relocations returns read-only borrowed entries valid until the next assembler
// mutation. Copy the slice to retain or modify it.
func (e *ByteAssembler) Relocations() []machine.Relocation { return e.relocations }
func (e *ByteAssembler) SaveLink(slot int) {
	if !e.require((validSlot(slot, e.goHomes))) {
		return
	}

	if e.stack == abi.StackPlatform {
		e.words = append(e.words, 0xF90003FE) // STR X30, [SP]
		return
	}
	e.Spill(30, slot)
}
func (e *ByteAssembler) RestoreLink(slot int) {
	if !e.require((validSlot(slot, e.goHomes))) {
		return
	}

	if e.stack == abi.StackPlatform {
		e.words = append(e.words, 0xF94003FE) // LDR X30, [SP]
		return
	}
	e.Reload(30, slot)
}

func (e *ByteAssembler) Spill(src backend.Register, slot int) {
	if !e.require((validGeneralRegisters(src)) && (validSlot(slot, e.goHomes))) {
		return
	}

	if slot < 0 || slot > 4095 {
		e.err = machine.ErrInvalidInstruction
		return
	}
	base := uint32(8)
	if e.stack == abi.StackPlatform {
		base = 31
		slot += 1 + e.goHomes // LR at 0(SP), Go call homes above it.
	}
	if !e.validSlot(src, slot) {
		return
	}
	e.words = append(e.words, 0xF9000000|uint32(slot)<<10|base<<5|uint32(src))
}

func (e *ByteAssembler) Reload(dst backend.Register, slot int) {
	if !e.require((validGeneralRegisters(dst)) && (validSlot(slot, e.goHomes))) {
		return
	}

	if slot < 0 || slot > 4095 {
		e.err = machine.ErrInvalidInstruction
		return
	}
	base := uint32(8)
	if e.stack == abi.StackPlatform {
		base = 31
		slot += 1 + e.goHomes // LR at 0(SP), Go call homes above it.
	}
	if !e.validSlot(dst, slot) {
		return
	}
	e.words = append(e.words, 0xF9400000|uint32(slot)<<10|base<<5|uint32(dst))
}

// SpillPair stores general registers first and second to spill slots slot
// and slot+1 with one STP, as Spill(first, slot) and Spill(second, slot+1)
// would. The first slot's offset must be within STP's reach (504 bytes);
// other slots are invalid.
func (e *ByteAssembler) SpillPair(first, second backend.Register, slot int) {
	if base, words, ok := e.pairSlot(first, second, slot); ok {
		e.words = append(e.words, 0xA9000000|uint32(words)<<15|uint32(second)<<10|base<<5|uint32(first))
	}
}

// ReloadPair loads spill slots slot and slot+1 into general registers first
// and second with one LDP, as two Reload calls would. first and second must
// differ (LDP into one register is unpredictable); the reach is SpillPair's.
func (e *ByteAssembler) ReloadPair(first, second backend.Register, slot int) {
	if !e.require(first != second) {
		return
	}
	if base, words, ok := e.pairSlot(first, second, slot); ok {
		e.words = append(e.words, 0xA9400000|uint32(words)<<15|uint32(second)<<10|base<<5|uint32(first))
	}
}

// pairSlot returns the base register and the scaled offset of a pair of
// slots from slot, which STP and LDP reach up to 63 words.
func (e *ByteAssembler) pairSlot(first, second backend.Register, slot int) (uint32, int, bool) {
	if !e.require(validGeneralRegisters(first, second) && slot >= 0 && slot <= 63) {
		return 0, 0, false
	}
	base := uint32(8)
	if e.stack == abi.StackPlatform {
		base = 31
		slot += 1 + e.goHomes // LR at 0(SP), Go call homes above it.
	}
	return base, slot, e.require(slot <= 63)
}

// SaveCFloat preserves the AAPCS64 callee-saved low half of D8-D15.
func (e *ByteAssembler) SaveCFloat(reg backend.Register, slot int) {
	if !e.require((validGeneralRegisters(reg)) && (validSlot(slot, e.goHomes))) {
		return
	}

	if !e.require(slot >= 0 && slot <= 4095 && e.goHomes >= 0 && e.goHomes <= 4094) {
		return
	}
	slot += 1 + e.goHomes
	if !e.validSlot(reg, slot) {
		return
	}
	e.words = append(e.words, 0xFD000000|uint32(slot)<<10|31<<5|uint32(reg))
}

func (e *ByteAssembler) RestoreCFloat(reg backend.Register, slot int) {
	if !e.require((validGeneralRegisters(reg)) && (validSlot(slot, e.goHomes))) {
		return
	}

	if !e.require(slot >= 0 && slot <= 4095 && e.goHomes >= 0 && e.goHomes <= 4094) {
		return
	}
	slot += 1 + e.goHomes
	if !e.validSlot(reg, slot) {
		return
	}
	e.words = append(e.words, 0xFD400000|uint32(slot)<<10|31<<5|uint32(reg))
}

// FrameEnter opens a frame in Go's layout (LR at 0(SP), FP at -8(SP)).
// Up to 240 bytes: STR X30, [SP, #-frame]!. Above: the frame is built in
// X17 by SUB steps of 4080 bytes, LR and FP are stored through X17, and SP
// moves once, last. Above 4096 bytes, STR XZR, [X17] after each step but
// the last probes the stack, so a frame larger than a guard page touches
// the guard before anything below it.
func (e *ByteAssembler) FrameEnter(frame int) {
	if !e.require(validFrame(frame)) {
		return
	}

	if frame <= 240 {
		// Match the Go linker: opening the frame and storing LR is atomic.
		e.words = append(e.words, 0xF8000C00|(uint32(-frame)&0x1ff)<<12|31<<5|30)
	} else {
		// Keep SP unchanged until both links have been stored. X17 is not
		// allocated to values and is caller-saved by the platform ABI.
		// Above 4096 bytes, STR XZR, [X17] after each step but the last
		// probes the stack in descending order; LR's store probes the
		// bottom, and SP moves once, after every probe.
		e.words = append(e.words, 0x910003F1) // ADD X17, SP, #0
		e.words = appendProbedSteps(e.words, 17, 17, frame)
		e.words = append(e.words,
			0xF900023E, // STR X30, [X17]
			0xF81F823D, // STUR X29, [X17, #-8]
			0x9100023F, // ADD SP, X17, #0
		)
		e.words = append(e.words, 0xD10023FD) // SUB X29, SP, #8
		return
	}
	e.words = append(e.words,
		0xF81F83FD, // STUR X29, [SP, #-8]
		0xD10023FD, // SUB X29, SP, #8
	)
}
func (e *ByteAssembler) FrameLeave(frame int) {
	if !e.require(validFrame(frame)) {
		return
	}

	e.words = append(e.words, 0xF85F83FD) // LDUR X29, [SP, #-8]
	if frame <= 240 {
		e.words = append(e.words, 0xF8400400|uint32(frame)<<12|31<<5|30) // LDR X30, [SP], #frame
		return
	}
	e.words = append(e.words, 0xF94003FE) // LDR X30, [SP]
	e.words = appendSPAdjust(e.words, frame, false)
}
func (e *ByteAssembler) Ret() { e.words = append(e.words, 0xD65F03C0) }
func (e *ByteAssembler) CompareImmediate(reg backend.Register, value int64) {
	if !e.require((validGeneralRegisters(reg))) {
		return
	}

	operation, immediate, shift, ok := addSubImmediate(op.OpSub, 64, uint64(value))
	if !e.require(ok) {
		return
	}
	base := uint32(0xF100001F)
	if operation == op.OpAdd {
		base = 0xB100001F
	}
	if shift == 12 {
		base |= 1 << 22
	}
	e.words = append(e.words, base|immediate<<10|uint32(reg)<<5)
}
func (e *ByteAssembler) CompareRegister(left, right backend.Register) {
	if !e.require((validGeneralRegisters(left, right))) {
		return
	}

	e.words = append(e.words, 0xEB00001F|uint32(right)<<16|uint32(left)<<5)
}
func (e *ByteAssembler) Jump(target int) {
	if !e.require(e.displacement(e.pc, target, 28, 4)) {
		return
	}
	distance := (target - e.pc) / 4
	e.words = append(e.words, 0x14000000|uint32(distance)&0x3ffffff)
}
func (e *ByteAssembler) JumpIf(condition op.BranchCondition, target int) {
	if !e.require(validBranchCondition(condition)) {
		return
	}

	if !e.require(e.displacement(e.pc, target, 21, 4)) {
		return
	}
	code, _ := branchConditionCode(condition)
	distance := (target - e.pc) / 4
	e.words = append(e.words, 0x54000000|(uint32(distance)&0x7ffff)<<5|code)
}

// JumpIfForm expands a distant conditional into an inverted skip and B.
func (e *ByteAssembler) JumpIfForm(condition op.BranchCondition, target int, long bool) {
	if !e.require(validBranchCondition(condition)) {
		return
	}

	if !e.require(!long || e.displacement(e.pc+4, target, 28, 4)) {
		return
	}
	if !long {
		e.JumpIf(condition, target)
		return
	}
	e.JumpIf(condition^1, e.pc+8)
	distance := (target - (e.pc + 4)) / 4
	e.words = append(e.words, 0x14000000|uint32(distance)&0x3ffffff)
}

func (e *ByteAssembler) BranchZero(reg backend.Register, width uint8, nonzero bool, target int, long bool) {
	if !e.require((validGeneralRegisters(reg)) && (validWidth(width))) {
		return
	}

	if !e.require((!long && e.displacement(e.pc, target, 21, 4)) || (long && e.displacement(e.pc+4, target, 28, 4))) {
		return
	}
	base := uint32(0x34000000)
	if width == 64 {
		base |= 1 << 31
	}
	if nonzero != long {
		base |= 1 << 24
	}
	if long {
		e.words = append(e.words, base|2<<5|uint32(reg))
		distance := (target - (e.pc + 4)) / 4
		e.words = append(e.words, 0x14000000|uint32(distance)&0x3ffffff)
		return
	}
	distance := (target - e.pc) / 4
	e.words = append(e.words, base|(uint32(distance)&0x7ffff)<<5|uint32(reg))
}

func (e *ByteAssembler) BranchBit(reg backend.Register, width uint8, bit uint8, nonzero bool, target int, long bool) {
	if !e.require((validGeneralRegisters(reg)) && (validWidth(width))) {
		return
	}

	if !e.require(bit < width && ((!long && e.displacement(e.pc, target, 16, 4)) || (long && e.displacement(e.pc+4, target, 28, 4)))) {
		return
	}
	base := uint32(0x36000000) | uint32(bit>>5)<<31 | uint32(bit&31)<<19
	if nonzero != long {
		base |= 1 << 24
	}
	if long {
		e.words = append(e.words, base|2<<5|uint32(reg))
		distance := (target - (e.pc + 4)) / 4
		e.words = append(e.words, 0x14000000|uint32(distance)&0x3ffffff)
		return
	}
	distance := (target - e.pc) / 4
	e.words = append(e.words, base|(uint32(distance)&0x3fff)<<5|uint32(reg))
}

func appendSPAdjust(words []uint32, amount int, subtract bool) []uint32 {
	base := uint32(0x910003FF) // ADD SP, SP, #imm
	if subtract {
		base = 0xD10003FF // SUB SP, SP, #imm
	}
	for amount > 0 {
		step := amount
		if step > 4080 {
			step = 4080
		}
		words = append(words, base|uint32(step)<<10)
		amount -= step
	}
	return words
}

// AndNot encodes OpAndNot: d = a &^ b, as BIC (shifted register), which
// writes no flags; the W form, which zeroes bits 32-63, below 64 bits.
func (e *ByteAssembler) AndNot(width uint8, d, a, b backend.Register) {
	if !e.require(validGeneralRegisters(d, a, b) && validWidth(width)) {
		return
	}
	e.words = append(e.words, andNotWord(width, uint32(d), uint32(a), uint32(b)))
}

// andNotWord is BIC rd, rn, rm, the W form below 64 bits.
func andNotWord(width uint8, rd, rn, rm uint32) uint32 {
	w := 0x8A200000 | rm<<16 | rn<<5 | rd
	if width < 64 {
		w &^= 1 << 31
	}
	return w
}

// notImmediate reports whether an XOR with value, which has no logical
// immediate, is MVN: value is all ones in its register, 64 bits or below 64
// bits the 32-bit pattern, as logicalImmediatePlan reads it.
func notImmediate(operation op.Opcode, width uint8, value uint64) bool {
	switch {
	case operation != op.OpXor:
		return false
	case width == 64:
		return value == ^uint64(0)
	}
	return (width == 8 || width == 16 || width == 32) && uint32(value) == 0xffffffff
}

// notWord is MVN rd, rm (ORN rd, ZR, rm), the W form below 64 bits.
func notWord(width uint8, rd, rm uint32) uint32 {
	w := 0xAA2003E0 | rm<<16 | rd
	if width < 64 {
		w &^= 1 << 31
	}
	return w
}

func binaryWord(operation op.Opcode, width uint8, rd, rn, rm uint32) uint32 {
	var base uint32
	switch operation {
	case op.OpAdd:
		base = 0x8B000000
	case op.OpSub:
		base = 0xCB000000
	case op.OpMul:
		base = 0x9B007C00
	case op.OpAnd:
		base = 0x8A000000
	case op.OpOr:
		base = 0xAA000000
	case op.OpXor:
		base = 0xCA000000
	}
	if width != 0 && width < 64 {
		base &^= 1 << 31
	}
	return base | rm<<16 | rn<<5 | rd
}

// appendImmediateWords encodes immediatePlan(value) into rd without
// building the plan.
func appendImmediateWords(words []uint32, rd uint32, value uint64) []uint32 {
	w, n := immediateWords(rd, value)
	return append(words, w[:n]...)
}

// immediateWords returns the MOVZ or MOVN and MOVK words that put value in
// rd, and their count: one W-form MOVN for a value wordMovN builds.
func immediateWords(rd uint32, value uint64) (w [4]uint32, n int) {
	if step, ok := wordMovN(value); ok {
		w[0] = step.word(rd)
		return w, 1
	}
	first, skip := uint32(0xD2800000), uint16(0) // MOVZ over the nonzero halves
	if nonzeroHalves(^value) < nonzeroHalves(value) {
		first, skip = 0x92800000, 0xffff // MOVN over the halves not all ones
	}
	for i := uint32(0); i < 4; i++ {
		half := uint16(value >> (16 * i))
		if half == skip {
			continue
		}
		if n == 0 {
			w[n] = first | i<<21 | uint32(half^skip)<<5 | rd
		} else {
			w[n] = 0xF2800000 | i<<21 | uint32(half)<<5 | rd
		}
		n++
	}
	if n == 0 {
		w[0], n = first|rd, 1
	}
	return w, n
}

func encodeWords(words []uint32) []byte {
	code := make([]byte, len(words)*4)
	for i, word := range words {
		binary.LittleEndian.PutUint32(code[i*4:], word)
	}
	return code
}

// DecrementNoFlags is selected only after flag liveness proves NZCV dead.
func (e *ByteAssembler) DecrementNoFlags(d, s backend.Register) {
	if !e.requireRegister(xn, uint32(d)) {
		return
	}
	if !e.require((validGeneralRegisters(d, s))) {
		return
	}

	e.words = append(e.words, 0xd1000400|uint32(s)<<5|uint32(d))
}

// CallSymbol emits a direct call to symbol name with a PC-relative relocation.
func (e *ByteAssembler) CallSymbol(name string) {
	if !e.require(name != "") {
		return
	}
	e.branchSymbol(name, 0x94000000)
}
func (e *ByteAssembler) branchSymbol(name string, opcode uint32) {
	e.relocations = append(e.relocations, machine.Relocation{Symbol: name, Offset: len(e.words) * 4, Encoding: machine.RelocARM64Branch26})
	e.words = append(e.words, opcode)
}
