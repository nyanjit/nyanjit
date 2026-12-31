package compile

import (
	"cmp"
	"fmt"
	"math"
	"math/bits"
	"slices"

	"github.com/nyanjit/nyanjit/ir"
)

// bVal is a value's allocation state (16 bytes).
type bVal struct {
	next  uint32 // next use in the current block, farUse, or noValue
	slot  int32  // memory copy or home, or -1
	vpart int32  // the Var part this value was last Set to, or -1
	reg   int8
	fl    uint8
	_     [2]uint8
}

const (
	vfStored uint8 = 1 << iota // slot holds the value
	vfPool                     // slot is a block-local spill slot
	vfHome                     // slot is the value's permanent cross-block home
	vfFPUse                    // the value's next use reads it in the FP bank
	vfEntry                    // scratch mark: listed in an entry state
)

// bEntry is one element of a block's entry state: where a label parameter,
// a live-in value, or a cached Var part is when control enters the block.
type bEntry struct {
	id   uint32 // parameter index, value ID or Var part
	loc  int16  // register, or bSlotLoc+slot
	kind uint8
	// stored promises that a live-in value's home is also valid: the first
	// edge had written it, and every later edge writes it if needed.
	stored bool
}

const (
	eParam uint8 = iota
	eValue
	ePart
)

// Move locations: registers 0-63, slots from bSlotLoc; a constant source is
// bConstLoc with the constant's record.
const (
	bSlotLoc  = 64
	bConstLoc = -1
)

type bMove struct {
	dst, src int16
	value    uint32 // constant source record
	bank     uint8
	fl       uint8 // mvConv, mvCall
}

type baselineAllocState struct {
	vs      []bVal
	vstamp  []uint32
	stamp   uint32
	xid     []int32
	cross   []uint32
	words   int
	liveIn  []uint64
	gen     []uint64
	kill    []uint64
	liveOut []uint64
	nu      []uint32 // three per record of the current block
	castOK  []uint8  // markLowCasts: per record of the block starting at castFor
	// lowVar, when not empty, is markLowVars' result: per Var, whether it
	// is read only through its low 32 bits.
	lowVar  []bool
	castFor uint32
	// reads, for the block starting at readsFor, is blockReads' count of
	// each record's reads, at most 2.
	reads    []uint8
	readsFor uint32
	argNu    []uint32 // parallel to engine args

	rpo, order, predStart, preds, children, cursor, depth, stack []int32
	predStack                                                    []int32 // predicate callbacks may build dominators using stack
	// dominators means the blocks' idom, pre and post are computed.
	dominators bool
	crossUses  []uint64

	// folded is an OpAdd of the current block that the next record, a load
	// or store, absorbs (foldsIntoNext), or noValue.
	folded uint32
	// shifted also holds the deferred sign extension for lowerSignedIndex.
	// Otherwise it is an OpShiftLeft of the current block that a later
	// operation absorbs (shiftFoldsIntoUse), or noValue.
	shifted uint32
	// selectOnly is the block's flag source when it is an OpCompare whose
	// only reader is an OpSelect's condition (noteCompare): when the select
	// reads the flags, the compare's value is dead (dropCompareSet).
	selectOnly uint32
	// extended is a narrow load of the current block that the next record,
	// an OpSignExtend, absorbs (loadExtendsIntoNext), or noValue.
	extended uint32
	// signLoad tells the architecture's lowering that the narrow load it
	// lowers sign-extends (lowerExtendedLoad).
	signLoad bool

	regVal [64]uint32
	free   uint64 // free allocatable registers
	used   uint64 // registers written
	pinned uint64

	// Var parts.
	pinReg   []int8
	varHome  []int32
	varCur   []uint32
	varDirty []bool
	occupant []uint32
	pstamp   []uint32
	endCur   []uint32
	weight   []uint32
	fpVotes  []int32
	// partIn holds live-in Var parts, pwords words per block. With pwords
	// zero every part counts as live. resetPartLiveness reserves an equally
	// sized scratch mask after the live words in the same allocation.
	pwords      int
	partIn      []uint64
	partExposed []int32 // partLiveness's (block, part) pairs
	// deadSets marks the current block's Sets of pinned parts that nothing
	// reads, by record from the block's first (deadPinnedSets); partSeen is
	// its scan's state.
	deadSets, partSeen []uint64
	touched            []int32
	cached             []int32 // parts cached at block entry
	pinGP              []int8  // pinOrder's buffers
	pinAround          bool    // calls store and reload the pinned registers they clobber (coldCalls)
	pinFP              []int8
	// consts are the constants read inside loops, in the FP bank or, where
	// a constant takes more than one instruction to build, the general one,
	// by value and bank (at most maxPinConsts). pinVars tags each counted
	// OpConst record's x with 1 + its index.
	consts    []bConst
	intPins   bool                   // a general constant is pinned
	pinKeys   []uint64               // pinVars's candidates
	constHash [2 * maxPinConsts]int8 // 1 + consts index by imm, open addressing
	// vpins are the 128-bit constants that vector records build inside
	// loops (at most maxPinVectors), by value. pinVars tags each counted
	// bOpVConst or constant bOpVSplat record's x with 1 + its index.
	vpins []bVectorPin
	// vpinned has the bits of the pinned entries of vpins, and vvalid those
	// whose registers hold their constants at this point of the code.
	// placeVectorReloads fills vin, vstart and vend (per block) in vbuf.
	vpinned, vvalid   uint16
	vbuf              []uint16
	vin, vstart, vend []uint16
	vedge             []uint16 // per block, a branch's reloads on its edge to to, then to other
	vprop, vpropStart []int32  // placeVectorReloads's successor lists
	vpred, vpredStart []int32  // and predecessor lists
	vonEdge           []uint16 // and the reloads on each predecessor's edge
	// lparts lists the first 64 non-immutable Var parts, vector parts
	// first: lbit holds, per part, its bit among them or 0, and lread and
	// lset, per block, those its Gets read and its Sets write (pinVars).
	// Once lloops is set (findLoops), loopHead holds, per block, the header
	// of the innermost loop containing it or -1, and per header loopReads
	// and loopSets the parts of lparts its loop reads and writes, and
	// loopCalls whether a block of the loop calls.
	lparts                     []int32
	lbit, lread, lset          []uint64
	loopReads, loopSets        []uint64
	lloops                     bool
	loopHead, loopEnd, loopTop []int32
	loopCalls                  []bool
	loopMark, loopWork         []int32 // findLoops's natural-loop flood
	loopStamp                  int32
	// blockDemand's backward walk: per record, the stamp of the walk that
	// saw a later read.
	demandMark  []uint32
	demandStamp uint32
	// Loop pins (loopPins): pinSet holds, per block, the index in swaps of
	// its innermost loop's swaps, or -1; nswaps counts the sets in use.
	// Swaps come only with span sharing, whose liveness (partLiveness)
	// covers every part, pinned ones too.
	pinSet     []int32
	pinEnd     []int32
	swaps      [][]pinSwap
	nswaps     int
	swapRegs   []int8    // the registers loopPins may give
	swapOwners [][]int32 // per register of swapRegs, its function-wide parts
	// loopPins's scratch, kept across functions.
	lpCross, lpWeight          []uint32
	lpSeen, lpTouched, lpCands []int32
	lpHeads                    []int32
	lpWrote                    []bool
	lpFree                     []pinSlot
	lpOrder                    []uint64 // loopHeavyParts's candidates
	// carried holds, per part, its loadCarried bonus, and carriedDeps
	// loadCarried's masks per record.
	carried     []uint32
	carriedDeps []carriedDep
	// carriedBit holds, per part, its bit among loadCarried's nodes or 0,
	// carriedEnds its scratch, and loopSet, per part, whether a loop
	// block sets it (pinVars).
	carriedBit  []uint64
	carriedEnds []int32
	loopSet     []uint64
	// spanLo and spanHi bound, per Var part, the blocks it is live in or
	// set by. pinOcc holds, per pinned register in pinVars's order, the
	// blocks its parts span, then per bank the blocks where every register
	// is taken (pinPart).
	spanLo, spanHi []int32
	shareEntry     bool // dead initializers excluded from pin spans
	pinOcc         []uint64
	pinBW          int      // words per pinOcc row
	pinFullOK      [2]bool  // per bank, whether pinOcc's full row is kept
	spanSeen       []uint64 // partSpans's buffer

	paramVal []uint32 // current block's OpLabelParam values

	// declStores are the Var parts whose declaration stores wait for a
	// home (declareHome), in the order of their pkSpill records in main.
	declStores []int32

	// spans, spliced and declSpliced place the blocks' code in layout
	// order when they were allocated in another (allocate).
	spans       []bSpan
	spliced     []bPhys
	declSpliced []int32
	last        int32
	lastAlloc   int32
	reordered   bool
	backEdge    bool // a reachable block has a successor at or before it (analyzeUses)
	// readyMark and readyGen mark the blocks a readyBlock search has tried,
	// with the depth remaining plus one, in the low 9 bits.
	readyMark []uint32
	readyGen  uint32

	states   []bEntry
	moves    []bMove
	nslots   int32
	pool     []int32
	poolFree []int32
	// vpool and vpoolFree are the 16-byte pool slot pairs of vectors, by
	// their first slot (vectorPoolSlot).
	vpool, vpoolFree []int32

	block    int32
	next     int32 // next reachable block in layout, or -1
	labels   int32
	epilogue int32
	returns  int32 // returns that jump to the epilogue
	fallRet  bool  // the last block returns into the epilogue
	out      *[]bPhys
	inlined  []bPhys // finish's copy with each return's own epilogue
	main     []bPhys
	reserve  int // records reserved for the prologue at the start of main
	stubs    []bPhys
	callers  uint64 // registers clobbered by calls
	hasCall  bool
	flags    bool
	nrec     uint32

	// fcmp is the last OpFCompare lowered in block fcmpBlock; its code ends
	// at main[fcmpAt].
	fcmp, fcmpBlock, fcmpAt int32

	// tails are the tail-call epilogues, by 386 argument words (§9).
	tails []bTailEpilogue
	// cmp is the last OpCompare lowered in block cmpBlock, by a target
	// whose code leaves flags deciding cmpCond, or on arm64 the last OpAnd,
	// whose ANDS would; its code ends at main[cmpAt].
	cmp, cmpBlock, cmpAt int32
	cmpCond              ir.BranchCondition
}

// bConst is a constant that operations read inside loops: its value, its
// weight from those uses, a record that defines it, the bank the uses read
// it in, and the register pinVars pinned it to.
type bConst struct {
	imm    uint64
	weight uint32
	rec    uint32
	bits   uint8
	bank   uint8
	reg    int8
}

// maxPinConsts bounds the constants pinVars considers; the registers run
// out first.
const maxPinConsts = 32

// bVectorPin is a 128-bit constant that vector records build inside loops:
// its bits, its weight from those records, its literal (a vconsts index)
// and the register pinVectors pinned it to.
type bVectorPin struct {
	lo, hi uint64
	weight uint64
	lit    uint32
	reg    int8
}

// maxPinVectors bounds the vector constants pinVars considers.
const maxPinVectors = 16

// pseudo returns the value ID of Var part p's entry content.
func (a *baselineAllocState) pseudo(p int32) uint32 { return a.nrec + uint32(p) }

// slot appends a zeroed record to the current stream and returns it. Writing
// fields in place avoids copying a stack temporary, which stalls store
// forwarding on arm64.
func (e *baselineEngine) slot() *bPhys {
	out := e.alloc.out
	n := len(*out)
	if n == cap(*out) {
		*out = append(*out, bPhys{})
	} else {
		// Reslicing the same expression writes only the length, so the
		// common path needs no write barrier.
		*out = (*out)[:n+1]
		(*out)[n] = bPhys{}
	}
	return &(*out)[n]
}

func (e *baselineEngine) put(p bPhys) {
	if allocationCheckEnabled {
		e.recordAllocationContract(p)
	}
	// Field by field: copying the temporary whole would load words its
	// byte stores have not yet retired, which stalls store forwarding.
	q := e.slot()
	q.imm, q.k, q.sub, q.w = p.imm, p.k, p.sub, p.w
	q.a, q.b, q.c, q.d, q.sz = p.a, p.b, p.c, p.d, p.sz
	if p.sz == 0 && p.k != pkLabel {
		q.sz = uint8(e.size(q))
	}
}

// size is e.arch.size, called directly for the common targets.
func (e *baselineEngine) size(p *bPhys) int {
	switch e.archID {
	case archARM64:
		return arm64BaselineArch{}.size(e, p)
	case archAMD64:
		return amd64BaselineArch{}.size(e, p)
	}
	return e.arch.size(e, p)
}

func (e *baselineEngine) newLabel() int32 {
	l := e.alloc.labels
	e.alloc.labels++
	return l
}

// allocate runs the allocation pass over every reachable block.
func (e *baselineEngine) allocate() error {
	if allocationCheckEnabled {
		e.resetAllocationContracts()
	}
	a := &e.alloc
	nrec := uint32(len(e.recs))
	parts := len(e.partVar)
	a.nrec = nrec
	nv := int(nrec) + parts
	if cap(a.vs) < nv {
		a.vs = make([]bVal, nv, nv+nv/4)
		a.vstamp = make([]uint32, nv, nv+nv/4)
		a.stamp = 0
	}
	a.vs, a.vstamp = a.vs[:nv], a.vstamp[:nv]
	if a.stamp > 1<<31 {
		clear(a.vstamp[:cap(a.vstamp)])
		a.stamp = 0
	}
	for i := range a.vs {
		a.vs[i] = bVal{slot: -1, vpart: -1, reg: noReg}
	}
	a.argNu = growUint32(a.argNu, len(e.args))
	a.pinReg = growInt8(a.pinReg, parts)
	a.varHome = growInt32(a.varHome, parts)
	a.varCur = growUint32(a.varCur, parts)
	a.endCur = growUint32(a.endCur, parts)
	a.occupant = growUint32(a.occupant, parts)
	a.pstamp = growUint32(a.pstamp, parts)
	a.weight = growUint32(a.weight, parts)
	a.fpVotes = growInt32(a.fpVotes, parts)
	if cap(a.varDirty) < parts {
		a.varDirty = make([]bool, parts)
	}
	a.varDirty = a.varDirty[:parts]
	for p := 0; p < parts; p++ {
		a.pinReg[p], a.varHome[p], a.varCur[p], a.occupant[p], a.pstamp[p], a.weight[p], a.fpVotes[p] = noReg, -1, noValue, noValue, 0, 0, 0
		a.varDirty[p] = false
	}
	a.states = a.states[:0]
	a.nslots, a.pool, a.vpool = e.stack.slots, a.pool[:0], a.vpool[:0]
	a.used, a.pinned, a.callers = 0, 0, 0
	if e.stack.slots != 0 && !e.skipAreaZero {
		a.used = regBit(e.m.transit) // the prologue zeroes the stack areas through it
	}
	if e.checkpoints {
		// Every callee-saved register of the C convention is saved and
		// restored (checkpoint.go).
		e.m.saved |= checkpointSaved(e.target.architecture)
		a.used |= e.m.saved
	}
	a.hasCall, a.flags = false, false
	a.main, a.stubs, a.declStores = a.main[:0], a.stubs[:0], a.declStores[:0]
	// The prologue goes in front of the body without moving it: finish
	// writes it at the end of this reserve.
	a.reserve = 1 + bits.OnesCount64(e.m.saved) + e.stack.zeroRecords(e) + e.regionEntry()
	if splitManaged(&e.options) {
		// The entry's label and the stack check of the split prologue.
		a.reserve += 2
	}
	for range a.reserve {
		a.main = append(a.main, bPhys{})
	}
	a.labels = int32(len(e.blocks))
	a.epilogue = e.newLabel()
	a.returns, a.fallRet = 0, false
	a.tails = a.tails[:0]
	a.fcmp, a.fcmpBlock = -1, -1
	a.cmp, a.cmpBlock = -1, -1
	a.lowVar = a.lowVar[:0]
	if !e.options.Harden && (e.archID == archARM64 || e.archID == archAMD64) && !e.entryExtended() && e.narrowParam() {
		e.markLowVars()
	}
	e.pinVars()
	a.out = &a.main
	// Layout order is segment order; unreachable blocks are dropped. The
	// blocks are allocated in layout order, except that a block no edge has
	// reached yet waits for a predecessor to be allocated first (readyBlock),
	// so that it starts from an edge's state instead of the all-homes default.
	last := int32(-1)
	for b := range e.blocks {
		e.blocks[b].done = false
		if e.blocks[b].reach {
			last = int32(b)
		}
	}
	a.last, a.lastAlloc, a.reordered = last, -1, false
	a.spans = growSpans(a.spans, len(e.blocks))
	a.readyMark, a.readyGen = growUint32(a.readyMark, len(e.blocks)), 0
	clear(a.readyMark)
	for b := int32(0); b <= last; b++ {
		if !e.blocks[b].reach || e.blocks[b].done {
			continue
		}
		if !e.blocks[b].fixed && (b != 0 || e.entryLoops()) {
			if err := e.readyBlock(b, int(e.options.LateBlockSearchDepth), true); err != nil {
				return err
			}
			if e.blocks[b].done {
				continue
			}
		}
		if err := e.allocateBlock(b); err != nil {
			return err
		}
	}
	if e.f.PreferSelectReturns && len(e.blocks) == 3 && e.optimizeARM64() {
		e.arm64SelectReturn()
	}
	if a.reordered {
		return e.spliceBlocks()
	}
	return nil
}

// bSpan is the part of main and declStores that one block's allocation
// appended.
type bSpan struct{ start, end, dstart, dend int32 }

func growSpans(s []bSpan, n int) []bSpan {
	if cap(s) < n {
		return make([]bSpan, n, n+n/4)
	}
	return s[:n]
}

// readyBlock allocates the predecessors of block u, which no edge has
// reached, that an edge has: each one's edge to u then fixes u's entry state
// from the registers the predecessor ends with. A predecessor that no edge
// has reached either is tried first, up to depth blocks back. It returns
// when u is fixed or no predecessor can be allocated yet. A search from one
// block (top) tries each block once for each depth it is reached with, so a
// function whose unreached blocks form a lattice costs the search depth times
// its edges, not a power of the depth.
func (e *baselineEngine) readyBlock(u int32, depth int, top bool) error {
	a := &e.alloc
	if top {
		a.readyGen++
		if a.readyGen<<9 == 0 {
			clear(a.readyMark)
			a.readyGen = 1
		}
	}
	if m := a.readyMark[u]; m>>9 == a.readyGen && int(m&511) > depth {
		return nil
	}
	a.readyMark[u] = a.readyGen<<9 | uint32(depth+1)
	for _, q := range a.preds[a.predStart[u]:a.predStart[u+1]] {
		qb := &e.blocks[q]
		if q == u || !qb.reach || qb.done {
			continue
		}
		if !qb.fixed {
			if depth == 0 {
				continue
			}
			if err := e.readyBlock(q, depth-1, false); err != nil {
				return err
			}
		}
		if qb.fixed && !qb.done {
			if err := e.allocateBlock(q); err != nil {
				return err
			}
		}
		if e.blocks[u].fixed {
			return nil
		}
	}
	return nil
}

// allocateBlock allocates block b and records the code it appended.
func (e *baselineEngine) allocateBlock(b int32) error {
	a := &e.alloc
	a.next = -1
	for n := b + 1; n <= a.last; n++ {
		if e.blocks[n].reach {
			a.next = n
			break
		}
	}
	if a.lastAlloc > b {
		a.reordered = true
	}
	a.lastAlloc = b
	e.blocks[b].done = true
	s := bSpan{start: int32(len(a.main)), dstart: int32(len(a.declStores))}
	err := e.allocBlock(b)
	s.end, s.dend = int32(len(a.main)), int32(len(a.declStores))
	a.spans[b] = s
	return err
}

// spliceBlocks puts the code of the blocks, allocated out of layout order,
// in layout order.
func (e *baselineEngine) spliceBlocks() error {
	a := &e.alloc
	out := append(a.spliced[:0], a.main[:a.reserve]...)
	decls := a.declSpliced[:0]
	for b := range e.blocks {
		if !e.blocks[b].reach {
			continue
		}
		s := a.spans[b]
		out = append(out, a.main[s.start:s.end]...)
		decls = append(decls, a.declStores[s.dstart:s.dend]...)
	}
	if len(out) != len(a.main) || len(decls) != len(a.declStores) {
		return fmt.Errorf("baseline: %d of %d records placed in block order: %w", len(out), len(a.main), ErrBackendLimit)
	}
	a.spliced, a.main = a.main, out
	a.declSpliced, a.declStores = a.declStores, decls
	return nil
}

func growInt8(s []int8, n int) []int8 {
	if cap(s) < n {
		return make([]int8, n, n+n/4)
	}
	return s[:n]
}

// voteGetUses counts each Var Get that r reads toward the bank r reads it
// in: for the FP bank when bit k of r.fpu is set, against it otherwise. A
// store's value and, in pinVars, a load's result vote neither way where
// memory accesses take FP registers (fpMemoryAccess).
func (e *baselineEngine) voteGetUses(r *bRec) {
	ops := [3]uint32{r.a, r.b, r.c}
	for k := range int(baselineShapes[r.op].operands) {
		g := &e.recs[ops[k]]
		if g.op != ir.OpGet || e.vars[g.x].immutable {
			continue
		}
		p := e.vars[g.x].part + int32(g.imm)
		switch {
		case r.fpu&(1<<k) != 0:
			e.alloc.fpVotes[p]++
		case k == 1 && e.fpMemoryAccess(r):
			// A store takes its value from either bank.
		default:
			e.alloc.fpVotes[p]--
		}
	}
}

