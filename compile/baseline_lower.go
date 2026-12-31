package compile

import (
	"cmp"
	"math/bits"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// Physical record kinds. The engine emits them; the architecture sizes and
// encodes them.
const (
	pkLabel      uint8 = iota // imm: label
	pkMove                    // a <- b, any banks
	pkConst                   // a <- imm
	pkSymbol                  // a <- symbols[imm]
	pkSpill                   // slot imm <- a
	pkReload                  // a <- slot imm
	pkOp                      // IR operation sub at width w: a <- b, c, d (and imm)
	pkOpImm                   // IR operation sub with a folded constant operand: a <- b, imm
	pkCmp                     // flags <- b ? c (arm64: c ASR imm when imm is nonzero)
	pkCmpImm                  // flags <- b ? imm
	pkJump                    // to label imm
	pkJumpIf                  // to label imm if condition sub
	pkJumpIfLong              // the long form of pkJumpIf
	pkCall                    // sub: IR call opcode, w: FP argument count, imm: direct symbol index + 1 or zero for indirect
	pkSyscall                 // system call
	pkFrameEnter              // imm: frame bytes; sub 1: the AAPCS64 frame record (arm64)
	pkFrameLeave              // imm: frame bytes; sub 1: the AAPCS64 frame record (arm64)
	pkRet
	pkLiteral // floating-point a <- the literal pool's 64-bit entry; imm: the value, then its index; sub: 1 for the long form
	// Fixed-size stack areas (item 5).
	pkSlotAddress // a <- the address of slot imm
	// pkFloatABI moves a binary32 between an FP argument or result register
	// and a general register (a <- b, one in each bank), as machine.OpFloatMove
	// of w (32) bits does: in the FP register's ABI representation.
	pkFloatABI
	// Tail calls (§9).
	pkTailCall // leave the frame of imm bytes and jump to the C call target; w: 386 argument words
	// pkTable loads the address of the table embedded after the code and
	// literal pool (ir.MathPi4Symbol in a ContextExternal unit): a <- its
	// address, w bits; sub: 1 for the long form.
	pkTable
	pkAlign // raw nop padding before a loop header
	// pkMemory is a load or store (IR opcode sub, w bits, native byte order)
	// that absorbed its address computation: a is the loaded or stored
	// register, b the base and c an index register, or noReg with the
	// displacement in imm. With an index, imm is the scale (zero means 1).
	pkMemory
	// pkSetCount moves a into ppc64le's CTR for a countdown loop (ctrLoops).
	pkSetCount
	// pkVector is a native vector operation, IR opcode sub on lanes of w
	// bits (vectorInstruction); pkMove, pkSpill and pkReload of w 128 move
	// a whole vector (baseline_simd.go).
	pkVector
	// pkSpillPair and pkReloadPair store or load the general registers a
	// and b to or from slots imm and imm+1 (arm64 STP and LDP): the
	// prologue's and epilogues' callee-saved registers (calleeSaves).
	pkSpillPair
	pkReloadPair
	// pkSetCond sets a to 1 when the flags satisfy integer condition sub,
	// else 0 (arm64 CSET, amd64 SETcc and MOVZX), after the pkCmpImm of a
	// compare value with a folded constant (compareImmediate).
	pkSetCond
	// pkSequence is a checkpoint's machine code: sequences[imm] of the
	// engine, sz bytes (checkpoint.go).
	pkSequence
	// pkReturnAddress and pkFrameAddress are frame values, whose operands
	// finish fixes once the frame is known (frame_values.go): a <- the
	// link register (sub 0) or the word at SP+imm (sub 1), and a <- SP+imm.
	pkReturnAddress
	pkFrameAddress
	// pkJumpTable is a dense switch's machine.OpJumpTable on index a and
	// temporary b (switchTable), sequences[imm] of the engine, whose Table
	// holds the labels of its entries, the default last. sz is the code
	// before the table; the pkData records that follow it hold the table's
	// bytes, which it encodes.
	pkJumpTable
	// pkData is sz bytes of data that the record before it encodes.
	pkData
)

// bPhys is one physical operation (16 bytes). Registers use the engine's
// numbering; sz is the encoded size, or zero for the architecture to compute.
type bPhys struct {
	imm  uint64
	k    uint8
	sub  uint8
	w    uint8
	a, b int8
	c, d int8
	sz   uint8
}

// bColdRejoin in the d of a pkJump marks the jump that ends code placed after
// the body and goes on to code placed before it: the write barrier's slow
// path, which rejoins the hot path, and an edge stub to a later block. Its
// target is not a loop header for loop padding. A loop's back edge, whatever
// block holds it, never has it.
const bColdRejoin int8 = 1

// forwardStub is the d of the jump that ends an edge stub (code after the
// body that holds an edge's moves) from block from to block to: bColdRejoin
// for an edge to a later block, which the stub only reaches by being placed
// after the body, and 0 for a loop's back edge.
func forwardStub(from, to int32) int8 {
	if to > from {
		return bColdRejoin
	}
	return 0
}

// bModuloShift in the d of a pkOp shift by a count makes it take the count
// modulo the width (bModuloCount, moduloShift).
const bModuloShift int8 = 1

// moduloShift moves the bModuloCount mark of r into p, its pkOp.
func moduloShift(r *bRec, p *bPhys) {
	if r.imm == bModuloCount && (r.op == ir.OpShiftLeftBy || r.op == ir.OpShiftRightBy || r.op == ir.OpShiftRightArithmeticBy) {
		p.d, p.imm = bModuloShift, 0
	}
}

// bSignedLoad in the d of a narrow load (pkOp or pkMemory of OpLoad8, 16 or
// 32) makes it sign-extend to the register: 64 bits, or 32 on 386.
const bSignedLoad int8 = 1

// bSignedLoad32 in the d of an arm64 byte or halfword load makes it
// sign-extend to 32 bits and zero the upper half: LDRSB or LDRSH of the W
// register (SignedLoad32), for an extension to 32 bits (lowerExtendedLoad).
const bSignedLoad32 int8 = 2

// baselineSignedLoad32 is the arm64 encoder's W-form sign-extending load.
type baselineSignedLoad32 interface {
	SignedLoad32(machine.Instruction) error
}

// signedLoad encodes sign-extending load i, to 32 bits when d is
// bSignedLoad32.
func signedLoad(a baselineNarrowMemory, i machine.Instruction, d int8) error {
	i.Arithmetic = op.OpSignExtend
	if d == bSignedLoad32 {
		w, ok := a.(baselineSignedLoad32)
		if !ok {
			return machine.ErrUnsupportedOperation
		}
		return w.SignedLoad32(i)
	}
	return a.NarrowMemory(i)
}

// loadSign is the d of the narrow load being lowered: bSignedLoad when
// lowerExtendedLoad lowers it.
func (e *baselineEngine) loadSign() int8 {
	if e.alloc.signLoad {
		return bSignedLoad
	}
	return 0
}

// lowerRecord allocates and lowers one record.
func (e *baselineEngine) lowerRecord(i uint32) error {
	a := &e.alloc
	r := &e.recs[i]
	shape := &baselineShapes[r.op]
	k := 3 * int(i-e.blocks[a.block].first)
	if shape.pure && a.vs[i].next == noValue {
		// Dead pure value: no code, and its operands' uses were never
		// linked (nextUses).
		return nil
	}
	switch r.op {
	case ir.OpParam, ir.OpLabelParam, ir.OpConst, ir.OpScopeEnter, ir.OpScopeLeave:
		if r.op == ir.OpLabelParam || r.op == ir.OpParam {
			if a.vs[i].reg < 0 && a.vs[i].fl&vfStored == 0 && a.vs[i].next != noValue {
				return baselineUnsupported("parameter %d without an entry location", i)
			}
		}
		return nil
	case bOpCopy:
		e.copyValue(i, r, k)
		return nil
	case bOpVConst, bOpVSplat:
		if r.x != 0 && e.pinnedVector(i) >= 0 {
			// Its pinned register holds it (pinVectors).
			if r.op == bOpVSplat {
				e.advance(r.a, a.nu[k])
			}
			return nil
		}
	case ir.OpSet:
		e.setVar(i, r, k)
		return nil
	case ir.OpCallC, ir.OpCallGo, ir.OpSyscall:
		if s, ok := e.arch.(baselineStackArch); ok {
			return s.call(e, i, r)
		}
		return e.call(i, r)
	case ir.OpCallResult:
		// The call bound it (bindCallResults).
		return nil
	case ir.OpCheckpoint:
		return e.lowerCheckpoint(i, r)
	case ir.OpCheckpointStart:
		return e.lowerCheckpointStart(i, r)
	case ir.OpStorePointer:
		return e.lowerStorePointer(i, r, k)
	case ir.OpVZeroUpper, ir.OpVZeroAll:
		e.lowerVectorClear(r.op)
		return nil
	case ir.OpHint:
		e.lowerHint(r)
		return nil
	case bOpBlind, bOpBlindScaled, bOpBlindShift:
		return e.lowerBlinded(i, r, k)
	case bOpInsert:
		return e.lowerInsert(i, r, k)
	case ir.OpStackAddress:
		if e.regionEntry() != 0 && !e.stackAddressUnused(i) {
			// Masked, it would address the region (ebpf_region.go).
			return baselineUnsupported("ebpf: a stack area's address used as a value under RegionBits, at value %d", i)
		}
		e.lowerStackAddress(i, r)
		return nil
	case ir.OpReturnAddress, ir.OpFrameAddress:
		e.lowerFrameValue(i, r)
		return nil
	case ir.OpFaultAddress:
		e.lowerFaultAddress(i, r)
		return nil
	case ir.OpSignExtend:
		if a.extended == noValue && e.signedIndexFolds(i, r) {
			a.shifted = i
			return nil
		}
	}
	if r.op == ir.OpShiftLeft && e.shiftFoldsIntoUse(i, r) {
		// The consuming record absorbs the shift (lowerShiftedAdd).
		a.shifted = i
		return nil
	}
	if r.op == ir.OpShiftRight && a.vs[i].next < uint32(len(e.recs)) && e.recs[a.vs[i].next].op == ir.OpAnd && e.extractFoldsIntoNext(i, r) {
		// The next record, an OpAnd with a low-bit mask, absorbs the shift
		// (lowerExtract).
		a.shifted = i
		return nil
	}
	if a.shifted != noValue && e.recs[a.shifted].op == ir.OpSignExtend {
		return e.lowerSignedIndex(i, r, k)
	}
	if a.shifted != noValue && (r.a == a.shifted || r.b == a.shifted) {
		if e.recs[a.shifted].op == ir.OpShiftRight {
			return e.lowerExtract(i, r, k)
		}
		return e.lowerShiftedAdd(i, r, k)
	}
	if a.extended != noValue && r.a == a.extended {
		return e.lowerExtendedLoad(i, r, k)
	}
	if (r.op == ir.OpLoad8 || r.op == ir.OpLoad16 || r.op == ir.OpLoad32) && e.loadExtendsIntoNext(i, r) {
		// The next record, an OpSignExtend, absorbs the load
		// (lowerExtendedLoad).
		a.extended = i
		return nil
	}
	if r.fl&rfDisplaced != 0 && displaceable(r.op) {
		// Its address is its base plus imm (displaceAddresses).
		return e.lowerDisplacedMemory(i, r, k, i)
	}
	if r.fl&rfAddress != 0 && (e.tableAddress(i) || !e.m.wide && e.foldsIntoNext(i, r)) {
		// The next record absorbs this address (lowerFoldedMemory).
		a.folded = i
		return nil
	}
	if shape.simple && !e.m.wide {
		return e.lowerSimple(i, r, shape, k)
	}
	if a.folded != noValue && r.a == a.folded {
		return e.lowerFoldedMemory(i, r, k, i)
	}
	if r.fl&rfDeferred != 0 {
		// The branch leaf that tests it emits the compare (branchCompare).
		return nil
	}
	var src [3]int8
	lock := uint64(0)
	ops := [3]uint32{r.a, r.b, r.c}
	for j := 0; j < int(shape.operands); j++ {
		v := ops[j]
		if e.isConst(v) && e.recs[v].fl&rfSymbol == 0 && e.arch.foldable(r, j, e.recs[v].imm) {
			src[j] = noReg
			continue
		}
		bank := bankGP
		if r.fpu&(1<<j) != 0 || e.m.wide && e.valueBits(v) == 64 || j == 1 && (r.op == ir.OpStore32 || r.op == ir.OpStore64) && e.fpStoreValue(r, v) {
			bank = bankFP
		}
		src[j] = e.use(v, bank, &lock)
	}
	for j := 0; j < int(shape.operands); j++ {
		if j > 0 && ops[j] == ops[0] || j > 1 && ops[j] == ops[1] {
			continue
		}
		e.advance(ops[j], a.nu[k+j])
	}
	dst := noReg
	if shape.value {
		bank := bankGP
		if r.fl&rfDefFP != 0 || (r.op == ir.OpLoad32 || r.op == ir.OpLoad64) && e.fpLoad(i, r) {
			bank = bankFP
		}
		dst = e.def(i, bank, e.narrowAvoid(i, r, src))
	}
	if err := e.arch.lower(e, r, dst, src); err != nil {
		return err
	}
	if r.op == ir.OpFCompare && a.out == &a.main {
		a.fcmp, a.fcmpBlock, a.fcmpAt = int32(i), a.block, int32(len(a.main))
	}
	if r.op == ir.OpCompare && a.out == &a.main {
		e.noteCompare(i, r, dst, src)
		if r.bits == 64 && e.optimizeARM64() {
			e.arm64CompareValue(i, r, k)
		}
	}
	// Expansions may use the scratch registers; the report says so.
	a.flags = true
	a.used |= regBit(e.m.transit) | regBit(e.m.cycle)
	if shape.fpUse != 0 || shape.defFP {
		a.used |= regBit(e.m.scratchFP)
	}
	if shape.value {
		e.defined(i)
	}
	return nil
}

// narrowAvoid is the register that vector record i (r), with operands in
// src, should not take while another is free: on arm64 a narrow writes its
// low half first, so a destination holding its second operand would go
// through V31 and a MOV.
func (e *baselineEngine) narrowAvoid(i uint32, r *bRec, src [3]int8) uint64 {
	if e.archID != archARM64 || r.op != bOpVBinary || ir.Opcode(r.x) != ir.OpVNarrowSigned && ir.Opcode(r.x) != ir.OpVNarrowUnsigned || src[1] < 0 || src[1] == src[0] {
		return 0
	}
	if e.alloc.free&^regBit(src[1])&^e.vectorLock(i)&bankMask(bankFP) == 0 {
		return 0
	}
	return regBit(src[1])
}

// fpMemoryAccess reports whether r is a 32- or 64-bit access in native
// byte order that may move its data through an FP register.
func (e *baselineEngine) fpMemoryAccess(r *bRec) bool {
	switch r.op {
	case ir.OpLoad32, ir.OpLoad64, ir.OpStore32, ir.OpStore64:
		return e.m.fpMemory && ir.ByteOrder(r.ord) != ir.ByteOrderBigEndian
	}
	return false
}

// fpLoad reports whether load i defines its value in the FP bank: its
// first use reads it there, or sets a part pinned to an FP register.
func (e *baselineEngine) fpLoad(i uint32, r *bRec) bool {
	if r.op != ir.OpLoad32 && r.op != ir.OpLoad64 || !e.fpMemoryAccess(r) {
		return false
	}
	a := &e.alloc
	if a.vs[i].fl&vfFPUse != 0 {
		return true
	}
	next := a.vs[i].next
	if blk := &e.blocks[a.block]; blk.vars && next < blk.end {
		if u := &e.recs[next]; u.op == ir.OpSet && u.a == i {
			pin := e.pinAt(e.vars[u.x].part+int32(u.imm), a.block)
			return pin >= 0 && regBank(pin) == bankFP
		}
	}
	return false
}

// fpStoreValue reports whether store r takes its value v from the FP
// register that holds it.
func (e *baselineEngine) fpStoreValue(r *bRec, v uint32) bool {
	if r.op != ir.OpStore32 && r.op != ir.OpStore64 || !e.fpMemoryAccess(r) {
		return false
	}
	reg := e.alloc.vs[v].reg
	return reg >= 0 && regBank(reg) == bankFP
}

// copyValue lowers a copy (a resolved OpGet or repeated label parameter
// read): the copy takes over the source's register when the source dies.
func (e *baselineEngine) copyValue(i uint32, r *bRec, k int) {
	a := &e.alloc
	v := r.a
	next := a.nu[k]
	s := &a.vs[v]
	switch {
	case e.fixedValue(v):
		// The copy is the constant.
		*r = e.recs[v]
	case s.reg >= 0 && next == noValue && a.regVal[s.reg] == v:
		reg := s.reg
		e.release(v)
		a.regVal[reg], a.vs[i].reg = i, reg
		a.free &^= regBit(reg)
		e.defined(i)
		return
	case s.reg >= 0:
		dst := e.def(i, regBank(s.reg), regBit(s.reg))
		e.put(bPhys{k: pkMove, w: e.valueBits(v), a: dst, b: s.reg})
		e.advance(v, next)
		e.defined(i)
		return
	default:
		bank := bankGP
		if a.vs[i].fl&vfFPUse != 0 || e.m.wide && r.bits == 64 || r.bits == 128 {
			bank = bankFP
		}
		dst := e.def(i, bank, 0)
		e.load(dst, v)
		e.advance(v, next)
		e.defined(i)
		return
	}
	e.advance(v, next)
}

// setVar lowers OpSet: a pinned part moves the value into its register,
// and another part records the value as its dirty content. With skipInit a
// pinned Set nothing reads moves nothing (deadPinnedSets); without it a
// declaration with a constant initial value stores it to the part's home at
// once (Func.SkipDeadVarInitializers). Another initial value is the content
// of the register that holds it.
func (e *baselineEngine) setVar(i uint32, r *bRec, k int) {
	a := &e.alloc
	p := e.vars[r.x].part + int32(r.imm)
	v := r.a
	next := a.nu[k]
	if pr := e.pinAt(p, a.block); pr >= 0 {
		if e.skipInit && e.deadSet(i) {
			e.advance(v, next)
			return
		}
		if a.vs[v].reg != pr {
			if occ := a.regVal[pr]; occ != noValue {
				if a.vs[occ].next != noValue && a.vstamp[occ] == a.stamp {
					t := e.allocReg(regBank(pr), regBit(pr)|e.vectorLock(occ), -1, false)
					e.put(bPhys{k: pkMove, w: e.valueBits(occ), a: t, b: pr})
					a.regVal[pr] = noValue
					e.bind(occ, t)
				} else {
					e.unbind(pr)
				}
			}
			e.load(pr, v)
		}
		a.used |= regBit(pr)
		e.advance(v, next)
		return
	}
	a.varCur[p], a.varDirty[p] = v, true
	// A value names one part, whose content evicting its register writes
	// back, so a second part set to it writes the first back. A constant
	// needs no register to be stored (moveTo), so it names none, and the
	// Vars that one constant initializes stay dirty side by side.
	if !e.fixedValue(v) {
		if old := a.vs[v].vpart; old >= 0 && old != p && a.varCur[old] == v && a.varDirty[old] {
			// All local Gets already read v, and a return has no successor.
			if e.optimizeARM64() && !e.checkpointOps && !e.hasGoCall && e.blocks[a.block].term == ir.TermReturn &&
				next < e.blocks[a.block].end && e.recs[next].op == ir.OpCallC {
				a.varDirty[old] = false
			} else {
				e.writeBack(old)
			}
		}
		a.vs[v].vpart = p
	}
	if !e.skipInit && e.fixedValue(v) && int32(i) == e.vars[r.x].decl+int32(r.imm) {
		// A constant initial value is in no register: store it now.
		e.declareHome(p)
	}
	e.advance(v, next)
}

// callEffect returns the effect of call record r, checking a custom effect
// against the target's convention as Lower does.
func (e *baselineEngine) callEffect(i uint32, r *bRec) (abi.CallEffect, error) {
	effect, _, err := e.callEffectPlan(i, r)
	return effect, err
}

// callEffectPlan is callEffect, which also returns the effect's plan
// (callPlan) when the effect is the convention's, and nil otherwise.
func (e *baselineEngine) callEffectPlan(i uint32, r *bRec) (abi.CallEffect, *bCallPlan, error) {
	kind, flavor := abi.FunctionCall, abi.C
	switch r.op {
	case ir.OpSyscall:
		kind = abi.SystemCall
	case ir.OpCallGo:
		flavor = abi.Go
	}
	floats := e.callFloats(r)
	multi := e.multiCall(i)
	effect, plan, err := e.callPlan(kind, flavor, int(r.n)-1, floats)
	if multi != nil && err == nil {
		effect, err = e.multiCallEffect(r, kind, flavor, floats, multi)
		plan = nil
	}
	if err == nil && e.regionEntry() != 0 && kind == abi.FunctionCall {
		effect, err = e.ebpfRegionCall(r, effect)
		plan = nil
	}
	if err != nil {
		return effect, nil, err
	}
	if r.fl&rfEffect == 0 {
		return effect, plan, nil
	}
	custom := &e.effects[r.imm]
	mismatch := kind != abi.FunctionCall || custom.Kind != abi.FunctionCall || custom.ABI != flavor ||
		custom.Architecture != effect.Architecture || resultWordRegister(custom) != resultWordRegister(&effect) ||
		multi != nil && !slices.Equal(custom.ResultRegisters, effect.ResultRegisters) ||
		custom.NumberRegister != "" || custom.RequiresCallStack != effect.RequiresCallStack ||
		custom.StackAlignment != effect.StackAlignment || len(custom.ArgumentRegisters) != len(effect.ArgumentRegisters)
	if !mismatch {
		for i, name := range custom.ArgumentRegisters {
			mismatch = mismatch || name != effect.ArgumentRegisters[i]
		}
		for _, name := range custom.ClobberedRegisters {
			if _, ok := e.arch.register(name); !ok {
				mismatch = true
			}
		}
		// The FP result register is an FP clobber.
		if multi != nil {
			mismatch = mismatch || !resultsClobbered(custom, multi.Results)
		} else {
			mismatch = mismatch || !resultClobbered(custom, floats.ResultBits() != 0)
		}
	}
	if mismatch {
		return effect, nil, callEffectMismatch(newMachineTarget(e.options))
	}
	// Allocation keeps the conservative clobbers and adds the custom
	// effect's (customClobbers); the report uses both.
	for _, name := range custom.ClobberedRegisters {
		if reg, ok := e.arch.register(name); ok {
			e.alloc.callers |= regBit(reg)
		}
	}
	return effect, plan, nil
}

// customClobbers returns the registers call record r's custom effect
// clobbers, none without one: a callee may overwrite a callee-saved
// register its effect lists, so no value may live there across the call.
func (e *baselineEngine) customClobbers(r *bRec) uint64 {
	if r.fl&rfEffect == 0 || r.op == ir.OpSyscall {
		return 0
	}
	custom := &e.effects[r.imm]
	clobber := uint64(0)
	for _, list := range [2][]string{custom.ClobberedRegisters, custom.ClobberedFPRegisters} {
		for _, name := range list {
			if reg, ok := e.arch.register(name); ok {
				clobber |= regBit(reg)
			}
		}
	}
	return clobber
}

// pinnedAround stores (pkSpill) or reloads (pkReload) each register in regs
// at the home of the first Var part pinned to it: parts that share a
// register (pinPart) are live in different blocks.
func (e *baselineEngine) pinnedAround(k uint8, regs uint64) {
	a := &e.alloc
	for p := range e.partVar {
		if regs == 0 {
			return
		}
		if r := a.pinReg[p]; r >= 0 && regs&regBit(r) != 0 {
			e.put(bPhys{k: k, a: r, imm: uint64(e.varHomeOf(int32(p)))})
			regs &^= regBit(r)
		}
	}
}

// call lowers an outbound call or system call.
func (e *baselineEngine) call(i uint32, r *bRec) error {
	a := &e.alloc
	if e.options.Stack != abi.StackPlatform {
		return ErrStackRequired
	}
	effect, plan, err := e.callEffectPlan(i, r)
	if err != nil {
		return err
	}
	multi := e.multiCall(i)
	// A Go-managed C call goes through a Go gateway, which takes the
	// target as its first argument; with float passing, after the adapter
	// (baselineFloatBridge).
	floats := e.callFloats(r)
	bridge, first := e.options.ManagedCalls && r.op == ir.OpCallC, 1
	adapter := -1
	if bridge {
		if multi != nil {
			return limitf("a 128-bit C call result (two result words) in a Go-managed function, whose C calls go through a gateway that returns one word")
		}
		if effect, err = e.bridgeEffect(r); err != nil {
			return err
		}
		plan, first = nil, 0
		if floats != 0 {
			if effect, adapter, err = e.floatBridge(r); err != nil {
				return err
			}
			first, floats = 1, 0
		}
	}
	clobber := e.customClobbers(r)
	if plan != nil {
		clobber |= plan.clobbers
	} else {
		for _, list := range [2][]string{effect.ClobberedRegisters, effect.ClobberedFPRegisters} {
			for _, name := range list {
				if reg, ok := e.arch.register(name); ok {
					clobber |= regBit(reg)
				}
			}
		}
	}
	a.callers |= clobber
	args := e.args[r.x : r.x+uint32(r.n)]
	dsts := [24]int8{}
	if r.op == ir.OpSyscall {
		reg, ok := e.arch.register(effect.NumberRegister)
		if !ok {
			return ErrBackendLimit
		}
		dsts[0] = reg
	} else {
		dsts[0] = e.m.callTarget
	}
	registers := effect.ArgumentRegisters
	adapterReg := noReg
	if adapter >= 0 {
		// The adapter takes the gateway's first argument register; the
		// target and the arguments follow.
		reg, ok := e.arch.register(registers[0])
		if !ok {
			return ErrBackendLimit
		}
		adapterReg, registers, first = reg, registers[1:], 0
	}
	if len(registers)+1 > len(dsts) || len(registers)+first != len(args) {
		return ErrBackendLimit
	}
	if plan != nil && plan.argsOK && adapter < 0 {
		copy(dsts[first:], plan.args[:len(registers)])
	} else {
		for k, name := range registers {
			reg, ok := e.arch.register(name)
			if !ok {
				return ErrBackendLimit
			}
			dsts[k+first] = reg
		}
	}
	liveAfter := func(v uint32) bool {
		for j, x := range args {
			if x == v {
				return a.argNu[int(r.x)+j] != noValue
			}
		}
		return a.vs[v].next != noValue
	}
	// Argument registers the call preserves are still overwritten when they
	// receive another value (amd64 system calls).
	over := clobber
	for k, v := range args {
		if r := dsts[k]; a.regVal[r] != v {
			over |= regBit(r)
		}
	}
	if adapterReg >= 0 {
		over |= regBit(adapterReg)
	}
	// No register keeps all of a vector's 128 bits across a call (arm64's
	// callee-saved V8-V15 keep their low 64), so vectors live after it
	// wait in memory.
	if e.nativeVectors {
		for m := ^a.free & e.m.allocatable & bankMask(bankFP); m != 0; m &= m - 1 {
			reg := int8(trailingZeros(m))
			if v := a.regVal[reg]; v != noValue && liveAfter(v) && e.isVector(v) {
				e.evict(reg)
			}
		}
	}
	// Values live after the call leave the clobbered registers: to a free
	// callee-saved register, or to memory.
	for m := ^a.free & e.m.allocatable & over; m != 0; m &= m - 1 {
		reg := int8(trailingZeros(m))
		v := a.regVal[reg]
		if v == noValue || !liveAfter(v) {
			continue
		}
		if t := a.free & e.m.allocatable &^ over &^ a.pinned & bankMask(regBank(reg)); t != 0 {
			to := int8(trailingZeros(t))
			e.put(bPhys{k: pkMove, a: to, b: reg})
			a.regVal[reg] = noValue
			// A register pinned to a Var is not scratch, even once the
			// value it held has moved.
			a.free |= regBit(reg) &^ a.pinned
			e.bind(v, to)
			continue
		}
		e.evict(reg)
	}
	// Pinned Vars in registers the call writes wait in their homes
	// (coldCalls).
	pinned := uint64(0)
	if a.pinAround {
		pinned = a.pinned & over & uint64(r.c) // markLiveCallPins
		e.pinnedAround(pkSpill, pinned)
	}
	direct := uint64(0)
	if !bridge && r.op == ir.OpCallC {
		direct = e.directSymbol(args[0])
	}
	for k, v := range args {
		if k == 0 && direct != 0 {
			continue
		}
		if floats != 0 {
			e.addFloatMove(int16(dsts[k]), v, e.floatMoveFlags(dsts[k], v, true))
		} else {
			e.addMove(int16(dsts[k]), v)
		}
		a.used |= regBit(dsts[k])
	}
	e.resolveMoves()
	if adapterReg >= 0 {
		e.put(bPhys{k: pkSymbol, w: 64, a: adapterReg, imm: uint64(adapter)})
		a.used |= regBit(adapterReg)
	}
	e.extendSignedArguments(i, args, dsts[:len(args)])
	e.fixCallArguments(r, args, dsts[:len(args)])
	if r.op == ir.OpSyscall {
		e.put(bPhys{k: pkSyscall})
	} else if area, ok := e.areaBridges[i]; bridge && ok {
		// The gateway's arguments, the callee first, become the call
		// record; the area bridge takes the region and the layout.
		callee, words := dsts[0], dsts[1:len(args)]
		if adapterReg >= 0 {
			callee, words = adapterReg, dsts[:len(args)]
		}
		e.areaBridgeCall(effect, callee, words, area)
	} else if bridge {
		n := int(r.n) - 1
		if adapter >= 0 {
			n++
		}
		if err := e.loadBridge(n); err != nil {
			return err
		}
		e.put(bPhys{k: pkCall, sub: uint8(ir.OpCallGo)})
	} else {
		e.put(bPhys{k: pkCall, sub: uint8(r.op), w: uint8(floats.arguments()), imm: direct})
	}
	// A system call pushes nothing and keeps the link register, so it needs
	// no call frame.
	a.hasCall = a.hasCall || r.op != ir.OpSyscall
	a.flags = true
	a.used |= clobber
	for m := over & e.m.allocatable; m != 0; m &= m - 1 {
		reg := int8(trailingZeros(m))
		if a.regVal[reg] != noValue {
			e.unbind(reg)
		}
	}
	e.pinnedAround(pkReload, pinned)
	if a.vpinned != 0 {
		e.afterCall(i, over)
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
	if multi != nil {
		return e.bindCallResults(i, r, &effect, multi)
	}
	if a.vs[i].next != noValue {
		res, ok := e.arch.register(resultRegister(&effect))
		if !ok {
			return ErrBackendLimit
		}
		if floats.ResultBits() != 0 {
			e.floatResult(i, r, res)
			return nil
		}
		e.bind(i, res)
		if r.bits < 64 && !e.lowBitsOnly(i) && !e.zeroExtendedCall(r, bridge) {
			// Integer call and syscall results carry only their declared low bits.
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: r.bits, a: res, b: res, d: 64})
		}
		e.defined(i)
	}
	return nil
}

