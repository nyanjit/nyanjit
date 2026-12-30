package compile

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfBaselineArch is the baseline engine's eBPF part
// (.agents/docs/ebpf-target-design.md). It encodes through targetebpf's
// ByteAssembler methods directly; the TextAssembler embeds a ByteAssembler,
// so listings replay the same calls.
//
// Register model. R0-R7 are allocated. R8 is the engine's transit register
// and R9, the encoder's scratch register, its cycle breaker: a cycle's moves
// and the right operand of a branch compare are moves, reloads and
// constants, none of which the encoder expands through R9. Within one
// record's code both are free, so the expansions below use them as
// temporaries. R10 is the read-only frame pointer. The VM restores R6-R9 for
// the caller, so Vars are pinned to R6 and R7 across calls and the prologue
// saves nothing (the model's saved mask is empty).
//
// Frame. Slot n of an f-byte frame is at R10 + 8n - f, f from the
// prologue's OpFrameEnter, so a slot's displacement is known only once the
// frame is: an access folded onto a stack area (stackRoot) is a pkMemory at
// R10 whose displacement is 8n plus the offset, and encoding subtracts f.
//
// Region (TargetSpec.RegionBits, ebpf_region.go). The base arrives in R1
// and the prologue moves it to R7, which the VM preserves across calls and
// which is then neither allocated nor a Var's pin: parameters take R2-R5,
// Vars are pinned to R6 only. Every access that is not at R10 computes
// R7 + (address & mask) in R9 and accesses there, and a call to a function
// that is not a softfloat one passes R7 in R1. R8 and R9 stay the transit
// and cycle registers; R7 keeps them free within records, where the
// masking and the atomic loops need both, and costs one Var pin.
//
// Values. eBPF has no flags: a pkCmp or pkCmpImm records its operands in the
// assembler and the next pkJumpIf encodes them. A value narrower than 64
// bits is zero-extended, as the optimized tier keeps it: 32-bit ALU forms
// zero the upper half, and 8- and 16-bit results that may carry bits above
// their width are masked again. There is no FP bank, no data in the code
// (no literal pool, jump or value tables) and no indirect call: every call
// is direct (directSymbol). Branches reach 16 bits of instructions and have
// no long form, so one beyond is a LimitBranchRange.
//
// CPU. With "v4" (the v4 field), signed division at 32 and 64 bits is sdiv
// and smod, a signed load is a sign-extending load, and a branch beyond 16
// bits of instructions is a gotol (a conditional one the inverted
// condition over it). With "atomics", atomics and fences are the target's
// atomic forms (backend/target/ebpf/atomic.go), with the fixed registers of
// atomicFixedRegisters.
type ebpfBaselineArch struct{ v4 bool }

const (
	ebpfTransit    int8 = 8
	ebpfCycle      int8 = 9
	ebpfRegionBase int8 = 7

	ebpfR7  backend.Register = 7
	ebpfR8  backend.Register = 8
	ebpfR9  backend.Register = 9
	ebpfR10 backend.Register = 10
)

var (
	ebpfSavedGP       = []int8{6, 7}
	ebpfParams        = []int8{1, 2, 3, 4, 5}
	ebpfRegionSavedGP = []int8{6}
	ebpfRegionParams  = []int8{2, 3, 4, 5}
	ebpfModel         = func() baselineModel {
		m := baselineModel{
			calleeSavedGP: ebpfSavedGP,
			params:        ebpfParams, results: [2]int8{0, 0},
			// No FP register is allocatable; the FP scratch names one that
			// is never used.
			transit: ebpfTransit, cycle: ebpfCycle, scratchFP: fpBase + 31,
			// Never loaded: every call is direct. R0 is clobbered by any.
			callTarget: 0,
		}
		for r := int8(0); r <= 7; r++ {
			m.allocatable |= regBit(r)
		}
		return m
	}()
)

func (ebpfBaselineArch) model(o compileOptions) baselineModel {
	m := ebpfModel
	// 512 bytes below R10.
	m.spillLimit = 64
	if o.regionBits != 0 {
		m.allocatable &^= regBit(ebpfRegionBase)
		m.calleeSavedGP, m.params = ebpfRegionSavedGP, ebpfRegionParams
	}
	return m
}

// ebpfEmitState is the engine's reusable eBPF state: the encoders for the
// final bytes and for measuring, and the frame the encoding addresses slots
// in, from its pkFrameEnter (0 before one: the assemblers' 512 bytes).
type ebpfEmitState struct {
	stack abi.StackPractice
	asm   *targetebpf.ByteAssembler
	sizer *targetebpf.ByteAssembler
	frame int
}

func ebpfState(e *baselineEngine) *ebpfEmitState {
	st, _ := e.emit.arch.(*ebpfEmitState)
	if st == nil {
		st = &ebpfEmitState{stack: e.options.Stack}
		e.emit.arch = st
	}
	if st.stack != e.options.Stack {
		st.asm, st.sizer, st.stack = nil, nil, e.options.Stack
	}
	return st
}

// ebpfFits32 reports whether v is a sign-extended 32-bit immediate.
func ebpfFits32(v uint64) bool { return uint64(int64(int32(v))) == v }