// pinVars weighs Var parts by their accesses, scaled by loop depth, and pins
// the heaviest to callee-saved registers. In a function that calls, a few
// of them stay free for values live across a call.
func (e *baselineEngine) pinVars() {
	a := &e.alloc
	a.pwords = 0
	a.shareEntry = false
	a.consts, a.intPins = a.consts[:0], false
	// Constants read in the FP bank inside loops compete with the Vars for
	// pinned registers, which the entry block loads once (pinConsts).
	consts := e.archID == archARM64 && e.fpArith && !e.options.Harden && !e.m.wide
	// So do the general constants that take more than one instruction to
	// build, except where calls store and reload the pinned registers.
	intConsts := e.archID == archARM64 && e.wideConsts && !e.options.Harden && !e.m.wide
	cold, coldKnown := false, false
	if intConsts && e.hasCall {
		cold, coldKnown = e.coldCalls(), true
		intConsts = !cold
	}
	// So do vector constants, which the engines with a literal pool load
	// once and reload after calls (pinVectors).
	a.vpins, a.vpinned = a.vpins[:0], 0
	vectors := e.vectorConsts && (e.archID == archARM64 || e.archID == archAMD64)
	a.lparts, a.lloops = a.lparts[:0], false
	a.nswaps = 0
	if len(e.partVar) == 0 && !consts && !intConsts && !vectors || e.hasGoCall || e.checkpointOps {
		// A checkpointing function pins nothing: a resumed return finds
		// every register clobbered (checkpoint.go).
		return
	}
	// Vector parts stay out of caller-saved registers at call joins only
	// outside the loops that read them, and parts a loop reads enter it in
	// registers (fixState).
	if len(e.partVar) != 0 {
		a.lbit = growUint64(a.lbit, len(e.partVar))
		for p := range e.partVar {
			a.lbit[p] = 0
		}
		for _, vector := range [2]bool{true, false} {
			// In a function that calls, loopHeavyParts picks the scalar
			// parts by loop weight: there only the pins survive the
			// calls, and innerDiscount counts on the parts a loop reads
			// having bits. Elsewhere nothing was measured.
			if !vector && e.hasCall && e.loopHeavyParts() {
				break
			}
			for p := range e.partVar {
				if v := &e.vars[e.partVar[p]]; (v.bits == 128) == vector && !v.immutable && len(a.lparts) < 64 {
					a.lbit[p] = 1 << len(a.lparts)
					a.lparts = append(a.lparts, int32(p))
				}
			}
		}
		if len(a.lparts) != 0 {
			a.lread = growUint64(a.lread, len(e.blocks))
			a.lset = growUint64(a.lset, len(e.blocks))
			clear(a.lread)
			clear(a.lset)
		}
	}
	if consts || intConsts {
		a.constHash = [2 * maxPinConsts]int8{}
	}
	// Without parts only the constants inside loops count.
	noParts := len(e.partVar) == 0
	// Part liveness (partLiveness) matters only where edges carry parts.
	live := len(a.rpo) > 1 && !noParts
	var defs []uint64
	if live {
		defs = a.resetPartLiveness(len(e.blocks), (len(e.partVar)+63)/64)
	}
	architecture := targetArchitecture(e.options)
	// Where enabled, a part's bank follows its uses too: each Get votes for
	// the bank its consumer reads, and a constant initial value is neutral.
	// Otherwise only the sources of Sets vote, so a Var set from a constant
	// and read by FP operations stays in a general register. Without FP
	// operations nothing votes for the FP bank, and the rules agree.
	dispatch := false
	byUse := e.fpArith && !e.m.wide && (architecture == "arm64" || architecture == "amd64" || architecture == "loong64")
	a.loopSet = growUint64(a.loopSet, (len(e.partVar)+63)/64)
	clear(a.loopSet)
	for b := range e.blocks {
		blk := &e.blocks[b]
		if !blk.reach || noParts && blk.depth == 0 {
			continue
		}
		w := uint32(1) << (3 * min(uint32(blk.depth), 5))
		partWeight := w
		if blk.wideDispatch() && blk.depth != 0 && e.optimizeARM64() {
			dispatch = true
			// The dispatch runs on every iteration. Its mutually exclusive
			// case paths can have much greater layout depth than the switch.
			// Weigh the dispatch by the sum of its distinct successors.
			var total uint32
			for _, t := range e.cases[blk.succStart:][:blk.nSucc] {
				total += 1 << (3 * min(uint32(e.blocks[t].depth), 5))
				if total >= 128<<15 {
					total = 128 << 15
					break
				}
			}
			partWeight = max(w, total)
		}
		for i := blk.first; i < blk.end; i++ {
			r := &e.recs[i]
			// Fixed atomic temporaries cannot hold a Var across an expansion.
			if (architecture == "riscv64" || architecture == "loong64" || architecture == "ebpf") && isAtomic(r.op) {
				for _, reg := range atomicFixedRegisters(architecture, r.op, r.bits) {
					e.m.pinAvoid |= regBit(int8(reg))
				}
			}
			if r.op != ir.OpGet && r.op != ir.OpSet {
				if byUse {
					e.voteGetUses(r)
				}
				if (consts && r.fpu != 0 || intConsts) && w >= 8 {
					e.countConsts(r, w, consts, intConsts)
				}
				if vectors && blk.depth != 0 && (r.op == bOpVConst || r.op == bOpVSplat) {
					e.countVector(r, e.vectorWeight(int32(b)))
				}
				continue
			}
			v := &e.vars[r.x]
			if v.immutable {
				continue
			}
			p := v.part + int32(r.imm)
			a.weight[p] += min(partWeight, ^uint32(0)-a.weight[p])
			if r.op == ir.OpSet && blk.depth != 0 {
				a.loopSet[p>>6] |= 1 << (p & 63)
			}
			if len(a.lparts) != 0 {
				if r.op == ir.OpGet {
					a.lread[b] |= a.lbit[p]
				} else {
					a.lset[b] |= a.lbit[p]
				}
			}
			if live {
				a.markPart(defs, int32(b), p, r.op == ir.OpSet)
			}
			if r.op == ir.OpSet {
				if src := &e.recs[r.a]; src.fl&rfDefFP != 0 {
					a.fpVotes[p]++
				} else if !byUse || src.op != ir.OpConst && !e.fpMemoryAccess(src) {
					a.fpVotes[p]--
				}
			}
		}
	}
	// Like loopHeavyParts, only in a function that calls, where nested
	// copy loops took the pins from the loop around them (zstd).
	if e.hasCall && live && len(a.lparts) != 0 {
		e.innerDiscount()
	}
	// Candidates by weight, heaviest first, ties in ID order: part p has ID
	// p and constant k ID parts+k. Each key is the inverted weight above
	// the ID.
	parts := len(e.partVar)
	keys := a.pinKeys[:0]
	for p := range parts {
		// No register keeps a vector across calls, so a vector part lives
		// in its home and in block-local registers.
		if w := a.weight[p]; w >= 8 && e.vars[e.partVar[p]].bits != 128 {
			keys = append(keys, uint64(^w)<<32|uint64(p))
		}
	}
	for k := range a.consts {
		if w := a.consts[k].weight; w >= 8 {
			keys = append(keys, uint64(^w)<<32|uint64(parts+k))
		}
	}
	slices.Sort(keys)
	a.pinKeys = keys
	gp, fp := 0, 0
	reserve := 0
	pinGP, pinFP := e.m.calleeSavedGP, e.m.calleeSavedFP
	a.pinAround = false
	if e.hasCall {
		reserve = 3
		if !coldKnown {
			cold = e.coldCalls()
		}
		if cold {
			// As without calls, but no argument register: the calls' own
			// moves fill them.
			a.pinGP = e.pinOrder(bankGP, e.m.calleeSavedGP, a.pinGP)
			a.pinGP = slices.DeleteFunc(a.pinGP, func(r int8) bool { return slices.Contains(e.m.params, r) })
			pinGP, a.pinAround = a.pinGP, true
		} else if e.archID == archARM64 {
			// Vars take all but one of arm64's callee-saved registers;
			// values live across a call take the rest, then memory.
			reserve = 1
		}
	} else if !e.m.wide {
		a.pinGP = e.pinOrder(bankGP, e.m.calleeSavedGP, a.pinGP)
		a.pinFP = e.pinOrder(bankFP, e.m.calleeSavedFP, a.pinFP)
		pinGP, pinFP = a.pinGP, a.pinFP
	}
	// Where the candidates outnumber the registers, parts whose blocks do
	// not overlap share one (pinPart).
	share := live && pinShortage(keys, parts, a.fpVotes, a.consts, len(pinGP)-reserve, len(pinFP)-reserve)
	var blocks []uint64
	if share {
		e.partLiveness(defs)
		// There, in a function that calls, a part on a load-carried
		// recurrence weighs more than its accesses (loadCarried, which
		// reads part liveness). Without calls the caller-saved registers
		// carry unpinned parts between blocks too, and the choice
		// measured no difference (nyancc's carried_state.c).
		if e.hasCall && e.loadCarried(keys) {
			for i, key := range keys {
				if p := uint32(key); int(p) < parts && a.carried[p] != 0 {
					a.weight[p] += min(a.carried[p], ^uint32(0)-a.weight[p])
					keys[i] = uint64(^a.weight[p])<<32 | uint64(p)
				}
			}
			slices.Sort(keys)
		}
		if e.skipInit && e.optimizeARM64() && e.hasCall && !e.entryLoops() {
			// deadPinnedSets omits every entry Set of a pinned scalar
			// that is dead on exit. Ignore those definitions when
			// bounding pin spans, after liveness has consumed them.
			a.shareEntry = true
			pw := a.pwords
			kill := defs[:pw]
			var buf [2]int32
			succ := e.successors(0, &buf)
			for w, word := range kill {
				if word == 0 {
					continue
				}
				for _, t := range succ {
					word &^= a.partIn[int(t)*pw+w]
				}
				for m := word; m != 0; m &= m - 1 {
					p := w*64 + bits.TrailingZeros64(m)
					if e.vars[e.partVar[p]].bits <= 64 {
						kill[w] &^= 1 << (p % 64)
					}
				}
			}
		}
		e.partSpans(defs)
		bw := (len(e.blocks) + 63) / 64
		a.pinBW, a.pinFullOK = bw, [2]bool{}
		a.pinOcc = growUint64(a.pinOcc, (len(pinGP)+len(pinFP)+2)*bw)
		clear(a.pinOcc)
		// Bound the transpose to 2 MiB of temporary storage. Larger
		// functions use the usual contiguous spans.
		if dispatch && a.shareEntry && !a.pinAround && parts <= (1<<18)/bw {
			blocks = e.pinBlockSets(defs)
		}
	}
	for _, key := range keys {
		p := int32(uint32(key))
		if int(p) >= parts && a.consts[int(p)-parts].bank == bankGP {
			continue
		}
		if int(p) >= parts {
			// The pinned register must not receive an FP argument.
			for fp < len(pinFP)-reserve && e.floatEntry.floats != 0 && slices.Contains(e.floatEntry.params, pinFP[fp]) {
				if share {
					e.pinWhole(len(pinGP) + fp)
				}
				fp++
			}
			if fp < len(pinFP)-reserve {
				c := &a.consts[int(p)-parts]
				c.reg = pinFP[fp]
				a.pinned |= regBit(c.reg)
				if share {
					e.pinWhole(len(pinGP) + fp)
				}
				fp++
			}
			continue
		}
		if a.fpVotes[p] > 0 {
			e.pinPart(p, pinFP, &fp, len(pinFP)-reserve, share, bankFP, len(pinGP))
		} else if blocks != nil {
			e.pinSparsePart(p, pinGP[:len(pinGP)-reserve], blocks)
		} else {
			e.pinPart(p, pinGP, &gp, len(pinGP)-reserve, share, bankGP, 0)
		}
		if r := a.pinReg[p]; r >= 0 {
			a.pinned |= regBit(r)
		}
	}
	// General constants take the registers the parts leave, those reserved
	// for values live across a call too. With calls, which those values
	// take the registers for, a constant must weigh more than the calls
	// (callCost).
	cost := ^uint64(0)
	for _, key := range keys {
		p := int(uint32(key))
		if p < parts || a.consts[p-parts].bank != bankGP {
			continue
		}
		c := &a.consts[p-parts]
		if e.hasCall {
			if cost == ^uint64(0) {
				cost = e.callCost()
			}
			if uint64(c.weight) <= cost {
				continue
			}
		}
		e.pinIntConst(c, pinGP, &gp, len(pinGP), share, blocks != nil)
	}
	if share {
		// Without a shortage every part a loop weighs is pinned already.
		e.loopPins(pinGP, len(pinGP)-reserve)
	}
	if len(a.vpins) != 0 && !e.fault.any {
		e.pinVectors()
	}
	if live {
		if !share {
			e.partLiveness(defs)
		}
		e.partFirstReads()
	}
}

// pinShortage reports whether the Var parts and constants among keys that
// pinVars would place in a bank outnumber its gp or fp registers.
func pinShortage(keys []uint64, parts int, fpVotes []int32, consts []bConst, gp, fp int) bool {
	for _, key := range keys {
		p := int(uint32(key))
		switch {
		case p >= parts && consts[p-parts].bank == bankGP:
			// General constants take only the registers the parts leave.
		case p >= parts || fpVotes[p] > 0:
			fp--
		default:
			gp--
		}
	}
	return gp < 0 || fp < 0
}

// loopHeavyParts fills the rest of lparts, after the vector parts, with
// the scalar parts loops access most, by block weight, then the others in
// ID order, and reports whether it did. It does so only where the scalar
// candidates outnumber the free bits: by ID alone, the parts of code
// inlined late, such as a nested copy loop's cursors, would get none, and
// so would not enter their loops in registers (fixState).
func (e *baselineEngine) loopHeavyParts() bool {
	a := &e.alloc
	scalars := 0
	for p := range e.partVar {
		if v := &e.vars[e.partVar[p]]; v.bits != 128 && !v.immutable {
			scalars++
		}
	}
	if len(a.lparts)+scalars <= 64 {
		return false
	}
	lw := growUint32(a.lpWeight, len(e.partVar))
	a.lpWeight = lw
	clear(lw)
	for b := range e.blocks {
		blk := &e.blocks[b]
		if !blk.reach || blk.depth == 0 {
			continue
		}
		w := uint32(1) << (3 * min(uint32(blk.depth), 5))
		for i := blk.first; i < blk.end; i++ {
			if r := &e.recs[i]; r.op == ir.OpGet || r.op == ir.OpSet {
				if v := &e.vars[r.x]; v.bits != 128 && !v.immutable {
					p := v.part + int32(r.imm)
					lw[p] += min(w, ^uint32(0)-lw[p])
				}
			}
		}
	}
	order := a.lpOrder[:0]
	for p := range e.partVar {
		if lw[p] != 0 {
			order = append(order, uint64(^lw[p])<<32|uint64(p))
		}
	}
	slices.Sort(order)
	a.lpOrder = order
	for _, key := range order {
		if len(a.lparts) == 64 {
			break
		}
		p := int32(uint32(key))
		a.lbit[p] = 1 << len(a.lparts)
		a.lparts = append(a.lparts, p)
	}
	for p := range e.partVar {
		if v := &e.vars[e.partVar[p]]; v.bits != 128 && !v.immutable && a.lbit[p] == 0 && len(a.lparts) < 64 {
			a.lbit[p] = 1 << len(a.lparts)
			a.lparts = append(a.lparts, int32(p))
		}
	}
	return true
}

// innerDiscount weighs the accesses inside an innermost loop without calls,
// nested in another loop, at the enclosing loop's level, once the loop
// reads no more parts than the caller-saved registers can hold: there an
// unpinned part enters the loop in a register (fixState) and leaves it
// once, and a pin saves those moves, not each access. Otherwise a nested
// copy loop's cursors, counted eight times per level, outweigh the parts
// of the loop around it, such as a decoder's states (zstd's
// ZSTD_decompressSequences_body).
func (e *baselineEngine) innerDiscount() {
	a := &e.alloc
	if !a.lloops {
		e.findLoops()
	}
	room := bits.OnesCount64(e.m.allocatable&bankMask(bankGP)&^e.m.saved) - pinFree
	for h := range int32(len(e.blocks)) {
		end := a.loopEnd[h]
		if a.loopHead[h] != h || end < 0 || a.loopCalls[h] || e.blocks[h].depth < 2 || bits.OnesCount64(a.loopReads[h]) > room {
			continue
		}
		innermost := true
		for b := h + 1; b <= end; b++ {
			if a.loopHead[b] != h {
				innermost = false
				break
			}
		}
		if !innermost {
			continue
		}
		for b := h; b <= end; b++ {
			blk := &e.blocks[b]
			if !blk.reach || blk.depth == 0 {
				continue
			}
			w := uint32(1) << (3 * min(uint32(blk.depth), 5))
			d := w - w>>3
			for i := blk.first; i < blk.end; i++ {
				r := &e.recs[i]
				if r.op != ir.OpGet && r.op != ir.OpSet {
					continue
				}
				v := &e.vars[r.x]
				if v.immutable || v.bits == 128 {
					continue
				}
				if p := v.part + int32(r.imm); a.lbit[p] != 0 {
					a.weight[p] -= min(d, a.weight[p])
				}
			}
		}
	}
}

// carriedBonus weighs, in accesses per iteration, a part a load-carried
// recurrence carries (loadCarried). Unpinned, its store and reload join
// the chain that each iteration waits for, however few its accesses. 8
// left zstd's decoder states (19 + 64) behind its other parts; 16 pins
// them, and zstd decompression ran 9% faster on arm64 (journal).
const carriedBonus = 16

// carriedDep holds the loadCarried nodes a record's value reads, without
// (plain) and through (loaded) a load's address.
type carriedDep struct{ plain, loaded uint64 }

// loadCarried finds the parts on a load-carried recurrence: a cycle of
// loop Sets, each reading the Gets of the last, that passes through a
// load's address. Each iteration's value then waits for a load that the
// last iteration's value addressed, as a table decoder's state does.
// Counters and cursors, whose next value waits for no such load, are not
// on one. The nodes are the heaviest 64 of keys that a loop sets, the only
// parts a cycle of Sets can pass. A loop that holds a wide dispatch
// contributes no Sets, nor do the loops inside it: its cases exclude each
// other, the union of their edges forms cycles that no iteration takes,
// and each iteration runs one case (SQLite's sqlite3VdbeExec). Of the
// parts on a cycle, only those live into the header of their heaviest
// Set's loop take the bonus: the values carried from one iteration to the
// next. It records in a.carried, per such part, carriedBonus times the
// weight of that Set, and reports whether any part is one. Part liveness
// must be computed (partLiveness).
func (e *baselineEngine) loadCarried(keys []uint64) bool {
	a := &e.alloc
	parts := len(e.partVar)
	a.carried = growUint32(a.carried, parts)
	clear(a.carried)
	a.carriedBit = growUint64(a.carriedBit, parts)
	clear(a.carriedBit)
	var nodes [64]int32
	nn := 0
	for _, key := range keys {
		if p := int(uint32(key)); p < parts && a.loopSet[p>>6]&(1<<(p&63)) != 0 && e.vars[e.partVar[p]].bits != 128 {
			a.carriedBit[p] = 1 << nn
			nodes[nn] = int32(p)
			if nn++; nn == 64 {
				break
			}
		}
	}
	if nn == 0 {
		return false
	}
	// skip[b]: a loop containing b, by layout interval as findLoops
	// finds them, holds a wide dispatch. dispatches counts them before
	// each block; open holds the open intervals, header and end.
	n := len(e.blocks)
	scratch := growInt32(a.carriedEnds, 4*n+1)
	a.carriedEnds = scratch
	dispatches, skip, head, open := scratch[:n+1], scratch[n+1:2*n+1], scratch[2*n+1:3*n+1], scratch[3*n+1:3*n+1]
	for b := range n {
		dispatches[b+1] = dispatches[b]
		if blk := &e.blocks[b]; blk.reach && blk.wideDispatch() {
			dispatches[b+1]++
		}
	}
	dispatches[0] = 0
	for b := range int32(n) {
		end := int32(-1)
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			end = max(end, p)
		}
		for len(open) != 0 && open[len(open)-1] < b {
			open = open[:len(open)-2]
		}
		if end >= b {
			open = append(open, b, end)
		}
		skip[b], head[b] = 0, -1
		if k := len(open); k != 0 {
			head[b] = open[k-2]
		}
		for k := 0; k < len(open); k += 2 {
			if dispatches[open[k+1]+1] != dispatches[open[k]] {
				skip[b] = 1
				break
			}
		}
	}
	// Per record, the nodes its value reads (carriedDep).
	deps := a.carriedDeps
	if cap(deps) < len(e.recs) {
		deps = make([]carriedDep, len(e.recs), len(e.recs)+len(e.recs)/4)
	}
	deps = deps[:len(e.recs)]
	clear(deps)
	a.carriedDeps = deps
	// Per node q, the nodes whose Gets a Set of q reads, all and through
	// a load, and the heaviest such Set's weight.
	var from, loaded [64]uint64
	var setW [64]uint32
	var setB [64]int32
	through := false
	for b := range e.blocks {
		blk := &e.blocks[b]
		if !blk.reach || blk.depth == 0 || skip[b] != 0 {
			continue
		}
		w := uint32(1) << (3 * min(uint32(blk.depth), 5))
		for i := blk.first; i < blk.end; i++ {
			r := &e.recs[i]
			switch r.op {
			case ir.OpGet:
				if v := &e.vars[r.x]; !v.immutable {
					deps[i].plain = a.carriedBit[v.part+int32(r.imm)]
				}
				continue
			case ir.OpSet:
				v := &e.vars[r.x]
				if v.immutable {
					continue
				}
				if bit := a.carriedBit[v.part+int32(r.imm)]; bit != 0 {
					q := bits.TrailingZeros64(bit)
					d := deps[r.a]
					from[q] |= d.plain | d.loaded
					loaded[q] |= d.loaded
					if w > setW[q] {
						setW[q], setB[q] = w, int32(b)
					}
					through = through || d.loaded != 0
				}
				continue
			}
			var d carriedDep
			switch baselineShapes[r.op].operands {
			case 3:
				d = deps[r.c]
				fallthrough
			case 2:
				x := deps[r.b]
				d.plain, d.loaded = d.plain|x.plain, d.loaded|x.loaded
				fallthrough
			case 1:
				x := deps[r.a]
				d.plain, d.loaded = d.plain|x.plain, d.loaded|x.loaded
			}
			switch r.op {
			case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64:
				d = carriedDep{loaded: d.plain | d.loaded}
			}
			deps[i] = d
		}
	}
	if !through {
		return false
	}
	// Only the parts that both reach and are reached can be on a cycle.
	var sources, targets uint64
	for q := range 64 {
		if from[q] != 0 {
			sources |= from[q]
			targets |= 1 << q
		}
	}
	cyclic := sources & targets
	// A load edge p -> q lies on a cycle when q reaches p, and so does
	// every part of their strongly connected component: those that reach
	// p (back) and that p reaches (forward).
	var carried uint64
	for mq := targets; mq != 0; mq &= mq - 1 {
		q := bits.TrailingZeros64(mq)
		for m := loaded[q] & cyclic &^ carried; m != 0; m &= m - 1 {
			p := bits.TrailingZeros64(m)
			back := from[p] & cyclic
			for frontier := back; frontier != 0; {
				var next uint64
				for f := frontier; f != 0; f &= f - 1 {
					next |= from[bits.TrailingZeros64(f)]
				}
				frontier = next & cyclic &^ back
				back |= frontier
			}
			if back&(1<<q) == 0 {
				continue
			}
			forward := uint64(0)
			for frontier := uint64(1) << p; frontier != 0; {
				var next uint64
				for f := cyclic &^ forward; f != 0; f &= f - 1 {
					if x := bits.TrailingZeros64(f); from[x]&frontier != 0 {
						next |= 1 << x
					}
				}
				forward |= next
				frontier = next
			}
			carried |= back&forward | 1<<p
		}
	}
	// Only the parts the recurrence carries from one iteration to the
	// next take the bonus: those live into the header of their heaviest
	// Set's loop. The temporaries each iteration sets before reading,
	// such as a decoder's table entry, stay paths of the cycle.
	for m := carried; m != 0; m &= m - 1 {
		k := bits.TrailingZeros64(m)
		if h := head[setB[k]]; h < 0 || !e.partLiveIn(h, nodes[k]) {
			carried &^= 1 << k
			continue
		}
		a.carried[nodes[k]] = carriedBonus * setW[k]
	}
	return carried != 0
}

// callCost weighs what a callee-saved register saves the values live across
// calls: a store and a load at each C call, by its block's weight for
// pinVectors.
func (e *baselineEngine) callCost() uint64 {
	var cost uint64
	for b := range e.blocks {
		blk := &e.blocks[b]
		if !blk.calls || !blk.reach {
			continue
		}
		w := e.vectorWeight(int32(b))
		if w == 0 || w > 1<<15 {
			w = 1 << 15
		}
		for i := blk.first; i < blk.end; i++ {
			if e.recs[i].op == ir.OpCallC {
				cost += 2 * w
			}
		}
	}
	return cost
}

// pinIntConst pins general constant c to a register of regs no part
// shares: the next one, *n of which are taken, while fewer than limit are,
// or with sparse sharing (pinSparsePart) the first that no part has taken.
func (e *baselineEngine) pinIntConst(c *bConst, regs []int8, n *int, limit int, share, sparse bool) {
	a := &e.alloc
	j := -1
	if sparse {
		bw := a.pinBW
	next:
		for k := range limit {
			for _, m := range a.pinOcc[k*bw : (k+1)*bw] {
				if m != 0 {
					continue next
				}
			}
			j = k
			break
		}
	} else if *n < limit {
		j = *n
		*n++
	}
	if j < 0 {
		return
	}
	c.reg = regs[j]
	a.pinned |= regBit(c.reg)
	a.intPins = true
	if share {
		e.pinWhole(j)
	}
}

// pinBlockSets transposes block live-in and definition masks for the
// switch cases. A case can reuse registers even when another case spans
// it in layout order. Retain span bounds for conservative loop swaps.
func (e *baselineEngine) pinBlockSets(defs []uint64) []uint64 {
	a := &e.alloc
	pw, bw := a.pwords, a.pinBW
	blocks := make([]uint64, len(e.partVar)*bw)
	for b := range e.blocks {
		for w := range pw {
			i := b*pw + w
			for m := a.partIn[i] | defs[i]; m != 0; m &= m - 1 {
				p := w*64 + bits.TrailingZeros64(m)
				blocks[p*bw+b/64] |= 1 << (b % 64)
			}
		}
	}
	return blocks
}