// entryExtended reports whether narrow integer parameters arrive
// zero-extended (Func.ZeroExtendedNarrow), so entry need not extend them.
// riscv64 and loong64 extend them anyway: a tail call, which carries no
// CallEffect, passes 32-bit arguments sign-extended by the C rule.
func (e *baselineEngine) entryExtended() bool {
	return e.options.ZeroExtendedNarrow && e.target.architecture != "riscv64" && e.target.architecture != "loong64"
}

// zeroExtendedCall reports whether call record r's CallEffect says its
// callee takes and returns narrow integers zero-extended
// (CallEffect.ZeroExtendedNarrow). A Go-managed bridge returns through Go
// code, so its result is extended as usual.
func (e *baselineEngine) zeroExtendedCall(r *bRec, bridge bool) bool {
	return r.op == ir.OpCallC && !bridge && r.fl&rfEffect != 0 && e.effects[r.imm].ZeroExtendedNarrow
}

// bSignedCall marks the arguments of C call record rec that lowering
// sign-extends (signedCallArguments): bit n for argument n+1 of the record.
type bSignedCall struct {
	rec, args uint32
}

// signedArguments returns the arguments of call record i that lowering
// sign-extends, as signedCallArguments marks them.
func (e *baselineEngine) signedArguments(i uint32) uint32 {
	k, ok := slices.BinarySearchFunc(e.signedCalls, i, func(c bSignedCall, i uint32) int { return cmp.Compare(c.rec, i) })
	if !ok {
		return 0
	}
	return e.signedCalls[k].args
}

