package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Displaced accesses. On a target whose loads and stores take a base plus a
// displacement (baselineAddressFolder), displaceAddresses rewrites each
// load and store of a block whose address is a chain of 64-bit OpAdd (or
// OpAddScaled by 1) records with constant offsets: the access reads the
// deepest root it can encode, wherever the adds are (an add of a dominating
// block too), and carries the summed offset in its imm, and rfDisplaced
// marks it. The adds then die unless something else reads them, so an add
// read by several accesses, or one with records between it and its access
// (the stored constant of Store64(Add(p, 296), Const(6))), folds as the
// adjacent single use does (foldsIntoNext). A root that is an
// OpStackAddress of an area without run-time alignment folds into the
// frame's own base: the access addresses the stack pointer (or the
// workspace register) at the area's offset, and the address itself is
// built only for its other readers (stackAddressUnused). A load that
// follows a store of its register to the same address straight on is
// dropped (reloadsStore).
//
// The rewrite runs before analyzeUses and nextUses, so liveness follows the
// new operands: the root lives to the access instead of the add, across
// blocks too. It is skipped under Harden, on 386 (wide) and for a faulting
// access (TermAccess), whose address operand the fault map names.

// rfDisplaced marks a load or store that displaceAddresses rewrote: a is
// the base and imm the displacement. On an OpAdd the same bit is rfAddress.
const rfDisplaced = rfAddress

// displaceable reports whether o is an access whose address
// displaceAddresses may rewrite.
func displaceable(o ir.Opcode) bool {
	switch o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64, bOpVLoad, bOpVStore:
		return true
	}
	return false
}

// isStoreRecord reports whether o stores its second operand.
func isStoreRecord(o ir.Opcode) bool {
	return o == ir.OpStore8 || o == ir.OpStore16 || o == ir.OpStore32 || o == ir.OpStore64 || o == bOpVStore
}

// maxDisplaceChain bounds the adds displaceAddresses follows per access.
const maxDisplaceChain = 4

// displaceAddresses rewrites the accesses of every reachable block (see
// above). It runs before analyzeUses collects cross-block uses, so liveness
// follows the new operands. Every root is an operand of an add the access
// read, which dominates it, so it is available at the access.
func (e *baselineEngine) displaceAddresses() {
	for _, b := range e.alloc.rpo {
		blk := &e.blocks[b]
		end := blk.end
		if blk.term == ir.TermAccess {
			end--
		}
		for i := blk.first; i < end; i++ {
			if r := &e.recs[i]; displaceable(r.op) && r.fl&rfDisplaced == 0 {
				e.displace(i, r)
			}
		}
		if b == 0 && e.optimizeARM64() && len(e.stack.areas) != 0 && !e.skipAreaZero && !e.entryLoops() {
			e.stack.zeroEnd = e.zeroPrefix(end)
		}
	}
}

// zeroPrefix stops at the first possible escape, observation or nonzero
// write. The prologue already cleared each area. Keep the records through
// validation and allocation, dropping only the redundant memory operation.
func (e *baselineEngine) zeroPrefix(end uint32) uint32 {
	for i := uint32(0); i < end; i++ {
		r := &e.recs[i]
		switch r.op {
		case ir.OpParam, ir.OpConst, ir.OpStackAddress, ir.OpAdd, ir.OpGet, ir.OpSet, ir.OpCastUnsigned, ir.OpSignExtend:
		case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
			if r.fl&rfDisplaced == 0 || r.a >= i || r.b >= i {
				return i
			}
			addr, value := &e.recs[r.a], &e.recs[r.b]
			if addr.op != ir.OpStackAddress || value.op != ir.OpConst || value.fl&rfSymbol != 0 || value.imm != 0 {
				return i
			}
			// The prologue clears the contiguous area slots, including
			// padding, up to (but excluding) the bridge record.
			size := uint64(e.stack.recordSlot()-e.stack.base[addr.imm]) * 8
			// A narrow store can take a full register as its value.
			width := uint64(8)
			switch r.op {
			case ir.OpStore8:
				width = 1
			case ir.OpStore16:
				width = 2
			case ir.OpStore32:
				width = 4
			}
			if size < width || r.imm > size-width {
				return i
			}
		default:
			return i
		}
	}
	return end
}

