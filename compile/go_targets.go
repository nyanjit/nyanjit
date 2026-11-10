package compile

import (
	"fmt"
	"strconv"

	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/ir"
)

// goTargetSource exposes just the values that can preserve a fixed set of
// Go entries. Both adapters read validated, unoptimized records: arithmetic,
// loads, parameters and label parameters deliberately have no provenance.
type goTargetSource interface {
	targetValue(int) goTargetValue
	targetVariable(int, []int) ([]int, bool)
}

type goTargetValue struct {
	op     ir.Opcode
	bits   uint8
	a, b   int
	target execution.GoCallTarget
}

type goTargetProof struct {
	source    goTargetSource
	values    map[int]bool
	variables map[int]bool
	seen      map[execution.GoCallTarget]bool
	targets   []execution.GoCallTarget
	work      []int
}

// add visits each nonconstant value and Var once across all call sites.
// Mutable Vars include their initializer and every assignment, even ones
// after this call or in unreachable code. Their validated initializer always
// precedes the declaration, so cycles through loop assignments cannot hide
// an uninitialized or dynamic target. Bind validates every collected entry.
func (p *goTargetProof) add(root int) error {
	p.work = append(p.work[:0], root)
	for len(p.work) != 0 {
		n := len(p.work) - 1
		id := p.work[n]
		p.work = p.work[:n]
		v := p.source.targetValue(id)
		if v.op == ir.OpConst {
			if p.seen == nil {
				p.seen = make(map[execution.GoCallTarget]bool)
			}
			if !p.seen[v.target] {
				p.seen[v.target] = true
				p.targets = append(p.targets, v.target)
			}
			continue
		}
		if p.values[id] {
			continue
		}
		if p.values == nil {
			p.values = make(map[int]bool)
		}
		p.values[id] = true
		switch v.op {
		case ir.OpCastUnsigned:
			if v.bits >= uint8(strconv.IntSize) {
				p.work = append(p.work, v.a)
				continue
			}
		case ir.OpSelect:
			// Both alternatives must be fixed, regardless of the condition.
			p.work = append(p.work, v.b, v.a)
			continue
		case ir.OpGet:
			if p.variables[v.a] {
				continue
			}
			var ok bool
			p.work, ok = p.source.targetVariable(v.a, p.work)
			if ok {
				if p.variables == nil {
					p.variables = make(map[int]bool)
				}
				p.variables[v.a] = true
				continue
			}
		}
		return fmt.Errorf("CallGo target value %d (%s) requires a fixed set of Go function constants or symbols; dynamic targets are forbidden: %w", id, v.op, ErrInvalidFunction)
	}
	return nil
}

type irGoTargetSource struct {
	program *ir.Program
	writes  [][]int
}

func (s *irGoTargetSource) targetValue(id int) goTargetValue {
	if id < 0 || id >= len(s.program.Instructions) {
		return goTargetValue{op: ir.OpParam}
	}
	i := &s.program.Instructions[id]
	v := goTargetValue{op: i.Op, bits: selectedInstructionBits(*i), a: i.A, b: i.B}
	switch i.Op {
	case ir.OpConst:
		v.target = execution.GoCallTarget{Address: i.Imm, Symbol: i.Symbol}
	case ir.OpSelect:
		v.a, v.b = i.B, i.C
	case ir.OpGet:
		if i.Variable < 0 || i.Variable >= len(s.program.Variables) || s.program.Variables[i.Variable].Declaration >= id {
			return goTargetValue{op: ir.OpParam}
		}
		v.a = i.Variable
	}
	return v
}

func (s *irGoTargetSource) targetVariable(id int, work []int) ([]int, bool) {
	if id < 0 || id >= len(s.program.Variables) {
		return work, false
	}
	v := &s.program.Variables[id]
	if v.Type.Kind != ir.ScalarKind || v.Type.Lanes != 1 || len(v.Initial) != 1 || v.Initial[0] < 0 || v.Initial[0] >= v.Declaration {
		return work, false
	}
	if !v.Immutable && s.writes == nil {
		s.writes = make([][]int, len(s.program.Variables))
		for _, ins := range s.program.Instructions {
			if ins.Op == ir.OpSet {
				if ins.Variable < 0 || ins.Variable >= len(s.writes) {
					return work, false
				}
				s.writes[ins.Variable] = append(s.writes[ins.Variable], ins.A)
			}
		}
	}
	if !v.Immutable {
		work = append(work, s.writes[id]...)
	}
	return append(work, v.Initial[0]), true
}

func callableGoTargets(b *loweringInput) ([]execution.GoCallTarget, error) {
	// Prove the bound, validated source before promotion/threading replace
	// snapshots with label parameters. The finite-entry property survives
	// those semantics-preserving rewrites; their incidental SSA shape does not.
	source := b.origin
	if source == nil {
		source = b.source
	}
	if source == nil {
		return nil, ErrInvalidFunction
	}
	var proof goTargetProof
	for _, ins := range source.Instructions {
		if ins.Op == ir.OpCallGo {
			if proof.source == nil {
				proof.source = &irGoTargetSource{program: source}
			}
			if err := proof.add(ins.Args[0]); err != nil {
				return nil, err
			}
		}
	}
	return proof.targets, nil
}

type baselineGoTargetSource struct {
	engine *baselineEngine
	writes [][]int
}

func (s *baselineGoTargetSource) targetValue(id int) goTargetValue {
	e := s.engine
	if id < 0 || id >= len(e.recs) {
		return goTargetValue{op: ir.OpParam}
	}
	r := &e.recs[id]
	v := goTargetValue{op: r.op, bits: r.bits, a: int(r.a), b: int(r.b)}
	switch r.op {
	case ir.OpConst:
		v.target = execution.GoCallTarget{Address: r.imm}
		if r.fl&rfSymbol != 0 {
			v.target = execution.GoCallTarget{Symbol: e.symbols[r.imm]}
		}
	case ir.OpSelect:
		v.a, v.b = int(r.b), int(r.c)
	case ir.OpGet:
		if int(r.x) >= len(e.vars) || int(e.vars[r.x].decl) >= id {
			return goTargetValue{op: ir.OpParam}
		}
		v.a = int(r.x)
	}
	return v
}

func (s *baselineGoTargetSource) targetVariable(id int, work []int) ([]int, bool) {
	e := s.engine
	if id < 0 || id >= len(e.vars) || e.vars[id].parts != 1 || int(e.vars[id].initial[0]) >= int(e.vars[id].decl) {
		return work, false
	}
	v := &e.vars[id]
	if !v.immutable && s.writes == nil {
		s.writes = make([][]int, len(e.vars))
		for _, r := range e.recs {
			if r.op == ir.OpSet {
				if int(r.x) >= len(s.writes) {
					return work, false
				}
				s.writes[r.x] = append(s.writes[r.x], int(r.a))
			}
		}
	}
	if !v.immutable {
		work = append(work, s.writes[id]...)
	}
	return append(work, int(v.initial[0])), true
}