// extendSignedArguments sign-extends, in its argument register dsts[k], each
// argument args[k] (k ≥ 1) of call record i that signedArguments marks.
func (e *baselineEngine) extendSignedArguments(i uint32, args []uint32, dsts []int8) {
	mask := e.signedArguments(i)
	for k := 1; mask != 0 && k < len(args); k++ {
		if mask&1 != 0 {
			if bits := e.valueBits(args[k]); bits < 64 && dsts[k] < fpBase {
				e.put(bPhys{k: pkOp, sub: uint8(ir.OpSignExtend), w: 64, a: dsts[k], b: dsts[k], imm: uint64(bits)})
			}
		}
		mask >>= 1
	}
}

// signExtendResult sign-extends a C entry's narrow result in reg as its
// psABI has the callee do (entryResultExtension) before it returns.
func (e *baselineEngine) signExtendResult(reg int8) {
	w := uint8(64)
	if e.target.architecture == "386" {
		w = 32
	}
	if bits := entryResultExtension(e.options, e.target.architecture, w); bits != 0 {
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpSignExtend), w: w, a: reg, b: reg, imm: uint64(bits)})
		e.alloc.used |= regBit(reg)
	}
}

// lowBitsOnly reports whether every use of 32-bit call result i, on arm64
// or amd64, reads only its low 32 bits, so it need not be zero-extended:
// 32-bit register-form arithmetic and logic, whose results are
// zero-extended again, and native-order stores of at most 32 bits, all in
// its block. Any other use, a constant operand (immediate forms), an
// address fold or a flags-only use keeps the extension: the engine
// otherwise reads narrow values as zero-extended registers.
func (e *baselineEngine) lowBitsOnly(i uint32) bool {
	if e.recs[i].bits != 32 || e.archID != archARM64 && e.archID != archAMD64 || e.options.Harden {
		return false
	}
	a := &e.alloc
	blk := &e.blocks[a.block]
	for p := a.vs[i].next; p != noValue; {
		if p >= blk.end {
			// The value ends the block as an operand of word leaves, with a
			// 32-bit compare, or as the content of Vars that markLowVars
			// found low-only. A later block or a live out value, an edge
			// argument or a result keeps it.
			if p != blk.end || a.liveOutHas(i) || blk.term != ir.TermBranch && blk.term != ir.TermJump {
				return false
			}
			if blk.term == ir.TermBranch {
				return e.leavesLowOnly(blk, i) && e.endPartsLow(a.block, i)
			}
			for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
				if v == i {
					return false
				}
			}
			return e.endPartsLow(a.block, i)
		}
		u := &e.recs[p]
		k := 3 * int(p-blk.first)
		if u.fl&(rfFlagOnly|rfDeferred) != 0 || u.fl&rfAddress != 0 && !displaceable(u.op) {
			return false
		}
		switch u.op {
		case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpCompare:
			if !e.lowUser(u, 0) {
				return false
			}
			if u.a == i {
				p = a.nu[k]
			} else {
				p = a.nu[k+1]
			}
		case ir.OpSignExtend, ir.OpCastUnsigned, ir.OpShiftLeft:
			if u.a != i || !e.lowUser(u, 0) {
				return false
			}
			p = a.nu[k]
		case ir.OpStore8, ir.OpStore16, ir.OpStore32:
			if u.a == i || u.b != i || !e.lowUser(u, 1) {
				return false
			}
			p = a.nu[k+1]
		case bOpInsert:
			if u.a == i && !e.lowUser(u, 0) || u.b == i && !e.lowUser(u, 1) {
				return false
			}
			if u.a == i {
				p = a.nu[k]
			} else {
				p = a.nu[k+1]
			}
		case ir.OpSet:
			// The Var's content is read only through its low bits
			// (markLowVars).
			if u.a != i || int(u.x) >= len(e.alloc.lowVar) || !e.alloc.lowVar[u.x] {
				return false
			}
			p = a.nu[k]
		default:
			return false
		}
	}
	return true
}

