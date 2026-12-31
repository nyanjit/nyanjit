package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend/machine"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// Cross-block threading (threadCrossBlockValues) passes a value used in a
// later block through a parameter of every block on the way from its
// definition, which dominates them all. The native targets keep such a
// parameter in the register the value is in, so it costs them nothing; in
// Wasm each would be a local of its own and a local.set on every edge into
// its block. allocateParams gives those parameters the local of the value
// they carry instead, and copyArgs passes them nothing.
//
// A parameter is the same as a value r when every edge into its block that
// can run passes r, another parameter that is the same as r, or the
// parameter itself (around a loop): Braun et al.'s trivial and redundant
// phis ("Simple and Efficient Construction of Static Single Assignment
// Form", 2013), found by their removal of redundant phi SCCs
// (removeRedundant). r is a value of a block, an entry parameter or a
// parameter that is not the same as another value. Its definition
// dominates the parameter's block (checked), so on every path the
// parameter holds the value r's last definition gave, and r's local holds
// it too as long as nothing else writes that local:
//
//   - an entry parameter's local is never written;
//   - a parameter of its own (r) is written only by the edges into its
//     block, after they push every argument;
//   - a copy (a move, a narrowing that keeps its type's width or a vector
//     reinterpretation) of either, or of a value, is the same as its
//     source, whose local it reads;
//   - any other value of a block gets a local of its own for the whole
//     function (pinned), written once, at its definition, never returned to
//     the free lists (releaseLocal) and never a borrowed local (alias),
//     since later blocks read it after its block has released its other
//     locals.
//
// RegStackify drops a candidate local.set read once. A pinned local's reads
// in later blocks name its definition (get), so they count.

// allocateParams gives each block parameter its local: the local of the
// value it is the same as (paramShared), or one of its own.
func (e *wasmEmitter) allocateParams(g *wasmGraph) {
	e.paramLocals = make([][]int, len(e.blocks))
	e.paramShared = make([][]bool, len(e.blocks))
	base := make([]int, len(e.blocks)+1)
	for block := range e.blocks {
		base[block+1] = base[block] + len(e.paramTypes[block])
	}
	nodes := base[len(e.blocks)]
	same := e.sameParams(g, base)
	owner := make([]int, nodes)
	for block := range e.blocks {
		for n := base[block]; n < base[block+1]; n++ {
			owner[n] = block
		}
	}
	// Parameters of their own first, as before; then the pinned values and
	// the parameters that read them.
	for block, types := range e.paramTypes {
		e.paramLocals[block] = make([]int, len(types))
		e.paramShared[block] = make([]bool, len(types))
		for i, t := range types {
			if same == nil || same[base[block]+i] < 0 {
				e.paramLocals[block][i] = e.newLocal(t)
			}
		}
	}
	if same == nil {
		return
	}
	// A parameter reads the local of what it is the same as. A copy of a
	// parameter or of another value, of its type, is the same as its source
	// (alias makes it read the source's local where it can), so a value
	// that is such a copy gives the source's local, and only a value
	// defined otherwise is pinned.
	resolved := make([]int, nodes)
	for n := range resolved {
		resolved[n] = -1
	}
	defs := map[int][]int{}
	var paramLocal func(n int) int
	var valueLocal func(block, v int) int
	paramLocal = func(n int) int {
		if same[n] < 0 {
			return e.paramLocals[owner[n]][n-base[owner[n]]]
		}
		if resolved[n] < 0 {
			if r := same[n]; r < nodes {
				resolved[n] = paramLocal(r)
			} else {
				root := e.sameValues[r-nodes]
				resolved[n] = valueLocal(root.block, root.value)
			}
		}
		return resolved[n]
	}
	valueLocal = func(block, v int) int {
		b := &e.blocks[block]
		for {
			switch b.kind(v) {
			case wasmParameter:
				return b.program.Values[v].Param
			case wasmLabelParam:
				if k := int(b.segment.ops[v].Imm); k >= 0 && k < len(e.paramTypes[block]) {
					return paramLocal(base[block] + k)
				}
			case wasmDefined:
				def, ok := defs[block]
				if !ok {
					def = make([]int, len(b.program.Values))
					for i := range def {
						def[i] = -1
					}
					for i, in := range b.program.Instructions {
						if in.Dst >= 0 && in.Dst < len(def) {
							def[in.Dst] = i
						}
					}
					defs[block] = def
				}
				if source := e.copied(block, v, def); source >= 0 {
					v = source
					continue
				}
				if b.pinned == nil {
					b.pinned = map[int]int{}
				}
				local, ok := b.pinned[v]
				if !ok {
					local = e.newLocal(b.types[v])
					b.pinned[v] = local
					if e.pinned == nil {
						e.pinned = map[int]int{}
					}
					e.pinned[local] = -1
				}
				return local
			}
			return -1
		}
	}
	for block, types := range e.paramTypes {
		for i := range types {
			n := base[block] + i
			if same[n] < 0 {
				continue
			}
			local := paramLocal(n)
			if local < 0 {
				// A guard: sameParams admits only parameters and values of
				// blocks, and copied only copies of those, so a validated
				// program never comes here.
				same[n] = -1
				e.paramLocals[block][i] = e.newLocal(types[i])
				continue
			}
			e.paramLocals[block][i], e.paramShared[block][i] = local, true
		}
	}
}

