//go:build nyanjit_alloc_check

package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// checkFaultEdge checks, in the allocation-check build, that the fault edge
// of block b, whose moves are pending, reads nothing that the access's
// instruction records (and what follows them in its lowering), ps, wrote:
// the state the edge leaves from is the state at the access.
func (e *baselineEngine) checkFaultEdge(b int32, ps []bPhys) error {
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
			if p.a >= 0 && (p.k != pkMemory && p.k != pkOp && p.k != pkOpImm && p.k != pkVector || ir.Opcode(p.sub).ProducesValue()) {
				written |= regBit(p.a)
			}
		}
	}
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
