package compile

import (
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/ir"
)

// Unit owns one selected, allocated, and laid-out function. Outputs are lazy
// and safe to request concurrently. A Unit never owns executable memory.
type Unit struct {
	view     abi.Report
	options  compileOptions
	boundary callableBoundary
	// One of the three is set: baseline holds a TierBaseline unit's code,
	// optimizedUnit a TierOptimized unit's lowering, and wasm a
	// WebAssembly unit's, at either tier (wasm_lower.go).
	baseline *baselineUnit
	*optimizedUnit
	wasm *wasmUnit
}

// optimizedUnit is the part of a Unit that only TierOptimized produces.
type optimizedUnit struct {
	hostGateways                            bool // managed C calls lowered without this host's gateways
	pointerLive                             bool // a WordPointer entry parameter is live across a call (pointer_words.go)
	kind                                    emissionKind
	physical                                physicalProgram
	async                                   *ssaAsyncPlan      // async_safe_ssa.go
	report                                  abi.EmissionReport // view shares its storage
	input                                   *loweringInput
	listingOnce, encodingOnce, templateOnce sync.Once
	listing                                 string
	listingErr                              error
	emission                                emissionTemplate
	encodingErr                             error
	executable                              *execution.Template
	templateErr                             error
	symbolicOnce                            sync.Once
	literalsOnce                            sync.Once
	symbolic                                string
	symbolicErr                             error
}

type callableBoundary uint8

const (
	boundaryLeaf callableBoundary = iota
	boundaryForeign
	boundaryManaged
	boundaryExternal
)

// optimizedSSA lowers every TierOptimized program through the SSA pipeline,
// as the tier did before it took the baseline engine.
// NYANJIT_INTERNAL_OPTIMIZED=ssa sets it for a run.
var optimizedSSA = os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa"

