package compile

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sync"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// Only synchronous baseline consumers borrow storage. SSA programs can
// outlive lowering, so they always get their own backing array.
var engineVectorRows sync.Pool

func releaseEngineVectorRows(rows []ir.Instruction) {
	// Bound retained storage even after heavy scalar expansion.
	if cap(rows) > 4096 || bufferBytes(rows) > scratchPointerLimit {
		return
	}
	clear(rows)
	rows = rows[:0]
	engineVectorRows.Put(&rows)
}

type vectorPiece struct {
	id     int
	t      ir.Type
	native bool
}
type legalizedValue struct {
	pieces []vectorPiece
	lanes  []int
}

// These indexes are private to one legalization. Neither the output
// nor its report refers to the tables, even when rows escape to SSA.
type vectorIndexes struct {
	values   []legalizedValue
	boundary []int
}

var vectorIndexPool sync.Pool

func (x *vectorIndexes) reset() bool {
	if bufferBytes(x.values)+bufferBytes(x.boundary) > scratchPointerLimit {
		return false
	}
	clear(x.values)
	clear(x.boundary)
	return true
}

func (x *vectorIndexes) release() {
	if x.reset() {
		vectorIndexPool.Put(x)
	}
}

type vectorLegalizer struct {
	crypto    cryptoFeatures
	mathExtra int
	source    *ir.Program
	out       *ir.Program
	values    []legalizedValue
	boundary  []int
	arch      string
	bits      uint8
	native    bool
	// engine restricts native pieces to the operations the baseline
	// engine encodes (baselineNativeVector).
	engine bool
	// power10 marks a POWER10 target in engine mode, whose 64-bit lane
	// multiply is native.
	power10    bool
	byteMemory bool
	// faultAccess marks, for the baseline engine (legalizeVectorsWithStorage's
	// baseline, and baselineVectors segment by segment), the instructions
	// that end an ir.TermAccess segment: the engine lowers a narrow access
	// the fallback would split (unaligned on riscv64, loong64 and ppc64le,
	// or big-endian) inside the access's fault range, so it stays one
	// instruction (docs/fault-tables.md).
	faultAccess []bool
	mathNaN     MathNaN
	info        VectorInfo
	reports     []abi.VectorOperation
	variableIDs [][]int
	// stack lays out the stack areas of a whole program (item 5); a
	// segment's legalization leaves them to the baseline engine.
	stack *stackLegalization
	// skipZero is Func.SkipStackAreaZeroing without Harden: zeroStack
	// stores zero to the last slot only, which keeps the frame's size.
	skipZero bool
	// ebpf is the eBPF CPU's features, which decide what ebpfExpands
	// expands.
	ebpf ebpfCPU
	// floatIntrinsics names the scalar float intrinsics selection takes
	// whole (floatIntrinsicTarget), which stay calls; nil for none.
	floatIntrinsics floatIntrinsicTarget
	// The arenas back lane and piece lists, which are short and live as long
	// as the legalizer; carving them from shared chunks avoids one allocation
	// each.
	laneArena  []int
	pieceArena []vectorPiece
	// unpacked lists the values whose lanes unpack extracted from native
	// pieces. The extractions belong to the block that made them, so a
	// block start drops them (blockStarts).
	unpacked    []int
	blockStarts []bool
}

// lanesFor returns an empty lane list with room for n lanes. Appending past
// n reallocates, so lists never overlap.
func (l *vectorLegalizer) lanesFor(n int) []int { return carve(&l.laneArena, n) }

// lane returns a one-lane list holding value.
func (l *vectorLegalizer) lane(value int) []int { return append(l.lanesFor(1), value) }

// legalizedBudget bounds the scalar program legalization may produce, so
// compile cost follows the IR size a caller limits. Lane-wise lowering stays
// far below it; a carryless multiply without native support costs about 500
// instructions per 64-bit pair, so many of them in a small program reach it.
func legalizedBudget(sourceInstructions int) int {
	return 64*sourceInstructions + 1<<17
}

func legalizeVectors(source *ir.Program, options compileOptions) (*ir.Program, []abi.VectorOperation, error) {
	return legalizeVectorsWithMemoryFallback(source, options, false)
}

func legalizeVectorsWithMemoryFallback(source *ir.Program, options compileOptions, byteMemory bool) (*ir.Program, []abi.VectorOperation, error) {
	return legalizeVectorsFor(source, options, byteMemory, false)
}

// legalizerNative reports whether the legalizer makes native pieces for a
// target with info's features: with SSE2, NEON, LSX or SIMD128, and with VSX
// in engine mode only, since the SSA pipeline has no ppc64le vector homes.
func legalizerNative(info VectorInfo, engine bool) bool {
	for _, f := range info.Features {
		if f == "sse2" || f == "neon" || f == "lsx" || f == "simd128" || f == "vsx" && engine {
			return true
		}
	}
	return false
}

// legalizeVectorsFor legalizes as legalizeVectorsWithMemoryFallback does;
// for the baseline engine, native pieces are those it encodes.
func legalizeVectorsFor(source *ir.Program, options compileOptions, byteMemory, engine bool) (*ir.Program, []abi.VectorOperation, error) {
	return legalizeVectorsWithStorage(source, options, byteMemory, engine, engine)
}

