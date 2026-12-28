package compile

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	target386 "github.com/nyanjit/nyanjit/backend/target/i386"
	"github.com/nyanjit/nyanjit/ir"
)

// i386BaselineArch is the baseline engine's 386 part. It encodes through
// target386's ByteAssembler and TextAssembler methods directly.
//
// Register model. General registers hold at most 32 bits, so the model is
// wide: every 64-bit value, integer or float, lives in an XMM register (or an
// 8-byte slot) and never in a general register. Narrow values live in either
// bank, zero-extended; a move between the banks is MOVD, which is lossless for
// them and truncates a 64-bit value to its low word where an operation reads
// only that word. Operations on 64-bit integers that SSE2 has (add, sub, and,
// or, xor, moves, spills) stay in XMM; the rest move the value to EDX:EAX, use
// the pair forms of the assembler and move the result back.
//
// EAX, ECX and EDX are never allocated: they are the expansions' temporaries,
// the fixed registers of MUL, DIV and the shift-by-CL expansion, the result
// pair and the call target. EBX, ESI, EDI and, with a platform stack, EBP are
// allocated; without one EBP points at the workspace. XMM0, XMM1 and XMM2 are
// the engine's transit, cycle and floating-point scratch registers, and also
// the temporaries of the assembler's SSE2 expansions, which never run while
// the engine holds a value in them; XMM3-XMM7 are allocated. EBX is borrowed
// (saved and restored around the use) by the shift-by-register expansion and,
// with ESI and EDI, by the 64-bit division.
//
// Engine slots are 8 bytes, two assembler words. Slots from i386Incoming name
// entry argument words: a 32- or 64-bit parameter stays in the caller's
// argument area, read in place; an 8- or 16-bit one is zero-extended there at
// entry. Calls store their arguments to an outgoing area at the bottom of the
// frame, as the optimized tier does.
type i386BaselineArch struct{}

const (
	x86EAX int8 = 0
	x86ECX int8 = 1
	x86EDX int8 = 2
	x86EBX int8 = 3
	x86ESP int8 = 4
	x86EBP int8 = 5
	x86ESI int8 = 6
	x86EDI int8 = 7
	x86X0  int8 = fpBase + 0
	x86X1  int8 = fpBase + 1
	x86X2  int8 = fpBase + 2

	// i386Incoming is the first engine slot that names an entry argument
	// word; slot i386Incoming+k is the k-th argument word.
	i386Incoming = 16384
)

// Private pkOp operations of the 386 records.
const (
	i386ParamNarrow uint8 = 230 + iota // zero-extend the w-bit argument at entry offset imm in place
	i386ArgStore                       // store a (w bits) to the call area at offset imm
	i386GoResult                       // load EAX:EDX from the call area at offset imm
	i386PairToX                        // a <- EDX:EAX
	i386XToPair                        // EDX:EAX <- b
	i386Filler                         // nothing: the bytes of the long record before it
	i386X87                            // OpX87Result of XMM a (w bits) through slot imm; c: its Imm (0 load ST(0), 1 store it)
	i386ParamLoad                      // EAX <- the w-bit argument at entry offset imm, zero-extended (a packed Go word)
	i386ResultWord                     // store a's 32 bits at entry offset imm (a Go result word)
	i386CallLoad                       // a <- the 32 bits at call-area offset imm (a Go call's result word)
)

// i386SaveMark marks the engine's prologue and epilogue saves of callee-saved
// registers, which the 386 platform frame's pushes already do.
const i386SaveMark uint8 = 1

// i386ReloadHigh marks a general reload from the high word of slot imm: a
// 64-bit atomic's fault stub restores ESI from there (lowerAccess).
const i386ReloadHigh uint8 = 2

var (
	i386PinGP = []int8{x86ESI}
	i386PinFP = []int8{fpBase + 7, fpBase + 6}
	// i386Temps are the general registers every expansion may write.
	i386Temps = regBit(x86EAX) | regBit(x86ECX) | regBit(x86EDX)
)

func (i386BaselineArch) model(o compileOptions) baselineModel {
	m := baselineModel{
		calleeSavedFP: i386PinFP,
		results:       [2]int8{x86EAX, x86EDX},
		transit:       x86X0, cycle: x86X1, scratchFP: x86X2,
		callTarget: x86EAX,
		spillLimit: maxSpillSlots,
		wide:       true,
		transitGP:  x86EAX, cycleGP: x86ECX,
	}
	m.allocatable = regBit(x86EBX) | regBit(x86ESI) | regBit(x86EDI)
	for r := int8(3); r < 8; r++ {
		m.allocatable |= regBit(fpBase + r)
	}
	if o.Stack == abi.StackPlatform {
		// The frame pushes those of EBX, ESI, EDI and EBP the function
		// saves (all four in code the Go runtime unwinds). One Var may be
		// pinned to ESI: three general registers stay for the operands.
		m.allocatable |= regBit(x86EBP)
		m.calleeSavedGP = i386PinGP
		m.saved = regBit(x86EBX) | regBit(x86ESI) | regBit(x86EDI) | regBit(x86EBP)
	} else if o.ABI == abi.C {
		// Without a frame, the engine saves the cdecl callee-saved registers
		// the body writes in the workspace, as the optimized tier does.
		m.saved = regBit(x86EBX) | regBit(x86ESI) | regBit(x86EDI)
	}
	return m
}

func (i386BaselineArch) foldable(r *bRec, k int, imm uint64) bool {
	if k != 1 || r.bits > 32 {
		return false
	}
	switch r.op {
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor:
		return true
	}
	return false
}

// i386Words is the number of stack words value v takes as an argument.
func i386Words(e *baselineEngine, v uint32) int {
	if e.valueBits(v) == 64 {
		return 2
	}
	return 1
}

func (x i386BaselineArch) lower(e *baselineEngine, r *bRec, dst int8, src [3]int8) error {
	a := &e.alloc
	a.used |= i386Temps | regBit(x86X0) | regBit(x86X1) | regBit(x86X2)
	switch r.op {
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		// The expansion borrows EBX (x.op saves it to a slot around the
		// use). A saved-set frame pushes it, so that the frame table
		// describes its caller's value throughout.
		if i386SavedFrame(e) {
			a.used |= regBit(x86EBX)
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		if r.bits == 64 && i386SavedFrame(e) {
			a.used |= regBit(x86EBX) | regBit(x86ESI) | regBit(x86EDI)
		}
	}
	if r.op >= ir.OpAtomicLoad && r.op <= ir.OpFence {
		i386LowerAtomic(e, r, dst, src)
		return nil
	}
	p := bPhys{k: pkOp, sub: uint8(r.op), w: r.bits, a: dst, b: src[0], c: src[1], d: src[2], imm: r.imm}
	moduloShift(r, &p)
	var pool [4]int32
	n := 0
	scratch := func() uint64 {
		s := e.poolSlot()
		pool[n] = s
		n++
		return uint64(s)
	}
	pair := int32(-1)
	switch r.op {
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor:
		if src[1] < 0 {
			p.k, p.imm = pkOpImm, e.recs[r.b].imm
		}
	case ir.OpCastUnsigned, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned, ir.OpFCompare:
		p.d = int8(e.sourceBits(r))
		if (r.op == ir.OpFFromSigned || r.op == ir.OpFFromUnsigned) && p.d == 64 {
			p.imm = scratch()
		}
	case ir.OpLoad64, ir.OpStore64:
		p.imm = bigEndian64(r)
	case ir.OpLoad8:
		p.d = e.loadSign()
	case ir.OpLoad16, ir.OpLoad32, ir.OpStore16, ir.OpStore32:
		p.imm = uint64(r.ord)
		if r.op == ir.OpLoad16 {
			p.d = e.loadSign()
		}
	case ir.OpFMA:
		return limitf("baseline 386: FMA, which SSE2 has no instruction for")
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		p.imm = scratch()
	case ir.OpMul:
		if r.bits == 64 {
			p.imm = scratch() | scratch()<<16
		}
	case ir.OpMulHigh, ir.OpMulHighSigned:
		if r.bits == 64 {
			p.imm = scratch() | scratch()<<16 | scratch()<<32 | scratch()<<48
		}
	case ir.OpCarryAdd, ir.OpBorrowSub, ir.OpAddWithCarry, ir.OpSubWithBorrow:
		if r.bits == 64 {
			p.imm = scratch()
		}
	case ir.OpFProductError:
		p.imm = scratch() | scratch()<<16
	case ir.OpSelect:
		if c, ok := e.fusedCompare(r.a); ok {
			p.imm = uint64(c) | bFlagSelect
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		if r.bits == 64 {
			pair = i386PoolPair(e)
			p.imm = r.imm | uint64(pair)<<8 | scratch()<<24 | scratch()<<40
		}
	case ir.OpAddScaled:
		if r.bits == 64 {
			// B×Imm in XMM1, then A + XMM1.
			e.put(bPhys{k: pkConst, a: x86X1, imm: r.imm})
			sa, sb := scratch(), scratch()
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpMul), w: 64, a: x86X1, b: src[1], c: x86X1, imm: sa | sb<<16})
			p = bPhys{k: pkOp, sub: uint8(ir.OpAdd), w: 64, a: dst, b: src[0], c: x86X1}
		}
	}
	// A record's size is a byte: a longer expansion is followed by fillers
	// that count its remaining bytes and encode nothing.
	size := x.size(e, &p)
	p.sz = uint8(min(size, 255))
	e.put(p)
	for size -= 255; size > 0; size -= 255 {
		e.put(bPhys{k: pkOp, sub: i386Filler, sz: uint8(min(size, 255))})
	}
	for k := 0; k < n; k++ {
		e.freePoolSlot(pool[k])
	}
	if pair >= 0 {
		e.freePoolSlot(pair + 1)
		e.freePoolSlot(pair)
	}
	return nil
}

// i386PoolPair returns two adjacent free pool slots, the first of them.
func i386PoolPair(e *baselineEngine) int32 {
	a := &e.alloc
	for i, s := range a.poolFree {
		for j, t := range a.poolFree {
			if t == s+1 {
				lo, hi := min(i, j), max(i, j)
				a.poolFree = slices.Delete(a.poolFree, hi, hi+1)
				a.poolFree = slices.Delete(a.poolFree, lo, lo+1)
				return s
			}
		}
	}
	s := e.newSlot()
	e.newSlot()
	a.pool = append(a.pool, s, s+1)
	return s
}

// enterParams leaves each live parameter in its argument words. A Go
// entry's narrow parameters that share a stack word (ABI0 packs them) are
// copied out of it to a slot of their own, zero-extended.
func (i386BaselineArch) enterParams(e *baselineEngine) {
	a := &e.alloc
	offsets, widths := i386EntryOffsets(e)
	for k, v := range e.params {
		off := offsets[k]
		if a.vstamp[v] != a.stamp || a.vs[v].next == noValue {
			continue
		}
		s := &a.vs[v]
		b := e.recs[v].bits
		if go386SharedWord(off, b, offsets, widths) {
			a.used |= regBit(x86EAX)
			e.put(bPhys{k: pkOp, sub: i386ParamLoad, w: b, imm: uint64(4 + off)})
			var slot int32
			if a.xid[v] >= 0 {
				slot = e.homeOf(v)
			} else {
				slot = e.poolSlot()
				s.fl |= vfPool
			}
			e.put(bPhys{k: pkSpill, w: 32, a: x86EAX, imm: uint64(slot)})
			s.slot, s.fl = slot, s.fl|vfStored
			continue
		}
		s.slot, s.fl = int32(i386Incoming+off/4), s.fl|vfStored
		if a.xid[v] >= 0 {
			s.fl |= vfHome
		}
		if b < 32 && !e.entryExtended() {
			// Callers need not extend narrow arguments.
			a.used |= regBit(x86EAX)
			e.put(bPhys{k: pkOp, sub: i386ParamNarrow, w: b, imm: uint64(4 + off)})
		}
	}
}