// Lower selects, allocates, and lays out a program once for t, without
// encoding bytes or registering runtime metadata. Report, Listing and
// Template are lazy views of that one result.
//
// For the in-process contexts (ContextNative, ContextForeign and
// ContextGoManaged), Lower checks f against the context first: it returns
// ErrExternalCallOnly for calls or system calls the context cannot make,
// ErrUnsupportedABI for an ABI the context does not accept, ErrStackRequired
// when the context needs abi.StackPlatform, and ErrPointerMapsRequired when a
// Go-managed function does not assume pointer-free values. Constants that
// leave a symbol unbound return ErrUnboundSymbol; an invalid program, Target,
// Context or constant returns ErrInvalidFunction, which also matches the
// *ir.ValidationError that locates a validation failure.
//
// Programs that do not fit the target return ErrBackendLimit. When the limit
// is a number, the error is a *LimitError (see docs/ir.md): LimitArguments for
// too many entry parameters or outbound call arguments, LimitSpillWords for
// spill storage, LimitFrameBytes for a frame above a limit (a Go-managed
// frame above 1 MiB, or a ContextNative one with OpStorePointer above the
// barrier's cap), LimitPredicateNodes for an oversized predicate in a raw program,
// LimitBranchRange for an arm64 branch or literal load beyond its reach, and
// LimitCrossBlockValues for too many values carried across blocks.
//
// Units for a target this host cannot run (another architecture, or a CPU
// profile the host lacks) give exact reports and listings; their Template
// reports why the code cannot run here, except for ContextExternal units,
// whose Template encodes for that target. Go-managed outbound C calls use
// gateways from the target host's runtime, so for those units only
// ListingSymbolic can render them.
func Lower(t Target, program ir.Input, f Func) (*Unit, error) {
	if t == nil || t.resolved() == nil {
		return nil, ErrInvalidFunction
	}
	if f.Context > ContextExternal {
		return nil, fmt.Errorf("unknown call context %d: %w: %w", f.Context, abi.ErrInvalidSpec, ErrInvalidFunction)
	}
	if f.PCRelativeSymbols && f.Context != ContextExternal {
		return nil, fmt.Errorf("PCRelativeSymbols requires ContextExternal: %w", ErrInvalidFunction)
	}
	if err := f.checkSwitchOptions(); err != nil {
		return nil, err
	}
	if f.LateBlockSearchDepth < 0 {
		return nil, fmt.Errorf("negative late block search depth %d: %w", f.LateBlockSearchDepth, ErrInvalidFunction)
	}
	if program == nil {
		return nil, ErrInvalidFunction
	}
	// The baseline engine reads native widths as the target's pointer
	// width; lowerSSA resolves a copy (native.go).
	if err := checkHostPointerBits(program, architecturePointerBits(t.resolved().architecture)); err != nil {
		return nil, err
	}
	if t.resolved().architecture == "ebpf" {
		if err := checkEBPFLowering(program, f, t.resolved().spec.RegionBits); err != nil {
			return nil, err
		}
	}
	if t.resolved().architecture == "wasm" {
		return lowerWasm(t, program, f)
	}
	if t.resolved().spec.Tier == TierBaseline {
		u, _, err := lowerBaseline(t, program, f, true)
		return u, err
	}
	// TierOptimized lowers with the baseline engine where it can. The SSA
	// pipeline handles programs the engine refuses and vector programs
	// where the engine does not improve on SSA's vector legalization. A
	// goroutine-stack entry whose engine frame Bind refuses takes the SSA
	// pipeline's unit if that one's frame fits. A program with a checkpoint
	// operation, or one the SSA pipeline cannot lower (engineOnlyProgram),
	// never takes the SSA pipeline: the engine's result and errors are
	// final.
	if !optimizedSSA && !t.resolved().ssa || programInputCheckpoints(program) || engineOnlyInput(program, t.resolved().architecture, f.ABI) ||
		ebpfRegionEngineOnly(program, t.resolved().spec.RegionBits) {
		u, checkpoints, err := lowerBaseline(t, program, f, false)
		if checkpoints {
			return u, err
		}
		if err == nil && u.baseline.exceedsGoroutineStack(f) {
			s, err := lowerSSA(t, program, f)
			// Register clears route lowerSSA back to the shared engine.
			if err == nil && s.baseline == nil && !exceedsGoroutineStack(f, u.baseline.architecture, s.report.StackBytes+s.report.CallStackBytes) {
				return s, nil
			}
			if baselineCheckFailure(err) {
				return nil, err
			}
			return u, nil
		}
		if err == nil || baselineCheckFailure(err) {
			return u, err
		}
	}
	return lowerSSA(t, program, f)
}