// endPartsLow reports whether every Var part that leaves block b holding
// value i belongs to a Var that markLowVars found low-only.
func (e *baselineEngine) endPartsLow(b int32, i uint32) bool {
	a := &e.alloc
	ok := true
	e.forEachEndPart(b, func(p int32) {
		if a.pstamp[p] == a.stamp && a.endCur[p] == i && e.partLiveOut(b, p) {
			if v := e.partVar[p]; int(v) >= len(a.lowVar) || !a.lowVar[v] {
				ok = false
			}
		}
	})
	return ok
}

// lowUser reports whether record u, on arm64 or amd64, reads operand slot
// of a 32-bit value only through its low 32 bits, and handles any value in
// the upper half: 32-bit register-form arithmetic and logic with no
// constant operand, a 32-bit compare, a left shift, narrowings and sign
// extensions of at most 32 bits, and a native-order store of at most 32 bits.
func (e *baselineEngine) lowUser(u *bRec, slot int) bool {
	if u.fl&(rfFlagOnly|rfDeferred) != 0 || u.fl&rfAddress != 0 && !displaceable(u.op) {
		return false
	}
	isConst := func(v uint32) bool { return v < uint32(len(e.recs)) && e.recs[v].op == ir.OpConst }
	switch u.op {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		return u.bits == 32 && !isConst(u.a) && !isConst(u.b)
	case ir.OpCompare:
		return u.bits == 32
	case ir.OpSignExtend:
		return slot == 0 && u.imm <= 32
	case ir.OpCastUnsigned, ir.OpShiftLeft:
		return slot == 0 && u.bits <= 32
	case ir.OpStore8, ir.OpStore16, ir.OpStore32:
		return slot == 1 && u.ord == uint8(ir.ByteOrderNative)
	case bOpInsert:
		// The field's low bits (fieldInsert), and on arm64 the W form's
		// value inserted into.
		return slot == 1 && u.x <= 32 || slot == 0 && u.bits == 32 && e.archID == archARM64
	}
	return false
}

// markLowVars sets a.lowVar for each Var: true when every Get of it feeds
// only lowUser readers, so that a 32-bit value Set into it needs no upper
// half (entry parameters, lowBitsOnly). Any other use of a Get, as a call
// argument, an edge argument, a result, an exported value, a branch leaf or
// the value of another Set, clears it. It reports whether any Var is set.
func (e *baselineEngine) markLowVars() bool {
	a := &e.alloc
	a.lowVar = slices.Grow(a.lowVar[:0], len(e.vars))[:len(e.vars)]
	for v := range e.vars {
		a.lowVar[v] = e.vars[v].bits == 32 && !e.vars[v].immutable
	}
	nrec := uint32(len(e.recs))
	bad := func(v uint32) {
		if v < nrec && e.recs[v].op == ir.OpGet {
			a.lowVar[e.recs[v].x] = false
		}
	}
	for b := range e.blocks {
		blk := &e.blocks[b]
		for i := blk.first; i < blk.end; i++ {
			r := &e.recs[i]
			shape := &baselineShapes[r.op]
			ops := [3]uint32{r.a, r.b, r.c}
			for k := 0; k < int(shape.operands) && k < 3; k++ {
				if v := ops[k]; v < nrec && e.recs[v].op == ir.OpGet && !e.lowUser(r, k) {
					bad(v)
				}
			}
			if shape.call {
				for _, v := range e.args[r.x : r.x+uint32(r.n)] {
					bad(v)
				}
			}
		}
		for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			bad(v)
		}
		for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
			bad(v)
		}
		if blk.term != ir.TermBranch && blk.term != ir.TermJump {
			bad(blk.result)
			for _, v := range e.args[blk.resStart : blk.resStart+uint32(blk.nRes)] {
				bad(v)
			}
		}
		if blk.term == ir.TermBranch {
			work := append(a.stack[:0], blk.pred)
			for len(work) != 0 {
				p := &e.preds[work[len(work)-1]]
				work = work[:len(work)-1]
				switch p.kind {
				case ir.PredicateCompare:
					bad(p.value)
					bad(p.other)
					bad(p.anchor)
				case ir.PredicateNot:
					work = append(work, p.left)
				default:
					work = append(work, p.right, p.left)
				}
			}
			a.stack = work[:0]
		}
	}
	for i := range e.scopes {
		s := &e.scopes[i]
		for _, v := range e.args[s.exportsStart : s.exportsStart+s.nx] {
			bad(v)
		}
	}
	return slices.Contains(a.lowVar, true)
}

// narrowParam reports whether one of the first records of the entry block
// Sets a 32-bit entry parameter into a Var: a front end that routes its
// parameters through Vars does it first, and the search stops there so that
// other functions pay for a few records only.
func (e *baselineEngine) narrowParam() bool {
	if len(e.params) == 0 || len(e.blocks) == 0 {
		return false
	}
	blk := &e.blocks[0]
	end := min(blk.end, blk.first+uint32(4*len(e.params)+16))
	for i := blk.first; i < end; i++ {
		if r := &e.recs[i]; r.op == ir.OpSet && r.a < uint32(len(e.recs)) && e.recs[r.a].op == ir.OpParam && e.recs[r.a].bits == 32 {
			return true
		}
	}
	return false
}

// terminate lowers the block's terminator and its edges.
func (e *baselineEngine) terminate(b int32) error {
	a := &e.alloc
	blk := &e.blocks[b]
	// Homes that edges may overwrite are vacated before any branch, so
	// every path sees the same locations.
	e.forEachEndPart(b, func(p int32) {
		if a.varDirty[p] && e.partLiveOut(b, p) {
			e.vacate(p)
		}
	})
	switch blk.term {
	case ir.TermTailCall:
		return e.tailCall(b)
	case ir.TermResume:
		return e.resume(blk)
	case ir.TermReturn:
		if blk.result == noValue {
			// A function without a result: nothing goes to the result
			// registers, except on eBPF, whose verifier rejects an exit
			// that leaves R0 unset.
			e.resolveMoves()
			if e.archID == archEBPF {
				e.put(bPhys{k: pkConst, w: 64, a: e.m.results[0]})
			}
		} else if s, ok := e.arch.(baselineStackArch); ok {
			if err := s.returnValue(e, blk); err != nil {
				return err
			}
		} else if parts := e.returnParts(blk); parts != nil {
			if err := e.returnResults(parts); err != nil {
				return err
			}
		} else if f := &e.floatEntry; f.result >= 0 {
			e.addFloatMove(int16(f.result), blk.result, e.floatMoveFlags(f.result, blk.result, false))
			e.resolveMoves()
		} else {
			e.addMove(int16(e.m.results[0]), blk.result)
			e.resolveMoves()
			if e.optimizeARM64() {
				e.arm64ReturnCondition()
			}
			e.signExtendResult(e.m.results[0])
		}
		if a.next >= 0 {
			e.put(bPhys{k: pkJump, imm: uint64(a.epilogue)})
			a.returns++
		} else {
			a.fallRet = true
		}
	case ir.TermJump:
		e.edge(b, blk.to, e.args[blk.argStart:blk.argStart+blk.nArgs])
		e.resolveMoves()
		if blk.to != a.next {
			e.put(bPhys{k: pkJump, imm: uint64(e.blocks[blk.to].label)})
		}
	case ir.TermSwitch:
		e.terminateSwitch(b)
	case ir.TermBranch:
		to, other := blk.to, blk.other
		toArgs := e.args[blk.argStart : blk.argStart+blk.nArgs]
		otherArgs := e.args[blk.argOther : blk.argOther+blk.nOther]
		// Pinned vector constants reloaded on one edge (placeVectorReloads).
		var toReload, otherReload uint16
		if a.vpinned != 0 {
			toReload, otherReload = a.vedge[2*b], a.vedge[2*b+1]
		}
		negate := false
		if to == a.next && other != a.next {
			to, other, toArgs, otherArgs, negate = other, to, otherArgs, toArgs, true
			toReload, otherReload = otherReload, toReload
		}
		out, start, stubStart := a.out, len(*a.out), len(a.stubs)
		// The registers the deferred FP compares read: one copied from the
		// other bank is bound to no value, yet the branch still reads it.
		var deferred uint64
		if e.deferFloat {
			deferred = e.loadDeferred(blk.pred)
		}
		// A hardened bounds check clamps on its success edge's own path.
		clamp := e.clampsIndex(blk)
		// The taken edge: straight to its block, or through a stub that
		// holds its moves.
		e.edge(b, to, toArgs)
		taken := e.blocks[to].label
		if len(a.moves) != 0 && !clamp && toReload&a.vpinned&^a.vvalid == 0 && e.hoistableMoves(deferred, to <= b) {
			// Moves both paths may run go before the branch: no stub.
			e.resolveMoves()
		}
		if len(a.moves) != 0 || clamp && !negate || toReload&a.vpinned&^a.vvalid != 0 {
			stub := e.newLabel()
			main := a.out
			a.out = &a.stubs
			e.put(bPhys{k: pkLabel, imm: uint64(stub)})
			e.reloadEdge(toReload)
			e.resolveMoves()
			if clamp && !negate {
				e.clampIndex(to, blk)
			}
			e.put(bPhys{k: pkJump, d: forwardStub(b, to), imm: uint64(taken)})
			a.out = main
			taken = stub
		}
		fall := e.newLabel()
		if negate {
			e.branch(blk.pred, fall, taken, fall)
		} else {
			e.branch(blk.pred, taken, fall, fall)
		}
		e.put(bPhys{k: pkLabel, imm: uint64(fall)})
		e.edge(b, other, otherArgs)
		e.reloadEdge(otherReload)
		e.resolveMoves()
		if clamp && negate {
			e.clampIndex(other, blk)
		}
		if other != a.next {
			e.put(bPhys{k: pkJump, imm: uint64(e.blocks[other].label)})
		}
		// A branch that tests its registers alone (zeroTestBranch) and
		// moves its values writes no flags on arm64.
		a.flags = a.flags || e.archID != archARM64 || writesFlags((*out)[start:]) || writesFlags(a.stubs[stubStart:])
	}
	return nil
}

