package opt

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/moriyoshi/nyanjit/ir"
)

// SharedPredicates rewrites branches whose predicates share subtrees into
// reduced decision graphs of single-comparison branches only when the
// comparison count drops. Each shared comparison is evaluated once along
// a path. Predicates exceeding the work bound are left unchanged.
type SharedPredicates struct {
	// StepsPerNode bounds work per predicate as a multiple of its expanded
	// node count. Zero means 4; a negative value leaves the input unchanged.
	StepsPerNode int
}

// Run returns an independent mutable program when a branch is reduced, or
// nil when the program needs no change. All scratch is local to this call.
func (pass SharedPredicates) Run(p *ir.SealedProgram) (*ir.Program, error) {
	control := p.Control()
	if control == nil || pass.StepsPerNode < 0 {
		return nil, nil
	}
	return pass.scan(p, control)
}

// Keep the no-control fast path separate from candidate scanning.
func (pass SharedPredicates) scan(p *ir.SealedProgram, control *ir.Control) (*ir.Program, error) {
	for i := range control.Steps {
		step := &control.Steps[i]
		predicate := step.Predicate
		if predicate != nil && predicate.Kind != ir.PredicateCompare && !step.IsLabel && step.Term == ir.TermBranch {
			return pass.run(p, i)
		}
	}
	return nil, nil
}

// Keep planner scratch off the common path with no compound predicates.
func (pass SharedPredicates) run(p *ir.SealedProgram, first int) (*ir.Program, error) {
	control := p.Control()
	stepsPerNode := pass.StepsPerNode
	if stepsPerNode == 0 {
		stepsPerNode = 4
	}
	if stepsPerNode < 0 {
		return nil, nil
	}
	var scratch predicatePlanScratch[*ir.PredicateExpr]
	var probe, probeStack []*ir.PredicateExpr
	var out *ir.Program
	var steps []ir.ControlStep
	var dropped []parameterEdge
	for index := first; index < len(control.Steps); index++ {
		step := &control.Steps[index]
		predicate := step.Predicate
		if predicate == nil || predicate.Kind == ir.PredicateCompare || step.IsLabel || step.Term != ir.TermBranch {
			if out != nil {
				steps = append(steps, out.Control.Steps[index])
			}
			continue
		}
		if !predicateSharing(step.Predicate, &probe, &probeStack) {
			if out != nil {
				steps = append(steps, out.Control.Steps[index])
			}
			continue
		}
		plan, entry, changed := scratch.plan(step.Predicate, stepsPerNode,
			func(n *ir.PredicateExpr) (ir.PredicateKind, *ir.PredicateExpr, *ir.PredicateExpr) {
				return n.Kind, n.Left, n.Right
			})
		if !changed {
			if out != nil {
				steps = append(steps, out.Control.Steps[index])
			}
			continue
		}
		if out == nil {
			out = p.Clone()
			steps = append(steps, out.Control.Steps[:index]...)
		}
		// Everything retained in out comes from its clone, or is copied below.
		original := out.Control.Steps[index]
		if entry < 2 {
			to, args := original.Other, original.OtherArgs
			if entry == 0 {
				to, args = original.To, original.Args
			}
			if len(args) != 0 {
				dropped = append(dropped, parameterEdge{
					at: len(steps) + 1, scope: p.Analysis().ScopeAt(step.End),
					step: ir.ControlStep{Start: step.End, End: step.End,
						LeaveStart: step.LeaveEnd, LeaveEnd: step.LeaveEnd,
						Term: ir.TermJump, To: to, Args: args},
				})
			}
			original.Term = ir.TermJump
			if entry == 0 {
				original.To, original.Args = original.Other, original.OtherArgs
			}
			original.Other, original.OtherArgs = 0, nil
			original.Predicate, original.Values = nil, nil
			steps = append(steps, original)
			continue
		}
		labels := make([]int, len(plan))
		labels[0], labels[1] = original.Other, original.To
		// The root stays in the original segment to preserve its flag reuse.
		// Only subsequent decisions need labels. Their operands are dominated
		// by the original block; lowering carries them across the new edges.
		for id := 3; id < len(plan); id++ {
			labels[id] = newLabel(out.Control, p.Analysis().ScopeAt(step.End))
		}
		for id := 2; id < len(plan); id++ {
			n := plan[id]
			leaf := *n.leaf
			decision := original
			if id != entry {
				steps = append(steps, ir.ControlStep{IsLabel: true, Label: labels[id]})
				decision = ir.ControlStep{
					Start: step.End, End: step.End,
					LeaveStart: step.LeaveEnd, LeaveEnd: step.LeaveEnd,
					Term: ir.TermBranch, Result: leaf.Value,
				}
			}
			decision.Predicate = &leaf
			decision.Values = []int{leaf.Value}
			if leaf.WithValue && leaf.Other != leaf.Value {
				decision.Values = append(decision.Values, leaf.Other)
			}
			if leaf.HasAnchor && leaf.Anchor != leaf.Value && (!leaf.WithValue || leaf.Anchor != leaf.Other) {
				decision.Values = append(decision.Values, leaf.Anchor)
			}
			decision.To, decision.Other = labels[n.high], labels[n.low]
			decision.Args, decision.OtherArgs = nil, nil
			if n.high == 0 {
				decision.Args = slices.Clone(original.OtherArgs)
			} else if n.high == 1 {
				decision.Args = slices.Clone(original.Args)
			}
			if n.low == 0 {
				decision.OtherArgs = slices.Clone(original.OtherArgs)
			} else if n.low == 1 {
				decision.OtherArgs = slices.Clone(original.Args)
			}
			steps = append(steps, decision)
		}
	}
	if out != nil {
		out.Control.Steps = keepParameterEdges(out.Control, steps, dropped)
	}
	return out, nil
}

