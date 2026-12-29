package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/ir"
)

// Faulting accesses (ir.TermAccess and ir.OpFaultAddress, docs/ir.md §4.13,
// docs/fault-tables.md) are lowered by the baseline engine only, at both
// tiers, in every context but ContextGoManaged. The SSA pipeline and the
// Emitter refuse them (checkpointCode).
//
// A segment that ends with a TermAccess ends with a load, store or atomic
// operation, its last record, and has two edges: To, taken when the access
// completes, and Other, the fault edge. The engine lowers the access like any other record
// and then, before the block's terminator touches anything, the fault edge
// from the allocation state at that point. That is the state at the access:
// every value live on the fault edge is live past the access (it is live out
// of the block), so the access's destination cannot take its register, and
// a value the destination evicts is stored before the access; the access's
// own value is not live on the fault edge. The edge's moves, when it needs
// any, go to a stub after the epilogue, like a branch's taken edge;
// otherwise the fault target is the handler block itself. Zero-size labels
// around the access's instruction records give the PC range that faults
// there. Inside it the code writes only the access's destination and the
// target's scratch registers, which hold no value across records.
//
// An atomic operation is one record, which the target's assembler expands
// (machine.OpAtomic): its fences, its load-reserved/store-conditional or
// compare-exchange loop and the expansion's own moves of its result all lie
// in the range, and any of its accesses may fault. Besides the destination the expansion writes
// only fixed temporaries, which lowerAtomic keeps free of live values, and
// scratch registers, with one exception: a 64-bit atomic on 386 saves EBX
// and ESI, which its CMPXCHG8B or MOVQ form writes, to a pool slot and
// restores them after it (i386LowerAtomic). Its fault edge therefore goes
// through a stub that reloads both from that slot first (i386AtomicSave).
//
// The signal handler that resumes the function passes the fault address in
// the carrier register (faultCarrier), the engine's transit register (ECX on
// 386), which no value occupies at the access. A handler block that reads it
// (OpFaultAddress) is entered through a stub on each fault edge whose first
// instruction stores the carrier in the function's fault slot, before any
// move that may use the transit register; OpFaultAddress reloads it from
// there.

// bFault is one fault table entry: the labels around the access's
// instructions and the fault target's label.
type bFault struct{ start, end, target int32 }

// baselineFaults is the engine's state for faulting accesses.
type baselineFaults struct {
	// any: some segment ends with a TermAccess.
	any bool
	// entries are the fault table's entries; reads the OpFaultAddress
	// records.
	entries []bFault
	reads   []uint32
	// slot is the fault slot, or -1 before the first stub needs it.
	slot int32
}

// table returns a copy of the entries for the unit, or nil without any.
func (f *baselineFaults) table() *[]bFault {
	if len(f.entries) == 0 {
		return nil
	}
	entries := slices.Clone(f.entries)
	return &entries
}

func (f *baselineFaults) reset() {
	f.any, f.entries, f.reads, f.slot = false, f.entries[:0], f.reads[:0], -1
}

// FaultTable lists the faulting accesses (ir.TermAccess) of a unit's code.
type FaultTable struct {
	// AddressRegister is the DWARF number of the register in which a signal
	// handler that resumes at a Target passes the fault address: 16 (X16) on
	// arm64, 11 (R11) on amd64, 1 (ECX) on 386, 28 (T3) on riscv64, 12 (R12)
	// on loong64 and ppc64le.
	AddressRegister uint16
	// Entries are sorted by Start and do not overlap.
	Entries []FaultEntry
}

// FaultEntry is one access: a fault at an offset in [Start, End) resumes at
// Target, with every register as at the fault except the PC and
// AddressRegister. Offsets are bytes from the start of the unit's code,
// final once Lower returns (as FrameTable's).
type FaultEntry struct {
	Start, End, Target int
}

// FaultTable returns u's fault table; empty without faulting accesses. It
// returns ErrInvalidFunction for a nil Unit.
func (u *Unit) FaultTable() (FaultTable, error) {
	if u == nil {
		return FaultTable{}, ErrInvalidFunction
	}
	arch := targetArchitecture(u.options)
	if u.baseline != nil {
		arch = u.baseline.architecture
	}
	if arch == "ebpf" {
		return FaultTable{}, unsupportedf("a fault table on ebpf, which has no signals")
	}
	if arch == "wasm" {
		return FaultTable{}, unsupportedf("a fault table on wasm, whose traps do not resume")
	}
	table := FaultTable{AddressRegister: faultAddressRegister(arch)}
	if bu := u.baseline; bu != nil && bu.faults != nil {
		table.Entries = make([]FaultEntry, 0, len(*bu.faults))
		for _, f := range *bu.faults {
			table.Entries = append(table.Entries, FaultEntry{Start: int(bu.labels[f.start]), End: int(bu.labels[f.end]), Target: int(bu.labels[f.target])})
		}
		slices.SortFunc(table.Entries, func(x, y FaultEntry) int { return x.Start - y.Start })
	}
	return table, nil
}

