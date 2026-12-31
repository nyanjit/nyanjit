package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// loweringInput is the validated, detached input to the machine
// backend. Compilation never reconstructs a mutable Builder.
type loweringInput struct {
	// pointerLive: a WordPointer entry parameter is live across a call
	// (pointer_words.go).
	pointerLive      bool
	code             []instruction
	leaves           []scopeEvent
	control          *ir.Control
	arity            int
	result           int
	resultParts      []int
	vectorOperations []abi.VectorOperation
	source           *ir.Program
	// fallbackSource is the validated graph before SIMD/memory legalization.
	// The lowering entry point clears it before returning a Unit.
	fallbackSource *ir.Program
	// origin is the validated source graph, before cross-block threading and
	// legalization. A Unit keeps it to lower again for a symbolic listing and
	// to report register scopes in source value IDs.
	origin *ir.Program
	// view holds the borrowed sealed storage that origin points to.
	view ir.Program
	// promoted records that Var promotion rewrote the source; a Unit lowers
	// origin the same way again for its symbolic listing.
	promoted bool
	homes    *machine.HomePlan
	facts    *programFacts
	scratch  *compileScratch
	// threaded holds the threaded program's instructions, which Lower
	// returns to its pool once the input is done (see release).
	threaded *threadedStorage
	// bridges is the area bridge plan of source (stack_bridge.go), which
	// each lowering plans for its options.
	bridges *stackBridgePlan
}

// release ends the lowering of in: a Unit keeps only origin, promoted
// and arity, so the lowered program is dropped and the threaded
// instructions go back to their pool. Nothing may read in's other fields
// afterwards.
func (in *loweringInput) release() {
	storage := in.threaded
	in.source, in.fallbackSource, in.code, in.leaves, in.control, in.resultParts = nil, nil, nil, nil, nil, nil
	in.facts, in.homes, in.threaded = nil, nil, nil
	putThreadedStorage(storage)
}

// inputFromProgram plans Var homes for program as written, without Var
// promotion, for callers that inspect the home plan.
func inputFromProgram(program ir.Input, options ...compileOptions) (*loweringInput, error) {
	return makeLoweringInput(program, false, false, options...)
}

// inputForLowering prepares program for Lower. With promote, promotable Vars
// become SSA values (see promoteVariables).
func inputForLowering(program ir.Input, promote bool, options ...compileOptions) (*loweringInput, error) {
	return makeLoweringInput(program, true, promote, options...)
}

func makeLoweringInput(program ir.Input, deferHomes, promote bool, options ...compileOptions) (*loweringInput, error) {
	input := new(loweringInput)
	facts, err := validatedSourceInto(program, &input.view)
	if err != nil {
		return nil, err
	}
	if err := programCheckpoints(&input.view); err != nil {
		return nil, err
	}
	snapshot := &input.view
	selectedOptions := compileOptions{}
	if len(options) != 0 {
		selectedOptions = options[0]
	}
	paramBits := facts.EntryParamBits()
	for i := range input.view.Instructions {
		if err := checkCallPointerWidths(selectedOptions, &input.view.Instructions[i]); err != nil {
			return nil, err
		}
		if len(options) != 0 {
			if err := checkCallEffectClobbers(selectedOptions, i, &input.view.Instructions[i]); err != nil {
				return nil, err
			}
		}
	}
	pointerLive := false
	if selectedOptions.ManagedCalls {
		// The function as its front end wrote it (pointer_words.go).
		if pointerLive, err = checkPointerWords(newIRStackSource(&input.view), derivedSignature(&input.view)); err != nil {
			return nil, err
		}
	}
	var threaded *threadedStorage
	snapshot, facts, original, vectorOperations, promoted, err := preparedSource(snapshot, facts, promote, selectedOptions, &threaded)
	if err != nil {
		putThreadedStorage(threaded)
		return nil, err
	}
	var homes *machine.HomePlan
	if !deferHomes {
		homes = planVariableHomesWithCalls(snapshot, newMachineTarget(selectedOptions), facts, nil, selectedOptions.Harden, selectedOptions.ManagedCalls, selectedOptions.plainHomes || selectedOptions.withholdPreserved, selectedOptions.Stack)
	}
	*input = loweringInput{
		view:   input.view,
		source: snapshot, fallbackSource: original, origin: &input.view, homes: homes, facts: facts,
		code: snapshot.Instructions, leaves: snapshot.ScopeExits, vectorOperations: vectorOperations,
		arity: len(paramBits), result: snapshot.Result, resultParts: snapshot.ResultParts,
		promoted: promoted, threaded: threaded, pointerLive: pointerLive,
	}
	if snapshot.Control != nil {
		input.control = snapshot.Control
	}
	return input, nil
}

