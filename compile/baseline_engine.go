package compile

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/backend/sequence"
	"github.com/nyanjit/nyanjit/ir"
)

// The baseline tier (TierBaseline) compiles a function without building SSA.
// Stream.Segment converts each ir.Segment to pointer-free records (bRec) and
// per-block facts (bBlock); Stream.Unit then runs:
//
//  1. analysis (baseline_analysis.go): label resolution, reverse postorder,
//     dominators and the dominance check, loop depth, liveness of the values
//     used outside their defining block, and Var weights;
//  2. allocation (baseline_alloc.go, baseline_lower.go): one forward pass in
//     layout order that keeps values in registers with next-use eviction,
//     Vars in homes or pinned to callee-saved registers, fixes each block's
//     entry state at its first arriving edge and reconciles later edges with
//     parallel moves, and appends physical records (bPhys);
//  3. emission (baseline_emit.go): sizes, label PCs and branch relaxation,
//     the frame, and direct encoding through the target's assembler.
//
// The architecture-specific part is baselineArch (baseline_arch.go).

const (
	noValue = ^uint32(0)
	// farUse marks a value that is live beyond the current block.
	farUse = ^uint32(0) - 1
)

// bOpCopy is the engine's internal copy, which an OpGet becomes once its
// Var's content is known.
const bOpCopy ir.Opcode = 250

// bFoldedConst is the ord of an OpConst that foldConstExtension made of a
// cast or an extension.
const bFoldedConst = 255

// bModuloCount in the imm of a shift by a count (OpShiftLeftBy,
// OpShiftRightBy, OpShiftRightArithmeticBy) lets it take the count modulo
// its width: moduloCount proved the count below the width.
const bModuloCount = 1

// moduloShifts marks every shift by a count bModuloCount, for tests of the
// targets' modulo shifts at counts of the width or more.
var moduloShifts = false

// Record flags.
const (
	rfAligned  uint8 = 1 << iota
	rfContract       // FAdd may contract
	rfSymbol         // OpConst: imm indexes symbols
	rfDefFP          // the result belongs in the floating-point bank
	rfEffect         // call: imm indexes effects
	rfAddress        // OpAdd or OpAddScaled: the next record is a load or store at this address
	rfDeferred       // OpFCompare: its branch leaf emits it (deferCompares)
	rfFlagOnly       // an overflow test's value that its branch decides from flags (markOverflowLeaves)
)

// bRec is one instruction in the baseline's compact form (32 bytes, no
// pointers). Value IDs are program-wide, so recs[id] is the record of id.
type bRec struct {
	imm     uint64
	a, b, c uint32
	x       uint32 // OpGet/OpSet: Variable; calls: start in args; OpConst: 1 + alloc.consts index, or 0
	n       uint16 // calls: argument count
	op      ir.Opcode
	bits    uint8
	fl      uint8
	ord     uint8
	fpu     uint8 // bit k: operand k is read in the floating-point bank
	lane    uint8 // vector records (baseline_simd.go): the lane width; laneNative marks a native scalar (native.go)
}

// bBlock is one segment: its records, terminator and analysis and allocation
// facts.
type bBlock struct {
	first, end         uint32
	argStart, argOther uint32
	nArgs, nOther      uint32
	// result is a return's (first) value, or noValue in a function without
	// a result (resultless); a return of several result words
	// lists them all, result first, in args[resStart:][:nRes] (nRes 0 for
	// one value).
	result, resStart   uint32
	to, other          int32 // labels while recording, blocks after analysis
	pred               int32
	scopeEnd           int32 // index in scopes of the scope active at the end
	term               ir.ControlTerm
	nRes               uint8
	reach              bool
	depth              uint8
	fixed              bool
	done               bool // allocated
	deflt              bool // entry state fixed before any edge arrived
	vars               bool // the block reads or writes Vars or label parameters
	calls              bool // the block contains a call
	casts              bool // the block contains a widening cast (forwardCasts)
	async              bool // the block lies wholly inside an async-safe scope (async_safe.go)
	idom, rpo          int32
	pre, post          int32
	stateStart, stateN int32
	nparams            int32
	label              int32 // emission label
	// TermSwitch: result is the selector, cases[caseStart:][:nCases] are
	// its case labels (blocks after analysis), and cases[succStart:][:nSucc]
	// its distinct successor blocks, the default first.
	caseStart, nCases uint32
	succStart, nSucc  uint32
}

// bPred is a predicate node; value IDs are program-wide.
type bPred struct {
	imm         int64
	value       uint32
	other       uint32
	anchor      uint32 // with hasAnchor: the arithmetic value whose flags the comparison mirrors
	left, right int32
	kind        ir.PredicateKind
	cond        ir.BranchCondition
	withValue   bool
	hasAnchor   bool
	// flagOnly: an overflow test that flagCond decides (markOverflowLeaves).
	flagOnly bool
	// signBits, when nonzero, makes the leaf a test of bit signBits-1 of
	// value, the sign of a narrower value that a 64-bit sign extension
	// compared with zero read (signTests): BranchLess when it is set.
	signBits uint8
	// bit, when nonzero, makes the leaf a test of bit bit-1 of value, which
	// an AND of value with that single bit and zero compared for equality
	// read (bitTests): TBZ when BranchEqual, TBNZ otherwise.
	bit uint8
	// word makes the leaf compare the low 32 bits of value and other (or
	// imm) as 32-bit values (wordCompares).
	word     bool
	flagCond op.BranchCondition
}

type bVar struct {
	region    int32
	decl      int32
	part      int32 // first part
	initial   [2]uint32
	parts     uint8
	bits      uint8 // width of each part
	immutable bool
}

type bScope struct {
	id               int
	parent           int32 // index
	enter, position  int32
	exportsStart, nx uint32
	block            int32 // block leaving the scope
	// asyncSafe is the ScopeExit's mark, and after prepareAsyncSafe also
	// an enclosing scope's (nested scopes inherit it).
	asyncSafe bool
}

// baselineEngine holds one function's records and the reusable state of the
// baseline tier. Engines are pooled per Target.
type baselineEngine struct {
	allocationBaselineCheck
	target  *resolvedTarget
	options compileOptions
	f       Func
	arch    baselineArch
	// folder is arch when it folds address computations into accesses.
	folder baselineAddressFolder
	// deferFloat means branch leaves emit the FP compares they test alone
	// (deferCompares); not under Harden.
	deferFloat bool
	// skipInit means Func.SkipDeadVarInitializers without Harden: Var
	// initial values nothing reads are neither moved nor stored (setVar).
	// Without it, a declaration writes its initial value at once.
	skipInit bool
	// skipAreaZero means Func.SkipStackAreaZeroing without Harden: the
	// prologue leaves the stack areas as it finds them (baselineStack.zero).
	skipAreaZero bool
	m            baselineModel

	recs       []bRec
	vblock     []uint32
	blocks     []bBlock
	args       []uint32
	cases      []int32 // switch cases and successors; see bBlock
	caseDest   []int32 // terminateSwitch: the edge label of each successor block
	ranges     []switchRange
	preds      []bPred
	vars       []bVar
	partVar    []int32
	scopes     []bScope
	scopeIndex map[int]int32
	scopeStack []int32
	labelBlock []int32
	labelOver  labelOverflow[int32]
	symbols    []string
	// vconsts holds the data of vector constant records (bOpVConst) and
	// of pinned splats of constants (pinVectors), low word first.
	vconsts [][2]uint64
	// vshuffles holds the lane indices of shuffle records (bOpVShuffle) as
	// the target encoders take them (shuffleImmediates).
	vshuffles [][2]uint64
	effects   []abi.CallEffect
	// plans are the conventions' effects lately looked up (callPlan),
	// kept across the functions the engine lowers; nextPlan is the one to
	// replace next.
	plans    [4]bCallPlan
	nextPlan uint8
	// signedCalls lists the C calls that sign-extend WordSigned arguments
	// (signedCallArguments), by record in increasing order.
	signedCalls []bSignedCall
	params      []uint32 // OpParam IDs in order
	paramTypes  []reflect.Type
	finalizers  backend.Finalizers
	predMemo    map[*ir.PredicateExpr]int32
	predSmall   []predMemoEntry // predicate's memo while it is short
	predWork    []predFrame
	usedSymbols map[string]bool

	// demand is the recent high-water mark of records per compile, which
	// decays by a sixteenth per compile (recycle).
	demand int

	returns      int
	partsReturns int
	hasVector    bool
	hasGoCall    bool
	hasCall      bool
	// hasTailCall is set by a tail call, which no value lives across.
	hasTailCall bool
	hasSyscall  bool
	hasTable    bool // a pkTable was emitted
	// frameRecord: the function may open its frame with the AAPCS64 frame
	// record (stack slot 0 reserved for its LR); finish decides.
	frameRecord     bool
	memRead         bool
	memWrite        bool
	loads           bool
	stores          bool
	branches        bool // a conditional branch was emitted
	hasFunctionCall bool
	fpArith         bool
	wideConsts      bool // a constant may take more than one instruction to build (pinVars)
	literals        bool // the architecture loads FP constants from a literal pool
	vectorConsts    bool // a vector record builds a constant: a VConst or a splat of a constant (pinVectors)
	// async: a reachable block lies wholly inside an async-safe scope
	// (prepareAsyncSafe).
	async  bool
	archID uint8
	// ebpf is the eBPF CPU's features (archEBPF only).
	ebpf ebpfCPU
	// ptrBits is the target's pointer width, which a native width reads
	// as (native.go).
	ptrBits uint8

	alloc   baselineAllocState
	emit    baselineEmitState
	managed baselineGoTargets
	// vectors scalarizes the segments from the first vector on, unless
	// wholeProgram: lowerBaseline then scalarizes the program instead, and
	// a TierOptimized Stream lowers its recording for vectors. Portable
	// math in a checked Stream can expand immediately in either tier.
	vectors      *baselineVectors
	wholeProgram bool
	// nativeVectors: the program's vectors are 128-bit pieces the engine
	// records itself (baseline_simd.go).
	nativeVectors bool
	// check, a TierBaseline Stream's checker, sees each source
	// instruction as segment records it.
	check *streamChecker
	// resolver resolves the native widths of the segments the scalarizer
	// takes (native.go); nil until then.
	resolver *segmentResolver
	// stack holds the stack areas (baseline_stack.go).
	stack baselineStack
	// entry is the entry's Signature as the program lists it (nil lists
	// are derived by checkFloats).
	entry abi.Signature
	// floatEntry is the entry's float passing, set by checkFloats.
	floatEntry baselineFloatEntry
	// checkpoints: the function has an OpCheckpoint; checkpointOps: it has
	// any checkpoint operation or a TermResume (checkpoint.go).
	checkpoints, checkpointOps bool
	// aliases: some record is an identity cast (castIdentity), whose
	// readers the engine records reading its operand instead (alias).
	aliases bool
	// seqs are the code of the pkSequence and pkJumpTable records;
	// seqTarget, once seqReady, is the target's sequence.Target with the
	// engine's sizes.
	seqs      []bSequence
	seqTarget sequence.Target
	seqReady  bool
	// frameValues: the function has an OpReturnAddress or OpFrameAddress;
	// frameAddress: it has an OpFrameAddress (frame_values.go).
	frameValues, frameAddress bool
	// storePointers: the function has an OpStorePointer (store_pointer.go);
	// wb holds its slow paths' save slots and symbols.
	storePointers bool
	// areaBridges holds the masks of the C calls with stack-derived
	// arguments in a Go-managed function, which go through the area
	// bridge (stack_bridge.go), by record.
	areaBridges map[uint32]areaBridgeMasks
	wb          baselineWriteBarrier
	// pointerLive: a WordPointer entry parameter is live across a call
	// (pointer_words.go).
	pointerLive bool

	// resultWords is the number of values each return of several result
	// words returns (every one returns as many).
	resultWords int
	// multiCalls are the calls with a Signature, by record in increasing
	// order, with it; OpCallResult projections follow those of several
	// result words (multiCall).
	multiCalls []bMultiCall

	// fault holds the faulting accesses (fault_access.go). It comes last,
	// so that the fields before it keep their offsets.
	fault baselineFaults
}