// i386EntryOffsets returns the entry parameters' byte offsets from the
// first argument, and their widths: a cdecl entry's stack words, or a Go
// entry's ABI0 frame (go386Offsets).
func i386EntryOffsets(e *baselineEngine) ([]int, []uint8) {
	widths := make([]uint8, len(e.params))
	for k, v := range e.params {
		widths[k] = e.recs[v].bits
	}
	if e.options.ABI == abi.Go {
		offsets, _, _ := go386Offsets(widths, nil, make([]int, 0, len(widths)), nil)
		return offsets, widths
	}
	offsets := make([]int, len(widths))
	word := 0
	for k, v := range e.params {
		offsets[k] = 4 * word
		word += i386Words(e, v)
	}
	return offsets, widths
}

// returnValue moves the result to EDX:EAX; a narrow result has EDX = 0. A
// Go entry's several results are stored to their ABI0 offsets instead
// (i386StoreResults).
func (i386BaselineArch) returnValue(e *baselineEngine, blk *bBlock) error {
	if parts := e.returnParts(blk); parts != nil {
		if e.options.ABI != abi.Go || len(e.floatEntry.resultLocations) != len(parts) {
			return limitf("a 128-bit result (two 64-bit result words) on 386, which returns at most 64 bits")
		}
		i386StoreResults(e, parts)
		return nil
	}
	a := &e.alloc
	v := blk.result
	if e.options.ABI == abi.C && e.options.Floats.ResultBits() != 0 {
		// A cdecl float result travels in ST(0).
		e.load(x86X0, v)
		slot := e.poolSlot()
		e.put(bPhys{k: pkOp, sub: i386X87, w: e.valueBits(v), a: x86X0, imm: uint64(slot)})
		e.freePoolSlot(slot)
		a.used |= regBit(x86X0)
		return nil
	}
	a.used |= regBit(x86EAX) | regBit(x86EDX)
	if e.valueBits(v) != 64 {
		e.load(x86EAX, v)
		e.signExtendResult(x86EAX)
		e.put(bPhys{k: pkConst, a: x86EDX})
		return nil
	}
	s := &a.vs[v]
	switch {
	case s.reg >= 0 && regBank(s.reg) == bankFP:
		e.put(bPhys{k: pkOp, sub: i386XToPair, b: s.reg})
	case e.isConst(v) && e.recs[v].fl&rfSymbol == 0:
		e.put(bPhys{k: pkConst, a: x86EAX, imm: uint64(uint32(e.recs[v].imm))})
		e.put(bPhys{k: pkConst, a: x86EDX, imm: e.recs[v].imm >> 32})
	default:
		e.load(x86X0, v)
		e.put(bPhys{k: pkOp, sub: i386XToPair, b: x86X0})
	}
	return nil
}

// call lowers a C or Go call: arguments go to the call area, the callee to
// EAX, and the result comes in EAX, EDX:EAX or, for Go, the call area.
func (i386BaselineArch) call(e *baselineEngine, i uint32, r *bRec) error {
	a := &e.alloc
	if e.options.Stack != abi.StackPlatform {
		return ErrStackRequired
	}
	if r.op == ir.OpSyscall {
		return i386Syscall(e, i, r)
	}
	if r.op == ir.OpCallC && e.options.ManagedCalls {
		return i386BridgeCall(e, i, r)
	}
	effect, err := e.callEffect(i, r)
	if err != nil {
		return err
	}
	clobber := e.customClobbers(r)
	for _, list := range [2][]string{effect.ClobberedRegisters, effect.ClobberedFPRegisters} {
		for _, name := range list {
			if reg, ok := e.arch.register(name); ok {
				clobber |= regBit(reg)
			}
		}
	}
	a.callers |= clobber
	args := e.args[r.x : r.x+uint32(r.n)]
	multi := e.multiCall(i)
	// A Go call's words take their ABI0 offsets (go386Offsets).
	var goArgs, goResults []int
	var argWidths []uint8
	if r.op == ir.OpCallGo {
		goArgs, goResults, argWidths, _ = i386GoCallOffsets(e, i, r)
	}
	liveAfter := func(v uint32) bool {
		for j, x := range args {
			if x == v {
				return a.argNu[int(r.x)+j] != noValue
			}
		}
		return a.vs[v].next != noValue
	}
	// Values live after the call leave the clobbered registers.
	for m := ^a.free & e.m.allocatable & clobber; m != 0; m &= m - 1 {
		reg := int8(bits.TrailingZeros64(m))
		v := a.regVal[reg]
		if v == noValue || !liveAfter(v) {
			continue
		}
		if t := a.free & e.m.allocatable &^ clobber &^ a.pinned & bankMask(regBank(reg)); t != 0 {
			to := int8(bits.TrailingZeros64(t))
			e.put(bPhys{k: pkMove, a: to, b: reg})
			a.regVal[reg] = noValue
			a.free |= regBit(reg)
			e.bind(v, to)
			continue
		}
		e.evict(reg)
	}
	off := uint64(0)
	signed := e.signedArguments(i)
	for k := 0; k < len(args)-1; k++ {
		v := args[k+1]
		if goArgs != nil {
			off = uint64(goArgs[k])
			if go386SharedWord(goArgs[k], argWidths[k], goArgs, argWidths) {
				// The narrow arguments of this stack word, as one word.
				k = i386PackWord(e, args[1:], goArgs, argWidths, k, func(word int) {
					e.put(bPhys{k: pkOp, sub: i386ArgStore, w: 32, a: x86EDX, imm: uint64(4 * word)})
				})
				continue
			}
		}
		wide := e.valueBits(v) == 64
		s := &a.vs[v]
		w := uint8(32)
		if wide {
			w = 64
		}
		switch {
		case signed>>k&1 != 0:
			i386SignedWord(e, v)
			e.put(bPhys{k: pkOp, sub: i386ArgStore, w: 32, a: x86EAX, imm: off})
		case s.reg >= 0:
			e.put(bPhys{k: pkOp, sub: i386ArgStore, w: w, a: s.reg, imm: off})
		case e.isConst(v) && e.recs[v].fl&rfSymbol == 0:
			c := e.recs[v].imm
			e.put(bPhys{k: pkConst, a: x86EAX, imm: uint64(uint32(c))})
			e.put(bPhys{k: pkOp, sub: i386ArgStore, w: 32, a: x86EAX, imm: off})
			if wide {
				e.put(bPhys{k: pkConst, a: x86EAX, imm: c >> 32})
				e.put(bPhys{k: pkOp, sub: i386ArgStore, w: 32, a: x86EAX, imm: off + 4})
			}
		default:
			t := x86EAX
			if wide {
				t = x86X0
			}
			e.load(t, v)
			e.put(bPhys{k: pkOp, sub: i386ArgStore, w: w, a: t, imm: off})
		}
		off += 4 * uint64(i386Words(e, v))
	}
	var direct uint64
	if r.op == ir.OpCallC {
		direct = e.directSymbol(args[0])
	}
	if direct == 0 {
		e.load(x86EAX, args[0])
	}
	e.put(bPhys{k: pkCall, imm: direct})
	a.hasCall, a.flags = true, true
	a.used |= clobber | i386Temps | regBit(x86X0) | regBit(x86X2)
	for m := clobber & e.m.allocatable; m != 0; m &= m - 1 {
		reg := int8(bits.TrailingZeros64(m))
		if a.regVal[reg] != noValue {
			e.unbind(reg)
		}
	}
	for j, v := range args {
		dup := false
		for q := 0; q < j; q++ {
			dup = dup || args[q] == v
		}
		if !dup {
			e.advance(v, a.argNu[int(r.x)+j])
		}
	}
	if r.op == ir.OpCallC && e.callFloats(r).ResultBits() != 0 {
		return i386X87Result(e, i, r)
	}
	if multi != nil {
		if r.op != ir.OpCallGo {
			return limitf("a 128-bit C call result (two 64-bit result words) on 386, which returns at most 64 bits")
		}
		i386LoadResults(e, i, multi, goResults)
		return nil
	}
	if a.vs[i].next == noValue {
		return nil
	}
	if r.op == ir.OpCallGo {
		e.put(bPhys{k: pkOp, sub: i386GoResult, imm: uint64(goResults[0])})
	}
	if e.recs[i].bits == 64 {
		// Every XMM register is free after the call: no eviction
		// overwrites EDX:EAX.
		dst := e.def(i, bankFP, 0)
		e.put(bPhys{k: pkOp, sub: i386PairToX, a: dst})
	} else {
		dst := e.def(i, bankGP, regBit(x86EAX)|regBit(x86EDX))
		e.put(bPhys{k: pkMove, a: dst, b: x86EAX})
		if r.bits < 32 && e.callFloats(r).ResultBits() == 0 {
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: r.bits, a: dst, b: dst, d: 32})
		}
	}
	e.defined(i)
	return nil
}

// i386SignedWord loads narrow value v into EAX sign-extended to 32 bits: a
// WordSigned C argument (signedCallArguments).
func i386SignedWord(e *baselineEngine, v uint32) {
	bits := e.valueBits(v)
	if e.isConst(v) && e.recs[v].fl&rfSymbol == 0 {
		c := e.recs[v].imm << (64 - bits)
		e.put(bPhys{k: pkConst, a: x86EAX, imm: uint64(uint32(int64(c) >> (64 - bits)))})
		return
	}
	e.load(x86EAX, v)
	e.put(bPhys{k: pkOp, sub: uint8(ir.OpSignExtend), w: 32, a: x86EAX, b: x86EAX, imm: uint64(bits)})
	e.alloc.used |= regBit(x86EAX)
}

// i386X87Result takes C call record r's float result, value i, from ST(0),
// which the caller pops even when the value is dead: a 64-bit value to an
// XMM register, a 32-bit one through XMM0 to a general register.
func i386X87Result(e *baselineEngine, i uint32, r *bRec) error {
	a := &e.alloc
	slot := e.poolSlot()
	defer e.freePoolSlot(slot)
	w := e.callFloats(r).ResultBits()
	if a.vs[i].next != noValue && w == 64 {
		dst := e.def(i, bankFP, 0)
		e.put(bPhys{k: pkOp, sub: i386X87, w: w, a: dst, c: 1, imm: uint64(slot)})
		e.defined(i)
		return nil
	}
	e.put(bPhys{k: pkOp, sub: i386X87, w: w, a: x86X0, c: 1, imm: uint64(slot)})
	if a.vs[i].next == noValue {
		return nil
	}
	dst := e.def(i, bankGP, 0)
	e.put(bPhys{k: pkMove, a: dst, b: x86X0})
	e.defined(i)
	return nil
}

// i386CallArea returns the bytes of the largest call's argument and result
// area.
func i386CallArea(e *baselineEngine) int {
	area := 0
	for k := range e.recs {
		r := &e.recs[k]
		if r.op != ir.OpCallC && r.op != ir.OpCallGo {
			continue
		}
		n := 0
		for _, v := range e.args[r.x+1 : r.x+uint32(r.n)] {
			n += 4 * i386Words(e, v)
		}
		if r.op == ir.OpCallGo {
			_, _, _, end := i386GoCallOffsets(e, uint32(k), r)
			// A narrow result is read as a whole word (i386CallLoad).
			n = end
			if e.multiCall(uint32(k)) != nil {
				n += 4
			}
		} else if _, bridged := e.areaBridges[uint32(k)]; bridged {
			n = 24 // the area bridge's region, layout and result
		} else if e.options.ManagedCalls {
			n = i386BridgeArea(r)
			if e.callFloats(r) != 0 {
				n += 8 // the adapter
			}
		}
		area = max(area, n)
	}
	for _, tail := range e.alloc.tails {
		area = max(area, 4*int(tail.words))
	}
	return area
}

