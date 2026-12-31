package compile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"reflect"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
	targetppc64 "github.com/nyanjit/nyanjit/backend/target/ppc64"
	"github.com/nyanjit/nyanjit/ir"
)

// baselineEmitState holds the reusable encoders and the final layout.
type baselineEmitState struct {
	armCPU      abi.ResolvedCPU
	armCPUReady bool
	asm         *targetarm64.ByteAssembler
	asmStack    abi.StackPractice
	asmHomes    int
	sizer       *targetarm64.ByteAssembler
	sizerStack  abi.StackPractice
	sizerHomes  int
	sizeErr     error
	phys        []bPhys
	labels      []int32
	// ppc is the ppc64le emitter for the function's options, which
	// ppc64EmitterFor would look up per instruction.
	ppc *targetppc64.Emitter
	// pool holds the literal pool's entries from poolBase; poolIndex maps
	// a value to its entry.
	pool      []uint64
	poolIndex map[uint64]int32
	poolBase  int
	poolBytes []byte
	// tableBase is the PC of the embedded table (see pkTable), when the
	// unit has one.
	tableBase int
	// A constant-return switch supplies its own table instead of the
	// external math table. Unit listings read the final encoded bytes.
	valueTable []byte
	// tableTargets is jumpTableInstruction's buffer.
	tableTargets []int
	// framed reports that the unit has a frame, whose entry saves LR on
	// ppc64le (pkTable's address sequence may then overwrite it).
	framed bool
	// arch is architecture-private reusable state, such as encoders.
	arch any
	// amd64 is amd64's reusable encoder state.
	amd64 amd64BaselineEmit
	// i386 is 386's reusable encoder state.
	i386 *i386EmitState
}

// baselineUnit is the output of a baseline lowering.
type baselineUnit struct {
	options *compileOptions // immutable, owned by the enclosing Unit
	arch    baselineArch
	m       baselineModel
	phys    []bPhys
	labels  []int32
	symbols []string
	pool    []uint64
	// vshuffles are the engine's shuffle indices, which listings re-render
	// (baselineEngine.vectorInstruction).
	vshuffles [][2]uint64
	// sequences are the engine's checkpoint sequences (pkSequence) and jump
	// tables (pkJumpTable).
	sequences []bSequence
	// faults are the fault table's entries (fault_access.go), or nil. A
	// pointer keeps the unit's storage in its size class
	// (TestBaselineUnitSizeClass).
	faults *[]bFault
	// splitSlow is the label of a Go-managed function's split prologue
	// slow path (split_prologue.go), or -1.
	splitSlow  int32
	poolBase   int
	tableBase  int // the embedded table's PC, or 0 without one
	code       []byte
	relocs     []machine.Relocation
	arity      int
	paramTypes []reflect.Type
	finalizers backend.Finalizers
	boundary   callableBoundary
	native     bool
	// pointerLive: a WordPointer entry parameter is live across a call
	// (pointer_words.go), which Bind's CallGo targets refuse.
	pointerLive bool
	// architecture, entry and facts are what the report is built from:
	// the frame part a Template needs with the unit, the rest on first use.
	architecture     string
	entry            abiEntryLayout
	facts            baselineFacts
	vectorOperations []abi.VectorOperation
	reportOnce       sync.Once
	report           abi.Report
	// RegisterScopes reads either a checked Stream recording or the
	// original Lower input. TierBaseline keeps neither. For a recording
	// it binds constants after sealing a private copy.
	source    *streamSource
	program   ir.Input
	constants map[string]uint64

	listingOnce  sync.Once
	listing      string
	listingErr   error
	templateOnce sync.Once
	template     *execution.Template
	templateErr  error
	managed      baselineGoTargets
}

// unit runs analysis, allocation and emission and returns the Unit.
func (e *baselineEngine) unit() (*Unit, error) {
	if len(e.f.Constants) != 0 {
		for name := range e.f.Constants {
			if !e.usedSymbols[name] {
				return nil, ErrInvalidFunction
			}
		}
	}
	if err := e.checkCallable(); err != nil {
		return nil, err
	}
	if err := e.analyze(); err != nil {
		return nil, err
	}
	e.prepareAsyncSafe()
	if err := e.prepareHarden(); err != nil {
		return nil, err
	}
	var u *Unit
	err := e.allocate()
	if err == nil {
		u, err = e.finish()
	}
	// An early allocation or layout error can bypass the sizing checks.
	if allocationCheckEnabled && baselineCheckFailure(e.emit.sizeErr) {
		return nil, e.emit.takeSizeError("an operation")
	}
	return u, err
}

// checkCallable applies Lower's context checks.
func (e *baselineEngine) checkCallable() error {
	if err := e.checkCheckpoints(); err != nil {
		return err
	}
	// Before checkStorePointers: a StorePointer of a stack address is an
	// invalid program in every build.
	if err := e.checkStackAddresses(); err != nil {
		return err
	}
	if err := e.checkStorePointers(); err != nil {
		return err
	}
	e.pointerLive = false
	if e.f.Context == ContextGoManaged {
		live, err := checkPointerWords(&baselineStackSource{e: e}, e.entrySignature())
		if err != nil {
			return err
		}
		e.pointerLive = live
	}
	o := &e.options
	arch := e.target.architecture
	if len(e.params) > abi.MaxArgumentsFor(arch) {
		return entryArityError(len(e.params), arch)
	}
	if e.regionEntry() != 0 && len(e.params) > len(ebpfRegionParams) {
		return ebpfRegionArityError(len(e.params), "entry parameters")
	}
	boundary := e.f.Context.boundary()
	switch boundary {
	case boundaryManaged:
		if err := e.checkManaged(); err != nil {
			return err
		}
	case boundaryForeign:
		if e.partsReturns != 0 {
			return limitf("a 128-bit result (two result words) in a ContextForeign function, which returns at most one word")
		}
		if o.ABI != abi.C {
			return ErrUnsupportedABI
		}
		if o.Stack != abi.StackPlatform || o.StackPointer != abi.StackPointerReserved {
			return ErrStackRequired
		}
	}
	if boundary != boundaryExternal {
		if e.hasSyscall || boundary == boundaryLeaf && (e.hasCall || e.hasTailCall) || boundary == boundaryForeign && e.hasGoCall {
			return ErrExternalCallOnly
		}
	}
	if (e.hasCall || e.hasTailCall) && o.Stack != abi.StackPlatform {
		return ErrStackRequired
	}
	if e.hasGoCall && o.ABI != abi.Go && !o.ManagedCalls {
		return ErrExternalCallOnly
	}
	if err := e.stack.check(e); err != nil {
		return err
	}
	return e.checkFloats()
}

// Even the shortest arm64 branch (TBZ/TBNZ) spans a body smaller
// than 32 KiB. Loop padding is still maximal and can only shrink.
func (e *baselineEngine) shortBranchBody(size int) bool {
	return e.archID == archARM64 && size < 1<<15
}