// ebpfFits16 reports whether v is a signed 16-bit offset.
func ebpfFits16(v int64) bool { return v >= -1<<15 && v < 1<<15 }

// foldable: the ALU takes a sign-extended 32-bit immediate. The 32-bit ALU,
// which runs every narrower operation, reads only its low 32 bits, so any
// constant of at most 32 bits folds there (ebpfImmediate).
func (ebpfBaselineArch) foldable(r *bRec, k int, imm uint64) bool {
	if k != 1 {
		return false
	}
	switch r.op {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		if r.bits < 64 {
			return imm <= 0xffffffff
		}
		return ebpfFits32(imm)
	}
	return false
}

// ebpfImmediate is the immediate the encoder takes for a folded constant of
// a w-bit operation: below 64 bits, the 32-bit ALU's sign extension of its
// low 32 bits.
func ebpfImmediate(w uint8, imm uint64) uint64 {
	if w < 64 {
		return uint64(int64(int32(uint32(imm))))
	}
	return imm
}

func (x ebpfBaselineArch) lower(e *baselineEngine, r *bRec, dst int8, src [3]int8) error {
	switch r.op {
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul, ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
		// The hot operations, written in place with their size.
		p := e.slot()
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkOp, uint8(r.op), r.bits, dst, src[0], src[1], r.imm
		if src[1] < 0 && r.op != ir.OpShiftLeft && r.op != ir.OpShiftRight && r.op != ir.OpShiftRightArithmetic {
			p.k, p.imm = pkOpImm, e.recs[r.b].imm
		}
		p.sz = uint8(ebpfFastOpSize(p))
		return nil
	case ir.OpOnesCount:
		e.lowerOnesCount(r.bits, dst, src[0])
		return nil
	case ir.OpAddScaled:
		if !ebpfFits32(r.imm) {
			return baselineUnsupported("ebpf: a scale of %#x", r.imm)
		}
	}
	if r.op >= ir.OpAtomicLoad && r.op <= ir.OpFence && e.ebpf.atomics {
		e.lowerAtomic(r, dst, src, atomicFixedMask("ebpf", r.op, r.bits), false)
		return nil
	}
	if r.op >= ir.OpAtomicLoad && r.op <= ir.OpFence || ebpfExpands("ebpf", e.ebpf, &ir.Instruction{Op: r.op, Bits: r.bits}) {
		// The legalizer expands these before the engine records them.
		return baselineUnsupported("ebpf: %v", r.op)
	}
	p := bPhys{k: pkOp, sub: uint8(r.op), w: r.bits, a: dst, b: src[0], c: src[1], d: src[2], imm: r.imm}
	moduloShift(r, &p)
	switch r.op {
	case ir.OpCastUnsigned:
		p.d = int8(e.sourceBits(r))
	case ir.OpLoad64, ir.OpStore64:
		p.imm = bigEndian64(r)
	case ir.OpLoad8:
		p.d = e.loadSign()
	case ir.OpLoad16, ir.OpLoad32:
		p.d, p.imm = e.loadSign(), uint64(r.ord)
	case ir.OpStore16, ir.OpStore32:
		p.imm = uint64(r.ord)
	case ir.OpMulHigh, ir.OpMulHighSigned:
		if r.bits == 64 {
			// Two temporaries beside R8 and R9 (ebpfMulHigh64), which
			// the record carries in d and imm.
			lock := regBit(dst) | regBit(src[0]) | regBit(src[1])
			t := e.allocReg(bankGP, lock, -1, false)
			lock |= regBit(t)
			u := e.allocReg(bankGP, lock, -1, false)
			e.alloc.used |= regBit(t) | regBit(u)
			p.d, p.imm = t, uint64(uint8(u))
		}
	}
	e.put(p)
	return nil
}

// ebpfNarrowAfter reports whether the 32-bit ALU form of o at w bits may
// leave bits at or above w set, so the result is masked again.
func ebpfNarrowAfter(o ir.Opcode, w uint8) bool {
	if w >= 32 {
		return false
	}
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpShiftLeft, ir.OpShiftRightArithmetic:
		return true
	}
	return false
}

// ebpfFastOpSize sizes the hot operations without encoding them, or
// returns 0.
func ebpfFastOpSize(p *bPhys) int {
	if sizedBigEndian(p) {
		return 0
	}
	o := ir.Opcode(p.sub)
	n := 0
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		switch {
		case p.k == pkOpImm:
			n = 8
			if p.a != p.b {
				n += 8
			}
		case p.a == p.b:
			n = 8
		case p.a == p.c && o != ir.OpSub:
			n = 8
		case p.a == p.c:
			n = 24 // through R9
		default:
			n = 16
		}
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
		n = 8
		if o == ir.OpShiftRightArithmetic && p.w < 32 {
			n = 16 // lsh and arsh at 64 bits
		}
		if p.a != p.b {
			n += 8
		}
	default:
		return 0
	}
	if ebpfNarrowAfter(o, p.w) {
		n += 8
	}
	return n
}