// i386GoResultOffset returns the entry-SP offset of a Go entry's result.
func i386GoResultOffset(e *baselineEngine) int {
	widths := make([]uint8, len(e.params))
	for k, v := range e.params {
		widths[k] = e.recs[v].bits
	}
	_, results, _ := go386Offsets(widths, []uint8{64}, nil, nil)
	return 4 + results[0]
}

// i386GoCallOffsets returns the ABI0 offsets of Go call record r's
// arguments and results in the call area (go386Offsets), its argument
// widths and the area's end.
func i386GoCallOffsets(e *baselineEngine, i uint32, r *bRec) (args, results []int, widths []uint8, end int) {
	callArgs := e.args[r.x+1 : r.x+uint32(r.n)]
	widths = make([]uint8, len(callArgs))
	for k, v := range callArgs {
		widths[k] = e.valueBits(v)
	}
	resultWidths := []uint8{r.bits}
	if sig := e.multiCall(i); sig != nil {
		resultWidths = make([]uint8, len(sig.Results))
		for k, w := range sig.Results {
			resultWidths[k] = w.Bits
		}
	}
	args, results, end = go386Offsets(widths, resultWidths, nil, nil)
	return args, results, widths, end
}

// i386PackWord assembles in EDX the narrow words of values at offsets offs
// (widths widths) that share the stack word of words[k], from k on: each
// zero-extended and shifted to its byte, the word's other bytes zero. It
// calls store with the word's index and returns the index of the last word
// it took.
func i386PackWord(e *baselineEngine, values []uint32, offs []int, widths []uint8, k int, store func(word int)) int {
	word := offs[k] / 4
	e.alloc.used |= i386Temps
	e.put(bPhys{k: pkConst, a: x86EDX})
	for ; k < len(values) && offs[k]/4 == word && widths[k] < 32; k++ {
		e.load(x86EAX, values[k])
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: widths[k], a: x86EAX, b: x86EAX, d: 32})
		if shift := 8 * (offs[k] % 4); shift != 0 {
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpShiftLeft), w: 32, a: x86EAX, b: x86EAX, c: noReg, imm: uint64(shift)})
		}
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpOr), w: 32, a: x86EDX, b: x86EDX, c: x86EAX})
	}
	store(word)
	return k - 1
}

// i386StoreResults stores a Go entry's several results at their ABI0
// offsets after the arguments: a 64-bit one as two words from EDX:EAX, a
// 32-bit one from EAX, and the narrow ones that share a stack word as one
// word (i386PackWord).
func i386StoreResults(e *baselineEngine, parts []uint32) {
	a := &e.alloc
	params := make([]uint8, len(e.params))
	for k, v := range e.params {
		params[k] = e.recs[v].bits
	}
	widths := make([]uint8, len(parts))
	// ABI0 offsets are shared by all returns, including paths that
	// supply narrower unsigned values than the inferred signature.
	for k := range parts {
		widths[k] = e.options.signature.Results[k].Bits
	}
	_, offs, _ := go386Offsets(params, widths, nil, nil)
	a.used |= i386Temps | regBit(x86X0)
	for k := 0; k < len(parts); k++ {
		v, off := parts[k], 4+offs[k]
		switch {
		case widths[k] == 64 && e.valueBits(v) < 64:
			e.load(x86EAX, v)
			e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EAX, imm: uint64(off)})
			e.put(bPhys{k: pkConst, a: x86EDX})
			e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EDX, imm: uint64(off + 4)})
		case widths[k] == 64:
			e.load(x86X0, v)
			e.put(bPhys{k: pkOp, sub: i386XToPair, b: x86X0})
			e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EAX, imm: uint64(off)})
			e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EDX, imm: uint64(off + 4)})
		case widths[k] == 32 || !go386SharedWord(offs[k], widths[k], offs, widths):
			e.load(x86EAX, v)
			if widths[k] < 32 {
				e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: widths[k], a: x86EAX, b: x86EAX, d: 32})
			}
			e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EAX, imm: uint64(off)})
		default:
			k = i386PackWord(e, parts, offs, widths, k, func(word int) {
				e.put(bPhys{k: pkOp, sub: i386ResultWord, a: x86EDX, imm: uint64(4 + 4*word)})
			})
		}
	}
}

// i386LoadResults binds the live results of Go call record i, of several
// result words (signature sig), from their ABI0 offsets offs in the call
// area: a 64-bit one through EDX:EAX to an XMM register, the others as a
// word to a general register, a narrow one zero-extended.
func i386LoadResults(e *baselineEngine, i uint32, sig *abi.Signature, offs []int) {
	a := &e.alloc
	for k, w := range sig.Results {
		v := i + uint32(k)
		if a.vs[v].next == noValue {
			continue
		}
		if w.Bits == 64 {
			e.put(bPhys{k: pkOp, sub: i386GoResult, imm: uint64(offs[k])})
			dst := e.def(v, bankFP, 0)
			e.put(bPhys{k: pkOp, sub: i386PairToX, a: dst})
		} else {
			dst := e.def(v, bankGP, regBit(x86EAX)|regBit(x86EDX))
			e.put(bPhys{k: pkOp, sub: i386CallLoad, a: dst, imm: uint64(offs[k])})
			if w.Bits < 32 {
				e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: w.Bits, a: dst, b: dst, d: 32})
			}
		}
		e.defined(v)
	}
}

func (i386BaselineArch) longBranch(*bPhys, int, int) bool { return false }

// i386SavedForm marks a 386 frame record (pkFrameEnter, pkFrameLeave and
// pkTailCall sub) whose frame pushes only the registers in its low four bits
// (i386SavedRegs order: EBX, ESI, EDI, EBP), with
// target386.FrameEnterSaved, FrameLeaveSaved and TailCallSaved. Sub 0 is
// the four-register frame of OpFrameEnter, which Go-managed code keeps
// (target386.GoFrame describes its four pushes).
const i386SavedForm uint8 = 0x80

var i386SavedRegs = [4]int8{x86EBX, x86ESI, x86EDI, x86EBP}

// i386SavedSets holds the register set of each form's low four bits.
var i386SavedSets = func() (sets [16]backend.RegisterSet) {
	for f := range sets {
		var regs []backend.Register
		for k, r := range i386SavedRegs {
			if f&(1<<k) != 0 {
				regs = append(regs, backend.Register(r))
			}
		}
		sets[f] = backend.NewRegisterSet(regs...)
	}
	return sets
}()

// i386SavedLegacy reports whether e keeps the four-register frame: code
// the Go runtime unwinds (target386.GoFrame expects the four pushes).
func i386SavedLegacy(e *baselineEngine) bool {
	return e.f.Context.boundary() == boundaryManaged || e.options.ABI == abi.Go || e.options.ManagedCalls
}

// i386SavedFrame reports whether e's frame, if it has one, is a saved-set
// frame.
func i386SavedFrame(e *baselineEngine) bool {
	return e.options.Stack == abi.StackPlatform && !i386SavedLegacy(e)
}

// i386FormOf returns the saved-set frame form of engine register mask m.
func i386FormOf(m uint64) uint8 {
	form := i386SavedForm
	for k, r := range i386SavedRegs {
		if m&regBit(r) != 0 {
			form |= 1 << k
		}
	}
	return form
}

// i386SavedPushes is the number of registers frame form f pushes.
func i386SavedPushes(f uint8) int {
	if f&i386SavedForm == 0 {
		return 4
	}
	return bits.OnesCount8(f & 15)
}

// i386SavedFrameSize is the size of a saved-set frame's FrameEnterSaved or
// FrameLeaveSaved (pkFrameEnter or pkFrameLeave p): a byte per push or pop,
// the ESP adjustment (none when the pushes are the frame), and an enter's
// 7-byte stack probes when it moves ESP by more than 4096 bytes.
func i386SavedFrameSize(p *bPhys) int {
	n := i386SavedPushes(p.sub)
	size := n + i386AdjustSize(int(p.imm), p.sub)
	if rest := int(p.imm) - 4*n; p.k == pkFrameEnter && rest > 4096 {
		size += 7 * ((rest + 4095) / 4096)
	}
	return size
}

func (i386BaselineArch) frame(e *baselineEngine, slots int, hasCall bool) (int, error) {
	if e.options.Stack != abi.StackPlatform {
		return 0, nil
	}
	s := i386State(e)
	s.form = 0
	if i386SavedFrame(e) {
		// The pushes save the callee-saved registers finish saves (the
		// marked stores), and only those.
		mask := (e.alloc.used | e.alloc.callers) & e.m.saved
		n := bits.OnesCount64(mask)
		if slots -= n; slots == 0 && !hasCall && n == 0 {
			return 0, nil
		}
		s.form = i386FormOf(mask)
		frame := target386.FrameBytesSaved(2*slots, hasCall, i386CallArea(e), i386SavedSets[s.form&15])
		if frame > e.options.StackBytesAvailable {
			return 0, stackBudgetError(frame, e.options.StackBytesAvailable)
		}
		return frame, nil
	}
	// The pushes save the callee-saved registers, not the engine's slots.
	saved := bits.OnesCount64(e.alloc.used & e.m.saved)
	slots -= saved
	if slots == 0 && !hasCall && saved == 0 {
		return 0, nil
	}
	frame := target386.FrameBytesForCallArea(2*slots, hasCall, i386CallArea(e))
	if frame > e.options.StackBytesAvailable {
		return 0, stackBudgetError(frame, e.options.StackBytesAvailable)
	}
	return frame, nil
}

// i386EmitState holds the reusable 386 encoders.
type i386EmitState struct {
	enc   *i386Enc
	sizer *i386Enc
	// form is the frame form frame chose (i386SavedForm), 0 for the
	// four-register frame.
	form uint8
}

func i386State(e *baselineEngine) *i386EmitState {
	if e.emit.i386 == nil {
		e.emit.i386 = &i386EmitState{}
	}
	return e.emit.i386
}

// i386BaselineCPU returns e's 386 CPU profile, or the zero profile for an
// engine built without a 386 target (as size tests build one).
func i386BaselineCPU(e *baselineEngine) abi.ResolvedCPU {
	if cpu := resolvedFeatures(e.options); cpu.Architecture() == "386" {
		return cpu
	}
	return abi.ResolvedCPU{}
}

// newI386Enc returns a byte encoder for stack practice stack.
func newI386Enc(e *baselineEngine) *i386Enc {
	cpu := i386BaselineCPU(e)
	b := target386.NewByteAssembler(e.options.Stack).WithCPU(cpu)
	return &i386Enc{a: b, b: b, stack: e.options.Stack, flavor: e.options.ABI, popcnt: cpu.Has("popcnt")}
}

// tableLong: the table's absolute address has one form.
func (i386BaselineArch) tableLong(int) bool { return false }

func (i386BaselineArch) encodeTable(e *baselineEngine, enc baselineEncoder, pc, base int, data []byte) error {
	return enc.(*i386Enc).a.Literal(machine.Instruction{Op: machine.OpLiteralData, Data: baselineTableBytes(pc, base, data)})
}

func (i386BaselineArch) encoder(e *baselineEngine, text bool) baselineEncoder {
	if text {
		cpu := i386BaselineCPU(e)
		t := target386.NewTextAssembler(e.options.Stack).WithCPU(cpu)
		return &i386Enc{a: t, t: t, stack: e.options.Stack, flavor: e.options.ABI, popcnt: cpu.Has("popcnt")}
	}
	s := i386State(e)
	if s.enc == nil || s.enc.stack != e.options.Stack {
		s.enc = newI386Enc(e)
	}
	s.enc.reset(e.options.ABI)
	return s.enc
}

// measurer returns the reset measuring encoder.
func (s *i386EmitState) measurer(e *baselineEngine) *i386Enc {
	if s.sizer == nil || s.sizer.stack != e.options.Stack {
		s.sizer = newI386Enc(e)
	}
	s.sizer.reset(e.options.ABI)
	return s.sizer
}