// copied returns the source of value v of block when v is a copy of it of
// the same type, as alias sees copies: a move, a narrowing that keeps the
// type's width, or a vector reinterpretation; or -1. def gives each
// value's instruction.
func (e *wasmEmitter) copied(block, v int, def []int) int {
	b := &e.blocks[block]
	if def[v] < 0 {
		return -1
	}
	in := &b.program.Instructions[def[v]]
	source := -1
	switch in.Op {
	case machine.SelectedMove:
		source = in.A
	case machine.SelectedVector:
		if in.Arithmetic == ir.OpVReinterpret || in.Arithmetic == ir.OpVMaskVector {
			source = in.A
		}
	case machine.SelectedNarrow:
		if from := e.typeOf(block, in.A); from != 0 && from != targetwasm.V128 && uint64(wasmTypeBits(from)) == in.Imm {
			source = in.A
		}
	}
	if source < 0 || source >= len(b.program.Values) || e.typeOf(block, source) != b.types[v] {
		return -1
	}
	switch b.kind(source) {
	case wasmParameter, wasmLabelParam, wasmDefined:
		return source
	}
	return -1
}

// wasmSameValue is a value of a block that parameters are the same as.
type wasmSameValue struct{ block, value int }

// sameParams returns, by parameter (block's parameter i is base[block]+i),
// what each parameter of a block that can run is the same as: a parameter
// number below base's last, a value numbered from it in e.sameValues, or
// -1 for none. It returns nil when no parameter is the same as another
// value.
func (e *wasmEmitter) sameParams(g *wasmGraph, base []int) []int {
	nodes := base[len(e.blocks)]
	if nodes == 0 {
		return nil
	}
	values := map[wasmSameValue]int{}
	e.sameValues = e.sameValues[:0]
	// arg numbers argument a of block from: its parameter, or its value.
	arg := func(from, a int) int {
		b := &e.blocks[from]
		if b.kind(a) == wasmLabelParam {
			if k := int(b.segment.ops[a].Imm); k >= 0 && k < len(e.paramTypes[from]) {
				return base[from] + k
			}
		}
		key := wasmSameValue{from, a}
		id, ok := values[key]
		if !ok {
			id = nodes + len(e.sameValues)
			values[key] = id
			e.sameValues = append(e.sameValues, key)
		}
		return id
	}
	// The arguments each block receives, by edge that can run.
	in := make([][][]int, len(e.blocks))
	for _, from := range g.rpo {
		for _, edge := range e.blocks[from].edges {
			if len(edge.args) == 0 {
				continue
			}
			ids := make([]int, len(edge.args))
			for i, a := range edge.args {
				ids[i] = arg(from, a)
			}
			in[edge.to] = append(in[edge.to], ids)
		}
	}
	// What each parameter is the same as, as a union-find forest: rep[n]
	// is n for a parameter that is its own value, and otherwise a value
	// (numbered from nodes) or a parameter it was found the same as.
	blockOf := make([]int, nodes)
	rep := make([]int, nodes)
	for block := range e.blocks {
		for n := base[block]; n < base[block+1]; n++ {
			blockOf[n], rep[n] = block, n
		}
	}
	find := func(x int) int {
		root := x
		for root < nodes && rep[root] != root {
			root = rep[root]
		}
		for x < nodes && x != root {
			x, rep[x] = rep[x], root
		}
		return root
	}
	// The operands of each parameter: argument i of every edge into its
	// block.
	operands := make([][]int, nodes)
	total := 0
	for block := range e.blocks {
		for _, ids := range in[block] {
			for i, id := range ids {
				operands[base[block]+i] = append(operands[base[block]+i], id)
				total++
			}
		}
	}
	var cluster []int
	for _, block := range g.rpo {
		for n := base[block]; n < base[block+1]; n++ {
			cluster = append(cluster, n)
		}
	}
	redundant := wasmRedundant{nodes: nodes, operands: operands, rep: rep, find: find, budget: wasmSameBudget(nodes, total),
		mark: make([]int, nodes), index: make([]int, nodes), low: make([]int, nodes), stacked: make([]bool, nodes)}
	if !redundant.removeRedundant(cluster) {
		// Past the budget: every parameter keeps its local.
		return nil
	}
	// Dominance by intervals of the dominator tree.
	enter, leave := g.dominatorIntervals()
	dominates := func(a, b int) bool { return enter[a] <= enter[b] && leave[b] <= leave[a] }
	same := make([]int, nodes)
	found := false
	for n := range same {
		same[n] = -1
		r := find(n)
		if r == n {
			continue
		}
		block := blockOf[n]
		t := e.paramTypes[block][n-base[block]]
		at, rt := -1, t
		if r < nodes {
			at = blockOf[r]
			rt = e.paramTypes[at][r-base[at]]
		} else {
			root := e.sameValues[r-nodes]
			at = root.block
			switch e.blocks[at].kind(root.value) {
			case wasmParameter, wasmDefined:
				rt = e.typeOf(at, root.value)
			default:
				continue // a constant or a symbol has no local
			}
		}
		if at == block || !dominates(at, block) || rt != t {
			continue
		}
		same[n], found = r, true
	}
	if !found {
		return nil
	}
	return same
}

