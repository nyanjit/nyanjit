package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// CMP must read the shift result only on its right. The caller
// checks that no later instruction still needs that result.
func arm64CompareShift(shift, cmp bPhys) bool {
	return shift.k == pkOp && ir.Opcode(shift.sub) == ir.OpShiftRightArithmetic &&
		shift.w == 64 && shift.imm > 0 && shift.imm < 64 && cmp.c == shift.a && cmp.b != shift.a
}

// arm64BranchShift folds the last ASR into an adjacent equality test,
// including the signed product check SMULH == MUL >> 63. Swapping CMP
// operands preserves Z but not all of NZCV, so require a single EQ/NE
// leaf (possibly negated). No other leaf may need the shift or flags.
func (e *baselineEngine) arm64BranchShift(n *bPred) {
	a := &e.alloc
	end := len(a.main)
	if a.out != &a.main || end < 2 || n.cond != ir.BranchEqual && n.cond != ir.BranchNotEqual {
		return
	}
	shift, cmp := a.main[end-2], a.main[end-1]
	v := n.other
	if cmp.b == shift.a {
		cmp.b, cmp.c = cmp.c, cmp.b
		v = n.value
	}
	if !arm64CompareShift(shift, cmp) {
		return
	}
	// The last IR record cannot have been assigned to a Var. Successor
	// uses include both direct live-ins and explicit block arguments.
	blk := &e.blocks[a.block]
	if v < blk.first || v+1 != blk.end || e.recs[v].op != ir.OpShiftRightArithmetic ||
		a.liveOutHas(v) || slices.Contains(e.args[blk.argStart:blk.argStart+blk.nArgs], v) ||
		slices.Contains(e.args[blk.argOther:blk.argOther+blk.nOther], v) {
		return
	}
	root := &e.preds[blk.pred]
	for root.kind == ir.PredicateNot {
		root = &e.preds[root.left]
	}
	if root != n {
		return
	}
	cmp.c, cmp.imm = shift.b, shift.imm
	a.main[end-2] = cmp
	a.main = a.main[:end-1]
	// CMP now precedes the terminator range scanned by writesFlags.
	a.flags = true
}

// arm64CompareValue folds only consecutive records in both the IR and
// the physical stream. A spill, extra use or intervening flag writer
// leaves the normal materialized comparison intact.
func (e *baselineEngine) arm64CompareValue(i uint32, r *bRec, k int) {
	a := &e.alloc
	blk := &e.blocks[a.block]
	n := len(a.main)
	if n >= 2 && i > blk.first && r.b == i-1 && r.a != r.b && a.nu[k+1] == noValue {
		shift, cmp := a.main[n-2], a.main[n-1]
		if arm64CompareShift(shift, cmp) &&
			cmp.k == pkOp && ir.Opcode(cmp.sub) == ir.OpCompare && e.recs[r.b].op == ir.OpShiftRightArithmetic {
			a.main[n-2] = bPhys{k: pkCmp, w: 64, b: cmp.b, c: shift.b, imm: shift.imm, sz: 4}
			a.main[n-1] = bPhys{k: pkSetCond, sub: uint8(r.imm), a: cmp.a, sz: 4}
			return
		}
	}
	if n < 6 || r.a >= i || r.a < blk.first+3 || a.nu[k] != noValue || a.main[n-1].k != pkSetCond || a.main[n-2].k != pkCmpImm || a.main[n-2].imm != 0 {
		return
	}
	// Builder.Overflow tests the sign of the AND of two XORs.
	v := r.a
	and := &e.recs[v]
	if and.op != ir.OpAnd || and.a != v-2 || and.b != v-1 || (i != v+1 && (i != v+2 || e.recs[v+1].op != ir.OpConst)) {
		return
	}
	ka := 3 * int(v-blk.first)
	if a.nu[ka] != noValue || a.nu[ka+1] != noValue {
		return
	}
	leaf := bPred{kind: ir.PredicateCompare, hasAnchor: true, anchor: v - 3, value: v, cond: op.BranchCondition(r.imm)}
	c, ok := e.overflowLeaf(&leaf, blk)
	if !ok {
		return
	}
	seq := a.main[n-6:]
	for j, o := range [...]ir.Opcode{e.recs[v-3].op, ir.OpXor, ir.OpXor, ir.OpAnd} {
		if seq[j].k != pkOp || ir.Opcode(seq[j].sub) != o || seq[j].w != 64 {
			return
		}
	}
	seq[0].d = arm64SetFlags
	seq[1] = seq[5]
	seq[1].sub = uint8(c)
	a.main = a.main[:n-4]
	a.cmpAt, a.cmpCond = int32(len(a.main)), c
}

