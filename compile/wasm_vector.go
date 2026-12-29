package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// The emitter's SIMD128 forms (.agents/docs/wasm-target-design.md,
// section 3, "Vectors"). The legalizer leaves 128-bit pieces native where
// wasmNativeVector says SIMD128 has the operation, in v128 locals, label
// parameters and Vars; a mask is a vector of all-ones or zero lanes, as
// SIMD128's compares give.

// wasmVectorInputs are the values a selected vector instruction reads.
func wasmVectorInputs(ins *machine.SelectedInstruction, dst []int) []int {
	switch ins.Arithmetic {
	case ir.OpVConst, ir.OpVZero:
		return dst
	case ir.OpSelect:
		return append(dst, ins.A, ins.B, ins.C)
	case ir.OpVStore, ir.OpVInsert, ir.OpVInsertZero, ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor,
		ir.OpVCompare, ir.OpVFCompare, ir.OpVShuffle, ir.OpVNarrowSigned, ir.OpVNarrowUnsigned,
		ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax,
		ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned,
		ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		return append(dst, ins.A, ins.B)
	}
	return append(dst, ins.A)
}

// wasmLaneOps are SIMD128's instructions by lane width: 8, 16, 32 and 64
// bits, 0 where there is none.
type wasmLaneOps [4]targetwasm.Opcode

func wasmLaneIndex(bits uint8) int {
	switch bits {
	case 8:
		return 0
	case 16:
		return 1
	case 32:
		return 2
	}
	return 3
}

func (o wasmLaneOps) at(bits uint8) (targetwasm.Opcode, error) {
	if x := o[wasmLaneIndex(bits)]; x != 0 {
		return x, nil
	}
	return 0, fmt.Errorf("wasm: no SIMD128 form at %d-bit lanes: %w", bits, ErrInvalidFunction)
}