// archID values: targets whose hot paths the engine calls directly.
const (
	archOther uint8 = iota
	archARM64
	archAMD64
	// archEBPF is eBPF, whose code the engine also checks against what its
	// VM runs (ebpfRefusal) and whose calls are all direct.
	archEBPF
)

func newBaselineEngine(t *resolvedTarget, f Func) (*baselineEngine, error) {
	arch := baselineArchFor(t.architecture)
	if arch == nil {
		return nil, unsupportedf("baseline tier for %s", t.architecture)
	}
	if f.ABI != abi.C && f.ABI != abi.Go {
		return nil, ErrUnsupportedABI
	}
	if f.Stack.Pointer != abi.StackPointerReserved {
		return nil, ErrUnsupportedStackRole
	}
	if t.architecture == "ebpf" {
		// A Stream reaches the engine without Lower's checkEBPFLowering.
		if err := checkEBPFFunc(f); err != nil {
			return nil, err
		}
	}
	e, _ := t.engines.Get().(*baselineEngine)
	if e == nil {
		e = &baselineEngine{scopeIndex: map[int]int32{}, predMemo: map[*ir.PredicateExpr]int32{}}
	}
	e.reset()
	e.target, e.f, e.arch = t, f, arch
	e.ptrBits = architecturePointerBits(t.architecture)
	e.archID, e.folder = archOther, nil
	switch arch.(type) {
	case arm64BaselineArch:
		e.archID, e.folder = archARM64, arm64BaselineArch{}
	case amd64BaselineArch:
		e.archID, e.folder = archAMD64, amd64BaselineArch{}
	case loong64BaselineArch:
		e.folder = loong64BaselineArch{}
	case riscv64BaselineArch:
		e.folder = riscv64BaselineArch{}
	case ppc64BaselineArch:
		e.folder = ppc64BaselineArch{}
	case ebpfBaselineArch:
		e.archID, e.folder = archEBPF, ebpfBaselineArch{}
	}
	_, e.literals = arch.(baselineLiteralArch)
	e.options = t.options(f)
	e.ebpf = ebpfCPU{}
	if e.archID == archEBPF {
		// LoopAlignment is ignored on eBPF (loop_alignment.go).
		e.options.LoopAlignment = 0
		e.ebpf = ebpfCPUOf(e.options)
		e.arch = ebpfBaselineArch{v4: e.ebpf.v4}
	}
	// A C frame on arm64 that is not Go-managed may take the AAPCS64 frame
	// record, whose LR is at spill slot 0's address (finish).
	e.frameRecord = e.archID == archARM64 && e.options.ABI == abi.C && e.options.Stack == abi.StackPlatform && !e.options.ManagedCalls
	if e.frameRecord {
		e.stack.reserve(1)
	}
	e.deferFloat = e.archID == archARM64 && !e.options.Harden
	e.skipInit = e.options.SkipDeadVarInitializers && !e.options.Harden
	e.skipAreaZero = e.options.SkipStackAreaZeroing && !e.options.Harden
	e.m = arch.model(e.options)
	if e.archID == archARM64 {
		// Fresh options still carry the target's exact CPU and feature slices.
		e.options.cpuBound = t.cpuResolved
		e.emit.bindARM64CPU(e)
	}
	if e.options.ManagedCalls {
		e.managedModel()
	}
	e.emit.ppc = nil
	if _, ok := arch.(ppc64BaselineArch); ok {
		e.emit.ppc = ppc64EmitterFor(&e.options)
	}
	e.scopes = append(e.scopes, bScope{parent: -1, enter: -1, position: -1, block: -1})
	e.scopeStack = append(e.scopeStack, 0)
	return e, nil
}

func (e *baselineEngine) reset() {
	e.emit.armCPUReady = false
	e.emit.sizeErr = nil
	e.recs, e.vblock, e.blocks, e.args, e.preds = e.recs[:0], e.vblock[:0], e.blocks[:0], e.args[:0], e.preds[:0]
	e.cases = e.cases[:0]
	e.vars, e.partVar, e.scopes, e.scopeStack = e.vars[:0], e.partVar[:0], e.scopes[:0], e.scopeStack[:0]
	e.labelOver.reset()
	e.labelBlock, e.symbols, e.effects, e.params = e.labelBlock[:0], e.symbols[:0], e.effects[:0], e.params[:0]
	e.signedCalls = e.signedCalls[:0]
	clear(e.multiCalls)
	e.multiCalls = e.multiCalls[:0]
	e.resultWords = 0
	e.vconsts, e.vshuffles = e.vconsts[:0], e.vshuffles[:0]
	e.vectorConsts = false
	e.paramTypes, e.finalizers = nil, nil
	e.emit.valueTable = nil
	e.entry = abi.Signature{}
	clear(e.scopeIndex)
	clear(e.predMemo)
	e.usedSymbols = nil
	e.returns, e.partsReturns = 0, 0
	e.hasVector, e.hasGoCall, e.hasCall, e.hasTailCall, e.hasSyscall, e.hasTable = false, false, false, false, false, false
	e.async = false
	e.frameRecord = false
	e.memRead, e.memWrite, e.fpArith, e.wideConsts = false, false, false, false
	e.loads, e.stores, e.branches, e.hasFunctionCall = false, false, false, false
	e.vectors, e.wholeProgram, e.check, e.nativeVectors = nil, false, nil, false
	e.resolver = nil
	e.stack.reset()
	e.checkpoints, e.checkpointOps, e.seqReady = false, false, false
	e.aliases = false
	e.storePointers = false
	e.wb.reset()
	clear(e.seqs)
	e.seqs = e.seqs[:0]
	e.seqTarget = sequence.Target{}
	e.frameValues, e.frameAddress = false, false
	e.fault.reset()
}

// baselineDecayRecords is the record capacity (256 KiB of records) above
// which recycle sheds an engine sized for past demand.
const baselineDecayRecords = 8192

// recycle returns the engine to its Target's pool. Large engines are dropped
// so one huge function does not pin its buffers, and so is an engine whose
// records outgrow four times its recent demand, as the Target scratch pool
// sheds buffers: otherwise a steady trickle of small compiles keeps reusing,
// and so retaining, the buffers of one large one.
func (e *baselineEngine) recycle() {
	if e == nil || e.target == nil {
		return
	}
	t := e.target
	e.labelOver.reset()
	if bufferBytes(e.labelBlock) > scratchBufferLimit {
		e.labelBlock = nil
	}
	e.demand -= e.demand / 16
	e.demand = max(e.demand, len(e.recs))
	if c := cap(e.recs); c > 1<<20 || c > baselineDecayRecords && c > 4*e.demand {
		return
	}
	for i := range e.effects {
		e.effects[i] = abi.CallEffect{}
	}
	for i := range e.symbols {
		e.symbols[i] = ""
	}
	e.paramTypes, e.finalizers = nil, nil
	e.emit.valueTable = nil
	if cap(e.alloc.predStack) > ir.MaxPredicateNodes {
		e.alloc.predStack = nil
	}
	e.target = nil
	// Even a short math-first recipe borrows rows. Keep returning large
	// expansions that started with vectors, regardless of how they began.
	if v := e.vectors; v != nil && (v.mathFirst || v.l.mathExtra != 0) {
		releaseEngineVectorRows(v.out.Instructions)
		if v.mathFirst && v.resetMath() {
			smallMathPool.Put(v)
		}
	}
	e.vectors, e.check, e.resolver = nil, nil, nil
	t.engines.Put(e)
}