func newLabel(c *ir.Control, scope int) int {
	label := len(c.Labels)
	c.Labels = append(c.Labels, true)
	c.LabelScopes = append(c.LabelScopes, scope)
	c.Params = append(c.Params, 0)
	c.ParamBits = append(c.ParamBits, nil)
	if len(c.ParamTypes) != 0 {
		c.ParamTypes = append(c.ParamTypes, nil)
	}
	return label
}

type parameterEdge struct {
	at, scope int
	step      ir.ControlStep
}

// IR requires even an unreachable parameterized block to have a predecessor.
// If folding drops its last edge, keep that edge in an unreachable jump-only
// block after the folded jump. This preserves arbitrary parameter types and
// instruction IDs without rewriting dead label parameters or scope metadata.
func keepParameterEdges(c *ir.Control, steps []ir.ControlStep, dropped []parameterEdge) []ir.ControlStep {
	if len(dropped) == 0 {
		return steps
	}
	blockOf := make([]int, len(c.Labels))
	block := 0
	for _, step := range steps {
		if step.IsLabel {
			blockOf[step.Label] = block
		} else {
			block++
		}
	}
	incoming := make([]bool, block)
	for _, step := range steps {
		if step.IsLabel {
			continue
		}
		switch step.Term {
		case ir.TermJump, ir.TermBranch, ir.TermSwitch:
			incoming[blockOf[step.To]] = true
		}
		if step.Term == ir.TermBranch {
			incoming[blockOf[step.Other]] = true
		}
		for _, label := range step.Cases {
			incoming[blockOf[label]] = true
		}
	}
	var out []ir.ControlStep
	start := 0
	for _, edge := range dropped {
		block := blockOf[edge.step.To]
		if incoming[block] {
			continue
		}
		incoming[block] = true
		out = append(out, steps[start:edge.at]...)
		label := newLabel(c, edge.scope)
		out = append(out, ir.ControlStep{IsLabel: true, Label: label}, edge.step)
		start = edge.at
	}
	if out == nil {
		return steps
	}
	return append(out, steps[start:]...)
}

// Probe without maps: small predicates detect a repeated pointer immediately.
// Larger trees are bounded by validated expanded work; sorting the collected
// pointers detects sharing without allocating a map for an unchanged tree.
func predicateSharing(root *ir.PredicateExpr, nodes, work *[]*ir.PredicateExpr) bool {
	if root.Kind == ir.PredicateCompare {
		return false
	}
	seen := (*nodes)[:0]
	pending := append((*work)[:0], root)
	defer func() { *nodes, *work = seen, pending[:0] }()
	for len(pending) != 0 {
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if len(seen) < 128 {
			for _, old := range seen {
				if n == old {
					return true
				}
			}
		}
		seen = append(seen, n)
		if n.Kind != ir.PredicateCompare {
			pending = append(pending, n.Left)
			if n.Kind != ir.PredicateNot {
				pending = append(pending, n.Right)
			}
		}
	}
	if len(seen) <= 128 {
		return false
	}
	slices.SortFunc(seen, func(a, b *ir.PredicateExpr) int {
		return cmp.Compare(reflect.ValueOf(a).Pointer(), reflect.ValueOf(b).Pointer())
	})
	for i := 1; i < len(seen); i++ {
		if seen[i] == seen[i-1] {
			return true
		}
	}
	return false
}