func (x ebpfBaselineArch) size(e *baselineEngine, p *bPhys) int {
	switch p.k {
	case pkLabel, pkCmp, pkFrameEnter, pkFrameLeave:
		return 0
	case pkMove:
		if p.a == p.b {
			return 0
		}
		return 8
	case pkConst:
		if ebpfFits32(p.imm) || p.imm <= 0xffffffff {
			return 8
		}
		return 16
	case pkSymbol:
		return 16
	case pkSpill, pkReload, pkJump, pkJumpIf, pkRet:
		return 8
	case pkJumpIfLong:
		// The inverted condition over a gotol.
		return 16
	case pkCall:
		if ebpfPassesRegion(e, p) {
			return 16
		}
		return 8
	case pkSlotAddress:
		return 16
	case pkCmpImm:
		// A negative immediate is a mov into R9 and a register compare,
		// as rbpf zero-extends a 64-bit jump's (the encoder's
		// CompareImmediate).
		switch {
		case ebpfFits32(p.imm) && int64(p.imm) >= 0:
			return 0
		case ebpfFits32(p.imm) || p.imm <= 0xffffffff:
			// The mov, 32-bit for an unsigned 32-bit constant (Constant).
			return 8
		}
		return 16
	case pkOp, pkOpImm:
		if n := ebpfFastOpSize(p); n != 0 {
			return n
		}
	}
	// Measure the rest by encoding them once.
	st := ebpfState(e)
	if st.sizer == nil {
		st.sizer = targetebpf.NewByteAssembler(e.options.Stack, 0)
	}
	asm := st.sizer
	asm.Reset()
	if err := ebpfEncodeOne(e, asm, p, 0, nil); err != nil || asm.Err() != nil {
		e.emit.recordSizeError(err, asm.Err())
		return 8
	}
	return asm.AssembledSize()
}

// memoryFold: loads and stores take a signed 16-bit displacement and no
// index register. A big-endian access is reassembled, so it does not fold.
// The displacement must also fit once a frame of up to 512 bytes is taken
// from it, as an access folded onto a stack area's slots is (stackRoot).
func (ebpfBaselineArch) memoryFold(r *bRec, disp uint64, indexed bool) bool {
	switch r.op {
	case ir.OpLoad8, ir.OpStore8, ir.OpLoad16, ir.OpLoad32, ir.OpStore16, ir.OpStore32, ir.OpLoad64, ir.OpStore64:
		if op.ByteOrder(r.ord) == op.ByteOrderBigEndian {
			return false
		}
	default:
		return false
	}
	return !indexed && ebpfFits16(int64(disp)) && ebpfFits16(int64(disp)-512)
}

// slotBase: R10, from which slot n is at 8n minus the frame's size. That
// size is not known yet, so a folded access's displacement is 8n plus its
// offset, and ebpfEncodeMemory subtracts the frame.
func (ebpfBaselineArch) slotBase(e *baselineEngine) (int8, uint64) { return 10, 0 }

// longBranch: a conditional branch out of reach takes the cpu v4 long form.
// Without v4 there is none, and the branch is a LimitBranchRange when it is
// encoded (ebpfBranchTarget).
func (x ebpfBaselineArch) longBranch(p *bPhys, pc, target int) bool {
	return x.v4 && !ebpfFits16(int64((target-pc-8)/8))
}

// frame: the VM gives the function its frame below R10, so the frame is
// just the slots, with nothing saved and no stack pointer to move.
func (ebpfBaselineArch) frame(e *baselineEngine, slots int, hasCall bool) (int, error) {
	// eBPF has no flags. R8 and R9, the expansions' temporaries, count as
	// written; the report leaves them out, as the VM restores them
	// (adjustReport).
	e.alloc.flags = false
	e.alloc.used |= regBit(ebpfTransit) | regBit(ebpfCycle)
	if slots == 0 || e.options.Stack != abi.StackPlatform {
		// StackNoUse: the slots are the workspace below R10, as the
		// optimized tier reports them, in the VM's 512 bytes.
		return 0, nil
	}
	frame := targetebpf.FrameBytes(slots, hasCall)
	if frame == 0 {
		return 0, spillStorageLimitError(slots, slots, e.m.spillLimit)
	}
	if frame > e.options.StackBytesAvailable {
		return 0, stackBudgetError(frame, e.options.StackBytesAvailable)
	}
	return frame, nil
}

// tableLong and encodeTable: an eBPF program holds no data, so the engine
// never embeds a table (valueSwitch, embedsTable).
func (ebpfBaselineArch) tableLong(int) bool { return false }

func (ebpfBaselineArch) encodeTable(e *baselineEngine, enc baselineEncoder, pc, base int, data []byte) error {
	return baselineUnsupported("ebpf: a table in the code")
}

// jumpTableRegisters refuses every table: eBPF has no indirect jump.
func (ebpfBaselineArch) jumpTableRegisters(e *baselineEngine, sel int8) (int8, int8, bool) {
	return noReg, noReg, false
}

func (ebpfBaselineArch) encoder(e *baselineEngine, text bool) baselineEncoder {
	st := ebpfState(e)
	st.frame = 0
	if text {
		return targetebpf.NewTextAssembler(e.options.Stack, 0)
	}
	if st.asm == nil {
		st.asm = targetebpf.NewByteAssembler(e.options.Stack, 0)
	} else {
		st.asm.Reset()
	}
	return st.asm
}

func (ebpfBaselineArch) registerName(r int8) string {
	if r < 0 || r > 10 {
		return ""
	}
	return baselineRNames[r]
}

