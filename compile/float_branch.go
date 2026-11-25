package compile

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

// terminalFloatBranch recognizes an FP comparison whose boolean is used only
// by the next predicate. ARM64 can discard the boolean through WZR. AMD64
// keeps SETcc but reuses UCOMISx's flags instead of testing the boolean again.
func terminalFloatBranch(arch string, ops []instruction, result int, resultReg physReg, fragment []locatedInsn, branch emissionStep) (condition ir.BranchCondition, discard, valid bool) {
	node := branch.predicate
	for node != nil && node.Kind == ir.PredicateNot {
		node = node.Left
	}
	if node == nil || node.Kind != ir.PredicateCompare || node.WithValue || node.Immediate != 0 ||
		node.Condition != ir.BranchEqual && node.Condition != ir.BranchNotEqual || node.Value != result ||
		result < 0 || result != len(ops)-1 || ops[result].Op != ir.OpFCompare || len(fragment) == 0 {
		return 0, false, false
	}
	for _, ids := range [2][]int{branch.args, branch.otherArgs} {
		for _, id := range ids {
			if id == result {
				return 0, false, false
			}
		}
	}
	last := &fragment[len(fragment)-1].ins
	if last.Op != machine.OpFloatCompare || last.A != resultReg || last.Imm != ops[result].Imm || last.Bits != ops[result].Bits {
		return 0, false, false
	}
	switch arch {
	case "arm64":
		if last.Imm >= uint64(len(arm64FloatBranch)) || !arm64FloatBranch[last.Imm].ok {
			return 0, false, false
		}
		condition, discard = arm64FloatBranch[last.Imm].c, true
	case "amd64":
		if last.Imm >= uint64(len(amd64FloatBranch)) || !amd64FloatBranch[last.Imm].ok {
			return 0, false, false
		}
		condition = amd64FloatBranch[last.Imm].c
	default:
		return 0, false, false
	}
	if node.Condition == ir.BranchEqual {
		condition ^= 1
	}
	return condition, discard, true
}

// trailingTreeFloatBranch postpones only the fragment's final comparison.
// All other instructions remain before the predicate, so a short-circuit edge
// cannot skip a side effect or invalidate another exported value.
func trailingTreeFloatBranch(arch string, ops []instruction, result int, homes map[int]exportLocation, fragment []locatedInsn, branch emissionStep) (*ir.PredicateExpr, ir.BranchCondition, bool) {
	root := branch.predicate
	if root == nil || len(ops) == 0 || len(fragment) == 0 || (arch != "arm64" && arch != "amd64") {
		return nil, 0, false
	}
	// This entry point is for compound predicates only, including a root Not.
	for root.Kind == ir.PredicateNot && root.Left != nil {
		root = root.Left
	}
	if root.Kind != ir.PredicateAnd && root.Kind != ir.PredicateOr {
		return nil, 0, false
	}
	id := len(ops) - 1
	if id == result || ops[id].Op != ir.OpFCompare {
		return nil, 0, false
	}
	for _, args := range [2][]int{branch.args, branch.otherArgs} {
		for _, arg := range args {
			if arg == id {
				return nil, 0, false
			}
		}
	}
	ins := fragment[len(fragment)-1].ins
	home, ok := homes[id]
	if !ok || home.Register < 0 || ins.Op != machine.OpFloatCompare || int(ins.A) != home.Register || ins.Bits != ops[id].Bits || ins.Imm != ops[id].Imm {
		return nil, 0, false
	}
	var condition ir.BranchCondition
	if arch == "arm64" {
		if ins.Imm >= uint64(len(arm64FloatBranch)) || !arm64FloatBranch[ins.Imm].ok {
			return nil, 0, false
		}
		condition = arm64FloatBranch[ins.Imm].c
	} else {
		if ins.Imm >= uint64(len(amd64FloatBranch)) || !amd64FloatBranch[ins.Imm].ok {
			return nil, 0, false
		}
		condition = amd64FloatBranch[ins.Imm].c
	}
	var buf [32]*ir.PredicateExpr
	stack := append(buf[:0], branch.predicate)
	var found *ir.PredicateExpr
	for len(stack) != 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node == nil {
			return nil, 0, false
		}
		switch node.Kind {
		case ir.PredicateAnd, ir.PredicateOr:
			// Keep the analysis allocation-free even for very deep trees.
			if len(stack)+2 > len(buf) {
				return nil, 0, false
			}
			stack = append(stack, node.Right, node.Left)
		case ir.PredicateNot:
			stack = append(stack, node.Left)
		case ir.PredicateCompare:
			if node.Value == id {
				if found != nil || node.WithValue || node.Immediate != 0 || (node.Condition != ir.BranchEqual && node.Condition != ir.BranchNotEqual) || node.HasAnchor && node.Anchor == id {
					return nil, 0, false
				}
				found = node
			} else if node.WithValue && node.Other == id || node.HasAnchor && node.Anchor == id {
				return nil, 0, false
			}
		default:
			return nil, 0, false
		}
	}
	if found == nil {
		return nil, 0, false
	}
	if found.Condition == ir.BranchEqual {
		condition ^= 1
	}
	return found, condition, true
}