// lowerSSA lowers a TierOptimized program through the SSA pipeline, which
// reads fixed widths: it resolves a copy of a native program (native.go).
func lowerSSA(t Target, program ir.Input, f Func) (*Unit, error) {
	pointerBits := architecturePointerBits(t.resolved().architecture)
	resolved, err := resolveInput(program, pointerBits, f.Constants)
	if err != nil {
		return nil, err
	}
	// Register clears require the engine's physical register clobber handling.
	rows := resolved.Instructions()
	hasMath := false
	for j := range rows {
		if rows[j].Op == ir.OpVZeroUpper || rows[j].Op == ir.OpVZeroAll {
			u, _, err := lowerBaseline(t, program, f, true)
			return u, err
		}
		hasMath = hasMath || isMath(&rows[j])
	}
	// Expand portable math before any SSA rewrite or symbol binding.
	if hasMath {
		q := resolved.Clone()
		if err := expandMathSource(q, f.MathNaN, nil); err != nil {
			return nil, err
		}
		resolved, err = ir.SealOwned(q)
		if err != nil {
			return nil, invalidSource(err)
		}
	}
	// The region base is a hidden parameter from here on (ebpf_region.go).
	region := t.resolved().spec.RegionBits
	if region != 0 {
		q := resolved.Clone()
		if err := ebpfRegionSource(q, region); err != nil {
			return nil, err
		}
		resolved, err = ir.SealOwned(q)
		if err != nil {
			return nil, invalidSource(err)
		}
	}
	program = forwardIdentityCasts(foldConstExtensions(resolved))
	if len(f.Constants) != 0 {
		bound, err := bindSymbols(program, f.Constants, pointerBits, f.MathNaN, nil)
		if err != nil {
			return nil, err
		}
		program = bound
	}
	options := t.resolved().options(f)
	options.asyncSafe = ssaAsyncProgram(program, f)
	kind := emitLayoutText
	if t.resolved().native {
		kind = emitLayoutNative
	}
	input, err := inputForLowering(program, true, options)
	if err != nil {
		return nil, err
	}
	// Every exit releases the input it lowered (see loweringInput.release).
	fail := func(err error) (*Unit, error) {
		input.release()
		return nil, err
	}
	options.setEntry(derivedSignature(input.origin))
	if err := validateEntrySignature(options.signature, options); err != nil {
		return fail(err)
	}
	if err := checkTailCalls(input.source, f, targetArchitecture(options)); err != nil {
		return fail(err)
	}
	boundary := f.Context.boundary()
	if boundary != boundaryExternal {
		if err := validateCallableInput(input, options, boundary); err != nil {
			return fail(err)
		}
	}
	pointerLive := input.pointerLive
	u, err := lowerUnitInput(input, options, kind, boundary)
	if allocationCheckEnabled && allocationCheckFailure(err) {
		return fail(err)
	}
	if err != nil && input.promoted && promotionRetry(err) {
		// Promotion changes code quality, never what Lower accepts: a
		// promoted program that exceeds a limit, for example the frame of
		// a deep loop nest that carries every Var through every header,
		// lowers with Var homes instead.
		input.release()
		if input, err = inputForLowering(program, false, options); err != nil {
			return nil, err
		}
		u, err = lowerUnitInput(input, options, kind, boundary)
	}
	if err != nil {
		return fail(err)
	}
	u.pointerLive = pointerLive
	if kind == emitLayoutText && options.ManagedCalls {
		for _, ins := range input.code {
			u.hostGateways = u.hostGateways || ins.Op == opCallC
		}
	}
	if allocationCheckEnabled {
		if checkErr := checkAllocationUnit(u); checkErr != nil {
			return fail(checkErr)
		}
	}
	// A narrow-memory retry gives the unit an input of its own, which may
	// share the threaded instructions.
	if u.input != input {
		u.input.release()
	}
	input.release()
	if region != 0 {
		ebpfRegionReport(u)
	}
	return u, nil
}

func lowerUnitInputOnce(input *loweringInput, options compileOptions, kind emissionKind, boundary callableBoundary) (*Unit, error) {
	if input == nil {
		return nil, ErrInvalidFunction
	}
	_, err := emissionCPU(options, kind)
	if err != nil {
		return nil, err
	}
	options.cpuBound = options.target != nil && options.target.resolvedFor(options)
	if input.arity > abi.MaxArgumentsFor(targetArchitecture(options)) {
		return nil, entryArityError(input.arity, targetArchitecture(options))
	}
	scratch := getCompileScratch(options)
	input.scratch = scratch
	defer func() { input.scratch = nil; input.homes = nil; putCompileScratch(scratch) }()
	input.bridges = planStackBridges(input.source, input.origin.StackAreas, options)
	if input.homes == nil && (len(input.source.Variables) != 0 || len(input.source.StackAreas) != 0) {
		input.homes = planVariableHomesWithCalls(input.source, newMachineTarget(options), input.facts, &scratch.homes, options.Harden, options.ManagedCalls, options.plainHomes || options.withholdPreserved, options.Stack)
	}
	options.Features = slices.Clone(options.Features)
	var physical *physicalProgram
	var async *ssaAsyncPlan
	var report abi.EmissionReport
	if input.control != nil {
		artifact, r, err := lowerControlProgram(input, options, kind)
		if err != nil {
			return nil, err
		}
		physical, report, async = artifact.physical, r, artifact.async
	} else {
		result, err := lowerFunctionMode(input.code, input.leaves, input.arity, input.result, input.resultParts, options, kind, input)
		if err != nil {
			return nil, err
		}
		physical, report = result.physical, result.report
	}
	if physical == nil {
		return nil, ErrInvalidFunction
	}
	options.CPU = report.CPU
	// Legalization creates this list exclusively for this lowering. Keep it
	// read-only with the Unit; public reports and templates copy it.
	report.VectorOperations = input.vectorOperations
	return &Unit{options: options, boundary: boundary, optimizedUnit: &optimizedUnit{kind: kind, physical: *physical, async: async, report: report, input: input}}, nil
}

