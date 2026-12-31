package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/regalloc"
	"github.com/nyanjit/nyanjit/ir"
)

// OpStorePointer (docs/ir.md §4.11) stores a Go pointer with Go's write
// barrier, as cmd/compile/internal/ssa/writebarrier.go emits it for a heap
// pointer store:
//
//	if runtime.writeBarrier.enabled (its first 32-bit word) != 0 {
//		buf := runtime.gcWriteBarrier2() // two wbBuf slots
//		buf[0] = B                     // the new pointer
//		buf[1] = *A                    // the old pointer, loaded after the call
//	}
//	*A = B
//
// gcWriteBarrier2 does not follow the Go ABI (runtime/asm_amd64.s and
// asm_arm64.s gcWriteBarrier). It needs g in its register (amd64 R14, arm64
// X28), which no Go-ABI function of the engine allocates, and returns the
// slots' address in R11 (amd64) or X25 (arm64). Its fast path preserves
// every general register but that one (and arm64 X27, its temporary); when
// the buffer is full it calls wbBufFlush, Go code, which may also clobber
// arm64 X16 and X17 and every FP and SIMD register, all 128 bits; on amd64
// the ABI wrapper also zeroes X15. Both write the flags, and on arm64 the call
// writes X30, so the function has a frame, which saves it.
//
// Both the baseline engine and the SSA pipeline (see ssaStorePointer below)
// lower it, in Go-ABI functions of ContextNative or ContextGoManaged with a
// stack, and only in builds with the nyanjit_go_write_barrier tag whose Go
// release store_pointer_on.go has verified. In the engine, the fast path
// is the flag's address (a symbol the Template links to this process's
// runtime.writeBarrier), a 32-bit load of it, a branch on
// it (arm64 CBNZ, amd64 CMP and JNE) and the plain store. The slow path, out
// of line after the epilogue, saves each register the call may clobber that
// holds a value or a pin at this point to slots no other value uses, calls
// gcWriteBarrier2 through the call-target register, writes the slots,
// restores the registers and jumps back to the store. Nothing between the
// flag's load and the store is a GC safe point: the code makes no other call
// and has no stack check, and the runtime preempts generated code
// asynchronously only in async-safe ranges, which exclude the fast path and
// the out-of-line slow path (async_safe.go; README, "Go runtime
// contract").
//
// The registers the allocator sees are unchanged across the operation; only
// the flags and the scratch registers are written.

// The symbols of the runtime's flag and barrier, which the Template links
// (linkBridges) before Bind.
const (
	writeBarrierFlagSymbol = "nyanjit.runtime.writeBarrier"
	writeBarrierCallSymbol = "nyanjit.runtime.gcWriteBarrier2"
)

// storePointerFrameCaps bound the stack (StackBytes plus CallStackBytes) of
// a ContextNative function with an OpStorePointer: its slow path runs
// gcWriteBarrier, wbBufFlush and systemstack below the function's frame, on
// the goroutine stack, within the 800 bytes that Go guarantees below the SP
// of the last function that checked the stack (the nosplit allowance,
// internal/abi.StackNosplitBase). A ContextGoManaged function is that
// function itself (its split prologue, split_prologue.go), so the caps do not
// apply to it. Measured by disassembly on Go 1.26.11 and 1.27.4 (the same):
//
//   - arm64: the chain takes 280 bytes (gcWriteBarrier 224, wbBufFlush 32,
//     systemstack 16 and the frame pointer systemstack saves below its SP),
//     and Code.Call's gateway 32 (none for LeafFunc and Func). A frame of
//     800 - 32 - 280 = 488 bytes fits; the cap keeps 24 bytes of margin.
//   - amd64: the chain takes 176 bytes (the call's return address, the
//     CallStackBytes, gcWriteBarrier's saved BP and 112-byte frame,
//     wbBufFlush's call, BP and 8-byte frame, systemstack's call and BP, and
//     the call of gosave_systemstack_switch), the function's own return
//     address 8 and Code.Call's gateway 16 (its return address and saved
//     BP). StackBytes + CallStackBytes up to 800 - 16 - 8 - 168 = 608 fits;
//     the cap keeps 32 bytes of margin.
const (
	storePointerFrameCapARM64 = 464
	storePointerFrameCapAMD64 = 576
)