func (i386BaselineArch) size(e *baselineEngine, p *bPhys) int {
	platform := e.options.Stack == abi.StackPlatform
	switch p.k {
	case pkSequence, pkJumpTable, pkData:
		return int(p.sz)
	case pkLabel:
		return 0
	case pkMove:
		switch {
		case p.a == p.b:
			return 0
		case p.a < fpBase && p.b < fpBase:
			return 2
		}
		return 4
	case pkConst:
		if p.a < fpBase {
			return 5
		}
		switch {
		case p.imm == 0:
			return 4
		case p.imm>>32 == 0:
			return 9
		}
		return 22
	case pkSpill, pkReload:
		if platform && p.a < fpBase && e.m.saved&regBit(p.a) != 0 && p.imm < i386Incoming && int64(p.imm) >= int64(e.alloc.nslots) {
			p.sub = i386SaveMark
			return 0
		}
		if p.imm >= i386Incoming {
			break
		}
		n := 6
		if platform {
			n = 7
		}
		if p.a >= fpBase {
			n += 2
		}
		return n
	case pkJump:
		return 5
	case pkJumpIf, pkJumpIfLong:
		return 6
	case pkCall, pkSyscall:
		if p.k == pkCall && p.imm != 0 {
			return 5
		}
		return 2
	case pkFrameEnter:
		p.w = uint8(i386CallArea(e) / 4)
		if p.sub&i386SavedForm != 0 {
			return i386SavedFrameSize(p)
		}
	case pkFrameLeave:
		if p.sub&i386SavedForm != 0 {
			return i386SavedFrameSize(p)
		}
	case pkRet:
		if e.options.ABI != abi.Go {
			return 1
		}
		if e.resultWords != 0 {
			// Several results are stored before (i386StoreResults).
			p.sub = 1
			return 1
		}
		p.imm = uint64(i386GoResultOffset(e))
	}
	if p.k == pkOp || p.k == pkOpImm {
		if n := i386FastOpSize(p); n != 0 {
			return n
		}
	}
	m := i386State(e).measurer(e)
	m.measure = true
	if err := m.one(e, p, 0, nil); err != nil || m.a.Err() != nil {
		e.emit.recordSizeError(err, m.a.Err())
		return 1
	}
	return m.a.AssembledSize()
}

func (i386BaselineArch) registerName(r int8) string {
	if n := r - fpBase; n >= 0 && n < 8 {
		// A report names each clobbered register; constant names cost no allocation.
		return [...]string{"XMM0", "XMM1", "XMM2", "XMM3", "XMM4", "XMM5", "XMM6", "XMM7"}[n]
	}
	if r >= fpBase {
		return "XMM" + strconv.Itoa(int(r-fpBase))
	}
	return [...]string{"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI"}[r&7]
}

func (i386BaselineArch) register(name string) (int8, bool) {
	for r, n := range [...]string{"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI"} {
		if n == name {
			return int8(r), true
		}
	}
	if len(name) == 4 && name[:3] == "XMM" && name[3] >= '0' && name[3] <= '7' {
		return fpBase + int8(name[3]-'0'), true
	}
	return 0, false
}

func (i386BaselineArch) encode(e *baselineEngine, enc baselineEncoder, ps []bPhys, pc int, labels []int32) (int, error) {
	x := enc.(*i386Enc)
	for i := range ps {
		p := &ps[i]
		if p.k == pkAlign {
			if err := baselineEmitAlignment(enc, "386", int(p.sz)); err != nil {
				return pc, err
			}
			pc += int(p.sz)
			continue
		}
		if err := x.one(e, p, pc, labels); err != nil {
			return pc, err
		}
		pc += int(p.sz)
	}
	return pc, nil
}

// i386FastOpSize sizes the common general-register operations as op
// encodes them, or returns 0.
func i386FastOpSize(p *bPhys) int {
	w, o := p.w, ir.Opcode(p.sub)
	if w > 32 || p.sub >= i386ParamNarrow {
		return 0
	}
	mov := func(d, s int8) int {
		if d == s {
			return 0
		}
		return 2
	}
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul:
		if p.k == pkOpImm && i386ByteTemp(backend.Register(p.a), w) && (o == ir.OpAdd || o == ir.OpSub) {
			return i386ImmediateByteSize(o, p.b, uint64(uint32(p.imm)))
		}
		if p.k == pkOpImm {
			n := mov(p.a, p.b) + i386ImmediateSize(p.a, p.imm)
			if w < 32 && (o == ir.OpAdd || o == ir.OpSub) {
				n += i386MaskSize(p.a, w)
			}
			return n
		}
		code := 2
		if o == ir.OpMul {
			code = 3
		}
		switch {
		case p.a != p.c || p.a == p.b || i386ByteTemp(backend.Register(p.a), w):
			return i386BinarySize(o, w, p.a, p.b, p.c, code)
		case commutative(o):
			return code + i386MaskSize(p.a, w)
		}
		return i386BinarySize(o, w, x86EAX, p.b, p.c, code) + mov(p.a, x86EAX)
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic:
		if i386ByteTemp(backend.Register(p.a), w) {
			// SHL or SHR into EAX, or SAR (after SHL and SAR sign-extend)
			// and MOV EAX; then MOVZX.
			if o == ir.OpShiftRightArithmetic {
				return mov(p.a, p.b) + 6 + 3 + 2 + 3
			}
			return mov(x86EAX, p.b) + 3 + 3
		}
		n := mov(p.a, p.b) + 3 + i386MaskSize(p.a, w)
		if w < 32 && o == ir.OpShiftRightArithmetic {
			n += 6 // SHL and SAR sign-extend first
		}
		return n
	}
	return 0
}

// i386ImmediateSize is the size of a group-1 `op r, imm` as the assembler
// encodes it: 83 /n ib for a sign-extended byte, EAX's short form, or
// 81 /n id.
func i386ImmediateSize(r int8, imm uint64) int {
	switch {
	case int32(imm) >= -128 && int32(imm) <= 127:
		return 3
	case r == x86EAX:
		return 5
	}
	return 6
}

// i386Asm is the method set the baseline uses from both 386 assemblers.
type i386Asm interface {
	SetPC(int)
	AssembledSize() int
	Err() error
	Constant(backend.Register, uint64)
	Symbol(backend.Register, string)
	SymbolInstruction(machine.Instruction)
	Literal(machine.Instruction) error
	Move(backend.Register, backend.Register)
	OnesCount(uint8, backend.Register, backend.Register)
	Binary(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	BinaryNoFlags(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	BinaryImmediate(op.Opcode, uint8, backend.Register, backend.Register, uint64)
	BinaryImmediateNoFlags(op.Opcode, uint8, backend.Register, backend.Register, uint64)
	BinaryCarry(op.Opcode, backend.Register, backend.Register, backend.Register)
	MulWide(backend.Register)
	Narrow(backend.Register, backend.Register, uint8)
	SignExtend(backend.Register, backend.Register, uint8)
	Shift(op.Opcode, uint8, backend.Register, backend.Register, uint8)
	Scaled(backend.Register, backend.Register, backend.Register, uint64, uint64)
	SelectValue(backend.Register, backend.Register, backend.Register, backend.Register)
	Load8(backend.Register, backend.Register)
	Store8(backend.Register, backend.Register)
	LoadOffset(backend.Register, backend.Register, uint64)
	StoreOffset(backend.Register, backend.Register, uint64)
	NarrowMemory(machine.Instruction) error
	Atomic(machine.Instruction) error
	Barrier(machine.Barrier) error
	CallSymbol(string)
	CallC()
	Syscall()
	X87Result(machine.Instruction) error
	Spill(backend.Register, int)
	SlotAddress(backend.Register, int)
	Reload(backend.Register, int)
	IncomingWord(backend.Register, int)
	FrameEnterArea(int, int)
	FrameLeave(int)
	FrameEnterSaved(int, int, backend.RegisterSet)
	FrameLeaveSaved(int, backend.RegisterSet)
	TailCallSaved(machine.Instruction, backend.RegisterSet) error
	Ret()
	CompareImmediate(backend.Register, int64)
	CompareRegister(backend.Register, backend.Register)
	Jump(int)
	JumpIf(op.BranchCondition, int)
	MulHigh(uint8, backend.Register, backend.Register, backend.Register)
	MulHighSigned(uint8, backend.Register, backend.Register, backend.Register)
	Divide(machine.Instruction)
	ShiftInstruction(machine.Instruction)
	ShiftByInstruction(machine.Instruction)
	Float(machine.Instruction)
	FloatUnary(op.Opcode, uint8, backend.Register, backend.Register)
	FloatBinary(op.Opcode, uint8, backend.Register, backend.Register, backend.Register)
	FloatMemory(machine.Instruction) error
	FloatConvert(machine.Instruction)
	FloatCompare(op.FloatCondition, uint8, backend.Register, backend.Register, backend.Register)
	Vector(machine.Instruction) error
	CompareSet(op.BranchCondition, uint8, backend.Register, backend.Register, backend.Register)
	SelectFlags(backend.Register, backend.Register, backend.Register, op.BranchCondition)
	ReverseBytes(uint8, backend.Register, backend.Register)
}

var (
	_ i386Asm = (*target386.ByteAssembler)(nil)
	_ i386Asm = (*target386.TextAssembler)(nil)
)

// i386Enc is a 386 encoding pass: the assembler and what the records before
// the current one established.
type i386Enc struct {
	a      i386Asm
	b      *target386.ByteAssembler
	t      *target386.TextAssembler
	stack  abi.StackPractice
	flavor abi.Flavor
	// frame and callArea are the frame of the pkFrameEnter encoded.
	frame, callArea int
	// remap is set by a 64-bit comparison whose conditions the next
	// conditional branch maps.
	remap bool
	// measure: labels are being measured, not targeted.
	measure bool
	// labels of the current expansion, as offsets from its start.
	labels [16]int
	nlabel int
	base   int // the expansion's PC
	start  int // AssembledSize at the expansion's start
	inner  *i386Enc
	// popcnt: the CPU profile has POPCNT, which the assembler then accepts.
	popcnt bool
}

func (x *i386Enc) reset(flavor abi.Flavor) {
	x.b.Reset()
	x.flavor = flavor
	x.frame, x.callArea, x.remap, x.measure = 0, 0, false, false
}

func (x *i386Enc) AssembledSize() int { return x.a.AssembledSize() }
func (x *i386Enc) Err() error         { return x.a.Err() }

// Bytes returns a copy: the assembler's buffer is reused.
func (x *i386Enc) Bytes() []byte                     { return slices.Clone(x.b.Bytes()) }
func (x *i386Enc) Relocations() []machine.Relocation { return x.b.Relocations() }
func (x *i386Enc) Text() string                      { return x.t.Text() }

func rx(r int8) backend.Register {
	if r >= fpBase {
		return backend.VectorRegister(uint8(r - fpBase))
	}
	return backend.Register(r)
}

const (
	gEAX = backend.Register(0)
	gECX = backend.Register(1)
	gEDX = backend.Register(2)
	gEBX = backend.Register(3)
	gESP = backend.Register(4)
	gESI = backend.Register(6)
	gEDI = backend.Register(7)
)

var (
	vX0 = backend.VectorRegister(0)
	vX1 = backend.VectorRegister(1)
	vX2 = backend.VectorRegister(2)
)

func isXMM(r int8) bool { return r >= fpBase }

// wslot is the first assembler word of engine slot s.
func wslot(s uint64) int { return 2 * int(s) }

func (x *i386Enc) fmove(w uint8, dst, src backend.Register) {
	x.a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: w, A: dst, B: src})
}

// toPair moves XMM register r's 64 bits to EDX:EAX.
func (x *i386Enc) toPair(r backend.Register) {
	x.a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: gEAX, HighA: gEDX, B: r})
}

// fromPair moves EDX:EAX to XMM register r.
func (x *i386Enc) fromPair(r backend.Register) {
	x.a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: r, B: gEAX, HighB: gEDX})
}