// Report returns the unit's resource and effect report without encoding.
// The view is shared with the unit's template and never changes.
func (u *Unit) Report() abi.Report {
	if u == nil || u.view == nil {
		return abi.NewReport(abi.EmissionReport{})
	}
	return u.view
}

// Listing renders this unit's exact physical layout. At the optimized tier it
// returns ErrUnsupported for a cross-target unit whose Go-managed C calls need
// the target host's gateways. When Template is available,
// both outputs use the same PCs and expansions, including concrete runtime
// gateways. Lower rejects cross-target programs whose gateways need the host.
// At the baseline tier a gateway's address load has a fixed length, so
// Listing names the gateways as ListingSymbolic does, for any target and on
// any host, at the template's PCs.
// The compatibility EmitAssembly entry point always uses symbolic gateways,
// including on the native target, so its listings can differ from this method.
func (u *Unit) Listing() (string, error) {
	if u != nil && u.wasm != nil {
		return u.wasm.text(), nil
	}
	if u != nil && u.baseline != nil {
		u.baseline.listingOnce.Do(u.baseline.renderListing)
		return u.baseline.listing, u.baseline.listingErr
	}
	if u == nil || u.optimizedUnit == nil || u.input == nil {
		return "", ErrInvalidFunction
	}
	if u.hostGateways {
		return "", unsupportedf("managed C calls for %s need the target host's gateways; use ListingSymbolic", targetArchitecture(u.options))
	}
	u.listingOnce.Do(u.renderListing)
	return u.listing, u.listingErr
}

// finishLiterals completes the deferred literal pool once, before the first
// listing or encoding reads the physical program.
func (u *Unit) finishLiterals() {
	u.literalsOnce.Do(func() {
		if u.physical.literalsPending {
			finishLiterals(&u.physical)
		}
	})
}

func (u *Unit) renderListing() {
	u.finishLiterals()
	assembler := newMachineAssembler(u.options, emitText)
	if assembler == nil {
		u.listingErr = ErrUnsupported
		return
	}
	artifact, err := assembleProgram(u.physical, assembler)
	u.listing, u.listingErr = artifact.assembly, err
}

// ListingSymbolic renders the function with symbolic names for Go/C runtime
// gateways instead of their host addresses, so it describes the code the same
// way on every host. Without managed C calls, and at the baseline tier, it
// equals Listing. Its errors are Lower's.
func (u *Unit) ListingSymbolic() (string, error) {
	if u != nil && (u.baseline != nil || u.wasm != nil) {
		return u.Listing()
	}
	if u == nil || u.optimizedUnit == nil || u.input == nil {
		return "", ErrInvalidFunction
	}
	if u.kind == emitLayoutText {
		u.listingOnce.Do(u.renderListing)
		return u.listing, u.listingErr
	}
	u.symbolicOnce.Do(func() {
		input, err := inputForLowering(u.input.origin, u.input.promoted, u.options)
		if err != nil {
			u.symbolicErr = err
			return
		}
		text, err := lowerUnitInput(input, u.options, emitLayoutText, u.boundary)
		if err != nil {
			u.symbolicErr = err
			return
		}
		u.symbolic, u.symbolicErr = text.Listing()
	})
	return u.symbolic, u.symbolicErr
}