func baselineInvalid(index int, op ir.Opcode, format string, args ...any) error {
	return fmt.Errorf("%w: %w", ErrInvalidFunction, &ir.ValidationError{Index: index, Op: op, Rule: fmt.Sprintf(format, args...)})
}

func baselineUnsupported(format string, args ...any) error {
	return unsupportedf("baseline tier: "+format, args...)
}

// opShape describes an opcode for the baseline: its A, B, C operands, the
// floating-point operands, and whether it is pure.
type opShape struct {
	operands uint8 // 1 = A, 2 = A, B, 3 = A, B, C
	fpUse    uint8 // bit k: operand k is read in the floating-point bank
	defFP    bool
	pure     bool
	value    bool
	ok       bool
	call     bool // OpCallC, OpCallGo or OpSyscall
	// simple marks the integer operations with general operands and result
	// that lowerSimple handles.
	simple bool
}

var baselineShapes = func() (s [256]opShape) {
	set := func(n uint8, fp uint8, defFP, pure bool, ops ...ir.Opcode) {
		for _, o := range ops {
			s[o] = opShape{operands: n, fpUse: fp, defFP: defFP, pure: pure, value: o.ProducesValue(), ok: true}
		}
	}
	set(0, 0, false, true, ir.OpParam, ir.OpConst, ir.OpLabelParam)
	set(0, 0, false, false, ir.OpGet, ir.OpScopeEnter, ir.OpScopeLeave, ir.OpCallC, ir.OpCallGo, ir.OpSyscall)
	set(2, 0, false, true, ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpAddScaled,
		ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy,
		ir.OpMulHigh, ir.OpMulHighSigned, ir.OpCarryAdd, ir.OpBorrowSub, ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned)
	set(3, 0, false, true, ir.OpSelect, ir.OpAddWithCarry, ir.OpSubWithBorrow)
	set(1, 0, false, true, ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight,
		ir.OpCastUnsigned, ir.OpSignExtend, ir.OpLeadingZeros, ir.OpTrailingZeros, ir.OpOnesCount)
	set(1, 0, false, false, ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpSet)
	set(2, 0, false, false, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64)
	// A store with Go's write barrier (store_pointer.go).
	set(2, 0, false, false, ir.OpStorePointer)
	set(2, 3, true, true, ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv)
	set(3, 7, true, true, ir.OpFMA, ir.OpFProductError)
	set(1, 1, true, true, ir.OpFSqrt, ir.OpFConvert)
	set(1, 0, true, true, ir.OpFFromSigned, ir.OpFFromUnsigned)
	set(1, 1, false, true, ir.OpFToSigned, ir.OpFToUnsigned)
	set(2, 3, false, true, ir.OpFCompare)
	set(0, 0, false, true, ir.OpStackAddress)
	// Frame values (frame_values.go).
	set(0, 0, false, true, ir.OpReturnAddress, ir.OpFrameAddress)
	// The fault address (fault_access.go).
	set(0, 0, false, true, ir.OpFaultAddress)
	if CryptoLowering {
		set(2, 0, false, true, intrinsicOpcode)
	}
	for n := uint8(1); n <= 3; n++ {
		s[bOpIntrinsic1+ir.Opcode(n-1)] = opShape{operands: n, fpUse: 1<<n - 1, defFP: true, pure: true, value: true, ok: true}
	}
	// Prefetch (§10).
	set(1, 0, false, false, ir.OpPrefetch)
	set(2, 0, false, true, ir.OpCompare) // w7 cmp
	set(1, 0, false, true, ir.OpReverseBytes)
	// Atomics and fences (§2) are ordered: none is pure.
	set(1, 0, false, false, ir.OpAtomicLoad)
	set(2, 0, false, false, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap)
	set(3, 0, false, false, ir.OpAtomicCompareSwap)
	set(0, 0, false, false, ir.OpFence)
	// Hints are ordered and touch nothing (hint.go).
	set(0, 0, false, false, ir.OpHint, ir.OpVZeroUpper, ir.OpVZeroAll)
	s[bOpCopy] = opShape{operands: 1, pure: true, value: true, ok: true}
	s[bOpAndNot] = opShape{operands: 2, pure: true, value: true, ok: true}
	// Vector records (baseline_simd.go).
	s[bOpVLoad] = opShape{operands: 1, defFP: true, value: true, ok: true}
	s[bOpVStore] = opShape{operands: 2, fpUse: 2, ok: true}
	s[bOpVZero] = opShape{defFP: true, pure: true, value: true, ok: true}
	s[bOpVSplat] = opShape{operands: 1, defFP: true, pure: true, value: true, ok: true}
	s[bOpVExtract] = opShape{operands: 1, fpUse: 1, pure: true, value: true, ok: true}
	s[bOpVInsert] = opShape{operands: 2, fpUse: 1, defFP: true, pure: true, value: true, ok: true}
	s[bOpVScalar] = opShape{operands: 1, fpUse: 1, defFP: true, pure: true, value: true, ok: true}
	s[bOpVBinary] = opShape{operands: 2, fpUse: 3, defFP: true, pure: true, value: true, ok: true}
	s[bOpVShift] = opShape{operands: 1, fpUse: 1, defFP: true, pure: true, value: true, ok: true}
	s[bOpVConst] = opShape{defFP: true, pure: true, value: true, ok: true}
	s[bOpVShuffle] = opShape{operands: 2, fpUse: 3, defFP: true, pure: true, value: true, ok: true}
	s[bOpVSelect] = opShape{operands: 3, fpUse: 7, defFP: true, pure: true, value: true, ok: true}
	for _, o := range []ir.Opcode{ir.OpCallC, ir.OpCallGo, ir.OpSyscall} {
		s[o].call = true
	}
	// Checkpoints (checkpoint.go): OpCheckpoint is a call that reads and
	// writes memory and returns a value; OpCheckpointStart writes its
	// record, and its Args are its operands.
	s[ir.OpCheckpoint] = opShape{operands: 2, value: true, ok: true, call: true}
	s[ir.OpCheckpointStart] = opShape{ok: true, call: true}
	// A call's further results: its call binds them (callResults); they
	// read no register and stay even when unused.
	s[ir.OpCallResult] = opShape{value: true, ok: true}
	for _, o := range []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMul, ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic} {
		s[o].simple = true
	}
	return
}()

// baselineValue reports which opcodes produce a value.
var baselineValue = func() (v [256]bool) {
	for o := range baselineShapes {
		v[o] = baselineShapes[o].value
	}
	return
}()

func (e *baselineEngine) labelTarget(label int32) int32 {
	if uint32(label) < uint32(len(e.labelBlock)) {
		return e.labelBlock[label]
	}
	return e.overflowTarget(label)
}

func (e *baselineEngine) overflowTarget(label int32) int32 {
	if label >= 0 && len(e.labelOver.entries) != 0 {
		if b, ok := e.labelOver.find(ir.Label(label)); ok {
			return b
		}
	}
	return -1
}