// finish lays out and encodes the function and builds its Unit.
func (e *baselineEngine) finish() (*Unit, error) {
	a := &e.alloc
	s := &e.emit
	if s.sizeErr != nil {
		return nil, s.takeSizeError("an operation")
	}
	e.resolveDeclarationStores()
	e.faultCarrierDirect()
	// The register asyncPreempt clobbers counts as written: a C entry
	// saves and restores it (async_safe.go).
	a.used |= e.asyncClobbers()
	// Callee-saved registers the body writes, or its calls clobber (a call
	// whose effect says so), are saved in the frame.
	saved := (a.used | a.callers) & e.calleeSavedMask()
	saveBase := a.nslots
	slots := int(a.nslots) + bits.OnesCount64(saved)
	if slots > e.m.spillLimit {
		return nil, spillStorageLimitError(slots, int(a.nslots), e.m.spillLimit)
	}
	used := slots
	if used == int(e.stack.first) && !a.hasCall {
		// Only the reserved slot: no frame needed.
		used = 0
	}
	// A tail transfer does not write LR. Keep a.hasCall for the ABI report.
	leafTails := e.hasTailCall && e.arm64LeafTails(saved)
	if leafTails {
		used = 0
	}
	frame, err := e.arch.frame(e, used, a.hasCall && !leafTails)
	if err != nil {
		return nil, err
	}
	if err := e.checkStorePointerFrame(frame); err != nil {
		return nil, err
	}
	s.framed = frame > 0
	// The AAPCS64 frame record (FP, LR) at the frame's bottom: up to 496
	// bytes one STP that moves SP and one LDP to leave, above that SP moves
	// first. Go's layout would save FP below SP, where a native callee's
	// frame overwrites it. Such a C frame makes no Go calls (a C function
	// that is not Go-managed may not) and has no Go call homes.
	var form uint8
	if e.frameRecord && frame >= 16 && frame <= 1<<20 {
		form = 1
	}
	if e.target.architecture == "386" && frame > 0 {
		// The frame's pushes (i386SavedForm), 0 for the four-register frame.
		form = i386State(e).form
	}
	if e.checkpoints && e.archID == archARM64 && form == 0 {
		// A landing sets X29 to SP, as the frame record keeps it.
		return nil, &LimitError{Kind: LimitFrameBytes, Needed: frame, Limit: 1 << 20, Arch: e.target.architecture, Detail: "checkpoint frame"}
	}
	start := a.reserve
	if frame > 0 {
		start--
	}
	start -= e.calleeSaves(nil, pkSpill, saved, uint64(saveBase)) + e.stack.zeroRecords(e) + e.regionEntry()
	var split baselineSplit
	if splitManaged(&e.options) {
		// The entry's label and the stack check (split_prologue.go).
		start -= 2
		if split, err = e.splitPrologue(frame); err != nil {
			return nil, err
		}
	}
	pro := a.main[start:start]
	add := func(p bPhys) {
		// Sized in place: &p passed to the interface method would escape.
		pro = append(pro, p)
		if q := &pro[len(pro)-1]; q.sz == 0 {
			q.sz = uint8(e.arch.size(e, q))
		}
	}
	if splitManaged(&e.options) {
		add(bPhys{k: pkLabel, imm: uint64(split.entry)})
		add(split.check)
	}
	if frame > 0 {
		add(bPhys{k: pkFrameEnter, sub: form, imm: uint64(frame)})
	}
	if e.regionEntry() != 0 {
		// The region's base, from R1 to the register that keeps it
		// (ebpfBaselineArch).
		add(bPhys{k: pkMove, a: ebpfRegionBase, b: 1})
	}
	e.calleeSaves(add, pkSpill, saved, uint64(saveBase))
	e.stack.zero(e, add)
	if len(pro) != a.reserve-start {
		// A gap before the body would hold empty label records.
		return nil, fmt.Errorf("baseline: a prologue of %d records for %d reserved: %w", len(pro), a.reserve-start, ErrBackendLimit)
	}
	// The body follows the prologue in place.
	pro = a.main[start:]
	body := len(pro)
	// The labels that begin code after the body end the async-safe walk.
	var outOfLine uint8
	if e.async {
		outOfLine = bLabelOutOfLine
	}
	// Only returns reach the epilogue. A function that leaves only through
	// tail calls has none; one without any exit keeps it.
	if a.returns != 0 || a.fallRet || !e.hasTailCall {
		add(bPhys{k: pkLabel, sub: outOfLine, imm: uint64(a.epilogue)})
		e.calleeSaves(add, pkReload, saved, uint64(saveBase))
		if frame > 0 {
			add(bPhys{k: pkFrameLeave, sub: form, imm: uint64(frame)})
		}
		add(bPhys{k: pkRet})
	}
	tails := a.tails
	if leafTails {
		tails = nil
	}
	for _, tail := range tails {
		// A tail-call epilogue restores as the epilogue does, then leaves
		// the frame and jumps to the callee (§9).
		add(bPhys{k: pkLabel, sub: outOfLine, imm: uint64(tail.label)})
		e.calleeSaves(add, pkReload, saved, uint64(saveBase))
		if tail.symbol != 0 {
			if frame > 0 {
				add(bPhys{k: pkFrameLeave, sub: form, imm: uint64(frame)})
			}
			add(bPhys{k: pkTailCall, sub: arm64DirectTail, imm: tail.symbol})
		} else {
			add(bPhys{k: pkTailCall, sub: form, imm: uint64(frame), w: tail.words})
		}
	}
	stubs := len(pro)
	pro = append(pro, a.stubs...)
	asyncSafe := e.async && e.asyncStubs(pro[stubs:])
	if splitManaged(&e.options) {
		// The slow path goes last.
		for _, p := range split.slow {
			if p.k == pkLabel {
				p.sub = outOfLine
			}
			add(p)
		}
	}
	if e.frameValues {
		if s.sizeErr != nil {
			return nil, s.takeSizeError("an operation")
		}
		if err := e.fixFrameValues(pro, frame, form); err != nil {
			return nil, err
		}
	}
	if full := a.main[:cap(a.main)]; start >= len(full) || &pro[0] != &full[start] {
		// The epilogue or the stubs outgrew main: keep the larger buffer.
		a.main = pro[:0]
	}
	// main owns pro until inlineEpilogue or inlineExits explicitly hands
	// off ownership.
	spare := &a.inlined
	if len(tails) != 0 {
		pro, spare = e.inlineExits(pro, body, stubs)
	} else if a.returns != 0 {
		pro, spare = e.inlineEpilogue(pro, body)
	}
	if e.options.Harden {
		pro = e.insertBarriers(pro, a.epilogue, split.entry, split.slowLabel)
	}
	// Check the allocated stream before the target-specific CTR and
	// guarded countdown rewrites. Their final layouts have separate tests.
	if allocationCheckEnabled {
		if leafTails {
			e.checkDroppedTailLabels(pro)
		}
		if checkErr := checkBaselineAllocationFrame(e, pro, slots); checkErr != nil {
			return nil, checkErr
		}
	}
	if e.options.PreferCompactLoops && e.target.architecture == "ppc64le" {
		pro = e.ctrLoops(pro)
	}
	if a.backEdge && e.optimizeARM64() && !e.fault.any && !e.async && !e.checkpoints {
		pro, spare = e.countdownBuffers(pro, spare)
	}
	if e.wrapFrame(frame, saved) {
		pro = e.wrapColdCalls(pro, spare)
	}
	loopPadding := false
	// A function with no back edge between blocks (analyzeUses), jump table or
	// split prologue (whose slow path jumps back to the entry) has no loop
	// header: skip the scan. The checked build verifies that.
	scanLoops := a.backEdge || e.hasTable || splitManaged(&e.options)
	if e.options.LoopAlignment != 0 && !scanLoops && allocationCheckEnabled {
		if err := e.checkSkippedLoopPadding(pro); err != nil {
			return nil, err
		}
	}
	if e.options.LoopAlignment != 0 && scanLoops {
		s.labels = growInt32(s.labels, 3*int(a.labels))[:a.labels]
		pro, loopPadding = baselineReserveLoopPaddingScratch(pro, int(a.labels), e.target.architecture, int(e.options.LoopAlignment), e.seqs, s.labels)
	}
	s.phys = pro
	// Literal pool entries, deduplicated.
	s.pool = s.pool[:0]
	if e.literals {
		e.collectLiterals(pro)
	}
	// Label PCs, then long forms for conditional branches out of range.
	s.labels = growInt32(s.labels, int(a.labels))
	size := 0
	for i := range pro {
		p := &pro[i]
		if p.k == pkLabel {
			s.labels[p.imm] = int32(size)
		}
		size += int(p.sz)
	}
	if len(s.pool) != 0 {
		// Relaxation at most doubles the code; loads that may not reach
		// the pool from there take their long form.
		if lit := e.arch.(baselineLiteralArch); lit.literalsLong(2*size + 16 + 8*len(s.pool)) {
			size = 0
			for i := range pro {
				p := &pro[i]
				if p.k == pkLiteral {
					p.sub = 1
					p.sz = uint8(e.arch.size(e, p))
				}
				if p.k == pkLabel {
					s.labels[p.imm] = int32(size)
				}
				size += int(p.sz)
			}
		}
	}
	table := s.valueTable
	if table == nil {
		table = mathPi4Bytes
	}
	if e.hasTable {
		// As for the pool: relaxation at most doubles the code, and the
		// table follows the pool.
		if tables := e.arch.(baselineTableArch); tables.tableLong(2*size + 32 + 8*len(s.pool) + len(table)) {
			size = 0
			for i := range pro {
				p := &pro[i]
				if p.k == pkTable {
					p.sub = 1
					p.sz = uint8(e.arch.size(e, p))
				}
				if p.k == pkLabel {
					s.labels[p.imm] = int32(size)
				}
				size += int(p.sz)
			}
		}
	}
	relax, _ := e.arch.(baselineRelaxer)
	for changed := (e.branches || relax != nil) && !e.shortBranchBody(size); changed; {
		changed = false
		pc := 0
		for i := range pro {
			p := &pro[i]
			if p.k == pkJumpIf && e.arch.longBranch(p, pc, int(s.labels[p.imm])) {
				p.k, p.sz, changed = pkJumpIfLong, uint8(e.arch.size(e, &bPhys{k: pkJumpIfLong})), true
			} else if relax != nil && (p.k == pkJump || p.k == pkJumpIfLong) && relax.relax(e, p, pc, int(s.labels[p.imm])) {
				changed = true
			}
			pc += int(p.sz)
		}
		if changed {
			size = 0
			for i := range pro {
				p := &pro[i]
				if p.k == pkLabel {
					s.labels[p.imm] = int32(size)
				}
				size += int(p.sz)
			}
		}
	}
	// Frame construction and relaxation size additional records. A
	// placeholder size cannot establish label PCs, even if the total
	// encoded length would happen to match.
	if s.sizeErr != nil {
		return nil, s.takeSizeError("an operation")
	}
	if loopPadding {
		size = baselineTrimLoopPadding(pro, s.labels, int(e.options.LoopAlignment))
	}
	if size >= 1<<27 {
		for i, pc := 0, 0; i < len(pro); i++ {
			p := &pro[i]
			if p.k == pkJump || p.k == pkJumpIfLong {
				from := pc
				if p.k == pkJumpIfLong {
					from += 4
				}
				if d := (int(s.labels[p.imm]) - from) / 4; d < -(1<<25) || d >= 1<<25 {
					return nil, &LimitError{Kind: LimitBranchRange, Needed: d, Limit: 1 << 25, Arch: e.target.architecture, Detail: "baseline branch"}
				}
			}
			pc += int(p.sz)
		}
	}
	if splitManaged(&e.options) {
		// The check branches to the slow path, now laid out.
		e.seqs[split.check.imm].ins[0].Disp = uint64(s.labels[split.slowLabel])
	}
	code := size
	s.poolBase = 0
	if len(s.pool) != 0 {
		s.poolBase = (size + 15) &^ 15
		size = s.poolBase + 8*len(s.pool)
	}
	pooled := size
	s.tableBase = 0
	if e.hasTable {
		s.tableBase = (size + 15) &^ 15
		size = s.tableBase + len(table)
	}
	enc := e.arch.encoder(e, false)
	if _, err := e.arch.encode(e, enc, pro, 0, s.labels); err != nil {
		return nil, baselineEncodeError(err)
	}
	if len(s.pool) != 0 {
		if err := e.arch.(baselineLiteralArch).encodePool(e, enc, code, s.poolBase, s.pool); err != nil {
			return nil, baselineEncodeError(err)
		}
	}
	if e.hasTable {
		if err := e.arch.(baselineTableArch).encodeTable(e, enc, pooled, s.tableBase, table); err != nil {
			return nil, baselineEncodeError(err)
		}
	}
	if err := enc.Err(); err != nil {
		return nil, baselineEncodeError(err)
	}
	if enc.AssembledSize() != size {
		return nil, fmt.Errorf("baseline: encoded %d bytes, laid out %d: %w", enc.AssembledSize(), size, baselineSizeMismatch())
	}
	out := enc.(interface {
		Bytes() []byte
		Relocations() []machine.Relocation
	})
	entry, err := e.entryLayoutNow()
	if err != nil {
		return nil, err
	}
	// One allocation holds the Unit and its baseline part.
	storage := &baselineUnitStorage{}
	u := &storage.base
	*u = baselineUnit{
		options: &storage.unit.options, arch: e.arch, m: e.m, architecture: e.target.architecture,
		phys: slices.Clone(pro), labels: slices.Clone(s.labels), symbols: slices.Clone(e.symbols),
		pool: slices.Clone(s.pool), poolBase: s.poolBase, tableBase: s.tableBase, vshuffles: slices.Clone(e.vshuffles), sequences: slices.Clone(e.seqs), faults: e.fault.table(),
		code: out.Bytes(), relocs: slices.Clone(out.Relocations()),
		arity: len(e.params), paramTypes: e.paramTypes, finalizers: e.finalizers, boundary: e.f.Context.boundary(), native: e.target.native,
		entry: entry, splitSlow: -1, pointerLive: e.pointerLive,
		facts: baselineFacts{
			blocks: len(e.blocks), frame: frame, slots: slots,
			used: a.used, callers: a.callers, flags: a.flags, framedCall: a.hasCall,
			hasCall: e.hasCall || e.hasTailCall, hasGoCall: e.hasGoCall,
			hasSyscall: e.hasSyscall, hasFunctionCall: e.hasFunctionCall, fpArith: e.fpArith,
			memRead: e.memRead, memWrite: e.memWrite, loads: e.loads, stores: e.stores,
			storePointers: e.storePointers, asyncSafe: asyncSafe,
			saved: saved, saveBase: uint64(saveBase),
		},
	}
	if len(u.paramTypes) == 0 {
		u.paramTypes = nil
	}
	if e.options.ManagedCalls {
		u.managed = e.managedUnit()
	}
	if splitManaged(&e.options) {
		u.splitSlow = split.slowLabel
	}
	storage.unit = Unit{baseline: u, view: baselineReport{u}, options: e.options, boundary: u.boundary}
	return &storage.unit, nil
}

