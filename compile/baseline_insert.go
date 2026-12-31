package compile

import (
	"math/bits"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Bit-field inserts. On arm64, loong64 and ppc64le, fieldInsert rewrites an
// OpOr of width w that merges a field into a value,
//
//	Or(And(old, K), X)    (either operand order)
//
// where X puts the low k bits of a value v at bit s and clears the rest,
// into one bOpInsert record: old with bits [s, s+k) replaced by v's low k
// bits (machine.OpBitFieldInsert: BFI, bstrins.d, rldimi). X is
//
//	[And(·, M)] of [ShiftLeft(·, s)] of up to two of CastUnsigned(·) and
//	And(·, m), of v
//
// each part optional, and E, the bits X can hold, is the w-bit mask that the
// masks, the shift and each value's width leave: E must be the run of k
// ones at bit s. K must clear exactly E among the bits old may hold
// (possibleBits): nyancc keeps a W-bit mask for a W-bit load cast to 32
// bits. The rewrite runs while the block is recorded, as moduloCount does:
// analyzeUses then links the insert's operands, and the Ands, the shift and
// the casts die unless something else reads them. They must lie in the Or's
// block, so v and old live longer only inside it. A constant old or v keeps
// the And/Or, whose immediates are as short.

// bOpInsert is a bit-field insert: a is the value inserted into, b the
// field's source, imm the field's bit s and x its width k.
const bOpInsert ir.Opcode = 253

func init() {
	baselineShapes[bOpInsert] = opShape{operands: 2, pure: true, value: true, ok: true}
	baselineValue[bOpInsert] = true
}

// insertTarget reports whether the target encodes machine.OpBitFieldInsert.
func (e *baselineEngine) insertTarget() bool {
	return e.extractTarget()
}

// lowBits is the mask of the low n bits.
func lowBits(n uint8) uint64 {
	if n >= 64 {
		return ^uint64(0)
	}
	return 1<<n - 1
}

// recordConst returns the value of record v when it is a non-symbol OpConst.
func (e *baselineEngine) recordConst(v uint32) (uint64, bool) {
	if v >= uint32(len(e.recs)) {
		return 0, false
	}
	c := &e.recs[v]
	if c.op != ir.OpConst || c.fl&rfSymbol != 0 {
		return 0, false
	}
	return c.imm & lowBits(c.bits), true
}

// constOperand splits And record m into its other operand and its constant.
func (e *baselineEngine) constOperand(m *bRec) (uint32, uint64, bool) {
	if c, ok := e.recordConst(m.b); ok {
		if _, both := e.recordConst(m.a); !both {
			return m.a, c, true
		}
		return 0, 0, false
	}
	if c, ok := e.recordConst(m.a); ok {
		return m.b, c, true
	}
	return 0, 0, false
}

// possibleBits is a mask of the bits value v may hold: zero-extended loads
// and casts hold their width, an And with a constant its mask.
func (e *baselineEngine) possibleBits(v uint32, depth int) uint64 {
	if v >= uint32(len(e.recs)) {
		return ^uint64(0)
	}
	r := &e.recs[v]
	m := lowBits(r.resultBits())
	switch r.op {
	case ir.OpLoad8:
		m &= lowBits(8)
	case ir.OpLoad16:
		m &= lowBits(16)
	case ir.OpLoad32:
		m &= lowBits(32)
	case ir.OpCastUnsigned:
		if depth > 0 {
			m &= e.possibleBits(r.a, depth-1)
		}
	case ir.OpAnd:
		if _, c, ok := e.constOperand(r); ok {
			m &= c
		} else if depth > 0 {
			m &= e.possibleBits(r.a, depth-1) & e.possibleBits(r.b, depth-1)
		}
	}
	return m
}

// fieldInsert rewrites r, an OpOr in block b, into a bOpInsert when it
// merges a bit field (see above).
func (e *baselineEngine) fieldInsert(r *bRec, b int32) {
	if e.options.Harden || e.m.wide || !e.insertTarget() || r.a == r.b {
		return
	}
	n := uint32(len(e.recs))
	if r.a >= n || r.b >= n || e.recs[r.a].op != ir.OpAnd && e.recs[r.b].op != ir.OpAnd {
		return
	}
	// The field is the second operand, as nyancc writes it, unless only
	// the first one's merge absorbs a shift.
	old, v, s, k, ok := e.fieldMerge(r, r.a, r.b, b)
	if o2, v2, s2, k2, ok2 := e.fieldMerge(r, r.b, r.a, b); ok2 && (!ok || s == 0 && s2 != 0) {
		old, v, s, k, ok = o2, v2, s2, k2, true
	}
	if ok {
		r.op, r.a, r.b, r.imm, r.x = bOpInsert, old, v, uint64(s), uint32(k)
	}
}

// fieldMerge matches kept, And(old, K), and field, the X of fieldInsert,
// both operands of the w-bit OpOr r in block b.
func (e *baselineEngine) fieldMerge(r *bRec, kept, field uint32, b int32) (old, v uint32, s, k uint8, ok bool) {
	w := r.bits
	local := func(x uint32) bool { return x < uint32(len(e.recs)) && e.vblock[x] == uint32(b) }
	km := &e.recs[kept]
	if km.op != ir.OpAnd || km.bits != w || !local(kept) {
		return 0, 0, 0, 0, false
	}
	old, keep, ok := e.constOperand(km)
	if !ok {
		return 0, 0, 0, 0, false
	}
	if _, c := e.recordConst(old); c {
		return 0, 0, 0, 0, false
	}
	full := lowBits(w)
	mask := full
	x := field
	if f := &e.recs[x]; f.op == ir.OpAnd && f.bits == w && local(x) {
		if y, c, ok := e.constOperand(f); ok {
			mask &= c
			x = y
		}
	}
	if f := &e.recs[x]; f.op == ir.OpShiftLeft && f.bits == w && local(x) && f.imm < uint64(w) {
		s = uint8(f.imm)
		x = f.a
	}
	// Each value below the shift holds at most its width.
	mask &= lowBits(e.recs[x].resultBits()) << s
	for range 2 {
		f := &e.recs[x]
		if !local(x) {
			break
		}
		if f.op == ir.OpCastUnsigned {
			x = f.a
		} else if f.op != ir.OpAnd {
			break
		} else if y, c, ok := e.constOperand(f); ok {
			mask &= c << s
			x = y
		} else {
			break
		}
		mask &= lowBits(e.recs[x].resultBits()) << s
	}
	if _, c := e.recordConst(x); c || x >= uint32(len(e.recs)) {
		return 0, 0, 0, 0, false
	}
	// Every bit of mask is at s or above, so a low run in mask >> s is a
	// field at bit s.
	mask &= full
	run := mask >> s
	if mask == 0 || mask == full || run&(run+1) != 0 {
		return 0, 0, 0, 0, false
	}
	// And(old, K) is old with exactly the field cleared.
	if (keep^(full&^mask))&e.possibleBits(old, 2)&full != 0 {
		return 0, 0, 0, 0, false
	}
	return old, x, s, uint8(bits.Len64(run)), true
}

// lowerInsert lowers record i (r), a bOpInsert, as one
// machine.OpBitFieldInsert. The result takes old's register when old dies
// here, so the insert needs no move; otherwise it avoids the field's
// register, which would need a copy to a scratch register.
func (e *baselineEngine) lowerInsert(i uint32, r *bRec, k int) error {
	a := &e.alloc
	lock := uint64(0)
	old := e.use(r.a, bankGP, &lock)
	v := e.use(r.b, bankGP, &lock)
	e.advance(r.a, a.nu[k])
	if r.b != r.a {
		e.advance(r.b, a.nu[k+1])
	}
	dst := noReg
	if a.regVal[old] == noValue && a.free&regBit(old) != 0 && e.insertHint(i) {
		dst = old
		e.bind(i, dst)
	} else {
		avoid := uint64(0)
		if v != old {
			avoid = regBit(v)
		}
		dst = e.def(i, bankGP, avoid)
	}
	e.put(bPhys{k: pkOp, sub: uint8(bOpInsert), w: r.bits, a: dst, b: old, c: v, d: int8(r.x), imm: r.imm})
	e.defined(i)
	return nil
}

// insertHint reports whether def would pick no register of its own for
// value i: its next use is no Set of a pinned Var, no return or tail call
// of this block, and it lives across no call.
func (e *baselineEngine) insertHint(i uint32) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	next := a.vs[i].next
	if next >= blk.end || e.hasCall && e.liveAcrossCall(i) {
		return false
	}
	return e.recs[next].op != ir.OpSet
}

// bitFieldInsert is the machine instruction of bOpInsert record p.
func bitFieldInsert(p *bPhys) machine.Instruction {
	return machine.Instruction{Op: machine.OpBitFieldInsert, Bits: p.w, A: breg(p.a), B: breg(p.b), C: breg(p.c), Imm: uint64(p.d), Disp: p.imm}
}