// pinSparsePart assigns the first GP register whose current owners
// are absent from every block that needs p.
func (e *baselineEngine) pinSparsePart(p int32, regs []int8, blocks []uint64) {
	a := &e.alloc
	bw := a.pinBW
	from, to := int(a.spanLo[p]/64), int(a.spanHi[p]/64)+1
	active := blocks[int(p)*bw+from : int(p)*bw+to]
next:
	for j, r := range regs {
		occ := a.pinOcc[j*bw+from : j*bw+to]
		for k, m := range active {
			if occ[k]&m != 0 {
				continue next
			}
		}
		for k, m := range active {
			occ[k] |= m
		}
		a.pinReg[p] = r
		return
	}
}

// pinPart pins Var part p to the next of the bank's registers regs, *n of
// which are taken, while fewer than limit are. With share, it takes the
// first taken register whose parts span no block p spans instead, if one
// does. The bank's registers' spans start at row base of pinOcc; the two
// rows after all registers' hold, per bank, the blocks where every
// register is taken, kept once all limit registers are.
func (e *baselineEngine) pinPart(p int32, regs []int8, n *int, limit int, share bool, bank uint8, base int) {
	a := &e.alloc
	if !share {
		if *n < limit {
			a.pinReg[p] = regs[*n]
			*n++
		}
		return
	}
	bw, lo, hi := a.pinBW, a.spanLo[p], a.spanHi[p]
	row := func(j int) []uint64 { return a.pinOcc[j*bw:][:bw] }
	fullRow := len(a.pinOcc)/bw - 2 + int(bank)
	j := -1
	if *n < limit || !a.pinFullOK[bank] || spanFree(row(fullRow), lo, hi) {
		for k := range *n {
			if spanFree(row(base+k), lo, hi) {
				j = k
				break
			}
		}
	}
	if j < 0 {
		if *n >= limit {
			return
		}
		j = *n
		*n++
	}
	spanMark(row(base+j), lo, hi)
	a.pinReg[p] = regs[j]
	if *n >= limit {
		// Every register is taken: the full row follows their spans,
		// over p's span or, the first time, every block.
		from, to := int(lo/64), int(hi/64)
		if !a.pinFullOK[bank] {
			from, to, a.pinFullOK[bank] = 0, bw-1, true
		}
		full := row(fullRow)
		for w := from; w <= to; w++ {
			m := ^uint64(0)
			for k := range *n {
				m &= a.pinOcc[(base+k)*bw+w]
			}
			full[w] = m
		}
	}
}

// pinWhole marks pinOcc row j as taken in every block: a constant, or a
// register left out, which no part may share.
func (e *baselineEngine) pinWhole(j int) {
	a := &e.alloc
	occ := a.pinOcc[j*a.pinBW:][:a.pinBW]
	for w := range occ {
		occ[w] = ^uint64(0)
	}
}

// partSpans bounds, for every Var part, the blocks partLiveness found it
// live into, or that set it, by the lowest and highest block index. A
// part's pinned register is in use only there. A part in no block spans
// them all.
func (e *baselineEngine) partSpans(defs []uint64) {
	a := &e.alloc
	parts := len(e.partVar)
	pw, n := a.pwords, len(e.blocks)
	a.spanLo = growInt32(a.spanLo, parts)
	a.spanHi = growInt32(a.spanHi, parts)
	for p := range parts {
		a.spanLo[p], a.spanHi[p] = 0, int32(n-1)
	}
	live := a.partIn
	// Each bound is the first block, from that end, whose bits name the
	// part; seen holds the parts already bounded.
	seen := growUint64(a.spanSeen, pw)
	for _, hi := range [2]bool{false, true} {
		clear(seen)
		for i := range n {
			b := i
			if hi {
				b = n - 1 - i
			}
			for w := range pw {
				in := live[b*pw+w] | defs[b*pw+w]
				for m := in &^ seen[w]; m != 0; m &= m - 1 {
					p := w*64 + bits.TrailingZeros64(m)
					if hi {
						a.spanHi[p] = int32(b)
					} else {
						a.spanLo[p] = int32(b)
					}
				}
				seen[w] |= in
			}
		}
	}
	a.spanSeen = seen
}

// spanFree reports whether bits lo to hi of occ are all clear.
func spanFree(occ []uint64, lo, hi int32) bool {
	for w := lo / 64; w <= hi/64; w++ {
		if occ[w]&spanMask(w, lo, hi) != 0 {
			return false
		}
	}
	return true
}

// spanMark sets bits lo to hi of occ.
func spanMark(occ []uint64, lo, hi int32) {
	for w := lo / 64; w <= hi/64; w++ {
		occ[w] |= spanMask(w, lo, hi)
	}
}

// spanMask returns the bits of word w that lie in lo to hi.
func spanMask(w, lo, hi int32) uint64 {
	m := ^uint64(0)
	if w == lo/64 {
		m <<= uint(lo % 64)
	}
	if w == hi/64 {
		m &= ^uint64(0) >> uint(63-hi%64)
	}
	return m
}

// countConsts tags the non-symbol constants that r, inside a loop, reads
// with their entries in a.consts and adds w to their weights: with fp, those
// read in the FP bank, and with gp, those read from a general register that
// take more than one instruction to build, by the instructions a pinned
// register saves beyond one.
func (e *baselineEngine) countConsts(r *bRec, w uint32, fp, gp bool) {
	a := &e.alloc
	ops := [3]uint32{r.a, r.b, r.c}
	for k := range int(baselineShapes[r.op].operands) {
		v := ops[k]
		bank := bankGP
		if r.fpu&(1<<k) != 0 {
			bank = bankFP
		}
		if bank == bankFP && !fp || bank == bankGP && !gp || v >= a.nrec {
			continue
		}
		c := &e.recs[v]
		if c.op != ir.OpConst || c.fl&rfSymbol != 0 {
			continue
		}
		weight := w
		if bank == bankGP {
			n := arm64ImmediateWords(c.imm)
			if n < 2 || e.foldable(r, k, c.imm) {
				// It is built at once or encoded in r.
				continue
			}
			weight *= uint32(n - 1)
		}
		if c.x == 0 {
			h := (c.imm * 0x9e3779b97f4a7c15) >> 58
			for {
				x := a.constHash[h]
				if x == 0 {
					if len(a.consts) == maxPinConsts {
						break
					}
					a.consts = append(a.consts, bConst{imm: c.imm, rec: v, bits: c.bits, bank: bank, reg: noReg})
					a.constHash[h] = int8(len(a.consts))
					c.x = uint32(len(a.consts))
					break
				}
				if k := &a.consts[x-1]; k.imm == c.imm && k.bits == c.bits && k.bank == bank {
					c.x = uint32(x)
					break
				}
				h = (h + 1) % (2 * maxPinConsts)
			}
			if c.x == 0 {
				continue
			}
		}
		if k := &a.consts[c.x-1]; k.bank == bank {
			k.weight += weight
		}
	}
}

// countVector tags vector record r, inside a loop, with its constant's entry
// in a.vpins and adds w to its weight, if r builds a constant: a VConst, or
// a splat of a non-symbol constant.
func (e *baselineEngine) countVector(r *bRec, w uint64) {
	a := &e.alloc
	var lo, hi uint64
	lit := noValue
	if r.op == bOpVConst {
		lo, hi, lit = e.vconsts[r.imm][0], e.vconsts[r.imm][1], uint32(r.imm)
	} else {
		if r.a >= a.nrec {
			return
		}
		c := &e.recs[r.a]
		if c.op != ir.OpConst || c.fl&rfSymbol != 0 {
			return
		}
		lo = splatBits(c.imm, r.lane)
		hi = lo
	}
	if r.x == 0 {
		for k := range a.vpins {
			if a.vpins[k].lo == lo && a.vpins[k].hi == hi {
				r.x = uint32(k + 1)
				break
			}
		}
		if r.x == 0 {
			if len(a.vpins) == maxPinVectors {
				return
			}
			a.vpins = append(a.vpins, bVectorPin{lo: lo, hi: hi, lit: lit, reg: noReg})
			r.x = uint32(len(a.vpins))
		}
	}
	c := &a.vpins[r.x-1]
	c.weight += w
	if c.lit == noValue {
		c.lit = lit
	}
}

// vectorWeight is block b's weight for pinVectors: pinVars's, but growing
// up to the deepest depth, and one loop level lower for a block that calls
// and is reached only through a two-way branch whose other side stays in
// the loop. Static branch prediction's call heuristic predicts such a
// branch not taken (wao's yield blocks, slow paths); its loop exit
// heuristic, which goes first, predicts a branch out of the loop not taken,
// so a loop body that calls on every iteration keeps its weight.
func (e *baselineEngine) vectorWeight(b int32) uint64 {
	a := &e.alloc
	blk := &e.blocks[b]
	d := uint64(blk.depth)
	if blk.calls && d != 0 && a.predStart[b+1]-a.predStart[b] == 1 {
		var buf [2]int32
		if succ := e.successors(int(a.preds[a.predStart[b]]), &buf); len(succ) == 2 {
			other := succ[0]
			if other == b {
				other = succ[1]
			}
			if e.blocks[other].depth >= blk.depth {
				d--
			}
		}
	}
	return 1 << (3 * d)
}

// splatBits returns a 64-bit word of lanes of the given width, each holding
// the low bits of x.
func splatBits(x uint64, lane uint8) uint64 {
	if lane >= 64 {
		return x
	}
	x &= 1<<lane - 1
	for n := lane; n < 64; n *= 2 {
		x |= x << n
	}
	return x
}

// pinVectors pins the heaviest vector constants to registers no call
// argument or result uses (arm64 V16-V29, amd64 XMM8-XMM14), which keep no
// vector across a call. The entry block loads them (pinConsts); after that a
// register is reloaded only where its constant is next needed
// (placeVectorReloads): after a call whose block reads it later, and on the
// edges into blocks that need it where it may have been overwritten. A
// constant is pinned when its records weigh at least as much as those
// reloads, so pinning never adds loads; the FP bank keeps pinFree registers.
func (e *baselineEngine) pinVectors() {
	a := &e.alloc
	var cost [maxPinVectors]uint64
	e.placeVectorReloads(&cost)
	regs := e.m.allocatable &^ a.pinned
	switch e.archID {
	case archARM64:
		regs &= 0x3fff << (fpBase + 16)
	case archAMD64:
		regs &= 0x7f << (fpBase + 8)
	}
	if e.floatEntry.floats != 0 {
		for _, r := range e.floatEntry.params {
			regs &^= regBit(r)
		}
	}
	regs &^= e.multiResultRegisters()
	fp := e.m.allocatable & bankMask(bankFP)
	room := bits.OnesCount64(fp) - pinFree - bits.OnesCount64(a.pinned&fp)
	a.vpinned = 0
	for room > 0 && regs != 0 {
		best := -1
		for k := range a.vpins {
			c := &a.vpins[k]
			if c.reg < 0 && c.weight >= max(8, cost[k]) && (best < 0 || c.weight > a.vpins[best].weight) {
				best = k
			}
		}
		if best < 0 {
			break
		}
		c := &a.vpins[best]
		c.reg = int8(trailingZeros(regs))
		regs &^= regBit(c.reg)
		a.pinned |= regBit(c.reg)
		a.vpinned |= 1 << best
		room--
		if c.lit == noValue {
			c.lit = uint32(len(e.vconsts))
			e.vconsts = append(e.vconsts, [2]uint64{c.lo, c.hi})
		}
	}
}

// placeVectorReloads decides, per block and per vector constant in a.vpins
// (bit k for entry k), where a pinned register is reloaded, and adds each
// constant's reload weight to cost. A call overwrites the registers; a
// block reloads one after a call when it reads the constant later
// (vectorReadsAfter). Otherwise a block that needs one (reads it before any
// call, or passes on to a block that does) and may enter without it gets a
// reload on an edge into it: at the end of the predecessor when that has
// one successor, at the start of the block when it has one predecessor, on
// the edge itself when the predecessor is a two-way branch, and otherwise
// (a switch) where the weight is lower. A loop's need does not pass back
// through the edges into it from outside, so a loop that only passes a
// constant on to a later loop gets no reload, and the edge into the later
// loop gets one. Reloads go in rounds, cheapest first and, at equal
// weight, on edges from calling blocks first (a yield block before its
// loop's header), each round satisfying the needs behind it. a.vin holds the
// constants each block may rely on at entry, a.vstart and a.vend the
// reloads at its start and before its terminator, and a.vedge a branch's
// reloads on each of its edges.
func (e *baselineEngine) placeVectorReloads(cost *[maxPinVectors]uint64) {
	a := &e.alloc
	n := len(e.blocks)
	if cap(a.vbuf) < 10*n {
		a.vbuf = make([]uint16, 10*n)
	}
	buf := a.vbuf[:10*n]
	clear(buf)
	a.vin, a.vstart, a.vend, a.vedge = buf[:n], buf[n:2*n], buf[2*n:3*n], buf[8*n:]
	need, out, early, late, header := buf[3*n:4*n], buf[4*n:5*n], buf[5*n:6*n], buf[6*n:7*n], buf[7*n:8*n]
	if !e.hasCall {
		// Nothing overwrites the registers after the entry block loads
		// them.
		for b := range a.vin {
			a.vin[b] = 0xffff
		}
		return
	}
	// Loops as block depth sees them: an edge back in layout order closes
	// one, and its target is a header.
	for _, b := range a.rpo {
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if e.blocks[p].reach && p >= b {
				header[b] = 1
				break
			}
		}
	}
	// prop lists, per block from propStart, the successors whose needs it
	// takes on: none after a call, and not those its edge enters a loop at.
	var sb [2]int32
	a.vpropStart = growInt32(a.vpropStart, n+1)
	prop := a.vprop[:0]
	for b := range int32(n) {
		a.vpropStart[b] = int32(len(prop))
		if blk := &e.blocks[b]; blk.reach && !blk.calls {
			for _, s := range e.successors(int(b), &sb) {
				if header[s] == 0 || s <= b {
					prop = append(prop, s)
				}
			}
		}
	}
	a.vpropStart[n] = int32(len(prop))
	a.vprop = prop
	// pred lists, per block from predStart, its reachable predecessors,
	// and onEdge what each one's branch reloads on its edge to the block.
	a.vpredStart = growInt32(a.vpredStart, n+1)
	pred := a.vpred[:0]
	for b := range int32(n) {
		a.vpredStart[b] = int32(len(pred))
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if e.blocks[p].reach {
				pred = append(pred, p)
			}
		}
	}
	a.vpredStart[n] = int32(len(pred))
	a.vpred = pred
	if cap(a.vonEdge) < len(pred) {
		a.vonEdge = make([]uint16, len(pred))
	}
	onEdge := a.vonEdge[:len(pred)]
	clear(onEdge)
	weight := e.vectorWeight
	// Reads per block: early holds those before its first call (all of
	// them without a call), late those after its last call.
	for _, b := range a.rpo {
		blk := &e.blocks[b]
		suffix, seg, calls := e.vectorTail(b), uint16(0), false
		for i := blk.end; i > blk.first; i-- {
			r := &e.recs[i-1]
			if !isVectorRecord(r.op) && r.op != bOpCopy && !isCallRecord(r.op) {
				continue
			}
			if isCallRecord(r.op) {
				if !calls {
					late[b] = suffix
				}
				calls = true
				for m := suffix; m != 0; m &= m - 1 {
					cost[bits.TrailingZeros16(m)] += weight(b)
				}
				seg = 0
			}
			ops := e.vectorOperandBits(r)
			suffix |= ops
			seg |= ops
		}
		early[b] = suffix
		if calls {
			early[b] = seg
		}
	}
	for {
		// need: the constants a block reads before any call, or passes on
		// to a successor that needs them, through no call and no reload. A
		// loop's need stops at the edges into it from outside, which get
		// the reload: once per entry, not in the loop before it.
		for changed := true; changed; {
			changed = false
			for k := len(a.rpo) - 1; k >= 0; k-- {
				b := a.rpo[k]
				m := early[b]
				for _, s := range prop[a.vpropStart[b]:a.vpropStart[b+1]] {
					m |= need[s] &^ a.vend[b]
				}
				m &^= a.vstart[b]
				if m != need[b] {
					need[b], changed = m, true
				}
			}
		}
		// Availability, from the top: a block's constants at entry are
		// those every predecessor leaves (the entry block also starts with
		// all), and a block leaves those it entered with, or after a call
		// those it reloaded, plus its end reloads.
		for _, b := range a.rpo {
			a.vin[b], out[b] = 0xffff, 0xffff
		}
		for changed := true; changed; {
			changed = false
			for _, b := range a.rpo {
				in := uint16(0xffff)
				for k := a.vpredStart[b]; k < a.vpredStart[b+1]; k++ {
					in &= out[pred[k]] | onEdge[k]
				}
				in |= a.vstart[b]
				o := in
				if e.blocks[b].calls {
					o = late[b]
				}
				o |= a.vend[b]
				if in != a.vin[b] || o != out[b] {
					a.vin[b], out[b], changed = in, o, true
				}
			}
		}
		// One round of reloads on the edges that miss a needed constant:
		// the cheapest, and among them, in this order, those from calling
		// blocks (all of them, as each starts a miss), one edge into a loop
		// from outside, one other forward edge, or one back edge. A miss on
		// a later kind may follow from one on an earlier, which then
		// satisfies it.
		edge := func(k, b int32) (p int32, miss uint16, w uint64, kind int, at int) {
			p = pred[k]
			miss = need[b] &^ (out[p] | onEdge[k])
			if miss == 0 {
				return p, 0, 0, 0, 0
			}
			switch {
			case len(e.successors(int(p), &sb)) == 1:
				at, w = atEnd, weight(p)
			case a.predStart[b+1]-a.predStart[b] == 1:
				at, w = atStart, weight(b)
			case e.blocks[p].term == ir.TermBranch:
				// On the edge itself: once per entry of b's loop when
				// the edge enters it.
				at, w = atEdge, min(weight(p), weight(b))
				if header[b] != 0 && p < b {
					w = max(weight(b)>>3, 1)
				}
			case weight(b) < weight(p):
				at, w = atStart, weight(b)
			default:
				at, w = atEnd, weight(p)
			}
			switch {
			case e.blocks[p].calls:
				kind = 0
			case p >= b:
				kind = 3
			case header[b] != 0:
				kind = 1
			default:
				kind = 2
			}
			return p, miss, w, kind, at
		}
		// Sources (edges from calling blocks) no dearer than every other
		// miss go in together; otherwise the cheapest other edge, by kind.
		other, otherKind, cheapest := uint64(math.MaxUint64), 4, uint64(math.MaxUint64)
		for _, b := range a.rpo {
			for k := a.vpredStart[b]; k < a.vpredStart[b+1]; k++ {
				_, miss, w, kind, _ := edge(k, b)
				switch {
				case miss == 0:
				case kind == 0:
					cheapest = min(cheapest, w)
				case w < other || w == other && kind < otherKind:
					other, otherKind = w, kind
				}
			}
		}
		if cheapest == math.MaxUint64 && otherKind == 4 {
			return
		}
		source := cheapest <= other
	place:
		for _, b := range a.rpo {
			for k := a.vpredStart[b]; k < a.vpredStart[b+1]; k++ {
				p, miss, w, kind, at := edge(k, b)
				if miss == 0 || kind == 0 && (!source || w > other) || kind != 0 && (source || w != other || kind != otherKind) {
					continue
				}
				switch at {
				case atStart:
					a.vstart[b] |= miss
				case atEnd:
					a.vend[p] |= miss
				default:
					// A branch with both edges to b has both reload.
					onEdge[k] |= miss
					if e.blocks[p].to == b {
						a.vedge[2*p] |= miss
					}
					if e.blocks[p].other == b {
						a.vedge[2*p+1] |= miss
					}
				}
				for m := miss; m != 0; m &= m - 1 {
					cost[bits.TrailingZeros16(m)] += w
				}
				if kind != 0 {
					break place
				}
			}
		}
	}
}

// Where placeVectorReloads puts a reload for an edge.
const (
	atEnd   = iota // before the predecessor's terminator
	atStart        // at the start of the successor
	atEdge         // in the branch's code for that edge alone
)

// vectorTail returns the vector constants block b reads at its end, in its
// terminator's arguments or result. A Var that the block sets to one is
// written back from its register, which validVector reloads if a call
// overwrote it since.
func (e *baselineEngine) vectorTail(b int32) uint16 {
	blk := &e.blocks[b]
	m := uint16(0)
	for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
		m |= e.vectorBit(v)
	}
	for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
		m |= e.vectorBit(v)
	}
	for _, v := range e.returnParts(blk) {
		m |= e.vectorBit(v)
	}
	return m | e.vectorBit(blk.result)
}

// vectorOperandBits returns the vector constants record r reads.
func (e *baselineEngine) vectorOperandBits(r *bRec) uint16 {
	ops := [3]uint32{r.a, r.b, r.c}
	m := uint16(0)
	for k := range int(baselineShapes[r.op].operands) {
		m |= e.vectorBit(ops[k])
	}
	return m
}

// vectorBit returns the bit of the vector constant entry that record v
// builds (countVector), or 0.
func (e *baselineEngine) vectorBit(v uint32) uint16 {
	if v < e.alloc.nrec {
		if r := &e.recs[v]; r.x != 0 && (r.op == bOpVConst || r.op == bOpVSplat) {
			return 1 << (r.x - 1)
		}
	}
	return 0
}

// isCallRecord reports whether o is a call, which may overwrite every
// pinned vector register.
func isCallRecord(o ir.Opcode) bool {
	return o == ir.OpCallC || o == ir.OpCallGo || o == ir.OpSyscall || o == ir.OpCheckpoint
}

// pinnedVector returns the register pinVectors pinned vector record v's
// constant to, or noReg.
func (e *baselineEngine) pinnedVector(v uint32) int8 {
	if v < e.alloc.nrec {
		if r := &e.recs[v]; r.x != 0 && (r.op == bOpVConst || r.op == bOpVSplat) {
			return e.alloc.vpins[r.x-1].reg
		}
	}
	return noReg
}

// fixedValue reports whether v needs no location of its own: a constant,
// or a vector constant in its pinned register.
func (e *baselineEngine) fixedValue(v uint32) bool {
	return e.isConst(v) || e.alloc.vpinned != 0 && e.pinnedVector(v) >= 0
}

// reloadVectors loads the pinned vector constants of mask m (bits by
// a.vpins entry) and marks them valid.
func (e *baselineEngine) reloadVectors(m uint16) {
	a := &e.alloc
	m &= a.vpinned
	for r := m; r != 0; r &= r - 1 {
		c := &a.vpins[bits.TrailingZeros16(r)]
		e.put(bPhys{k: pkLiteral, w: 128, a: c.reg, imm: uint64(c.lit)})
		a.used |= regBit(c.reg)
	}
	a.vvalid |= m
}

// reloadEdge loads the pinned vector constants of mask m on one edge of the
// current block's branch, without marking them valid: the other edge does
// not run this code.
func (e *baselineEngine) reloadEdge(m uint16) {
	a := &e.alloc
	for m &= a.vpinned &^ a.vvalid; m != 0; m &= m - 1 {
		c := &a.vpins[bits.TrailingZeros16(m)]
		e.put(bPhys{k: pkLiteral, w: 128, a: c.reg, imm: uint64(c.lit)})
		a.used |= regBit(c.reg)
	}
}

// afterCall updates the pinned vector constants after call i, which
// overwrote the registers in over: those the block reads later
// (vectorReadsAfter) are reloaded, the others become invalid.
func (e *baselineEngine) afterCall(i uint32, over uint64) {
	a := &e.alloc
	lost := uint16(0)
	for k, c := range a.vpins {
		if c.reg >= 0 && over&regBit(c.reg) != 0 {
			lost |= 1 << k
		}
	}
	a.vvalid &^= lost
	e.reloadVectors(lost & e.vectorReadsAfter(i))
}

// vectorReadsAfter returns the vector constants that the records after i in
// its block, or the block's end, read.
func (e *baselineEngine) vectorReadsAfter(i uint32) uint16 {
	b := e.alloc.block
	m := e.vectorTail(b)
	for j := i + 1; j < e.blocks[b].end; j++ {
		if r := &e.recs[j]; isVectorRecord(r.op) || r.op == bOpCopy {
			m |= e.vectorOperandBits(r)
		}
	}
	return m
}

