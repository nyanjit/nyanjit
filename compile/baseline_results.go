package compile

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Several result words at the baseline tier: a Go-ABI call or function with
// more than one result word, and the two words of a 128-bit C result.
//
// A call of several result words is followed by an OpCallResult record for
// each further word (validated as the IR requires). The call binds every
// live result to the register (or, on 386, the stack offset) its effect
// gives it right after the call instruction, before anything else may
// write those registers, and the OpCallResult records emit nothing. A
// return of several values moves them to the entry's result locations as
// one parallel move. The result registers of these calls and returns never
// hold pinned Vars or vector constants (multiResultRegisters), whose reloads
// after a call would overwrite a result before it is bound.

// bMultiCall is a call of several result words: its record and Signature.
type bMultiCall struct {
	rec uint32
	sig abi.Signature
}

// listedSignature returns the Signature call record i lists, or nil.
func (e *baselineEngine) listedSignature(i uint32) *abi.Signature {
	k, ok := slices.BinarySearchFunc(e.multiCalls, i, func(c bMultiCall, i uint32) int { return cmp.Compare(c.rec, i) })
	if !ok {
		return nil
	}
	return &e.multiCalls[k].sig
}

// multiCall returns the Signature of call record i when it returns several
// words, or nil.
func (e *baselineEngine) multiCall(i uint32) *abi.Signature {
	if sig := e.listedSignature(i); sig != nil && len(sig.Results) > 1 {
		return sig
	}
	return nil
}

// callResultRecord checks OpCallResult ins (record id, r, of block b): it
// directly follows its call A and the call's earlier results, in its block,
// and has its result word's width. r.x holds the call's record.
func (e *baselineEngine) callResultRecord(id int, ins *ir.Instruction, r *bRec, b int32) error {
	call := id - int(ins.Imm)
	if ins.Imm == 0 || ins.A != call || call < 0 || e.vblock[call] != uint32(b) {
		return baselineInvalid(id, ins.Op, "call result %d does not directly follow its call %d", ins.Imm, ins.A)
	}
	sig := e.multiCall(uint32(call))
	if c := &e.recs[call]; c.op != ir.OpCallC && c.op != ir.OpCallGo || sig == nil || ins.Imm >= uint64(len(sig.Results)) {
		return baselineInvalid(id, ins.Op, "call result %d names no result of call %d", ins.Imm, call)
	}
	if w := sig.Results[ins.Imm]; w.Bits != r.bits {
		return baselineInvalid(id, ins.Op, "call result %d has %d bits; the call's Signature lists %d", ins.Imm, r.bits, w.Bits)
	}
	r.x = uint32(call)
	return nil
}

// returnParts returns the values of block blk's return of several result
// words, result first, or nil for a return of one value.
func (e *baselineEngine) returnParts(blk *bBlock) []uint32 {
	if blk.nRes == 0 {
		return nil
	}
	return e.args[blk.resStart : blk.resStart+uint32(blk.nRes)]
}

// multiCallEffect returns the effect of call record r of several result
// words, signature sig: the convention's effect for its arguments (as
// baselineCall gives it) with sig's results placed.
func (e *baselineEngine) multiCallEffect(r *bRec, kind abi.CallKind, flavor abi.Flavor, floats floatPassing, sig *abi.Signature) (abi.CallEffect, error) {
	if flavor == abi.Go && !multipleGoResults {
		return abi.CallEffect{}, multipleResultsUnsupported()
	}
	if flavor == abi.C && e.target.architecture == "386" {
		return abi.CallEffect{}, limitf("a 128-bit C call result (two 64-bit result words) on 386, which returns at most 64 bits")
	}
	spec := callSpec(e.target.architecture, kind, flavor, int(r.n)-1, e.callWords(r), floats)
	if e.target.architecture == "386" && flavor == abi.Go {
		// ABI0 packs narrow words: the layout takes their widths.
		spec.Signature.Params = sig.Params
	}
	spec.Signature.Results = sig.Results
	effect, err := PreflightCall(spec)
	if err != nil {
		return effect, err
	}
	return effect, nil
}

// callWords returns the native words of call record r's arguments on 386,
// nil elsewhere.
func (e *baselineEngine) callWords(r *bRec) []int {
	if e.target.architecture != "386" {
		return nil
	}
	args := e.args[r.x+1 : r.x+uint32(r.n)]
	words := make([]int, len(args))
	for k, v := range args {
		words[k] = i386Words(e, v)
	}
	return words
}