func (ebpfBaselineArch) register(name string) (int8, bool) {
	if len(name) < 2 || name[0] != 'R' {
		return 0, false
	}
	n, err := strconv.Atoi(name[1:])
	if err != nil || n < 0 || n > 10 {
		return 0, false
	}
	return int8(n), true
}

func (ebpfBaselineArch) encode(e *baselineEngine, enc baselineEncoder, ps []bPhys, pc int, labels []int32) (int, error) {
	var a *targetebpf.ByteAssembler
	switch x := enc.(type) {
	case *targetebpf.ByteAssembler:
		a = x
	case *targetebpf.TextAssembler:
		a = x.ByteAssembler
	default:
		return pc, fmt.Errorf("baseline ebpf: encoder %T: %w", enc, ErrInvalidFunction)
	}
	for i := range ps {
		p := &ps[i]
		before := a.AssembledSize()
		if err := ebpfEncodeOne(e, a, p, pc, labels); err != nil {
			return pc, err
		}
		if n := a.AssembledSize() - before; n != int(p.sz) && a.Err() == nil {
			return pc, fmt.Errorf("baseline ebpf: record %d (kind %d, op %d) encoded %d bytes, sized %d: %w", i, p.k, p.sub, n, p.sz, baselineSizeMismatch())
		}
		pc += int(p.sz)
	}
	return pc, nil
}

// ebpfBranchTarget returns the target of branch p at pc, and whether it is
// beyond the 16 bits of instructions a branch reaches: with long (cpu v4) a
// gotol reaches 32 bits, and without, a target beyond is a
// LimitBranchRange. Without labels (sizing) the target is near.
func ebpfBranchTarget(p *bPhys, pc int, labels []int32, long bool) (int, bool, error) {
	if labels == nil {
		return pc + 8, false, nil
	}
	target := int(labels[p.imm])
	d := (target - pc - 8) / 8
	if ebpfFits16(int64(d)) {
		return target, false, nil
	}
	if !long {
		return 0, false, &LimitError{Kind: LimitBranchRange, Needed: d, Limit: 1 << 15, Arch: "ebpf", Detail: "baseline branch, in instructions"}
	}
	return target, true, nil
}

func ebpfEncodeOne(e *baselineEngine, a *targetebpf.ByteAssembler, p *bPhys, pc int, labels []int32) error {
	if p.a >= fpBase && p.k != pkLabel && p.k != pkJump && p.k != pkJumpIf {
		return fmt.Errorf("baseline ebpf: FP register in physical kind %d: %w", p.k, ErrInvalidFunction)
	}
	switch p.k {
	case pkLabel:
	case pkMove:
		a.Move(breg(p.a), breg(p.b))
	case pkConst:
		a.Constant(breg(p.a), p.imm)
	case pkSymbol:
		a.Symbol(breg(p.a), e.symbols[p.imm])
	case pkSpill:
		a.Spill(breg(p.a), int(p.imm))
	case pkReload:
		a.Reload(breg(p.a), int(p.imm))
	case pkSlotAddress:
		a.SlotAddress(breg(p.a), int(p.imm))
	case pkMemory:
		return ebpfEncodeMemory(e, a, p)
	case pkOp, pkOpImm:
		return ebpfEncodeOp(e, a, p, pc)
	case pkCmp:
		if p.d != 0 {
			return fmt.Errorf("baseline ebpf: word compare: %w", ErrInvalidFunction)
		}
		a.CompareRegister(breg(p.b), breg(p.c))
	case pkCmpImm:
		if p.d != 0 {
			return fmt.Errorf("baseline ebpf: word compare: %w", ErrInvalidFunction)
		}
		a.CompareImmediate(breg(p.b), int64(p.imm))
	case pkJump:
		target, long, err := ebpfBranchTarget(p, pc, labels, e.ebpf.v4)
		if err != nil {
			return err
		}
		a.SetPC(pc)
		// A gotol is as long as a ja.
		a.JumpForm(target, long)
	case pkJumpIf, pkJumpIfLong:
		if p.d != 0 {
			// Zero, sign and bit tests are other targets' forms.
			return fmt.Errorf("baseline ebpf: branch form %d: %w", p.d, ErrInvalidFunction)
		}
		target, _, err := ebpfBranchTarget(p, pc, labels, p.k == pkJumpIfLong)
		if err != nil {
			return err
		}
		a.SetPC(pc)
		a.JumpIfRange(op.BranchCondition(p.sub), target, p.k == pkJumpIfLong, false)
	case pkCall:
		if p.imm == 0 {
			// Never: calls through an address are refused.
			a.CallC()
			return nil
		}
		if ebpfPassesRegion(e, p) {
			a.Move(1, ebpfR7)
		}
		a.CallSymbol(e.symbols[p.imm-1])
	case pkFrameEnter:
		ebpfState(e).frame = int(p.imm)
		a.FrameEnter(int(p.imm))
	case pkFrameLeave:
		a.FrameLeave(int(p.imm))
	case pkRet:
		a.Ret()
	default:
		return fmt.Errorf("baseline ebpf: physical kind %d: %w", p.k, ErrInvalidFunction)
	}
	return nil
}

