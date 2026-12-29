package wasm

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Policy answers selection's questions for WebAssembly: which operations,
// widths and folds it has. It has the selection subset of the machine
// target methods; the register methods don't apply, since Wasm has none.
//
// The answers are for WebAssembly 2.0, whose integer operations, rotations
// and bit counts are single instructions, and whose memory is
// little-endian. Multiply high, byte reversal, carries, and-not, fused
// multiply-add and atomics have no instruction, so selection uses its
// fallbacks.
type Policy struct {
	cpu abi.ResolvedCPU
}

// NewPolicy returns the policy for cpu, a resolved "wasm" profile.
func NewPolicy(cpu abi.ResolvedCPU) Policy { return Policy{cpu: cpu} }

func (Policy) Architecture() string { return "wasm" }

// RegisterBits is 64: i64 is a value type, so a 64-bit value is one value.
func (Policy) RegisterBits() uint8 { return 64 }

// NativeByteOrder is little-endian, as linear memory is.
func (Policy) NativeByteOrder() op.ByteOrder { return op.ByteOrderLittleEndian }

// GoCallMaxArguments is 0: there are no Go calls.
func (Policy) GoCallMaxArguments() int { return 0 }

// SupportsFloat reports f32 and f64, which every profile has.
func (Policy) SupportsFloat() bool { return true }

// SupportsFloatFMA is false: 2.0 has no fused multiply-add, and relaxed
// SIMD's may round twice.
func (Policy) SupportsFloatFMA() bool { return false }

// CanScaled is false: there is no scaled-index form, so an address is an
// i32.mul or i32.shl and an i32.add.
func (Policy) CanScaled(uint64, uint64) bool { return false }
func (Policy) CanCombineScaled() bool        { return false }

// CanMulAdd is false: a multiply-add is an i32.mul and an i32.add, which
// selection's own form gives.
func (Policy) CanMulAdd() bool { return false }

// CanFoldAddress is false: a memarg has no index.
func (Policy) CanFoldAddress(uint64, uint64) bool { return false }

// CanFoldBaseOffset is false: memarg.offset adds without wrapping and traps
// beyond the memory, so an offset folds only on a base known to be in
// range, which the displacement alone does not say. The emitter folds such
// offsets itself.
func (Policy) CanFoldBaseOffset(uint64) bool { return false }

// CanBinaryImmediate takes any constant for the integer operations: an
// i32.const or i64.const precedes the operation.
func (Policy) CanBinaryImmediate(operation op.Opcode, width uint8, _ uint64) bool {
	switch operation {
	case op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpOr, op.OpXor:
		return width == 8 || width == 16 || width == 32 || width == 64
	}
	return false
}

// CanCountZeros reports clz and ctz at every width: they count i32 and i64
// values, and an 8- or 16-bit value, zero-extended in an i32, takes an
// adjustment (a subtraction, or a bit above it).
func (Policy) CanCountZeros(operation op.Opcode, width uint8) bool {
	return (operation == op.OpLeadingZeros || operation == op.OpTrailingZeros) &&
		(width == 8 || width == 16 || width == 32 || width == 64)
}

// CanShiftBy reports shifts and rotations by a value at every width. Wasm
// takes the count modulo the width of an i32 or i64, so the emitter adds the
// IR's count test to the shifts, and builds the 8- and 16-bit rotations from
// two shifts.
func (Policy) CanShiftBy(width uint8) bool {
	return width == 8 || width == 16 || width == 32 || width == 64
}

func (Policy) CanMulHigh(uint8) bool           { return false }
func (Policy) CanMulHighSigned(uint8) bool     { return false }
func (Policy) CanWordCarry(uint8) bool         { return false }
func (Policy) CanReverseBytes(uint8) bool      { return false }
func (Policy) CanAndNot(uint8) bool            { return false }
func (Policy) CanAtomic(op.Opcode, uint8) bool { return false }

// Barrier reports which barriers the target provides. WebAssembly 2.0 runs
// one thread, so ordering holds by itself, and a fence is nothing; code
// cannot change while it runs, and nothing bounds speculation.
func (Policy) Barrier(kind machine.Barrier) machine.BarrierContract {
	switch kind {
	case machine.BarrierMemory, machine.BarrierLoad, machine.BarrierStore:
		return machine.BarrierArchitectural
	}
	return machine.BarrierUnavailable
}