// validVector returns the register of pinned vector constant v, reloading
// it first if a call may have overwritten it since. Only use, inside a
// block's straight-line code, marks the reload valid: a move's source may
// be read on one edge's path only.
func (e *baselineEngine) validVector(v uint32, mark bool) int8 {
	a := &e.alloc
	r := e.pinnedVector(v)
	if bit := e.vectorBit(v); a.vvalid&bit == 0 {
		c := &a.vpins[bits.TrailingZeros16(bit)]
		e.put(bPhys{k: pkLiteral, w: 128, a: r, imm: uint64(c.lit)})
		if mark {
			a.vvalid |= bit
		}
	}
	return r
}

// pinnedConst returns the register pinVars pinned constant v to, or noReg.
// A general constant read outside the loops, which pinVars did not tag, is
// found by its value.
func (e *baselineEngine) pinnedConst(v uint32) int8 {
	a := &e.alloc
	if v >= a.nrec {
		return noReg
	}
	c := &e.recs[v]
	if c.op != ir.OpConst {
		return noReg
	}
	if c.x == 0 && a.intPins && c.fl&rfSymbol == 0 {
		for h := (c.imm * 0x9e3779b97f4a7c15) >> 58; a.constHash[h] != 0; h = (h + 1) % (2 * maxPinConsts) {
			if k := &a.consts[a.constHash[h]-1]; k.imm == c.imm && k.bits == c.bits && k.bank == bankGP {
				if k.reg >= 0 {
					c.x = uint32(a.constHash[h])
				}
				break
			}
		}
	}
	if c.x != 0 {
		return a.consts[c.x-1].reg
	}
	return noReg
}

// pinConsts loads the pinned constants in the entry block, ahead of its
// label: loops that branch back to the entry do not reload them.
func (e *baselineEngine) pinConsts() {
	for _, c := range e.alloc.consts {
		if c.reg >= 0 {
			e.constant(c.reg, c.rec)
		}
	}
	if e.alloc.vpinned != 0 {
		e.reloadVectors(0xffff)
	}
}

// resetPartLiveness returns the definition masks used during pin selection.
// partFirstReads reuses their storage once all definition readers are done.
func (a *baselineAllocState) resetPartLiveness(blocks, words int) []uint64 {
	n := blocks * words
	masks := growUint64(a.partIn, 2*n)
	clear(masks)
	a.pwords = words
	a.partIn = masks[:n]
	a.partExposed = a.partExposed[:0]
	return masks[n:]
}

// firstReadMasks is valid after partFirstReads for calls and late entries.
func (a *baselineAllocState) firstReadMasks() []uint64 {
	n := len(a.partIn)
	return a.partIn[n : 2*n]
}

// markPart records an access to Var part p in block b for partLiveness:
// a Set kills the part, and a Get before any Set exposes it.
func (a *baselineAllocState) markPart(defs []uint64, b, p int32, set bool) {
	pw := a.pwords
	at, bit := int(b)*pw+int(p/64), uint64(1)<<(p%64)
	if set {
		defs[at] |= bit
	} else if defs[at]&bit == 0 && a.partIn[at]&bit == 0 {
		a.partIn[at] |= bit
		a.partExposed = append(a.partExposed, b, p)
	}
}

// partLiveness computes which Var parts are live into each block, so that
// an edge need not store, and an entry state need not keep, a part that
// every path from the target sets before reading. pinVars has marked the
// blocks that read a part before setting it (partExposed) and those that set
// it; from each of the former the walk marks predecessors until one sets the
// part, so its cost follows the parts' live ranges. Pinned parts are never
// stored on edges, but their liveness tells which of the entry block's Sets
// of them nothing reads (deadPinnedSets). With a Go call, which may read Var
// homes, pinVars leaves every part live.
func (e *baselineEngine) partLiveness(defs []uint64) {
	a := &e.alloc
	pw, n := a.pwords, len(e.blocks)
	live := a.partIn
	exposed := a.partExposed
	work := a.stack[:0]
	// Sparse walks are cheap for short ranges. Switch to word propagation
	// once repeated visits cost more than a few passes over the blocks.
	budget := 4 * n
	for x := 0; x < len(exposed); x += 2 {
		p := exposed[x+1]
		w, bit := int(p/64), uint64(1)<<(p%64)
		work = append(work[:0], exposed[x])
		for len(work) != 0 {
			budget--
			if budget == 0 {
				a.stack = work[:0]
				e.propagatePartWords(defs)
				return
			}
			b := work[len(work)-1]
			work = work[:len(work)-1]
			for _, q := range a.preds[a.predStart[b]:a.predStart[b+1]] {
				at := int(q)*pw + w
				if defs[at]&bit != 0 || live[at]&bit != 0 {
					continue
				}
				live[at] |= bit
				work = append(work, q)
			}
		}
	}
	a.stack = work[:0]
}

// propagatePartWords starts with all exposed reads and any bits already
// propagated by partLiveness. In reverse layout order, a predecessor with
// a lower index will still get its turn. Queue only the words that change
// after their turn, then propagate those to a fixed point.
func (e *baselineEngine) propagatePartWords(defs []uint64) {
	a := &e.alloc
	pw, n := a.pwords, len(e.blocks)
	live := a.partIn
	work := a.stack[:0]
	for b := n - 1; b >= 0; b-- {
		src := live[b*pw : (b+1)*pw]
		for _, q := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			start := int(q) * pw
			dst := live[start : start+pw]
			stop := defs[start : start+pw]
			if int(q) < b {
				for w, bits := range src {
					dst[w] |= bits &^ stop[w]
				}
				continue
			}
			for w, bits := range src {
				if add := bits &^ (stop[w] | dst[w]); add != 0 {
					dst[w] |= add
					work = append(work, q, int32(w))
				}
			}
		}
	}
	for len(work) != 0 {
		b, w := work[len(work)-2], int(work[len(work)-1])
		work = work[:len(work)-2]
		bits := live[int(b)*pw+w]
		for _, q := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			at := int(q)*pw + w
			if add := bits &^ (defs[at] | live[at]); add != 0 {
				live[at] |= add
				work = append(work, q, int32(w))
			}
		}
	}
	a.stack = work[:0]
}

// deadPinnedSets marks the Sets of block b to Var parts pinned in it whose
// register content nothing reads, so that setVar skips the move. Every Get
// of the block reads the value a Set before it left, or the part's entry
// content, as a copy (resolveVars), so the register is read only through
// the part's content at the block's end, on each edge that leaves it (an
// access ends its block, so its fault edge leaves from there too): a Set is
// dead when a later Set of the part follows in the block, or when it is the
// last and the part is not live out. In the entry block, whose declarations
// set every Var, a Wasm local that every path writes before reading it
// loses its initial zero; in a later block, so does a C temporary that only
// passes a value on. Part liveness must be known. A function with a Go call,
// which may read Var homes, pins nothing (pinVars).
func (e *baselineEngine) deadPinnedSets(b int32) {
	a := &e.alloc
	a.deadSets = a.deadSets[:0]
	blk := &e.blocks[b]
	if !blk.vars || a.pinned == 0 || a.pwords == 0 {
		return
	}
	a.deadSets = growUint64(a.deadSets, (int(blk.end-blk.first)+63)/64)
	a.partSeen = growUint64(a.partSeen, (len(e.partVar)+63)/64)
	clear(a.deadSets)
	seen := false
	for i := blk.end; i > blk.first; i-- {
		r := &e.recs[i-1]
		if r.op != ir.OpSet {
			continue
		}
		p := e.vars[r.x].part + int32(r.imm)
		if e.vars[r.x].bits > 64 || e.pinAt(p, b) < 0 {
			continue
		}
		if !seen {
			clear(a.partSeen)
			seen = true
		}
		w, bit := p/64, uint64(1)<<(p%64)
		last := a.partSeen[w]&bit == 0
		a.partSeen[w] |= bit
		if !last || !e.partLiveOut(b, p) {
			k := i - 1 - blk.first
			a.deadSets[k/64] |= 1 << (k % 64)
		}
	}
}

// deadSet reports whether deadPinnedSets marked record i, of the block
// being lowered.
func (e *baselineEngine) deadSet(i uint32) bool {
	a := &e.alloc
	if len(a.deadSets) == 0 {
		return false
	}
	k := i - e.blocks[a.block].first
	return a.deadSets[k/64]&(1<<(k%64)) != 0
}

// partFirstReads replaces the definition masks with local reads before
// the first Set. Propagated live-in bits stay intact.
func (e *baselineEngine) partFirstReads() {
	a := &e.alloc
	exposed := a.partExposed
	if e.hasCall || e.lateEntry() {
		first := a.firstReadMasks()
		clear(first)
		for x := 0; x < len(exposed); x += 2 {
			p := exposed[x+1]
			first[int(exposed[x])*a.pwords+int(p/64)] |= 1 << (p % 64)
		}
	}
	a.partExposed = exposed[:0]
}

// lateEntry reports whether a reachable block other than the entry has
// predecessors, all of them later in layout order: no block allocated before
// it has an edge to it, so the first edge to fix its entry state comes from a
// later block (fixState).
func (e *baselineEngine) lateEntry() bool {
	a := &e.alloc
	for b := 1; b < len(e.blocks); b++ {
		if !e.blocks[b].reach {
			continue
		}
		later := false
		for _, q := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if !e.blocks[q].reach {
				continue
			}
			if int(q) < b {
				later = false
				break
			}
			later = true
		}
		if later {
			return true
		}
	}
	return false
}

// partReadFirst reports whether block t itself may read Var part p before
// a Set.
func (e *baselineEngine) partReadFirst(t, p int32) bool {
	a := &e.alloc
	if a.pwords == 0 {
		return true // A late entry can still ask when pinVars skipped liveness.
	}
	return a.firstReadMasks()[int(t)*a.pwords+int(p/64)]&(1<<(p%64)) != 0
}

// partLiveIn reports whether unpinned Var part p may be read in block t
// before a Set.
func (e *baselineEngine) partLiveIn(t, p int32) bool {
	a := &e.alloc
	if a.pwords == 0 {
		return true
	}
	return a.partIn[int(t)*a.pwords+int(p/64)]&(1<<(p%64)) != 0
}

// partLiveOut reports whether a successor of block b may read unpinned Var
// part p before a Set.
func (e *baselineEngine) partLiveOut(b, p int32) bool {
	if e.alloc.pwords == 0 {
		return true
	}
	var buf [2]int32
	for _, s := range e.successors(int(b), &buf) {
		if e.partLiveIn(s, p) {
			return true
		}
	}
	return false
}

// pinFree is the number of allocatable registers per bank that pinning
// leaves for operands and temporaries.
const pinFree = 5

// baselineColdCalls is the most calls a function may make, all outside
// loops, for its pinned Vars to take caller-saved registers (coldCalls).
const baselineColdCalls = 4

// coldCalls reports whether the function's pinned general registers follow
// pinOrder although it calls: on arm64, when it makes at most
// baselineColdCalls C calls, all outside loops and none with its own
// effect. Each call preserves the pins it clobbers in their Vars' homes,
// omitting proven dead pins (markLiveCallPins): at most one store and one reload
// per register for each call that runs, where callee-saved registers cost a
// save and a restore in every invocation. Functions whose only calls are on
// error paths call none of them in most invocations.
func (e *baselineEngine) coldCalls() bool {
	if e.archID != archARM64 || e.hasSyscall || e.hasGoCall || e.m.wide {
		return false
	}
	n := 0
	for b := range e.blocks {
		blk := &e.blocks[b]
		if !blk.calls || !blk.reach {
			continue
		}
		if blk.depth != 0 {
			return false
		}
		for i := blk.first; i < blk.end; i++ {
			if r := &e.recs[i]; r.op == ir.OpCallC {
				if n++; n > baselineColdCalls || r.fl&rfEffect != 0 {
					return false
				}
			}
		}
	}
	return true
}

// markLiveCallPins walks a cold call block before resolveVars replaces
// Gets with copies. Start with all successor reads, then a Set kills just
// its part. A register shared by parts survives if any owner is live.
// A Get before the call used after it is an ordinary value: call already
// moves or evicts such snapshots independently of the pin saves.
//
// Bound the walk to one word of part liveness. Without it, leave the
// call's unused third operand at noValue (all GP registers).
func (e *baselineEngine) markLiveCallPins(b int32) {
	a := &e.alloc
	if a.pwords != 1 || !e.optimizeARM64() || e.fault.any {
		return
	}
	var live uint64
	var buf [2]int32
	for _, t := range e.successors(int(b), &buf) {
		live |= a.partIn[t]
	}
	blk := &e.blocks[b]
	for i := blk.end; i > blk.first; i-- {
		r := &e.recs[i-1]
		switch r.op {
		case ir.OpGet, ir.OpSet:
			v := &e.vars[r.x]
			if v.immutable {
				continue
			}
			bit := uint64(1) << (v.part + int32(r.imm))
			if r.op == ir.OpGet {
				live |= bit
			} else {
				live &^= bit
			}
		case ir.OpCallC:
			r.c = 0
			for m := live; m != 0; m &= m - 1 {
				if reg := a.pinReg[bits.TrailingZeros64(m)]; reg >= 0 {
					r.c |= uint32(regBit(reg))
				}
			}
		}
	}
}

// pinOrder returns the registers of bank that may hold pinned Vars in a
// function without calls, or with cold ones (coldCalls), in the order Vars
// take them: caller-saved registers first, which need no saving in the
// prologue, then the callee-saved ones. Entry parameter and result
// registers, and those the model reserves for fixed-register operations, are
// left out.
func (e *baselineEngine) pinOrder(bank uint8, saved []int8, buf []int8) []int8 {
	all := e.m.allocatable & bankMask(bank)
	m := all &^ e.m.pinAvoid &^ regBit(e.m.results[0]) &^ regBit(e.m.results[1]) &^ e.multiResultRegisters()
	for k := range e.params {
		if k < len(e.m.params) {
			m &^= regBit(e.m.params[k])
		}
	}
	for _, r := range saved {
		m &^= regBit(r)
	}
	buf = buf[:0]
	for m != 0 {
		r := int8(63 - bits.LeadingZeros64(m))
		m &^= regBit(r)
		buf = append(buf, r)
	}
	buf = append(buf, saved...)
	if limit := max(bits.OnesCount64(all)-pinFree, 0); len(buf) > limit {
		buf = buf[:limit]
	}
	if bank == bankFP && e.m.vectorLock != 0 && e.hasVector {
		// Vectors avoid the vectorLock registers, so pinFree of the others
		// stay unpinned too.
		room := bits.OnesCount64(all&^e.m.vectorLock) - pinFree
		buf = slices.DeleteFunc(buf, func(r int8) bool {
			if e.m.vectorLock&regBit(r) != 0 {
				return false
			}
			room--
			return room < 0
		})
	}
	return buf
}

// partActive reports whether Var part p is declared and its region entered
// at position pos.
func (e *baselineEngine) partActive(p int32, pos uint32) bool {
	v := &e.vars[e.partVar[p]]
	if v.immutable || int32(pos) <= v.decl {
		return false
	}
	if v.region == 0 {
		return true
	}
	index, ok := e.scopeIndex[int(v.region)]
	if !ok {
		return false
	}
	s := &e.scopes[index]
	return s.enter < int32(pos) && int32(pos) < s.position
}

func (a *baselineAllocState) liveOutHas(v uint32) bool {
	if v >= a.nrec || a.words == 0 {
		return false
	}
	x := a.xid[v]
	return x >= 0 && a.liveOut[x/64]&(1<<(x%64)) != 0
}

// touch records a use of v at pos during the backward pass and returns the
// use that follows it.
func (e *baselineEngine) touch(v uint32, pos uint32) uint32 {
	a := &e.alloc
	if a.vstamp[v] != a.stamp {
		a.vstamp[v] = a.stamp
		a.vs[v].next = noValue
		if a.liveOutHas(v) {
			a.vs[v].next = farUse
		}
	}
	prev := a.vs[v].next
	a.vs[v].next = pos
	return prev
}

// link is touch for an operand of record i that also records whether the
// use reads the floating-point bank (fp is vfFPUse or 0).
func (e *baselineEngine) link(v, i uint32, fp uint8) uint32 {
	a := &e.alloc
	if a.vstamp[v] != a.stamp {
		prev := e.touch(v, i)
		a.vs[v].fl = a.vs[v].fl&^vfFPUse | fp
		return prev
	}
	s := &a.vs[v]
	prev := s.next
	s.next, s.fl = i, s.fl&^vfFPUse|fp
	return prev
}

// fpUse returns vfFPUse when bit k of r.fpu is set.
func fpUse(r *bRec, k uint) uint8 { return (r.fpu >> k & 1) * vfFPUse }

func (e *baselineEngine) allocBlock(b int32) error {
	a := &e.alloc
	blk := &e.blocks[b]
	a.block = b
	a.stamp++
	// Live-out cross-block values.
	if a.words != 0 {
		out := a.liveOut
		clear(out)
		var buf [2]int32
		for _, s := range e.successors(int(b), &buf) {
			in := a.liveIn[int(s)*a.words : (int(s)+1)*a.words]
			for w := range out {
				out[w] |= in[w]
			}
		}
	}
	if !blk.fixed && (b != 0 || e.entryLoops()) {
		e.fixDefault(b)
	}
	if a.pinAround && blk.calls && a.pinned&bankMaskGP != 0 {
		e.markLiveCallPins(b)
	}
	e.resolveVars(b)
	a.castFor, a.readsFor = noValue, noValue
	if blk.casts && !e.options.Harden {
		// Hardened bounds checks find their clamp by the compared value's
		// identity (clampsIndex).
		e.forwardCasts(b)
	}
	if blk.term == ir.TermBranch && !e.options.Harden {
		if e.archID == archARM64 {
			e.signTests(b)
		}
		e.wordCompares(b)
	}
	e.nextUses(b)
	if e.skipInit {
		e.deadPinnedSets(b)
	}
	e.enterBlock(b)
	end := blk.end
	if blk.term == ir.TermAccess {
		end--
	}
	for i := blk.first; i < end; i++ {
		if allocationCheckEnabled {
			e.allocationRecord(i)
		}
		// Constants are materialized at their uses. Dead pure records have
		// no linked operand uses (nextUses). Keep both visible to the checker.
		if o := e.recs[i].op; o == ir.OpConst || (baselineShapes[o].pure && a.vs[i].next == noValue) {
			continue
		}
		if err := e.lowerRecord(i); err != nil {
			return err
		}
	}
	if blk.term == ir.TermAccess {
		if err := e.lowerAccess(b); err != nil {
			return err
		}
	}
	if a.vpinned != 0 {
		e.reloadVectors(a.vend[b] &^ a.vvalid)
	}
	if err := e.terminate(b); err != nil {
		return err
	}
	for _, p := range a.touched {
		a.varCur[p], a.varDirty[p] = noValue, false
	}
	for _, p := range a.cached {
		a.varCur[p], a.varDirty[p] = noValue, false
	}
	return nil
}

// resolveVars turns every OpGet of the block into a copy of the Var's
// content: a value Set earlier in the block, the part's entry content, or a
// capture's initial value. Repeated reads of a label parameter become copies.
func (e *baselineEngine) resolveVars(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	a.touched = a.touched[:0]
	a.paramVal = growUint32(a.paramVal, int(blk.nparams))
	for j := range a.paramVal {
		a.paramVal[j] = noValue
	}
	if !blk.vars {
		return
	}
	first := blk.first
	// fwd returns the source of a copy made earlier in the block. Uses in
	// the block read the source itself: the copy is materialized only for
	// uses in later blocks, and the source's own lifetime covers the rest.
	// A source that a Set later displaces from its register or home is
	// moved out first (setVar, vacate), so its value stays available.
	fwd := func(v uint32) uint32 {
		if v >= first && v < blk.end && e.recs[v].op == bOpCopy {
			return e.recs[v].a
		}
		return v
	}
	for i := first; i < blk.end; i++ {
		r := &e.recs[i]
		switch r.op {
		case ir.OpGet:
			v := &e.vars[r.x]
			r.op = bOpCopy
			if v.immutable {
				r.a = v.initial[r.imm]
				continue
			}
			p := v.part + int32(r.imm)
			e.touchPart(p)
			r.a = a.endCur[p]
			continue
		case ir.OpLabelParam:
			if j := r.imm; a.paramVal[j] == noValue {
				a.paramVal[j] = i
			} else {
				r.op, r.a = bOpCopy, a.paramVal[j]
			}
			continue
		case ir.OpCallC, ir.OpCallGo, ir.OpSyscall, ir.OpCheckpointStart:
			args := e.args[r.x : r.x+uint32(r.n)]
			for k, x := range args {
				args[k] = fwd(x)
			}
			continue
		}
		switch baselineShapes[r.op].operands {
		case 3:
			r.c = fwd(r.c)
			fallthrough
		case 2:
			r.b = fwd(r.b)
			fallthrough
		case 1:
			r.a = fwd(r.a)
		}
		if r.op == ir.OpSet {
			p := e.vars[r.x].part + int32(r.imm)
			e.touchPart(p)
			a.endCur[p] = r.a
		}
	}
	// The terminator's operands.
	switch blk.term {
	case ir.TermJump, ir.TermBranch, ir.TermTailCall, ir.TermSwitch, ir.TermResume:
		for k, x := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			e.args[int(blk.argStart)+k] = fwd(x)
		}
		if blk.term == ir.TermBranch {
			for k, x := range e.args[blk.argOther : blk.argOther+blk.nOther] {
				e.args[int(blk.argOther)+k] = fwd(x)
			}
			work := append(a.stack[:0], blk.pred)
			for len(work) != 0 {
				p := &e.preds[work[len(work)-1]]
				work = work[:len(work)-1]
				switch p.kind {
				case ir.PredicateCompare:
					p.value = fwd(p.value)
					if p.withValue {
						p.other = fwd(p.other)
					}
				case ir.PredicateNot:
					work = append(work, p.left)
				default:
					work = append(work, p.right, p.left)
				}
			}
			a.stack = work[:0]
		}
	case ir.TermReturn:
		blk.result = fwd(blk.result)
		parts := e.returnParts(blk)
		for k, v := range parts {
			parts[k] = fwd(v)
		}
	default:
		// An access step: both edges' arguments (fault_access.go).
		if blk.term == ir.TermAccess {
			for _, args := range [2][]uint32{e.args[blk.argStart : blk.argStart+blk.nArgs], e.args[blk.argOther : blk.argOther+blk.nOther]} {
				for k, x := range args {
					args[k] = fwd(x)
				}
			}
		}
	}
	if blk.term == ir.TermSwitch {
		blk.result = fwd(blk.result)
	}
}

// castWidens reports whether r is an OpCastUnsigned to at least its
// operand's width of a general scalar: narrow values are kept zero-extended,
// so the result's register image is the operand's. On 386 a 64-bit result
// is a register pair, a comparison's 0 or 1 keeps its own rules (sourceBits,
// flagAlias), and a constant keeps the register its cast gives it, which an
// address too far for a displacement folds as an index (foldsIntoNext).
func (e *baselineEngine) castWidens(r *bRec) bool {
	if r.op != ir.OpCastUnsigned || e.m.wide || r.bits < e.valueBits(r.a) {
		return false
	}
	if v := r.a; v < uint32(len(e.recs)) {
		s := &e.recs[v]
		return s.op != ir.OpCompare && s.op != ir.OpFCompare && s.op != ir.OpConst && s.fl&rfDefFP == 0 && !isVectorRecord(s.op)
	}
	return true
}

