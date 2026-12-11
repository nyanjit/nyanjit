package compile

import "github.com/nyanjit/nyanjit/ir"

// LateBlock is what the baseline engine decided about one reachable block:
// when it was allocated, how its entry state was fixed and which Var parts
// the state caches in registers.
type LateBlock struct {
	Index int
	// Preds are the reachable predecessors' indices.
	Preds []int
	// Default is a block whose entry state was fixed before any edge
	// reached it (fixDefault).
	Default bool
	// Order is the position in allocation order, and Start the first
	// record of the block's code in allocation order.
	Order, Start int
	// Cached are the Var parts the entry state keeps in registers, and
	// NotReadFirst those of them that the block does not read before a Set.
	Cached, NotReadFirst []int
	// Decls is the number of declaration stores the block's code holds.
	Decls int
}

// Late reports whether the block has predecessors, all of them later in
// layout order: no edge reaches it before its turn in layout order.
func (b LateBlock) Late() bool {
	if b.Index == 0 || len(b.Preds) == 0 {
		return false
	}
	for _, p := range b.Preds {
		if p < b.Index {
			return false
		}
	}
	return true
}

// lateEngine lowers p with the baseline engine and returns the engine, which
// the caller recycles.
func lateEngine(p ir.Input, spec TargetSpec, f Func) (*baselineEngine, error) {
	target, err := NewTarget(spec)
	if err != nil {
		return nil, err
	}
	var view ir.Program
	if _, err := validatedSourceInto(p, &view); err != nil {
		return nil, err
	}
	s, err := newBaselineStream(target, f)
	if err != nil {
		return nil, err
	}
	e := s.baseline
	e.wholeProgram = true
	if err := programSegments(&view, s.Segment); err != nil {
		return nil, err
	}
	if _, err := e.unit(); err != nil {
		return nil, err
	}
	return e, nil
}

// LateBlocks lowers p with the baseline engine and reports its blocks, and
// whether any was allocated out of layout order.
func LateBlocks(p ir.Input, spec TargetSpec, f Func) (blocks []LateBlock, reordered bool, err error) {
	e, err := lateEngine(p, spec, f)
	if err != nil {
		return nil, false, err
	}
	a := &e.alloc
	for i := range e.blocks {
		blk := &e.blocks[i]
		if !blk.reach {
			continue
		}
		lb := LateBlock{Index: i, Default: blk.deflt, Start: int(a.spans[i].start), Decls: int(a.spans[i].dend - a.spans[i].dstart)}
		for _, q := range a.preds[a.predStart[i]:a.predStart[i+1]] {
			if e.blocks[q].reach {
				lb.Preds = append(lb.Preds, int(q))
			}
		}
		if blk.stateStart < 0 {
			blocks = append(blocks, lb)
			continue
		}
		for _, st := range a.states[blk.stateStart : blk.stateStart+blk.stateN] {
			if st.kind == ePart {
				lb.Cached = append(lb.Cached, int(st.id))
				if !e.partReadFirst(int32(i), int32(st.id)) {
					lb.NotReadFirst = append(lb.NotReadFirst, int(st.id))
				}
			}
		}
		blocks = append(blocks, lb)
	}
	order := make([]int, len(blocks))
	for i := range order {
		for j := range blocks {
			if blocks[j].Start < blocks[i].Start {
				order[i]++
			}
		}
		blocks[i].Order = order[i]
	}
	reordered = a.reordered
	e.recycle()
	return blocks, reordered, nil
}

// SpliceMismatch lowers p, then makes one block's recorded code span one
// record short and splices the blocks again, as a block allocated out of
// layout order would need: it returns spliceBlocks's error.
func SpliceMismatch(p ir.Input, spec TargetSpec, f Func) error {
	e, err := lateEngine(p, spec, f)
	if err != nil {
		return err
	}
	defer e.recycle()
	a := &e.alloc
	for b := len(e.blocks) - 1; b >= 0; b-- {
		if e.blocks[b].reach && a.spans[b].end > a.spans[b].start {
			a.spans[b].end--
			break
		}
	}
	return e.spliceBlocks()
}

// DeclarationStoreOrder lowers p and returns how many of the function's
// declaration stores are listed in another order than their blocks' code:
// the splice must put them in layout order, as the records they belong to.
func DeclarationStoreOrder(p ir.Input, spec TargetSpec, f Func) (stores, misplaced int, err error) {
	e, err := lateEngine(p, spec, f)
	if err != nil {
		return 0, 0, err
	}
	defer e.recycle()
	a := &e.alloc
	if !a.reordered {
		return len(a.declStores), 0, nil
	}
	// After the splice declSpliced holds the declaration stores in the order
	// the blocks were allocated.
	var want []int32
	for b := range e.blocks {
		if e.blocks[b].reach {
			want = append(want, a.declSpliced[a.spans[b].dstart:a.spans[b].dend]...)
		}
	}
	for i := range want {
		if i >= len(a.declStores) || a.declStores[i] != want[i] {
			misplaced++
		}
	}
	return len(a.declStores), misplaced, nil
}
