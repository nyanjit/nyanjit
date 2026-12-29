package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// The shared legalizer's WebAssembly rules (.agents/docs/wasm-target-design.md,
// section 3): OpFMA, which Wasm 2.0 has no instruction for, becomes a call
// of the software floating-point function that backend/target/wasm's
// Module.Add brings into the module, as on eBPF (ebpfSoftfloat), and atomic
// operations become plain accesses (plainAtomics), since 2.0 runs one
// thread.

// wasmSoftfloat reports whether the legalizer replaces ins on arch by a
// softfloat call: an OpFMA, scalar or a scalarized lane, on WebAssembly.
func wasmSoftfloat(arch string, ins *ir.Instruction) bool {
	return arch == "wasm" && ins.Op == ir.OpFMA
}

// wasmNativeVector reports whether the emitter encodes vector operation o
// of result type t on 128-bit pieces with SIMD128 (design section 3,
// "Vectors"); the legalizer splits wider vectors into pieces and uses its
// scalar form for the rest. For a narrowing t is the narrow type, and for
// a shift by a value the legalizer also requires a scalar count.
func wasmNativeVector(o ir.Opcode, t ir.Type) bool {
	switch o {
	case ir.OpVLoad, ir.OpVStore, ir.OpVZero, ir.OpVConst, ir.OpVSplat, ir.OpVExtract, ir.OpVInsert, ir.OpVInsertZero,
		ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpVReinterpret,
		ir.OpVCompare, ir.OpVFCompare, ir.OpVMaskBits, ir.OpVMaskVector, ir.OpSelect,
		ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight,
		ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy,
		ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax, ir.OpFSqrt:
		return true
	case ir.OpMul:
		// No i8x16.mul.
		return t.LaneBits >= 16
	case ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		// Between i32x4 and f32x4 only.
		return t.LaneBits == 32
	case ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		// No i64x2 minimum or maximum.
		return t.LaneBits <= 32
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		// From i16x8 and i32x4.
		return t.LaneBits <= 16
	}
	return false
}

// wasmVectorLowering is VectorInfo.Lowering on WebAssembly.
func wasmVectorLowering(o ir.Opcode, t ir.Type) abi.VectorLowering {
	if t.Kind == ir.MaskKind {
		if o == ir.OpVMaskBits {
			return abi.Native
		}
		return abi.Scalarized
	}
	if t.Kind != ir.VectorKind || t.Bits()%128 != 0 {
		return abi.Scalarized
	}
	piece := ir.Vec(128/uint16(t.LaneBits), t.LaneBits)
	if laneMove(o) {
		if o == ir.OpVShuffle && t.Bits() != 128 {
			return abi.Scalarized
		}
	} else if !wasmNativeVector(o, piece) {
		return abi.Scalarized
	}
	if t.Bits() > 128 {
		return abi.Split
	}
	return abi.Native
}

// wasmMinMax reports whether scalar operation o on arch is selected
// directly instead of batch A's compares and selects: OpFMin and OpFMax on
// WebAssembly, whose f32.min, f64.min, f32.max and f64.max are IEEE 754's
// minimum and maximum, as the IR defines them.
func wasmMinMax(arch string, o ir.Opcode) bool {
	return arch == "wasm" && (o == ir.OpFMin || o == ir.OpFMax)
}
