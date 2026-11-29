package compile

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/ir"
)

// Branches on the flags of arithmetic (arm64 and amd64). The block's last
// OpAnd, OpAdd or OpSub that lowerSimple emits is its flag source, as an
// OpCompare is (noteFlagSource). A branch leaf that its flags decide reads
// them; the source's record is then marked to set them (markFlagSource):
// arm64 selects ANDS, ADDS or SUBS, amd64 the forms that are not LEA.
// Hardened code compares explicitly.

// amd64SetFlags and amd64SetZeroSign in the d of an amd64 OpAdd or OpSub
// record select a flag-setting form: one whose flags are those of the
// operation, or, where only ZF and SF are read, also DEC for a 64-bit
// subtraction of 1.
const (
	amd64SetFlags    = 1
	amd64SetZeroSign = 2
)

// noteFlagSource records record i, an operation lowerSimple just emitted, as
// the block's flag source when a leaf may read its flags.
func (e *baselineEngine) noteFlagSource(i uint32, r *bRec) {
	a := &e.alloc
	if r.bits < 32 || e.options.Harden || a.out != &a.main {
		return
	}
	switch r.op {
	case ir.OpAnd, ir.OpAdd, ir.OpSub:
	case ir.OpMul:
		// IMUL's OF decides a 64-bit overflow test (overflowLeaf).
		if e.archID != archAMD64 || r.bits != 64 || a.main[len(a.main)-1].k != pkOp {
			return
		}
	default:
		return
	}
	a.cmp, a.cmpBlock, a.cmpAt, a.cmpCond = int32(i), a.block, int32(len(a.main)), op.BranchNotEqual
}

// markFlagSource makes the flag source's code set the flags a reader needs:
// zeroSign when it reads only ZF and SF (NZ on arm64).
func (e *baselineEngine) markFlagSource(zeroSign bool) {
	a := &e.alloc
	p := &a.main[a.cmpAt-1]
	switch e.archID {
	case archARM64:
		p.d = arm64SetFlags
	case archAMD64:
		if r := e.recs[a.cmp].op; r != ir.OpAdd && r != ir.OpSub {
			return // AND and IMUL always set them
		}
		if zeroSign && p.d != amd64SetFlags {
			p.d = amd64SetZeroSign
		} else {
			p.d = amd64SetFlags
		}
		p.sz = uint8(amd64BaselineArch{}.size(e, p))
	}
}

// flagAlias returns the value whose register image v repeats for a test
// against zero: v itself, the source of a same-width OpCastUnsigned, or of
// an OpSignExtend from the source's own width, which extends reports.
func (e *baselineEngine) flagAlias(v uint32) (src uint32, extends bool) {
	for v < e.alloc.nrec {
		r := &e.recs[v]
		switch {
		case r.op == ir.OpCastUnsigned && r.a < e.alloc.nrec && e.recs[r.a].bits == r.bits:
			v = r.a
		case r.op == ir.OpSignExtend && !extends && r.a < e.alloc.nrec && e.recs[r.a].bits == uint8(r.imm) && r.bits == 64:
			v, extends = r.a, true
		default:
			return v, extends
		}
	}
	return v, extends
}