// baselineInlineEpilogue is the largest epilogue, in bytes, that each
// return or tail call carries in place of a jump to the shared one: up to
// six restoring instructions on arm64, whose LDP pairs restore all ten
// X19-X28.
const baselineInlineEpilogue = 36

// inlineEpilogue gives each return that jumps to the epilogue, which starts
// at pro[body], its own copy when the epilogue is small, and drops the
// shared one when no block falls into it.
func (e *baselineEngine) inlineEpilogue(pro []bPhys, body int) ([]bPhys, *[]bPhys) {
	a := &e.alloc
	end, size := body+1, 0
	for ; pro[end].k != pkRet; end++ {
		size += int(pro[end].sz)
	}
	end++
	if size += int(pro[end-1].sz); size > baselineInlineEpilogue {
		return pro, &a.inlined
	}
	epi := pro[body+1 : end]
	out := a.inlined[:0]
	for i := range pro {
		p := &pro[i]
		if p.k == pkJump && p.imm == uint64(a.epilogue) {
			out = append(out, epi...)
		} else if i < body || i >= end || a.fallRet {
			out = append(out, *p)
		}
	}
	a.inlined = out
	return out, &a.main
}

// baselineInlineExits bounds the exits inlineExits copies, the epilogue
// and the tail-call epilogues, and with them its search per jump.
const baselineInlineExits = 17

