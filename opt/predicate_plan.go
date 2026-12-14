package opt

import (
	"github.com/nyanjit/nyanjit/ir"
)

// predicateDecision is a reduced ordered decision: terminals 0 and 1 mean
// false and true, and later IDs index nodes. Leaves are immutable snapshots,
// so testing them in first-appearance order preserves predicate semantics.
type predicateDecision[N comparable] struct {
	leaf      N
	low, high int
}

// Keep up to 48 KiB of nodes on 64-bit hosts through mixed trials.
const predicateNodeReuse = 2048

type predicateBDDNode struct{ variable, low, high int }
type predicateBDDKey struct {
	kind int // A full word keeps this key free of padding.
	a, b int
}
type predicateApplyFrame struct {
	key             predicateBDDKey
	variable, stage int
	low, high       predicateBDDKey
}

type predicateBDD struct {
	stack                []predicateApplyFrame
	nodes                []predicateBDDNode
	unique               map[predicateBDDNode]int
	memo                 map[predicateBDDKey]int
	work                 int
	limit                int
	uniqueMark, memoMark int
}

// apply is iterative: a hostile deep DAG cannot grow the Go call stack. The
// work budget bounds intermediate BDD growth, which can be exponential even
// for a small expression. Exhaustion simply keeps the original lowering.
func (b *predicateBDD) apply(key predicateBDDKey) (int, bool) {
	stack := append(b.stack[:0], predicateApplyFrame{key: key})
	defer func() { b.stack = stack[:0] }()
	result := 0
	for len(stack) != 0 {
		f := &stack[len(stack)-1]
		k := f.key
		if f.stage == 0 {
			b.work++
			if b.work > b.limit {
				return 0, false
			}
			if value, ok := b.memo[k]; ok {
				result = value
				stack = stack[:len(stack)-1]
				continue
			}
			simple := true
			switch k.kind {
			case int(ir.PredicateNot):
				if k.a < 2 {
					result = 1 - k.a
				} else {
					simple = false
				}
			case int(ir.PredicateAnd):
				switch {
				case k.a == 0 || k.b == 0:
					result = 0
				case k.a == 1:
					result = k.b
				case k.b == 1 || k.a == k.b:
					result = k.a
				default:
					simple = false
				}
			case int(ir.PredicateOr):
				switch {
				case k.a == 1 || k.b == 1:
					result = 1
				case k.a == 0:
					result = k.b
				case k.b == 0 || k.a == k.b:
					result = k.a
				default:
					simple = false
				}
			}
			if simple {
				b.memo[k] = result
				stack = stack[:len(stack)-1]
				continue
			}
			variable := b.nodes[k.a].variable
			if k.kind != int(ir.PredicateNot) && b.nodes[k.b].variable < variable {
				variable = b.nodes[k.b].variable
			}
			low, high := k, k
			if b.nodes[k.a].variable == variable {
				low.a = b.nodes[k.a].low
				high.a = b.nodes[k.a].high
			}
			if k.kind != int(ir.PredicateNot) && b.nodes[k.b].variable == variable {
				low.b = b.nodes[k.b].low
				high.b = b.nodes[k.b].high
			}
			f.variable, f.low, f.high, f.stage = variable, low, high, 1
			stack = append(stack, predicateApplyFrame{key: low})
			continue
		}
		if f.stage == 1 {
			f.stage = 2
			stack = append(stack, predicateApplyFrame{key: f.high})
			continue
		}
		low, high := b.memo[f.low], b.memo[f.high]
		result = low
		if low != high {
			n := predicateBDDNode{f.variable, low, high}
			var ok bool
			result, ok = b.unique[n]
			if !ok {
				result = len(b.nodes)
				b.nodes = append(b.nodes, n)
				b.unique[n] = result
			}
		}
		b.memo[k] = result
		stack = stack[:len(stack)-1]
	}
	return result, true
}

type predicatePlanVisit[N comparable] struct {
	node N
	exit bool
}

type predicatePlanScratch[N comparable] struct {
	seen               map[N]predicatePlanInfo
	order, leaves      []N
	work               []predicatePlanVisit[N]
	bdd                predicateBDD
	ids                map[int]int
	pending, reachable []int
	seenMark, idsMark  int
}