// arithmeticFlagBranch returns the condition that decides comparison leaf
// n from the live flags of the block's flag source when it is arithmetic:
//   - a test of the source (or its alias) against zero: ZF, or SF for a
//     signed Less or GreaterEqual;
//   - a comparison of an OpSub's operands at its width, whose flags are a
//     compare's;
//   - the carry test s < a of a sum s = a + b.
func (e *baselineEngine) arithmeticFlagBranch(n *bPred) (op.BranchCondition, bool) {
	a := &e.alloc
	if a.cmp < 0 || a.cmpBlock != a.block {
		return 0, false
	}
	src := uint32(a.cmp)
	s := &e.recs[src]
	if s.op == ir.OpCompare || s.op == ir.OpMul {
		return 0, false
	}
	var c op.BranchCondition
	zeroSign := true
	switch {
	case !n.withValue && n.imm == 0:
		v, extends := e.flagAlias(n.value)
		if v != src {
			return 0, false
		}
		switch n.cond {
		case ir.BranchEqual, ir.BranchNotEqual:
			c = n.cond
		case ir.BranchLess, ir.BranchGreaterEqual:
			// A predicate reads the register image, which zero-extends a
			// narrow value: only a sign extension to 64 bits puts the
			// operation's sign in the image's.
			if s.bits < 64 && !extends {
				return 0, false
			}
			// arm64 encodes some 32-bit AND immediates in the 64-bit form,
			// whose N is bit 63.
			if e.archID == archARM64 && s.op == ir.OpAnd && s.bits == 32 && a.main[a.cmpAt-1].k == pkOpImm {
				return 0, false
			}
			c = machine.BranchSign
			if n.cond == ir.BranchGreaterEqual {
				c = machine.BranchNotSign
			}
		default:
			return 0, false
		}
	case s.op == ir.OpSub && n.value == s.a && e.valueBits(n.value) == s.bits &&
		(s.bits == 64 || n.cond == ir.BranchEqual || n.cond == ir.BranchNotEqual || n.cond >= ir.BranchBelow) &&
		(n.withValue && n.other == s.b || !n.withValue && a.main[a.cmpAt-1].k == pkOpImm && e.immediateIs(s.b, uint64(n.imm))):
		// SUB sets the flags of CMP a, b. The compare reads the register
		// images, which order narrow values as unsigned: a narrow SUB
		// decides only equality and the unsigned conditions.
		c, zeroSign = n.cond, false
	case s.op == ir.OpAdd && n.withValue && n.value == src && (n.other == s.a || n.other == s.b) &&
		(n.cond == ir.BranchBelow || n.cond == ir.BranchAboveEqual) &&
		(a.main[a.cmpAt-1].k == pkOp || e.immediateIs(s.b, e.recs[s.b].imm)):
		// s < a exactly when the addition carries: CF on amd64, C (HS) on
		// arm64.
		carry := op.BranchCondition(ir.BranchBelow)
		if e.archID == archARM64 {
			carry = op.BranchCondition(ir.BranchAboveEqual)
		}
		if n.cond == ir.BranchAboveEqual {
			carry ^= 1
		}
		c, zeroSign = carry, false
	default:
		return 0, false
	}
	if !e.arch.(baselineCompareFlags).flagsKept(a.main[a.cmpAt:]) {
		return 0, false
	}
	e.markFlagSource(zeroSign)
	return c, true
}

// immediateIs reports whether value v, the flag source's folded immediate,
// is the constant imm. arm64 encodes ADD #-k as SUB #k and the reverse,
// which sets the same NZCV.
func (e *baselineEngine) immediateIs(v uint32, imm uint64) bool {
	return v < e.alloc.nrec && e.recs[v].op == ir.OpConst && e.recs[v].imm == imm
}

// markOverflowLeaves marks the leaves of block b's predicate that test
// Builder.Overflow of an arithmetic value (overflowLeaf), after the edge
// arguments' uses and before nextUses links the others: the values each
// tests become rfFlagOnly, and the operands the branch may recompute the
// flags from are used at the terminator T.
func (e *baselineEngine) markOverflowLeaves(b int32, T uint32) {
	if e.options.Harden || e.archID != archARM64 && e.archID != archAMD64 {
		return
	}
	blk := &e.blocks[b]
	e.predicateLeaves(blk.pred, func(n *bPred) {
		cond, ok := e.overflowLeaf(n, blk)
		if !ok {
			return
		}
		n.flagCond, n.flagOnly = cond, true
		// The test's values: those only it reads emit no code (nextUses).
		// One that is live out, an edge argument or another leaf's operand
		// is used at T as the test's own operands are, so it is not marked.
		mark := func(v uint32) {
			if e.alloc.vs[v].next == noValue && !e.otherLeafReads(blk.pred, n, v) {
				e.recs[v].fl |= rfFlagOnly
			}
		}
		v := n.value
		mark(v)
		if r := &e.recs[v]; r.op == ir.OpSignExtend {
			v = r.a
			mark(v)
		}
		if and := &e.recs[v]; and.op == ir.OpAnd {
			mark(and.a)
			mark(and.b)
		}
		if n.withValue {
			mark(n.other)
		}
		s := &e.recs[n.anchor]
		e.touch(s.a, T)
		e.touch(s.b, T)
	})
}