// segment converts one segment to records.
func (e *baselineEngine) segment(seg *ir.Segment) error {
	e.stack.declare(len(e.blocks), seg.StackAreas, stackSlotBytes(e.target.architecture))
	// The Stream's checker reads each source instruction as the engine
	// records it, or the source code before it is scalarized.
	check, source := e.check, seg
	if e.vectors != nil {
		if check != nil {
			if err := check.code(seg, 0); err != nil {
				return err
			}
			check = nil
		}
		resolved, err := e.scalarSource(seg, 0)
		if err != nil {
			return err
		}
		scalar, err := e.vectors.segment(e, resolved, 0)
		if err != nil {
			return err
		}
		seg = scalar
	}
	src := seg
	base := len(e.recs)
	if seg.Base != base {
		return baselineInvalid(-1, 0, "segment base %d does not continue at %d", seg.Base, base)
	}
	step := &seg.Step
	if step.IsLabel || step.Term > ir.TermAccess {
		return baselineInvalid(-1, 0, "segment %d does not end with a jump, branch, return, switch, tail call or resume", len(e.blocks))
	}
	if step.Start != base || step.End != base+len(seg.Code) {
		return baselineInvalid(-1, 0, "segment %d step covers [%d, %d), not its code [%d, %d)", len(e.blocks), step.Start, step.End, base, base+len(seg.Code))
	}
	b := int32(len(e.blocks))
	if e.archID == archEBPF {
		if why := ebpfStepRefusal(step); why != "" {
			return baselineUnsupported("%s on ebpf", why)
		}
	}
	if b == 0 {
		e.paramTypes = append([]reflect.Type(nil), seg.ParameterTypes...)
		e.entry = seg.Signature.Clone()
		if e.archID == archEBPF {
			// Float words travel in integer registers (ebpf_softfloat.go).
			e.entry = ebpfIntegerWords(e.entry)
		}
		resolveSignatureWords(&e.entry, e.ptrBits)
	} else if err := checkLaterSegment(seg, int(b)); err != nil {
		return err
	}
	e.finalizers = appendFinalizers(e.finalizers, seg.Finalizers)
	denseEnd := len(e.labelBlock) + len(seg.Labels)
	for _, l := range seg.Labels {
		if l < 0 || l > maxStreamLabel {
			return baselineInvalid(-1, 0, "label %d out of range", l)
		}
		if int(l) == len(e.labelBlock) && len(e.labelOver.entries) == 0 {
			e.labelBlock = append(e.labelBlock, b)
			continue
		}
		if sparseLabel(l, len(e.labelBlock), denseEnd, len(e.labelOver.entries) != 0) {
			if err := e.labelOver.add(l, b, 0); err != nil {
				return err
			}
			continue
		}
		for int(l) >= len(e.labelBlock) {
			e.labelBlock = append(e.labelBlock, -1)
		}
		if e.labelBlock[l] >= 0 {
			return baselineInvalid(-1, 0, "label %d bound twice", l)
		}
		e.labelBlock[l] = b
	}
	if e.labelOver.bound += len(seg.Labels); len(e.labelOver.entries) != 0 {
		e.labelOver.settle(&e.labelBlock, nil, -1)
	}
	for i := range seg.Variables {
		if err := e.variable(&seg.Variables[i]); err != nil {
			if err == errBaselineVector {
				return e.scalarSegment(seg, i)
			}
			return err
		}
	}
	e.blocks = append(e.blocks, bBlock{first: uint32(base), end: uint32(base + len(seg.Code)), pred: -1, stateStart: -1, label: b})
	if free := cap(e.recs) - len(e.recs); free < len(seg.Code) {
		e.recs = slices.Grow(e.recs, len(seg.Code))
		e.vblock = slices.Grow(e.vblock, cap(e.recs)-len(e.vblock))
	}
	for i, code := 0, seg.Code; i < len(code); i++ {
		err := e.instruction(base+i, &code[i], b)
		if err == nil && check != nil {
			// The record is the checker's: its operands precede it and
			// are values, as ir requires.
			err = check.next(base+i, &code[i])
		}
		if err != nil {
			if err != errBaselineVector {
				return err
			}
			if seg == src && e.vectors == nil {
				// The scalarizer takes the segment resolved
				// (native.go); its code before i is the same.
				resolved, rerr := e.scalarSource(src, i)
				if rerr != nil {
					return rerr
				}
				seg, step, code = resolved, &resolved.Step, resolved.Code
			}
			if check != nil && (!e.wholeProgram || scalarMath(&code[i])) {
				check.own()
				if err := check.code(src, i); err != nil {
					return err
				}
				check = nil
			}
			// The rest of the segment is recorded scalarized.
			if seg, err = e.scalarRest(seg, i, b); err != nil {
				return err
			}
			step, code, base, i = &seg.Step, seg.Code, seg.Base, -1
		}
	}
	if e.check != nil {
		// The checker's step rules come before the engine's limits.
		if err := e.check.end(source); err != nil {
			return err
		}
	}
	for i := range seg.ScopeExits {
		x := &seg.ScopeExits[i]
		index, ok := e.scopeIndex[x.ID]
		if !ok || e.scopes[index].block >= 0 || e.scopes[index].position != int32(x.Position) || e.scopes[index].enter != int32(x.Enter) {
			var err error
			if index, err = e.unmarkedScope(x, ok); err != nil {
				return err
			}
		}
		s := &e.scopes[index]
		s.exportsStart, s.nx, s.block = uint32(len(e.args)), uint32(len(x.Exports)), b
		s.asyncSafe = x.AsyncSafe
		for _, v := range x.Exports {
			if v < 0 || v >= len(e.recs) {
				return baselineInvalid(-1, 0, "scope %d exports value %d out of range", x.ID, v)
			}
			e.args = append(e.args, e.alias(uint32(v)))
		}
	}
	if step.Term == ir.TermAccess {
		// The access as it arrived, before any scalarization.
		access := ir.Opcode(0)
		if len(source.Code) != 0 {
			access = source.Code[len(source.Code)-1].Op
		}
		return e.accessTerminator(b, step, access)
	}
	return e.terminator(b, step)
}

// unmarkedScope records exit x of a scope without OpScopeEnter and
// OpScopeLeave, which holds no Var and no blocks and only names its
// handoffs. entered reports that x's ID names a scope already.
func (e *baselineEngine) unmarkedScope(x *ir.ScopeExit, entered bool) (int32, error) {
	if entered {
		return 0, baselineInvalid(-1, 0, "scope exit %d does not match the scope's entry and leave", x.ID)
	}
	if x.ID <= 0 || x.AsyncSafe || x.Enter < 0 || x.Enter >= x.Position {
		return 0, baselineInvalid(-1, 0, "scope exit %d has no markers, a nonpositive ID, a mark or reversed bounds", x.ID)
	}
	index := int32(len(e.scopes))
	e.scopeIndex[x.ID] = index
	e.scopes = append(e.scopes, bScope{id: x.ID, parent: e.scopeIndex[x.Parent], enter: int32(x.Enter), position: int32(x.Position), block: -1})
	return index, nil
}

func (e *baselineEngine) variable(v *ir.Variable) error {
	parts, bits := uint8(1), min(v.Type.LaneBits, 64)
	switch {
	case v.Type == ir.Native():
		bits = e.ptrBits
	case e.nativeVectors && v.Type.Kind == ir.VectorKind && v.Type.Bits() == 128:
		// One 128-bit part, which pinVars never pins.
		bits = 128
	case v.Type.Kind != ir.ScalarKind || v.Type.Lanes != 1:
		if v.Type.Valid() {
			return errBaselineVector
		}
		return baselineInvalid(-1, 0, "Var %d has an invalid type", len(e.vars))
	case v.Type.LaneBits == 128:
		parts = 2
	}
	if len(v.Initial) != int(parts) {
		return baselineInvalid(-1, 0, "Var %d: %d initial values for type %+v", len(e.vars), len(v.Initial), v.Type)
	}
	bv := bVar{region: int32(v.Region), decl: int32(v.Declaration), part: int32(len(e.partVar)), parts: parts, bits: bits, immutable: v.Immutable}
	for i, x := range v.Initial {
		if x < 0 || x >= v.Declaration {
			return baselineInvalid(-1, 0, "Var %d: initial value %d does not precede its declaration", len(e.vars), x)
		}
		bv.initial[i] = uint32(x)
	}
	for range parts {
		e.partVar = append(e.partVar, int32(len(e.vars)))
	}
	e.vars = append(e.vars, bv)
	return nil
}

// castIdentity marks, in an OpCastUnsigned record's x, a cast whose
// operand has its width: the same register image.
const castIdentity = 1

// identityCast marks cast record r an identity (castIdentity) when its
// operand is a scalar of its width, which a native width resolved to the
// pointer width makes common: CastUnsigned(native, 64) on a 64-bit target,
// CastUnsigned(x32, native) on 386. Readers recorded after it read the
// operand (alias), as if the program had no cast, so it dies and emits no
// move, and a native program still lowers as its resolution does. A cast of
// a constant stays: it keeps the register the cast gives it (castWidens).
func (e *baselineEngine) identityCast(r *bRec) {
	if s := &e.recs[r.a]; s.resultBits() == r.bits && s.op != ir.OpConst && !isVectorRecord(s.op) {
		r.x, e.aliases = castIdentity, true
	}
}

// alias returns the value a reader of v reads: the operand of an identity
// cast, else v itself. Identity casts read aliased operands, so one step
// suffices.
func (e *baselineEngine) alias(v uint32) uint32 {
	if v < uint32(len(e.recs)) {
		if r := &e.recs[v]; r.x == castIdentity && r.op == ir.OpCastUnsigned {
			return r.a
		}
	}
	return v
}

func (e *baselineEngine) operand(id, x int, ins *ir.Instruction) (uint32, error) {
	if x < 0 || x >= id {
		return 0, baselineInvalid(id, ins.Op, "uses value %d, which does not precede it", x)
	}
	if !baselineValue[e.recs[x].op] {
		return 0, baselineInvalid(id, ins.Op, "uses non-value %d", x)
	}
	return uint32(x), nil
}

