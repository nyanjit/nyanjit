package compile

import "slices"

// wasmGraph is the control flow graph the WebAssembly stackifier structures:
// the blocks of ir.Control in step order, block 0 the entry, each with the
// blocks its terminator goes to. It ports nyanheft's internal/irgraph: a
// reverse postorder, Cooper, Harvey and Kennedy's dominators, and what
// "Beyond Relooper" reads from them.
type wasmGraph struct {
	blocks []wasmNode
	rpo    []int // the reachable blocks in reverse postorder
}

// wasmNode is one block of a wasmGraph.
type wasmNode struct {
	succ     []int // To before Other; a switch's cases, then its default
	order    int   // in reverse postorder; -1 when unreachable
	idom     int
	forward  int   // edges from earlier blocks
	loop     bool  // an edge comes back to it
	children []int // in the dominator tree, in reverse postorder
	// switched: a switch is the only forward predecessor, which needs the
	// block to end a Wasm block that br_table can target.
	switched bool
	// merge: the block is entered from more than one place, or from a
	// br_table, so it follows the end of a Wasm block.
	merge bool
}

// newWasmGraph builds the graph of blocks with the successors succ, and
// switches[b] set when b ends in a switch.
func newWasmGraph(succ [][]int, switches []bool) *wasmGraph {
	g := &wasmGraph{blocks: make([]wasmNode, len(succ))}
	for i := range g.blocks {
		g.blocks[i] = wasmNode{succ: succ[i], order: -1, idom: -1}
	}
	if len(g.blocks) == 0 {
		return g
	}
	g.order()
	g.dominators(switches)
	return g
}

// order numbers the reachable blocks in reverse postorder, with an explicit
// stack so that deep graphs do not grow the Go stack.
func (g *wasmGraph) order() {
	seen := make([]bool, len(g.blocks))
	type frame struct{ b, next int }
	stack := []frame{{0, 0}}
	seen[0] = true
	for len(stack) != 0 {
		f := &stack[len(stack)-1]
		if succ := g.blocks[f.b].succ; f.next < len(succ) {
			s := succ[len(succ)-1-f.next]
			f.next++
			if !seen[s] {
				seen[s] = true
				stack = append(stack, frame{s, 0})
			}
			continue
		}
		g.rpo = append(g.rpo, f.b)
		stack = stack[:len(stack)-1]
	}
	slices.Reverse(g.rpo)
	for i, b := range g.rpo {
		g.blocks[b].order = i
	}
}

// dominators is Cooper, Harvey and Kennedy's algorithm, followed by the
// forward edge counts, loop headers and dominator tree children.
func (g *wasmGraph) dominators(switches []bool) {
	preds := make([][]int, len(g.blocks))
	for _, b := range g.rpo {
		for _, s := range g.blocks[b].succ {
			preds[s] = append(preds[s], b)
		}
	}
	g.blocks[0].idom = 0
	intersect := func(a, b int) int {
		for a != b {
			for g.blocks[a].order > g.blocks[b].order {
				a = g.blocks[a].idom
			}
			for g.blocks[b].order > g.blocks[a].order {
				b = g.blocks[b].idom
			}
		}
		return a
	}
	for changed := true; changed; {
		changed = false
		for _, b := range g.rpo[1:] {
			idom := -1
			for _, p := range preds[b] {
				switch {
				case g.blocks[p].idom < 0:
				case idom < 0:
					idom = p
				default:
					idom = intersect(p, idom)
				}
			}
			if g.blocks[b].idom != idom {
				g.blocks[b].idom, changed = idom, true
			}
		}
	}
	for _, b := range g.rpo {
		for _, s := range g.blocks[b].succ {
			if g.blocks[s].order > g.blocks[b].order {
				g.blocks[s].forward++
				if switches[b] {
					g.blocks[s].switched = true
				}
			} else {
				g.blocks[s].loop = true
			}
		}
		if b != 0 {
			p := &g.blocks[g.blocks[b].idom]
			p.children = append(p.children, b)
		}
	}
	for _, b := range g.rpo {
		n := &g.blocks[b]
		n.merge = n.forward > 1 || n.switched
	}
}

// reducible reports whether every edge that goes back goes to a block that
// dominates its source.
func (g *wasmGraph) reducible() bool {
	for _, b := range g.rpo {
		for _, s := range g.blocks[b].succ {
			if g.blocks[s].order > g.blocks[b].order {
				continue
			}
			for x := b; x != s; x = g.blocks[x].idom {
				if x == 0 {
					return false
				}
			}
		}
	}
	return true
}
