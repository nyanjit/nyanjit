//go:build nyanjit_alloc_check

package compile

import (
	"fmt"
	"math/bits"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/regalloc"
	"github.com/nyanjit/nyanjit/ir"
)

func allocationValueWidth(v machine.SelectedValue, word uint8) uint8 {
	if v.Class == backend.Vector {
		return 128
	}
	if v.Bits == 0 {
		if v.Class == backend.Float {
			return 64
		}
		return word
	}
	if v.Class == backend.Float {
		return v.Bits
	}
	return min(v.Bits, word)
}
func allocationTransferWidth(p machine.Instruction, word uint8) uint8 {
	if p.Bits != 0 {
		return p.Bits
	}
	switch p.Op {
	case machine.OpVectorMove, machine.OpVectorSpill, machine.OpVectorReload, machine.OpSaveCVector, machine.OpRestoreCVector:
		return 128
	case machine.OpFloatMove, machine.OpFloatSpill, machine.OpFloatReload, machine.OpSaveCFloat, machine.OpRestoreCFloat:
		return 64
	}
	return word
}
func (c *allocationChecker) transfer(tok uint64, width uint8) uint64 {
	if tok == 0 || width >= c.width(tok) {
		return tok
	}
	if width == c.target.RegisterBits() {
		return c.part(tok, 0)
	}
	if c.narrowed == nil {
		c.narrowed = map[[2]uint64]uint64{}
	}
	key := [2]uint64{tok, uint64(width)}
	if t := c.narrowed[key]; t != 0 {
		return t
	}
	t := c.fresh()
	c.widths[t] = width
	c.narrowed[key] = t
	return t
}
func (c *allocationChecker) beginResult() {
	_ = c.advance()
	c.resultStart = c.cursor
}
func (c *allocationChecker) defined(id int, g regalloc.Group) {
	if id != c.pending.Dst {
		return
	}
	c.resultGroup, c.resultDeclared = g, true
	if c.advance() == nil && c.pending.Op == machine.SelectedFloatMove && c.resultStart >= 0 && c.inputCount == 1 && g.Words == 1 {
		code := c.emitter.machineStream().Instructions()
		c.err = checkBinary32Extract(c.target, c.program.Values[id], id, g.Registers[0], c.inputRegs[0], code[c.resultStart:c.cursor])
	}
}
func (c *allocationChecker) resultAlias(r physReg, word int) bool {
	in := c.pending
	switch in.Op {
	case mMove, machine.SelectedFloatMove:
		if word >= int(c.aliasGroup.Words) || r != c.aliasGroup.Registers[word] {
			return false
		}
		return c.token(in.A, word) != 0 && c.regs[r] == c.token(in.A, word)
	case mNarrow:
		if word >= int(c.aliasGroup.Words) || r != c.aliasGroup.Registers[word] {
			return false
		}
		tok := c.token(in.A, word)
		return tok != 0 && c.regs[r] == tok && c.width(tok) <= uint8(in.Imm)
	case mSignExtend:
		return word == 0 && c.resultGroup.Words == 2 && c.aliasGroup.Words > 0 && r == c.aliasGroup.Registers[0] && c.token(in.A, 0) != 0 && c.regs[r] == c.token(in.A, 0)
	case machine.SelectedHomeGet:
		h, ok := c.program.HomePlan.Lookup(c.pendingRegion, in.Variable)
		if !ok || h.Register != int(r) {
			return false
		}
		ts := c.homes[in.Variable]
		off := int(in.Imm) * int(64/c.target.RegisterBits())
		if backend.IsVectorRegister(r) {
			n := valueStorageWords(c.program.Values[in.Dst], c.target.RegisterBits())
			return off+n <= len(ts) && c.regs[r] == c.combine(ts[off:off+n])
		}
		return off+word < len(ts) && ts[off+word] != 0 && c.regs[r] == ts[off+word]
	}
	return false
}
func (c *allocationChecker) markWrites(p machine.Instruction) {
	write := func(r physReg) {
		c.stepWrites[r] = true
		c.lastWrite[r] = c.cursor
		c.checkLoopHomeWrite(p, r)
	}
	switch p.Op {
	case machine.OpCallC, machine.OpCallSymbol, machine.OpCallGo, machine.OpSyscall:
		for _, r := range c.callSummary(p).clobbers {
			write(r)
		}
	case machine.OpSpill, machine.OpFloatSpill, machine.OpVectorSpill, machine.OpSaveCFloat, machine.OpSaveCVector:
		if c.slotWrite == nil {
			c.slotWrite = map[int]int{}
		}
		for k := range spillSlotWords(p.Op, p.Bits, int(c.target.RegisterBits())) {
			c.slotWrite[p.Slot+k] = c.cursor + 1
		}
	case machine.OpSaveLink,
		machine.OpStore8, machine.OpStore16, machine.OpStore32, machine.OpStore64, machine.OpStoreAddress, machine.OpStoreOffset,
		machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop,
		machine.OpReturn, machine.OpTailCall, machine.OpFrameEnter, machine.OpFrameLeave, machine.OpBarrier, machine.OpPrefetch, machine.OpHint, machine.OpLiteralData,
		machine.OpSaveCondition, machine.OpRestoreCondition, machine.OpSetCount, machine.OpJumpTable:
	case machine.OpX87Result:
		if p.Imm == 1 {
			write(p.A)
		}
	case machine.OpVector:
		if p.Arithmetic != ir.OpVStore {
			write(p.A)
			if c.target.RegisterBits() == 32 && p.Arithmetic == ir.OpVExtract && p.Bits == 64 {
				write(p.HighA)
			}
		}
	case machine.OpFloatMove, machine.OpSymbol:
		write(p.A)
		if c.target.RegisterBits() == 32 && p.Bits == 64 && !backend.IsVectorRegister(p.A) {
			write(p.HighA)
		}
	case machine.OpMulWide:
		write(0)
		write(2)
	case machine.OpAtomic:
		if p.Arithmetic != ir.OpAtomicStore {
			write(p.A)
			if c.target.RegisterBits() == 32 && p.Bits == 64 {
				write(p.HighA)
			}
		}
	default:
		write(p.A)
		if c.target.RegisterBits() == 32 && p.Bits == 64 && (p.Op == machine.OpFloatToInt || p.Op == machine.OpDivide || p.Op == machine.OpShift || p.Op == machine.OpShiftBy) {
			write(p.HighA)
		}
	}
}