// Storage lifetime is independent of native vector support. A scalarized
// baseline fallback consumes its rows synchronously too. With baseline, the
// baseline engine consumes the result: it borrows the rows, and its
// prologue zeroes the stack areas, so the legalizer stores no zeros.
func legalizeVectorsWithStorage(source *ir.Program, options compileOptions, byteMemory, engine, baseline bool) (*ir.Program, []abi.VectorOperation, error) {
	if err := validateVectorFeatures(options); err != nil {
		return nil, nil, err
	}
	has := false
	ebpf := ebpfCPUOf(options)
	for i := range source.Instructions {
		ins := &source.Instructions[i]
		has = isIntrinsic(ins.Op) || ins.IsVector() || batchAScalar(ins.Op) || narrowMemoryFallback(*ins, options.Architecture) || byteMemory && ins.NarrowMemoryBits() != 0 ||
			ebpfLegalized(options.Architecture, ebpf, ins) || plainAtomics(targetArchitecture(options), ebpf, ins) ||
			wasmSoftfloat(targetArchitecture(options), ins)
		if has {
			break
		}
	}
	has = has || len(source.StackAreas) != 0
	if !has {
		return source, nil, nil
	}
	arch := options.Architecture
	if arch == "" {
		arch = runtime.GOARCH
	}
	bits := uint8(64)
	if arch == "386" || arch == "wasm" {
		// The native width: of addresses and stack slots.
		bits = 32
	}
	info := vectorInfo(options)
	if arch == "wasm" {
		// The Wasm emitter keeps 128-bit vectors whole across blocks and in
		// Vars, as v128 locals, as the baseline engine does: the legalizer
		// runs in engine mode, with the operations SIMD128 has
		// (wasmNativeVector).
		engine = true
	}
	native := legalizerNative(info, engine)
	// The baseline engine keeps 128-bit vectors whole across blocks and in
	// Vars (pieceType); otherwise labeled vector homes are scalarized. Entry
	// and call ABI remain scalar.
	native = native && (engine || source.Control == nil && len(source.Variables) == 0)
	n := len(source.Instructions)
	indexes, _ := vectorIndexPool.Get().(*vectorIndexes)
	if indexes == nil {
		indexes = new(vectorIndexes)
	}
	if cap(indexes.values) < n {
		indexes.values = make([]legalizedValue, n)
	}
	if cap(indexes.boundary) < n+1 {
		indexes.boundary = make([]int, n+1)
	}
	indexes.values = indexes.values[:n]
	indexes.boundary = indexes.boundary[:n+1]
	defer indexes.release()
	l := &vectorLegalizer{source: source, out: &ir.Program{Result: -1}, values: indexes.values, boundary: indexes.boundary, arch: arch, bits: bits, native: native, engine: engine, byteMemory: byteMemory, info: info, mathNaN: options.MathNaN,
		skipZero: options.SkipStackAreaZeroing && !options.Harden, ebpf: ebpf, floatIntrinsics: options.floatIntrinsics}
	if CryptoLowering && engine && arch != "wasm" {
		l.enableCrypto(options)
	}
	l.power10 = engine && arch == "ppc64le" && ppcLevel(options) == abi.PPC64Power10
	if baseline && source.Control != nil {
		for _, step := range source.Control.Steps {
			if !step.IsLabel && step.Term == ir.TermAccess && step.End > step.Start {
				if l.faultAccess == nil {
					l.faultAccess = make([]bool, n)
				}
				l.faultAccess[step.End-1] = true
			}
		}
	}
	l.initializeVariables()
	l.out.ParameterTypes, l.out.Finalizers, l.out.Signature, l.out.HostPointerBits = source.ParameterTypes, source.Finalizers, source.Signature, source.HostPointerBits
	if arch == "ebpf" {
		l.out.Signature = ebpfIntegerWords(l.out.Signature)
	}
	if len(source.StackAreas) != 0 {
		l.prepareStack()
		if baseline {
			// The engine's prologue zeroes the areas (or, with
			// SkipStackAreaZeroing, leaves them), and sizes its frame
			// from them: no zeroing code.
			l.stack.zeroAt = -1
		}
	}
	if baseline {
		if rows, ok := engineVectorRows.Get().(*[]ir.Instruction); ok {
			l.out.Instructions = *rows
		}
	}
	if n := l.instructionCapacity(); cap(l.out.Instructions) < n {
		l.out.Instructions = make([]ir.Instruction, 0, n)
	}
	budget := legalizedBudget(len(source.Instructions))
	if c := source.Control; c != nil && native {
		l.blockStarts = make([]bool, len(source.Instructions)+1)
		for _, step := range c.Steps {
			if !step.IsLabel {
				l.blockStarts[step.Start] = true
			}
		}
	}
	for id, ins := range source.Instructions {
		if l.stack != nil && id == l.stack.zeroAt {
			l.zeroStack()
		}
		if l.blockStarts != nil && l.blockStarts[id] {
			for _, x := range l.unpacked {
				l.values[x].lanes = nil
			}
			l.unpacked = l.unpacked[:0]
		}
		l.boundary[id] = len(l.out.Instructions)
		if err := l.operation(id, ins); err != nil {
			return nil, nil, fmt.Errorf("SIMD value %d: %w", id, err)
		}
		if len(l.out.Instructions) > budget+l.mathExtra {
			return nil, nil, fmt.Errorf("SIMD value %d: scalar lowering exceeds %d instructions for a %d-instruction program: %w",
				id, budget+l.mathExtra, len(source.Instructions), ErrBackendLimit)
		}
	}
	if l.stack != nil && l.stack.zeroAt == len(source.Instructions) {
		l.zeroStack()
	}
	l.boundary[len(source.Instructions)] = len(l.out.Instructions)
	l.finishVariables()
	// Engine rows are temporary. Compact only storage retained by SSA.
	// Common native plans fit the estimate closely and transfer their storage
	// directly. Conservative scalar/permutation bounds must not inflate the
	// legalized program: compact them when the unused tail is large.
	if !engine && cap(l.out.Instructions)-len(l.out.Instructions) > max(64, len(l.out.Instructions)/4) {
		l.out.Instructions = append(make([]ir.Instruction, 0, len(l.out.Instructions)), l.out.Instructions...)
	}
	scalar := func(id int) int {
		if id < 0 {
			return id
		}
		return l.values[id].lanes[0]
	}
	if source.Control == nil {
		l.out.Result = scalar(source.Result)
		for _, id := range source.ResultParts {
			l.out.ResultParts = append(l.out.ResultParts, scalar(id))
		}
	}
	for _, exit := range source.ScopeExits {
		copy := exit
		copy.Enter, copy.Position = l.boundary[exit.Enter], l.boundary[exit.Position]
		copy.Hidden, copy.Exports = nil, nil
		for _, id := range exit.Hidden {
			for _, p := range l.values[id].pieces {
				copy.Hidden = append(copy.Hidden, p.id)
			}
			if len(l.values[id].pieces) == 0 {
				copy.Hidden = append(copy.Hidden, l.values[id].lanes...)
			}
		}
		for _, id := range exit.Exports {
			for _, p := range l.values[id].pieces {
				copy.Exports = append(copy.Exports, p.id)
			}
			if len(l.values[id].pieces) == 0 {
				copy.Exports = append(copy.Exports, l.values[id].lanes...)
			}
		}
		l.out.ScopeExits = append(l.out.ScopeExits, copy)
	}
	if source.Control != nil {
		// Clone only control: the detached source instruction graph is read-only.
		c := (&ir.Program{Control: source.Control}).Clone().Control
		l.out.Control = c
		types, typed := make([][]ir.Type, len(c.ParamBits)), false
		for label, widths := range c.ParamBits {
			expanded := []uint8{}
			for i, w := range widths {
				t := ir.Scalar(w)
				if len(source.Control.ParamTypes) != 0 {
					t = source.Control.ParamTypes[label][i]
				}
				if l.pieceType(t) {
					piece := ir.Vec(128/uint16(t.LaneBits), t.LaneBits)
					for range t.Bits() / 128 {
						expanded = append(expanded, t.LaneBits)
						types[label] = append(types[label], piece)
					}
					typed = true
					continue
				}
				if t.Kind == ir.VectorKind {
					for n := uint16(0); n < t.Lanes; n++ {
						expanded = append(expanded, t.LaneBits)
					}
				} else if t.Kind == ir.MaskKind {
					for n := uint16(0); n < t.Lanes; n++ {
						expanded = append(expanded, 8)
					}
				} else {
					expanded = append(expanded, w)
				}
				// Every entry but a piece is a scalar of its width.
				for _, w := range expanded[len(types[label]):] {
					types[label] = append(types[label], ir.Scalar(w))
				}
			}
			c.ParamBits[label] = expanded
			c.Params[label] = len(expanded)
		}
		c.ParamTypes = nil
		if typed {
			c.ParamTypes = types
		}
		for i, step := range c.Steps {
			if step.IsLabel {
				continue
			}
			start, end := step.Start, step.End
			step.Start, step.End = l.boundary[step.Start], l.boundary[step.End]
			if step.Term == ir.TermAccess && end > start {
				// The access stays one instruction, the segment's last.
				if at := l.boundary[end-1]; step.End != at+1 || l.out.Instructions[at].Op != source.Instructions[end-1].Op {
					return nil, nil, splitAccessError(source.Instructions[end-1].Op)
				}
			}
			if step.Term == ir.TermSwitch {
				step.Selector = scalar(step.Selector)
			} else if termUsesResult(step.Term, step.Result) {
				step.Result = scalar(step.Result)
			}
			for j, id := range step.ResultParts {
				step.ResultParts[j] = scalar(id)
			}
			expand := func(ids []int) []int {
				out := []int{}
				for _, id := range ids {
					out = append(out, l.parts(id)...)
				}
				return out
			}
			step.Values, step.Args, step.OtherArgs = expand(step.Values), expand(step.Args), expand(step.OtherArgs)
			var mapped *ir.PredicateExpr
			var err error
			if step.Term == ir.TermBranch {
				mapped, err = mapVectorPredicate(step.Predicate, scalar)
			}
			if err != nil {
				return nil, nil, err
			}
			step.Predicate = mapped
			c.Steps[i] = step
		}
		if l.stack != nil && l.stack.zeroAt == 0 {
			placeStackZero(c)
		}
	}
	if err := l.out.Validate(); err != nil {
		return nil, nil, err
	}
	return l.out, l.reports, nil
}