// forwardCasts makes the readers in block b of a widening cast (castWidens)
// read its operand instead when their result depends only on the operands'
// register images: arithmetic, comparisons, conversions between widths,
// addresses and branch comparisons. The cast then dies and emits no move. Sets, calls, edge
// arguments, results and stored values keep reading the cast, whose width
// their homes and spills follow.
func (e *baselineEngine) forwardCasts(b int32) {
	blk := &e.blocks[b]
	src := func(v uint32) uint32 {
		for v >= blk.first && v < blk.end && e.recs[v].op == ir.OpCastUnsigned && e.castWidens(&e.recs[v]) {
			v = e.recs[v].a
		}
		return v
	}
	// low reads the operand of a narrowing cast (castNarrows) in place of
	// the cast, for a reader that reads only the low 32 bits of it, when
	// the cast then dies (markLowCasts).
	narrow := !e.options.Harden && !e.m.wide && e.markLowCasts(blk, src)
	low := func(r *bRec, slot int, v uint32) uint32 {
		if narrow && v >= blk.first && v < blk.end && e.alloc.castOK[v-blk.first] == 1 && e.lowReader(r, slot) {
			return e.recs[v].a
		}
		return v
	}
	for i := blk.first; i < blk.end; i++ {
		switch r := &e.recs[i]; r.op {
		case ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul, ir.OpAddScaled, ir.OpCompare:
			r.a, r.b = src(r.a), src(r.b)
			if narrow {
				r.a, r.b = low(r, 0, r.a), low(r, 1, r.b)
			}
		case ir.OpSignExtend:
			r.a = src(r.a)
			if narrow {
				r.a = low(r, 0, r.a)
			}
			if r.bits >= e.valueBits(r.a) && r.imm > uint64(e.valueBits(r.a)) && r.imm < 64 {
				// The operand, narrower than the extension's source
				// width, is zero-extended: its sign bit is clear, and
				// the extension is a widening cast.
				r.op, r.imm = ir.OpCastUnsigned, 0
			}
		case ir.OpShiftLeft:
			r.a = src(r.a)
			if narrow {
				r.a = low(r, 0, r.a)
			}
		case bOpInsert:
			r.a, r.b = src(r.a), src(r.b)
			if narrow {
				r.a, r.b = low(r, 0, r.a), low(r, 1, r.b)
			}
		case ir.OpCastUnsigned:
			if e.narrowOperation(blk, i, r, narrow) {
				break
			}
			r.a = src(r.a)
			if narrow {
				r.a = low(r, 0, r.a)
			}
		case ir.OpStore8, ir.OpStore16, ir.OpStore32:
			r.a = src(r.a)
			if narrow {
				r.b = low(r, 1, r.b)
			}
		case ir.OpShiftRight, ir.OpShiftRightArithmetic,
			ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore64:
			r.a = src(r.a)
		}
	}
	if blk.term != ir.TermBranch {
		return
	}
	a := &e.alloc
	work := append(a.stack[:0], blk.pred)
	for len(work) != 0 {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
			p.value = src(p.value)
			if p.withValue {
				p.other = src(p.other)
			}
		case ir.PredicateNot:
			work = append(work, p.left)
		default:
			work = append(work, p.right, p.left)
		}
	}
	a.stack = work[:0]
}

// signTests makes each leaf of block b's branch that compares a 64-bit sign
// extension of a narrower value in the block with zero by BranchLess or
// BranchGreaterEqual test that value's sign bit instead (signBits): TBNZ
// or TBZ on its register, which needs no extension. The extension then
// dies when nothing else reads it. Leaves that mirror an operation's flags
// (hasAnchor, overflow tests) keep their form, and so do 32-bit tests of an
// operation whose flags hold the sign. It also applies bitTest to each leaf.
func (e *baselineEngine) signTests(b int32) {
	blk := &e.blocks[b]
	a := &e.alloc
	work := append(a.stack[:0], blk.pred)
	for len(work) != 0 {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
			if e.optimizeARM64() {
				e.forwardFloatTest(p, blk)
				if !p.hasAnchor && !p.flagOnly && p.bit == 0 && p.signBits == 0 && (p.cond == ir.BranchLess || p.cond == ir.BranchGreaterEqual) && (p.withValue && e.isConst(p.other) && e.recs[p.other].fl&rfSymbol == 0 && e.recs[p.other].imm == 128 || !p.withValue && p.imm == 128) {
					v := p.value
					for v >= blk.first && v < blk.end {
						r := e.recs[v]
						if (r.op == ir.OpSignExtend && r.imm == 32 || r.op == ir.OpCastUnsigned && r.bits == 32) && r.a < v {
							v = r.a
							continue
						}
						if r.op == ir.OpLoad8 {
							if p.cond == ir.BranchLess {
								p.cond = ir.BranchEqual
							} else {
								p.cond = ir.BranchNotEqual
							}
							p.value, p.bit, p.withValue, p.imm, p.word = v, 8, false, 0, false
						}
						break
					}
					if p.bit != 0 {
						continue
					}
				}

			}
			if e.bitTest(p, blk) {
				continue
			}
			v := p.value
			if p.hasAnchor || p.signBits != 0 || p.cond != ir.BranchLess && p.cond != ir.BranchGreaterEqual || v < blk.first || v >= blk.end {
				continue
			}
			if p.withValue && (!e.isConst(p.other) || e.recs[p.other].fl&rfSymbol != 0 || e.recs[p.other].imm != 0) || !p.withValue && p.imm != 0 {
				continue
			}
			r := &e.recs[v]
			if r.op != ir.OpSignExtend || r.bits != 64 || r.imm < 1 || r.imm >= 64 {
				continue
			}
			if x := r.a; r.imm == 32 && x >= blk.first && x < blk.end {
				// A 32-bit ADDS, SUBS or ANDS sets N from bit 31, which
				// flag reuse (arithmeticFlagBranch) branches on.
				if o := e.recs[x].op; (o == ir.OpAdd || o == ir.OpSub || o == ir.OpAnd) && e.recs[x].bits == 32 {
					continue
				}
			}
			p.value, p.signBits, p.withValue, p.imm = r.a, uint8(r.imm), false, 0
		case ir.PredicateNot:
			work = append(work, p.left)
		default:
			work = append(work, p.right, p.left)
		}
	}
	a.stack = work[:0]
}

// forwardFloatTest bypasses a redundant comparison with zero and an
// optional unsigned cast. FCompare already produces 0 or 1. Keep its
// condition intact (including unordered cases) and let nextUses decide
// whether other readers still need either intermediate value.
func (e *baselineEngine) forwardFloatTest(p *bPred, blk *bBlock) {
	if p.withValue || p.imm != 0 || p.hasAnchor || p.flagOnly || p.bit != 0 || p.signBits != 0 || p.word ||
		p.cond != ir.BranchEqual && p.cond != ir.BranchNotEqual || p.value < blk.first || p.value >= blk.end {
		return
	}
	r := &e.recs[p.value]
	if r.op == ir.OpCastUnsigned && r.a >= blk.first && r.a < blk.end {
		r = &e.recs[r.a]
	}
	if r.op != ir.OpCompare || ir.BranchCondition(r.imm) != ir.BranchNotEqual ||
		!e.isConst(r.b) || e.recs[r.b].fl&rfSymbol != 0 || e.recs[r.b].imm != 0 {
		return
	}
	if r.a >= blk.first && r.a < blk.end && e.recs[r.a].op == ir.OpFCompare {
		p.value = r.a
	}
}

// bitTest makes leaf p of block blk's branch, if it compares an OpAnd of a
// value and a constant with a single bit set, in the block, with zero for
// equality or inequality, test that bit of the value instead (bit): TBZ or
// TBNZ on its register. The AND then dies when nothing else reads it. It
// reports whether it did. Leaves that mirror an operation's flags
// (hasAnchor, overflow tests) keep their form.
func (e *baselineEngine) bitTest(p *bPred, blk *bBlock) bool {
	v := p.value
	if p.hasAnchor || p.flagOnly || p.signBits != 0 || p.bit != 0 || p.word || p.cond != ir.BranchEqual && p.cond != ir.BranchNotEqual || v < blk.first || v >= blk.end {
		return false
	}
	if p.withValue && (!e.isConst(p.other) || e.recs[p.other].fl&rfSymbol != 0 || e.recs[p.other].imm != 0) || !p.withValue && p.imm != 0 {
		return false
	}
	r := &e.recs[v]
	if r.op != ir.OpAnd || r.bits != 32 && r.bits != 64 {
		return false
	}
	x, c := r.a, r.b
	if !e.isConst(c) || e.recs[c].fl&rfSymbol != 0 {
		x, c = r.b, r.a
	}
	if !e.isConst(c) || e.recs[c].fl&rfSymbol != 0 || e.isConst(x) || e.valueBits(x) != r.bits {
		return false
	}
	mask := e.recs[c].imm
	if r.bits == 32 {
		mask &= 1<<32 - 1
	}
	if bits.OnesCount64(mask) != 1 {
		return false
	}
	if mask == 1 && x >= blk.first && x < blk.end && e.recs[x].op == ir.OpFCompare {
		// An FP compare is 0 or 1, so its bit 0 is the compare itself: the
		// leaf tests it against zero, which deferCompares can fuse.
		p.value, p.withValue, p.imm = x, false, 0
		return true
	}
	p.value, p.bit, p.withValue, p.imm = x, uint8(bits.TrailingZeros64(mask))+1, false, 0
	return true
}

// wordCompares makes each leaf of block b's branch that compares a 64-bit
// sign extension of a 32-bit value in the block with another one, or with a
// constant in the signed 32-bit range, compare the 32-bit values instead:
// sign extension keeps equality and both orders. On arm64, amd64 and
// ppc64le the leaf compares the registers' low words (word), except that an
// arm64 test against zero for equality branches on the W register (CBZ,
// CBNZ); on 386 the values are 32-bit registers. riscv64 and loong64 have
// no word compare: their equality and unsigned leaves compare the values'
// zero-extended register images, and their signed leaves keep the
// extensions. The extensions die when nothing else reads them.
func (e *baselineEngine) wordCompares(b int32) {
	blk := &e.blocks[b]
	a := &e.alloc
	words := e.hasWordCompare()
	native := e.target.architecture == "386"
	work := append(a.stack[:0], blk.pred)
	for len(work) != 0 {
		p := &e.preds[work[len(work)-1]]
		work = work[:len(work)-1]
		switch p.kind {
		case ir.PredicateCompare:
			if p.hasAnchor || p.flagOnly || p.signBits != 0 || p.bit != 0 || p.word {
				continue
			}
			x, signKind, ok := e.wordSource(blk, p.value)
			if !ok && words {
				x, signKind, ok = e.lowSource(blk, p.value)
			}
			if !ok {
				continue
			}
			signed := p.cond == ir.BranchLess || p.cond == ir.BranchLessEqual || p.cond == ir.BranchGreater || p.cond == ir.BranchGreaterEqual
			if signed && !words && !native {
				continue
			}
			if !signKind && signed {
				// A signed order of zero-extended images is unsigned.
				continue
			}
			var y uint32
			var c int64
			pair := false
			switch {
			case !p.withValue:
				c = p.imm
			case e.isConst(p.other) && e.recs[p.other].fl&rfSymbol == 0:
				c = int64(e.recs[p.other].imm)
			default:
				var ky bool
				if y, ky, pair = e.wordSource(blk, p.other); !pair && words {
					y, ky, pair = e.lowSource(blk, p.other)
				}
				if !pair || ky != signKind {
					if pair || signKind || !words || p.other >= uint32(len(e.recs)) || !e.zeroImage(p.other) {
						continue
					}
					// A zero-extended operand of at most 32 bits pairs
					// with a narrowing cast.
					y, pair = p.other, true
				}
			}
			if !pair && (signKind && int64(int32(c)) != c || !signKind && uint64(c) > 0xffffffff) {
				continue
			}
			if !pair && c == 0 && x >= blk.first && x < blk.end {
				// A 32-bit ADDS, SUBS or ANDS sets the flags of x, which
				// flag reuse (arithmeticFlagBranch) branches on, as
				// signTests leaves it.
				if o := e.recs[x].op; (o == ir.OpAdd || o == ir.OpSub || o == ir.OpAnd) && e.recs[x].bits == 32 {
					continue
				}
			}
			p.value = x
			if pair {
				p.other = y
			} else {
				p.withValue = false
				// A word compare reads c's low 32 bits; an image compare
				// the 32-bit value zero-extended.
				p.imm = int64(int32(c))
				if !words && !native {
					p.imm = int64(uint32(c))
				}
			}
			zeroTest := !pair && c == 0 && (p.cond == ir.BranchEqual || p.cond == ir.BranchNotEqual)
			p.word = words && !(e.archID == archARM64 && zeroTest && signKind)
		case ir.PredicateNot:
			work = append(work, p.left)
		default:
			work = append(work, p.right, p.left)
		}
	}
	a.stack = work[:0]
}

// wordSource returns the 32-bit value that v, a 64-bit sign extension of it
// in block blk, extends.
func (e *baselineEngine) wordSource(blk *bBlock, v uint32) (uint32, bool, bool) {
	if v < blk.first || v >= blk.end {
		return 0, false, false
	}
	r := &e.recs[v]
	if r.op != ir.OpSignExtend || r.bits != 64 {
		return 0, false, false
	}
	if r.imm != 32 {
		// Merged with a 32-bit extension of the same block (instruction):
		// that one is the 32-bit value, in a W register (SBFM on arm64 and
		// MOVSX r32 on amd64, which zero the upper half; the other targets
		// save nothing).
		if s := r.x - 1; r.x != 0 && s < v && s >= blk.first && (e.archID == archARM64 || e.archID == archAMD64) {
			if q := &e.recs[s]; q.op == ir.OpSignExtend && q.bits == 32 && q.a == r.a {
				return s, true, true
			}
		}
		return 0, false, false
	}
	if e.valueBits(r.a) != 32 {
		return 0, false, false
	}
	return r.a, true, true
}

func (e *baselineEngine) touchPart(p int32) {
	a := &e.alloc
	if a.pstamp[p] != a.stamp {
		a.pstamp[p] = a.stamp
		a.endCur[p] = a.pseudo(p)
		a.touched = append(a.touched, p)
	}
}

// endParts lists the unpinned parts whose content an edge may transfer:
// those touched in the block and those cached at its entry.
func (e *baselineEngine) forEachEndPart(b int32, f func(p int32)) {
	a := &e.alloc
	blk := &e.blocks[b]
	for _, p := range a.touched {
		if e.pinAt(p, b) < 0 && e.partActive(p, blk.end) {
			f(p)
		}
	}
	for _, p := range a.cached {
		if a.pstamp[p] != a.stamp && e.pinAt(p, b) < 0 && e.partActive(p, blk.end) {
			f(p)
		}
	}
}

// nextUses runs the block's backward pass: next uses for every operand, and
// the bank of each value's first use.
func (e *baselineEngine) nextUses(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	T := blk.end
	// Entry-cached parts are known before the pass; mark them so their
	// pseudo values get uses at the terminator.
	a.cached = a.cached[:0]
	if blk.stateStart >= 0 {
		for _, en := range a.states[blk.stateStart : blk.stateStart+blk.stateN] {
			if en.kind == ePart {
				a.cached = append(a.cached, int32(en.id))
			}
		}
	}
	// The block's own values start without uses; the terminator and the
	// backward pass then link their uses.
	vs, vstamp, stamp := a.vs, a.vstamp, a.stamp
	for i := blk.first; i < blk.end; i++ {
		vstamp[i] = stamp
		vs[i].next = noValue
	}
	if a.words != 0 {
		for i := blk.first; i < blk.end; i++ {
			if a.liveOutHas(i) {
				vs[i].next = farUse
			}
		}
	}
	switch blk.term {
	case ir.TermJump:
		for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			e.touch(v, T)
		}
	case ir.TermBranch:
		for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			e.touch(v, T)
		}
		for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
			e.touch(v, T)
		}
		e.markOverflowLeaves(b, T)
		e.predicateUses(blk.pred, func(v uint32) error { e.touch(v, T); return nil })
		if e.deferFloat {
			e.deferCompares(b)
		}
	case ir.TermReturn:
		if blk.result != noValue {
			e.touch(blk.result, T)
		}
		for _, v := range e.returnParts(blk)[min(blk.nRes, 1):] {
			e.touch(v, T)
		}
	case ir.TermTailCall, ir.TermResume:
		for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			e.touch(v, T)
		}
	case ir.TermSwitch:
		for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			e.touch(v, T)
		}
		e.touch(blk.result, T)
	default:
		// An access step: both edges' arguments (fault_access.go).
		if blk.term == ir.TermAccess {
			for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
				e.touch(v, T)
			}
			for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
				e.touch(v, T)
			}
		}
	}
	if blk.term != ir.TermReturn && blk.term != ir.TermTailCall && blk.term != ir.TermResume {
		e.forEachEndPart(b, func(p int32) {
			if !e.partLiveOut(b, p) {
				return
			}
			c := a.pseudo(p)
			if a.pstamp[p] == a.stamp {
				c = a.endCur[p]
			}
			e.touch(c, T)
		})
	}
	n := int(blk.end - blk.first)
	a.nu = growUint32(a.nu, 3*n)
	nu := a.nu
	for i := blk.end; i > blk.first; {
		i--
		r := &e.recs[i]
		k := 3 * int(i-blk.first)
		shape := &baselineShapes[r.op]
		if r.fl&rfDeferred != 0 {
			if vs[i].next == T {
				continue // its operands' uses are at the terminator
			}
			r.fl &^= rfDeferred
		}
		if r.fl&rfFlagOnly != 0 {
			if vs[i].next == T || vs[i].next == noValue {
				// Only the overflow test reads it, from the flags: no code,
				// and its operands get no use here (lowerRecord skips it).
				vs[i].next = noValue
				continue
			}
			r.fl &^= rfFlagOnly
		}
		if shape.pure && vs[i].next == noValue {
			// A dead pure record emits nothing, and its operands get no
			// use here (lowerRecord skips it): a chain of adds that
			// displaced accesses no longer read dies whole.
			continue
		}
		// A repeated operand shares its first occurrence's next use.
		if n := shape.operands; n != 0 {
			if v := r.a; vstamp[v] == stamp {
				s := &vs[v]
				nu[k], s.next, s.fl = s.next, i, s.fl&^vfFPUse|fpUse(r, 0)
			} else {
				nu[k] = e.link(v, i, fpUse(r, 0))
			}
			if n >= 2 {
				if v := r.b; v == r.a {
					nu[k+1] = nu[k]
				} else if vstamp[v] == stamp {
					s := &vs[v]
					nu[k+1], s.next, s.fl = s.next, i, s.fl&^vfFPUse|fpUse(r, 1)
				} else {
					nu[k+1] = e.link(v, i, fpUse(r, 1))
				}
				if n == 3 {
					switch r.c {
					case r.a:
						nu[k+2] = nu[k]
					case r.b:
						nu[k+2] = nu[k+1]
					default:
						nu[k+2] = e.link(r.c, i, fpUse(r, 2))
					}
				}
			}
		}
		if shape.call {
			args := e.args[r.x : r.x+uint32(r.n)]
			for j, v := range args {
				dup := -1
				for q := 0; q < j; q++ {
					if args[q] == v {
						dup = q
						break
					}
				}
				if dup >= 0 {
					a.argNu[int(r.x)+j] = a.argNu[int(r.x)+dup]
					continue
				}
				a.argNu[int(r.x)+j] = e.touch(v, i)
				a.vs[v].fl &^= vfFPUse
			}
		}
	}
}

// emptyRegVal is a register file holding no value; copying it is faster
// than storing each entry.
var emptyRegVal = func() (r [64]uint32) {
	for i := range r {
		r[i] = noValue
	}
	return r
}()

// enterBlock sets up the register file from the block's entry state.
func (e *baselineEngine) enterBlock(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	a.regVal = emptyRegVal
	a.folded, a.shifted, a.extended, a.selectOnly = noValue, noValue, noValue, noValue
	a.free = e.m.allocatable &^ a.pinned
	a.poolFree = append(a.poolFree[:0], a.pool...)
	a.vpoolFree = append(a.vpoolFree[:0], a.vpool...)
	if b == 0 {
		e.pinConsts()
	}
	if b != 0 || e.entryLoops() {
		// The entry block's label follows the prologue.
		label := bPhys{k: pkLabel, imm: uint64(blk.label)}
		if blk.async {
			label.sub = bLabelAsyncSafe
		}
		e.put(label)
	}
	if a.vpinned != 0 {
		a.vvalid = a.vin[b] &^ a.vstart[b]
		e.reloadVectors(a.vstart[b])
	}
	// Live-in values start in their homes unless the state says otherwise.
	if a.words != 0 {
		in := a.liveIn[int(b)*a.words : (int(b)+1)*a.words]
		for w, word := range in {
			for word != 0 {
				x := w*64 + bits.TrailingZeros64(word)
				word &= word - 1
				v := a.cross[x]
				a.vs[v].reg = noReg
				if !e.fixedValue(v) && (blk.deflt || a.vs[v].fl&vfHome != 0) {
					// Every edge into the block stores the value
					// unless the entry state keeps it in a register.
					e.homeOf(v)
					a.vs[v].fl |= vfStored
				}
				if a.vstamp[v] != a.stamp {
					a.vstamp[v] = a.stamp
					a.vs[v].next = noValue
					if a.liveOutHas(v) {
						a.vs[v].next = farUse
					}
				}
			}
		}
	}
	if s, ok := e.arch.(baselineStackArch); ok && b == 0 {
		s.enterParams(e)
	} else if b == 0 && e.floatEntry.floats != 0 {
		e.enterFloatParams()
	} else if b == 0 {
		for k, v := range e.params {
			if k >= len(e.m.params) {
				break
			}
			r := e.m.params[k]
			if a.vs[v].next == noValue || a.vstamp[v] != a.stamp {
				continue
			}
			e.bind(v, r)
			if bits := e.recs[v].bits; bits < 64 && !e.entryExtended() && !e.lowBitsOnly(v) {
				// Callers need not extend narrow arguments.
				e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: bits, a: r, b: r, d: 64})
			}
			e.defined(v)
		}
	} else {
		for _, en := range a.states[blk.stateStart : blk.stateStart+blk.stateN] {
			switch en.kind {
			case eParam:
				v := a.paramVal[en.id]
				if v == noValue || a.vstamp[v] != a.stamp || a.vs[v].next == noValue {
					continue
				}
				if en.loc < bSlotLoc {
					e.bind(v, int8(en.loc))
					e.defined(v)
				} else {
					s := &a.vs[v]
					s.slot, s.fl = int32(en.loc-bSlotLoc), s.fl|vfStored
					if a.xid[v] >= 0 {
						s.fl |= vfHome
					}
				}
			case eValue:
				v := en.id
				// The register is authoritative; the home is valid only
				// where the state promises it.
				a.vs[v].fl &^= vfStored
				if en.stored {
					a.vs[v].fl |= vfStored
				}
				if a.vs[v].next != noValue {
					e.bind(v, int8(en.loc))
				}
			case ePart:
				p := int32(en.id)
				pv := a.pseudo(p)
				a.vs[pv] = bVal{next: a.vs[pv].next, slot: -1, vpart: p, reg: noReg}
				// The home does not hold a cached part's content.
				a.occupant[p] = noValue
				if a.vstamp[pv] != a.stamp {
					a.vstamp[pv] = a.stamp
					a.vs[pv].next = noValue
				}
				if a.vs[pv].next != noValue {
					e.bind(pv, int8(en.loc))
					a.varCur[p], a.varDirty[p] = pv, !en.stored
					if en.stored {
						// The home holds the content too (edge).
						a.vs[pv].slot, a.vs[pv].fl = e.varHomeOf(p), vfStored
						a.occupant[p] = pv
					}
				}
			}
		}
	}
	// Pinned parts' entry content lives in the pinned register; uncached
	// parts read their home.
	for _, p := range a.touched {
		pv := a.pseudo(p)
		if a.vs[pv].reg >= 0 && a.regVal[a.vs[pv].reg] == pv {
			continue
		}
		next := a.vs[pv].next
		if a.vstamp[pv] != a.stamp {
			next = noValue
		}
		a.vs[pv] = bVal{next: next, slot: -1, vpart: p, reg: noReg}
		if next == noValue {
			continue
		}
		if r := e.pinAt(p, b); r >= 0 {
			a.regVal[r], a.vs[pv].reg = pv, r
			continue
		}
		// The home is the entry content's only copy: a write-back to it
		// first moves the content out if it is still needed.
		a.vs[pv].slot, a.vs[pv].fl = e.varHomeOf(p), vfStored
		a.occupant[p] = pv
	}
}

