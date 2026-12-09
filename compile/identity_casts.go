package compile

import "github.com/nyanjit/nyanjit/ir"

// identityCast reports whether code[id] gives its operand's register image
// unchanged: an OpCastUnsigned, or an OpSignExtend from at least its width,
// between scalars of one type. Resolving native widths makes them common:
// CastUnsigned(native, 64) on a 64-bit target, CastUnsigned(x32, native)
// and SignExtend(x32, 32) to a native result on 386. A cast of a constant
// stays, as in the baseline engine (identityCast there).
func identityCast(code []ir.Instruction, id int) bool {
	ins := &code[id]
	if ins.Op != ir.OpCastUnsigned && ins.Op != ir.OpSignExtend || ins.A < 0 || ins.A >= id || code[ins.A].Op == ir.OpConst {
		return false
	}
	t := ins.ValueType()
	if t.Kind != ir.ScalarKind || t.Lanes != 1 || t.LaneBits > 64 || code[ins.A].ValueType() != t {
		return false
	}
	return ins.Op == ir.OpCastUnsigned || ins.Imm >= uint64(t.LaneBits)
}

// forwardIdentityCasts returns p with every reader of an identity cast
// (identityCast) reading the cast's operand instead, as the baseline engine
// records it (alias), so the SSA pipeline neither keeps both values nor
// moves one into the other; the casts die. It returns p itself when p has
// no identity cast, or when the rewritten program does not validate, which
// a scope that hides the operand but exports the cast can cause.
func forwardIdentityCasts(p *ir.SealedProgram) *ir.SealedProgram {
	code := p.Instructions()
	var alias []int32
	for i := range code {
		if !identityCast(code, i) {
			continue
		}
		if alias == nil {
			alias = make([]int32, len(code))
			for k := range alias {
				alias[k] = -1
			}
		}
		src := code[i].A
		if s := alias[src]; s >= 0 {
			src = int(s)
		}
		alias[i] = int32(src)
	}
	if alias == nil {
		return p
	}
	fwd := func(v int) int {
		if v >= 0 && v < len(alias) && alias[v] >= 0 {
			return int(alias[v])
		}
		return v
	}
	list := func(values []int) {
		for k, v := range values {
			values[k] = fwd(v)
		}
	}
	q := p.Clone()
	var buffer [4]int
	for i := range q.Instructions {
		ins := &q.Instructions[i]
		if alias[i] >= 0 {
			// The cast stays, unread: a sign extension becomes the
			// equivalent cast, which selection drops like any dead move.
			ins.Op, ins.Imm, ins.A = ir.OpCastUnsigned, 0, int(alias[i])
			continue
		}
		inputs := ins.InputsInto(buffer[:0])
		if len(ins.Args) != 0 && len(inputs) == len(ins.Args) && &inputs[0] == &ins.Args[0] {
			list(ins.Args)
			continue
		}
		// InputsInto lists A, B and C in order.
		switch len(inputs) {
		case 3:
			ins.C = fwd(ins.C)
			fallthrough
		case 2:
			ins.B = fwd(ins.B)
			fallthrough
		case 1:
			ins.A = fwd(ins.A)
		}
	}
	for i := range q.Variables {
		list(q.Variables[i].Initial)
	}
	for i := range q.ScopeExits {
		list(q.ScopeExits[i].Exports)
	}
	if len(q.ResultParts) != 0 || q.Control == nil {
		q.Result = fwd(q.Result)
		list(q.ResultParts)
	}
	if c := q.Control; c != nil {
		seen := make(map[*ir.PredicateExpr]bool)
		for i := range c.Steps {
			step := &c.Steps[i]
			if step.IsLabel {
				continue
			}
			list(step.Args)
			list(step.OtherArgs)
			list(step.Values)
			list(step.ResultParts)
			// A branch's Result names the value its segment ends with,
			// which selection keeps.
			step.Result = fwd(step.Result)
			if step.Term == ir.TermSwitch {
				step.Selector = fwd(step.Selector)
			}
			work := []*ir.PredicateExpr{step.Predicate}
			for len(work) != 0 {
				n := work[len(work)-1]
				work = work[:len(work)-1]
				if n == nil || seen[n] {
					continue
				}
				seen[n] = true
				if n.Kind == ir.PredicateCompare {
					n.Value = fwd(n.Value)
					if n.WithValue {
						n.Other = fwd(n.Other)
					}
					if n.HasAnchor {
						n.Anchor = fwd(n.Anchor)
					}
				}
				work = append(work, n.Left, n.Right)
			}
		}
	}
	sealed, err := ir.SealOwned(q)
	if err != nil {
		return p
	}
	return sealed
}