// edge queues the moves of the edge from the current block to t, fixing t's
// entry state if this is its first arriving edge.
func (e *baselineEngine) edge(b, t int32, args []uint32) {
	a := &e.alloc
	tb := &e.blocks[t]
	if !tb.fixed {
		e.fixState(t, args)
	}
	for _, en := range a.states[tb.stateStart : tb.stateStart+tb.stateN] {
		switch en.kind {
		case eParam:
			e.addMove(en.loc, args[en.id])
		case eValue:
			e.addMove(en.loc, en.id)
			if s := &a.vs[en.id]; en.stored && s.fl&vfStored == 0 {
				e.addMove(int16(bSlotLoc+e.homeOf(en.id)), en.id)
			}
		case ePart:
			p := int32(en.id)
			if q := e.pinAt(p, b); q >= 0 {
				// A loop pin of b's loop holds it (pinTransfers stores it).
				a.moves = append(a.moves, bMove{dst: en.loc, src: int16(q), value: a.pseudo(p)})
			} else if c := a.varCur[p]; c != noValue {
				e.addMove(en.loc, c)
				if en.stored && a.varDirty[p] {
					// The target expects the home valid too.
					e.addMove(int16(bSlotLoc+e.varHomeOf(p)), c)
				}
			} else {
				src := int16(bSlotLoc + e.varHomeOf(p))
				if src != en.loc {
					a.moves = append(a.moves, bMove{dst: en.loc, src: src, value: a.pseudo(p)})
				}
			}
		}
	}
	// Live-in values the target expects in their homes are stored there
	// unless this path already did.
	if a.words != 0 {
		for _, en := range a.states[tb.stateStart : tb.stateStart+tb.stateN] {
			if en.kind == eValue {
				a.vs[en.id].fl |= vfEntry
			}
		}
		in := a.liveIn[int(t)*a.words : (int(t)+1)*a.words]
		for w, word := range in {
			for word != 0 {
				x := w*64 + bits.TrailingZeros64(word)
				word &= word - 1
				v := a.cross[x]
				s := &a.vs[v]
				if s.fl&vfEntry != 0 {
					s.fl &^= vfEntry
					continue
				}
				if !e.fixedValue(v) && s.fl&vfStored == 0 {
					e.addMove(int16(bSlotLoc+e.homeOf(v)), v)
				}
			}
		}
	}
	if a.nswaps != 0 {
		e.pinTransfers(b, t)
	}
	// Dirty parts the target keeps in their homes are stored.
	e.forEachEndPart(b, func(p int32) {
		if !a.varDirty[p] || !e.partLiveIn(t, p) || !e.partActive(p, tb.first) {
			return
		}
		for _, en := range a.states[tb.stateStart : tb.stateStart+tb.stateN] {
			if en.kind == ePart && int32(en.id) == p {
				return
			}
		}
		e.addMove(int16(bSlotLoc+e.varHomeOf(p)), a.varCur[p])
	})
}

// branch emits predicate p: control goes to label t when it holds and to f
// otherwise; next is the label that follows the code.
func (e *baselineEngine) branch(p int32, t, f, next int32) {
	n := &e.preds[p]
	switch n.kind {
	case ir.PredicateNot:
		e.branch(n.left, f, t, next)
	case ir.PredicateAnd:
		mid := e.newLabel()
		e.branch(n.left, mid, f, mid)
		e.put(bPhys{k: pkLabel, imm: uint64(mid)})
		e.branch(n.right, t, f, next)
	case ir.PredicateOr:
		mid := e.newLabel()
		e.branch(n.left, t, mid, mid)
		e.put(bPhys{k: pkLabel, imm: uint64(mid)})
		e.branch(n.right, t, f, next)
	default:
		e.branchCompare(n, t, f, next)
	}
}

// branchCompare emits comparison leaf n of a predicate, as branch does.
func (e *baselineEngine) branchCompare(n *bPred, t, f, next int32) {
	// The compare records carry the operand width and the condition
	// for targets that compare 64-bit values as pairs.
	w, cond := e.valueBits(n.value), n.cond
	e.branches = true
	if n.word {
		e.branchWord(n, t, f, next)
		return
	}
	if n.signBits != 0 {
		left := e.predicateOperand(n.value, e.m.transit)
		e.zeroJumpIf(cond, n.signBits, left, bNarrowSignBranch, t, f, next)
		return
	}
	if n.bit != 0 {
		left := e.predicateOperand(n.value, e.m.transit)
		e.bitJumpIf(cond, n.bit-1, left, t, f, next)
		return
	}
	if n.flagOnly {
		e.overflowBranch(n, t, f, next)
		return
	}
	if n.value < e.alloc.nrec && e.recs[n.value].fl&rfDeferred != 0 {
		r := &e.recs[n.value]
		c := e.arch.(baselineDeferredCompare).flagsCompare(e, r, int8(uint8(r.x)), int8(uint8(r.x>>8)))
		if n.cond == ir.BranchEqual {
			c ^= 1
		}
		e.jumpIf(c, t, f, next)
		return
	}
	if c, ok := e.fusedFloatBranch(n); ok {
		e.jumpIf(c, t, f, next)
		return
	}
	if e.compactZeroBranch(n) {
		left := e.predicateOperand(n.value, e.m.transit)
		e.zeroJumpIf(n.cond, w, left, bZeroBranch, t, f, next)
		return
	}
	if c, ok := e.fusedCompareBranch(n); ok {
		e.jumpIf(c, t, f, next)
		return
	}
	if d := e.zeroTestBranch(n); d != 0 {
		// A literal zero test needs no scratch register or comparison.
		if d == bZeroBranch && e.optimizeARM64() && e.isConst(n.value) && e.recs[n.value].fl&rfSymbol == 0 {
			dest := f
			if (e.recs[n.value].imm == 0) == (n.cond == ir.BranchEqual) {
				dest = t
			}
			if dest != next {
				e.put(bPhys{k: pkJump, imm: uint64(dest)})
			}
			return
		}
		left := e.predicateOperand(n.value, e.m.transit)
		e.zeroJumpIf(n.cond, w, left, d, t, f, next)
		return
	}
	if e.options.Harden && !n.withValue && n.imm != 0 {
		e.compareBlinded(n, w, cond)
		e.jumpIf(cond, t, f, next)
		return
	}
	left := e.predicateOperand(n.value, e.narrowScratch(n.value, e.m.transit))
	if n.withValue && e.isConst(n.other) && e.recs[n.other].fl&rfSymbol == 0 && (e.recs[n.other].imm <= 4095 || !e.options.Harden && arm64ShiftedCompare(e.target.architecture, int64(e.recs[n.other].imm)) ||
		// A 64-bit constant of -4095 to -1 is the immediate a CMN takes.
		!e.options.Harden && e.recs[n.other].bits == 64 && int64(e.recs[n.other].imm) >= -4095 && int64(e.recs[n.other].imm) < 0 ||
		// eBPF's jumps take a non-negative 32-bit immediate (the encoder's
		// CompareImmediate), compared with the register image as the
		// constant's register would be.
		!e.options.Harden && e.archID == archEBPF && e.recs[n.other].imm <= 0x7fffffff) {
		// A small constant operand compares as an immediate.
		e.put(bPhys{k: pkCmpImm, sub: uint8(cond), w: w, b: left, imm: e.recs[n.other].imm})
	} else if n.withValue {
		right := e.predicateOperand(n.other, e.narrowScratch(n.other, e.m.cycle))
		e.put(bPhys{k: pkCmp, sub: uint8(cond), w: w, b: left, c: right})
		if w == 64 && e.optimizeARM64() {
			e.arm64BranchShift(n)
		}
	} else if n.imm >= -4095 && n.imm <= 4095 || !e.options.Harden && arm64ShiftedCompare(e.target.architecture, n.imm) ||
		// eBPF's encoder compares any constant (CompareImmediate): a
		// 32-bit one in the jump, others through R9, as pkConst would.
		e.archID == archEBPF {
		e.put(bPhys{k: pkCmpImm, sub: uint8(cond), w: w, b: left, imm: uint64(n.imm)})
	} else {
		// On 386 a constant reaches an XMM register through EAX, which
		// may hold left (narrowScratch): a narrow comparison takes the
		// constant in ECX.
		c := e.narrowScratch(n.value, e.m.cycle)
		e.put(bPhys{k: pkConst, a: c, imm: uint64(n.imm)})
		e.put(bPhys{k: pkCmp, sub: uint8(cond), w: w, b: left, c: c})
	}
	e.jumpIf(cond, t, f, next)
}

// compareImmediate lowers OpCompare record r whose constant operand the
// target folds (foldable): a compare of src with the constant at r's width,
// a word compare at 32 bits, then pkSetCond into dst. The flags are those a
// register compare sets, so the compare stays a flag source (noteCompare).
func (e *baselineEngine) compareImmediate(r *bRec, dst, src int8) {
	imm := e.recs[r.b].imm
	p := bPhys{k: pkCmpImm, sub: uint8(r.imm), w: r.bits, b: src, imm: imm}
	if r.bits == 32 {
		p.d, p.imm = bWordCompare, uint64(int64(int32(imm)))
	}
	e.put(p)
	e.put(bPhys{k: pkSetCond, sub: uint8(r.imm), a: dst})
}

// bWordCompare in the d of a pkCmp or pkCmpImm makes it compare the
// registers' low 32 bits as 32-bit values (arm64 CMP W, amd64 CMP r32,
// ppc64le cmpw and cmplw).
const bWordCompare int8 = 1

// branchWord emits word leaf n (wordCompares): a compare of the low 32 bits
// of its registers, then the branch. A zero test or flag reuse would read
// the whole register, so it takes neither.
func (e *baselineEngine) branchWord(n *bPred, t, f, next int32) {
	left := e.predicateOperand(n.value, e.m.transit)
	switch {
	case n.withValue:
		right := e.predicateOperand(n.other, e.m.cycle)
		e.put(bPhys{k: pkCmp, sub: uint8(n.cond), w: 32, d: bWordCompare, b: left, c: right})
	case n.imm >= -4095 && n.imm <= 4095 || e.archID == archAMD64:
		e.put(bPhys{k: pkCmpImm, sub: uint8(n.cond), w: 32, d: bWordCompare, b: left, imm: uint64(n.imm)})
	default:
		e.put(bPhys{k: pkConst, a: e.m.cycle, imm: uint64(n.imm)})
		e.put(bPhys{k: pkCmp, sub: uint8(n.cond), w: 32, d: bWordCompare, b: left, c: e.m.cycle})
	}
	e.jumpIf(n.cond, t, f, next)
}

// jumpIf goes to label t when cond holds after a compare and to f
// otherwise; next is the label that follows the code.
func (e *baselineEngine) jumpIf(cond ir.BranchCondition, t, f, next int32) {
	switch next {
	case f:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), imm: uint64(t)})
	case t:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond ^ 1), imm: uint64(f)})
	default:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), imm: uint64(t)})
		e.put(bPhys{k: pkJump, imm: uint64(f)})
	}
}

// compactZeroBranch reports whether leaf n, a zero test of a decrement by
// one, branches on the register with PreferCompactLoops (arm64 CBZ and
// CBNZ, loong64 BEQZ and BNEZ), as machine.FuseZeroLoops does: the
// decrement then sets no flags.
func (e *baselineEngine) compactZeroBranch(n *bPred) bool {
	if !e.options.PreferCompactLoops || e.archID != archARM64 && e.target.architecture != "loong64" ||
		n.withValue || n.imm != 0 || n.cond != ir.BranchEqual && n.cond != ir.BranchNotEqual || n.value >= e.alloc.nrec {
		return false
	}
	r := &e.recs[n.value]
	return r.op == ir.OpSub && (r.bits == 32 || r.bits == 64) && e.immediateIs(r.b, 1)
}

// The d of a pkJumpIf that tests a register (b, w bits) itself instead of
// the flags: bZeroBranch for BranchEqual or BranchNotEqual against zero
// (CBZ/CBNZ, BEQZ/BNEZ), bSignBranch for BranchLess or BranchGreaterEqual
// against zero, which reads bit 63 of the register image (TBNZ/TBZ), and
// bNarrowSignBranch for a signBits leaf, which reads bit w-1.
const (
	bZeroBranch int8 = 1 + iota
	bSignBranch
	bNarrowSignBranch
	// bBitBranch tests bit a of the register (a bit leaf, bitTests): TBZ
	// for BranchEqual, TBNZ for BranchNotEqual.
	bBitBranch
)

