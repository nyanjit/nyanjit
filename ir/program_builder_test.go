package ir_test

import (
	"errors"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

// sumBelow builds sum(0..n-1) in SSA style, with the loop counter and the
// accumulator as block parameters and n used from the entry block directly.
func sumBelow() (*ir.ProgramBuilder, int) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n := pb.Param(entry, abi.Word{Bits: 64})
	loop := pb.NewBlock(ir.Scalar(64), ir.Scalar(64))
	body, done := pb.NewBlock(), pb.NewBlock()
	zero := pb.Append(entry, ir.Instruction{Op: ir.OpConst})
	pb.Jump(entry, loop, zero, zero)
	i, acc := pb.BlockParam(loop, 0), pb.BlockParam(loop, 1)
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: i, Other: n, WithValue: true},
		body, nil, done, nil)
	one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Imm: 1})
	next := pb.Append(body, ir.Instruction{Op: ir.OpAdd, A: i, B: one})
	sum := pb.Append(body, ir.Instruction{Op: ir.OpAdd, A: acc, B: i})
	pb.Jump(body, loop, next, sum)
	pb.Return(done, acc)
	return pb, sum
}

func TestProgramBuilderSealsSSAProgram(t *testing.T) {
	pb, _ := sumBelow()
	program, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	if program.Arity() != 1 || program.Control() == nil {
		t.Fatalf("arity %d, control %v", program.Arity(), program.Control())
	}
	// Reverse postorder puts the entry first, and the loop header before the
	// blocks it dominates.
	a := program.Analysis()
	steps := program.Control().Steps
	header := steps[3].Start
	for _, step := range steps[4:] {
		if !step.IsLabel && step.Start < step.End && !a.Dominates(header, step.Start) {
			t.Fatalf("loop header %d does not dominate %d", header, step.Start)
		}
	}
	if _, err := pb.Seal(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Fatalf("second Seal: %v", err)
	}
}

func TestProgramBuilderRejectsNonDominatingUse(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	left, right, join := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, left, nil, right, nil)
	y := pb.Append(left, ir.Instruction{Op: ir.OpAdd, A: x, B: x})
	pb.Jump(left, join)
	pb.Jump(right, join)
	use := pb.Append(join, ir.Instruction{Op: ir.OpXor, A: y, B: x})
	pb.Return(join, use)
	_, err := pb.Seal()
	var invalid *ir.ValidationError
	if !errors.As(err, &invalid) || invalid.Index != use || invalid.Op != ir.OpXor {
		t.Fatalf("Seal error = %v, want a ValidationError at the builder's ID %d", err, use)
	}
}

func TestProgramBuilderErrors(t *testing.T) {
	for name, build := range map[string]func(pb *ir.ProgramBuilder){
		"unterminated": func(pb *ir.ProgramBuilder) {
			pb.Jump(pb.Entry(), pb.NewBlock())
		},
		"argument count": func(pb *ir.ProgramBuilder) {
			pb.Jump(pb.Entry(), pb.NewBlock(ir.Scalar(64)))
		},
		"non-value operand": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			store := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpStore64, A: x, B: x})
			pb.Return(pb.Entry(), store)
		},
		"param outside entry": func(pb *ir.ProgramBuilder) {
			b := pb.NewBlock()
			pb.Param(b, abi.Word{Bits: 64})
		},
		"terminated twice": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			pb.Return(pb.Entry(), x)
			pb.Return(pb.Entry(), x)
		},
		"value from unreachable block": func(pb *ir.ProgramBuilder) {
			dead := pb.NewBlock()
			v := pb.Append(dead, ir.Instruction{Op: ir.OpConst})
			pb.Return(dead, v)
			pb.Return(pb.Entry(), v)
		},
		"tail call of a non-value": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			pb.TailCall(pb.Entry(), x, 99)
		},
		"Var outside the entry block": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			b := pb.NewBlock()
			pb.Jump(pb.Entry(), b)
			pb.Var(b, ir.Scalar(64), x)
			pb.Return(b, x)
		},
		"Var after the entry is terminated": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			pb.Return(pb.Entry(), x)
			pb.Var(pb.Entry(), ir.Scalar(64), x)
		},
		"Var initial value count": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			pb.Var(pb.Entry(), ir.Scalar(128), x)
			pb.Return(pb.Entry(), x)
		},
		"Var initial of the wrong type": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			pb.Var(pb.Entry(), ir.Scalar(32), x)
			pb.Return(pb.Entry(), x)
		},
		"Get of an undeclared Var": func(pb *ir.ProgramBuilder) {
			v := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpGet, Variable: 0, Type: ir.Scalar(64), Bits: 64})
			pb.Return(pb.Entry(), v)
		},
		"Get of the wrong width": func(pb *ir.ProgramBuilder) {
			x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
			v := pb.Var(pb.Entry(), ir.Scalar(64), x)
			g := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpGet, Variable: v, Type: ir.Scalar(32), Bits: 32})
			pb.Return(pb.Entry(), g)
		},
		"Append of a parameter": func(pb *ir.ProgramBuilder) {
			pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpParam})
		},
	} {
		t.Run(name, func(t *testing.T) {
			pb := ir.NewProgramBuilder()
			build(pb)
			if _, err := pb.Seal(); !errors.Is(err, ir.ErrInvalidProgram) {
				t.Fatalf("Seal: %v, want ErrInvalidProgram", err)
			}
		})
	}
}

