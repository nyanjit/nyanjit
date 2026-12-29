//go:build nyanjit_alloc_check

package compile

import (
	"fmt"
	"math/bits"
	"os"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// The finalized stream has labels and prologue/epilogue saves that are absent
// from a local allocation walk. This second abstract interpretation checks
// definite spill initialization and preservation of entry register contents.
// Joins retain a known entry token only when every predecessor agrees.
// Baseline has no direct Residency walk: it participates in this storage/frame
// pass, while optimized lowering additionally has SSA/home identity checks.
type allocationFrameOp struct {
	call       *allocationCallSummary
	ins        machine.Instruction
	targets    []int
	terminal   bool
	incoming   bool
	rawStorage bool // Widthless baseline transit copies preserve undefined high halves.
	words      int
	// slotAddress marks an instruction that defines a stack area's
	// address (machine.OpSlotAddress, the engine's pkSlotAddress), and
	// managedCall a call of a Go-managed function, which may move the
	// goroutine stack.
	slotAddress, managedCall bool
	// faultEntry marks a fault target, where the resuming signal handler
	// leaves the fault address in the carrier register, and faultRead a
	// reload of the fault slot (fault_access.go), which must hold it.
	faultEntry, faultRead bool
	// saves are the (register, word slot) pairs a faulting access stores
	// before any of its accesses, at its start label: a 64-bit atomic's
	// EBX and ESI on 386, which its fault stub reloads.
	saves [][2]int
}

// faultToken is the token of the fault address a resuming signal handler
// passes.
const faultToken int16 = 30000

type allocationFrameState struct {
	images nonSingleImages
	regs   [256]int16
	highs  [256]int16
	slots  []int16
	// The stack-address backstop (stack_addresses.go): addressRegs marks
	// the registers that hold a stack area's address as OpSlotAddress
	// defined it, and addressSlots the spill slots that hold one
	// (frameAddress) or held one across a Go-managed call (frameStale).
	addressRegs  [256]bool
	addressSlots []uint8
}

const (
	frameAddress uint8 = 1 + iota
	frameStale
)

type allocationFrameBlock struct {
	first, end int
	succ       []int
}

func checkAllocationUnit(u *Unit) error {
	if u == nil || u.optimizedUnit == nil {
		return nil
	}
	target := newMachineTarget(u.options)
	code := u.physical.code
	ops := make([]allocationFrameOp, code.count())
	pcs := map[int]int{}
	var batch [decodeBatch]machine.Instruction
	for n := 0; n < code.count(); {
		xs := code.decodeFrom(n, batch[:])
		for j, p := range xs {
			ops[n+j].ins = p
			pcs[code.pcAt(n+j)] = n + j
		}
		n += len(xs)
	}
	protected := map[physReg]bool{}
	if u.options.ABI == abi.C {
		for _, r := range preservedAllocatable(target) {
			protected[r] = true
		}
	}
	callSummaries := u.physical.allocationCalls()
	callIndex := 0
	slots := 0
	for i := range ops {
		p := ops[i].ins
		if allocationCallOp(p) {
			if callIndex < len(callSummaries) {
				ops[i].call = &callSummaries[callIndex]
			}
			callIndex++
		}
		ops[i].words = spillSlotWords(p.Op, p.Bits, int(target.RegisterBits()))
		if ops[i].words > 0 {
			slots = max(slots, p.Slot+ops[i].words)
		}
		switch p.Op {
		case pJump:
			if n, ok := pcs[int(p.Imm)]; ok {
				ops[i].targets = []int{n}
			}
			ops[i].terminal = true
		case pJumpIf, pBranchZero, pBranchBit, pLoop:
			if n, ok := pcs[int(p.Imm)]; ok {
				ops[i].targets = []int{n}
			}
		case pJumpTable:
			for _, pc := range p.Table {
				if n, ok := pcs[pc]; ok {
					ops[i].targets = append(ops[i].targets, n)
				}
			}
			ops[i].terminal = true
		case pReturn, machine.OpTailCall:
			ops[i].terminal = true
		case pSaveCFloat, machine.OpSaveCVector:
			protected[p.A] = true
		case machine.OpSlotAddress:
			ops[i].slotAddress = true
		}
		ops[i].managedCall = u.options.ManagedCalls && allocationCallOp(p)
	}
	allocationCheckTotals.optimizedFrames.Add(1)
	return checkAllocationFrame(target, ops, slots, protected)
}

func checkBaselineAllocationFrame(e *baselineEngine, code []bPhys, slots int) error {
	if err := checkBaselineResolved(e); err != nil {
		return err
	}
	target := newMachineTarget(e.options)
	// A pair is checked as its two single stores or loads.
	var single []bPhys
	for _, p := range code {
		if p.k == pkSpillPair || p.k == pkReloadPair {
			k := p.k - pkSpillPair + pkSpill
			single = append(single, bPhys{k: k, a: p.a, imm: p.imm}, bPhys{k: k, a: p.b, imm: p.imm + 1})
		} else {
			single = append(single, p)
		}
	}
	code = single
	ops := make([]allocationFrameOp, len(code))
	labels := map[uint64]int{}
	reg := func(r int8) physReg {
		if r >= fpBase {
			return backend.VectorRegister(uint8(r - fpBase))
		}
		return physReg(r)
	}
	protected := map[physReg]bool{}
	if e.options.ABI == abi.C {
		for m := e.m.saved; m != 0; m &= m - 1 {
			protected[reg(int8(bits.TrailingZeros64(m)))] = true
		}
	}
	for i, p := range code {
		if p.k == pkLabel {
			labels[p.imm] = i
		}
	}
	callIndex := 0
	for i, p := range code {
		if os.Getenv("NYANJIT_ALLOC_CHECK_BASELINE_TRACE") != "" {
			fmt.Fprintf(os.Stderr, "CHECK baseline %d %+v\n", i, p)
		}
		o := &ops[i]
		o.ins = machine.Instruction{Op: machine.OpBarrier, A: reg(p.a), B: reg(p.b), C: reg(p.c), D: reg(p.d), Bits: p.w, Imm: p.imm, Arithmetic: ir.Opcode(p.sub)}
		switch p.k {
		case pkMove, pkFloatABI:
			o.ins.Op = machine.OpMove
		case pkConst, pkLiteral, pkSymbol, pkSlotAddress, pkTable, pkReturnAddress, pkFrameAddress:
			o.ins.Op = machine.OpConst
			o.slotAddress = p.k == pkSlotAddress
		case pkSpill:
			o.rawStorage = e.target.architecture == "386" && p.w == 0 && p.a >= fpBase
			o.ins.Op = machine.OpSpill
			o.ins.Slot = int(p.imm) * 2
			o.words = 2
			if e.target.architecture == "386" && (p.a < fpBase || p.w > 0 && p.w <= 32) {
				o.words = 1
			}
		case pkReload:
			o.faultRead = e.fault.slot >= 0 && p.imm == uint64(e.fault.slot)
			o.rawStorage = e.target.architecture == "386" && p.w == 0 && p.a >= fpBase
			o.ins.Op = machine.OpReload
			o.ins.Slot = int(p.imm) * 2
			o.words = 2
			if e.target.architecture == "386" && (p.a < fpBase || p.w > 0 && p.w <= 32) {
				o.words = 1
				if p.sub == i386ReloadHigh {
					o.ins.Slot++
				}
			}
			o.incoming = e.target.architecture == "386" && p.imm >= i386Incoming
		case pkVector:
			if ir.Opcode(p.sub) == ir.OpVZeroAll {
				o.ins.Op = machine.OpVZeroAll
			}
		case pkOp, pkOpImm, pkMemory:
			if ir.Opcode(p.sub).ProducesValue() {
				o.ins.Op = machine.OpBinary
			}
			if p.sub == uint8(ir.OpStore8) || p.sub == uint8(ir.OpStore16) || p.sub == uint8(ir.OpStore32) || p.sub == uint8(ir.OpStore64) {
				o.ins.Op = machine.OpBarrier
			}
		case pkCall:
			if callIndex < len(e.checkCalls) {
				o.call = &e.checkCalls[callIndex]
			}
			callIndex++
			o.ins.Op = machine.OpCallC
			if ir.Opcode(p.sub) == ir.OpCallGo {
				o.ins.Op = machine.OpCallGo
			}
			o.managedCall = e.options.ManagedCalls
		case pkSyscall:
			if callIndex < len(e.checkCalls) {
				o.call = &e.checkCalls[callIndex]
			}
			callIndex++
			o.ins.Op = machine.OpSyscall
		case pkFrameEnter:
			o.ins.Op = machine.OpFrameEnter
		case pkFrameLeave:
			o.ins.Op = machine.OpFrameLeave
		case pkRet:
			o.ins.Op = machine.OpReturn
			o.terminal = true
		case pkTailCall:
			// A direct ARM64 tail holds the symbol index plus one, never a
			// frame size. A required leave was already emitted separately.
			if e.archID == archARM64 && p.sub == arm64DirectTail {
				o.ins.Imm = 0
			}
			o.ins.Op = machine.OpTailCall
			o.terminal = true
		case pkJump:
			o.ins.Op = machine.OpJump
			o.targets = []int{labels[p.imm]}
			o.terminal = true
		case pkJumpIf, pkJumpIfLong:
			o.ins.Op = machine.OpJumpIf
			o.targets = []int{labels[p.imm]}
		case pkJumpTable:
			o.ins.Op = machine.OpJumpTable
			for _, l := range jumpTableLabels(e.seqs, &p) {
				o.targets = append(o.targets, labels[uint64(l)])
			}
			o.terminal = true
		case pkData:
			o.ins.Op = machine.OpLiteralData
		}
	}
	// Each faulting access's fault edge leaves from its start label, with
	// the state before the access, to its fault target.
	carrier := reg(e.faultCarrier())
	for _, f := range e.fault.entries {
		start, ok := labels[uint64(f.start)]
		to, found := labels[uint64(f.target)]
		if !ok || !found {
			return fmt.Errorf("%w: %s: fault entry %+v has no labels", errAllocationCheck, e.target.architecture, f)
		}
		ops[start].targets = append(ops[start].targets, to)
		ops[to].faultEntry = true
		ops[to].ins.A = carrier
		if start+1 < len(code) {
			if s := e.i386AtomicSave(&code[start+1]); s >= 0 {
				ops[start].saves = [][2]int{{int(x86EBX), 2 * int(s)}, {int(x86ESI), 2*int(s) + 1}}
			}
		}
	}
	allocationCheckTotals.baselineFrames.Add(1)
	allocationCheckTotals.baselinePhysical.Add(uint64(len(code)))
	// Baseline engine slots are always eight bytes, also on the 386 target.
	return checkAllocationFrame(target, ops, slots*2, protected)
}

// frameDefines reports whether checkAllocationFrame's walk gives p.A a new
// token.
func frameDefines(p machine.Instruction) bool {
	switch p.Op {
	case machine.OpMove, machine.OpFloatMove, machine.OpVectorMove,
		machine.OpReload, machine.OpFloatReload, machine.OpVectorReload, machine.OpRestoreCFloat, machine.OpRestoreCVector,
		machine.OpConst, machine.OpSymbol, machine.OpLiteralLoad, machine.OpSlotAddress, machine.OpLiteralAddress, machine.OpLoadIncoming:
		return true
	case machine.OpSpill, machine.OpFloatSpill, machine.OpVectorSpill, machine.OpSaveCFloat, machine.OpSaveCVector,
		machine.OpSaveLink, machine.OpRestoreLink, machine.OpFrameEnter, machine.OpFrameLeave,
		machine.OpCallC, machine.OpCallSymbol, machine.OpCallGo, machine.OpSyscall, machine.OpReturn, machine.OpTailCall,
		machine.OpBarrier, machine.OpVZeroAll, machine.OpLiteralData, machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop, machine.OpJumpTable, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpStore64, machine.OpStore8, machine.OpStore16, machine.OpStore32, machine.OpStoreAddress, machine.OpStoreOffset, machine.OpPrefetch, machine.OpHint, machine.OpSaveCondition, machine.OpRestoreCondition, machine.OpSetCount:
		return false
	}
	return (p.Op != machine.OpVector || p.Arithmetic != ir.OpVStore) && (p.Op != machine.OpAtomic || p.Arithmetic != ir.OpAtomicStore)
}

func checkAllocationFrame(target machineTarget, ops []allocationFrameOp, slots int, protected map[physReg]bool) error {
	if len(ops) == 0 {
		return nil
	}
	if protected == nil {
		protected = map[physReg]bool{}
	}
	if target.ReturnAddress().InRegister() {
		protected[255] = true
	}
	arch := target.Architecture()
	trackImages := arch == "riscv64" || arch == "ppc64le" || arch == "loong64"
	needsImages := false
	starts := map[int]bool{0: true}
	for i, o := range ops {
		needsImages = needsImages || trackImages && singleInputs(o.ins) > 0
		for _, n := range o.targets {
			if n >= 0 && n < len(ops) {
				starts[n] = true
			}
		}
		if o.terminal || len(o.targets) > 0 {
			if i+1 < len(ops) {
				starts[i+1] = true
			}
		}
	}
	order := make([]int, 0, len(starts))
	for n := range starts {
		order = append(order, n)
	}
	slices.Sort(order)
	blocks := make([]allocationFrameBlock, len(order))
	byStart := map[int]int{}
	for i, n := range order {
		end := len(ops)
		if i+1 < len(order) {
			end = order[i+1]
		}
		blocks[i] = allocationFrameBlock{first: n, end: end}
		byStart[n] = i
	}
	for i := range blocks {
		b := &blocks[i]
		last := ops[b.end-1]
		for _, n := range last.targets {
			if j, ok := byStart[n]; ok {
				b.succ = append(b.succ, j)
			}
		}
		if !last.terminal && i+1 < len(blocks) {
			b.succ = append(b.succ, i+1)
		}
	}
	states := make([]*allocationFrameState, len(blocks))
	entry := &allocationFrameState{slots: make([]int16, slots), addressSlots: make([]uint8, slots)}
	for i := range entry.slots {
		entry.slots[i] = -1
	}
	for i := range entry.regs {
		entry.regs[i] = int16(i + 1)
		entry.highs[i] = int16(i + 1)
	}
	if needsImages {
		entry.images = make(nonSingleImages, imageSlotBase+slots)
		for r := range entry.regs {
			entry.images[r] = !backend.IsVectorRegister(physReg(r))
		}
	}
	states[0] = entry
	queue := []int{0}
	queued := make([]bool, len(blocks))
	queued[0] = true
	fail := func(pos int, where, what string) error {
		allocationCheckTotals.findings.Add(1)
		if os.Getenv("NYANJIT_ALLOC_CHECK_TRACE") != "" {
			for j := max(0, pos-12); j <= pos; j++ {
				fmt.Fprintf(os.Stderr, "CHECK frame %d %+v words=%d incoming=%v\n", j, ops[j].ins, ops[j].words, ops[j].incoming)
			}
		}
		return fmt.Errorf("%w: %s finalized position %d: %s lost %s", errAllocationCheck, target.Architecture(), pos, where, what)
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		queued[n] = false
		in := states[n]
		st := &allocationFrameState{images: slices.Clone(in.images), regs: in.regs, highs: in.highs, slots: slices.Clone(in.slots), addressRegs: in.addressRegs, addressSlots: slices.Clone(in.addressSlots)}
		b := blocks[n]
		for i := b.first; i < b.end; i++ {
			o := ops[i]
			p := o.ins
			for _, s := range o.saves {
				st.slots[s[1]] = st.regs[s[0]]
			}
			if st.images != nil {
				if r := st.images.step(&o, arch == "loong64"); r != backend.NoRegister {
					return fail(i, target.RegisterName(r), "native binary32 image")
				}
			}
			// The stack-address backstop: no stack area's address is
			// reloaded from a slot it was spilled to before a Go-managed
			// call, which may have moved the stack. Only OpSlotAddress's
			// own result, and its copies, are tracked.
			address := false
			switch p.Op {
			case machine.OpMove:
				address = st.addressRegs[p.B]
			case machine.OpSpill:
				for k := range o.words {
					if j := p.Slot + k; j >= 0 && j < len(st.addressSlots) {
						st.addressSlots[j] = 0
						if st.addressRegs[p.A] {
							st.addressSlots[j] = frameAddress
						}
					}
				}
			case machine.OpReload:
				for k := range o.words {
					if j := p.Slot + k; j >= 0 && j < len(st.addressSlots) && st.addressSlots[j] != 0 {
						if st.addressSlots[j] == frameStale {
							return fail(i, fmt.Sprintf("slot %d", j), "a stack area's address spilled before a Go-managed call (stack-address rule)")
						}
						address = true
					}
				}
			default:
				address = o.slotAddress
			}
			if o.faultEntry {
				st.regs[p.A], st.highs[p.A] = faultToken, 0
			}
			if o.managedCall {
				for j, a := range st.addressSlots {
					if a == frameAddress {
						st.addressSlots[j] = frameStale
					}
				}
			}
			if frameDefines(p) {
				st.addressRegs[p.A] = address
			}
			if o.managedCall {
				st.addressRegs = [256]bool{}
			}
			switch p.Op {
			case machine.OpMove, machine.OpFloatMove, machine.OpVectorMove:
				st.regs[p.A] = st.regs[p.B]
				st.highs[p.A] = st.highs[p.B]
			case machine.OpSpill, machine.OpFloatSpill, machine.OpVectorSpill, machine.OpSaveCFloat, machine.OpSaveCVector:
				for k := range o.words {
					j := p.Slot + k
					if j >= 0 && j < len(st.slots) {
						st.slots[j] = st.regs[p.A]
						if o.rawStorage && k > 0 {
							st.slots[j] = st.highs[p.A]
						}
					}
				}
			case machine.OpReload, machine.OpFloatReload, machine.OpVectorReload, machine.OpRestoreCFloat, machine.OpRestoreCVector:
				if o.incoming {
					st.regs[p.A] = 0
					st.highs[p.A] = 0
					break
				}
				tok := int16(0)
				for k := range o.words {
					j := p.Slot + k
					if j < 0 || j >= len(st.slots) || (st.slots[j] < 0 && (!o.rawStorage || k == 0)) {
						return fail(i, fmt.Sprintf("slot %d", j), "definitely initialized spill contents")
					}
					if k == 0 {
						tok = st.slots[j]
					} else if st.slots[j] != tok {
						tok = 0
					}
				}
				if o.faultRead && tok != faultToken {
					return fail(i, fmt.Sprintf("slot %d", p.Slot), "the fault address the resuming handler passed")
				}
				st.regs[p.A] = tok
				st.highs[p.A] = 0
				if o.rawStorage && o.words > 1 {
					st.highs[p.A] = st.slots[p.Slot+1]
				}
			case machine.OpSaveLink:
				if p.Slot >= 0 && p.Slot < len(st.slots) {
					st.slots[p.Slot] = st.regs[255]
				}
			case machine.OpRestoreLink:
				if p.Slot < 0 || p.Slot >= len(st.slots) || st.slots[p.Slot] < 0 {
					return fail(i, fmt.Sprintf("slot %d", p.Slot), "saved link-register contents")
				}
				st.regs[255] = st.slots[p.Slot]
			case machine.OpFrameEnter:
				if p.Imm > 0 {
					st.regs[254] = st.regs[255]
				}
			case machine.OpVZeroAll:
				for r := range uint8(16) {
					st.regs[backend.VectorRegister(r)] = 0
				}
			case machine.OpFrameLeave:
				st.regs[255] = st.regs[254]
			case machine.OpCallC, machine.OpCallSymbol, machine.OpCallGo, machine.OpSyscall:
				if p.Op != machine.OpSyscall && target.ReturnAddress().InRegister() {
					st.regs[255] = 0
				}
				clobbers := allocationIndependentClobbers(target, p)
				if o.call != nil {
					clobbers = o.call.clobbers
				}
				for _, r := range clobbers {
					if st.images != nil {
						st.images[r] = !backend.IsVectorRegister(r)
					}
					st.regs[r] = 0
				}

			case machine.OpReturn, machine.OpTailCall:
				// All link-register targets expand a framed tail call into
				// FrameLeave followed by the indirect branch. There is no
				// separate FrameLeave instruction in the physical stream.
				if p.Op == machine.OpTailCall && p.Imm != 0 && target.ReturnAddress().InRegister() {
					st.regs[255] = st.regs[254]
				}
				for r := range protected {
					if st.regs[r] != int16(int(r)+1) {
						name := target.RegisterName(r)
						if r == 255 {
							name = "link register"
						}
						return fail(i, name, "entry callee-saved register contents")
					}
				}
			case machine.OpConst, machine.OpSymbol, machine.OpLiteralLoad, machine.OpSlotAddress, machine.OpLiteralAddress, machine.OpLoadIncoming:
				st.regs[p.A] = 0
				st.highs[p.A] = 0
			case machine.OpBarrier, machine.OpLiteralData, machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop, machine.OpJumpTable, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpStore64, machine.OpStore8, machine.OpStore16, machine.OpStore32, machine.OpStoreAddress, machine.OpStoreOffset, machine.OpPrefetch, machine.OpHint, machine.OpSaveCondition, machine.OpRestoreCondition, machine.OpSetCount:
			default:
				if (p.Op != machine.OpVector || p.Arithmetic != ir.OpVStore) && (p.Op != machine.OpAtomic || p.Arithmetic != ir.OpAtomicStore) {
					st.regs[p.A] = 0
					st.highs[p.A] = 0
				}
			}
		}
		for _, next := range b.succ {
			changed := false
			if states[next] == nil {
				states[next] = &allocationFrameState{images: slices.Clone(st.images), regs: st.regs, highs: st.highs, slots: slices.Clone(st.slots), addressRegs: st.addressRegs, addressSlots: slices.Clone(st.addressSlots)}
				changed = true
			} else {
				dst := states[next]
				for j, bad := range st.images {
					if bad && !dst.images[j] {
						dst.images[j] = true
						changed = true
					}
				}
				// A slot that holds a stale address on any path stays
				// stale; a register keeps its mark only when every path
				// agrees.
				for j, v := range st.addressSlots {
					if v > dst.addressSlots[j] {
						dst.addressSlots[j] = v
						changed = true
					}
				}
				for r, v := range st.addressRegs {
					if dst.addressRegs[r] && !v {
						dst.addressRegs[r] = false
						changed = true
					}
				}
				for r, v := range st.regs {
					if dst.regs[r] != v && dst.regs[r] != 0 {
						dst.regs[r] = 0
						changed = true
					}
				}
				for r, v := range st.highs {
					old := dst.highs[r]
					merged := old
					if old < 0 || v < 0 {
						merged = -1
					} else if old != v {
						merged = 0
					}
					if merged != old {
						dst.highs[r] = merged
						changed = true
					}
				}
				for j, v := range st.slots {
					old := dst.slots[j]
					merged := old
					if old < 0 || v < 0 {
						merged = -1
					} else if old != v {
						merged = 0
					}
					if merged != old {
						dst.slots[j] = merged
						changed = true
					}
				}
			}
			if changed && !queued[next] {
				queue = append(queue, next)
				queued[next] = true
			}
		}
	}
	return nil
}

// checkBaselineResolved checks that the engine read every native width as
// the target's pointer width (native.go): no record, entry word, call
// Signature or effect keeps NativeWidth; and what resolution also writes:
// a constant record fits its width, and a sign extension extends from 8,
// 16 or 32 bits.
func checkBaselineResolved(e *baselineEngine) error {
	for i := range e.recs {
		r := &e.recs[i]
		if r.bits == ir.NativeWidth || r.op == ir.OpSignExtend && r.imm == uint64(ir.NativeWidth) {
			return fmt.Errorf("%w: %s: record %d keeps a native width", errAllocationCheck, e.target.architecture, i)
		}
		if r.op == ir.OpConst && r.fl&rfSymbol == 0 && r.bits < 64 && r.imm>>r.bits != 0 {
			return fmt.Errorf("%w: %s: constant record %d (%#x) exceeds %d bits", errAllocationCheck, e.target.architecture, i, r.imm, r.bits)
		}
		if r.op == ir.OpSignExtend && r.imm != 8 && r.imm != 16 && r.imm != 32 {
			return fmt.Errorf("%w: %s: record %d sign-extends from %d bits", errAllocationCheck, e.target.architecture, i, r.imm)
		}
	}
	for _, v := range e.vars {
		if v.bits == ir.NativeWidth {
			return fmt.Errorf("%w: %s: a Var keeps a native width", errAllocationCheck, e.target.architecture)
		}
	}
	signatures := []*abi.Signature{&e.entry}
	for i := range e.multiCalls {
		signatures = append(signatures, &e.multiCalls[i].sig)
	}
	for i := range e.effects {
		signatures = append(signatures, &e.effects[i].Signature)
	}
	for _, sig := range signatures {
		if signatureNative(sig) {
			return fmt.Errorf("%w: %s: a Signature keeps a native word", errAllocationCheck, e.target.architecture)
		}
	}
	return nil
}

// The fast path skips alignment when analysis found no back edge. Check
// that decision against the physical branches without changing the code.
func (e *baselineEngine) checkSkippedLoopPadding(pro []bPhys) error {
	n := int(e.alloc.labels)
	e.emit.labels = growInt32(e.emit.labels, 3*n)[:n]
	if _, padded := baselineReserveLoopPaddingScratch(slices.Clone(pro), n, e.target.architecture, int(e.options.LoopAlignment), e.seqs, e.emit.labels); padded {
		return fmt.Errorf("%w: %s: baseline loop padding: a header without a back edge", errAllocationCheck, e.target.architecture)
	}
	return nil
}