// zeroTestBranch returns the d with which comparison leaf n, a test of a
// value against zero, branches on the register itself on arm64 and
// loong64 (zero tests only), or 0. It runs after flag reuse
// (fusedCompareBranch), which needs no instruction at all. Hardened
// comparisons set their own flags.
func (e *baselineEngine) zeroTestBranch(n *bPred) int8 {
	if e.options.Harden || e.archID != archARM64 && e.target.architecture != "loong64" || n.imm != 0 {
		return 0
	}
	if n.withValue && (!e.isConst(n.other) || e.recs[n.other].fl&rfSymbol != 0 || e.recs[n.other].imm != 0) {
		return 0
	}
	switch n.cond {
	case ir.BranchEqual, ir.BranchNotEqual:
		return bZeroBranch
	case ir.BranchLess, ir.BranchGreaterEqual:
		if e.archID == archARM64 {
			return bSignBranch
		}
	}
	return 0
}

// writesFlags reports whether arm64 records ps may write the flags: only
// labels, jumps, branches on a register, moves, constants, spills and
// reloads certainly do not.
func writesFlags(ps []bPhys) bool {
	for i := range ps {
		switch p := &ps[i]; p.k {
		case pkLabel, pkJump, pkMove, pkConst, pkSpill, pkReload:
		case pkJumpIf, pkJumpIfLong:
			if p.d == 0 {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// zeroJumpIf is jumpIf for a test of register v (w bits) against zero,
// whose records carry d (bZeroBranch or bSignBranch).
func (e *baselineEngine) zeroJumpIf(cond ir.BranchCondition, w uint8, v, d int8, t, f, next int32) {
	switch next {
	case f:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), w: w, b: v, d: d, imm: uint64(t)})
	case t:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond ^ 1), w: w, b: v, d: d, imm: uint64(f)})
	default:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), w: w, b: v, d: d, imm: uint64(t)})
		e.put(bPhys{k: pkJump, imm: uint64(f)})
	}
}

// bitJumpIf is jumpIf for a test of bit bit of register v, whose records
// carry d bBitBranch and the bit in a.
func (e *baselineEngine) bitJumpIf(cond ir.BranchCondition, bit uint8, v int8, t, f, next int32) {
	switch next {
	case f:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), a: int8(bit), b: v, d: bBitBranch, imm: uint64(t)})
	case t:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond ^ 1), a: int8(bit), b: v, d: bBitBranch, imm: uint64(f)})
	default:
		e.put(bPhys{k: pkJumpIf, sub: uint8(cond), a: int8(bit), b: v, d: bBitBranch, imm: uint64(t)})
		e.put(bPhys{k: pkJump, imm: uint64(f)})
	}
}

// fusedFloatBranch returns the condition that decides predicate leaf n
// directly from the flags of the OpFCompare it tests, when that compare's
// code is the last flag-setting code in the block.
func (e *baselineEngine) fusedFloatBranch(n *bPred) (ir.BranchCondition, bool) {
	a := &e.alloc
	if e.options.Harden || n.withValue || n.imm != 0 || n.cond != ir.BranchNotEqual && n.cond != ir.BranchEqual ||
		a.fcmp < 0 || n.value != uint32(a.fcmp) || a.fcmpBlock != a.block || a.out != &a.main {
		return 0, false
	}
	fb, ok := e.arch.(baselineFloatBrancher)
	if !ok {
		return 0, false
	}
	c, ok := fb.floatBranch(e, &e.recs[n.value], a.main[a.fcmpAt:])
	if !ok {
		return 0, false
	}
	if n.cond == ir.BranchEqual {
		c ^= 1
	}
	return c, true
}

// maxDeferred bounds the deferred compares of one branch.
const maxDeferred = 4

// deferCompares marks rfDeferred the FP compares of block b that one leaf
// of its branch tests against zero, which no edge passes and no later
// block reads, and gives their operands uses at the terminator. The
// backward pass keeps the mark where that leaf is the compare's only use;
// the leaf then emits the compare (loadDeferred, branchCompare). The
// operands' registers are locked together until the branch, so at most
// pinFree of them need one: pinning leaves that many unpinned.
func (e *baselineEngine) deferCompares(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	d := e.arch.(baselineDeferredCompare)
	n := 0
	var held [pinFree]uint32 // operands that need a register
	nheld := 0
	work := append(a.stack[:0], blk.pred)
	for len(work) != 0 && n < maxDeferred {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
		case ir.PredicateNot:
			work = append(work, p.left)
			continue
		default:
			work = append(work, p.right, p.left)
			continue
		}
		v := p.value
		// A bit, sign or word test reads v's register (branchCompare).
		if p.withValue || p.imm != 0 || p.bit != 0 || p.signBits != 0 || p.word || p.flagOnly || p.cond != ir.BranchNotEqual && p.cond != ir.BranchEqual || v < blk.first || v >= blk.end {
			continue
		}
		r := &e.recs[v]
		if r.op != ir.OpFCompare || r.fl&rfDeferred != 0 || !d.deferrable(r) || a.liveOutHas(v) ||
			slices.Contains(e.args[blk.argStart:blk.argStart+blk.nArgs], v) || slices.Contains(e.args[blk.argOther:blk.argOther+blk.nOther], v) {
			continue
		}
		uses := 0
		e.predicateUses(blk.pred, func(x uint32) error {
			if x == v {
				uses++
			}
			return nil
		})
		if uses != 1 {
			continue
		}
		need := nheld
		for _, x := range [2]uint32{r.a, r.b} {
			if e.pinnedConst(x) < 0 && !slices.Contains(held[:need], x) {
				if need == len(held) {
					need = -1
					break
				}
				held[need] = x
				need++
			}
		}
		if need < 0 {
			continue
		}
		nheld = need
		r.fl |= rfDeferred
		n++
		for _, x := range [2]uint32{r.a, r.b} {
			e.touch(x, blk.end)
			a.vs[x].fl |= vfFPUse
		}
	}
	a.stack = work[:0]
}

// loadDeferred puts the operands of the deferred compares that predicate
// root tests in FP registers, under one lock, before the edges are planned;
// each compare's x records them for branchCompare. It returns the lock: a
// register copied from the other bank holds no bound value.
func (e *baselineEngine) loadDeferred(root int32) uint64 {
	a := &e.alloc
	lock := uint64(0)
	work := append(a.stack[:0], root)
	for len(work) != 0 {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
			if v := p.value; v < a.nrec && e.recs[v].fl&rfDeferred != 0 {
				r := &e.recs[v]
				x := e.use(r.a, bankFP, &lock)
				y := e.use(r.b, bankFP, &lock)
				r.x = uint32(uint8(x)) | uint32(uint8(y))<<8
			}
		case ir.PredicateNot:
			work = append(work, p.left)
		default:
			work = append(work, p.right, p.left)
		}
	}
	a.stack = work[:0]
	return lock
}

// predicateOperand returns a general register holding v without changing
// the allocation: v's register, or scratch loaded from v's location. A wide
// model's comparisons read either bank.
func (e *baselineEngine) predicateOperand(v uint32, scratch int8) int8 {
	s := &e.alloc.vs[v]
	if s.reg >= 0 && (regBank(s.reg) == bankGP || e.m.wide) {
		return s.reg
	}
	e.load(scratch, v)
	return scratch
}

// narrowScratch is the register branchCompare loads predicate operand v
// into when v is not in a register: scratch, or on a wide target (386)
// its general counterpart for a value of at most 32 bits, which the
// comparison reads in a general register anyway. A reload or constant
// there is one move, not a load into an XMM register and a MOVD out.
func (e *baselineEngine) narrowScratch(v uint32, scratch int8) int8 {
	if !e.m.wide || e.valueBits(v) > 32 {
		return scratch
	}
	if scratch == e.m.transit {
		return e.m.transitGP
	}
	return e.m.cycleGP
}

func trailingZeros(m uint64) int { return bits.TrailingZeros64(m) }

// lowerSimple lowers a live integer operation with one or two general
// operands (shape.simple): lowerRecord's path with its common cases inline.
func (e *baselineEngine) lowerSimple(i uint32, r *bRec, shape *opShape, k int) error {
	a := &e.alloc
	var src [3]int8
	lock := uint64(0)
	va, vb := r.a, r.b
	// Operand A is never folded.
	if s := &a.vs[va]; s.reg >= 0 && s.reg < fpBase {
		src[0], lock = s.reg, regBit(s.reg)
	} else {
		src[0] = e.use(va, bankGP, &lock)
	}
	two := shape.operands == 2
	if two {
		if vb < a.nrec && e.recs[vb].op == ir.OpConst && e.recs[vb].fl&rfSymbol == 0 && e.foldable(r, 1, e.recs[vb].imm) {
			src[1] = noReg
		} else if s := &a.vs[vb]; s.reg >= 0 && s.reg < fpBase {
			src[1] = s.reg
			lock |= regBit(s.reg)
		} else {
			src[1] = e.use(vb, bankGP, &lock)
		}
	}
	// Operands advance to their next uses; a dead one in a register of its
	// own only frees the register (release's common case).
	keep := a.pinned | ^e.m.allocatable
	if s := &a.vs[va]; a.nu[k] != noValue {
		s.next = a.nu[k]
	} else if r := s.reg; r >= 0 && a.regVal[r] == va && s.fl&vfPool == 0 {
		s.next, s.reg, a.regVal[r] = noValue, noReg, noValue
		a.free |= regBit(r) &^ keep
	} else {
		s.next = noValue
		e.release(va)
	}
	if two && vb != va {
		if s := &a.vs[vb]; a.nu[k+1] != noValue {
			s.next = a.nu[k+1]
		} else if r := s.reg; r >= 0 && a.regVal[r] == vb && s.fl&vfPool == 0 {
			s.next, s.reg, a.regVal[r] = noValue, noReg, noValue
			a.free |= regBit(r) &^ keep
		} else {
			s.next = noValue
			e.release(vb)
		}
	}
	dst := e.def(i, bankGP, 0)
	if two && dst == src[0] && r.bits == 64 && (r.op == ir.OpAdd || r.op == ir.OpSub || r.op == ir.OpOr || r.op == ir.OpXor) &&
		vb < a.nrec && e.recs[vb].op == ir.OpConst && e.recs[vb].fl&rfSymbol == 0 && e.recs[vb].imm == 0 {
		// x+0, x-0, x|0 and x^0 in x's own register: nothing to emit, and
		// no flags to reuse.
		a.flags = true
		return nil
	}
	switch e.archID {
	case archARM64, archAMD64:
		// The hot operations, written in place with their size.
		p := e.slot()
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkOp, uint8(r.op), r.bits, dst, src[0], src[1], r.imm
		if src[1] < 0 && two {
			p.k, p.imm = pkOpImm, e.recs[vb].imm
		}
		if e.archID == archARM64 {
			p.sz = uint8(arm64FastOpSize(p))
		} else {
			p.sz = uint8(amd64BaselineArch{}.size(e, p))
		}
		// A branch or select may read the operation's flags.
		e.noteFlagSource(i, r)
	default:
		if err := e.arch.lower(e, r, dst, src); err != nil {
			return err
		}
	}
	a.flags = true
	a.used |= regBit(e.m.transit) | regBit(e.m.cycle)
	// A pure live value has a next use: defined has nothing to release.
	return nil
}

// foldable is e.arch.foldable, called directly for the common targets.
func (e *baselineEngine) foldable(r *bRec, k int, imm uint64) bool {
	switch e.archID {
	case archARM64:
		return arm64BaselineArch{}.foldable(r, k, imm)
	case archAMD64:
		return amd64BaselineArch{}.foldable(r, k, imm)
	}
	return e.arch.foldable(r, k, imm)
}