func mapVectorPredicate(p *ir.PredicateExpr, scalar func(int) int) (*ir.PredicateExpr, error) {
	if p == nil {
		return nil, nil
	}
	p = ir.RebasePredicate(p, 0)
	for node, err := range predicateComparisons(p) {
		if err != nil {
			return nil, err
		}
		node.Value = scalar(node.Value)
		if node.WithValue {
			node.Other = scalar(node.Other)
		}
		if node.HasAnchor {
			node.Anchor = scalar(node.Anchor)
		}
	}
	return p, nil
}

func (l *vectorLegalizer) emit(ins ir.Instruction) int {
	if wasmSoftfloat(l.arch, &ins) {
		return l.ebpfSoftfloat(ins)
	}
	if l.arch == "ebpf" {
		if ebpfFloatOperation(ins.Op) {
			return l.ebpfSoftfloat(ins)
		}
		if ins.Signature != nil {
			sig := ebpfIntegerWords(*ins.Signature)
			ins.Signature = &sig
		}
	}
	id := len(l.out.Instructions)
	l.out.Instructions = append(l.out.Instructions, ins)
	return id
}

func (l *vectorLegalizer) constant(bits uint8, x uint64) int {
	return l.emit(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: x & (^uint64(0) >> (64 - bits))})
}

