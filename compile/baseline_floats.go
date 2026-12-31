package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Float passing at the baseline tier (the WordFloat words of the entry
// Signature and of OpCallC and OpCallGo Signatures, as a floatPassing).
//
// abi.PreflightCall names the FP registers of both boundaries: an entry
// takes the registers an outbound call of its convention passes. A binary64
// value has the same bits in both banks, so it moves as any value does. A
// binary32 value crosses into the engine through pkFloatABI (machine
// OpFloatMove of 32 bits, which gives its bits zero-extended in a general
// register), so the FP bank's invariants for binary32 (cleared upper bits,
// or NaN-boxing on riscv64) hold whatever the caller or callee left in the
// register's other bits. Out of the engine, the existing moves already give
// the ABI's form, except on ppc64le, whose FPRs hold binary32 in double
// format (baselineModel.singleABI): those moves convert (mvConv). 386 passes
// floats in stack words; only a C result changes, to x87 ST(0).

// baselineFloatEntry is the entry's float passing: each parameter's entry
// register and the result register, from abi.PreflightCall.
type baselineFloatEntry struct {
	floats floatPassing
	params []int8
	result int8
	layout abi.CallEffect
	// results are the registers of an entry of several result words
	// (returnResults), resultFloat a mask of its WordFloat ones; the 386
	// stack locations are in resultLocations.
	results         []int8
	resultFloat     uint32
	resultLocations []abi.ValueLocation
}

// Move flags (bMove.fl).
const (
	// mvConv converts a binary32 general-register image to the FP ABI's
	// representation (ppc64le double format).
	mvConv uint8 = 1 << iota
	// mvCall marks an outbound call's argument move: an FP constant is
	// built in the cycle register, since the transit register may be the
	// call target.
	mvCall
)

// callFloats returns call record r's float passing.
func (e *baselineEngine) callFloats(r *bRec) floatPassing {
	if r.op == ir.OpSyscall {
		return 0
	}
	if r.fl&rfEffect != 0 {
		return effectFloats(&e.effects[r.imm])
	}
	return floatPassing(r.imm)
}

// baselineCall is cachedCall, with more than eight float arguments an
// argument limit.
func baselineCall(architecture string, kind abi.CallKind, flavor abi.Flavor, count int, floats floatPassing) (abi.CallEffect, error) {
	if count < 62 {
		floats &^= floatArgumentMask &^ (1<<count - 1)
	}
	if n := floats.arguments(); n > 8 {
		return abi.CallEffect{}, fmt.Errorf("%d float arguments, limit 8: %w", n, ErrBackendLimit)
	}
	return cachedCall(architecture, kind, flavor, count, nil, floats)
}

// bCallPlan is baselineCall's effect for one convention and argument count,
// with the engine's numbers for the registers it names. The effects of
// cachedCall's cacheable keys are immutable and shared, so a plan stays valid
// across the functions an engine lowers, whose calls and tail calls tend to
// repeat a few signatures.
type bCallPlan struct {
	architecture string
	kind         abi.CallKind
	flavor       abi.Flavor
	count        int
	floats       floatPassing
	effect       abi.CallEffect
	// clobbers are the registers ClobberedRegisters and
	// ClobberedFPRegisters name that the architecture numbers.
	clobbers uint64
	// args are ArgumentRegisters' numbers when argsOK: there are at most
	// len(args), and the architecture numbers each.
	args   [24]int8
	argsOK bool
}

// callPlan returns baselineCall's effect and error for the arguments, and
// the effect's plan when it has one (nil otherwise).
func (e *baselineEngine) callPlan(kind abi.CallKind, flavor abi.Flavor, count int, floats floatPassing) (abi.CallEffect, *bCallPlan, error) {
	architecture := e.target.architecture
	for k := range e.plans {
		p := &e.plans[k]
		if p.architecture == architecture && p.count == count && p.floats == floats && p.kind == kind && p.flavor == flavor {
			return p.effect, p, nil
		}
	}
	effect, err := baselineCall(architecture, kind, flavor, count, floats)
	// Only cachedCall's cacheable keys have shared, immutable effects.
	if err != nil || count > 16 {
		return effect, nil, err
	}
	p := &e.plans[int(e.nextPlan)%len(e.plans)]
	e.nextPlan++
	*p = bCallPlan{architecture: architecture, kind: kind, flavor: flavor, count: count, floats: floats, effect: effect}
	for _, list := range [2][]string{effect.ClobberedRegisters, effect.ClobberedFPRegisters} {
		for _, name := range list {
			if reg, ok := e.arch.register(name); ok {
				p.clobbers |= regBit(reg)
			}
		}
	}
	p.argsOK = len(effect.ArgumentRegisters) <= len(p.args)
	for k, name := range effect.ArgumentRegisters {
		if !p.argsOK {
			break
		}
		p.args[k], p.argsOK = e.arch.register(name)
	}
	return effect, p, nil
}

// checkFloats checks the entry's float passing against the program and records the
// entry's float registers: marked parameters are 32- or 64-bit, and a
// float result requires every returned value to have its width.
func (e *baselineEngine) checkFloats() error {
	e.options.setEntry(e.entrySignature())
	if err := validateEntrySignature(e.options.signature, e.options); err != nil {
		return err
	}
	f := &e.floatEntry
	f.floats, f.params, f.result = e.options.Floats, f.params[:0], noReg
	f.results, f.resultFloat, f.resultLocations = f.results[:0], 0, nil
	if e.resultWords != 0 {
		if err := e.checkResults(); err != nil {
			return err
		}
	}
	floats := f.floats
	if floats == 0 {
		return nil
	}
	n := len(e.params)
	if n < 62 && floats&floatArgumentMask>>n != 0 {
		return fmt.Errorf("the entry Signature marks a parameter beyond the %d parameters: %w", n, ErrInvalidFunction)
	}
	for k, v := range e.params {
		if w := e.recs[v].bits; floats.Argument(k) && w != 32 && w != 64 {
			return fmt.Errorf("float parameter %d has %d bits: %w", k, w, ErrInvalidFunction)
		}
	}
	if w := floats.ResultBits(); w != 0 && e.resultWords == 0 {
		for b := range e.blocks {
			blk := &e.blocks[b]
			if blk.term != ir.TermReturn {
				continue
			}
			if blk.nRes != 0 || e.valueBits(blk.result) != w {
				return fmt.Errorf("a float result of %d bits returns a value of %d bits: %w", w, e.valueBits(blk.result), ErrInvalidFunction)
			}
		}
	}
	effect, err := baselineCall(e.target.architecture, abi.FunctionCall, e.options.ABI, n, floats)
	if err != nil {
		return err
	}
	f.layout = effect
	if e.target.architecture == "386" {
		return nil
	}
	for _, name := range effect.ArgumentRegisters {
		r, ok := e.arch.register(name)
		if !ok {
			return ErrBackendLimit
		}
		f.params = append(f.params, r)
	}
	if floats.ResultBits() != 0 {
		r, ok := e.arch.register(resultRegister(&effect))
		if !ok {
			return ErrBackendLimit
		}
		f.result = r
	}
	return nil
}

// floatEntryLayout replaces an entry layout's locations with the float
// passing's: FP argument and result registers (386: a C result in ST(0)).
func (e *baselineEngine) floatEntryLayout(entry abiEntryLayout) abiEntryLayout {
	f := &e.floatEntry
	if f.floats == 0 {
		return entry
	}
	if e.target.architecture != "386" {
		entry.arguments = make([]abi.ValueLocation, len(f.layout.ArgumentRegisters))
		for k, name := range f.layout.ArgumentRegisters {
			entry.arguments[k] = registerABIValue(name)
		}
	}
	// A 386 Go result stays in the caller's stack slot.
	if f.floats.ResultBits() != 0 && len(resultLocation(&f.layout).Words) != 0 && (e.target.architecture != "386" || e.options.ABI == abi.C) {
		entry.result = resultLocation(&f.layout)
	}
	return entry
}

// enterFloatParams binds the live entry parameters of a function with float
// passing: integers as enterBlock does, binary64 values in their FP
// register (moved to an allocatable one if needed) and binary32 values,
// through pkFloatABI, in a general register.
func (e *baselineEngine) enterFloatParams() {
	a := &e.alloc
	f := &e.floatEntry
	lock := uint64(0)
	for _, r := range f.params {
		lock |= regBit(r)
	}
	for k, v := range e.params {
		if k >= len(f.params) {
			break
		}
		r := f.params[k]
		if a.vs[v].next == noValue || a.vstamp[v] != a.stamp {
			continue
		}
		bits := e.recs[v].bits
		switch {
		case !f.floats.Argument(k):
			e.bind(v, r)
			if bits < 64 && !e.entryExtended() && !e.lowBitsOnly(v) {
				// Callers need not extend narrow arguments.
				e.put(bPhys{k: pkOp, sub: uint8(ir.OpCastUnsigned), w: bits, a: r, b: r, d: 64})
			}
		case bits == 32:
			d := e.allocReg(bankGP, lock, -1, false)
			e.put(bPhys{k: pkFloatABI, w: 32, a: d, b: r})
			a.used |= regBit(d) | regBit(e.m.scratchFP)
			e.bind(v, d)
			lock |= regBit(d)
		case e.m.allocatable&regBit(r) == 0:
			d := e.allocReg(bankFP, lock, -1, false)
			e.put(bPhys{k: pkMove, w: 64, a: d, b: r})
			a.used |= regBit(d)
			e.bind(v, d)
			lock |= regBit(d)
		default:
			e.bind(v, r)
		}
		e.defined(v)
	}
}

// floatResult binds call record r's FP result, value i, which the callee
// left in register res: binary64 in the FP bank, binary32 through
// pkFloatABI in a general register.
func (e *baselineEngine) floatResult(i uint32, r *bRec, res int8) {
	a := &e.alloc
	if r.bits == 32 {
		d := e.def(i, bankGP, 0)
		e.put(bPhys{k: pkFloatABI, w: 32, a: d, b: res})
		a.used |= regBit(d) | regBit(e.m.scratchFP)
		e.defined(i)
		return
	}
	if e.m.allocatable&regBit(res) == 0 {
		d := e.def(i, bankFP, 0)
		e.put(bPhys{k: pkMove, w: 64, a: d, b: res})
		a.used |= regBit(d)
		e.defined(i)
		return
	}
	e.bind(i, res)
	e.defined(i)
}

// floatMoveFlags returns the move flags for value v moving to register dst
// at a float boundary.
func (e *baselineEngine) floatMoveFlags(dst int8, v uint32, call bool) uint8 {
	fl := uint8(0)
	if call && dst >= fpBase {
		fl |= mvCall
	}
	if e.m.singleABI && dst >= fpBase && e.valueBits(v) == 32 {
		fl |= mvConv
	}
	return fl
}

// emitConvMove emits a mvConv move of a binary32 value to FP register dst
// from src, a general register, a slot or (rarely) an FP register.
func (e *baselineEngine) emitConvMove(dst, src int16) {
	a := &e.alloc
	switch {
	case src < fpBase:
		e.put(bPhys{k: pkFloatABI, w: 32, a: int8(dst), b: int8(src)})
	case src < bSlotLoc:
		// The FP bank holds the raw bits: through a general register.
		e.put(bPhys{k: pkMove, w: 64, a: e.m.singleTemp, b: int8(src)})
		e.put(bPhys{k: pkFloatABI, w: 32, a: int8(dst), b: e.m.singleTemp})
		a.used |= regBit(e.m.singleTemp)
	default:
		// A converting load of the slot's low word.
		e.put(bPhys{k: pkReload, sub: 1, w: 32, a: int8(dst), imm: uint64(src - bSlotLoc)})
	}
	a.used |= regBit(int8(dst))
}

// floatConstant materializes constant v in FP register dst for a call or
// conversion move, building it in the cycle register.
func (e *baselineEngine) floatConstant(dst int8, v uint32, fl uint8) {
	a := &e.alloc
	c := &e.recs[v]
	t := e.m.cycle
	if c.fl&rfSymbol != 0 && e.embedsTable(c.imm) {
		e.put(bPhys{k: pkTable, w: 64, a: t})
	} else if c.fl&rfSymbol != 0 {
		e.put(bPhys{k: pkSymbol, w: 64, a: t, imm: c.imm})
	} else {
		e.put(bPhys{k: pkConst, w: 64, a: t, imm: c.imm})
	}
	if fl&mvConv != 0 {
		e.put(bPhys{k: pkFloatABI, w: 32, a: dst, b: t})
	} else {
		// At the value's width: riscv64 NaN-boxes a binary32.
		e.put(bPhys{k: pkMove, w: e.valueBits(v), a: dst, b: t})
	}
	a.used |= regBit(t) | regBit(dst)
}

// floatWordCount returns the number of WordFloat words of words.
func floatWordCount(words []abi.Word) int {
	n := 0
	for _, w := range words {
		if w.Kind == abi.WordFloat {
			n++
		}
	}
	return n
}

// resultless reports whether the entry's Signature lists empty Results: the
// function has no result, its returns name no value (bBlock.result is
// noValue), nothing is moved into a result register, and the report lists
// none.
func (e *baselineEngine) resultless() bool {
	return e.entry.Results != nil && len(e.entry.Results) == 0
}

// entrySignature returns the entry's Signature with nil lists derived as
// ir derives them: a WordUnsigned word per parameter at its width (a
// WordPointer for one with a ParameterTypes entry), and WordUnsigned result
// words of the returned values' width, or a 128-bit result's two halves.
func (e *baselineEngine) entrySignature() abi.Signature {
	sig := e.entry
	if sig.Params == nil {
		sig.Params = make([]abi.Word, len(e.params))
		for k, v := range e.params {
			sig.Params[k] = abi.Word{Bits: e.recs[v].bits}
			if k < len(e.paramTypes) && e.paramTypes[k] != nil {
				sig.Params[k].Kind = abi.WordPointer
			}
		}
	}
	if sig.Results == nil {
		width := uint8(0)
		var words []abi.Word
		for b := range e.blocks {
			if blk := &e.blocks[b]; blk.term == ir.TermReturn {
				parts := e.returnParts(blk)
				if parts == nil {
					width = max(width, e.valueBits(blk.result))
					continue
				}
				if len(words) < len(parts) {
					words = append(words, make([]abi.Word, len(parts)-len(words))...)
				}
				for k, v := range parts {
					words[k].Bits = max(words[k].Bits, e.valueBits(v))
				}
			}
		}
		switch {
		case words != nil:
			sig.Results = words
		case width != 0:
			sig.Results = []abi.Word{{Bits: width}}
		default:
			sig.Results = []abi.Word{}
		}
	}
	return sig
}