func (e *baselineEngine) instruction(id int, ins *ir.Instruction, b int32) error {
	if e.archID == archEBPF {
		if why := ebpfRefusal(ins); why != "" {
			return baselineUnsupported("%s at value %d on ebpf", why, id)
		}
		if ebpfLegalized("ebpf", e.ebpf, ins) {
			// The legalizer expands them, as it scalarizes vectors, and
			// gives float words their integer form.
			return errBaselineVector
		}
	}
	if selector, ok := carrylessSelector(ins); ok {
		// A native piece of the legalizer (baselineNativeVector): one
		// PMULL or PCLMULQDQ, a binary vector record with the selector.
		if !e.nativeVectors {
			return errBaselineVector
		}
		if len(ins.Args) != 2 || ins.Bits != 64 || ins.Type != ir.Vec(2, 64) {
			return baselineInvalid(id, ins.Op, "invalid carryless multiplication")
		}
		local := *ins
		local.Op, local.A, local.B, local.Imm = carrylessOp, ins.Args[0], ins.Args[1], selector
		ins = &local
	}
	if isIntrinsic(ins.Op) {
		if scalarMath(ins) || !CryptoLowering && !isEstimate(ins) {
			return errBaselineVector
		}
		if len(ins.Args) < 1 || len(ins.Args) > 3 {
			return baselineInvalid(id, ins.Op, "invalid intrinsic arity")
		}
		if isCRC(ins) {
			if !nativeCRC(resolvedFeatures(e.options)) || allocationCheckEnabled || e.options.Harden {
				return errBaselineVector
			}
		} else if !e.nativeVectors {
			return errBaselineVector
		}
		// Keep the source and its Args immutable. The allocator uses fixed operand slots.
		local := *ins
		local.A = ins.Args[0]
		if len(ins.Args) > 1 {
			local.B = ins.Args[1]
		}
		if len(ins.Args) > 2 {
			local.C = ins.Args[2]
		}
		ins = &local
	}
	if ins.Type != (ir.Type{}) && (ins.Type.Kind != ir.ScalarKind || ins.Type.Lanes != 1) || ins.Op >= ir.OpVLoad && ins.Op <= ir.OpVInsertZero || batchAScalar(ins.Op) {
		e.hasVector = true
		if e.nativeVectors {
			if ins.Op == ir.OpLabelParam || ins.Op == ir.OpGet || ins.Op == ir.OpSet {
				return e.vectorPlain(id, ins, b)
			}
			return e.vectorRecord(id, ins, b)
		}
		return errBaselineVector
	}

	shape := baselineShapes[ins.Op]
	if !shape.ok || ins.Op == bOpCopy {
		return baselineInvalid(id, ins.Op, "unknown opcode %d", ins.Op)
	}
	bits, lane := ins.Bits, uint8(0)
	if bits == 0 {
		bits = 64
	}
	if bits != 8 && bits != 16 && bits != 32 && bits != 64 {
		// A native width is the target's pointer width, and the record's
		// lane, which scalar records do not use, marks it (native.go).
		if ins.Bits != ir.NativeWidth || e.ptrBits == 32 && ins.Op == ir.OpConst && !nativeFits32(ins.Imm) {
			return e.widthError(id, ins)
		}
		bits, lane = e.ptrBits, laneNative
	}
	// The record is written in place: copying a stack temporary into the
	// slice stalls store forwarding.
	n := len(e.recs)
	if n >= cap(e.recs) || n >= cap(e.vblock) {
		e.recs = slices.Grow(e.recs, 1)
		e.vblock = slices.Grow(e.vblock[:n], cap(e.recs)-n)
	}
	e.recs, e.vblock = e.recs[:n+1], e.vblock[:n+1]
	r := &e.recs[n]
	r.imm, r.a, r.b, r.c, r.x, r.n = ins.Imm, noValue, noValue, noValue, 0, 0
	r.op, r.bits, r.fl, r.ord, r.fpu, r.lane = ins.Op, bits, 0, uint8(ins.ByteOrder), shape.fpUse, lane
	e.vblock[n] = uint32(b)
	if ins.Aligned {
		r.fl |= rfAligned
	}
	if ins.Contract {
		r.fl |= rfContract
	}
	if shape.defFP {
		r.fl |= rfDefFP
		e.fpArith = true
	}
	if e.m.wide && bits == 64 && shape.value {
		r.fl |= rfDefFP
	}
	if shape.fpUse != 0 {
		e.fpArith = true
	}
	// Operands precede their user and are values; operand reports why
	// one is not.
	if shape.operands >= 1 {
		x := ins.A
		if uint(x) >= uint(id) || !baselineValue[e.recs[x].op] {
			_, err := e.operand(id, x, ins)
			return err
		}
		r.a = uint32(x)
		if shape.operands >= 2 {
			x := ins.B
			if uint(x) >= uint(id) || !baselineValue[e.recs[x].op] {
				_, err := e.operand(id, x, ins)
				return err
			}
			r.b = uint32(x)
			if shape.operands >= 3 {
				x := ins.C
				if uint(x) >= uint(id) || !baselineValue[e.recs[x].op] {
					_, err := e.operand(id, x, ins)
					return err
				}
				r.c = uint32(x)
			}
		}
		if e.aliases {
			r.a, r.b, r.c = e.alias(r.a), e.alias(r.b), e.alias(r.c)
		}
	}
	if e.m.banks != nil && (shape.defFP || shape.fpUse != 0) {
		e.m.banks(e, r)
	}
	switch ins.Op {
	case ir.OpParam:
		if b != 0 {
			return baselineInvalid(id, ins.Op, "OpParam outside the entry block")
		}
		e.params = append(e.params, uint32(id))
	case ir.OpConst:
		if ins.Bits == ir.NativeWidth && bits == 32 {
			// It fits: checked with its width above.
			r.imm = uint64(uint32(r.imm))
		}
		if x := r.imm; ins.Symbol == "" && x>>16 != 0 && ^x>>16 != 0 {
			e.wideConsts = true
		}
		if ins.Symbol != "" {
			if value, ok := e.f.Constants[ins.Symbol]; ok {
				if ins.Bits == ir.NativeWidth && bits == 32 {
					if err := checkNativeBinding(id, ins, e.f.Constants); err != nil {
						return err
					}
				}
				r.imm = value
				if bits < 64 {
					r.imm &= 1<<bits - 1
				}
				if e.usedSymbols == nil {
					e.usedSymbols = map[string]bool{}
				}
				e.usedSymbols[ins.Symbol] = true
			} else if len(e.f.Constants) != 0 && ins.Symbol != ir.MathPi4Symbol {
				return ErrUnboundSymbol
			} else {
				r.fl |= rfSymbol
				r.imm = uint64(len(e.symbols))
				e.symbols = append(e.symbols, ins.Symbol)
			}
		}
	case ir.OpStackAddress:
		if err := e.stack.address(e, id, ins); err != nil {
			return err
		}
	case ir.OpReturnAddress, ir.OpFrameAddress:
		if err := e.frameValue(id, ins); err != nil {
			return err
		}
	case ir.OpFaultAddress:
		if err := e.faultAddress(id, ins); err != nil {
			return err
		}
	case ir.OpPrefetch:
		if ins.Bits != 0 || ins.Imm > uint64(ir.PrefetchWrite) {
			return baselineInvalid(id, ins.Op, "Prefetch needs Bits 0 and a PrefetchKind")
		}
	case ir.OpVZeroUpper, ir.OpVZeroAll:
		if ins.Bits != 0 || ins.Type != (ir.Type{}) || ins.Imm != 0 || len(ins.Args) != 0 {
			return baselineInvalid(id, ins.Op, "register clear takes no operands")
		}
		if e.archID != archAMD64 || !resolvedFeatures(e.options).Has("avx") {
			return baselineUnsupported("%v requires amd64 AVX", ins.Op)
		}
	case ir.OpHint:
		if ins.Bits != 0 || ins.Imm > 0xff || !ir.HintKind(ins.Imm).Valid() {
			return baselineInvalid(id, ins.Op, "Hint needs Bits 0 and a HintKind")
		}
	case ir.OpLabelParam:
		if b == 0 || ins.Imm > 1<<16 {
			return baselineInvalid(id, ins.Op, "label parameter outside a labeled block")
		}
		e.blocks[b].vars = true
	case ir.OpGet, ir.OpSet:
		if ins.Variable < 0 || ins.Variable >= len(e.vars) {
			return baselineInvalid(id, ins.Op, "Var %d out of range", ins.Variable)
		}
		v := &e.vars[ins.Variable]
		if ins.Imm >= uint64(v.parts) {
			return baselineInvalid(id, ins.Op, "part %d of Var %d", ins.Imm, ins.Variable)
		}
		if ins.Op == ir.OpSet && v.immutable {
			return baselineInvalid(id, ins.Op, "Set of immutable Var %d", ins.Variable)
		}
		r.x = uint32(ins.Variable)
		e.blocks[b].vars = true
	case ir.OpScopeEnter:
		s := bScope{id: int(ins.Imm), parent: e.scopeStack[len(e.scopeStack)-1], enter: int32(id), position: -1, block: -1}
		if s.id <= 0 {
			return baselineInvalid(id, ins.Op, "scope ID %d is not positive", s.id)
		}
		if _, dup := e.scopeIndex[s.id]; dup {
			return baselineInvalid(id, ins.Op, "scope %d entered twice", s.id)
		}
		e.scopeIndex[s.id] = int32(len(e.scopes))
		e.scopeStack = append(e.scopeStack, int32(len(e.scopes)))
		e.scopes = append(e.scopes, s)
	case ir.OpScopeLeave:
		top := e.scopeStack[len(e.scopeStack)-1]
		if top == 0 || e.scopes[top].id != int(ins.Imm) {
			return baselineInvalid(id, ins.Op, "leave of scope %d does not close the innermost scope", ins.Imm)
		}
		e.scopes[top].position = int32(id + 1)
		e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
	case ir.OpCheckpoint:
		if err := e.checkpointWidth(id, ins.Op, bits); err != nil {
			return err
		}
		// A call that clobbers every register (checkpoint.go).
		e.checkpoints, e.checkpointOps = true, true
		e.hasCall, e.blocks[len(e.blocks)-1].calls = true, true
		e.memRead, e.memWrite = true, true
	case ir.OpCheckpointStart:
		if len(ins.Args) != 4 {
			return baselineInvalid(id, ins.Op, "CheckpointStart takes 4 operands, not %d", len(ins.Args))
		}
		r.x, r.n = uint32(len(e.args)), uint16(len(ins.Args))
		for _, x := range ins.Args {
			v, err := e.operand(id, x, ins)
			if err != nil {
				return err
			}
			e.args = append(e.args, e.alias(v))
		}
		if err := e.checkpointWidth(id, ins.Op, e.recs[e.args[r.x]].resultBits()); err != nil {
			return err
		}
		e.checkpointOps = true
		e.memWrite = true
	case ir.OpCallC, ir.OpCallGo, ir.OpSyscall:
		if len(ins.Args) == 0 {
			return baselineInvalid(id, ins.Op, "call without a target")
		}
		r.x, r.n = uint32(len(e.args)), uint16(len(ins.Args))
		for _, x := range ins.Args {
			v, err := e.operand(id, x, ins)
			if err != nil {
				return err
			}
			e.args = append(e.args, e.alias(v))
		}
		r.imm = uint64(callFloats(ins))
		if err := checkCallPointerWidths(e.options, ins); err != nil {
			return err
		}
		if err := checkCallEffectClobbers(e.options, id, ins); err != nil {
			return err
		}
		if e.archID == archEBPF && ins.Op == ir.OpCallC {
			// Every eBPF call is direct (directSymbol).
			if t := &e.recs[e.args[r.x]]; t.op != ir.OpConst || t.fl&rfSymbol == 0 {
				return baselineUnsupported("%s at value %d on ebpf", ebpfIndirectCall, id)
			}
		}
		if ins.Signature != nil {
			sig := ins.Signature.Clone()
			resolveSignatureWords(&sig, e.ptrBits)
			e.multiCalls = append(e.multiCalls, bMultiCall{rec: uint32(id), sig: sig})
		}
		if mask := signedCallArguments(e.target.architecture, ins); mask != 0 {
			e.signedCalls = append(e.signedCalls, bSignedCall{rec: uint32(id), args: mask})
		}
		if ins.Effect != nil {
			// The effect's Signature carries the call's float passing.
			if effectFloats(ins.Effect) != callFloats(ins) {
				return callEffectMismatch(newMachineTarget(e.options))
			}
			r.fl |= rfEffect
			r.imm = uint64(len(e.effects))
			effect := ins.Effect.Clone()
			resolveSignatureWords(&effect.Signature, e.ptrBits)
			e.effects = append(e.effects, effect)
		}
		e.hasCall, e.blocks[len(e.blocks)-1].calls = true, true
		e.hasFunctionCall = e.hasFunctionCall || ins.Op != ir.OpSyscall
		e.hasGoCall = e.hasGoCall || ins.Op == ir.OpCallGo
		e.hasSyscall = e.hasSyscall || ins.Op == ir.OpSyscall
		// A call with its own effect accesses memory only as it says; a
		// system call always may.
		e.memRead = e.memRead || ins.Effect == nil || ins.Effect.MayReadMemory || ins.Op == ir.OpSyscall
		e.memWrite = e.memWrite || ins.Effect == nil || ins.Effect.MayWriteMemory || ins.Op == ir.OpSyscall
	case ir.OpCallResult:
		if err := e.callResultRecord(id, ins, r, b); err != nil {
			return err
		}
	case ir.OpDiv, ir.OpDivSigned:
		// Division by positive one preserves the register image under
		// all division policies. Only discard a local literal so a
		// cross-block operand still goes through dominance checking.
		if d := &e.recs[r.b]; e.optimizeARM64() && d.op == ir.OpConst && d.fl&rfSymbol == 0 && d.imm == 1 &&
			e.vblock[r.b] == uint32(b) && d.bits == bits && e.recs[r.a].resultBits() == bits {
			r.op, r.imm = ir.OpCastUnsigned, 0
			e.identityCast(r)
		}
	case ir.OpAnd:
		if !e.options.Harden {
			e.maskedExtension(r, b)
		}
		if e.archID == archARM64 && r.op == ir.OpAnd {
			e.andNot(r, b)
		}
	case ir.OpOr:
		e.fieldInsert(r, b)
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy:
		if !e.options.Harden {
			e.moduloCount(r, b)
		}
	case ir.OpCompare:
		if r.bits == 64 && !e.options.Harden {
			e.wordValueCompare(r, b)
		}
	case ir.OpCastUnsigned:
		if e.foldConstExtension(r) {
			break
		}
		e.identityCast(r)
		if e.castWidens(r) || e.castNarrows(r) {
			e.blocks[b].casts = true
		}
	case ir.OpSignExtend:
		if ins.Imm == uint64(ir.NativeWidth) {
			// From the pointer width (native.go): 32 bits on 386, a
			// no-op cast on a 64-bit target.
			if e.ptrBits == 64 {
				r.op, r.imm = ir.OpCastUnsigned, 0
				e.identityCast(r)
				if e.castWidens(r) {
					e.blocks[b].casts = true
				}
				break
			}
			r.imm = uint64(e.ptrBits)
		}
		if e.foldConstExtension(r) {
			break
		}
		// A 64-bit extension of a 32-bit one in the same block extends
		// from that one's width instead: it reads that one's operand.
		if s := &e.recs[r.a]; bits == 64 && r.imm == 32 && s.op == ir.OpSignExtend && s.bits == 32 && e.vblock[r.a] == uint32(b) {
			// x keeps 1 + the inner extension for wordSource.
			r.a, r.imm, r.x = s.a, s.imm, uint32(r.a)+1
		}
		// An extension from at least its width of a value of its width
		// (SignExtend(x32, 32) to a native result on 386, which
		// Builder.Compare emits) is an identity cast.
		if r.imm >= uint64(bits) && e.recs[r.a].resultBits() == bits {
			r.op, r.imm = ir.OpCastUnsigned, 0
			e.identityCast(r)
		}
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64:
		e.memRead, e.loads = true, true
		e.markAddress(id, r, b)
	case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
		e.memWrite, e.stores = true, true
		e.markAddress(id, r, b)
		if e.archID == archARM64 {
			r.b = e.zeroWidened(e.storedLow(r, b), b)
		}
	case ir.OpStorePointer:
		// Its slow path also loads the old pointer (store_pointer.go).
		if bits != 64 || e.recs[r.b].resultBits() != 64 {
			return baselineInvalid(id, ins.Op, "StorePointer needs Bits 64 and a 64-bit value")
		}
		e.storePointers = true
		e.memRead, e.memWrite, e.loads, e.stores = true, true, true, true
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap, ir.OpFence:
		if err := e.atomic(id, ins); err != nil {
			return err
		}
	}
	return nil
}

