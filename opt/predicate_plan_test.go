package opt

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

func readPredicatePlan(n *ir.PredicateExpr) (ir.PredicateKind, *ir.PredicateExpr, *ir.PredicateExpr) {
	return n.Kind, n.Left, n.Right
}

func evalPredicatePlanSource(n *ir.PredicateExpr, bits uint64) bool {
	switch n.Kind {
	case ir.PredicateAnd:
		return evalPredicatePlanSource(n.Left, bits) && evalPredicatePlanSource(n.Right, bits)
	case ir.PredicateOr:
		return evalPredicatePlanSource(n.Left, bits) || evalPredicatePlanSource(n.Right, bits)
	case ir.PredicateNot:
		return !evalPredicatePlanSource(n.Left, bits)
	default:
		return bits&(1<<n.Value) != 0
	}
}

func TestSharedPredicatePlanTruthTables(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x913, 0x845))
	reduced := 0
	for sample := range 500 {
		nodes := []*ir.PredicateExpr{}
		for i := range 6 {
			nodes = append(nodes, &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i})
		}
		for range 24 {
			kind := ir.PredicateKind(1 + rng.IntN(3))
			node := &ir.PredicateExpr{Kind: kind, Left: nodes[rng.IntN(len(nodes))]}
			if kind != ir.PredicateNot {
				node.Right = nodes[rng.IntN(len(nodes))]
			}
			nodes = append(nodes, node)
		}
		root := nodes[len(nodes)-1]
		var scratch predicatePlanScratch[*ir.PredicateExpr]
		plan, entry, ok := scratch.plan(root, 4, readPredicatePlan)
		if !ok {
			continue
		}
		reduced++
		for bits := uint64(0); bits < 64; bits++ {
			id := entry
			for steps := 0; id >= 2; steps++ {
				if steps >= 6 {
					t.Fatalf("sample %d has unordered or cyclic decisions", sample)
				}
				n := plan[id]
				if bits&(1<<n.leaf.Value) != 0 {
					id = n.high
				} else {
					id = n.low
				}
			}
			if got, want := id == 1, evalPredicatePlanSource(root, bits); got != want {
				t.Fatalf("sample %d bits %06b: %v, want %v", sample, bits, got, want)
			}
		}
	}
	if reduced < 100 {
		t.Fatalf("only %d samples exercised a reduced plan", reduced)
	}
}

func TestSharedPredicatePlanRepeatedAndAndConstants(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare}
	root := leaf
	for range 13 {
		root = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: root, Right: root}
	}
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	plan, entry, ok := scratch.plan(root, 4, readPredicatePlan)
	if !ok || len(plan) != 3 || entry != 2 || plan[2].leaf != leaf {
		t.Fatalf("repeated conjunction: %d nodes, entry %d, reduced %v", len(plan), entry, ok)
	}
	for _, kind := range []ir.PredicateKind{ir.PredicateAnd, ir.PredicateOr} {
		root = &ir.PredicateExpr{Kind: kind, Left: leaf, Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: leaf}}
		plan, entry, ok = scratch.plan(root, 4, readPredicatePlan)
		if !ok || len(plan) != 2 || entry != int(kind-ir.PredicateAnd) {
			t.Fatalf("constant %v: %d nodes, entry %d, reduced %v", kind, len(plan), entry, ok)
		}
	}
}

func TestPredicateBDDWorkBudget(t *testing.T) {
	b := predicateBDD{nodes: []predicateBDDNode{{variable: 1}, {variable: 1}, {variable: 0, low: 0, high: 1}}, unique: map[predicateBDDNode]int{}, memo: map[predicateBDDKey]int{}, work: ir.MaxPredicateNodes * 4, limit: ir.MaxPredicateNodes * 4}
	if _, ok := b.apply(predicateBDDKey{kind: int(ir.PredicateNot), a: 2}); ok {
		t.Fatal("exhausted plan must fall back")
	}
}

func TestSharedPredicatePlanHasNoFixedCeiling(t *testing.T) {
	nodes := make([]*ir.PredicateExpr, 32)
	for i := range nodes {
		nodes[i] = &ir.PredicateExpr{Value: i}
	}
	for len(nodes) > 1 {
		next := make([]*ir.PredicateExpr, 0, len(nodes)/2)
		for i := 0; i < len(nodes); i += 2 {
			next = append(next, &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: nodes[i], Right: nodes[i+1]})
		}
		nodes = next
	}
	root := nodes[0]
	root = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: root, Right: root}
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	plan, entry, ok := scratch.plan(root, 4, readPredicatePlan)
	if !ok || entry != 2 || len(plan) != 34 {
		t.Fatalf("uncapped input-proportional plan: nodes=%d entry=%d ok=%v", len(plan), entry, ok)
	}
}