// These expectations come from selected operand identities and machine operand
// semantics, not from the register choices accepted by CanReuse.
func (c *allocationChecker) physicalReads(p machine.Instruction) error {
	if !c.started {
		return nil
	}
	in := c.pending
	// x86 emits MOV A,B before OP A,C, including within 386 paired
	// operations. A flag-preserving LEA reads both operands first.
	if p.Op == machine.OpBinary && !p.PreserveFlags && p.A == p.C && p.A != p.B &&
		(c.target.Architecture() == "386" || c.target.Architecture() == "amd64") &&
		c.regs[p.C] != 0 && c.regs[p.C] != c.regs[p.B] {
		return c.fail(c.target.RegisterName(p.C), "binary right operand overwritten before its read", c.regs[p.C], c.regs[p.B])
	}
	// The paired 386 lowering emits several machine operations per selected
	// value. Its high/low roles are checked by mover witnesses, not this
	// single-register producer map.
	if c.target.RegisterBits() == 32 && c.resultStart < 0 {
		return nil
	}
	read := func(r physReg, id int) error {
		want := c.token(id, 0)
		if want != 0 && c.regs[r] != want {
			return c.fail(c.target.RegisterName(r), fmt.Sprintf("physical read of SSA v%d", id), want, c.regs[r])
		}
		return nil
	}
	reads := func(rs []physReg, ids []int) error {
		for i, r := range rs {
			if e := read(r, ids[i]); e != nil {
				return e
			}
		}
		return nil
	}
	switch p.Op {
	case machine.OpBinary:
		if in.Op == mBinary {
			return reads([]physReg{p.B, p.C}, []int{in.A, in.B})
		}
	case machine.OpBinaryImmediate:
		if in.Op == mBinaryImmediate {
			return read(p.B, in.A)
		}
	case machine.OpInc, machine.OpDec, machine.OpNarrow, machine.OpSignExtend, machine.OpShift, machine.OpCountZeros, machine.OpOnesCount, machine.OpReverseBytes:
		if in.Op == mInc || in.Op == mDec || in.Op == mNarrow || in.Op == mSignExtend || in.Op == mShift || in.Op == mCountZeros || in.Op == mReverseBytes {
			return read(p.B, in.A)
		}
	case machine.OpShiftBy, machine.OpMulHigh, machine.OpMulHighSigned, machine.OpDivide, machine.OpAndNot, machine.OpCompareSet, machine.OpScaled:
		if in.Op == mShiftBy || in.Op == mMulHigh || in.Op == mMulHighSigned || in.Op == mDivide || in.Op == mAndNot || in.Op == mCompareSet || in.Op == mScaled {
			return reads([]physReg{p.B, p.C}, []int{in.A, in.B})
		}
	case machine.OpMulAdd:
		if in.Op == mMulAdd {
			return reads([]physReg{p.B, p.C, p.D}, []int{in.A, in.B, in.C})
		}
	case machine.OpLoad64, machine.OpLoad8, machine.OpLoad16, machine.OpLoad32, machine.OpLoadOffset:
		if in.Op == mLoad64 || in.Op == mLoad8 || in.Op == mLoad16 || in.Op == mLoad32 || in.Op == mLoadOffset {
			return read(p.B, in.A)
		}
	case machine.OpLoadAddress:
		if in.Op == mLoadAddress {
			return reads([]physReg{p.B, p.C}, []int{in.A, in.B})
		}
	case machine.OpStore8, machine.OpStore16, machine.OpStore32, machine.OpStore64, machine.OpStoreOffset:
		if in.Op == mStore8 || in.Op == mStore16 || in.Op == mStore32 || in.Op == mStore64 || in.Op == mStoreOffset {
			return reads([]physReg{p.A, p.B}, []int{in.A, in.B})
		}
	case machine.OpStoreAddress:
		if in.Op == mStoreAddress {
			return reads([]physReg{p.A, p.B, p.C}, []int{in.A, in.B, in.C})
		}
	case machine.OpSelect:
		if in.Op != mSelect || len(in.Args) != 0 {
			return nil
		}
		if e := reads([]physReg{p.B, p.C, p.D}, []int{in.A, in.B, in.C}); e != nil {
			return e
		}
		// The AMD64 expansion first MOVs D into A, then reads B and C for
		// TEST/CMOV. This destructive ordering is part of its documented form.
		if c.target.Architecture() == "amd64" && p.A != p.D {
			for _, r := range []physReg{p.B, p.C} {
				if p.A == r && c.regs[r] != c.regs[p.D] {
					return c.fail(c.target.RegisterName(r), "AMD64 select operand overwritten before its read", c.regs[r], c.regs[p.D])
				}
			}
		}
	case machine.OpSelectFlags:
		if in.Op != mSelect {
			return nil
		}
		left, right := in.B, in.C
		if len(in.Args) >= 4 {
			left, right = in.Args[2], in.Args[3]
		}
		return reads([]physReg{p.C, p.D}, []int{left, right})
	case machine.OpCompareRegister:
		if in.Op == mSelect && len(in.Args) >= 4 {
			return reads([]physReg{p.A, p.B}, in.Args[:2])
		}
	case machine.OpAtomic:
		if in.Op == mAtomic {
			if e := read(p.B, in.A); e != nil {
				return e
			}
			if in.Arithmetic != ir.OpAtomicLoad {
				if e := read(p.C, in.B); e != nil {
					return e
				}
			}
			if in.Arithmetic == ir.OpAtomicCompareSwap {
				return read(p.D, in.C)
			}
		}
	}
	return nil
}