// overflowLeaf reports whether comparison leaf n is Builder.Overflow of the
// OpAdd, OpSub or (amd64, 64 bits) OpMul at its anchor, in block blk, and
// returns the flag condition that holds when n does. The shape is that of
// overflowShape, checked against the anchor's operands.
func (e *baselineEngine) overflowLeaf(n *bPred, blk *bBlock) (op.BranchCondition, bool) {
	if n.kind != ir.PredicateCompare || !n.hasAnchor || n.anchor < blk.first || n.anchor >= blk.end {
		return 0, false
	}
	s := &e.recs[n.anchor]
	w := s.bits
	if w != 32 && w != 64 {
		return 0, false
	}
	in := func(v uint32) bool { return v >= blk.first && v < blk.end }
	pair := func(r *bRec, x, y uint32) bool { return r.a == x && r.b == y || r.a == y && r.b == x }
	switch s.op {
	case ir.OpAdd, ir.OpSub:
		if n.withValue || n.imm != 0 || n.cond != ir.BranchLess && n.cond != ir.BranchGreaterEqual || !in(n.value) {
			return 0, false
		}
		// A narrow test reads the sign extension of the AND: the register
		// image of the AND itself is never negative.
		v := n.value
		if w < 64 {
			r := &e.recs[v]
			if r.op != ir.OpSignExtend || uint8(r.imm) != w || r.bits != 64 {
				return 0, false
			}
			v = r.a
		}
		if !in(v) {
			return 0, false
		}
		and := &e.recs[v]
		if and.op != ir.OpAnd || and.bits != w || !in(and.a) || !in(and.b) {
			return 0, false
		}
		x, y := &e.recs[and.a], &e.recs[and.b]
		if x.op != ir.OpXor || y.op != ir.OpXor {
			return 0, false
		}
		sum := n.anchor
		if s.op == ir.OpAdd && !(pair(x, s.a, sum) && pair(y, s.b, sum) || pair(x, s.b, sum) && pair(y, s.a, sum)) ||
			s.op == ir.OpSub && !(pair(x, s.a, s.b) && pair(y, s.a, sum) || pair(y, s.a, s.b) && pair(x, s.a, sum)) {
			return 0, false
		}
		if n.cond == ir.BranchLess {
			return machine.BranchOverflow, true
		}
		return machine.BranchNotOverflow, true
	case ir.OpMul:
		// MulHighSigned(a, b) != p >> 63, arithmetic.
		if e.archID != archAMD64 || w != 64 || !n.withValue || n.cond != ir.BranchNotEqual && n.cond != ir.BranchEqual ||
			!in(n.value) || !in(n.other) {
			return 0, false
		}
		high, shift := &e.recs[n.value], &e.recs[n.other]
		if high.op != ir.OpMulHighSigned || high.bits != 64 || !pair(high, s.a, s.b) ||
			shift.op != ir.OpShiftRightArithmetic || shift.a != n.anchor || shift.imm != 63 {
			return 0, false
		}
		if n.cond == ir.BranchNotEqual {
			return machine.BranchOverflow, true
		}
		return machine.BranchNotOverflow, true
	}
	return 0, false
}

// otherLeafReads reports whether a comparison leaf of predicate root other
// than n reads value v.
func (e *baselineEngine) otherLeafReads(root int32, n *bPred, v uint32) bool {
	reads := false
	e.predicateLeaves(root, func(m *bPred) {
		reads = reads || m != n && (m.value == v || m.withValue && m.other == v)
	})
	return reads
}

// predicateLeaves calls f for each comparison leaf of predicate root.
func (e *baselineEngine) predicateLeaves(root int32, f func(*bPred)) {
	p := &e.preds[root]
	switch p.kind {
	case ir.PredicateCompare:
		f(p)
	case ir.PredicateNot:
		e.predicateLeaves(p.left, f)
	default:
		e.predicateLeaves(p.left, f)
		e.predicateLeaves(p.right, f)
	}
}

// overflowBranch emits leaf n, an overflow test marked by
// markOverflowLeaves, from the anchor's flags when they are live, and
// otherwise from flags it recomputes from the anchor's operands.
func (e *baselineEngine) overflowBranch(n *bPred, t, f, next int32) {
	a := &e.alloc
	if a.cmp >= 0 && uint32(a.cmp) == n.anchor && a.cmpBlock == a.block && a.out == &a.main &&
		e.arch.(baselineCompareFlags).flagsKept(a.main[a.cmpAt:]) {
		e.markFlagSource(false)
		e.jumpIf(n.flagCond, t, f, next)
		return
	}
	s := &e.recs[n.anchor]
	left := e.predicateOperand(s.a, e.m.transit)
	right := e.predicateOperand(s.b, e.m.cycle)
	// The operation again, into the transit register, with its flags.
	p := bPhys{k: pkOp, sub: uint8(s.op), w: s.bits, a: e.m.transit, b: left, c: right}
	if e.archID == archARM64 {
		p.d = arm64SetFlags
	} else if s.op != ir.OpMul {
		p.d = amd64SetFlags
	}
	e.put(p)
	e.jumpIf(n.flagCond, t, f, next)
}
