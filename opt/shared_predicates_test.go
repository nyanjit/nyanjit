package opt_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
	"github.com/moriyoshi/nyanjit/opt"
)

// The branch segment leaves an inner scope; all inserted labels must be in
// the outer scope. Root Vars make the scope check mandatory, when requested.
func predicateProgram(seed uint64, vars, scope bool) *ir.Program {
	b := n.NewBuilder()
	xs := make([]n.Value, 6)
	for i := range xs {
		xs[i] = b.Param()
	}
	_ = b.Add(xs[0], xs[1])
	if vars {
		v := b.Var(xs[0])
		_ = b.Get(v)
	}
	if scope {
		b.Enter()
		if vars {
			v := b.Var(xs[1])
			_ = b.Get(v)
		}
		b.Leave()
	}
	yes := b.NewLabel()
	b.Branch(b.IsZero(xs[0]), yes)
	b.Return(b.Const(11))
	b.Bind(yes)
	b.Return(b.Const(29))
	sealed, err := b.Finish()
	if err != nil {
		panic(err)
	}
	p := sealed.Clone()
	rng := rand.New(rand.NewPCG(seed, 0x913))
	nodes := make([]*ir.PredicateExpr, 6)
	for i := range nodes {
		nodes[i] = &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: i, Condition: ir.BranchNotEqual}
	}
	if seed&1 != 0 {
		nodes[5] = &ir.PredicateExpr{Value: 6, Other: 0, WithValue: true, Condition: ir.BranchBelow, HasAnchor: true, Anchor: 6}
	}
	// Twelve joins plus the final duplicate expand to at most 16,383 nodes.
	for range 12 {
		kind := ir.PredicateKind(1 + rng.IntN(3))
		node := &ir.PredicateExpr{Kind: kind, Left: nodes[rng.IntN(len(nodes))]}
		if kind != ir.PredicateNot {
			node.Right = nodes[rng.IntN(len(nodes))]
		}
		nodes = append(nodes, node)
	}
	root := nodes[len(nodes)-1]
	// Explicit sharing guarantees every seed exercises either a reduction or
	// a bounded fallback, rather than accidentally generating only trees.
	root = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: root, Right: root}
	for i, s := range p.Control.Steps {
		if !s.IsLabel && s.Term == ir.TermBranch {
			p.Control.Steps[i].Predicate = root
			p.Control.Steps[i].Values = []int{0, 1, 2, 3, 4, 5, 6}
		}
	}
	return p
}

func checkPredicateRewrite(t *testing.T, seed uint64, vars, scope bool) {
	t.Helper()
	p := predicateProgram(seed, vars, scope)
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	original := sealed.Clone()
	rewritten, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
	if err != nil {
		t.Fatalf("seed %d vars=%v scope=%v: %v", seed, vars, scope, err)
	}
	for bits := range 64 {
		args := make([]uint64, 6)
		for i := range args {
			args[i] = uint64(bits >> i & 1)
		}
		want, e := irinterp.Run(sealed, args, nil)
		if e != nil {
			t.Fatal(e)
		}
		got, e := irinterp.Run(rewritten, args, nil)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d bits %06b: %v %v want %v", seed, bits, got, e, want)
		}
	}
	if !reflect.DeepEqual(original, sealed.Clone()) {
		t.Fatal("input changed")
	}
	// A pass result cannot alias its borrowed source, even when used directly.
	direct, err := (opt.SharedPredicates{}).Run(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if direct != nil {
		for _, s := range direct.Control.Steps {
			if s.Predicate != nil {
				s.Predicate.Immediate = 999
			}
		}
		direct.Instructions[0].Imm = 999
		if !reflect.DeepEqual(original, sealed.Clone()) {
			t.Fatal("direct output aliases input")
		}
	}
}

func TestSharedPredicatesInterpreterTruthTables(t *testing.T) {
	for seed := range uint64(100) {
		for _, vars := range []bool{false, true} {
			for _, scope := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d/vars%v/scope%v", seed, vars, scope), func(t *testing.T) { checkPredicateRewrite(t, seed, vars, scope) })
			}
		}
	}
}

func FuzzSharedPredicates(f *testing.F) {
	for _, seed := range []uint64{0, 1, 2, 17, 41, 93} {
		f.Add(seed, true, true)
	}
	f.Fuzz(func(t *testing.T, seed uint64, vars, scope bool) { checkPredicateRewrite(t, seed, vars, scope) })
}

