//go:build nyanjit_alloc_check

package compile

import (
	"fmt"
	"maps"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

type allocationSnapshot struct{ state allocationChecker }
type allocationProgramCheck struct {
	snapshot *allocationSnapshot
	calls    []allocationCallSummary
}

func (p allocationProgramCheck) allocationSnapshot() *allocationSnapshot { return p.snapshot }
func (p *physicalProgram) attachAllocationSnapshot(c *allocationChecker) {
	if c.err != nil {
		return
	}
	c.started = false
	if c.advance() != nil {
		return
	}
	state := *c
	state.homeChecks = nil
	state.emitter = nil
	state.alloc = nil
	state.program = machineProgram{}
	state.live, state.liveSet = nil, nil
	state.homes = maps.Clone(c.homes)
	p.snapshot = &allocationSnapshot{state: state}
}

// Source identities and physical contents come from the completed predecessor
// walk. The compiler's export-home map is checked against that state rather
// than used to manufacture it.
func newAllocationEdgeCheckerFromSnapshot(t machineTarget, e *physicalEmitter, ids []int, homes map[int]exportLocation, slots map[int]int, registers, destSlots []int, words []uint8, snapshot *allocationSnapshot) *allocationEdgeChecker {
	if snapshot == nil {
		return newAllocationEdgeChecker(t, e, ids, homes, slots, registers, destSlots, words)
	}
	state := snapshot.state
	// Edge code may write the destination's constant homes, which the source
	// block reserves; checkLoopConstantEdge checks those homes separately.
	state.loopHomes, state.loopRestores = nil, 0
	state.emitter = e
	state.cursor = len(e.machineStream().Instructions())
	state.slots = maps.Clone(state.slots)
	state.slotWrite = maps.Clone(state.slotWrite)
	state.widths = maps.Clone(state.widths)
	state.parts = maps.Clone(state.parts)
	state.composites = maps.Clone(state.composites)
	state.constants = maps.Clone(state.constants)
	state.constantValues = maps.Clone(state.constantValues)
	state.symbols = maps.Clone(state.symbols)
	state.homes = maps.Clone(state.homes)
	state.narrowed = maps.Clone(state.narrowed)
	state.literalTokens = maps.Clone(state.literalTokens)
	out := &allocationEdgeChecker{vm: &state, ids: ids, registers: registers, slots: destSlots, words: words, expected: make([][]uint64, len(ids))}
	out.seedImages(homes)
	for i, id := range ids {
		if id < 0 || id >= len(state.values) {
			state.err = state.fail("edge source", fmt.Sprintf("unknown predecessor SSA v%d", id), 1, 0)
			continue
		}
		value := state.values[id]
		n := max(1, int(words[i]))
		ts := make([]uint64, n)
		for k := range ts {
			if len(value) == 1 {
				ts[k] = state.part(value[0], k)
			} else if k < len(value) {
				ts[k] = value[k]
			}
		}
		out.expected[i] = ts
		h, ok := homes[id]
		if homes == nil {
			var exists bool
			h.Slot, exists = slots[id]
			h.Register = -1
			ok = exists
		}
		if !ok {
			state.err = state.fail("edge source", fmt.Sprintf("missing home for predecessor SSA v%d", id), 1, 0)
			continue
		}
		if h.Constant {
			continue
		}
		for k, want := range ts {
			got := state.slots[h.Slot+k]
			where := fmt.Sprintf("slot %d", h.Slot+k)
			if h.Register >= 0 {
				if k > 0 {
					break
				}
				got = state.regs[physReg(h.Register)]
				where = t.RegisterName(physReg(h.Register))
				if backend.IsVectorRegister(physReg(h.Register)) {
					want = state.combine(ts)
				}
			}
			if want != 0 && want != got {
				state.err = state.fail(where, fmt.Sprintf("exported predecessor SSA v%d word %d", id, k), want, got)
			}
		}
	}
	return out
}

func (p allocationProgramCheck) allocationCalls() []allocationCallSummary {
	if p.calls != nil {
		return p.calls
	}
	if p.snapshot != nil {
		return p.snapshot.state.callWitnesses
	}
	return nil
}
func (p *physicalProgram) setAllocationCalls(calls []allocationCallSummary) { p.calls = calls }
func allocationCallOp(p physicalInsn) bool {
	return p.Op == pCallC || p.Op == machine.OpCallSymbol || p.Op == pCallGo || p.Op == pSyscall
}

type allocationBaselineCheck struct {
	checkRecord uint32
	checkCalls  []allocationCallSummary
}

func (e *baselineEngine) resetAllocationContracts()  { e.checkRecord = noValue; e.checkCalls = nil }
func (e *baselineEngine) allocationRecord(id uint32) { e.checkRecord = id }
func (e *baselineEngine) recordAllocationContract(p bPhys) {
	if p.k != pkCall && p.k != pkSyscall {
		return
	}
	target := newMachineTarget(e.options)
	op := machine.OpCallC
	if p.k == pkSyscall {
		op = machine.OpSyscall
	} else if p.sub == uint8(ir.OpCallGo) {
		op = machine.OpCallGo
	}
	summary := allocationCallSummary{clobbers: allocationIndependentClobbers(target, physicalInsn{Op: op})}
	if p.k == pkCall && e.checkRecord < uint32(len(e.recs)) {
		r := &e.recs[e.checkRecord]
		if r.fl&rfEffect != 0 && r.imm < uint64(len(e.effects)) && (r.op == ir.OpCallC && op == machine.OpCallC || r.op == ir.OpCallGo && op == machine.OpCallGo) {
			summary = allocationCallSummary{clobbers: allocationContractClobbers(target, &e.effects[r.imm]), custom: true}
		}
	}
	e.checkCalls = append(e.checkCalls, summary)
}

func (e *allocationEdgeChecker) checkEntry(entry *allocationSnapshot) {
	if entry == nil || e.vm.err != nil {
		return
	}
	for i, slot := range e.slots {
		home, needed := entry.state.entryHomes[slot]
		if !needed {
			continue
		}
		if home.Register != e.registers[i] {
			e.vm.err = e.vm.fail("label entry", fmt.Sprintf("parameter %d edge register %d disagrees with actual initial Residency register %d", i, e.registers[i], home.Register), 1, 0)
			return
		}
	}
}

// Online has no direct-walk snapshot. Match its emitted calls to the
// selected operations in order before attaching the frame witnesses.
// Ordinary calls use the independent ABI model. Only an explicit effect
// can supply a narrower clobber set.
func (p *physicalProgram) checkOnlineCalls(target machineTarget, selected *machineProgram) error {
	var calls []allocationCallSummary
	next := 0
	for i := range p.code.count() {
		ins := p.code.at(i)
		if !allocationCallOp(ins) {
			continue
		}
		for next < len(selected.Instructions) && !isCall(selected.Instructions[next].Op) {
			next++
		}
		if next == len(selected.Instructions) {
			return fmt.Errorf("%w: unexpected Online call at instruction %d", errAllocationCheck, i)
		}
		call := &selected.Instructions[next]
		if call.Op == mCallC && ins.Op != pCallC && ins.Op != machine.OpCallSymbol || call.Op == mCallGo && ins.Op != pCallGo || call.Op == mSyscall && ins.Op != pSyscall {
			return fmt.Errorf("%w: Online call kind mismatch at instruction %d", errAllocationCheck, i)
		}
		calls = append(calls, allocationSummary(target, ins, call.Effect))
		next++
	}
	for ; next < len(selected.Instructions); next++ {
		if isCall(selected.Instructions[next].Op) {
			return fmt.Errorf("%w: missing Online call for selected instruction %d", errAllocationCheck, next)
		}
	}
	p.setAllocationCalls(calls)
	return nil
}