var (
	wasmVectorBinary = map[ir.Opcode]wasmLaneOps{
		ir.OpAdd:         {targetwasm.I8x16Add, targetwasm.I16x8Add, targetwasm.I32x4Add, targetwasm.I64x2Add},
		ir.OpSub:         {targetwasm.I8x16Sub, targetwasm.I16x8Sub, targetwasm.I32x4Sub, targetwasm.I64x2Sub},
		ir.OpMul:         {0, targetwasm.I16x8Mul, targetwasm.I32x4Mul, targetwasm.I64x2Mul},
		ir.OpMinSigned:   {targetwasm.I8x16MinS, targetwasm.I16x8MinS, targetwasm.I32x4MinS, 0},
		ir.OpMinUnsigned: {targetwasm.I8x16MinU, targetwasm.I16x8MinU, targetwasm.I32x4MinU, 0},
		ir.OpMaxSigned:   {targetwasm.I8x16MaxS, targetwasm.I16x8MaxS, targetwasm.I32x4MaxS, 0},
		ir.OpMaxUnsigned: {targetwasm.I8x16MaxU, targetwasm.I16x8MaxU, targetwasm.I32x4MaxU, 0},
		ir.OpFAdd:        {2: targetwasm.F32x4Add, 3: targetwasm.F64x2Add},
		ir.OpFSub:        {2: targetwasm.F32x4Sub, 3: targetwasm.F64x2Sub},
		ir.OpFMul:        {2: targetwasm.F32x4Mul, 3: targetwasm.F64x2Mul},
		ir.OpFDiv:        {2: targetwasm.F32x4Div, 3: targetwasm.F64x2Div},
		ir.OpFMin:        {2: targetwasm.F32x4Min, 3: targetwasm.F64x2Min},
		ir.OpFMax:        {2: targetwasm.F32x4Max, 3: targetwasm.F64x2Max},
	}
	wasmVectorShifts = map[ir.Opcode]wasmLaneOps{
		ir.OpShiftLeft:            {targetwasm.I8x16Shl, targetwasm.I16x8Shl, targetwasm.I32x4Shl, targetwasm.I64x2Shl},
		ir.OpShiftRight:           {targetwasm.I8x16ShrU, targetwasm.I16x8ShrU, targetwasm.I32x4ShrU, targetwasm.I64x2ShrU},
		ir.OpShiftRightArithmetic: {targetwasm.I8x16ShrS, targetwasm.I16x8ShrS, targetwasm.I32x4ShrS, targetwasm.I64x2ShrS},
	}
	wasmSplats   = wasmLaneOps{targetwasm.I8x16Splat, targetwasm.I16x8Splat, targetwasm.I32x4Splat, targetwasm.I64x2Splat}
	wasmExtracts = wasmLaneOps{targetwasm.I8x16ExtractLaneU, targetwasm.I16x8ExtractLaneU, targetwasm.I32x4ExtractLane, targetwasm.I64x2ExtractLane}
	wasmReplaces = wasmLaneOps{targetwasm.I8x16ReplaceLane, targetwasm.I16x8ReplaceLane, targetwasm.I32x4ReplaceLane, targetwasm.I64x2ReplaceLane}
	wasmBitmasks = wasmLaneOps{targetwasm.I8x16Bitmask, targetwasm.I16x8Bitmask, targetwasm.I32x4Bitmask, targetwasm.I64x2Bitmask}
	// wasmVectorCompares are the integer compares by condition and lane
	// width; i64x2 has no unsigned ones.
	wasmVectorCompares = [...]wasmLaneOps{
		ir.BranchEqual:        {targetwasm.I8x16Eq, targetwasm.I16x8Eq, targetwasm.I32x4Eq, targetwasm.I64x2Eq},
		ir.BranchNotEqual:     {targetwasm.I8x16Ne, targetwasm.I16x8Ne, targetwasm.I32x4Ne, targetwasm.I64x2Ne},
		ir.BranchLess:         {targetwasm.I8x16LtS, targetwasm.I16x8LtS, targetwasm.I32x4LtS, targetwasm.I64x2LtS},
		ir.BranchGreaterEqual: {targetwasm.I8x16GeS, targetwasm.I16x8GeS, targetwasm.I32x4GeS, targetwasm.I64x2GeS},
		ir.BranchLessEqual:    {targetwasm.I8x16LeS, targetwasm.I16x8LeS, targetwasm.I32x4LeS, targetwasm.I64x2LeS},
		ir.BranchGreater:      {targetwasm.I8x16GtS, targetwasm.I16x8GtS, targetwasm.I32x4GtS, targetwasm.I64x2GtS},
		ir.BranchBelow:        {targetwasm.I8x16LtU, targetwasm.I16x8LtU, targetwasm.I32x4LtU, 0},
		ir.BranchAboveEqual:   {targetwasm.I8x16GeU, targetwasm.I16x8GeU, targetwasm.I32x4GeU, 0},
		ir.BranchBelowEqual:   {targetwasm.I8x16LeU, targetwasm.I16x8LeU, targetwasm.I32x4LeU, 0},
		ir.BranchAbove:        {targetwasm.I8x16GtU, targetwasm.I16x8GtU, targetwasm.I32x4GtU, 0},
	}
	// wasmVectorFloatCompares are the ordered compares, f32x4 then f64x2.
	wasmVectorFloatCompares = map[op.FloatCondition][2]targetwasm.Opcode{
		ir.FloatEqual:        {targetwasm.F32x4Eq, targetwasm.F64x2Eq},
		ir.FloatLess:         {targetwasm.F32x4Lt, targetwasm.F64x2Lt},
		ir.FloatLessEqual:    {targetwasm.F32x4Le, targetwasm.F64x2Le},
		ir.FloatGreater:      {targetwasm.F32x4Gt, targetwasm.F64x2Gt},
		ir.FloatGreaterEqual: {targetwasm.F32x4Ge, targetwasm.F64x2Ge},
	}
)

func (e *wasmEmitter) lane(o targetwasm.Opcode, lane uint64) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLane, op: o, value: lane})
}

