package arm64

import (
	"fmt"
	"math/bits"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func NewTextAssembler(stack abi.StackPractice, goHomes int) *TextAssembler {
	return &TextAssembler{stack: stack, goHomes: goHomes}
}

// TextAssembler renders physical instructions as text. A private byte encoder
// checks every operation first, and Err reports its rejection.
type TextAssembler struct {
	crypto  cryptoCPU
	lines   []string
	pc      int
	stack   abi.StackPractice
	goHomes int
	check   *ByteAssembler
	lse     bool // as ByteAssembler.lse
	rcpc    bool // as ByteAssembler.rcpc
}

func (e *TextAssembler) SetPC(pc int) {
	e.pc = pc
	e.encoder().SetPC(pc)
}

// Err reports the first operation the target's byte encoder rejects. A
// rejected operation adds no text, so a listing never shows code that native
// emission would refuse.
func (e *TextAssembler) Err() error { return e.encoder().Err() }

// encoder returns the private byte encoder that validates each operation with
// the same rules as native emission, at the listing's current pc.
func (e *TextAssembler) encoder() *ByteAssembler {
	if e.check == nil {
		e.check = NewByteAssembler(e.stack, e.goHomes)
		e.check.lse, e.check.rcpc = e.lse, e.rcpc
		e.check.crypto = e.crypto
	}
	return e.check
}

func (e *TextAssembler) valid(op func(*ByteAssembler)) bool {
	b := e.encoder()
	if b.Err() != nil {
		return false
	}
	b.SetPC(e.pc)
	op(b)
	return b.Err() == nil
}

func (e *TextAssembler) validErr(op func(*ByteAssembler) error) error {
	b := e.encoder()
	if err := b.Err(); err != nil {
		return err
	}
	b.SetPC(e.pc)
	if err := op(b); err != nil {
		return err
	}
	return b.Err()
}

func (e *TextAssembler) AssembledSize() int { return e.pc }
func (e *TextAssembler) Text() string       { return strings.Join(e.lines, "\n") + "\n" }
func (e *TextAssembler) line(format string, args ...any) {
	e.lines = append(e.lines, fmt.Sprintf("%04x  %s", e.pc, fmt.Sprintf(format, args...)))
	e.pc += 4
}
func (e *TextAssembler) Constant(dst backend.Register, value uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.Constant(dst, value) }) {
		return
	}
	parts := immediatePlan(value)
	for _, part := range parts.parts[:parts.n] {
		width := uint8(64)
		if part.word32 {
			width = 32
		}
		if part.shift == 0 {
			e.line("%s %s, #0x%x", part.op, registerName(xnOrZR, uint32(dst), width), part.imm)
		} else {
			e.line("%s %s, #0x%x, lsl #%d", part.op, registerName(xnOrZR, uint32(dst), width), part.imm, part.shift)
		}
	}
}
func (e *TextAssembler) Symbol(dst backend.Register, name string) {
	if !e.valid(func(enc *ByteAssembler) { enc.Symbol(dst, name) }) {
		return
	}
	e.line("movz %s, #<%s>[0:16]", registerName(xnOrZR, uint32(dst), 64), name)
	for i := 1; i < 4; i++ {
		e.line("movk %s, #<%s>[%d:%d], lsl #%d", registerName(xnOrZR, uint32(dst), 64), name, i*16, (i+1)*16, i*16)
	}
}
func (e *TextAssembler) Move(dst, src backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Move(dst, src) }) {
		return
	}
	if dst != src {
		e.line("mov %s, %s", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64))
	}
}
func (e *TextAssembler) AndNot(width uint8, d, a, b backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.AndNot(width, d, a, b) }) {
		return
	}
	view := uint8(64)
	if width < 64 {
		view = 32
	}
	e.line("bic %s, %s, %s", registerName(xnOrZR, uint32(d), view), registerName(xnOrZR, uint32(a), view), registerName(xnOrZR, uint32(b), view))
}
func (e *TextAssembler) Binary(operation op.Opcode, width uint8, dst, left, right backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Binary(operation, width, dst, left, right) }) {
		return
	}
	e.binary(operation, width, dst, left, right, true)
}

func (e *TextAssembler) BinaryNoFlags(operation op.Opcode, width uint8, dst, left, right backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.BinaryNoFlags(operation, width, dst, left, right) }) {
		return
	}
	e.binary(operation, width, dst, left, right, false)
}

