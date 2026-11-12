package regalloc

import (
	"github.com/moriyoshi/nyanjit/backend"
	"slices"
)

// Home describes where an outgoing virtual value resides before an edge.
type Home struct {
	Register  int
	Slot      int
	Constant  bool
	Immediate uint64
	Float     bool  // Slot holds the native FP register representation, not integer bits.
	Bits      uint8 // Constant scalar width; zero denotes 64 bits.
}

// EdgePlan records temporary space needed for a parallel edge transfer.
// Snapshot slots are relative to the caller's edge temporary area; Snapshots
// is nil when no source slot needs preserving.
type EdgePlan struct {
	Scratch       int
	ScratchSave   int
	Snapshots     map[int]int
	RegisterCycle int
	Slots         int
}

// PlanEdgeTransfer chooses scratch storage before frame sizing. Slot writes
// must follow their readers; only slot cycles need snapshots, one per cycle.
// A slot also needs a snapshot if a register destination reads it after the
// slot writes. Register cycles reserve a slot when every candidate register
// is occupied.
func PlanEdgeTransfer(ids []int, destinationRegisters, destinationSlots []int,
	homes map[int]Home, registers []int, preferredScratch int) (EdgePlan, error) {
	plan := EdgePlan{Scratch: preferredScratch, ScratchSave: -1, RegisterCycle: -1}
	if len(ids) != len(destinationRegisters) || len(ids) != len(destinationSlots) {
		return plan, backend.ErrInvalidFunction
	}
	var sourceRegisters registerNumbers
	type slotMove struct {
		src, dst, readers, writer int
	}
	var slotBuffer [16]slotMove
	slots := slotBuffer[:0]
	needsScratch := false
	for i, id := range ids {
		home, ok := homes[id]
		if !ok || home.Register < 0 && home.Slot < 0 && !home.Constant {
			return plan, backend.ErrInvalidFunction
		}
		if home.Register >= 0 {
			sourceRegisters.add(home.Register)
		}
		if destinationRegisters[i] >= 0 {
			continue
		}
		if destinationSlots[i] < 0 {
			return plan, backend.ErrInvalidFunction
		}
		src := -1
		if home.Register < 0 {
			if home.Slot == destinationSlots[i] {
				continue
			}
			src = home.Slot
			needsScratch = true
		}
		slots = append(slots, slotMove{src: src, dst: destinationSlots[i]})
	}
	snapshot := func(source int) {
		if _, exists := plan.Snapshots[source]; exists {
			return
		}
		if plan.Snapshots == nil {
			plan.Snapshots = make(map[int]int)
		}
		plan.Snapshots[source] = plan.Slots
		plan.Slots++
		needsScratch = true
	}
	// Sort writer indices, keeping the larger records in place. This avoids
	// a per-edge map and bounds graph construction to O(n log n).
	var indexBuffer [16]int
	ordered := indexBuffer[:0]
	for i := range slots {
		ordered = append(ordered, i)
	}
	if len(ordered) > 1 {
		slices.SortFunc(ordered, func(a, b int) int { return cmpSlot(slots[a].dst, slots[b].dst) })
	}
	writer := func(slot int) int {
		if slot < 0 {
			return -1
		}
		i, ok := slices.BinarySearchFunc(ordered, slot, func(i, s int) int { return cmpSlot(slots[i].dst, s) })
		if !ok {
			return -1
		}
		return ordered[i]
	}
	// Register destinations are loaded after all slot writes. Preserve their
	// sources independently of the ordering of the slot destinations.
	if len(slots) != 0 {
		for i, id := range ids {
			if destinationRegisters[i] < 0 {
				continue
			}
			home := homes[id]
			if home.Register < 0 && writer(home.Slot) >= 0 {
				snapshot(home.Slot)
			}
		}
	}
	if len(slots) > 1 {
		for i := range slots {
			w := writer(slots[i].src)
			if w >= 0 && len(plan.Snapshots) != 0 {
				if _, saved := plan.Snapshots[slots[i].src]; saved {
					w = -1
				}
			}
			slots[i].writer = w
			if w >= 0 {
				slots[w].readers++
			}
		}
		var readyBuffer [16]int
		ready := readyBuffer[:0]
		for _, i := range ordered {
			if slots[i].readers == 0 {
				ready = append(ready, i)
			}
		}
		cursor, nextCycle := 0, 0
		for remaining := len(slots); remaining > 0; remaining-- {
			if cursor == len(ready) {
				// Only cycles remain. Save one destination and release its writer.
				// Processed writers have negative counts, so later snapshot
				// readers cannot make them ready a second time.
				for slots[ordered[nextCycle]].readers < 0 {
					nextCycle++
				}
				i := ordered[nextCycle]
				snapshot(slots[i].dst)
				slots[i].readers = 0
				ready = append(ready, i)
			}
			i := ready[cursor]
			cursor++
			slots[i].readers = -1
			if w := slots[i].writer; w >= 0 {
				slots[w].readers--
				if slots[w].readers == 0 {
					ready = append(ready, w)
				}
			}
		}
	}
	if needsScratch && sourceRegisters.has(plan.Scratch) {
		found := false
		for _, candidate := range registers {
			if !sourceRegisters.has(candidate) {
				plan.Scratch, found = candidate, true
				break
			}
		}
		if !found {
			plan.ScratchSave = plan.Slots
			plan.Slots++
		}
	}
	type registerMove struct{ src, dst int }
	var pendingBuffer [16]registerMove
	pending := pendingBuffer[:0]
	var occupied registerNumbers
	for i, id := range ids {
		if destinationRegisters[i] < 0 {
			continue
		}
		dst := destinationRegisters[i]
		occupied.add(dst)
		home := homes[id]
		if home.Register < 0 || plan.ScratchSave >= 0 && home.Register == plan.Scratch {
			continue
		}
		src := home.Register
		occupied.add(src)
		if src != dst {
			pending = append(pending, registerMove{src, dst})
		}
	}
	for len(pending) != 0 {
		ready := -1
		for i, move := range pending {
			blocked := false
			for j, other := range pending {
				blocked = blocked || i != j && other.src == move.dst
			}
			if !blocked {
				ready = i
				break
			}
		}
		if ready < 0 {
			free := false
			for _, candidate := range registers {
				free = free || !occupied.has(candidate)
			}
			if !free {
				plan.RegisterCycle = plan.Slots
				plan.Slots++
			}
			break
		}
		pending = append(pending[:ready], pending[ready+1:]...)
	}
	return plan, nil
}

// registerNumbers is a set of register numbers: a bit per backend.Register,
// and a map for any other number a caller passes.
type registerNumbers struct {
	bits  [4]uint64
	other map[int]bool
}

func (s *registerNumbers) add(n int) {
	if n >= 0 && n < 256 {
		s.bits[n/64] |= 1 << (n % 64)
		return
	}
	if s.other == nil {
		s.other = make(map[int]bool)
	}
	s.other[n] = true
}

func (s *registerNumbers) has(n int) bool {
	if n >= 0 && n < 256 {
		return s.bits[n/64]&(1<<(n%64)) != 0
	}
	return s.other[n]
}

func cmpSlot(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