func TestSharedPredicatesConstantsTreesAndBudget(t *testing.T) {
	for _, kind := range []ir.PredicateKind{ir.PredicateAnd, ir.PredicateOr} {
		p := predicateProgram(0, false, false)
		leaf := &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
		for i, s := range p.Control.Steps {
			if s.Term == ir.TermBranch {
				p.Control.Steps[i].Predicate = &ir.PredicateExpr{Kind: kind, Left: leaf, Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: leaf}}
			}
		}
		sealed, err := ir.Seal(p)
		if err != nil {
			t.Fatal(err)
		}
		rewritten, err := (opt.SharedPredicates{}).Run(sealed)
		if err != nil {
			t.Fatal(err)
		}
		if rewritten == nil {
			t.Fatal("constant not reduced")
		}
		for _, s := range rewritten.Control.Steps {
			if s.Term == ir.TermBranch {
				t.Fatal("constant kept branch")
			}
		}
		if err := rewritten.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	p := predicateProgram(0, false, false)
	for i, s := range p.Control.Steps {
		if s.Term == ir.TermBranch {
			p.Control.Steps[i].Predicate = &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
		}
	}
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := (opt.SharedPredicates{}).Run(sealed); out != nil || err != nil {
		t.Fatalf("tree changed: %v", err)
	}
	for _, steps := range []int{1, 4, int(^uint(0) >> 1)} {
		sealed, err := ir.Seal(predicateProgram(41, true, true))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (opt.Pipeline{opt.SharedPredicates{StepsPerNode: steps}}).Run(sealed); err != nil {
			t.Fatal(err)
		}
	}
	for _, steps := range []int{-1, -int(^uint(0) >> 1), -int(^uint(0)>>1) - 1} {
		source := predicateProgram(41, true, true)
		// Four expanded nodes make -MaxInt * nodes wrap to a positive bound.
		leaf := &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
		for i, step := range source.Control.Steps {
			if step.Term == ir.TermBranch {
				source.Control.Steps[i].Predicate = &ir.PredicateExpr{Kind: ir.PredicateNot, Left: &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: leaf}}
			}
		}
		sealed, err := ir.Seal(source)
		if err != nil {
			t.Fatal(err)
		}
		out, err := (opt.SharedPredicates{StepsPerNode: steps}).Run(sealed)
		if err != nil || out != nil {
			t.Fatalf("negative work allowance %d: output=%v err=%v", steps, out != nil, err)
		}
	}
}

