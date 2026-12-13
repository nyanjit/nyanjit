package compile

import (
	"math/bits"
	"slices"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

type ssaPredicateForm struct {
	width uint8
	bit   uint8 // bit number plus one, or zero for a word compare
}

// lowerSSAPredicateWords rewrites local predicate operands before selection,
// allowing extensions and single-bit masks to die if no other reader needs
// them. The original scope, edge arguments and other uses retain their values.
func lowerSSAPredicateWords(segment *builderSegment, root *ir.PredicateExpr, args, otherArgs []int, arch string) map[*ir.PredicateExpr]ssaPredicateForm {
	var forms map[*ir.PredicateExpr]ssaPredicateForm
	var replaced map[int]int
	for node, _ := range predicateComparisons(root) {
		if node.HasAnchor || node.Condition > ir.BranchAbove {
			continue
		}
		// Replacing an operand still needed as an edge argument leaves
		// both images live, with possible additional edge moves.
		isArgument := func(id int) bool {
			return slices.Contains(args, id) || slices.Contains(otherArgs, id)
		}
		if isArgument(node.Value) || node.WithValue && isArgument(node.Other) {
			continue
		}
		oldLeft, oldRight := node.Value, node.Other
		form := selectSSAPredicateForm(segment, node, arch)
		if form == (ssaPredicateForm{}) {
			continue
		}
		if forms == nil {
			forms = make(map[*ir.PredicateExpr]ssaPredicateForm)
			replaced = make(map[int]int)
		}
		forms[node] = form
		if oldLeft != node.Value {
			replaced[oldLeft] = node.Value
		}
		if node.WithValue && oldRight != node.Other {
			replaced[oldRight] = node.Other
		}
	}
	if forms == nil {
		return nil
	}
	uses := make(map[int]bool)
	wide := make(map[int]bool)
	for node, _ := range predicateComparisons(root) {
		word := forms[node].width == 32
		uses[node.Value] = true
		wide[node.Value] = wide[node.Value] || !word
		if node.WithValue {
			uses[node.Other] = true
			wide[node.Other] = wide[node.Other] || !word
		}
		if node.HasAnchor {
			uses[node.Anchor], wide[node.Anchor] = true, true
		}
	}
	for _, side := range [][]int{args, otherArgs} {
		for _, id := range side {
			uses[id], wide[id] = true, true
		}
	}
	if to, ok := replaced[segment.result]; ok && !uses[segment.result] {
		segment.result = to
	}
	exports := segment.exports[:0]
	for _, id := range segment.exports {
		if _, removed := replaced[id]; !removed || uses[id] {
			exports = append(exports, id)
		}
	}
	// Keep a deterministic export order, even for a shared predicate DAG.
	for id := range segment.ops {
		if uses[id] && !wide[id] && segment.ops[id].Op == ir.OpParam && selectedInstructionBits(segment.ops[id]) == 32 {
			if segment.wordExits == nil {
				segment.wordExits = make(map[int]bool)
			}
			segment.wordExits[id] = true
		}
		if uses[id] && !slices.Contains(exports, id) {
			exports = append(exports, id)
		}
	}
	segment.exports = exports
	return forms
}

func selectSSAPredicateForm(segment *builderSegment, node *ir.PredicateExpr, arch string) ssaPredicateForm {
	ops := segment.ops
	// Retain the original mask when the branch exports other live
	// values. Keeping its source live to the exit can raise pressure
	// across the fragment's calls and parallel edge transfers.
	if arch == "arm64" && len(segment.exports) <= 1 && !node.WithValue && node.Immediate == 0 && (node.Condition == ir.BranchEqual || node.Condition == ir.BranchNotEqual) {
		and := ops[node.Value]
		w := selectedInstructionBits(and)
		if and.Op == ir.OpAnd && (w == 32 || w == 64) {
			for _, cmp := range [][2]int{{and.A, and.B}, {and.B, and.A}} {
				constant := ops[cmp[0]]
				if constant.Op != ir.OpConst || constant.Symbol != "" || ssaScopeHides(segment.leaves, cmp[1]) {
					continue
				}
				mask := constant.Imm
				if w == 32 {
					mask = uint64(uint32(mask))
				}
				if bits.OnesCount64(mask) == 1 {
					node.Value = cmp[1]
					return ssaPredicateForm{width: w, bit: uint8(bits.TrailingZeros64(mask) + 1)}
				}
			}
		}
	}
	if !ssaWordCompare(arch, node.Condition) {
		return ssaPredicateForm{}
	}
	physicalWord := arch == "arm64" || arch == "amd64" || arch == "ppc64le"
	signed := machine.ComparisonFor(node.Condition) == machine.CompareSigned
	wordSource := func(id int) (source int, sign, ok bool) {
		if x, ok := ssaSignedWord(ops, id); ok {
			return x, true, !ssaScopeHides(segment.leaves, x)
		}
		ins := ops[id]
		if physicalWord && !signed && ins.Op == ir.OpCastUnsigned && selectedInstructionBits(ins) == 32 &&
			selectedInstructionBits(ops[ins.A]) == 64 && !ssaScopeHides(segment.leaves, ins.A) {
			return ins.A, false, true
		}
		return id, false, false
	}
	left, sign, ok := wordSource(node.Value)
	if !ok {
		return ssaPredicateForm{}
	}
	right := node.Other
	if node.WithValue {
		if x, otherSign, ok := wordSource(right); ok && sign == otherSign {
			right = x
		} else if sign || selectedInstructionBits(ops[right]) > 32 {
			return ssaPredicateForm{}
		}
	} else if sign && int64(int32(node.Immediate)) != node.Immediate || !sign && uint64(node.Immediate) > 0xffffffff {
		return ssaPredicateForm{}
	}
	if !node.WithValue && node.Immediate == 0 && sign {
		// These terminal producers can establish the flags for a signed
		// branch through the extension. Keep that form.
		switch ops[left].Op {
		case ir.OpAdd, ir.OpSub, ir.OpAnd:
			return ssaPredicateForm{}
		case ir.OpMul, ir.OpOr, ir.OpXor:
			// On ppc64le extsw. records the signed word in CR0.
			// Folding it into cmpwi would discard those flags.
			if arch == "ppc64le" && signed {
				return ssaPredicateForm{}
			}
		}
	}
	node.Value, node.Other = left, right
	if physicalWord {
		node.Immediate = int64(int32(node.Immediate))
		return ssaPredicateForm{width: 32}
	}
	node.Immediate = int64(uint32(node.Immediate))
	return ssaPredicateForm{width: 64}
}

func ssaScopeHides(leaves []ir.ScopeExit, id int) bool {
	for _, leave := range leaves {
		if slices.Contains(leave.Hidden, id) {
			return true
		}
	}
	return false
}