// inlineExits is inlineEpilogue for a function with tail calls: it gives
// each jump to an exit, the epilogue or a tail-call epilogue in
// pro[body:end], its own copy when the exit is small, and drops a shared
// exit that no other branch targets and no block falls into. The exits
// hold no branches, so one pass over the body both copies and counts the
// other references, after one over the stubs and slow path that follow.
func (e *baselineEngine) inlineExits(pro []bPhys, body, end int) ([]bPhys, *[]bPhys) {
	a := &e.alloc
	type exit struct {
		label      uint64
		start, end int
		inline     bool
		refs       int
	}
	var buf [baselineInlineExits]exit
	exits := buf[:0]
	copies := false
	scanned := body
	for len(exits) < len(buf) && scanned < end {
		i := scanned
		if allocationCheckEnabled && pro[i].k != pkLabel {
			panic("inline exits: an exit without a label")
		}
		x := exit{label: pro[i].imm, start: i}
		size := 0
		for i++; pro[i].k != pkRet && pro[i].k != pkTailCall; i++ {
			size += int(pro[i].sz)
		}
		size += int(pro[i].sz)
		scanned = i + 1
		x.end, x.inline = scanned, size <= baselineInlineEpilogue
		copies = copies || x.inline
		exits = append(exits, x)
	}
	if !copies {
		return pro, &a.inlined
	}
	find := func(label uint64) *exit {
		for k := range exits {
			if exits[k].label == label {
				return &exits[k]
			}
		}
		return nil
	}
	// count records p's reference to an exit that stays shared.
	count := func(p *bPhys) {
		switch p.k {
		case pkJump, pkJumpIf, pkJumpIfLong:
			if x := find(p.imm); x != nil {
				x.refs++
			}
		case pkJumpTable:
			for _, id := range jumpTableLabels(e.seqs, p) {
				if x := find(uint64(id)); x != nil {
					x.refs++
				}
			}
		}
	}
	for i := end; i < len(pro); i++ {
		count(&pro[i])
	}
	if a.fallRet && exits[0].label == uint64(a.epilogue) {
		exits[0].refs++
	}
	out := a.inlined[:0]
	for i := range pro[:body] {
		p := &pro[i]
		if p.k == pkJump {
			if x := find(p.imm); x != nil && x.inline {
				out = append(out, pro[x.start+1:x.end]...)
				continue
			}
		}
		count(p)
		out = append(out, *p)
	}
	for _, x := range exits {
		if !x.inline || x.refs != 0 {
			out = append(out, pro[x.start:x.end]...)
		}
	}
	out = append(out, pro[scanned:]...)
	a.inlined = out
	return out, &a.main
}

// calleeSaves adds the stores (k pkSpill) or loads (pkReload) of the saved
// registers to consecutive slots from base, and returns their number of
// records; with a nil add it only counts. On arm64 consecutive general
// registers pair into one STP or LDP while the pair's slots are in reach.
func (e *baselineEngine) calleeSaves(add func(bPhys), k uint8, saved, base uint64) int {
	n, slot := 0, base
	for m := saved; m != 0; n++ {
		r := int8(bits.TrailingZeros64(m))
		m &= m - 1
		if s := int8(bits.TrailingZeros64(m)); m != 0 && e.archID == archARM64 && s < fpBase && arm64PairFits(e, slot) {
			m &= m - 1
			if add != nil {
				add(bPhys{k: k + pkSpillPair - pkSpill, a: r, b: s, imm: slot})
			}
			slot += 2
			continue
		}
		if add != nil {
			add(bPhys{k: k, a: r, imm: slot})
		}
		slot++
	}
	return n
}

// baselineUnitStorage allocates a baseline Unit together with its code.
type baselineUnitStorage struct {
	unit Unit
	base baselineUnit
}

// baselineFacts are the allocation and effect facts of a baseline function
// that its report is built from.
type baselineFacts struct {
	blocks, frame, slots int
	// used are the registers the body writes, callers those its calls
	// clobber; flags reports a flags write and framedCall a lowered call.
	used, callers      uint64
	flags, framedCall  bool
	hasCall, hasGoCall bool
	hasSyscall         bool
	hasFunctionCall    bool
	fpArith            bool
	memRead, memWrite  bool
	loads, stores      bool
	storePointers      bool
	// asyncSafe: block labels carry bLabelAsyncSafe and the first label
	// after the body bLabelOutOfLine, from which goUnwind derives the
	// async-safe PC ranges (async_safe.go).
	asyncSafe bool
	// saved are the callee-saved registers the prologue stores, to the
	// slots from saveBase (FrameTable).
	saved, saveBase uint64
}

// Trial encoders can reject a record directly or through a sticky error.
// Keep the first recorded machine rejection, even after a bare limit.
// Machine rejections use final encoding's classification.
func (s *baselineEmitState) recordSizeError(direct, sticky error) {
	if s.sizeErr != nil && s.sizeErr != ErrBackendLimit {
		return
	}
	for _, cause := range []error{direct, sticky} {
		if errors.Is(cause, machine.ErrInvalidInstruction) || errors.Is(cause, machine.ErrUnsupportedOperation) {
			s.sizeErr = baselineEncodeError(cause)
			return
		}
	}
	s.sizeErr = ErrBackendLimit
}

func (s *baselineEmitState) takeSizeError(what string) error {
	err := s.sizeErr
	s.sizeErr = nil
	return fmt.Errorf("baseline: %s does not encode: %w", what, err)
}

// In checked builds, a rejected machine instruction must survive the
// optimized tier's SSA retry. Mark it here, since earlier lowering stages
// can deliberately decline operations with the same machine errors.
var errBaselineEncoding = errors.New("shared engine rejected instruction")

// A layout mismatch is an encoder failure on already validated input.
// Preserve the ordinary error class and stop retries in checked builds.
func baselineSizeMismatch() error {
	if allocationCheckEnabled {
		return fmt.Errorf("%w: %w", errBaselineEncoding, ErrInvalidFunction)
	}
	return ErrInvalidFunction
}

func baselineCheckFailure(err error) bool {
	return allocationCheckEnabled && err != nil && (allocationCheckFailure(err) || errors.Is(err, errBaselineEncoding))
}

func baselineEncodeError(err error) error {
	if errors.Is(err, ErrInvalidFunction) || errors.Is(err, ErrUnsupported) || errors.Is(err, ErrBackendLimit) {
		return err
	}
	if allocationCheckEnabled && (errors.Is(err, machine.ErrInvalidInstruction) || errors.Is(err, machine.ErrUnsupportedOperation)) {
		err = fmt.Errorf("%w: %w", errBaselineEncoding, err)
	}
	if errors.Is(err, machine.ErrInvalidInstruction) {
		// The engine handed the encoder an operand it cannot encode for a
		// validated program: a compiler bug, not a limit of the function.
		// Real limits (branch reach, frames, spill words) are reported
		// before encoding or as a LimitError.
		return fmt.Errorf("baseline encoding: internal error: %w", err)
	}
	return fmt.Errorf("baseline encoding: %w: %w", ErrBackendLimit, err)
}

// exceedsGoroutineStack reports whether u's frame and outgoing call space
// exceed what a Template's Bind accepts for f (see exceedsGoroutineStack).
func (u *baselineUnit) exceedsGoroutineStack(f Func) bool {
	return exceedsGoroutineStack(f, u.architecture, u.facts.frame+u.callStackBytes())
}