func TestProgramBuilderDropsUnreachableBlocks(t *testing.T) {
	pb := ir.NewProgramBuilder()
	x := pb.Param(pb.Entry(), abi.Word{Bits: 64})
	dead := pb.NewBlock()
	pb.Append(dead, ir.Instruction{Op: ir.OpConst, Imm: 7})
	pb.Return(pb.Entry(), x)
	program, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	if program.Len() != 1 || len(program.Control().Labels) != 1 {
		t.Fatalf("unreachable block kept: %d instructions, %d labels", program.Len(), len(program.Control().Labels))
	}
}

// TestProgramBuilderReadmeExample keeps the README's snippet valid.
func TestProgramBuilderReadmeExample(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n := pb.Param(entry, abi.Word{Bits: 64})
	loop := pb.NewBlock(ir.Scalar(64)) // one block parameter
	done := pb.NewBlock()
	pb.Jump(entry, loop, n)
	i := pb.BlockParam(loop, 0)
	one := pb.Append(loop, ir.Instruction{Op: ir.OpConst, Imm: 1})
	next := pb.Append(loop, ir.Instruction{Op: ir.OpSub, A: i, B: one})
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: next},
		done, nil, loop, []int{next})
	pb.Return(done, n) // n is defined in the entry block, which dominates done
	if _, err := pb.Seal(); err != nil {
		t.Fatal(err)
	}
}

// A sealed program owns its storage: reusing a buffer passed to Append after
// Seal must not change it (security audit 2026-10-25, L14).
func TestProgramBuilderSealCopiesData(t *testing.T) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	buf := make([]byte, 16)
	buf[0] = 1
	v := pb.Append(e, ir.Instruction{Op: ir.OpVConst, Type: ir.Vec(2, 64), Bits: 64, Data: buf})
	x := pb.Append(e, ir.Instruction{Op: ir.OpVExtract, Type: ir.Scalar(64), Bits: 64, A: v, Imm: 0})
	pb.Return(e, x)
	s, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	buf[0] = 0x42
	for _, ins := range s.Instructions() {
		if ins.Op == ir.OpVConst && ins.Data[0] != 1 {
			t.Fatalf("sealed VConst changed with the caller's buffer: %#x", ins.Data[0])
		}
	}
}

// TailCall seals to a TermTailCall whose Args are the target and then the
// arguments, in the sealed numbering.
func TestProgramBuilderTailCall(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	target := pb.Param(entry, abi.Word{Bits: 64})
	x := pb.Param(entry, abi.Word{Bits: 32})
	tail, done := pb.NewBlock(), pb.NewBlock()
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, done, nil, tail, nil)
	pb.Return(done, target)
	one := pb.Append(tail, ir.Instruction{Op: ir.OpConst, Imm: 1, Bits: 32})
	y := pb.Append(tail, ir.Instruction{Op: ir.OpAdd, A: x, B: one, Bits: 32})
	args := []int{y, x}
	pb.TailCall(tail, target, args...)
	args[0] = target // the builder must not keep the caller's slice
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	p := sealed.Clone()
	var steps []ir.ControlStep
	for _, step := range p.Control.Steps {
		if !step.IsLabel && step.Term == ir.TermTailCall {
			steps = append(steps, step)
		}
	}
	if len(steps) != 1 || len(steps[0].Args) != 3 {
		t.Fatalf("tail call steps: %+v", steps)
	}
	ops := []ir.Opcode{ir.OpParam, ir.OpAdd, ir.OpParam}
	for i, id := range steps[0].Args {
		if p.Instructions[id].Op != ops[i] {
			t.Errorf("Args[%d] = %d is %v, want %v", i, id, p.Instructions[id].Op, ops[i])
		}
	}
	if p.Instructions[steps[0].Args[0]].Bits == 32 || p.Instructions[steps[0].Args[2]].Bits != 32 {
		t.Errorf("Args %v: target and argument swapped", steps[0].Args)
	}
}