// faultAddressRegister is the DWARF number of architecture's carrier
// register (faultCarrier).
func faultAddressRegister(architecture string) uint16 {
	switch architecture {
	case "arm64":
		return 16
	case "amd64":
		return 11
	case "386":
		return 1
	case "riscv64":
		return 28
	}
	return 12 // loong64 and ppc64le
}

// faultCarrier is the register in which the resuming signal handler
// passes the fault address: the transit register, which no value
// occupies, or ECX on 386, which the engine does not allocate (its transit
// register is XMM0).
func (e *baselineEngine) faultCarrier() int8 {
	if e.target.architecture == "386" {
		return x86ECX
	}
	return e.m.transit
}

// faultAccessOp reports whether o, a record's opcode, may end an access
// segment.
func faultAccessOp(o ir.Opcode) bool {
	switch o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64, bOpVLoad, bOpVStore,
		ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		return true
	}
	return false
}

// i386AtomicSave returns the slot in which access record p, a 64-bit atomic
// on 386, saves EBX and ESI (i386LowerAtomic), or -1 for any other record.
func (e *baselineEngine) i386AtomicSave(p *bPhys) int64 {
	if e.target.architecture != "386" || p.k != pkOp || p.w != 64 || ir.Opcode(p.sub) < ir.OpAtomicLoad || ir.Opcode(p.sub) > ir.OpAtomicCompareSwap {
		return -1
	}
	return int64(p.imm >> 24 & 0xffff)
}

// accessSub is the sub of the instruction records of access op o.
func accessSub(o ir.Opcode) uint8 {
	switch o {
	case bOpVLoad:
		return uint8(ir.OpVLoad)
	case bOpVStore:
		return uint8(ir.OpVStore)
	}
	return uint8(o)
}

// splitAccessError is the refusal of a faulting access that lowering
// splits into several accesses (stage 2).
func splitAccessError(o ir.Opcode) error {
	return unsupportedf("a faulting %v that lowering splits into several accesses", o)
}

// accessTerminator records block b's TermAccess step, as terminator records
// the others: its two edges. source is the access's opcode as the segment
// arrived, before any scalarization.
func (e *baselineEngine) accessTerminator(b int32, step *ir.ControlStep, source ir.Opcode) error {
	blk := &e.blocks[b]
	blk.term = step.Term
	blk.scopeEnd = e.scopeStack[len(e.scopeStack)-1]
	if blk.end == blk.first || !faultAccessOp(e.recs[blk.end-1].op) {
		if source == ir.OpVLoad || source == ir.OpVStore {
			return splitAccessError(source)
		}
		return baselineInvalid(-1, 0, "segment %d ends its access step without a load, store or atomic operation", b)
	}
	if e.f.Context == ContextGoManaged {
		return unsupportedf("faulting accesses in a Go-managed function")
	}
	var err error
	if blk.to, blk.argStart, err = e.recordEdge(b, step.To, step.Args); err != nil {
		return err
	}
	blk.nArgs = uint32(len(step.Args))
	if blk.other, blk.argOther, err = e.recordEdge(b, step.Other, step.OtherArgs); err != nil {
		return err
	}
	blk.nOther = uint32(len(step.OtherArgs))
	for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
		if v == blk.end-1 {
			return baselineInvalid(-1, 0, "segment %d passes its access's value on the fault edge", b)
		}
	}
	e.fault.any = true
	return nil
}

// faultAddress records OpFaultAddress id (ins), a value of the native width.
func (e *baselineEngine) faultAddress(id int, ins *ir.Instruction) error {
	if bits := e.recs[id].bits; bits != e.ptrBits {
		return fmt.Errorf("OpFaultAddress at value %d has %d bits on %s, whose pointers have %d: %w", id, bits, e.target.architecture, e.ptrBits, ErrBackendLimit)
	}
	if e.f.Context == ContextGoManaged {
		return unsupportedf("faulting accesses in a Go-managed function")
	}
	e.fault.reads = append(e.fault.reads, uint32(id))
	return nil
}