// preparedSource promotes Vars when promote is set, threads cross-block
// values and legalizes vectors. original is the program before
// legalization. A promoted program that threading or legalization rejects,
// for example one that carries more values across blocks than the budget
// allows, is prepared again without promotion: promotion changes code
// quality, never what lowering accepts. Threading takes its instructions
// from *storage, which it fills from the pool on first use.
func preparedSource(source *ir.Program, sourceFacts *programFacts, promote bool, options compileOptions, storage **threadedStorage) (snapshot *ir.Program, facts *programFacts, original *ir.Program, operations []abi.VectorOperation, promoted bool, err error) {
	if err := checkStackAreas(source.StackAreas, source.Instructions, options); err != nil {
		return nil, nil, nil, nil, false, err
	}
	// The source as its front end wrote it: no later pass carries a stack
	// address across a call (stack_addresses.go).
	if err := checkProgramStackAddresses(source, options); err != nil {
		return nil, nil, nil, nil, false, err
	}
	snapshot, facts = source, sourceFacts
	// Several result words go through spill slots (ssa_results.go).
	if snapshot, facts, err = multiResultSource(snapshot, facts, options); err != nil {
		return nil, nil, nil, nil, false, err
	}
	// eBPF has no indirect jump: its switches are always compare trees.
	jumpTables := !options.Harden && targetArchitecture(options) != "ebpf"
	lowered, tables := desugarSwitches(snapshot, jumpTables, switchRegisterBits(targetArchitecture(options)), int(options.minJumpTableRanges))
	if lowered != snapshot {
		if snapshot, facts, err = switchSource(lowered); err != nil {
			return nil, nil, nil, nil, false, err
		}
	}
	if snapshot.Control == nil && len(snapshot.ResultParts) == 0 && (sourceStorePointers(snapshot) || snapshot.Result == -1) {
		// The control emitter places OpStorePointer's slow paths
		// (store_pointer.go), and returns no value from a function without
		// a result (a void exit): a straight-line program becomes one block.
		if snapshot, facts, err = switchSource(singleBlockProgram(snapshot)); err != nil {
			return nil, nil, nil, nil, false, err
		}
	}
	crossBlock := false // snapshot is promotion's own output, with cross-block uses
	if promote && len(snapshot.Variables) != 0 && !tables {
		next := promoteVariables(snapshot, facts, promotionPolicyFor(options))
		switch {
		case next == snapshot:
		case !promotionStrict && hasCrossBlockUses(next):
			// Threading reads only the program's structure, and sealing its
			// result validates the promoted program too.
			snapshot, facts, promoted, crossBlock = next, nil, true, true
		default:
			view, nextFacts, sealErr := promotedSource(next)
			if sealErr == nil {
				snapshot, facts, promoted = view, nextFacts, true
			} else if promotionStrict {
				return nil, nil, nil, nil, false, sealErr
			}
		}
	}
	if crossBlock || hasCrossBlockUses(snapshot) {
		if *storage == nil {
			*storage = getThreadedStorage()
		}
		if snapshot, facts, err = threadedSource(snapshot, crossBlock, *storage); err != nil {
			if promoted && promotionRetry(err) {
				return preparedSource(source, sourceFacts, false, options, storage)
			}
			return nil, nil, nil, nil, false, err
		}
	}
	original = snapshot
	snapshot, operations, err = legalizeVectors(snapshot, options)
	if err != nil {
		if promoted && promotionRetry(err) {
			return preparedSource(source, sourceFacts, false, options, storage)
		}
		return nil, nil, nil, nil, false, err
	}
	if snapshot != original {
		// Legalization made snapshot: the area bridge's call record
		// joins its stack areas.
		reserveStackBridge(snapshot, options)
		facts = newProgramFacts(snapshot)
	}
	return snapshot, facts, original, operations, promoted, nil
}

// Only the internal opaque snapshot can bypass validation. Raw adapters always
// seal a detached copy, so public field edits cannot leave a stale trusted bit.
func validatedSource(program ir.Input) (*ir.Program, *programFacts, error) {
	view := new(ir.Program)
	facts, err := validatedSourceInto(program, view)
	if err != nil {
		return nil, nil, err
	}
	return view, facts, nil
}

// validatedSourceInto seals program if needed and fills view with its
// borrowed storage, which the compiler only reads.
func validatedSourceInto(program ir.Input, view *ir.Program) (*programFacts, error) {
	if program == nil {
		return nil, ErrInvalidFunction
	}
	sealed, ok := program.(*ir.SealedProgram)
	if !ok {
		var err error
		sealed, err = ir.SealOwned(program.Clone())
		if err != nil {
			return nil, invalidSource(err)
		}
	}
	facts := sealed.Analysis()
	if facts == nil {
		return nil, ErrInvalidFunction
	}
	sealedView(sealed, view)
	return facts, nil
}

