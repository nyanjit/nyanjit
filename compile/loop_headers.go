package compile

import "sync"

// Loop alignment pads loop headers. A label that a later branch in layout
// order targets is a header only when it dominates that branch, the latch
// of a natural loop: a front end's out-of-line path placed after the body
// that jumps back into a loop (NyanVM's rare paths) rejoins it without
// making its rejoin label a header, so no nops land inside the loop. Where
// the flow cannot tell, a branch the modeled edges do not reach (a fault
// handler's, say), the branch counts as before.
//
// Most loops need no dominators: when nothing outside the layout region
// from the label to the branch enters it but at the label, the label
// dominates the branch. Only a region entered elsewhere, such as a rejoin's,
// computes them, once per function.

// loopItem is one position of a linear code stream, as loop alignment
// models its control flow.
type loopItem uint8

const (
	loopPlain  loopItem = iota // falls through
	loopJump                   // goes to its targets only
	loopBranch                 // goes to its targets or falls through
	loopStop                   // ends control (return, tail call, trap)
)

// loopFlow is the control flow of a linear code stream of n positions:
// what each position does, the positions of the labels, and, computed on
// demand, its blocks and their immediate dominators. Its buffers are
// reused (loopFlows).
type loopFlow struct {
	n       int
	kinds   []loopItem
	edges   []int32 // the target labels of positions, from edgeAt[i] to edgeAt[i+1]
	edgeAt  []int32
	jumps   []int32 // the positions that have targets
	labelAt []int32 // each label's position, -1 when unbound

	built   bool
	blockOf []int32 // each position's block (n+1 entries)
	starts  []bool
	succ    []int32 // successors, from succAt[b] to succAt[b+1]
	succAt  []int32
	pred    []int32 // predecessors, from predAt[b] to predAt[b+1]
	predAt  []int32
	order   []int32 // reverse-postorder number, -1 if unreachable
	idom    []int32 // immediate dominator, -1 if unreachable
	rpo     []int32
	stack   []int32
	next    []int32
}

var loopFlows = sync.Pool{New: func() any { return new(loopFlow) }}

// newLoopFlow returns a pooled flow for n positions and labels labels; the
// caller sets each position with set, then asks header, then puts it back
// with release.
func newLoopFlow(n, labels int) *loopFlow {
	f := loopFlows.Get().(*loopFlow)
	f.n, f.built = n, false
	f.kinds = growSlice(f.kinds, n)
	f.edgeAt = growSlice(f.edgeAt, n+1)[:1]
	f.edgeAt[0] = 0
	f.edges = f.edges[:0]
	f.jumps = f.jumps[:0]
	f.labelAt = growSlice(f.labelAt, labels)
	for i := range f.labelAt {
		f.labelAt[i] = -1
	}
	return f
}

func (f *loopFlow) release() { loopFlows.Put(f) }