// Sink the returned boolean across a plain store. STR leaves NZCV
// intact, and must read its address before the return register changes.
func (e *baselineEngine) arm64ReturnCondition() {
	a := &e.alloc
	n := len(a.main)
	at := int(a.cmpAt)
	if at < 1 || a.cmpBlock != a.block || a.out != &a.main || n-at < 2 || n-at > 3 {
		return
	}
	set, store, mov := a.main[at-1], a.main[n-2], a.main[n-1]
	if set.k != pkSetCond || store.k != pkOp || ir.Opcode(store.sub) != ir.OpStore64 || store.imm != 0 ||
		store.b == set.a || store.c == set.a || mov.b != set.a || mov.a != e.m.results[0] {
		return
	}
	// PredicateValue can narrow to a byte and widen for the ABI. CSET's
	// zero or one is invariant under either unsigned cast.
	if mov.k != pkMove && (mov.k != pkOp || ir.Opcode(mov.sub) != ir.OpCastUnsigned) {
		return
	}
	if n-at == 3 {
		cast := a.main[at]
		if cast.k != pkOp || ir.Opcode(cast.sub) != ir.OpCastUnsigned || cast.a != set.a || cast.b != set.a {
			return
		}
	}
	set.a = mov.a
	a.main[at-1], a.main[at] = store, set
	a.main = a.main[:at+1]
}

// arm64SelectReturn recognizes a single decision whose arms only copy
// a general register into the return register. With no other edges or
// effects both operands are already available at the conditional jump.
func (e *baselineEngine) arm64SelectReturn() {
	a := &e.alloc
	if e.async || e.checkpoints || a.reordered || len(a.stubs) != 0 || a.returns != 1 || !a.fallRet ||
		e.blocks[0].term != ir.TermBranch ||
		e.blocks[1].term != ir.TermReturn || e.blocks[2].term != ir.TermReturn ||
		e.blocks[1].nRes > 1 || e.blocks[2].nRes > 1 {
		return
	}
	// A compound predicate can jump into either arm before the last
	// conditional jump. Negation alone just swaps the arms.
	pred := &e.preds[e.blocks[0].pred]
	for pred.kind == ir.PredicateNot {
		pred = &e.preds[pred.left]
	}
	if pred.kind != ir.PredicateCompare {
		return
	}
	body := a.main
	j := int(a.spans[0].end) - 1
	for j >= a.reserve && body[j].k == pkLabel {
		j--
	}
	if j <= a.reserve || body[j].k != pkJumpIf || body[j].d != 0 || body[j].imm != uint64(e.blocks[2].label) {
		return
	}
	cmp := body[j-1]
	if cmp.k != pkCmp || cmp.d != 0 || cmp.w != 64 {
		return
	}
	// Accept only labels and the two plain return moves, with one jump
	// to the epilogue on the fallthrough arm.
	arm := func(b int) (bPhys, bool) {
		span := a.spans[b]
		code := body[span.start:span.end]
		for len(code) > 0 && code[0].k == pkLabel {
			code = code[1:]
		}
		if b == 1 {
			if len(code) != 2 || code[1].k != pkJump || code[1].imm != uint64(a.epilogue) {
				return bPhys{}, false
			}
			code = code[:1]
		}
		if len(code) != 1 {
			return bPhys{}, false
		}
		m := code[0]
		return m, m.k == pkMove && m.a == e.m.results[0] && m.b >= 0 && m.b < fpBase && m.w == 64
	}
	f, ok := arm(1)
	if !ok {
		return
	}
	t, ok := arm(2)
	if !ok {
		return
	}
	cond := body[j].sub
	// When the shifted value dies at CMP, the comparison can read
	// the original register directly. The return arms are its only
	// possible later uses.
	if j >= a.reserve+2 && cmp.imm == 0 {
		shift := body[j-2]
		if arm64CompareShift(shift, cmp) &&
			shift.a != t.b && shift.a != f.b {
			cmp.c, cmp.imm = shift.b, shift.imm
			j--
			body[j-1] = cmp
		}
	}
	body[j] = bPhys{k: pkOp, sub: uint8(ir.OpSelect), w: 64, a: t.a, c: t.b, d: f.b, imm: bFlagSelect | uint64(cond), sz: 4}
	a.main, a.returns = body[:j+1], 0
}