// gp returns a general register holding r's low word: r, or t loaded from
// XMM register r.
func (x *i386Enc) gp(r int8, t backend.Register) backend.Register {
	if isXMM(r) {
		x.fmove(32, t, rx(r))
		return t
	}
	return rx(r)
}

func (x *i386Enc) spillX(r backend.Register, s uint64) error {
	return x.a.FloatMemory(machine.Instruction{Op: machine.OpFloatSpill, Bits: 64, A: r, Slot: wslot(s)})
}

func (x *i386Enc) reloadX(r backend.Register, s uint64) error {
	return x.a.FloatMemory(machine.Instruction{Op: machine.OpFloatReload, Bits: 64, A: r, Slot: wslot(s)})
}

// Local labels of an expansion: the measuring pass records their offsets,
// the encoding pass targets them.
func (x *i386Enc) label() int {
	n := x.nlabel
	x.nlabel++
	return n
}

func (x *i386Enc) bind(n int) {
	if x.measure {
		x.labels[n] = x.a.AssembledSize() - x.start
	}
}

func (x *i386Enc) here() int { return x.base + x.a.AssembledSize() - x.start }

func (x *i386Enc) jumpIf(c op.BranchCondition, n int) {
	x.a.SetPC(x.here())
	x.a.JumpIf(c, x.base+x.labels[n])
}

func (x *i386Enc) jump(n int) {
	x.a.SetPC(x.here())
	x.a.Jump(x.base + x.labels[n])
}

// expand runs f, an expansion with local labels, at pc: on a measuring
// encoder directly, otherwise after measuring it on an inner encoder.
func (x *i386Enc) expand(pc int, f func(x *i386Enc) error) error {
	if x.measure {
		x.base, x.start, x.nlabel = pc, x.a.AssembledSize(), 0
		return f(x)
	}
	if x.inner == nil || x.inner.stack != x.stack {
		b := target386.NewByteAssembler(x.stack)
		x.inner = &i386Enc{a: b, b: b, stack: x.stack}
	}
	m := x.inner
	m.reset(x.flavor)
	m.frame, m.callArea, m.measure = x.frame, x.callArea, true
	m.base, m.start, m.nlabel = 0, 0, 0
	if err := f(m); err != nil {
		return err
	}
	x.labels = m.labels
	x.base, x.start, x.nlabel = pc, x.a.AssembledSize(), 0
	return f(x)
}

// incomingOffset returns the entry-SP offset of incoming slot s.
func incomingOffset(s uint64) int { return 4 + 4*int(s-i386Incoming) }

func (x *i386Enc) one(e *baselineEngine, p *bPhys, pc int, labels []int32) error {
	a := x.a
	switch p.k {
	case pkSequence:
		return encodeSequence(e.seqs, a.(machine.Assembler), p, pc)
	case pkJumpTable:
		return encodeJumpTable(e, a.(machine.Assembler), p, pc, labels)
	case pkData:
		// Encoded with its pkJumpTable.
		return nil
	case pkReturnAddress, pkFrameAddress:
		return encodeX86FrameValue(a.(x86FrameValueAssembler), p, rx(p.a), 32)
	case pkLabel:
	case pkMove:
		switch {
		case p.a == p.b:
		case !isXMM(p.a) && !isXMM(p.b):
			a.Move(rx(p.a), rx(p.b))
		case isXMM(p.a) && isXMM(p.b):
			x.fmove(64, rx(p.a), rx(p.b))
		default:
			x.fmove(32, rx(p.a), rx(p.b))
		}
	case pkConst:
		x.constant(p.a, p.imm)
	case pkSymbol:
		name := e.symbols[p.imm]
		if !isXMM(p.a) {
			a.Symbol(rx(p.a), name)
			return nil
		}
		a.SymbolInstruction(machine.Instruction{Op: machine.OpSymbol, Bits: 64, A: gEAX, HighA: gEDX, Symbol: name})
		x.fromPair(rx(p.a))
	case pkMemory:
		// The private table load uses a GP index and a naturally
		// scaled address. A 64-bit result goes directly to XMM.
		return a.NarrowMemory(machine.Instruction{Op: machine.OpLoadAddress, A: rx(p.a), B: rx(p.b), C: rx(p.c), Bits: p.w, Imm: max(1, p.imm)})
	case pkTable:
		// MOV r32, imm32 with a code-base relocation: the address is 32
		// bits, zero-extended into an XMM destination.
		if !isXMM(p.a) {
			return a.Literal(machine.Instruction{Op: machine.OpLiteralAddress, A: rx(p.a), Disp: uint64(e.emit.tableBase)})
		}
		if err := a.Literal(machine.Instruction{Op: machine.OpLiteralAddress, A: gEAX, Disp: uint64(e.emit.tableBase)}); err != nil {
			return err
		}
		x.fmove(32, rx(p.a), gEAX)
	case pkSpill:
		if p.sub == i386SaveMark {
			return nil
		}
		if p.imm >= i386Incoming {
			return fmt.Errorf("baseline 386: store to an argument word: %w", ErrInvalidFunction)
		}
		if isXMM(p.a) {
			return x.spillX(rx(p.a), p.imm)
		}
		a.Spill(rx(p.a), wslot(p.imm))
	case pkSlotAddress:
		a.SlotAddress(rx(p.a), wslot(p.imm))
	case pkReload:
		if p.sub == i386SaveMark {
			return nil
		}
		if p.imm >= i386Incoming {
			x.incoming(p.a, incomingOffset(p.imm))
			return nil
		}
		if isXMM(p.a) {
			return x.reloadX(rx(p.a), p.imm)
		}
		if p.sub == i386ReloadHigh {
			a.Reload(rx(p.a), wslot(p.imm)+1)
			return nil
		}
		a.Reload(rx(p.a), wslot(p.imm))
	case pkOp, pkOpImm:
		return x.op(e, p, pc)
	case pkCmp, pkCmpImm:
		x.compare(p)
	case pkBarrier, pkClamp:
		return x86EncodeHarden(x.a, p, false)
	case pkJump:
		a.SetPC(pc)
		target := pc
		if labels != nil {
			target = int(labels[p.imm])
		}
		a.Jump(target)
	case pkJumpIf, pkJumpIfLong:
		a.SetPC(pc)
		target := pc
		if labels != nil {
			target = int(labels[p.imm])
		}
		c := op.BranchCondition(p.sub)
		if x.remap {
			// After SBB on (right, left), LE, G, BE and A are GE, L, AE and B.
			switch c {
			case op.BranchLessEqual:
				c = op.BranchGreaterEqual
			case op.BranchGreater:
				c = op.BranchLess
			case op.BranchBelowEqual:
				c = op.BranchAboveEqual
			case op.BranchAbove:
				c = op.BranchBelow
			}
			x.remap = false
		}
		a.JumpIf(c, target)
	case pkCall:
		if p.imm != 0 {
			a.CallSymbol(e.symbols[p.imm-1])
		} else {
			a.CallC()
		}
	case pkSyscall:
		a.Syscall()
	case pkFrameEnter:
		x.frame, x.callArea = int(p.imm), 4*int(p.w)
		if p.sub&i386SavedForm != 0 {
			a.FrameEnterSaved(x.frame, x.callArea, i386SavedSets[p.sub&15])
			break
		}
		a.FrameEnterArea(x.frame, x.callArea)
	case pkFrameLeave:
		if p.sub&i386SavedForm != 0 {
			a.FrameLeaveSaved(int(p.imm), i386SavedSets[p.sub&15])
			break
		}
		a.FrameLeave(int(p.imm))
	case pkTailCall:
		if p.sub&i386SavedForm != 0 {
			return a.TailCallSaved(machine.Instruction{Op: machine.OpTailCall, Imm: p.imm, Disp: uint64(p.w)}, i386SavedSets[p.sub&15])
		}
		return baselineTailCall(a, p.imm, p.w)
	case pkRet:
		if x.flavor == abi.Go && p.sub == 0 {
			a.StoreOffset(gESP, gEAX, p.imm)
			a.StoreOffset(gESP, gEDX, p.imm+4)
		}
		a.Ret()
	default:
		return fmt.Errorf("baseline 386: physical kind %d: %w", p.k, ErrInvalidFunction)
	}
	return nil
}

// constant materializes imm in r: the low word for a general register, all
// 64 bits for an XMM register (through EAX, EDX and XMM2).
func (x *i386Enc) constant(r int8, imm uint64) {
	a := x.a
	if !isXMM(r) {
		a.Constant(rx(r), uint64(uint32(imm)))
		return
	}
	switch {
	case imm == 0:
		_ = a.Vector(machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVZero, A: rx(r)})
	case imm>>32 == 0:
		a.Constant(gEAX, imm)
		x.fmove(32, rx(r), gEAX)
	default:
		a.Constant(gEAX, uint64(uint32(imm)))
		a.Constant(gEDX, imm>>32)
		x.fromPair(rx(r))
	}
}

// incoming loads the argument word at entry-SP offset off to r; an XMM
// register gets two words.
func (x *i386Enc) incoming(r int8, off int) {
	a := x.a
	if !isXMM(r) {
		a.IncomingWord(rx(r), off)
		return
	}
	if x.stack == abi.StackPlatform {
		_ = a.FloatMemory(machine.Instruction{Op: machine.OpFloatReload, Bits: 64, A: rx(r), Slot: (x.frame + off - x.callArea) / 4})
		return
	}
	a.IncomingWord(gEAX, off)
	a.IncomingWord(gEDX, off+4)
	x.fromPair(rx(r))
}

// compare sets the flags for a predicate comparison. A 64-bit one compares
// the low words and subtracts the high words with borrow, which sets the
// flags of the less-than family; LE, G, BE and A swap the operands, and the
// next branch maps its condition. Equality ORs the words of the difference.
func (x *i386Enc) compare(p *bPhys) {
	a := x.a
	c := op.BranchCondition(p.sub)
	if p.w != 64 {
		left := x.gp(p.b, gEAX)
		if p.k == pkCmpImm {
			a.CompareImmediate(left, int64(p.imm))
			return
		}
		a.CompareRegister(left, x.gp(p.c, gECX))
		return
	}
	equality := c == op.BranchEqual || c == op.BranchNotEqual
	swap := c == op.BranchLessEqual || c == op.BranchGreater || c == op.BranchBelowEqual || c == op.BranchAbove
	x.remap = swap
	if p.k == pkCmpImm {
		lo, hi := uint64(uint32(p.imm)), p.imm>>32
		x.toPair(rx(p.b))
		switch {
		case equality:
			if lo != 0 {
				a.BinaryImmediate(op.OpXor, 32, gEAX, gEAX, lo)
			}
			if hi != 0 {
				a.BinaryImmediate(op.OpXor, 32, gEDX, gEDX, hi)
			}
			a.Binary(op.OpOr, 32, gEAX, gEAX, gEDX)
		case swap:
			a.Constant(gECX, lo)
			a.CompareRegister(gECX, gEAX)
			a.Constant(gECX, hi)
			a.BinaryCarry(op.OpSub, gECX, gECX, gEDX)
		default:
			a.CompareImmediate(gEAX, int64(lo))
			a.Constant(gECX, hi)
			a.BinaryCarry(op.OpSub, gEDX, gEDX, gECX)
		}
		return
	}
	left, right := rx(p.b), rx(p.c)
	if equality {
		_ = a.Vector(machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpXor, Bits: 64, A: vX2, B: left, C: right})
		x.toPair(vX2)
		a.Binary(op.OpOr, 32, gEAX, gEAX, gEDX)
		return
	}
	if swap {
		left, right = right, left
	}
	x.toPair(left)
	x.fmove(32, gECX, right)
	a.CompareRegister(gEAX, gECX)
	// MOVD and PSHUFD keep the flags.
	a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: gECX, HighA: gECX, B: right})
	a.BinaryCarry(op.OpSub, gEDX, gEDX, gECX)
}

