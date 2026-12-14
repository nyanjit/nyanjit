package compile

import (
	"cmp"
	"slices"

	"github.com/nyanjit/nyanjit/backend/regalloc"
)

// edgeTransferPlan keeps the emitter's physical-register view of an
// architecture-independent transfer plan.
type edgeTransferPlan struct {
	scratch               physReg
	saveConversionScratch bool
	scratchSave           int
	snapshots             map[int]int
	registerCycle         int
	slots                 int
}

// plannedEdge is an edge's transfer plan, kept from sizing for emission.
type plannedEdge struct {
	plan edgeTransferPlan
	ok   bool
}

// edgeRegisterNumbers appends registers to dst in the form planEdgeTransfer
// reads, which a pass converts once for all its edges.
func edgeRegisterNumbers(dst []int, registers []physReg) []int {
	for _, register := range registers {
		dst = append(dst, int(register))
	}
	return dst
}

// planEdgeTransfer plans an edge's transfer with the registers available
// (see edgeRegisterNumbers).
func planEdgeTransfer(ids []int, destinationRegisters, destinationSlots []int,
	homes map[int]exportLocation, available []int, preferredScratch physReg) (edgeTransferPlan, error) {
	plan, err := regalloc.PlanEdgeTransfer(ids, destinationRegisters, destinationSlots,
		homes, available, int(preferredScratch))
	return edgeTransferPlan{
		scratch: physReg(plan.Scratch), scratchSave: plan.ScratchSave,
		snapshots: plan.Snapshots, registerCycle: plan.RegisterCycle,
		slots: plan.Slots,
	}, err
}

// binary32FloatHomesNotBits reports the target's binary32FloatHomeNotBits:
// edges then convert a binary32 value moving from an FP register or FP spill
// slot to an integer home, which holds the zero-extended binary32 bits.
func binary32FloatHomesNotBits(target machineTarget) bool {
	format, ok := target.(interface{ binary32FloatHomeNotBits() bool })
	return ok && format.binary32FloatHomeNotBits()
}

// planDirectEdge accounts for representation changes that the generic
// parallel-copy planner cannot see. Overflow label slots hold integer bits.
func planDirectEdge(ids []int, entry *blockEntry, homes map[int]exportLocation, available []int, scratch physReg, convertBinary32 bool) (edgeTransferPlan, error) {
	plan, err := planEdgeTransfer(ids, entry.registers, entry.slots, homes, available, scratch)
	if err != nil || !convertBinary32 {
		return plan, err
	}
	converts, held, inPlace := false, false, false
	for i, id := range ids {
		home := homes[id]
		held = held || plan.scratchSave < 0 && home.Register == int(plan.scratch)
		if entry.registers[i] >= 0 || !home.Float || home.Bits != 32 {
			continue
		}
		if home.Register >= 0 {
			converts = true
		} else if home.Slot == entry.slots[i] {
			// A same-slot copy is normally elided. Snapshot the FP image
			// so every reader, including deferred register loads, sees
			// the original representation before the in-place conversion.
			if plan.snapshots == nil {
				plan.snapshots = make(map[int]int)
			}
			if _, ok := plan.snapshots[home.Slot]; !ok {
				// Snapshot indices are dense. Insert before any slots
				// the planner reserved for scratch and register cycles.
				plan.snapshots[home.Slot] = len(plan.snapshots)
				if plan.scratchSave >= 0 {
					plan.scratchSave++
				}
				if plan.registerCycle >= 0 {
					plan.registerCycle++
				}
				plan.slots++
				inPlace = true
			}
		}
	}
	if held && inPlace {
		// Snapshotting itself borrows scratch, before any slot writes.
		plan.scratchSave = plan.slots
		plan.slots++
	} else {
		plan.saveConversionScratch = held && converts
	}
	return plan, nil
}

// orderEdgeSlots appends the indices of slot writes in reader-before-writer
// order. sources already refer to snapshot temporaries, so cycles are broken.
// Slot writes precede register destinations; the planner snapshots any source
// a deferred register load would otherwise lose.
func orderEdgeSlots(order []int, sources []exportLocation, registers, slots []int) ([]int, error) {
	type slotMove struct {
		index, dst, writer, readers int
	}
	var moveBuffer [16]slotMove
	moves := moveBuffer[:0]
	for i, home := range sources {
		if registers[i] < 0 && !(home.Register < 0 && home.Slot == slots[i]) {
			moves = append(moves, slotMove{index: i, dst: slots[i], writer: -1})
		}
	}
	if len(moves) == 0 {
		return order, nil
	}
	if len(moves) == 1 {
		return append(order, moves[0].index), nil
	}
	var indexBuffer [16]int
	ordered := indexBuffer[:0]
	for i := range moves {
		ordered = append(ordered, i)
	}
	slices.SortFunc(ordered, func(a, b int) int { return cmp.Compare(moves[a].dst, moves[b].dst) })
	for i := range moves {
		home := sources[moves[i].index]
		if home.Register >= 0 || home.Slot < 0 {
			continue
		}
		if w, ok := slices.BinarySearchFunc(ordered, home.Slot, func(i, s int) int { return cmp.Compare(moves[i].dst, s) }); ok {
			w = ordered[w]
			moves[i].writer = w
			moves[w].readers++
		}
	}
	ready := ordered[:0]
	for _, i := range ordered {
		if moves[i].readers == 0 {
			ready = append(ready, i)
		}
	}
	for cursor := 0; cursor < len(ready); cursor++ {
		i := ready[cursor]
		order = append(order, moves[i].index)
		if w := moves[i].writer; w >= 0 {
			moves[w].readers--
			if moves[w].readers == 0 {
				ready = append(ready, w)
			}
		}
	}
	if len(ready) != len(moves) {
		return nil, ErrInvalidFunction
	}
	return order, nil
}