// These are bit guarantees of the emitted operations, rather than the
// compiler's zeroExtends optimization flag.
func (c *allocationChecker) physicalResultWidth(p machine.Instruction) uint8 {
	target := c.target
	if backend.IsVectorRegister(p.A) {
		if p.Op == machine.OpVector {
			return 128
		}
		if p.Bits != 0 {
			return p.Bits
		}
		return 64
	}
	switch p.Op {
	case machine.OpLoadAddress, machine.OpLoadOffset:
		if p.Bits == 8 || p.Bits == 16 || p.Bits == 32 {
			return p.Bits
		}
	case machine.OpLoad8:
		return 8
	case machine.OpLoad16:
		return 16
	case machine.OpLoad32:
		return 32
	case machine.OpShiftBy:
		// Every target's documented narrow variable-shift form appends a
		// mask/zero extension, including arithmetic shifts and rotates.
		if p.Bits != 0 {
			return min(p.Bits, target.RegisterBits())
		}
	case machine.OpFloatCompare, machine.OpCompareSet, machine.OpCarryBit:
		return 1
	case machine.OpOnesCount, machine.OpCountZeros:
		return uint8(bits.Len(uint(target.RegisterBits())))
	case machine.OpVector:
		if p.Arithmetic == ir.OpVExtract && p.Bits > 0 {
			return min(p.Bits, target.RegisterBits())
		}
	}
	// i386's documented binary and shift forms append an AND/MOVZX mask.
	// BinaryImmediate and immediate arithmetic-right shift do not do so.
	if target.Architecture() == "386" && p.Bits > 0 && p.Bits < 32 {
		switch p.Op {
		case machine.OpBinary, machine.OpShiftBy, machine.OpDivide:
			return p.Bits
		case machine.OpShift:
			if p.Arithmetic != ir.OpShiftRightArithmetic {
				return p.Bits
			}
		}
	}
	if target.Architecture() == "ppc64le" && p.Bits > 0 && p.Bits < 64 {
		switch p.Op {
		case machine.OpShiftBy:
			return p.Bits // Narrow variable shifts append clrldi.
		case machine.OpShift:
			if p.Arithmetic == ir.OpRotateLeft || p.Arithmetic == ir.OpRotateRight {
				return p.Bits // rotlwi or the masked 8/16-bit expansion.
			}
		case machine.OpMulHigh, machine.OpMulHighSigned:
			return p.Bits
		}
	}
	width := target.RegisterBits()
	if p.Bits > 0 && p.Bits <= 32 {
		switch target.Architecture() {
		case "arm64", "amd64", "386":
			width = 32
		}
	}
	source := c.width(c.regs[p.B])
	switch p.Op {
	case machine.OpShift:
		switch p.Arithmetic {
		case ir.OpShiftRight:
			return max(1, source-min(source, uint8(p.Imm)))
		case ir.OpShiftLeft:
			return min(width, source+uint8(p.Imm))
		}
	case machine.OpBinaryImmediate:
		switch p.Arithmetic {
		case ir.OpAnd:
			return min(source, uint8(max(1, bits.Len64(p.Imm))))
		case ir.OpOr, ir.OpXor:
			return min(width, max(source, uint8(max(1, bits.Len64(p.Imm)))))
		}
	}
	return width
}