// checkFaults checks, once the blocks' predecessors are known, what the
// engine relies on: each access step's edges differ, and each OpFaultAddress
// is its block's first record after the label parameters, in a block that
// only fault edges enter.
func (e *baselineEngine) checkFaults() error {
	a := &e.alloc
	if e.fault.any {
		for b := range e.blocks {
			if blk := &e.blocks[b]; blk.term == ir.TermAccess && blk.to == blk.other {
				return baselineInvalid(-1, 0, "segment %d continues and faults to the same block", b)
			}
		}
	}
	for _, v := range e.fault.reads {
		b := int32(e.vblock[v])
		blk := &e.blocks[b]
		for i := blk.first; i < v; i++ {
			if e.recs[i].op != ir.OpLabelParam {
				return baselineInvalid(int(v), ir.OpFaultAddress, "OpFaultAddress must be its block's first instruction after its label parameters")
			}
		}
		if !blk.reach {
			continue
		}
		if b == 0 {
			return baselineInvalid(int(v), ir.OpFaultAddress, "OpFaultAddress in the entry block")
		}
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if q := &e.blocks[p]; q.term != ir.TermAccess || q.other != b {
				return baselineInvalid(int(v), ir.OpFaultAddress, "an edge other than a fault edge enters the block of an OpFaultAddress")
			}
		}
	}
	return nil
}

// checkAccessValues applies the value rule (accessValueUse) to each use of
// an access's value in another block, which analyzeUses recorded.
func (e *baselineEngine) checkAccessValues() error {
	a := &e.alloc
	for _, cu := range a.crossUses {
		u, v := int32(cu>>32), a.cross[uint32(cu)]
		d := int32(e.vblock[v])
		if blk := &e.blocks[d]; blk.term == ir.TermAccess && v == blk.end-1 && !e.accessValueUse(v, d, u) {
			return baselineInvalid(-1, 0, "value %d, an access's, is used where its normal edge does not dominate", v)
		}
	}
	return nil
}

// accessValueUse checks a use, in block u, of the value v of the access
// that ends block d: the value is defined on the access's normal edge
// only, so u must be that edge's block, which the edge enters alone, or a
// block it dominates.
func (e *baselineEngine) accessValueUse(v uint32, d, u int32) bool {
	a := &e.alloc
	t := e.blocks[d].to
	if a.predStart[t+1]-a.predStart[t] != 1 {
		return false
	}
	return t == u || e.blocks[t].reach && e.dominates(t, u)
}

// lowerAccess lowers block b's access, its last record, then the fault edge
// from the state at the access.
func (e *baselineEngine) lowerAccess(b int32) error {
	a := &e.alloc
	blk := &e.blocks[b]
	i := blk.end - 1
	// Homes the edges may overwrite are vacated before the access, so that
	// both edges leave from the same locations (terminate does this for a
	// branch before its comparison).
	e.forEachEndPart(b, func(p int32) {
		if a.varDirty[p] && e.partLiveOut(b, p) {
			e.vacate(p)
		}
	})
	if allocationCheckEnabled {
		e.allocationRecord(i)
	}
	mark := len(*a.out)
	if err := e.lowerRecord(i); err != nil {
		return err
	}
	// The access's own instruction records: from the first to the last
	// record of its opcode. Reloads of its operands and evictions come
	// before them; what follows them writes only the destination.
	r := &e.recs[i]
	out := *a.out
	first, last := -1, -1
	for j := mark; j < len(out); j++ {
		switch p := &out[j]; p.k {
		case pkMemory, pkOp, pkOpImm, pkVector:
			if p.sub == accessSub(r.op) {
				if first < 0 {
					first = j
				}
				last = j
			}
		}
	}
	if first < 0 {
		return fmt.Errorf("baseline: access %d (%v) lowers to no recognizable access: %w", i, r.op, ErrUnsupported)
	}
	save := e.i386AtomicSave(&out[first])
	restored := uint64(0)
	if save >= 0 {
		restored = regBit(x86EBX) | regBit(x86ESI)
	}
	start, end := e.newLabel(), e.newLabel()
	out = slices.Insert(out, last+1, bPhys{k: pkLabel, imm: uint64(end)})
	out = slices.Insert(out, first, bPhys{k: pkLabel, imm: uint64(start)})
	*a.out = out
	// The fault edge, through a stub when it moves anything or its block
	// reads the fault address.
	stubStart := len(a.stubs)
	e.edge(b, blk.other, e.args[blk.argOther:blk.argOther+blk.nOther])
	if allocationCheckEnabled {
		if err := e.checkFaultEdge(b, out[first+1:], restored); err != nil {
			return err
		}
	}
	target := e.blocks[blk.other].label
	reads := e.readsFaultAddress(blk.other)
	if len(a.moves) != 0 || reads || save >= 0 {
		stub := e.newLabel()
		main := a.out
		a.out = &a.stubs
		e.put(bPhys{k: pkLabel, imm: uint64(stub)})
		if reads {
			// First, before any move may use the transit register.
			e.put(bPhys{k: pkSpill, w: e.ptrBits, a: e.faultCarrier(), imm: uint64(e.faultSlot())})
		}
		if save >= 0 {
			// The values of EBX and ESI at the access, which the
			// expansion may have overwritten before the fault.
			e.put(bPhys{k: pkReload, w: 32, a: x86EBX, imm: uint64(save)})
			e.put(bPhys{k: pkReload, sub: i386ReloadHigh, w: 32, a: x86ESI, imm: uint64(save)})
		}
		e.resolveMoves()
		e.put(bPhys{k: pkJump, d: forwardStub(b, blk.other), imm: uint64(target)})
		a.out = main
		target = stub
	}
	a.flags = a.flags || writesFlags(a.stubs[stubStart:])
	e.fault.entries = append(e.fault.entries, bFault{start: start, end: end, target: target})
	// The normal edge, as terminate lowers a jump; terminate does nothing
	// more for the block.
	e.edge(b, blk.to, e.args[blk.argStart:blk.argStart+blk.nArgs])
	e.resolveMoves()
	if blk.to != a.next {
		e.put(bPhys{k: pkJump, imm: uint64(e.blocks[blk.to].label)})
	}
	return nil
}