func TestPredicatePlanReuseAcrossSizes(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare}
	small := &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: leaf}
	large := leaf
	for i := 1; i < 256; i++ {
		next := &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i}
		large = &ir.PredicateExpr{Kind: ir.PredicateOr, Left: large, Right: next}
	}
	large = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: large, Right: large}
	for _, budget := range []int{4, 64} {
		var reused predicatePlanScratch[*ir.PredicateExpr]
		for _, root := range []*ir.PredicateExpr{small, large, small, small, large, small} {
			got, entry, changed := reused.plan(root, budget, readPredicatePlan)
			var fresh predicatePlanScratch[*ir.PredicateExpr]
			want, wantEntry, wantChanged := fresh.plan(root, budget, readPredicatePlan)
			if !reflect.DeepEqual(got, want) || entry != wantEntry || changed != wantChanged {
				t.Fatalf("budget %d: reused plan differs from fresh scratch", budget)
			}
			if root == small && (!changed || entry != 2 || len(got) != 3 || got[2].leaf != leaf) {
				t.Fatal("small predicate after large trial did not reduce to its leaf")
			}
		}
	}
}

func TestPredicatePlanScratchRetention(t *testing.T) {
	leaf := func(v int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: v}
	}
	join := func(kind ir.PredicateKind, a, b *ir.PredicateExpr) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: kind, Left: a, Right: b}
	}
	t.Run("expanded DAG", func(t *testing.T) {
		var xs, ys []*ir.PredicateExpr
		for i := range 500 {
			xs, ys = append(xs, leaf(i)), append(ys, leaf(100000+i))
		}
		pre, body := xs[0], join(ir.PredicateAnd, xs[0], ys[0])
		for _, n := range append(xs[1:], ys...) {
			pre = join(ir.PredicateOr, pre, n)
		}
		for i := 1; i < len(xs); i++ {
			body = join(ir.PredicateOr, body, join(ir.PredicateAnd, xs[i], ys[i]))
		}
		var scratch predicatePlanScratch[*ir.PredicateExpr]
		scratch.plan(join(ir.PredicateAnd, pre, body), 4, readPredicatePlan)
		oldMemo, oldUnique := scratch.bdd.memo, scratch.bdd.unique
		if len(oldMemo) <= 128 || len(oldUnique) <= 128 {
			t.Fatal("large trial did not grow both BDD maps")
		}
		root := leaf(7)
		for range 12 {
			root = join(ir.PredicateAnd, root, root)
		}
		var fresh predicatePlanScratch[*ir.PredicateExpr]
		want, wantEntry, wantChanged := fresh.plan(root, 4, readPredicatePlan)
		// Usage is known after a trial, so large storage may survive the first
		// small DAG, but must be shed by the second.
		for range 2 {
			got, entry, changed := scratch.plan(root, 4, readPredicatePlan)
			if !reflect.DeepEqual(got, want) || entry != wantEntry || changed != wantChanged {
				t.Fatal("retained scratch changed the DAG plan")
			}
		}
		if reflect.ValueOf(oldMemo).Pointer() == reflect.ValueOf(scratch.bdd.memo).Pointer() {
			t.Error("large memo map survived two small DAG trials")
		}
		if reflect.ValueOf(oldUnique).Pointer() == reflect.ValueOf(scratch.bdd.unique).Pointer() {
			t.Error("large unique map survived two small DAG trials")
		}
		if cap(scratch.bdd.nodes) > 2048 {
			t.Errorf("large node buffer survived two small trials: capacity %d", cap(scratch.bdd.nodes))
		}
		memo, unique := scratch.bdd.memo, scratch.bdd.unique
		for range 10 {
			scratch.plan(root, 4, readPredicatePlan)
			if reflect.ValueOf(memo).Pointer() != reflect.ValueOf(scratch.bdd.memo).Pointer() ||
				reflect.ValueOf(unique).Pointer() != reflect.ValueOf(scratch.bdd.unique).Pointer() {
				t.Fatal("steady-state small DAG replaced BDD maps")
			}
		}
	})
	t.Run("geometric shrink", func(t *testing.T) {
		var scratch predicatePlanScratch[*ir.PredicateExpr]
		tree := func(nodes int) *ir.PredicateExpr {
			root := leaf(0)
			for range nodes - 1 {
				root = &ir.PredicateExpr{Kind: ir.PredicateNot, Left: root}
			}
			return root
		}
		scratch.plan(tree(512), 4, readPredicatePlan)
		large := scratch.seen
		scratch.plan(tree(128), 4, readPredicatePlan)
		if reflect.ValueOf(large).Pointer() != reflect.ValueOf(scratch.seen).Pointer() {
			t.Fatal("quarter-size trial should reuse the seen map")
		}
		scratch.plan(tree(32), 4, readPredicatePlan)
		if reflect.ValueOf(large).Pointer() == reflect.ValueOf(scratch.seen).Pointer() {
			t.Fatal("seen map forgot its peak across geometric shrink")
		}
	})
	t.Run("seen mark after copy", func(t *testing.T) {
		tree := func(nodes int) *ir.PredicateExpr {
			root := leaf(0)
			for range nodes - 1 {
				root = &ir.PredicateExpr{Kind: ir.PredicateNot, Left: root}
			}
			return root
		}
		var small predicatePlanScratch[*ir.PredicateExpr]
		small.plan(tree(600), 4, readPredicatePlan)
		small.plan(tree(100), 4, readPredicatePlan)
		floor := small.seen
		small.plan(tree(100), 4, readPredicatePlan)
		if reflect.ValueOf(floor).Pointer() != reflect.ValueOf(small.seen).Pointer() {
			t.Error("seen map inherited the old peak after copying within the floor")
		}
		var above predicatePlanScratch[*ir.PredicateExpr]
		above.plan(tree(1000), 4, readPredicatePlan)
		above.plan(tree(200), 4, readPredicatePlan)
		peak := above.seen
		above.plan(tree(40), 4, readPredicatePlan)
		if reflect.ValueOf(peak).Pointer() == reflect.ValueOf(above.seen).Pointer() {
			t.Error("seen map lost the new allocation's peak after copying above the floor")
		}
	})
}