// displace rewrites access i (r) to the deepest root of its address chain
// that it can take.
func (e *baselineEngine) displace(i uint32, r *bRec) {
	// If a pointer increment is already assigned to a Var, using the
	// updated address lets the new pointer take over the old register.
	if e.optimizeARM64() && r.op == ir.OpLoad8 && r.a < i && i-r.a >= 2 && e.recs[r.a].op == ir.OpAdd {
		if set := &e.recs[r.a+1]; set.op == ir.OpSet && set.a == r.a && e.vblock[r.a] == e.vblock[i] {
			return
		}
	}
	// The chain's candidates, nearest first.
	var roots [maxDisplaceChain + 1]uint32
	var disps [maxDisplaceChain + 1]uint64
	n := 0
	v, disp := r.a, uint64(0)
	for n < maxDisplaceChain && v < i {
		q := &e.recs[v]
		if q.bits != 64 || q.op != ir.OpAdd && (q.op != ir.OpAddScaled || q.imm != 1) {
			break
		}
		switch {
		// Operands precede their user, so the records exist (nrec is not
		// set yet when analyzeUses runs).
		case e.recs[q.b].op == ir.OpConst && e.recs[q.b].fl&rfSymbol == 0:
			v, disp = q.a, disp+e.recs[q.b].imm
		case q.op == ir.OpAdd && e.recs[q.a].op == ir.OpConst && e.recs[q.a].fl&rfSymbol == 0:
			v, disp = q.b, disp+e.recs[q.a].imm
		default:
			v = noValue
		}
		if v == noValue {
			break
		}
		roots[n], disps[n] = v, disp
		n++
	}
	// The deepest root the access can take: the frame's base for a
	// stack area, else a register.
	for j := n - 1; j >= -1; j-- {
		root, d := r.a, uint64(0)
		if j >= 0 {
			root, d = roots[j], disps[j]
		}
		if _, _, ok := e.stackRoot(r, root, d); ok {
			r.a, r.imm, r.fl = root, d, r.fl|rfDisplaced
			break
		}
		if j >= 0 && e.folder.memoryFold(r, d, false) {
			r.a, r.imm, r.fl = root, d, r.fl|rfDisplaced
			break
		}
	}
}

// stackRoot returns the base register and displacement of access r at
// root plus disp when root is an OpStackAddress whose area needs no
// run-time alignment and the access can encode the area's offset there.
func (e *baselineEngine) stackRoot(r *bRec, root uint32, disp uint64) (int8, uint64, bool) {
	if root >= uint32(len(e.recs)) {
		return 0, 0, false // a Var part's entry content
	}
	s := &e.recs[root]
	if s.op != ir.OpStackAddress || e.stack.align[s.imm] != 0 {
		return 0, 0, false
	}
	if e.options.Stack != abi.StackPlatform && e.options.Stack != abi.StackNoUse {
		return 0, 0, false
	}
	base, first := e.folder.slotBase(e)
	d := first + 8*uint64(e.stack.base[s.imm]) + disp
	if !e.folder.memoryFold(r, d, false) {
		return 0, 0, false
	}
	return base, d, true
}

// stackAddressUnused reports whether every reader of OpStackAddress record
// s is an access that addresses the frame's base in its place (stackRoot),
// so that s needs no register.
func (e *baselineEngine) stackAddressUnused(s uint32) bool {
	if e.folder == nil {
		return false
	}
	a := &e.alloc
	blk := &e.blocks[a.block]
	for p := a.vs[s].next; p != noValue; {
		if p < blk.first || p >= blk.end {
			return false // the terminator, a later block or live out
		}
		u := &e.recs[p]
		if u.fl&rfDisplaced == 0 || !displaceable(u.op) || u.a != s || isStoreRecord(u.op) && u.b == s {
			return false
		}
		if _, _, ok := e.stackRoot(u, s, u.imm); !ok {
			return false
		}
		p = a.nu[3*int(p-blk.first)]
	}
	return true
}