func (e *wasmEmitter) v128(bytes [16]byte) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmV128, data: &bytes})
}

func (e *wasmEmitter) shuffle(lanes [16]byte) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmShuffle, data: &lanes})
}

// splatConstant pushes a vector of v in every bits-wide lane.
func (e *wasmEmitter) splatConstant(bits uint8, v uint64) {
	var bytes [16]byte
	for i := range bytes {
		bytes[i] = byte(v >> (8 * (i % int(bits/8))))
	}
	e.v128(bytes)
}

// pushVector pushes v, a v128 value.
func (e *wasmEmitter) pushVector(block, v int) error {
	return e.push(block, v, targetwasm.V128)
}

// pushCount pushes a scalar shift count as an i32: Wasm takes it modulo the
// lane width, which divides 2^32.
func (e *wasmEmitter) pushCount(block, v int) error {
	return e.push(block, v, targetwasm.I32)
}

// emitVectorMemory emits a v128 load or store at the low 32 bits of the
// address, little-endian, as the legalizer leaves only native-order ones.
func (e *wasmEmitter) emitVectorMemory(block int, in *machine.SelectedInstruction) error {
	if err := e.push(block, in.A, targetwasm.I32); err != nil {
		return err
	}
	if in.Arithmetic == ir.OpVStore {
		e.writes = true
		if err := e.pushVector(block, in.B); err != nil {
			return err
		}
		e.memory(targetwasm.V128Store, 0, 0)
		return nil
	}
	e.reads = true
	e.memory(targetwasm.V128Load, 0, 0)
	e.result(block, in.Dst, targetwasm.V128)
	return nil
}