// storePointerFrameCap returns the frame limit of a function with an
// OpStorePointer on architecture (storePointerFrameCapARM64 and AMD64).
func storePointerFrameCap(architecture string) int {
	if architecture == "amd64" {
		return storePointerFrameCapAMD64
	}
	return storePointerFrameCapARM64
}

// baselineWriteBarrier is the engine's per-function write-barrier state: the
// save slots of the slow paths, shared by all of them (8-byte slots, and
// 16-byte pairs for vectors), and 1 + the indices in symbols of the flag and
// the barrier, or 0.
type baselineWriteBarrier struct {
	slots, vslots []int32
	flag, call    int32
}

func (w *baselineWriteBarrier) reset() {
	w.slots, w.vslots = w.slots[:0], w.vslots[:0]
	w.flag, w.call = 0, 0
}

// storePointerUnsupported is the error for a function that may not have an
// OpStorePointer.
func storePointerUnsupported(format string, args ...any) error {
	return unsupportedf("OpStorePointer "+format, args...)
}

// checkStorePointers applies the OpStorePointer rules to the function: a
// build that lowers it, amd64 or arm64, a Go-ABI function of ContextNative
// or ContextGoManaged, and a stack.
func (e *baselineEngine) checkStorePointers() error {
	if !e.storePointers {
		return nil
	}
	if !writeBarrierLowering {
		return storePointerUnsupported("needs a build with the nyanjit_go_write_barrier tag on linux/amd64 or linux/arm64 with a verified Go release (1.26 or 1.27) and goregister")
	}
	o := &e.options
	if arch := e.target.architecture; arch != "amd64" && arch != "arm64" {
		return storePointerUnsupported("is lowered on amd64 and arm64, not %s", arch)
	}
	if o.ABI != abi.Go || e.f.Context != ContextNative && e.f.Context != ContextGoManaged {
		return storePointerUnsupported("needs a Go-ABI function of ContextNative or ContextGoManaged")
	}
	if o.Stack != abi.StackPlatform || o.StackPointer != abi.StackPointerReserved {
		return fmt.Errorf("OpStorePointer calls the runtime's write barrier: %w", ErrStackRequired)
	}
	return nil
}

// checkStorePointerFrame checks a function with an OpStorePointer against
// storePointerFrameCap, given its frame bytes.
func (e *baselineEngine) checkStorePointerFrame(frame int) error {
	if !e.storePointers || splitManaged(&e.options) {
		// A Go-managed function checks its own frame and Go's nosplit
		// allowance below it in its split prologue.
		return nil
	}
	bytes := frame
	if e.alloc.hasCall {
		bytes += e.m.callPush
	}
	if limit := storePointerFrameCap(e.target.architecture); bytes > limit {
		return &LimitError{Kind: LimitFrameBytes, Needed: bytes, Limit: limit, Arch: e.target.architecture, Detail: "frame of a function with OpStorePointer"}
	}
	return nil
}

// checkStorePointerStack checks the stack bytes (StackBytes plus
// CallStackBytes) of a function with an OpStorePointer that the SSA pipeline
// lowered against storePointerFrameCap.
func checkStorePointerStack(architecture string, bytes int) error {
	if limit := storePointerFrameCap(architecture); bytes > limit {
		return &LimitError{Kind: LimitFrameBytes, Needed: bytes, Limit: limit, Arch: architecture, Detail: "frame of a function with OpStorePointer"}
	}
	return nil
}