// ebpfAccessBits is the width in bits of load or store o.
func ebpfAccessBits(o ir.Opcode) uint8 {
	switch o {
	case ir.OpLoad8, ir.OpStore8:
		return 8
	case ir.OpLoad16, ir.OpStore16:
		return 16
	case ir.OpLoad32, ir.OpStore32:
		return 32
	}
	return 64
}

// ebpfEncodeMemory encodes a pkMemory record: a native-order access at base
// plus a 16-bit displacement (memoryFold). At R10 it is an access folded
// onto a stack area's slots, whose displacement counts from slot 0, so the
// frame is subtracted. Under RegionBits any other access is at R9, which
// ebpfRegionAddress sets. A sign-extending load is the cpu v4 form, or
// without v4 a load that then extends in place.
func ebpfEncodeMemory(e *baselineEngine, a *targetebpf.ByteAssembler, p *bPhys) error {
	if p.c != noReg {
		return fmt.Errorf("baseline ebpf: indexed access: %w", ErrInvalidFunction)
	}
	o := ir.Opcode(p.sub)
	n := ebpfAccessBits(o)
	d, b, disp := breg(p.a), breg(p.b), p.imm
	if b == ebpfR10 {
		frame := ebpfState(e).frame
		if frame == 0 {
			frame = 512
		}
		disp -= uint64(frame)
	} else if e.options.regionBits != 0 {
		ebpfRegionAddress(e, a, b, disp)
		b, disp = ebpfR9, 0
	}
	switch o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64:
		if p.d != 0 && p.d != bSignedLoad {
			return fmt.Errorf("baseline ebpf: load form %d: %w", p.d, ErrInvalidFunction)
		}
		return ebpfLoad(e, a, n, p.d == bSignedLoad, d, b, disp)
	case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
		return a.NarrowMemory(machine.Instruction{Op: machine.OpStoreOffset, Bits: n, A: b, B: d, Disp: disp})
	}
	return fmt.Errorf("baseline ebpf: memory record of %v: %w", o, ErrInvalidFunction)
}

// ebpfLoad loads n bits at b + disp into d, sign-extended when signed: a
// cpu v4 sign-extending load, or a load and a shift pair.
func ebpfLoad(e *baselineEngine, a *targetebpf.ByteAssembler, n uint8, signed bool, d, b backend.Register, disp uint64) error {
	i := machine.Instruction{Op: machine.OpLoadOffset, Bits: n, A: d, B: b, Disp: disp}
	if signed && n < 64 && e.ebpf.v4 {
		i.Arithmetic = op.OpSignExtend
		return a.NarrowMemory(i)
	}
	if err := a.NarrowMemory(i); err != nil {
		return err
	}
	if signed && n < 64 {
		a.SignExtend(d, d, n)
	}
	return a.Err()
}

// ebpfRegionAddress leaves R7 + (b + disp & mask) in R9, the address an
// access at b + disp takes under RegionBits: the displacement is added
// before the mask, so no access leaves the region (ebpf_region.go).
func ebpfRegionAddress(e *baselineEngine, a *targetebpf.ByteAssembler, b backend.Register, disp uint64) {
	if ebpfFits32(disp) {
		a.Move(ebpfR9, b)
		if disp != 0 {
			a.BinaryImmediate(op.OpAdd, 64, ebpfR9, ebpfR9, disp)
		}
	} else {
		a.Constant(ebpfR9, disp)
		a.Binary(op.OpAdd, 64, ebpfR9, ebpfR9, b)
	}
	a.BinaryImmediate(op.OpAnd, 64, ebpfR9, ebpfR9, 1<<e.options.regionBits-1)
	a.Binary(op.OpAdd, 64, ebpfR9, ebpfR9, ebpfR7)
}

// ebpfPassesRegion reports whether call record p passes the region base:
// under RegionBits, every call but one to a softfloat function, which takes
// no base.
func ebpfPassesRegion(e *baselineEngine, p *bPhys) bool {
	return e.options.regionBits != 0 && p.imm != 0 && !strings.HasPrefix(e.symbols[p.imm-1], ebpfSoftfloatPrefix)
}

// ebpfFence emits the fence of the "atomics" extension, a fully ordered
// fetch-or of 0 on the frame's top word through R9.
func ebpfFence(a *targetebpf.ByteAssembler) {
	a.Constant(ebpfR9, 0)
	a.Atomic(machine.Instruction{Op: machine.OpAtomic, Arithmetic: ir.OpAtomicOr, Bits: 64, A: ebpfR9, B: ebpfR10, C: ebpfR9, Disp: ^uint64(7)})
}

// ebpfNarrow zero-extends the low w bits of s into d.
func ebpfNarrow(a *targetebpf.ByteAssembler, d, s backend.Register, w uint8) {
	if w >= 64 {
		a.Move(d, s)
		return
	}
	a.Narrow(d, s, w)
}

// ebpfALUBits is the width the encoder runs a w-bit operation at: the
// 32-bit ALU below 64 bits.
func ebpfALUBits(w uint8) uint8 {
	if w < 64 {
		return 32
	}
	return 64
}

var ebpfShiftBy = [256]op.Opcode{
	ir.OpShiftLeftBy: op.OpShiftLeft, ir.OpShiftRightBy: op.OpShiftRight, ir.OpShiftRightArithmeticBy: op.OpShiftRightArithmetic,
}

