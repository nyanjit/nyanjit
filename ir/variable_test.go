package ir_test

import (
	"errors"
	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
	"strings"
	"testing"
)

func variableProgram(t *testing.T) *ir.Program {
	b := n.NewBuilder()
	outer := b.Var(b.ConstBits(32, 1))
	b.Enter()
	inner := b.Var(b.ConstBits(32, 2))
	_ = b.Get(inner)
	b.Leave()
	b.Return(b.Get(outer))
	p, e := b.Finish()
	if e != nil {
		t.Fatal(e)
	}
	return p.Clone()
}
func TestVariableIRValidation(t *testing.T) {
	for _, modify := range []func(*ir.Program){
		func(p *ir.Program) { p.Instructions[p.Result].Variable = 1 },
		func(p *ir.Program) { p.Variables[0].Region = 999 },
		func(p *ir.Program) { p.Variables[0].Initial[0] = p.Variables[0].Declaration },
		func(p *ir.Program) { p.Instructions[p.Result].Bits = 64 },
		func(p *ir.Program) { p.Instructions[p.Result].Variable = -1 },
		func(p *ir.Program) { p.Instructions[p.Variables[0].Declaration].Type = ir.Scalar(64) },
	} {
		p := variableProgram(t)
		modify(p)
		if e := p.Validate(); !errors.Is(e, ir.ErrInvalidProgram) {
			t.Fatalf("malformed vars accepted:%v", e)
		}
	}
}
func TestCaptureInitializationCannotBeRemoved(t *testing.T) {
	b := n.NewBuilder()
	x := b.ParamNative()
	b.Enter()
	l := b.NewLabel()
	b.Jump(l)
	b.Bind(l)
	y := b.Add(x, b.ConstNative(1))
	b.Leave(y)
	b.Return(y)
	sealed, e := b.Finish()
	if e != nil {
		t.Fatal(e)
	}
	p := sealed.Clone()
	p.Instructions[p.Variables[0].Declaration].Args = nil
	if e := p.Validate(); !errors.Is(e, ir.ErrInvalidProgram) {
		t.Fatalf("missing capture initializer:%v", e)
	}
}

// TestVariableNeedsEnteredRegion checks that a Var's region is the root or a
// scope its OpScopeEnter opens. A scope without markers is never active: a
// mutable Var there fails at its declaring Set, but a never-read capture
// would pass every access check.
func TestVariableNeedsEnteredRegion(t *testing.T) {
	k := func(v uint64) ir.Instruction { return ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v} }
	for _, tc := range []struct {
		name string
		p    *ir.Program
		want string
	}{
		{"capture in an unmarked scope", &ir.Program{
			Instructions: []ir.Instruction{k(5), k(6), k(7)}, Result: 2,
			ScopeExits: []ir.ScopeExit{{ID: 1, Enter: 1, Position: 3}},
			Variables:  []ir.Variable{{Type: ir.Scalar(64), Region: 1, Declaration: 1, Initial: []int{0}, Immutable: true}},
		}, "Var 0 has invalid declaration or region"},
		{"mutable Var in an unmarked scope", &ir.Program{
			Instructions: []ir.Instruction{k(5), {Op: ir.OpSet, Bits: 64, Variable: 0, A: 0}, k(7)}, Result: 2,
			ScopeExits: []ir.ScopeExit{{ID: 1, Enter: 0, Position: 3}},
			Variables:  []ir.Variable{{Type: ir.Scalar(64), Scope: 1, Region: 1, Declaration: 1, Initial: []int{0}}},
		}, "Var 0 has invalid declaration or region"},
		{"capture in an entered scope", &ir.Program{
			Instructions: []ir.Instruction{k(5), {Op: ir.OpScopeEnter, Imm: 1, Args: []int{0}}, k(7), {Op: ir.OpScopeLeave, Imm: 1}, k(8)}, Result: 4,
			ScopeExits: []ir.ScopeExit{{ID: 1, Enter: 1, Position: 4}},
			Variables:  []ir.Variable{{Type: ir.Scalar(64), Region: 1, Declaration: 1, Initial: []int{0}, Immutable: true}},
		}, ""},
	} {
		err := tc.p.Validate()
		if tc.want == "" && err != nil || tc.want != "" && (!errors.Is(err, ir.ErrInvalidProgram) || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}
