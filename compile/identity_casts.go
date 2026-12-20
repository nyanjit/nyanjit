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
	q := p.Clone()
	remapUses(q, fwd, alias)
	sealed, err := ir.SealOwned(q)
	if err != nil {
		return p
	}
	return sealed
}

// remapInputs rewrites the value operands of a validated instruction.
// The caller owns Args. When present it holds the entire operand list.
func remapInputs(ins *ir.Instruction, remap func(int) int) {
	if len(ins.Args) != 0 {
		for k, id := range ins.Args {
			ins.Args[k] = remap(id)
		}
		return
	}
	var buffer [3]int
	switch len(ins.InputsInto(buffer[:0])) {
	case 3:
		ins.C = remap(ins.C)
		fallthrough
	case 2:
		ins.B = remap(ins.B)
		fallthrough
	case 1:
		ins.A = remap(ins.A)
	}
}

// remapUses updates readers in an owned graph. A non-nil alias marks
// identity casts to rewrite in place. Definition positions stay unchanged.
func remapUses(q *ir.Program, fwd func(int) int, alias []int32) {
	list := func(values []int) {
		for k, v := range values {
			values[k] = fwd(v)
		}
	}
	for i := range q.Instructions {
		ins := &q.Instructions[i]
		if alias != nil && alias[i] >= 0 {
			// The cast stays, unread: a sign extension becomes the
			// equivalent cast, which selection drops like any dead move.
			ins.Op, ins.Imm, ins.A = ir.OpCastUnsigned, 0, int(alias[i])
			continue
		}
		remapInputs(ins, fwd)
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
			if step.Term == ir.TermReturn || step.Term == ir.TermBranch {
				step.Result = fwd(step.Result)
			}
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
}

// foldConstExtensions returns p with every OpSignExtend of a zero-extended
// narrower value a widening cast, and every narrowing OpCastUnsigned and
// every OpSignExtend of an unbound constant replaced by the constant it
// computes, so a comparison reads an immediate and no extension is emitted.
// A widening cast of a constant stays (as in the baseline engine). It
// returns p itself when nothing folds, when p calls a Go function (a folded
// target would pass the Go-target proof as a constant), or when the
// rewritten program does not validate.
func foldConstExtensions(p *ir.SealedProgram) *ir.SealedProgram {
	code := p.Instructions()
	fold := func(i int) (uint64, bool) {
		ins := &code[i]
		if ins.Op != ir.OpCastUnsigned && ins.Op != ir.OpSignExtend || ins.A < 0 || ins.A >= i {
			return 0, false
		}
		src := &code[ins.A]
		t := ins.ValueType()
		if src.Op != ir.OpConst || src.Symbol != "" || t.Kind != ir.ScalarKind || t.Lanes != 1 || t.LaneBits > 64 || src.ValueType().Kind != ir.ScalarKind {
			return 0, false
		}
		sb, rb := src.ValueType().LaneBits, t.LaneBits
		v := src.Imm
		if sb < 64 {
			v &= 1<<sb - 1
		}
		if ins.Op == ir.OpCastUnsigned {
			if rb >= sb {
				return 0, false
			}
		} else {
			k := uint(ins.Imm)
			if k < 1 || k > 32 || k > uint(sb) {
				return 0, false
			}
			v = uint64(int64(v<<(64-k)) >> (64 - k))
		}
		if rb < 64 {
			v &= 1<<rb - 1
		}
		return v, true
	}
	var q *ir.Program
	for i := range code {
		if code[i].Op == ir.OpCallGo {
			return p
		}
		if ins := &code[i]; ins.Op == ir.OpSignExtend && ins.A >= 0 && ins.A < i && code[ins.A].Op == ir.OpCastUnsigned && code[ins.A].A >= 0 && code[ins.A].A < i &&
			ins.Imm >= 1 && ins.Imm <= 32 {
			// The operand is the zero extension of a narrower value: its sign bit is clear and the
			// extension is a widening cast.
			if t := code[code[ins.A].A].ValueType(); t.Kind == ir.ScalarKind && t.Lanes == 1 && uint64(t.LaneBits) < ins.Imm && code[ins.A].ValueType().LaneBits >= t.LaneBits {
				if q == nil {
					q = p.Clone()
				}
				q.Instructions[i] = ir.Instruction{Op: ir.OpCastUnsigned, Bits: ins.Bits, A: ins.A}
				continue
			}
		}
		if v, ok := fold(i); ok {
			if q == nil {
				q = p.Clone()
			}
			q.Instructions[i] = ir.Instruction{Op: ir.OpConst, Bits: code[i].Bits, Imm: v}
		}
	}
	if q == nil {
		return p
	}
	sealed, err := ir.SealOwned(q)
	if err != nil {
		return p
	}
	return sealed
}