// ebpfEncodeOp encodes one IR operation with its registers assigned. Its
// code may use R8 and R9 as temporaries.
func ebpfEncodeOp(e *baselineEngine, a *targetebpf.ByteAssembler, p *bPhys, pc int) error {
	d, s0, s1, s2 := breg(p.a), breg(p.b), breg(p.c), breg(p.d)
	w := p.w
	o := ir.Opcode(p.sub)
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		if p.k == pkOpImm {
			a.BinaryImmediate(o, ebpfALUBits(w), d, s0, ebpfImmediate(w, p.imm))
		} else {
			a.Binary(o, ebpfALUBits(w), d, s0, s1)
		}
		if ebpfNarrowAfter(o, w) {
			a.Narrow(d, d, w)
		}
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		a.Shift(o, w, d, s0, uint8(p.imm))
		if ebpfNarrowAfter(o, w) {
			a.Narrow(d, d, w)
		}
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy:
		i := machine.Instruction{Op: machine.OpShiftBy, Arithmetic: ebpfShiftBy[o], Bits: w, A: d, B: s0, C: s1}
		if p.d == bModuloShift {
			i.Op = machine.OpShiftByModulo
		}
		a.ShiftByInstruction(i)
	case ir.OpAddScaled:
		if p.imm == 0 {
			a.Move(d, s0)
			return a.Err()
		}
		a.Scaled(d, s0, s1, p.imm, 0)
		if w < 64 {
			a.Narrow(d, d, w)
		}
	case ir.OpCastUnsigned:
		if w >= uint8(p.d) {
			a.Move(d, s0)
		} else {
			ebpfNarrow(a, d, s0, w)
		}
	case ir.OpSignExtend:
		a.SignExtend(d, s0, uint8(p.imm))
		if w < 64 {
			a.Narrow(d, d, w)
		}
	case ir.OpLeadingZeros, ir.OpTrailingZeros:
		ebpfCountZeros(a, o == ir.OpLeadingZeros, w, d, s0, pc)
	case ir.OpMulHigh, ir.OpMulHighSigned:
		if w == 64 {
			ebpfMulHigh64(a, o == ir.OpMulHighSigned, d, s0, s1, s2, breg(int8(p.imm)))
		} else {
			ebpfMulHighNarrow(a, o == ir.OpMulHighSigned, w, d, s0, s1)
		}
	case ir.OpCarryAdd, ir.OpBorrowSub:
		arith := op.OpAdd
		if o == ir.OpBorrowSub {
			arith = op.OpSub
		}
		if w == 64 {
			a.WordCarry(machine.Instruction{Op: machine.OpCarryBit, Bits: 64, Arithmetic: arith, A: d, B: s0, C: s1})
			break
		}
		// The operands are zero-extended: the 64-bit sum carries into bit
		// w, and the difference is negative exactly when it borrows.
		a.Binary(arith, 64, ebpfR9, s0, s1)
		shift := w
		if o == ir.OpBorrowSub {
			shift = 63
		}
		a.Shift(op.OpShiftRight, 64, d, ebpfR9, shift)
	case ir.OpAddWithCarry, ir.OpSubWithBorrow:
		// A + or - (B + (C & 1)), with B + (C & 1) in R9 first, so that d may
		// be any operand.
		arith := op.OpAdd
		if o == ir.OpSubWithBorrow {
			arith = op.OpSub
		}
		a.BinaryImmediate(op.OpAnd, 64, ebpfR9, s2, 1)
		a.Binary(op.OpAdd, 64, ebpfR9, ebpfR9, s1)
		a.Binary(arith, 64, d, s0, ebpfR9)
		if w < 64 {
			a.Narrow(d, d, w)
		}
	case ir.OpSelect:
		a.SelectValue(d, s0, s1, s2)
	case ir.OpDiv, ir.OpRem, ir.OpDivSigned, ir.OpRemSigned:
		// Signed ones reach here only with v4, at 32 and 64 bits
		// (ebpfExpands).
		a.Divide(machine.Instruction{Op: machine.OpDivide, Arithmetic: o, Bits: w, A: d, B: s0, C: s1, Imm: p.imm})
	case ir.OpCompare:
		a.CompareSet(op.BranchCondition(p.imm), w, d, s0, s1)
	case ir.OpReverseBytes:
		if w == 8 {
			a.Move(d, s0)
		} else {
			a.ReverseBytes(w, d, s0)
		}
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64:
		n := ebpfAccessBits(o)
		if e.options.regionBits != 0 && s0 != ebpfR10 {
			ebpfRegionAddress(e, a, s0, 0)
			s0 = ebpfR9
		}
		bigEndian := o == ir.OpLoad64 && p.imm == bBigEndian || (o == ir.OpLoad16 || o == ir.OpLoad32) && op.ByteOrder(p.imm&0xff) == op.ByteOrderBigEndian
		if !bigEndian {
			return ebpfLoad(e, a, n, p.d == bSignedLoad, d, s0, 0)
		}
		if err := a.NarrowMemory(machine.Instruction{Op: machine.OpLoadOffset, Bits: n, A: d, B: s0}); err != nil {
			return err
		}
		a.ReverseBytes(n, d, d)
		if p.d == bSignedLoad && n < 64 {
			a.SignExtend(d, d, n)
		}
	case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
		n := ebpfAccessBits(o)
		value := s1
		if o == ir.OpStore64 && p.imm == bBigEndian || (o == ir.OpStore16 || o == ir.OpStore32) && op.ByteOrder(p.imm&0xff) == op.ByteOrderBigEndian {
			a.ReverseBytes(n, ebpfR8, s1)
			value = ebpfR8
		}
		if e.options.regionBits != 0 && s0 != ebpfR10 {
			ebpfRegionAddress(e, a, s0, 0)
			s0 = ebpfR9
		}
		return a.NarrowMemory(machine.Instruction{Op: machine.OpStoreOffset, Bits: n, A: s0, B: value})
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		// With the "atomics" extension only (lower).
		i := atomicInstruction(p, breg)
		if e.options.regionBits != 0 {
			ebpfRegionAddress(e, a, i.B, 0)
			i.B = ebpfR9
		}
		return a.Atomic(i)
	case ir.OpFence:
		ebpfFence(a)
	case ir.OpPrefetch:
		return baselinePrefetch(a, s0, p.imm)
	case ir.OpHint:
		return baselineHint(a, p.imm)
	default:
		return baselineUnsupported("ebpf: %v", o)
	}
	return a.Err()
}