// readsFaultAddress reports whether block t's first record after its label
// parameters, or their copies, is a live OpFaultAddress.
func (e *baselineEngine) readsFaultAddress(t int32) bool {
	if len(e.fault.reads) == 0 {
		return false
	}
	tb := &e.blocks[t]
	for i := tb.first; i < tb.end; i++ {
		switch e.recs[i].op {
		case ir.OpLabelParam, bOpCopy:
			continue
		case ir.OpFaultAddress:
			return true
		}
		break
	}
	return false
}

// faultSlot returns the function's fault slot, assigning it on first use.
func (e *baselineEngine) faultSlot() int32 {
	if e.fault.slot < 0 {
		e.fault.slot = e.newSlot()
	}
	return e.fault.slot
}

// lowerFaultAddress lowers OpFaultAddress record i (r): its value is in the
// fault slot, which each fault edge into the block filled.
func (e *baselineEngine) lowerFaultAddress(i uint32, r *bRec) {
	dst := e.def(i, bankGP, 0)
	e.put(bPhys{k: pkReload, w: r.bits, a: dst, imm: uint64(e.faultSlot())})
	e.defined(i)
}

// faultCarrierDirect hands each handler the fault address in the carrier
// register itself on arm64, where the carrier is the transit register X16:
// when every stub that saves the carrier in the fault slot then moves only
// registers other than it before its jump, and every reload of the slot is
// the first record of its block (an OpFaultAddress, which only fault edges
// enter, checkFaults), the saves go, the reloads become moves from the
// carrier, and the slot is freed. Without the slot a call-free function
// may need no frame at all (arm64LeafTails). It runs before the frame is
// laid out.
func (e *baselineEngine) faultCarrierDirect() {
	a := &e.alloc
	if e.archID != archARM64 || e.fault.slot < 0 || e.options.Harden {
		return
	}
	carrier, slot := e.faultCarrier(), uint64(e.fault.slot)
	stubs := a.stubs
	for i := 0; i < len(stubs); i++ {
		p := &stubs[i]
		switch {
		case p.k == pkSpill && p.a == carrier && p.imm == slot:
			// The stub's moves up to its jump keep the carrier.
			for j := i + 1; ; j++ {
				if j == len(stubs) {
					return
				}
				q := &stubs[j]
				if q.k == pkJump {
					break
				}
				switch q.k {
				case pkMove:
					if q.a == carrier || q.b == carrier {
						return
					}
				case pkConst:
					// An FP register's constant is built in X16.
					if q.a == carrier || q.a >= fpBase {
						return
					}
				default:
					return
				}
			}
		case (p.k == pkSpill || p.k == pkReload) && p.imm == slot:
			return
		}
	}
	body := a.main[a.reserve:]
	reloads := a.stack[:0]
	for i := range body {
		if p := &body[i]; (p.k == pkReload || p.k == pkSpill) && p.imm == slot {
			if p.k == pkSpill || i == 0 || body[i-1].k != pkLabel || p.a >= fpBase {
				return
			}
			reloads = append(reloads, int32(i))
		}
	}
	a.stack = reloads[:0]
	out := stubs[:0]
	for _, p := range stubs {
		if p.k == pkSpill && p.a == carrier && p.imm == slot {
			continue
		}
		out = append(out, p)
	}
	a.stubs = out
	for _, i := range reloads {
		p := &body[i]
		*p = bPhys{k: pkMove, w: e.ptrBits, a: p.a, b: carrier}
		p.sz = uint8(e.arch.size(e, p))
	}
	if e.fault.slot == a.nslots-1 {
		a.nslots--
	}
	e.fault.slot = -1
}