func TestSharedPredicatesEdgesAndReturnParts(t *testing.T) {
	// Both edges have parameters (critical edges), and a switch is copied
	// without changing its cases or arguments. The final return has two words.
	leaf := &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
	p := &ir.Program{Result: -1, Instructions: []ir.Instruction{
		{Op: ir.OpParam}, {Op: ir.OpConst, Imm: 11}, {Op: ir.OpConst, Imm: 29},
		{Op: ir.OpLabelParam}, {Op: ir.OpLabelParam}, {Op: ir.OpLabelParam},
	}, Control: &ir.Control{
		Labels: []bool{true, true, true, true}, LabelScopes: make([]int, 4), Params: []int{0, 1, 1, 1}, ParamBits: [][]uint8{nil, {64}, {64}, {64}},
		Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0}, {Start: 0, End: 3, Arity: 1, Result: 0, Term: ir.TermBranch, Predicate: &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: leaf}, Values: []int{0}, To: 1, Args: []int{1}, Other: 2, OtherArgs: []int{2}},
			{IsLabel: true, Label: 1}, {Start: 3, End: 4, Term: ir.TermJump, To: 3, Args: []int{3}},
			{IsLabel: true, Label: 2}, {Start: 4, End: 5, Term: ir.TermSwitch, Selector: 4, Cases: []int{3, 3}, To: 3, Args: []int{4}},
			{IsLabel: true, Label: 3}, {Start: 5, End: 6, Term: ir.TermReturn, Result: 5, ResultParts: []int{5, 2}},
		},
	}}
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	after, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after.Control().Steps[5], sealed.Control().Steps[5]) {
		t.Fatal("switch changed")
	}
	for _, x := range []uint64{0, 1} {
		want, e := irinterp.Run(sealed, []uint64{x}, nil)
		if e != nil {
			t.Fatal(e)
		}
		got, e := irinterp.Run(after, []uint64{x}, nil)
		if e != nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("%v %v want %v", got, e, want)
		}
	}
	// Distinct decision edges must own their argument arrays even when they
	// reach the same original target. Test Run directly, before sealing.
	aliased := p.Clone()
	second := &ir.PredicateExpr{Value: 0, Condition: ir.BranchBelow, Immediate: 17}
	shared := &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: second}
	aliased.Control.Steps[1].Predicate = &ir.PredicateExpr{Kind: ir.PredicateOr, Left: shared, Right: shared}
	borrowed, e := ir.Seal(aliased)
	if e != nil {
		t.Fatal(e)
	}
	mutable, e := (opt.SharedPredicates{}).Run(borrowed)
	if e != nil || mutable == nil {
		t.Fatalf("edge rewrite: %v", e)
	}
	arguments := map[*int]bool{}
	for _, step := range mutable.Control.Steps {
		for _, args := range [][]int{step.Args, step.OtherArgs} {
			if len(args) == 0 {
				continue
			}
			if arguments[&args[0]] {
				t.Fatal("rewritten edges share an argument array")
			}
			arguments[&args[0]] = true
		}
	}
	for _, kind := range []ir.PredicateKind{ir.PredicateAnd, ir.PredicateOr} {
		constant := p.Clone()
		constant.Control.Steps[1].Predicate = &ir.PredicateExpr{Kind: kind, Left: leaf, Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: leaf}}
		input, e := ir.Seal(constant)
		if e != nil {
			t.Fatal(e)
		}
		output, e := (opt.Pipeline{opt.SharedPredicates{}}).Run(input)
		if e != nil {
			t.Fatal(e)
		}
		for _, x := range []uint64{0, 1} {
			want, e := irinterp.Run(input, []uint64{x}, nil)
			if e != nil {
				t.Fatal(e)
			}
			got, e := irinterp.Run(output, []uint64{x}, nil)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("constant edge args: %v %v want %v", got, e, want)
			}
		}
	}
	// A two-entry cycle remains irreducible. Use the zero input so the
	// interpreter takes the exit; validation checks the entire graph.
	pair := &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: &ir.PredicateExpr{Value: 0, Condition: ir.BranchBelow, Immediate: 17}}
	p = &ir.Program{Result: -1, Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpConst, Imm: 11}}, Control: &ir.Control{
		Labels: []bool{true, true, true, true}, LabelScopes: make([]int, 4), Params: make([]int, 4), ParamBits: make([][]uint8, 4), Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0}, {Start: 0, End: 2, Arity: 1, Term: ir.TermBranch, Result: 0, Values: []int{0}, Predicate: &ir.PredicateExpr{Kind: ir.PredicateOr, Left: pair, Right: pair}, To: 1, Other: 2},
			{IsLabel: true, Label: 1}, {Start: 2, End: 2, Term: ir.TermBranch, Result: 0, Values: []int{0}, Predicate: leaf, To: 2, Other: 3},
			{IsLabel: true, Label: 2}, {Start: 2, End: 2, Term: ir.TermBranch, Result: 0, Values: []int{0}, Predicate: leaf, To: 1, Other: 3},
			{IsLabel: true, Label: 3}, {Start: 2, End: 2, Term: ir.TermReturn, Result: 1},
		},
	}}
	sealed, err = ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	after, err = (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
	if err != nil {
		t.Fatal(err)
	}
	want, err := irinterp.Run(sealed, []uint64{0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := irinterp.Run(after, []uint64{0}, nil)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("irreducible control: %v %v want %v", got, err, want)
	}

}

func TestSharedPredicatesLabelsUseEndScope(t *testing.T) {
	a := &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
	b := &ir.PredicateExpr{Value: 0, Condition: ir.BranchBelow, Immediate: 17}
	pair := &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: a, Right: b}
	p := &ir.Program{Result: -1,
		Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpSet, Bits: 64, Type: ir.Scalar(64), Variable: 0, A: 0}, {Op: ir.OpScopeEnter, Imm: 1}, {Op: ir.OpScopeEnter, Imm: 2}, {Op: ir.OpScopeLeave, Imm: 2}, {Op: ir.OpConst, Imm: 11}, {Op: ir.OpConst, Imm: 29}, {Op: ir.OpScopeLeave, Imm: 1}},
		Variables:    []ir.Variable{{Type: ir.Scalar(64), Declaration: 1, Initial: []int{0}}},
		ScopeExits:   []ir.ScopeExit{{ID: 2, Parent: 1, Enter: 3, Position: 5}, {ID: 1, Enter: 2, Position: 8}},
		Control: &ir.Control{Labels: []bool{true, true, true}, LabelScopes: []int{0, 1, 1}, Params: make([]int, 3), ParamBits: make([][]uint8, 3), Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0}, {Start: 0, End: 5, LeaveEnd: 1, Arity: 1, Term: ir.TermBranch, Result: 0, Values: []int{0}, Predicate: &ir.PredicateExpr{Kind: ir.PredicateOr, Left: pair, Right: pair}, To: 1, Other: 2},
			{IsLabel: true, Label: 1}, {Start: 5, End: 6, LeaveStart: 1, LeaveEnd: 1, Term: ir.TermReturn, Result: 5},
			{IsLabel: true, Label: 2}, {Start: 6, End: 8, LeaveStart: 1, LeaveEnd: 2, Term: ir.TermReturn, Result: 6},
		}},
	}
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	after, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Control().Labels) != 4 || after.Control().LabelScopes[3] != 1 {
		t.Fatalf("end scope: %v", after.Control().LabelScopes)
	}
	for _, x := range []uint64{0, 1, 16, 17, 42} {
		want, e := irinterp.Run(sealed, []uint64{x}, nil)
		if e != nil {
			t.Fatal(e)
		}
		got, e := irinterp.Run(after, []uint64{x}, nil)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("x=%d: %v %v want %v", x, got, e, want)
		}
	}
}