// RegisterScopes looks ahead through the program's value scopes. The root is
// scope zero and covers the entire program. It reports fixed call operands and
// call clobbers in source value IDs, before legalization and allocation, so it
// does not predict a narrow-memory pressure retry's byte accesses. It
// returns ErrUnsupported for an unknown target and a *LimitError
// (LimitArguments) for too many entry parameters.
func (u *Unit) RegisterScopes() ([]ScopeRegisterUsage, error) {
	if u != nil && u.wasm != nil {
		return nil, unsupportedf("RegisterScopes on wasm, which has no registers")
	}
	if u != nil && u.baseline != nil {
		input := u.baseline.program
		if u.baseline.source != nil {
			sealed, err := u.baseline.source.sealCopy()
			if err != nil {
				return nil, invalidSource(err)
			}
			input = sealed
		}
		if input == nil {
			return nil, unsupportedf("RegisterScopes of a TierBaseline unit")
		}
		program, err := resolveInput(input, architecturePointerBits(u.baseline.architecture), u.baseline.constants)
		if err != nil {
			return nil, err
		}
		if len(u.baseline.constants) != 0 {
			bound, err := bindSymbols(program, u.baseline.constants, architecturePointerBits(u.baseline.architecture), u.options.MathNaN, nil)
			if err != nil {
				return nil, err
			}
			program = bound
		}
		return registerScopes(program, u.options)
	}
	if u == nil || u.optimizedUnit == nil || u.input == nil {
		return nil, ErrInvalidFunction
	}
	return registerScopes(u.input.origin, u.options)
}

// encoded is internal: callers must not mutate its bytes/report/relocations.
func (u *Unit) encoded() (emissionTemplate, error) {
	if u == nil || u.optimizedUnit == nil || u.input == nil {
		return emissionTemplate{}, ErrInvalidFunction
	}
	u.encodingOnce.Do(func() {
		u.finishLiterals()
		// External code runs elsewhere, so it encodes for any target and
		// profile. Other units embed this host's runtime state.
		if u.boundary != boundaryExternal {
			if err := validateEmissionTarget(u.options, emitNative); err != nil {
				u.encodingErr = err
				return
			}
		}
		assembler := newMachineAssembler(u.options, emitNative)
		if assembler == nil {
			u.encodingErr = ErrUnsupported
			return
		}
		artifact, err := assembleProgram(u.physical, assembler)
		if err != nil {
			u.encodingErr = err
			return
		}
		var unwind goUnwindInfo
		if u.options.ManagedCalls {
			unwind, err = goUnwindFromProgram(u.physical, resolveSplit(&u.physical))
			if err == nil && u.async != nil {
				unwind, err = u.async.apply(unwind, &u.physical, artifact.code)
			}
			if err != nil {
				u.encodingErr = err
				return
			}
		}
		u.emission = emissionTemplate{Bytes: artifact.code, Report: u.report, Relocations: artifact.relocations, goUnwind: unwind}
	})
	return u.emission, u.encodingErr
}

