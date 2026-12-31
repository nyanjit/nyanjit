package compile

import (
	"fmt"
	"math/bits"
	"strconv"
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
	"github.com/nyanjit/nyanjit/ir"
)

// arm64BaselineArch is the baseline engine's arm64 part. It encodes through
// targetarm64's ByteAssembler and TextAssembler methods directly.
type arm64BaselineArch struct{}

// arm64Encoder is the method set the baseline uses from both arm64
// assemblers.
type arm64Encoder interface {
	Control(machine.Instruction) error
	Vector(machine.Instruction) error
	SetPC(int)
	AssembledSize() int
	Err() error
	Constant(backend.Register, uint64)
	Symbol(backend.Register, string)
	Move(backend.Register, backend.Register)
	Binary(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	BinaryImmediate(op.Opcode, uint8, backend.Register, backend.Register, uint64)
	BinaryNoFlags(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	BinaryImmediateNoFlags(op.Opcode, uint8, backend.Register, backend.Register, uint64)
	AndNot(uint8, backend.Register, backend.Register, backend.Register)
	Narrow(backend.Register, backend.Register, uint8)
	SignExtend(backend.Register, backend.Register, uint8)
	SignExtendInstruction(machine.Instruction)
	NarrowInstruction(machine.Instruction)
	BitFieldInsert(machine.Instruction)
	Shift(op.Opcode, uint8, backend.Register, backend.Register, uint8)
	Scaled(backend.Register, backend.Register, backend.Register, uint64, uint64)
	ScaledInstruction(machine.Instruction)
	MulAdd(backend.Register, backend.Register, backend.Register, backend.Register)
	SelectValue(backend.Register, backend.Register, backend.Register, backend.Register)
	Load64(backend.Register, backend.Register)
	Store64(backend.Register, backend.Register)
	LoadOffset(backend.Register, backend.Register, uint64)
	StoreOffset(backend.Register, backend.Register, uint64)
	LoadAddress(backend.Register, backend.Register, backend.Register, uint64, uint64)
	StoreAddress(backend.Register, backend.Register, backend.Register, uint64, uint64)
	Load8(backend.Register, backend.Register)
	Store8(backend.Register, backend.Register)
	NarrowMemory(machine.Instruction) error
	SignedLoad32(machine.Instruction) error
	Atomic(machine.Instruction) error
	Barrier(machine.Barrier) error
	Spill(backend.Register, int)
	SlotAddress(backend.Register, int)
	Reload(backend.Register, int)
	SpillPair(backend.Register, backend.Register, int)
	ReloadPair(backend.Register, backend.Register, int)
	FrameRecordEnter(int)
	FrameRecordLeave(int)
	TailCallRecord(int)
	TailCall(machine.Instruction) error
	FloatMemory(machine.Instruction) error
	Float(machine.Instruction)
	FloatUnary(op.Opcode, uint8, backend.Register, backend.Register)
	FloatBinary(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	FloatFMA(uint8, backend.Register, backend.Register, backend.Register, backend.Register)
	FloatConvert(machine.Instruction)
	FloatCompare(op.FloatCondition, uint8, backend.Register, backend.Register, backend.Register)
	CompareSet(op.BranchCondition, uint8, backend.Register, backend.Register, backend.Register)
	SelectFlags(backend.Register, backend.Register, backend.Register, op.BranchCondition)
	ReverseBytes(uint8, backend.Register, backend.Register)
	Divide(machine.Instruction)
	MulHigh(uint8, backend.Register, backend.Register, backend.Register)
	MulHighSigned(uint8, backend.Register, backend.Register, backend.Register)
	WordCarry(machine.Instruction)
	ShiftBy(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	ShiftByModulo(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	CountZeros(op.Opcode, uint8, backend.Register, backend.Register)
	OnesCount(uint8, backend.Register, backend.Register)
	CompareImmediate(backend.Register, int64)
	CompareRegister(backend.Register, backend.Register)
	Compare(machine.Instruction) error
	SetCondition(op.BranchCondition, backend.Register)
	Literal(machine.Instruction) error
	Jump(int)
	JumpIfForm(op.BranchCondition, int, bool)
	BranchZero(backend.Register, uint8, bool, int, bool)
	BranchBit(backend.Register, uint8, uint8, bool, int, bool)
	CallSymbol(string)
	CallC()
	Syscall()
	FrameEnter(int)
	FrameLeave(int)
	Ret()
}

var (
	_ arm64Encoder = (*targetarm64.ByteAssembler)(nil)
	_ arm64Encoder = (*targetarm64.TextAssembler)(nil)
)

const (
	arm64X16 int8 = 16
	arm64X17 int8 = 17
	arm64V31 int8 = fpBase + 31
	// arm64ZR is register 31 as a store's data: XZR (WZR). As a base it
	// is SP (slotBase).
	arm64ZR int8 = 31
)

var (
	arm64SavedGP   = []int8{19, 20, 21, 22, 23, 24, 25, 26, 27}
	arm64SavedFP   = []int8{fpBase + 8, fpBase + 9, fpBase + 10, fpBase + 11, fpBase + 12, fpBase + 13, fpBase + 14, fpBase + 15}
	arm64ParamsC   = []int8{0, 1, 2, 3, 4, 5, 6, 7}
	arm64ParamsGo  = []int8{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	arm64Models    [2][2]baselineModel // by stack practice and Go entry
	arm64ModelOnce sync.Once
)

// model returns the arm64 register model. X16 and X17 are the engine's
// scratch registers, X18 is the platform register, X28 is Go's g, X29 and
// X30 are the frame and link registers; X8 is the workspace pointer without
// a platform stack. V31 is the floating-point scratch.
func (arm64BaselineArch) model(o compileOptions) baselineModel {
	arm64ModelOnce.Do(func() {
		for stack := range 2 {
			for goEntry := range 2 {
				m := baselineModel{
					calleeSavedGP: arm64SavedGP, calleeSavedFP: arm64SavedFP,
					params: arm64ParamsC, results: [2]int8{0, 1},
					transit: arm64X16, cycle: arm64X17, scratchFP: arm64V31,
					callTarget: arm64X16, fpMemory: true,
				}
				if goEntry == 1 {
					m.params = arm64ParamsGo
				}
				for r := int8(0); r <= 15; r++ {
					if r != 8 || abi.StackPractice(stack) == abi.StackPlatform {
						m.allocatable |= regBit(r)
					}
				}
				for _, r := range m.calleeSavedGP {
					m.allocatable |= regBit(r)
					m.saved |= regBit(r)
				}
				for r := int8(0); r < 31; r++ {
					m.allocatable |= regBit(fpBase + r)
				}
				for _, r := range m.calleeSavedFP {
					m.saved |= regBit(r)
				}
				arm64Models[stack][goEntry] = m
			}
		}
	})
	stack, goEntry := 0, 0
	if o.Stack == abi.StackPlatform {
		stack = 1
	}
	if o.ABI == abi.Go {
		goEntry = 1
	}
	m := arm64Models[stack][goEntry]
	m.goHomes = baselineGoHomes(o)
	m.spillLimit = maxSpillSlots
	if o.Stack == abi.StackPlatform {
		m.spillLimit -= 1 + m.goHomes
	}
	return m
}

func (arm64BaselineArch) foldable(r *bRec, k int, imm uint64) bool {
	if k != 1 {
		return false
	}
	switch r.op {
	case bOpVInsert:
		// INS takes XZR for a zero scalar.
		return imm == 0
	case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
		// STR, STRH and STRB store XZR for a zero (arm64ZR). A big-endian
		// store reverses or shifts its data in a register first.
		return imm == 0 && (r.op == ir.OpStore8 || op.ByteOrder(r.ord) != op.ByteOrderBigEndian)
	case ir.OpAtomicStore:
		// STLR stores XZR as well.
		return imm == 0
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor:
		return (targetarm64.Policy{}).CanBinaryImmediate(r.op, arm64OpWidth(r.bits), imm)
	case ir.OpMul:
		// x*(2^k+1) is ADD x, x, LSL #k, in W for 32 bits.
		return (r.bits == 64 || r.bits == 32 && imm <= 1<<31+1) && imm > 1 && (imm-1)&(imm-2) == 0
	case ir.OpCompare:
		// CMP or CMN with a 12-bit immediate, shifted or not
		// (compareImmediate); W compares the constant's low word.
		v := int64(imm)
		if r.bits == 32 {
			v = int64(int32(imm))
		} else if r.bits != 64 {
			return false
		}
		if v < 0 {
			// -MinInt64 is MinInt64: no CMN immediate.
			if v = -v; v < 0 {
				return false
			}
		}
		return v <= 4095 || v&4095 == 0 && v <= 4095<<12
	}
	return false
}

// arm64Scaled is d = b + c*scale (a power of two) as one ADD with a
// shifted register, of 32 bits (W, zero-extending) or 64.
func arm64Scaled(a arm64Encoder, w uint8, d, b, c backend.Register, scale uint64) {
	a.ScaledInstruction(machine.Instruction{Op: machine.OpScaled, Bits: arm64OpWidth(w), A: d, B: b, C: c, Imm: scale})
}

// arm64SignedIndex in a scaled add or indexed load selects SXTW.
const arm64SignedIndex = -2
const arm64StridePair = -3

// arm64SetFlags in the d of an OpAnd record selects ANDS: a branch or select
// reads its flags (fusedCompare).
const arm64SetFlags = 1

// arm64AndNot in the d of an OpAnd record selects BIC, b &^ c (bOpAndNot).
const arm64AndNot = 2

// bOpAndNot is a &^ b on arm64: an OpAnd of an OpXor of b with all ones
// (andNot). It lowers as BIC, which writes no flags.
const bOpAndNot ir.Opcode = 252

// The and-not record stays clear of the vector and copy records.
var _ [bOpAndNot - bOpVScalar - 1]struct{}

func arm64OpWidth(w uint8) uint8 {
	if w <= 32 {
		return 32
	}
	return 64
}

func (x arm64BaselineArch) lower(e *baselineEngine, r *bRec, dst int8, src [3]int8) error {
	if isIntrinsic(r.op) || vectorIntrinsic(r.op) {
		e.lowerCrypto(r, dst, src)
		return nil
	}
	if isVectorRecord(r.op) {
		e.lowerVector(r, dst, src)
		return nil
	}
	switch r.op {
	case bOpAndNot:
		p := e.slot()
		p.k, p.sub, p.w, p.a, p.b, p.c, p.d = pkOp, uint8(ir.OpAnd), r.bits, dst, src[0], src[1], arm64AndNot
		p.sz = 4
		return nil
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul, ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
		// The hot operations, written in place with their size.
		p := e.slot()
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkOp, uint8(r.op), r.bits, dst, src[0], src[1], r.imm
		if src[1] < 0 && r.op != ir.OpShiftLeft && r.op != ir.OpShiftRight && r.op != ir.OpShiftRightArithmetic {
			p.k, p.imm = pkOpImm, e.recs[r.b].imm
		}
		p.sz = uint8(arm64FastOpSize(p))
		return nil
	case ir.OpOnesCount:
		// The AdvSIMD count writes V31, the floating-point scratch.
		e.alloc.used |= regBit(e.m.scratchFP)
	}
	if r.op >= ir.OpAtomicLoad && r.op <= ir.OpFence {
		if r.op == ir.OpAtomicStore && src[1] == noReg {
			src[1] = arm64ZR // a folded zero (foldable)
		}
		e.lowerAtomic(r, dst, src, 0, false)
		return nil
	}
	if r.op == ir.OpCompare && src[1] < 0 {
		e.compareImmediate(r, dst, src[0])
		return nil
	}
	p := bPhys{k: pkOp, sub: uint8(r.op), w: r.bits, a: dst, b: src[0], c: src[1], d: src[2], imm: r.imm}
	moduloShift(r, &p)
	switch r.op {
	case ir.OpAddScaled:
		if p.w == 64 && p.d == 0 && p.b != arm64X16 && p.c != arm64X16 && e.optimizeARM64() {
			if power, _, _ := arm64Stride(p.imm); power != 0 {
				p.d = arm64StridePair
				p.sz = 8
			}
		}
	case ir.OpCastUnsigned, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned, ir.OpFCompare:
		p.d = int8(e.sourceBits(r))
	case ir.OpLoad64, ir.OpStore64:
		p.imm = bigEndian64(r)
	case ir.OpLoad8:
		p.d = e.loadSign()
	case ir.OpLoad16, ir.OpLoad32, ir.OpStore16, ir.OpStore32:
		p.imm = uint64(r.ord)
		if (r.op == ir.OpStore16 || r.op == ir.OpStore32) && op.ByteOrder(r.ord) == op.ByteOrderBigEndian {
			p.k = pkOpImm
		}
		if r.op == ir.OpLoad16 || r.op == ir.OpLoad32 {
			p.d = e.loadSign()
		}
	case ir.OpFMA:
		if !(targetarm64.Policy{}).SupportsFloatFMA() {
			return limitf("baseline arm64: FMA, which the target policy does not support")
		}
	case ir.OpSelect:
		if c, ok := e.fusedCompare(r.a); ok {
			p.imm = uint64(c) | bFlagSelect
		}
	}
	if isStoreRecord(r.op) && src[1] == noReg {
		// A folded zero (foldable).
		p.c = arm64ZR
	}
	e.put(p)
	return nil
}

// breg converts an engine register to the backend's numbering.
func breg(r int8) backend.Register {
	if r >= fpBase {
		return backend.VectorRegister(uint8(r - fpBase))
	}
	return backend.Register(r)
}

// arm64ImmediateWords counts the wide moves the arm64 encoder builds value
// with: one W-form MOVN for a 32-bit value with an all-ones half that is not
// one MOVZ (0xffff, 0xffff0000), else MOVZ or MOVN and a MOVK per further
// half.
func arm64ImmediateWords(value uint64) int {
	if value>>32 == 0 && (uint16(value) == 0xffff || uint16(value>>16) == 0xffff) {
		return 1
	}
	zeros, ones := 0, 0
	for i := 0; i < 64; i += 16 {
		h := uint16(value >> i)
		if h != 0 {
			zeros++
		}
		if h != 0xffff {
			ones++
		}
	}
	return max(1, min(zeros, ones))
}

func (arm64BaselineArch) slotFits(e *baselineEngine, slot uint64) bool {
	off := slot * 8
	if e.options.Stack == abi.StackPlatform {
		off += uint64(1+e.m.goHomes) * 8
	}
	return off <= 32760
}

// arm64PairFits reports whether slots slot and slot+1 take one STP or LDP,
// whose scaled offset reaches 63 words.
func arm64PairFits(e *baselineEngine, slot uint64) bool {
	if e.options.Stack == abi.StackPlatform {
		slot += uint64(1 + e.m.goHomes)
	}
	return slot <= 63
}

func (x arm64BaselineArch) size(e *baselineEngine, p *bPhys) int {
	switch p.k {
	case pkSequence, pkJumpTable, pkData:
		return int(p.sz)
	case pkLabel:
		return 0
	case pkMove:
		if p.a == p.b {
			return 0
		}
		return 4
	case pkConst:
		n := 4 * arm64ImmediateWords(p.imm)
		if p.a >= fpBase {
			n += 4
		}
		return n
	case pkSymbol:
		if p.a >= fpBase {
			return 20
		}
		return 16
	case pkSpill, pkReload:
		if p.a < fpBase || x.slotFits(e, p.imm) {
			return 4
		}
	case pkOp, pkOpImm:
		if n := arm64FastOpSize(p); n != 0 {
			return n
		}
	case pkCmp, pkCmpImm, pkJump, pkJumpIf, pkCall, pkSyscall, pkRet, pkMemory, pkSpillPair, pkReloadPair, pkSetCond:
		return 4
	case pkJumpIfLong:
		return 8
	case pkLiteral:
		if p.sub != 0 {
			return 20
		}
		return 4
	case pkTable:
		// ADR, or ADR and ADD in the long form; FMOV into an FP destination.
		n := 4
		if p.sub != 0 {
			n = 8
		}
		if p.a >= fpBase {
			n += 4
		}
		return n
	case pkFrameEnter:
		if p.sub != 0 {
			return targetarm64.FrameRecordEnterSize(int(p.imm))
		}
		return targetarm64.FrameEnterSize(int(p.imm))
	case pkFrameLeave:
		if p.sub != 0 {
			return targetarm64.FrameRecordLeaveSize(int(p.imm))
		}
		return targetarm64.FrameLeaveSize(int(p.imm))
	}
	// Measure the rest by encoding them once.
	asm := e.emit.scratch(e)
	asm.Reset()
	if err := arm64EncodeOne(e, asm, p, 0, nil); err != nil || asm.Err() != nil {
		e.emit.recordSizeError(err, asm.Err())
		return 4
	}
	return asm.AssembledSize()
}

// arm64FastOpSize sizes the common operations without encoding them.
func arm64FastOpSize(p *bPhys) int {
	if sizedBigEndian(p) {
		return 0
	}
	switch ir.Opcode(p.sub) {
	case ir.OpAdd, ir.OpSub, ir.OpMul:
		if p.w < 32 {
			return 8
		}
		return 4
	case ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpLoad8, ir.OpLoad64, ir.OpStore8, ir.OpStore64:
		return 4
	case ir.OpShiftLeft, ir.OpShiftRightArithmetic:
		if p.w < 32 {
			return 8
		}
		return 4
	case ir.OpShiftRight:
		return 4
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFSqrt, ir.OpFConvert, ir.OpFMA,
		ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		return 4
	}
	return 0
}

func (arm64BaselineArch) longBranch(p *bPhys, pc, target int) bool {
	d := (target - pc) / 4
	if p.d == bSignBranch || p.d == bNarrowSignBranch || p.d == bBitBranch {
		// TBZ and TBNZ reach ±32 KiB.
		return d < -(1<<13) || d >= 1<<13
	}
	return d < -(1<<18) || d >= 1<<18
}

func (arm64BaselineArch) frame(e *baselineEngine, slots int, hasCall bool) (int, error) {
	if e.options.Stack != abi.StackPlatform {
		return 0, nil
	}
	if slots == 0 && !hasCall {
		return 0, nil
	}
	frame := targetarm64.FrameBytes(slots+e.m.goHomes, hasCall)
	if frame > e.options.StackBytesAvailable {
		return 0, stackBudgetError(frame, e.options.StackBytesAvailable)
	}
	return frame, nil
}

func (arm64BaselineArch) encoder(e *baselineEngine, text bool) baselineEncoder {
	homes := e.m.goHomes
	if !e.emit.armCPUReady || e.options.target == nil {
		e.emit.bindARM64CPU(e)
	}
	if text {
		return targetarm64.NewTextAssembler(e.options.Stack, homes).WithCPU(e.emit.armCPU)
	}
	if e.emit.asm == nil || e.emit.asmStack != e.options.Stack || e.emit.asmHomes != homes {
		e.emit.asm = targetarm64.NewByteAssembler(e.options.Stack, homes)
		e.emit.asmStack, e.emit.asmHomes = e.options.Stack, homes
	} else {
		e.emit.asm.Reset()
	}
	return e.emit.asm.WithCPU(e.emit.armCPU)
}

func (s *baselineEmitState) bindARM64CPU(e *baselineEngine) {
	if e.options.cpuBound {
		s.armCPU = e.options.target.cpu
	} else {
		e.options.cpuBound = e.options.target != nil && e.options.target.resolvedFor(e.options)
		s.armCPU = resolvedFeatures(e.options)
	}
	s.armCPUReady = true
	if s.sizer != nil {
		s.sizer.WithCPU(s.armCPU)
	}
}

func (s *baselineEmitState) scratch(e *baselineEngine) *targetarm64.ByteAssembler {
	homes := e.m.goHomes
	if s.sizer == nil || s.sizerStack != e.options.Stack || s.sizerHomes != homes {
		if !s.armCPUReady {
			s.bindARM64CPU(e)
		}
		s.sizer = targetarm64.NewByteAssembler(e.options.Stack, homes).WithCPU(s.armCPU)
		s.sizerStack, s.sizerHomes = e.options.Stack, homes
	}
	return s.sizer
}

func (arm64BaselineArch) registerName(r int8) string {
	if r >= fpBase {
		return baselineVNames[r-fpBase]
	}
	return baselineXNames[r]
}

func (arm64BaselineArch) register(name string) (int8, bool) {
	if len(name) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(name[1:])
	if err != nil || n < 0 {
		return 0, false
	}
	switch name[0] {
	case 'X':
		if n <= 30 {
			return int8(n), true
		}
	case 'V', 'D':
		if n <= 31 {
			return fpBase + int8(n), true
		}
	}
	return 0, false
}

func (arm64BaselineArch) encode(e *baselineEngine, enc baselineEncoder, ps []bPhys, pc int, labels []int32) (int, error) {
	if asm, ok := enc.(*targetarm64.ByteAssembler); ok {
		// The common path: concrete calls the compiler can inline.
		for i := range ps {
			p := &ps[i]
			if p.k == pkAlign {
				if err := baselineEmitAlignment(enc, "arm64", int(p.sz)); err != nil {
					return pc, err
				}
				pc += int(p.sz)
				continue
			}
			if err := arm64EncodeFast(e, asm, p, pc, labels); err != nil {
				return pc, err
			}
			pc += int(p.sz)
		}
		return pc, nil
	}
	a := enc.(arm64Encoder)
	for i := range ps {
		p := &ps[i]
		if p.k == pkAlign {
			if err := baselineEmitAlignment(enc, "arm64", int(p.sz)); err != nil {
				return pc, err
			}
			pc += int(p.sz)
			continue
		}
		if err := arm64EncodeOne(e, a, p, pc, labels); err != nil {
			return pc, err
		}
		pc += int(p.sz)
	}
	return pc, nil
}

// arm64EncodeFast encodes the most frequent records with direct calls and
// defers the rest to arm64EncodeOne.
func arm64EncodeFast(e *baselineEngine, a *targetarm64.ByteAssembler, p *bPhys, pc int, labels []int32) error {
	switch p.k {
	case pkMemory:
		if p.c == noReg {
			switch ir.Opcode(p.sub) {
			case ir.OpLoad64:
				a.LoadOffset(breg(p.a), breg(p.b), p.imm)
				return nil
			case ir.OpStore64:
				a.StoreOffset(breg(p.b), breg(p.a), p.imm)
				return nil
			}
		}
	case pkLabel:
		return nil
	case pkMove:
		if p.a < fpBase && p.b < fpBase {
			a.Move(breg(p.a), breg(p.b))
			return nil
		}
	case pkConst:
		if p.a < fpBase {
			a.Constant(breg(p.a), p.imm)
			return nil
		}
	case pkSpill:
		if p.a < fpBase {
			a.Spill(breg(p.a), int(p.imm))
			return nil
		}
	case pkReload:
		if p.a < fpBase {
			a.Reload(breg(p.a), int(p.imm))
			return nil
		}
	case pkOp:
		w := p.w
		if w >= 32 {
			switch o := ir.Opcode(p.sub); o {
			case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
				// The engine emits every compare right before its branch, so an
				// operation's flags are never read but an ANDS's: use the
				// flag-free forms.
				if o == ir.OpAnd && p.d == arm64AndNot {
					a.AndNot(w, breg(p.a), breg(p.b), breg(p.c))
				} else if p.d == arm64SetFlags {
					a.Binary(o, w, breg(p.a), breg(p.b), breg(p.c))
				} else {
					a.BinaryNoFlags(o, w, breg(p.a), breg(p.b), breg(p.c))
				}
				return nil
			case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
				if o == ir.OpShiftRight && p.d != 0 {
					// A shift and a low-bit mask (lowerExtract).
					break
				}
				a.Shift(o, w, breg(p.a), breg(p.b), uint8(p.imm))
				return nil
			}
		}
	case pkOpImm:
		if w := p.w; w >= 32 {
			switch o := ir.Opcode(p.sub); o {
			case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor:
				arm64BinaryImmediate(a, o, w, breg(p.a), breg(p.b), p.imm, p.d == arm64SetFlags)
				return nil
			case ir.OpMul:
				arm64Scaled(a, w, breg(p.a), breg(p.b), breg(p.b), p.imm-1)
				return nil
			}
		}
	}
	return arm64EncodeOne(e, a, p, pc, labels)
}

func arm64EncodeOne(e *baselineEngine, a arm64Encoder, p *bPhys, pc int, labels []int32) error {
	switch p.k {
	case pkSequence:
		return encodeSequence(e.seqs, a.(machine.Assembler), p, pc)
	case pkJumpTable:
		return encodeJumpTable(e, a.(machine.Assembler), p, pc, labels)
	case pkData:
		// Encoded with its pkJumpTable.
		return nil
	case pkReturnAddress, pkFrameAddress:
		return encodeFrameValue(e, a.(frameValueAssembler), p, 30, 31)
	case pkMemory:
		if p.d == arm64SignedIndex {
			a.ScaledInstruction(machine.Instruction{Op: machine.OpLoadAddress, Bits: p.w, A: breg(p.a), B: breg(p.b), C: breg(p.c), Imm: p.imm, SignedIndex: true})
			return nil
		}
		return baselineEncodeMemory(a, p)
	case pkLabel:
	case pkMove:
		if p.a == p.b {
			return nil
		}
		if p.w == 128 {
			return a.Vector(vectorMemory(p))
		}
		if p.a < fpBase && p.b < fpBase {
			a.Move(breg(p.a), breg(p.b))
		} else {
			a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: breg(p.a), B: breg(p.b)})
		}
	case pkConst:
		if p.a >= fpBase {
			a.Constant(breg(arm64X16), p.imm)
			a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: breg(p.a), B: breg(arm64X16)})
		} else {
			a.Constant(breg(p.a), p.imm)
		}
	case pkSymbol:
		name := e.symbols[p.imm]
		if p.a >= fpBase {
			a.Symbol(breg(arm64X16), name)
			a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: breg(p.a), B: breg(arm64X16)})
		} else {
			a.Symbol(breg(p.a), name)
		}
	case pkSpill:
		if p.w == 128 {
			return a.Vector(vectorMemory(p))
		}
		if p.a >= fpBase {
			return a.FloatMemory(machine.Instruction{Op: machine.OpFloatSpill, A: breg(p.a), Slot: int(p.imm)})
		}
		a.Spill(breg(p.a), int(p.imm))
	case pkSlotAddress:
		a.SlotAddress(breg(p.a), int(p.imm))
	case pkReload:
		if p.w == 128 {
			return a.Vector(vectorMemory(p))
		}
		if p.a >= fpBase {
			return a.FloatMemory(machine.Instruction{Op: machine.OpFloatReload, A: breg(p.a), Slot: int(p.imm)})
		}
		a.Reload(breg(p.a), int(p.imm))
	case pkSpillPair:
		a.SpillPair(breg(p.a), breg(p.b), int(p.imm))
	case pkReloadPair:
		a.ReloadPair(breg(p.a), breg(p.b), int(p.imm))
	case pkVector:
		return a.Vector(e.vectorInstruction(p))
	case pkOp, pkOpImm:
		return arm64EncodeOp(a, p)
	case pkBarrier, pkClamp:
		return arm64EncodeHarden(a, p)
	case pkCmp:
		if p.imm != 0 {
			return a.Compare(machine.Instruction{Op: machine.OpCompareRegister, Bits: 64, A: breg(p.b), B: breg(p.c), Arithmetic: op.OpShiftRightArithmetic, Imm: p.imm})
		}
		if p.d == bWordCompare {
			return a.Compare(machine.Instruction{Op: machine.OpCompareRegister, Bits: 32, A: breg(p.b), B: breg(p.c)})
		}
		a.CompareRegister(breg(p.b), breg(p.c))
	case pkCmpImm:
		if p.d == bWordCompare {
			return a.Compare(machine.Instruction{Op: machine.OpCompareImmediate, Bits: 32, A: breg(p.b), Imm: p.imm})
		}
		a.CompareImmediate(breg(p.b), int64(p.imm))
	case pkSetCond:
		a.SetCondition(op.BranchCondition(p.sub), breg(p.a))
	case pkJump:
		a.SetPC(pc)
		if labels != nil {
			a.Jump(int(labels[p.imm]))
		} else {
			a.Jump(pc)
		}
	case pkJumpIf, pkJumpIfLong:
		a.SetPC(pc)
		target := pc
		if labels != nil {
			target = int(labels[p.imm])
		}
		switch p.d {
		case bZeroBranch:
			a.BranchZero(breg(p.b), p.w, p.sub == uint8(ir.BranchNotEqual), target, p.k == pkJumpIfLong)
			return nil
		case bSignBranch:
			// The register image's sign: TBNZ or TBZ on bit 63.
			a.BranchBit(breg(p.b), 64, 63, p.sub == uint8(ir.BranchLess), target, p.k == pkJumpIfLong)
			return nil
		case bBitBranch:
			a.BranchBit(breg(p.b), 64, uint8(p.a), p.sub == uint8(ir.BranchNotEqual), target, p.k == pkJumpIfLong)
			return nil
		case bNarrowSignBranch:
			// A narrower value's sign: TBNZ or TBZ on bit w-1.
			a.BranchBit(breg(p.b), 64, p.w-1, p.sub == uint8(ir.BranchLess), target, p.k == pkJumpIfLong)
			return nil
		}
		a.JumpIfForm(op.BranchCondition(p.sub), target, p.k == pkJumpIfLong)
	case pkCall:
		if p.imm != 0 {
			a.CallSymbol(e.symbols[p.imm-1])
		} else {
			a.CallC()
		}
	case pkSyscall:
		a.Syscall()
	case pkFrameEnter:
		if p.sub != 0 {
			a.FrameRecordEnter(int(p.imm))
		} else {
			a.FrameEnter(int(p.imm))
		}
	case pkFrameLeave:
		if p.sub != 0 {
			a.FrameRecordLeave(int(p.imm))
		} else {
			a.FrameLeave(int(p.imm))
		}
	case pkTailCall:
		if p.sub == arm64DirectTail {
			return a.TailCall(machine.Instruction{Op: machine.OpTailCall, Symbol: e.symbols[p.imm-1]})
		}
		if p.sub == arm64RegisterTail {
			return a.Control(machine.Instruction{Op: machine.OpJumpRegister, A: breg(p.a)})
		}
		if p.sub != 0 {
			a.TailCallRecord(int(p.imm))
			return nil
		}
		return baselineTailCall(a, p.imm, p.w)
	case pkRet:
		a.Ret()
	case pkLiteral:
		a.SetPC(pc)
		return a.Literal(machine.Instruction{Op: machine.OpLiteralLoad, A: breg(p.a), Bits: max(p.w, 64),
			Disp: uint64(e.emit.poolBase + 8*int(p.imm)), Long: p.sub != 0})
	case pkTable:
		a.SetPC(pc)
		d := breg(p.a)
		if p.a >= fpBase {
			d = breg(arm64X16)
		}
		if err := a.Literal(machine.Instruction{Op: machine.OpLiteralAddress, A: d, Disp: uint64(e.emit.tableBase), Long: p.sub != 0}); err != nil {
			return err
		}
		if p.a >= fpBase {
			a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: breg(p.a), B: d})
		}
	case pkFloatABI:
		a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: p.w, A: breg(p.a), B: breg(p.b)})
	default:
		return fmt.Errorf("baseline arm64: physical kind %d: %w", p.k, ErrInvalidFunction)
	}
	return nil
}

