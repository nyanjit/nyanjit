package compile

import (
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/ir"
)

// bFlagSelect in an OpSelect record's imm says it selects from the flags of
// the comparison its condition is, by the condition in the low byte.
const bFlagSelect = 1 << 8

// bBigEndian in an OpLoad64 or OpStore64 record's imm says the access is
// big-endian: the target reverses the bytes it loads or stores.
const bBigEndian = 1 << 9

// bigEndian64 returns the imm marking a 64-bit access of record r.
func bigEndian64(r *bRec) uint64 {
	if (r.op == ir.OpLoad64 || r.op == ir.OpStore64) && op.ByteOrder(r.ord) == op.ByteOrderBigEndian {
		return bBigEndian
	}
	return 0
}

// sizedBigEndian reports a big-endian 64-bit access, which fast size
// functions leave to measurement.
func sizedBigEndian(p *bPhys) bool {
	return p.imm == bBigEndian && (ir.Opcode(p.sub) == ir.OpLoad64 || ir.Opcode(p.sub) == ir.OpStore64)
}

// baselineCompareFlags is implemented by an architecture whose OpCompare
// code leaves flags that decide the comparison and whose OpSelect can read
// them.
type baselineCompareFlags interface {
	// compareFlags returns the condition that holds after the code of
	// OpCompare record r, lowered with dst and src, exactly when its
	// result is 1.
	compareFlags(e *baselineEngine, r *bRec, dst int8, src [3]int8) (op.BranchCondition, bool)
	// flagsKept reports whether records keep the flags.
	flagsKept(records []bPhys) bool
}

// noteCompare records OpCompare record i, just lowered, as the flags' source
// when its target's code leaves flags that decide it.
func (e *baselineEngine) noteCompare(i uint32, r *bRec, dst int8, src [3]int8) {
	a := &e.alloc
	a.cmp = -1
	cf, ok := e.arch.(baselineCompareFlags)
	if !ok {
		return
	}
	if c, ok := cf.compareFlags(e, r, dst, src); ok {
		a.cmp, a.cmpBlock, a.cmpAt, a.cmpCond = int32(i), a.block, int32(len(a.main)), c
		a.selectOnly = noValue
		if e.selectOnly(i, r) {
			a.selectOnly = i
		}
	}
}

// selectOnly reports whether OpCompare record i (r) is read only as the
// condition of one OpSelect of its block, at 32 bits or at 64 where 64-bit
// values take one register. Only on arm64, amd64 and 386, whose compare sets
// every flag: ppc64le's compares CR0 signed or unsigned as the branch after
// it reads it, and a select is no branch.
func (e *baselineEngine) selectOnly(i uint32, r *bRec) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	c := a.vs[i].next
	if arch := e.target.architecture; arch != "arm64" && arch != "amd64" && arch != "386" ||
		r.bits != 32 && (r.bits != 64 || e.m.wide) || c == noValue || c >= blk.end {
		return false
	}
	s := &e.recs[c]
	return s.op == ir.OpSelect && s.a == i && s.b != i && s.c != i && a.nu[3*int(c-blk.first)] == noValue
}

// dropCompareSet removes the value half of the block's flag source, an
// OpCompare an OpSelect reads only as flags (selectOnly): a CMP and CSET
// (or SETcc) becomes the CMP alone. The compare's register keeps no value,
// which nothing reads.
func (e *baselineEngine) dropCompareSet() {
	a := &e.alloc
	at := int(a.cmpAt) - 1
	p := &a.main[at]
	switch {
	case p.k == pkSetCond:
		// compareImmediate: the pkCmpImm before it stays.
		a.main = append(a.main[:at], a.main[at+1:]...)
		a.cmpAt--
	case p.k == pkOp && ir.Opcode(p.sub) == ir.OpCompare && op.BranchCondition(p.imm) == a.cmpCond:
		q := bPhys{k: pkCmp, sub: uint8(p.imm), w: p.w, b: p.b, c: p.c}
		if q.w == 32 && e.target.architecture != "386" {
			q.d = bWordCompare
		}
		q.sz = uint8(e.size(&q))
		*p = q
	}
	a.selectOnly = noValue
}

// fusedCompare returns the condition that holds from the live flags exactly
// when value v is nonzero: v is the block's flag source, its last OpCompare
// or the arithmetic noteFlagSource noted, and nothing since has changed the
// flags.
func (e *baselineEngine) fusedCompare(v uint32) (op.BranchCondition, bool) {
	a := &e.alloc
	if a.cmp < 0 || v != uint32(a.cmp) || a.cmpBlock != a.block || a.out != &a.main {
		return 0, false
	}
	r := e.recs[v].op
	if r == ir.OpMul || !e.arch.(baselineCompareFlags).flagsKept(a.main[a.cmpAt:]) {
		// IMUL's ZF does not follow its result.
		return 0, false
	}
	if r != ir.OpCompare {
		e.markFlagSource(true)
	} else if v == a.selectOnly {
		e.dropCompareSet()
	}
	return a.cmpCond, true
}

// fusedCompareBranch returns the condition that decides predicate leaf n
// from the flags of the block's flag source: a test of an OpCompare value
// against zero, or a leaf the arithmetic's flags decide
// (arithmeticFlagBranch).
func (e *baselineEngine) fusedCompareBranch(n *bPred) (ir.BranchCondition, bool) {
	if e.options.Harden {
		return 0, false
	}
	a := &e.alloc
	if a.cmp >= 0 && e.recs[a.cmp].op == ir.OpCompare {
		if n.withValue || n.imm != 0 || n.cond != ir.BranchNotEqual && n.cond != ir.BranchEqual {
			return 0, false
		}
		c, ok := e.fusedCompare(n.value)
		if ok && n.cond == ir.BranchEqual {
			c ^= 1
		}
		return c, ok
	}
	return e.arithmeticFlagBranch(n)
}
