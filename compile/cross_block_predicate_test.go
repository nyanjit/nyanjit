package compile

import (
	"github.com/nyanjit/nyanjit/ir"
	"slices"
	"testing"
)

func TestThreadedPredicateRemapsAnchorsAndSharing(t *testing.T) {
	t.Run("segment operands", testControlSegmentOperands)

	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 3, Other: 5, WithValue: true, Anchor: 7, HasAnchor: true}
	memo := map[*ir.PredicateExpr]*ir.PredicateExpr{leaf: leaf}
	remap := func(id int) int { return id + 20 }
	got := remapPredicate(leaf, memo, remap)
	if got == leaf || got.Value != 23 || got.Other != 25 || got.Anchor != 27 || got.Condition != leaf.Condition || !got.WithValue || !got.HasAnchor {
		t.Fatalf("incorrect relocated comparison: %+v", got)
	}
	if leaf.Value != 3 || leaf.Other != 5 || leaf.Anchor != 7 {
		t.Fatal("remapping mutated source")
	}
	graph := &ir.PredicateExpr{Kind: ir.PredicateOr, Left: leaf, Right: leaf}
	copied := remapPredicate(graph, memo, remap)
	if copied == graph || copied.Left == leaf || copied.Left != copied.Right || *copied.Left != *got {
		t.Fatalf("lost shared predicate identity or operands: %+v", copied)
	}
}

// Check relocation against the generated field rules, including operations
// normally expanded before control lowering.
func testControlSegmentOperands(t *testing.T) {
	var arena segmentArena
	b := loweringInput{code: make([]instruction, 8)}
	step := ir.ControlStep{Start: 4, End: 8, Term: ir.TermReturn, Result: 7}
	for op := ir.Opcode(0); op < checkOpcodeEnd; op++ {
		fields := checkFieldRules[op]
		// Populate even unused fields to detect accidental extra inputs.
		probe := instruction{Op: op, A: 1, B: 2, C: 3, Args: []int{4, 5, 4}}
		var a, other [3]int
		inputs := checkInputs(fields, &probe, a[:0])
		if expected := probe.InputsInto(other[:0]); !slices.Equal(inputs, expected) {
			t.Errorf("opcode %d: checkInputs = %v, InputsInto = %v", op, inputs, expected)
		}

		// The Stream checker relies on the recorder checking every fixed
		// input. Call projections name their call separately and intrinsics
		// are rewritten from Args before recording.
		if shape := baselineShapes[op]; shape.ok && op != ir.OpCallResult && !isIntrinsic(op) {
			probe.Args = nil
			if n := len(probe.InputsInto(other[:0])); int(shape.operands) != n {
				t.Errorf("opcode %d: recorder checks %d fixed inputs, want %d", op, shape.operands, n)
			}
		}

		src, want := instruction{Op: op}, instruction{Op: op}
		if fields&cfA != 0 {
			src.A, want.A = 4, 0
		}
		if fields&cfB != 0 {
			src.B, want.B = 5, 1
		}
		if fields&cfC != 0 {
			src.C, want.C = 6, 2
		}
		if fields&cfArgs != 0 {
			src.Args, want.Args = []int{6, 4, 5}, []int{2, 0, 1}
		}
		b.code[7] = src
		got := b.controlSegment(step, nil, &arena).ops[3]
		if got.A != want.A || got.B != want.B || got.C != want.C || !slices.Equal(got.Args, want.Args) {
			t.Errorf("opcode %d: relocated operands (%d,%d,%d,%v), want (%d,%d,%d,%v)", op, got.A, got.B, got.C, got.Args, want.A, want.B, want.C, want.Args)
		}
		if fields&cfArgs != 0 && (!slices.Equal(src.Args, []int{6, 4, 5}) || len(got.Args) > 0 && &src.Args[0] == &got.Args[0]) {
			t.Errorf("opcode %d: borrowed or changed source arguments", op)
		}
	}
}
