package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Several result words in the SSA pipeline (the baseline engine has its own,
// baseline_results.go).
//
// The pipeline's allocators and emitters place one result word at a call
// and at a return (two for a C 128-bit pair). The other words of a call or
// a Go-ABI return of several words go through spill slots that
// multiResultSource reserves: R one-word stack areas at the front of the
// program (R being the most extra words of any call or return), which the
// vector legalizer lays out as slots 0 to R-1 and which nothing else
// addresses.
//
//   - A call of several result words is selected as the call of its first
//     word, followed directly by an mCallResult for each further one. The
//     call's emission stores result k's register to slot k-1 right after the
//     call instruction, before any move the allocator places, and the
//     mCallResult loads it into the projection's register.
//   - Every Go-ABI return of several words becomes a jump to one final
//     block that takes them as label parameters, stores words 1 and up to
//     their slots and returns word 0 as a one-word function does. The
//     epilogue (multiResultLoads) then loads them from the areas into their
//     result registers, after word 0 is in place.
//
// 386 keeps them out of the SSA pipeline: its Go results are ABI0 stack
// words, which only the engine lays out (packed), as it does the packed
// narrow arguments of Go boundaries.

// mCallResult is a compile-private selected operation: Dst is result Disp of
// the call it follows, which that call's emission stored to slot Imm from
// register Variable (a physReg); Bits is the word's width.
const mCallResult = machine.SelectedHint + 1

// multiResultSource prepares program p for the SSA pipeline when a call or a
// Go-ABI return has several result words, as described above, and returns p
// otherwise. A C 128-bit return keeps its two-register path.
func multiResultSource(p *ir.Program, facts *programFacts, options compileOptions) (*ir.Program, *programFacts, error) {
	extra := 0
	goReturn := options.ABI == abi.Go
	for i := range p.Instructions {
		ins := &p.Instructions[i]
		if (ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo) && ins.Signature != nil {
			extra = max(extra, len(ins.Signature.Results)-1)
			if ins.Op == ir.OpCallC && len(ins.Signature.Results) > 1 && options.ManagedCalls {
				return nil, nil, limitf("a 128-bit C call result (two result words) in a Go-managed function, whose C calls go through a gateway that returns one word")
			}
		}
	}
	returnWords := 0
	if p.Control == nil {
		returnWords = len(p.ResultParts)
	} else {
		for _, step := range p.Control.Steps {
			if !step.IsLabel && step.Term == ir.TermReturn {
				returnWords = max(returnWords, len(step.ResultParts))
			}
		}
	}
	switch {
	case goReturn && returnWords > 1:
		extra = max(extra, returnWords-1)
	case returnWords > 1 && !cPairReturns(p):
		// Inferred halves can reach 64 bits on different paths.
		results := derivedSignature(p).Results
		if p.Signature.Results != nil || len(results) != 2 || results[0].Bits != 64 || results[1].Bits != 64 || targetArchitecture(options) == "386" {
			return nil, nil, limitf("%d result words in a %s-ABI function, which returns one word or a 128-bit integer's two 64-bit halves", returnWords, flavorName(options.ABI))
		}
	default:
		returnWords = 0
	}
	arch := targetArchitecture(options)
	if arch == "386" && options.ABI == abi.Go {
		if err := check386PackedEntry(p); err != nil {
			return nil, nil, err
		}
	}
	if extra == 0 && returnWords == 0 || arch == "wasm" {
		// Wasm calls and returns take several results as multiple values.
		return p, facts, nil
	}
	if arch == "386" {
		return nil, nil, limitf("%d result words of a call or return on 386 in the SSA pipeline, which keeps one; the baseline engine lowers them", extra+1)
	}
	if goReturn && !multipleGoResults || hasMultiGoCall(p) && !multipleGoResults {
		return nil, nil, multipleResultsUnsupported()
	}
	q := p.Clone()
	// R one-word areas at the front: the source's areas follow them.
	areas := make([]ir.StackArea, extra, extra+len(q.StackAreas))
	for k := range areas {
		areas[k] = ir.StackArea{Bytes: 8, Align: 8}
	}
	q.StackAreas = append(areas, q.StackAreas...)
	for i := range q.Instructions {
		if ins := &q.Instructions[i]; ins.Op == ir.OpStackAddress {
			ins.Imm += uint64(extra)
		}
	}
	if returnWords != 0 {
		finalReturnBlock(q, returnWords, goReturn)
	}
	sealed, err := ir.SealOwned(q)
	if err != nil {
		return nil, nil, fmt.Errorf("several result words at the SSA pipeline: %w: %w", ErrBackendLimit, err)
	}
	view := new(ir.Program)
	sealedView(sealed, view)
	return view, sealed.Analysis(), nil
}

// hasMultiGoCall reports whether p has a Go call of several result words.
func hasMultiGoCall(p *ir.Program) bool {
	for i := range p.Instructions {
		if ins := &p.Instructions[i]; ins.Op == ir.OpCallGo && ins.Signature != nil && len(ins.Signature.Results) > 1 {
			return true
		}
	}
	return false
}

// check386PackedEntry rejects a 386 Go entry whose narrow parameters share a
// stack word, which ABI0 packs and only the engine reads (go386Offsets).
func check386PackedEntry(p *ir.Program) error {
	var bits []uint8
	for i := range p.Instructions {
		if ins := &p.Instructions[i]; ins.Op == ir.OpParam {
			// engineOnlyProgram reads a native width as 386's.
			bits = append(bits, native386Bits(instructionBits(*ins)))
		}
	}
	offsets, _, _ := go386Offsets(bits, nil, nil, nil)
	for k, off := range offsets {
		if go386SharedWord(off, bits[k], offsets, bits) {
			return limitf("386 Go parameters %d (%d bits) share a stack word in Go's ABI0 frame, which the SSA pipeline does not read; the baseline engine does", k, bits[k])
		}
	}
	return nil
}

// finalReturnBlock joins returns at their inferred widths. A C pair
// returns directly. Go returns word 0 after storing the rest in slots.
func finalReturnBlock(q *ir.Program, words int, goReturn bool) {
	if q.Control == nil {
		q.Control = &ir.Control{
			Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
			Steps: []ir.ControlStep{{IsLabel: true}, {Term: ir.TermReturn, End: len(q.Instructions), LeaveEnd: len(q.ScopeExits), Arity: programParams(q),
				Result: q.Result, ResultParts: q.ResultParts, To: -1, Other: -1}},
		}
		q.Result, q.ResultParts = -1, nil
	}
	c := q.Control
	widths := make([]uint8, words)
	for _, step := range c.Steps {
		if !step.IsLabel && step.Term == ir.TermReturn {
			for k, id := range step.ResultParts {
				widths[k] = max(widths[k], instructionBits(q.Instructions[id]))
			}
		}
	}
	label := resultLabel(c, widths)
	leaves := len(q.ScopeExits)
	for i := range c.Steps {
		step := &c.Steps[i]
		if step.IsLabel || step.Term != ir.TermReturn {
			continue
		}
		step.Term, step.To, step.Args = ir.TermJump, label, step.ResultParts
		step.Result, step.ResultParts = 0, nil
		// Only inferred signatures can have unequal widths. Widen in a
		// separate block so the original instruction IDs stay unchanged.
		for k, id := range step.Args {
			if instructionBits(q.Instructions[id]) != widths[k] {
				widenReturn(q, step, label, widths)
				break
			}
		}
	}
	start := len(q.Instructions)
	for k, w := range widths {
		q.Instructions = append(q.Instructions, ir.Instruction{Op: ir.OpLabelParam, Imm: uint64(k), Bits: w})
	}
	if !goReturn {
		c.Steps = append(c.Steps, ir.ControlStep{IsLabel: true, Label: label},
			ir.ControlStep{Term: ir.TermReturn, Start: start, End: len(q.Instructions), LeaveStart: leaves, LeaveEnd: leaves, Result: start, ResultParts: []int{start, start + 1}, To: -1, Other: -1})
		return
	}
	for k := 1; k < words; k++ {
		address := len(q.Instructions)
		q.Instructions = append(q.Instructions, ir.Instruction{Op: ir.OpStackAddress, Imm: uint64(k - 1)})
		// The slots are word-aligned.
		store := ir.Instruction{Op: ir.OpStore64, A: address, B: start + k}
		switch widths[k] {
		case 8:
			store.Op, store.Bits = ir.OpStore8, 8
		case 16:
			store.Op, store.Bits, store.Aligned = ir.OpStore16, 16, true
		case 32:
			store.Op, store.Bits, store.Aligned = ir.OpStore32, 32, true
		}
		q.Instructions = append(q.Instructions, store)
	}
	c.Steps = append(c.Steps, ir.ControlStep{IsLabel: true, Label: label},
		ir.ControlStep{Term: ir.TermReturn, Start: start, End: len(q.Instructions), LeaveStart: leaves, LeaveEnd: leaves, Result: start, To: -1, Other: -1})
	if q.Signature.Results != nil {
		q.Signature.Results = q.Signature.Results[:1:1]
	}
}

func resultLabel(c *ir.Control, widths []uint8) int {
	label := len(c.Labels)
	c.Labels = append(c.Labels, true)
	c.LabelScopes = append(c.LabelScopes, 0)
	c.Params = append(c.Params, len(widths))
	c.ParamBits = append(c.ParamBits, widths)
	if len(c.ParamTypes) != 0 {
		types := make([]ir.Type, len(widths))
		for k, w := range widths {
			types[k] = ir.Scalar(w)
		}
		c.ParamTypes = append(c.ParamTypes, types)
	}
	return label
}

func widenReturn(q *ir.Program, step *ir.ControlStep, label int, widths []uint8) {
	c := q.Control
	from := make([]uint8, len(widths))
	args := make([]int, len(widths))
	start := len(q.Instructions)
	for k, id := range step.Args {
		from[k] = instructionBits(q.Instructions[id])
		args[k] = len(q.Instructions)
		q.Instructions = append(q.Instructions, ir.Instruction{Op: ir.OpLabelParam, Imm: uint64(k), Bits: from[k]})
	}
	for k, w := range widths {
		if from[k] < w {
			q.Instructions = append(q.Instructions, ir.Instruction{Op: ir.OpCastUnsigned, A: args[k], Bits: w})
			args[k] = len(q.Instructions) - 1
		}
	}
	step.To = resultLabel(c, from)
	leaves := len(q.ScopeExits)
	c.Steps = append(c.Steps, ir.ControlStep{IsLabel: true, Label: step.To},
		ir.ControlStep{Term: ir.TermJump, Start: start, End: len(q.Instructions), LeaveStart: leaves, LeaveEnd: leaves, To: label, Other: -1, Args: args})
}

// multiResultLoads returns the instructions that load an entry's result
// words 1 and up from slots 0 and up into their result registers, after the
// first word is in place; nil for an entry of one result word.
func multiResultLoads(target machineTarget, options compileOptions) ([]physicalInsn, error) {
	sig := options.signature
	if len(sig.Results) < 2 || options.ABI != abi.Go {
		return nil, nil
	}
	layout, err := abi.ClassifyEntry(target.Architecture(), abi.Go, sig)
	if err != nil {
		return nil, limitf("%d result words in a Go-ABI function on %s, beyond the words its convention returns in registers", len(sig.Results), target.Architecture())
	}
	loads := make([]physicalInsn, 0, len(sig.Results)-1)
	for k := 1; k < len(sig.Results); k++ {
		reg, ok := resultPhysical(target, abi.SingleRegister(layout.Results[k]))
		if !ok {
			return nil, ErrBackendLimit
		}
		// The final block stored the word to its stack area: an
		// ordinary load from the area's address, which the call target
		// register (no result's) holds. A float word goes through it to
		// the FP register's own form (a binary32 NaN-boxed on riscv64, in
		// double format on ppc64le).
		temp := target.CallTargetRegister()
		loads = append(loads, physicalInsn{Op: pSlotAddress, A: temp, Slot: k - 1})
		if !backend.IsVectorRegister(reg) {
			loads = append(loads, physicalInsn{Op: pLoadOffset, A: reg, B: temp})
			continue
		}
		loads = append(loads, physicalInsn{Op: pLoadOffset, A: temp, B: temp},
			physicalInsn{Op: machine.OpFloatMove, Bits: sig.Results[k].Bits, A: reg, B: temp})
	}
	return loads, nil
}

// resultPhysical returns the register an abi register name denotes on
// target, general or FP.
func resultPhysical(target interface{ Architecture() string }, name string) (physReg, bool) {
	if reg, ok := physicalRegistersByArchitecture[target.Architecture()][name]; ok {
		return reg, true
	}
	return floatRegisterNamed(target.Architecture(), name)
}

// callResultRegisters returns the registers in which call ins's result
// words 1 and up arrive on target.
func callResultRegisters(target interface{ Architecture() string }, ins *ir.Instruction) ([]physReg, error) {
	if target.Architecture() == "386" {
		return nil, limitf("%d result words of a call on 386 in the SSA pipeline, which keeps one; the baseline engine lowers them", len(ins.Signature.Results))
	}
	if target.Architecture() == "wasm" {
		// A Wasm call leaves its results on the stack, which the emitter
		// takes for the mCallResults (wasm_emit.go).
		return make([]physReg, len(ins.Signature.Results)-1), nil
	}
	flavor := abi.C
	if ins.Op == ir.OpCallGo {
		flavor = abi.Go
	}
	if flavor == abi.Go && !multipleGoResults {
		return nil, multipleResultsUnsupported()
	}
	effect, err := PreflightCall(abi.CallSpec{Architecture: target.Architecture(), Kind: abi.FunctionCall, ABI: flavor, Signature: abi.Signature{Results: ins.Signature.Results}})
	if err != nil {
		return nil, err
	}
	regs := make([]physReg, len(ins.Signature.Results)-1)
	for k := range regs {
		reg, ok := resultPhysical(target, effect.ResultRegisters[k+1])
		if !ok {
			return nil, ErrBackendLimit
		}
		regs[k] = reg
	}
	return regs, nil
}

// spillCallResults stores the further result words of the call at
// position of program, which its mCallResults list, to their slots: right
// after the call, before anything else writes their registers.
func spillCallResults(emitter machineEmitter, target machineTarget, program *machineProgram, position int) {
	for _, ins := range program.Instructions[position+1:] {
		if ins.Op != mCallResult {
			return
		}
		reg := physReg(ins.Variable)
		switch {
		case backend.IsVectorRegister(reg) && ins.Bits == 32:
			// A binary32's bits, out of the FP register's form, through
			// the call target register, which holds no result.
			temp := target.CallTargetRegister()
			emitter.(*physicalEmitter).append(physicalInsn{Op: machine.OpFloatMove, Bits: 32, A: temp, B: reg})
			emitter.spill(temp, int(ins.Imm))
		case backend.IsVectorRegister(reg):
			emitHomeSpill(emitter, reg, int(ins.Imm), 64)
		default:
			emitter.spill(reg, int(ins.Imm))
		}
	}
}

// engineOnlyProgram reports whether validated program p is one the SSA
// pipeline cannot lower on architecture for an entry of flavor, which the
// baseline engine lowers at both tiers: on 386, a call or a Go-ABI return
// of several result words, or Go words packed in ABI0 (narrow Go-ABI
// parameters or Go call arguments that share a stack word). p may have
// native widths, which are 32 bits there.
func engineOnlyProgram(p *ir.Program, architecture string, flavor abi.Flavor) bool {
	if architecture != "386" {
		return false
	}
	if flavor == abi.Go && (check386PackedEntry(p) != nil || len(p.ResultParts) > 1) {
		return true
	}
	if p.Control != nil && flavor == abi.Go {
		for _, step := range p.Control.Steps {
			if !step.IsLabel && step.Term == ir.TermReturn && len(step.ResultParts) > 1 {
				return true
			}
		}
	}
	for i := range p.Instructions {
		ins := &p.Instructions[i]
		if ins.Op != ir.OpCallGo && ins.Op != ir.OpCallC {
			continue
		}
		if ins.Signature != nil && len(ins.Signature.Results) > 1 {
			return true
		}
		if ins.Op == ir.OpCallGo {
			bits := make([]uint8, len(ins.Args)-1)
			for k, id := range ins.Args[1:] {
				bits[k] = native386Bits(instructionBits(p.Instructions[id]))
			}
			if validate386GoSubwords(bits) != nil {
				return true
			}
		}
	}
	return false
}

// native386Bits is bits on 386: a native width is 32 bits.
func native386Bits(bits uint8) uint8 {
	if bits == ir.NativeWidth {
		return 32
	}
	return bits
}

// engineOnlyInput is engineOnlyProgram for a program not yet validated:
// false for one that does not validate, whose error lowering reports.
func engineOnlyInput(program ir.Input, architecture string, flavor abi.Flavor) bool {
	if architecture != "386" || program == nil {
		return false
	}
	var view ir.Program
	if _, err := validatedSourceInto(program, &view); err != nil {
		return false
	}
	return engineOnlyProgram(&view, architecture, flavor)
}

// cPairReturns reports whether every return of p with several values returns
// a 128-bit integer's two 64-bit halves.
func cPairReturns(p *ir.Program) bool {
	pair := func(parts []int) bool {
		return len(parts) == 0 || len(parts) == 2 && instructionBits(p.Instructions[parts[0]]) == 64 && instructionBits(p.Instructions[parts[1]]) == 64
	}
	if p.Control == nil {
		return pair(p.ResultParts)
	}
	for _, step := range p.Control.Steps {
		if !step.IsLabel && step.Term == ir.TermReturn && !pair(step.ResultParts) {
			return false
		}
	}
	return true
}