func (e *TextAssembler) binary(operation op.Opcode, width uint8, dst, left, right backend.Register, setFlags bool) {
	register := "X"
	if width != 0 && width < 64 {
		register = "W"
	}
	e.line("%s %s, %s, %s", binaryMnemonic(operation, setFlags), registerNameFor(register, uint32(dst)), registerNameFor(register, uint32(left)), registerNameFor(register, uint32(right)))
}

// binaryMnemonic names the register or logical-immediate form of operation.
func binaryMnemonic(operation op.Opcode, setFlags bool) string {
	switch operation {
	case op.OpAdd:
		if setFlags {
			return "adds"
		}
		return "add"
	case op.OpSub:
		if setFlags {
			return "subs"
		}
		return "sub"
	case op.OpAnd:
		if setFlags {
			return "ands"
		}
		return "and"
	case op.OpMul:
		return "mul"
	case op.OpOr:
		return "orr"
	case op.OpXor:
		return "eor"
	}
	return ""
}

func (e *TextAssembler) BinaryImmediate(operation op.Opcode, width uint8, dst, left backend.Register, value uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.BinaryImmediate(operation, width, dst, left, value) }) {
		return
	}
	e.binaryImmediate(operation, width, dst, left, value, true)
}

func (e *TextAssembler) BinaryImmediateNoFlags(operation op.Opcode, width uint8, dst, left backend.Register, value uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.BinaryImmediateNoFlags(operation, width, dst, left, value) }) {
		return
	}
	e.binaryImmediate(operation, width, dst, left, value, false)
}

func (e *TextAssembler) binaryImmediate(operation op.Opcode, width uint8, dst, left backend.Register, value uint64, setFlags bool) {
	destination := xnOrSP
	if setFlags && binaryFlagBits(operation) != 0 {
		destination = xnOrZR
	}
	viewWidth := uint8(64)
	if operation == op.OpAnd || operation == op.OpOr || operation == op.OpXor {
		_, dataWidth, ok := logicalImmediatePlan(width, value)
		if !ok && notImmediate(operation, width, value) {
			register := "X"
			if width < 64 {
				register = "W"
			}
			e.line("mvn %s, %s", registerNameFor(register, uint32(dst)), registerNameFor(register, uint32(left)))
			return
		}
		if !ok {
			panic("arm64: invalid logical immediate")
		}
		register := "X"
		if dataWidth == 32 {
			register = "W"
			viewWidth = 32
			value = uint64(uint32(value))
		}
		e.line("%s %s, %s, #0x%x", binaryMnemonic(operation, setFlags), registerName(destination, uint32(dst), viewWidth), registerNameFor(register, uint32(left)), value)
		return
	}
	effective, immediate, shift, ok := addSubImmediate(operation, width, value)
	if !ok {
		panic("arm64: invalid arithmetic immediate")
	}
	mnemonic := binaryMnemonic(effective, setFlags)
	if width < 64 {
		viewWidth = 32
	}
	if shift == 0 {
		e.line("%s %s, %s, #%d", mnemonic, registerName(destination, uint32(dst), viewWidth), registerName(xnOrSP, uint32(left), viewWidth), immediate)
	} else {
		e.line("%s %s, %s, #%d, lsl #12", mnemonic, registerName(destination, uint32(dst), viewWidth), registerName(xnOrSP, uint32(left), viewWidth), immediate)
	}
}
func (e *TextAssembler) Decrement(dst, src backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Decrement(dst, src) }) {
		return
	}
	e.line("subs %s, %s, #1", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrSP, uint32(src), 64))
}
func (e *TextAssembler) Narrow(dst, src backend.Register, width uint8) {
	if !e.valid(func(enc *ByteAssembler) { enc.Narrow(dst, src, width) }) {
		return
	}
	e.line("ubfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64), width-1)
}

// NarrowInstruction encodes OpNarrow i: the Imm bits of B from bit Disp,
// zero-extended (UBFX, the UBFM alias).
func (e *TextAssembler) NarrowInstruction(i machine.Instruction) {
	if !e.valid(func(enc *ByteAssembler) { enc.NarrowInstruction(i) }) {
		return
	}
	e.line("ubfx %s, %s, #%d, #%d", registerName(xnOrZR, uint32(i.A), 64), registerName(xnOrZR, uint32(i.B), 64), i.Disp, i.Imm)
}
func (e *TextAssembler) SignExtend(dst, src backend.Register, width uint8) {
	if !e.valid(func(enc *ByteAssembler) { enc.SignExtend(dst, src, width) }) {
		return
	}
	e.line("sbfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64), width-1)
}

// SignExtendInstruction encodes OpSignExtend i: Bits 32 is SBFM of the W
// registers, which zeroes bits 32-63, from Imm 1..31 bits; Bits 0 or 64 is
// SignExtend.
func (e *TextAssembler) SignExtendInstruction(i machine.Instruction) {
	if !e.valid(func(enc *ByteAssembler) { enc.SignExtendInstruction(i) }) {
		return
	}
	width := uint8(64)
	if i.Bits == 32 {
		width = 32
	}
	e.line("sbfm %s, %s, #0, #%d", registerName(xnOrZR, uint32(i.A), width), registerName(xnOrZR, uint32(i.B), width), i.Imm-1)
}
func (e *TextAssembler) Shift(operation op.Opcode, width uint8, dst, src backend.Register, count uint8) {
	if !e.valid(func(enc *ByteAssembler) { enc.Shift(operation, width, dst, src, count) }) {
		return
	}
	register := "X"
	if width < 64 && operation != op.OpShiftRightArithmetic || width == 32 {
		register = "W"
	}
	if operation == op.OpShiftRightArithmetic && width < 32 {
		e.line("sbfm %s, %s, #%d, #%d", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(src), 64), count, width-1)
		return
	}
	mnemonic := map[op.Opcode]string{op.OpShiftLeft: "lsl", op.OpShiftRight: "lsr", op.OpShiftRightArithmetic: "asr", op.OpRotateLeft: "ror", op.OpRotateRight: "ror"}[operation]
	if operation == op.OpRotateLeft {
		count = (width - count) % width
	}
	e.line("%s %s, %s, #%d", mnemonic, registerNameFor(register, uint32(dst)), registerNameFor(register, uint32(src)), count)
}
func (e *TextAssembler) Scaled(dst, base, index backend.Register, scale, disp uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.Scaled(dst, base, index, scale, disp) }) {
		return
	}
	e.line("add %s, %s, %s, lsl #%d", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(base), 64), registerName(xnOrZR, uint32(index), 64), bits.TrailingZeros64(scale))
}