// ebpfCountZeros counts the leading or trailing zeros of the w-bit value in
// s into d, by a binary search with short branches. The value is copied to
// R9 first, so d may be s; pc is the PC of the first instruction. Each step
// compares the value with 1<<sh unsigned, as an immediate below 32 bits and
// in R8 at 32. Leading zeros are w less the bits the steps shift out and
// the last bit. Trailing zeros are the index of the lowest set bit, which
// the steps find once the value is reduced to it (x & -x, -x in R8).
func ebpfCountZeros(a *targetebpf.ByteAssembler, leading bool, w uint8, d, s backend.Register, pc int) {
	start := a.AssembledSize()
	here := func() int { return pc + a.AssembledSize() - start }
	// over branches over the next n instructions when condition holds.
	over := func(condition op.BranchCondition, n int) {
		at := here()
		a.SetPC(at)
		a.JumpIf(condition, at+8*(n+1))
	}
	// step: when x >= 1<<sh, shift it down by sh and add delta to d.
	step := func(sh uint8, delta int64) {
		if sh == 32 {
			a.Constant(ebpfR8, 1<<32)
			a.CompareRegister(ebpfR9, ebpfR8)
		} else {
			a.CompareImmediate(ebpfR9, 1<<sh)
		}
		over(op.BranchBelow, 2)
		a.Shift(op.OpShiftRight, 64, ebpfR9, ebpfR9, sh)
		a.BinaryImmediate(op.OpAdd, 64, d, d, uint64(delta))
	}
	a.Move(ebpfR9, s)
	a.Constant(d, uint64(w))
	if leading {
		for sh := uint8(32); sh >= 1; sh /= 2 {
			if sh < w {
				step(sh, -int64(sh))
			}
		}
		a.Binary(op.OpSub, 64, d, d, ebpfR9)
		return
	}
	// A zero value gives w: skip the reduction, the reset of d and the
	// steps, three instructions each (five at 32).
	n := 4
	for sh := uint8(32); sh >= 1; sh /= 2 {
		if sh < w {
			n += 3
			if sh == 32 {
				n += 2
			}
		}
	}
	a.CompareImmediate(ebpfR9, 0)
	over(op.BranchEqual, n)
	a.Constant(ebpfR8, 0)
	a.Binary(op.OpSub, 64, ebpfR8, ebpfR8, ebpfR9)
	a.Binary(op.OpAnd, 64, ebpfR9, ebpfR9, ebpfR8)
	a.Constant(d, 0)
	for sh := uint8(32); sh >= 1; sh /= 2 {
		if sh < w {
			step(sh, int64(sh))
		}
	}
}

// ebpfMulHighNarrow is the upper half of the product of the w-bit (at most
// 32) values in x and y: their 64-bit product, exact for zero- or
// sign-extended operands of 32 bits, shifted down by w.
func ebpfMulHighNarrow(a *targetebpf.ByteAssembler, signed bool, w uint8, d, x, y backend.Register) {
	if !signed {
		a.Move(ebpfR9, x)
		a.Binary(op.OpMul, 64, ebpfR9, ebpfR9, y)
		a.Shift(op.OpShiftRight, 64, d, ebpfR9, w)
		return
	}
	a.SignExtend(ebpfR9, x, w)
	a.SignExtend(ebpfR8, y, w)
	a.Binary(op.OpMul, 64, ebpfR9, ebpfR9, ebpfR8)
	a.Shift(op.OpShiftRight, 64, ebpfR9, ebpfR9, w)
	ebpfNarrow(a, d, ebpfR9, w)
}