func (l *vectorLegalizer) cast(id int, bits uint8) int {
	return l.emit(ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: id})
}

func (l *vectorLegalizer) binary(op ir.Opcode, bits uint8, a, b int) int {
	return l.emit(ir.Instruction{Op: op, Bits: bits, A: a, B: b})
}

func (l *vectorLegalizer) address(base int, offset int) int {
	if l.out.Instructions[base].ValueType() != ir.Scalar(l.bits) {
		base = l.cast(base, l.bits)
	}
	if offset == 0 {
		return base
	}
	return l.binary(ir.OpAdd, l.bits, base, l.constant(l.bits, uint64(offset)))
}

func (l *vectorLegalizer) unpack(id int) []int {
	value := &l.values[id]
	if len(value.lanes) != 0 {
		return value.lanes
	}
	for _, p := range value.pieces {
		for n := uint16(0); n < p.t.Lanes; n++ {
			value.lanes = append(value.lanes, l.emit(ir.Instruction{Op: ir.OpVExtract, Bits: p.t.LaneBits, A: p.id, Imm: uint64(n)}))
		}
	}
	if len(value.pieces) != 0 && l.blockStarts != nil {
		l.unpacked = append(l.unpacked, id)
	}
	return value.lanes
}

func (l *vectorLegalizer) pack(t ir.Type, lanes []int) legalizedValue {
	if !l.native || t.Kind != ir.VectorKind || t.Bits()%128 != 0 {
		return legalizedValue{lanes: lanes}
	}
	chunk := int(128 / uint16(t.LaneBits))
	out := legalizedValue{pieces: carve(&l.pieceArena, len(lanes)/chunk)}
	for start := 0; start < len(lanes); start += chunk {
		shape := ir.Vec(uint16(chunk), t.LaneBits)
		v := l.emit(ir.Instruction{Op: ir.OpVZero, Type: shape, Bits: t.LaneBits})
		for i, scalar := range lanes[start : start+chunk] {
			v = l.emit(ir.Instruction{Op: ir.OpVInsertZero, Type: shape, Bits: t.LaneBits, A: v, B: scalar, Imm: uint64(i)})
		}
		out.pieces = append(out.pieces, vectorPiece{v, shape, true})
	}
	return out
}

func (l *vectorLegalizer) scalarLoad(bits uint8, address int, order ir.ByteOrder) int {
	if bits == 64 {
		return l.emit(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: address, ByteOrder: order})
	}
	result := l.constant(bits, 0)
	big := order == ir.ByteOrderBigEndian
	for n := 0; n < int(bits/8); n++ {
		byteValue := l.emit(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: l.address(address, n)})
		byteValue = l.cast(byteValue, bits)
		shift := n * 8
		if big {
			shift = int(bits) - 8 - shift
		}
		if shift != 0 {
			byteValue = l.emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: bits, A: byteValue, Imm: uint64(shift)})
		}
		result = l.binary(ir.OpOr, bits, result, byteValue)
	}
	return result
}

func (l *vectorLegalizer) scalarStore(bits uint8, address, value int, order ir.ByteOrder) {
	if bits == 64 {
		l.emit(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: address, B: value, ByteOrder: order})
		return
	}
	big := order == ir.ByteOrderBigEndian
	for n := 0; n < int(bits/8); n++ {
		byteValue := value
		shift := n * 8
		if big {
			shift = int(bits) - 8 - shift
		}
		if shift != 0 {
			byteValue = l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: bits, A: value, Imm: uint64(shift)})
		}
		l.emit(ir.Instruction{Op: ir.OpStore8, Bits: bits, A: l.address(address, n), B: byteValue})
	}
}

func (l *vectorLegalizer) compare(bits uint8, condition ir.BranchCondition, a, b int) int {
	one := l.constant(bits, 1)
	switch condition {
	case ir.BranchEqual, ir.BranchNotEqual:
		xor := l.binary(ir.OpXor, bits, a, b)
		yes, no := l.constant(bits, 0), one
		if condition == ir.BranchNotEqual {
			yes, no = no, yes
		}
		return l.emit(ir.Instruction{Op: ir.OpSelect, Bits: bits, A: xor, B: yes, C: no})
	}
	signed := condition == ir.BranchLess || condition == ir.BranchGreater || condition == ir.BranchLessEqual || condition == ir.BranchGreaterEqual
	if signed {
		sign := l.constant(bits, 1<<(bits-1))
		a, b = l.binary(ir.OpXor, bits, a, sign), l.binary(ir.OpXor, bits, b, sign)
	}
	swap := condition == ir.BranchGreater || condition == ir.BranchLessEqual || condition == ir.BranchAbove || condition == ir.BranchBelowEqual
	if swap {
		a, b = b, a
	}
	result := l.emit(ir.Instruction{Op: ir.OpBorrowSub, Bits: bits, A: a, B: b})
	if condition == ir.BranchGreaterEqual || condition == ir.BranchLessEqual || condition == ir.BranchAboveEqual || condition == ir.BranchBelowEqual {
		result = l.binary(ir.OpXor, bits, result, one)
	}
	return result
}