// exceedsGoroutineStack reports whether f is an entry for a goroutine stack
// without a split prologue (ContextNative, and ContextGoManaged in a build
// without split prologues) whose stack use exceeds what a Template's Bind
// accepts: 640 bytes, 240 on 386 (execution.NewCode).
func exceedsGoroutineStack(f Func, architecture string, bytes int) bool {
	if f.Context == ContextForeign || f.Context == ContextExternal || f.Context == ContextGoManaged && splitPrologues {
		return false
	}
	limit := 640
	if architecture == "386" {
		limit = 240
	}
	return bytes > limit
}

func (u *baselineUnit) callStackBytes() int {
	if u.facts.framedCall {
		return u.m.callPush
	}
	return 0
}

// Ordinary templates only need the signature, arguments and stack sizes.
// Materialize result locations for managed templates and full reports.
func (u *baselineUnit) fillFrame(r *abi.EmissionReport) {
	r.Architecture, r.Signature = u.architecture, u.options.signature
	r.ArgumentLocations = u.entry.arguments
	r.StackBytes, r.CallStackBytes = u.facts.frame, u.callStackBytes()
	if u.options.Stack != abi.StackPlatform {
		r.WorkspaceBytes = u.facts.slots * 8
	}
}

func (u *baselineUnit) frameReport() abi.EmissionReport {
	var r abi.EmissionReport
	u.fillFrame(&r)
	switch {
	case len(u.entry.results) > 1:
		r.ResultLocations = u.entry.results
	case len(u.entry.result.Words) == 0:
		// A function without a result (baselineEngine.resultless).
		r.ResultLocations = []abi.ValueLocation{}
	default:
		r.ResultLocations = []abi.ValueLocation{u.entry.result}
	}
	return r
}

// buildReport builds the unit's resource and effect report.
func (u *baselineUnit) buildReport() abi.EmissionReport {
	f := &u.facts
	o := u.options
	r := u.frameReport()
	r.LoweringStats = abi.LoweringStats{Blocks: f.blocks, Allocations: 1}
	r.CPU, r.ABI, r.GoManaged = reportCPU(*o), o.ABI, o.ManagedCalls
	r.Stack, r.StackPointer = o.Stack, o.StackPointer
	r.ArgumentRegisters = make([]string, u.arity)
	r.ResultRegisters = make([]string, len(r.ResultLocations))
	for i, location := range r.ResultLocations {
		r.ResultRegisters[i] = singleABIRegister(location)
	}
	r.FlagsClobbered, r.CodeBytes, r.WorkspaceAlignment = f.flags, len(u.code), 8
	r.SpillStorage = abi.SpillNone
	r.FPStatusModified = f.fpArith || f.hasCall
	r.MayReadMemory, r.MayWriteMemory = f.memRead, f.memWrite
	r.HasSystemCalls, r.HasFunctionCalls = f.hasSyscall, f.hasFunctionCall
	r.ExplicitMemoryReads, r.ExplicitMemoryWrites = f.loads, f.stores
	r.VectorOperations = u.vectorOperations
	for k := range r.ArgumentRegisters {
		r.ArgumentRegisters[k] = singleABIRegister(u.entry.arguments[k])
	}
	if r.WorkspaceBytes != 0 {
		target := newMachineTarget(*o)
		r.WorkspaceRegister = target.RegisterName(target.WorkspaceRegister())
		r.SpillStorage = abi.SpillWorkspace
	}
	if f.frame != 0 && f.slots != 0 {
		r.SpillStorage = abi.SpillStack
	}
	saved := u.m.saved
	written := f.used | f.callers
	adjust, own := u.arch.(baselineReporter)
	if o.Stack == abi.StackNoUse && !own {
		written &^= regBit(8)
	}
	for m := written &^ saved & bankMaskGP; m != 0; m &= m - 1 {
		r.ClobberedRegisters = append(r.ClobberedRegisters, u.arch.registerName(int8(bits.TrailingZeros64(m))))
	}
	for m := written &^ saved &^ bankMaskGP; m != 0; m &= m - 1 {
		r.ClobberedFPRegisters = append(r.ClobberedFPRegisters, u.arch.registerName(int8(bits.TrailingZeros64(m))))
	}
	if f.framedCall && u.architecture == "arm64" && !slices.Contains(r.ClobberedRegisters, "X30") {
		r.ClobberedRegisters = append(r.ClobberedRegisters, "X30")
	}
	if own {
		adjust.adjustReport(u, &r)
	}
	if splitManaged(o) {
		splitReport(&r)
	}
	return r
}

// reportView builds the report on first use.
func (u *baselineUnit) reportView() abi.Report {
	u.reportOnce.Do(func() { u.report = abi.ReportOf(u.buildReport()) })
	return u.report
}

// collectLiterals gives each pkLiteral in ps its pool entry, replacing the
// value in imm with the entry's index.
func (e *baselineEngine) collectLiterals(ps []bPhys) {
	s := &e.emit
	for i := range ps {
		p := &ps[i]
		if p.k != pkLiteral {
			continue
		}
		if s.poolIndex == nil {
			s.poolIndex = map[uint64]int32{}
		}
		if len(s.pool) == 0 {
			clear(s.poolIndex)
		}
		if p.w == 128 {
			// A vector constant (bOpVConst): two words at an even index,
			// 16-byte aligned, as the pool is.
			c := e.vconsts[p.imm]
			index := -1
			for k := 0; k+1 < len(s.pool); k += 2 {
				if s.pool[k] == c[0] && s.pool[k+1] == c[1] {
					index = k
					break
				}
			}
			if index < 0 {
				if len(s.pool)%2 != 0 {
					s.pool = append(s.pool, 0)
				}
				index = len(s.pool)
				s.pool = append(s.pool, c[0], c[1])
			}
			p.imm = uint64(index)
			continue
		}
		index, ok := s.poolIndex[p.imm]
		if !ok {
			index = int32(len(s.pool))
			s.poolIndex[p.imm] = index
			s.pool = append(s.pool, p.imm)
		}
		p.imm = uint64(index)
	}
}

// renderListing replays the physical records into the text assembler.
func (u *baselineUnit) renderListing() {
	e := &baselineEngine{options: *u.options, m: u.m, symbols: u.symbols, arch: u.arch, vshuffles: u.vshuffles, seqs: u.sequences}
	e.emit.poolBase, e.emit.tableBase, e.emit.framed = u.poolBase, u.tableBase, u.facts.frame > 0
	enc := u.arch.encoder(e, true)
	pc, err := u.arch.encode(e, enc, u.phys, 0, u.labels)
	if err != nil {
		u.listingErr = err
		return
	}
	if len(u.pool) != 0 {
		if err := u.arch.(baselineLiteralArch).encodePool(e, enc, pc, u.poolBase, u.pool); err != nil {
			u.listingErr = err
			return
		}
		pc = u.poolBase + 8*len(u.pool)
	}
	if u.tableBase != 0 {
		if err := u.arch.(baselineTableArch).encodeTable(e, enc, pc, u.tableBase, u.code[u.tableBase:]); err != nil {
			u.listingErr = err
			return
		}
	}
	if err := enc.Err(); err != nil {
		u.listingErr = err
		return
	}
	u.listing = enc.(interface{ Text() string }).Text()
}

func (u *baselineUnit) templateFor(view abi.Report) (*execution.Template, error) {
	u.templateOnce.Do(func() {
		// As in Unit.Template, a managed frame is checked before the host,
		// so its limits report the same error on any host.
		if u.boundary == boundaryManaged {
			if err := u.managedFrameError(); err != nil {
				u.templateErr = err
				return
			}
		}
		// As in Unit.encoded, only external code skips the host checks.
		if u.boundary != boundaryExternal {
			if err := validateEmissionTarget(*u.options, emitNative); err != nil {
				u.templateErr = err
				return
			}
		}
		if u.boundary == boundaryManaged {
			u.template, u.templateErr = u.managedTemplate(view)
			return
		}
		emission := emissionTemplate{Bytes: u.code, Relocations: u.relocs}
		u.fillFrame(&emission.Report)
		if u.facts.storePointers && u.boundary != boundaryExternal {
			// The write barrier's runtime addresses (store_pointer.go).
			code, relocs, err := u.linkBridges()
			if err != nil {
				u.templateErr = err
				return
			}
			emission.Bytes, emission.Relocations = code, relocs
		}
		u.template = newExecutableTemplate(emission, view, u.arity, u.paramTypes, u.finalizers, u.options.ABI,
			u.boundary == boundaryForeign, false, u.boundary == boundaryExternal, nil, nil, false, u.options.Harden)
	})
	return u.template, u.templateErr
}