var i386ShiftBy = [256]op.Opcode{
	ir.OpShiftLeftBy: op.OpShiftLeft, ir.OpShiftRightBy: op.OpShiftRight, ir.OpShiftRightArithmeticBy: op.OpShiftRightArithmetic,
	ir.OpRotateLeftBy: op.OpRotateLeft, ir.OpRotateRightBy: op.OpRotateRight,
}

func commutative(o ir.Opcode) bool {
	return o == ir.OpAdd || o == ir.OpMul || o == ir.OpAnd || o == ir.OpOr || o == ir.OpXor
}

// op encodes one operation record.
func (x *i386Enc) op(e *baselineEngine, p *bPhys, pc int) error {
	a := x.a
	d, s0, s1, s2 := rx(p.a), rx(p.b), rx(p.c), rx(p.d)
	w := p.w
	switch p.sub {
	case i386ParamNarrow:
		a.IncomingWord(gEAX, int(p.imm))
		x.narrow(gEAX, gEAX, w)
		if x.stack == abi.StackPlatform {
			// A disp32 store, whose size does not depend on the frame.
			a.Spill(gEAX, (x.frame+int(p.imm)-x.callArea)/4)
		} else {
			a.StoreOffset(gESP, gEAX, p.imm)
		}
		return nil
	case i386ArgStore:
		switch {
		case !isXMM(p.a):
			a.StoreOffset(gESP, d, p.imm)
		case w == 64:
			return a.FloatMemory(machine.Instruction{Op: machine.OpFloatSpill, Bits: 64, A: d, Slot: (int(p.imm) - x.callArea) / 4})
		default:
			x.fmove(32, gEAX, d)
			a.StoreOffset(gESP, gEAX, p.imm)
		}
		return nil
	case i386GoResult:
		a.LoadOffset(gEAX, gESP, p.imm)
		a.LoadOffset(gEDX, gESP, p.imm+4)
		return nil
	case i386CallLoad:
		a.LoadOffset(d, gESP, p.imm)
		return nil
	case i386ParamLoad:
		a.IncomingWord(gEAX, int(p.imm))
		x.narrow(gEAX, gEAX, w)
		return nil
	case i386ResultWord:
		if x.stack == abi.StackPlatform {
			// A disp32 store, whose size does not depend on the frame.
			a.Spill(d, (x.frame+int(p.imm)-x.callArea)/4)
		} else {
			a.StoreOffset(gESP, d, p.imm)
		}
		return nil
	case i386PairToX:
		x.fromPair(d)
		return nil
	case i386Filler:
		return nil
	case i386XToPair:
		x.toPair(s0)
		return nil
	case i386X87:
		return a.X87Result(machine.Instruction{Op: machine.OpX87Result, A: d, Bits: w, Imm: uint64(p.c), Slot: wslot(p.imm)})
	}
	o := ir.Opcode(p.sub)
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul:
		if w == 64 {
			if o == ir.OpMul {
				return x.mul64(p)
			}
			return a.Vector(machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: 64, A: d, B: s0, C: s1})
		}
		if p.k == pkOpImm && i386ByteTemp(d, w) && (o == ir.OpAdd || o == ir.OpSub) {
			x.immediateByte(o, d, s0, uint64(uint32(p.imm)))
			return nil
		}
		if p.k == pkOpImm {
			a.BinaryImmediate(o, w, d, s0, uint64(uint32(p.imm)))
			if w < 32 && (o == ir.OpAdd || o == ir.OpSub) {
				x.narrow(d, d, w)
			}
			return nil
		}
		switch {
		case d != s1 || d == s0 || i386ByteTemp(d, w):
			// An 8-bit result for ESI, EDI or EBP is computed in EAX,
			// which reads s1 after writing EAX.
			x.binary(o, w, d, s0, s1)
		case commutative(o):
			x.binary(o, w, d, s1, s0)
		default:
			x.binary(o, w, gEAX, s0, s1)
			a.Move(d, gEAX)
		}
	case ir.OpAddScaled:
		scale := uint64(uint32(p.imm))
		switch {
		case scale == 0:
			a.Move(d, s0)
		case scale == 1 || scale == 2 || scale == 4 || scale == 8:
			a.Scaled(d, s0, s1, scale, 0)
			if w < 32 {
				x.narrow(d, d, w)
			}
		default:
			a.Constant(gEAX, scale)
			a.Binary(op.OpMul, 32, gEAX, gEAX, s1)
			x.binary(op.OpAdd, w, d, s0, gEAX)
		}
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		count := uint8(p.imm)
		switch {
		case w == 64:
			x.toPair(s0)
			a.ShiftInstruction(machine.Instruction{Op: machine.OpShift, Arithmetic: o, Bits: 64, A: gEAX, HighA: gEDX, B: gEAX, HighB: gEDX, C: gECX, Imm: uint64(count)})
			x.fromPair(d)
		case w == 32 || o == ir.OpShiftLeft || o == ir.OpShiftRight || o == ir.OpShiftRightArithmetic:
			x.shift(o, w, d, s0, count)
			if o == ir.OpShiftRightArithmetic && w < 32 {
				// A narrow SAR leaves the sign above bit w; values are
				// zero-extended in registers.
				x.narrow(d, d, w)
			}
		default:
			k := count % w
			if o == ir.OpRotateRight {
				k = (w - k) % w
			}
			if k == 0 {
				a.Move(d, s0)
				return nil
			}
			a.Shift(op.OpShiftLeft, 32, gEAX, s0, k)
			a.Shift(op.OpShiftRight, 32, gECX, s0, w-k)
			x.binary(op.OpOr, w, d, gEAX, gECX)
		}
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		save := wslot(p.imm)
		a.Spill(gEBX, save)
		if w == 64 {
			x.toPair(s0)
		} else {
			a.Move(gEAX, s0)
		}
		if isXMM(p.c) {
			a.Float(machine.Instruction{Op: machine.OpFloatMove, Bits: 64, A: gECX, HighA: gEBX, B: s1})
		} else {
			a.Move(gECX, s1)
			a.Constant(gEBX, 0)
		}
		shift := machine.OpShiftBy
		if p.d == bModuloShift {
			shift = machine.OpShiftByModulo
		}
		a.ShiftByInstruction(machine.Instruction{Op: shift, Arithmetic: i386ShiftBy[o], Bits: w})
		a.Reload(gEBX, save)
		if w == 64 {
			x.fromPair(d)
		} else {
			a.Move(d, gEAX)
		}
	case ir.OpCastUnsigned:
		from := uint8(p.d)
		switch {
		case w == 64 && isXMM(p.b):
			x.fmove(64, d, s0)
		case w == 64:
			x.fmove(32, d, s0)
		case isXMM(p.b):
			x.fmove(32, d, s0)
			if w < 32 {
				x.narrow(d, d, w)
			}
		case w >= from || w == 32:
			a.Move(d, s0)
		default:
			x.narrow(d, s0, w)
		}
	case ir.OpSignExtend:
		k := uint8(p.imm)
		g := x.gp(p.b, gEAX)
		if w == 64 {
			a.SignExtend(gEAX, g, k)
			a.Move(gEDX, gEAX)
			a.Shift(op.OpShiftRightArithmetic, 32, gEDX, gEDX, 31)
			x.fromPair(d)
			return nil
		}
		a.SignExtend(d, g, k)
		if w < 32 {
			x.narrow(d, d, w)
		}
	case ir.OpLeadingZeros, ir.OpTrailingZeros:
		return x.expand(pc, func(x *i386Enc) error { x.countZeros(o, w, p.a, p.b); return nil })
	case ir.OpOnesCount:
		x.onesCount(w, p.a, p.b)
	case ir.OpCompare:
		x.compareSet(p)
	case ir.OpSelect:
		if p.imm&bFlagSelect != 0 {
			c := op.BranchCondition(p.imm)
			if w == 64 {
				return x.expand(pc, func(x *i386Enc) error {
					f, end := x.label(), x.label()
					x.jumpIf(c^1, f)
					x.fmove(64, d, s1)
					x.jump(end)
					x.bind(f)
					x.fmove(64, d, s2)
					x.bind(end)
					return nil
				})
			}
			a.SelectFlags(d, s1, s2, c)
			return nil
		}
		cond := s0
		if isXMM(p.b) {
			x.toPair(s0)
			a.Binary(op.OpOr, 32, gEAX, gEAX, gEDX)
			cond = gEAX
		}
		if w == 64 {
			return x.expand(pc, func(x *i386Enc) error {
				f, end := x.label(), x.label()
				x.a.CompareImmediate(cond, 0)
				x.jumpIf(op.BranchEqual, f)
				x.fmove(64, d, s1)
				x.jump(end)
				x.bind(f)
				x.fmove(64, d, s2)
				x.bind(end)
				return nil
			})
		}
		if d == s1 && d != s2 || d == cond {
			a.SelectValue(gECX, cond, s1, s2)
			a.Move(d, gECX)
		} else {
			a.SelectValue(d, cond, s1, s2)
		}
	case ir.OpMulHigh, ir.OpMulHighSigned:
		switch {
		case w == 64:
			return x.mulHigh64(p, o == ir.OpMulHighSigned)
		case w == 32 && o == ir.OpMulHigh:
			a.MulHigh(32, d, s0, s1)
		case w == 32:
			a.MulHighSigned(32, d, s0, s1)
		case o == ir.OpMulHigh:
			a.Binary(op.OpMul, 32, gEAX, s0, s1)
			a.Shift(op.OpShiftRight, 32, d, gEAX, w)
		default:
			a.SignExtend(gEAX, s0, w)
			a.SignExtend(gECX, s1, w)
			a.Binary(op.OpMul, 32, gEAX, gEAX, gECX)
			a.Shift(op.OpShiftRightArithmetic, 32, gEAX, gEAX, w)
			x.narrow(d, gEAX, w)
		}
	case ir.OpCarryAdd, ir.OpBorrowSub:
		arith := op.OpAdd
		if o == ir.OpBorrowSub {
			arith = op.OpSub
		}
		switch {
		case w == 64:
			if err := x.spillX(s1, p.imm); err != nil {
				return err
			}
			x.toPair(s0)
			a.Reload(gECX, wslot(p.imm))
			a.Binary(arith, 32, gEAX, gEAX, gECX)
			a.Reload(gECX, wslot(p.imm)+1)
			a.BinaryCarry(arith, gEDX, gEDX, gECX)
			a.Constant(gEAX, 0)
			a.BinaryCarry(op.OpAdd, gEAX, gEAX, gEAX)
			x.fmove(32, d, gEAX)
		case w < 32 && o == ir.OpCarryAdd:
			a.Binary(op.OpAdd, 32, gEAX, s0, s1)
			a.Shift(op.OpShiftRight, 32, d, gEAX, w)
		default:
			a.Binary(arith, 32, gEAX, s0, s1)
			a.Constant(gECX, 0)
			a.BinaryCarry(op.OpAdd, gECX, gECX, gECX)
			a.Move(d, gECX)
		}
	case ir.OpAddWithCarry, ir.OpSubWithBorrow:
		arith := op.OpAdd
		if o == ir.OpSubWithBorrow {
			arith = op.OpSub
		}
		if w == 64 {
			if err := x.spillX(s1, p.imm); err != nil {
				return err
			}
			x.fmove(32, gECX, s2)
			a.Shift(op.OpShiftRight, 32, gECX, gECX, 1) // CF = C & 1
			x.toPair(s0)
			a.Reload(gECX, wslot(p.imm))
			a.BinaryCarry(arith, gEAX, gEAX, gECX)
			a.Reload(gECX, wslot(p.imm)+1)
			a.BinaryCarry(arith, gEDX, gEDX, gECX)
			x.fromPair(d)
			return nil
		}
		a.Move(gECX, s2)
		a.Shift(op.OpShiftRight, 32, gECX, gECX, 1)
		a.BinaryCarry(arith, gEAX, s0, s1)
		if w < 32 {
			x.narrow(d, gEAX, w)
		} else {
			a.Move(d, gEAX)
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		if w != 64 {
			a.Divide(machine.Instruction{Op: machine.OpDivide, Arithmetic: o, Bits: w, A: d, B: s0, C: s1, Imm: p.imm})
			return nil
		}
		semantics := p.imm & 0xff
		base := wslot(p.imm >> 8 & 0xffff)
		saveA, saveB := wslot(p.imm>>24&0xffff), wslot(p.imm>>40&0xffff)
		if err := a.FloatMemory(machine.Instruction{Op: machine.OpFloatSpill, Bits: 64, A: s0, Slot: base}); err != nil {
			return err
		}
		if err := a.FloatMemory(machine.Instruction{Op: machine.OpFloatSpill, Bits: 64, A: s1, Slot: base + 2}); err != nil {
			return err
		}
		a.Spill(gEBX, saveA)
		a.Spill(gESI, saveA+1)
		a.Spill(gEDI, saveB)
		a.Divide(machine.Instruction{Op: machine.OpDivide, Arithmetic: o, Bits: 64, A: gEAX, HighA: gEDX, Imm: semantics, Slot: base})
		a.Reload(gEBX, saveA)
		a.Reload(gESI, saveA+1)
		a.Reload(gEDI, saveB)
		x.fromPair(d)
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv:
		a.FloatBinary(o, w, d, s0, s1)
	case ir.OpFSqrt, ir.OpFConvert:
		a.FloatUnary(o, w, d, s0)
	case ir.OpFProductError:
		return x.productError(p)
	case ir.OpFFromSigned, ir.OpFFromUnsigned:
		if p.d == 64 {
			x.toPair(s0)
			a.FloatConvert(machine.Instruction{Op: machine.OpIntToFloat, Arithmetic: o, Bits: w, A: d, B: gEAX, HighB: gEDX, Imm: 64, Slot: wslot(p.imm)})
			return nil
		}
		a.FloatConvert(machine.Instruction{Op: machine.OpIntToFloat, Arithmetic: o, Bits: w, A: d, B: x.gp(p.b, gECX), Imm: 32})
	case ir.OpFToSigned, ir.OpFToUnsigned:
		if w == 64 {
			a.FloatConvert(machine.Instruction{Op: machine.OpFloatToInt, Arithmetic: o, Bits: 64, A: gEAX, HighA: gEDX, B: s0, Imm: p.imm, Disp: uint64(p.d)})
			x.fromPair(d)
			return nil
		}
		a.FloatConvert(machine.Instruction{Op: machine.OpFloatToInt, Arithmetic: o, Bits: 32, A: d, B: s0, Imm: p.imm, Disp: uint64(p.d)})
	case ir.OpFCompare:
		if w == 64 {
			a.FloatCompare(op.FloatCondition(p.imm), uint8(p.d), gEAX, s0, s1)
			x.fmove(32, d, gEAX)
			return nil
		}
		a.FloatCompare(op.FloatCondition(p.imm), uint8(p.d), d, s0, s1)
	case ir.OpLoad8:
		addr := x.gp(p.b, gECX)
		if isXMM(p.a) {
			a.Load8(gEAX, addr)
			x.fmove(32, d, gEAX)
			return nil
		}
		if p.d == bSignedLoad {
			return baselineSignedLoad(a, p, d, addr)
		}
		a.Load8(d, addr)
	case ir.OpLoad16, ir.OpLoad32:
		addr := x.gp(p.b, gECX)
		if p.d == bSignedLoad {
			return baselineSignedLoad(a, p, d, addr)
		}
		mop := machine.OpLoad16
		if o == ir.OpLoad32 {
			mop = machine.OpLoad32
		}
		t := d
		bigEndian := op.ByteOrder(p.imm) == op.ByteOrderBigEndian
		if isXMM(p.a) || bigEndian {
			t = gEAX
		}
		if err := a.NarrowMemory(machine.Instruction{Op: mop, A: t, B: addr}); err != nil {
			return err
		}
		if bigEndian {
			if o == ir.OpLoad32 {
				x.swap32(gEAX)
			} else {
				a.Shift(op.OpShiftLeft, 32, gEDX, gEAX, 8)
				a.Shift(op.OpShiftRight, 32, gEAX, gEAX, 8)
				x.binary(op.OpOr, 16, gEAX, gEAX, gEDX)
			}
		}
		switch {
		case isXMM(p.a):
			x.fmove(32, d, gEAX)
		case t != d:
			a.Move(d, t)
		}
	case ir.OpLoad64:
		addr := x.gp(p.b, gECX)
		if p.imm == bBigEndian {
			a.LoadOffset(gEDX, addr, 0)
			a.LoadOffset(gEAX, addr, 4)
			a.ReverseBytes(32, gEAX, gEAX)
			a.ReverseBytes(32, gEDX, gEDX)
		} else {
			a.LoadOffset(gEAX, addr, 0)
			a.LoadOffset(gEDX, addr, 4)
		}
		x.fromPair(d)
	case ir.OpPrefetch:
		return baselinePrefetch(a, x.gp(p.b, gECX), p.imm)
	case ir.OpHint:
		return baselineHint(a, p.imm)
	case ir.OpStore8:
		addr := x.gp(p.b, gECX)
		v := x.gp(p.c, gEAX)
		if v != gEAX && v > gEBX {
			a.Move(gEAX, v)
			v = gEAX
		}
		a.Store8(addr, v)
	case ir.OpStore16, ir.OpStore32:
		addr := x.gp(p.b, gECX)
		v := x.gp(p.c, gEAX)
		if op.ByteOrder(p.imm) == op.ByteOrderBigEndian {
			if o == ir.OpStore32 {
				x.swap32(v)
			} else {
				a.Shift(op.OpShiftLeft, 32, gEDX, v, 8)
				a.Shift(op.OpShiftRight, 32, gEAX, v, 8)
				x.narrow(gEAX, gEAX, 8)
				a.Binary(op.OpOr, 32, gEAX, gEAX, gEDX)
			}
			v = gEAX
		}
		mop := machine.OpStore16
		if o == ir.OpStore32 {
			mop = machine.OpStore32
		}
		return a.NarrowMemory(machine.Instruction{Op: mop, A: addr, B: v})
	case ir.OpStore64:
		addr := x.gp(p.b, gECX)
		x.toPair(s1)
		if p.imm == bBigEndian {
			a.ReverseBytes(32, gEAX, gEAX)
			a.ReverseBytes(32, gEDX, gEDX)
			a.StoreOffset(addr, gEDX, 0)
			a.StoreOffset(addr, gEAX, 4)
			break
		}
		a.StoreOffset(addr, gEAX, 0)
		a.StoreOffset(addr, gEDX, 4)
	case ir.OpReverseBytes:
		if w == 64 {
			x.toPair(s0)
			a.ReverseBytes(32, gECX, gEAX)
			a.ReverseBytes(32, gEAX, gEDX)
			a.Move(gEDX, gECX)
			x.fromPair(d)
			break
		}
		a.ReverseBytes(w, d, x.gp(p.b, gEAX))
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap, ir.OpFence:
		return x.atomic(p)
	default:
		return unsupportedf("baseline 386: %v", o)
	}
	return nil
}

