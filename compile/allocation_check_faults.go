//go:build nyanjit_alloc_check

package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// checkFaultEdge checks, in the allocation-check build, that the fault edge
// of block b, whose moves are pending, reads nothing that the access's
// instruction records (and what follows them in its lowering), ps, wrote:
// the state the edge leaves from is the state at the access. An atomic
// record also writes its expansion's fixed temporaries, and a 64-bit one on
// 386 the registers it saves and restores, which the edge's stub restores
// (restored).
func (e *baselineEngine) checkFaultEdge(b int32, ps []bPhys, restored uint64) error {
	a := &e.alloc
	var written uint64
	slots := map[uint64]bool{}
	for k := range ps {
		p := &ps[k]
		switch p.k {
		case pkSpill, pkSpillPair:
			slots[p.imm] = true
			if p.k == pkSpillPair {
				slots[p.imm+1] = true
			}
		case pkLabel:
		default:
			if o := ir.Opcode(p.sub); p.k == pkOp && o >= ir.OpAtomicLoad && o <= ir.OpAtomicCompareSwap {
				written |= atomicFixedMask(e.target.architecture, o, p.w)
				if e.target.architecture == "386" && p.w == 64 {
					written |= regBit(x86EAX) | regBit(x86ECX) | regBit(x86EDX) | regBit(x86EBX) | regBit(x86ESI)
				}
			}
			if p.a >= 0 && (p.k != pkMemory && p.k != pkOp && p.k != pkOpImm && p.k != pkVector || ir.Opcode(p.sub).ProducesValue()) {
				written |= regBit(p.a)
			}
		}
	}
	written &^= restored
	scratch := regBit(e.m.transit) | regBit(e.m.cycle) | regBit(e.m.scratchFP) | regBit(e.faultCarrier())
	read := func(loc int16) error {
		switch {
		case loc >= 0 && loc < bSlotLoc && written&^scratch&regBit(int8(loc)) != 0:
			return fmt.Errorf("%w: %s: fault edge of block %d reads register %d, which its access wrote", errAllocationCheck, e.target.architecture, b, loc)
		case loc >= bSlotLoc && slots[uint64(loc-bSlotLoc)]:
			return fmt.Errorf("%w: %s: fault edge of block %d reads slot %d, which its access wrote", errAllocationCheck, e.target.architecture, b, loc-bSlotLoc)
		}
		return nil
	}
	moved := map[int16]bool{}
	for _, m := range a.moves {
		moved[m.dst] = true
		if err := read(m.src); err != nil {
			return err
		}
	}
	// Entries the edge leaves in place are read where they are.
	tb := &e.blocks[e.blocks[b].other]
	for _, en := range a.states[tb.stateStart : tb.stateStart+tb.stateN] {
		if !moved[en.loc] {
			if err := read(en.loc); err != nil {
				return err
			}
		}
	}
	return nil
}