func TestPredicatePlanBudgetExhaustionReuse(t *testing.T) {
	join := func(kind ir.PredicateKind, a, b *ir.PredicateExpr) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: kind, Left: a, Right: b}
	}
	var xs, ys []*ir.PredicateExpr
	for i := range 20 {
		xs = append(xs, &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i})
		ys = append(ys, &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i + 20})
	}
	pre, body := xs[0], join(ir.PredicateAnd, xs[0], ys[0])
	for _, n := range append(xs[1:], ys...) {
		pre = join(ir.PredicateOr, pre, n)
	}
	for i := 1; i < len(xs); i++ {
		body = join(ir.PredicateOr, body, join(ir.PredicateAnd, xs[i], ys[i]))
	}
	big := join(ir.PredicateAnd, pre, body)
	root := join(ir.PredicateAnd, big, join(ir.PredicateOr, big, big))
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	for range 2 {
		if _, _, changed := scratch.plan(root, 4, readPredicatePlan); changed || scratch.bdd.work <= scratch.bdd.limit {
			t.Fatal("test input did not exhaust the planning budget")
		}
	}
	memo, unique := scratch.bdd.memo, scratch.bdd.unique
	allocs := testing.AllocsPerRun(20, func() {
		scratch.plan(root, 4, readPredicatePlan)
	})
	if allocs != 0 {
		t.Errorf("steady-state exhausted trials allocate: %g allocations per trial", allocs)
	}
	if reflect.ValueOf(memo).Pointer() != reflect.ValueOf(scratch.bdd.memo).Pointer() ||
		reflect.ValueOf(unique).Pointer() != reflect.ValueOf(scratch.bdd.unique).Pointer() {
		t.Error("steady-state exhausted trials replaced BDD maps")
	}
}

func TestPredicatePlanAlternatingReuse(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare}
	small := leaf
	for range 12 {
		small = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: small, Right: small}
	}
	big := leaf
	for i := 1; i <= 300; i++ {
		big = &ir.PredicateExpr{Kind: ir.PredicateOr, Left: big, Right: &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i}}
	}
	big = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: big, Right: big}
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	scratch.plan(big, 4, readPredicatePlan)
	b := &scratch.bdd
	memo, unique, nodes := b.memo, b.unique, b.nodes
	if len(memo) <= 128 || len(unique) <= 128 {
		t.Fatal("fixture did not grow both maps")
	}
	for range 3 {
		scratch.plan(small, 4, readPredicatePlan)
		scratch.plan(big, 4, readPredicatePlan)
		if reflect.ValueOf(memo).Pointer() != reflect.ValueOf(b.memo).Pointer() || reflect.ValueOf(unique).Pointer() != reflect.ValueOf(b.unique).Pointer() || &nodes[0] != &b.nodes[0] {
			t.Fatal("alternating trials discarded reusable storage")
		}
	}
}