func TestSharedPredicatesFoldedTypedParameters(t *testing.T) {
	vector, mask := ir.Vec(2, 64), ir.Mask(2)
	for _, aliases := range []bool{false, true} {
		leaf := &ir.PredicateExpr{Value: 0, Condition: ir.BranchNotEqual}
		p := &ir.Program{Result: -1, Instructions: []ir.Instruction{
			{Op: ir.OpParam}, {Op: ir.OpVZero, Type: vector, Bits: 64}, {Op: ir.OpVCompare, Type: mask, Bits: 64, A: 1, B: 1, Imm: uint64(ir.BranchEqual)}, {Op: ir.OpConst, Imm: 11},
			{Op: ir.OpLabelParam, Type: vector, Bits: 64}, {Op: ir.OpLabelParam, Type: mask, Bits: 64, Imm: 1},
			{Op: ir.OpLabelParam, Type: vector, Bits: 64}, {Op: ir.OpLabelParam, Type: mask, Bits: 64, Imm: 1},
		}, Control: &ir.Control{Labels: []bool{true, true, true}, LabelScopes: make([]int, 3), Params: []int{0, 2, 2}, ParamBits: [][]uint8{nil, {64, 64}, {64, 64}}, ParamTypes: [][]ir.Type{nil, {vector, mask}, {vector, mask}}, Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0}, {Start: 0, End: 4, Arity: 1, Term: ir.TermBranch, Result: 0, Values: []int{0}, Predicate: &ir.PredicateExpr{Kind: ir.PredicateOr, Left: leaf, Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: leaf}}, To: 1, Other: 2, Args: []int{1, 2}, OtherArgs: []int{1, 2}},
			{IsLabel: true, Label: 1}, {Start: 4, End: 6, Term: ir.TermReturn, Result: 3},
			{IsLabel: true, Label: 2}, {Start: 6, End: 8, Term: ir.TermReturn, Result: 3},
		}}}
		if aliases {
			p.Instructions = p.Instructions[:6]
			p.Control.Steps = append(p.Control.Steps[:3], ir.ControlStep{IsLabel: true, Label: 2}, ir.ControlStep{Start: 4, End: 6, Term: ir.TermReturn, Result: 3})
		}
		sealed, e := ir.Seal(p)
		if e != nil {
			t.Fatal(e)
		}
		after, e := (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
		if e != nil {
			t.Fatalf("aliases=%v: %v", aliases, e)
		}
		if aliases && len(after.Control().Labels) != 3 {
			t.Fatal("alias block already had a predecessor")
		}
		if !aliases && len(after.Control().Labels) != 4 {
			t.Fatal("orphan parameter block lost its unreachable predecessor")
		}
		want, e := irinterp.Run(sealed, []uint64{0}, nil)
		if e != nil {
			t.Fatal(e)
		}
		got, e := irinterp.Run(after, []uint64{0}, nil)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("typed params: %v %v want %v", got, e, want)
		}
	}
}
