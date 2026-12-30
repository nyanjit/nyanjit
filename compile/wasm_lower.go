package compile

import (
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmPointerBits is WebAssembly's pointer width: linear memory 0 is
// addressed by an i32, so NativeWidth resolves to 32, as on 386.
const wasmPointerBits = 32

// wasmMaxLocals is the most locals a function may declare: V8's limit, and
// other engines'.
const wasmMaxLocals = 50000

// wasmSelection is selection's view of WebAssembly: backend/target/wasm's
// policy, and the population count, which every profile has.
type wasmSelection struct{ targetwasm.Policy }

func (wasmSelection) onesCountNative(uint8) bool { return true }

// floatIntrinsic answers floatIntrinsicTarget: floor, ceil, trunc and
// nearest are FFloor, FCeil, FTrunc and FRoundToEven exactly, at both
// formats, and copysign is FCopySign. FRound, which rounds half away from
// zero, has no instruction; the emitter gives it an exact short form of
// trunc and copysign (wasmEmitter.roundHalfAway).
func (wasmSelection) floatIntrinsic(id intrinsic.ID, _ uint8) bool {
	switch id {
	case intrinsic.FFloor, intrinsic.FCeil, intrinsic.FTrunc, intrinsic.FRound, intrinsic.FRoundToEven, intrinsic.FCopySign:
		return true
	}
	return false
}

// wasmUnit is a WebAssembly unit's lowering: the function body, its
// locals and body bytes with their relocations, and what Template needs.
type wasmUnit struct {
	body           wasmBody
	report         abi.EmissionReport
	code           []byte
	relocations    []machine.Relocation
	arity          int
	parameterTypes []reflect.Type
	finalizers     backend.Finalizers
	listingOnce    sync.Once
	listing        string
	templateOnce   sync.Once
	template       *execution.Template
}

// lowerWasm lowers program for WebAssembly, at either tier: the baseline
// engine has no form before register allocation, so both tiers use this
// emitter, beside lowerSSA, and give the same code (design section 3,
// "Tiers", Q2). It shares lowerSSA's front up to selection (sealing, the
// math expansions, symbol binding, the legalizer and cross-block threading)
// without Var promotion, since a Var's home is a local, and selects every
// block with the Wasm policy (wasmSelection); wasmEmitter and the
// stackifier write the body.
func lowerWasm(t Target, program ir.Input, f Func) (*Unit, error) {
	r := t.resolved()
	if err := checkWasmLowering(program, f, r.cpu); err != nil {
		return nil, err
	}
	resolved, err := resolveInput(program, wasmPointerBits, f.Constants)
	if err != nil {
		return nil, err
	}
	sel := wasmSelection{Policy: targetwasm.NewPolicy(r.cpu)}
	if containsMath(resolved.Instructions()) {
		q := resolved.Clone()
		if err := expandMathSource(q, f.MathNaN, sel); err != nil {
			return nil, err
		}
		if resolved, err = ir.SealOwned(q); err != nil {
			return nil, invalidSource(err)
		}
	}
	program = forwardIdentityCasts(foldConstExtensions(resolved))
	if len(f.Constants) != 0 {
		bound, err := bindSymbols(program, f.Constants, wasmPointerBits, f.MathNaN, sel)
		if err != nil {
			return nil, err
		}
		program = bound
	}
	options := r.options(f)
	options.floatIntrinsics = sel
	input, err := inputForLowering(program, false, options)
	if err != nil {
		return nil, err
	}
	defer input.release()
	sig := derivedSignature(input.origin)
	if len(sig.Results) == 0 && input.origin.Signature.Results == nil && hasTailCall(input.origin) {
		// A function that only leaves through tail calls returns its
		// callee's 64-bit integer result (ir.TermTailCall), and a Wasm tail
		// call needs the callee's results to be the caller's.
		sig.Results = []abi.Word{{Kind: abi.WordUnsigned, Bits: 64}}
	}
	options.setEntry(sig)
	if err := validateEntrySignature(options.signature, options); err != nil {
		return nil, err
	}
	if len(options.signature.Params) != input.arity {
		return nil, fmt.Errorf("wasm: %d entry words for %d parameters: %w", len(options.signature.Params), input.arity, ErrInvalidFunction)
	}
	e, err := emitWasm(input, options, sel)
	if err != nil {
		return nil, err
	}
	if n := len(e.body.locals); n > wasmMaxLocals {
		return nil, limitf("%d locals in a wasm function, above the engines' %d", n, wasmMaxLocals)
	}
	assembler := targetwasm.NewByteAssembler()
	e.body.render(assembler)
	if err := assembler.Err(); err != nil {
		return nil, fmt.Errorf("wasm: encoding: %w: %w", err, ErrInvalidFunction)
	}
	code := assembler.Bytes()
	sig = options.signature.Clone()
	report := abi.EmissionReport{
		CPU: r.cpu.Profile(), Architecture: "wasm", ABI: abi.C, Stack: options.Stack, StackPointer: options.StackPointer,
		Signature:         sig,
		ArgumentRegisters: make([]string, len(sig.Params)), ArgumentLocations: make([]abi.ValueLocation, len(sig.Params)),
		ResultRegisters: make([]string, len(sig.Results)), ResultLocations: make([]abi.ValueLocation, len(sig.Results)),
		ExplicitMemoryReads: e.reads, ExplicitMemoryWrites: e.writes,
		MayReadMemory: e.reads || e.calls, MayWriteMemory: e.writes || e.calls,
		HasFunctionCalls: e.calls, FPStatusModified: e.floats || e.calls,
		CodeBytes: len(code),
	}
	u := &Unit{options: options, boundary: boundaryExternal, wasm: &wasmUnit{
		body: e.body, report: report, code: code, relocations: assembler.Relocations(), arity: input.arity,
		parameterTypes: slices.Clone(input.origin.ParameterTypes), finalizers: input.origin.Finalizers,
	}}
	u.view = abi.ReportOf(report)
	return u, nil
}

// text renders the unit's body as WebAssembly text.
func (w *wasmUnit) text() string {
	w.listingOnce.Do(func() {
		a := targetwasm.NewTextAssembler()
		w.body.render(a)
		w.listing = a.String()
	})
	return w.listing
}

// executable returns the unit's template: its body bytes and relocations,
// which a module writer takes (backend/target/wasm), and which never bind.
func (w *wasmUnit) executable(u *Unit) *execution.Template {
	w.templateOnce.Do(func() {
		emission := emissionTemplate{Bytes: w.code, Report: w.report, Relocations: w.relocations}
		w.template = newExecutableTemplate(emission, u.view, w.arity, w.parameterTypes, w.finalizers, abi.C, false, false, true, nil, nil, false, false)
	})
	return w.template
}

// emitWasm lowers input's blocks into a function body.
func emitWasm(input *loweringInput, options compileOptions, sel wasmSelection) (*wasmEmitter, error) {
	e := &wasmEmitter{
		options: options, next: -1, fp: -1, results: options.signature.Results,
		vars: map[wasmVarPart]int{}, varTypes: map[wasmVarPart]targetwasm.ValType{}, varBits: map[wasmVarPart]uint8{},
	}
	for _, w := range options.signature.Params {
		e.body.params = append(e.body.params, wasmWordType(w))
	}
	e.captures = map[uint64][]wasmVarPart{}
	for v, variable := range input.source.Variables {
		if !variable.Immutable {
			continue
		}
		parts := 1
		if variable.Type == ir.Scalar(128) {
			parts = 2
		}
		for part := range parts {
			e.captures[uint64(variable.Region)] = append(e.captures[uint64(variable.Region)], wasmVarPart{v, part})
		}
	}
	if err := e.selectBlocks(input, sel); err != nil {
		return nil, err
	}
	e.typeValues()
	for block := range e.blocks {
		if err := e.typeBlock(block); err != nil {
			return nil, err
		}
	}
	// Each parameter and Var part has a local of its own.
	e.paramLocals = make([][]int, len(e.blocks))
	for block, types := range e.paramTypes {
		for _, t := range types {
			e.paramLocals[block] = append(e.paramLocals[block], e.newLocal(t))
		}
	}
	parts := make([]wasmVarPart, 0, len(e.varTypes))
	for part := range e.varTypes {
		parts = append(parts, part)
	}
	slices.SortFunc(parts, func(a, b wasmVarPart) int {
		if a.variable != b.variable {
			return a.variable - b.variable
		}
		return a.part - b.part
	})
	for _, part := range parts {
		e.vars[part] = e.newLocal(e.varTypes[part])
	}
	succ := make([][]int, len(e.blocks))
	switches := make([]bool, len(e.blocks))
	for block := range e.blocks {
		for _, edge := range e.blocks[block].edges {
			succ[block] = append(succ[block], edge.to)
		}
		switches[block] = e.blocks[block].step.Term == ir.TermSwitch
	}
	g := newWasmGraph(succ, switches)
	// The frame's size bounds the stack slot folds of planBlock.
	if err := e.enterFrame(len(input.source.StackAreas)); err != nil {
		return nil, err
	}
	for _, block := range g.rpo {
		e.planBlock(block)
	}
	var err error
	if g.reducible() {
		err = e.structured(g)
	} else {
		err = e.dispatch(g)
	}
	if err != nil {
		return nil, err
	}
	// Every path has left through a return or a branch; the validator
	// does not know that the end is unreachable.
	e.op(targetwasm.Unreachable)
	if wasmStackifyEnabled {
		e.body.code = wasmStackifyCode(e.body.code)
		e.body.compactLocals()
	}
	return e, nil
}

// selectBlocks builds e's blocks from input's control steps, or one block
// for a program without control flow, and selects each.
func (e *wasmEmitter) selectBlocks(input *loweringInput, sel wasmSelection) error {
	if input.control == nil {
		step := ir.ControlStep{Term: ir.TermReturn, Result: input.result, ResultParts: input.resultParts, End: len(input.code)}
		segment := builderSegment{ops: input.code, leaves: input.leaves, arity: input.arity, result: input.result, resultParts: input.resultParts}
		e.blocks = []wasmCodeBlock{{step: step, segment: segment}}
		e.paramBits, e.paramTypes, e.paramVector = [][]uint8{nil}, [][]targetwasm.ValType{nil}, [][]bool{nil}
		return e.selectBlock(0, sel)
	}
	c := input.control
	blockOf := make([]int, len(c.Labels))
	count := 0
	for _, step := range c.Steps {
		if step.IsLabel {
			blockOf[step.Label] = count
		} else {
			count++
		}
	}
	e.blocks = make([]wasmCodeBlock, 0, count)
	e.paramBits = make([][]uint8, count)
	e.paramTypes = make([][]targetwasm.ValType, count)
	e.paramVector = make([][]bool, count)
	for _, step := range c.Steps {
		if step.IsLabel {
			if b := blockOf[step.Label]; b < count && e.paramBits[b] == nil && len(c.ParamBits[step.Label]) != 0 {
				e.paramBits[b] = c.ParamBits[step.Label]
				if len(c.ParamTypes) != 0 {
					// A 128-bit vector piece is a v128 parameter.
					e.paramVector[b] = make([]bool, len(c.ParamBits[step.Label]))
					for i, t := range c.ParamTypes[step.Label] {
						e.paramVector[b][i] = t.Kind == ir.VectorKind
					}
				}
			}
		}
	}
	target := func(label int) (int, error) {
		if label < 0 || label >= len(blockOf) || blockOf[label] >= count {
			return 0, fmt.Errorf("wasm: an edge to label %d, which starts no block: %w", label, ErrInvalidFunction)
		}
		return blockOf[label], nil
	}
	rebase := func(ids []int, start int) []int {
		out := make([]int, len(ids))
		for i, id := range ids {
			out[i] = id - start
		}
		return out
	}
	var arena segmentArena
	for _, step := range c.Steps {
		if step.IsLabel {
			continue
		}
		var predicate *ir.PredicateExpr
		if step.Term == ir.TermBranch {
			var err error
			if predicate, err = foldControlConstants(step.Predicate, input.code); err != nil {
				return err
			}
		}
		b := wasmCodeBlock{step: step, segment: input.controlSegment(step, predicate, &arena)}
		if predicate != nil {
			b.predicate = ir.RebasePredicate(predicate, step.Start)
		}
		var outs []wasmOut
		switch step.Term {
		case ir.TermJump:
			outs = append(outs, wasmOut{step.To, step.Args})
		case ir.TermBranch:
			outs = append(outs, wasmOut{step.To, step.Args}, wasmOut{step.Other, step.OtherArgs})
		case ir.TermSwitch:
			for _, label := range step.Cases {
				outs = append(outs, wasmOut{label, step.Args})
			}
			outs = append(outs, wasmOut{step.To, step.Args})
		case ir.TermReturn, ir.TermTailCall:
		default:
			return wasmUnsupported("terminator %d", step.Term)
		}
		for _, out := range outs {
			to, err := target(out.label)
			if err != nil {
				return err
			}
			if len(out.args) != len(e.paramBits[to]) {
				return fmt.Errorf("wasm: an edge of %d arguments to a block of %d parameters: %w", len(out.args), len(e.paramBits[to]), ErrInvalidFunction)
			}
			b.edges = append(b.edges, wasmEdge{to: to, args: rebase(out.args, step.Start)})
		}
		e.blocks = append(e.blocks, b)
		if err := e.selectBlock(len(e.blocks)-1, sel); err != nil {
			return err
		}
	}
	return nil
}

// wasmOut is one way out of a step: its label and arguments.
type wasmOut struct {
	label int
	args  []int
}

// selectBlock selects block's segment.
func (e *wasmEmitter) selectBlock(block int, sel wasmSelection) error {
	b := &e.blocks[block]
	s := &b.segment
	exports := s.exports
	if len(s.resultParts) > 1 {
		exports = append(slices.Clone(exports), s.resultParts[1:]...)
	}
	program, err := selectProgramBuffers(s.ops, s.leaves, s.arity, s.result, exports, abi.MaxArgumentsFor("wasm"), sel, nil)
	if err != nil {
		return err
	}
	b.program = program
	b.types = make([]targetwasm.ValType, len(program.Values))
	// The k-th selected call is the segment's k-th OpCallC: selection
	// schedules calls in their order.
	var calls []int
	for i := range s.ops {
		if s.ops[i].Op == ir.OpCallC {
			calls = append(calls, i)
		}
	}
	b.calls = map[int]int{}
	for i := range program.Instructions {
		if program.Instructions[i].Op == machine.SelectedCallC {
			if len(calls) == 0 {
				return fmt.Errorf("wasm: a selected call without its OpCallC: %w", ErrInvalidFunction)
			}
			b.calls[i], calls = calls[0], calls[1:]
		}
	}
	return nil
}

// typeValues chooses the types of the block parameters and Var parts: a
// float type when every value they receive is a float of their width (or a
// constant), the integer one otherwise. It starts from the float type and
// demotes to a fixed point, since a parameter can receive another.
func (e *wasmEmitter) typeValues() {
	candidate := func(bits uint8) targetwasm.ValType {
		switch bits {
		case 32:
			return targetwasm.F32
		case 64, 0:
			return targetwasm.F64
		}
		return targetwasm.I32
	}
	for block, bits := range e.paramBits {
		e.paramTypes[block] = make([]targetwasm.ValType, len(bits))
		for i, w := range bits {
			e.paramTypes[block][i] = candidate(w)
			if i < len(e.paramVector[block]) && e.paramVector[block][i] {
				e.paramTypes[block][i] = targetwasm.V128
			}
		}
	}
	for block := range e.blocks {
		for _, in := range e.blocks[block].program.Instructions {
			if in.Op == machine.SelectedHomeGet || in.Op == machine.SelectedHomeSet {
				part := wasmVarPart{in.Variable, int(in.Imm)}
				if _, ok := e.varTypes[part]; !ok {
					bits := in.Bits
					if bits == 0 {
						bits = 64
					}
					e.varBits[part] = bits
					e.varTypes[part] = candidate(bits)
					if in.Type.Kind == ir.VectorKind {
						e.varTypes[part] = targetwasm.V128
					}
				}
			}
		}
	}
	demote := func(t *targetwasm.ValType, bits uint8, received targetwasm.ValType) bool {
		if received == 0 || received == *t || !wasmFloat(*t) {
			return false
		}
		*t = wasmIntType(bits)
		return true
	}
	for changed := true; changed; {
		changed = false
		for block := range e.blocks {
			// Types that fail here fail again in the caller's pass.
			_ = e.typeBlock(block)
		}
		for block := range e.blocks {
			b := &e.blocks[block]
			for _, edge := range b.edges {
				for i, arg := range edge.args {
					if demote(&e.paramTypes[edge.to][i], e.paramBits[edge.to][i], e.typeOf(block, arg)) {
						changed = true
					}
				}
			}
			for _, in := range b.program.Instructions {
				switch {
				case in.Op == machine.SelectedHomeSet:
					part := wasmVarPart{in.Variable, int(in.Imm)}
					t := e.varTypes[part]
					if demote(&t, e.varBits[part], e.typeOf(block, in.A)) {
						e.varTypes[part], changed = t, true
					}
				case in.Op == machine.SelectedHomeBoundary && in.Arithmetic == ir.OpScopeEnter:
					for k, part := range e.captures[in.Imm] {
						t, ok := e.varTypes[part]
						if ok && k < len(in.Args) && demote(&t, e.varBits[part], e.typeOf(block, in.Args[k])) {
							e.varTypes[part], changed = t, true
						}
					}
				}
			}
		}
	}
}