func (c *allocationChecker) aliasSource(id int, g regalloc.Group) {
	if c.pending.Op != mMove && c.pending.Op != mNarrow && c.pending.Op != mSignExtend {
		return
	}
	if c.advance() != nil {
		return
	}
	for k, r := range g.Registers[:g.Words] {
		if want := c.token(id, k); want != 0 && c.regs[r] != want {
			c.err = c.fail(c.target.RegisterName(r), fmt.Sprintf("identity source SSA v%d word %d", id, k), want, c.regs[r])
			return
		}
	}
	c.aliasGroup = g
}

func (m *allocationMoverCheck) beginTransfer() int {
	if m.checker == nil || m.checker.err != nil {
		return -1
	}
	_ = m.checker.advance()
	return m.checker.cursor
}
func (m *allocationMoverCheck) checkTransfer(id int, g regalloc.Group, start int) {
	m.checkGroup(id, g)
	c := m.checker
	if c == nil || c.err != nil || start < 0 {
		return
	}
	for k, r := range g.Registers[:g.Words] {
		if !c.stepWrites[r] || c.lastWrite[r] < start {
			c.err = c.fail(c.target.RegisterName(r), fmt.Sprintf("SSA transfer v%d word %d did not write its destination", id, k), 1, 0)
			return
		}
	}
}
func (m *allocationMoverCheck) checkSpill(id, slot, start int) {
	c := m.checker
	if c == nil || c.err != nil || start < 0 {
		return
	}
	if c.advance() != nil {
		return
	}
	n := valueStorageWords(c.program.Values[id], c.target.RegisterBits())
	for k := range n {
		want := c.token(id, k)
		if len(c.values[id]) == 1 {
			want = c.part(c.token(id, 0), k)
		}
		if c.slotWrite[slot+k] <= start {
			c.err = c.fail(fmt.Sprintf("slot %d", slot+k), fmt.Sprintf("SSA spill v%d word %d did not write its destination", id, k), 1, 0)
			return
		}
		if got := c.slots[slot+k]; want != 0 && got != want {
			c.err = c.fail(fmt.Sprintf("slot %d", slot+k), fmt.Sprintf("SSA spill v%d word %d", id, k), want, got)
			return
		}
	}
}

// A caller-supplied known-callee summary is an explicit trusted API contract.
// The independent ABI/kernel witness applies to ordinary calls and all syscalls.
type allocationCallSummary struct {
	clobbers []physReg
	custom   bool
}

func (c *allocationChecker) callSummary(p machine.Instruction) allocationCallSummary {
	return allocationSummary(c.target, p, c.pending.Effect)
}

func allocationSummary(target machineTarget, p machine.Instruction, effect *abi.CallEffect) allocationCallSummary {
	if p.Op == machine.OpSyscall || effect == nil {
		return allocationCallSummary{clobbers: allocationIndependentClobbers(target, p)}
	}
	clobbers := allocationContractClobbers(target, effect)
	// The call instruction writes its link register before the known callee
	// runs; a body-preservation contract cannot remove that architectural write.
	if r, ok := target.ReturnAddress().GeneralRegister(); ok {
		clobbers = append(clobbers, r)
	}
	return allocationCallSummary{clobbers: clobbers, custom: true}
}
func allocationContractClobbers(target machineTarget, effect *abi.CallEffect) []physReg {
	names := physicalRegistersByArchitecture[target.Architecture()]
	out := make([]physReg, 0, len(effect.ClobberedRegisters)+len(effect.ClobberedFPRegisters))
	for _, name := range append(append([]string(nil), effect.ClobberedRegisters...), effect.ClobberedFPRegisters...) {
		if r, ok := names[name]; ok {
			out = append(out, r)
		} else if r, ok := floatRegisterNamed(target.Architecture(), name); ok {
			out = append(out, r)
		}
	}
	return out
}