// swap32 reverses the bytes of v into EAX, through EDX.
func (x *i386Enc) swap32(v backend.Register) {
	a := x.a
	a.Shift(op.OpRotateRight, 32, gEDX, v, 8)
	a.BinaryImmediate(op.OpAnd, 32, gEDX, gEDX, 0xff00ff00)
	a.Shift(op.OpRotateLeft, 32, gEAX, v, 8)
	a.BinaryImmediate(op.OpAnd, 32, gEAX, gEAX, 0x00ff00ff)
	a.Binary(op.OpOr, 32, gEAX, gEAX, gEDX)
}

// mul64 multiplies the pairs in their slots: the cross products' low words
// add to the high word of the low product.
func (x *i386Enc) mul64(p *bPhys) error {
	a := x.a
	sa, sb := p.imm&0xffff, p.imm>>16&0xffff
	if err := x.spillX(rx(p.b), sa); err != nil {
		return err
	}
	if err := x.spillX(rx(p.c), sb); err != nil {
		return err
	}
	a0, a1, b0, b1 := wslot(sa), wslot(sa)+1, wslot(sb), wslot(sb)+1
	a.Reload(gECX, a1)
	a.Reload(gEDX, b0)
	a.Binary(op.OpMul, 32, gECX, gECX, gEDX)
	a.Reload(gEAX, a0)
	a.Reload(gEDX, b1)
	a.Binary(op.OpMul, 32, gEDX, gEDX, gEAX)
	a.Binary(op.OpAdd, 32, gECX, gECX, gEDX)
	a.Reload(gEDX, b0)
	a.MulWide(gEDX)
	a.Binary(op.OpAdd, 32, gEDX, gEDX, gECX)
	x.fromPair(rx(p.a))
	return nil
}

// mulHigh64 sums the four 32×32 products by columns in scratch words; the
// signed form subtracts each operand where the other is negative.
func (x *i386Enc) mulHigh64(p *bPhys, signed bool) error {
	a := x.a
	sa, sb, st, su := p.imm&0xffff, p.imm>>16&0xffff, p.imm>>32&0xffff, p.imm>>48&0xffff
	if err := x.spillX(rx(p.b), sa); err != nil {
		return err
	}
	if err := x.spillX(rx(p.c), sb); err != nil {
		return err
	}
	a0, a1, b0, b1 := wslot(sa), wslot(sa)+1, wslot(sb), wslot(sb)+1
	t0, t1, t2 := wslot(st), wslot(st)+1, wslot(su)
	a.Reload(gEAX, a0)
	a.Reload(gECX, b0)
	a.MulWide(gECX)
	a.Spill(gEDX, t0) // column 1: high word of a0*b0
	a.Reload(gEAX, a0)
	a.Reload(gECX, b1)
	a.MulWide(gECX)
	a.Reload(gECX, t0)
	a.Binary(op.OpAdd, 32, gECX, gECX, gEAX)
	a.Spill(gECX, t0)
	a.Constant(gEAX, 0)
	a.BinaryCarry(op.OpAdd, gEDX, gEDX, gEAX)
	a.Spill(gEDX, t1) // column 2
	a.Reload(gEAX, a1)
	a.Reload(gECX, b0)
	a.MulWide(gECX)
	a.Reload(gECX, t0)
	a.Binary(op.OpAdd, 32, gECX, gECX, gEAX)
	a.Constant(gEAX, 0)
	a.BinaryCarry(op.OpAdd, gEDX, gEDX, gEAX)
	a.Reload(gECX, t1)
	a.Binary(op.OpAdd, 32, gECX, gECX, gEDX)
	a.Spill(gECX, t1)
	a.Constant(gEAX, 0)
	a.BinaryCarry(op.OpAdd, gEAX, gEAX, gEAX)
	a.Spill(gEAX, t2) // column 3
	a.Reload(gEAX, a1)
	a.Reload(gECX, b1)
	a.MulWide(gECX)
	a.Reload(gECX, t1)
	a.Binary(op.OpAdd, 32, gEAX, gEAX, gECX)
	a.Reload(gECX, t2)
	a.BinaryCarry(op.OpAdd, gEDX, gEDX, gECX)
	if signed {
		a.Spill(gEAX, t0)
		a.Spill(gEDX, t1)
		for _, k := range [2][3]int{{a1, b0, b1}, {b1, a0, a1}} {
			a.Reload(gECX, k[0])
			a.Shift(op.OpShiftRightArithmetic, 32, gECX, gECX, 31)
			a.Reload(gEAX, k[1])
			a.Binary(op.OpAnd, 32, gEAX, gEAX, gECX)
			a.Reload(gEDX, k[2])
			a.Binary(op.OpAnd, 32, gEDX, gEDX, gECX)
			a.Reload(gECX, t0)
			a.Binary(op.OpSub, 32, gECX, gECX, gEAX)
			a.Spill(gECX, t0)
			a.Reload(gECX, t1)
			a.BinaryCarry(op.OpSub, gECX, gECX, gEDX)
			a.Spill(gECX, t1)
		}
		a.Reload(gEAX, t0)
		a.Reload(gEDX, t1)
	}
	x.fromPair(rx(p.a))
	return nil
}