// Template encodes the function on first request and returns the same
// immutable template and error afterwards. Each Bind creates a separate
// mapping. Go-managed units are checked against the target's managed-frame
// rules: a frame above the limit returns a *LimitError (LimitFrameBytes),
// and a target without managed frames, a workspace or a call without a frame
// return ErrBackendLimit. Units of the in-process contexts embed this host's
// runtime state, so encoding them requires the host architecture and a CPU
// profile the host supports (ErrUnsupported, ErrCPUUnsupported).
//
// A ContextExternal unit runs outside this process, so it encodes for any
// supported architecture and any CPU profile valid for it, and its template
// carries that target's bytes. Once TargetSpec names the architecture,
// nothing about this host is read; an empty Architecture still means the
// host's, with its CPU profile. Bind still
// returns ErrExternalCallOnly for it, so whoever runs the bytes chooses a
// matching CPU. Its code embeds the table inline math reads
// (ir.MathPi4Symbol) instead of linking this process's copy; on 386 that
// table's address is absolute, so Bytes returns ErrCodeBaseRequired for such
// a unit and LinkAt links it. Listing describes code for any target.
func (u *Unit) Template() (*execution.Template, error) {
	if u != nil && u.wasm != nil {
		return u.wasm.executable(u), nil
	}
	if u != nil && u.baseline != nil {
		return u.baseline.templateFor(u.view)
	}
	if u == nil || u.optimizedUnit == nil || u.input == nil {
		return nil, ErrInvalidFunction
	}
	u.templateOnce.Do(func() {
		if u.boundary == boundaryExternal {
			emission, err := u.encoded()
			if err != nil {
				u.templateErr = err
				return
			}
			u.executable = newExecutableTemplate(emission, u.view, u.input.arity, u.input.origin.ParameterTypes, u.input.origin.Finalizers, u.options.ABI, false, false, true, nil, nil, false, u.options.Harden)
			return
		}
		// Lower already checked the program against its call context.
		boundary := u.boundary
		if boundary == boundaryManaged {
			target := newMachineTarget(u.options)
			if target == nil {
				u.templateErr = ErrUnsupported
				return
			}
			switch {
			case !target.managedFrames():
				u.templateErr = fmt.Errorf("%s has no managed frame support: %w", target.Architecture(), ErrBackendLimit)
			case u.report.WorkspaceBytes != 0:
				u.templateErr = fmt.Errorf("managed entry requires %d workspace bytes: %w", u.report.WorkspaceBytes, ErrBackendLimit)
			case !splitPrologues && u.report.StackBytes > managedNosplitLimit(target):
				u.templateErr = &LimitError{Kind: LimitFrameBytes, Needed: u.report.StackBytes, Limit: managedNosplitLimit(target), Arch: target.Architecture(), Detail: "managed frame"}
			case splitPrologues && u.report.StackBytes+u.report.CallStackBytes > splitFrameLimit:
				u.templateErr = &LimitError{Kind: LimitFrameBytes, Needed: u.report.StackBytes + u.report.CallStackBytes, Limit: splitFrameLimit, Arch: target.Architecture(), Detail: "managed frame"}
			case u.report.StackBytes == 0 && u.report.HasFunctionCalls:
				u.templateErr = fmt.Errorf("managed calls require a nonempty frame: %w", ErrBackendLimit)
			}
			if u.templateErr != nil {
				return
			}
		}
		targets, signatures, err := callableGoTargets(u.input, targetPointerBits(u.options))
		if err != nil {
			u.templateErr = err
			return
		}
		emission, err := u.encoded()
		if err != nil {
			u.templateErr = err
			return
		}
		if boundary == boundaryManaged {
			if emission.Bytes, emission.Relocations, err = linkMorestack(emission.Bytes, emission.Relocations); err != nil {
				u.templateErr = err
				return
			}
		}
		u.executable = newExecutableTemplate(emission, u.view, u.input.arity, u.input.origin.ParameterTypes, u.input.origin.Finalizers, u.options.ABI, boundary == boundaryForeign, boundary == boundaryManaged, false, targets, signatures, u.pointerLive, u.options.Harden)
	})
	return u.executable, u.templateErr
}

func validateCallableInput(b *loweringInput, options compileOptions, boundary callableBoundary) error {
	if b == nil {
		return ErrInvalidFunction
	}
	switch boundary {
	case boundaryManaged:
		if options.ABI != abi.Go && options.ABI != abi.C {
			return ErrUnsupportedABI
		}
		if !options.AssumePointerFree {
			return ErrPointerMapsRequired
		}
		if options.Stack != abi.StackPlatform || options.StackPointer != abi.StackPointerReserved {
			return ErrStackRequired
		}
	case boundaryForeign:
		if len(b.resultParts) != 0 {
			return limitf("a 128-bit result (two result words) in a ContextForeign function, which returns at most one word")
		}
		if b.control != nil {
			for _, step := range b.control.Steps {
				if len(step.ResultParts) != 0 {
					return limitf("a 128-bit result (two result words) in a ContextForeign function, which returns at most one word")
				}
			}
		}
		if options.ABI != abi.C {
			return ErrUnsupportedABI
		}
		if options.Stack != abi.StackPlatform || options.StackPointer != abi.StackPointerReserved {
			return ErrStackRequired
		}
	}
	for _, ins := range b.code {
		if ins.Op == opSyscall || boundary == boundaryLeaf && (ins.Op == opCallC || ins.Op == opCallGo) || boundary == boundaryForeign && ins.Op == opCallGo {
			return ErrExternalCallOnly
		}
	}
	return nil
}