// wasmSameBudget bounds the work of removeRedundant for a function of
// nodes parameters and operands arguments; past it, no parameter shares a
// local. Recursion depth d costs d times (nodes + operands), and depth stays
// small in practice (two per loop nest of a loop-carried value), so the
// bound is linear with room. A variable for the tests of the limit.
var wasmSameBudget = func(nodes, operands int) int { return 64*(nodes+operands) + 1<<16 }

// wasmRedundant is Braun et al.'s removal of redundant phi SCCs (their
// Algorithm 5) over the block parameters of sameParams.
type wasmRedundant struct {
	nodes    int
	operands [][]int // each parameter's arguments: parameters below nodes, values from it
	rep      []int   // the union-find forest; find resolves an argument
	find     func(int) int
	budget   int
	// mark[n] is the generation of the set n was last marked in: the
	// cluster during Tarjan's walk, the SCC while it is processed.
	mark       []int
	generation int
	// Tarjan's index and low link, and whether a parameter is on its stack.
	index, low []int
	stacked    []bool
}

// removeRedundant finds what the parameters of cluster are the same as,
// and reports false past the budget. It splits cluster into its strongly
// connected components by the arguments, as they resolve now, and takes
// them in Tarjan's order, each after the components its arguments are in.
// The arguments that come from outside a component (outer) are therefore
// final. One outer value means every parameter of the component passes
// only that value and each other: all are the same as it. Several leave
// the parameters with an outer argument their own values, and the others
// (inner) are taken again as a cluster of their own.
//
// A replacement is right whatever found it: the parameters replaced
// receive only each other and the one value, so each holds that value. The
// components and the order make the search complete (Braun et al.'s
// argument), not its answers right.
//
// It ends: a call walks its cluster once and recurses only on the inner
// parameters of one component at a time, a strict subset of that
// component (one with several outer values has a parameter with an outer
// argument), and the components of a cluster are disjoint. So the clusters
// at each depth are disjoint and shrink along every chain of calls: at most
// as many levels as parameters, each costing at most one walk of every
// parameter and argument, which the budget also bounds.
func (r *wasmRedundant) removeRedundant(cluster []int) bool {
	cost := len(cluster)
	for _, n := range cluster {
		cost += len(r.operands[n])
	}
	if r.budget -= cost; r.budget < 0 {
		return false
	}
	r.generation++
	in := r.generation
	for _, n := range cluster {
		r.mark[n], r.index[n] = in, -1
	}
	// Tarjan's algorithm, with an explicit stack.
	var sccs [][]int
	var stack []int
	type frame struct{ n, next int }
	var calls []frame
	counter := 0
	enter := func(n int) {
		r.index[n], r.low[n] = counter, counter
		counter++
		stack = append(stack, n)
		r.stacked[n] = true
		calls = append(calls, frame{n, 0})
	}
	for _, root := range cluster {
		if r.index[root] >= 0 {
			continue
		}
		enter(root)
		for len(calls) != 0 {
			f := &calls[len(calls)-1]
			if ops := r.operands[f.n]; f.next < len(ops) {
				w := r.find(ops[f.next])
				f.next++
				switch {
				case w >= r.nodes || r.mark[w] != in:
				case r.index[w] < 0:
					enter(w)
				case r.stacked[w] && r.index[w] < r.low[f.n]:
					r.low[f.n] = r.index[w]
				}
				continue
			}
			n := f.n
			calls = calls[:len(calls)-1]
			if len(calls) != 0 {
				if p := calls[len(calls)-1].n; r.low[n] < r.low[p] {
					r.low[p] = r.low[n]
				}
			}
			if r.low[n] != r.index[n] {
				continue
			}
			k := len(stack) - 1
			for stack[k] != n {
				k--
			}
			scc := slices.Clone(stack[k:])
			for _, m := range scc {
				r.stacked[m] = false
			}
			stack = stack[:k]
			sccs = append(sccs, scc)
		}
	}
	for _, scc := range sccs {
		r.generation++
		own := r.generation
		for _, m := range scc {
			r.mark[m] = own
		}
		outer, several := -1, false
		var inner []int
		for _, m := range scc {
			isInner := true
			for _, op := range r.operands[m] {
				w := r.find(op)
				if w < r.nodes && r.mark[w] == own {
					continue
				}
				isInner = false
				if outer < 0 {
					outer = w
				} else if w != outer {
					several = true
				}
			}
			if isInner {
				inner = append(inner, m)
			}
		}
		switch {
		case outer >= 0 && !several:
			for _, m := range scc {
				r.rep[m] = outer
			}
		case several && len(inner) != 0:
			if !r.removeRedundant(inner) {
				return false
			}
		}
	}
	return true
}

// dominatorIntervals numbers the reachable blocks of g in a depth-first
// walk of the dominator tree: a dominates b when b's interval is within
// a's. Unreachable blocks get empty intervals that nothing contains.
func (g *wasmGraph) dominatorIntervals() (enter, leave []int) {
	enter, leave = make([]int, len(g.blocks)), make([]int, len(g.blocks))
	for b := range enter {
		enter[b], leave[b] = -1, -2
	}
	if len(g.rpo) == 0 {
		return enter, leave
	}
	clock := 0
	type frame struct{ b, next int }
	stack := []frame{{0, 0}}
	enter[0] = clock
	clock++
	for len(stack) != 0 {
		f := &stack[len(stack)-1]
		if children := g.blocks[f.b].children; f.next < len(children) {
			c := children[f.next]
			f.next++
			enter[c] = clock
			clock++
			stack = append(stack, frame{c, 0})
			continue
		}
		leave[f.b] = clock
		clock++
		stack = stack[:len(stack)-1]
	}
	return enter, leave
}
