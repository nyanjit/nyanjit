package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Native widths (docs/ir.md §3) are resolved as the baseline engine
// decodes the source, without a copy: a native width is the target's
// pointer width (ptrBits) where the engine reads a width, in instruction
// (Bits), variable (Var types), segment (the entry Signature), the call
// case (Signature and Effect words) and predicateNode (comparison
// immediates); everything after decoding reads the engine's records and
// copies. A native record's lane is laneNative, which 386's predicate
// immediates read, and a Stream's checker as NativeWidth, so it keeps the
// rules that resolution erases (native only with native).
//
// The paths that read widths throughout lower a resolved copy
// (ir.SealedProgram.Resolve, or segmentResolver for a Stream's segments):
// the SSA pipeline (lowerSSA), the vector legalizer (lowerBaselineSource's
// vector paths and a Stream's scalarizer), RegisterScopes and the
// Emitter's fragments.

// architecturePointerBits is the pointer width of architecture: 32 bits on
// 386, 64 elsewhere.
func architecturePointerBits(architecture string) uint8 {
	if architecture == "386" || architecture == "wasm" {
		return 32
	}
	return 64
}

// checkHostPointerBits returns Resolve's error for program when its
// HostPointerBits is set and is not pointerBits, the target's pointer
// width.
func checkHostPointerBits(program ir.Input, pointerBits uint8) error {
	host := uint8(0)
	switch p := program.(type) {
	case *ir.SealedProgram:
		host = p.HostPointerBits()
	case *ir.Program:
		if p != nil {
			host = p.HostPointerBits
		}
	}
	if host == 0 || host == pointerBits {
		return nil
	}
	_, err := resolveInput(program, pointerBits, nil)
	return err
}

// resolvedSource returns the view of program, whose Func.Constants are
// bound, with its native widths resolved to pointerBits: the source of the
// vector legalizer, which reads widths.
func resolvedSource(program ir.Input, pointerBits uint8) (*ir.Program, error) {
	sealed, err := resolveInput(program, pointerBits, nil)
	if err != nil {
		return nil, err
	}
	view := new(ir.Program)
	sealedView(sealed, view)
	return view, nil
}