// floatPairBranch moves only a self-contained, two-leaf floating predicate.
// Anything whose safety is not established here retains the trailing-only rule.
type floatPairBranch struct {
	nodes       [2]*ir.PredicateExpr
	comparisons [2]physicalInsn
	conditions  [2]ir.BranchCondition
	setup       []locatedInsn
	cut         int
}

func selectFloatPair(arch string, ops []instruction, homes map[int]exportLocation, fragment []locatedInsn, branch emissionStep, variableHomes *machine.HomePlan) (p floatPairBranch, ok bool) {
	if arch != "arm64" && arch != "amd64" || len(ops) == 0 || ops[len(ops)-1].Op != ir.OpFCompare || len(fragment) < 2 || branch.predicate == nil {
		return
	}
	var stackBuf [32]*ir.PredicateExpr
	stack := append(stackBuf[:0], branch.predicate)
	var ids [2]int
	count := 0
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == nil {
			return p, false
		}
		switch n.Kind {
		case ir.PredicateAnd, ir.PredicateOr:
			// Keep the analysis allocation-free even for very deep trees.
			if len(stack)+2 > len(stackBuf) {
				return floatPairBranch{}, false
			}
			stack = append(stack, n.Right, n.Left)
		case ir.PredicateNot:
			stack = append(stack, n.Left)
		case ir.PredicateCompare:
			if count == 2 || n.WithValue || n.Immediate != 0 || (n.Condition != ir.BranchEqual && n.Condition != ir.BranchNotEqual) || n.HasAnchor {
				return p, false
			}
			id := n.Value
			if id < 0 || id >= len(ops) || ops[id].Op != ir.OpFCompare {
				return p, false
			}
			ids[count] = id
			p.nodes[count] = n
			count++
		default:
			return p, false
		}
	}
	if count != 2 || ids[0] >= ids[1] || ids[1] != len(ops)-1 {
		return p, false
	}
	for _, args := range [2][]int{branch.args, branch.otherArgs} {
		for _, id := range args {
			if id == ids[0] || id == ids[1] {
				return p, false
			}
		}
	}
	for j := ids[0] + 1; j < len(ops); j++ {
		var buf [4]int
		for _, id := range ops[j].InputsInto(buf[:0]) {
			if id == ids[0] {
				return p, false
			}
		}
	}
	matches := func(i physicalInsn, id int) bool {
		h, exists := homes[id]
		return exists && h.Register >= 0 && i.Op == machine.OpFloatCompare && int(i.A) == h.Register && i.Imm == ops[id].Imm && i.Bits == ops[id].Bits
	}
	last := len(fragment) - 1
	if !matches(fragment[last].ins, ids[1]) {
		return p, false
	}
	first := -1
	for i := last - 1; i >= 0; i-- {
		if fragment[i].ins.Op == machine.OpFloatCompare {
			if !matches(fragment[i].ins, ids[0]) {
				return p, false
			}
			first = i
			break
		}
	}
	if first < 0 {
		return p, false
	}
	// The backward walk proves each postponed definition feeds the second compare
	// (possibly through another postponed move), and only approved opcodes move.
	var needed [256]bool
	needed[fragment[last].ins.B] = true
	needed[fragment[last].ins.C] = true
	for i := last - 1; i > first; i-- {
		ins := fragment[i].ins
		switch ins.Op {
		case machine.OpConst, machine.OpLiteralLoad, machine.OpMove, machine.OpFloatMove:
		case machine.OpVector:
			if arch != "arm64" || ins.Arithmetic != ir.OpVZero {
				return p, false
			}
		default:
			return p, false
		}
		if !needed[ins.A] {
			return p, false
		}
		for _, args := range [2][]int{branch.args, branch.otherArgs} {
			for _, id := range args {
				if h, exists := homes[id]; exists && h.Register == int(ins.A) {
					return p, false
				}
			}
		}
		if variableHomes != nil && variableHomes.Reserved[ins.A] {
			return p, false
		}
		needed[ins.A] = false
		if ins.Op == machine.OpMove || ins.Op == machine.OpFloatMove {
			needed[ins.B] = true
		}
	}
	p.cut = first
	p.setup = fragment[first+1 : last]
	p.comparisons = [2]physicalInsn{fragment[first].ins, fragment[last].ins}
	for i := range p.comparisons {
		ins := p.comparisons[i]
		if arch == "arm64" {
			if ins.Imm >= uint64(len(arm64FloatBranch)) || !arm64FloatBranch[ins.Imm].ok {
				return floatPairBranch{}, false
			}
			p.conditions[i] = arm64FloatBranch[ins.Imm].c
			p.comparisons[i].A = 31
		} else {
			if ins.Imm >= uint64(len(amd64FloatBranch)) || !amd64FloatBranch[ins.Imm].ok {
				return floatPairBranch{}, false
			}
			p.conditions[i] = amd64FloatBranch[ins.Imm].c
		}
		if p.nodes[i].Condition == ir.BranchEqual {
			p.conditions[i] ^= 1
		}
	}
	return p, true
}