// writeBarrierSymbol returns the index in symbols of name, adding it once.
func (e *baselineEngine) writeBarrierSymbol(index *int32, name string) uint64 {
	if *index == 0 {
		e.symbols = append(e.symbols, name)
		*index = int32(len(e.symbols))
	}
	return uint64(*index - 1)
}

// writeBarrierClobbers returns the registers gcWriteBarrier2 may write, its
// result register included: on arm64 X16, X17, X25, X27 and every FP and
// SIMD register; on amd64 R11 and X0-X15. X30, which the arm64 call
// writes, is not allocatable, and the frame saves it.
func (e *baselineEngine) writeBarrierClobbers() uint64 {
	m := uint64(0)
	n := int8(16)
	if e.archID == archARM64 {
		m = regBit(16) | regBit(17) | regBit(25) | regBit(27)
		n = 32
	} else {
		m = regBit(11)
	}
	for r := int8(0); r < n; r++ {
		m |= regBit(fpBase + r)
	}
	return m
}

// writeBarrierBuffer is the register in which gcWriteBarrier2 returns the
// slots' address.
func (e *baselineEngine) writeBarrierBuffer() int8 {
	if e.archID == archARM64 {
		return 25
	}
	return 11
}

// lowerStorePointer lowers OpStorePointer record i (r): the fast path in
// line, the slow path among the stubs after the epilogue.
func (e *baselineEngine) lowerStorePointer(i uint32, r *bRec, k int) error {
	a := &e.alloc
	lock := uint64(0)
	address := e.use(r.a, bankGP, &lock)
	value := e.use(r.b, bankGP, &lock)
	// Everything the barrier may clobber that holds a value or a pin, and
	// the operands, which a register not bound to them may hold.
	save := (^a.free&e.m.allocatable | regBit(address) | regBit(value)) & e.writeBarrierClobbers()

	t := e.m.transit
	stub, join := e.newLabel(), e.newLabel()
	e.put(bPhys{k: pkSymbol, w: 64, a: t, imm: e.writeBarrierSymbol(&e.wb.flag, writeBarrierFlagSymbol)})
	e.put(bPhys{k: pkMemory, sub: uint8(ir.OpLoad32), w: 32, a: t, b: t, c: noReg})
	if e.archID == archARM64 {
		e.put(bPhys{k: pkJumpIf, sub: uint8(ir.BranchNotEqual), w: 32, b: t, d: bZeroBranch, imm: uint64(stub)})
	} else {
		e.put(bPhys{k: pkCmpImm, sub: uint8(ir.BranchNotEqual), w: 32, d: bWordCompare, b: t})
		e.put(bPhys{k: pkJumpIf, sub: uint8(ir.BranchNotEqual), imm: uint64(stub)})
	}
	e.put(bPhys{k: pkLabel, imm: uint64(join)})
	e.put(bPhys{k: pkMemory, sub: uint8(ir.OpStore64), w: 64, a: value, b: address, c: noReg})

	main := a.out
	a.out = &a.stubs
	e.put(bPhys{k: pkLabel, imm: uint64(stub)})
	var slot [64]int32
	e.writeBarrierSaves(save, &slot, pkSpill)
	e.put(bPhys{k: pkSymbol, w: 64, a: e.m.callTarget, imm: e.writeBarrierSymbol(&e.wb.call, writeBarrierCallSymbol)})
	seq := e.sequenceTarget()
	if err := e.putSequence(seq, []machine.Instruction{{Op: machine.OpCallGo}}, nil); err != nil {
		a.out = main
		return err
	}
	// buf[0] = B; buf[1] = *A, an operand the call clobbered coming back
	// from its save slot to a scratch register.
	buf, c := e.writeBarrierBuffer(), e.m.cycle
	if save&regBit(value) != 0 {
		e.put(bPhys{k: pkReload, w: 64, a: c, imm: uint64(slot[value])})
		value = c
	}
	e.put(bPhys{k: pkMemory, sub: uint8(ir.OpStore64), w: 64, a: value, b: buf, c: noReg})
	if save&regBit(address) != 0 {
		e.put(bPhys{k: pkReload, w: 64, a: t, imm: uint64(slot[address])})
		address = t
	}
	e.put(bPhys{k: pkMemory, sub: uint8(ir.OpLoad64), w: 64, a: c, b: address, c: noReg})
	e.put(bPhys{k: pkMemory, sub: uint8(ir.OpStore64), w: 64, a: c, b: buf, c: noReg, imm: 8})
	e.writeBarrierSaves(save, &slot, pkReload)
	e.put(bPhys{k: pkJump, d: bColdRejoin, imm: uint64(join)})
	a.out = main

	// The flags change on both paths; the call needs a frame (on arm64 one
	// that saves X30).
	a.flags, a.hasCall = true, true
	a.cmp, a.cmpBlock, a.fcmp, a.fcmpBlock = -1, -1, -1, -1
	a.selectOnly = noValue
	a.used |= regBit(t) | regBit(c) | regBit(e.m.callTarget)
	ops := [2]uint32{r.a, r.b}
	for j := range ops {
		if j > 0 && ops[j] == ops[0] {
			continue
		}
		e.advance(ops[j], a.nu[k+j])
	}
	return nil
}