// resolveInput seals program unless it is sealed and resolves its native
// widths to pointerBits. Constants are f.Constants: a native constant bound
// to a value that does not fit pointerBits is invalid. Without native
// values the result is the sealed program itself.
func resolveInput(program ir.Input, pointerBits uint8, constants map[string]uint64) (*ir.SealedProgram, error) {
	if program == nil {
		return nil, ErrInvalidFunction
	}
	sealed, ok := program.(*ir.SealedProgram)
	if !ok {
		var err error
		if sealed, err = ir.SealOwned(program.Clone()); err != nil {
			return nil, invalidSource(err)
		}
	}
	if sealed.Analysis() == nil {
		return nil, ErrInvalidFunction
	}
	resolved, err := sealed.Resolve(pointerBits)
	if err != nil {
		return nil, invalidSource(err)
	}
	if resolved == sealed {
		return sealed, nil
	}
	if pointerBits == 32 && len(constants) != 0 {
		code := sealed.Instructions()
		for i := range code {
			if err := checkNativeBinding(i, &code[i], constants); err != nil {
				return nil, err
			}
		}
	}
	if allocationCheckEnabled {
		if err := checkResolved(resolved); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

// checkNativeBinding rejects native constant ins (value id) when constants
// bind its symbol to a value that is not the zero or sign extension of its
// low 32 bits, for a 32-bit target.
func checkNativeBinding(id int, ins *ir.Instruction, constants map[string]uint64) error {
	if ins.Op != ir.OpConst || ins.Bits != ir.NativeWidth || ins.Symbol == "" {
		return nil
	}
	value, ok := constants[ins.Symbol]
	if !ok || nativeFits32(value) {
		return nil
	}
	return fmt.Errorf("native constant %q at value %d is bound to %#x, which needs more than 32 bits: %w", ins.Symbol, id, value, ErrInvalidFunction)
}

// nativeFits32 reports whether x is the zero or sign extension of its low
// 32 bits.
func nativeFits32(x uint64) bool {
	return x == uint64(uint32(x)) || x == uint64(int64(int32(x)))
}

// checkResolved is the checker build's audit of a resolved program: it is
// valid and has no native width left.
func checkResolved(p *ir.SealedProgram) error {
	q := p.Clone()
	if err := q.Validate(); err != nil {
		return fmt.Errorf("resolving native widths: %w: %w", ErrInvalidFunction, err)
	}
	native := func(bits uint8) bool { return bits == ir.NativeWidth }
	for i := range q.Instructions {
		ins := &q.Instructions[i]
		if native(ins.Bits) || native(ins.Type.LaneBits) || signatureNative(ins.Signature) ||
			ins.Effect != nil && signatureNative(&ins.Effect.Signature) || ins.Op == ir.OpSignExtend && ins.Imm == uint64(ir.NativeWidth) {
			return fmt.Errorf("resolving native widths left value %d native: %w", i, ErrInvalidFunction)
		}
	}
	for i := range q.Variables {
		if native(q.Variables[i].Type.LaneBits) {
			return fmt.Errorf("resolving native widths left Var %d native: %w", i, ErrInvalidFunction)
		}
	}
	if signatureNative(&q.Signature) {
		return fmt.Errorf("resolving native widths left the entry Signature native: %w", ErrInvalidFunction)
	}
	if c := q.Control; c != nil {
		for l := range c.ParamBits {
			for k, bits := range c.ParamBits[l] {
				if native(bits) || len(c.ParamTypes) != 0 && native(c.ParamTypes[l][k].LaneBits) {
					return fmt.Errorf("resolving native widths left label %d native: %w", l, ErrInvalidFunction)
				}
			}
		}
	}
	return nil
}

// signatureNative reports whether sig lists a NativeWidth word.
func signatureNative(sig *abi.Signature) bool {
	return sig != nil && (nativeWords(sig.Params) || nativeWords(sig.Results))
}

// nativeWords reports whether words has a NativeWidth word.
func nativeWords(words []abi.Word) bool {
	for i := range words {
		if words[i].Bits == ir.NativeWidth {
			return true
		}
	}
	return false
}

// widthError is instruction's error for instruction id (ins), whose width
// is not 8, 16, 32 or 64 bits and not native, or a native constant that
// does not fit a 32-bit target: Resolve's error. A native width is the
// target's pointer width, which instruction records and marks native; a
// native constant for a 32-bit target must be the zero or sign extension of
// its low 32 bits, which instruction then records.
func (e *baselineEngine) widthError(id int, ins *ir.Instruction) error {
	if ins.Bits == ir.NativeWidth {
		return invalidSource(&ir.ValidationError{Index: id, Op: ins.Op, Rule: fmt.Sprintf("native constant %#x needs more than 32 bits", ins.Imm)})
	}
	return baselineInvalid(id, ins.Op, "width %d is not 8, 16, 32 or 64", ins.Bits)
}

// laneNative, as a scalar record's lane, marks a native value: vector
// records' lanes are 8 to 64 bits, and scalar records have none.
const laneNative = ir.NativeWidth

// nativeRecord reports whether record id is a native value.
func (e *baselineEngine) nativeRecord(id int) bool { return e.recs[id].lane == laneNative }

// nativeImmediate returns the immediate of predicate comparison n for a
// 32-bit target, as Resolve rewrites it: n's operand is native, and the
// immediate must be the zero or sign extension of its low 32 bits, which
// become the immediate, zero-extended for an equality or unsigned
// condition and sign-extended for a signed one.
func nativeImmediate(n *ir.PredicateExpr) (int64, error) {
	x := uint64(n.Immediate)
	if !nativeFits32(x) {
		return 0, invalidSource(&ir.ValidationError{Index: -1, Rule: fmt.Sprintf("native comparison immediate %#x needs more than 32 bits", x)})
	}
	if n.Condition == ir.BranchEqual || n.Condition == ir.BranchNotEqual || n.Condition >= ir.BranchBelow {
		return int64(uint32(x)), nil
	}
	return int64(int32(x)), nil
}

// resolveSignatureWords replaces the native words of sig, which the
// caller owns, with words of bits.
func resolveSignatureWords(sig *abi.Signature, bits uint8) {
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for i := range words {
			if words[i].Bits == ir.NativeWidth {
				words[i].Bits = bits
			}
		}
	}
}

// scalarSource returns seg, a segment the scalarizer takes from
// instruction from on, with its native widths resolved
// (segmentResolver): the vector legalizer reads widths, those of its
// addresses for one. It reads the types of the values the engine recorded
// before it started from their records, which are resolved, and passes
// scalar operations through to the engine, which resolves them; so a
// segment needs resolving from the first one with a native value of its
// own. Before that, it is seg itself.
func (e *baselineEngine) scalarSource(seg *ir.Segment, from int) (*ir.Segment, error) {
	if e.resolver == nil && !nativeHeader(seg) && !nativeFrom(seg, from) {
		return seg, nil
	}
	r := e.nativeResolver()
	if !r.needs(seg) {
		return seg, nil
	}
	return r.resolve(seg)
}

// segmentResolver resolves the native widths of the segments a Stream's
// scalarizer takes. natives marks the native values of the segments it
// resolved, by source value, for the comparisons of later segments; the
// engine resolves the comparisons of the values it recorded itself.
type segmentResolver struct {
	bits      uint8
	constants map[string]uint64
	native    bool
	natives   []bool
	// The resolved segment and its storage, reused for each segment: the
	// engine does not retain a segment.
	out       ir.Segment
	code      []ir.Instruction
	variables []ir.Variable
	words     []abi.Word
}

// nativeResolver returns the engine's segment resolver, made on first use.
func (e *baselineEngine) nativeResolver() *segmentResolver {
	if e.resolver == nil {
		e.resolver = &segmentResolver{bits: e.ptrBits, constants: e.f.Constants}
	}
	return e.resolver
}

// nativeHeader reports whether seg declares a native Var or entry word,
// which the engine reads before its code.
func nativeHeader(seg *ir.Segment) bool {
	if signatureNative(&seg.Signature) {
		return true
	}
	for i := range seg.Variables {
		if seg.Variables[i].Type == ir.Native() {
			return true
		}
	}
	return false
}

// nativeFrom reports whether seg's code from instruction i on has a native
// value.
func nativeFrom(seg *ir.Segment, i int) bool {
	for k := i; k < len(seg.Code); k++ {
		if seg.Code[k].Bits == ir.NativeWidth {
			return true
		}
	}
	return false
}

// needs reports whether seg, the next segment, needs resolving: it has a
// native value, Var, signature word or SignExtend, or, at 32 bits, a
// comparison of a native value with an immediate. It records the
// segment's native values.
func (r *segmentResolver) needs(seg *ir.Segment) bool {
	// A valid segment's native word, Var or SignExtend from NativeWidth
	// implies a native value, here or, once one was seen, earlier.
	own := nativeHeader(seg) || nativeFrom(seg, 0)
	if r.native && !own {
		for i := range seg.Code {
			ins := &seg.Code[i]
			own = own || ins.Op == ir.OpSignExtend && ins.Imm == uint64(ir.NativeWidth) ||
				signatureNative(ins.Signature) || ins.Effect != nil && signatureNative(&ins.Effect.Signature)
		}
	}
	if !own && !r.native {
		return false
	}
	r.native = true
	// The natives before seg, those of the segments so far.
	if n := len(r.natives); n > seg.Base {
		r.natives = r.natives[:seg.Base]
	} else {
		r.natives = slices.Grow(r.natives, seg.Base+len(seg.Code)-n)[:seg.Base]
		clear(r.natives[n:])
	}
	for i := range seg.Code {
		r.natives = append(r.natives, seg.Code[i].Bits == ir.NativeWidth)
	}
	return own || r.bits == 32 && r.nativeComparison(seg.Step.Predicate)
}

// nativeComparison reports whether predicate compares a native value with
// an immediate.
func (r *segmentResolver) nativeComparison(predicate *ir.PredicateExpr) bool {
	found := false
	walkPredicate(predicate, func(node *ir.PredicateExpr) {
		found = found || !node.WithValue && node.Value >= 0 && node.Value < len(r.natives) && r.natives[node.Value]
	})
	return found
}

// walkPredicate calls visit on each comparison node of root once.
func walkPredicate(root *ir.PredicateExpr, visit func(*ir.PredicateExpr)) {
	if root == nil {
		return
	}
	seen := map[*ir.PredicateExpr]bool{}
	work := []*ir.PredicateExpr{root}
	for len(work) != 0 {
		node := work[len(work)-1]
		work = work[:len(work)-1]
		if node == nil || seen[node] {
			continue
		}
		seen[node] = true
		if node.Kind == ir.PredicateCompare {
			visit(node)
		} else {
			work = append(work, node.Left, node.Right)
		}
	}
}

// resolve returns seg with its native widths resolved, in storage it owns
// until the next call, as ir.SealedProgram.Resolve resolves a program. seg
// itself is not modified.
func (r *segmentResolver) resolve(seg *ir.Segment) (*ir.Segment, error) {
	r.out = *seg
	r.code = append(r.code[:0], seg.Code...)
	r.words = r.words[:0]
	cloned := func(sig abi.Signature) abi.Signature {
		start := len(r.words)
		r.words = append(r.words, sig.Params...)
		r.words = append(r.words, sig.Results...)
		words := r.words[start:len(r.words):len(r.words)]
		for i := range words {
			if words[i].Bits == ir.NativeWidth {
				words[i].Bits = r.bits
			}
		}
		out := abi.Signature{}
		if sig.Params != nil {
			out.Params = words[:len(sig.Params):len(sig.Params)]
		}
		if sig.Results != nil {
			out.Results = words[len(sig.Params):]
		}
		return out
	}
	for i := range r.code {
		ins := &r.code[i]
		id := seg.Base + i
		if ins.Signature != nil && signatureNative(ins.Signature) {
			sig := cloned(*ins.Signature)
			ins.Signature = &sig
		}
		if ins.Effect != nil && signatureNative(&ins.Effect.Signature) {
			effect := *ins.Effect
			effect.Signature = cloned(effect.Signature)
			ins.Effect = &effect
		}
		if ins.Op == ir.OpSignExtend && ins.Imm == uint64(ir.NativeWidth) {
			if r.bits == 32 {
				ins.Imm = 32
			} else {
				ins.Op, ins.Imm = ir.OpCastUnsigned, 0
			}
		}
		if ins.Bits != ir.NativeWidth {
			continue
		}
		if r.bits == 32 {
			if err := checkNativeBinding(id, ins, r.constants); err != nil {
				return nil, err
			}
			if ins.Op == ir.OpConst {
				if !nativeFits32(ins.Imm) {
					return nil, fmt.Errorf("%w: %w", ErrInvalidFunction, &ir.ValidationError{Index: id, Op: ins.Op, Rule: fmt.Sprintf("native constant %#x needs more than 32 bits", ins.Imm)})
				}
				ins.Imm = uint64(uint32(ins.Imm))
			}
		}
		ins.Bits = r.bits
		if ins.Type == ir.Native() {
			ins.Type = ir.Scalar(r.bits)
		}
	}
	r.out.Code = r.code
	if len(seg.Variables) != 0 {
		r.variables = append(r.variables[:0], seg.Variables...)
		for i := range r.variables {
			if r.variables[i].Type == ir.Native() {
				r.variables[i].Type = ir.Scalar(r.bits)
			}
		}
		r.out.Variables = r.variables
	}
	if signatureNative(&seg.Signature) {
		r.out.Signature = cloned(seg.Signature)
	}
	if r.bits == 32 && r.nativeComparison(seg.Step.Predicate) {
		r.out.Step.Predicate = ir.RebasePredicate(seg.Step.Predicate, 0)
		var err error
		walkPredicate(r.out.Step.Predicate, func(node *ir.PredicateExpr) {
			if err != nil || node.WithValue || node.Value < 0 || node.Value >= len(r.natives) || !r.natives[node.Value] {
				return
			}
			x := uint64(node.Immediate)
			if !nativeFits32(x) {
				err = fmt.Errorf("%w: %w", ErrInvalidFunction, &ir.ValidationError{Index: -1, Rule: fmt.Sprintf("native comparison immediate %#x needs more than 32 bits", x)})
				return
			}
			if node.Condition == ir.BranchEqual || node.Condition == ir.BranchNotEqual || node.Condition >= ir.BranchBelow {
				node.Immediate = int64(uint32(x))
			} else {
				node.Immediate = int64(int32(x))
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return &r.out, nil
}