// resultsClobbered reports whether a custom effect lists among its clobbers
// every register its results arrive in, a float result's among its FP
// clobbers: a call of several result words (resultClobbered for one).
func resultsClobbered(effect *abi.CallEffect, results []abi.Word) bool {
	for k, w := range results {
		if k >= len(effect.ResultLocations) {
			return false
		}
		name := abi.SingleRegister(effect.ResultLocations[k])
		if name == "" {
			continue // a 386 Go result in the call area
		}
		listed := slices.Contains(effect.ClobberedRegisters, name) || w.Kind == abi.WordFloat && slices.Contains(effect.ClobberedFPRegisters, name)
		if !listed {
			return false
		}
	}
	return true
}

// bindCallResults binds the live results of call record i (r) of several
// result words, signature sig, to the registers effect places them in,
// right after the call. Integer words and binary64 words in allocatable
// registers stay where they arrive; a binary32 word moves through
// pkFloatABI to a general register and a word in a register the engine
// does not allocate to one it does, chosen away from the other results'
// registers. A narrow integer result is zero-extended, as a call's value
// is.
func (e *baselineEngine) bindCallResults(i uint32, r *bRec, effect *abi.CallEffect, sig *abi.Signature) error {
	a := &e.alloc
	n := len(sig.Results)
	var regs [32]int8
	lock := uint64(0)
	for k := range n {
		name := ""
		if k < len(effect.ResultRegisters) {
			name = effect.ResultRegisters[k]
		}
		reg, ok := e.arch.register(name)
		if !ok {
			return ErrBackendLimit
		}
		regs[k], lock = reg, lock|regBit(reg)
	}
	moved := uint64(0)
	for k := range n {
		v, w := i+uint32(k), sig.Results[k]
		if a.vs[v].next == noValue {
			continue
		}
		if w.Kind == abi.WordFloat && w.Bits == 32 || e.m.allocatable&regBit(regs[k]) == 0 {
			moved |= 1 << k
			continue
		}
		e.bind(v, regs[k])
	}
	for k := range n {
		v, w := i+uint32(k), sig.Results[k]
		if moved&(1<<k) == 0 {
			continue
		}
		switch {
		case w.Kind == abi.WordFloat && w.Bits == 32:
			d := e.def(v, bankGP, lock)
			e.put(bPhys{k: pkFloatABI, w: 32, a: d, b: regs[k]})
			a.used |= regBit(d) | regBit(e.m.scratchFP)
		default:
			d := e.def(v, regBank(regs[k]), lock)
			e.put(bPhys{k: pkMove, w: 64, a: d, b: regs[k]})
			a.used |= regBit(d)
		}
	}
	for k := range n {
		v, w := i+uint32(k), sig.Results[k]
		if a.vs[v].next == noValue {
			continue
		}
		if w.Kind != abi.WordFloat && w.Bits < 64 && !e.lowBitsOnly(v) && !e.zeroExtendedCall(r, false) {
			reg := a.vs[v].reg
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: w.Bits, a: reg, b: reg, d: 64})
		}
		e.defined(v)
	}
	return nil
}

// returnResults moves the values of a return of several result words to
// the entry's result registers (multiResults), as one parallel move: a
// float word's value to its FP register, converting as the float passing
// of one result does.
func (e *baselineEngine) returnResults(parts []uint32) error {
	f := &e.floatEntry
	if len(parts) != len(f.results) {
		return baselineInvalid(-1, 0, "a return of %d values for %d result words", len(parts), len(f.results))
	}
	for k, v := range parts {
		dst := f.results[k]
		if f.resultFloat&(1<<k) != 0 {
			e.addFloatMove(int16(dst), v, e.floatMoveFlags(dst, v, false))
		} else {
			e.addMove(int16(dst), v)
		}
		e.alloc.used |= regBit(dst)
	}
	e.resolveMoves()
	// Widen after the parallel move, when no other result still
	// needs the source register.
	for k, v := range parts {
		if bits := e.valueBits(v); bits < e.options.signature.Results[k].Bits {
			dst := f.results[k]
			e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: bits, a: dst, b: dst, d: 64})
		}
	}
	return nil
}

