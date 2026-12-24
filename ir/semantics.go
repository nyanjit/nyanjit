package ir

import "github.com/nyanjit/nyanjit/backend/op"

// DivisionSemantics says what OpDiv, OpDivSigned, OpRem and OpRemSigned do
// for a zero divisor and for signed MIN / -1; see op.DivisionSemantics.
type DivisionSemantics = op.DivisionSemantics

// ConversionSemantics says what OpFToSigned and OpFToUnsigned return for NaN
// and out-of-range values; see op.ConversionSemantics.
type ConversionSemantics = op.ConversionSemantics

const (
	DivisionZero      = op.DivisionZero
	DivisionAllOnes   = op.DivisionAllOnes
	DivisionUnchecked = op.DivisionUnchecked

	ConversionSaturate = op.ConversionSaturate
	ConversionNative   = op.ConversionNative
)

// MemoryOrder says how an atomic operation or OpFence orders memory; see
// op.MemoryOrder.
type MemoryOrder = op.MemoryOrder

// MemoryOrderSequential is the sequentially consistent order of Go's
// sync/atomic; see op.MemoryOrderSequential.
const MemoryOrderSequential = op.MemoryOrderSequential

// MemoryOrderAcquire, MemoryOrderRelease and MemoryOrderStoreStore are the
// one-way orders; see op.MemoryOrderAcquire, op.MemoryOrderRelease and
// op.MemoryOrderStoreStore for the operations that take each.
const (
	MemoryOrderAcquire    = op.MemoryOrderAcquire
	MemoryOrderRelease    = op.MemoryOrderRelease
	MemoryOrderStoreStore = op.MemoryOrderStoreStore
)

// memoryOrderAllowed reports whether atomic operation or OpFence operation
// takes memory order order: every one takes Sequential, OpAtomicLoad and
// OpFence also Acquire, OpAtomicStore Release and OpFence StoreStore.
func memoryOrderAllowed(operation Opcode, order uint64) bool {
	if order > 0xff {
		return false
	}
	switch MemoryOrder(order) {
	case MemoryOrderSequential:
		return true
	case MemoryOrderAcquire:
		return operation == OpAtomicLoad || operation == OpFence
	case MemoryOrderRelease:
		return operation == OpAtomicStore
	case MemoryOrderStoreStore:
		return operation == OpFence
	}
	return false
}