// lowerDisplacedMemory lowers access i (r), which displaceAddresses
// rewrote, as one pkMemory (or vector access) at its base plus its
// displacement. A load defines value def: i, or the extension that absorbs
// it (lowerExtendedLoad).
func (e *baselineEngine) lowerDisplacedMemory(i uint32, r *bRec, k int, def uint32) error {
	a := &e.alloc
	lock := uint64(0)
	base, disp, onStack := e.stackRoot(r, r.a, r.imm)
	if !onStack {
		base, disp = e.use(r.a, bankGP, &lock), r.imm
	}
	if onStack && i < e.stack.zeroEnd && isStoreRecord(r.op) {
		e.advance(r.a, a.nu[k])
		e.advance(r.b, a.nu[k+1])
		return nil
	}
	store := isStoreRecord(r.op)
	data := noReg
	if store {
		data = e.storeData(r, &lock)
	}
	e.advance(r.a, a.nu[k])
	if store {
		if r.b != r.a {
			e.advance(r.b, a.nu[k+1])
		}
	} else {
		bank := bankGP
		if r.fl&rfDefFP != 0 || e.fpLoad(i, r) {
			bank = bankFP
		}
		data = e.def(def, bank, 0)
	}
	if !store && def == i && e.reloadsStore(i, r, data, base, disp) {
		e.defined(def)
		return nil
	}
	e.putMemory(r, data, base, noReg, disp)
	if !store {
		e.defined(def)
	}
	return nil
}

// reloadsStore reports whether load i (r), about to be emitted as
// data from base plus disp, reads what the store emitted last wrote from
// the same register: the register already holds the value (a store, then
// a read of the local it just wrote). That holds only when the load
// follows the store straight on: nothing is emitted between them (no
// label, so no other path enters between, no call, barrier or spill, and
// the register is unchanged), and no record between them lies beyond
// address arithmetic or pure casts and copies (a fence can emit nothing
// yet still order the two accesses). The load is no faulting access (displaceAddresses
// skips those); the last access of a TermAccess block is refused all the
// same. For a word reload on optimized arm64, require an immediately
// preceding 64-to-32 narrowing into the stored register. This clears the
// upper half just as the load would, even for readers of all 64 bits.
func (e *baselineEngine) reloadsStore(i uint32, r *bRec, data, base int8, disp uint64) bool {
	a := &e.alloc
	blk := &e.blocks[a.block]
	store := ir.OpStore64
	if r.op == ir.OpLoad32 && r.bits == 32 && e.optimizeARM64() {
		store = ir.OpStore32
	} else if r.op != ir.OpLoad64 || r.bits != 64 {
		return false
	}
	if e.m.wide || blk.term == ir.TermAccess && i+1 == blk.end {
		return false
	}
	out := *a.out
	if len(out) == 0 || a.out == &a.main && len(out) <= a.reserve {
		return false
	}
	q := &out[len(out)-1]
	if q.k != pkMemory || q.sub != uint8(store) || q.w != r.bits || q.a != data || q.b != base || q.c != noReg || q.imm != disp {
		return false
	}
	for p := i; p > blk.first; {
		p--
		switch s := &e.recs[p]; s.op {
		case ir.OpConst, ir.OpStackAddress, ir.OpAdd:
		case ir.OpCastUnsigned, bOpCopy:
			if store != ir.OpStore32 {
				return false
			}
		case ir.OpStore32, ir.OpStore64:
			if s.op != store || s.fl&rfDisplaced == 0 || s.bits != r.bits {
				return false
			}
			if store == ir.OpStore64 {
				return true
			}
			if len(out) < 2 || a.out == &a.main && len(out) <= a.reserve+1 {
				return false
			}
			prev := &out[len(out)-2]
			return prev.k == pkOp && prev.sub == uint8(ir.OpCastUnsigned) && prev.a == data && prev.w == 32 && prev.d == 64
		default:
			return false
		}
	}
	return false
}