// baselineAddressFolder is implemented by an architecture whose loads and
// stores take a base plus a displacement or an index register. memoryFold
// reports whether memory record r may address base+disp, or base+index when
// indexed.
type baselineAddressFolder interface {
	memoryFold(r *bRec, disp uint64, indexed bool) bool
	// slotBase returns the register that spill slots are addressed from
	// and slot 0's displacement from it, as the assembler's Spill and
	// SlotAddress compute them, for StackPlatform and StackNoUse.
	slotBase(e *baselineEngine) (int8, uint64)
}

// foldsIntoNext reports whether record i, an OpAdd or an OpAddScaled by 1,
// is an address that only the next record, a load or store, reads, and that
// the access can absorb: a constant second operand as its displacement, or a
// register second operand as its index. The front end has marked i
// rfAddress: the next record is a load or store at address i.
func (e *baselineEngine) foldsIntoNext(i uint32, r *bRec) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := i + 1
	if c >= blk.end || r.bits != 64 || e.options.Harden || a.vs[i].next != c {
		return false
	}
	f, m := e.folder, &e.recs[c]
	// A scaled register offset needs both registers. Never treat a
	// constant index as a byte displacement or fold a rewritten access.
	if r.op == ir.OpAddScaled && r.imm != 1 && (e.isConst(r.b) || blk.term == ir.TermAccess || m.fl&rfDisplaced != 0 || m.a != i) {
		return false
	}
	if m.b == i && (m.op == ir.OpStore8 || m.op == ir.OpStore16 || m.op == ir.OpStore32 || m.op == ir.OpStore64) {
		return false
	}
	if a.nu[3*int(c-blk.first)] != noValue {
		return false
	}
	if e.isConst(r.b) {
		if e.recs[r.b].fl&rfSymbol != 0 {
			return false
		}
		return f.memoryFold(m, e.recs[r.b].imm, false)
	}
	return !e.isConst(r.a) && f.memoryFold(m, 0, true)
}

// signedIndexFolds defers a single-use SXTW to the adjacent scaled add.
// The extended-register ADD accepts shifts 0 through 4.
func (e *baselineEngine) signedIndexFolds(i uint32, r *bRec) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := i + 1
	if e.archID != archARM64 || r.bits != 64 || r.imm != 32 || e.options.Harden || c >= blk.end || a.vs[i].next != c {
		return false
	}
	m := &e.recs[c]
	return m.op == ir.OpAddScaled && m.bits == 64 && m.b == i && m.a != i && m.imm != 0 && m.imm <= 16 && m.imm&(m.imm-1) == 0 &&
		a.vs[c].next != noValue && a.nu[3*int(c-blk.first)+1] == noValue && !e.isConst(m.a)
}

// lowerSignedIndex consumes the extension and the add together, waiting
// one more record if a single supported integer load absorbs both.
func (e *baselineEngine) lowerSignedIndex(i uint32, r *bRec, k int) error {
	a := &e.alloc
	ext := a.shifted
	add := ext + 1
	ar := &e.recs[add]
	blk := &e.blocks[a.block]
	c := add + 1
	if i == add && c < blk.end && a.vs[add].next == c && a.nu[k+3] == noValue {
		m := &e.recs[c]
		half := m.op == ir.OpLoad16 && ar.imm == 1 && e.optimizeARM64()
		if m.a == add && (half || m.op == ir.OpLoad32 && ar.imm == 4 || m.op == ir.OpLoad64 && ar.imm == 8) &&
			m.fl&(rfDefFP|rfDisplaced) == 0 && !e.fpLoad(c, m) && e.folder.memoryFold(m, 0, true) {
			return nil
		}
	}
	a.shifted = noValue
	v := e.recs[ext].a
	ka := 3 * int(add-blk.first)
	lock := uint64(0)
	base := e.use(ar.a, bankGP, &lock)
	index := e.use(v, bankGP, &lock)
	e.advance(v, a.nu[ka-3])
	e.advance(ar.a, a.nu[ka])
	e.advance(ext, a.nu[ka+1])
	kind := pkOp
	if i != add {
		e.advance(add, a.nu[k])
		kind = pkMemory
	}
	dst := e.def(i, bankGP, 0)
	e.put(bPhys{k: kind, sub: uint8(r.op), w: r.bits, a: dst, b: base, c: index, d: arm64SignedIndex, imm: ar.imm, sz: 4})
	e.defined(i)
	return nil
}

// shiftFoldsIntoUse reports whether record i (r), an arm64 OpShiftLeft of
// 32 or 64 bits by a constant, is read only by a nearby live
// OpAdd, OpOr, OpXor or OpAnd of its width that reads it once and a
// non-constant once, and (an add) that does not fold into the memory access
// after it (foldsIntoNext): the operation becomes ADD, ORR, EOR or AND with
// a shifted register (lowerShiftedAdd). On amd64 a 64-bit shift by 1, 2 or
// 3 folds into such an OpAdd only, as one LEA.
func (e *baselineEngine) shiftFoldsIntoUse(i uint32, r *bRec) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := a.vs[i].next
	amd64 := e.archID == archAMD64 && r.bits == 64 && r.imm <= 3
	if e.archID != archARM64 && !amd64 || r.bits != 32 && r.bits != 64 || r.imm == 0 || r.imm >= uint64(r.bits) ||
		c >= blk.end || e.options.Harden || e.m.wide {
		return false
	}
	m := &e.recs[c]
	if m.op != ir.OpAdd && (amd64 || m.op != ir.OpOr && m.op != ir.OpXor && m.op != ir.OpAnd) ||
		m.bits != r.bits || (m.a == i) == (m.b == i) || a.vs[c].next == noValue || m.fl&rfAddress != 0 && e.foldsIntoNext(c, m) {
		return false
	}
	j, other := 0, m.b
	if m.b == i {
		j, other = 1, m.a
	}
	if e.isConst(other) || a.nu[3*int(c-blk.first)+j] != noValue {
		return false
	}
	if c == i+1 {
		return true
	}
	// Keep the operand live through a short independent byte load
	// sequence. No other deferred shift, call or use of the source
	// may intervene before lowerShiftedAdd advances the operand.
	if e.target.spec.Tier != TierOptimized || c <= i || c-i > 16 || a.nu[3*int(i-blk.first)] < c {
		return false
	}
	for k := i + 1; k < c; k++ {
		switch e.recs[k].op {
		case ir.OpConst, bOpCopy, ir.OpSet, ir.OpAdd, ir.OpLoad8, ir.OpCastUnsigned:
		default:
			return false
		}
	}
	return true
}

// extractMask returns the width of the bit field that And record m (m.op is
// OpAnd) takes from the logical right shift sh of the same width: the
// shift's operand's bits from sh.imm up, as many as the mask's low-bit run
// (a mask of 1, 3, 7, ...), at most the bits the shift leaves. It is 0 when
// the mask is no low-bit run or is not a constant, and j is the operand of
// m that is not the constant.
func (e *baselineEngine) extractMask(sh, m *bRec, i uint32) (n uint8, j int) {
	c, j := m.b, 0
	if m.b == i {
		c, j = m.a, 1
	}
	if m.a == m.b || c >= uint32(len(e.recs)) || e.recs[c].op != ir.OpConst || e.recs[c].fl&rfSymbol != 0 {
		return 0, 0
	}
	mask := e.recs[c].imm
	if m.bits < 64 {
		mask &= 1<<m.bits - 1
	}
	if mask == 0 || mask&(mask+1) != 0 {
		return 0, 0
	}
	n = uint8(bits.Len64(mask))
	if left := m.bits - uint8(sh.imm); n > left {
		n = left
	}
	return n, j
}

// extractFoldsIntoNext reports whether record i (r), a logical right shift
// of 32 or 64 bits by a constant, is read only by a nearby live
// OpAnd of its width with a low-bit mask that reads it once (and the mask,
// a constant), with only constants between them: the pair is one bit-field extract (lowerExtract) on arm64,
// loong64 and ppc64le.
func (e *baselineEngine) extractFoldsIntoNext(i uint32, r *bRec) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := a.vs[i].next
	if !e.extractTarget() || r.bits != 32 && r.bits != 64 || r.imm == 0 || r.imm >= uint64(r.bits) ||
		c <= i || c >= blk.end || e.options.Harden || e.m.wide {
		return false
	}
	// Only constants, which emit no code, lie between the shift and the And.
	for q := i + 1; q < c; q++ {
		if e.recs[q].op != ir.OpConst {
			return false
		}
	}
	m := &e.recs[c]
	if m.op != ir.OpAnd || m.bits != r.bits || (m.a == i) == (m.b == i) || a.vs[c].next == noValue || m.fl&rfAddress != 0 && e.foldsIntoNext(c, m) {
		return false
	}
	n, j := e.extractMask(r, m, i)
	return n != 0 && a.nu[3*int(c-blk.first)+j] == noValue
}

// extractTarget reports whether the target encodes a bit-field extract: an
// OpNarrow with a displacement on arm64 and loong64, rldicl on ppc64le.
func (e *baselineEngine) extractTarget() bool {
	if e.archID == archARM64 {
		return true
	}
	return e.target != nil && (e.target.architecture == "loong64" || e.target.architecture == "ppc64le")
}

// lowerExtract lowers record i (r), an OpAnd that reads the deferred shift
// e.alloc.shifted, as the bit-field extract of the shift's operand.
func (e *baselineEngine) lowerExtract(i uint32, r *bRec, k int) error {
	a := &e.alloc
	sh := a.shifted
	a.shifted = noValue
	sr := &e.recs[sh]
	ks := 3 * int(sh-e.blocks[a.block].first)
	n, js := e.extractMask(sr, r, sh)
	other, jo := r.a, 0
	if js == 0 {
		other, jo = r.b, 1
	}
	lock := uint64(0)
	src := e.use(sr.a, bankGP, &lock)
	// The shift's operand advances first: the And may read it too.
	e.advance(sr.a, a.nu[ks])
	e.advance(other, a.nu[k+jo])
	e.advance(sh, a.nu[k+js])
	dst := e.def(i, bankGP, 0)
	p := e.slot()
	p.k, p.sub, p.w, p.a, p.b, p.c, p.d, p.imm = pkOp, uint8(ir.OpShiftRight), r.bits, dst, src, noReg, int8(n), sr.imm
	p.sz = 4
	e.defined(i)
	return nil
}

// lowerShiftedAdd lowers record i (r), an OpAdd, OpOr, OpXor or OpAnd that
// reads the deferred shift e.alloc.shifted, as one operation with a shifted
// register: an OpAddScaled by 1 << the shift count, whose d names the
// operation unless it is an add (arm64ScaledOperation).
func (e *baselineEngine) lowerShiftedAdd(i uint32, r *bRec, k int) error {
	a := &e.alloc
	sh := a.shifted
	a.shifted = noValue
	sr := &e.recs[sh]
	ks := 3 * int(sh-e.blocks[a.block].first)
	other, jo, js := r.b, 1, 0
	if r.b == sh {
		other, jo, js = r.a, 0, 1
	}
	lock := uint64(0)
	base := e.use(other, bankGP, &lock)
	index := e.use(sr.a, bankGP, &lock)
	// The shift's operand advances first: the add may read it too.
	e.advance(sr.a, a.nu[ks])
	e.advance(other, a.nu[k+jo])
	e.advance(sh, a.nu[k+js])
	dst := e.def(i, bankGP, 0)
	p := e.slot()
	p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkOp, uint8(ir.OpAddScaled), r.bits, dst, base, index, 1<<sr.imm
	if r.op != ir.OpAdd {
		p.d = int8(r.op)
	}
	p.sz = uint8(e.arch.size(e, p))
	e.defined(i)
	return nil
}

// baselineMemoryEncoder is the assembler part that encodes a pkMemory
// record; the arm64, amd64 and loong64 assemblers share its signatures.
type baselineMemoryEncoder interface {
	LoadOffset(backend.Register, backend.Register, uint64)
	StoreOffset(backend.Register, backend.Register, uint64)
	LoadAddress(backend.Register, backend.Register, backend.Register, uint64, uint64)
	StoreAddress(backend.Register, backend.Register, backend.Register, uint64, uint64)
	NarrowMemory(machine.Instruction) error
}