// emitVector pushes the result of a native vector instruction.
func (e *wasmEmitter) emitVector(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	b := &e.blocks[block]
	lane := in.Type.LaneBits
	two := func(o targetwasm.Opcode) error {
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		if err := e.pushVector(block, in.B); err != nil {
			return err
		}
		e.op(o)
		return nil
	}
	switch in.Arithmetic {
	case ir.OpVZero:
		e.v128([16]byte{})
	case ir.OpVConst:
		if len(in.Data) != 16 {
			return fmt.Errorf("wasm: a vector constant of %d bytes: %w", len(in.Data), ErrInvalidFunction)
		}
		e.v128([16]byte(in.Data))
	case ir.OpVSplat:
		o, err := wasmSplats.at(lane)
		if err != nil {
			return err
		}
		if err := e.push(block, in.A, wasmIntType(lane)); err != nil {
			return err
		}
		e.op(o)
	case ir.OpVExtract:
		o, err := wasmExtracts.at(in.Bits)
		if err != nil {
			return err
		}
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		e.lane(o, in.Imm)
		e.coerce(wasmIntType(in.Bits), t)
		return nil
	case ir.OpVInsert, ir.OpVInsertZero:
		o, err := wasmReplaces.at(lane)
		if err != nil {
			return err
		}
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		if err := e.push(block, in.B, wasmIntType(lane)); err != nil {
			return err
		}
		e.lane(o, in.Imm)
	case ir.OpAnd, ir.OpOr, ir.OpXor:
		return two(map[ir.Opcode]targetwasm.Opcode{ir.OpAnd: targetwasm.V128And, ir.OpOr: targetwasm.V128Or, ir.OpXor: targetwasm.V128Xor}[in.Arithmetic])
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned,
		ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax:
		o, err := wasmVectorBinary[in.Arithmetic].at(lane)
		if err != nil {
			return err
		}
		e.floats = e.floats || wasmFloatLane(in.Arithmetic)
		return two(o)
	case ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		var o targetwasm.Opcode
		switch {
		case in.Arithmetic == ir.OpFSqrt && lane == 32:
			o = targetwasm.F32x4Sqrt
		case in.Arithmetic == ir.OpFSqrt && lane == 64:
			o = targetwasm.F64x2Sqrt
		case lane != 32:
			return fmt.Errorf("wasm: a %d-bit lane conversion: %w", lane, ErrInvalidFunction)
		case in.Arithmetic == ir.OpFFromSigned:
			o = targetwasm.F32x4ConvertI32x4S
		case in.Arithmetic == ir.OpFFromUnsigned:
			o = targetwasm.F32x4ConvertI32x4U
		case in.Arithmetic == ir.OpFToSigned:
			// trunc_sat is ConversionSaturate exactly, and serves
			// ConversionNative too, as for scalars.
			o = targetwasm.I32x4TruncSatF32x4S
		default:
			o = targetwasm.I32x4TruncSatF32x4U
		}
		e.floats = true
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		e.op(o)
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		return e.vectorShiftByConstant(block, in.Arithmetic, lane, in.A, in.Imm)
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		if count, ok := b.constantOf(in.B); ok {
			shift, _ := op.ShiftByOperation(in.Arithmetic)
			return e.vectorShiftByConstant(block, shift, lane, in.A, count&wasmMask(b.valueBits(in.B)))
		}
		return e.vectorShiftBy(block, in, lane)
	case ir.OpVCompare:
		return e.vectorCompare(block, in)
	case ir.OpVFCompare:
		return e.vectorFloatCompare(block, in)
	case ir.OpVMaskBits:
		o, err := wasmBitmasks.at(e.maskLane(block, in.A))
		if err != nil {
			return err
		}
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		e.op(o)
		e.coerce(targetwasm.I32, t)
		return nil
	case ir.OpVMaskVector, ir.OpVReinterpret:
		// The same bits (when alias could not take over the local).
		return e.pushVector(block, in.A)
	case ir.OpSelect:
		// bitselect takes the first operand where the mask's bits are set.
		for _, v := range [3]int{in.B, in.C, in.A} {
			if err := e.pushVector(block, v); err != nil {
				return err
			}
		}
		e.op(targetwasm.V128Bitselect)
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		o := map[[2]bool]targetwasm.Opcode{
			{true, true}: targetwasm.I8x16NarrowI16x8S, {true, false}: targetwasm.I8x16NarrowI16x8U,
			{false, true}: targetwasm.I16x8NarrowI32x4S, {false, false}: targetwasm.I16x8NarrowI32x4U,
		}[[2]bool{lane == 8, in.Arithmetic == ir.OpVNarrowSigned}]
		if lane != 8 && lane != 16 {
			return fmt.Errorf("wasm: a narrowing to %d-bit lanes: %w", lane, ErrInvalidFunction)
		}
		return two(o)
	case ir.OpVExtendUnsigned, ir.OpVExtendSigned:
		forms := map[uint8][4]targetwasm.Opcode{ // low unsigned, high unsigned, low signed, high signed
			16: {targetwasm.I16x8ExtendLowI8x16U, targetwasm.I16x8ExtendHighI8x16U, targetwasm.I16x8ExtendLowI8x16S, targetwasm.I16x8ExtendHighI8x16S},
			32: {targetwasm.I32x4ExtendLowI16x8U, targetwasm.I32x4ExtendHighI16x8U, targetwasm.I32x4ExtendLowI16x8S, targetwasm.I32x4ExtendHighI16x8S},
			64: {targetwasm.I64x2ExtendLowI32x4U, targetwasm.I64x2ExtendHighI32x4U, targetwasm.I64x2ExtendLowI32x4S, targetwasm.I64x2ExtendHighI32x4S},
		}
		f, ok := forms[lane]
		if !ok || in.Imm > 1 {
			return fmt.Errorf("wasm: an extension to %d-bit lanes: %w", lane, ErrInvalidFunction)
		}
		k := int(in.Imm)
		if in.Arithmetic == ir.OpVExtendSigned {
			k += 2
		}
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		e.op(f[k])
	case ir.OpVShuffle:
		// Lane i takes lane index i of A‖B; i8x16.shuffle takes bytes.
		width := int(lane / 8)
		var bytes [16]byte
		for i := range 16 / width {
			index := byte(in.Imm >> (8 * i))
			if i >= 8 {
				index = byte(in.Disp >> (8 * (i - 8)))
			}
			for k := range width {
				bytes[i*width+k] = index*byte(width) + byte(k)
			}
		}
		for _, v := range [2]int{in.A, in.B} {
			if err := e.pushVector(block, v); err != nil {
				return err
			}
		}
		e.shuffle(bytes)
	default:
		return wasmUnsupported("vector operation %v", in.Arithmetic)
	}
	return nil
}