// ScaledInstruction encodes scaled adds, shifts and signed indexed loads as ByteAssembler.ScaledInstruction
// does.
func (e *TextAssembler) ScaledInstruction(i machine.Instruction) {
	if !e.valid(func(enc *ByteAssembler) { enc.ScaledInstruction(i) }) {
		return
	}
	width := uint8(64)
	if i.Bits == 32 {
		width = 32
	}
	if i.SignedIndex {
		shift := bits.TrailingZeros64(i.Imm)
		index := registerName(xnOrZR, uint32(i.C), 32)
		if i.Op == machine.OpLoadAddress && i.Bits == 16 {
			e.line("ldrh %s, [%s, %s, sxtw]", registerName(xnOrZR, uint32(i.A), 32), registerName(xnOrSP, uint32(i.B), 64), index)
		} else if i.Op == machine.OpLoadAddress {
			e.line("ldr %s, [%s, %s, sxtw #%d]", registerName(xnOrZR, uint32(i.A), width), registerName(xnOrSP, uint32(i.B), 64), index, shift)
		} else {
			e.line("add %s, %s, %s, sxtw #%d", registerName(xnOrZR, uint32(i.A), 64), registerName(xnOrZR, uint32(i.B), 64), index, shift)
		}
		return
	}
	o, _ := scaledOperation(&i)
	e.line("%s %s, %s, %s, lsl #%d", scaledOperations[o].mnemonic, registerName(xnOrZR, uint32(i.A), width), registerName(xnOrZR, uint32(i.B), width), registerName(xnOrZR, uint32(i.C), width), bits.TrailingZeros64(i.Imm))
}