// lowerBaseline lowers a program in the baseline tier by feeding its
// segments to a Stream. checkpoints reports a program with a checkpoint
// operation, which only the engine lowers: its result is final at either
// tier, and it scalarizes vectors as TierBaseline does.
func lowerBaseline(t Target, program ir.Input, f Func, scalarize bool) (u *Unit, checkpoints bool, err error) {
	if len(f.Constants) != 0 {
		bound, err := bindSymbols(program, f.Constants, architecturePointerBits(t.resolved().architecture), f.MathNaN, nil)
		if err != nil {
			return nil, false, err
		}
		program = bound
		f.Constants = nil
	}
	var view ir.Program
	if _, err := validatedSourceInto(program, &view); err != nil {
		return nil, false, err
	}
	source := &view
	// Programs the SSA pipeline cannot lower are the engine's alone,
	// vectors scalarized.
	checkpoints = programHasCheckpoints(source) || engineOnlyProgram(source, t.resolved().architecture, f.ABI) ||
		ebpfRegionEngineOnly(source, t.resolved().spec.RegionBits)
	scalarize = scalarize || checkpoints
	u, err = lowerBaselineSource(t, program, source, f, scalarize)
	return u, checkpoints, err
}

// lowerBaselineSource is lowerBaseline for the validated source of program.
func lowerBaselineSource(t Target, program ir.Input, source *ir.Program, f Func, scalarize bool) (*Unit, error) {
	// SSA scalarizes vectors in control-flow programs, in Vars, and on
	// ppc64le. In the remaining programs compare the legalizations only
	// when the engine could keep an additional operation native.
	arch := t.resolved().architecture
	// An engine-native CRC is an improvement even when both vector
	// plans scalarize the same SHA operations.
	preferCRC := CryptoLowering && hasCRC(source) && !allocationCheckEnabled && !f.Harden && nativeCRC(t.resolved().cpu)
	scalarize = scalarize || preferCRC
	ssaScalar := source.Control != nil || len(source.Variables) != 0 || arch == "ppc64le"
	compareVectors := false
	if !scalarize && !ssaScalar && programHasVectors(source) {
		compareVectors = engineVectorCandidate(source, arch)
		if !compareVectors {
			return nil, errBaselineVectors
		}
	}
	native := (scalarize || ssaScalar || compareVectors) && baselineNativeVectors(t, f, source)
	if !scalarize && !native && (compareVectors || ssaScalar && programHasVectors(source)) {
		return nil, errBaselineVectors
	}
	var vectorOperations []abi.VectorOperation
	if native {
		// The engine lowers the native pieces itself; the legalizer
		// scalarizes the rest lane by lane, at fixed widths (native.go).
		resolved, err := resolvedSource(program, architecturePointerBits(t.resolved().architecture))
		if err != nil {
			return nil, err
		}
		options := t.resolved().options(f)
		scalar, ops, err := legalizeVectorsFor(resolved, options, false, true)
		if err != nil {
			return nil, err
		}
		// programSegments consumes the rows synchronously. Release them
		// even on early fallback, but never release caller-owned input.
		if scalar != resolved {
			defer releaseEngineVectorRows(scalar.Instructions)
		}
		if !scalarize && !slices.ContainsFunc(ops, func(o abi.VectorOperation) bool { return o.Lowering != abi.Scalarized }) {
			return nil, errBaselineVectors
		}
		if compareVectors {
			_, ssaOps, err := legalizeVectors(resolved, options)
			if err == nil && !engineAvoidsScalarization(ops, ssaOps) {
				return nil, errBaselineVectors
			}
		}
		source, vectorOperations = scalar, ops
		s, err := newBaselineStream(t, f)
		if err != nil {
			return nil, err
		}
		s.baseline.wholeProgram, s.baseline.nativeVectors = true, true
		if err := programSegments(source, s.Segment); err != nil {
			return nil, err
		}
		u, err := s.Unit()
		if err != nil {
			return nil, err
		}
		u.baseline.vectorOperations = vectorOperations
		return u, nil
	}
	s, err := newBaselineStream(t, f)
	if err != nil {
		return nil, err
	}
	s.baseline.wholeProgram = true
	err = programSegments(source, s.Segment)
	cpu := ebpfCPU{}
	if err != nil && arch == "ebpf" {
		cpu = ebpfCPUOf(t.resolved().options(f))
	}
	if err != nil && errors.Is(err, ErrUnsupported) && (programHasVectors(source) || hasCRC(source) || slices.ContainsFunc(source.Instructions, func(i ir.Instruction) bool { return scalarMath(&i) || ebpfLegalized(arch, cpu, &i) })) {
		// Vectors are scalarized lane by lane before the baseline sees
		// them, as the optimized tier does in control programs. A Stream
		// scalarizes them segment by segment instead.
		options := t.resolved().options(f)
		options.Features = []string{}
		resolved, rerr := resolvedSource(program, architecturePointerBits(t.resolved().architecture))
		if rerr != nil {
			return nil, rerr
		}
		scalar, ops, lerr := legalizeVectorsWithStorage(resolved, options, false, preferCRC, true)
		if lerr != nil {
			return nil, lerr
		}
		if scalar != resolved {
			defer releaseEngineVectorRows(scalar.Instructions)
		}
		source, vectorOperations = scalar, ops
		if s, err = newBaselineStream(t, f); err != nil {
			return nil, err
		}
		err = programSegments(source, s.Segment)
	}
	if err != nil {
		return nil, err
	}
	u, err := s.Unit()
	if err != nil {
		return nil, err
	}
	u.baseline.vectorOperations = vectorOperations
	if t.resolved().spec.Tier == TierOptimized {
		u.baseline.program = program
	}
	return u, nil
}

// errBaselineVectors hands TierOptimized vector programs to SSA.
var errBaselineVectors = unsupportedf("vector program")

func programHasVectors(p *ir.Program) bool {
	for i := range p.Instructions {
		ins := &p.Instructions[i]
		if ins.Type.Kind == ir.VectorKind || ins.Type.Kind == ir.MaskKind || ins.Op >= ir.OpVLoad && ins.Op <= ir.OpVInsertZero || batchAScalar(ins.Op) {
			return true
		}
	}
	for _, v := range p.Variables {
		if v.Type.Kind == ir.VectorKind || v.Type.Kind == ir.MaskKind {
			return true
		}
	}
	if p.Control != nil {
		for _, types := range p.Control.ParamTypes {
			for _, t := range types {
				if t.Kind == ir.VectorKind || t.Kind == ir.MaskKind {
					return true
				}
			}
		}
	}
	return false
}

// baselineTableBytes returns an embedded table's bytes from pc: zero padding
// to base, then data.
func baselineTableBytes(pc, base int, data []byte) []byte {
	return append(make([]byte, base-pc, base-pc+len(data)), data...)
}

// baselinePoolBytes returns the literal pool's bytes from pc: zero padding
// to base, then each entry, little-endian.
func baselinePoolBytes(e *baselineEngine, pc, base int, pool []uint64) []byte {
	n := base - pc + 8*len(pool)
	buf := e.emit.poolBytes[:0]
	if cap(buf) < n {
		buf = make([]byte, 0, n)
	}
	buf = buf[:base-pc]
	clear(buf)
	for _, v := range pool {
		buf = binary.LittleEndian.AppendUint64(buf, v)
	}
	e.emit.poolBytes = buf
	return buf
}