// writeBarrierSaves stores (pkSpill) or reloads (pkReload) the registers
// in save to the slow paths' slots, recording each one's slot in slot. FP
// registers move all 128 bits when the function keeps vectors whole.
func (e *baselineEngine) writeBarrierSaves(save uint64, slot *[64]int32, kind uint8) {
	w := &e.wb
	n, v := 0, 0
	for m := save; m != 0; m &= m - 1 {
		reg := int8(trailingZeros(m))
		width := uint8(64)
		var s int32
		if regBank(reg) == bankFP && e.nativeVectors {
			if v == len(w.vslots) {
				w.vslots = append(w.vslots, e.vectorSlot())
			}
			s, width = w.vslots[v], 128
			v++
		} else {
			if n == len(w.slots) {
				w.slots = append(w.slots, e.newSlot())
			}
			s = w.slots[n]
			n++
		}
		slot[reg] = s
		e.put(bPhys{k: kind, w: width, a: reg, imm: uint64(s)})
	}
}

// writeBarrierAddress returns this process's address for a write-barrier
// symbol, or false for another symbol.
func writeBarrierAddress(symbol string) (uint64, bool, error) {
	if symbol != writeBarrierFlagSymbol && symbol != writeBarrierCallSymbol {
		return 0, false, nil
	}
	flag, call, err := writeBarrierAddresses()
	if err != nil {
		return 0, true, err
	}
	if symbol == writeBarrierFlagSymbol {
		return uint64(flag), true, nil
	}
	return uint64(call), true, nil
}

// The SSA pipeline lowers a SelectedStorePointer in the direct walk
// (compiler.go) with the same protocol and paths as the engine:
//
//   - In the fragment's body, the fast path: the flag's address into the
//     scratch register (arm64 X16, outside the pool; amd64 R11, which
//     FixedClobbers frees), a 32-bit load of it, a branch on it to the slow
//     path (arm64 CBNZ, amd64 CMP and JNE), and the plain store. The branch's
//     label is storePointerStubBase + the stub's index in the fragment's
//     barrierStubs until the control emitter places the stub.
//   - The slow path, built in a stream of its own (barrierStubs): the saves,
//     the call, the two slots and the restores. The control emitter binds
//     a label at the store, places the stub after the function's last
//     return and ends it with a jump back to the store.
//
// The saved registers are those the call may clobber that hold a value or a
// home: values go to fresh slots (vectors to aligned pairs), Var homes to
// their own slots, and loop-constant homes are written again after the
// call, as after a call. The flags are unknown after the operation.