// productError computes A×B − C with Dekker's split; ahi and alo wait in
// two scratch slots.
func (x *i386Enc) productError(p *bPhys) error {
	a := x.a
	d, sa, sb, sc := rx(p.a), rx(p.b), rx(p.c), rx(p.d)
	shi, slo := p.imm&0xffff, p.imm>>16&0xffff
	const split = 0x41a0000002000000 // 2^27 + 1
	a.Constant(gEAX, split&0xffffffff)
	a.Constant(gEDX, split>>32)
	x.fromPair(vX0)
	fb := func(o op.Opcode, d, l, r backend.Register) { a.FloatBinary(o, 64, d, l, r) }
	half := func(v backend.Register) {
		fb(op.OpFMul, vX1, v, vX0)
		fb(op.OpFSub, vX2, vX1, v)
		fb(op.OpFSub, vX1, vX1, vX2) // high half
		fb(op.OpFSub, vX2, v, vX1)   // low half
	}
	half(sa)
	if err := x.spillX(vX1, shi); err != nil {
		return err
	}
	if err := x.spillX(vX2, slo); err != nil {
		return err
	}
	half(sb) // XMM1 = bhi, XMM2 = blo
	if err := x.reloadX(vX0, shi); err != nil {
		return err
	}
	fb(op.OpFMul, vX0, vX0, vX1)
	fb(op.OpFSub, vX0, vX0, sc)
	// A, B and C are read: D may alias any of them from here.
	for _, t := range [3][2]uint64{{shi, 2}, {slo, 1}, {slo, 2}} {
		if err := x.reloadX(d, t[0]); err != nil {
			return err
		}
		fb(op.OpFMul, d, d, backend.VectorRegister(uint8(t[1])))
		fb(op.OpFAdd, vX0, vX0, d)
	}
	x.fmove(64, d, vX0)
	return nil
}

// countZeros counts leading or trailing zeros of w-bit s into d, by binary
// search in ECX.
func (x *i386Enc) countZeros(o ir.Opcode, w uint8, dst, src int8) {
	a := x.a
	lead := o == ir.OpLeadingZeros
	a.Constant(gECX, 0)
	reg := gEAX
	zero := uint64(w)
	if w == 64 {
		x.toPair(rx(src))
		skip := x.label()
		if lead {
			a.CompareImmediate(gEDX, 0)
			x.jumpIf(op.BranchNotEqual, skip)
			a.BinaryImmediate(op.OpAdd, 32, gECX, gECX, 32)
			a.Move(gEDX, gEAX)
			reg = gEDX
		} else {
			a.CompareImmediate(gEAX, 0)
			x.jumpIf(op.BranchNotEqual, skip)
			a.BinaryImmediate(op.OpAdd, 32, gECX, gECX, 32)
			a.Move(gEAX, gEDX)
		}
		x.bind(skip)
		zero = 32
	} else {
		a.Move(gEAX, rx(src))
	}
	isZero, end := x.label(), x.label()
	a.CompareImmediate(reg, 0)
	x.jumpIf(op.BranchEqual, isZero)
	for _, n := range [...]uint8{16, 8, 4, 2, 1} {
		next := x.label()
		if lead {
			a.CompareImmediate(reg, int64(uint32(0xffffffff)>>n))
			x.jumpIf(op.BranchAbove, next)
		} else {
			a.BinaryImmediate(op.OpAnd, 32, gEDX, reg, uint64(1)<<n-1)
			x.jumpIf(op.BranchNotEqual, next)
		}
		a.BinaryImmediate(op.OpAdd, 32, gECX, gECX, uint64(n))
		if n != 1 {
			if lead {
				a.Shift(op.OpShiftLeft, 32, reg, reg, n)
			} else {
				a.Shift(op.OpShiftRight, 32, reg, reg, n)
			}
		}
		x.bind(next)
	}
	x.jump(end)
	x.bind(isZero)
	if lead && w < 32 {
		// clz32 of the zero-extended value counts 32 - w extra zeros.
		zero = 32
	}
	a.BinaryImmediate(op.OpAdd, 32, gECX, gECX, zero)
	x.bind(end)
	if lead && w < 32 {
		a.BinaryImmediate(op.OpSub, 32, gECX, gECX, uint64(32-w))
	}
	if w == 64 {
		x.fmove(32, rx(dst), gECX)
	} else {
		a.Move(rx(dst), gECX)
	}
}

// onesCount counts the set bits of w-bit src into dst: with POPCNT when the
// profile has it, otherwise by the SWAR population count, in EAX with ECX as
// the temporary. A 64-bit value is counted in its two halves, EAX and EDX, up
// to their byte counts, which are then added.
func (x *i386Enc) onesCount(w uint8, dst, src int8) {
	a := x.a
	if x.popcnt {
		// POPCNT counts a word; a 64-bit value word by word in EDX:EAX.
		if w == 64 {
			x.toPair(rx(src))
			a.OnesCount(32, gEAX, gEAX)
			a.OnesCount(32, gEDX, gEDX)
			a.Binary(op.OpAdd, 32, gEAX, gEAX, gEDX)
			x.fmove(32, rx(dst), gEAX)
			return
		}
		a.OnesCount(w, rx(dst), x.gp(src, gEAX))
		return
	}
	half := w
	if w == 64 {
		x.toPair(rx(src))
		half = 32
	} else if g := x.gp(src, gEAX); g != gEAX {
		a.Move(gEAX, g)
	}
	limit := uint64(1)<<half - 1
	bytes := func(r backend.Register) {
		// 2-bit fields, 4-bit fields, then bytes.
		a.Shift(op.OpShiftRight, 32, gECX, r, 1)
		a.BinaryImmediate(op.OpAnd, 32, gECX, gECX, 0x55555555&limit)
		a.Binary(op.OpSub, 32, r, r, gECX)
		a.Shift(op.OpShiftRight, 32, gECX, r, 2)
		a.BinaryImmediate(op.OpAnd, 32, gECX, gECX, 0x33333333&limit)
		a.BinaryImmediate(op.OpAnd, 32, r, r, 0x33333333&limit)
		a.Binary(op.OpAdd, 32, r, r, gECX)
		a.Shift(op.OpShiftRight, 32, gECX, r, 4)
		a.Binary(op.OpAdd, 32, r, r, gECX)
		a.BinaryImmediate(op.OpAnd, 32, r, r, 0x0f0f0f0f&limit)
	}
	bytes(gEAX)
	if w == 64 {
		bytes(gEDX)
		a.Binary(op.OpAdd, 32, gEAX, gEAX, gEDX)
	}
	if half > 8 {
		// The low byte accumulates every byte; the count needs 7 bits.
		for step := uint8(8); step < half; step *= 2 {
			a.Shift(op.OpShiftRight, 32, gECX, gEAX, step)
			a.Binary(op.OpAdd, 32, gEAX, gEAX, gECX)
		}
		a.BinaryImmediate(op.OpAnd, 32, gEAX, gEAX, 0x7f)
	}
	if w == 64 {
		x.fmove(32, rx(dst), gEAX)
	} else {
		a.Move(rx(dst), gEAX)
	}
}

// compareSet encodes OpCompare. A 64-bit comparison is the branches' pair
// compare, then 0 or 1 selected by the condition it leaves. A narrower one
// compares at 32 bits, its 8- and 16-bit operands sign- or zero-extended in
// EAX and ECX, and sets EDX, which has a byte register, so that SETcc keeps
// the flags for a fused select or branch.
func (x *i386Enc) compareSet(p *bPhys) {
	a := x.a
	c := op.BranchCondition(p.imm)
	if p.w == 64 {
		x.compare(&bPhys{k: pkCmp, sub: uint8(c), w: 64, b: p.b, c: p.c})
		c = i386CompareCondition(c, x.remap)
		x.remap = false
		a.Constant(gECX, 1)
		a.Constant(gEAX, 0)
		a.SelectFlags(gEAX, gECX, gEAX, c)
		if isXMM(p.a) {
			x.fmove(32, rx(p.a), gEAX)
		} else {
			a.Move(rx(p.a), gEAX)
		}
		return
	}
	left, right := x.gp(p.b, gEAX), x.gp(p.c, gECX)
	switch {
	case p.w < 32 && machine.ComparisonFor(c) == machine.CompareSigned:
		a.SignExtend(gEAX, left, p.w)
		a.SignExtend(gECX, right, p.w)
		left, right = gEAX, gECX
	case p.w < 32:
		// A narrow arithmetic shift leaves its sign in the upper bits.
		x.narrow(gEAX, left, p.w)
		x.narrow(gECX, right, p.w)
		left, right = gEAX, gECX
	}
	a.CompareSet(c, 32, gEDX, left, right)
	if isXMM(p.a) {
		x.fmove(32, rx(p.a), gEDX)
	} else {
		a.Move(rx(p.a), gEDX)
	}
}

// i386CompareCondition is the condition the flags of a pair compare decide
// for c: after SBB on (right, left), LE, G, BE and A are GE, L, AE and B.
func i386CompareCondition(c op.BranchCondition, remap bool) op.BranchCondition {
	if !remap {
		return c
	}
	switch c {
	case op.BranchLessEqual:
		return op.BranchGreaterEqual
	case op.BranchGreater:
		return op.BranchLess
	case op.BranchBelowEqual:
		return op.BranchAboveEqual
	case op.BranchAbove:
		return op.BranchBelow
	}
	return c
}

// compareFlags: the pair compare and CompareSet into EDX leave flags that
// decide the comparison; constants, SELECT and moves keep them.
func (i386BaselineArch) compareFlags(e *baselineEngine, r *bRec, dst int8, src [3]int8) (op.BranchCondition, bool) {
	c := op.BranchCondition(r.imm)
	swap := c == op.BranchLessEqual || c == op.BranchGreater || c == op.BranchBelowEqual || c == op.BranchAbove
	return i386CompareCondition(c, r.bits == 64 && swap), true
}

// floatBranch: FloatCompare keeps UCOMISx's flags when it sets its result
// with SETcc, into EAX..EBX or into EAX for an XMM result, and needs no
// fixup (amd64FloatBranch has those conditions: the forms are the same);
// moves, spills, reloads and literal loads leave them.
func (i386BaselineArch) floatBranch(e *baselineEngine, r *bRec, between []bPhys) (op.BranchCondition, bool) {
	a := &e.alloc
	if r.imm >= uint64(len(amd64FloatBranch)) || !amd64FloatBranch[r.imm].ok || a.fcmpAt == 0 {
		return 0, false
	}
	if p := &a.main[a.fcmpAt-1]; p.k != pkOp || ir.Opcode(p.sub) != ir.OpFCompare || !isXMM(p.a) && (p.a < 0 || p.a > 3) {
		return 0, false
	}
	if !(i386BaselineArch{}).flagsKept(between) {
		return 0, false
	}
	return amd64FloatBranch[r.imm].c, true
}

// flagsKept: moves, spills, reloads and literal loads leave the flags.
func (i386BaselineArch) flagsKept(records []bPhys) bool {
	for i := range records {
		switch records[i].k {
		case pkMove, pkSpill, pkReload, pkLiteral:
		default:
			return false
		}
	}
	return true
}

// jumpTableRegisters: OpJumpTable overwrites its index, so the selector is
// loaded into EAX, the general transit register; the temporary is ECX.
func (i386BaselineArch) jumpTableRegisters(e *baselineEngine, _ int8) (int8, int8, bool) {
	return e.m.transitGP, e.m.cycleGP, true
}
