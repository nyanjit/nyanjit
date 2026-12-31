package ir_test

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// resultlessProgram is a function that stores 7 through its parameter and
// returns: straight-line, or with control and two returns of the branch's
// arms (Result -1 at both). results is its Signature's Results.
func resultlessProgram(control bool, results []abi.Word) *ir.Program {
	p := &ir.Program{
		Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 64},
			{Op: ir.OpConst, Imm: 7},
			{Op: ir.OpStore64, A: 0, B: 1},
		},
		Signature: abi.Signature{Results: results},
		Result:    -1,
	}
	if !control {
		return p
	}
	p.Instructions = append(p.Instructions,
		ir.Instruction{Op: ir.OpStore64, A: 0, B: 1},
		ir.Instruction{Op: ir.OpConst, Imm: 9},
		ir.Instruction{Op: ir.OpStore64, A: 0, B: 4})
	p.Control = &ir.Control{
		Labels: []bool{true, true, true}, LabelScopes: make([]int, 3), Params: make([]int, 3), ParamBits: make([][]uint8, 3),
		Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0},
			{Term: ir.TermBranch, End: 3, Arity: 1, To: 1, Other: 2, Result: 1, Values: []int{1},
				Predicate: &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: 1}},
			{IsLabel: true, Label: 1},
			{Term: ir.TermReturn, Start: 3, End: 4, Result: -1, To: -1, Other: -1},
			{IsLabel: true, Label: 2},
			{Term: ir.TermReturn, Start: 4, End: 6, Result: -1, To: -1, Other: -1},
		},
	}
	return p
}

// TestResultlessValidation checks the rules for a function without a
// result: a listed but empty Signature Results allows, and requires,
// returns that name no value (Result -1, no ResultParts), and Result -1
// is a return only there.
func TestResultlessValidation(t *testing.T) {
	none := []abi.Word{}
	one := []abi.Word{{Bits: 64}}
	for _, control := range []bool{false, true} {
		valid := resultlessProgram(control, none)
		sealed, err := ir.Seal(valid)
		if err != nil {
			t.Fatalf("control %v: a function without a result: %v", control, err)
		}
		if got := sealed.Signature().Results; got == nil || len(got) != 0 {
			t.Errorf("control %v: sealed Results %v, want listed and empty", control, got)
		}
		cases := []struct {
			name string
			edit func(p *ir.Program)
		}{
			{"nil Results", func(p *ir.Program) { p.Signature.Results = nil }},
			{"one result word", func(p *ir.Program) { p.Signature.Results = one }},
			{"a value returned", func(p *ir.Program) {
				if p.Control == nil {
					p.Result = 1
				} else {
					p.Control.Steps[3].Result = 1
				}
			}},
			{"ResultParts", func(p *ir.Program) {
				if p.Control == nil {
					p.Result, p.ResultParts = 1, []int{1, 1}
				} else {
					p.Control.Steps[5].Result, p.Control.Steps[5].ResultParts = 4, []int{4, 4}
				}
			}},
		}
		for _, c := range cases {
			p := resultlessProgram(control, none)
			c.edit(p)
			if _, err := ir.Seal(p); !errors.Is(err, ir.ErrInvalidProgram) {
				t.Errorf("control %v, %s: Seal %v, want ErrInvalidProgram", control, c.name, err)
			}
		}
	}
	// A control program of a function without a result may still
	// leave through a tail call, whose callee's result it ignores.
	tail := resultlessProgram(true, none)
	tail.Instructions[4] = ir.Instruction{Op: ir.OpConst, Imm: 0x1000}
	tail.Control.Steps[5] = ir.ControlStep{Term: ir.TermTailCall, Start: 4, End: 6, Result: -1, To: -1, Other: -1, Args: []int{4, 0}}
	if _, err := ir.Seal(tail); err != nil {
		t.Errorf("a tail call in a function without a result: %v", err)
	}
}

// TestProgramBuilderResultless checks that ProgramBuilder.Return takes no
// values after Results with no words, and only then.
func TestProgramBuilderResultless(t *testing.T) {
	build := func(results []abi.Word, declare bool, values int) (*ir.SealedProgram, error) {
		pb := ir.NewProgramBuilder()
		if declare {
			pb.Results(results...)
		}
		entry := pb.Entry()
		x := pb.Param(entry, abi.Word{Bits: 64})
		pb.Append(entry, ir.Instruction{Op: ir.OpStore64, A: x, B: x})
		pb.Return(entry, make([]int, values)...)
		return pb.Seal()
	}
	p, err := build(nil, true, 0)
	if err != nil {
		t.Fatalf("Results() then Return(): %v", err)
	}
	c := p.Control()
	if c == nil || len(c.Steps) != 2 || c.Steps[1].Term != ir.TermReturn || c.Steps[1].Result != -1 || len(c.Steps[1].ResultParts) != 0 {
		t.Fatalf("Results() then Return(): steps %+v, want one return of Result -1", c)
	}
	if got := p.Signature().Results; got == nil || len(got) != 0 {
		t.Errorf("Results() then Return(): Results %v, want listed and empty", got)
	}
	for _, c := range []struct {
		name    string
		results []abi.Word
		declare bool
		values  int
	}{
		{"Return() without Results", nil, false, 0},
		{"Return() after Results of a word", []abi.Word{{Bits: 64}}, true, 0},
		{"Return(x) after Results()", nil, true, 1},
	} {
		if _, err := build(c.results, c.declare, c.values); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: %v, want ErrInvalidProgram", c.name, err)
		}
	}
}
