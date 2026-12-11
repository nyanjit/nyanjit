package compile

import (
	"fmt"
	"math/bits"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// terminateSwitch lowers block b's TermSwitch to a compare tree, as the
// optimized tier does (switch_lower.go): one unsigned bounds comparison sends
// the selector to the default, then a binary search on the bounds of the
// coalesced case ranges picks the destination. Every destination edge goes
// through edge: the first arriving edge fixes the block's entry state, and
// an edge with moves goes through a stub that holds them. Each fallthrough
// of a comparison starts a label of its own, so that a hardened function
// has a barrier on both of its paths. A dense switch jumps through a table
// instead (switchTable).
func (e *baselineEngine) terminateSwitch(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	args := e.args[blk.argStart : blk.argStart+blk.nArgs]
	if cap(e.caseDest) < len(e.blocks) {
		e.caseDest = make([]int32, len(e.blocks))
	}
	dest := e.caseDest[:len(e.blocks)]
	for _, t := range e.cases[blk.succStart : blk.succStart+blk.nSucc] {
		e.edge(b, t, args)
		dest[t] = e.blocks[t].label
		if len(a.moves) != 0 {
			stub := e.newLabel()
			main := a.out
			a.out = &a.stubs
			e.put(bPhys{k: pkLabel, imm: uint64(stub)})
			e.resolveMoves()
			e.put(bPhys{k: pkJump, d: forwardStub(b, t), imm: uint64(dest[t])})
			a.out = main
			dest[t] = stub
		}
	}
	next := int32(-1)
	if a.next >= 0 {
		next = e.blocks[a.next].label
	}
	selector := blk.result
	bits := e.valueBits(selector)
	cases := e.cases[blk.caseStart : blk.caseStart+blk.nCases]
	e.ranges = switchRanges(e.ranges[:0], cases, bits)
	for i := range e.ranges {
		e.ranges[i].label = int(dest[e.ranges[i].label])
	}
	if e.switchTable(blk, cases, dest, bits) {
		a.flags = true
		return
	}
	compare := func(cond ir.BranchCondition, k uint64, t, f, next int32) {
		e.branchCompare(&bPred{kind: ir.PredicateCompare, cond: cond, value: selector, other: noValue, imm: int64(k)}, t, f, next)
	}
	if switchHasDefault(len(cases), bits) {
		if len(e.ranges) == 1 {
			compare(ir.BranchAboveEqual, uint64(len(cases)), dest[blk.to], int32(e.ranges[0].label), next)
		} else {
			fall := e.newLabel()
			compare(ir.BranchAboveEqual, uint64(len(cases)), dest[blk.to], fall, fall)
			e.put(bPhys{k: pkLabel, imm: uint64(fall)})
			e.switchTree(compare, 0, len(e.ranges)-1, next)
		}
	} else {
		e.switchTree(compare, 0, len(e.ranges)-1, next)
	}
	a.flags = true
}

// switchTree emits the search of e.ranges[lo..hi], whose labels are edge
// labels; next is the label that follows the code.
func (e *baselineEngine) switchTree(compare func(ir.BranchCondition, uint64, int32, int32, int32), lo, hi int, next int32) {
	if lo == hi {
		if t := int32(e.ranges[lo].label); t != next {
			e.put(bPhys{k: pkJump, imm: uint64(t)})
		}
		return
	}
	mid := (lo + hi + 1) / 2
	bound := e.ranges[mid].start
	left, right := int32(e.ranges[lo].label), int32(e.ranges[hi].label)
	switch {
	case lo == mid-1 && mid == hi:
		compare(ir.BranchBelow, bound, left, right, next)
	case lo == mid-1:
		fall := e.newLabel()
		compare(ir.BranchBelow, bound, left, fall, fall)
		e.put(bPhys{k: pkLabel, imm: uint64(fall)})
		e.switchTree(compare, mid, hi, next)
	case mid == hi:
		fall := e.newLabel()
		compare(ir.BranchBelow, bound, fall, right, fall)
		e.put(bPhys{k: pkLabel, imm: uint64(fall)})
		e.switchTree(compare, lo, mid-1, next)
	default:
		lower, upper := e.newLabel(), e.newLabel()
		compare(ir.BranchBelow, bound, lower, upper, upper)
		e.put(bPhys{k: pkLabel, imm: uint64(upper)})
		e.switchTree(compare, mid, hi, lower)
		e.put(bPhys{k: pkLabel, imm: uint64(lower)})
		e.switchTree(compare, lo, mid-1, next)
	}
}

// switchTable emits block blk's switch as machine.OpJumpTable when it is
// dense by the SSA pipeline's thresholds (switch_lower.go: at least
// switchTableRanges ranges in e.ranges, starting at least
// switchTableDensity of the cases the selector's width reaches), and
// reports whether it did. As there, hardened code keeps the compare tree,
// since an indirect jump is what branch-target injection steers, and so
// does a selector wider than the target's registers (386). The table holds
// an entry per reachable case and the default last: OpJumpTable clamps the
// selector to it without a branch. Every edge's moves run in stubs after
// the jump, so a register free here holds nothing a successor reads; the
// architecture picks the index and the temporary (baselineJumpTabler),
// and without them the switch stays a tree. dest gives each successor
// block's edge label; width is the selector's. The instruction, its Table
// holding labels, is kept with the checkpoint sequences (e.seqs), which
// units keep for listings.
func (e *baselineEngine) switchTable(blk *bBlock, cases, dest []int32, width uint8) bool {
	if e.options.Harden || width > switchRegisterBits(e.target.architecture) {
		return false
	}
	entries := min(uint64(len(cases)), switchEntries(width))
	if len(e.ranges) < switchTableRanges || float64(len(e.ranges)) < switchTableDensity*float64(entries) {
		return false
	}
	selector := blk.result
	sel := e.alloc.vs[selector].reg
	if sel >= 0 && regBank(sel) != bankGP {
		sel = noReg
	}
	index, temporary, ok := e.arch.(baselineJumpTabler).jumpTableRegisters(e, sel)
	if !ok {
		return false
	}
	if index != sel {
		e.load(index, selector)
	}
	e.alloc.used |= regBit(index) | regBit(temporary)
	table := make([]int, 0, entries+1)
	for _, t := range cases[:entries] {
		table = append(table, int(dest[t]))
	}
	table = append(table, int(dest[blk.to]))
	ins := machine.Instruction{Op: machine.OpJumpTable, A: breg(index), B: breg(temporary), Table: table}
	// The size of the whole expansion, from the target's sizes (the labels
	// stand for PCs); a table entry is a 32-bit offset on every target.
	n := 4 * len(table)
	head := e.sequenceTarget().Size(ins) - n
	e.seqs = append(e.seqs, bSequence{ins: []machine.Instruction{ins}})
	e.put(bPhys{k: pkJumpTable, a: index, b: temporary, imm: uint64(len(e.seqs) - 1), sz: uint8(head)})
	for ; n > 0; n -= baselineDataChunk {
		e.put(bPhys{k: pkData, sz: uint8(min(n, baselineDataChunk))})
	}
	return true
}

// baselineDataChunk is the most bytes a pkData record holds: a multiple of
// every target's instruction size.
const baselineDataChunk = 252

// jumpTableLabels returns the labels of pkJumpTable p's entries, the
// default last, from seqs.
func jumpTableLabels(seqs []bSequence, p *bPhys) []int {
	return seqs[p.imm].ins[0].Table
}

// jumpTableInstruction returns pkJumpTable p as machine.OpJumpTable whose
// entries are the PCs of their labels, in a buffer reused across calls.
func (e *baselineEngine) jumpTableInstruction(p *bPhys, labels []int32) (machine.Instruction, error) {
	if p.imm >= uint64(len(e.seqs)) || len(e.seqs[p.imm].ins) != 1 {
		return machine.Instruction{}, fmt.Errorf("baseline: jump table %d: %w", p.imm, ErrInvalidFunction)
	}
	ins := e.seqs[p.imm].ins[0]
	out := e.emit.tableTargets[:0]
	for _, l := range ins.Table {
		out = append(out, int(labels[l]))
	}
	e.emit.tableTargets = out
	ins.Table = out
	return ins, nil
}

// encodeJumpTable encodes pkJumpTable p at pc through a, its table
// included, and checks the size against its records'.
func encodeJumpTable(e *baselineEngine, a machine.Assembler, p *bPhys, pc int, labels []int32) error {
	ins, err := e.jumpTableInstruction(p, labels)
	if err != nil {
		return err
	}
	before := a.AssembledSize()
	a.SetPC(pc)
	if err := machine.Visit(ins, a); err != nil {
		return err
	}
	if checked, ok := a.(interface{ Err() error }); ok {
		if err := checked.Err(); err != nil {
			return err
		}
	}
	if n, want := a.AssembledSize()-before, int(p.sz)+4*len(ins.Table); n != want {
		return fmt.Errorf("baseline: a jump table encoded %d bytes, sized %d: %w", n, want, ErrInvalidFunction)
	}
	return nil
}

// freeJumpTableRegister returns a free allocatable general register outside
// avoid for a jump table's index or temporary, or noReg: caller-saved ones
// first, then callee-saved ones the function already saves, then any.
func (e *baselineEngine) freeJumpTableRegister(avoid uint64) int8 {
	a := &e.alloc
	free := a.free & e.m.allocatable & bankMaskGP &^ a.pinned &^ avoid
	for _, m := range [...]uint64{free &^ e.m.saved, free & a.used, free} {
		if m != 0 {
			return int8(bits.TrailingZeros64(m))
		}
	}
	return noReg
}