// storedLow points the data of r, an 8-, 16- or 32-bit store of block b, at
// the value its casts and sign extensions in b read, as long as each keeps
// at least the store's width of its operand's low bits, and returns r: the
// store writes the same bytes from that value (STRB, STRH and STR W, and the
// byte stores of a big-endian one, read only those bits), so a cast that
// nothing else reads dies. A narrower cast, such as to 8 bits under a 16-bit
// store, stays.
func (e *baselineEngine) storedLow(r *bRec, b int32) *bRec {
	var w uint64
	switch r.op {
	case ir.OpStore8:
		w = 8
	case ir.OpStore16:
		w = 16
	case ir.OpStore32:
		w = 32
	default:
		return r
	}
	n := uint32(len(e.recs))
	for v := r.b; v < n && e.vblock[v] == uint32(b); v = r.b {
		c := &e.recs[v]
		kept := uint64(c.bits)
		switch c.op {
		case ir.OpCastUnsigned:
		case ir.OpSignExtend:
			kept = c.imm
		default:
			return r
		}
		if kept < w || c.a >= n {
			return r
		}
		if w == 32 && c.op == ir.OpCastUnsigned && e.recs[c.a].resultBits() == 64 && op.ByteOrder(r.ord) != op.ByteOrderBigEndian {
			// forwardCasts skips this one when it dies (lowReader),
			// and keeps it for a word reload of the store that reads
			// its register otherwise (reloadsStore).
			return r
		}
		if s := &e.recs[c.a]; uint64(s.resultBits()) < w || s.op == ir.OpConst || s.op == ir.OpCompare || s.op == ir.OpFCompare || s.fl&rfDefFP != 0 || isVectorRecord(s.op) {
			return r
		}
		r.b = c.a
	}
	return r
}

// zeroWidened returns the zero constant that the data of store r, of block
// b, widens through unsigned casts in b, or else r.b: the store reads the
// constant instead, which arm64 stores as XZR (foldable), and the casts die
// unless something else reads them.
func (e *baselineEngine) zeroWidened(r *bRec, b int32) uint32 {
	n := uint32(len(e.recs))
	v := r.b
	for v < n && e.vblock[v] == uint32(b) && e.recs[v].op == ir.OpCastUnsigned {
		c := &e.recs[v]
		if c.a >= n || c.bits < e.recs[c.a].resultBits() {
			return r.b
		}
		v = c.a
	}
	if v == r.b {
		return v
	}
	if c := &e.recs[v]; c.op != ir.OpConst || c.fl&rfSymbol != 0 || !e.foldable(r, 1, c.imm) {
		return r.b
	}
	return v
}

// markAddress marks the OpAdd or OpAddScaled just before access r
// (record id of block b) rfAddress when r reads it as its address: lowering
// may fold it into the access (foldsIntoNext).
func (e *baselineEngine) markAddress(id int, r *bRec, b int32) {
	if p := r.a; e.folder != nil && p+1 == uint32(id) && e.vblock[p] == uint32(b) {
		q := &e.recs[p]
		if q.op == ir.OpAdd || q.op == ir.OpAddScaled && (q.imm == 1 ||
			e.archID == archARM64 && e.target.spec.Tier == TierOptimized && q.imm > 1 && q.imm == arm64AccessSize(r.op)) {
			q.fl |= rfAddress
		}
	}
}