// storePointerStubBase marks a fragment body's barrier branch: its Imm is
// this base plus the index of its stub in physicalProgram.barrierStubs.
const storePointerStubBase = uint64(1) << 48

// storePointerRules is checkStorePointers for compileOptions: a build that
// lowers OpStorePointer, amd64 or arm64, a Go-ABI function that is not
// ContextExternal (the Go ABI excludes ContextForeign), and a platform stack.
func storePointerRules(options compileOptions) error {
	if !writeBarrierLowering {
		return storePointerUnsupported("needs a build with the nyanjit_go_write_barrier tag on linux/amd64 or linux/arm64 with a verified Go release (1.26 or 1.27) and goregister")
	}
	if arch := targetArchitecture(options); arch != "amd64" && arch != "arm64" {
		return storePointerUnsupported("is lowered on amd64 and arm64, not %s", arch)
	}
	if options.ABI != abi.Go || options.external {
		return storePointerUnsupported("needs a Go-ABI function of ContextNative or ContextGoManaged")
	}
	if options.Stack != abi.StackPlatform || options.StackPointer != abi.StackPointerReserved {
		return fmt.Errorf("OpStorePointer calls the runtime's write barrier: %w", ErrStackRequired)
	}
	return nil
}

// prepareStorePointers checks a selected program's SelectedStorePointers
// against storePointerRules and, for native emission, gives each the
// runtime's addresses: Imm the flag's, Disp gcWriteBarrier2's. Text
// emission keeps them symbolic (zero), as the C gateways are.
func prepareStorePointers(program *machineProgram, options compileOptions, kind emissionKind) error {
	checked := false
	for n := range program.Instructions {
		ins := &program.Instructions[n]
		if ins.Op != machine.SelectedStorePointer {
			continue
		}
		if !checked {
			if err := storePointerRules(options); err != nil {
				return err
			}
			checked = true
		}
		ins.Imm, ins.Disp = 0, 0
		if kind.native() {
			flag, call, err := writeBarrierAddresses()
			if err != nil {
				return err
			}
			ins.Imm, ins.Disp = uint64(flag), uint64(call)
		}
	}
	return nil
}

// programStorePointers reports whether a selected program has a
// SelectedStorePointer.
func programStorePointers(program *machineProgram) bool {
	for n := range program.Instructions {
		if program.Instructions[n].Op == machine.SelectedStorePointer {
			return true
		}
	}
	return false
}

// sourceStorePointers reports whether p has an OpStorePointer.
func sourceStorePointers(p *ir.Program) bool {
	for n := range p.Instructions {
		if p.Instructions[n].Op == ir.OpStorePointer {
			return true
		}
	}
	return false
}

// ssaStorePointer is the direct walk's state that lowering a
// SelectedStorePointer reads.
type ssaStorePointer struct {
	emitter   *physicalEmitter
	target    machineTarget
	alloc     *regalloc.Residency
	program   *machineProgram
	registers []physReg
	// home returns the Var home that register r holds, if any; loopHome
	// reports a loop constant's home.
	home      func(r physReg) (machine.Home, bool)
	loopHome  func(r physReg) bool
	loopHomes *loopConstantHomes
	written   *registerWrites
}

// clobbered reports whether gcWriteBarrier2 may write r: on arm64 X16, X17,
// X25, X27 and the FP and SIMD registers, on amd64 R11 and the XMM
// registers.
func (s *ssaStorePointer) clobbered(r physReg) bool {
	if backend.IsVectorRegister(r) {
		return true
	}
	if s.target.Architecture() == "arm64" {
		return r == 16 || r == 17 || r == 25 || r == 27
	}
	return r == 11
}

// ssaSave is one register the slow path saves: to slot (words slots) for a
// value, or to a Var home's own slot.
type ssaSave struct {
	reg   physReg
	slot  int
	words int
	class backend.Class
	home  bool
	bits  uint8
}