// wasmFloatLane reports whether o is a float lane operation.
func wasmFloatLane(o ir.Opcode) bool {
	switch o {
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax:
		return true
	}
	return false
}

// maskLane is the lane width of mask v of block: 128 bits over its lanes.
func (e *wasmEmitter) maskLane(block, v int) uint8 {
	b := &e.blocks[block]
	if v < len(b.segment.ops) {
		if t := b.segment.ops[v].Type; t.Kind == ir.MaskKind && t.Lanes != 0 {
			return uint8(128 / t.Lanes)
		}
	}
	return 8
}

// vectorShiftByConstant pushes a's lanes shifted or rotated by count, with
// the IR's vector rules: a count at or above the lane width gives zero, or
// the sign for an arithmetic shift, and a rotation is modulo the width.
func (e *wasmEmitter) vectorShiftByConstant(block int, operation ir.Opcode, lane uint8, a int, count uint64) error {
	w := uint64(lane)
	switch operation {
	case ir.OpShiftLeft, ir.OpShiftRight:
		if count >= w {
			e.v128([16]byte{})
			return nil
		}
	case ir.OpShiftRightArithmetic:
		count = min(count, w-1)
	case ir.OpRotateLeft, ir.OpRotateRight:
		count %= w
		if count == 0 {
			return e.pushVector(block, a)
		}
		left := count
		if operation == ir.OpRotateRight {
			left = w - count
		}
		shl, _ := wasmVectorShifts[ir.OpShiftLeft].at(lane)
		shr, _ := wasmVectorShifts[ir.OpShiftRight].at(lane)
		if err := e.pushVector(block, a); err != nil {
			return err
		}
		e.i32(uint32(left))
		e.op(shl)
		if err := e.pushVector(block, a); err != nil {
			return err
		}
		e.i32(uint32(w - left))
		e.op(shr, targetwasm.V128Or)
		return nil
	}
	o, err := wasmVectorShifts[operation].at(lane)
	if err != nil {
		return err
	}
	if err := e.pushVector(block, a); err != nil {
		return err
	}
	e.i32(uint32(count))
	e.op(o)
	return nil
}

// vectorShiftBy pushes a vector shifted or rotated by a scalar count, with
// the scalar …By rules at the lane width: Wasm takes the count modulo the
// width, so a shift by at least the width selects zero, or shifts
// arithmetically by width - 1, comparing the whole count.
func (e *wasmEmitter) vectorShiftBy(block int, in *machine.SelectedInstruction, lane uint8) error {
	b := &e.blocks[block]
	ct := e.typeOf(block, in.B)
	if ct == 0 || wasmFloat(ct) {
		ct = wasmIntType(b.valueBits(in.B))
	}
	below := func() error {
		if err := e.push(block, in.B, ct); err != nil {
			return err
		}
		e.constant(ct, uint64(lane))
		e.op(pick(ct, targetwasm.I32LtU, targetwasm.I64LtU))
		return nil
	}
	shift, _ := op.ShiftByOperation(in.Arithmetic)
	switch shift {
	case ir.OpShiftLeft, ir.OpShiftRight:
		o, _ := wasmVectorShifts[shift].at(lane)
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		if err := e.pushCount(block, in.B); err != nil {
			return err
		}
		e.op(o)
		e.v128([16]byte{})
		if err := below(); err != nil {
			return err
		}
		e.op(targetwasm.Select)
	case ir.OpShiftRightArithmetic:
		o, _ := wasmVectorShifts[shift].at(lane)
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		if err := e.push(block, in.B, ct); err != nil {
			return err
		}
		e.constant(ct, uint64(lane-1))
		if err := below(); err != nil {
			return err
		}
		e.op(targetwasm.Select)
		e.coerce(ct, targetwasm.I32)
		e.op(o)
	default:
		// (a << c) | (a >> -c), both counts modulo the width.
		shl, _ := wasmVectorShifts[ir.OpShiftLeft].at(lane)
		shr, _ := wasmVectorShifts[ir.OpShiftRight].at(lane)
		first, second := shl, shr
		if shift == ir.OpRotateRight {
			first, second = shr, shl
		}
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		if err := e.pushCount(block, in.B); err != nil {
			return err
		}
		e.op(first)
		if err := e.pushVector(block, in.A); err != nil {
			return err
		}
		e.i32(0)
		if err := e.pushCount(block, in.B); err != nil {
			return err
		}
		e.op(targetwasm.I32Sub, second, targetwasm.V128Or)
	}
	return nil
}