// storeData returns the register store r reads its data from: e.use's, or
// on arm64 register 31 (arm64ZR, XZR) for a zero the store folds
// (foldable).
func (e *baselineEngine) storeData(r *bRec, lock *uint64) int8 {
	if v := r.b; e.archID == archARM64 && e.isConst(v) && e.recs[v].fl&rfSymbol == 0 && e.foldable(r, 1, e.recs[v].imm) {
		return arm64ZR
	}
	bank := bankGP
	if r.fpu&(1<<1) != 0 || e.fpStoreValue(r, r.b) {
		bank = bankFP
	}
	return e.use(r.b, bank, lock)
}

// putMemory emits access r of data at base plus disp (noReg), or at
// base plus index scaled by disp (zero means unscaled).
func (e *baselineEngine) putMemory(r *bRec, data, base, index int8, disp uint64) {
	p := e.slot()
	switch r.op {
	case bOpVLoad:
		// LDR Q, [base, index] or [base, #disp] (memoryFold); the
		// displacement is the vector encoder's Disp (vectorInstruction).
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkVector, uint8(ir.OpVLoad), r.lane, data, base, index, disp
	case bOpVStore:
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkVector, uint8(ir.OpVStore), r.lane, base, data, index, disp
	default:
		p.k, p.sub, p.w, p.a, p.b, p.c, p.imm = pkMemory, uint8(r.op), r.bits, data, base, index, disp
		if !isStoreRecord(r.op) {
			p.d = e.loadSign()
		}
	}
	p.sz = uint8(e.arch.size(e, p))
}

// Declaration stores. Without Func.SkipDeadVarInitializers a Var part's
// constant initial value is stored to its home at the declaration
// (setVar), so the home never holds stale data. A part that nothing else
// gives a home (no eviction writes it back, no edge or reload reads it)
// needs none: declareHome emits the store through a placeholder slot, and
// finish (resolveDeclarationStores) points it at the home a later write or
// read assigned, or drops it with its constant when the part never got one.
// A leaf whose Vars all live in registers then builds no frame for them.

// bDeclStore in the d of a pkSpill marks a declaration store whose slot
// resolveDeclarationStores fixes.
const bDeclStore int8 = 1

// bDropped is the kind of a record resolveDeclarationStores removes.
const bDropped uint8 = 255

// declareHome stores the constant content of Var part p, just declared, to
// its home (writeBack), deferring the slot while the part has no home.
func (e *baselineEngine) declareHome(p int32) {
	a := &e.alloc
	v := a.varCur[p]
	if a.varHome[p] >= 0 || a.out != &a.main || e.checkpoints || e.m.wide || !e.isConst(v) ||
		e.recs[v].fl&rfSymbol != 0 || e.vars[e.partVar[p]].bits == 128 || !a.varDirty[p] {
		e.writeBack(p)
		return
	}
	if e.zeroData(v) {
		e.put(bPhys{k: pkSpill, a: arm64ZR, d: bDeclStore})
	} else {
		e.constant(e.m.transit, v)
		e.put(bPhys{k: pkSpill, a: e.m.transit, d: bDeclStore})
	}
	a.declStores = append(a.declStores, p)
	a.varDirty[p] = false
}

// resolveDeclarationStores gives each deferred declaration store of the
// body its part's home, or removes it and the constant before it, if any,
// when the part has none.
func (e *baselineEngine) resolveDeclarationStores() {
	a := &e.alloc
	if len(a.declStores) == 0 {
		return
	}
	body := a.main[a.reserve:]
	k, dropped := 0, false
	for i := range body {
		q := &body[i]
		if q.k != pkSpill || q.d != bDeclStore {
			continue
		}
		q.d = 0
		if home := a.varHome[a.declStores[k]]; home >= 0 {
			q.imm = uint64(home)
			q.sz = uint8(e.size(q))
		} else {
			q.k, dropped = bDropped, true
			if q.a == e.m.transit {
				// The constant the store reads (declareHome).
				body[i-1].k = bDropped
			}
		}
		k++
	}
	if !dropped {
		return
	}
	n := 0
	for i := range body {
		if body[i].k != bDropped {
			body[n] = body[i]
			n++
		}
	}
	a.main = a.main[:a.reserve+n]
}