// fixDefault fixes the entry state of a block no edge has reached yet:
// parameters in registers, everything else in homes.
func (e *baselineEngine) fixDefault(b int32) {
	a := &e.alloc
	blk := &e.blocks[b]
	blk.stateStart = int32(len(a.states))
	taken := uint64(0)
	for j := int32(0); j < blk.nparams; j++ {
		vector := e.labelParamVector(b, j)
		if vector && e.vectorHomesAt(b) {
			a.states = append(a.states, bEntry{kind: eParam, id: uint32(j), loc: int16(bSlotLoc + e.vectorSlot())})
			continue
		}
		a.states = append(a.states, bEntry{kind: eParam, id: uint32(j), loc: e.pickLocation(e.labelParamBank(b, j), taken, vector)})
		if l := a.states[len(a.states)-1].loc; l < bSlotLoc {
			taken |= regBit(int8(l))
		}
	}
	blk.stateN = int32(len(a.states)) - blk.stateStart
	blk.fixed, blk.deflt = true, true
}

// labelParamVector reports whether block b's parameter j is a vector.
func (e *baselineEngine) labelParamVector(b, j int32) bool {
	if !e.nativeVectors {
		return false
	}
	blk := &e.blocks[b]
	for i := blk.first; i < blk.end; i++ {
		if r := &e.recs[i]; r.op == ir.OpLabelParam && r.imm == uint64(j) {
			return r.bits == 128
		}
	}
	return false
}

// labelParamBank returns the bank of block b's parameter j: general, unless
// the model keeps 64-bit values in the floating-point bank and the block
// reads the parameter as one.
func (e *baselineEngine) labelParamBank(b, j int32) uint8 {
	if !e.m.wide {
		return bankGP
	}
	blk := &e.blocks[b]
	for i := blk.first; i < blk.end; i++ {
		if r := &e.recs[i]; r.op == ir.OpLabelParam && r.imm == uint64(j) && r.fl&rfDefFP != 0 {
			return bankFP
		}
	}
	return bankGP
}

// pickLocation picks a register of bank not in taken, preferring free ones,
// or a new slot. With a wide model, a general register cannot hold a value of
// the floating-point bank. A vector takes an FP register outside the model's
// vectorLock, or a 16-byte slot pair.
func (e *baselineEngine) pickLocation(bank uint8, taken uint64, vector bool) int16 {
	a := &e.alloc
	if vector {
		mask := e.m.allocatable &^ a.pinned &^ taken &^ e.m.vectorLock & bankMask(bankFP)
		for _, m := range [...]uint64{a.free & mask, mask} {
			if m != 0 {
				return int16(bits.TrailingZeros64(m))
			}
		}
		return int16(bSlotLoc + e.vectorSlot())
	}
	mask := e.m.allocatable &^ a.pinned &^ taken
	bankMask := uint64(0xFFFFFFFF)
	if bank == bankFP {
		bankMask <<= 32
	}
	candidates := [...]uint64{a.free & mask & bankMask, mask & bankMask, a.free & mask, mask}
	n := len(candidates)
	if e.m.wide && bank == bankFP {
		n = 2
	}
	for _, m := range candidates[:n] {
		if m != 0 {
			return int16(bits.TrailingZeros64(m))
		}
	}
	return int16(bSlotLoc + e.newSlot())
}

func (e *baselineEngine) newSlot() int32 {
	s := e.alloc.nslots
	e.alloc.nslots++
	return s
}

// fixState fixes block t's entry state at its first arriving edge, from the
// current locations of the edge's arguments, the live-in values and the
// cached Var parts.
func (e *baselineEngine) fixState(t int32, args []uint32) {
	a := &e.alloc
	tb := &e.blocks[t]
	tb.stateStart = int32(len(a.states))
	taken := uint64(0)
	// A marked ppc64le block takes every vector in memory
	// (vectorHomesAt).
	homes := e.vectorHomesAt(t)
	for j, v := range args {
		s := &a.vs[v]
		loc := int16(-1)
		if homes && e.isVector(v) {
			loc = int16(bSlotLoc + e.vectorSlot())
		} else if s.reg >= 0 && taken&regBit(s.reg) == 0 && a.pinned&regBit(s.reg) == 0 {
			loc = int16(s.reg)
		} else {
			bank := bankGP
			if s.reg >= 0 {
				bank = regBank(s.reg)
			} else if e.defFP(v) {
				bank = bankFP
			}
			loc = e.pickLocation(bank, taken, e.isVector(v))
		}
		if loc < bSlotLoc {
			taken |= regBit(int8(loc))
		}
		a.states = append(a.states, bEntry{kind: eParam, id: uint32(j), loc: loc})
	}
	if a.words != 0 {
		in := a.liveIn[int(t)*a.words : (int(t)+1)*a.words]
		for w, word := range in {
			for word != 0 {
				x := w*64 + bits.TrailingZeros64(word)
				word &= word - 1
				v := a.cross[x]
				if e.recs[v].op == ir.OpConst {
					continue
				}
				s := &a.vs[v]
				if s.reg < 0 || homes && e.isVector(v) {
					continue
				}
				loc := int16(s.reg)
				if taken&regBit(s.reg) != 0 || a.pinned&regBit(s.reg) != 0 {
					// Another entity holds the register: keep the value in
					// a free one rather than reloading it in the block.
					free := a.free & e.m.allocatable &^ a.pinned &^ taken & bankMask(regBank(s.reg)) &^ e.vectorLock(v)
					if free == 0 {
						continue
					}
					loc = int16(bits.TrailingZeros64(free))
				}
				taken |= regBit(int8(loc))
				a.states = append(a.states, bEntry{kind: eValue, id: v, loc: loc, stored: s.fl&vfStored != 0 && s.fl&vfHome != 0})
			}
		}
	}
	// Where another predecessor calls, the parts the block does not read
	// first stay out of caller-saved registers: that path would reload
	// each of them after its call (callJoin). No register keeps a vector
	// across a call, so a vector part the block's loop reads stays in its
	// register: the calling paths store and reload it, the others do not.
	join := e.callJoin(t)
	late := a.block > t
	reads := uint64(0)
	header := false
	// The scalar parts entering a loop with calls in caller-saved
	// registers that the loop never sets enter with their homes valid:
	// the entry edge stores each once, and the calls and the joins after
	// them drop it rather than store it on every iteration. Vector parts
	// keep their rule (callJoin).
	cleanEntry := uint64(0)
	if len(a.lparts) != 0 {
		if !a.lloops {
			e.findLoops()
		}
		if a.loopHead[t] == t && a.loopEnd[t] >= 0 && a.loopCalls[t] && a.block < t {
			cleanEntry = ^a.loopSets[t]
		}
		if h := a.loopHead[t]; h >= 0 {
			reads = a.loopReads[h]
			if h == t && a.loopCalls[h] && e.hasCall && a.pwords != 0 && e.optimizeARM64() {
				header = tb.wideDispatch() || tb.term == ir.TermBranch && (e.blocks[tb.to].wideDispatch() || e.blocks[tb.other].wideDispatch())
			}
		}
	}
	e.forEachEndPart(a.block, func(p int32) {
		if !e.partLiveIn(t, p) || !e.partActive(p, tb.first) || e.pinAt(p, t) >= 0 || homes && e.vars[e.partVar[p]].bits == 128 {
			return
		}
		c := a.varCur[p]
		if c == noValue {
			return
		}
		s := &a.vs[c]
		reg := s.reg
		if reg >= 0 && a.pinned&regBit(reg) != 0 && taken&regBit(reg) == 0 && c >= a.nrec && c != a.pseudo(p) &&
			len(a.lparts) != 0 && a.loopHead[t] >= 0 && !e.partLiveIn(a.loopHead[t], p) {
			// The part holds a copy of a pinned part's entry content, and
			// its loop sets it anew in each iteration: it crosses the edge
			// in a free register, as live-in values do, rather than to its
			// home, which the block would reload after the pinned part's
			// Set. A part the loop carries would only be stored later.
			free := a.free & e.m.allocatable &^ a.pinned &^ taken & bankMask(regBank(reg)) &^ e.vectorLock(c)
			reg = noReg
			if free != 0 {
				reg = int8(bits.TrailingZeros64(free))
			}
		}
		if reg < 0 && a.varDirty[p] && e.isConst(c) && e.vars[e.partVar[p]].bits <= 64 && !late && !e.m.wide {
			// A constant is in no register. In its home, this edge and every
			// later one would store it and the block reload it: it takes a
			// free register of its bank, leaving pinFree, which each edge
			// fills. In a function that calls, only a callee-saved one: a
			// call on the way would clobber another, so each edge would move
			// the constant into it only for the call to store it. A Go call
			// preserves none. The wide model (386) is left out: its 64-bit
			// parts belong in the FP bank (defFP), which fpVotes does not
			// say, and it never has more than pinFree registers free.
			bank := bankGP
			if a.fpVotes[p] > 0 {
				bank = bankFP
			}
			if free := a.free & e.m.allocatable &^ a.pinned &^ taken & bankMask(bank); bits.OnesCount64(free) > pinFree && !e.hasGoCall {
				if e.hasCall {
					free &= e.m.saved
				}
				if free != 0 {
					reg = int8(bits.TrailingZeros64(free))
				}
			}
		}
		if reg >= 0 && taken&regBit(reg) == 0 && a.pinned&regBit(reg) == 0 {
			// A call-heavy loop should not force every backedge to
			// reload a part just to store it at the header.
			if (late || header && e.vars[e.partVar[p]].bits != 128) && !e.partReadFirst(t, p) {
				return
			}
			if join && e.m.saved&regBit(reg) == 0 && !e.partReadFirst(t, p) && (reads&a.lbit[p] == 0 || e.vars[e.partVar[p]].bits != 128) {
				return
			}
			taken |= regBit(reg)
			// The entry content a loop entry loaded clean stays clean.
			stored := c == a.pseudo(p) && s.fl&vfStored != 0 && !a.varDirty[p]
			if cleanEntry != 0 && cleanEntry&a.lbit[p] != 0 && e.m.saved&regBit(reg) == 0 && e.vars[e.partVar[p]].bits != 128 {
				stored = true
			}
			a.states = append(a.states, bEntry{kind: ePart, id: uint32(p), loc: int16(reg), stored: stored})
		}
	})
	// A one-block loop without calls, entered from outside, leaves its body
	// the registers it needs: parts it never reads enter in their homes,
	// clean ones first, rather than the body storing and the back edge
	// reloading them on every iteration. A larger loop is often entered
	// far more often than it repeats (a decoder's goto loop), and its
	// paths need fewer registers than its busiest block.
	oneBlock := len(a.lparts) != 0 && a.loopHead[t] == t && a.loopEnd[t] == t && a.block < t && !a.loopCalls[t]
	var demand [2]int
	if oneBlock {
		demand = e.freeLoopEntry(t, tb.stateStart, taken)
	}
	// The parts a loop reads enter it in registers: those this edge has in
	// none are loaded once, here, into free ones, leaving pinFree per bank.
	// Vector parts come first. Scalar parts enter only loops without calls,
	// where no call would clobber them; one the loop never writes enters
	// clean, its home valid too, so leaving the loop stores nothing.
	if reads != 0 && a.loopHead[t] == t && a.block < t {
		free := a.free & e.m.allocatable &^ a.pinned &^ taken
		listed := uint64(0)
		for _, en := range a.states[tb.stateStart:] {
			if en.kind == ePart {
				listed |= a.lbit[en.id]
			}
		}
		for m := reads &^ listed; m != 0; m &= m - 1 {
			p := a.lparts[bits.TrailingZeros64(m)]
			if !e.partLiveIn(t, p) || !e.partActive(p, tb.first) {
				continue
			}
			mask, vector := bankMask(bankGP), e.vars[e.partVar[p]].bits == 128
			switch {
			case vector && homes:
				continue
			case vector:
				mask = bankMask(bankFP) &^ e.m.vectorLock
			case e.pinAt(p, t) >= 0 || a.loopCalls[t]:
				continue
			case a.fpVotes[p] > 0:
				mask = bankMask(bankFP)
			}
			if bits.OnesCount64(free&mask) <= pinFree {
				continue
			}
			r := int8(bits.TrailingZeros64(free & mask))
			free &^= regBit(r)
			a.states = append(a.states, bEntry{kind: ePart, id: uint32(p), loc: int16(r), stored: !vector && a.loopSets[t]&a.lbit[p] == 0})
		}
	}
	if oneBlock {
		e.loadLoopValues(t, tb.stateStart, demand)
	}
	tb.stateN = int32(len(a.states)) - tb.stateStart
	tb.fixed = true
}

// freeLoopEntry drops from one-block loop t's entry state, listed from
// start, the parts the loop does not read, clean ones first, until each
// bank has a free register for every value the block holds at once
// (blockDemand) and every value it keeps (loopValues), at most pinFree, or
// no such part is left. It returns the demand.
func (e *baselineEngine) freeLoopEntry(t, start int32, taken uint64) [2]int {
	a := &e.alloc
	states := a.states[start:]
	demand := e.blockDemand(t)
	want := demand
	e.loopValues(t, func(_ uint32, bank uint8) { want[bank]++ })
	for bank := range uint8(2) {
		mask := e.m.allocatable &^ a.pinned & bankMask(bank)
		need := min(want[bank], pinFree) - bits.OnesCount64(mask&^taken)
		for pass := 0; pass < 2 && need > 0; pass++ {
			for i := len(states) - 1; i >= 0 && need > 0; i-- {
				en := states[i]
				if en.kind != ePart || en.loc < 0 || en.loc >= bSlotLoc || mask&regBit(int8(en.loc)) == 0 ||
					a.lbit[en.id] == 0 || a.loopReads[t]&a.lbit[en.id] != 0 || en.stored != (pass == 0) {
					continue
				}
				taken &^= regBit(int8(en.loc))
				states = append(states[:i], states[i+1:]...)
				need--
			}
		}
	}
	a.states = a.states[:int(start)+len(states)]
	return demand
}

// loopValues calls f, with its bank, for each live-in value one-block loop
// t reads that waits in its home: a register could keep it through every
// iteration. It relies on blockDemand's marks of t's reads.
func (e *baselineEngine) loopValues(t int32, f func(v uint32, bank uint8)) {
	a := &e.alloc
	if a.words == 0 {
		return
	}
	in := a.liveIn[int(t)*a.words : (int(t)+1)*a.words]
	for w, word := range in {
		for word != 0 {
			x := w*64 + bits.TrailingZeros64(word)
			word &= word - 1
			v := a.cross[x]
			s := &a.vs[v]
			if a.demandMark[v] != a.demandStamp || s.reg >= 0 || e.fixedValue(v) || e.isVector(v) || s.fl&(vfStored|vfHome) != vfStored|vfHome {
				continue
			}
			bank := bankGP
			if e.defFP(v) {
				bank = bankFP
			}
			f(v, bank)
		}
	}
}

// loadLoopValues gives each value one-block loop t keeps (loopValues) a
// register, while its bank has more free registers than the loop's demand:
// the entering edge loads it once, rather than every iteration reloading
// it. The entry state is listed from start.
func (e *baselineEngine) loadLoopValues(t, start int32, demand [2]int) {
	a := &e.alloc
	taken := uint64(0)
	for _, en := range a.states[start:] {
		if en.loc >= 0 && en.loc < bSlotLoc {
			taken |= regBit(int8(en.loc))
		}
	}
	e.loopValues(t, func(v uint32, bank uint8) {
		free := e.m.allocatable &^ a.pinned &^ taken & bankMask(bank)
		if bits.OnesCount64(free) <= demand[bank] {
			return
		}
		r := int8(bits.TrailingZeros64(free))
		taken |= regBit(r)
		a.states = append(a.states, bEntry{kind: eValue, id: v, loc: int16(r), stored: true})
	})
}

// blockDemand estimates, per bank, the registers block b needs at once: the
// most values it holds between their definition, or its start, and their
// last read in it, plus, at each record, the constants it reads into a
// register (constDemand). Var reads, which a part's register serves, do not
// count.
func (e *baselineEngine) blockDemand(b int32) (n [2]int) {
	a := &e.alloc
	a.demandMark = growUint32(a.demandMark, len(e.recs))
	a.demandStamp++
	if a.demandStamp == 0 {
		clear(a.demandMark)
		a.demandStamp = 1
	}
	st := a.demandStamp
	var live [2]int
	blk := &e.blocks[b]
	for i := blk.end - 1; i >= blk.first; i-- {
		if a.demandMark[i] == st {
			live[e.demandBank(uint32(i))]--
		}
		r := &e.recs[i]
		ops := [3]uint32{r.a, r.b, r.c}
		consts := 0
		for k := range int(baselineShapes[r.op].operands) {
			v := ops[k]
			if v >= uint32(len(e.recs)) {
				continue
			}
			if op := e.recs[v].op; op == ir.OpConst {
				consts++
				continue
			} else if op == ir.OpGet || a.demandMark[v] == st {
				continue
			}
			a.demandMark[v] = st
			k := e.demandBank(v)
			live[k]++
			n[k] = max(n[k], live[k])
		}
		// Only constants that could raise the estimate are classified; an
		// FP one only where r reads an operand in the FP bank.
		if consts != 0 && (live[bankGP]+consts > n[bankGP] || (r.fpu != 0 || e.m.wide) && live[bankFP]+consts > n[bankFP]) {
			c := e.constDemand(r, ops)
			n[bankGP], n[bankFP] = max(n[bankGP], live[bankGP]+c[bankGP]), max(n[bankFP], live[bankFP]+c[bankFP])
		}
	}
	return n
}

// constDemand counts, per bank, the distinct constants record r reads into a
// register: those its instruction cannot take as an immediate and that no
// pinned register serves, each in the bank the lowering reads the operand
// in. A constant read again later in the block keeps its register until
// then (use binds it); the estimate counts it only at each read.
func (e *baselineEngine) constDemand(r *bRec, ops [3]uint32) (n [2]int) {
	for k := range int(baselineShapes[r.op].operands) {
		v := ops[k]
		if v >= uint32(len(e.recs)) || e.recs[v].op != ir.OpConst || k > 0 && v == ops[0] || k > 1 && v == ops[1] {
			continue
		}
		if c := &e.recs[v]; c.fl&rfSymbol == 0 && e.foldable(r, k, c.imm) {
			continue
		}
		bank := bankGP
		if r.fpu&(1<<k) != 0 || e.m.wide && e.valueBits(v) == 64 {
			bank = bankFP
		}
		if p := e.pinnedConst(v); p >= 0 && regBank(p) == bank {
			continue
		}
		n[bank]++
	}
	return n
}

// demandBank is value v's bank as an index.
func (e *baselineEngine) demandBank(v uint32) int {
	if e.defFP(v) {
		return int(bankFP)
	}
	return int(bankGP)
}

// findLoops finds, per block, the innermost loop containing it, and per
// loop the parts it reads and writes and whether it calls (loopHead,
// loopReads, loopSets, loopCalls). Loops are those
// block depth sees: an edge back in layout order closes one, which spans
// from its target, the header, to the latest such edge's source. The
// parts a loop reads and writes, and whether it calls, are those of its
// natural loop (naturalLoops), not of that whole span.
func (e *baselineEngine) findLoops() {
	a := &e.alloc
	n := len(e.blocks)
	a.lloops = true
	a.loopHead = growInt32(a.loopHead, n)
	a.loopEnd = growInt32(a.loopEnd, n)
	a.loopReads = growUint64(a.loopReads, n)
	a.loopSets = growUint64(a.loopSets, n)
	if cap(a.loopCalls) < n {
		a.loopCalls = make([]bool, n)
	}
	a.loopCalls = a.loopCalls[:n]
	open := a.loopTop[:0]
	for b := range int32(n) {
		end := int32(-1)
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			end = max(end, p)
		}
		if end < b {
			end = -1
		}
		for len(open) != 0 && a.loopEnd[open[len(open)-1]] < b {
			open = open[:len(open)-1]
		}
		a.loopEnd[b], a.loopReads[b], a.loopSets[b], a.loopCalls[b], a.loopHead[b] = end, 0, 0, false, -1
		if end >= 0 {
			open = append(open, b)
		}
		if len(open) != 0 {
			a.loopHead[b] = open[len(open)-1]
		}
	}
	a.loopTop = open[:0]
	e.naturalLoops()
}

// naturalLoops computes each header's summary over the blocks that can
// reach one of its back edges without passing the header. The layout span
// can also contain exits. Predecessors are reachable sources only, so a
// block with a back edge is always reachable.
func (e *baselineEngine) naturalLoops() {
	a := &e.alloc
	n := len(e.blocks)
	a.loopMark = growInt32(a.loopMark, n)
	if a.loopStamp > 1<<30 {
		clear(a.loopMark)
		a.loopStamp = 0
	}
	// Process inner headers first. After a header is processed, its
	// nonnegative loopEnd means the summary also covers every way to
	// enter the loop from a lower index except through that header.
	for h := int32(n) - 1; h >= 0; h-- {
		if a.loopEnd[h] < 0 || !e.blocks[h].reach {
			continue
		}
		a.loopStamp++
		st := a.loopStamp
		a.loopMark[h] = st
		reads, sets, calls := a.lread[h], a.lset[h], e.blocks[h].calls
		singleEntry := true
		work := a.loopWork[:0]
		for _, q := range a.preds[a.predStart[h]:a.predStart[h+1]] {
			if q >= h && e.blocks[q].reach && a.loopMark[q] != st {
				a.loopMark[q] = st
				work = append(work, q)
			}
		}
		for len(work) != 0 {
			b := work[len(work)-1]
			work = work[:len(work)-1]
			// A summarized inner header contributes the whole reverse
			// walk from its back edges. Only its earlier predecessors remain.
			summarized := a.loopEnd[b] >= 0
			if summarized {
				reads |= a.loopReads[b]
				sets |= a.loopSets[b]
				calls = calls || a.loopCalls[b]
			} else {
				reads |= a.lread[b]
				sets |= a.lset[b]
				calls = calls || e.blocks[b].calls
			}
			for _, q := range a.preds[a.predStart[b]:a.predStart[b+1]] {
				if summarized && q >= b {
					continue
				}
				if q < h && e.blocks[q].reach {
					singleEntry = false
				}
				if q >= h && e.blocks[q].reach && a.loopMark[q] != st {
					a.loopMark[q] = st
					work = append(work, q)
				}
			}
		}
		if !singleEntry {
			a.loopEnd[h] = -1
		}
		a.loopWork = work[:0]
		a.loopReads[h], a.loopSets[h], a.loopCalls[h] = reads, sets, calls
	}
}

// callJoin reports whether a predecessor of block t other than the current
// block contains a call, with part liveness computed.
func (e *baselineEngine) callJoin(t int32) bool {
	a := &e.alloc
	if a.pwords == 0 || !e.hasCall {
		return false
	}
	for _, q := range a.preds[a.predStart[t]:a.predStart[t+1]] {
		if q != a.block && e.blocks[q].calls {
			return true
		}
	}
	return false
}

// homeOf returns cross-block value v's home slot, assigning it on first
// use. A value is stored to its home lazily: when it is evicted, or on an
// edge into a block that expects it there.
func (e *baselineEngine) homeOf(v uint32) int32 {
	s := &e.alloc.vs[v]
	if s.fl&vfHome == 0 {
		if e.isVector(v) {
			s.slot = e.vectorSlot()
		} else {
			s.slot = e.newSlot()
		}
		s.fl |= vfHome
	}
	return s.slot
}

// varHomeOf returns Var part p's home slot, assigning it on first use.
func (e *baselineEngine) varHomeOf(p int32) int32 {
	a := &e.alloc
	if a.varHome[p] < 0 {
		if e.vars[e.partVar[p]].bits == 128 {
			a.varHome[p] = e.vectorSlot()
		} else {
			a.varHome[p] = e.newSlot()
		}
	}
	return a.varHome[p]
}

// poolSlot returns a free block-local spill slot.
func (e *baselineEngine) poolSlot() int32 {
	a := &e.alloc
	if e.checkpoints {
		// No slot holds two values: the code after a landing reads what
		// its slots held at the checkpoint (checkpoint.go).
		return e.newSlot()
	}
	if n := len(a.poolFree); n > 0 {
		s := a.poolFree[n-1]
		a.poolFree = a.poolFree[:n-1]
		return s
	}
	s := e.newSlot()
	a.pool = append(a.pool, s)
	return s
}