// growSlice returns s with length n, reusing its storage.
func growSlice[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// set records position i, which must follow the previous one.
func (f *loopFlow) set(i int, kind loopItem, targets ...int) {
	f.kinds[i] = kind
	if len(targets) != 0 {
		f.jumps = append(f.jumps, int32(i))
	}
	for _, l := range targets {
		f.edges = append(f.edges, int32(l))
	}
	f.edgeAt = append(f.edgeAt, int32(len(f.edges)))
}

// bind records that label l is bound at position at.
func (f *loopFlow) bind(l, at int) { f.labelAt[l] = int32(at) }

// header reports whether the branch at position at back to label makes it
// a loop header: label dominates the branch, or no modeled path reaches it.
func (f *loopFlow) header(label, at int) bool {
	p := int(f.labelAt[label])
	if p < 0 {
		return true
	}
	// A label after the branch in layout, at its PC past zero-sized
	// records, takes the dominators like a region entered elsewhere.
	if p <= at && f.singleEntry(p, at) {
		return true
	}
	if !f.built {
		f.build()
	}
	b, h := f.blockOf[at], f.blockOf[p]
	if f.idom[b] < 0 {
		return true
	}
	for b != h {
		if b == 0 {
			return false
		}
		b = f.idom[b]
	}
	return true
}

// singleEntry reports whether no position outside [p, at] branches to a
// label in (p, at]: the region is then entered at p alone, which dominates
// it.
func (f *loopFlow) singleEntry(p, at int) bool {
	for _, j := range f.jumps {
		i := int(j)
		if i >= p && i <= at {
			continue
		}
		for _, l := range f.edges[f.edgeAt[i]:f.edgeAt[i+1]] {
			if q := int(f.labelAt[l]); q > p && q <= at {
				return false
			}
		}
	}
	return true
}

// build computes the blocks, their edges and the immediate dominators
// after Cooper, Harvey and Kennedy's "A Simple, Fast Dominance Algorithm".
func (f *loopFlow) build() {
	f.built = true
	n := f.n
	f.starts = growSlice(f.starts, n+1)
	clear(f.starts)
	f.starts[0] = true
	for _, at := range f.labelAt {
		if at >= 0 {
			f.starts[at] = true
		}
	}
	for i := range n {
		if k := f.kinds[i]; k != loopPlain {
			f.starts[i+1] = true
		}
	}
	f.blockOf = growSlice(f.blockOf, n+1)
	blocks := int32(-1)
	for i := 0; i <= n; i++ {
		if f.starts[i] {
			blocks++
		}
		f.blockOf[i] = blocks
	}
	nb := int(blocks) + 1
	// Successors: each block's last position's targets and fallthrough,
	// counted, then filled.
	f.succAt = growSlice(f.succAt, nb+1)
	clear(f.succAt)
	each := func(fn func(from, to int32)) {
		for i := range n {
			b := f.blockOf[i]
			if f.blockOf[i+1] == b {
				continue
			}
			for _, l := range f.edges[f.edgeAt[i]:f.edgeAt[i+1]] {
				if at := f.labelAt[l]; at >= 0 {
					fn(b, f.blockOf[at])
				}
			}
			if k := f.kinds[i]; k != loopJump && k != loopStop {
				fn(b, f.blockOf[i+1])
			}
		}
	}
	each(func(from, _ int32) { f.succAt[from+1]++ })
	for b := 1; b <= nb; b++ {
		f.succAt[b] += f.succAt[b-1]
	}
	f.succ = growSlice(f.succ, int(f.succAt[nb]))
	f.next = growSlice(f.next, nb)
	copy(f.next, f.succAt[:nb])
	each(func(from, to int32) { f.succ[f.next[from]] = to; f.next[from]++ })
	// Reverse postorder from block 0, iteratively.
	f.order = growSlice(f.order, nb)
	f.idom = growSlice(f.idom, nb)
	for b := range f.order {
		f.order[b], f.idom[b] = -1, -1
	}
	f.rpo = growSlice(f.rpo, nb)[:0]
	copy(f.next, f.succAt[:nb])
	f.stack = append(f.stack[:0], 0)
	f.order[0] = 0 // visited
	for len(f.stack) > 0 {
		b := f.stack[len(f.stack)-1]
		if f.next[b] < f.succAt[b+1] {
			s := f.succ[f.next[b]]
			f.next[b]++
			if f.order[s] < 0 {
				f.order[s] = 0
				f.stack = append(f.stack, s)
			}
			continue
		}
		f.rpo = append(f.rpo, b)
		f.stack = f.stack[:len(f.stack)-1]
	}
	for i, j := 0, len(f.rpo)-1; i < j; i, j = i+1, j-1 {
		f.rpo[i], f.rpo[j] = f.rpo[j], f.rpo[i]
	}
	for i, b := range f.rpo {
		f.order[b] = int32(i)
	}
	// Predecessors among the reachable blocks.
	f.predAt = growSlice(f.predAt, nb+1)
	clear(f.predAt)
	for b := range nb {
		if f.order[b] < 0 {
			continue
		}
		for _, s := range f.succ[f.succAt[b]:f.succAt[b+1]] {
			f.predAt[s+1]++
		}
	}
	for b := 1; b <= nb; b++ {
		f.predAt[b] += f.predAt[b-1]
	}
	f.pred = growSlice(f.pred, int(f.predAt[nb]))
	copy(f.next, f.predAt[:nb])
	for b := range nb {
		if f.order[b] < 0 {
			continue
		}
		for _, s := range f.succ[f.succAt[b]:f.succAt[b+1]] {
			f.pred[f.next[s]] = int32(b)
			f.next[s]++
		}
	}
	intersect := func(a, b int32) int32 {
		for a != b {
			for f.order[a] > f.order[b] {
				a = f.idom[a]
			}
			for f.order[b] > f.order[a] {
				b = f.idom[b]
			}
		}
		return a
	}
	f.idom[0] = 0
	for changed := true; changed; {
		changed = false
		for _, b := range f.rpo[1:] {
			idom := int32(-1)
			for _, p := range f.pred[f.predAt[b]:f.predAt[b+1]] {
				if f.idom[p] < 0 {
					continue
				}
				if idom < 0 {
					idom = p
				} else {
					idom = intersect(p, idom)
				}
			}
			if idom != f.idom[b] {
				f.idom[b], changed = idom, true
			}
		}
	}
}