func (l *vectorLegalizer) operation(id int, ins ir.Instruction) error {
	var inputBuffer [4]int
	operation := ins.Op
	selector, carryless := carrylessSelector(&ins)
	if carryless {
		operation = carrylessOp
	} else if isIntrinsic(ins.Op) {
		if isEstimate(&ins) {
			return l.estimate(id, ins, false)
		}
		if nativeFloatIntrinsic(l.floatIntrinsics, &ins) {
			return l.wholeIntrinsic(id, ins)
		}
		if isSign(&ins) {
			return l.signOperation(id, ins)
		}
		if isMath(&ins) {
			return l.mathOperation(id, ins)
		}
		return l.cryptoOperation(id, ins)
	}
	switch ins.Op {
	case ir.OpGet, ir.OpSet, ir.OpScopeEnter, ir.OpScopeLeave:
		l.variableOperation(id, ins)
		return nil
	}
	if ins.Op == ir.OpStackAddress && l.stack != nil {
		l.stackAddress(id, ins)
		return nil
	}
	t := ins.ValueType()
	if !ins.IsVector() {
		copy := ins.Clone()
		inputs := ins.InputsInto(inputBuffer[:0])
		for _, input := range inputs {
			if len(l.values[input].lanes) != 1 {
				return ErrInvalidFunction
			}
		}
		if ins.Op != ir.OpCallC && ins.Op != ir.OpCallGo && ins.Op != ir.OpSyscall && ins.Op != ir.OpCheckpointStart {
			switch len(inputs) {
			case 1:
				copy.A = l.values[ins.A].lanes[0]
			case 2:
				copy.A, copy.B = l.values[ins.A].lanes[0], l.values[ins.B].lanes[0]
			case 3:
				copy.A, copy.B, copy.C = l.values[ins.A].lanes[0], l.values[ins.B].lanes[0], l.values[ins.C].lanes[0]
			}
		}
		if ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo || ins.Op == ir.OpSyscall || ins.Op == ir.OpCheckpointStart {
			for i, input := range ins.Args {
				copy.Args[i] = l.values[input].lanes[0]
			}
		}
		if ins.Op == ir.OpLabelParam {
			copy.Imm = uint64(l.labelSlot(id, int(ins.Imm)))
		}
		if (narrowMemoryFallback(copy, l.arch) || l.byteMemory && copy.NarrowMemoryBits() != 0) && (l.faultAccess == nil || !l.faultAccess[id]) {
			var result int
			switch copy.Op {
			case ir.OpLoad16, ir.OpLoad32:
				result = l.scalarLoad(copy.Bits, copy.A, copy.ByteOrder)
			default:
				value := l.cast(copy.B, copy.Bits)
				if l.byteMemory && l.arch != "386" {
					l.fallbackStore(copy.Bits, copy.A, value, copy.ByteOrder)
				} else {
					l.scalarStore(copy.Bits, copy.A, value, copy.ByteOrder)
				}
				result = len(l.out.Instructions) - 1
			}
			l.values[id] = legalizedValue{lanes: l.lane(result)}
			return nil
		}
		if plainAtomics(l.arch, l.ebpf, &copy) {
			l.values[id] = legalizedValue{lanes: l.lane(l.plainAtomic(copy))}
			return nil
		}
		if ebpfExpands(l.arch, l.ebpf, &copy) {
			l.values[id] = legalizedValue{lanes: l.lane(l.ebpfExpand(copy))}
			return nil
		}
		if batchAScalar(copy.Op) && !wasmMinMax(l.arch, copy.Op) {
			l.values[id] = legalizedValue{lanes: l.lane(l.expandScalar(copy.Op, copy.Bits, copy.A, copy.B))}
			return nil
		}
		result := l.emit(copy)
		l.values[id] = legalizedValue{lanes: l.lane(result)}
		return nil
	}
	if laneMove(ins.Op) {
		return l.lanePermutation(id, ins)
	}
	reportType := t
	if ins.Op == ir.OpVExtract || ins.Op == ir.OpVMaskBits {
		reportType = l.source.Instructions[ins.A].ValueType()
	}
	classification := abi.Scalarized
	info := l.info
	if ins.Op == ir.OpVCompare {
		classification = info.Lowering(ins.Op, l.source.Instructions[ins.A].ValueType(), ir.BranchCondition(ins.Imm))
	} else {
		classification = info.Lowering(operation, reportType)
	}
	if !l.native {
		classification = abi.Scalarized
	}
	// The shape-only query conservatively allows a scalar count splat. A
	// per-lane LSX right rotation is exactly one hardware instruction.
	if l.native && l.arch == "loong64" && ins.Op == ir.OpRotateRightBy && t.Bits() == 128 && l.source.Instructions[ins.B].ValueType().Kind == ir.VectorKind {
		classification = abi.Native
	}
	native := l.native && t.Kind == ir.VectorKind && t.Bits()%128 == 0 && (l.arch == "ppc64le" || nativeVectorOperation(l.arch, operation, t, info.Features))
	if ins.Op == ir.OpVCompare {
		native = l.native && ins.Bits == 8 && ins.Imm == uint64(ir.BranchEqual) && t.Lanes == 16 && l.onlyMaskBits(id)
	}
	if ins.Op == ir.OpVMaskBits {
		native = l.native && len(l.values[ins.A].pieces) == 1 && l.values[ins.A].pieces[0].native
	}
	if ins.Op == ir.OpVExtract {
		native = l.native && len(l.values[ins.A].pieces) > 0
	}
	if ins.ByteOrder != ir.ByteOrderNative && ins.ByteOrder != ir.ByteOrderLittleEndian {
		native = false
	}
	if _, byValue := op.ShiftByOperation(operation); byValue && l.arch == "wasm" && l.source.Instructions[ins.B].ValueType().Kind != ir.ScalarKind {
		// SIMD128 shifts every lane by one scalar count.
		native = false
	}
	if ins.Op == ir.OpVReinterpret {
		// Only the engine reinterprets a piece natively, as a copy.
		native = l.native && l.engine && len(l.values[ins.A].pieces) > 0 && t.Bits()%128 == 0
	}
	if l.engine && isMaskOperation(ins) {
		native = l.native && l.nativeMask(id, &ins, t)
	}
	if l.engine && isFloatLaneOperation(ins.Op) && floatLanes(t) {
		// Only the engine has native float lanes; batchALanes otherwise.
		native = l.native && t.Bits()%128 == 0 && len(l.values[ins.A].pieces) > 0 && (isUnaryFloatLane(ins.Op) || len(l.values[ins.B].pieces) > 0)
	}
	if l.engine && engineLaneOperation(ins.Op) && t.Kind == ir.VectorKind {
		// Shifts of every lane width, integer minimum and maximum, and
		// narrowing: as the engine encodes them (baselineNativeVector).
		native = l.native && t.Bits()%128 == 0
	}
	if native && l.engine && !baselineNativeVector(l.arch, operation, t, l.power10) {
		native = false
	}
	if native && ins.Op == ir.OpVReinterpret || native && l.engine && (isMaskOperation(ins) || isFloatLaneOperation(ins.Op) || engineLaneOperation(ins.Op)) {
		classification = abi.Native
	}
	if native && l.arch == "ppc64le" {
		classification = ppc64VectorLowering(ins.Op, t)
	}
	if !native {
		classification = abi.Scalarized
	}
	if native && reportType.Bits() > 128 {
		classification = abi.Split
	}
	l.reports = append(l.reports, abi.VectorOperation{Position: id, Operation: uint8(operation), Type: reportType, Lowering: classification})
	if ins.Op == ir.OpLabelParam && l.pieceType(t) {
		// One 128-bit parameter per piece (the Control rewrite types them).
		piece := ir.Vec(128/uint16(t.LaneBits), t.LaneBits)
		slot := l.labelSlot(id, int(ins.Imm))
		out := legalizedValue{pieces: carve(&l.pieceArena, int(t.Bits()/128))}
		for n := range int(t.Bits() / 128) {
			p := l.emit(ir.Instruction{Op: ir.OpLabelParam, Type: piece, Bits: t.LaneBits, Imm: uint64(slot + n), EntryReg: -1})
			out.pieces = append(out.pieces, vectorPiece{p, piece, true})
		}
		l.values[id] = out
		return nil
	}
	if ins.Op == ir.OpLabelParam {
		lanes := int(t.Lanes)
		bits := t.LaneBits
		if t.Kind == ir.MaskKind {
			bits = 8
		}
		out := legalizedValue{lanes: l.lanesFor(lanes)}
		slot := l.labelSlot(id, int(ins.Imm))
		for n := 0; n < lanes; n++ {
			out.lanes = append(out.lanes, l.emit(ir.Instruction{Op: ir.OpLabelParam, Bits: bits, Imm: uint64(slot + n), EntryReg: -1}))
		}
		l.values[id] = out
		return nil
	}
	if native {
		out := legalizedValue{}
		if ins.Op == ir.OpVMaskBits && len(l.values[ins.A].pieces) > 1 {
			// The engine packs each piece and joins them.
			result := -1
			for n, p := range l.values[ins.A].pieces {
				x := l.emit(ir.Instruction{Op: ir.OpVMaskBits, Bits: ins.Bits, A: p.id})
				if n > 0 {
					x = l.emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: ins.Bits, A: x, Imm: uint64(n * int(p.t.Lanes))})
					x = l.binary(ir.OpOr, ins.Bits, result, x)
				}
				result = x
			}
			l.values[id] = legalizedValue{lanes: l.lane(result)}
			return nil
		}
		if ins.Op == ir.OpVMaskBits {
			copy := ins
			copy.Type = ir.Type{}
			copy.A = l.values[ins.A].pieces[0].id
			if l.arch == "386" && copy.Bits > 32 {
				// A 386 mask has 16 lanes, so a wider result is the 32-bit
				// PMOVMSKB zero-extended to a register pair.
				copy.Bits = 32
				out.lanes = l.lane(l.cast(l.emit(copy), ins.Bits))
			} else {
				out.lanes = l.lane(l.emit(copy))
			}
			l.values[id] = out
			return nil
		}
		if ins.Op == ir.OpVExtract {
			n := int(ins.Imm)
			for _, p := range l.values[ins.A].pieces {
				if n < int(p.t.Lanes) {
					copy := ins
					copy.A = p.id
					copy.Imm = uint64(n)
					out.lanes = l.lane(l.emit(copy))
					l.values[id] = out
					return nil
				}
				n -= int(p.t.Lanes)
			}
			return ErrInvalidFunction
		}
		// A compare's Bits is its input lane width, so its pieces line up
		// with its inputs'.
		chunk := int(128 / uint16(ins.Bits))
		count := int(t.Lanes) / chunk
		if ins.Op == ir.OpVConst {
			shape := ir.Vec(128/uint16(t.LaneBits), t.LaneBits)
			out.pieces = carve(&l.pieceArena, len(ins.Data)/16)
			for n := 0; n < len(ins.Data); n += 16 {
				id := l.emit(ir.Instruction{Op: ir.OpVConst, Type: shape, Bits: t.LaneBits, Data: append([]byte(nil), ins.Data[n:n+16]...)})
				out.pieces = append(out.pieces, vectorPiece{id, shape, true})
			}
			l.values[id] = out
			return nil
		}
		if ins.Op != ir.OpVStore {
			out.pieces = carve(&l.pieceArena, count)
		}
		for n := 0; n < count; n++ {
			copy := ins.Clone()
			shape := ir.Vec(uint16(chunk), ins.Bits)
			copy.Type = shape
			switch ins.Op {
			case ir.OpIntrinsic:
				copy.Args[0], copy.Args[1] = l.values[ins.Args[0]].pieces[n].id, l.values[ins.Args[1]].pieces[n].id
			case ir.OpVZero: // no input values
			case ir.OpVLoad:
				copy.A = l.address(l.values[ins.A].lanes[0], n*16)
			case ir.OpVStore:
				copy.A = l.address(l.values[ins.A].lanes[0], n*16)
				copy.B = l.values[ins.B].pieces[n].id
			case ir.OpVSplat:
				copy.A = l.values[ins.A].lanes[0]
			case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
				copy.A = l.values[ins.A].pieces[n].id
			case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
				copy.A = l.values[ins.A].pieces[n].id
				if l.source.Instructions[ins.B].ValueType().Kind == ir.ScalarKind {
					copy.B = l.values[ins.B].lanes[0]
				} else {
					copy.B = l.values[ins.B].pieces[n].id
				}
			case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
				// Each result piece narrows two input pieces: A's, then B's.
				inputs := func(k int) int {
					if k < len(l.values[ins.A].pieces) {
						return l.values[ins.A].pieces[k].id
					}
					return l.values[ins.B].pieces[k-len(l.values[ins.A].pieces)].id
				}
				copy.A, copy.B = inputs(2*n), inputs(2*n+1)
			case ir.OpVCompare, ir.OpVFCompare:
				copy.A, copy.B = l.values[ins.A].pieces[n].id, l.values[ins.B].pieces[n].id
				copy.Type = ir.Mask(uint16(chunk))
			case ir.OpVMaskVector:
				copy.A = l.values[ins.A].pieces[n].id
			case ir.OpSelect:
				copy.A, copy.B, copy.C = l.values[ins.A].pieces[n].id, l.values[ins.B].pieces[n].id, l.values[ins.C].pieces[n].id
			case ir.OpVReinterpret, ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
				copy.A = l.values[ins.A].pieces[n].id
			case ir.OpVInsert, ir.OpVInsertZero:
				// General insert is currently native on NEON and SSE2 halfwords.
				copy.A = l.values[ins.A].pieces[n].id
				copy.B = l.values[ins.B].lanes[0]
				if int(ins.Imm)/chunk != n {
					out.pieces = append(out.pieces, l.values[ins.A].pieces[n])
					continue
				}
				copy.Imm = ins.Imm % uint64(chunk)
			default:
				copy.A, copy.B = l.values[ins.A].pieces[n].id, l.values[ins.B].pieces[n].id
			}
			result := l.emit(copy)
			if ins.Op != ir.OpVStore {
				out.pieces = append(out.pieces, vectorPiece{result, shape, true})
			}
		}
		l.values[id] = out
		return nil
	}
	if ins.Op == ir.OpVStore {
		lanes := l.unpack(ins.B)
		for n, lane := range lanes {
			l.scalarStore(ins.Bits, l.address(l.values[ins.A].lanes[0], n*int(ins.Bits/8)), lane, ins.ByteOrder)
		}
		return nil
	}
	if lanes, ok := l.batchALanes(&ins, t); ok {
		if t.Kind == ir.MaskKind {
			l.values[id] = legalizedValue{lanes: lanes}
		} else {
			l.values[id] = l.pack(t, lanes)
		}
		return nil
	}
	var lanes []int
	switch ins.Op {
	case ir.OpVExtract, ir.OpVMaskBits:
	default:
		lanes = l.lanesFor(int(t.Lanes))
	}
	switch ins.Op {
	case ir.OpVZero:
		for range int(t.Lanes) {
			lanes = append(lanes, l.constant(t.LaneBits, 0))
		}
	case ir.OpVLoad:
		for n := 0; n < int(t.Lanes); n++ {
			lanes = append(lanes, l.scalarLoad(t.LaneBits, l.address(l.values[ins.A].lanes[0], n*int(t.LaneBits/8)), ins.ByteOrder))
		}
	case ir.OpVSplat:
		for n := uint16(0); n < t.Lanes; n++ {
			lanes = append(lanes, l.values[ins.A].lanes[0])
		}
	case ir.OpVConst:
		for n := 0; n < int(t.Lanes); n++ {
			var bytes [8]byte
			copy(bytes[:], ins.Data[n*int(t.LaneBits/8):(n+1)*int(t.LaneBits/8)])
			lanes = append(lanes, l.constant(t.LaneBits, binary.LittleEndian.Uint64(bytes[:])))
		}
	case ir.OpVExtract:
		l.values[id] = legalizedValue{lanes: l.lane(l.unpack(ins.A)[ins.Imm])}
		return nil
	case ir.OpVInsert, ir.OpVInsertZero:
		lanes = append(lanes, l.unpack(ins.A)...)
		lanes[ins.Imm] = l.values[ins.B].lanes[0]
	case ir.OpIntrinsic:
		a, b := l.unpack(ins.Args[0]), l.unpack(ins.Args[1])
		zero, one := l.constant(64, 0), l.constant(64, 1)
		for chunk := 0; chunk < len(a); chunk += 2 {
			x, y := a[chunk+int(selector&1)], b[chunk+int(selector>>1)]
			low, high := zero, zero
			for bit := uint64(0); bit < 64; bit++ {
				selectBit := y
				if bit != 0 {
					selectBit = l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: y, Imm: bit})
				}
				mask := l.binary(ir.OpSub, 64, zero, l.binary(ir.OpAnd, 64, selectBit, one))
				word := x
				if bit != 0 {
					word = l.emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: x, Imm: bit})
				}
				low = l.binary(ir.OpXor, 64, low, l.binary(ir.OpAnd, 64, word, mask))
				if bit != 0 {
					upper := l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: x, Imm: 64 - bit})
					high = l.binary(ir.OpXor, 64, high, l.binary(ir.OpAnd, 64, upper, mask))
				}
			}
			lanes = append(lanes, low, high)
		}
	case ir.OpVCompare:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n := range a {
			lanes = append(lanes, l.cast(l.compare(ins.Bits, ir.BranchCondition(ins.Imm), a[n], b[n]), 8))
		}
		l.values[id] = legalizedValue{lanes: lanes}
		return nil
	case ir.OpVMaskBits:
		result := l.constant(ins.Bits, 0)
		for n, lane := range l.unpack(ins.A) {
			bit := l.cast(lane, ins.Bits)
			if n != 0 {
				bit = l.emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: ins.Bits, A: bit, Imm: uint64(n)})
			}
			result = l.binary(ir.OpOr, ins.Bits, result, bit)
		}
		l.values[id] = legalizedValue{lanes: l.lane(l.cast(result, ins.Bits))}
		return nil
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		for _, lane := range l.unpack(ins.A) {
			count := ins.Imm
			op := ins.Op
			if op == ir.OpRotateLeft || op == ir.OpRotateRight {
				count %= uint64(ins.Bits)
			} else if count >= uint64(ins.Bits) {
				if op == ir.OpShiftRightArithmetic {
					count = uint64(ins.Bits - 1)
				} else {
					lanes = append(lanes, l.constant(ins.Bits, 0))
					continue
				}
			}
			lanes = append(lanes, l.emit(ir.Instruction{Op: op, Bits: ins.Bits, A: lane, Imm: count}))
		}
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n, lane := range a {
			count := b[0]
			if len(b) > 1 {
				count = b[n]
			}
			lanes = append(lanes, l.emit(ir.Instruction{Op: ins.Op, Bits: ins.Bits, A: lane, B: count}))
		}
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n := range a {
			lanes = append(lanes, l.binary(ins.Op, ins.Bits, a[n], b[n]))
		}
	default:
		return ErrBackendLimit
	}
	l.values[id] = l.pack(t, lanes)
	return nil
}