func (e *TextAssembler) MulAdd(dst, base, index, factor backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.MulAdd(dst, base, index, factor) }) {
		return
	}
	e.line("madd %s, %s, %s, %s", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(index), 64), registerName(xnOrZR, uint32(factor), 64), registerName(xnOrZR, uint32(base), 64))
}
func (e *TextAssembler) SelectValue(dst, condition, ifTrue, ifFalse backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.SelectValue(dst, condition, ifTrue, ifFalse) }) {
		return
	}
	e.line("cmp %s, #0", registerName(xnOrSP, uint32(condition), 64))
	e.line("csel %s, %s, %s, ne", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(ifTrue), 64), registerName(xnOrZR, uint32(ifFalse), 64))
}
func (e *TextAssembler) SelectFlags(dst, ifTrue, ifFalse backend.Register, condition op.BranchCondition) {
	if !e.valid(func(enc *ByteAssembler) { enc.SelectFlags(dst, ifTrue, ifFalse, condition) }) {
		return
	}
	e.line("csel %s, %s, %s, %s", registerName(xnOrZR, uint32(dst), 64), registerName(xnOrZR, uint32(ifTrue), 64), registerName(xnOrZR, uint32(ifFalse), 64), branchConditionName(condition))
}
func (e *TextAssembler) Load64(dst, address backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Load64(dst, address) }) {
		return
	}
	e.line("ldr %s, [%s]", memoryDataName(dst, 64), registerName(xnOrSP, uint32(address), 64))
}
func (e *TextAssembler) Store64(address, value backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Store64(address, value) }) {
		return
	}
	e.line("str %s, [%s]", memoryDataName(value, 64), registerName(xnOrSP, uint32(address), 64))
}
func (e *TextAssembler) Load8(dst, address backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Load8(dst, address) }) {
		return
	}
	e.line("ldrb %s, [%s]", registerName(xnOrZR, uint32(dst), 32), registerName(xnOrSP, uint32(address), 64))
}
func (e *TextAssembler) Store8(address, value backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.Store8(address, value) }) {
		return
	}
	e.line("strb %s, [%s]", registerName(xnOrZR, uint32(value), 32), registerName(xnOrSP, uint32(address), 64))
}
func (e *TextAssembler) LoadAddress(dst, base, index backend.Register, scale, disp uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.LoadAddress(dst, base, index, scale, disp) }) {
		return
	}
	if scale == 8 {
		e.line("ldr %s, [%s, %s, lsl #3]", memoryDataName(dst, 64), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64))
	} else {
		e.line("ldr %s, [%s, %s]", memoryDataName(dst, 64), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64))
	}
}
func (e *TextAssembler) StoreAddress(base, index, value backend.Register, scale, disp uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.StoreAddress(base, index, value, scale, disp) }) {
		return
	}
	if scale == 8 {
		e.line("str %s, [%s, %s, lsl #3]", memoryDataName(value, 64), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64))
	} else {
		e.line("str %s, [%s, %s]", memoryDataName(value, 64), registerName(xnOrSP, uint32(base), 64), registerName(xnOrZR, uint32(index), 64))
	}
}
func arm64ScaledOffset(disp uint64) bool {
	offset := int64(disp)
	return offset >= 0 && offset <= 4095*8 && offset%8 == 0
}
func (e *TextAssembler) LoadOffset(dst, base backend.Register, disp uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.LoadOffset(dst, base, disp) }) {
		return
	}
	if arm64ScaledOffset(disp) {
		e.line("ldr %s, [%s, #%d]", memoryDataName(dst, 64), registerName(xnOrSP, uint32(base), 64), disp)
	} else {
		e.line("ldur %s, [%s, #%d]", memoryDataName(dst, 64), registerName(xnOrSP, uint32(base), 64), int64(disp))
	}
}
func (e *TextAssembler) StoreOffset(base, value backend.Register, disp uint64) {
	if !e.valid(func(enc *ByteAssembler) { enc.StoreOffset(base, value, disp) }) {
		return
	}
	if arm64ScaledOffset(disp) {
		e.line("str %s, [%s, #%d]", memoryDataName(value, 64), registerName(xnOrSP, uint32(base), 64), disp)
	} else {
		e.line("stur %s, [%s, #%d]", memoryDataName(value, 64), registerName(xnOrSP, uint32(base), 64), int64(disp))
	}
}
func (e *TextAssembler) Syscall() {
	if !e.valid(func(enc *ByteAssembler) { enc.Syscall() }) {
		return
	}
	e.line("svc #0")
}
func (e *TextAssembler) CallC() {
	if !e.valid(func(enc *ByteAssembler) { enc.CallC() }) {
		return
	}
	e.line("blr X16")
}
func (e *TextAssembler) CallGo() {
	if !e.valid(func(enc *ByteAssembler) { enc.CallGo() }) {
		return
	}
	e.line("blr X16")
}
func (e *TextAssembler) Spill(src backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.Spill(src, slot) }) {
		return
	}
	base := "X8"
	if e.stack == abi.StackPlatform {
		base = "SP"
		slot += 1 + e.goHomes
	}
	e.line("str %s, [%s, #%d]", registerName(xnOrZR, uint32(src), 64), base, slot*8)
}
func (e *TextAssembler) Reload(dst backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.Reload(dst, slot) }) {
		return
	}
	base := "X8"
	if e.stack == abi.StackPlatform {
		base = "SP"
		slot += 1 + e.goHomes
	}
	e.line("ldr %s, [%s, #%d]", registerName(xnOrZR, uint32(dst), 64), base, slot*8)
}