// vectorCompare pushes the mask of an integer lane compare. i64x2 has no
// unsigned compares: both sides flip their sign bits and compare signed.
func (e *wasmEmitter) vectorCompare(block int, in *machine.SelectedInstruction) error {
	condition := ir.BranchCondition(in.Imm)
	if int(condition) >= len(wasmVectorCompares) {
		return fmt.Errorf("wasm: condition %d: %w", condition, ErrInvalidFunction)
	}
	lane := in.Bits
	o := wasmVectorCompares[condition][wasmLaneIndex(lane)]
	flip := false
	if o == 0 {
		signed := map[ir.BranchCondition]ir.BranchCondition{
			ir.BranchBelow: ir.BranchLess, ir.BranchAboveEqual: ir.BranchGreaterEqual,
			ir.BranchBelowEqual: ir.BranchLessEqual, ir.BranchAbove: ir.BranchGreater,
		}[condition]
		o, flip = wasmVectorCompares[signed][wasmLaneIndex(lane)], true
	}
	for _, v := range [2]int{in.A, in.B} {
		if err := e.pushVector(block, v); err != nil {
			return err
		}
		if flip {
			e.splatConstant(64, 1<<63)
			e.op(targetwasm.V128Xor)
		}
	}
	e.op(o)
	return nil
}

// vectorFloatCompare pushes the mask of a float lane compare, as
// emitFloatCompare combines Wasm's ordered compares.
func (e *wasmEmitter) vectorFloatCompare(block int, in *machine.SelectedInstruction) error {
	e.floats = true
	k := 0
	if in.Bits == 64 {
		k = 1
	}
	condition := ir.FloatCondition(in.Imm)
	leaf := func(c op.FloatCondition, x, y int) error {
		if err := e.pushVector(block, x); err != nil {
			return err
		}
		if err := e.pushVector(block, y); err != nil {
			return err
		}
		e.op(wasmVectorFloatCompares[c][k])
		return nil
	}
	var err error
	switch condition &^ 1 {
	case ir.FloatEqual, ir.FloatLess, ir.FloatLessEqual, ir.FloatGreater, ir.FloatGreaterEqual:
		err = leaf(condition&^1, in.A, in.B)
	case ir.FloatOrdered:
		if err = leaf(ir.FloatEqual, in.A, in.A); err == nil {
			if err = leaf(ir.FloatEqual, in.B, in.B); err == nil {
				e.op(targetwasm.V128And)
			}
		}
	case ir.FloatOrderedNotEqual:
		if err = leaf(ir.FloatLess, in.A, in.B); err == nil {
			if err = leaf(ir.FloatGreater, in.A, in.B); err == nil {
				e.op(targetwasm.V128Or)
			}
		}
	default:
		return fmt.Errorf("wasm: float condition %d: %w", condition, ErrInvalidFunction)
	}
	if err != nil {
		return err
	}
	if condition&1 != 0 {
		e.op(targetwasm.V128Not)
	}
	return nil
}