func (e *baselineEngine) freePoolSlot(s int32) { e.alloc.poolFree = append(e.alloc.poolFree, s) }

func (e *baselineEngine) bind(v uint32, r int8) {
	a := &e.alloc
	a.regVal[r] = v
	a.vs[v].reg = r
	a.free &^= regBit(r)
	a.used |= regBit(r)
}

func (e *baselineEngine) unbind(r int8) {
	a := &e.alloc
	if v := a.regVal[r]; v != noValue {
		a.vs[v].reg = noReg
		a.regVal[r] = noValue
	}
	if a.pinned&regBit(r) == 0 && e.m.allocatable&regBit(r) != 0 {
		a.free |= regBit(r)
	}
}

// release frees a dead value's register and spill slot.
func (e *baselineEngine) release(v uint32) {
	a := &e.alloc
	s := &a.vs[v]
	if r := s.reg; r >= 0 && a.regVal[r] == v {
		a.regVal[r] = noValue
		if a.pinned&regBit(r) == 0 && e.m.allocatable&regBit(r) != 0 {
			a.free |= regBit(r)
		}
	}
	s.reg = noReg
	if s.fl&vfPool != 0 {
		if e.isVector(v) {
			a.vpoolFree = append(a.vpoolFree, s.slot)
		} else {
			e.freePoolSlot(s.slot)
		}
		s.slot, s.fl = -1, s.fl&^(vfPool|vfStored)
	}
}

// advance moves v to its next use after the current one, releasing it when
// it has none.
func (e *baselineEngine) advance(v, next uint32) {
	e.alloc.vs[v].next = next
	if next == noValue {
		e.release(v)
	}
}

// valueBits returns the width of value v, or of a Var part's entry content
// for a pseudo value. Moves, spills and reloads carry it for architectures
// whose register banks represent narrow values differently.
func (e *baselineEngine) valueBits(v uint32) uint8 {
	if n := uint32(len(e.recs)); v < n {
		return e.recs[v].resultBits()
	} else {
		return e.vars[e.partVar[v-n]].bits
	}
}

// sourceBits is the width conversion record r converts from: its operand's,
// but 8 for a cast of a comparison's 0 or 1 on a target that keeps it in a
// general register, which no narrowing changes.
func (e *baselineEngine) sourceBits(r *bRec) uint8 {
	if v := r.a; r.op == ir.OpCastUnsigned && !e.m.wide && v < e.alloc.nrec {
		if o := e.recs[v].op; o == ir.OpCompare || o == ir.OpFCompare {
			return 8
		}
	}
	return e.valueBits(r.a)
}

// defFP reports whether value v belongs in the floating-point bank: by its
// defining record, or for a pseudo value by its Var part's Sets.
func (e *baselineEngine) defFP(v uint32) bool {
	n := uint32(len(e.recs))
	if v < n {
		return e.recs[v].fl&rfDefFP != 0
	}
	p := v - n
	bits := e.vars[e.partVar[p]].bits
	return e.m.wide && bits == 64 || bits == 128 || e.alloc.fpVotes[p] > 0
}

func (e *baselineEngine) isConst(v uint32) bool {
	return v < e.alloc.nrec && e.recs[v].op == ir.OpConst
}

// clean reports whether evicting v from its register loses nothing.
func (e *baselineEngine) clean(v uint32) bool {
	a := &e.alloc
	s := &a.vs[v]
	if s.vpart >= 0 && a.varCur[s.vpart] == v && a.varDirty[s.vpart] {
		return false
	}
	return e.fixedValue(v) || s.fl&vfStored != 0
}

// evict moves the value in register r to memory if it is not already there.
func (e *baselineEngine) evict(r int8) {
	a := &e.alloc
	v := a.regVal[r]
	if v == noValue {
		return
	}
	s := &a.vs[v]
	if s.vpart >= 0 && a.varCur[s.vpart] == v && a.varDirty[s.vpart] {
		e.writeBack(s.vpart)
	}
	if !e.fixedValue(v) && s.fl&vfStored == 0 {
		if v < a.nrec && a.xid[v] >= 0 {
			e.put(bPhys{k: pkSpill, w: e.valueBits(v), a: r, imm: uint64(e.homeOf(v))})
			s.fl |= vfStored
		} else {
			slot := int32(0)
			if e.isVector(v) {
				slot = e.vectorPoolSlot()
			} else {
				slot = e.poolSlot()
			}
			e.put(bPhys{k: pkSpill, w: e.valueBits(v), a: r, imm: uint64(slot)})
			s.slot, s.fl = slot, s.fl|vfStored|vfPool
		}
	}
	e.unbind(r)
}

// writeBack stores Var part p's dirty content to its home.
func (e *baselineEngine) writeBack(p int32) {
	a := &e.alloc
	v := a.varCur[p]
	if !a.varDirty[p] || v == noValue {
		return
	}
	home := e.varHomeOf(p)
	e.vacate(p)
	e.moveTo(int16(bSlotLoc+home), v)
	a.varDirty[p] = false
	s := &a.vs[v]
	// A cross-block value keeps its own home: s.slot must not name the Var's
	// home, or homeOf would later reassign it while vfStored still claims
	// the new home holds the value, and an edge would skip storing it.
	cross := v < a.nrec && a.xid[v] >= 0
	// Nor may a value live across a checkpoint name the home, which a
	// later Set overwrites before a landing reads the value there.
	if s.fl&vfStored == 0 && !e.fixedValue(v) && !cross && !e.checkpoints {
		s.slot, s.fl = home, s.fl|vfStored
		a.occupant[p] = v
	}
}

// vacate moves a live value whose only copy is in Var part p's home out of
// it before the home is overwritten.
func (e *baselineEngine) vacate(p int32) {
	a := &e.alloc
	occ := a.occupant[p]
	if occ == noValue || occ == a.varCur[p] {
		// Writing the part's content back leaves the occupant in place:
		// it stays registered, so that a later write of other content
		// still moves it out (an entry value or Set value may outlive its
		// time as the part's content).
		return
	}
	a.occupant[p] = noValue
	home := a.varHome[p]
	s := &a.vs[occ]
	if s.slot != home || s.fl&vfPool != 0 || s.fl&vfHome != 0 {
		return
	}
	if a.vstamp[occ] != a.stamp || s.next == noValue {
		s.slot, s.fl = -1, s.fl&^vfStored
		return
	}
	if s.reg >= 0 {
		s.slot, s.fl = -1, s.fl&^vfStored
		return
	}
	slot := int32(0)
	if e.isVector(occ) {
		slot = e.vectorPoolSlot()
	} else {
		slot = e.poolSlot()
	}
	e.copySlot(uint64(slot), uint64(home), e.valueBits(occ))
	s.slot, s.fl = slot, s.fl|vfStored|vfPool
}

const bankMaskGP = uint64(0xFFFFFFFF)

func bankMask(bank uint8) uint64 {
	if bank == bankFP {
		return bankMaskGP << 32
	}
	return bankMaskGP
}

// allocReg returns a register of bank for a new value, preferring hint,
// otherwise a free one, otherwise the occupant used farthest in the future,
// clean values first.
func (e *baselineEngine) allocReg(bank uint8, lock uint64, hint int8, preferSaved bool) int8 {
	if hint < 0 && !preferSaved {
		// The common case: a free caller-saved register.
		if m := e.alloc.free &^ lock & bankMask(bank); m != 0 {
			if c := m &^ e.m.saved; c != 0 {
				return int8(bits.TrailingZeros64(c))
			}
			return int8(bits.TrailingZeros64(m))
		}
	}
	return e.allocRegSlow(bank, lock, hint, preferSaved)
}

func (e *baselineEngine) allocRegSlow(bank uint8, lock uint64, hint int8, preferSaved bool) int8 {
	a := &e.alloc
	if hint >= 0 && regBank(hint) == bank && lock&regBit(hint) == 0 && a.regVal[hint] == noValue &&
		(a.free&regBit(hint) != 0 || a.pinned&regBit(hint) != 0) {
		return hint
	}
	m := a.free &^ lock & bankMask(bank)
	if m != 0 {
		if preferSaved {
			if s := m & e.calleeSavedMask(); s != 0 {
				return int8(bits.TrailingZeros64(s))
			}
		} else if c := m &^ e.calleeSavedMask(); c != 0 {
			return int8(bits.TrailingZeros64(c))
		}
		return int8(bits.TrailingZeros64(m))
	}
	best, bestNext, bestClean := noReg, uint32(0), false
	for m := e.m.allocatable &^ a.pinned &^ lock & bankMask(bank); m != 0; m &= m - 1 {
		r := int8(bits.TrailingZeros64(m))
		v := a.regVal[r]
		if v == noValue {
			return r
		}
		next, clean := a.vs[v].next, e.clean(v)
		if best < 0 || next > bestNext || next == bestNext && clean && !bestClean {
			best, bestNext, bestClean = r, next, clean
		}
	}
	if best < 0 {
		panic("baseline: no register to evict")
	}
	e.evict(best)
	return best
}

func (e *baselineEngine) calleeSavedMask() uint64 { return e.m.saved }

// use returns a register of bank holding v, loading it if needed, and adds
// the register to lock.
func (e *baselineEngine) use(v uint32, bank uint8, lock *uint64) int8 {
	a := &e.alloc
	s := &a.vs[v]
	if s.reg >= 0 {
		if regBank(s.reg) == bank {
			*lock |= regBit(s.reg)
			return s.reg
		}
		t := e.allocReg(bank, *lock|regBit(s.reg)|e.vectorLock(v), -1, false)
		e.put(bPhys{k: pkMove, w: e.valueBits(v), a: t, b: s.reg})
		a.used |= regBit(t)
		*lock |= regBit(t)
		return t
	}
	if bank == bankFP && len(a.consts) != 0 || bank == bankGP && a.intPins {
		if r := e.pinnedConst(v); r >= 0 && regBank(r) == bank {
			*lock |= regBit(r)
			return r
		}
	}
	if bank == bankFP && a.vpinned != 0 && e.pinnedVector(v) >= 0 {
		r := e.validVector(v, true)
		*lock |= regBit(r)
		return r
	}
	r := e.allocReg(bank, *lock|e.vectorLock(v), -1, false)
	e.load(r, v)
	e.bind(v, r)
	*lock |= regBit(r)
	return r
}

// load puts v's value in register r without binding it.
func (e *baselineEngine) load(r int8, v uint32) {
	a := &e.alloc
	s := &a.vs[v]
	switch {
	case s.reg >= 0:
		if s.reg != r {
			e.put(bPhys{k: pkMove, w: e.valueBits(v), a: r, b: s.reg})
		}
	case e.isConst(v):
		if a.intPins && r < fpBase {
			if pr := e.pinnedConst(v); pr >= 0 && pr < fpBase {
				if pr != r {
					e.put(bPhys{k: pkMove, w: e.valueBits(v), a: r, b: pr})
				}
				break
			}
		}
		e.constant(r, v)
	case e.fixedValue(v):
		if pr := e.validVector(v, false); pr != r {
			e.put(bPhys{k: pkMove, w: 128, a: r, b: pr})
		}
	case s.fl&vfStored != 0:
		e.put(bPhys{k: pkReload, w: e.valueBits(v), a: r, imm: uint64(s.slot)})
	default:
		panic(fmt.Sprintf("baseline: value %d has no location", v))
	}
	a.used |= regBit(r)
}

func (e *baselineEngine) constant(r int8, v uint32) {
	c := &e.recs[v]
	e.alloc.used |= regBit(r)
	if r >= fpBase {
		e.alloc.used |= regBit(e.m.transit)
	}
	if c.fl&rfSymbol != 0 {
		if e.embedsTable(c.imm) {
			e.put(bPhys{k: pkTable, w: c.bits, a: r})
			return
		}
		e.put(bPhys{k: pkSymbol, w: c.bits, a: r, imm: c.imm})
		return
	}
	p := e.slot()
	p.k, p.w, p.a, p.imm = pkConst, c.bits, r, c.imm
	if r >= fpBase && e.literals {
		// The register's 64 bits are the constant's zero-extended bits.
		p.k, p.w = pkLiteral, 64
	}
	p.sz = uint8(e.size(p))
}

// embedsTable reports whether symbol index symbol names a table that this
// unit embeds after its code. A value switch has a private table. An
// external unit needs a local copy of the math table for ir.MathPi4Symbol.
func (e *baselineEngine) embedsTable(symbol uint64) bool {
	if e.emit.valueTable != nil && e.symbols[symbol] == "" {
		e.hasTable = true
		return true
	}
	if e.f.Context != ContextExternal || e.symbols[symbol] != ir.MathPi4Symbol {
		return false
	}
	e.hasTable = true
	return true
}

// moveTo copies v to location dst (a register or slot) without changing
// any binding.
func (e *baselineEngine) moveTo(dst int16, v uint32) {
	if dst < bSlotLoc {
		e.load(int8(dst), v)
		return
	}
	a := &e.alloc
	s := &a.vs[v]
	slot := uint64(dst - bSlotLoc)
	switch {
	case s.reg >= 0:
		e.put(bPhys{k: pkSpill, w: e.valueBits(v), a: s.reg, imm: slot})
	case e.zeroData(v):
		e.put(bPhys{k: pkSpill, a: arm64ZR, imm: slot})
	case e.isConst(v):
		e.constant(e.m.transit, v)
		e.put(bPhys{k: pkSpill, a: e.m.transit, imm: slot})
	case e.fixedValue(v):
		e.put(bPhys{k: pkSpill, w: 128, a: e.validVector(v, false), imm: slot})
	case s.fl&vfStored != 0:
		if int64(s.slot) != int64(slot) {
			e.copySlot(slot, uint64(s.slot), e.valueBits(v))
		}
	default:
		panic(fmt.Sprintf("baseline: value %d has no location", v))
	}
}

// zeroData reports whether a store of constant v to a slot stores register
// 31 (arm64ZR, XZR) in place of the constant in the transit register: an
// arm64 zero.
func (e *baselineEngine) zeroData(v uint32) bool {
	return e.archID == archARM64 && e.isConst(v) && e.recs[v].fl&rfSymbol == 0 && e.recs[v].imm == 0
}

// copySlot copies a w-bit value from slot src to slot dst through the
// transit register: a 128-bit vector as its two words.
func (e *baselineEngine) copySlot(dst, src uint64, w uint8) {
	for k := range uint64(1 + int(w)/128) {
		e.put(bPhys{k: pkReload, a: e.m.transit, imm: src + k})
		e.put(bPhys{k: pkSpill, a: e.m.transit, imm: dst + k})
	}
}

// def allocates the register for value i defined in bank.
func (e *baselineEngine) def(i uint32, bank uint8, lock uint64) int8 {
	a := &e.alloc
	hint := noReg
	blk := &e.blocks[a.block]
	next := a.vs[i].next
	if next < blk.end {
		// Only a block with Vars has Sets.
		// A computed initializer must not overwrite the active owner
		// of a pin shared with a part dead on exit from this block.
		if u := &e.recs[next]; blk.vars && u.op == ir.OpSet && u.a == i {
			p := e.vars[u.x].part + int32(u.imm)
			if r := e.pinAt(p, a.block); r >= 0 && regBank(r) == bank && !(a.shareEntry && a.block == 0 && e.deadSet(next)) {
				hint = r
			}
		}
	} else if next == blk.end && blk.term == ir.TermReturn && blk.result == i && bank == bankGP {
		hint = e.m.results[0]
	} else if next == blk.end && blk.term == ir.TermTailCall && bank == bankGP && e.archID == archARM64 && !(e.hasCall && e.liveAcrossCall(i)) {
		// A value live across a call keeps its callee-saved preference.
		hint = e.tailArgHint(blk, i)
	}
	r := e.allocReg(bank, lock|e.vectorLock(i), hint, e.hasCall && e.liveAcrossCall(i))
	e.bind(i, r)
	return r
}

// vectorLock is the model's vectorLock when v is a vector, and otherwise
// no register.
func (e *baselineEngine) vectorLock(v uint32) uint64 {
	if e.m.vectorLock == 0 || !e.isVector(v) {
		return 0
	}
	return e.m.vectorLock
}

// liveAcrossCall reports whether v's next use lies beyond a call in the
// current block.
func (e *baselineEngine) liveAcrossCall(v uint32) bool {
	a := &e.alloc
	if !e.hasCall {
		return false
	}
	next := a.vs[v].next
	blk := &e.blocks[a.block]
	end := min(next, blk.end)
	for i := v + 1; i < end && i < blk.end; i++ {
		if isCallRecord(e.recs[i].op) {
			return true
		}
		if i-v > 64 {
			break
		}
	}
	return false
}

// defined finishes value v's definition: a dead value is released.
func (e *baselineEngine) defined(v uint32) {
	a := &e.alloc
	s := &a.vs[v]
	if s.next == noValue {
		e.release(v)
	}
}

// location returns where v is now, for a move.
func (e *baselineEngine) location(v uint32) int16 {
	a := &e.alloc
	s := &a.vs[v]
	switch {
	case s.reg >= 0:
		return int16(s.reg)
	case e.isConst(v):
		return bConstLoc
	case e.fixedValue(v):
		// A pinned register is never a move's destination.
		return int16(e.validVector(v, false))
	case s.fl&vfStored != 0:
		return int16(bSlotLoc + s.slot)
	}
	panic(fmt.Sprintf("baseline: value %d has no location", v))
}

func (e *baselineEngine) addMove(dst int16, v uint32) {
	src := e.location(v)
	if src == bConstLoc && e.alloc.intPins && (dst < fpBase || dst >= bSlotLoc) {
		// A pinned general constant is never a move's destination.
		if r := e.pinnedConst(v); r >= 0 && r < fpBase {
			src = int16(r)
		}
	}
	if src == dst {
		return
	}
	e.alloc.moves = append(e.alloc.moves, bMove{dst: dst, src: src, value: v})
}

// addFloatMove is addMove with float-boundary move flags fl.
func (e *baselineEngine) addFloatMove(dst int16, v uint32, fl uint8) {
	src := e.location(v)
	if src == dst && fl&mvConv == 0 {
		return
	}
	e.alloc.moves = append(e.alloc.moves, bMove{dst: dst, src: src, value: v, fl: fl})
}

// resolveMoves emits e.alloc.moves as a sequence: a move waits while its
// destination is another pending move's source, and a cycle is broken
// through a scratch register. Constants are materialized last.
func (e *baselineEngine) resolveMoves() {
	a := &e.alloc
	ms := a.moves
	// Where the cycle register is also an argument register (amd64's R10
	// for system calls), a call's moves may write it; their cycles break
	// through a spill slot instead.
	cycleDst, cycleSlot := false, int32(-1)
	// Likewise where the FP scratch receives an argument (amd64 XMM0,
	// loong64 F2). A vector's cycle breaks through a 16-byte slot pair:
	// ppc64le's FP scratch is an FPR, not a VMX register.
	cycleDstFP, vectorSlot := false, int32(-1)
	// A destination outside the source range cannot block. Keep the
	// bound conservative as moves retire and cycles acquire scratch.
	maxSource := int16(-1)
	for i := range ms {
		maxSource = max(maxSource, ms[i].src)
		cycleDst = cycleDst || ms[i].dst == int16(e.m.cycle)
		cycleDstFP = cycleDstFP || ms[i].dst == int16(e.m.scratchFP)
	}
	for {
		progress, pending := false, 0
		for i := range ms {
			m := &ms[i]
			if m.dst < 0 || m.src == bConstLoc {
				continue
			}
			blocked := false
			if m.dst <= maxSource {
				for j := range ms {
					if j != i && ms[j].dst >= 0 && ms[j].src == m.dst {
						blocked = true
						break
					}
				}
			}
			if blocked {
				pending++
				continue
			}
			if m.fl&mvConv != 0 {
				e.emitConvMove(m.dst, m.src)
			} else {
				e.emitMove(m.dst, m.src, e.valueBits(m.value))
			}
			m.dst = -1
			progress = true
		}
		if pending == 0 {
			break
		}
		if !progress {
			for i := range ms {
				if ms[i].dst >= 0 && ms[i].src != bConstLoc {
					d := ms[i].dst
					w := uint8(0)
					for j := range ms {
						if ms[j].dst >= 0 && ms[j].src == d && e.isVector(ms[j].value) {
							w = 128
						}
					}
					scratch := int16(e.m.cycle)
					if w == 128 {
						if vectorSlot < 0 {
							vectorSlot = e.vectorPoolSlot()
						}
						scratch = int16(bSlotLoc + vectorSlot)
					} else if d < bSlotLoc && regBank(int8(d)) == bankFP && !cycleDstFP {
						scratch = int16(e.m.scratchFP)
					} else if cycleDst || d < bSlotLoc && regBank(int8(d)) == bankFP {
						if cycleSlot < 0 {
							cycleSlot = e.poolSlot()
						}
						scratch = int16(bSlotLoc + cycleSlot)
					}
					maxSource = max(maxSource, scratch)
					e.emitMove(scratch, d, w)
					if scratch < bSlotLoc {
						a.used |= regBit(int8(scratch))
					}
					for j := range ms {
						if ms[j].dst >= 0 && ms[j].src == d {
							ms[j].src = scratch
						}
					}
					break
				}
			}
		}
	}
	for i := range ms {
		if m := &ms[i]; m.dst >= 0 && m.src == bConstLoc {
			if m.fl != 0 && m.dst >= fpBase && m.dst < bSlotLoc {
				e.floatConstant(int8(m.dst), m.value, m.fl)
			} else if m.dst < bSlotLoc {
				e.constant(int8(m.dst), m.value)
				a.used |= regBit(int8(m.dst))
			} else if e.zeroData(m.value) {
				e.put(bPhys{k: pkSpill, a: arm64ZR, imm: uint64(m.dst - bSlotLoc)})
			} else {
				e.constant(e.m.transit, m.value)
				e.put(bPhys{k: pkSpill, a: e.m.transit, imm: uint64(m.dst - bSlotLoc)})
			}
		}
	}
	if cycleSlot >= 0 {
		e.freePoolSlot(cycleSlot)
	}
	if vectorSlot >= 0 {
		a.vpoolFree = append(a.vpoolFree, vectorSlot)
	}
	a.moves = ms[:0]
}

// emitMove emits one move of a w-bit value (0: the raw register).
func (e *baselineEngine) emitMove(dst, src int16, w uint8) {
	a := &e.alloc
	switch {
	case dst < bSlotLoc && src < bSlotLoc:
		e.put(bPhys{k: pkMove, w: w, a: int8(dst), b: int8(src)})
		a.used |= regBit(int8(dst))
	case dst < bSlotLoc:
		e.put(bPhys{k: pkReload, w: w, a: int8(dst), imm: uint64(src - bSlotLoc)})
		a.used |= regBit(int8(dst))
	case src < bSlotLoc:
		e.put(bPhys{k: pkSpill, w: w, a: int8(src), imm: uint64(dst - bSlotLoc)})
	default:
		e.copySlot(uint64(dst-bSlotLoc), uint64(src-bSlotLoc), w)
		a.used |= regBit(e.m.transit)
	}
}

// pinSwap gives pinned register r to Var part in inside a loop: out, the
// part pinned to r outside, or -1, lives in its home there (loopPins).
type pinSwap struct {
	r       int8
	in, out int32
}

// pinSlot is a register loopPins may give in a loop: its index j in
// regs, the owner out whose span covers the loop, or -1, and its weight.
type pinSlot struct {
	r    int8
	j    int
	out  int32
	cost uint32
}

// pinAt returns Var part p's pinned register in block b, or noReg: its
// function-wide pin unless b's innermost loop swaps it (loopPins).
func (e *baselineEngine) pinAt(p, b int32) int8 {
	a := &e.alloc
	if a.nswaps != 0 {
		if k := a.pinSet[b]; k >= 0 {
			for _, s := range a.swaps[k] {
				if s.in == p {
					return s.r
				}
				if s.out == p {
					return noReg
				}
			}
		}
	}
	return a.pinReg[p]
}