// Countdown growth hands the new buffer to main. If inlineEpilogue or
// inlineExits returned &a.main as the spare, it now names the input instead.
func (e *baselineEngine) countdownBuffers(pro []bPhys, spare *[]bPhys) ([]bPhys, *[]bPhys) {
	a := &e.alloc
	before := &pro[0]
	pro = e.arm64Countdown(pro)
	if &pro[0] != before {
		a.main = pro[:0]
		spare = &a.inlined
	}
	return pro, spare
}

// arm64Countdown keeps a signed entry test but rotates a small countdown's
// back edge to the first body label. A positive 64-bit counter decremented
// once yields a nonnegative result. SUBS therefore produces the same NZCV
// as comparing that result to zero, and NE is equivalent to GT. Place the
// latch directly after the straight path that jumped over the longer arm.
func (e *baselineEngine) arm64Countdown(ps []bPhys) []bPhys {
	var at, incoming []int32
	var pairs []int32
	next := 0
	for j := 2; j+1 < len(ps); j++ {
		back, dec := ps[j], ps[j-1]
		if back.k != pkJump || back.d != 0 || dec.k != pkOpImm || dec.sub != uint8(ir.OpSub) || dec.imm != 1 ||
			dec.w != 64 || dec.a != dec.b || dec.d != 0 || dec.a < 0 || dec.a >= 31 || dec.a == arm64X16 || dec.a == arm64X17 {
			continue
		}
		if at == nil {
			// Borrow the label scratch before loop alignment assigns PCs.
			n := int(e.alloc.labels)
			e.emit.labels = growInt32(e.emit.labels, 3*n)
			at, incoming = e.emit.labels[:n], e.emit.labels[n:2*n]
			pairs = e.emit.labels[2*n : 2*n]
			clear(at)
			clear(incoming)
			for i, p := range ps {
				switch p.k {
				case pkLabel:
					at[p.imm] = int32(i)
				case pkJump, pkJumpIf, pkJumpIfLong:
					incoming[p.imm]++
				case pkJumpTable:
					for _, id := range jumpTableLabels(e.seqs, &p) {
						incoming[id]++
					}
				}
			}
		}
		h := int(at[back.imm])
		if h < next || j-h < 9 || j-h > 64 || ps[h].k != pkLabel || ps[h].sub != 0 || ps[h].imm != back.imm {
			continue
		}
		cmp, guard, body, exit := ps[h+1], ps[h+2], ps[h+3], ps[j+1]
		if cmp.k != pkCmpImm || cmp.b != dec.a || cmp.w != 64 || cmp.d != 0 || cmp.imm != 0 ||
			guard.k != pkJumpIf || guard.d != 0 || guard.sub != uint8(ir.BranchLessEqual) ||
			body.k != pkLabel || exit.k != pkLabel || exit.imm != guard.imm {
			continue
		}

		// Every explicit entry into the body (including a table edge) must
		// originate inside it. Only admit operations with known destinations.
		split, skip, entries := -1, -1, 0
		valid := true
		for i := h + 3; i < j-1 && valid; i++ {
			p := ps[i]
			switch p.k {
			case pkLabel:
				valid = p.sub == 0
				entries += int(incoming[p.imm])
			case pkJumpIf, pkJump:
				to := int(at[p.imm])
				if to >= h+3 && to < j-1 {
					entries--
				} else if to != j+1 {
					valid = false
				}
				if p.k == pkJump {
					valid = valid && p.d == 0 && skip < 0 && split == i+1 && to == j-2
					skip = i
				} else if skip < 0 {
					valid = valid && split < 0
					split = to
				}
			case pkCmp, pkCmpImm:
			case pkConst, pkMove:
				valid = p.a != dec.a
			case pkOp, pkOpImm:
				switch ir.Opcode(p.sub) {
				case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor:
					valid = p.a != dec.a
				default:
					valid = false
				}
			default:
				valid = false
			}
		}
		if !valid || entries != 0 || skip < 0 || split >= j-2 {
			continue
		}
		// Each match owns at least two distinct labels, so the final
		// third of label scratch holds all non-overlapping edits.
		pairs = append(pairs, int32(skip), int32(j))
		next = j + 1
	}
	if len(pairs) == 0 {
		return ps
	}
	// Each edit adds a jump and a second decrement. Move the suffix and the slow arm
	// backwards once, preserving source positions for earlier edits.
	end := len(ps)
	ps = slices.Grow(ps, len(pairs))[:end+len(pairs)]
	for k := len(pairs); k > 0; k -= 2 {
		skip, j := int(pairs[k-2]), int(pairs[k-1])
		latch, dec, back := ps[j-2], ps[j-1], ps[j]
		h := int(at[back.imm])
		dec.d = arm64SetFlags
		back.k, back.sub, back.imm = pkJumpIf, uint8(ir.BranchNotEqual), ps[h+3].imm
		offset := k
		dst := skip + offset - 2
		copy(ps[j+1+offset:], ps[j+1:end])
		// The long path counts down directly instead of jumping to the
		// short path's latch. Its zero case falls through to the exit.
		ps[j+offset-1], ps[j+offset] = dec, back
		// Keep the latch label with the slow arm so its early branches
		// stay forward. A backward edge would align the hot decrement.
		ps[j+offset-2] = latch
		copy(ps[dst+3:], ps[skip+1:j-2])
		ps[dst], ps[dst+1] = dec, back
		ps[dst+2] = bPhys{k: pkJump, imm: ps[h+2].imm, sz: 4}
		end = skip
	}
	return ps
}

// Only a record-only frame can disappear from the entry. No slots or
// callee saves may depend on its SP adjustment.
func (e *baselineEngine) wrapFrame(frame int, saved uint64) bool {
	a := &e.alloc
	return frame == 32 && a.hasCall && saved == 0 && a.nslots == e.stack.first
}