// ebpfMulHigh64 is the upper 64 bits of the 128-bit product of x and y,
// from 32-bit halves: with p1 = xh*yl and p2 = xl*yh,
// mid = p1 + (xl*yl >> 32) cannot overflow, nor can (mid & m) + p2, and the
// result is xh*yh + (mid >> 32) + ((mid & m) + p2 >> 32). A signed product
// subtracts y when x is negative and x when y is. t and u are temporaries
// distinct from d, x and y, beside R8 and R9; d is written last, so it may
// be x or y.
func ebpfMulHigh64(a *targetebpf.ByteAssembler, signed bool, d, x, y, t, u backend.Register) {
	s, r8 := ebpfR9, ebpfR8
	a.Shift(op.OpShiftRight, 64, s, x, 32) // xh
	a.Narrow(t, y, 32)                     // yl
	a.Binary(op.OpMul, 64, u, s, t)        // p1
	a.Narrow(s, x, 32)                     // xl
	a.Binary(op.OpMul, 64, t, t, s)        // xl*yl
	a.Shift(op.OpShiftRight, 64, t, t, 32)
	a.Binary(op.OpAdd, 64, u, u, t)         // mid
	a.Shift(op.OpShiftRight, 64, t, y, 32)  // yh
	a.Binary(op.OpMul, 64, s, s, t)         // p2
	a.Narrow(r8, u, 32)                     // mid & m
	a.Binary(op.OpAdd, 64, s, s, r8)        // (mid & m) + p2
	a.Shift(op.OpShiftRight, 64, s, s, 32)  // its carry into the upper half
	a.Shift(op.OpShiftRight, 64, u, u, 32)  // mid >> 32
	a.Binary(op.OpAdd, 64, u, u, s)         // both
	a.Shift(op.OpShiftRight, 64, r8, x, 32) // xh
	a.Binary(op.OpMul, 64, t, t, r8)        // xh*yh
	a.Binary(op.OpAdd, 64, t, t, u)
	if signed {
		a.Shift(op.OpShiftRightArithmetic, 64, r8, x, 63)
		a.Binary(op.OpAnd, 64, r8, r8, y)
		a.Binary(op.OpSub, 64, t, t, r8)
		a.Shift(op.OpShiftRightArithmetic, 64, r8, y, 63)
		a.Binary(op.OpAnd, 64, r8, r8, x)
		a.Binary(op.OpSub, 64, t, t, r8)
	}
	a.Move(d, t)
}

// adjustReport: the VM restores R6-R9 for the caller, so a function
// clobbers at most R0-R5, as the optimized tier reports, and there are no
// flags.
func (x ebpfBaselineArch) adjustReport(u *baselineUnit, r *abi.EmissionReport) {
	f := &u.facts
	if u.options.regionBits != 0 {
		// The region base takes R1: the parameters are in R2-R5. The
		// lists may be shared, so the shifted ones are copies.
		shifted := ebpfShiftArguments(abi.CallEffect{ArgumentRegisters: r.ArgumentRegisters, ArgumentLocations: r.ArgumentLocations}.Clone())
		r.ArgumentRegisters, r.ArgumentLocations = shifted.ArgumentRegisters, shifted.ArgumentLocations
	}
	r.FlagsClobbered = false
	r.ClobberedRegisters = r.ClobberedRegisters[:0]
	for reg := int8(0); reg <= 5; reg++ {
		if (f.used|f.callers)&regBit(reg) != 0 {
			r.ClobberedRegisters = append(r.ClobberedRegisters, x.registerName(reg))
		}
	}
}

// regionEntry is 1 when the function takes a region base (TargetSpec.
// RegionBits on eBPF), which the prologue moves from R1 to R7.
func (e *baselineEngine) regionEntry() int {
	if e.archID == archEBPF && e.options.regionBits != 0 {
		return 1
	}
	return 0
}

// ebpfRegionCall is effect, a call record r's, under RegionBits: unless r
// calls a softfloat function, R1 takes the base (ebpfPassesRegion), so the
// arguments are in R2-R5.
func (e *baselineEngine) ebpfRegionCall(r *bRec, effect abi.CallEffect) (abi.CallEffect, error) {
	symbol := e.directSymbol(e.args[r.x])
	if symbol == 0 || strings.HasPrefix(e.symbols[symbol-1], ebpfSoftfloatPrefix) {
		return effect, nil
	}
	if n := len(effect.ArgumentRegisters); n > len(ebpfRegionParams) {
		return effect, ebpfRegionArityError(n, "call arguments")
	}
	return ebpfShiftArguments(effect.Clone()), nil
}

// ebpfShiftArguments moves effect's argument registers one register up, as
// the region base takes R1.
func ebpfShiftArguments(effect abi.CallEffect) abi.CallEffect {
	for k, name := range effect.ArgumentRegisters {
		effect.ArgumentRegisters[k] = ebpfNextRegister(name)
	}
	for _, location := range effect.ArgumentLocations {
		for k := range location.Words {
			if w := &location.Words[k]; w.Storage == abi.Register {
				w.Register = ebpfNextRegister(w.Register)
			}
		}
	}
	return effect
}

// ebpfNextRegister names the register after eBPF register name.
func ebpfNextRegister(name string) string {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "R"))
	if err != nil {
		return name
	}
	return "R" + strconv.Itoa(n+1)
}

// ebpfRegionArityError is the limit of four arguments beside the region
// base.
func ebpfRegionArityError(n int, detail string) error {
	return &LimitError{Kind: LimitArguments, Needed: n, Limit: len(ebpfRegionParams), Arch: "ebpf", Detail: detail + " beside the RegionBits base"}
}