func (s *ssaStorePointer) spill(v ssaSave) {
	e := s.emitter
	switch {
	case v.home:
		emitHomeSpill(e, v.reg, v.slot, v.bits)
	case v.class == backend.Vector:
		e.vectorSpill(v.reg, v.slot)
	case v.class == backend.Float:
		e.append(physicalInsn{Op: machine.OpFloatSpill, A: v.reg, Slot: v.slot, Bits: 64})
	default:
		e.spill(v.reg, v.slot)
	}
}

func (s *ssaStorePointer) reload(v ssaSave, to physReg) {
	e := s.emitter
	switch {
	case v.home:
		emitHomeReload(e, to, v.slot, v.bits)
	case v.class == backend.Vector:
		e.vectorReload(to, v.slot)
	case v.class == backend.Float:
		e.append(physicalInsn{Op: machine.OpFloatReload, A: to, Slot: v.slot, Bits: 64})
	default:
		e.reload(to, v.slot)
	}
}

// emit lowers ins, with its address in register address and its value in
// register value: the fast path in the body, the slow path as a stub.
func (s *ssaStorePointer) emit(ins *machineInstruction, address, value physReg) error {
	e, alloc := s.emitter, s.alloc
	arm := s.target.Architecture() == "arm64"
	flag, buf := physReg(11), physReg(11)
	if arm {
		flag, buf = 16, 25
	}
	marker := storePointerStubBase + uint64(len(e.barrierStubs))
	if ins.Imm != 0 {
		e.constant(flag, ins.Imm)
	} else {
		e.symbol(flag, writeBarrierFlagSymbol)
	}
	e.append(physicalInsn{Op: pLoad32, A: flag, B: flag})
	if arm {
		e.append(physicalInsn{Op: pBranchZero, A: flag, Bits: 32, Condition: ir.BranchNotEqual, Imm: marker})
	} else {
		e.appendRaw(physicalInsn{Op: pCompareImmediate, Bits: 32, Comparison: machine.ComparisonFor(ir.BranchNotEqual), A: flag})
		e.append(physicalInsn{Op: pJumpIf, Condition: ir.BranchNotEqual, Imm: marker})
	}
	e.store64(address, value, ir.ByteOrderNative)
	s.written[flag] = true

	// The slow path, in a stream of its own.
	main := e.stream
	e.stream = nil
	defer func() { e.stream = main }()
	var saves []ssaSave
	var free [][2]int // slots to free: first, words
	loopRewrite := false
	// amd64 loads the old pointer into a register of the pool that is
	// neither operand, a free one when there is one, else one it saves.
	old := physReg(17)
	if !arm {
		old = 0xff
		for _, r := range s.registers {
			if backend.IsVectorRegister(r) || r == address || r == value || r == buf {
				continue
			}
			_, home := s.home(r)
			if old == 0xff || alloc.Owner(r) < 0 && !home && !s.loopHome(r) {
				old = r
				if alloc.Owner(r) < 0 && !home && !s.loopHome(r) {
					break
				}
			}
		}
		if old == 0xff {
			return fmt.Errorf("OpStorePointer: no register for the old pointer: %w", ErrBackendLimit)
		}
	}
	for _, r := range s.registers {
		if !s.clobbered(r) && r != old {
			continue
		}
		if id := alloc.Owner(r); id >= 0 {
			g := alloc.Group(id)
			if g.Registers[0] != r || g.Words != 1 {
				return fmt.Errorf("OpStorePointer: a wide value in %d: %w", r, ErrBackendLimit)
			}
			v := ssaSave{reg: r, words: 1, class: s.program.Values[id].Class}
			var err error
			if v.class == backend.Vector {
				v.slot, err = alloc.AllocateValueSlot(id)
				v.words = 2
			} else {
				v.slot, err = alloc.AllocateSlot()
			}
			if err != nil {
				return err
			}
			free = append(free, [2]int{v.slot, v.words})
			saves = append(saves, v)
			continue
		}
		if h, ok := s.home(r); ok {
			saves = append(saves, ssaSave{reg: r, slot: h.Slot, home: true, bits: h.Bits})
			continue
		}
		if s.loopHome(r) {
			loopRewrite = true
		}
	}
	for _, v := range saves {
		s.spill(v)
	}
	linkSlot := -1
	if _, ok := s.target.ReturnAddress().GeneralRegister(); ok && s.target.ReturnAddress().InRegister() && !e.linkSavedInFrame() {
		var err error
		if linkSlot, err = alloc.AllocateSlot(); err != nil {
			return err
		}
		free = append(free, [2]int{linkSlot, 1})
		e.saveLink(linkSlot)
	}
	call := s.target.CallTargetRegister()
	if ins.Disp != 0 {
		e.constant(call, ins.Disp)
	} else {
		e.symbol(call, writeBarrierCallSymbol)
	}
	e.callGo()
	// buf[0] = B; buf[1] = *A, loaded after the call. An operand the call
	// may have clobbered comes back from its save first: into its own
	// register, or into a scratch register when that is the buffer's.
	restored := map[physReg]bool{}
	operand := func(r, scratch physReg) physReg {
		for _, v := range saves {
			if v.reg != r || restored[r] {
				continue
			}
			if r == buf {
				s.reload(v, scratch)
				return scratch
			}
			s.reload(v, r)
			restored[r] = true
		}
		return r
	}
	v := operand(value, 17)
	e.append(physicalInsn{Op: pStore64, A: buf, B: v})
	a := operand(address, 16)
	e.append(physicalInsn{Op: pLoad64, A: old, B: a})
	e.append(physicalInsn{Op: pStoreOffset, A: buf, B: old, Disp: 8})
	for _, v := range saves {
		if !restored[v.reg] {
			s.reload(v, v.reg)
		}
	}
	if loopRewrite {
		s.loopHomes.write(e, s.target)
	}
	if linkSlot >= 0 {
		e.restoreLink(linkSlot)
	}
	e.barrierStubs = append(e.barrierStubs, slices.Clone(e.machineStream().Instructions()))
	for _, f := range free {
		alloc.FreeSlots(f[0], f[1])
	}
	s.written[call], s.written[old] = true, true
	return nil
}

