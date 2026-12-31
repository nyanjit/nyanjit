package ppc64

import (
	"fmt"
	"math"
	"math/bits"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Emitter expands allocated operations into concrete POWER instructions.
// Its immutable configuration is shared by size planning and final expansion.
type Emitter struct {
	profile abi.PPC64Profile
	stack   abi.StackPractice
	managed bool
	cpu     abi.PPC64CPU
}

func NewEmitter(profile abi.PPC64Profile, stack abi.StackPractice) (*Emitter, error) {
	return NewEmitterWithContext(profile, stack, false)
}

// NewEmitterWithContext selects Go-unwindable frames independently of the
// entry convention. Managed C entries require a Go runtime call chain.
func NewEmitterWithContext(profile abi.PPC64Profile, stack abi.StackPractice, managed bool) (*Emitter, error) {
	return NewEmitterForCPU(profile, stack, managed, abi.PPC64Power8)
}

// NewEmitterForCPU selects instruction expansions for an explicit POWER level.
// Callers of this low-level emitter must ensure the execution CPU supports it.
func NewEmitterForCPU(profile abi.PPC64Profile, stack abi.StackPractice, managed bool, cpu abi.PPC64CPU) (*Emitter, error) {
	policy, err := NewPolicyForCPU(profile, stack, cpu)
	if err != nil {
		return nil, err
	}
	return &Emitter{profile: profile, stack: stack, managed: managed, cpu: policy.CPU()}, nil
}

func (e *Emitter) frameLayout() abi.PPC64FrameLayout {
	layout := e.profile.Frame()
	layout.Alignment = 16
	if e.managed {
		layout.BackChain = false
		layout.ReturnAddressOffset = 0
	}
	return layout
}

// FrameBytes reserves linkage, outgoing register homes, and spill words.
// Leaf functions without spills keep SP unchanged.
func (e *Emitter) FrameBytes(slots int, hasCall bool) int {
	if slots == 0 && !hasCall {
		return 0
	}
	layout := e.frameLayout()
	return (e.SpillOffset() + slots*8 + layout.Alignment - 1) &^ (layout.Alignment - 1)
}

// SpillOffset keeps allocator storage above either C linkage/argument homes
// or all twelve Go register argument homes, regardless of the callee ABI.
func (e *Emitter) SpillOffset() int { return 128 }

// Size measures the expansion before labels have been resolved. It reports 0
// for an instruction whose expansion does not encode, except for a branch
// displacement out of reach: that validation belongs to final encoding,
// after emitter layout. Fields the opcode does not read are ignored (see
// operandFields).
func (e *Emitter) Size(ins machine.Instruction) int {
	if ins.Op == machine.OpLiteralData {
		if len(ins.Data)%4 != 0 {
			return 0 // the assembler accepts whole words only
		}
		return len(ins.Data)
	}
	size := 0
	e.inspect(ins, func(sequence []Instruction) {
		for _, native := range sequence {
			if !encodable(native) {
				return
			}
		}
		size = len(sequence) * 4
	})
	return size
}

// encodable reports whether ByteAssembler accepts native at some PC.
func encodable(native Instruction) bool {
	if native.Symbol != "" && native.Op != Addis {
		return false
	}
	if native.Op == B || native.Op == Bc {
		native.Imm = 0 // layout decides the displacement
	}
	_, err := Encode(native)
	return err == nil
}

// Expand assigns concrete instruction PCs to the expansion selected for ins.
func (e *Emitter) Expand(ins machine.Instruction, pc int) ([]Instruction, error) {
	p := expansion{emitter: e}
	if err := p.expand(ins, pc); err != nil {
		return nil, err
	}
	return p.instructions, nil
}

// expand appends the expansion of ins at pc to p.
func (p *expansion) expand(ins machine.Instruction, pc int) error {
	if ins.SignedIndex && (ins.Op == machine.OpScaled || ins.Op == machine.OpLoadAddress) {
		return machine.ErrUnsupportedOperation
	}
	clearUnused(&ins)
	if pc < 0 || pc%4 != 0 || !ins.ByteOrder.Valid() || ins.FlagRequest & ^(machine.FlagSign|machine.FlagZero|machine.FlagCarry) != 0 {
		return machine.ErrUnsupportedOperation
	}
	if ins.ByteOrder != op.ByteOrderNative {
		switch ins.Op {
		case machine.OpLoad64, machine.OpStore64, machine.OpLoad8, machine.OpStore8, machine.OpLoad16, machine.OpLoad32, machine.OpStore16, machine.OpStore32,
			machine.OpLoadOffset, machine.OpStoreOffset, machine.OpLoadAddress, machine.OpStoreAddress:
		default:
			return machine.ErrUnsupportedOperation
		}
	}
	if err := p.operation(ins, pc); err != nil {
		return err
	}
	for i := range p.instructions {
		p.instructions[i].PC = pc + i*4
	}
	return nil
}

// inspections holds expansion storage for queries that read an expansion
// and drop it. Expand returns fresh storage because its callers keep it.
var inspections = sync.Pool{New: func() any { return new(expansion) }}

// inspect expands ins at PC 0 into pooled storage and passes it to use,
// which must not keep it. It reports whether ins has an expansion.
func (e *Emitter) inspect(ins machine.Instruction, use func([]Instruction)) bool {
	p := inspections.Get().(*expansion)
	p.emitter = e
	err := p.expand(ins, 0)
	if err == nil {
		use(p.instructions)
	}
	clear(p.instructions)
	p.emitter, p.instructions = nil, p.instructions[:0]
	inspections.Put(p)
	return err == nil
}

type expansion struct {
	emitter      *Emitter
	instructions []Instruction
}

func (p *expansion) emit(ins Instruction) { p.instructions = append(p.instructions, ins) }

// probeInterval is the largest distance between stack probes: one 4 KiB
// page, the smallest guard a thread stack has.
const probeInterval = 4096

func (p *expansion) move(dst, source backend.Register) {
	if dst != source {
		p.emit(Instruction{Op: Or, A: dst, B: source, C: source})
	}
}
func (p *expansion) constant(dst backend.Register, value uint64, fixed bool) {
	if !fixed && int64(value) >= -32768 && int64(value) <= 32767 {
		p.emit(Instruction{Op: Addi, A: dst, Imm: int64(value)})
		return
	}
	if !fixed && int64(value) >= -1<<31 && int64(value) <= 1<<31-1 {
		p.emit(Instruction{Op: Addis, A: dst, Imm: int64(int16(value >> 16))})
		p.emit(Instruction{Op: Ori, A: dst, B: dst, Imm: int64(uint16(value))})
		return
	}
	p.emit(Instruction{Op: Addis, A: dst, Imm: int64(int16(value >> 48))})
	p.emit(Instruction{Op: Ori, A: dst, B: dst, Imm: int64(uint16(value >> 32))})
	p.emit(Instruction{Op: Rldicr, A: dst, B: dst, Shift: 32, Mask: 31})
	p.emit(Instruction{Op: Oris, A: dst, B: dst, Imm: int64(uint16(value >> 16))})
	p.emit(Instruction{Op: Ori, A: dst, B: dst, Imm: int64(uint16(value))})
}
func (p *expansion) narrow(dst, source backend.Register, width uint8) error {
	if width == 64 {
		p.move(dst, source)
		return nil
	}
	if width != 8 && width != 16 && width != 32 {
		return machine.ErrUnsupportedOperation
	}
	p.emit(Instruction{Op: Rldicl, A: dst, B: source, Mask: 64 - width})
	return nil
}
func (p *expansion) signExtend(dst, source backend.Register, width uint8) error {
	op := Extsb
	switch width {
	case 8:
	case 16:
		op = Extsh
	case 32:
		op = Extsw
	case 64:
		p.move(dst, source)
		return nil
	default:
		return machine.ErrUnsupportedOperation
	}
	p.emit(Instruction{Op: op, A: dst, B: source})
	return nil
}
func (p *expansion) shift(operation op.Opcode, width uint8, dst, source backend.Register, count uint8) error {
	if width == 0 {
		width = 64
	}
	if count >= width || width != 8 && width != 16 && width != 32 && width != 64 {
		return machine.ErrUnsupportedOperation
	}
	if count == 0 {
		if operation == op.OpShiftRightArithmetic && width < 64 {
			return p.signExtend(dst, source, width)
		}
		p.move(dst, source)
		return nil
	}
	switch operation {
	case op.OpShiftLeft:
		p.emit(Instruction{Op: Rldicr, A: dst, B: source, Shift: count, Mask: 63 - count})
	case op.OpShiftRight:
		p.emit(Instruction{Op: Rldicl, A: dst, B: source, Shift: 64 - count, Mask: count})
	case op.OpShiftRightArithmetic:
		if width < 64 {
			if err := p.signExtend(11, source, width); err != nil {
				return err
			}
			source = 11
		}
		p.emit(Instruction{Op: Sradi, A: dst, B: source, Shift: count})
	case op.OpRotateLeft, op.OpRotateRight:
		if operation == op.OpRotateRight {
			count = width - count
		}
		if width == 64 {
			p.emit(Instruction{Op: Rldicl, A: dst, B: source, Shift: count})
		} else if width == 32 {
			p.emit(Instruction{Op: Rlwinm, A: dst, B: source, Shift: count, MaskEnd: 31})
		} else {
			p.emit(Instruction{Op: Rldicr, A: 11, B: source, Shift: count, Mask: 63 - count})
			p.emit(Instruction{Op: Rldicl, A: 12, B: source, Shift: 64 - (width - count), Mask: width - count})
			p.emit(Instruction{Op: Or, A: dst, B: 11, C: 12})
			return p.narrow(dst, dst, width)
		}
	default:
		return machine.ErrUnsupportedOperation
	}
	return nil
}

func (p *expansion) memory(load bool, data, base backend.Register, displacement uint64, index int, order op.ByteOrder) error {
	if err := requireRA(uint32(base)); err != nil {
		return err
	}
	native := op.ByteOrderLittleEndian
	if !order.Valid() {
		return machine.ErrUnsupportedOperation
	}
	reversed := order.Resolve(native) != native
	if index < 0 && !reversed && int64(displacement) >= -32768 && int64(displacement) <= 32764 && displacement&3 == 0 {
		op := Std
		if load {
			op = Ld
		}
		p.emit(Instruction{Op: op, A: data, B: base, Imm: int64(displacement)})
		return nil
	}
	if index < 0 {
		if displacement == 0 {
			index, base = int(base), 0 // RA=0 is the indexed form's literal zero.
		} else {
			scratch := backend.Register(11)
			if base == scratch || !load && data == scratch {
				scratch = 12
			}
			if base == scratch || !load && data == scratch {
				return machine.ErrUnsupportedOperation
			}
			p.constant(scratch, displacement, false)
			index = int(scratch)
		}
	}
	op := Stdx
	if load {
		op = Ldx
	}
	if reversed {
		op = Stdbrx
		if load {
			op = Ldbrx
		}
	}
	p.emit(Instruction{Op: op, A: data, B: base, C: backend.Register(index)})
	return nil
}

func (p *expansion) foldedNarrowMemory(i machine.Instruction) error {
	if i.Bits != 8 && i.Bits != 16 && i.Bits != 32 {
		return machine.ErrUnsupportedOperation
	}
	if !i.ByteOrder.Valid() || i.Bits != 8 && i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	load := i.Op == machine.OpLoadOffset || i.Op == machine.OpLoadAddress
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	signed := i.Arithmetic == op.OpSignExtend
	data, base, index := i.A, i.B, i.C
	if !load {
		base, data, index = i.A, i.B, i.B
		if indexed {
			data = i.C
		}
	}
	if err := requireRA(uint32(base)); err != nil {
		return err
	}
	if !indexed {
		if int64(i.Disp) < -32768 || int64(i.Disp) > 32767 {
			return machine.ErrUnsupportedOperation
		}
		op := Lbz
		if load {
			if i.Bits == 16 {
				op = Lhz
			}
			if i.Bits == 32 {
				op = Lwz
			}
			if signed {
				return p.signedLoad(op, Instruction{Op: op, A: data, B: base, Imm: int64(i.Disp)})
			}
		} else {
			op = Stb
			if i.Bits == 16 {
				op = Sth
			}
			if i.Bits == 32 {
				op = Stw
			}
		}
		p.emit(Instruction{Op: op, A: data, B: base, Imm: int64(i.Disp)})
		return nil
	}
	if i.Disp != 0 || i.Imm != 1 && i.Imm != uint64(i.Bits/8) {
		return machine.ErrUnsupportedOperation
	}
	if i.Imm != 1 {
		if index == 11 {
			return machine.ErrUnsupportedOperation
		}
		if base == 11 || !load && data == 11 {
			return machine.ErrUnsupportedOperation
		}
		count := uint8(bits.TrailingZeros64(i.Imm))
		p.emit(Instruction{Op: Rldicr, A: 11, B: index, Shift: count, Mask: 63 - count})
		index = 11
	}
	op := lbzx
	if load {
		if i.Bits == 16 {
			op = lhzx
		}
		if i.Bits == 32 {
			op = lwzx
		}
		if signed {
			return p.signedLoad(op, Instruction{Op: op, A: data, B: base, C: index})
		}
	} else {
		op = stbx
		if i.Bits == 16 {
			op = sthx
		}
		if i.Bits == 32 {
			op = stwx
		}
	}
	p.emit(Instruction{Op: op, A: data, B: base, C: index})
	return nil
}

// signedLoad emits zero-extending load ins, whose opcode is zero, as its
// sign-extending form: lha, lwa (a Disp that is a multiple of 4) or their
// indexed forms, or the load followed by extsb or extsw.
func (p *expansion) signedLoad(zero Opcode, ins Instruction) error {
	switch zero {
	case Lhz:
		ins.Op = lha
	case lhzx:
		ins.Op = lhax
	case lwzx:
		ins.Op = lwax
	case Lwz:
		if ins.Imm&3 == 0 {
			ins.Op = lwa
		}
	}
	p.emit(ins)
	switch ins.Op {
	case Lbz, lbzx:
		p.emit(Instruction{Op: Extsb, A: ins.A, B: ins.A})
	case Lwz:
		p.emit(Instruction{Op: Extsw, A: ins.A, B: ins.A})
	}
	return nil
}

func branchBits(condition op.BranchCondition) (bo, bi uint8, err error) {
	switch condition {
	case op.BranchEqual:
		return 12, 2, nil
	case op.BranchNotEqual:
		return 4, 2, nil
	case machine.BranchCarry:
		return 12, 30, nil
	case machine.BranchNotCarry:
		return 4, 30, nil
	case machine.BranchCarry32:
		return 12, 31, nil
	case machine.BranchNotCarry32:
		return 4, 31, nil
	case machine.BranchSign, op.BranchLess, op.BranchBelow:
		return 12, 0, nil
	case machine.BranchNotSign, op.BranchGreaterEqual, op.BranchAboveEqual:
		return 4, 0, nil
	case op.BranchLessEqual, op.BranchBelowEqual:
		return 4, 1, nil
	case op.BranchGreater, op.BranchAbove:
		return 12, 1, nil
	default:
		return 0, 0, machine.ErrUnsupportedOperation
	}
}

func (p *expansion) operation(ins machine.Instruction, pc int) error {
	load, store, data := false, false, ins.A
	switch ins.Op {
	case machine.OpLoad32, machine.OpLoad64, machine.OpLoadOffset, machine.OpLoadAddress:
		load = true
	case machine.OpStore32, machine.OpStore64, machine.OpStoreOffset:
		store, data = true, ins.B
	case machine.OpStoreAddress:
		store, data = true, ins.C
	}
	switch ins.Op {
	case machine.OpLoadOffset, machine.OpLoadAddress, machine.OpStoreOffset, machine.OpStoreAddress:
		// Arithmetic op.OpSignExtend sign-extends a narrow general load.
		if ins.Arithmetic != 0 && (ins.Arithmetic != op.OpSignExtend || !load || ins.Bits == 0 || ins.Bits == 64 || backend.IsVectorRegister(data)) {
			return machine.ErrUnsupportedOperation
		}
	}
	if (load || store) && backend.IsVectorRegister(data) {
		return p.fpDataMemory(ins, load, data)
	}
	switch ins.Op {
	case machine.OpVector, machine.OpVectorMove, machine.OpVectorSpill, machine.OpVectorReload:
		return p.vector(ins)
	case machine.OpLiteralLoad:
		if pc < 0 || pc > math.MaxInt-8 || ins.Disp > math.MaxInt64 {
			return backend.ErrBackendLimit
		}
		delta := int64(ins.Disp) - int64(pc+8)
		if delta < -(1<<31) || delta > (1<<31)-32769 {
			return fmt.Errorf("ppc64 literal offset exceeds ADDIS reach: %w", backend.ErrBackendLimit)
		}
		hi := (delta + 32768) >> 16
		lo := delta - hi*65536
		op := Lfd
		if ins.Bits == 32 {
			op = Lfs
		}
		p.emit(Instruction{Op: Mflr, A: 12})
		p.emit(Instruction{Op: Bc, BO: 20, BI: 31, Imm: 4, Link: true})
		p.emit(Instruction{Op: Mflr, A: 11})
		p.emit(Instruction{Op: Addis, A: 11, B: 11, Imm: hi})
		p.emit(Instruction{Op: op, A: backend.Register(backend.VectorNumber(ins.A)), B: 11, Imm: lo})
		p.emit(Instruction{Op: Mtlr, A: 12})
		return nil

	case machine.OpLiteralAddress:
		return p.literalAddress(ins, pc)
	case machine.OpConst:
		p.constant(ins.A, ins.Imm, false)
	case machine.OpBarrier:
		return p.barrier(ins.Barrier)
	case machine.OpPrefetch:
		return p.prefetch(ins)
	case machine.OpHint:
		return p.hint(ins)
	case machine.OpTailCall:
		return p.tailCall(ins, pc)
	case machine.OpSymbol:
		if ins.Symbol == "" {
			return machine.ErrUnsupportedOperation
		}
		p.constant(ins.A, 0, true)
		p.instructions[0].Symbol = ins.Symbol
	case machine.OpMove:
		p.move(ins.A, ins.B)
	case machine.OpFloatMove, machine.OpFloatBits, machine.OpFloatUnary, machine.OpFloatBinary, machine.OpFloatFMA:
		return p.floatOperation(ins)
	case machine.OpBinary:
		opcode := Add
		switch ins.Arithmetic {
		case op.OpAdd:
			if !ins.PreserveFlags && (ins.Bits == 64 || ins.Bits == 32 && p.emitter.cpu >= abi.PPC64Power9) {
				opcode = Addc
			}
		case op.OpSub:
			opcode = Subfc
			if ins.PreserveFlags {
				opcode = Subf
			}
		case op.OpMul:
			opcode = Mulld
		case op.OpAnd:
			opcode = And
		case op.OpOr:
			opcode = Or
		case op.OpXor:
			opcode = Xor
		default:
			return machine.ErrUnsupportedOperation
		}
		p.emit(Instruction{Op: opcode, A: ins.A, B: ins.B, C: ins.C, Record: !ins.PreserveFlags})
	case machine.OpBinaryImmediate:
		opcode, immediate := Addic, int64(ins.Imm)
		switch ins.Arithmetic {
		case op.OpAdd:
		case op.OpSub:
			immediate = -immediate
		case op.OpAnd:
			opcode = Andi
		case op.OpOr:
			opcode = Ori
		case op.OpXor:
			opcode = Xori
		default:
			return machine.ErrUnsupportedOperation
		}
		if ins.PreserveFlags && opcode == Addic && ins.B != 0 {
			opcode = Addi
		}
		p.emit(Instruction{Op: opcode, A: ins.A, B: ins.B, Imm: immediate, Record: opcode == Addic && !ins.PreserveFlags})
	case machine.OpInc, machine.OpDec:
		immediate := int64(1)
		if ins.Op == machine.OpDec {
			immediate = -1
		}
		op := Addic
		if ins.PreserveFlags && ins.B != 0 {
			op = Addi
		}
		p.emit(Instruction{Op: op, A: ins.A, B: ins.B, Imm: immediate, Record: !ins.PreserveFlags})
	case machine.OpNarrow:
		if ins.Imm > 64 {
			return machine.ErrUnsupportedOperation
		}
		if ins.Disp != 0 {
			// A bit-field extract (rldicl): rotate the field to the low
			// bits and clear the rest.
			if ins.Imm < 1 || ins.Disp > 64-ins.Imm {
				return machine.ErrUnsupportedOperation
			}
			p.emit(Instruction{Op: Rldicl, A: ins.A, B: ins.B, Shift: uint8((64 - ins.Disp) % 64), Mask: uint8(64 - ins.Imm)})
		} else if err := p.narrow(ins.A, ins.B, uint8(ins.Imm)); err != nil {
			return err
		}
		if ins.FlagRequest != 0 && len(p.instructions) != 0 && ins.Imm < 64 {
			p.instructions[len(p.instructions)-1].Record = true
		}
	case machine.OpBitFieldInsert:
		return p.bitFieldInsert(ins)
	case machine.OpSignExtend:
		if ins.Imm > 64 {
			return machine.ErrUnsupportedOperation
		}
		if err := p.signExtend(ins.A, ins.B, uint8(ins.Imm)); err != nil {
			return err
		}
		if ins.FlagRequest != 0 {
			// A 64-bit extension in place emits nothing to record flags on.
			if len(p.instructions) == 0 {
				return machine.ErrUnsupportedOperation
			}
			p.instructions[len(p.instructions)-1].Record = true
		}
	case machine.OpShift:
		if ins.Imm >= 64 {
			return machine.ErrUnsupportedOperation
		}
		return p.shift(ins.Arithmetic, ins.Bits, ins.A, ins.B, uint8(ins.Imm))
	case machine.OpCarryBit, machine.OpWordCarry:
		return p.wordCarry(ins)
	case machine.OpMulHigh:
		width := ins.Bits
		if width == 0 {
			width = 64
		}
		switch width {
		case 64:
			p.emit(Instruction{Op: Mulhdu, A: ins.A, B: ins.B, C: ins.C})
		case 32:
			// The upper 32 bits of mulhwu are undefined in 64-bit mode.
			p.emit(Instruction{Op: Mulhwu, A: ins.A, B: ins.B, C: ins.C})
			return p.narrow(ins.A, ins.A, 32)
		case 8, 16:
			p.emit(Instruction{Op: Mulld, A: ins.A, B: ins.B, C: ins.C})
			p.emit(Instruction{Op: Rldicl, A: ins.A, B: ins.A, Shift: 64 - width, Mask: width})
			return p.narrow(ins.A, ins.A, width)
		default:
			return machine.ErrUnsupportedOperation
		}
	case machine.OpMulHighSigned:
		switch ins.Bits {
		case 64:
			p.emit(Instruction{Op: Mulhd, A: ins.A, B: ins.B, C: ins.C})
		case 32:
			p.emit(Instruction{Op: Mulhw, A: ins.A, B: ins.B, C: ins.C})
			return p.narrow(ins.A, ins.A, 32)
		case 8, 16:
			// The sign-extended product fits a doubleword; rotating it right
			// by the width leaves the high half in the low bits to keep.
			if err := p.signExtend(11, ins.B, ins.Bits); err != nil {
				return err
			}
			if err := p.signExtend(12, ins.C, ins.Bits); err != nil {
				return err
			}
			p.emit(Instruction{Op: Mulld, A: ins.A, B: 11, C: 12})
			p.emit(Instruction{Op: Rldicl, A: ins.A, B: ins.A, Shift: 64 - ins.Bits, Mask: 64 - ins.Bits})
		default:
			return machine.ErrUnsupportedOperation
		}
	case machine.OpShiftBy:
		return p.shiftBy(ins.Arithmetic, ins.Bits, ins.A, ins.B, ins.C)
	case machine.OpShiftByModulo:
		return p.shiftByModulo(ins.Arithmetic, ins.Bits, ins.A, ins.B, ins.C)
	case machine.OpDivide:
		return p.divide(ins)
	case machine.OpIntToFloat:
		return p.intToFloat(ins)
	case machine.OpFloatToInt:
		return p.floatToInt(ins)
	case machine.OpFloatCompare:
		return p.floatCompare(ins)
	case machine.OpSlotAddress:
		return p.slotAddress(ins)
	case machine.OpCompareSet:
		return p.compareSet(ins)
	case machine.OpReverseBytes:
		return p.reverseBytes(ins)
	case machine.OpStackPointer, machine.OpSetStackPointer, machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap,
		machine.OpStackCheck, machine.OpMoreStack:
		return p.control(ins, pc)
	case machine.OpOnesCount:
		native, ok := onesCountInstruction(ins.Bits, ins.A, ins.B)
		if !ok {
			return machine.ErrUnsupportedOperation
		}
		p.emit(native)
		return nil
	case machine.OpAtomic:
		return p.atomic(ins)
	case machine.OpScaled:
		index := ins.C
		if ins.Imm != 1 {
			if ins.Imm != 0 && ins.Imm&(ins.Imm-1) == 0 {
				count := uint8(bits.TrailingZeros64(ins.Imm))
				p.emit(Instruction{Op: Rldicr, A: 11, B: index, Shift: count, Mask: 63 - count})
			} else {
				p.constant(11, ins.Imm, false)
				p.emit(Instruction{Op: Mulld, A: 11, B: index, C: 11})
			}
			index = 11
		}
		p.emit(Instruction{Op: Add, A: ins.A, B: ins.B, C: index})
		if ins.Disp != 0 {
			p.constant(12, ins.Disp, false)
			p.emit(Instruction{Op: Add, A: ins.A, B: ins.A, C: 12})
		}
	case machine.OpMulAdd:
		if p.emitter.cpu >= abi.PPC64Power9 {
			p.emit(Instruction{Op: Maddld, A: ins.A, B: ins.C, C: ins.D, D: ins.B})
		} else {
			p.emit(Instruction{Op: Mulld, A: 11, B: ins.C, C: ins.D})
			p.emit(Instruction{Op: Add, A: ins.A, B: ins.B, C: 11})
		}
	case machine.OpSelect:
		if err := requireRA(uint32(ins.D)); err != nil {
			return err
		}
		p.emit(Instruction{Op: Cmpli, B: ins.B, Bits: 64})
		p.emit(Instruction{Op: Isel, A: ins.A, B: ins.D, C: ins.C, BI: 2})
	case machine.OpSelectFlags:
		// A = Condition ? C : D, from CR0. ISEL picks its first source when
		// the bit is set and reads r0 there as zero, so that source must not
		// be r0. Carry conditions would first need XER moved into CR.
		bo, bi, err := branchBits(ins.Condition)
		if err != nil || isCarryBranch(ins.Condition) {
			return machine.ErrUnsupportedOperation
		}
		set, clear := ins.C, ins.D
		if bo == 4 {
			set, clear = clear, set
		}
		if err := requireRA(uint32(set)); err != nil {
			return err
		}
		p.emit(Instruction{Op: Isel, A: ins.A, B: set, C: clear, BI: bi})
	case machine.OpLoad64:
		return p.memory(true, ins.A, ins.B, 0, -1, ins.ByteOrder)
	case machine.OpStore64:
		return p.memory(false, ins.B, ins.A, 0, -1, ins.ByteOrder)
	case machine.OpLoadOffset:
		if ins.Bits != 0 && ins.Bits != 64 {
			return p.foldedNarrowMemory(ins)
		}
		return p.memory(true, ins.A, ins.B, ins.Disp, -1, ins.ByteOrder)
	case machine.OpStoreOffset:
		if ins.Bits != 0 && ins.Bits != 64 {
			return p.foldedNarrowMemory(ins)
		}
		return p.memory(false, ins.B, ins.A, ins.Disp, -1, ins.ByteOrder)
	case machine.OpLoadAddress, machine.OpStoreAddress:
		if ins.Bits != 0 && ins.Bits != 64 {
			return p.foldedNarrowMemory(ins)
		}
		if ins.Imm != 1 || ins.Disp != 0 {
			return machine.ErrUnsupportedOperation
		}
		if ins.Op == machine.OpLoadAddress {
			return p.memory(true, ins.A, ins.B, 0, int(ins.C), ins.ByteOrder)
		}
		return p.memory(false, ins.C, ins.A, 0, int(ins.B), ins.ByteOrder)
	case machine.OpLoad16, machine.OpLoad32, machine.OpStore16, machine.OpStore32:
		base := ins.B
		if ins.Op == machine.OpStore16 || ins.Op == machine.OpStore32 {
			base = ins.A
		}
		if err := requireRA(uint32(base)); err != nil {
			return err
		}
		if !ins.ByteOrder.Valid() || ins.ByteOrder == op.ByteOrderBigEndian {
			return machine.ErrUnsupportedOperation
		}
		op := Lhz
		a, b := ins.A, ins.B
		switch ins.Op {
		case machine.OpLoad32:
			op = Lwz
		case machine.OpStore16:
			op = Sth
			a, b = ins.B, ins.A
		case machine.OpStore32:
			op = Stw
			a, b = ins.B, ins.A
		}
		p.emit(Instruction{Op: op, A: a, B: b})
	case machine.OpLoad8:
		if err := requireRA(uint32(ins.B)); err != nil {
			return err
		}
		p.emit(Instruction{Op: Lbz, A: ins.A, B: ins.B})
	case machine.OpStore8:
		if err := requireRA(uint32(ins.A)); err != nil {
			return err
		}
		p.emit(Instruction{Op: Stb, A: ins.B, B: ins.A})
	case machine.OpFloatSpill, machine.OpFloatReload:
		if ins.Slot < 0 {
			return machine.ErrUnsupportedOperation
		}
		base, offset := backend.Register(29), ins.Slot*8
		if p.emitter.stack == abi.StackPlatform {
			base, offset = 1, p.emitter.SpillOffset()+offset
		}
		if offset > 32767 {
			p.constant(11, uint64(offset), false)
			p.emit(Instruction{Op: Add, A: 11, B: base, C: 11})
			base, offset = 11, 0
		}
		op := Stfd
		if ins.Op == machine.OpFloatReload {
			op = Lfd
		}
		p.emit(Instruction{Op: op, A: backend.Register(backend.VectorNumber(ins.A)), B: base, Imm: int64(offset)})
	case machine.OpSpill, machine.OpReload:
		if ins.Slot < 0 {
			return machine.ErrUnsupportedOperation
		}
		base, offset := backend.Register(29), ins.Slot*8
		if p.emitter.stack == abi.StackPlatform {
			base, offset = 1, p.emitter.SpillOffset()+offset
		}
		return p.memory(ins.Op == machine.OpReload, ins.A, base, uint64(offset), -1, op.ByteOrderNative)
	case machine.OpSaveCFloat, machine.OpRestoreCFloat, machine.OpSaveCVector, machine.OpRestoreCVector, machine.OpSaveCondition, machine.OpRestoreCondition:
		if p.emitter.stack != abi.StackPlatform || ins.Slot < 0 {
			return machine.ErrUnsupportedOperation
		}
		offset := p.emitter.SpillOffset() + ins.Slot*8
		switch ins.Op {
		case machine.OpSaveCFloat, machine.OpRestoreCFloat:
			if offset > 32767 {
				return machine.ErrUnsupportedOperation
			}
			op := Stfd
			if ins.Op == machine.OpRestoreCFloat {
				op = Lfd
			}
			p.emit(Instruction{Op: op, A: ins.A, B: 1, Imm: int64(offset)})
		case machine.OpSaveCVector, machine.OpRestoreCVector:
			if offset%16 != 0 {
				return machine.ErrUnsupportedOperation
			}
			p.constant(11, uint64(offset), false)
			op := Stvx
			if ins.Op == machine.OpRestoreCVector {
				op = Lvx
			}
			p.emit(Instruction{Op: op, A: ins.A, B: 1, C: 11})
		case machine.OpSaveCondition:
			p.emit(Instruction{Op: Mfcr, A: 11})
			return p.memory(false, 11, 1, uint64(offset), -1, op.ByteOrderNative)
		case machine.OpRestoreCondition:
			if err := p.memory(true, 11, 1, uint64(offset), -1, op.ByteOrderNative); err != nil {
				return err
			}
			p.emit(Instruction{Op: Mtcrf, A: 11, Imm: 0x38}) // Only the C nonvolatile CR2-CR4.
		}
	case machine.OpLoadIncoming:
		return p.memory(true, ins.A, 1, ins.Imm, -1, op.ByteOrderNative)
	case machine.OpFrameEnter, machine.OpFrameLeave:
		if p.emitter.stack != abi.StackPlatform || ins.Imm == 0 || ins.Imm%uint64(p.emitter.frameLayout().Alignment) != 0 {
			return machine.ErrUnsupportedOperation
		}
		amount := int64(ins.Imm)
		if amount < 0 || amount > 1<<20 {
			return machine.ErrUnsupportedOperation
		}
		if ins.Op == machine.OpFrameEnter {
			// Above 4096 bytes, probe the stack with SP unchanged: r11
			// steps down from SP by 4096 bytes, storing at each step, so
			// a frame larger than a guard page touches the guard before
			// anything below it. The store at the frame's bottom (the
			// back chain, or LR without one) is the last probe, and SP
			// moves once.
			if amount > probeInterval {
				p.move(11, 1)
				for depth := int64(probeInterval); depth < amount; depth += probeInterval {
					p.emit(Instruction{Op: Stdu, A: 11, B: 11, Imm: -probeInterval})
				}
			}
			p.emit(Instruction{Op: Mflr, A: 11})
			lrOffset := int64(16)
			if !p.emitter.frameLayout().BackChain {
				lrOffset = -amount
			}
			if err := p.memory(false, 11, 1, uint64(lrOffset), -1, op.ByteOrderNative); err != nil {
				return err
			}
			amount = -amount
			if p.emitter.frameLayout().BackChain {
				if amount >= -32768 {
					p.emit(Instruction{Op: Stdu, A: 1, B: 1, Imm: amount})
				} else {
					p.constant(11, uint64(amount), false)
					p.emit(Instruction{Op: Stdux, A: 1, B: 1, C: 11})
				}
				p.emit(Instruction{Op: Std, A: 2, B: 1, Imm: 24})
				return nil
			}
		} else {
			lrOffset := int64(0)
			if p.emitter.frameLayout().BackChain {
				lrOffset = amount + 16
			}
			if err := p.memory(true, 11, 1, uint64(lrOffset), -1, op.ByteOrderNative); err != nil {
				return err
			}
			p.emit(Instruction{Op: Ld, A: 2, B: 1, Imm: 24})
			p.emit(Instruction{Op: Mtlr, A: 11})
		}
		if amount >= -32768 && amount <= 32767 {
			p.emit(Instruction{Op: Addi, A: 1, B: 1, Imm: amount})
		} else {
			p.constant(11, uint64(amount), false)
			p.emit(Instruction{Op: Add, A: 1, B: 1, C: 11})
		}
		if ins.Op == machine.OpFrameEnter {
			p.emit(Instruction{Op: Std, A: 2, B: 1, Imm: 24})
		}
	case machine.OpCallC:
		if p.emitter.stack != abi.StackPlatform {
			return machine.ErrUnsupportedOperation
		}
		p.emit(Instruction{Op: Std, A: 2, B: 1, Imm: 24})
		p.emit(Instruction{Op: Mtctr, A: 12})
		p.emit(Instruction{Op: Bctrl})
		p.emit(Instruction{Op: Ld, A: 2, B: 1, Imm: 24})
		p.emit(Instruction{Op: Xor, A: 0, B: 0, C: 0})
	case machine.OpCallGo:
		if p.emitter.stack != abi.StackPlatform {
			return machine.ErrUnsupportedOperation
		}
		p.emit(Instruction{Op: Xor, A: 0, B: 0, C: 0})
		p.emit(Instruction{Op: Mtctr, A: 12})
		p.emit(Instruction{Op: Bctrl})
		p.emit(Instruction{Op: Ld, A: 2, B: 1, Imm: 24})
	case machine.OpSyscall:
		p.emit(Instruction{Op: Sc})
		// Linux sc returns positive errno with CR0.SO set. Normalize to
		// the same negative errno representation used by other backends.
		p.emit(Instruction{Op: Bc, BO: 4, BI: 3, Imm: 8})
		p.emit(Instruction{Op: Neg, A: 3, B: 3})
		p.emit(Instruction{Op: Xor, A: 0, B: 0, C: 0})
	case machine.OpSaveLink, machine.OpRestoreLink:
		if ins.Slot < 0 {
			return machine.ErrUnsupportedOperation
		}
		base, offset := backend.Register(29), ins.Slot*8
		if p.emitter.stack == abi.StackPlatform {
			base, offset = 1, p.emitter.SpillOffset()+offset
		}
		if ins.Op == machine.OpSaveLink {
			p.emit(Instruction{Op: Mflr, A: 11})
			return p.memory(false, 11, base, uint64(offset), -1, op.ByteOrderNative)
		}
		if err := p.memory(true, 11, base, uint64(offset), -1, op.ByteOrderNative); err != nil {
			return err
		}
		p.emit(Instruction{Op: Mtlr, A: 11})
	case machine.OpReturn:
		p.emit(Instruction{Op: Blr})
	case machine.OpCompareImmediate, machine.OpCompareRegister:
		width := ins.Bits
		if width == 0 {
			width = 64
		}
		if width != 32 && width != 64 || ins.Comparison > machine.CompareUnsigned {
			return machine.ErrUnsupportedOperation
		}
		unsigned := ins.Comparison == machine.CompareUnsigned
		op := Cmp
		if unsigned {
			op = Cmpl
		}
		if ins.Op == machine.OpCompareImmediate {
			immediate := int64(ins.Imm)
			fits := immediate >= -32768 && immediate <= 32767
			if unsigned {
				fits = ins.Imm <= 65535
			}
			if fits {
				if unsigned {
					op = Cmpli
				} else {
					op = Cmpi
				}
				p.emit(Instruction{Op: op, B: ins.A, Imm: immediate, Bits: width})
			} else {
				p.constant(12, ins.Imm, false)
				p.emit(Instruction{Op: op, B: ins.A, C: 12, Bits: width})
			}
		} else {
			p.emit(Instruction{Op: op, B: ins.A, C: ins.B, Bits: width})
		}
	case machine.OpSetCount:
		p.emit(Instruction{Op: Mtctr, A: ins.A})
	case machine.OpLoop:
		if ins.Bits != 0 && ins.Bits != 64 {
			return machine.ErrUnsupportedOperation
		}
		if ins.Long {
			p.emit(Instruction{Op: Bc, BO: 18, Imm: 8}) // bdz skips the long backedge
			p.emit(Instruction{Op: B, Imm: int64(ins.Imm) - int64(pc) - 4})
		} else {
			p.emit(Instruction{Op: Bc, BO: 16, Imm: int64(ins.Imm) - int64(pc)})
		}
	case machine.OpJump:
		p.emit(Instruction{Op: B, Imm: int64(ins.Imm) - int64(pc)})
	case machine.OpJumpTable:
		return p.jumpTable(ins, pc)
	case machine.OpJumpIf:
		if isCarryBranch(ins.Condition) {
			if p.emitter.cpu >= abi.PPC64Power9 {
				p.emit(Instruction{Op: Mcrxrx, Imm: 7})
			} else {
				if ins.Condition == machine.BranchCarry32 || ins.Condition == machine.BranchNotCarry32 {
					return machine.ErrUnsupportedOperation
				}
				// Move CA to CR7.EQ without disturbing CR0 or XER.
				p.emit(Instruction{Op: Mfxer, A: 12})
				p.emit(Instruction{Op: Rldicl, A: 12, B: 12, Shift: 36, Mask: 28})
				p.emit(Instruction{Op: Mtcrf, A: 12, Imm: 1})
			}
			pc += len(p.instructions) * 4
		}
		condition := ins.Condition
		if ins.Long {
			condition ^= 1
		}
		bo, bi, err := branchBits(condition)
		if err != nil {
			return err
		}
		if ins.Long {
			p.emit(Instruction{Op: Bc, BO: bo, BI: bi, Imm: 8})
			p.emit(Instruction{Op: B, Imm: int64(ins.Imm) - int64(pc) - 4})
		} else {
			p.emit(Instruction{Op: Bc, BO: bo, BI: bi, Imm: int64(ins.Imm) - int64(pc)})
		}
	default:
		return fmt.Errorf("ppc64 allocated operation %d: %w", ins.Op, machine.ErrUnsupportedOperation)
	}
	return nil
}

// ImplicitWrites includes expansion temporaries, independently of allocation.
// Balanced platform frame adjustments do not destroy the caller's R1 value.
func (e *Emitter) ImplicitWrites(ins machine.Instruction) []backend.Register {
	var result []backend.Register
	e.inspect(ins, func(sequence []Instruction) {
		for _, native := range sequence {
			if native.writesGeneral() && native.A != 1 && !slices.Contains(result, native.A) {
				result = append(result, native.A)
			}
		}
	})
	return result
}

func (ins Instruction) writesGeneral() bool {
	if isVectorForm(ins) {
		return vectorWritesGeneral(ins)
	}
	switch ins.Op {
	case Std, Stdx, Stdbrx, Stb, Sth, Stw, stbx, sthx, stwx, Stdu, Stdux, Cmp, Cmpl, Cmpi, Cmpli, B, Bc, Blr, Mtlr, Mtctr, Bctrl, Bctr, Sc, Mcrxrx, Sync, Isync, SpeculationBarrier, Lfd, Stfd, Lfs, stfs, lfsx, lfdx, stfsx, stfdx, Fmr, Fneg, Fabs, Lvx, Stvx, Mtcrf, Mtvsrd, Mtvsrwa, Mtvsrwz, Xscvspdpn, Xscvdpspn, Xxsldwi, Fadd, Fsub, Fmul, Fdiv, Fmadd, Fsqrt, Frsp,
		Fcfid, Fcfidu, Fctidz, Fctiduz, Fctiwz, Fctiwuz, Fcmpu, Cror, Crnor, tableWord, stbcx, sthcx, stwcx, stdcx:
		return false
	case dcbt, dcbtst, trap, yieldHint, nopHint, lwsync:
		return false
	default:
		return true
	}
}

// recordsCR0 reports whether the instruction sets CR0 from its result or a
// comparison.
func (ins Instruction) recordsCR0() bool {
	return ins.Record || ins.Op == Cmp || ins.Op == Cmpl || ins.Op == Cmpi || ins.Op == Cmpli || ins.Op == Andi || ins.Op == Sc || ins.Op == Fcmpu || ins.storeConditional()
}

// writesCR0 reports whether the instruction changes CR0 by any means.
func (ins Instruction) writesCR0() bool {
	return ins.recordsCR0() || ins.Op == Mtcrf && ins.Imm&(1<<7) != 0 || ins.Op == Mcrxrx && uint8(ins.Imm) == 0 ||
		ins.crLogical() && ins.A < 4
}

// crLogical reports whether the instruction is a CR logical operation,
// which writes CR bit A.
func (ins Instruction) crLogical() bool { return ins.Op == Cror || ins.Op == Crnor }

// writesCarry reports whether the instruction changes XER.CA.
func (ins Instruction) writesCarry() bool {
	switch ins.Op {
	case Sradi, Srad, Sraw, Adde, Subfe, Addze, Subfze, Subfic, Addc, Subfc, Addic:
		return true
	}
	return false
}

// flagWrites reports whether the expansion of ins changes CR0 and XER.CA,
// as SpecialWrites reports them, without collecting the other resources.
func (e *Emitter) flagWrites(ins machine.Instruction) (cr0, carry bool) {
	e.inspect(ins, func(sequence []Instruction) {
		for _, native := range sequence {
			cr0 = cr0 || native.writesCR0()
			carry = carry || native.writesCarry()
		}
	})
	return cr0, carry
}

// SpecialWrites reports the resources actually modified by each expansion.
func (e *Emitter) SpecialWrites(ins machine.Instruction) []machine.Resource {
	var result []machine.Resource
	add := func(class machine.ResourceClass, number uint8) {
		if resource := (machine.Resource{Class: class, Number: number}); !slices.Contains(result, resource) {
			result = append(result, resource)
		}
	}
	expanded := e.inspect(ins, func(sequence []Instruction) {
		for _, native := range sequence {
			if native.recordsCR0() {
				add(machine.ResourceConditionField, 0)
			}
			if native.Op == Mtcrf {
				for field := uint8(0); field < 8; field++ {
					if native.Imm&(1<<(7-field)) != 0 {
						add(machine.ResourceConditionField, field)
					}
				}
			}
			if native.Op == Mcrxrx {
				add(machine.ResourceConditionField, uint8(native.Imm))
			}
			if native.crLogical() {
				add(machine.ResourceConditionField, uint8(native.A)/4)
			}
			if native.writesCarry() {
				add(machine.ResourceIntegerStatus, 0)
			}
		}
	})
	if !expanded {
		return nil
	}
	if ins.Op == machine.OpSetCount || ins.Op == machine.OpLoop || ins.Op == machine.OpJumpTable {
		add(machine.ResourceCountRegister, 0)
	}
	if ins.Op == machine.OpTailCall || ins.Op == machine.OpJumpRegister {
		// The frame it leaves restores LR; mtctr writes CTR.
		add(machine.ResourceCountRegister, 0)
	}
	if ins.Op == machine.OpFloatUnary || ins.Op == machine.OpFloatBinary || ins.Op == machine.OpFloatFMA || ins.Op == machine.OpIntToFloat || ins.Op == machine.OpFloatToInt ||
		ins.Op == machine.OpFloatCompare {
		add(machine.ResourceFloatingStatus, 0)
	}
	if ins.Op == machine.OpCallC || ins.Op == machine.OpCallGo || ins.Op == machine.OpMoreStack {
		add(machine.ResourceLinkRegister, 0)
		add(machine.ResourceCountRegister, 0)
		add(machine.ResourceIntegerStatus, 0)
		add(machine.ResourceFloatingStatus, 0)
		for field := uint8(0); field < 8; field++ {
			if ins.Op == machine.OpCallC && field >= 2 && field <= 4 {
				continue
			}
			add(machine.ResourceConditionField, field)
		}
	}
	return result
}

// fpDataMemory expands FP loads and stores while keeping their address in GPRs.
func (p *expansion) fpDataMemory(i machine.Instruction, load bool, data backend.Register) error {
	if i.ByteOrder == op.ByteOrderBigEndian {
		return machine.ErrUnsupportedOperation
	}
	width := i.Bits
	if i.Op == machine.OpLoad32 || i.Op == machine.OpStore32 {
		width = 32
	}
	if width == 0 {
		width = 64
	}
	if width != 32 && width != 64 {
		return machine.ErrUnsupportedOperation
	}
	base, index, disp := i.B, backend.Register(0), i.Disp
	indexed := i.Op == machine.OpLoadAddress || i.Op == machine.OpStoreAddress
	if !load {
		base = i.A
	}
	if err := requireRA(uint32(base)); err != nil {
		return err
	}
	if indexed {
		index = i.C
		if !load {
			index = i.B
		}
		if !validRegister(gpr, uint32(index)) || i.Disp != 0 {
			return machine.ErrUnsupportedOperation
		}
		if width == 64 && i.Imm != 1 || width == 32 && i.Imm != 1 && i.Imm != 4 {
			return machine.ErrUnsupportedOperation
		}
		if i.Imm != 1 {
			if index == 11 || base == 11 {
				return machine.ErrUnsupportedOperation
			}
			p.emit(Instruction{Op: Rldicr, A: 11, B: index, Shift: 2, Mask: 61})
			index = 11
		}
	} else if int64(disp) < -32768 || int64(disp) > 32767 {
		if width == 32 {
			return machine.ErrUnsupportedOperation
		}
		scratch := backend.Register(11)
		if base == scratch {
			scratch = 12
		}
		p.constant(scratch, disp, false)
		index = scratch
		indexed = true
	}
	data = backend.Register(backend.VectorNumber(data))
	if indexed {
		code := lfdx
		if !load {
			code = stfdx
		}
		if width == 32 {
			code = lfsx
			if !load {
				code = stfsx
			}
		}
		p.emit(Instruction{Op: code, A: data, B: base, C: index})
	} else {
		code := Lfd
		if !load {
			code = Stfd
		}
		if width == 32 {
			code = Lfs
			if !load {
				code = stfs
			}
		}
		p.emit(Instruction{Op: code, A: data, B: base, Imm: int64(disp)})
	}
	return nil
}