// pinIn returns the part pinned to register r in block b, or -1, among
// owners, the parts with a function-wide pin to r: the swapped-in part in
// b's loop, otherwise the owner live into (at entry) or out of b.
func (e *baselineEngine) pinIn(r int8, b int32, entry bool, owners []int32) int32 {
	a := &e.alloc
	if k := a.pinSet[b]; k >= 0 {
		for _, s := range a.swaps[k] {
			if s.r == r {
				return s.in
			}
		}
	}
	for _, q := range owners {
		if entry && e.partLiveIn(b, q) || !entry && e.partLiveOut(b, q) {
			return q
		}
	}
	return -1
}

// loopPinEdges bounds the per-part work for loops with many exits.
// Beyond the first 32 edges assume every part crosses every edge.
type loopPinEdges struct {
	targets [32]int32
	costs   [32]uint32
	n       int
	extra   uint32
}

func (x *loopPinEdges) add(t int32, depth uint8) {
	cost := uint32(1) << (3 * min(uint32(depth), 5))
	if x.n == len(x.targets) {
		x.extra += cost
		return
	}
	x.targets[x.n], x.costs[x.n] = t, cost
	x.n++
}

// loopPinCost counts transfers for one side of a swap. Both loads and
// stores in pinTransfers require the part to be live into the destination.
func (e *baselineEngine) loopPinCost(x *loopPinEdges, p int32) uint32 {
	cost := x.extra
	for i, t := range x.targets[:x.n] {
		if e.partLiveIn(t, p) {
			cost += x.costs[i]
		}
	}
	return cost
}

// loopPinPaths marks blocks that can return to h without leaving [h,hi]
// and records edges that cross the loop boundary. An exit-only block
// inside the layout interval runs at most once per loop invocation.
func (e *baselineEngine) loopPinPaths(h, hi int32, mark []uint32, x *loopPinEdges) {
	a := &e.alloc
	// Reuse the marks as links of a work list. Zero means unseen, one
	// ends the list and b+2 points at block b.
	mark[h] = 1
	for next := uint32(h) + 2; next != 1; {
		b := int32(next - 2)
		next = mark[b]
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if p >= h && p <= hi && mark[p] == 0 {
				mark[p] = next
				next = uint32(p) + 2
			}
		}
	}
	for b := h; b <= hi; b++ {
		if !e.blocks[b].reach {
			continue
		}
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			if p < h || p > hi {
				x.add(b, e.blocks[p].depth)
			}
		}
		var buf [2]int32
		for _, t := range e.successors(int(b), &buf) {
			if t < h || t > hi {
				x.add(t, e.blocks[t].depth)
			}
		}
	}
}

// loopPins gives, per innermost loop, the pinned general registers of
// limit (regs) whose parts the loop hardly reads to the unpinned parts it
// reads most: a register's function-wide part lives in its home inside the
// loop, and the loop's part in the register (pinAt). The edges that enter
// and leave the loop move the two (pinTransfers). Weights count the
// accesses that would reach memory, by block depth; a swap must save more
// than its transfers cost. Optimized ARM64 discounts exit-only paths
// and charges transfers separately for the incoming and outgoing parts.
func (e *baselineEngine) loopPins(regs []int8, limit int) {
	a := &e.alloc
	if limit <= 0 || e.m.wide || a.pinAround || len(e.partVar) == 0 {
		return
	}
	regs = regs[:min(limit, len(regs))]
	n := len(e.blocks)
	parts := len(e.partVar)
	a.pinSet = growInt32(a.pinSet, n)
	a.pinEnd = growInt32(a.pinEnd, n)
	end := a.pinEnd
	// The innermost loop of each block, as findLoops finds them.
	open := a.loopTop[:0]
	for b := range int32(n) {
		last := int32(-1)
		for _, p := range a.preds[a.predStart[b]:a.predStart[b+1]] {
			last = max(last, p)
		}
		if last < b {
			last = -1
		}
		for len(open) != 0 && end[open[len(open)-1]] < b {
			open = open[:len(open)-1]
		}
		end[b] = last
		if last >= 0 {
			open = append(open, b)
		}
		a.pinSet[b] = -1
		if len(open) != 0 {
			a.pinSet[b] = open[len(open)-1]
		}
	}
	a.loopTop = open[:0]
	// The owners of each register.
	owners := a.swapOwners
	if cap(owners) < len(regs) {
		owners = make([][]int32, len(regs))
	}
	owners = owners[:len(regs)]
	for j := range owners {
		owners[j] = owners[j][:0]
	}
	for p := range parts {
		for j, r := range regs {
			if a.pinReg[p] == r {
				owners[j] = append(owners[j], int32(p))
			}
		}
	}
	// The weight of the edges entering and leaving each loop: a swap stores
	// and loads on each.
	cross := growUint32(a.lpCross, n)
	clear(cross)
	paths := e.optimizeARM64()
	if !paths {
		for x := range int32(n) {
			if !e.blocks[x].reach {
				continue
			}
			for _, p := range a.preds[a.predStart[x]:a.predStart[x+1]] {
				if hp, hx := a.pinSet[p], a.pinSet[x]; hp != hx {
					if hp >= 0 {
						cross[hp] += uint32(1) << (3 * min(uint32(e.blocks[x].depth), 5))
					}
					if hx >= 0 {
						cross[hx] += uint32(1) << (3 * min(uint32(e.blocks[p].depth), 5))
					}
				}
			}
		}
	}
	weight := growUint32(a.lpWeight, parts)
	seen := growInt32(a.lpSeen, parts)
	clear(weight)
	clear(seen)
	wrote := a.lpWrote
	if cap(wrote) < parts {
		wrote = make([]bool, parts)
	}
	wrote = wrote[:parts]
	touched, cands, free := a.lpTouched[:0], a.lpCands[:0], a.lpFree[:0]
	sets := a.swaps[:0]
	heads := a.lpHeads[:0]
	for h := range int32(n) {
		hi := end[h]
		if hi < 0 || a.pinSet[h] != h || !e.blocks[h].reach {
			continue
		}
		innermost := true
		for b := h; b <= hi; b++ {
			if a.pinSet[b] != h {
				innermost = false
				break
			}
		}
		if !innermost {
			continue
		}
		var edges loopPinEdges
		if paths {
			// Innermost intervals are disjoint, so cross starts clear for each.
			e.loopPinPaths(h, hi, cross, &edges)
		}
		// Only the accesses that reach memory unpinned count: a block's
		// reads before its first write, and its writes, once each.
		touched = touched[:0]
		// The load-carried parts the loop sets (loadCarried ran where
		// the function calls).
		var carriedSet uint64
		carriedSets := e.hasCall
		for b := h; b <= hi; b++ {
			blk := &e.blocks[b]
			if !blk.reach {
				continue
			}
			w := uint32(1) << (3 * min(uint32(blk.depth), 5))
			if paths && cross[b] == 0 {
				w = max(1, w>>3)
			}
			for i := blk.first; i < blk.end; i++ {
				r := &e.recs[i]
				if r.op != ir.OpGet && r.op != ir.OpSet {
					continue
				}
				v := &e.vars[r.x]
				if v.immutable || v.bits == 128 {
					continue
				}
				p := v.part + int32(r.imm)
				if seen[p] != b+1 {
					// A dead first write can leave weight zero.
					first := seen[p] <= h
					seen[p], wrote[p] = b+1, false
					if first {
						touched = append(touched, p)
					}
					if r.op == ir.OpGet {
						weight[p] += w
					}
				}
				if r.op == ir.OpSet && carriedSets {
					carriedSet |= a.carriedBit[p]
				}
				if r.op == ir.OpSet && !wrote[p] {
					wrote[p] = true
					// Bound successor scans per part at wide switches.
					if !paths || blk.nSucc > 2 || e.partLiveOut(b, p) {
						weight[p] += w
					}
				}
			}
		}
		// A part on a load-carried recurrence that this loop sets keeps
		// its bonus here too: a swap would undo pinVars's choice.
		if carriedSet != 0 {
			hw := uint32(1) << (3 * min(uint32(e.blocks[h].depth), 5))
			for _, p := range touched {
				if a.carried[p] != 0 && carriedSet&a.carriedBit[p] != 0 {
					weight[p] += carriedBonus * hw
				}
			}
		}
		cands = cands[:0]
		for _, p := range touched {
			if a.pinReg[p] < 0 && a.fpVotes[p] <= 0 {
				if paths {
					cost := e.loopPinCost(&edges, p)
					if weight[p] <= cost {
						continue
					}
					weight[p] -= cost
				}
				cands = append(cands, p)
			}
		}
		// Without a swap candidate no owner can be displaced. Avoid
		// rescanning every owner for each of many disjoint loops.
		if len(cands) == 0 {
			for _, p := range touched {
				weight[p] = 0
			}
			continue
		}
		// The registers, by the weight their parts have in the loop.
		free = free[:0]
		for j, r := range regs {
			if len(owners[j]) == 0 {
				// An unowned register is not pinned: blocks allocate it.
				continue
			}
			s := pinSlot{r: r, j: j, out: -1}
			active := 0
			for _, q := range owners[j] {
				if a.spanLo[q] <= hi && a.spanHi[q] >= h {
					s.out, s.cost = q, weight[q]
					active++
				}
			}
			if active > 1 {
				// Owners that share the register take turns inside the
				// loop: no one part leaves it for the loop's part.
				continue
			}
			if paths && s.out >= 0 {
				s.cost += e.loopPinCost(&edges, s.out)
			}
			free = append(free, s)
		}
		slices.SortStableFunc(free, func(x, y pinSlot) int { return cmp.Compare(x.cost, y.cost) })
		slices.SortStableFunc(cands, func(x, y int32) int { return cmp.Compare(weight[y], weight[x]) })
		// The loop's set reuses the slot's buffer from earlier functions.
		k := len(sets)
		if k < cap(sets) {
			sets = sets[:k+1]
			sets[k] = sets[k][:0]
		} else {
			sets = append(sets, nil)
		}
		var transfers uint32
		if !paths {
			transfers = 2 * cross[h]
		}
		for i := 0; i < len(cands) && i < len(free); i++ {
			p, s := cands[i], free[i]
			if weight[p] <= s.cost+transfers {
				break
			}
			sets[k] = append(sets[k], pinSwap{r: s.r, in: p, out: s.out})
		}
		for _, p := range touched {
			weight[p] = 0
		}
		if len(sets[k]) == 0 {
			sets = sets[:k]
			continue
		}
		heads = append(heads, h)
	}
	a.swaps = sets
	a.nswaps = len(sets)
	// Each block of a loop with swaps names its set; the others none.
	k := 0
	for b := range int32(n) {
		h := a.pinSet[b]
		a.pinSet[b] = -1
		if h < 0 {
			continue
		}
		for k < len(heads) && heads[k] < h {
			k++
		}
		if k < len(heads) && heads[k] == h {
			a.pinSet[b] = int32(k)
		}
	}
	a.swapRegs, a.swapOwners = regs, owners
	a.lpCross, a.lpWeight, a.lpSeen, a.lpWrote = cross, weight, seen, wrote
	a.lpTouched, a.lpCands, a.lpHeads, a.lpFree = touched, cands, heads, free
}

// pinTransfers queues the moves of loop pins on the edge from b to t: each
// register whose part differs between them stores b's part to its home,
// unless t keeps it pinned elsewhere, and receives t's part from where b
// keeps it: another pinned register, its content in b, or its home.
func (e *baselineEngine) pinTransfers(b, t int32) {
	a := &e.alloc
	sb, st := a.pinSet[b], a.pinSet[t]
	if sb == st {
		return
	}
	for j, r := range a.swapRegs {
		owners := a.swapOwners[j]
		if !e.swapsReg(sb, r) && !e.swapsReg(st, r) {
			continue
		}
		from, to := e.pinIn(r, b, false, owners), e.pinIn(r, t, true, owners)
		if from == to {
			continue
		}
		if from >= 0 && e.pinAt(from, t) < 0 && e.partLiveIn(t, from) && e.partActive(from, e.blocks[t].first) {
			a.moves = append(a.moves, bMove{dst: int16(bSlotLoc + e.varHomeOf(from)), src: int16(r), value: a.pseudo(from)})
		}
		if to < 0 || !e.partLiveIn(t, to) || !e.partActive(to, e.blocks[t].first) {
			continue
		}
		if q := e.pinAt(to, b); q >= 0 {
			a.moves = append(a.moves, bMove{dst: int16(r), src: int16(q), value: a.pseudo(to)})
		} else if c := a.varCur[to]; c != noValue && e.partActive(to, e.blocks[b].end) {
			// b's content for the part: a register, a constant or a slot.
			e.addMove(int16(r), c)
		} else {
			a.moves = append(a.moves, bMove{dst: int16(r), src: int16(bSlotLoc + e.varHomeOf(to)), value: a.pseudo(to)})
		}
	}
}

// swapsReg reports whether swap set k gives register r to a part.
func (e *baselineEngine) swapsReg(k int32, r int8) bool {
	if k < 0 {
		return false
	}
	for _, s := range e.alloc.swaps[k] {
		if s.r == r {
			return true
		}
	}
	return false
}

// hasWordCompare reports whether the target compares the low 32 bits of
// 64-bit registers (arm64, amd64, ppc64le).
func (e *baselineEngine) hasWordCompare() bool {
	return e.archID == archARM64 || e.archID == archAMD64 || e.target.architecture == "ppc64le"
}

// narrowOperation makes record i (r), a narrowing cast (castNarrows) of
// the record just before it, a 64-bit OpAdd, OpSub, OpMul, OpAnd, OpOr or
// OpXor of two non-constant operands, or a bit-field insert in the low 32
// bits (bOpInsert), compute that operation at 32 bits
// itself, and reports whether it did. On arm64 and amd64 the 32-bit form
// zero-extends its result, which is the cast's register image, so the
// cast's UBFX or MOV goes, and the 64-bit operation dies. The cast must be
// the operation's only reader (blockReads), or both forms would run: one
// more instruction on amd64, where the 32-bit form first copies its first
// operand, and an operand live one record longer on arm64. The operands
// are those the operation read, already forwarded, with no record between
// that could change them. A cast whose readers all read the operand
// instead (markLowCasts) keeps that.
func (e *baselineEngine) narrowOperation(blk *bBlock, i uint32, r *bRec, narrow bool) bool {
	if e.archID != archARM64 && e.archID != archAMD64 || i == blk.first || r.a != i-1 || !e.castNarrows(r) ||
		narrow && e.alloc.castOK[i-blk.first] == 1 {
		return false
	}
	s := &e.recs[r.a]
	switch s.op {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
	case bOpInsert:
		// A field in the low 32 bits: the W form (fieldInsert).
		if s.imm+uint64(s.x) > 32 {
			return false
		}
	default:
		return false
	}
	if s.fl&(rfAddress|rfFlagOnly) != 0 || e.isConst(s.a) || e.isConst(s.b) ||
		e.alloc.words != 0 && e.alloc.liveOutHas(r.a) || e.blockReads(blk, r.a) != 1 {
		return false
	}
	if s.op == bOpInsert {
		r.x = s.x
	}
	r.op, r.a, r.b, r.imm = s.op, s.a, s.b, s.imm
	return true
}

// blockReads returns how many times, at most 2, record v of block blk is
// read in the block: by its records, call arguments, edge arguments,
// results and branch predicate, as markLowCasts enumerates them. It counts
// every record of the block on its first call for the block. The count
// stays valid while narrowOperation rewrites the block: a rewritten cast
// stops reading the record before it, and reads only records before that,
// which no later cast can narrow.
func (e *baselineEngine) blockReads(blk *bBlock, v uint32) uint8 {
	a := &e.alloc
	if a.readsFor != blk.first {
		a.readsFor = blk.first
		n := int(blk.end - blk.first)
		a.reads = slices.Grow(a.reads[:0], n)[:n]
		clear(a.reads)
		count := func(x uint32) {
			if x >= blk.first && x < blk.end && a.reads[x-blk.first] < 2 {
				a.reads[x-blk.first]++
			}
		}
		for i := blk.first; i < blk.end; i++ {
			r := &e.recs[i]
			shape := &baselineShapes[r.op]
			for k, x := range [3]uint32{r.a, r.b, r.c} {
				if k < int(shape.operands) {
					count(x)
				}
			}
			if shape.call {
				for _, x := range e.args[r.x : r.x+uint32(r.n)] {
					count(x)
				}
			}
		}
		for _, x := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			count(x)
		}
		for _, x := range e.args[blk.argOther : blk.argOther+blk.nOther] {
			count(x)
		}
		if blk.term != ir.TermBranch && blk.term != ir.TermJump {
			count(blk.result)
			for _, x := range e.args[blk.resStart : blk.resStart+uint32(blk.nRes)] {
				count(x)
			}
		}
		if blk.term == ir.TermBranch {
			work := append(a.stack[:0], blk.pred)
			for len(work) != 0 {
				p := &e.preds[work[len(work)-1]]
				work = work[:len(work)-1]
				switch p.kind {
				case ir.PredicateCompare:
					count(p.value)
					if p.withValue {
						count(p.other)
					}
					if p.hasAnchor {
						count(p.anchor)
					}
				case ir.PredicateNot:
					work = append(work, p.left)
				default:
					work = append(work, p.right, p.left)
				}
			}
			a.stack = work[:0]
		}
	}
	return a.reads[v-blk.first]
}

// castNarrows reports whether r is an OpCastUnsigned to 32 bits of a
// 64-bit value in a general register: its readers that look only at the low
// 32 bits read the operand (forwardCasts, wordCompares).
func (e *baselineEngine) castNarrows(r *bRec) bool {
	if r.op != ir.OpCastUnsigned || e.m.wide || r.bits != 32 {
		return false
	}
	if r.a >= uint32(len(e.recs)) {
		// A Var part's content.
		return e.valueBits(r.a) == 64 && !e.defFP(r.a)
	}
	s := &e.recs[r.a]
	return s.bits == 64 && s.op != ir.OpCompare && s.op != ir.OpFCompare && s.op != ir.OpConst && s.fl&rfDefFP == 0 && !isVectorRecord(s.op)
}

// lowSource returns the 64-bit value that v, a narrowing cast to 32 bits
// (castNarrows) in block blk, reads: a word compare of it reads the same
// low 32 bits. The sign flag is false: v's register image is zero-extended.
func (e *baselineEngine) lowSource(blk *bBlock, v uint32) (uint32, bool, bool) {
	if v < blk.first || v >= blk.end || !e.castNarrows(&e.recs[v]) || e.alloc.castFor != blk.first || e.alloc.castOK[v-blk.first] != 1 {
		return 0, false, false
	}
	return e.recs[v].a, false, true
}

// zeroImage reports whether v is a value of at most 32 bits in a general
// register, whose image is its zero extension.
func (e *baselineEngine) zeroImage(v uint32) bool {
	r := &e.recs[v]
	return r.bits <= 32 && r.fl&rfDefFP == 0 && !isVectorRecord(r.op) && r.op != ir.OpCompare && r.op != ir.OpFCompare
}

// lowReader reports whether record r reads operand slot only through its
// low 32 bits, and handles any value in them: 32-bit Add, Sub and Mul,
// their logic counterparts where the 32-bit register form zero-extends its
// result and no operand is an immediate (arm64 and amd64), a 32-bit Compare
// that the target compares by word (every condition on arm64, amd64 and
// ppc64le, the signed ones on riscv64 and loong64, which shift them to the
// top of a register), a left shift, narrowings to at most 32 bits, sign
// extensions of at most 32 bits and stores of at most 32 bits in native
// order.
func (e *baselineEngine) lowReader(r *bRec, slot int) bool {
	switch r.op {
	case ir.OpAdd, ir.OpSub, ir.OpMul:
		return r.bits == 32
	case ir.OpAnd, ir.OpOr, ir.OpXor:
		return r.bits == 32 && (e.archID == archARM64 || e.archID == archAMD64) && !e.isConst(r.a) && !e.isConst(r.b)
	case ir.OpCompare:
		c := ir.BranchCondition(r.imm)
		return r.bits == 32 && (e.hasWordCompare() || c >= ir.BranchLess && c <= ir.BranchGreater)
	case ir.OpShiftLeft:
		return r.bits == 32 && slot == 0
	case ir.OpCastUnsigned:
		return r.bits <= 32 && slot == 0
	case ir.OpSignExtend:
		return r.imm <= 32 && slot == 0
	case ir.OpStore8, ir.OpStore16, ir.OpStore32:
		return slot == 1 && r.ord == uint8(ir.ByteOrderNative)
	case bOpInsert:
		// The field's low bits (fieldInsert), and on arm64 the W form's
		// value inserted into.
		return slot == 1 && r.x <= 32 || slot == 0 && r.bits == 32 && e.archID == archARM64
	}
	return false
}

// markLowCasts sets a.castOK for block blk: 1 for each narrowing cast
// (castNarrows) whose every reader reads only its low 32 bits (lowReader),
// so that forwarding them lets the cast die, and 0 for the others. The
// readers' operands are read through src, as forwardCasts forwards them.
// It reports whether any cast qualifies. A use by the terminator, a call or
// a later block keeps the cast, except a word leaf of an equality or
// unsigned comparison against a constant or another value of at most 32
// bits (wordCompares).
func (e *baselineEngine) markLowCasts(blk *bBlock, src func(uint32) uint32) bool {
	a := &e.alloc
	n := int(blk.end - blk.first)
	any := false
	a.castFor = blk.first
	for i := blk.first; i < blk.end; i++ {
		if e.castNarrows(&e.recs[i]) {
			if cap(a.castOK) < n {
				a.castOK = make([]uint8, n, n+n/2)
			}
			if !any {
				a.castOK = a.castOK[:n]
				clear(a.castOK)
				any = true
			}
			a.castOK[i-blk.first] = 1
		}
	}
	if !any {
		return false
	}
	block := func(v uint32) {
		if v >= blk.first && v < blk.end {
			a.castOK[v-blk.first] = 0
		}
	}
	ok := func(v uint32) bool { return v >= blk.first && v < blk.end && a.castOK[v-blk.first] == 1 }
	for i := blk.first; i < blk.end; i++ {
		r := &e.recs[i]
		shape := &baselineShapes[r.op]
		ops := [3]uint32{r.a, r.b, r.c}
		for k := 0; k < int(shape.operands) && k < 3; k++ {
			v := src(ops[k])
			if ok(v) && !e.lowReader(r, k) {
				block(v)
			}
		}
		if shape.call {
			for _, v := range e.args[r.x : r.x+uint32(r.n)] {
				block(src(v))
			}
		}
	}
	for _, v := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
		block(v)
	}
	for _, v := range e.args[blk.argOther : blk.argOther+blk.nOther] {
		block(v)
	}
	if blk.term != ir.TermBranch && blk.term != ir.TermJump {
		block(blk.result)
		for _, v := range e.args[blk.resStart : blk.resStart+uint32(blk.nRes)] {
			block(v)
		}
	}
	if blk.term == ir.TermBranch {
		work := append(a.stack[:0], blk.pred)
		for len(work) != 0 {
			p := &e.preds[work[len(work)-1]]
			work = work[:len(work)-1]
			switch p.kind {
			case ir.PredicateCompare:
				for k, v := range [3]uint32{p.value, p.other, p.anchor} {
					v = src(v)
					if !ok(v) || k == 1 && !p.withValue || k == 2 && !p.hasAnchor {
						continue
					}
					if k == 2 || p.hasAnchor || p.flagOnly || p.signBits != 0 || p.cond != ir.BranchEqual && p.cond != ir.BranchNotEqual && p.cond < ir.BranchBelow {
						block(v)
					}
				}
			case ir.PredicateNot:
				work = append(work, p.left)
			default:
				work = append(work, p.right, p.left)
			}
		}
		a.stack = work[:0]
	}
	for i := blk.first; i < blk.end; i++ {
		if a.castOK[i-blk.first] == 1 && a.words != 0 && a.liveOutHas(i) {
			a.castOK[i-blk.first] = 0
		}
	}
	return true
}

func (e *baselineEngine) optimizeARM64() bool {
	return e.archID == archARM64 && e.target.spec.Tier == TierOptimized && !e.options.Harden
}

func (b *bBlock) wideDispatch() bool {
	return b.term == ir.TermSwitch && b.nSucc >= 8
}
