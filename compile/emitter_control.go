package compile

import (
	"errors"
	"fmt"
	"math/bits"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

const (
	branchSign    = machine.BranchSign
	branchNotSign = machine.BranchNotSign
)

type emissionStepKind uint8

const (
	stepLabel emissionStepKind = iota
	stepBuilder
	stepJump
	stepBranch
	stepExit
	// stepTable is a switch's jump table (switch_lower.go): it jumps to
	// table[selector], the default label when the selector is out of range,
	// with args on every edge.
	stepTable
)

type emissionStep struct {
	kind         emissionStepKind
	label, other ir.Label
	fragment     *ir.Program
	// sealed is an AppendProgram fragment as appended; lower resolves
	// its native widths into fragment for the target (native.go).
	sealed         *ir.SealedProgram
	segment        *builderSegment
	predicate      *ir.PredicateExpr
	predicateForms map[*ir.PredicateExpr]ssaPredicateForm
	args           []int
	otherArgs      []int
	condition      ir.BranchCondition
	comparison     int64
	// tail marks a stepExit that ends a TermTailCall segment (§9).
	tail bool
	// void marks a stepExit that returns no value, in a function without a
	// result: its segment's result is a placeholder it discards.
	void bool
	// stepTable: the case labels, and the segment value that selects one;
	// label is the default.
	table    []ir.Label
	selector int
}

type builderSegment struct {
	loopHomes   *loopConstantHomes
	start       int
	ops         []instruction
	leaves      []scopeEvent
	result      int
	resultParts []int
	exports     []int
	wordExits   map[int]bool
	arity       int
	bare        bool
	direct      bool
	skip        bool
	// params are the ops reading the label's parameters, by parameter, or
	// -1; repeated is set when two read one.
	params   []int
	repeated bool
}

// Emitter lays out Builder fragments, assigns PCs, and resolves labels.
// Label arguments use their final register or spill homes across fragments.
type Emitter struct {
	source *ir.Program
	// bridges is the area bridge plan of source (stack_bridge.go).
	bridges  *stackBridgePlan
	homePlan *machine.HomePlan
	claims   functionClaims
	facts    *programFacts
	scratch  *compileScratch
	steps    []emissionStep
	labels   []bool
	// blockOf maps each label to its block, and entries holds each block's
	// entry record (see blockEntry).
	blockOf []int
	entries []blockEntry
	// hasLoopHomes reports constant homes in some block; compactLoops an
	// amd64 compact-loop pin in some block.
	hasLoopHomes, compactLoops bool
	labelBits                  [][]uint8
	reservedSlots              int
	// homeSlots are the reserved slots of the variable homes, which
	// reservedSlots follows with the label parameters'.
	homeSlots int
	hasValue  bool
	// preserve marks registers a previous lowering pass wrote without
	// saving; lower plans their entry saves up front.
	preserve registerWrites
	// asyncBlocks marks the blocks wholly inside an async-safe scope
	// (async_safe_ssa.go); nil without any.
	asyncBlocks []bool
}

// loopHomesOf returns the constant homes live at label's entry, or nil.
func (e *Emitter) loopHomesOf(label ir.Label) *loopConstantHomes {
	if !e.hasLoopHomes {
		return nil
	}
	return e.entry(label).loop
}

// entryLoop returns the constant homes the function entry writes, or nil.
func (e *Emitter) entryLoop() *loopConstantHomes {
	if !e.hasLoopHomes {
		return nil
	}
	return e.entries[0].loop
}

// NewEmitter returns an empty Emitter.
func NewEmitter() *Emitter { return &Emitter{} }

// NewLabel reserves a label that can be bound later, including after a jump to it.
func (e *Emitter) NewLabel() ir.Label {
	if e == nil {
		return -1
	}
	id := ir.Label(len(e.labels))
	e.labels = append(e.labels, false)
	return id
}

func (e *Emitter) validLabel(label ir.Label) bool {
	return e != nil && label >= 0 && int(label) < len(e.labels)
}

func (e *Emitter) edgeHasWide(label ir.Label) bool {
	if e == nil || label < 0 || int(label) >= len(e.blockOf) {
		return false
	}
	entry := e.entry(label)
	for n, words := range entry.words {
		if words > 1 && (entry.registers[n] < 0 || !backend.IsVectorRegister(physReg(entry.registers[n]))) {
			return true
		}
	}
	return false
}

// Bind marks the current stream position. Multiple labels may share a
// position. An unknown or already bound label returns ErrInvalidFunction.
func (e *Emitter) Bind(label ir.Label) error {
	if !e.validLabel(label) || e.labels[label] {
		return ErrInvalidFunction
	}
	e.labels[label] = true
	e.steps = append(e.steps, emissionStep{kind: stepLabel, label: label})
	e.hasValue = false
	return nil
}

// AppendProgram emits a validated straight-line IR fragment. A program that
// is invalid, has control flow or takes parameters returns
// ErrInvalidFunction.
func (e *Emitter) AppendProgram(program ir.Input) error {
	if e == nil || program == nil {
		return ErrInvalidFunction
	}
	sealed, ok := program.(*ir.SealedProgram)
	if !ok {
		var err error
		if sealed, err = ir.SealOwned(program.Clone()); err != nil {
			return ErrInvalidFunction
		}
	}
	if sealed.Analysis() == nil {
		return ErrInvalidFunction
	}
	fragment := new(ir.Program)
	sealedView(sealed, fragment)
	if fragment.Control != nil || programParams(fragment) != 0 {
		return ErrInvalidFunction
	}
	if err := programCheckpoints(fragment); err != nil {
		return err
	}
	e.steps = append(e.steps, emissionStep{kind: stepBuilder, fragment: fragment, sealed: sealed})
	e.hasValue = true
	return nil
}

// Jump emits an unconditional edge to a label. An unknown label returns
// ErrInvalidFunction.
func (e *Emitter) Jump(to ir.Label) error {
	if !e.validLabel(to) {
		return ErrInvalidFunction
	}
	e.steps = append(e.steps, emissionStep{kind: stepJump, label: to})
	e.hasValue = false
	return nil
}

// Branch compares the last Builder fragment's result with immediate and jumps
// to one of two labels. The comparison is signed and fits both targets.
// It returns ErrInvalidFunction without a preceding fragment result, for an
// unknown label or condition, or for an immediate outside -4095..4095.
func (e *Emitter) Branch(immediate int64, condition ir.BranchCondition, ifTrue, ifFalse ir.Label) error {
	if e == nil || !e.hasValue || !e.validLabel(ifTrue) || !e.validLabel(ifFalse) ||
		condition > ir.BranchAbove || immediate < -4095 || immediate > 4095 {
		return ErrInvalidFunction
	}
	if previous := e.steps[len(e.steps)-1]; previous.fragment != nil && len(previous.fragment.ResultParts) != 0 {
		return ErrInvalidFunction
	}
	e.steps = append(e.steps, emissionStep{kind: stepBranch, label: ifTrue, other: ifFalse, condition: condition, comparison: immediate})
	e.hasValue = false
	return nil
}

// Exit returns the last Builder fragment's result to the caller. Without a
// preceding fragment result it returns ErrInvalidFunction.
func (e *Emitter) Exit() error {
	if e == nil || !e.hasValue {
		return ErrInvalidFunction
	}
	e.steps = append(e.steps, emissionStep{kind: stepExit})
	e.hasValue = false
	return nil
}

// Emit lowers the recorded fragments for t and returns linked native bytes.
// f.Context must be ContextNative or ContextGoManaged and f.Constants must be
// empty; otherwise Emit returns ErrInvalidFunction. It requires the host
// architecture and a CPU profile the host supports (ErrUnsupported,
// ErrCPUUnsupported) and returns ErrUnboundSymbol when a fragment
// references a symbol. Lowering errors are Lower's: ErrUnsupportedABI,
// ErrStackRequired, ErrExternalCallOnly, and ErrBackendLimit or a
// *LimitError for fragments that do not fit the target.
func (e *Emitter) Emit(t Target, f Func) ([]byte, abi.Report, error) {
	options, err := e.emitterOptions(t, f)
	if err != nil {
		return nil, nil, err
	}
	artifact, report, err := e.lower(options, emitNative)
	if err != nil {
		return nil, nil, err
	}
	if artifact.code, artifact.relocations, err = linkMorestack(artifact.code, artifact.relocations); err != nil {
		return nil, nil, err
	}
	if len(artifact.relocations) != 0 {
		return nil, nil, ErrUnboundSymbol
	}
	return artifact.code, abi.ReportOf(report), nil
}

// EmitAssembly lowers the recorded fragments for t and returns a listing.
// Its Func rules and errors match Emit's, except that any target can be
// listed and symbols stay unbound.
func (e *Emitter) EmitAssembly(t Target, f Func) (string, error) {
	options, err := e.emitterOptions(t, f)
	if err != nil {
		return "", err
	}
	artifact, _, err := e.lower(options, emitText)
	return artifact.assembly, err
}

func (e *Emitter) emitterOptions(t Target, f Func) (compileOptions, error) {
	if t == nil || t.resolved() == nil || len(f.Constants) != 0 || f.LateBlockSearchDepth < 0 || f.MathNaN > MathNaNQuiet ||
		f.Context != ContextNative && f.Context != ContextGoManaged {
		return compileOptions{}, ErrInvalidFunction
	}
	options := t.resolved().options(f)
	if err := e.resolveFragments(targetPointerBits(options)); err != nil {
		return compileOptions{}, err
	}
	for i := range e.steps {
		var ops []instruction
		base := 0
		if step := &e.steps[i]; step.fragment != nil {
			ops = step.fragment.Instructions
		} else if step.segment != nil {
			ops, base = step.segment.ops, step.segment.start
		}
		for k := range ops {
			if err := checkCallEffectClobbers(options, base+k, &ops[k]); err != nil {
				return compileOptions{}, err
			}
		}
	}
	options.setEntry(e.entrySignature())
	return options, validateEntrySignature(options.signature, options)
}

// entrySignature is the Signature of the function the fragments form: no
// parameters, and the result words of the last fragment's Signature.
func (e *Emitter) entrySignature() abi.Signature {
	sig := abi.Signature{Params: []abi.Word{}, Results: []abi.Word{}}
	if e == nil {
		return sig
	}
	for i := len(e.steps) - 1; i >= 0; i-- {
		if step := &e.steps[i]; step.kind == stepBuilder && step.fragment != nil {
			sig.Results = derivedSignature(step.fragment).Results
			break
		}
	}
	return sig
}

// resolveFragments resolves the native widths of the appended fragments
// for a target with pointerBits.
func (e *Emitter) resolveFragments(pointerBits uint8) error {
	for i := range e.steps {
		step := &e.steps[i]
		if step.sealed == nil {
			continue
		}
		resolved, err := step.sealed.Resolve(pointerBits)
		if err != nil {
			return invalidSource(err)
		}
		if resolved == step.sealed {
			continue
		}
		fragment := new(ir.Program)
		sealedView(resolved, fragment)
		step.fragment = fragment
	}
	return nil
}

// unsavedPreservedError reports callee-preserved registers that a lowering
// pass wrote after their entry saves were planned.
type unsavedPreservedError struct{ registers []physReg }

func (err unsavedPreservedError) Error() string {
	return fmt.Sprintf("callee-preserved registers %v written without a save", err.registers)
}

// lower emits the recorded fragments. Edges, predicates and expansions
// write registers only as the steps are emitted, after the prologue's saves
// are planned; a pass that writes an unsaved callee-preserved register is
// repeated with that register saved. Each repeat saves at least one more
// register, so the passes end.
func (e *Emitter) lower(options compileOptions, kind emissionKind) (emissionArtifact, abi.EmissionReport, error) {
	if e == nil {
		return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
	}
	defer func() { e.preserve = registerWrites{} }()
	for {
		artifact, report, err := e.lowerPass(options, kind)
		var unsaved unsavedPreservedError
		if !errors.As(err, &unsaved) {
			if err == nil && e.hasStorePointers() && !splitManaged(&options) {
				err = checkStorePointerStack(targetArchitecture(options), report.StackBytes+report.CallStackBytes)
			}
			return artifact, report, err
		}
		added := false
		for _, r := range unsaved.registers {
			added = added || !e.preserve[r]
			e.preserve[r] = true
		}
		if !added {
			return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("%w: %w", err, ErrInvalidFunction)
		}
		// A pass leases its emitter as the scratch workspace's first stream
		// and rewinds to it between fragments; the next pass starts over.
		if e.scratch != nil {
			e.scratch.machine.Rewind(0)
			e.scratch.selection.rewind()
		}
	}
}

func (e *Emitter) lowerPass(options compileOptions, kind emissionKind) (emissionArtifact, abi.EmissionReport, error) {
	var edgeRegisterBuffer [64]physReg
	var edgeAvailableBuffer [64]int
	// The temps are large; only a pass without a scratch workspace makes its
	// own.
	var allocationBuffers *allocationTemps
	if e != nil && e.scratch != nil {
		allocationBuffers = &e.scratch.allocation
	} else {
		allocationBuffers = new(allocationTemps)
	}
	// The blocks repeat their register and entry lookups.
	allocationBuffers.tables.pass.begin()
	defer allocationBuffers.tables.pass.end()
	if err := validateEmissionTarget(options, kind); err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	if e == nil || len(e.steps) == 0 || e.hasValue {
		return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
	}
	last := e.steps[len(e.steps)-1].kind
	if last != stepJump && last != stepBranch && last != stepExit && last != stepTable {
		return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
	}
	if options.ABI != abi.C && options.ABI != abi.Go {
		return emissionArtifact{}, abi.EmissionReport{}, ErrUnsupportedABI
	}
	if options.StackBytesAvailable < 0 || options.StackPointer != abi.StackPointerReserved ||
		options.Stack != abi.StackPlatform && options.Stack != abi.StackNoUse {
		return emissionArtifact{}, abi.EmissionReport{}, ErrStackRequired
	}
	target := newMachineTarget(options)
	if target == nil {
		return emissionArtifact{}, abi.EmissionReport{}, ErrUnsupported
	}
	var barrier physicalInsn
	if options.Harden {
		var err error
		barrier, err = hardeningBarrier(target)
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
	}
	emitter := newMachineEmitter(options, e.scratch)
	var assembler machineAssembler
	if !kind.layout() {
		assembler = newMachineAssembler(options, kind)
	}
	if emitter == nil || !kind.layout() && assembler == nil {
		return emissionArtifact{}, abi.EmissionReport{}, ErrUnsupported
	}
	if options.ManagedCalls && !target.managedFrames() {
		return emissionArtifact{}, abi.EmissionReport{}, ErrUnsupported
	}
	immediates := predicateImmediates{target: target, size: emitter.(*physicalEmitter).size, homes: e.homePlan, stack: options.Stack, harden: options.Harden}
	// Edge temporaries must never borrow a variable home or the workspace
	// base. The same candidate list is used for planning and emission.
	// A standalone Emitter has no program-level claims.
	claims := e.claims
	claims.noUse, claims.workspace = options.Stack == abi.StackNoUse, target.WorkspaceRegister()
	edgeRegisters, edgeScratch, ok := claims.edgeCandidates(
		target.Registers().AppendTo(edgeRegisterBuffer[:0]), target.ScratchRegister())
	if !ok {
		return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("control edges need a register outside the workspace and variable homes: %w", ErrBackendLimit)
	}
	edgeAvailable := edgeRegisterNumbers(edgeAvailableBuffer[:0], edgeRegisters)
	wideReturn, scalarReturn := false, false
	maxLogicalSlots := 0
	// Label slots are written by edges even when the destination fragment never
	// reads a parameter. They must not overlap edge scratch or ABI save slots.
	for _, entry := range e.entries {
		for n, slot := range entry.slots {
			if slot >= 0 {
				maxLogicalSlots = max(maxLogicalSlots, slot+int(entry.words[n]))
			}
		}
	}
	labelEnd := maxLogicalSlots
	fragmentCount := 0
	for id, step := range e.steps {
		if step.kind == stepBuilder {
			fragmentCount++
		}
		if step.kind != stepExit {
			continue
		}
		if id == 0 || e.steps[id-1].kind != stepBuilder {
			return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
		}
		previous := e.steps[id-1]
		if previous.segment != nil && len(previous.segment.resultParts) != 0 ||
			previous.fragment != nil && len(previous.fragment.ResultParts) != 0 {
			wideReturn = true
		} else {
			scalarReturn = true
		}
	}
	if wideReturn && scalarReturn {
		return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
	}
	_, supportsWideResult := target.Integer128Result()
	if wideReturn && (options.ABI != abi.C || target.RegisterBits() != 64 || !supportsWideResult) {
		return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("%s ABI %d cannot return a wide control-flow result: %w", target.Architecture(), options.ABI, ErrBackendLimit)
	}
	if target.Architecture() == "386" {
		for id, step := range e.steps {
			if step.kind == stepExit || step.kind == stepBranch {
				if id == 0 || e.steps[id-1].kind != stepBuilder {
					return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
				}
				previous := e.steps[id-1]
				if previous.segment != nil {
					if previous.segment.result < 0 || previous.segment.result >= len(previous.segment.ops) ||
						(step.kind == stepBranch && step.predicate == nil && instructionBits(previous.segment.ops[previous.segment.result]) > 32) {
						return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("386 control step %d needs a scalar word for its branch result: %w", id, ErrBackendLimit)
					}
				} else if previous.fragment == nil || previous.fragment.Result < 0 ||
					previous.fragment.Result >= len(previous.fragment.Instructions) ||
					step.kind == stepBranch && step.predicate == nil && instructionBits(previous.fragment.Instructions[previous.fragment.Result]) > 32 {
					return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("386 control step %d has an invalid or wide branch result: %w", id, ErrBackendLimit)
				}
			}
		}
	}
	// The scratch emitter's limit is the target's; it reads no scratch.
	if limit := emitter.spillSlotLimit(); e.reservedSlots > limit {
		return emissionArtifact{}, abi.EmissionReport{}, spillStorageLimitError(e.reservedSlots, e.reservedSlots, limit)
	}
	var buffers *controlBuffers
	if e.scratch != nil {
		buffers = &e.scratch.control
	} else {
		buffers = new(controlBuffers)
	}
	fragments := resetBufferTracked(&buffers.fragments, &buffers.history.fragments, len(e.steps))
	// barrierStubs holds, per fragment, its OpStorePointer slow paths
	// (store_pointer.go); nil without any.
	var barrierStubs [][][]physicalInsn
	var allocationFragments map[int]allocationProgramCheck
	var allocationFinalCalls []allocationCallSummary
	if allocationCheckEnabled {
		allocationFragments = make(map[int]allocationProgramCheck)
	}
	var fragmentMeasures [][]fragmentMeasure
	// Single-fragment programs spend more copying metadata than they save
	// in callbacks. Online records bodies after their source streams expire.
	if fragmentCount > 1 && !onlineAllocation {
		fragmentMeasures = resetBufferTracked(&buffers.fragmentMeasures, &buffers.history.fragmentMeasures, len(e.steps))
	}
	buffers.maps.homesUsed, buffers.maps.slotsUsed = 0, 0
	// Fragment emitters build their bodies in place in fragmentArena, where
	// they live until the pass assembles them; they share chunks.
	fragmentArena := &buffers.arenas.fragments
	*fragmentArena = (*fragmentArena)[:0]
	measureArena := buffers.arenas.measures[:0]
	// Fragment emitters live until the pass ends; they share chunks that
	// double up to 16 emitters, so a stale pointer to one keeps little else
	// alive.
	emitterChunk := buffers.arenas.emitters[:0]
	fragmentInsns, measuredInsns, emitterCount := 0, 0, 0
	// The steps' export registers share chunks; a step reads its own.
	var exportRegisterArena []int
	if e.scratch != nil {
		// The scratch keeps the last chunks, grown to this pass's demand, for
		// the next pass; they are released with it.
		defer func() {
			a := &buffers.arenas
			a.fragments = keepArena(a.fragments, &a.history.fragments, fragmentInsns)
			a.measures = keepArena(measureArena, &a.history.measures, measuredInsns)
			a.emitters = keepArena(emitterChunk, &a.history.emitters, emitterCount)
		}()
	}
	var fragmentLoopHomes *loopConstantHomes
	// Fragment emitters start as copies of one emitter set up for options.
	fragmentTemplate := &buffers.template
	templateReady := false
	leaseFragmentEmitter := func() machineEmitter {
		if !templateReady {
			if newMachineEmitterIn(fragmentTemplate, options) == nil {
				return nil
			}
			fragmentTemplate.shareAsTemplate()
			templateReady = true
		}
		if len(emitterChunk) == cap(emitterChunk) {
			emitterChunk = make([]physicalEmitter, 0, min(16, max(2, 2*cap(emitterChunk))))
		}
		emitterCount++
		emitterChunk = emitterChunk[:len(emitterChunk)+1]
		emitter := &emitterChunk[len(emitterChunk)-1]
		*emitter = *fragmentTemplate
		emitter.attachScratch(e.scratch)
		emitter.bodyArena = fragmentArena
		emitter.loopHomes = fragmentLoopHomes
		return emitter
	}
	exportSlots := resetBufferTracked(&buffers.exportSlots, &buffers.history.exportSlots, len(e.steps))
	exportHomes := resetBufferTracked(&buffers.exportHomes, &buffers.history.exportHomes, len(e.steps))
	results := resetBufferTracked(&buffers.results, &buffers.history.results, len(e.steps))
	resultRegisters := resetBufferTracked(&buffers.resultRegisters, &buffers.history.resultRegisters, len(e.steps))
	resultWords := resetBufferTracked(&buffers.resultWords, &buffers.history.resultWords, len(e.steps))
	resultWordCounts := resetBufferTracked(&buffers.resultWordCounts, &buffers.history.resultWordCounts, len(e.steps))
	flagReports := resetBufferTracked(&buffers.flagReports, &buffers.history.flagReports, len(e.steps))
	var written registerWrites
	frame := 0
	hasCall := false
	resultLayout, err := entryLayout(target, nil)
	if err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	report := abi.EmissionReport{
		Architecture: target.Architecture(), ABI: options.ABI, PPC64CPU: ppc64CPULevel(target), CPU: reportCPU(options), GoManaged: options.ManagedCalls,
		Stack: options.Stack, StackPointer: options.StackPointer,
		ResultRegisters:    []string{target.RegisterName(target.ResultRegister())},
		ResultLocations:    []abi.ValueLocation{resultLayout.result},
		WorkspaceAlignment: int(target.RegisterBits() / 8),
	}
	if wideReturn {
		report.ResultRegisters, report.ResultLocations = pairResults(target)
	}
	resultLoads, err := multiResultLoads(target, options)
	if err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	if resultLoads != nil {
		layout, err := abi.ClassifyEntry(target.Architecture(), abi.Go, options.signature)
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("%w: %w", ErrBackendLimit, err)
		}
		report.ResultLocations = layout.Results
		report.ResultRegisters = make([]string, len(layout.Results))
		for k, location := range layout.Results {
			report.ResultRegisters[k] = abi.SingleRegister(location)
		}
	}
	// With the switch on, Online allocates the segments as one function
	// when it can; the steps then keep its edges' moves.
	var onlineEdges [][2][]physicalInsn
	var onlinePredicates []*ir.PredicateExpr
	var onlineClamps []int
	var onlinePairs []map[int][2]physReg // per builder step: the 386 pairs its predicate compares
	if onlineAllocation && !e.hasStorePointers() {
		labelSlots := maxLogicalSlots
		maxLogicalSlots = 0 // the labels' slots go unused
		control, ok, err := allocateOnlineControl(e, options, kind, target, leaseFragmentEmitter, allocationBuffers,
			func(id int, program *machineProgram, physical physicalProgram, homes map[int]exportLocation, pairs map[int][2]physReg) {
				// reportControlEffects cannot fail: allocateOnlineControl
				// leaves Go calls it would reject to the direct walk.
				_ = reportControlEffects(&report, &hasCall, program, options)
				if s := e.steps[id].segment; s != nil && s.arity > 0 {
					entry, _ := entryLayout(target, entryWordsFromIR(s.ops, target.RegisterBits()))
					report.ArgumentRegisters = make([]string, s.arity)
					report.ArgumentLocations = entry.arguments
					if target.Architecture() == "386" && options.ABI == abi.Go {
						report.ResultLocations = []abi.ValueLocation{entry.result}
					}
					for i := range report.ArgumentRegisters {
						report.ArgumentRegisters[i] = singleABIRegister(entry.arguments[i])
					}
				}
				report.LoweringStats.Blocks++
				report.LoweringStats.Allocations++
				if allocationCheckEnabled {
					allocationFragments[id] = physical.allocationProgramCheck
				}
				results[id] = program.Result
				resultRegisters[id] = physical.resultPhysical
				resultWords[id] = physical.resultWords
				resultWordCounts[id] = physical.resultWordCount
				flagReports[id] = physical.flags
				exportHomes[id] = homes
				if pairs != nil {
					if onlinePairs == nil {
						onlinePairs = make([]map[int][2]physReg, len(e.steps))
					}
					onlinePairs[id] = pairs
				}
				frame = max(frame, physical.stackBytes)
				emitter.(*physicalEmitter).callAreaBytes = max(emitter.(*physicalEmitter).callAreaBytes, physical.callAreaBytes)
				fragmentInsns += physical.code.count()
				fragments[id] = fragmentBody(fragmentArena, &physical.code)
				maxLogicalSlots = max(maxLogicalSlots, locatedSpillSlots(fragments[id], target.RegisterBits()))
			})
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		if ok {
			onlineEdges, onlinePredicates, onlineClamps = control.edges, control.predicates, control.clamps
			maxLogicalSlots = max(maxLogicalSlots, control.slots)
			for reg, modified := range control.written {
				written[reg] = written[reg] || modified
			}
		} else {
			maxLogicalSlots = labelSlots
		}
	}
	for id, step := range e.steps {
		if onlineEdges != nil {
			break
		}
		if step.kind != stepBuilder {
			continue
		}
		if step.segment != nil && step.segment.skip {
			continue
		}
		if step.segment != nil {
			fragmentLoopHomes = step.segment.loopHomes
		}
		if e.scratch != nil {
			e.scratch.machine.Rewind(1)
			e.scratch.selection.rewind()
		}
		var program machineProgram
		var err error
		directJump := false
		directBranch := false
		if step.segment != nil {
			s := step.segment
			if len(s.resultParts) != 0 {
				program, err = selectProgramResultParts(s.ops, s.leaves, s.arity, s.result, s.resultParts, target, e.scratch)
			} else {
				program, err = selectProgramExits(s.ops, s.leaves, s.arity, s.result, s.exports, s.wordExits, target, e.scratch)
			}
			if err == nil && id+1 < len(e.steps) && s.direct && e.steps[id+1].kind == stepJump &&
				!e.edgeHasWide(e.steps[id+1].label) {
				edge := e.steps[id+1]
				program.DirectExports = true
				directJump = true
				program.ExportRegisters = carve(&exportRegisterArena, len(program.Exports))[:len(program.Exports)]
				for i, value := range program.Exports {
					program.ExportRegisters[i] = -1
					for j, arg := range edge.args {
						if arg == value {
							program.ExportRegisters[i] = e.entry(edge.label).registers[j]
							break
						}
					}
				}
			}
			if err == nil && id+1 < len(e.steps) && e.steps[id+1].kind == stepBranch &&
				!e.edgeHasWide(e.steps[id+1].label) && !e.edgeHasWide(e.steps[id+1].other) &&
				e.steps[id+1].predicate != nil && len(s.exports) != 0 &&
				!(target.RegisterBits() == 32 && predicateNeedsPairedWords(e.steps[id+1].predicate, s.ops)) {
				edge := e.steps[id+1]
				program.DirectExports = true
				directBranch = true
				program.ExportRegisters = carve(&exportRegisterArena, len(program.Exports))[:len(program.Exports)]
				for i, value := range program.Exports {
					program.ExportRegisters[i] = -1
					for j, arg := range edge.args {
						if arg == value {
							program.ExportRegisters[i] = e.entry(edge.label).registers[j]
							break
						}
					}
					if program.ExportRegisters[i] < 0 {
						for j, arg := range edge.otherArgs {
							if arg == value {
								program.ExportRegisters[i] = e.entry(edge.other).registers[j]
								break
							}
						}
					}
				}
			}
			if err == nil && target.Architecture() == "amd64" && id+1 < len(e.steps) &&
				e.steps[id+1].kind == stepBranch {
				if value, ok := amd64ZeroBranchValue(e.steps[id+1].predicate, s.ops); ok {
					cheap := true
					for _, ins := range s.ops {
						if ins.Op == opCallC || ins.Op == opCallGo || ins.Op == opSyscall {
							cheap = false
							break
						}
					}
					edge := e.steps[id+1]
					for _, destination := range []struct {
						label ir.Label
						args  []int
					}{{edge.label, edge.args}, {edge.other, edge.otherArgs}} {
						for index, arg := range destination.args {
							if arg == value && e.entry(destination.label).registers[index] != 1 {
								cheap = false
							}
						}
					}
					if cheap {
						program.PreferredRegisters = map[int]backend.Register{value: 1}
					}
				}
			}
			if s.arity > 0 {
				entry, err := entryLayout(target, entryWordsFromIR(s.ops, target.RegisterBits()))
				if err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				report.ArgumentRegisters = make([]string, s.arity)
				report.ArgumentLocations = entry.arguments
				if target.Architecture() == "386" && options.ABI == abi.Go {
					report.ResultLocations = []abi.ValueLocation{entry.result}
				}
				for i := range report.ArgumentRegisters {
					report.ArgumentRegisters[i] = singleABIRegister(entry.arguments[i])
				}
			}
		} else {
			fragment := step.fragment
			program, err = selectProgramResultParts(fragment.Instructions, fragment.ScopeExits, programParams(fragment), fragment.Result, fragment.ResultParts, target, e.scratch)
		}
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		if directBranch && predicateNeedsFPBits(e.steps[id+1].predicate, step.segment.ops, e.homePlan) {
			directBranch = false
			program.DirectExports = false
		}
		program.ReservedSlots = e.reservedSlots
		for value, desc := range program.Values {
			if desc.EntryReg >= 0 && backend.IsVectorRegister(physReg(desc.EntryReg)) {
				program.Values[value].Class = backend.Float
			}
		}
		if directJump && program.DirectExports {
			for n, x := range program.Exports {
				if x == program.Result && program.ExportRegisters[n] >= 0 && backend.IsVectorRegister(physReg(program.ExportRegisters[n])) {
					bits := uint8(64)
					if program.Values[x].Bits == 32 {
						bits = 32
					}
					program.Signature.Results = []abi.Word{{Kind: abi.WordFloat, Bits: bits}}
				}
			}
		}
		if step.segment != nil && id+1 < len(e.steps) && e.steps[id+1].kind == stepJump &&
			(len(e.steps[id+1].args) == 0 || target.RegisterBits() == 32 && !program.DirectExports && program.Values[program.Result].Words == 2) {
			// A staged jump reads its exports, never the result pair.
			program.DiscardResult = true
		}
		if id+1 < len(e.steps) && e.steps[id+1].kind == stepExit && e.steps[id+1].void {
			// A void exit returns no value: nothing goes to the result
			// registers.
			program.DiscardResult = true
		}
		if err := reportControlEffects(&report, &hasCall, &program, options); err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		if step.segment != nil {
			bindVariableHomes(&program, e.source, step.segment.start, e.homePlan, e.facts)
		}
		if err := bridgeManagedCCalls(&program, options, kind, e.bridgeView(step.segment)); err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		var physical physicalProgram
		var workspace int
		var fragmentWritten registerWrites
		fastFlags := false
		allocations := 0
		report.LoweringStats.Blocks++
		if s := step.segment; s != nil && s.bare && len(s.exports) != 0 && id+1 < len(e.steps) && e.steps[id+1].predicate != nil && len(e.steps[id+1].predicateForms) == 0 && mayEstablishBranchFlags(program, target.Architecture()) {
			// An overflow branch keeps its anchor arithmetic as the result, so
			// that the arithmetic writes the flags last.
			fastResult := s.result
			if anchor, ok := overflowAnchor(e.steps[id+1].predicate, s.ops, target.Architecture()); ok {
				fastResult = anchor
			}
			fastProgram, selectErr := selectProgramExports(s.ops, s.leaves, s.arity, fastResult, nil, target, e.scratch)
			if selectErr == nil {
				bindVariableHomes(&fastProgram, e.source, s.start, e.homePlan, e.facts)
				selectErr = bridgeManagedCCalls(&fastProgram, options, kind, e.bridgeView(s))
			}
			if selectErr == nil {
				fastProgram.PreferredRegisters = program.PreferredRegisters
				if options.Stack == abi.StackNoUse && target.Architecture() == "386" &&
					fastProgram.Values[fastProgram.Result].Words == 2 {
					fastProgram.ReservedSlots = e.reservedSlots
				}
				fastEmitter := leaseFragmentEmitter()
				allocations++
				fastPhysical, fastWorkspace, fastWritten, allocErr := allocateBranchBlock(fastProgram, target, fastEmitter, allocationBuffers)
				if allocationCheckEnabled && allocationCheckFailure(allocErr) {
					return emissionArtifact{}, abi.EmissionReport{}, allocErr
				}
				// A 386 pair may spill to workspace even when its predicate
				// consumes only flags. The ordinary fragment path already
				// accounts for that workspace and its slot references.
				workspaceOK := fastWorkspace == 0 || options.Stack == abi.StackNoUse &&
					target.Architecture() == "386" && fastProgram.Values[fastProgram.Result].Words == 2
				if allocErr == nil && workspaceOK &&
					flagOnlyBranch(e.steps[id+1].predicate, s.ops, fastProgram, fastPhysical.flags, target.Architecture(), options.Harden) {
					program, physical, workspace, fragmentWritten = fastProgram, fastPhysical, fastWorkspace, fastWritten
					fastFlags = true
				}
			}
		}
		if !fastFlags {
			allocations++
			fragmentEmitter := leaseFragmentEmitter()
			if step.segment != nil && (step.segment.bare || program.DirectExports ||
				target.Architecture() == "386" && program.Values[program.Result].Words == 2) {
				physical, workspace, fragmentWritten, err = allocateBranchBlock(program, target, fragmentEmitter, allocationBuffers)
			} else {
				physical, workspace, fragmentWritten, err = allocateBlock(program, target, fragmentEmitter, allocationBuffers)
			}
		}
		if allocationCheckEnabled && allocationCheckFailure(err) {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		if directJump && (err != nil ||
			!edgeCanUseHomes(e.steps[id+1].args, e.entry(e.steps[id+1].label).registers, e.entry(e.steps[id+1].label).slots,
				program.Exports, physical.exportHomes, edgeAvailable, edgeScratch)) {
			s := step.segment
			program, err = selectProgramExits(s.ops, s.leaves, s.arity, s.result, s.exports, s.wordExits, target, e.scratch)
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			bindVariableHomes(&program, e.source, s.start, e.homePlan, e.facts)
			if err = bridgeManagedCCalls(&program, options, kind, e.bridgeView(s)); err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			program.ReservedSlots = e.reservedSlots
			fragmentEmitter := leaseFragmentEmitter()
			allocations++
			physical, workspace, fragmentWritten, err = allocateBranchBlock(program, target, fragmentEmitter, allocationBuffers)
		}
		if allocationCheckEnabled && allocationCheckFailure(err) {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		if directBranch && (err != nil ||
			(options.Harden || len(e.steps[id+1].predicateForms) != 0 || !predicateFullyDecidedByFlags(e.steps[id+1].predicate, stepOps(step), physical.flags, target.Architecture())) &&
				!predicateCanUseRegisterHomes(e.steps[id+1].predicate, program.Exports, physical.exportHomes, immediates) ||
			!edgeCanUseHomes(e.steps[id+1].args, e.entry(e.steps[id+1].label).registers, e.entry(e.steps[id+1].label).slots,
				program.Exports, physical.exportHomes, edgeAvailable, edgeScratch) ||
			!edgeCanUseHomes(e.steps[id+1].otherArgs, e.entry(e.steps[id+1].other).registers, e.entry(e.steps[id+1].other).slots,
				program.Exports, physical.exportHomes, edgeAvailable, edgeScratch)) {
			s := step.segment
			program, err = selectProgramExits(s.ops, s.leaves, s.arity, s.result, s.exports, s.wordExits, target, e.scratch)
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			bindVariableHomes(&program, e.source, s.start, e.homePlan, e.facts)
			if err = bridgeManagedCCalls(&program, options, kind, e.bridgeView(s)); err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			program.ReservedSlots = e.reservedSlots
			fragmentEmitter := leaseFragmentEmitter()
			allocations++
			physical, workspace, fragmentWritten, err = allocateBranchBlock(program, target, fragmentEmitter, allocationBuffers)
		}
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("allocate control fragment %d: %w", id, err)
		}
		report.LoweringStats.Allocations += allocations
		report.LoweringStats.Retries += max(0, allocations-1)
		if workspace != 0 {
			if options.Stack == abi.StackPlatform {
				return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("control fragment %d needs %d workspace bytes with platform stack storage: %w", id, workspace, ErrBackendLimit)
			}
			report.WorkspaceBytes = max(report.WorkspaceBytes, workspace)
		}
		if allocationCheckEnabled {
			allocationFragments[id] = physical.allocationProgramCheck
		}
		results[id] = program.Result
		resultRegisters[id] = physical.resultPhysical
		resultWords[id] = physical.resultWords
		resultWordCounts[id] = physical.resultWordCount
		flagReports[id] = physical.flags
		if program.DirectExports {
			for n, home := range physical.exportHomes {
				if home.Slot >= 0 {
					maxLogicalSlots = max(maxLogicalSlots, home.Slot+max(1, int(program.Values[program.Exports[n]].Words)))
				}
			}
			exportHomes[id] = takeMap(&buffers.maps.homes, &buffers.maps.homesUsed, len(program.Exports))
			buffers.maps.peak = max(buffers.maps.peak, len(program.Exports))
			for i, value := range program.Exports {
				exportHomes[id][value] = physical.exportHomes[i]
			}
		} else if len(program.Exports) != 0 {
			// Only reads follow; fragments without exports keep a nil map.
			exportSlots[id] = takeMap(&buffers.maps.slots, &buffers.maps.slotsUsed, len(program.Exports))
			buffers.maps.peak = max(buffers.maps.peak, len(program.Exports))
			for i, value := range program.Exports {
				exportSlots[id][value] = physical.exportSlots[i]
			}
		}
		if step.segment != nil && step.segment.bare && id+1 < len(e.steps) && e.steps[id+1].kind == stepBranch && len(program.Exports) == 0 && e.steps[id+1].predicate != nil && e.steps[id+1].predicate.Kind == ir.PredicateCompare && !e.steps[id+1].predicate.WithValue && e.steps[id+1].predicate.Immediate == 0 && exportHomes[id] == nil && physical.resultWordCount == 1 && !backend.IsVectorRegister(physical.resultPhysical) {
			exportHomes[id] = map[int]exportLocation{program.Result: {Register: int(physical.resultPhysical), Slot: -1}}
		}
		// A register-only branch on the low 32 bits does not need an
		// in-place extension of an otherwise unused narrow call result.
		dropBranchMask := false
		if target.Architecture() == "arm64" && !options.Harden && directBranch && program.DirectExports && step.segment != nil && id+1 < len(e.steps) {
			edge := e.steps[id+1]
			node := edge.predicate
			if node != nil && node.Kind == ir.PredicateCompare && !node.WithValue && node.Immediate == 0 &&
				(node.Condition == ir.BranchEqual || node.Condition == ir.BranchNotEqual) &&
				node.Value >= 0 && node.Value < len(step.segment.ops) && physical.code.count() > 0 &&
				!predicateFullyDecidedByFlags(node, step.segment.ops, physical.flags, target.Architecture()) {
				value := node.Value
				producer := step.segment.ops[value]
				call := producer.Op == ir.OpCallC || producer.Op == ir.OpCallGo || producer.Op == ir.OpSyscall
				safe := call && selectedInstructionBits(producer) == 32 && len(step.segment.leaves) == 0 &&
					(producer.Op == ir.OpSyscall || callFloats(&producer).ResultBits() == 0)
				for _, x := range edge.args {
					if x == value {
						safe = false
					}
				}
				for _, x := range edge.otherArgs {
					if x == value {
						safe = false
					}
				}
				var input [4]int
				for _, ins := range step.segment.ops {
					for _, x := range ins.InputsInto(input[:0]) {
						if x == value {
							safe = false
						}
					}
				}
				last := physical.code.at(physical.code.count() - 1)
				for n, x := range program.Exports {
					if x == value && n < len(physical.exportHomes) {
						h := physical.exportHomes[n]
						dropBranchMask = safe && h.Register >= 0 && last.Op == pNarrow && last.Imm == 32 &&
							last.A == last.B && int(last.A) == h.Register && last.FlagRequest == 0
					}
				}
			}
		}
		if physical.stackBytes > frame {
			frame = physical.stackBytes
		}
		for reg, modified := range fragmentWritten {
			if modified {
				written[reg] = true
			}
		}
		if directBranch && program.DirectExports && (len(e.steps[id+1].predicateForms) != 0 ||
			!predicateFullyDecidedByFlags(e.steps[id+1].predicate, stepOps(step), physical.flags, target.Architecture())) {
			immediates.reserve(e.steps[id+1].predicate, physical.exportHomes, &written)
		}
		emitter.(*physicalEmitter).callAreaBytes = max(emitter.(*physicalEmitter).callAreaBytes, physical.callAreaBytes)
		fragmentInsns += physical.code.count()
		fragments[id] = fragmentBody(fragmentArena, &physical.code)
		if len(physical.barrierStubs) != 0 {
			if barrierStubs == nil {
				barrierStubs = make([][][]physicalInsn, len(e.steps))
			}
			barrierStubs[id] = physical.barrierStubs
			maxLogicalSlots = max(maxLogicalSlots, stubSpillSlots(physical.barrierStubs, target.RegisterBits()))
		}
		if fragmentMeasures != nil {
			measuredInsns += physical.code.count()
			fragmentMeasures[id] = carve(&measureArena, physical.code.count())
			for n := range physical.code.count() {
				fragmentMeasures[id] = append(fragmentMeasures[id], physical.fragmentMeasure(n))
			}
		}
		if dropBranchMask {
			fragments[id] = fragments[id][:len(fragments[id])-1]
			if fragmentMeasures != nil {
				fragmentMeasures[id] = fragmentMeasures[id][:len(fragmentMeasures[id])-1]
			}
		}
		maxLogicalSlots = max(maxLogicalSlots, locatedSpillSlots(fragments[id], target.RegisterBits()))
		for _, slot := range physical.exportSlots {
			if slot+1 > maxLogicalSlots {
				maxLogicalSlots = slot + 1
			}
		}
	}
	stream := emitter.(*physicalEmitter)
	if target.Architecture() == "386" && options.ABI == abi.Go {
		entry, err := entryLayout(target, argumentLocationWords(report.ArgumentLocations))
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		stream.goReturnOffset = entry.result.Words[0].StackOffset
	}
	if target.Architecture() == "386" && hasCall {
		frame = stream.frameBytes(maxLogicalSlots, true)
	}
	if options.Stack == abi.StackPlatform && maxLogicalSlots > 0 {
		frame = max(frame, stream.frameBytes(maxLogicalSlots, hasCall))
	}
	// Sizing plans each direct edge and keeps the plan for emission, at
	// 2*id+side.
	edgePlans := resetBufferTracked(&buffers.edgePlans, &buffers.history.edgePlans, 2*len(e.steps))
	edgeTempBase := maxLogicalSlots
	edgeTempSlots := 0
	// convertBinary32 converts binary32 values leaving an FP home for an
	// integer one; scratchHeld records an edge that does so over a source in
	// the edge scratch register, which then needs the edge scratch slot.
	convertBinary32 := binary32FloatHomesNotBits(target)
	scratchHeld := false
	if wideReturn {
		edgeTempSlots = 1
	}
	type directEdge struct {
		label ir.Label
		args  []int
	}
	for id, step := range e.steps {
		if onlineEdges != nil {
			break // Online's moves use its own slots
		}
		if id > 0 && (step.kind == stepTable || step.kind == stepJump || step.kind == stepBranch) {
			reserveWide := func(label ir.Label, args []int) {
				if !e.edgeHasWide(label) {
					return
				}
				entry := e.entry(label)
				words := 0
				for i, arg := range args {
					if target.RegisterBits() == 32 {
						slot := exportSlots[id-1][arg]
						if slot == entry.slots[i] || slot >= labelEnd {
							continue
						}
					}
					words += int(entry.words[i])
				}
				edgeTempSlots = max(edgeTempSlots, words)
			}
			reserveWide(step.label, step.args)
			if step.kind == stepBranch {
				reserveWide(step.other, step.otherArgs)
			}
			for _, label := range step.table {
				reserveWide(label, step.args)
			}
		}
		if id == 0 || exportHomes[id-1] == nil {
			continue
		}
		var edgeBuffer [2]directEdge
		edges := edgeBuffer[:0]
		switch step.kind {
		case stepJump:
			edges = append(edges, directEdge{step.label, step.args})
		case stepBranch:
			edges = append(edges, directEdge{step.label, step.args}, directEdge{step.other, step.otherArgs})
		default:
			continue
		}
		for side, edge := range edges {
			plan, err := planDirectEdge(edge.args, e.entry(edge.label), exportHomes[id-1], edgeAvailable, edgeScratch, convertBinary32)
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			edgePlans[2*id+side] = plannedEdge{plan: plan, ok: true}
			if plan.slots > edgeTempSlots {
				edgeTempSlots = plan.slots
			}
			scratchHeld = scratchHeld || plan.saveConversionScratch
		}
	}
	edgeScratchSlot := edgeTempBase + edgeTempSlots
	if onlineEdges == nil && e.needsEdgeScratchSave(target.RegisterBits(), options.Stack, scratchHeld, exportHomes) {
		edgeTempSlots++
	}
	// A 386 C float result passes through two frame words to x87 ST(0).
	x87Slot := edgeTempBase + edgeTempSlots
	edgeTempSlots += x87ResultSlots(target, options.Floats)
	if options.Harden {
		stream.hardenSlots = edgeTempBase + edgeTempSlots
		stream.hardenRegisters = hardenRegisters(target.Architecture())
		edgeTempSlots += len(stream.hardenRegisters)
		stream.hardenComparisons = true
		for _, r := range stream.hardenRegisters {
			written[r] = true
		}
	}
	if edgeTempSlots != 0 {
		limit := stream.spillSlotLimit()
		if edgeTempBase+edgeTempSlots > limit {
			return emissionArtifact{}, abi.EmissionReport{}, spillStorageLimitError(edgeTempBase+edgeTempSlots, e.reservedSlots, limit)
		}
		if required := stream.frameBytes(edgeTempBase+edgeTempSlots, hasCall); options.Stack == abi.StackPlatform && required > frame {
			frame = required
		}
	}
	if hasCall && target.Architecture() == "amd64" {
		// Every fragment shares one frame. Align the shared frame for calls,
		// including when another fragment has the largest spill area.
		frame = ((frame + 7) &^ 15) + 8
	}
	entrySaveBase := edgeTempBase + edgeTempSlots
	for r, preserve := range e.preserve {
		written[r] = written[r] || preserve
	}
	if e.asyncBlocks != nil {
		ssaAsyncClobbers(target, stream, &written)
	}
	planAllocatedPreservation(target, stream, &written)
	stream.planEntryPreservation(hasCall)
	resources, endSlots := stream.entryResourcePlan(entrySaveBase + len(stream.entrySaves) + len(stream.entryFloatSaves))
	if endSlots > stream.spillSlotLimit() {
		return emissionArtifact{}, abi.EmissionReport{}, spillStorageLimitError(endSlots, e.reservedSlots, stream.spillSlotLimit())
	}
	if endSlots > entrySaveBase {
		if required := stream.frameBytes(endSlots, hasCall); options.Stack == abi.StackPlatform && required > frame {
			frame = required
		}
	}
	if options.Stack == abi.StackNoUse && endSlots > 0 {
		report.WorkspaceBytes = max(report.WorkspaceBytes, endSlots*int(target.RegisterBits()/8))
		report.WorkspaceRegister = target.RegisterName(target.WorkspaceRegister())
		report.SpillStorage = abi.SpillWorkspace
	}
	if hasCall {
		report.CallStackBytes = stream.callBytes(true)
	}
	if options.Stack == abi.StackNoUse && (frame != 0 || report.CallStackBytes != 0) {
		return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("control flow requires a %d-byte platform stack frame: %w", frame+report.CallStackBytes, ErrStackRequired)
	}
	if frame+report.CallStackBytes > options.StackBytesAvailable {
		return emissionArtifact{}, abi.EmissionReport{}, stackBudgetError(frame+report.CallStackBytes, options.StackBytesAvailable)
	}
	var entryParams []uint8
	for _, step := range e.steps {
		if step.segment != nil && step.segment.arity > 0 {
			entryParams = entryParamBits(step.segment.ops)
		} else if step.fragment != nil && programParams(step.fragment) > 0 {
			entryParams = entryParamBits(step.fragment.Instructions)
		}
		if entryParams != nil {
			break
		}
	}
	split, err := newSplitPlan(options, target.Architecture(), entryParams)
	if err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	if split != nil {
		// The stack check at the entry, which the slow path jumps back to
		// (split_prologue.go).
		stream.append(split.check(frame))
	}
	if frame != 0 {
		stream.append(physicalInsn{Op: pFrameEnter, Imm: uint64(frame), CallAreaBytes: stream.callAreaBytes})
	}
	for i, reg := range stream.entrySaves {
		stream.append(physicalInsn{Op: pSpill, A: reg, Slot: entrySaveBase + i})
	}
	for i, reg := range stream.entryFloatSaves {
		stream.append(physicalInsn{Op: pSaveCFloat, A: reg, Slot: entrySaveBase + len(stream.entrySaves) + i})
	}
	for _, save := range resources {
		stream.append(physicalInsn{Op: save.Save, A: save.Register, Slot: save.Slot})
	}
	if options.Floats != 0 {
		moves, err := floatEntryMoves(target, options.Floats, entryParams)
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
		for _, move := range moves {
			stream.append(move)
			if !backend.IsVectorRegister(move.A) {
				written[move.A] = true
			}
		}
	}
	labels := resetBufferTracked(&buffers.positions, &buffers.history.positions, len(e.labels))
	bound := append(appendBufferTracked(&buffers.bound, &buffers.history.bound, len(e.labels)), e.labels...)
	defer func() { buffers.positions = labels; buffers.bound = bound }()
	newInternalLabel := func() ir.Label {
		label := ir.Label(len(labels))
		labels = append(labels, 0)
		bound = append(bound, false)
		return label
	}
	bindInternal := func(label ir.Label) {
		labels[label], bound[label] = stream.machineStream().PC(), true
		if options.Harden {
			stream.append(barrier)
		}
	}
	var splitEntry ir.Label
	if split != nil {
		splitEntry = newInternalLabel()
		labels[splitEntry], bound[splitEntry] = 0, true
	}
	var pendingStubs []pendingBarrierStub
	var allocationLabelEntries map[ir.Label]*allocationSnapshot
	if allocationCheckEnabled {
		allocationLabelEntries = make(map[ir.Label]*allocationSnapshot)
		var pending []ir.Label
		for id, step := range e.steps {
			if step.kind == stepLabel {
				pending = append(pending, step.label)
			}
			if step.kind == stepBuilder {
				if snapshot := allocationFragments[id].allocationSnapshot(); snapshot != nil {
					for _, label := range pending {
						allocationLabelEntries[label] = snapshot
					}
					pending = nil
				}
			}
		}
	}
	var currentAllocationSnapshot *allocationSnapshot
	currentSlots := map[int]int(nil)
	currentHomes := map[int]exportLocation(nil)
	currentPairs := map[int][2]physReg(nil)
	currentResult := -1
	currentResultRegister := target.ResultRegister()
	currentFlags := flagState{}
	currentOps := []instruction(nil)
	var floatBranchCondition ir.BranchCondition
	floatBranchValid := false
	floatBranchDiscard := false
	var floatTreeNode *ir.PredicateExpr
	var floatTreeCompare physicalInsn
	var floatTreeCondition ir.BranchCondition
	var floatPair floatPairBranch
	// emitEdgeArgs emits the moves of an edge to label passing ids; planned,
	// when not nil, is the edge's plan from sizing.
	emitEdgeArgs := func(label ir.Label, ids []int, planned *plannedEdge) error {
		if len(ids) == 0 {
			return nil
		}
		if label < 0 || int(label) >= len(e.blockOf) || len(ids) != len(e.entry(label).slots) {
			return ErrInvalidFunction
		}
		entry := e.entry(label)
		if currentHomes != nil {
			var plan edgeTransferPlan
			var err error
			if planned != nil && planned.ok {
				plan = planned.plan
			} else {
				plan, err = planDirectEdge(ids, entry, currentHomes, edgeAvailable, edgeScratch, convertBinary32)
			}
			if err != nil || plan.slots > edgeTempSlots {
				return fmt.Errorf("edge to label %d needs %d temporary slots (available %d; transfer error %v): %w", label, plan.slots, edgeTempSlots, err, ErrBackendLimit)
			}
			return e.emitDirectEdge(stream, target, label, ids, currentHomes, plan, edgeRegisters, edgeTempBase, edgeScratchSlot, &written)
		}
		reg := edgeScratch
		// A borrowed GPR can already hold a completed label destination.
		scratchLive := false
		withScratch := func(f func()) {
			if scratchLive {
				emitHomeSpill(stream, reg, edgeScratchSlot)
			}
			f()
			if scratchLive {
				emitHomeReload(stream, reg, edgeScratchSlot)
			}
		}
		if e.edgeHasWide(label) {
			// Fresh 386 exports lie beyond all label destinations. Only
			// forwarded slots that change position need a snapshot before
			// the first destination write, including cycles and fan-out.
			stage := func(slot int) bool { return target.RegisterBits() != 32 || slot < labelEnd }
			offset := 0
			for i, id := range ids {
				slot, ok := currentSlots[id]
				if !ok {
					return ErrInvalidFunction
				}
				if slot == entry.slots[i] || !stage(slot) {
					continue
				}
				for word := range int(entry.words[i]) {
					emitHomeReload(stream, reg, slot+word)
					emitHomeSpill(stream, reg, edgeTempBase+offset+word)
				}
				offset += int(entry.words[i])
				written[reg] = true
			}
			offset = 0
			for i, id := range ids {
				slot := currentSlots[id]
				if slot == entry.slots[i] {
					continue
				}
				if stage(slot) {
					slot = edgeTempBase + offset
					offset += int(entry.words[i])
				}
				if dest := entry.registers[i]; dest >= 0 {
					r := physReg(dest)
					if backend.IsVectorRegister(r) {
						emitHomeReload(stream, r, slot, e.labelWidth(label, i))
					} else {
						emitHomeReload(stream, r, slot)
						scratchLive = scratchLive || r == reg
					}
					written[r] = true
					continue
				}
				withScratch(func() {
					for word := range int(entry.words[i]) {
						emitHomeReload(stream, reg, slot+word)
						emitHomeSpill(stream, reg, entry.slots[i]+word)
					}
				})
				written[reg] = true
			}
			return nil
		}
		for i, id := range ids {
			slot, ok := currentSlots[id]
			if !ok {
				return ErrInvalidFunction
			}
			if destination := entry.registers[i]; destination >= 0 {
				if target.Architecture() == "386" && backend.IsVectorRegister(physReg(destination)) {
					emitHomeReload(stream, physReg(destination), slot, e.labelWidth(label, i))
				} else if backend.IsVectorRegister(physReg(destination)) {
					withScratch(func() {
						emitHomeReload(stream, reg, slot)
						emitHomeMove(stream, e.labelWidth(label, i), physReg(destination), reg)
					})
				} else {
					emitHomeReload(stream, physReg(destination), slot)
				}
				written[physReg(destination)] = true
				scratchLive = scratchLive || physReg(destination) == reg
			} else {
				withScratch(func() {
					emitHomeReload(stream, reg, slot)
					emitHomeSpill(stream, reg, entry.slots[i])
				})
				written[reg] = true
			}
		}
		return nil
	}
	var currentPredicateForms map[*ir.PredicateExpr]ssaPredicateForm
	emitComparison := func(node *ir.PredicateExpr, yes, no, fallthroughLabel ir.Label) error {
		switch node.Kind {
		case ir.PredicateCompare:
			// The hardening clamp consumes the bounds comparison's flags.
			// Addition carry facts can prove the branch with the opposite ARM
			// carry polarity; keep an explicit comparison in hardened blocks.
			if node == floatTreeNode {
				stream.append(floatTreeCompare)
				currentFlags = flagState{}
			}
			pairIndex := -1
			for i, candidate := range floatPair.nodes {
				if candidate != nil && node == candidate {
					pairIndex = i
					break
				}
			}
			if pairIndex >= 0 {
				if pairIndex == 1 {
					for n := range floatPair.setup {
						stream.append(floatPair.setup[n].ins)
					}
				}
				stream.append(floatPair.comparisons[pairIndex])
				currentFlags = flagState{}
			}
			form := currentPredicateForms[node]
			width := target.RegisterBits()
			if form.width != 0 {
				width = form.width
			}
			if form.bit != 0 {
				reg := currentResultRegister
				switch {
				case currentHomes != nil:
					home, ok := currentHomes[node.Value]
					if !ok || home.Register < 0 || backend.IsVectorRegister(physReg(home.Register)) {
						return ErrInvalidFunction
					}
					reg = physReg(home.Register)
				case node.Value != currentResult:
					slot, ok := currentSlots[node.Value]
					if !ok {
						return ErrInvalidFunction
					}
					reg = target.ResultRegister()
					stream.append(physicalInsn{Op: pReload, A: reg, Slot: slot})
					written[reg] = true
				}
				if yes == fallthroughLabel {
					stream.append(physicalInsn{Op: pBranchBit, A: reg, Bits: width, Disp: uint64(form.bit - 1), Condition: node.Condition ^ 1, Imm: uint64(no), Long: true})
				} else {
					stream.append(physicalInsn{Op: pBranchBit, A: reg, Bits: width, Disp: uint64(form.bit - 1), Condition: node.Condition, Imm: uint64(yes), Long: true})
					if no != fallthroughLabel {
						stream.append(physicalInsn{Op: pJump, Imm: uint64(no)})
					}
				}
				return nil
			}
			plan := flagBranchPlan{}
			if form.width == 0 {
				plan = flagPlanForPredicate(node, currentOps, currentFlags, target.Architecture())
			}
			if pairIndex >= 0 {
				plan = flagBranchPlan{yes: []ir.BranchCondition{floatPair.conditions[pairIndex]}, valid: true}
				floatPair.nodes[pairIndex] = nil
			}
			if node == floatTreeNode {
				plan = flagBranchPlan{yes: []ir.BranchCondition{floatTreeCondition}, valid: true}
				floatTreeNode = nil
			}
			if floatBranchValid {
				plan = flagBranchPlan{yes: []ir.BranchCondition{floatBranchCondition}, valid: true}
				floatBranchValid = false
			}
			if plan.valid && !options.Harden {
				// Prefer a single conditional edge when the other destination
				// is already the physical fallthrough (also for Not predicates).
				if len(plan.yes) == 1 && len(plan.no) == 0 && yes == fallthroughLabel {
					stream.append(physicalInsn{Op: pJumpIf, Condition: plan.yes[0] ^ 1, Imm: uint64(no)})
					return nil
				}
				if len(plan.no) == 1 && len(plan.yes) == 0 && no == fallthroughLabel {
					stream.append(physicalInsn{Op: pJumpIf, Condition: plan.no[0] ^ 1, Imm: uint64(yes)})
					return nil
				}
				for _, condition := range plan.yes {
					stream.append(physicalInsn{Op: pJumpIf, Condition: condition, Imm: uint64(yes)})
				}
				for _, condition := range plan.no {
					stream.append(physicalInsn{Op: pJumpIf, Condition: condition, Imm: uint64(no)})
				}
				final := no
				if len(plan.no) != 0 {
					final = yes
				}
				if final != fallthroughLabel {
					stream.append(physicalInsn{Op: pJump, Imm: uint64(final)})
				}
				return nil
			}
			if _, ok := currentPairs[node.Value]; ok {
				// The pair comparison changes CPU flags on each short-circuit path.
				currentFlags = flagState{}
				return emitPairedRegisters(stream, node, currentPairs, yes, no, fallthroughLabel)
			}
			if target.RegisterBits() == 32 && instructionBits(currentOps[node.Value]) == 64 {
				currentFlags = flagState{}
				return emitPairedPredicate(stream, node, currentSlots, edgeScratchSlot, yes, no, fallthroughLabel, &written)
			}
			if !node.WithValue && node.Immediate == 0 &&
				(node.Condition == ir.BranchEqual || node.Condition == ir.BranchNotEqual) &&
				node.Value >= 0 && node.Value < len(currentOps) && currentHomes != nil {
				if home, ok := currentHomes[node.Value]; ok && home.Register >= 0 && !backend.IsVectorRegister(physReg(home.Register)) {
					width := instructionBits(currentOps[node.Value])
					if form.width != 0 {
						width = form.width
					}
					reg := physReg(home.Register)
					switch target.Architecture() {
					case "amd64":
						if width == 64 && reg == 1 {
							branchTo, other := yes, no
							if node.Condition == ir.BranchNotEqual {
								branchTo, other = no, yes
							}
							stream.append(physicalInsn{Op: pBranchZero, A: reg, Bits: 64, Condition: ir.BranchEqual, Imm: uint64(branchTo), Long: true})
							if other != fallthroughLabel {
								stream.append(physicalInsn{Op: pJump, Imm: uint64(other)})
							}
							return nil
						}
					case "arm64":
						if width == 32 || width == 64 {
							branch := physicalInsn{Op: pBranchZero, A: reg, Bits: width, Condition: node.Condition, Imm: uint64(yes), Long: true}
							operation := currentOps[node.Value]
							if operation.Op == opAnd {
								constant := -1
								for _, operand := range []int{operation.A, operation.B} {
									if operand >= 0 && operand < len(currentOps) && currentOps[operand].Op == opConst && currentOps[operand].Symbol == "" {
										constant = operand
										break
									}
								}
								if constant >= 0 {
									mask := currentOps[constant].Imm
									if width == 32 {
										mask &= 0xffffffff
									}
									if bits.OnesCount64(mask) == 1 {
										branch.Op, branch.Disp = pBranchBit, uint64(bits.TrailingZeros64(mask))
									}
								}
							}
							stream.append(branch)
							if no != fallthroughLabel {
								stream.append(physicalInsn{Op: pJump, Imm: uint64(no)})
							}
							return nil
						}
					}
				}
			}
			// A compare overwrites CR0 but preserves XER on PPC. Other
			// targets overwrite their arithmetic carry along with sign/zero.
			if target.Architecture() == "ppc64le" {
				currentFlags.Sign, currentFlags.Zero = machine.FlagFact{}, machine.FlagFact{}
			} else {
				currentFlags = flagState{}
			}
			if currentHomes != nil {
				// Integer comparisons read only general-purpose registers;
				// predicateCanUseRegisterHomes keeps FP homes off this path.
				left, ok := currentHomes[node.Value]
				if !ok || left.Register < 0 || backend.IsVectorRegister(physReg(left.Register)) {
					return ErrInvalidFunction
				}
				if node.WithValue {
					right, ok := currentHomes[node.Other]
					if !ok || right.Register < 0 || backend.IsVectorRegister(physReg(right.Register)) {
						return ErrInvalidFunction
					}
					stream.append(physicalInsn{Op: pCompareRegister, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: physReg(left.Register), B: physReg(right.Register)})
				} else {
					if immediates.direct(node.Condition, node.Immediate) {
						stream.append(physicalInsn{Op: pCompareImmediate, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: physReg(left.Register), Imm: uint64(node.Immediate)})
					} else {
						right, ok := immediates.register(func(r physReg) bool {
							for _, h := range currentHomes {
								if h.Register == int(r) {
									return true
								}
							}
							return false
						})
						if !ok {
							return fmt.Errorf("%s predicate cannot compare immediate %d in its register home: %w", target.Architecture(), node.Immediate, ErrBackendLimit)
						}
						stream.append(physicalInsn{Op: pConst, A: right, Imm: uint64(node.Immediate)})
						written[right] = true
						stream.append(physicalInsn{Op: pCompareRegister, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: physReg(left.Register), B: right})
					}
				}
				stream.append(physicalInsn{Op: pJumpIf, Condition: node.Condition, Imm: uint64(yes)})
				if no != fallthroughLabel {
					stream.append(physicalInsn{Op: pJump, Imm: uint64(no)})
				}
				return nil
			}
			left := currentResultRegister
			if slot, ok := currentSlots[node.Value]; ok {
				left = target.ResultRegister()
				stream.append(physicalInsn{Op: pReload, A: left, Slot: slot})
				written[left] = true
			} else if node.Value != currentResult {
				return ErrInvalidFunction
			}
			// A newly encodable ARM64 shifted immediate needs no borrowed
			// register on the slot/home fallback path.
			if !node.WithValue && !options.Harden && (node.Immediate < -4095 || node.Immediate > 4095) && arm64ShiftedCompare(target.Architecture(), node.Immediate) {
				stream.append(physicalInsn{Op: pCompareImmediate, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: left, Imm: uint64(node.Immediate)})
				stream.append(physicalInsn{Op: pJumpIf, Condition: node.Condition, Imm: uint64(yes)})
				if no != fallthroughLabel {
					stream.append(physicalInsn{Op: pJump, Imm: uint64(no)})
				}
				return nil
			}
			right := edgeScratch
			if right == left {
				for _, r := range edgeRegisters {
					if r != left {
						right = r
						break
					}
				}
			}
			borrowed := false
			if right == left {
				var availableScanBuffer [64]physReg
				for _, candidate := range target.Registers().AppendTo(availableScanBuffer[:0]) {
					if candidate != left && candidate != target.WorkspaceRegister() {
						right, borrowed = candidate, true
						break
					}
				}
				if right == left {
					return fmt.Errorf("predicate needs a second non-workspace register: %w", ErrBackendLimit)
				}
			}
			if borrowed {
				emitHomeSpill(stream, right, edgeScratchSlot)
			}
			if node.WithValue {
				if slot, ok := currentSlots[node.Other]; ok {
					stream.append(physicalInsn{Op: pReload, A: right, Slot: slot})
					written[right] = true
				} else if node.Other == currentResult {
					right = left
				} else {
					return ErrInvalidFunction
				}
				stream.append(physicalInsn{Op: pCompareRegister, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: left, B: right})
			} else if node.Immediate >= -4095 && node.Immediate <= 4095 {
				stream.append(physicalInsn{Op: pCompareImmediate, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: left, Imm: uint64(node.Immediate)})
			} else {
				stream.append(physicalInsn{Op: pConst, A: right, Imm: uint64(node.Immediate)})
				written[right] = true
				stream.append(physicalInsn{Op: pCompareRegister, Bits: width, Comparison: machine.ComparisonFor(node.Condition), A: left, B: right})
			}
			if borrowed {
				emitHomeReload(stream, right, edgeScratchSlot)
			}
			stream.append(physicalInsn{Op: pJumpIf, Condition: node.Condition, Imm: uint64(yes)})
			if no != fallthroughLabel {
				stream.append(physicalInsn{Op: pJump, Imm: uint64(no)})
			}
			return nil
		default:
			return ErrInvalidFunction
		}
	}
	// Keep the recursive short-circuit order explicitly: emit left, bind its
	// continuation, then emit right. Flags evolve in the same emission order.
	emitPredicate := func(root *ir.PredicateExpr, yes, no, fallthroughLabel ir.Label) error {
		if root == nil {
			return ErrInvalidFunction
		}
		type task struct {
			node                      *ir.PredicateExpr
			yes, no, fallthroughLabel ir.Label
			bind                      bool
		}
		work := []task{{node: root, yes: yes, no: no, fallthroughLabel: fallthroughLabel}}
		for len(work) != 0 {
			f := work[len(work)-1]
			work = work[:len(work)-1]
			if f.bind {
				bindInternal(f.yes)
				continue
			}
			if f.node == nil {
				return ErrInvalidFunction
			}
			node := f.node
			switch node.Kind {
			case ir.PredicateAnd, ir.PredicateOr:
				middle := newInternalLabel()
				leftYes, leftNo := middle, f.no
				if node.Kind == ir.PredicateOr {
					leftYes, leftNo = f.yes, middle
				}
				work = append(work, task{node: node.Right, yes: f.yes, no: f.no, fallthroughLabel: f.fallthroughLabel}, task{yes: middle, bind: true}, task{node: node.Left, yes: leftYes, no: leftNo, fallthroughLabel: middle})
			case ir.PredicateNot:
				work = append(work, task{node: node.Left, yes: f.no, no: f.yes, fallthroughLabel: f.fallthroughLabel})
			case ir.PredicateCompare:
				if err := emitComparison(node, f.yes, f.no, f.fallthroughLabel); err != nil {
					return err
				}
			default:
				return ErrInvalidFunction
			}
		}
		return nil
	}
	var currentLoopHomes *loopConstantHomes
	edgeLoopHomes := func(label ir.Label) *loopConstantHomes {
		if loop := e.loopHomesOf(label); loop != currentLoopHomes {
			return loop
		}
		return nil
	}
	// An edge to label establishes the entry record of label's block (see
	// blockEntry): the argument moves, then the constant homes the block
	// needs. Every edge goes through beginEdge, its code and finishEdge,
	// also an edge that needs no code, so that the checker sees every edge:
	// beginEdge comes before any code on the edge's path, such as a
	// branch's predicate, and finishEdge after the edge's own code.
	type edgeInFlight struct {
		label ir.Label
		start int
		check *allocationEdgeChecker
	}
	beginEdge := func(label ir.Label, args []int) (edgeInFlight, error) {
		edge := edgeInFlight{label: label}
		if !allocationCheckEnabled || onlineEdges != nil {
			return edge, nil
		}
		edge.start = len(stream.machineStream().Instructions())
		if label < 0 || int(label) >= len(e.blockOf) || len(args) != len(e.entry(label).slots) {
			return edge, nil // emitEdgeArgs rejects it
		}
		entry := e.entry(label)
		edge.check = newAllocationEdgeCheckerFromSnapshot(target, stream, args, currentHomes, currentSlots, entry.registers, entry.slots, entry.words, currentAllocationSnapshot)
		edge.check.checkEntry(allocationLabelEntries[label])
		return edge, nil
	}
	// skipEdge passes over code emitted since beginEdge that the edge's
	// path does not run.
	skipEdge := func(edge *edgeInFlight) {
		if allocationCheckEnabled {
			edge.check.skip()
			edge.start = len(stream.machineStream().Instructions())
		}
	}
	finishEdge := func(edge edgeInFlight) error {
		if !allocationCheckEnabled || onlineEdges != nil {
			return nil
		}
		if edge.check != nil {
			if err := edge.check.end(); err != nil {
				return err
			}
		}
		if e.hasLoopHomes {
			return checkLoopConstantEdge(target, stream, currentLoopHomes, e.loopHomesOf(edge.label), edge.start)
		}
		return nil
	}
	// edgeCode emits the code of side 0 (to label) or 1 (to other) of the
	// edges of step id.
	edgeCode := func(id, side int) error {
		if onlineEdges != nil {
			for _, ins := range onlineEdges[id][side] {
				stream.append(ins)
			}
			return nil
		}
		label, args := e.steps[id].label, e.steps[id].args
		if side == 1 {
			label, args = e.steps[id].other, e.steps[id].otherArgs
		}
		if err := emitEdgeArgs(label, args, &edgePlans[2*id+side]); err != nil {
			return err
		}
		edgeLoopHomes(label).write(stream, target)
		return nil
	}
	// establishEdge emits an edge with no code before it on its path.
	establishEdge := func(label ir.Label, args []int) error {
		edge, err := beginEdge(label, args)
		if err != nil {
			return err
		}
		if err := emitEdgeArgs(label, args, nil); err != nil {
			return err
		}
		edgeLoopHomes(label).write(stream, target)
		return finishEdge(edge)
	}
	entryStart := 0
	if allocationCheckEnabled {
		entryStart = len(stream.machineStream().Instructions())
	}
	e.entryLoop().write(stream, target)
	if allocationCheckEnabled {
		if err := checkLoopConstantEdge(target, stream, nil, e.entryLoop(), entryStart); err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
	}
	for id, step := range e.steps {
		switch step.kind {
		case stepLabel:
			labels[step.label] = stream.machineStream().PC()
			if options.Harden {
				stream.append(barrier)
			}
		case stepBuilder:
			if step.segment != nil {
				currentLoopHomes = step.segment.loopHomes
				currentOps = step.segment.ops
			} else {
				currentOps = step.fragment.Instructions
			}
			if allocationCheckEnabled {
				currentAllocationSnapshot = allocationFragments[id].allocationSnapshot()
			}
			currentSlots, currentResult = exportSlots[id], results[id]
			currentHomes = exportHomes[id]
			currentPairs = nil
			if onlinePairs != nil {
				currentPairs = onlinePairs[id]
			}
			currentResultRegister, currentFlags = resultRegisters[id], flagReports[id]
			fragment := fragments[id]
			floatBranchValid = false
			floatTreeNode = nil
			floatPair = floatPairBranch{}
			if !options.Harden && onlineEdges == nil && id+1 < len(e.steps) && e.steps[id+1].kind == stepBranch {
				floatBranchCondition, floatBranchDiscard, floatBranchValid = terminalFloatBranch(target.Architecture(), currentOps, currentResult, currentResultRegister, fragment, e.steps[id+1])
				if !floatBranchValid {
					var ok bool
					floatPair, ok = selectFloatPair(target.Architecture(), currentOps, currentHomes, fragment, e.steps[id+1], e.homePlan)
					if ok {
						fragment = fragment[:floatPair.cut]
						currentFlags = flagState{}
					} else {
						floatPair = floatPairBranch{}
						floatTreeNode, floatTreeCondition, ok = trailingTreeFloatBranch(target.Architecture(), currentOps, currentResult, currentHomes, fragment, e.steps[id+1])
						if ok {
							floatTreeCompare = fragment[len(fragment)-1].ins
							if target.Architecture() == "arm64" {
								floatTreeCompare.A = 31
							}
							fragment = fragment[:len(fragment)-1]
							currentFlags = flagState{}
						}
					}
				}
			}
			if id+1 < len(e.steps) && e.steps[id+1].tail {
				fragment = fragment[:tailCallCut(fragment)]
			}
			if allocationCheckEnabled {
				count := 0
				for n := range fragment {
					if allocationCallOp(fragment[n].ins) {
						count++
					}
				}
				calls := allocationFragments[id].allocationCalls()
				if len(calls) < count {
					return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("allocation checker: missing call-summary witnesses in fragment %d", id)
				}
				allocationFinalCalls = append(allocationFinalCalls, calls[:count]...)
			}
			for n := range fragment {
				ins := fragment[n].ins
				if (ins.Op == pBranchZero || ins.Op == pJumpIf) && ins.Imm >= storePointerStubBase {
					// An OpStorePointer's branch to its slow path, which
					// returns to the store after it (store_pointer.go).
					k := int(ins.Imm - storePointerStubBase)
					if barrierStubs == nil || k >= len(barrierStubs[id]) {
						return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
					}
					stub, join := newInternalLabel(), newInternalLabel()
					ins.Imm = uint64(stub)
					stream.append(ins)
					bindInternal(join)
					pendingStubs = append(pendingStubs, pendingBarrierStub{stub: stub, join: join, code: barrierStubs[id][k]})
					continue
				}
				if floatBranchValid && floatBranchDiscard && n == len(fragment)-1 {
					ins.A = 31 // WZR discards CSET, retaining FCMP's NZCV.
					stream.append(ins)
					continue
				}
				if fragmentMeasures != nil {
					stream.appendMeasured(ins, fragmentMeasures[id][n])
				} else {
					stream.append(ins)
				}
			}
		case stepJump:
			edge, err := beginEdge(step.label, step.args)
			if err == nil {
				err = edgeCode(id, 0)
			}
			if err == nil {
				err = finishEdge(edge)
			}
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			stream.append(physicalInsn{Op: pJump, Imm: uint64(step.label)})
		case stepBranch:
			currentPredicateForms = step.predicateForms
			if onlinePredicates != nil && onlinePredicates[id] != nil {
				step.predicate = onlinePredicates[id]
			}
			moves := len(step.args)+len(step.otherArgs) != 0 || edgeLoopHomes(step.label) != nil || edgeLoopHomes(step.other) != nil
			if onlineEdges != nil {
				// A clamp runs on the success edge's own path.
				moves = len(onlineEdges[id][0])+len(onlineEdges[id][1]) != 0 || onlineClamps != nil && onlineClamps[id] >= 0
			}
			yes, err := beginEdge(step.label, step.args)
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			no, err := beginEdge(step.other, step.otherArgs)
			if err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			if moves {
				yesEdge, noEdge := newInternalLabel(), newInternalLabel()
				if err := emitPredicate(step.predicate, yesEdge, noEdge, -1); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				// Both sides run the predicate; only this one the code
				// after yesEdge.
				if err := no.check.catchUp(); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				bindInternal(yesEdge)
				clamp := options.Harden && step.predicate != nil && step.predicate.Kind == ir.PredicateCompare && step.predicate.Condition == ir.BranchBelow && len(step.args) >= 2 && step.args[1] == step.predicate.Value
				if onlineEdges != nil {
					// Online's edge passes a copy of the index, in a register.
					clamp = onlineClamps != nil && onlineClamps[id] >= 0
				}
				if clamp {
					index := e.steps[id].predicate.Value
					home := exportLocation{Register: -1}
					slot := -1
					if onlineEdges != nil {
						home = exportLocation{Register: onlineClamps[id], Slot: -1}
					} else if currentHomes != nil {
						home = currentHomes[index]
						slot = home.Slot
					} else if at, ok := currentSlots[index]; ok {
						slot = at
					}
					if err := clampIndex(stream, target.Architecture(), instructionBits(currentOps[index]), home, slot); err != nil {
						return emissionArtifact{}, abi.EmissionReport{}, err
					}
					if home.Register >= 0 {
						written[physReg(home.Register)] = true // the clamp writes the index in place
					}
					// The edge passes the clamped index, which its
					// checks take as the argument.
					skipEdge(&yes)
				}
				if err := edgeCode(id, 0); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				if err := finishEdge(yes); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				stream.append(physicalInsn{Op: pJump, Imm: uint64(step.label)})
				skipEdge(&no)
				bindInternal(noEdge)
				if err := edgeCode(id, 1); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				if err := finishEdge(no); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
				stream.append(physicalInsn{Op: pJump, Imm: uint64(step.other)})
				break
			}
			fallthroughLabel := ir.Label(-1)
			for next := id + 1; next < len(e.steps) && e.steps[next].kind == stepLabel; next++ {
				if e.steps[next].label == step.other {
					fallthroughLabel = step.other
				}
			}
			if step.predicate != nil {
				if err := emitPredicate(step.predicate, step.label, step.other, fallthroughLabel); err != nil {
					return emissionArtifact{}, abi.EmissionReport{}, err
				}
			} else {
				stream.append(physicalInsn{Op: pCompareImmediate, Bits: target.RegisterBits(), Comparison: machine.ComparisonFor(step.condition), A: target.ResultRegister(), Imm: uint64(step.comparison)})
				stream.append(physicalInsn{Op: pJumpIf, Condition: step.condition, Imm: uint64(step.label)})
				if step.other != fallthroughLabel {
					stream.append(physicalInsn{Op: pJump, Imm: uint64(step.other)})
				}
			}
			// Neither edge needs code; both run the predicate.
			if err := finishEdge(yes); err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
			if err := finishEdge(no); err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
		case stepTable:
			if err := emitJumpTable(stream, target, step, currentSlots, currentResult, currentResultRegister, edgeRegisters, edgeScratch, &written, newInternalLabel, bindInternal, establishEdge); err != nil {
				return emissionArtifact{}, abi.EmissionReport{}, err
			}
		case stepExit:
			if step.tail {
				previous := e.steps[id-1].segment
				emitTailCallExit(stream, resources, entrySaveBase, frame, tailCallWords(target.Architecture(), previous.ops, previous.result), tailCallSymbol(stream, previous.ops, previous.result), target)
				break
			}
			if step.void {
				// No value to return: no result moves, except on eBPF,
				// whose verifier rejects an exit that leaves R0 unset.
				if target.Architecture() == "ebpf" {
					stream.append(physicalInsn{Op: pConst, A: target.ResultRegister(), Imm: 0})
					written[target.ResultRegister()] = true
				}
			} else if wideReturn {
				if id == 0 || resultWordCounts[id-1] != 2 {
					return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
				}
				low, high := resultWords[id-1][0], resultWords[id-1][1]
				pair, _ := target.Integer128Result()
				abiLow, abiHigh := pair[0], pair[1]
				if low == abiHigh && high == abiLow {
					stream.append(physicalInsn{Op: pSpill, A: low, Slot: edgeTempBase})
					stream.append(physicalInsn{Op: pMove, A: abiHigh, B: high})
					stream.append(physicalInsn{Op: pReload, A: abiLow, Slot: edgeTempBase})
				} else if high == abiLow {
					stream.append(physicalInsn{Op: pMove, A: abiHigh, B: high})
					if low != abiLow {
						stream.append(physicalInsn{Op: pMove, A: abiLow, B: low})
					}
				} else {
					if low != abiLow {
						stream.append(physicalInsn{Op: pMove, A: abiLow, B: low})
					}
					if high != abiHigh {
						stream.append(physicalInsn{Op: pMove, A: abiHigh, B: high})
					}
				}
				written[abiLow], written[abiHigh] = true, true
			} else if target.Architecture() == "386" {
				if id > 0 && resultWordCounts[id-1] == 2 {
					low, high := resultWords[id-1][0], resultWords[id-1][1]
					if low == 2 && high == 0 {
						stream.append(physicalInsn{Op: pMove, A: target.ScratchRegister(), B: low})
						stream.append(physicalInsn{Op: pMove, A: 2, B: high})
						stream.append(physicalInsn{Op: pMove, A: 0, B: target.ScratchRegister()})
						written[target.ScratchRegister()] = true
					} else if low == 2 {
						stream.append(physicalInsn{Op: pMove, A: 0, B: low})
						if high != 2 {
							stream.append(physicalInsn{Op: pMove, A: 2, B: high})
						}
					} else {
						if high != 2 {
							stream.append(physicalInsn{Op: pMove, A: 2, B: high})
						}
						if low != 0 {
							stream.append(physicalInsn{Op: pMove, A: 0, B: low})
						}
					}
					written[0], written[2] = true, true
				} else {
					stream.append(physicalInsn{Op: pConst, A: 2, Imm: 0})
				}
				written[2] = true
			}
			if !wideReturn && !step.void {
				for _, move := range entryResultMoves(target, options, x87Slot) {
					stream.append(move)
				}
				// Result words 1 and up, from their slots (ssa_results.go).
				for _, load := range resultLoads {
					stream.append(load)
					written[load.A] = true
				}
			}
			for i := len(resources) - 1; i >= 0; i-- {
				save := resources[i]
				stream.append(physicalInsn{Op: save.Restore, A: save.Register, Slot: save.Slot})
			}
			for i := len(stream.entryFloatSaves) - 1; i >= 0; i-- {
				stream.append(physicalInsn{Op: pRestoreCFloat, A: stream.entryFloatSaves[i], Slot: entrySaveBase + len(stream.entrySaves) + i})
			}
			for i := len(stream.entrySaves) - 1; i >= 0; i-- {
				stream.append(physicalInsn{Op: pReload, A: stream.entrySaves[i], Slot: entrySaveBase + i})
			}
			if frame != 0 {
				stream.append(physicalInsn{Op: pFrameLeave, Imm: uint64(frame)})
			}
			if stream.goReturnOffset != 0 {
				stream.append(physicalInsn{Op: pStoreOffset, A: 4, B: 0, Disp: uint64(stream.goReturnOffset)})
				stream.append(physicalInsn{Op: pStoreOffset, A: 4, B: 2, Disp: uint64(stream.goReturnOffset + 4)})
			}
			stream.append(physicalInsn{Op: pReturn})
		}
	}
	// The OpStorePointer slow paths follow the last return, each ending
	// with a jump back to its store.
	// The first label after the body, for async-safe ranges.
	outOfLine := ir.Label(-1)
	for _, p := range pendingStubs {
		if outOfLine < 0 {
			outOfLine = p.stub
		}
		bindInternal(p.stub)
		for _, ins := range p.code {
			stream.append(ins)
		}
		stream.append(physicalInsn{Op: pJump, Imm: uint64(p.join)})
	}
	var layoutErr error
	labels, layoutErr = compactControlStream(stream, labels, bound)
	if layoutErr != nil {
		return emissionArtifact{}, abi.EmissionReport{}, layoutErr
	}
	// asyncPreempt returns through CTR: a ppc64le function with async-safe
	// blocks keeps its loops' compares (async_safe_vmx.go).
	if fuser, ok := target.(machine.LoopFuser); ok && options.PreferCompactLoops && !(options.asyncSafe && target.Architecture() == "ppc64le") {
		labels, bound, layoutErr = fuser.FuseLoops(stream.machineStream(), labels, bound)
		if layoutErr != nil {
			return emissionArtifact{}, abi.EmissionReport{}, layoutErr
		}
	}
	if elider, ok := target.(machine.FlagElider); ok && !options.keepFlagWrites() {
		labels, layoutErr = elider.ElideDeadFlags(stream.machineStream(), labels, bound)
		if layoutErr != nil {
			return emissionArtifact{}, abi.EmissionReport{}, layoutErr
		}
	}
	if stream.hardenErr != nil {
		return emissionArtifact{}, abi.EmissionReport{}, fmt.Errorf("hardening randomness: %w", stream.hardenErr)
	}
	var loopPads map[*byte]bool
	if options.LoopAlignment != 0 {
		// A write-barrier slow path jumps back to its store: not a loop.
		var cold []bool
		if len(pendingStubs) != 0 {
			cold = make([]bool, len(labels))
			for _, p := range pendingStubs {
				cold[p.join] = true
			}
		}
		loopPads, layoutErr = reserveLoopPadding(stream.machineStream(), labels, bound, cold, target.Architecture(), int(options.LoopAlignment))
		if layoutErr != nil {
			return emissionArtifact{}, abi.EmissionReport{}, layoutErr
		}
	}
	labels, layoutErr = relaxControlLayoutPadding(stream.machineStream(), labels, bound, target, len(loopPads) != 0)
	if layoutErr != nil {
		return emissionArtifact{}, abi.EmissionReport{}, layoutErr
	}
	if len(loopPads) != 0 {
		labels, layoutErr = trimLoopPadding(stream.machineStream(), labels, bound, loopPads, target.Architecture(), int(options.LoopAlignment))
		if layoutErr != nil {
			return emissionArtifact{}, abi.EmissionReport{}, layoutErr
		}
	}
	if split != nil {
		// The split prologue's slow path goes last, after the layout
		// passes: only the stack check reaches it, through a branch target
		// they do not follow (resolveSplit sets it).
		// No speculation barrier: only the stack check reaches it.
		slow := newInternalLabel()
		labels[slow], bound[slow] = stream.machineStream().PC(), true
		if outOfLine < 0 {
			outOfLine = slow
		}
		for _, ins := range split.slowPath(nil) {
			stream.append(ins)
		}
		stream.append(physicalInsn{Op: pJump, Imm: uint64(splitEntry)})
	}
	resolved, err := machine.ResolveBranches(stream.machineStream(), labels, bound, target.BranchFits)
	if err != nil {
		if errors.Is(err, machine.ErrBranchOutOfRange) {
			return emissionArtifact{}, abi.EmissionReport{}, &LimitError{Kind: LimitBranchRange, Arch: target.Architecture(), Detail: "resolving control branches"}
		}
		return emissionArtifact{}, abi.EmissionReport{}, ErrInvalidFunction
	}
	// The program is the lowering's owned output, with room for the literal
	// pool's data instruction (see finishRegisters).
	pool, extras := 0, 0
	for n := range resolved {
		if isPoolUser(resolved[n].Instruction.Op) {
			pool = 1
		}
		if needsExtra(&resolved[n].Instruction) {
			extras++
		}
	}
	// Reject writes already visible in the resolved stream before building
	// owned output, including when a literal pool still needs finishing.
	recordResolvedImplicitWrites(target, resolved, &written)
	if missing := unsavedPreservedWrites(target, stream, &written); len(missing) != 0 {
		return emissionArtifact{}, abi.EmissionReport{}, unsavedPreservedError{missing}
	}
	// Finishing literals may expose additional implicit writes; keep that
	// check after the pool has its final offsets as well.
	unchanged := pool == 0 || kind.layout()
	physical := physicalProgram{code: newPhysicalCode(len(resolved)+pool, extras+pool), codeBytes: stream.machineStream().PC(), stackBytes: frame}
	if allocationCheckEnabled {
		physical.setAllocationCalls(allocationFinalCalls)
	}
	for n := range resolved {
		ins := &resolved[n].Instruction
		// Empty padding has no listing or code representation, just as in
		// the original compacted layout. Preserve other literal data.
		if ins.Op == machine.OpLiteralData && len(ins.Data) == 0 && loopPads[unsafe.SliceData(ins.Data)] {
			continue
		}
		physical.code.add(ins, resolved[n].PC)
	}
	var async *ssaAsyncPlan
	if e.asyncBlocks != nil {
		async = e.newSSAAsyncPlan(labels, outOfLine, physical.codeBytes, target)
	}
	codeBytes := finishOrMeasureLiterals(&physical, kind)
	resolveSplit(&physical)
	if !unchanged {
		recordImplicitWrites(target, physical, &written)
		if missing := unsavedPreservedWrites(target, stream, &written); len(missing) != 0 {
			return emissionArtifact{}, abi.EmissionReport{}, unsavedPreservedError{missing}
		}
	}
	artifact := emissionArtifact{physical: &physical, stackBytes: physical.stackBytes}
	if !kind.layout() {
		artifact, err = assembleProgram(physical, assembler)
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
	}
	if kind == emitNative && options.ManagedCalls && target.managedFrames() {
		artifact.goUnwind, err = goUnwindFromProgram(physical, resolveSplit(&physical))
		if err == nil && async != nil {
			artifact.goUnwind, err = async.apply(artifact.goUnwind, &physical, artifact.code)
		}
		if err != nil {
			return emissionArtifact{}, abi.EmissionReport{}, err
		}
	}
	artifact.async = async
	report.CodeBytes = codeBytes
	report.StackBytes = frame
	report.FlagsClobbered = stream.flagsClobbered()
	if frame != 0 {
		report.SpillStorage = abi.SpillStack
	}
	var physicalScanBuffer [64]physReg
	var clobberedBuffer [64]string
	clobbered := clobberedBuffer[:0]
	for _, reg := range target.PhysicalRegisters().AppendTo(physicalScanBuffer[:0]) {
		if written[reg] {
			if savedByEntry(emitter, reg) {
				continue
			}
			if preserver, ok := target.(interface{ PreservesRegister(physReg) bool }); ok && preserver.PreservesRegister(reg) {
				continue
			}
			clobbered = append(clobbered, target.RegisterName(reg))
		}
	}
	if len(clobbered) != 0 {
		report.ClobberedRegisters = append(report.ClobberedRegisters, clobbered...)
	}
	report.ClobberedFPRegisters, err = fpClobbersFromPhysical(physical, emitter, target)
	report.FPStatusModified = fpStatusModifiedFromPhysical(physical)
	report.ClobberedSpecialRegisters = specialWritesFromPhysical(physical, target)
	if err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	if err := applyFloatReport(&report, options.signature); err != nil {
		return emissionArtifact{}, abi.EmissionReport{}, err
	}
	if splitManaged(&options) {
		splitReport(&report)
	}
	if e.voidExits() {
		// A function without a result lists no result register.
		report.ResultRegisters, report.ResultLocations = []string{}, []abi.ValueLocation{}
	}
	return artifact, report, nil
}

// voidExits reports whether the steps return and every return is void: the
// function has no result.
func (e *Emitter) voidExits() bool {
	exits := false
	for _, step := range e.steps {
		if step.kind == stepExit && !step.tail {
			if !step.void {
				return false
			}
			exits = true
		}
	}
	return exits
}

// reportControlEffects records in report the calls and memory accesses of
// a control fragment's program.
func reportControlEffects(report *abi.EmissionReport, hasCall *bool, program *machineProgram, options compileOptions) error {
	for _, ins := range program.Instructions {
		switch ins.Op {
		case mCallC:
			*hasCall = true
			report.HasFunctionCalls = true
			if ins.Effect == nil || ins.Effect.MayReadMemory {
				report.MayReadMemory = true
			}
			if ins.Effect == nil || ins.Effect.MayWriteMemory {
				report.MayWriteMemory = true
			}
		case mCallGo:
			if !options.ManagedCalls && options.ABI != abi.Go {
				return ErrExternalCallOnly
			}
			*hasCall = true
			report.HasFunctionCalls = true
			if ins.Effect == nil || ins.Effect.MayReadMemory {
				report.MayReadMemory = true
			}
			if ins.Effect == nil || ins.Effect.MayWriteMemory {
				report.MayWriteMemory = true
			}
		case mSyscall:
			report.HasSystemCalls, report.MayReadMemory, report.MayWriteMemory = true, true, true
		case machine.SelectedStorePointer:
			// The slow path calls the runtime: the frame (and on arm64 its
			// saved LR) must exist (store_pointer.go).
			*hasCall = true
			report.ExplicitMemoryReads, report.MayReadMemory = true, true
			report.ExplicitMemoryWrites, report.MayWriteMemory = true, true
		case mLoad64, mLoad8, mLoad16, mLoad32, mLoadAddress, mLoadOffset:
			report.ExplicitMemoryReads, report.MayReadMemory = true, true
		case mStore64, mStore8, mStore16, mStore32, mStoreAddress, mStoreOffset:
			report.ExplicitMemoryWrites, report.MayWriteMemory = true, true
		case mAtomic:
			reportAtomic(report, ins.Arithmetic)
		}
	}
	return nil
}

// compactControlStream preserves the root emitter's invalid-function error
// while machine owns physical branch threading and PC recomputation.
func compactControlStream(stream *physicalEmitter, labels []int, bound []bool) ([]int, error) {
	updated, err := machine.CompactBranches(stream.machineStream(), labels, bound)
	if err != nil {
		return nil, ErrInvalidFunction
	}
	return updated, nil
}

// Register comparisons only read their operands, so branch edge values can
// remain in their allocator homes until the selected edge starts moving them.
// The comparisons are integer instructions, so a value whose home is in the
// FP/vector bank (one a destination block reads as a float) must be staged
// as integer bits instead. An immediate the target cannot compare directly
// needs a free register (see predicateImmediates).
func predicateCanUseRegisterHomes(node *ir.PredicateExpr, exports []int, homes []exportLocation, immediates predicateImmediates) bool {
	if node == nil || len(exports) != len(homes) {
		return false
	}
	home := func(value int) bool {
		for i, id := range exports {
			if id == value {
				return homes[i].Register >= 0 && !backend.IsVectorRegister(physReg(homes[i].Register))
			}
		}
		return false
	}
	free := -1 // unknown; then 0 or 1
	for current, err := range predicateComparisons(node) {
		if err != nil {
			return false
		}
		if !home(current.Value) {
			return false
		}
		if current.WithValue {
			if !home(current.Other) {
				return false
			}
		} else if !immediates.direct(current.Condition, current.Immediate) {
			if free < 0 {
				free = 0
				if _, ok := immediates.register(func(r physReg) bool {
					for _, h := range homes {
						if h.Register == int(r) {
							return true
						}
					}
					return false
				}); ok {
					free = 1
				}
			}
			if free == 0 {
				return false
			}
		}
	}
	return true
}

// predicateImmediates says how a predicate over register homes compares a
// value with an immediate. An immediate in -4095..4095, one the target
// encodes in a compare, and every immediate under hardening (whose blinding
// compares two registers) take one OpCompareImmediate. Any other immediate is
// loaded into a register that holds neither an export nor a variable home;
// the edges that follow copy only exports, so that register is free. A
// preserved register the variable homes added (HomePlan.AdditionalRegisters)
// qualifies too: the block that chooses it records the write before the
// entry's saves are planned (see predicateImmediates.reserve).
type predicateImmediates struct {
	target machineTarget
	size   func(physicalInsn) int
	homes  *machine.HomePlan
	stack  abi.StackPractice
	harden bool
}

func (p predicateImmediates) direct(condition ir.BranchCondition, immediate int64) bool {
	if immediate >= -4095 && immediate <= 4095 || p.harden {
		return true
	}
	comparison := machine.ComparisonFor(condition)
	if capability, ok := p.target.(interface {
		CanCompareImmediate(uint8, machine.ComparisonMode, uint64) bool
	}); ok && capability.CanCompareImmediate(p.target.RegisterBits(), comparison, uint64(immediate)) {
		return true
	}
	return p.size != nil && p.size(physicalInsn{Op: pCompareImmediate, Bits: p.target.RegisterBits(), Comparison: comparison,
		A: p.target.ResultRegister(), Imm: uint64(immediate)}) > 0
}

// register returns the first allocatable register, volatile ones first,
// that is not the scratch register, not a variable home, not the StackNoUse
// workspace base and not inUse (an export's home).
func (p predicateImmediates) register(inUse func(physReg) bool) (physReg, bool) {
	var buffer [64]physReg
	candidates := p.target.Registers().AppendTo(buffer[:0])
	if p.homes != nil {
		candidates = append(candidates, p.homes.AdditionalRegisters...)
	}
	for _, r := range candidates {
		if r == p.target.ScratchRegister() || p.homes != nil && p.homes.Reserved[r] ||
			p.stack == abi.StackNoUse && r == p.target.WorkspaceRegister() || inUse(r) {
			continue
		}
		return r, true
	}
	return 0, false
}

// reserve records in written the register a block's predicate over register
// homes loads an immediate into, if it needs one, so that the entry saves it
// when it is a preserved register. Emission picks the same register from the
// same export homes.
func (p predicateImmediates) reserve(node *ir.PredicateExpr, homes []exportLocation, written *registerWrites) {
	for current, err := range predicateComparisons(node) {
		if err != nil || current.WithValue || p.direct(current.Condition, current.Immediate) {
			continue
		}
		if r, ok := p.register(func(r physReg) bool {
			for _, h := range homes {
				if h.Register == int(r) {
					return true
				}
			}
			return false
		}); ok {
			written[r] = true
		}
		return
	}
}

// Keep the direct path when its parallel copies require no more temporary
// slots than staging all exported values would require.
func edgeCanUseHomes(ids []int, destinationRegisters, destinationSlots []int, exports []int,
	homes []exportLocation, available []int, scratch physReg) bool {
	if len(ids) != len(destinationRegisters) || len(ids) != len(destinationSlots) || len(exports) != len(homes) {
		return false
	}
	var byValue map[int]exportLocation
	if len(exports) <= 8 {
		byValue = make(map[int]exportLocation) // small enough for the stack
	} else {
		byValue = make(map[int]exportLocation, len(exports))
	}
	for i, value := range exports {
		byValue[value] = homes[i]
	}
	plan, err := planEdgeTransfer(ids, destinationRegisters, destinationSlots, byValue, available, scratch)
	return err == nil && plan.slots <= len(exports)
}

// mayEstablishBranchFlags rules out trials on flagless ISAs and blocks whose
// selected operations cannot establish arithmetic facts. It is deliberately
// conservative: target expansion and physical homes remain checked afterwards.
func mayEstablishBranchFlags(p machineProgram, architecture string) bool {
	if architecture == "riscv64" || architecture == "loong64" || architecture == "ebpf" {
		return false
	}
	for _, i := range p.Instructions {
		switch i.Op {
		case mBinary, mBinaryImmediate, mInc, mDec, mNarrow, mSignExtend, mWordCarry:
			return true
		}
	}
	return false
}

// bridgeView returns the area bridge plan as segment s's selected programs
// see it.
func (e *Emitter) bridgeView(s *builderSegment) stackBridgeView {
	if s == nil {
		return stackBridgeView{}
	}
	return stackBridgeView{plan: e.bridges, start: s.start}
}

// emitDirectEdge transfers the outgoing homes to a label's registers and
// overflow slots using the plan reserved during frame sizing.
func (e *Emitter) emitDirectEdge(stream *physicalEmitter, target machineTarget, label ir.Label, ids []int,
	currentHomes map[int]exportLocation, plan edgeTransferPlan, edgeRegisters []physReg,
	edgeTempBase, edgeScratchSlot int, written *registerWrites) error {
	entry := e.entry(label)
	convertBinary32 := binary32FloatHomesNotBits(target)
	type edgeMove struct {
		bits     uint8
		nativeFP bool
		src, dst physReg
		slot     int
	}
	type deferredMove struct {
		home exportLocation
		dst  physReg
	}
	// Most edges are short; their moves and sources stay on the stack.
	var moveBuffer [16]edgeMove
	var deferredBuffer [16]deferredMove
	moves, deferred := moveBuffer[:0], deferredBuffer[:0]
	var sourceBuffer [16]exportLocation
	var snapshotBuffer [16]int
	sources := sourceBuffer[:0]
	snapshotSources := snapshotBuffer[:0]
	for range len(plan.snapshots) {
		snapshotSources = append(snapshotSources, 0)
	}
	for _, id := range ids {
		home, ok := currentHomes[id]
		if !ok {
			return ErrInvalidFunction
		}
		if plan.scratchSave >= 0 && home.Register == int(plan.scratch) {
			home.Register, home.Slot = -1, edgeTempBase+plan.scratchSave
		} else if home.Register < 0 && home.Slot >= 0 && len(plan.snapshots) != 0 {
			if relative, saved := plan.snapshots[home.Slot]; saved {
				snapshotSources[relative] = home.Slot
				home.Slot = edgeTempBase + relative
			}
		}
		sources = append(sources, home)
	}
	if plan.scratchSave >= 0 {
		emitHomeSpill(stream, plan.scratch, edgeTempBase+plan.scratchSave)
	}
	for relative, sourceSlot := range snapshotSources {
		emitHomeReload(stream, plan.scratch, sourceSlot)
		emitHomeSpill(stream, plan.scratch, edgeTempBase+relative)
		written[plan.scratch] = true
	}
	// Store overflow parameters before moving register destinations so
	// every register source still contains its outgoing value.
	var orderBuffer [16]int
	order, err := orderEdgeSlots(orderBuffer[:0], sources, entry.registers, entry.slots)
	if err != nil {
		return err
	}
	// A conversion for a slot may find the scratch holding a source.
	saveScratch := plan.saveConversionScratch
	scratchSaved := false
	for _, i := range order {
		if entry.registers[i] >= 0 {
			continue
		}
		home := sources[i]
		destination := entry.slots[i]
		if convertBinary32 && home.Float && home.Bits == 32 && (home.Register >= 0 || home.Slot >= 0) {
			// Overflow label slots hold integer bits, including when a
			// different edge gives the same value an FP register home.
			if saveScratch && !scratchSaved {
				emitHomeSpill(stream, plan.scratch, edgeScratchSlot)
				scratchSaved = true
			}
			if home.Register >= 0 {
				emitHomeMove(stream, 32, plan.scratch, physReg(home.Register))
			} else {
				emitHomeReload(stream, backend.VectorRegister(0), home.Slot, 64)
				emitHomeMove(stream, 32, plan.scratch, backend.VectorRegister(0))
			}
			emitHomeSpill(stream, plan.scratch, destination)
			if scratchSaved {
				emitHomeReload(stream, plan.scratch, edgeScratchSlot)
			}
			written[plan.scratch] = true
			continue
		}
		if home.Register >= 0 {
			emitHomeSpill(stream, physReg(home.Register), destination, home.Bits)
		} else if home.Slot == destination {
			continue
		} else if home.Slot >= 0 {
			emitHomeReload(stream, plan.scratch, home.Slot)
			emitHomeSpill(stream, plan.scratch, destination)
			written[plan.scratch] = true
		} else if home.Constant {
			emitHomeConstant(stream, target, plan.scratch, home.Immediate)
			emitHomeSpill(stream, plan.scratch, destination)
			written[plan.scratch] = true
		} else {
			return fmt.Errorf("edge to label %d has no source for value %d: %w", label, ids[i], ErrBackendLimit)
		}
	}
	for i, home := range sources {
		if entry.registers[i] < 0 {
			continue
		}
		dst := physReg(entry.registers[i])
		if home.Register >= 0 {
			if src := physReg(home.Register); src != dst {
				moves = append(moves, edgeMove{src: src, dst: dst, slot: -1, bits: e.labelWidth(label, i), nativeFP: backend.IsVectorRegister(src)})
			}
		} else {
			deferred = append(deferred, deferredMove{home: home, dst: dst})
		}
	}
	for len(moves) != 0 {
		ready := -1
		for i, move := range moves {
			blocked := false
			for j, other := range moves {
				if i != j && other.slot < 0 && other.src == move.dst {
					blocked = true
					break
				}
			}
			if !blocked {
				ready = i
				break
			}
		}
		if ready < 0 {
			src := moves[0].src
			// In a blocked cycle every destination is also a source.
			// Save the GPR side so the FP-to-GPR move still converts
			// the binary32 image before its destination is overwritten.
			if convertBinary32 && moves[0].bits == 32 && moves[0].nativeFP && !backend.IsVectorRegister(moves[0].dst) {
				src = moves[0].dst
			}
			temporary := physReg(0)
			hasTemporary := false
			occupied := make(map[physReg]bool)
			for _, register := range entry.registers {
				if register >= 0 {
					occupied[physReg(register)] = true
				}
			}
			for _, move := range moves {
				occupied[move.dst] = true
				if move.slot < 0 {
					occupied[move.src] = true
				}
			}
			for _, candidate := range edgeRegisters {
				if !occupied[candidate] && e.claims.edgeTemporary(candidate, e.loopHomesOf(label)) {
					temporary, hasTemporary = candidate, true
					break
				}
			}
			if target.Architecture() == "386" && backend.IsVectorRegister(src) {
				temporary, hasTemporary = backend.VectorRegister(0), true
			}
			if hasTemporary {
				emitHomeMove(stream, 64, temporary, src)
				written[temporary] = true
			} else {
				if plan.registerCycle < 0 {
					return fmt.Errorf("edge to label %d needs a register or spill slot for a register cycle: %w", label, ErrBackendLimit)
				}
				emitHomeSpill(stream, src, edgeTempBase+plan.registerCycle)
			}
			for i := range moves {
				if moves[i].slot < 0 && moves[i].src == src {
					if hasTemporary {
						moves[i].src = temporary
					} else {
						moves[i].slot = edgeTempBase + plan.registerCycle
					}
				}
			}
			continue
		}
		move := moves[ready]
		if move.slot >= 0 {
			if !backend.IsVectorRegister(move.dst) || move.nativeFP {
				emitHomeReload(stream, move.dst, move.slot, move.bits)
			} else {
				emitHomeSpill(stream, plan.scratch, edgeScratchSlot)
				emitHomeReload(stream, plan.scratch, move.slot)
				emitHomeMove(stream, move.bits, move.dst, plan.scratch)
				emitHomeReload(stream, plan.scratch, edgeScratchSlot)
			}
		} else {
			bits := move.bits
			if move.nativeFP && backend.IsVectorRegister(move.dst) {
				bits = 64
			}
			emitHomeMove(stream, bits, move.dst, move.src)
		}
		written[move.dst] = true
		moves = append(moves[:ready], moves[ready+1:]...)
	}
	for _, move := range deferred {
		if move.home.Slot >= 0 {
			if backend.IsVectorRegister(move.dst) && !move.home.Float {
				emitHomeSpill(stream, plan.scratch, edgeScratchSlot)
				emitHomeReload(stream, plan.scratch, move.home.Slot)
				emitHomeMove(stream, move.home.Bits, move.dst, plan.scratch)
				emitHomeReload(stream, plan.scratch, edgeScratchSlot)
			} else if convertBinary32 && move.home.Float && move.home.Bits == 32 && !backend.IsVectorRegister(move.dst) {
				// F0 is outside the FP pools; convert the spill to binary32 bits.
				emitHomeReload(stream, backend.VectorRegister(0), move.home.Slot, 64)
				emitHomeMove(stream, 32, move.dst, backend.VectorRegister(0))
			} else {
				emitHomeReload(stream, move.dst, move.home.Slot, move.home.Bits)
			}
		} else if move.home.Constant {
			emitTypedHomeConstant(stream, target, move.home.Bits, move.dst, move.home.Immediate)
		} else {
			return ErrInvalidFunction
		}
		written[move.dst] = true
	}
	return nil
}

func (e *Emitter) needsEdgeScratchSave(bits uint8, stack abi.StackPractice, scratchHeld bool, exportHomes []map[int]exportLocation) bool {
	if bits == 32 || stack == abi.StackNoUse || scratchHeld {
		return true
	}
	for _, entry := range e.entries {
		for _, r := range entry.registers {
			if r >= 0 && backend.IsVectorRegister(physReg(r)) {
				return true
			}
		}
	}
	for id, step := range e.steps {
		if (step.kind == stepJump || step.kind == stepBranch || step.kind == stepTable) && id > 0 && exportHomes[id-1] == nil && len(step.args)+len(step.otherArgs) > 0 {
			return true
		}
	}
	return false
}