// arm64AccessSize is the size in bytes of general load or store o, which
// LDR and STR scale a register index by, or 0 for other records.
func arm64AccessSize(o ir.Opcode) uint64 {
	switch o {
	case ir.OpLoad16, ir.OpStore16:
		return 2
	case ir.OpLoad32, ir.OpStore32:
		return 4
	case ir.OpLoad64, ir.OpStore64:
		return 8
	}
	return 0
}

func (e *baselineEngine) terminatorValue(b int32, x int, what string) (uint32, error) {
	if x < 0 || x >= int(e.blocks[b].end) || !baselineShapes[e.recs[x].op].value {
		return 0, baselineInvalid(-1, 0, "segment %d %s %d is not a preceding value", b, what, x)
	}
	return e.alias(uint32(x)), nil
}

// recordEdge checks ordinary and fault destinations before narrowing
// them to block labels, then records the argument IDs.
func (e *baselineEngine) recordEdge(b int32, label int, args []int) (int32, uint32, error) {
	if label < 0 || label > maxStreamLabel {
		return 0, 0, baselineInvalid(-1, 0, "segment %d jumps to label %d", b, label)
	}
	start := uint32(len(e.args))
	for _, a := range args {
		v, err := e.terminatorValue(b, a, "edge argument")
		if err != nil {
			return 0, 0, err
		}
		e.args = append(e.args, v)
	}
	return int32(label), start, nil
}

// terminator records the segment's step.
func (e *baselineEngine) terminator(b int32, step *ir.ControlStep) error {
	blk := &e.blocks[b]
	blk.term = step.Term
	blk.scopeEnd = e.scopeStack[len(e.scopeStack)-1]
	end := int(blk.end)
	value := func(x int, what string) (uint32, error) {
		return e.terminatorValue(b, x, what)
	}
	var err error
	switch step.Term {
	case ir.TermJump:
		blk.to, blk.argStart, err = e.recordEdge(b, step.To, step.Args)
		blk.nArgs = uint32(len(step.Args))
	case ir.TermBranch:
		if step.Predicate == nil {
			return baselineInvalid(-1, 0, "segment %d branches without a predicate", b)
		}
		if blk.to, blk.argStart, err = e.recordEdge(b, step.To, step.Args); err != nil {
			return err
		}
		blk.nArgs = uint32(len(step.Args))
		if blk.other, blk.argOther, err = e.recordEdge(b, step.Other, step.OtherArgs); err != nil {
			return err
		}
		blk.nOther = uint32(len(step.OtherArgs))
		for _, x := range step.Values {
			if _, err := value(x, "branch value"); err != nil {
				return err
			}
		}
		blk.pred, err = e.predicate(step.Predicate, end)
	case ir.TermTailCall:
		return e.tailCallTerminator(blk, step, value)
	case ir.TermResume:
		if len(step.Args) != 3 {
			return baselineInvalid(-1, 0, "segment %d resumes with %d operands, not 3", b, len(step.Args))
		}
		blk.argStart, blk.nArgs = uint32(len(e.args)), 3
		for _, x := range step.Args {
			v, err := value(x, "resume operand")
			if err != nil {
				return err
			}
			e.args = append(e.args, v)
		}
		if err := e.checkpointWidth(-1, 0, e.recs[e.args[blk.argStart]].resultBits()); err != nil {
			return err
		}
		e.checkpointOps = true
		e.memRead, e.memWrite = true, true
	case ir.TermSwitch:
		if len(step.Cases) == 0 {
			return baselineInvalid(-1, 0, "segment %d switches without cases", b)
		}
		if len(step.Cases) > ir.MaxPredicateNodes {
			return predicateLimitError("switch")
		}
		if blk.to, blk.argStart, err = e.recordEdge(b, step.To, step.Args); err != nil {
			return err
		}
		blk.nArgs = uint32(len(step.Args))
		if blk.result, err = value(step.Selector, "switch selector"); err != nil {
			return err
		}
		blk.caseStart, blk.nCases = uint32(len(e.cases)), uint32(len(step.Cases))
		for _, label := range step.Cases {
			if label < 0 || label > maxStreamLabel {
				return baselineInvalid(-1, 0, "segment %d switches to label %d", b, label)
			}
			e.cases = append(e.cases, int32(label))
		}
	case ir.TermReturn:
		if e.resultless() {
			// A function without a result returns no value (noValue).
			if step.Result != -1 || len(step.ResultParts) != 0 {
				return baselineInvalid(-1, 0, "segment %d: a return of value %d does not match the 0 result words of Signature (a function without a result)", b, step.Result)
			}
			blk.result = noValue
			e.returns++
			return nil
		}
		if blk.result, err = value(step.Result, "result"); err != nil {
			return err
		}
		e.returns++
		switch n := len(step.ResultParts); {
		case n == 0:
		case n >= 2 && n <= 32:
			if step.ResultParts[0] != step.Result {
				return baselineInvalid(-1, 0, "segment %d ResultParts[0] is not Result", b)
			}
			blk.resStart, blk.nRes = uint32(len(e.args)), uint8(n)
			for _, x := range step.ResultParts {
				v, err := value(x, "result part")
				if err != nil {
					return err
				}
				e.args = append(e.args, v)
			}
			if e.resultWords != 0 && e.resultWords != n {
				return baselineInvalid(-1, 0, "segment %d returns %d values, an earlier return %d", b, n, e.resultWords)
			}
			e.resultWords = n
			e.partsReturns++
		default:
			return baselineInvalid(-1, 0, "segment %d returns %d result parts", b, len(step.ResultParts))
		}
	}
	return err
}

// predicate copies a predicate DAG into preds, preserving sharing.
func (e *baselineEngine) predicate(root *ir.PredicateExpr, end int) (int32, error) {
	if root.Kind == ir.PredicateCompare && root.Left == nil && root.Right == nil {
		return e.predicateNode(root, end, -1, -1)
	}
	e.predSmall = e.predSmall[:0]
	clear(e.predMemo)
	work := append(e.predWork[:0], predFrame{n: root})
	defer func() {
		// Both hold pointers into the caller's IR.
		clear(e.predSmall)
		clear(work[:cap(work)])
		e.predWork = work[:0]
	}()
	for len(work) != 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		if f.n == nil {
			return 0, baselineInvalid(-1, 0, "predicate has a missing operand")
		}
		if !f.done {
			if _, ok := e.memoGet(f.n); ok {
				continue
			}
			if f.n.Kind == ir.PredicateCompare {
				index, err := e.predicateNode(f.n, end, -1, -1)
				if err != nil {
					return 0, err
				}
				e.memoSet(f.n, index)
				continue
			}
			e.memoSet(f.n, -2) // visiting
			work = append(work, predFrame{n: f.n, done: true})
			if f.n.Right != nil {
				work = append(work, predFrame{n: f.n.Right})
			}
			work = append(work, predFrame{n: f.n.Left})
			continue
		}
		e.memoSet(f.n, -3) // left: not a valid operand of itself
		left, okLeft := e.memoGet(f.n.Left)
		right, okRight := int32(-1), true
		if f.n.Right != nil {
			right, okRight = e.memoGet(f.n.Right)
		}
		if !okLeft || !okRight || left < 0 || f.n.Right != nil && right < 0 {
			return 0, baselineInvalid(-1, 0, "predicate is cyclic")
		}
		index, err := e.predicateNode(f.n, end, left, right)
		if err != nil {
			return 0, err
		}
		e.memoSet(f.n, index)
	}
	index, _ := e.memoGet(root)
	return index, nil
}

type predFrame struct {
	n    *ir.PredicateExpr
	done bool
}

type predMemoEntry struct {
	n     *ir.PredicateExpr
	index int32
}

// predMemoSmall is the number of nodes the memo searches linearly before it
// moves to predMemo.
const predMemoSmall = 16

func (e *baselineEngine) memoGet(n *ir.PredicateExpr) (int32, bool) {
	if len(e.predSmall) <= predMemoSmall {
		for i := range e.predSmall {
			if e.predSmall[i].n == n {
				return e.predSmall[i].index, true
			}
		}
		return 0, false
	}
	index, ok := e.predMemo[n]
	return index, ok
}

func (e *baselineEngine) memoSet(n *ir.PredicateExpr, index int32) {
	if len(e.predSmall) <= predMemoSmall {
		for i := range e.predSmall {
			if e.predSmall[i].n == n {
				e.predSmall[i].index = index
				return
			}
		}
		e.predSmall = append(e.predSmall, predMemoEntry{n, index})
		if len(e.predSmall) <= predMemoSmall {
			return
		}
		// Too many nodes: move them to the map, which serves from now on.
		for _, m := range e.predSmall {
			e.predMemo[m.n] = m.index
		}
		return
	}
	e.predMemo[n] = index
}

func (e *baselineEngine) predicateNode(n *ir.PredicateExpr, end int, left, right int32) (int32, error) {
	p := bPred{kind: n.Kind, cond: n.Condition, imm: n.Immediate, withValue: n.WithValue, left: left, right: right, value: noValue, other: noValue}
	switch n.Kind {
	case ir.PredicateCompare:
		if n.Condition > ir.BranchAbove || n.Value < 0 || n.Value >= end || n.WithValue && (n.Other < 0 || n.Other >= end) {
			return 0, baselineInvalid(-1, 0, "predicate comparison operands out of range")
		}
		p.value = uint32(n.Value)
		if n.WithValue {
			p.other = uint32(n.Other)
		} else if e.nativeRecord(n.Value) && e.ptrBits == 32 {
			var err error
			if p.imm, err = nativeImmediate(n); err != nil {
				return 0, err
			}
		}
		if n.HasAnchor && n.Anchor >= 0 && n.Anchor < end {
			p.anchor, p.hasAnchor = uint32(n.Anchor), true
		}
		if e.aliases {
			// After the native check, which reads the compared value's
			// own width.
			p.value, p.other, p.anchor = e.alias(p.value), e.alias(p.other), e.alias(p.anchor)
		}
	case ir.PredicateAnd, ir.PredicateOr:
		if left < 0 || right < 0 {
			return 0, baselineInvalid(-1, 0, "predicate conjunction needs two operands")
		}
	case ir.PredicateNot:
		if left < 0 || right >= 0 {
			return 0, baselineInvalid(-1, 0, "predicate negation needs one operand")
		}
	default:
		return 0, baselineInvalid(-1, 0, "unknown predicate kind %d", n.Kind)
	}
	e.preds = append(e.preds, p)
	return int32(len(e.preds) - 1), nil
}