func TestPredicatePlanBoundedReuse(t *testing.T) {
	leaf := func(v int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: v}
	}
	join := func(kind ir.PredicateKind, a, b *ir.PredicateExpr) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: kind, Left: a, Right: b}
	}
	var xs, ys []*ir.PredicateExpr
	for i := range 500 {
		xs, ys = append(xs, leaf(i)), append(ys, leaf(100000+i))
	}
	pre, body := xs[0], join(ir.PredicateAnd, xs[0], ys[0])
	for _, n := range append(xs[1:], ys...) {
		pre = join(ir.PredicateOr, pre, n)
	}
	for i := 1; i < len(xs); i++ {
		body = join(ir.PredicateOr, body, join(ir.PredicateAnd, xs[i], ys[i]))
	}
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	scratch.plan(join(ir.PredicateAnd, pre, body), 4, readPredicatePlan)
	memo, unique := scratch.bdd.memo, scratch.bdd.unique
	a, b, c := leaf(1), leaf(2), leaf(3)
	root := join(ir.PredicateOr, join(ir.PredicateAnd, a, b), join(ir.PredicateAnd, a, c))
	got, entry, changed := scratch.plan(root, 4, readPredicatePlan)
	var fresh predicatePlanScratch[*ir.PredicateExpr]
	want, wantEntry, wantChanged := fresh.plan(root, 4, readPredicatePlan)
	if !reflect.DeepEqual(got, want) || entry != wantEntry || changed != wantChanged {
		t.Fatal("bounded reuse changed the plan")
	}
	if reflect.ValueOf(memo).Pointer() == reflect.ValueOf(scratch.bdd.memo).Pointer() ||
		reflect.ValueOf(unique).Pointer() == reflect.ValueOf(scratch.bdd.unique).Pointer() {
		t.Fatal("small bounded trial cleared and retained oversized BDD maps")
	}
}

func TestPredicateMapHighWater(t *testing.T) {
	m := make(map[int]int)
	for i := range 1024 {
		m[i] = i
	}
	large, mark := m, 0
	m = resetPredicateMap(m, &mark, 512)
	if mark != 1024 || reflect.ValueOf(m).Pointer() != reflect.ValueOf(large).Pointer() || len(m) != 0 {
		t.Fatal("same-size reuse did not retain the allocation's peak")
	}
	for i := range 256 {
		m[i] = i
	}
	m = resetPredicateMap(m, &mark, 64)
	if mark != 0 || reflect.ValueOf(m).Pointer() == reflect.ValueOf(large).Pointer() {
		t.Fatal("reallocation did not reset the peak after a smaller trial")
	}
	for i := range 32 {
		m[i] = i
	}
	small := m
	m = resetPredicateMap(m, &mark, 1)
	if mark > 128 || reflect.ValueOf(m).Pointer() != reflect.ValueOf(small).Pointer() {
		t.Fatal("new allocation inherited the old peak")
	}
	mark = 1024
	m = resetPredicateMap[int, int](nil, &mark, 1024)
	if m == nil || mark != 0 {
		t.Fatal("nil-map allocation did not reset the peak")
	}
	rng := rand.New(rand.NewPCG(0x512, 0x128))
	peak := 0
	for range 1000 {
		size, need := rng.IntN(1025), rng.IntN(300)
		for i := range size {
			m[i] = i
		}
		peak = max(peak, len(m))
		wantReplace := peak > 128 && peak/4 > need
		old := m
		m = resetPredicateMap(m, &mark, need)
		replaced := reflect.ValueOf(m).Pointer() != reflect.ValueOf(old).Pointer()
		if replaced != wantReplace || len(m) != 0 {
			t.Fatalf("peak %d, need %d: replacement %v, want %v", peak, need, replaced, wantReplace)
		}
		if replaced {
			peak = 0
		}
	}
}

// A shared leaf in (x AND x) needs one initial unique entry in addition
// to the work budget of 3 expanded nodes times 11 steps. The map is kept
// through four times that total and replaced above the next quarter.
func TestPredicateUniqueLeafBudget(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare}
	root := &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: leaf}
	for _, previous := range []int{4 * 34, 4 * 35} {
		var scratch predicatePlanScratch[*ir.PredicateExpr]
		b := &scratch.bdd
		b.unique = make(map[predicateBDDNode]int, previous)
		for i := range previous {
			b.unique[predicateBDDNode{variable: i}] = i
		}
		scratch.plan(root, 11, readPredicatePlan)
		want := 0
		if previous == 4*34 {
			want = previous
		}
		if b.uniqueMark != want {
			t.Errorf("after %d unique entries: mark %d, want %d", previous, b.uniqueMark, want)
		}
	}
}
