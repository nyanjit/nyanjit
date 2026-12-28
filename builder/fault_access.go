package builder

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// builderAccess ends a block with ir.TermAccess.
const builderAccess = builderTerm(ir.TermAccess)

// OnFault ends the open block at its last operation, which must be a load,
// a store or an atomic operation other than a fence, as an ir.TermAccess: the code after the call continues in a new
// block when the access completes, and handler receives control when it
// faults and the program's signal handler resumes the function at the
// access's fault target (compile.Unit.FaultTable). Values defined before
// the access may be used in handler's block when the access's block
// dominates it; the access's value may not. It returns an error wrapping
// ErrInvalidFunction when the block's last operation is not such an access,
// or handler is unknown or out of scope.
func (b *Builder) OnFault(handler Label) error {
	if b != nil {
		b.detachCopy()
	}
	if b == nil || !b.canAppend() || b.control == nil || !b.control.active {
		return fmt.Errorf("OnFault: current block is closed or has no access: %w", ErrInvalidFunction)
	}
	if b.seg != nil && b.seg.failed {
		return fmt.Errorf("OnFault: segment emission failed: %w", ErrInvalidFunction)
	}
	to, ok := b.localLabel(handler)
	if !ok || b.control.privateLabels[to] {
		return b.labelError("OnFault", handler)
	}
	last := b.codeLen() - 1
	if last < b.control.start {
		return fmt.Errorf("OnFault: the block has no operation: %w", ErrInvalidFunction)
	}
	switch o := b.instructionOp(last); o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64, ir.OpVLoad, ir.OpVStore,
		ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
	default:
		return fmt.Errorf("OnFault: the block's last operation %v is not a load, store or atomic operation: %w", o, ErrInvalidFunction)
	}
	// The continuation is private: the access's edge is its only one.
	next := b.newLabel()
	if b.control.privateLabels == nil {
		b.control.privateLabels = make(map[ir.Label]bool)
	}
	b.control.privateLabels[next] = true
	if _, err := b.endControl(controlEnd{term: builderAccess, result: -1, to: next, other: to}); err != nil {
		return err
	}
	chain := b.chainStart
	err := b.bind(next, false)
	b.chainStart = chain
	return err
}

// FaultAddress returns the fault address (ir.OpFaultAddress), a native
// value. It must be the first operation after Bind of a label that only
// OnFault edges reach.
func (b *Builder) FaultAddress() (Value, error) {
	if b == nil || !b.canAppend() || b.control == nil || !b.control.active {
		return Value{}, fmt.Errorf("FaultAddress: current block is closed: %w", ErrInvalidFunction)
	}
	for id := b.control.start; id < b.codeLen(); id++ {
		if b.instructionOp(id) != opLabelParam {
			return Value{}, fmt.Errorf("FaultAddress: it must be the first operation after Bind: %w", ErrInvalidFunction)
		}
	}
	return b.appendScalar(ir.OpFaultAddress, native, 0, 0, 0, 0), nil
}
