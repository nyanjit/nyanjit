package ir

import (
	"fmt"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// Native values: an integer scalar whose width is the target's pointer
// width has Bits NativeWidth (Type Native(), when the Type is listed). It is
// accepted wherever an integer operation accepts both 32 and 64 bits, and
// is the same width only as another native value. Resolve replaces it with
// 32 or 64 bits before lowering (docs/ir.md §3).

// addressWidth reports whether bits is the width of an address: native, 32
// or 64 bits.
func addressWidth(bits uint8) bool { return bits == 32 || bits == 64 || bits == NativeWidth }

// integerScalar reports whether t is a scalar of at most 64 bits, or native.
func integerScalar(t Type) bool {
	return t.Kind == ScalarKind && (t.LaneBits <= 64 || t.LaneBits == NativeWidth)
}

// nativeOperations lists the opcodes whose Bits may be NativeWidth: the
// integer operations that accept both 32 and 64 bits, and the operations
// that produce an address or a pointer-sized integer.
var nativeOperations = func() (t [256]bool) {
	for _, o := range []Opcode{
		OpParam, OpConst, OpLabelParam, OpGet, OpSet,
		OpAdd, OpSub, OpMul, OpAnd, OpOr, OpXor, OpSelect, OpAddScaled,
		OpShiftLeft, OpShiftRight, OpShiftRightArithmetic, OpRotateLeft, OpRotateRight,
		OpShiftLeftBy, OpShiftRightBy, OpShiftRightArithmeticBy, OpRotateLeftBy, OpRotateRightBy,
		OpCastUnsigned, OpSignExtend, OpCompare,
		OpMulHigh, OpMulHighSigned, OpCarryAdd, OpBorrowSub, OpAddWithCarry, OpSubWithBorrow,
		OpLeadingZeros, OpTrailingZeros, OpOnesCount, OpReverseBytes,
		OpDiv, OpDivSigned, OpRem, OpRemSigned,
		OpMinSigned, OpMinUnsigned, OpMaxSigned, OpMaxUnsigned,
		OpAtomicLoad, OpAtomicStore, OpAtomicAdd, OpAtomicAnd, OpAtomicOr, OpAtomicXor, OpAtomicSwap, OpAtomicCompareSwap,
		OpStackAddress, OpReturnAddress, OpFrameAddress, OpFaultAddress, OpCheckpoint,
		OpSyscall, OpCallC, OpCallGo, OpCallResult,
	} {
		t[o] = true
	}
	return
}()

// resolvedProgram is one cached Resolve result.
type resolvedProgram struct {
	once    sync.Once
	program *SealedProgram
	err     error
}

// HostPointerBits returns the program's HostPointerBits.
func (p *SealedProgram) HostPointerBits() uint8 { return p.program().HostPointerBits }

// Resolve returns p with every native width replaced by pointerBits, 32 or
// 64: types, Bits, Vars, label parameters and signature words. It checks
// what depends on the width: a native constant, immediate, switch case or
// bound value must be the zero or sign extension of its low 32 bits at
// width 32, and HostPointerBits, when set, must equal pointerBits; otherwise
// it returns a *ValidationError. Without native values it returns p itself.
// Results are cached per width.
func (p *SealedProgram) Resolve(pointerBits uint8) (*SealedProgram, error) {
	// The common case: nothing to resolve or check.
	if p != nil && p.fixed && (pointerBits == 32 || pointerBits == 64) {
		return p, nil
	}
	return p.resolveChecked(pointerBits)
}

// resolveChecked is Resolve.
func (p *SealedProgram) resolveChecked(pointerBits uint8) (*SealedProgram, error) {
	if p == nil || p.source == nil {
		return nil, invalidRule("Resolve of a nil or zero SealedProgram")
	}
	if pointerBits != 32 && pointerBits != 64 {
		return nil, invalidRule("pointer width %d is not 32 or 64", pointerBits)
	}
	if host := p.source.HostPointerBits; host != 0 && host != pointerBits {
		return nil, invalidRule("the program embeds the layouts or addresses of a process with %d-bit pointers, not %d-bit ones", host, pointerBits)
	}
	if !p.native {
		return p, nil
	}
	cache := p.resolved.Load()
	if cache == nil {
		p.resolved.CompareAndSwap(nil, new([2]resolvedProgram))
		cache = p.resolved.Load()
	}
	slot := &cache[pointerBits/64]
	slot.once.Do(func() { slot.program, slot.err = p.resolve(pointerBits) })
	return slot.program, slot.err
}

// resolve is Resolve's copy of a program with native values. The copy
// shares the source's immutable storage wherever resolution changes
// nothing: Args, Data, Initial values, scopes, stack areas and, at 64 bits,
// the control steps. It copies the instructions, and the tables and
// signatures that hold a native width.
func (p *SealedProgram) resolve(bits uint8) (*SealedProgram, error) {
	source := p.source
	q := *source
	q.Instructions = slices.Clone(source.Instructions)
	for index := range q.Instructions {
		if err := resolveInstruction(&q.Instructions[index], index, bits); err != nil {
			return nil, err
		}
	}
	if slices.ContainsFunc(source.Variables, func(v Variable) bool { return v.Type == Native() }) {
		q.Variables = slices.Clone(source.Variables)
		for i := range q.Variables {
			q.Variables[i].Type = resolveType(q.Variables[i].Type, bits)
		}
	}
	q.Signature = resolvedSignature(source.Signature, bits)
	if c := source.Control; c != nil {
		if bits == 32 {
			// Predicate immediates change: the copy shares nodes as the
			// source's do, so each node is rewritten once.
			c = cloneControl(c)
			seen := make(map[*PredicateExpr]bool)
			for index := range c.Steps {
				step := &c.Steps[index]
				if step.IsLabel || step.Predicate == nil {
					continue
				}
				if err := resolvePredicate(step.Predicate, source.Instructions, seen, index); err != nil {
					return nil, err
				}
			}
		} else {
			shared := *c
			c = &shared
			c.ParamBits = slices.Clone(c.ParamBits)
			c.ParamTypes = slices.Clone(c.ParamTypes)
		}
		for i := range c.ParamBits {
			if slices.Contains(c.ParamBits[i], NativeWidth) {
				c.ParamBits[i] = slices.Clone(c.ParamBits[i])
				for j, b := range c.ParamBits[i] {
					if b == NativeWidth {
						c.ParamBits[i][j] = bits
					}
				}
			}
		}
		for i := range c.ParamTypes {
			if slices.Contains(c.ParamTypes[i], Native()) {
				c.ParamTypes[i] = slices.Clone(c.ParamTypes[i])
				for j, t := range c.ParamTypes[i] {
					c.ParamTypes[i][j] = resolveType(t, bits)
				}
			}
		}
		q.Control = c
	}
	resolved := &SealedProgram{source: &q, fixed: q.HostPointerBits == 0}
	resolved.analysis = Analysis{program: &q, base: newFacts(&q, p.analysis.base.regions)}
	return resolved, nil
}

// resolveType returns t with a native width replaced by bits.
func resolveType(t Type, bits uint8) Type {
	if t == Native() {
		return Scalar(bits)
	}
	return t
}

// resolvedSignature returns sig with its native words replaced by words of
// bits: sig itself when it has none, else a copy.
func resolvedSignature(sig abi.Signature, bits uint8) abi.Signature {
	native := func(w abi.Word) bool { return w.Bits == NativeWidth }
	if !slices.ContainsFunc(sig.Params, native) && !slices.ContainsFunc(sig.Results, native) {
		return sig
	}
	sig = sig.Clone()
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for i := range words {
			if words[i].Bits == NativeWidth {
				words[i].Bits = bits
			}
		}
	}
	return sig
}