// Seal validates a tail call like any other step, and reports the builder's
// ID of the offending operand.
func TestProgramBuilderTailCallValidation(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	narrow := pb.Param(entry, abi.Word{Bits: 16})
	pb.TailCall(entry, narrow)
	_, err := pb.Seal()
	var invalid *ir.ValidationError
	if !errors.Is(err, ir.ErrInvalidProgram) || !errors.As(err, &invalid) {
		t.Fatalf("Seal of a 16-bit tail call target: %v, want a ValidationError", err)
	}
}

// Var declares root-scope Vars whose declaration sets are their initial
// values; Get and Set in other blocks merge through the Var, so no block
// takes parameters.
func TestProgramBuilderVar(t *testing.T) {
	s64 := ir.Scalar(64)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: s64.LaneBits})
	zero := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64})
	acc := pb.Var(entry, s64, x)
	i := pb.Var(entry, s64, zero)
	loop, body, done := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	pb.Jump(entry, loop)
	iv := pb.Append(loop, ir.Instruction{Op: ir.OpGet, Variable: i, Type: s64, Bits: 64})
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: iv}, done, nil, body, nil)
	one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Imm: 1, Bits: 64})
	av := pb.Append(body, ir.Instruction{Op: ir.OpGet, Variable: acc, Type: s64, Bits: 64})
	pb.Append(body, ir.Instruction{Op: ir.OpSet, Variable: acc, A: pb.Append(body, ir.Instruction{Op: ir.OpAdd, A: av, B: iv, Bits: 64}), Type: s64, Bits: 64})
	pb.Append(body, ir.Instruction{Op: ir.OpSet, Variable: i, A: pb.Append(body, ir.Instruction{Op: ir.OpSub, A: iv, B: one, Bits: 64}), Type: s64, Bits: 64})
	pb.Jump(body, loop)
	pb.Return(done, pb.Append(done, ir.Instruction{Op: ir.OpGet, Variable: acc, Type: s64, Bits: 64}))
	if acc != 0 || i != 1 {
		t.Fatalf("Var indices %d, %d; want 0, 1", acc, i)
	}
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	p := sealed.Clone()
	if len(p.Variables) != 2 {
		t.Fatalf("%d Vars, want 2", len(p.Variables))
	}
	for v, initial := range []ir.Opcode{ir.OpParam, ir.OpConst} {
		decl := p.Variables[v]
		set := p.Instructions[decl.Declaration]
		if decl.Scope != 0 || decl.Region != 0 || decl.Immutable || decl.Type != s64 || len(decl.Initial) != 1 ||
			set.Op != ir.OpSet || set.Variable != v || set.A != decl.Initial[0] || p.Instructions[decl.Initial[0]].Op != initial {
			t.Errorf("Var %d: %+v, declaration %+v", v, decl, set)
		}
	}
}

// A 128-bit Var takes its two 64-bit halves, set as parts 0 and 1.
func TestProgramBuilderVar128(t *testing.T) {
	s64 := ir.Scalar(64)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	lo, hi := pb.Param(entry, abi.Word{Bits: s64.LaneBits}), pb.Param(entry, abi.Word{Bits: s64.LaneBits})
	v := pb.Var(entry, ir.Scalar(128), lo, hi)
	next := pb.NewBlock()
	pb.Jump(entry, next)
	l := pb.Append(next, ir.Instruction{Op: ir.OpGet, Variable: v, Type: s64, Bits: 64})
	h := pb.Append(next, ir.Instruction{Op: ir.OpGet, Variable: v, Type: s64, Bits: 64, Imm: 1})
	pb.Return(next, l, h)
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	p := sealed.Clone()
	decl := p.Variables[0]
	if decl.Type != ir.Scalar(128) || len(decl.Initial) != 2 {
		t.Fatalf("Var %+v", decl)
	}
	for part := range 2 {
		set := p.Instructions[decl.Declaration+part]
		if set.Op != ir.OpSet || set.Imm != uint64(part) || set.A != decl.Initial[part] || set.Bits != 64 {
			t.Errorf("part %d declared by %+v", part, set)
		}
	}
}