// Keep the entry and every return frameless. Only the call needs FP/LR.
// spare is supplied by the producer, never inferred from slice lengths.
func (e *baselineEngine) wrapColdCalls(pro []bPhys, spare *[]bPhys) []bPhys {
	// Safety and scope: only external object calls. Gateway and Go entries
	// retain their frame contracts. Exclude stack arguments, nonlocal edges,
	// special frame observers and hardening. frameValues is also covered by
	// the physical record allowlist below.
	if !e.optimizeARM64() || e.f.Context != ContextExternal || !e.frameRecord || !e.f.PCRelativeSymbols ||
		e.frameValues || e.async || e.fault.any || e.checkpoints || e.hasTable ||
		len(e.params) > 8 || len(e.scopes) != 1 || len(pro) < 4 || pro[0].k != pkFrameEnter || pro[0].sub != 1 || pro[0].imm != 32 {
		return pro
	}
	// The back-edge guard is only a cost limit. countdownBuffers keeps the
	// input and spare distinct even for loops. The 64-block limit also bounds
	// the bitsets below. Only consider cold calls with a call-free return.
	if e.alloc.backEdge || len(e.blocks) > 64 || !e.coldCalls() {
		return pro
	}
	// Propagate both possible path states. A call on a previously called
	// path would transact the frame twice.
	var seen [2]uint64
	var work = [2]uint64{1, 0}
	fast := false
	for state := 0; state < 2; state++ {
		for work[state] != 0 {
			b := bits.TrailingZeros64(work[state])
			bit := uint64(1) << b
			work[state] &^= bit
			if seen[state]&bit != 0 {
				continue
			}
			seen[state] |= bit
			next := state
			blk := &e.blocks[b]
			if blk.calls {
				if state != 0 {
					return pro
				}
				next = 1
				calls := 0
				for i := blk.first; i < blk.end; i++ {
					if r := e.recs[i]; r.op == ir.OpCallC {
						calls++
						// Cost: at most one call. Safety: target plus at most
						// eight register arguments, no outgoing stack operands.
						if calls > 1 || r.n > 9 {
							return pro
						}
					}
				}
				if calls != 1 {
					return pro
				}
			}
			if blk.term == ir.TermTailCall && blk.nArgs > 9 {
				return pro
			}
			if next == 0 && (blk.term == ir.TermReturn || blk.term == ir.TermTailCall) {
				fast = true
			}
			var buf [2]int32
			for _, t := range e.successors(b, &buf) {
				work[next] |= uint64(1) << t
			}
		}
	}
	if !fast {
		return pro
	}
	// Safety: move only ordinary C calls. No SP-relative accesses,
	// saves or frame observers. Replace only matching leaves before RET.
	var leave bPhys
	calls := 0
	for i := 1; i < len(pro); i++ {
		p := pro[i]
		switch p.k {
		case pkFrameLeave:
			if p.sub != 1 || p.imm != 32 || i+1 == len(pro) || pro[i+1].k != pkRet && pro[i+1].k != pkTailCall {
				return pro
			}
			leave = p
		case pkTailCall:
			if p.sub != arm64DirectTail && (p.sub != 1 || p.imm != 32) {
				return pro
			}
		case pkCall:
			if p.sub != uint8(ir.OpCallC) {
				return pro
			}
			calls++
		case pkLabel, pkMove, pkConst, pkSymbol, pkOp, pkOpImm, pkCmp, pkCmpImm, pkJump, pkJumpIf, pkRet, pkLiteral, pkFloatABI, pkMemory, pkSetCond:
		default:
			return pro
		}
	}
	if leave.sz == 0 || calls == 0 {
		return pro
	}
	if allocationCheckEnabled && cap(*spare) > 0 {
		// Either slice can start partway through a backing array.
		dst := (*spare)[:cap(*spare)]
		for i := range dst {
			if &dst[i] == &pro[0] {
				panic("shrink wrap: overlapping buffers")
			}
		}
		for i := range pro {
			if &pro[i] == &dst[0] {
				panic("shrink wrap: overlapping buffers")
			}
		}
	}
	out := (*spare)[:0]
	for _, p := range pro[1:] {
		switch p.k {
		case pkFrameLeave:
		case pkCall:
			out = append(out, pro[0], p, leave)
		case pkTailCall:
			// The tail leaves no frame: the call's own frame is closed.
			if p.sub != arm64DirectTail {
				p = bPhys{k: pkTailCall, sz: 4}
			}
			out = append(out, p)
		case pkJump:
			// A jump to a tail epilogue becomes the frameless tail itself,
			// as arm64LeafTails does. The epilogue stays for fall-through.
			for _, tail := range e.alloc.tails {
				if p.imm == uint64(tail.label) {
					p = bPhys{k: pkTailCall, sz: 4}
					if tail.symbol != 0 {
						p.sub, p.imm = arm64DirectTail, tail.symbol
					}
					break
				}
			}
			out = append(out, p)
		default:
			out = append(out, p)
		}
	}
	*spare = out[:0]
	return out
}

// arm64LeafTails redirects the allocator's unconditional exit jumps in
// place. The target and argument permutation is already complete here.
func (e *baselineEngine) arm64LeafTails(saved uint64) bool {
	a := &e.alloc
	// Safety: only external or foreign AAPCS64 code without other frame
	// users. A faulting access needs no frame once its handler takes the
	// fault address from the carrier (faultCarrierDirect): every PC that may
	// fault then has the same, frameless, state.
	if e.archID != archARM64 || e.options.Harden || !e.frameRecord || e.f.Context != ContextExternal && e.f.Context != ContextForeign || e.f.ABI != abi.C ||
		e.hasCall || e.hasGoCall || e.hasSyscall || e.frameValues || e.fault.slot >= 0 ||
		e.async || e.checkpoints || e.hasTable || len(e.scopes) != 1 || len(e.params) > 8 ||
		saved != 0 || a.nslots != e.stack.first || len(e.stack.areas) != 0 || len(a.tails) == 0 {
		return false
	}
	// Stubs (fault and branch edges) run frameless too: only moves,
	// constants and their jumps, none to a dropped tail label.
	for _, p := range a.stubs {
		switch p.k {
		case pkLabel, pkMove, pkConst:
		case pkJump:
			for _, tail := range a.tails {
				if p.imm == uint64(tail.label) {
					return false
				}
			}
		default:
			return false
		}
	}
	// Cost: bound the per-branch search for the shared tail labels.
	if len(a.tails) > 16 {
		return false
	}
	for _, tail := range a.tails {
		if tail.symbol != 0 && !e.f.PCRelativeSymbols {
			return false
		}
	}
	for _, b := range e.blocks {
		if b.term == ir.TermTailCall && b.nArgs > 9 {
			return false
		}
	}
	body := a.main[a.reserve:]
	for _, p := range body {
		switch p.k {
		case pkJumpIf:
			// A conditional transfer cannot replace the unconditional tail.
			for _, tail := range a.tails {
				if p.imm == uint64(tail.label) {
					return false
				}
			}
		case pkLabel, pkMove, pkConst, pkSymbol, pkOp, pkOpImm, pkCmp, pkCmpImm, pkJump, pkLiteral, pkFloatABI, pkMemory, pkSetCond:
		default:
			return false
		}
	}
	var drop []int
	for i, p := range body {
		if p.k != pkJump {
			continue
		}
		for _, tail := range a.tails {
			if p.imm != uint64(tail.label) {
				continue
			}
			q := bPhys{k: pkTailCall, sz: 4}
			if tail.symbol != 0 {
				q.sub, q.imm = arm64DirectTail, tail.symbol
			} else if j := arm64TailTarget(body, i); j >= 0 {
				// Branch through the target's own register: nothing
				// restores registers or leaves a frame before it.
				q.sub, q.a = arm64RegisterTail, body[j].b
				drop = append(drop, j)
			}
			body[i] = q
			break
		}
	}
	if len(drop) != 0 {
		out := body[:0]
		for i, p := range body {
			if len(drop) != 0 && drop[0] == i {
				drop = drop[1:]
				continue
			}
			out = append(out, p)
		}
		a.main = a.main[:a.reserve+len(out)]
	}
	return true
}

// arm64TailTarget returns the index of the move that places the target of
// the tail call jumping at body[i] in the call-target register X16, when
// the moves after it up to the jump leave both its source and X16 alone,
// or -1.
func arm64TailTarget(body []bPhys, i int) int {
	for j := i - 1; j >= 0; j-- {
		p := &body[j]
		if p.k != pkMove && p.k != pkConst {
			return -1
		}
		if p.k == pkMove && p.a == arm64X16 {
			if p.b < 0 || p.b >= fpBase || p.b == arm64X16 {
				return -1
			}
			for k := j + 1; k < i; k++ {
				if q := &body[k]; q.a == p.b || q.a == arm64X16 || q.k == pkMove && q.b == arm64X16 {
					return -1
				}
			}
			return j
		}
	}
	return -1
}

// Check the final stream, including any labels introduced by exit layout.
func (e *baselineEngine) checkDroppedTailLabels(pro []bPhys) {
	check := func(label uint64) {
		for _, tail := range e.alloc.tails {
			if label == uint64(tail.label) {
				panic("arm64 leaf tail: branch to dropped label")
			}
		}
	}
	for _, p := range pro {
		switch p.k {
		case pkJump, pkJumpIf, pkJumpIfLong:
			check(p.imm)
		case pkJumpTable:
			for _, id := range jumpTableLabels(e.seqs, &p) {
				check(uint64(id))
			}
		}
	}
}