// multipleResultsUnsupported is the error for a Go-ABI boundary of several
// result words in a build without them (multipleGoResults).
func multipleResultsUnsupported() error {
	return unsupportedf("several Go-ABI result words need Go 1.26 or 1.27 without the nyanjit_no_split_prologue tag, like generated Go calls")
}

// checkResults checks the entry's returns of several result words against
// its Signature and records their locations (returnResults): every return
// matches listed widths or widens to inferred widths. A C function returns at
// most a 128-bit integer's two halves, and a Go function within Go's
// registers (or, on 386, its ABI0 result area).
func (e *baselineEngine) checkResults() error {
	f := &e.floatEntry
	o := &e.options
	sig := o.signature
	if len(sig.Results) != e.resultWords {
		return baselineInvalid(-1, 0, "returns of %d values for %d result words", e.resultWords, len(sig.Results))
	}
	for b := range e.blocks {
		blk := &e.blocks[b]
		if blk.term != ir.TermReturn {
			continue
		}
		for k, v := range e.returnParts(blk) {
			if e.entry.Results != nil && e.valueBits(v) != sig.Results[k].Bits {
				return baselineInvalid(-1, 0, "returned value %d has %d bits; result word %d has %d", v, e.valueBits(v), k, sig.Results[k].Bits)
			}
		}
	}
	if o.ABI == abi.Go && !multipleGoResults {
		return multipleResultsUnsupported()
	}
	layout, err := abi.ClassifyEntry(e.target.architecture, o.ABI, sig)
	switch {
	case errors.Is(err, abi.ErrBackendLimit):
		return limitf("%d result words in a %s-ABI function on %s, beyond the words its convention returns in registers", len(sig.Results), flavorName(o.ABI), e.target.architecture)
	case errors.Is(err, abi.ErrInvalidSpec) && o.ABI == abi.C && e.target.architecture == "386":
		return limitf("a 128-bit result (two 64-bit result words) on 386, which returns at most 64 bits")
	case errors.Is(err, abi.ErrInvalidSpec) && o.ABI == abi.C:
		return limitf("%d result words in a C-ABI function on %s, which returns one word or a 128-bit integer's two halves", len(sig.Results), e.target.architecture)
	case err != nil:
		return fmt.Errorf("%w: %w", ErrInvalidFunction, err)
	}
	f.resultLocations = layout.Results
	if e.target.architecture == "386" {
		return nil
	}
	for k, location := range layout.Results {
		reg, ok := e.arch.register(abi.SingleRegister(location))
		if !ok {
			return ErrBackendLimit
		}
		f.results = append(f.results, reg)
		if sig.Results[k].Kind == abi.WordFloat {
			f.resultFloat |= 1 << k
		}
	}
	return nil
}

// multiResultRegisters returns the registers the function's returns and
// calls of several result words deliver their results in, which hold no
// pinned Var or vector constant: a call's reloads of those would overwrite
// a result before bindCallResults binds it.
func (e *baselineEngine) multiResultRegisters() uint64 {
	if len(e.multiCalls) == 0 && len(e.floatEntry.results) == 0 {
		return 0
	}
	m := uint64(0)
	for _, r := range e.floatEntry.results {
		m |= regBit(r)
	}
	for k := range e.multiCalls {
		c := &e.multiCalls[k]
		if len(c.sig.Results) < 2 {
			continue
		}
		flavor := abi.C
		if e.recs[c.rec].op == ir.OpCallGo {
			flavor = abi.Go
		}
		effect, err := PreflightCall(abi.CallSpec{Architecture: e.target.architecture, Kind: abi.FunctionCall, ABI: flavor, Signature: abi.Signature{Results: c.sig.Results}})
		if err != nil {
			continue // lowering the call reports it
		}
		for _, name := range effect.ResultRegisters {
			if r, ok := e.arch.register(name); ok {
				m |= regBit(r)
			}
		}
	}
	return m
}

// callSignature returns the Signature of call record i (r): its listed one,
// else WordUnsigned arguments of their widths and one WordUnsigned result
// word of the call's width.
func (e *baselineEngine) callSignature(i uint32, r *bRec) abi.Signature {
	if sig := e.listedSignature(i); sig != nil {
		return *sig
	}
	args := e.args[r.x+1 : r.x+uint32(r.n)]
	bits := make([]uint8, len(args))
	for k, v := range args {
		bits[k] = e.valueBits(v)
	}
	sig := floatsSignature(e.callFloats(r), bits)
	sig.Results[0].Bits = r.bits
	return sig
}