var arm64ShiftBy = [256]op.Opcode{
	ir.OpShiftLeftBy: op.OpShiftLeft, ir.OpShiftRightBy: op.OpShiftRight, ir.OpShiftRightArithmeticBy: op.OpShiftRightArithmetic,
	ir.OpRotateLeftBy: op.OpRotateLeft, ir.OpRotateRightBy: op.OpRotateRight,
}

// arm64EncodeOp encodes one IR operation with its registers assigned. Values
// narrower than 64 bits stay zero-extended, so 8- and 16-bit results that
// may carry out are narrowed again.
func arm64EncodeOp(a arm64Encoder, p *bPhys) error {
	d, s0, s1, s2 := breg(p.a), breg(p.b), breg(p.c), breg(p.d)
	w := p.w
	o := ir.Opcode(p.sub)
	bw := arm64OpWidth(w)
	x16, x17 := breg(arm64X16), breg(arm64X17)
	switch o {
	case bOpInsert:
		// A bit-field insert (fieldInsert): BFI or BFXIL.
		a.BitFieldInsert(bitFieldInsert(p))
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		switch {
		case p.k == pkOpImm && o == ir.OpMul:
			arm64Scaled(a, bw, d, s0, s0, p.imm-1)
		case p.k == pkOpImm:
			arm64BinaryImmediate(a, o, bw, d, s0, p.imm, p.d == arm64SetFlags)
		case o == ir.OpAnd && p.d == arm64AndNot:
			a.AndNot(bw, d, s0, s1)
		case p.d == arm64SetFlags:
			a.Binary(o, bw, d, s0, s1)
		default:
			a.BinaryNoFlags(o, bw, d, s0, s1)
		}
		if w < 32 && (o == ir.OpAdd || o == ir.OpSub || o == ir.OpMul) {
			a.Narrow(d, d, w)
		}
	case ir.OpAddScaled:
		if p.d == arm64StridePair {
			power, low, sub := arm64Stride(p.imm)
			// Two SUBs negate the negative partial product. Neither writes NZCV.
			operation := op.OpAdd
			if sub {
				operation = op.OpSub
			}
			a.ScaledInstruction(machine.Instruction{Op: machine.OpScaled, Arithmetic: operation, Bits: 64, A: x16, B: s1, C: s1, Imm: power})
			a.ScaledInstruction(machine.Instruction{Op: machine.OpScaled, Arithmetic: operation, Bits: 64, A: d, B: s0, C: x16, Imm: low})
			return nil
		}
		if p.d == arm64SignedIndex {
			a.ScaledInstruction(machine.Instruction{Op: machine.OpScaled, Bits: w, A: d, B: s0, C: s1, Imm: p.imm, SignedIndex: true})
			return nil
		}
		if p.d != 0 {
			// A logical operation with a shifted register (lowerShiftedAdd).
			a.ScaledInstruction(machine.Instruction{Op: machine.OpScaled, Bits: arm64OpWidth(w), A: d, B: s0, C: s1, Imm: p.imm, Arithmetic: op.Opcode(p.d)})
			return nil
		}
		switch scale := p.imm; {
		case scale == 0:
			a.Move(d, s0)
			return nil
		case scale&(scale-1) == 0 && w == 32:
			// ADD W: the result is already zero-extended.
			arm64Scaled(a, 32, d, s0, s1, scale)
			return nil
		case scale&(scale-1) == 0:
			a.Scaled(d, s0, s1, scale, 0)
		default:
			a.Constant(x16, scale)
			a.MulAdd(d, s0, s1, x16)
		}
		if w < 64 {
			a.Narrow(d, d, w)
		}
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
		count := uint8(p.imm)
		switch {
		case o == ir.OpShiftRight && p.d != 0:
			// A shift and a low-bit mask (lowerExtract): UBFX of d bits.
			a.NarrowInstruction(machine.Instruction{Op: machine.OpNarrow, A: d, B: s0, Imm: uint64(p.d), Disp: p.imm})
		case w >= 32:
			a.Shift(o, w, d, s0, count)
		case o == ir.OpShiftRight:
			a.Shift(o, 32, d, s0, count)
		case o == ir.OpShiftLeft:
			a.Shift(o, 32, d, s0, count)
			a.Narrow(d, d, w)
		default:
			a.Shift(o, w, d, s0, count)
			a.Narrow(d, d, w)
		}
	case ir.OpRotateLeft, ir.OpRotateRight:
		count := uint8(p.imm)
		if w >= 32 {
			a.Shift(o, w, d, s0, count)
			return nil
		}
		k := count
		if o == ir.OpRotateLeft {
			k = (w - count) % w
		}
		if k == 0 {
			a.Move(d, s0)
			return nil
		}
		a.Shift(op.OpShiftRight, 32, x17, s0, k)
		a.Shift(op.OpShiftLeft, 32, d, s0, w-k)
		a.Binary(op.OpOr, 32, d, d, x17)
		a.Narrow(d, d, w)
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		if p.d == bModuloShift {
			a.ShiftByModulo(arm64ShiftBy[o], w, d, s0, s1)
		} else {
			a.ShiftBy(arm64ShiftBy[o], w, d, s0, s1)
		}
	case ir.OpCastUnsigned:
		if w >= uint8(p.d) {
			a.Move(d, s0)
		} else {
			a.Narrow(d, s0, w)
		}
	case ir.OpSignExtend:
		if w == 32 && p.imm < 32 {
			// SBFM of the W registers zeroes the upper half.
			a.SignExtendInstruction(machine.Instruction{Op: machine.OpSignExtend, Bits: 32, A: d, B: s0, Imm: p.imm})
			break
		}
		a.SignExtend(d, s0, uint8(p.imm))
		if w < 64 {
			a.Narrow(d, d, w)
		}
	case ir.OpLeadingZeros, ir.OpTrailingZeros:
		a.CountZeros(o, w, d, s0)
	case ir.OpOnesCount:
		a.OnesCount(w, d, s0)
	case ir.OpMulHigh:
		a.MulHigh(w, d, s0, s1)
	case ir.OpMulHighSigned:
		a.MulHighSigned(w, d, s0, s1)
	case ir.OpCarryAdd:
		if w == 64 {
			a.WordCarry(machine.Instruction{Op: machine.OpCarryBit, Bits: 64, Arithmetic: op.OpAdd, A: d, B: s0, C: s1, CarryMode: machine.CarryOperands})
		} else {
			a.Binary(op.OpAdd, 64, x16, s0, s1)
			a.Shift(op.OpShiftRight, 64, d, x16, w)
		}
	case ir.OpBorrowSub:
		a.WordCarry(machine.Instruction{Op: machine.OpCarryBit, Bits: 64, Arithmetic: op.OpSub, A: d, B: s0, C: s1, CarryMode: machine.CarryOperands})
	case ir.OpAddWithCarry, ir.OpSubWithBorrow:
		arith := op.OpAdd
		if o == ir.OpSubWithBorrow {
			arith = op.OpSub
		}
		a.WordCarry(machine.Instruction{Op: machine.OpWordCarry, Bits: bw, Arithmetic: arith, A: d, B: s0, C: s1, D: s2, CarryMode: machine.CarryValue})
		if w < 32 {
			a.Narrow(d, d, w)
		}
	case ir.OpCompare:
		a.CompareSet(op.BranchCondition(p.imm), w, d, s0, s1)
	case ir.OpSelect:
		if p.imm&bFlagSelect != 0 {
			a.SelectFlags(d, s1, s2, op.BranchCondition(p.imm))
		} else {
			a.SelectValue(d, s0, s1, s2)
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		a.Divide(machine.Instruction{Op: machine.OpDivide, Arithmetic: o, Bits: w, A: d, B: s0, C: s1, Imm: p.imm})
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv:
		a.FloatBinary(o, w, d, s0, s1)
	case ir.OpFMA:
		a.FloatFMA(w, d, s0, s1, s2)
	case ir.OpFSqrt, ir.OpFConvert:
		a.FloatUnary(o, w, d, s0)
	case ir.OpFFromSigned, ir.OpFFromUnsigned:
		a.FloatConvert(machine.Instruction{Op: machine.OpIntToFloat, Arithmetic: o, Bits: w, Imm: uint64(p.d), A: d, B: s0})
	case ir.OpFToSigned, ir.OpFToUnsigned:
		a.FloatConvert(machine.Instruction{Op: machine.OpFloatToInt, Arithmetic: o, Bits: w, Disp: uint64(p.d), Imm: p.imm, A: d, B: s0})
	case ir.OpFCompare:
		if p.imm&arm64FlagsOnly != 0 {
			d = 31 // WZR: FCMP alone
		}
		a.FloatCompare(op.FloatCondition(p.imm&^arm64FlagsOnly), uint8(p.d), d, s0, s1)
	case ir.OpFProductError:
		v31 := breg(arm64V31)
		a.Float(machine.Instruction{Op: machine.OpFloatBits, Arithmetic: op.OpXor, Bits: 64, A: v31, B: s2})
		a.FloatFMA(64, d, s0, s1, v31)
	case ir.OpLoad64:
		a.Load64(d, s0)
		if p.imm == bBigEndian {
			a.ReverseBytes(64, d, d)
		}
	case ir.OpLoad8:
		if p.d == bSignedLoad || p.d == bSignedLoad32 {
			return baselineSignedLoad(a, p, d, s0)
		}
		a.Load8(d, s0)
	case ir.OpStore64:
		if p.imm == bBigEndian {
			a.ReverseBytes(64, x16, s1)
			s1 = x16
		}
		a.Store64(s0, s1)
	case ir.OpReverseBytes:
		a.ReverseBytes(w, d, s0)
	case ir.OpStore8:
		a.Store8(s0, s1)
	case ir.OpPrefetch:
		return baselinePrefetch(a, s0, p.imm)
	case ir.OpHint:
		return baselineHint(a, p.imm)
	case ir.OpLoad16, ir.OpLoad32:
		n := uint8(16)
		if o == ir.OpLoad32 {
			n = 32
		}
		if op.ByteOrder(p.imm) == op.ByteOrderBigEndian {
			// Bytes in address order, most significant first.
			a.Move(x16, s0)
			a.Load8(d, x16)
			for i := uint8(1); i < n/8; i++ {
				a.BinaryImmediate(op.OpAdd, 64, x16, x16, 1)
				a.Load8(x17, x16)
				a.Shift(op.OpShiftLeft, 64, d, d, 8)
				a.Binary(op.OpOr, 64, d, d, x17)
			}
			return nil
		}
		if p.d == bSignedLoad || p.d == bSignedLoad32 {
			return baselineSignedLoad(a, p, d, s0)
		}
		mop := machine.OpLoad16
		if o == ir.OpLoad32 {
			mop = machine.OpLoad32
		}
		return a.NarrowMemory(machine.Instruction{Op: mop, A: d, B: s0})
	case ir.OpStore16, ir.OpStore32:
		n := uint8(16)
		if o == ir.OpStore32 {
			n = 32
		}
		if op.ByteOrder(p.imm) == op.ByteOrderBigEndian {
			a.Move(x16, s0)
			for i := uint8(0); i < n/8; i++ {
				if i != 0 {
					a.BinaryImmediate(op.OpAdd, 64, x16, x16, 1)
				}
				if shift := n - 8 - 8*i; shift != 0 {
					a.Shift(op.OpShiftRight, 64, x17, s1, shift)
					a.Store8(x16, x17)
				} else {
					a.Store8(x16, s1)
				}
			}
			return nil
		}
		mop := machine.OpStore16
		if o == ir.OpStore32 {
			mop = machine.OpStore32
		}
		return a.NarrowMemory(machine.Instruction{Op: mop, A: s0, B: s1})
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		return a.Atomic(atomicInstruction(p, breg))
	case ir.OpFence:
		return a.Barrier(fenceBarrier(p.imm))
	default:
		return unsupportedf("baseline arm64: %v", o)
	}
	return nil
}

// arm64BinaryImmediate encodes an operation whose flags are read only when
// flags is set. A flag-free ADD, SUB or AND immediate cannot write XZR
// (register 31 names SP there), so that case keeps the flag-setting form.
func arm64BinaryImmediate(a arm64Encoder, o ir.Opcode, w uint8, d, s backend.Register, imm uint64, flags bool) {
	if d == 31 || flags {
		a.BinaryImmediate(o, w, d, s, imm)
		return
	}
	a.BinaryImmediateNoFlags(o, w, d, s, imm)
}

// literalsLong reports whether a load in code of size bytes may be beyond
// LDR (literal)'s 1 MiB reach.
func (arm64BaselineArch) literalsLong(size int) bool { return size >= 1<<20-4 }

// tableLong reports whether ADR may not reach the table in code of size
// bytes.
func (arm64BaselineArch) tableLong(size int) bool { return size >= 1<<20-4 }

func (arm64BaselineArch) encodeTable(e *baselineEngine, enc baselineEncoder, pc, base int, data []byte) error {
	return enc.(arm64Encoder).Literal(machine.Instruction{Op: machine.OpLiteralData, Data: baselineTableBytes(pc, base, data)})
}

func (arm64BaselineArch) encodePool(e *baselineEngine, enc baselineEncoder, pc, base int, pool []uint64) error {
	return enc.(arm64Encoder).Literal(machine.Instruction{Op: machine.OpLiteralData, Data: baselinePoolBytes(e, pc, base, pool)})
}

// arm64FloatBranch maps a floating-point condition to the integer branch
// condition that holds after FCMP exactly when it does (MI and PL are the
// encodings 10 and 11). FCMP sets NZCV to 0110 when equal, 1000 when less,
// 0010 when greater and 0011 when unordered.
var arm64FloatBranch = [...]struct {
	c  op.BranchCondition
	ok bool
}{
	op.FloatEqual:                 {op.BranchEqual, true},
	op.FloatNotEqual:              {op.BranchNotEqual, true},
	op.FloatLess:                  {10, true}, // MI
	op.FloatUnorderedGreaterEqual: {11, true}, // PL
	op.FloatLessEqual:             {op.BranchBelowEqual, true},
	op.FloatUnorderedGreater:      {op.BranchAbove, true},
	op.FloatGreater:               {op.BranchGreater, true},
	op.FloatUnorderedLessEqual:    {op.BranchLessEqual, true},
	op.FloatGreaterEqual:          {op.BranchGreaterEqual, true},
	op.FloatUnorderedLess:         {op.BranchLess, true},
	op.FloatOrdered:               {},
	op.FloatUnordered:             {},
	op.FloatOrderedNotEqual:       {},
	op.FloatUnorderedEqual:        {},
}

// floatBranch: FloatCompare ends with FCMP and CSET, and moves, spills,
// reloads and constant and literal loads leave the flags.
func (arm64BaselineArch) floatBranch(e *baselineEngine, r *bRec, between []bPhys) (op.BranchCondition, bool) {
	if r.imm >= uint64(len(arm64FloatBranch)) || !arm64FloatBranch[r.imm].ok {
		return 0, false
	}
	for i := range between {
		switch p := &between[i]; p.k {
		case pkMove, pkConst, pkLiteral:
		case pkSpill, pkReload:
			if p.sz != 4 {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return arm64FloatBranch[r.imm].c, true
}

// arm64FlagsOnly marks an FP compare record whose boolean no one reads: it
// encodes as FCMP alone.
const arm64FlagsOnly = 1 << 32

// deferrable: the conditions arm64FloatBranch decides with one B.cond.
func (arm64BaselineArch) deferrable(r *bRec) bool {
	return r.imm < uint64(len(arm64FloatBranch)) && arm64FloatBranch[r.imm].ok
}

// flagsCompare emits FCMP x, y for compare r.
func (arm64BaselineArch) flagsCompare(e *baselineEngine, r *bRec, x, y int8) op.BranchCondition {
	e.put(bPhys{k: pkOp, sub: uint8(ir.OpFCompare), w: r.bits, a: e.m.transit, b: x, c: y, d: int8(e.valueBits(r.a)), imm: r.imm | arm64FlagsOnly, sz: 4})
	return arm64FloatBranch[r.imm].c
}

// compareFlags: CompareSet's CMP decides the condition, swapped when a
// signed narrow compare extends its second operand into the destination, and
// CSET keeps the flags.
func (arm64BaselineArch) compareFlags(e *baselineEngine, r *bRec, dst int8, src [3]int8) (op.BranchCondition, bool) {
	c := op.BranchCondition(r.imm)
	if r.bits < 32 && machine.ComparisonFor(c) == machine.CompareSigned && dst == src[1] {
		c = arm64SwappedCondition[c]
	}
	return c, true
}

// arm64SwappedCondition is the condition of b c a for a c b.
var arm64SwappedCondition = [...]op.BranchCondition{
	op.BranchEqual: op.BranchEqual, op.BranchNotEqual: op.BranchNotEqual,
	op.BranchLess: op.BranchGreater, op.BranchGreaterEqual: op.BranchLessEqual,
	op.BranchLessEqual: op.BranchGreaterEqual, op.BranchGreater: op.BranchLess,
	op.BranchBelow: op.BranchAbove, op.BranchAboveEqual: op.BranchBelowEqual,
	op.BranchBelowEqual: op.BranchAboveEqual, op.BranchAbove: op.BranchBelow,
}

// flagsKept: moves, constant and literal loads, casts, spills and reloads
// of one instruction, and the branches and labels of a predicate leave the
// flags.
func (arm64BaselineArch) flagsKept(records []bPhys) bool {
	for i := range records {
		switch p := &records[i]; p.k {
		case pkMove, pkConst, pkLiteral, pkJumpIf, pkJumpIfLong, pkJump, pkLabel, pkSetCond:
		case pkSpill, pkReload:
			if p.sz != 4 {
				return false
			}
		case pkOp:
			// UBFM, SBFM and MOV.
			if o := ir.Opcode(p.sub); o != ir.OpCastUnsigned && o != ir.OpSignExtend {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// memoryFold reports whether access r encodes with a displacement disp
// (LDR/STR unsigned scaled, or LDUR/STUR within -256..255), or with an
// unscaled index register when indexed. Only native byte order folds, and
// vector accesses fold only an index.
func (arm64BaselineArch) memoryFold(r *bRec, disp uint64, indexed bool) bool {
	size := uint64(8)
	switch r.op {
	case bOpVLoad, bOpVStore:
		// LDR/STR Q take an index register or a scaled unsigned offset.
		return indexed || disp%16 == 0 && disp <= 4095*16
	case ir.OpLoad8, ir.OpStore8:
		size = 1
	case ir.OpLoad16, ir.OpStore16:
		size = 2
	case ir.OpLoad32, ir.OpStore32:
		size = 4
	}
	if size > 1 && op.ByteOrder(r.ord) == op.ByteOrderBigEndian {
		return false
	}
	if indexed {
		return true
	}
	return int64(disp) >= -256 && int64(disp) <= 255 || disp <= 4095*size && disp%size == 0
}

// slotBase: SP above the link register and the Go call homes on a
// platform stack, X8 (the workspace) otherwise (Spill).
func (arm64BaselineArch) slotBase(e *baselineEngine) (int8, uint64) {
	if e.options.Stack == abi.StackPlatform {
		return 31, 8 * uint64(1+e.m.goHomes)
	}
	return 8, 0
}

// jumpTableRegisters: OpJumpTable leaves its index unchanged, so the
// selector's register serves; X16 and X17, its temporaries, are not
// allocatable.
func (arm64BaselineArch) jumpTableRegisters(e *baselineEngine, sel int8) (int8, int8, bool) {
	index := sel
	if index < 0 {
		index = e.freeJumpTableRegister(0)
	}
	if index < 0 {
		return noReg, noReg, false
	}
	temporary := e.freeJumpTableRegister(regBit(index))
	return index, temporary, temporary >= 0
}

const arm64DirectTail = 0xff // pkTailCall after a separate frame leave, imm is the symbol index + 1

// arm64RegisterTail is a frameless function's tail call through the
// register a, which holds its target (arm64LeafTails): BR Xa.
const arm64RegisterTail = 0xfe

// Factor scale as (2^n +/- 1) << k. Prefer subtraction for 3.
// A shift by 64 cannot be encoded, including when odd+1 wraps.
func arm64Stride(scale uint64) (power, low uint64, sub bool) {
	if scale&(scale-1) == 0 {
		return 0, 0, false
	}
	low = scale & -scale
	odd := scale >> bits.TrailingZeros64(scale)
	if n := odd + 1; n != 0 && n&(n-1) == 0 {
		return n, low, true
	}
	if n := odd - 1; n&(n-1) == 0 {
		return n, low, false
	}
	return 0, 0, false
}