// resolveInstruction resolves instruction index (ins) of a shallow copy: a
// native width becomes bits, and a listed Native() Type Scalar(bits), as a
// fixed-width producer writes them; a native constant at width 32 must be
// the zero or sign extension of its low 32 bits; SignExtend from NativeWidth
// sign-extends from 32 bits on 386 and is a no-op cast on a 64-bit target.
// A signature or effect with a native word is copied before it changes.
func resolveInstruction(ins *Instruction, index int, bits uint8) error {
	if ins.Signature != nil {
		if sig := resolvedSignature(*ins.Signature, bits); !sig.Equal(*ins.Signature) {
			ins.Signature = &sig
		}
	}
	if ins.Effect != nil {
		if sig := resolvedSignature(ins.Effect.Signature, bits); !sig.Equal(ins.Effect.Signature) {
			effect := ins.Effect.Clone()
			effect.Signature = sig
			ins.Effect = &effect
		}
	}
	if ins.Op == OpSignExtend && ins.Imm == uint64(NativeWidth) {
		if bits == 32 {
			ins.Imm = 32
		} else {
			ins.Op, ins.Imm = OpCastUnsigned, 0
		}
	}
	if ins.Bits != NativeWidth {
		return nil
	}
	ins.Bits = bits
	if ins.Type == Native() {
		ins.Type = Scalar(bits)
	}
	if ins.Op == OpConst && bits == 32 {
		low, ok := fitsWord32(int64(ins.Imm))
		if !ok {
			return &ValidationError{Index: index, Op: ins.Op, Rule: fmt.Sprintf("native constant %#x needs more than 32 bits", ins.Imm)}
		}
		ins.Imm = uint64(uint32(low))
	}
	return nil
}

// resolvePredicate checks and rewrites, for width 32, the immediates of the
// comparisons of a predicate whose operand is native: an immediate must be
// the zero or sign extension of its low 32 bits, which become the
// immediate, zero-extended for an equality or unsigned condition and
// sign-extended for a signed one. ops are the unresolved instructions.
func resolvePredicate(root *PredicateExpr, ops []Instruction, seen map[*PredicateExpr]bool, step int) error {
	work := []*PredicateExpr{root}
	for len(work) != 0 {
		node := work[len(work)-1]
		work = work[:len(work)-1]
		if node == nil || seen[node] {
			continue
		}
		seen[node] = true
		if node.Kind != PredicateCompare {
			work = append(work, node.Left, node.Right)
			continue
		}
		if node.WithValue || instructionWidth(&ops[node.Value]) != NativeWidth {
			continue
		}
		low, ok := fitsWord32(node.Immediate)
		if !ok {
			return invalidRule("step %d: native comparison immediate %#x needs more than 32 bits", step, uint64(node.Immediate))
		}
		if node.Condition == BranchEqual || node.Condition == BranchNotEqual || node.Condition >= BranchBelow {
			node.Immediate = int64(uint32(low))
		} else {
			node.Immediate = int64(low)
		}
	}
	return nil
}

// fitsWord32 returns the low 32 bits of x, and whether x is their zero or
// sign extension.
func fitsWord32(x int64) (int32, bool) {
	low := int32(x)
	return low, x == int64(low) || x == int64(uint32(low))
}