func (e *TextAssembler) SpillPair(first, second backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.SpillPair(first, second, slot) }) {
		return
	}
	e.pair("stp", first, second, slot)
}
func (e *TextAssembler) ReloadPair(first, second backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.ReloadPair(first, second, slot) }) {
		return
	}
	e.pair("ldp", first, second, slot)
}
func (e *TextAssembler) pair(name string, first, second backend.Register, slot int) {
	base := "X8"
	if e.stack == abi.StackPlatform {
		base = "SP"
		slot += 1 + e.goHomes
	}
	e.line("%s %s, %s, [%s, #%d]", name, registerName(xnOrZR, uint32(first), 64), registerName(xnOrZR, uint32(second), 64), base, slot*8)
}

func (e *TextAssembler) SaveCFloat(reg backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.SaveCFloat(reg, slot) }) {
		return
	}
	e.line("str %s, [SP, #%d]", registerName(sd, uint32(reg), 64), (slot+1+e.goHomes)*8)
}

func (e *TextAssembler) RestoreCFloat(reg backend.Register, slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.RestoreCFloat(reg, slot) }) {
		return
	}
	e.line("ldr %s, [SP, #%d]", registerName(sd, uint32(reg), 64), (slot+1+e.goHomes)*8)
}
func (e *TextAssembler) SaveLink(slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.SaveLink(slot) }) {
		return
	}
	if e.stack == abi.StackPlatform {
		e.line("str X30, [SP]")
		return
	}
	e.Spill(30, slot)
}
func (e *TextAssembler) RestoreLink(slot int) {
	if !e.valid(func(enc *ByteAssembler) { enc.RestoreLink(slot) }) {
		return
	}
	if e.stack == abi.StackPlatform {
		e.line("ldr X30, [SP]")
		return
	}
	e.Reload(30, slot)
}
func (e *TextAssembler) FrameEnter(frame int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameEnter(frame) }) {
		return
	}
	if frame <= 240 {
		e.line("str X30, [SP, #-%d]!", frame)
		e.line("stur X29, [SP, #-8]")
		e.line("sub X29, SP, #8")
		return
	}
	e.line("mov X17, SP")
	e.probedSteps("X17", frame)
	e.line("str X30, [X17]")
	e.line("stur X29, [X17, #-8]")
	e.line("mov SP, X17")
	e.line("sub X29, SP, #8")
}
func (e *TextAssembler) FrameLeave(frame int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameLeave(frame) }) {
		return
	}
	e.line("ldur X29, [SP, #-8]")
	if frame <= 240 {
		e.line("ldr X30, [SP], #%d", frame)
		return
	}
	e.line("ldr X30, [SP]")
	e.adjustSP(frame, "add")
}
func (e *TextAssembler) adjustSP(frame int, mnemonic string) {
	for amount := frame; amount > 0; {
		step := amount
		if step > 4080 {
			step = 4080
		}
		e.line("%s SP, SP, #%d", mnemonic, step)
		amount -= step
	}
}
func (e *TextAssembler) Ret() {
	if !e.valid(func(enc *ByteAssembler) { enc.Ret() }) {
		return
	}
	e.line("ret")
}
func (e *TextAssembler) CompareImmediate(reg backend.Register, value int64) {
	if !e.valid(func(enc *ByteAssembler) { enc.CompareImmediate(reg, value) }) {
		return
	}
	operation, immediate, shift, _ := addSubImmediate(op.OpSub, 64, uint64(value))
	mnemonic := "cmp"
	if operation == op.OpAdd {
		mnemonic = "cmn"
	}
	if shift == 12 {
		e.line("%s %s, #%d, lsl #12", mnemonic, registerName(xnOrSP, uint32(reg), 64), immediate)
	} else {
		e.line("%s %s, #%d", mnemonic, registerName(xnOrSP, uint32(reg), 64), immediate)
	}
}
func (e *TextAssembler) CompareRegister(left, right backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.CompareRegister(left, right) }) {
		return
	}
	e.line("cmp %s, %s", registerName(xnOrZR, uint32(left), 64), registerName(xnOrZR, uint32(right), 64))
}
func (e *TextAssembler) Jump(target int) {
	if !e.valid(func(enc *ByteAssembler) { enc.Jump(target) }) {
		return
	}
	e.line("b 0x%x", target)
}
func (e *TextAssembler) JumpIf(condition op.BranchCondition, target int) {
	if !e.valid(func(enc *ByteAssembler) { enc.JumpIf(condition, target) }) {
		return
	}
	e.line("b.%s 0x%x", branchConditionName(condition), target)
}