// maskedExtension rewrites AND record r (in block b) of a sign extension in
// the block from n bits with the mask of the low n bits: the result is the
// extended value's low n bits zero-extended. The AND reads that value
// itself, if no wider than the AND; when it is exactly n bits wide, which
// narrow values are zero-extended in their registers, the AND becomes a
// widening cast of it (castWidens), which its readers then read through
// (forwardCasts).
func (e *baselineEngine) maskedExtension(r *bRec, b int32) {
	for _, pair := range [2][2]uint32{{r.a, r.b}, {r.b, r.a}} {
		s, c := pair[0], pair[1]
		if int(c) >= len(e.recs) || e.recs[c].op != ir.OpConst || e.recs[c].fl&rfSymbol != 0 || e.vblock[s] != uint32(b) {
			continue
		}
		x := &e.recs[s]
		n := x.imm
		if x.op != ir.OpSignExtend || n == 0 || n >= 64 || n > uint64(r.bits) {
			continue
		}
		mask := e.recs[c].imm
		if r.bits < 64 {
			mask &= 1<<r.bits - 1
		}
		if mask != 1<<n-1 {
			continue
		}
		switch w := e.valueBits(x.a); {
		case w == uint8(n):
			r.op, r.a, r.b = ir.OpCastUnsigned, x.a, 0
			if e.castWidens(r) {
				e.blocks[b].casts = true
			}
		case w > r.bits:
			// The AND would read a value wider than itself.
		case s == r.a:
			r.a = x.a
		default:
			r.b = x.a
		}
		return
	}
}

// andNot makes r, an arm64 OpAnd of block b, a bOpAndNot (BIC) when one
// operand is an OpXor in b of a value y with all ones of r's width: r reads
// the other operand and y, and the XOR and its constant die unless something
// else reads them. An AND with a constant it can encode as an immediate
// (foldable), in either operand, keeps its form: as the first operand,
// bitTest still tests a single bit of the XOR.
func (e *baselineEngine) andNot(r *bRec, b int32) {
	n := uint32(len(e.recs))
	constant := func(v uint32) bool { return v < n && e.recs[v].op == ir.OpConst }
	ones := ^uint64(0)
	if r.bits < 64 {
		ones = 1<<r.bits - 1
	}
	for _, pair := range [2][2]uint32{{r.b, r.a}, {r.a, r.b}} {
		x, other := pair[0], pair[1]
		if x >= n || e.vblock[x] != uint32(b) || e.recs[x].op != ir.OpXor || e.recs[x].bits != r.bits {
			continue
		}
		if constant(other) && e.recs[other].fl&rfSymbol == 0 && e.foldable(r, 1, e.recs[other].imm) {
			return
		}
		s := &e.recs[x]
		for _, q := range [2][2]uint32{{s.a, s.b}, {s.b, s.a}} {
			y, c := q[0], q[1]
			if constant(c) && e.recs[c].fl&rfSymbol == 0 && e.recs[c].imm == ones && !constant(y) {
				r.op, r.a, r.b = bOpAndNot, other, y
				return
			}
		}
	}
}

// moduloCount marks r, a shift in block b, bModuloCount when its count is an
// And with a constant of at most r.bits-1, possibly through unsigned casts,
// which keep a value at most the constant: the shift then cannot saturate.
// A mask of exactly r.bits-1 at 32 or 64 bits, with the And and its casts
// in this block, is skipped as well: a shift modulo the width reads only the
// count's low bits, so r reads the unmasked value, and the And dies when
// nothing else reads it.
func (e *baselineEngine) moduloCount(r *bRec, b int32) {
	if moduloShifts {
		r.imm = bModuloCount
		return
	}
	x, local := r.b, true
	for int(x) < len(e.recs) && e.recs[x].op == ir.OpCastUnsigned {
		local = local && e.vblock[x] == uint32(b)
		x = e.recs[x].a
	}
	if int(x) >= len(e.recs) || e.recs[x].op != ir.OpAnd {
		return
	}
	m := &e.recs[x]
	local = local && e.vblock[x] == uint32(b)
	for _, pair := range [2][2]uint32{{m.a, m.b}, {m.b, m.a}} {
		v, c := pair[0], pair[1]
		if int(c) >= len(e.recs) || e.recs[c].op != ir.OpConst || e.recs[c].fl&rfSymbol != 0 {
			continue
		}
		mask := e.recs[c].imm
		if m.bits < 64 {
			mask &= 1<<m.bits - 1
		}
		if mask >= uint64(r.bits) {
			continue
		}
		r.imm = bModuloCount
		if local && mask == uint64(r.bits)-1 && (r.bits == 32 || r.bits == 64) {
			r.b = v
		}
		return
	}
}

// wordValueCompare makes r, a 64-bit OpCompare in block b of a 64-bit sign
// extension of a 32-bit value with another one, or with a constant in the
// signed 32-bit range, a 32-bit compare of the values: sign extension keeps
// equality and both orders. (The branch leaves do the same in wordCompares.)
// The extensions die when nothing else reads them. riscv64 and loong64 keep
// the signed conditions, which they would compare through shifted copies.
func (e *baselineEngine) wordValueCompare(r *bRec, b int32) {
	if e.m.wide || r.a >= uint32(len(e.recs)) || r.b >= uint32(len(e.recs)) {
		return
	}
	if c := ir.BranchCondition(r.imm); !e.hasWordCompare() && c >= ir.BranchLess && c <= ir.BranchGreater {
		return
	}
	x, ok := e.wordOperand(r.a, b)
	y, oky := e.wordOperand(r.b, b)
	switch {
	case ok && oky:
		r.a, r.b = x, y
	case ok && e.wordCompareConst(r.b):
		r.a = x
	case oky && e.wordCompareConst(r.a):
		r.b = y
	default:
		return
	}
	r.x, r.bits = uint32(r.bits), 32
}

// resultBits returns the resolved width of the value. A narrowed integer
// comparison uses bits for the comparison itself and x for its IR result.
// Keep laneNative independent so the checker can recover NativeWidth.
func (r *bRec) resultBits() uint8 {
	if r.op == ir.OpCompare && r.x != 0 {
		return uint8(r.x)
	}
	return r.bits
}

// wordOperand returns the 32-bit value that v, a 64-bit sign extension in
// block b, extends (wordSource at record time).
func (e *baselineEngine) wordOperand(v uint32, b int32) (uint32, bool) {
	r := &e.recs[v]
	if r.op != ir.OpSignExtend || r.bits != 64 || e.vblock[v] != uint32(b) {
		return 0, false
	}
	if r.imm != 32 {
		if s := r.x - 1; r.x != 0 && s < v && e.vblock[s] == uint32(b) && (e.archID == archARM64 || e.archID == archAMD64) {
			if q := &e.recs[s]; q.op == ir.OpSignExtend && q.bits == 32 && q.a == r.a {
				return s, true
			}
		}
		return 0, false
	}
	if e.recs[r.a].resultBits() != 32 {
		return 0, false
	}
	return r.a, true
}

// wordCompareConst reports whether v can stay unchanged in a narrowed
// comparison. Without a word compare the other operand is zero-extended,
// so a negative literal would disagree in the upper 32 bits.
func (e *baselineEngine) wordCompareConst(v uint32) bool {
	c := &e.recs[v]
	return c.op == ir.OpConst && c.fl&(rfSymbol|rfDefFP) == 0 &&
		int64(int32(c.imm)) == int64(c.imm) && (int64(c.imm) >= 0 || e.hasWordCompare())
}

// foldConstExtension turns r, a narrowing OpCastUnsigned or an OpSignExtend
// of a constant that is not a symbol, into the constant it computes, so a
// comparison reads an immediate and no extension is emitted. A widening
// cast of a constant stays (castWidens, foldsIntoNext).
func (e *baselineEngine) foldConstExtension(r *bRec) bool {
	if r.a >= uint32(len(e.recs)) || e.m.wide && r.bits == 64 {
		return false
	}
	s := &e.recs[r.a]
	if s.op != ir.OpConst || s.fl&rfSymbol != 0 || s.fl&rfDefFP != 0 {
		return false
	}
	v := s.imm
	switch r.op {
	case ir.OpCastUnsigned:
		if r.bits >= s.bits {
			return false
		}
	case ir.OpSignExtend:
		if r.imm < 1 || r.imm > 32 && r.imm != 64 || r.imm > uint64(s.bits) {
			return false
		}
		if k := uint(r.imm); k < 64 {
			v = uint64(int64(v<<(64-k)) >> (64 - k))
		}
	default:
		return false
	}
	if r.bits < 64 {
		v &= 1<<r.bits - 1
	}
	r.op, r.imm, r.a, r.fpu, r.ord = ir.OpConst, v, noValue, 0, bFoldedConst
	return true
}