// pieceType reports whether a value of type t stays native pieces across
// blocks and in Vars: in the baseline engine, a vector of whole 128-bit
// pieces. Other values become lanes there.
func (l *vectorLegalizer) pieceType(t ir.Type) bool {
	return l.native && l.engine && t.Kind == ir.VectorKind && t.Bits()%128 == 0
}

// parts returns the values that stand for source value id in label
// arguments, Var initial values and scope captures: its pieces, or else its
// lanes.
func (l *vectorLegalizer) parts(id int) []int {
	v := &l.values[id]
	if len(v.pieces) == 0 {
		return v.lanes
	}
	out := make([]int, len(v.pieces))
	for i, p := range v.pieces {
		out[i] = p.id
	}
	return out
}

func (l *vectorLegalizer) labelSlot(id, slot int) int {
	if l.source.Control == nil {
		return slot
	}
	label := -1
	for _, step := range l.source.Control.Steps {
		if step.IsLabel {
			label = step.Label
			continue
		}
		if id >= step.Start && id < step.End {
			break
		}
	}
	if label < 0 || len(l.source.Control.ParamTypes) == 0 {
		return slot
	}
	out := 0
	for i := 0; i < slot; i++ {
		t := l.source.Control.ParamTypes[label][i]
		if l.pieceType(t) {
			out += int(t.Bits() / 128)
		} else if t.Kind == ir.VectorKind || t.Kind == ir.MaskKind {
			out += int(t.Lanes)
		} else {
			out++
		}
	}
	return out
}

// Unaligned narrow accesses use byte operations on strict-alignment baselines.
// Big-endian narrow IR is also scalarized because native encodings are LE.
func narrowMemoryFallback(ins ir.Instruction, arch string) bool {
	switch ins.Op {
	case ir.OpLoad16, ir.OpLoad32, ir.OpStore16, ir.OpStore32:
	default:
		return false
	}
	if ins.ByteOrder == ir.ByteOrderBigEndian {
		return true
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	return !ins.Aligned && (arch == "riscv64" || arch == "loong64" || arch == "ppc64le")
}