// baselineNarrowMemory is the assembler part that encodes narrow accesses.
type baselineNarrowMemory interface {
	NarrowMemory(machine.Instruction) error
}

// baselineSignedLoad encodes narrow pkOp load p, which sign-extends
// (bSignedLoad or bSignedLoad32), from the address in register b into
// register d.
func baselineSignedLoad(a baselineNarrowMemory, p *bPhys, d, b backend.Register) error {
	n := uint8(32)
	switch ir.Opcode(p.sub) {
	case ir.OpLoad8:
		n = 8
	case ir.OpLoad16:
		n = 16
	}
	return signedLoad(a, machine.Instruction{Op: machine.OpLoadOffset, Bits: n, A: d, B: b, ByteOrder: op.ByteOrderNative}, p.d)
}

// baselineEncodeMemory encodes a pkMemory record: base plus displacement, or
// base plus a register index.
func baselineEncodeMemory(a baselineMemoryEncoder, p *bPhys) error {
	o := ir.Opcode(p.sub)
	d, b, c := breg(p.a), breg(p.b), breg(p.c)
	indexed := p.c != noReg
	switch o {
	case ir.OpLoad64:
		if indexed {
			a.LoadAddress(d, b, c, max(1, p.imm), 0)
		} else {
			a.LoadOffset(d, b, p.imm)
		}
		return nil
	case ir.OpStore64:
		if indexed {
			a.StoreAddress(b, c, d, max(1, p.imm), 0)
		} else {
			a.StoreOffset(b, d, p.imm)
		}
		return nil
	}
	i := machine.Instruction{Bits: 32, ByteOrder: op.ByteOrderNative, Imm: 1, Disp: p.imm}
	switch o {
	case ir.OpLoad8, ir.OpStore8:
		i.Bits = 8
	case ir.OpLoad16, ir.OpStore16:
		i.Bits = 16
	}
	switch o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32:
		i.Op, i.A, i.B, i.C = machine.OpLoadOffset, d, b, c
		if indexed {
			i.Op, i.Disp, i.Imm = machine.OpLoadAddress, 0, max(1, p.imm)
		}
		if p.d == bSignedLoad || p.d == bSignedLoad32 {
			return signedLoad(a, i, p.d)
		}
	default:
		i.Op, i.A, i.B = machine.OpStoreOffset, b, d
		if indexed {
			i.Op, i.B, i.C, i.Disp, i.Imm = machine.OpStoreAddress, c, d, 0, max(1, p.imm)
		}
	}
	return a.NarrowMemory(i)
}

// loadExtendsIntoNext reports whether record i (r), a narrow general load in
// native byte order (and marked aligned on a strictAlign target, which
// otherwise loads it byte by byte), is read only by the next live record, a
// live OpSignExtend from the load's width: the extension's value is the load
// sign-extended to the register (lowerExtendedLoad). Only dead pure records,
// which emit nothing, may lie between them, such as a 32-bit extension that
// a 64-bit one has merged (instruction). On 386 the register has 32 bits, so
// the extension is at most that wide and the load at most 16 bits.
func (e *baselineEngine) loadExtendsIntoNext(i uint32, r *bRec) bool {
	n := uint64(8)
	switch r.op {
	case ir.OpLoad8:
	case ir.OpLoad16:
		n = 16
	case ir.OpLoad32:
		n = 32
	default:
		return false
	}
	if e.options.Harden || n > 8 && (ir.ByteOrder(r.ord) == ir.ByteOrderBigEndian || e.m.strictAlign && r.fl&rfAligned == 0) {
		return false
	}
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := i + 1
	for ; c < blk.end && a.vs[c].next == noValue && baselineShapes[e.recs[c].op].pure; c++ {
		if c-i > 2 {
			return false
		}
	}
	if c >= blk.end || a.vs[i].next > c {
		return false
	}
	m := &e.recs[c]
	if m.op != ir.OpSignExtend || m.a != i || m.imm != n || a.vs[c].next == noValue || a.nu[3*int(c-blk.first)] != noValue || e.fpLoad(i, r) {
		return false
	}
	return !e.m.wide || n < 32 && m.bits <= 32
}

// lowerExtendedLoad lowers OpSignExtend record c (r), which reads the
// deferred load e.alloc.extended, as that load sign-extending into c's
// register, narrowed to c's width when that is below the register's.
func (e *baselineEngine) lowerExtendedLoad(c uint32, r *bRec, k int) error {
	a := &e.alloc
	l := a.extended
	a.extended = noValue
	lr := &e.recs[l]
	kl := 3 * int(l-e.blocks[a.block].first)
	a.signLoad = true
	var dst int8
	if lr.fl&rfDisplaced != 0 {
		if err := e.lowerDisplacedMemory(l, lr, kl, c); err != nil {
			return err
		}
		dst = a.vs[c].reg
	} else if a.folded != noValue && lr.a == a.folded {
		if err := e.lowerFoldedMemory(l, lr, kl, c); err != nil {
			return err
		}
		dst = a.vs[c].reg
	} else {
		lock := uint64(0)
		var src [3]int8
		if v := lr.a; e.isConst(v) && e.recs[v].fl&rfSymbol == 0 && e.arch.foldable(lr, 0, e.recs[v].imm) {
			src[0] = noReg
		} else {
			src[0] = e.use(v, bankGP, &lock)
		}
		e.advance(lr.a, a.nu[kl])
		dst = e.def(c, bankGP, 0)
		if err := e.arch.lower(e, lr, dst, src); err != nil {
			return err
		}
	}
	a.signLoad = false
	e.advance(l, a.nu[k])
	width := uint8(64)
	if e.m.wide {
		width = 32
	}
	if r.bits < width && !e.signedLoad32(r, lr) {
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: r.bits, a: dst, b: dst, d: int8(width)})
	}
	a.flags = true
	a.used |= regBit(e.m.transit) | regBit(e.m.cycle)
	e.defined(c)
	return nil
}

// signedLoad32 makes the byte or halfword load just lowered for extension r
// (of load lr) to 32 bits LDRSB or LDRSH of the W register on arm64, whose
// upper half is zero, and reports whether it did: the zero-extension above
// 32 bits is then not needed.
func (e *baselineEngine) signedLoad32(r, lr *bRec) bool {
	out := *e.alloc.out
	if e.archID != archARM64 || r.bits != 32 || lr.op != ir.OpLoad8 && lr.op != ir.OpLoad16 || len(out) == 0 {
		return false
	}
	p := &out[len(out)-1]
	if p.d != bSignedLoad || p.sub != uint8(lr.op) || p.k != pkOp && p.k != pkMemory {
		return false
	}
	p.d = bSignedLoad32
	return true
}

// lowerFoldedMemory lowers load or store record i, whose address is the
// deferred address e.alloc.folded, as one pkMemory. A load defines value
// def: i, or the extension that absorbs it (lowerExtendedLoad).
func (e *baselineEngine) lowerFoldedMemory(i uint32, r *bRec, k int, def uint32) error {
	a := &e.alloc
	add := a.folded
	a.folded = noValue
	ar := &e.recs[add]
	ka := 3 * int(add-e.blocks[a.block].first)
	lock := uint64(0)
	base := e.use(ar.a, bankGP, &lock)
	index, disp := noReg, uint64(0)
	if e.isConst(ar.b) {
		disp = e.recs[ar.b].imm
	} else {
		index = e.use(ar.b, bankGP, &lock)
		if ar.op == ir.OpAddScaled && ar.imm != 1 {
			disp = ar.imm
		}
	}
	store := isStoreRecord(r.op)
	data := noReg
	if store {
		data = e.storeData(r, &lock)
	}
	// The address's operands advance first: a store may store one of them.
	e.advance(ar.a, a.nu[ka])
	if ar.b != ar.a {
		e.advance(ar.b, a.nu[ka+1])
	}
	e.advance(r.a, a.nu[k])
	if store {
		e.advance(r.b, a.nu[k+1])
	} else {
		bank := bankGP
		if r.fl&rfDefFP != 0 || e.fpLoad(i, r) {
			bank = bankFP
		}
		data = e.def(def, bank, 0)
	}
	e.putMemory(r, data, base, index, disp)
	if !store {
		e.defined(def)
	}
	return nil
}

// hoistableMoves reports whether the taken edge's moves (a.moves) may run
// before the branch, on both paths, in place of a stub after the body that
// the taken branch reaches and that jumps on: at most two moves, each into
// a register that holds no value and is not pinned (the other path reads
// nothing there), or a store of a Var part's current content to its home
// (terminate vacated the home, so the other path sees the same content in
// it). The branch's own operands are in other registers (deferred, those
// its deferred FP compares read, among them), and a branch that
// reuses earlier flags checks that the records since keep them
// (flagsKept): only amd64 and 386 constants may not, so they stay in the
// stub while the block has a flag source. Unless the edge goes back, a
// reload from a slot stays in the stub too.
func (e *baselineEngine) hoistableMoves(deferred uint64, back bool) bool {
	a := &e.alloc
	if e.options.Harden || len(a.moves) > 2 {
		return false
	}
	// amd64 and 386 may materialize a constant with XOR, which writes the
	// flags a fused branch would read from the block's flag source.
	flagSource := (e.archID == archAMD64 || e.target.architecture == "386") && a.cmp >= 0 && a.cmpBlock == a.block
	for _, m := range a.moves {
		if m.src == bConstLoc && flagSource {
			return false
		}
		if m.dst < bSlotLoc {
			// On a forward edge a reload from a slot stays in the stub: the
			// path that does not branch, usually the hot one, would pay for
			// the load. A back edge is the hot path itself.
			if m.src >= bSlotLoc && !back {
				return false
			}
			r := int8(m.dst)
			if a.regVal[r] != noValue || a.pinned&regBit(r) != 0 || deferred&regBit(r) != 0 || e.m.allocatable&regBit(r) == 0 {
				return false
			}
			continue
		}
		if !e.homeStore(m) {
			return false
		}
	}
	return true
}

// homeStore reports whether move m stores a dirty Var part's current
// content to the part's home.
func (e *baselineEngine) homeStore(m bMove) bool {
	a := &e.alloc
	for _, ps := range [2][]int32{a.touched, a.cached} {
		for _, p := range ps {
			if a.varDirty[p] && a.varCur[p] == m.value && int16(bSlotLoc+e.varHomeOf(p)) == m.dst {
				return true
			}
		}
	}
	return false
}

// leavesLowOnly reports whether value i, in block blk, reaches the branch
// only as an operand of word leaves (wordCompares), and no edge argument.
func (e *baselineEngine) leavesLowOnly(blk *bBlock, i uint32) bool {
	for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
		if v == i {
			return false
		}
	}
	for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
		if v == i {
			return false
		}
	}
	a := &e.alloc
	work := append(a.stack[:0], blk.pred)
	ok := true
	for len(work) != 0 && ok {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
			if p.value == i || p.withValue && p.other == i || p.hasAnchor && p.anchor == i {
				ok = p.word && !p.hasAnchor && !p.flagOnly && p.signBits == 0
			}
		case ir.PredicateNot:
			work = append(work, p.left)
		default:
			work = append(work, p.right, p.left)
		}
	}
	a.stack = work[:0]
	return ok
}

// directSymbol returns a one-based symbol index. A load from a slot
// remains an indirect call, even when its address is a symbol.
func (e *baselineEngine) directSymbol(v uint32) uint64 {
	// Every eBPF call is direct, PC-relative to a function of the program.
	direct := e.archID == archEBPF || e.f.PCRelativeSymbols && (e.archID == archARM64 || e.archID == archAMD64 || e.target.architecture == "386")
	if !direct || !e.isConst(v) {
		return 0
	}
	r := &e.recs[v]
	if r.fl&rfSymbol == 0 || e.embedsTable(r.imm) {
		return 0
	}
	return r.imm + 1
}
