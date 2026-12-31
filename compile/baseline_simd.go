package compile

import (
	"encoding/binary"
	"runtime"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// Native vectors in the baseline engine (arm64, amd64, loong64 and ppc64le). The legalizer
// splits a program's vectors into 128-bit pieces where baselineNativeVector
// lists the operation and lowers the rest lane by lane (legalizeVectorsFor
// with engine set); the engine records each piece as a vector record, keeps
// it in the floating-point bank at 128 bits, spills it to a 16-byte slot and
// encodes it with the target's vector encoder (machine.OpVector). A vector
// is never live across a call: no register keeps all 128 bits there.
//
// ppc64le keeps a vector of bank register n in VMX register vn rather than
// its FPR fn (ppc64VMX), so a vector never occupies a register whose vn is
// callee-saved (baselineModel.vectorLock). Only the engine lowers ppc64le
// vectors natively, at both tiers, with VSX detected or required
// (engineVSX).
//
// Vector records are the engine's own opcodes, so that each has its shape
// (operand banks and result) in baselineShapes. lane holds the lane width.
const (
	bOpVLoad    ir.Opcode = 236 + iota // a: the address
	bOpVStore                          // a: the address, b: the vector
	bOpVZero                           //
	bOpVSplat                          // a: the scalar
	bOpVExtract                        // a: the vector, imm: the lane; a scalar of lane bits
	bOpVInsert                         // a: the vector, b: the scalar, imm: the lane; x: the IR operation
	bOpVBinary                         // a, b: vectors; x: the IR operation
	bOpVShift                          // a: the vector, imm: the count; x: the IR shift or rotation
	bOpVConst                          // imm: the index of its data in vconsts
	bOpVShuffle                        // a, b: vectors; imm: the index of its indices in vshuffles
)

// The vector records stay clear of the IR's opcodes.
// Vector intrinsics use one allocator shape for each arity.
const bOpIntrinsic1 ir.Opcode = bOpVLoad - 3

var _ [bOpIntrinsic1 - checkOpcodeEnd]struct{}

func vectorIntrinsic(o ir.Opcode) bool { return o >= bOpIntrinsic1 && o < bOpVLoad }
func isIntrinsic(o ir.Opcode) bool     { return o == intrinsicOpcode }

// baselineNativeVectors reports whether the engine lowers p's vectors as
// native pieces: on arm64, amd64, loong64 (with LSX) and ppc64le (with
// VSX), outside Harden (which rewrites constants and shifts lane-blind) and
// the allocation checker (which models 8-byte slots). Across blocks and in
// Vars the pieces stay whole (vectorLegalizer.pieceType).
func baselineNativeVectors(t Target, f Func, p *ir.Program) bool {
	arch := t.resolved().architecture
	if arch != "arm64" && arch != "amd64" && arch != "loong64" && arch != "ppc64le" || f.Harden || allocationCheckEnabled || !programHasVectors(p) {
		return false
	}
	if arch == "ppc64le" {
		return engineVSX(t.resolved().options(f))
	}
	for _, feature := range vectorInfo(t.resolved().options(f)).Features {
		if feature == "neon" || feature == "sse2" || feature == "lsx" {
			return true
		}
	}
	return false
}

// engineVectorCandidate identifies programs that may gain native operations
// in the engine. Shared operations alone do not require a second plan.
func engineVectorCandidate(p *ir.Program, arch string) bool {
	if arch != "arm64" && arch != "amd64" && arch != "loong64" {
		return false
	}
	for i := range p.Instructions {
		ins := &p.Instructions[i]
		if !ins.IsVector() {
			continue
		}
		t := ins.ValueType()
		switch {
		case isIntrinsic(ins.Op) && (ins.Type.LaneBits == 32 || isAES(ins)):
			return true
		case ins.Op == ir.OpVCompare:
			if t.Lanes != 16 || ins.Bits != 8 || ins.Imm != uint64(ir.BranchEqual) || !(&vectorLegalizer{source: p}).onlyMaskBits(i) {
				return true
			}
		case ins.Op == ir.OpVFCompare || ins.Op == ir.OpVMaskVector || ins.Op == ir.OpSelect:
			return true
		case ins.Op == ir.OpVReinterpret || isFloatLaneOperation(ins.Op) || engineLaneOperation(ins.Op):
			if t.Bits()%128 == 0 && baselineNativeVector(arch, ins.Op, t, false) &&
				!nativeVectorOperation(arch, ins.Op, t, nil) {
				return true
			}
		}
	}
	return false
}

// engineAvoidsScalarization compares the same source positions, including
// operations whose native lowering depends on their operands or consumers.
func engineAvoidsScalarization(engine, ssa []abi.VectorOperation) bool {
	if len(engine) != len(ssa) {
		return false
	}
	improves := false
	for i, other := range ssa {
		op := engine[i]
		if op.Position != other.Position || op.Lowering == abi.Scalarized && other.Lowering != abi.Scalarized {
			return false
		}
		improves = improves || op.Lowering != abi.Scalarized && other.Lowering == abi.Scalarized
	}
	return improves
}

// engineVSX reports whether options target ppc64le with VSX: detected under
// VectorsAuto, or required. The engine alone lowers ppc64le vectors
// natively, at both tiers (lowerBaseline); the SSA pipeline scalarizes
// them.
func engineVSX(options compileOptions) bool {
	arch := options.Architecture
	if arch == "" {
		arch = runtime.GOARCH
	}
	if arch != "ppc64le" {
		return false
	}
	if options.Features != nil {
		return slices.Contains(options.Features, "vsx")
	}
	return resolvedFeatures(options).Has("vsx")
}

// ppc64InfoLowering is VectorInfo's answer on ppc64le, where only the
// engine lowers vectors natively: the pieces it encodes, as in a
// straight-line program without Vars.
func ppc64InfoLowering(o ir.Opcode, t ir.Type, power10 bool) abi.VectorLowering {
	if t.Kind != ir.VectorKind || t.Bits()%128 != 0 || laneMove(o) {
		return abi.Scalarized
	}
	piece := ir.Vec(128/uint16(t.LaneBits), t.LaneBits)
	if !baselineNativeVector("ppc64le", o, piece, power10) {
		return abi.Scalarized
	}
	if t.Bits() > 128 {
		return abi.Split
	}
	return ppc64VectorLowering(o, piece)
}

// baselineNativeMasks reports whether arch's engine has native masks
// (FORMS batch B): compares to vectors of all-ones lanes, mask selects and
// mask packing.
func baselineNativeMasks(arch string) bool {
	return arch == "arm64" || arch == "amd64" || arch == "loong64" || arch == "wasm"
}

// baselineNativeVector reports whether the engine encodes IR operation o
// of type t on arch as a native 128-bit piece: a subset of what the target
// encoder does natively (nativeVectorOperation, and on ppc64le the VMX
// forms of backend/target/ppc64). power10 marks a POWER10 ppc64le target.
func baselineNativeVector(arch string, o ir.Opcode, t ir.Type, power10 bool) bool {
	if arch == "wasm" {
		// The legalizer runs in engine mode for WebAssembly's emitter
		// (wasm_legalize.go).
		return wasmNativeVector(o, t)
	}
	if arch == "ppc64le" {
		switch o {
		case ir.OpVLoad, ir.OpVStore, ir.OpVZero, ir.OpVSplat, ir.OpVExtract, ir.OpVInsert, ir.OpVInsertZero, ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor,
			ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight, ir.OpVReinterpret:
			return true
		case ir.OpMul:
			// vmulld (64-bit lanes) needs POWER10; 8-bit lanes have no
			// modular multiply.
			return t.LaneBits == 16 || t.LaneBits == 32 || t.LaneBits == 64 && power10
		}
		return false
	}
	switch o {
	case ir.OpVLoad, ir.OpVStore, ir.OpVZero, ir.OpVSplat, ir.OpVExtract, ir.OpVInsertZero, ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpVReinterpret:
		return true
	case ir.OpVCompare, ir.OpVFCompare, ir.OpVMaskBits, ir.OpVMaskVector, ir.OpSelect:
		// The legalizer decides these (vectorLegalizer.nativeMask).
		return baselineNativeMasks(arch)
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax, ir.OpFSqrt,
		ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		// Float lanes (FORMS batch B). SSE2 converts only 32-bit lanes,
		// and not to unsigned integers.
		switch arch {
		case "arm64":
			return floatLanes(t)
		case "amd64":
			return floatLanes(t) && o != ir.OpFToUnsigned && (t.LaneBits == 32 || o != ir.OpFFromSigned && o != ir.OpFFromUnsigned && o != ir.OpFToSigned)
		}
		return false
	case ir.OpVConst:
		// The engines with a literal pool (baselineLiteralArch).
		return arch == "arm64" || arch == "amd64"
	case carrylessOp:
		// PMULL or PCLMULQDQ for each 128-bit chunk, which the legalizer
		// checks the CPU has (nativeVectorOperation).
		return (arch == "arm64" || arch == "amd64") && t.LaneBits == 64 && t.Lanes%2 == 0
	case ir.OpVInsert:
		return arch == "arm64" || arch == "loong64" || t.LaneBits == 16
	case ir.OpMul:
		return arch == "arm64" && t.LaneBits <= 32 || arch == "amd64" && t.LaneBits == 16 || arch == "loong64"
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpRotateLeft, ir.OpRotateRight:
		// SSE2 has no byte shifts.
		return t.LaneBits >= 16 || arch == "loong64" || arch == "arm64"
	case ir.OpShiftRightArithmetic:
		return arch == "loong64" || arch == "arm64" || arch == "amd64" && (t.LaneBits == 16 || t.LaneBits == 32)
	case ir.OpMinSigned, ir.OpMaxSigned:
		// FORMS batch B; SSE2 has PMINSW/PMAXSW, and PCMPGTB/D for bytes
		// and doublewords.
		return arch == "arm64" || arch == "amd64" && t.LaneBits <= 32
	case ir.OpMinUnsigned, ir.OpMaxUnsigned:
		return arch == "arm64" || arch == "amd64" && t.LaneBits == 8
	case ir.OpVNarrowSigned:
		// t is the narrow type.
		return arch == "arm64" || arch == "amd64" && t.LaneBits <= 16
	case ir.OpVNarrowUnsigned:
		return arch == "arm64" || arch == "amd64" && t.LaneBits == 8
	}
	return false
}

// ppc64VectorLowering classifies a piece the engine lowers natively on
// ppc64le: Native where POWER9 has one instruction, Expanded otherwise.
func ppc64VectorLowering(o ir.Opcode, t ir.Type) abi.VectorLowering {
	switch o {
	case ir.OpVLoad, ir.OpVStore, ir.OpVZero, ir.OpAdd, ir.OpSub, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpVReinterpret:
		return abi.Native
	case ir.OpMul:
		if t.LaneBits == 32 || t.LaneBits == 64 {
			return abi.Native
		}
	}
	return abi.Expanded
}

// vectorRecord records vector instruction id of block b: a 128-bit piece
// the legalizer made native.
func (e *baselineEngine) vectorRecord(id int, ins *ir.Instruction, b int32) error {
	t := ins.ValueType()
	o, lane, bits := ir.Opcode(0), t.LaneBits, uint8(128)
	zeroVector, zeroCond := -1, ir.BranchCondition(0)
	vector := t.Kind == ir.VectorKind && t.Bits() == 128
	switch ins.Op {
	case ir.OpVLoad:
		o = bOpVLoad
	case ir.OpVStore:
		o = bOpVStore
	case ir.OpVZero:
		o = bOpVZero
	case ir.OpVSplat:
		o = bOpVSplat
	case ir.OpVExtract:
		o, lane, bits, vector = bOpVExtract, ins.Bits, ins.Bits, true
	case ir.OpVInsert, ir.OpVInsertZero:
		o = bOpVInsert
		if e.loadIntoZero(id, ins, lane) {
			o = bOpVScalar
		}
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		o = bOpVBinary
	case carrylessOp:
		// imm: the selector (instruction).
		o = bOpVBinary
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		o = bOpVShift
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax,
		ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		o = bOpVBinary
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		// Two vectors of twice the lane width.
		o = bOpVBinary
	case ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		// One vector and an immediate (a conversion's semantics).
		o = bOpVShift
	case ir.OpVExtendUnsigned, ir.OpVExtendSigned:
		// One vector and an immediate (the half), as a shift has.
		o = bOpVShift
	case ir.OpVShuffle:
		o = bOpVShuffle
	case ir.OpVReinterpret:
		// The bits stay; only the lane view changes: a copy, which uses in
		// the block read through (resolveVars).
		o = bOpCopy
	case ir.OpVConst:
		// A 16-byte literal-pool entry (collectLiterals).
		if len(ins.Data) != 16 {
			return baselineInvalid(id, ins.Op, "vector constant of %d bytes", len(ins.Data))
		}
		o = bOpVConst
		if [2]uint64{binary.LittleEndian.Uint64(ins.Data), binary.LittleEndian.Uint64(ins.Data[8:])} == ([2]uint64{}) {
			// All zeros: the zeroing instruction beats a pool load.
			o = bOpVZero
		}
	case ir.OpVCompare, ir.OpVFCompare:
		// A mask of all-ones or zero lanes, at its inputs' lane width.
		o, lane, vector = bOpVBinary, ins.Bits, t.Kind == ir.MaskKind && uint(t.Lanes)*uint(ins.Bits) == 128
		if ins.Op == ir.OpVCompare {
			if v, c, ok := e.zeroCompare(id, ins); ok {
				// A compare against a zero vector: a one-operand record
				// (CMEQ, CMGT, ... #0), whose zero vector then has no reader.
				o, zeroVector, zeroCond = bOpVShift, v, c
			}
		}
	case ir.OpVMaskBits:
		if uint(ins.A) >= uint(id) {
			return baselineInvalid(id, ins.Op, "uses value %d, which does not precede it", ins.A)
		}
		o, lane, bits, vector = bOpVExtract, e.recs[ins.A].lane, ins.Bits, true
	case ir.OpVMaskVector:
		o = bOpCopy
	case ir.OpSelect:
		o = bOpVSelect
	}
	if isIntrinsic(ins.Op) {
		if isEstimate(ins) && (e.archID != archAMD64 || len(ins.Args) != 1 || t != ir.Vec(4, 32)) {
			return baselineUnsupported("estimate requires an amd64 XMM piece")
		}
		o = bOpIntrinsic1 + ir.Opcode(len(ins.Args)-1)
		if len(ins.Args) == 3 && e.archID == archAMD64 {
			e.m.allocatable &^= regBit(fpBase + 14)
		}
	}
	if o == 0 || !vector || lane != 8 && lane != 16 && lane != 32 && lane != 64 {
		return baselineUnsupported("vector operation %v of %+v", ins.Op, t)
	}
	shape := &baselineShapes[o]
	n := len(e.recs)
	if n >= cap(e.recs) || n >= cap(e.vblock) {
		e.recs = slices.Grow(e.recs, 1)
		e.vblock = slices.Grow(e.vblock[:n], cap(e.recs)-n)
	}
	e.recs, e.vblock = e.recs[:n+1], e.vblock[:n+1]
	r := &e.recs[n]
	*r = bRec{imm: ins.Imm, a: noValue, b: noValue, c: noValue, op: o, bits: bits, fpu: shape.fpUse, lane: lane}
	if zeroVector >= 0 {
		r.imm = uint64(zeroCond)
	}
	e.vblock[n] = uint32(b)
	if shape.defFP || o == bOpCopy {
		r.fl |= rfDefFP
	}
	e.fpArith = true
	if o == bOpVBinary || o == bOpVInsert || o == bOpVShift || ins.Op == ir.OpVMaskBits {
		r.x = uint32(ins.Op)
	}
	if ins.Op == ir.OpVMaskBits {
		// The encoder takes the mask's lane width in Imm.
		r.imm = uint64(lane)
	}
	if ins.Op == ir.OpVMaskBits && e.archID == archARM64 {
		// NEON's mask packing works in V30 and V31.
		e.m.allocatable &^= regBit(fpBase + 30)
	}
	if o == bOpVShuffle {
		imm, disp := shuffleImmediates(ins.Data)
		r.imm = uint64(len(e.vshuffles))
		e.vshuffles = append(e.vshuffles, [2]uint64{imm, disp})
		if e.archID == archARM64 {
			// NEON shuffles build their index table in V30 and V31.
			e.m.allocatable &^= regBit(fpBase + 30)
		}
	}
	// Each operand precedes it, and is a vector where the shape reads one
	// in the FP bank.
	ops := [3]int{ins.A, ins.B, ins.C}
	if o == bOpVScalar {
		ops[0] = ins.B
	}
	if zeroVector >= 0 {
		ops[0] = zeroVector
	}
	for j := 0; j < int(shape.operands); j++ {
		x := ops[j]
		if uint(x) >= uint(id) || !baselineValue[e.recs[x].op] {
			_, err := e.operand(id, x, ins)
			return err
		}
		if e.isVector(uint32(x)) != (shape.fpUse&(1<<j) != 0 && o != bOpVScalar || o == bOpCopy) {
			return baselineInvalid(id, ins.Op, "operand %d is not of the operation's kind", x)
		}
		switch j {
		case 0:
			r.a = uint32(x)
		case 1:
			r.b = uint32(x)
		default:
			r.c = uint32(x)
		}
	}
	switch o {
	case bOpVLoad:
		e.memRead, e.loads = true, true
		if e.archID == archARM64 {
			e.markAddress(id, r, b)
		}
	case bOpVStore:
		e.memWrite, e.stores = true, true
		if e.archID == archARM64 {
			e.markAddress(id, r, b)
		}
	case bOpVConst:
		r.imm = uint64(len(e.vconsts))
		e.vconsts = append(e.vconsts, [2]uint64{binary.LittleEndian.Uint64(ins.Data), binary.LittleEndian.Uint64(ins.Data[8:])})
		e.vectorConsts = true
	case bOpVSplat:
		e.vectorConsts = e.vectorConsts || e.recs[r.a].op == ir.OpConst
	}
	return nil
}

// isVectorRecord reports whether o is a vector record's opcode.
func isVectorRecord(o ir.Opcode) bool {
	return vectorIntrinsic(o) || o >= bOpVLoad && o <= bOpVShuffle || o == bOpVSelect || o == bOpVScalar
}

// zeroCompare reports whether vector compare id (ins) on arm64 has a zero
// vector (bOpVZero) as exactly one of its operands, and returns the other
// operand with the condition as it reads against zero on the right: the
// condition swapped when the zero is on the left, and an unsigned one
// replaced by the signed-neutral one that holds the same lanes (Below zero
// is never true and AboveEqual always, which keep the register form;
// BelowEqual is Equal and Above is NotEqual).
func (e *baselineEngine) zeroCompare(id int, ins *ir.Instruction) (int, ir.BranchCondition, bool) {
	if e.archID != archARM64 || uint(ins.A) >= uint(id) || uint(ins.B) >= uint(id) {
		return 0, 0, false
	}
	za, zb := e.recs[ins.A].op == bOpVZero, e.recs[ins.B].op == bOpVZero
	if za == zb {
		return 0, 0, false
	}
	v, c := ins.A, ir.BranchCondition(ins.Imm)
	if za {
		v = ins.B
		switch c {
		case ir.BranchLess:
			c = ir.BranchGreater
		case ir.BranchGreater:
			c = ir.BranchLess
		case ir.BranchLessEqual:
			c = ir.BranchGreaterEqual
		case ir.BranchGreaterEqual:
			c = ir.BranchLessEqual
		case ir.BranchBelow:
			c = ir.BranchAbove
		case ir.BranchAbove:
			c = ir.BranchBelow
		case ir.BranchBelowEqual:
			c = ir.BranchAboveEqual
		case ir.BranchAboveEqual:
			c = ir.BranchBelowEqual
		}
	}
	switch c {
	case ir.BranchBelowEqual:
		c = ir.BranchEqual
	case ir.BranchAbove:
		c = ir.BranchNotEqual
	case ir.BranchBelow, ir.BranchAboveEqual:
		return 0, 0, false
	}
	return v, c, true
}

// bOpVScalar is a vector whose lane 0 is scalar a, read in the FP bank, and
// whose other lanes are zero. a is a load of the lane's width (loadIntoZero),
// so its FP register already holds that vector.
const bOpVScalar ir.Opcode = 251

// loadIntoZero reports whether vector insert id (ins) puts a load into lane
// 0 of a zero vector (OpVZero or an all-zero OpVConst), on arm64 or amd64,
// with only pure records between the load and the insert. Read in the FP
// bank, the load is the vector itself: arm64's LDR S and LDR D and amd64's
// MOVSS and MOVSD from memory zero the rest of the register, and so do the
// GP-to-FP moves (FMOV, MOVD and MOVQ) and the 8-byte reloads of a load
// first defined in a general register. No call lies in between, so no
// callee-saved register that keeps only 64 bits has held it.
func (e *baselineEngine) loadIntoZero(id int, ins *ir.Instruction, lane uint8) bool {
	if e.archID != archARM64 && e.archID != archAMD64 || ins.Imm != 0 || uint(ins.A) >= uint(id) || uint(ins.B) >= uint(id) {
		return false
	}
	if z := &e.recs[ins.A]; z.op != bOpVZero && (z.op != bOpVConst || e.vconsts[z.imm] != [2]uint64{}) {
		return false
	}
	if r := &e.recs[ins.B]; !(r.op == ir.OpLoad32 && lane == 32 || r.op == ir.OpLoad64 && lane == 64) {
		return false
	}
	for k := ins.B + 1; k < id; k++ {
		if !baselineShapes[e.recs[k].op].pure {
			return false
		}
	}
	return true
}

// bOpVSelect is a mask select: a the mask, b and c the vectors where it is
// set and clear. It takes the number below bOpCopy.
const bOpVSelect ir.Opcode = 249

// The vector records stay below the hardening records.
var _ [bOpBlind - bOpVShuffle - 1]struct{}

// isVector reports whether value v is a 128-bit vector: scalar records are
// at most 64 bits wide. A pseudo value past the records stands for a Var
// part's entry content, a vector for a vector Var.
func (e *baselineEngine) isVector(v uint32) bool {
	n := uint32(len(e.recs))
	if v < n {
		return e.recs[v].bits == 128
	}
	p := v - n
	return p < uint32(len(e.partVar)) && e.vars[e.partVar[p]].bits == 128
}

// vectorPlain records vector label parameter, Get or Set id of block b as
// the ordinary operation, 128 bits wide in the floating-point bank: the
// legalizer gives each a 128-bit piece type (pieceType).
func (e *baselineEngine) vectorPlain(id int, ins *ir.Instruction, b int32) error {
	t := ins.Type
	if t.Kind != ir.VectorKind || t.Bits() != 128 {
		return baselineUnsupported("vector %v of %+v", ins.Op, t)
	}
	plain := *ins
	plain.Type, plain.Bits = ir.Type{}, 64
	if err := e.instruction(id, &plain, b); err != nil {
		return err
	}
	r := &e.recs[len(e.recs)-1]
	r.bits, r.lane = 128, t.LaneBits
	e.fpArith = true
	switch ins.Op {
	case ir.OpSet:
		if e.vars[r.x].bits != 128 || !e.isVector(r.a) {
			return baselineInvalid(id, ins.Op, "Set of vector Var %d from a value of another kind", r.x)
		}
		r.fpu |= 1
	case ir.OpGet:
		if e.vars[r.x].bits != 128 {
			return baselineInvalid(id, ins.Op, "vector Get of Var %d of another kind", r.x)
		}
		r.fl |= rfDefFP
	default:
		r.fl |= rfDefFP
	}
	return nil
}

// vectorSlot returns a new 16-byte slot pair, the first of its two slots.
// arm64 addresses a Q register's slot with an offset scaled by 16, and
// POWER9 lxv and stxv take a 16-byte aligned displacement (128 + 8*slot
// from r1; other ppc64le offsets fall back to lxvd2x and stxvd2x).
func (e *baselineEngine) vectorSlot() int32 {
	a := &e.alloc
	s := a.nslots
	switch {
	case e.archID == archARM64:
		off := s
		if e.options.Stack == abi.StackPlatform {
			off += 1 + int32(e.m.goHomes)
		}
		s += off % 2
	case e.target.architecture == "ppc64le":
		s += s % 2
	}
	a.nslots = s + 2
	return s
}

// vectorPoolSlot returns a free block-local 16-byte slot pair.
func (e *baselineEngine) vectorPoolSlot() int32 {
	a := &e.alloc
	if e.checkpoints {
		// As poolSlot.
		return e.vectorSlot()
	}
	if n := len(a.vpoolFree); n > 0 {
		s := a.vpoolFree[n-1]
		a.vpoolFree = a.vpoolFree[:n-1]
		return s
	}
	s := e.vectorSlot()
	a.vpool = append(a.vpool, s)
	return s
}

// lowerVector emits vector record r, with its registers chosen: dst for
// the result and src for the operands.
func (e *baselineEngine) lowerVector(r *bRec, dst int8, src [3]int8) {
	p := bPhys{k: pkVector, w: r.lane, a: dst, b: src[0], c: noReg, imm: r.imm}
	if r.op == bOpVShuffle || r.op == bOpVExtract && ir.Opcode(r.x) == ir.OpVMaskBits {
		// Shuffles and mask packing also write a temporary outside the
		// scratch register: V30 on arm64 (not allocatable then), vr0 on
		// loong64. The report lists it.
		switch {
		case e.archID == archARM64:
			e.alloc.used |= regBit(fpBase + 30)
		case e.target != nil && e.target.architecture == "loong64":
			e.alloc.used |= regBit(loong64F0)
		}
	}
	switch r.op {
	case bOpVConst:
		// A 128-bit literal load; collectLiterals gives it pool entries.
		e.put(bPhys{k: pkLiteral, w: 128, a: dst, imm: r.imm})
		return
	case bOpVLoad:
		p.sub = uint8(ir.OpVLoad)
	case bOpVStore:
		// The encoder takes the address in A and the vector in B.
		p.sub, p.a, p.b = uint8(ir.OpVStore), src[0], src[1]
	case bOpVZero:
		p.sub, p.b = uint8(ir.OpVZero), noReg
	case bOpVSplat:
		p.sub = uint8(ir.OpVSplat)
	case bOpVExtract:
		p.sub = uint8(ir.OpVExtract)
		if r.x != 0 {
			p.sub = uint8(r.x)
		}
	case bOpVSelect:
		p.sub, p.c, p.d = uint8(ir.OpSelect), src[1], src[2]
	case bOpVInsert:
		p.sub, p.c = uint8(r.x), src[1]
		if src[1] == noReg {
			// A folded zero scalar (arm64 foldable): register 31 is XZR
			// in INS.
			p.c = 31
		}
	case bOpVScalar:
		if dst != src[0] {
			e.put(bPhys{k: pkMove, w: 128, a: dst, b: src[0]})
		}
		return
	case bOpVShift:
		p.sub = uint8(r.x)
		if o := ir.Opcode(r.x); e.archID == archARM64 && p.a == p.b && (o == ir.OpRotateLeft || o == ir.OpRotateRight) {
			// An in-place NEON rotation takes V30, which the engine
			// allocates: rotating a copy needs no temporary.
			e.put(bPhys{k: pkMove, w: 128, a: e.m.scratchFP, b: p.b})
			p.b = e.m.scratchFP
		}
	case bOpVShuffle:
		p.sub, p.c = uint8(ir.OpVShuffle), src[1]
	case bOpVBinary:
		p.sub, p.c = uint8(r.x), src[1]
		if e.archID == archARM64 && ir.Opcode(r.x) == carrylessOp && (r.imm == 1 || r.imm == 2) {
			// A mixed selector first swaps one input's halves into V31.
			e.alloc.used |= regBit(e.m.scratchFP)
		}
		if e.archID == archAMD64 && p.a == p.c && p.a != p.b {
			// SSE2 is two-address: the encoder first copies B to A,
			// which must not hold C. Its compares, float lanes, minimum,
			// maximum and narrowing accept every aliasing.
			switch o := ir.Opcode(r.x); o {
			case ir.OpVCompare, ir.OpVFCompare, ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax,
				ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned, ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
			case ir.OpAdd, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
				p.b, p.c = p.c, p.b
			default:
				e.put(bPhys{k: pkMove, w: 128, a: e.m.scratchFP, b: p.c})
				p.c = e.m.scratchFP
			}
		}
	}
	e.put(p)
}

// vectorInstruction is physical vector operation p as the target's vector
// encoder takes it. A shuffle's imm indexes its lane indices in vshuffles.
func (e *baselineEngine) vectorInstruction(p *bPhys) machine.Instruction {
	switch ir.Opcode(p.sub) {
	case ir.OpVZeroUpper:
		return machine.Instruction{Op: machine.OpVZeroUpper}
	case ir.OpVZeroAll:
		return machine.Instruction{Op: machine.OpVZeroAll}
	}
	ins := machine.Instruction{Op: machine.OpVector, Arithmetic: op.Opcode(p.sub), Bits: p.w, VectorType: ir.Vec(128/uint16(p.w), p.w), Imm: p.imm}
	if isIntrinsic(ir.Opcode(p.sub)) {
		x := machine.Instruction{Op: machineIntrinsic, Bits: p.w, A: breg(p.a), B: breg(p.b), Imm: p.imm}
		if p.c != noReg {
			x.C = breg(p.c)
		}
		if p.d != noReg {
			x.D = breg(p.d)
		}
		return x
	}
	if ins.Arithmetic == op.OpVShuffle {
		ins.Imm, ins.Disp = e.vshuffles[p.imm][0], e.vshuffles[p.imm][1]
	}
	if p.a != noReg {
		ins.A = breg(p.a)
	}
	if p.b != noReg {
		ins.B = breg(p.b)
	}
	if ins.Arithmetic == op.OpVLoad || ins.Arithmetic == op.OpVStore {
		// A folded address's displacement (putMemory).
		ins.Imm, ins.Disp = 0, p.imm
	}
	if p.c != noReg {
		ins.C = breg(p.c)
		// A folded address's index (lowerFoldedMemory).
		ins.Indexed = ins.Arithmetic == op.OpVLoad || ins.Arithmetic == op.OpVStore
	}
	if p.sub == uint8(ir.OpSelect) {
		ins.D = breg(p.d)
	}
	if p.sub == uint8(ir.OpVCompare) && p.c == noReg {
		// A compare against zero (zeroCompare); C is unused.
		ins.Disp = 1
	}
	return ins
}

// vectorMemory is a 128-bit move, spill or reload (pkMove, pkSpill or
// pkReload of w 128) as the target's vector encoder takes it.
func vectorMemory(p *bPhys) machine.Instruction {
	switch p.k {
	case pkSpill:
		return machine.Instruction{Op: machine.OpVectorSpill, A: breg(p.a), Slot: int(p.imm)}
	case pkReload:
		return machine.Instruction{Op: machine.OpVectorReload, A: breg(p.a), Slot: int(p.imm)}
	}
	return machine.Instruction{Op: machine.OpVectorMove, A: breg(p.a), B: breg(p.b)}
}
