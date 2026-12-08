package compile

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// Native widths (docs/ir.md §3) are resolved before either tier sees a
// program: Lower resolves the sealed program (ir.SealedProgram.Resolve),
// a Stream each segment it hands the engine, and an Emitter its fragments
// when it emits them. The engine, the SSA pipeline and every check after
// them see fixed widths only. A Stream's checker and its recording read the
// source segments, so they apply the native rules (native only with native)
// that resolution erases.

// architecturePointerBits is the pointer width of architecture: 32 bits on
// 386, 64 elsewhere.
func architecturePointerBits(architecture string) uint8 {
	if architecture == "386" {
		return 32
	}
	return 64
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

// segmentResolver resolves the native widths of a Stream's segments for
// its engine. natives marks the native values so far, from the first
// segment with one on, for the comparisons of later segments.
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
		e.resolver = &segmentResolver{bits: architecturePointerBits(e.target.architecture), constants: e.f.Constants}
	}
	return e.resolver
}

// widthError is instruction's error for a width other than 8, 16, 32 or
// 64 bits: a native width in a Stream's segment, which segment resolves
// and records again from that instruction, or an invalid one.
func (e *baselineEngine) widthError(id int, ins *ir.Instruction) error {
	if ins.Bits == ir.NativeWidth && e.vectors == nil {
		return errBaselineNative
	}
	return baselineInvalid(id, ins.Op, "width %d is not 8, 16, 32 or 64", ins.Bits)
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

// resolveFrom records seg, the segment the engine is recording, as needs
// does, and resolves it; its code before the first native value is the
// same in the result.
func (r *segmentResolver) resolveFrom(seg *ir.Segment) (*ir.Segment, error) {
	r.needs(seg)
	return r.resolve(seg)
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
	if !r.native {
		r.native = true
		r.natives = make([]bool, seg.Base, seg.Base+len(seg.Code))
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