func (e *TextAssembler) JumpIfForm(condition op.BranchCondition, target int, long bool) {
	if !e.valid(func(enc *ByteAssembler) { enc.JumpIfForm(condition, target, long) }) {
		return
	}
	if !long {
		e.JumpIf(condition, target)
		return
	}
	e.JumpIf(condition^1, e.pc+8)
	e.Jump(target)
}

func (e *TextAssembler) BranchZero(reg backend.Register, width uint8, nonzero bool, target int, long bool) {
	if !e.valid(func(enc *ByteAssembler) { enc.BranchZero(reg, width, nonzero, target, long) }) {
		return
	}
	name := "cbz"
	if nonzero {
		name = "cbnz"
	}
	view := "X"
	if width == 32 {
		view = "W"
	}
	if long {
		if nonzero {
			name = "cbz"
		} else {
			name = "cbnz"
		}
		e.line("%s %s, 0x%x", name, registerNameFor(view, uint32(reg)), e.pc+8)
		e.line("b 0x%x", target)
		return
	}
	e.line("%s %s, 0x%x", name, registerNameFor(view, uint32(reg)), target)
}

func (e *TextAssembler) BranchBit(reg backend.Register, width uint8, bit uint8, nonzero bool, target int, long bool) {
	if !e.valid(func(enc *ByteAssembler) { enc.BranchBit(reg, width, bit, nonzero, target, long) }) {
		return
	}
	name := "tbz"
	if nonzero {
		name = "tbnz"
	}
	view := "W"
	if bit >= 32 {
		view = "X"
	}
	if long {
		if nonzero {
			name = "tbz"
		} else {
			name = "tbnz"
		}
		e.line("%s %s, #%d, 0x%x", name, registerNameFor(view, uint32(reg)), bit, e.pc+8)
		e.line("b 0x%x", target)
		return
	}
	e.line("%s %s, #%d, 0x%x", name, registerNameFor(view, uint32(reg)), bit, target)
}

func (e *TextAssembler) DecrementNoFlags(d, s backend.Register) {
	if !e.valid(func(enc *ByteAssembler) { enc.DecrementNoFlags(d, s) }) {
		return
	}
	e.line("sub %s, %s, #1", registerName(xnOrSP, uint32(d), 64), registerName(xnOrSP, uint32(s), 64))
}

func memoryDataName(r backend.Register, width uint8) string {
	if backend.IsVectorRegister(r) {
		prefix := "S"
		if width == 64 {
			prefix = "D"
		}
		return registerNameFor(prefix, uint32(backend.VectorNumber(r)))
	}
	return registerName(xnOrZR, uint32(r), width)
}

// CallSymbol emits a direct call to symbol name with a PC-relative relocation.
func (e *TextAssembler) CallSymbol(name string) {
	if !e.valid(func(enc *ByteAssembler) { enc.CallSymbol(name) }) {
		return
	}
	e.line("bl <%s>", name)
}