// plan returns a plan only for actual sharing and fewer reachable comparisons.
// Trees retain their existing lowering and flag reuse. The IR's expanded-node
// acceptance budget is deliberately unchanged.
func (s *predicatePlanScratch[N]) plan(root N, stepsPerNode int, read func(N) (ir.PredicateKind, N, N)) ([]predicateDecision[N], int, bool) {
	kind, _, _ := read(root)
	if kind == ir.PredicateCompare {
		return nil, 0, false
	}
	previous := s.seenMark
	if s.seen == nil {
		s.seen = make(map[N]predicatePlanInfo)
		s.seenMark = 0
		previous = 0
	} else {
		clear(s.seen)
	}
	seen := s.seen
	order, leaves := s.order[:0], s.leaves[:0]
	shared := false
	work := append(s.work[:0], predicatePlanVisit[N]{node: root})
	defer func() { s.order, s.leaves, s.work = order, leaves, work[:0] }()
	for len(work) != 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		if !f.exit {
			if _, ok := seen[f.node]; ok {
				shared = true
				continue
			}
			seen[f.node] = predicatePlanInfo{}
			kind, left, right := read(f.node)
			if kind == ir.PredicateCompare {
				seen[f.node] = predicatePlanInfo{id: len(leaves) + 2, leaves: 1, nodes: 1}
				leaves = append(leaves, f.node)
				continue
			}
			work = append(work, predicatePlanVisit[N]{node: f.node, exit: true})
			if kind != ir.PredicateNot {
				work = append(work, predicatePlanVisit[N]{node: right})
			}
			work = append(work, predicatePlanVisit[N]{node: left})
			continue
		}
		kind, left, right := read(f.node)
		leftInfo := seen[left]
		n, expanded := leftInfo.leaves, 1+leftInfo.nodes
		if kind != ir.PredicateNot {
			rightInfo := seen[right]
			n += rightInfo.leaves
			expanded += rightInfo.nodes
		}
		seen[f.node] = predicatePlanInfo{leaves: n, nodes: expanded}
		order = append(order, f.node)
	}
	// The next input's size is known only after this walk. Pay for clearing
	// the old table once, then shed its oversized storage before later trials.
	if previous > 128 && previous/4 > len(seen) {
		s.seen = make(map[N]predicatePlanInfo, len(seen))
		for node, info := range seen {
			s.seen[node] = info
		}
		seen = s.seen
		s.seenMark = 0
		previous = 0
	}
	if size := len(seen); size > 128 && size > previous {
		s.seenMark = size
	}
	if !shared {
		return nil, 0, false
	}
	info := seen[root]
	// Saturate multiplication for a caller-supplied large work allowance.
	limit := int(^uint(0) >> 1)
	if stepsPerNode <= limit/info.nodes {
		limit = stepsPerNode * info.nodes
	}
	b := &s.bdd
	// A single small trial can sit between two large ones. Keep the
	// allocation through that gap unless the next budget rules it out.
	// Two consecutive small trials release it even with an unlimited budget.
	unique, memo := len(b.unique), len(b.memo)
	uniqueNeed := max(unique, b.uniqueMark)
	if uniqueNeed > limit && len(leaves) < uniqueNeed-limit {
		uniqueNeed = limit + len(leaves)
	}
	b.unique = resetPredicateMap(b.unique, &b.uniqueMark, uniqueNeed)
	b.memo = resetPredicateMap(b.memo, &b.memoMark, limit)
	// Nodes are pointer-free. A small budget need not discard them
	// immediately, since reusing the slice requires no clearing.
	if b.uniqueMark/4 > unique || b.memoMark/4 > memo || cap(b.nodes) > predicateNodeReuse && cap(b.nodes)/4 > len(b.nodes) {
		defer b.trim(unique, memo, len(b.nodes))
	}
	b.nodes = append(b.nodes[:0], predicateBDDNode{}, predicateBDDNode{})
	b.limit, b.work = limit, 0
	// Terminals sort after every variable in apply.
	b.nodes[0].variable, b.nodes[1].variable = len(leaves), len(leaves)
	for i := range leaves {
		n := predicateBDDNode{i, 0, 1}
		b.unique[n] = len(b.nodes)
		b.nodes = append(b.nodes, n)
	}
	for _, node := range order {
		kind, left, right := read(node)
		key := predicateBDDKey{kind: int(kind), a: seen[left].id}
		if kind != ir.PredicateNot {
			key.b = seen[right].id
		}
		id, ok := b.apply(key)
		if !ok {
			return nil, 0, false
		}
		v := seen[node]
		v.id = id
		seen[node] = v
	}
	rootID := seen[root].id
	// Emit only reachable decisions, in preorder with the false edge first.
	// Remap IDs so the next block is often the false-edge fallthrough.
	s.ids = resetPredicateMap(s.ids, &s.idsMark, len(b.nodes))
	ids := s.ids
	ids[0], ids[1] = 0, 1
	pending := append(s.pending[:0], rootID)
	reachable := s.reachable[:0]
	defer func() { s.pending, s.reachable = pending[:0], reachable }()
	for len(pending) != 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if _, ok := ids[id]; ok {
			continue
		}
		ids[id] = len(reachable) + 2
		reachable = append(reachable, id)
		n := b.nodes[id]
		pending = append(pending, n.high, n.low)
	}
	if len(reachable) >= info.leaves {
		return nil, 0, false
	}
	out := make([]predicateDecision[N], len(reachable)+2)
	for _, id := range reachable {
		n := b.nodes[id]
		out[ids[id]] = predicateDecision[N]{leaves[n.variable], ids[n.low], ids[n.high]}
	}
	return out, ids[rootID], true
}

// Each branch gets work proportional to its expanded input. The IR limits the
// sum of those inputs, so repeated hard BDDs cannot multiply a global allowance.
type predicatePlanInfo struct{ id, leaves, nodes int }

func (b *predicateBDD) trim(unique, memo, nodes int) {
	if cap(b.nodes) > predicateNodeReuse && cap(b.nodes)/4 > max(nodes, len(b.nodes)) {
		b.nodes = nil
	}
	if b.uniqueMark/4 > max(unique, len(b.unique)) {
		b.unique, b.uniqueMark = make(map[predicateBDDNode]int), 0
	}
	if b.memoMark/4 > max(memo, len(b.memo)) {
		b.memo, b.memoMark = make(map[predicateBDDKey]int), 0
	}
}

// resetPredicateMap clears reusable storage, replacing it when its allocation
// peak exceeds 128 entries and a quarter of that peak exceeds the next need.
// A zero mark covers peaks within the reuse floor; larger peaks survive smaller
// trials until the allocation is replaced.
func resetPredicateMap[K comparable, V any](m map[K]V, mark *int, need int) map[K]V {
	if m != nil {
		if size := len(m); size > 128 && size > *mark {
			*mark = size
		}
		if *mark <= 128 || *mark/4 <= need {
			clear(m)
			return m
		}
	}
	*mark = 0
	return make(map[K]V)
}