// singleBlockProgram returns a copy of straight-line program p with control
// flow of one block that returns p's result and leaves its scopes.
func singleBlockProgram(p *ir.Program) *ir.Program {
	q := p.Clone()
	q.Control = &ir.Control{
		Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
		Steps: []ir.ControlStep{{IsLabel: true}, {Term: ir.TermReturn, End: len(q.Instructions), LeaveEnd: len(q.ScopeExits), Arity: programParams(q), Result: q.Result, To: -1, Other: -1}},
	}
	return q
}

// pendingBarrierStub is an OpStorePointer slow path the control emitter
// places after the function's last return: bound at stub, it ends with a
// jump to join, the store.
type pendingBarrierStub struct {
	stub, join ir.Label
	code       []physicalInsn
}

// stubSpillSlots returns the spill slots the slow paths stubs reach, as
// locatedSpillSlots does for a body.
func stubSpillSlots(stubs [][]physicalInsn, wordBits uint8) int {
	slots := 0
	for _, stub := range stubs {
		for n := range stub {
			if words := spillSlotWords(stub[n].Op, stub[n].Bits, int(wordBits)); words != 0 {
				slots = max(slots, stub[n].Slot+words)
			}
		}
	}
	return slots
}

// hasStorePointers reports whether a step of e has an OpStorePointer.
func (e *Emitter) hasStorePointers() bool {
	for _, step := range e.steps {
		switch {
		case step.segment != nil:
			for n := range step.segment.ops {
				if step.segment.ops[n].Op == ir.OpStorePointer {
					return true
				}
			}
		case step.fragment != nil:
			if sourceStorePointers(step.fragment) {
				return true
			}
		}
	}
	return false
}