// threadedSource returns program with its cross-block uses threaded through
// label parameters (see threadCrossBlockValues) and its analysis. An owned
// program is rewritten in place.
//
// Threading a validated program gives a valid one, so its result is analyzed
// without validation. An owned program is promotion's output, which nothing
// has validated: its result is sealed, which validates both rewrites, and a
// failure lowers the source unpromoted. The checker build validates every
// threaded program.
func threadedSource(program *ir.Program, owned bool, storage *threadedStorage) (*ir.Program, *programFacts, error) {
	threaded, err := threadCrossBlockValues(program, owned, storage)
	if err != nil {
		return nil, nil, err
	}
	if !owned && !allocationCheckEnabled {
		facts, err := ir.Analyze(threaded)
		if err != nil {
			return nil, nil, fmt.Errorf("threading cross-block values: %w: %w", ErrInvalidFunction, err)
		}
		return threaded, facts, nil
	}
	sealed, err := ir.SealOwned(threaded)
	if err != nil {
		return nil, nil, fmt.Errorf("threading cross-block values: %w: %w", ErrInvalidFunction, err)
	}
	view := new(ir.Program)
	sealedView(sealed, view)
	return view, sealed.Analysis(), nil
}

// promotedSource seals a program from promoteVariables. A program that
// fails validation is an internal error; the caller then lowers the
// unpromoted source.
func promotedSource(program *ir.Program) (*ir.Program, *programFacts, error) {
	sealed, err := ir.SealOwned(program)
	if err != nil {
		return nil, nil, fmt.Errorf("promoting Vars: %w: %w", ErrInvalidFunction, err)
	}
	view := new(ir.Program)
	sealedView(sealed, view)
	return view, sealed.Analysis(), nil
}

func sealedView(sealed *ir.SealedProgram, view *ir.Program) {
	*view = ir.Program{
		ParameterTypes: sealed.ParameterTypes(), Finalizers: sealed.Finalizers(), Variables: sealed.Variables(), Instructions: sealed.Instructions(),
		ScopeExits: sealed.ScopeExits(), Control: sealed.Control(), Signature: viewSignature(sealed), Result: sealed.Result(),
		ResultParts: sealed.ResultParts(), StackAreas: sealed.StackAreas(), HostPointerBits: sealed.HostPointerBits(),
	}
}

// viewSignature returns a Signature equivalent to sealed's listing for a
// view that passes may seal again: its derived parameter words, which always
// fit the IR, and its result words only when they list a kind other than
// WordUnsigned, so a derived result list (the widest of returns that may
// differ in width) is derived again rather than checked as listed. The
// empty Results of a function without a result stays listed: its returns,
// or its straight-line Result, name no value (resultlessReturns).
func viewSignature(sealed *ir.SealedProgram) abi.Signature {
	sig := sealed.Signature()
	if len(sig.Results) == 0 && resultlessReturns(sealed.Control(), sealed.Result()) {
		return sig
	}
	for _, w := range sig.Results {
		if w.Kind != abi.WordUnsigned {
			return sig
		}
	}
	sig.Results = nil
	return sig
}

// resultlessReturns reports whether a valid program of control and result
// has no result: a straight-line Result or a return names no value (-1),
// which validation allows only where Signature lists empty Results. A
// function without a result and without a return (one that only tail
// calls) is not told apart from one whose Results are derived as empty.
func resultlessReturns(control *ir.Control, result int) bool {
	if control == nil {
		return result == -1
	}
	for _, step := range control.Steps {
		if !step.IsLabel && step.Term == ir.TermReturn {
			return step.Result == -1
		}
	}
	return false
}

// derivedSignature returns p's entry Signature with a nil Results derived
// as ir derives it: one WordUnsigned word per returned value of the widest
// value at its position (a 128-bit result's two halves are two 64-bit
// words), or none without a return. Its Params are listed (viewSignature).
func derivedSignature(p *ir.Program) abi.Signature {
	sig := p.Signature
	if sig.Results != nil {
		return sig
	}
	width := func(id int) uint8 {
		if id < 0 || id >= len(p.Instructions) {
			return 0
		}
		return instructionBits(p.Instructions[id])
	}
	var words []abi.Word
	add := func(result int, parts []int) {
		if len(parts) == 0 {
			parts = []int{result}
		}
		for len(words) < len(parts) {
			words = append(words, abi.Word{})
		}
		for k, id := range parts {
			words[k].Bits = max(words[k].Bits, width(id))
		}
	}
	returns := false
	if p.Control == nil {
		add(p.Result, p.ResultParts)
	} else {
		for _, step := range p.Control.Steps {
			if !step.IsLabel && step.Term == ir.TermReturn {
				returns = true
				add(step.Result, step.ResultParts)
			}
		}
		if !returns {
			add(p.Result, nil)
		}
	}
	for _, w := range words {
		if w.Bits == 0 {
			words = nil
			break
		}
	}
	if words == nil {
		words = []abi.Word{}
	}
	sig.Results = words
	return sig
}
