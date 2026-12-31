package compile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// The WebAssembly emitter (.agents/docs/wasm-target-design.md, section 2)
// reads each block's machine.SelectedProgram, as the optimized tier's
// register allocator does, and writes Wasm instructions for it:
//
//   - every value an instruction defines has a local, typed by the
//     instruction: i32 for integers of up to 32 bits (8- and 16-bit ones
//     zero-extended, as selection keeps every narrow value), i64 for 64
//     bits, f32 and f64 for floating-point results. Constants have none:
//     each use pushes the constant in the type it needs;
//   - an operand of another type than its use needs is converted where it
//     is pushed (coerce): wrapped, zero-extended or reinterpreted, since IR
//     values are bit patterns;
//   - entry parameters are the function's parameters, label parameters and
//     Var parts have locals of their own for the whole function, of a float
//     type when every value they receive is a float of their width and of
//     the integer type otherwise. A label parameter that receives one value
//     on every edge, as threading makes them, reads that value's local
//     instead, and a value of a block that such parameters read keeps a
//     local of its own (wasm_params.go);
//   - a block's other locals return to a per-type free list once their
//     values are dead, so that the function declares about as many locals
//     as are live at once.
//
// The stackifier (wasm_structure.go) places the blocks and their edges.

// wasmVarPart names one part of a Var.
type wasmVarPart struct{ variable, part int }

// wasmEdge is one way out of a block: the block it goes to and the values
// it passes to that block's parameters, as segment-local ids.
type wasmEdge struct {
	to   int
	args []int
}

// wasmFold is an address folded into a memory access's memarg.offset: the
// access reads base, or with frame the shadow stack frame's base, and adds
// offset.
type wasmFold struct {
	base   int
	offset uint64
	frame  bool
}

// wasmCodeBlock is one block of the function: its step, its segment and
// selected program, and what the emitter decides about its values.
type wasmCodeBlock struct {
	step      ir.ControlStep
	segment   builderSegment
	program   machine.SelectedProgram
	predicate *ir.PredicateExpr // segment-local
	edges     []wasmEdge
	// types, local and last are per selected value: its type (0 for
	// none), its local (-1 for none) and the instruction that last reads
	// it (len(Instructions) for the terminator, -1 for none).
	types []targetwasm.ValType
	local []int
	last  []int
	uses  []int
	// folds are the memory accesses whose address is folded, by
	// instruction; folded marks the address values they replace.
	folds  map[int]wasmFold
	folded []bool
	// frameValues are the aligned areas' addresses (wasmEmitter.frameOffset)
	// by value: each is the frame's base plus the offset given, and reads
	// none of its operands.
	frameValues map[int]uint64
	// borrowed marks the values of copies that read the local of the
	// value they copy, a parameter's or a Var part's (wasmEmitter.alias),
	// which they never release.
	borrowed []bool
	// calls maps each SelectedCallC to its OpCallC in the segment.
	calls map[int]int
	// pinned are the values that later blocks read through parameters
	// that are the same as them (wasm_params.go), with their locals.
	pinned map[int]int
}

// wasmEmitter lowers one function.
type wasmEmitter struct {
	options compileOptions
	body    wasmBody
	results []abi.Word
	blocks  []wasmCodeBlock
	// The parameters of each block, by parameter: their widths, types and
	// locals.
	paramBits   [][]uint8
	paramTypes  [][]targetwasm.ValType
	paramVector [][]bool // a v128 parameter, a 128-bit vector piece
	paramLocals [][]int
	// paramShared marks the parameters that read the local of the value
	// they are the same as, which no edge sets (allocateParams), and
	// sameValues are the values such parameters are the same as.
	paramShared [][]bool
	sameValues  []wasmSameValue
	// pinned holds, by the pinned local of a value (wasmCodeBlock.pinned),
	// the index of the local.set that defines it, -1 before it and -2 when
	// a read came first, which makes that set no candidate.
	pinned   map[int]int
	vars     map[wasmVarPart]int
	varTypes map[wasmVarPart]targetwasm.ValType
	varBits  map[wasmVarPart]uint8
	// captures are the immutable Var parts a scope's OpScopeEnter sets
	// from its Args, in order, by scope ID.
	captures map[uint64][]wasmVarPart
	// free lists the free block locals of each type, by wasmTypeIndex.
	free [len(wasmTypeOrder)][]int
	// frames are the open blocks, loops and ifs, innermost last.
	frames []wasmFrame
	// next is the dispatch loop's state local, -1 for a structured body.
	next int
	// defs holds, by local, the index of the candidate local.set that last
	// wrote it, or -1 (RegStackify).
	defs []int
	// undo lists each change to defs as the local and its earlier entry,
	// so that a block's later ways out can start from the definitions at
	// its end (emitBlock, restoreDefs).
	undo []wasmDefChange
	// frame is the size of the shadow stack frame that holds the stack
	// areas, a multiple of 16, and fp the local of its base, -1 for none.
	frame, fp int
	// align is the alignment the prologue rounds the frame's base down to,
	// 0 for none (wasmFrameAlign), and entry the local that keeps the
	// stack pointer of the entry, which each way out restores.
	align uint64
	entry int
	// What the report says.
	calls, reads, writes, floats bool
}

func wasmTypeIndex(t targetwasm.ValType) int {
	for i, o := range wasmTypeOrder {
		if o == t {
			return i
		}
	}
	return -1
}

// wasmIntType is the Wasm integer type of a bits-wide value, 0 meaning 64.
func wasmIntType(bits uint8) targetwasm.ValType {
	if bits == 0 || bits > 32 {
		return targetwasm.I64
	}
	return targetwasm.I32
}

// wasmFloatType is the Wasm type of a bits-wide float.
func wasmFloatType(bits uint8) targetwasm.ValType {
	if bits == 32 {
		return targetwasm.F32
	}
	return targetwasm.F64
}

func wasmFloat(t targetwasm.ValType) bool { return t == targetwasm.F32 || t == targetwasm.F64 }

// wasmTypeBits is the width of a value of type t.
func wasmTypeBits(t targetwasm.ValType) uint8 {
	if t == targetwasm.I32 || t == targetwasm.F32 {
		return 32
	}
	return 64
}

// wasmWordType is the Wasm type of an abi word, as the module writer gives it.
func wasmWordType(w abi.Word) targetwasm.ValType {
	if w.Kind == abi.WordFloat {
		return wasmFloatType(w.Bits)
	}
	return wasmIntType(w.Bits)
}

func wasmUnsupported(format string, args ...any) error {
	return unsupportedf("wasm: "+format, args...)
}

// Instruction output.

func (e *wasmEmitter) op(ops ...targetwasm.Opcode) {
	for _, o := range ops {
		e.body.code = append(e.body.code, wasmInsn{kind: wasmPlain, op: o})
	}
}

func (e *wasmEmitter) get(local int) {
	if _, ok := e.pinned[local]; ok {
		e.getDefined(local)
		return
	}
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalGet, value: uint64(local)})
}

// getDefined reads a value's own local: RegStackify may keep the value on
// the operand stack instead. Every read of a pinned local names its
// definition, wherever it is, so that RegStackify counts them all.
func (e *wasmEmitter) getDefined(local int) {
	if at, ok := e.pinned[local]; ok {
		def := int32(0)
		switch {
		case at >= 0:
			def = int32(at) + 1
		case at == -1:
			e.pinned[local] = -2
		}
		e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalGet, value: uint64(local), def: def})
		return
	}
	def := int32(0)
	if local < len(e.defs) && e.defs[local] >= 0 {
		def = int32(e.defs[local]) + 1
	}
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalGet, value: uint64(local), def: def})
}

// wasmDefChange is a change to wasmEmitter.defs: local's entry was old.
type wasmDefChange struct{ local, old int }

// written records that local no longer holds a candidate definition.
func (e *wasmEmitter) written(local int) {
	if local < len(e.defs) && e.defs[local] >= 0 {
		e.undo = append(e.undo, wasmDefChange{local, e.defs[local]})
		e.defs[local] = -1
	}
}

// restoreDefs undoes the changes to defs after the first mark of them.
func (e *wasmEmitter) restoreDefs(mark int) {
	for i := len(e.undo) - 1; i >= mark; i-- {
		e.defs[e.undo[i].local] = e.undo[i].old
	}
	e.undo = e.undo[:mark]
}

func (e *wasmEmitter) set(local int) {
	e.written(local)
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalSet, value: uint64(local)})
}

// setDefined sets a value's own local at its definition, a candidate for
// RegStackify.
func (e *wasmEmitter) setDefined(local int) {
	if at, ok := e.pinned[local]; ok {
		if at == -2 {
			e.set(local)
			return
		}
		e.pinned[local] = len(e.body.code)
	}
	for len(e.defs) <= local {
		e.defs = append(e.defs, -1)
	}
	e.undo = append(e.undo, wasmDefChange{local, e.defs[local]})
	e.defs[local] = len(e.body.code)
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalSet, value: uint64(local), candidate: true})
}

func (e *wasmEmitter) tee(local int) {
	e.written(local)
	e.body.code = append(e.body.code, wasmInsn{kind: wasmLocal, op: targetwasm.LocalTee, value: uint64(local)})
}

func (e *wasmEmitter) br(o targetwasm.Opcode, depth int) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmIndex, op: o, value: uint64(depth)})
}

func (e *wasmEmitter) memory(o targetwasm.Opcode, align uint32, offset uint64) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmMemory, op: o, align: align, value: offset})
}

// constant pushes the bit pattern v as a constant of type t, truncated to
// its width.
func (e *wasmEmitter) constant(t targetwasm.ValType, v uint64) {
	kind := wasmI64
	switch t {
	case targetwasm.I32:
		kind, v = wasmI32, uint64(uint32(v))
	case targetwasm.F32:
		kind, v = wasmF32, uint64(uint32(v))
	case targetwasm.F64:
		kind = wasmF64
	}
	e.body.code = append(e.body.code, wasmInsn{kind: kind, value: v})
}

func (e *wasmEmitter) i32(v uint32) { e.constant(targetwasm.I32, uint64(v)) }
func (e *wasmEmitter) i64(v uint64) { e.constant(targetwasm.I64, v) }

// pick returns the 32-bit form for a 32-bit type and the 64-bit one
// otherwise.
func pick(t targetwasm.ValType, op32, op64 targetwasm.Opcode) targetwasm.Opcode {
	if t == targetwasm.I32 || t == targetwasm.F32 {
		return op32
	}
	return op64
}

// coerce converts the value of type from on the stack to type to: integers
// wrap or zero-extend, and an integer and a float are the same bits.
func (e *wasmEmitter) coerce(from, to targetwasm.ValType) {
	if from == to || from == 0 {
		return
	}
	// Through the integer of from's width, then to's.
	switch from {
	case targetwasm.F32:
		e.op(targetwasm.I32ReinterpretF32)
		from = targetwasm.I32
	case targetwasm.F64:
		e.op(targetwasm.I64ReinterpretF64)
		from = targetwasm.I64
	}
	integer := to
	if wasmFloat(to) {
		integer = wasmIntType(wasmTypeBits(to))
	}
	switch {
	case from == targetwasm.I64 && integer == targetwasm.I32:
		e.op(targetwasm.I32WrapI64)
	case from == targetwasm.I32 && integer == targetwasm.I64:
		e.op(targetwasm.I64ExtendI32U)
	}
	switch to {
	case targetwasm.F32:
		e.op(targetwasm.F32ReinterpretI32)
	case targetwasm.F64:
		e.op(targetwasm.F64ReinterpretI64)
	}
}

// Locals.

// newLocal declares a local of type t.
func (e *wasmEmitter) newLocal(t targetwasm.ValType) int {
	e.body.locals = append(e.body.locals, t)
	return len(e.body.params) + len(e.body.locals) - 1
}

// takeLocal returns a free block local of type t, or a new one.
func (e *wasmEmitter) takeLocal(t targetwasm.ValType) int {
	k := wasmTypeIndex(t)
	if n := len(e.free[k]); n != 0 {
		local := e.free[k][n-1]
		e.free[k] = e.free[k][:n-1]
		return local
	}
	return e.newLocal(t)
}

// releaseLocal returns a block local of type t to the free list. A pinned
// local is never released: later blocks read it.
func (e *wasmEmitter) releaseLocal(t targetwasm.ValType, local int) {
	if _, ok := e.pinned[local]; ok {
		return
	}
	k := wasmTypeIndex(t)
	e.free[k] = append(e.free[k], local)
}

// Values.

// wasmValueKind classifies a selected value of a block.
type wasmValueKind uint8

const (
	wasmDefined    wasmValueKind = iota // an instruction's result, in a local
	wasmConstant                        // a constant, pushed where used
	wasmSymbolic                        // a symbol: a table index or a data address
	wasmParameter                       // an entry parameter
	wasmLabelParam                      // a parameter of the block
)

func (b *wasmCodeBlock) kind(v int) wasmValueKind {
	value := &b.program.Values[v]
	switch {
	case value.Symbol != "":
		return wasmSymbolic
	case value.Constant:
		return wasmConstant
	case value.Param >= 0:
		return wasmParameter
	case v < len(b.segment.ops) && b.segment.ops[v].Op == ir.OpLabelParam:
		return wasmLabelParam
	}
	return wasmDefined
}

// valueBits is the width of selected value v.
func (b *wasmCodeBlock) valueBits(v int) uint8 {
	if bits := b.program.Values[v].Bits; bits != 0 {
		return bits
	}
	return 64
}

// typeOf is the type of v's local, 0 for a constant or a symbol.
func (e *wasmEmitter) typeOf(block int, v int) targetwasm.ValType {
	b := &e.blocks[block]
	switch b.kind(v) {
	case wasmConstant, wasmSymbolic:
		return 0
	case wasmParameter:
		return e.body.params[b.program.Values[v].Param]
	case wasmLabelParam:
		return e.paramTypes[block][b.segment.ops[v].Imm]
	}
	return b.types[v]
}

// localOf is the local holding v.
func (e *wasmEmitter) localOf(block int, v int) int {
	b := &e.blocks[block]
	switch b.kind(v) {
	case wasmParameter:
		return b.program.Values[v].Param
	case wasmLabelParam:
		return e.paramLocals[block][b.segment.ops[v].Imm]
	}
	return b.local[v]
}

// push pushes v as a value of type want.
func (e *wasmEmitter) push(block int, v int, want targetwasm.ValType) error {
	b := &e.blocks[block]
	switch b.kind(v) {
	case wasmConstant:
		e.constant(want, b.program.Values[v].Imm)
		return nil
	case wasmSymbolic:
		e.symbolValue(b.program.Values[v].Symbol)
		e.coerce(targetwasm.I32, want)
		return nil
	}
	local := e.localOf(block, v)
	if local < 0 {
		return fmt.Errorf("wasm: value %d of block %d has no local: %w", v, block, ErrInvalidFunction)
	}
	if b.kind(v) == wasmDefined && !b.borrowed[v] {
		e.getDefined(local)
	} else {
		e.get(local)
	}
	e.coerce(e.typeOf(block, v), want)
	return nil
}

// symbolValue pushes a symbol's address as an i32: the math functions'
// table is a data symbol, which the module writer places in its reserved
// area, and any other symbol is a function, whose address is its index in
// table 0 (design section 3, "Calls", Q5).
func (e *wasmEmitter) symbolValue(symbol string) {
	encoding := machine.RelocWasmTableIndex
	if symbol == ir.MathPi4Symbol {
		encoding = machine.RelocWasmMemoryAddress
	}
	e.body.code = append(e.body.code, wasmInsn{kind: wasmSymbol, op: targetwasm.I32Const, encoding: encoding, symbol: symbol})
}

// constantOf reports v's bits when it is a constant.
func (b *wasmCodeBlock) constantOf(v int) (uint64, bool) {
	if b.kind(v) == wasmConstant {
		return b.program.Values[v].Imm, true
	}
	return 0, false
}

// wasmInputs are the values selected instruction ins reads, for liveness:
// unlike InputsInto, the float operands a literal supplies, and not a scope
// boundary's handoffs. A call reads its target too, which is a table index
// unless it is a symbol.
func wasmInputs(ins *machine.SelectedInstruction, dst []int) []int {
	switch ins.Op {
	case machine.SelectedFloatUnary:
		return append(dst, ins.A)
	case machine.SelectedFloatBinary:
		return append(dst, ins.A, ins.B)
	case machine.SelectedCallC:
		return append(dst, ins.Args...)
	case machine.SelectedHomeBoundary:
		// An OpScopeEnter's Args set its scope's captures; an
		// OpScopeLeave's only keep its exports reachable.
		if ins.Arithmetic == ir.OpScopeEnter {
			return append(dst, ins.Args...)
		}
		return dst
	case machine.SelectedVector:
		return wasmVectorInputs(ins, dst)
	case mCallResult:
		return dst
	}
	return ins.InputsInto(dst)
}

// resultType is the type of the local of ins's result in block b.
func (e *wasmEmitter) resultType(block int, ins *machine.SelectedInstruction) (targetwasm.ValType, error) {
	b := &e.blocks[block]
	switch ins.Op {
	case machine.SelectedMove:
		from := e.typeOf(block, ins.A)
		switch {
		case ins.Bits == 0 && from != 0:
			return from, nil
		case ins.Bits == 0:
			return wasmIntType(b.valueBits(ins.Dst)), nil
		case wasmFloat(from) && wasmTypeBits(from) == ins.Bits:
			return from, nil
		}
		return wasmIntType(ins.Bits), nil
	case machine.SelectedBinary, machine.SelectedBinaryImmediate:
		if e.floatSign(block, ins) != 0 {
			return wasmFloatType(ins.Bits), nil
		}
		return wasmIntType(ins.Bits), nil
	case machine.SelectedShift, machine.SelectedShiftBy,
		machine.SelectedCompareSet, machine.SelectedCountZeros, machine.SelectedDivide, machine.SelectedFloatToInt:
		return wasmIntType(ins.Bits), nil
	case machine.SelectedInc, machine.SelectedDec:
		return targetwasm.I64, nil
	case machine.SelectedNarrow:
		if from := e.typeOf(block, ins.A); from != 0 && uint64(wasmTypeBits(from)) == ins.Imm && from != targetwasm.V128 {
			// A narrowing to the value's own width keeps it, float or not.
			return from, nil
		}
		return wasmIntType(uint8(ins.Imm)), nil
	case machine.SelectedSignExtend:
		if ins.Bits == 32 {
			return targetwasm.I32, nil
		}
		return targetwasm.I64, nil
	case machine.SelectedSelect:
		for _, v := range [2]int{ins.B, ins.C} {
			if t := e.typeOf(block, v); t != 0 {
				return t, nil
			}
		}
		return wasmIntType(b.valueBits(ins.Dst)), nil
	case machine.SelectedLoad8, machine.SelectedLoad16, machine.SelectedLoad32:
		return targetwasm.I32, nil
	case machine.SelectedLoad64:
		return targetwasm.I64, nil
	case machine.SelectedSlotAddress:
		return targetwasm.I32, nil
	case machine.SelectedVector:
		switch ins.Arithmetic {
		case ir.OpVExtract, ir.OpVMaskBits:
			return wasmIntType(ins.Bits), nil
		}
		return targetwasm.V128, nil
	case machine.SelectedFloatBinary, machine.SelectedFloatUnary, machine.SelectedIntToFloat:
		return wasmFloatType(ins.Bits), nil
	case machine.SelectedFloatCompare:
		return wasmIntType(b.valueBits(ins.Dst)), nil
	case machine.SelectedHomeGet:
		return e.varTypes[wasmVarPart{ins.Variable, int(ins.Imm)}], nil
	case machine.SelectedCallC, mCallResult:
		return 0, nil // set by the call
	case machine.SelectedConst, machine.SelectedSymbol:
		return 0, nil // pushed where used
	}
	return 0, wasmUnsupported("selected operation %d", ins.Op)
}

// callType returns the Wasm signature of the OpCallC at index call of b's
// segment: its Signature, or one word per argument and a result of the
// call's width.
func (b *wasmCodeBlock) callType(call int) abi.Signature {
	ins := &b.segment.ops[call]
	if ins.Signature != nil {
		sig := ins.Signature.Clone()
		resolveSignatureWords(&sig, 32)
		return sig
	}
	sig := abi.Signature{Results: []abi.Word{{Kind: abi.WordUnsigned, Bits: instructionBits(*ins)}}}
	for _, arg := range ins.Args[1:] {
		sig.Params = append(sig.Params, abi.Word{Kind: abi.WordUnsigned, Bits: instructionBits(b.segment.ops[arg])})
	}
	return sig
}

// typeBlock gives the values block defines their types, from the current
// parameter and Var types.
func (e *wasmEmitter) typeBlock(block int) error {
	b := &e.blocks[block]
	ins := b.program.Instructions
	for i := range ins {
		if ins[i].Dst < 0 {
			continue
		}
		t, err := e.resultType(block, &ins[i])
		if err != nil {
			return err
		}
		if ins[i].Op == machine.SelectedCallC {
			sig := b.callType(b.calls[i])
			if len(sig.Results) != 0 {
				t = wasmWordType(sig.Results[0])
			} else {
				t = wasmIntType(b.valueBits(ins[i].Dst))
			}
			for j := i + 1; j < len(ins) && ins[j].Op == mCallResult; j++ {
				k := int(ins[j].Disp)
				if k >= len(sig.Results) {
					return fmt.Errorf("wasm: call result %d of %d: %w", k, len(sig.Results), ErrInvalidFunction)
				}
				b.types[ins[j].Dst] = wasmWordType(sig.Results[k])
			}
		}
		if ins[i].Op == mCallResult {
			continue
		}
		b.types[ins[i].Dst] = t
	}
	return nil
}

// Liveness, address folds and locals.

// wasmBounds returns an upper bound of the low 32 bits of each value of b,
// as far as the block tells: 0xffffffff when nothing is known.
func wasmBounds(b *wasmCodeBlock) []uint64 {
	bound := make([]uint64, len(b.program.Values))
	for v := range bound {
		bound[v] = 0xffffffff
		if imm, ok := b.constantOf(v); ok {
			bound[v] = uint64(uint32(imm))
		}
	}
	for i := range b.program.Instructions {
		ins := &b.program.Instructions[i]
		if ins.Dst < 0 || ins.Dst >= len(bound) {
			continue
		}
		v := uint64(0xffffffff)
		switch ins.Op {
		case machine.SelectedMove:
			v = bound[ins.A]
		case machine.SelectedNarrow:
			v = bound[ins.A]
			if ins.Imm < 32 {
				v = min(v, uint64(1)<<ins.Imm-1)
			}
		case machine.SelectedBinary:
			if ins.Arithmetic == ir.OpAnd {
				v = min(bound[ins.A], bound[ins.B])
			}
		case machine.SelectedBinaryImmediate:
			if ins.Arithmetic == ir.OpAnd {
				v = min(bound[ins.A], uint64(uint32(ins.Imm)))
			}
		case machine.SelectedShift:
			if ins.Arithmetic == ir.OpShiftRight {
				switch bits := ins.Bits; {
				case bits != 0 && bits <= 32:
					v = min(bound[ins.A], uint64(0xffffffff)>>min(ins.Imm, 32))
				case ins.Imm >= 32:
					v = uint64(0xffffffff) >> min(ins.Imm-32, 32)
				}
			}
		case machine.SelectedLoad8:
			v = 0xff
		case machine.SelectedLoad16:
			v = 0xffff
		case machine.SelectedCompareSet, machine.SelectedFloatCompare:
			v = 1
		case machine.SelectedCountZeros:
			v = 64
		}
		bound[ins.Dst] = v
	}
	return bound
}

// wasmSlotFoldEnabled turns the stack slot folds off, for the size
// comparison of the tests (TestWasmSlotFoldSize).
var wasmSlotFoldEnabled = true

// planBlock finds b's address folds, the last use of each value and how
// many uses each has.
func (e *wasmEmitter) planBlock(block int) {
	b := &e.blocks[block]
	ins := b.program.Instructions
	n := len(b.program.Values)
	b.uses = make([]int, n)
	b.last = make([]int, n)
	for v := range b.last {
		b.last[v] = -1
	}
	var buffer [8]int
	for i := range ins {
		for _, v := range wasmInputs(&ins[i], buffer[:0]) {
			b.uses[v]++
		}
	}
	end := len(ins)
	for _, v := range e.terminatorUses(b) {
		b.uses[v]++
	}
	// Q3: an address base+offset folds into memarg.offset only when the
	// sum cannot wrap the 32-bit address: a constant offset below 2^32 on
	// a base whose low 32 bits are known to stay below 2^32 - offset.
	// Otherwise i32.add forms the address and wraps, as the IR does.
	defs := make([]int, n)
	for v := range defs {
		defs[v] = -1
	}
	for i := range ins {
		if ins[i].Dst >= 0 && ins[i].Dst < n {
			defs[ins[i].Dst] = i
		}
	}
	bound := wasmBounds(b)
	// slot reports v's offset from the frame's base when it is a stack
	// slot's address or an aligned area's (wasmFrameOffset), and the
	// rounding's instructions for the second.
	rounding := map[int]bool{}
	var chainBuffer []int
	slot := func(v int) (uint64, bool) {
		at, chain, ok := e.frameOffset(b, defs, v, chainBuffer[:0])
		if ok {
			for _, d := range chain {
				rounding[d] = true
			}
		}
		chainBuffer = chain
		return at, ok
	}
	b.folds = map[int]wasmFold{}
	b.folded = make([]bool, n)
	b.frameValues = map[int]uint64{}
	for i := range ins {
		// An aligned area's address is the frame's base plus a constant,
		// as the rounding's i32.add and i32.and would give it: at 32 bits,
		// where its value is all an access reads (a wider and would keep
		// a carry out of the low 32 bits).
		if _, _, ok := wasmRoundDown(b, &ins[i]); ok && wasmSlotFoldEnabled && ins[i].Dst >= 0 && ins[i].Bits == 32 {
			if at, ok := slot(ins[i].Dst); ok {
				b.frameValues[ins[i].Dst] = at
				for _, x := range wasmInputs(&ins[i], buffer[:0]) {
					b.uses[x]--
				}
			}
		}
	}
	for i := range ins {
		switch ins[i].Op {
		case machine.SelectedLoad8, machine.SelectedLoad16, machine.SelectedLoad32, machine.SelectedLoad64,
			machine.SelectedStore8, machine.SelectedStore16, machine.SelectedStore32, machine.SelectedStore64:
		default:
			continue
		}
		// The address, through the moves and 32-bit narrowings that only
		// keep the low 32 bits an access reads anyway.
		address := ins[i].A
		chain := []int{address}
		d := defs[address]
		for d >= 0 && (ins[d].Op == machine.SelectedNarrow && ins[d].Imm >= 32 || ins[d].Op == machine.SelectedMove) &&
			b.kind(ins[d].A) == wasmDefined && b.uses[ins[d].A] == 1 {
			chain = append(chain, ins[d].A)
			d = defs[ins[d].A]
		}
		if at, ok := slot(address); wasmSlotFoldEnabled && address == chain[len(chain)-1] && ok && at <= uint64(e.frame) {
			// A slot's own address: the frame's base plus 4k, always
			// within the frame; or an aligned area's, the same. The
			// address may have other uses.
			b.folds[i] = wasmFold{offset: at, frame: true}
			b.uses[address]--
			continue
		}
		if d < 0 || b.uses[address] != 1 || b.kind(address) != wasmDefined {
			continue
		}
		add := &ins[d]
		base, offset, ok := -1, uint64(0), false
		switch {
		case add.Op == machine.SelectedBinaryImmediate && add.Arithmetic == ir.OpAdd:
			base, offset, ok = add.A, add.Imm, true
		case add.Op == machine.SelectedBinary && add.Arithmetic == ir.OpAdd:
			if imm, constant := b.constantOf(add.B); constant {
				base, offset, ok = add.A, imm, true
			} else if imm, constant := b.constantOf(add.A); constant {
				base, offset, ok = add.B, imm, true
			}
		}
		if bits := add.Bits; bits != 0 && bits < 32 {
			// A narrow sum wraps at its width first.
			ok = false
		}
		if !ok || b.kind(base) == wasmSymbolic {
			continue
		}
		if add.Bits == 32 {
			offset = uint64(uint32(offset))
		}
		if base, ok := slot(base); wasmSlotFoldEnabled && ok {
			// A slot's address plus a constant: the frame's base plus
			// the offset from it, 4k plus the constant modulo 2^32, as
			// i32.add wraps, when that offset is within the frame. The
			// frame lies below the caller's stack pointer, an i32, so
			// base plus offset never passes 2^32 and is the address
			// i32.add gives (Q3). A constant that takes the address
			// below the frame's base would pass 2^32 and trap: it stays
			// an i32.add.
			if at := (base + offset) & 0xffffffff; at <= uint64(e.frame) {
				b.folds[i] = wasmFold{offset: at, frame: true}
				for _, v := range chain {
					b.folded[v] = true
				}
				b.uses[address]--
			}
			continue
		}
		if offset > 0xffffffff || bound[base]+offset > 0xffffffff {
			continue
		}
		b.folds[i] = wasmFold{base: base, offset: offset}
		for _, v := range chain {
			b.folded[v] = true
		}
		b.uses[address]--
		b.uses[base]++
	}
	for i := range ins {
		if ins[i].Dst >= 0 && b.folded[ins[i].Dst] {
			// The add is not emitted: its operands are read by the access.
			for _, v := range wasmInputs(&ins[i], buffer[:0]) {
				b.uses[v]--
			}
		}
	}
	for i := len(ins) - 1; i >= 0; i-- {
		if v := ins[i].Dst; rounding[i] && !b.folded[v] && b.uses[v] == 0 {
			// An aligned area's rounding that every access folded: the
			// and, then what it rounds, back to the slot's address.
			b.folded[v] = true
			if _, ok := b.frameValues[v]; ok {
				continue // its operands are not read already
			}
			for _, x := range wasmInputs(&ins[i], buffer[:0]) {
				b.uses[x]--
			}
		}
	}
	for i := range ins {
		if v := ins[i].Dst; v >= 0 && ins[i].Op == machine.SelectedSlotAddress && b.uses[v] == 0 {
			// Every access to the slot folded it.
			b.folded[v] = true
		}
	}
	for i := range ins {
		if ins[i].Dst >= 0 && b.folded[ins[i].Dst] {
			continue
		}
		for _, v := range wasmInputs(&ins[i], buffer[:0]) {
			b.last[v] = i
		}
		if f, ok := b.folds[i]; ok && !f.frame {
			b.last[f.base] = i
		}
	}
	for _, v := range e.terminatorUses(b) {
		b.last[v] = end
	}
}

// frameOffset reports v's offset from the frame's base, modulo 2^32, when
// v is a stack slot's address (4k), or an aligned area's: such an address,
// or it plus a constant, and a power of two no greater than the frame's
// alignment (wasmFrameAlign) rounding it down, which is the frame's base
// plus the offset rounded down, since the base's low bits are zero. Moves
// and narrowings to 32 bits or more between them keep the low 32 bits,
// all an address has. For an aligned area's it also appends the
// instructions of the rounding to chain.
func (e *wasmEmitter) frameOffset(b *wasmCodeBlock, defs []int, v int, chain []int) (uint64, []int, bool) {
	ins := b.program.Instructions
	if b.kind(v) != wasmDefined || defs[v] < 0 {
		return 0, chain, false
	}
	d := defs[v]
	if ins[d].Op == machine.SelectedSlotAddress {
		return 4 * ins[d].Imm, chain, true
	}
	x, m, rounds := wasmRoundDown(b, &ins[d])
	if !rounds || m > e.align {
		return 0, chain, false
	}
	at, chain, ok := wasmSlotPlus(b, defs, x, append(chain, d))
	return at & -m & 0xffffffff, chain, ok
}

// wasmLow32 follows v back through the moves and the narrowings to 32 bits
// or more that define it, which keep its low 32 bits, appending their
// instructions to chain, and returns the instruction that defines the
// value they start from, or -1.
func wasmLow32(b *wasmCodeBlock, defs []int, v int, chain []int) (int, []int) {
	ins := b.program.Instructions
	for range 8 {
		if b.kind(v) != wasmDefined || defs[v] < 0 {
			return -1, chain
		}
		d := defs[v]
		if in := &ins[d]; in.Op != machine.SelectedMove && (in.Op != machine.SelectedNarrow || in.Imm < 32) {
			return d, chain
		}
		chain = append(chain, d)
		v = ins[d].A
	}
	return -1, chain
}

// wasmRoundDown reports whether in rounds a value of at least 32 bits down
// to a multiple of a power of two m from 2 to stackMoveGuarantee, an and
// with -m, and returns the value and m.
func wasmRoundDown(b *wasmCodeBlock, in *machine.SelectedInstruction) (int, uint64, bool) {
	if in.Arithmetic != ir.OpAnd || in.Bits != 0 && in.Bits < 32 {
		return -1, 0, false
	}
	x, mask, ok := in.A, in.Imm, in.Op == machine.SelectedBinaryImmediate
	if in.Op == machine.SelectedBinary {
		if mask, ok = b.constantOf(in.B); !ok {
			x = in.B
			mask, ok = b.constantOf(in.A)
		}
	}
	m := -mask & 0xffffffff
	if !ok || m < 2 || m > stackMoveGuarantee || m&(m-1) != 0 {
		return -1, 0, false
	}
	return x, m, true
}

// wasmSlotPlus reports the offset from the frame's base, modulo 2^32, of v
// when it is a stack slot's address, or one plus a constant at 32 bits or
// more, through moves and narrowings (wasmLow32); it appends the
// instructions between to chain.
func wasmSlotPlus(b *wasmCodeBlock, defs []int, v int, chain []int) (uint64, []int, bool) {
	ins := b.program.Instructions
	d, chain := wasmLow32(b, defs, v, chain)
	if d < 0 {
		return 0, chain, false
	}
	in := &ins[d]
	if in.Op == machine.SelectedSlotAddress {
		return 4 * in.Imm, chain, true
	}
	if in.Arithmetic != ir.OpAdd || in.Bits != 0 && in.Bits < 32 {
		return 0, chain, false
	}
	base, offset, ok := in.A, in.Imm, in.Op == machine.SelectedBinaryImmediate
	if in.Op == machine.SelectedBinary {
		if offset, ok = b.constantOf(in.B); !ok {
			base = in.B
			offset, ok = b.constantOf(in.A)
		}
	}
	if !ok {
		return 0, chain, false
	}
	chain = append(chain, d)
	slot, chain := wasmLow32(b, defs, base, chain)
	if slot < 0 || ins[slot].Op != machine.SelectedSlotAddress {
		return 0, chain, false
	}
	return (4*ins[slot].Imm + offset) & 0xffffffff, chain, true
}

// wasmFrameAlign is the alignment the prologue gives the frame's base so
// that the aligned areas' addresses fold (frameOffset), 0 for none: the
// largest power of two that rounds a stack slot's address down
// (wasmRoundDown) in any block, and at least 16, which keeps a callee's
// stack pointer 16-byte aligned too. Without it the rounding would be a
// constant only if the caller's stack pointer were aligned, which only
// the tool conventions promise.
func (e *wasmEmitter) wasmFrameAlign() uint64 {
	align := uint64(0)
	if !wasmSlotFoldEnabled {
		return 0
	}
	for block := range e.blocks {
		b := &e.blocks[block]
		ins := b.program.Instructions
		defs := make([]int, len(b.program.Values))
		for v := range defs {
			defs[v] = -1
		}
		for i := range ins {
			if v := ins[i].Dst; v >= 0 && v < len(defs) {
				defs[v] = i
			}
		}
		for i := range ins {
			x, m, ok := wasmRoundDown(b, &ins[i])
			if !ok || m <= align {
				continue
			}
			if _, _, ok := wasmSlotPlus(b, defs, x, nil); ok {
				align = m
			}
		}
	}
	if align != 0 {
		align = max(align, 16)
	}
	return align
}

// terminatorUses are the values b's terminator reads: its result and
// result parts, its edges' arguments, its predicate's operands and its
// switch's selector.
func (e *wasmEmitter) terminatorUses(b *wasmCodeBlock) []int {
	var uses []int
	switch b.step.Term {
	case ir.TermReturn:
		if len(b.segment.resultParts) != 0 {
			uses = append(uses, b.segment.resultParts...)
		} else if len(e.results) != 0 {
			uses = append(uses, b.segment.result)
		}
	case ir.TermSwitch:
		uses = append(uses, b.segment.result)
	case ir.TermBranch:
		for p, err := range predicateComparisons(b.predicate) {
			if err != nil {
				break
			}
			uses = append(uses, p.Value)
			if p.WithValue {
				uses = append(uses, p.Other)
			}
		}
	}
	for _, edge := range b.edges {
		uses = append(uses, edge.args...)
	}
	return uses
}

// Block bodies.

// emitBody emits the instructions of block, assigning block locals as it
// goes. The locals of the values its terminator reads stay taken until
// releaseBlock.
func (e *wasmEmitter) emitBody(block int) error {
	b := &e.blocks[block]
	b.local = make([]int, len(b.program.Values))
	for v := range b.local {
		b.local[v] = -1
	}
	b.borrowed = make([]bool, len(b.program.Values))
	ins := b.program.Instructions
	var buffer [8]int
	for i := 0; i < len(ins); i++ {
		in := &ins[i]
		if in.Dst >= 0 && b.folded[in.Dst] {
			continue
		}
		skip, err := e.emitInstruction(block, i)
		if err != nil {
			return err
		}
		// The inputs that die here release their locals once the result
		// has its own, which never shares one with an operand.
		release := func(at int) {
			for _, v := range wasmInputs(&ins[at], buffer[:0]) {
				e.releaseDead(block, v, at)
			}
			if f, ok := b.folds[at]; ok && !f.frame {
				e.releaseDead(block, f.base, at)
			}
		}
		release(i)
		for ; skip > 0; skip-- {
			i++
			release(i)
		}
	}
	return nil
}

// releaseDead releases v's local when its last use is at.
func (e *wasmEmitter) releaseDead(block, v, at int) {
	b := &e.blocks[block]
	if b.last[v] != at || b.kind(v) != wasmDefined || b.local[v] < 0 || b.borrowed[v] {
		return
	}
	if _, ok := e.pinned[b.local[v]]; ok {
		return
	}
	e.releaseLocal(b.types[v], b.local[v])
	b.local[v] = -1
	b.last[v] = -1 // released once
}

// releaseBlock returns the locals of block's values that its terminator
// reads to the free lists, before the terminator: the terminator still
// reads them, which is why they keep their numbers, but on each path
// through it it reads them before the code of any block nested in it
// (an edge pushes its arguments before it continues), and only that code
// can take them.
func (e *wasmEmitter) releaseBlock(block int) {
	b := &e.blocks[block]
	for v, local := range b.local {
		if local >= 0 && b.kind(v) == wasmDefined && !b.borrowed[v] && b.last[v] >= 0 {
			e.releaseLocal(b.types[v], local)
			b.last[v] = -1
		}
	}
}

// define gives v a local and returns it.
func (e *wasmEmitter) define(block, v int) int {
	b := &e.blocks[block]
	if local, ok := b.pinned[v]; ok {
		b.local[v] = local
		return local
	}
	local := e.takeLocal(b.types[v])
	b.local[v] = local
	return local
}

// result ends an instruction whose value of type t is on the stack: it
// sets dst's local, converting the value to dst's type, or drops it when
// nothing reads dst.
func (e *wasmEmitter) result(block, dst int, t targetwasm.ValType) {
	b := &e.blocks[block]
	if b.uses[dst] == 0 {
		e.op(targetwasm.Drop)
		return
	}
	e.coerce(t, b.types[dst])
	e.setDefined(e.define(block, dst))
}

// scratch takes a block local of type t for an expansion; the caller
// releases it.
func (e *wasmEmitter) scratch(t targetwasm.ValType) int { return e.takeLocal(t) }

// emitInstruction emits instruction i of block and reports how many of the
// instructions after it it emitted too (a call's further results).
func (e *wasmEmitter) emitInstruction(block, i int) (int, error) {
	b := &e.blocks[block]
	in := &b.program.Instructions[i]
	pure := func() bool { return in.Dst < 0 || b.uses[in.Dst] == 0 }
	switch in.Op {
	case machine.SelectedConst, machine.SelectedSymbol, machine.SelectedPrefetch, machine.SelectedHint, mCallResult:
		return 0, nil
	case machine.SelectedHomeBoundary:
		if in.Arithmetic != ir.OpScopeEnter {
			return 0, nil
		}
		// Entering a scope sets its immutable Vars, the captures.
		parts := e.captures[in.Imm]
		if len(parts) != len(in.Args) {
			return 0, fmt.Errorf("wasm: scope %d captures %d parts from %d values: %w", in.Imm, len(parts), len(in.Args), ErrInvalidFunction)
		}
		for k, part := range parts {
			local, ok := e.vars[part]
			if !ok {
				continue // never read
			}
			if err := e.push(block, in.Args[k], e.varTypes[part]); err != nil {
				return 0, err
			}
			e.set(local)
		}
		return 0, nil
	case machine.SelectedCallC:
		return e.emitCall(block, i)
	case machine.SelectedLoad8, machine.SelectedLoad16, machine.SelectedLoad32, machine.SelectedLoad64,
		machine.SelectedStore8, machine.SelectedStore16, machine.SelectedStore32, machine.SelectedStore64:
		return 0, e.emitMemory(block, i)
	case machine.SelectedVector:
		if in.Arithmetic == ir.OpVLoad || in.Arithmetic == ir.OpVStore {
			// A load nothing reads still traps out of bounds.
			return 0, e.emitVectorMemory(block, in)
		}
	case machine.SelectedHomeSet:
		part := wasmVarPart{in.Variable, int(in.Imm)}
		if err := e.push(block, in.A, e.varTypes[part]); err != nil {
			return 0, err
		}
		e.set(e.vars[part])
		return 0, nil
	}
	if pure() {
		// Nothing reads it: a dead temporary of an expansion.
		return 0, nil
	}
	if e.alias(block, i) {
		return 0, nil
	}
	t := b.types[in.Dst]
	if at, ok := b.frameValues[in.Dst]; ok {
		// An aligned area's address (planBlock).
		e.slotOffset(at)
		e.coerce(targetwasm.I32, t)
		e.setDefined(e.define(block, in.Dst))
		return 0, nil
	}
	var err error
	switch in.Op {
	case machine.SelectedMove:
		err = e.push(block, in.A, t)
	case machine.SelectedHomeGet:
		part := wasmVarPart{in.Variable, int(in.Imm)}
		e.get(e.vars[part])
		e.coerce(e.varTypes[part], t)
	case machine.SelectedBinary, machine.SelectedBinaryImmediate:
		err = e.emitBinary(block, in)
	case machine.SelectedInc, machine.SelectedDec:
		if err = e.push(block, in.A, targetwasm.I64); err == nil {
			e.i64(1)
			e.op(map[bool]targetwasm.Opcode{true: targetwasm.I64Add, false: targetwasm.I64Sub}[in.Op == machine.SelectedInc])
		}
	case machine.SelectedNarrow:
		err = e.push(block, in.A, t)
		if err == nil && in.Imm < 32 {
			e.i32(uint32(1)<<in.Imm - 1)
			e.op(targetwasm.I32And)
		}
	case machine.SelectedSignExtend:
		err = e.emitSignExtend(block, in, t)
	case machine.SelectedShift:
		err = e.emitShift(block, in, t)
	case machine.SelectedShiftBy:
		err = e.emitShiftBy(block, in, t)
	case machine.SelectedSelect:
		err = e.emitSelect(block, in, t)
	case machine.SelectedCompareSet:
		err = e.emitCompareSet(block, in, t)
	case machine.SelectedCountZeros:
		err = e.emitCountZeros(block, in, t)
	case machine.SelectedDivide:
		err = e.emitDivide(block, in, t)
	case machine.SelectedFloatBinary:
		err = e.emitFloatBinary(block, in, t)
	case machine.SelectedFloatUnary:
		err = e.emitFloatUnary(block, in, t)
	case machine.SelectedIntToFloat:
		err = e.emitIntToFloat(block, in, t)
	case machine.SelectedFloatToInt:
		err = e.emitFloatToInt(block, in, t)
	case machine.SelectedFloatCompare:
		err = e.emitFloatCompare(block, in, t)
	case machine.SelectedSlotAddress:
		e.slotAddress(in.Imm)
	case machine.SelectedVector:
		err = e.emitVector(block, in, t)
	default:
		return 0, wasmUnsupported("selected operation %d", in.Op)
	}
	if err != nil {
		return 0, err
	}
	e.setDefined(e.define(block, in.Dst))
	return 0, nil
}

// alias emits nothing for instruction i of block when it copies a value
// to one of the same type (a move, a narrowing that keeps the type's
// width, a Var read): the copy takes over the local of a value that dies
// there, or reads a parameter's local, which only the edges into the block
// write, or a Var part's, when no later instruction of the block writes the
// part. Edges write parameters after pushing every argument, and the code
// after an edge never returns to this block's other edges, so a borrowed
// local holds its value for as long as the block reads the copy.
func (e *wasmEmitter) alias(block, i int) bool {
	b := &e.blocks[block]
	in := &b.program.Instructions[i]
	if _, ok := b.pinned[in.Dst]; ok {
		// Its own local, which later blocks read.
		return false
	}
	source := -1
	switch in.Op {
	case machine.SelectedMove:
		source = in.A
	case machine.SelectedVector:
		// A reinterpretation or a mask as a vector is the same bits.
		if in.Arithmetic != ir.OpVReinterpret && in.Arithmetic != ir.OpVMaskVector {
			return false
		}
		source = in.A
	case machine.SelectedNarrow:
		if from := e.typeOf(block, in.A); from != 0 && from != targetwasm.V128 && uint64(wasmTypeBits(from)) == in.Imm {
			source = in.A
		}
	case machine.SelectedHomeGet:
		part := wasmVarPart{in.Variable, int(in.Imm)}
		if e.varTypes[part] != b.types[in.Dst] {
			return false
		}
		for _, later := range b.program.Instructions[i+1:] {
			switch {
			case later.Op == machine.SelectedHomeSet && later.Variable == in.Variable && int(later.Imm) == part.part:
				return false
			case later.Op == machine.SelectedHomeBoundary && later.Arithmetic == ir.OpScopeEnter && slices.Contains(e.captures[later.Imm], part):
				return false
			}
		}
		b.local[in.Dst], b.borrowed[in.Dst] = e.vars[part], true
		return true
	}
	if source < 0 || e.typeOf(block, source) != b.types[in.Dst] {
		return false
	}
	switch b.kind(source) {
	case wasmParameter, wasmLabelParam:
		b.local[in.Dst], b.borrowed[in.Dst] = e.localOf(block, source), true
		return true
	case wasmDefined:
		if b.last[source] != i || b.local[source] < 0 || b.borrowed[source] {
			if b.borrowed[source] {
				// A copy of a borrowed local borrows it too.
				b.local[in.Dst], b.borrowed[in.Dst] = b.local[source], true
				return true
			}
			return false
		}
		b.local[in.Dst], b.local[source] = b.local[source], -1
		return true
	}
	return false
}

// wasmBinaryOps are the integer operations by IR opcode, 32-bit then 64-bit.
var wasmBinaryOps = map[ir.Opcode][2]targetwasm.Opcode{
	ir.OpAdd: {targetwasm.I32Add, targetwasm.I64Add},
	ir.OpSub: {targetwasm.I32Sub, targetwasm.I64Sub},
	ir.OpMul: {targetwasm.I32Mul, targetwasm.I64Mul},
	ir.OpAnd: {targetwasm.I32And, targetwasm.I64And},
	ir.OpOr:  {targetwasm.I32Or, targetwasm.I64Or},
	ir.OpXor: {targetwasm.I32Xor, targetwasm.I64Xor},
}

func wasmOpFor(ops [2]targetwasm.Opcode, t targetwasm.ValType) targetwasm.Opcode {
	return pick(t, ops[0], ops[1])
}

// floatSign returns f32.neg or f64.neg for an Xor of a float's sign bit,
// and f32.abs or f64.abs for an And of its other bits, the legalizer's
// forms of the sign intrinsics (signOperation), on an operand that is a
// float of the width: 0 otherwise.
func (e *wasmEmitter) floatSign(block int, in *machine.SelectedInstruction) targetwasm.Opcode {
	if in.Bits != 32 && in.Bits != 64 || e.typeOf(block, in.A) != wasmFloatType(in.Bits) {
		return 0
	}
	mask, ok := in.Imm, in.Op == machine.SelectedBinaryImmediate
	if !ok {
		mask, ok = e.blocks[block].constantOf(in.B)
	}
	sign := uint64(1) << (in.Bits - 1)
	switch {
	case !ok:
	case in.Arithmetic == ir.OpXor && mask&wasmMask(in.Bits) == sign:
		return pick(wasmFloatType(in.Bits), targetwasm.F32Neg, targetwasm.F64Neg)
	case in.Arithmetic == ir.OpAnd && mask&wasmMask(in.Bits) == sign-1:
		return pick(wasmFloatType(in.Bits), targetwasm.F32Abs, targetwasm.F64Abs)
	}
	return 0
}

func (e *wasmEmitter) emitBinary(block int, in *machine.SelectedInstruction) error {
	if o := e.floatSign(block, in); o != 0 {
		e.floats = true
		if err := e.push(block, in.A, wasmFloatType(in.Bits)); err != nil {
			return err
		}
		e.op(o)
		return nil
	}
	ops, ok := wasmBinaryOps[in.Arithmetic]
	if !ok {
		return wasmUnsupported("binary operation %v", in.Arithmetic)
	}
	t := wasmIntType(in.Bits)
	if err := e.push(block, in.A, t); err != nil {
		return err
	}
	if in.Op == machine.SelectedBinaryImmediate {
		e.constant(t, in.Imm)
	} else if err := e.push(block, in.B, t); err != nil {
		return err
	}
	e.op(wasmOpFor(ops, t))
	return nil
}

func (e *wasmEmitter) emitSignExtend(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	from := uint8(in.Imm)
	if t == targetwasm.I32 {
		if err := e.push(block, in.A, targetwasm.I32); err != nil {
			return err
		}
		switch from {
		case 8:
			e.op(targetwasm.I32Extend8S)
		case 16:
			e.op(targetwasm.I32Extend16S)
		}
		return nil
	}
	if from == 32 {
		if err := e.push(block, in.A, targetwasm.I32); err != nil {
			return err
		}
		e.op(targetwasm.I64ExtendI32S)
		return nil
	}
	if err := e.push(block, in.A, targetwasm.I64); err != nil {
		return err
	}
	switch from {
	case 8:
		e.op(targetwasm.I64Extend8S)
	case 16:
		e.op(targetwasm.I64Extend16S)
	}
	return nil
}

// wasmMask is the mask of a bits-wide value.
func wasmMask(bits uint8) uint64 {
	if bits >= 64 {
		return ^uint64(0)
	}
	return uint64(1)<<bits - 1
}

// pushSigned pushes the bits-wide value v as an i32, sign-extended from 8
// or 16 bits for a signed operation.
func (e *wasmEmitter) pushSigned(block, v int, bits uint8) error {
	if err := e.push(block, v, targetwasm.I32); err != nil {
		return err
	}
	switch bits {
	case 8:
		e.op(targetwasm.I32Extend8S)
	case 16:
		e.op(targetwasm.I32Extend16S)
	}
	return nil
}

// wasmShiftOps are the shifts and rotations, 32-bit then 64-bit.
var wasmShiftOps = map[ir.Opcode][2]targetwasm.Opcode{
	ir.OpShiftLeft:            {targetwasm.I32Shl, targetwasm.I64Shl},
	ir.OpShiftRight:           {targetwasm.I32ShrU, targetwasm.I64ShrU},
	ir.OpShiftRightArithmetic: {targetwasm.I32ShrS, targetwasm.I64ShrS},
	ir.OpRotateLeft:           {targetwasm.I32Rotl, targetwasm.I64Rotl},
	ir.OpRotateRight:          {targetwasm.I32Rotr, targetwasm.I64Rotr},
}

// emitShift emits a shift or rotation by a constant: counts at or above the
// width give zero (or the sign) and rotations take the count modulo the
// width, as the IR's immediate shifts do. 8- and 16-bit results are masked.
func (e *wasmEmitter) emitShift(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	return e.shiftByConstant(block, in.Arithmetic, in.Bits, in.A, in.Imm, t)
}

func (e *wasmEmitter) shiftByConstant(block int, operation ir.Opcode, bits uint8, a int, count uint64, t targetwasm.ValType) error {
	if bits == 0 {
		bits = 64
	}
	ops, ok := wasmShiftOps[operation]
	if !ok {
		return wasmUnsupported("shift %v", operation)
	}
	w := uint64(bits)
	vt := wasmIntType(bits)
	switch operation {
	case ir.OpShiftLeft, ir.OpShiftRight:
		if count >= w {
			e.constant(t, 0)
			return nil
		}
	case ir.OpShiftRightArithmetic:
		count = min(count, w-1)
	default:
		count %= w
		if count == 0 {
			return e.push(block, a, t)
		}
	}
	if bits >= 32 {
		if err := e.push(block, a, vt); err != nil {
			return err
		}
		e.constant(vt, count)
		e.op(wasmOpFor(ops, vt))
		e.coerce(vt, t)
		return nil
	}
	// 8 and 16 bits, zero-extended in an i32.
	switch operation {
	case ir.OpShiftLeft, ir.OpShiftRight:
		if err := e.push(block, a, targetwasm.I32); err != nil {
			return err
		}
		e.i32(uint32(count))
		e.op(wasmOpFor(ops, targetwasm.I32))
	case ir.OpShiftRightArithmetic:
		if err := e.pushSigned(block, a, bits); err != nil {
			return err
		}
		e.i32(uint32(count))
		e.op(targetwasm.I32ShrS)
	default:
		left := count
		if operation == ir.OpRotateRight {
			left = w - count
		}
		if err := e.push(block, a, targetwasm.I32); err != nil {
			return err
		}
		e.i32(uint32(left))
		e.op(targetwasm.I32Shl)
		if err := e.push(block, a, targetwasm.I32); err != nil {
			return err
		}
		e.i32(uint32(w - left))
		e.op(targetwasm.I32ShrU, targetwasm.I32Or)
	}
	e.i32(uint32(wasmMask(bits)))
	e.op(targetwasm.I32And)
	e.coerce(targetwasm.I32, t)
	return nil
}

// emitShiftBy emits a shift or rotation by a value, with the IR's count
// test: a shift by at least the width gives zero, an arithmetic one the
// sign, while Wasm takes the count modulo the width. Rotations are modulo
// the width in both.
func (e *wasmEmitter) emitShiftBy(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	b := &e.blocks[block]
	bits := in.Bits
	if bits == 0 {
		bits = 64
	}
	if count, ok := b.constantOf(in.B); ok {
		cw := b.valueBits(in.B)
		return e.shiftByConstant(block, in.Arithmetic, bits, in.A, count&wasmMask(cw), t)
	}
	ops, ok := wasmShiftOps[in.Arithmetic]
	if !ok {
		return wasmUnsupported("shift %v", in.Arithmetic)
	}
	vt := wasmIntType(bits)
	ct := e.typeOf(block, in.B)
	if wasmFloat(ct) {
		ct = wasmIntType(wasmTypeBits(ct))
	}
	// below pushes count < width, comparing the whole count.
	below := func() error {
		if err := e.push(block, in.B, ct); err != nil {
			return err
		}
		e.constant(ct, uint64(bits))
		e.op(pick(ct, targetwasm.I32LtU, targetwasm.I64LtU))
		return nil
	}
	w := uint64(bits)
	switch in.Arithmetic {
	case ir.OpShiftLeft, ir.OpShiftRight:
		if err := e.push(block, in.A, vt); err != nil {
			return err
		}
		if err := e.push(block, in.B, vt); err != nil {
			return err
		}
		e.op(wasmOpFor(ops, vt))
		if bits < 32 {
			e.i32(uint32(wasmMask(bits)))
			e.op(targetwasm.I32And)
		}
		e.constant(vt, 0)
		if err := below(); err != nil {
			return err
		}
		e.op(targetwasm.Select)
	case ir.OpShiftRightArithmetic:
		if bits < 32 {
			if err := e.pushSigned(block, in.A, bits); err != nil {
				return err
			}
		} else if err := e.push(block, in.A, vt); err != nil {
			return err
		}
		if err := e.push(block, in.B, vt); err != nil {
			return err
		}
		e.constant(vt, w-1)
		if err := below(); err != nil {
			return err
		}
		e.op(targetwasm.Select, wasmOpFor(ops, vt))
		if bits < 32 {
			e.i32(uint32(wasmMask(bits)))
			e.op(targetwasm.I32And)
		}
	default:
		if bits >= 32 {
			if err := e.push(block, in.A, vt); err != nil {
				return err
			}
			if err := e.push(block, in.B, vt); err != nil {
				return err
			}
			e.op(wasmOpFor(ops, vt))
			break
		}
		// k = count mod width; (a << k) | (a >> ((width - k) mod width)).
		k := e.scratch(targetwasm.I32)
		if err := e.push(block, in.B, targetwasm.I32); err != nil {
			return err
		}
		e.i32(uint32(w - 1))
		e.op(targetwasm.I32And)
		if in.Arithmetic == ir.OpRotateRight {
			// Right by k is left by (width - k) mod width.
			e.set(k)
			e.i32(uint32(w))
			e.get(k)
			e.op(targetwasm.I32Sub)
			e.i32(uint32(w - 1))
			e.op(targetwasm.I32And)
		}
		e.set(k)
		if err := e.push(block, in.A, targetwasm.I32); err != nil {
			return err
		}
		e.get(k)
		e.op(targetwasm.I32Shl)
		if err := e.push(block, in.A, targetwasm.I32); err != nil {
			return err
		}
		e.i32(uint32(w))
		e.get(k)
		e.op(targetwasm.I32Sub)
		e.i32(uint32(w - 1))
		e.op(targetwasm.I32And, targetwasm.I32ShrU, targetwasm.I32Or)
		e.i32(uint32(wasmMask(bits)))
		e.op(targetwasm.I32And)
		e.releaseLocal(targetwasm.I32, k)
	}
	e.coerce(vt, t)
	return nil
}

// pushCondition pushes v as an i32 condition: nonzero for true.
func (e *wasmEmitter) pushCondition(block, v int) error {
	t := e.typeOf(block, v)
	if t == 0 {
		t = wasmIntType(e.blocks[block].valueBits(v))
	}
	if wasmFloat(t) {
		t = wasmIntType(wasmTypeBits(t))
	}
	if err := e.push(block, v, t); err != nil {
		return err
	}
	if t == targetwasm.I64 {
		e.i64(0)
		e.op(targetwasm.I64Ne)
	}
	return nil
}

func (e *wasmEmitter) emitSelect(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	if len(in.Args) != 0 {
		return wasmUnsupported("a select fused with its comparison")
	}
	b := &e.blocks[block]
	if c, ok := b.constantOf(in.A); ok {
		v := in.C
		if c&wasmMask(b.valueBits(in.A)) != 0 {
			v = in.B
		}
		return e.push(block, v, t)
	}
	if err := e.push(block, in.B, t); err != nil {
		return err
	}
	if err := e.push(block, in.C, t); err != nil {
		return err
	}
	if err := e.pushCondition(block, in.A); err != nil {
		return err
	}
	e.op(targetwasm.Select)
	return nil
}

// wasmCompareOps are the integer comparisons by condition, 32-bit then
// 64-bit.
var wasmCompareOps = [...][2]targetwasm.Opcode{
	ir.BranchEqual:        {targetwasm.I32Eq, targetwasm.I64Eq},
	ir.BranchNotEqual:     {targetwasm.I32Ne, targetwasm.I64Ne},
	ir.BranchLess:         {targetwasm.I32LtS, targetwasm.I64LtS},
	ir.BranchGreaterEqual: {targetwasm.I32GeS, targetwasm.I64GeS},
	ir.BranchLessEqual:    {targetwasm.I32LeS, targetwasm.I64LeS},
	ir.BranchGreater:      {targetwasm.I32GtS, targetwasm.I64GtS},
	ir.BranchBelow:        {targetwasm.I32LtU, targetwasm.I64LtU},
	ir.BranchAboveEqual:   {targetwasm.I32GeU, targetwasm.I64GeU},
	ir.BranchBelowEqual:   {targetwasm.I32LeU, targetwasm.I64LeU},
	ir.BranchAbove:        {targetwasm.I32GtU, targetwasm.I64GtU},
}

// emitCompareSet compares at the operands' width: signed 8- and 16-bit
// conditions on the operands sign-extended.
func (e *wasmEmitter) emitCompareSet(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	condition := ir.BranchCondition(in.Imm)
	if int(condition) >= len(wasmCompareOps) {
		return fmt.Errorf("wasm: condition %d: %w", condition, ErrInvalidFunction)
	}
	bits := in.Bits
	if bits == 0 {
		bits = 64
	}
	vt := wasmIntType(bits)
	signed := machine.ComparisonFor(condition) == machine.CompareSigned
	for _, v := range [2]int{in.A, in.B} {
		var err error
		if signed && bits < 32 {
			err = e.pushSigned(block, v, bits)
		} else {
			err = e.push(block, v, vt)
		}
		if err != nil {
			return err
		}
	}
	e.op(wasmOpFor(wasmCompareOps[condition], vt))
	e.coerce(targetwasm.I32, t)
	return nil
}

func (e *wasmEmitter) emitCountZeros(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	bits := in.Bits
	if bits == 0 {
		bits = 64
	}
	vt := wasmIntType(bits)
	if err := e.push(block, in.A, vt); err != nil {
		return err
	}
	switch in.Arithmetic {
	case ir.OpLeadingZeros:
		e.op(pick(vt, targetwasm.I32Clz, targetwasm.I64Clz))
		if bits < 32 {
			e.i32(uint32(32 - bits))
			e.op(targetwasm.I32Sub)
		}
	case ir.OpTrailingZeros:
		if bits < 32 {
			// A bit above the value stops the count at the width.
			e.i32(uint32(1) << bits)
			e.op(targetwasm.I32Or)
		}
		e.op(pick(vt, targetwasm.I32Ctz, targetwasm.I64Ctz))
	case ir.OpOnesCount:
		e.op(pick(vt, targetwasm.I32Popcnt, targetwasm.I64Popcnt))
	default:
		return wasmUnsupported("count %v", in.Arithmetic)
	}
	e.coerce(vt, t)
	return nil
}

// emitDivide emits a division or remainder with the guards its semantics
// need (design section 3): Wasm traps on a zero divisor and on signed
// MIN / -1, but the IR's DivisionZero and DivisionAllOnes define both.
// The divisor becomes 1 where it would trap, and a zero divisor's result is
// selected afterwards: 0 or all ones for a quotient, the dividend for a
// remainder. rem_s of MIN and -1 is 0 in Wasm, as the IR wants, and an 8- or
// 16-bit signed quotient computed in i32 cannot overflow.
func (e *wasmEmitter) emitDivide(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	bits := in.Bits
	if bits == 0 {
		bits = 64
	}
	vt := wasmIntType(bits)
	signed := in.Arithmetic == ir.OpDivSigned || in.Arithmetic == ir.OpRemSigned
	quotient := in.Arithmetic == ir.OpDiv || in.Arithmetic == ir.OpDivSigned
	var operation targetwasm.Opcode
	switch in.Arithmetic {
	case ir.OpDiv:
		operation = pick(vt, targetwasm.I32DivU, targetwasm.I64DivU)
	case ir.OpDivSigned:
		operation = pick(vt, targetwasm.I32DivS, targetwasm.I64DivS)
	case ir.OpRem:
		operation = pick(vt, targetwasm.I32RemU, targetwasm.I64RemU)
	case ir.OpRemSigned:
		operation = pick(vt, targetwasm.I32RemS, targetwasm.I64RemS)
	default:
		return wasmUnsupported("division %v", in.Arithmetic)
	}
	operand := func(v int) error {
		if signed && bits < 32 {
			return e.pushSigned(block, v, bits)
		}
		return e.push(block, v, vt)
	}
	finish := func() {
		if signed && bits < 32 {
			e.i32(uint32(wasmMask(bits)))
			e.op(targetwasm.I32And)
		}
		e.coerce(vt, t)
	}
	semantics := ir.DivisionSemantics(in.Imm)
	if semantics == ir.DivisionUnchecked {
		if err := operand(in.A); err != nil {
			return err
		}
		if err := operand(in.B); err != nil {
			return err
		}
		e.op(operation)
		finish()
		return nil
	}
	eqz := pick(vt, targetwasm.I32Eqz, targetwasm.I64Eqz)
	// The zero divisor's result first, for the select at the end.
	if quotient {
		zero := uint64(0)
		if semantics == ir.DivisionAllOnes {
			zero = wasmMask(bits)
		}
		e.constant(vt, zero)
	} else if err := operand(in.A); err != nil {
		return err
	}
	// The guarded division.
	if err := operand(in.A); err != nil {
		return err
	}
	e.constant(vt, 1)
	if err := operand(in.B); err != nil {
		return err
	}
	if err := operand(in.B); err != nil {
		return err
	}
	e.op(eqz)
	if signed && quotient && bits >= 32 {
		// Also MIN / -1, which gives MIN with the divisor 1.
		if err := operand(in.A); err != nil {
			return err
		}
		e.constant(vt, uint64(1)<<(bits-1))
		e.op(pick(vt, targetwasm.I32Eq, targetwasm.I64Eq))
		if err := operand(in.B); err != nil {
			return err
		}
		e.constant(vt, ^uint64(0))
		e.op(pick(vt, targetwasm.I32Eq, targetwasm.I64Eq), targetwasm.I32And, targetwasm.I32Or)
	}
	e.op(targetwasm.Select, operation)
	if err := operand(in.B); err != nil {
		return err
	}
	e.op(eqz, targetwasm.Select)
	finish()
	return nil
}

// Memory.

// wasmAccess returns the width in bytes of a selected load or store, and
// whether it stores.
func wasmAccess(op machine.SelectedOpcode) (bytes uint8, store bool) {
	switch op {
	case machine.SelectedLoad8:
		return 1, false
	case machine.SelectedLoad16:
		return 2, false
	case machine.SelectedLoad32:
		return 4, false
	case machine.SelectedLoad64:
		return 8, false
	case machine.SelectedStore8:
		return 1, true
	case machine.SelectedStore16:
		return 2, true
	case machine.SelectedStore32:
		return 4, true
	}
	return 8, true
}

// emitMemory emits a load or a store of linear memory 0 at the low 32 bits
// of the IR address.
func (e *wasmEmitter) emitMemory(block, i int) error {
	b := &e.blocks[block]
	in := &b.program.Instructions[i]
	if in.ByteOrder.Resolve(ir.ByteOrderLittleEndian) != ir.ByteOrderLittleEndian {
		return fmt.Errorf("wasm: a big-endian access selection did not reverse: %w", ErrInvalidFunction)
	}
	bytes, store := wasmAccess(in.Op)
	address, offset := in.A, uint64(0)
	f, folded := b.folds[i]
	if folded {
		address, offset = f.base, f.offset
	}
	if folded && f.frame {
		e.get(e.fp)
	} else if err := e.push(block, address, targetwasm.I32); err != nil {
		return err
	}
	align := uint32(0)
	for n := bytes; n > 1; n >>= 1 {
		align++
	}
	if store {
		e.writes = true
		value := e.typeOf(block, in.B)
		var o targetwasm.Opcode
		switch {
		case bytes == 8 && value == targetwasm.F64:
			o = targetwasm.F64Store
		case bytes == 8:
			o, value = targetwasm.I64Store, targetwasm.I64
		case bytes == 4 && value == targetwasm.F32:
			o = targetwasm.F32Store
		case bytes == 4:
			o, value = targetwasm.I32Store, targetwasm.I32
		case bytes == 2:
			o, value = targetwasm.I32Store16, targetwasm.I32
		default:
			o, value = targetwasm.I32Store8, targetwasm.I32
		}
		if err := e.push(block, in.B, value); err != nil {
			return err
		}
		e.memory(o, align, offset)
		return nil
	}
	e.reads = true
	o, t := targetwasm.I32Load8U, targetwasm.I32
	switch bytes {
	case 2:
		o = targetwasm.I32Load16U
	case 4:
		o = targetwasm.I32Load
	case 8:
		o, t = targetwasm.I64Load, targetwasm.I64
	}
	e.memory(o, align, offset)
	// A load nothing reads still traps out of bounds, as the access would
	// fault: it is kept and dropped.
	e.result(block, in.Dst, t)
	return nil
}

// Stack areas.

// wasmStackPointer is the shadow stack's pointer, the global of the tool
// conventions, which wasm-ld defines and Module.Encode places.
const wasmStackPointer = "__stack_pointer"

func (e *wasmEmitter) global(o targetwasm.Opcode) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmSymbol, op: o, encoding: machine.RelocWasmGlobalIndex, symbol: wasmStackPointer})
}

// enterFrame takes the shadow stack frame of the stack areas, words 4-byte
// slots (design section 3, "Stack areas"): the stack pointer moves down by
// the frame, rounded up to 16 to keep its alignment, and fp holds the new
// value, the frame's base. When the aligned areas' addresses fold
// (wasmFrameAlign), the new value is also rounded down to their alignment,
// and entry keeps the old one, which leaveFrame restores: the frame's
// alignment then depends on nothing the caller does.
func (e *wasmEmitter) enterFrame(words int) error {
	if words == 0 {
		return nil
	}
	frame := (uint64(words)*4 + 15) &^ 15
	if frame > 1<<31 {
		return limitf("a %d-byte shadow stack frame on wasm", frame)
	}
	e.frame, e.fp = int(frame), e.newLocal(targetwasm.I32)
	e.align = e.wasmFrameAlign()
	e.global(targetwasm.GlobalGet)
	if e.align != 0 {
		e.entry = e.newLocal(targetwasm.I32)
		e.tee(e.entry)
	}
	e.i32(uint32(e.frame))
	e.op(targetwasm.I32Sub)
	if e.align != 0 {
		e.i32(uint32(-e.align))
		e.op(targetwasm.I32And)
	}
	e.tee(e.fp)
	e.global(targetwasm.GlobalSet)
	return nil
}

// leaveFrame restores the stack pointer, before each way out of the
// function: a return, or a tail call, whose operands are on the stack
// already.
func (e *wasmEmitter) leaveFrame() {
	if e.frame == 0 {
		return
	}
	if e.align != 0 {
		e.get(e.entry)
		e.global(targetwasm.GlobalSet)
		return
	}
	e.get(e.fp)
	e.i32(uint32(e.frame))
	e.op(targetwasm.I32Add)
	e.global(targetwasm.GlobalSet)
}

// slotAddress pushes the address of stack slot k of the frame.
func (e *wasmEmitter) slotAddress(k uint64) { e.slotOffset(4 * k) }

// slotOffset pushes the frame's base plus at, modulo 2^32.
func (e *wasmEmitter) slotOffset(at uint64) {
	e.get(e.fp)
	if at != 0 {
		e.i32(uint32(at))
		e.op(targetwasm.I32Add)
	}
}

// Calls.

// emitCall emits a call: its arguments in the callee's parameter types,
// then call with a function index relocation, or for a target that is no
// symbol the target, a table index, and call_indirect through table 0 with
// a type index relocation (design section 3, "Calls"). Its results follow,
// the further ones from the mCallResults after it. The call that ends a
// TermTailCall block is return_call or return_call_indirect instead, of
// the caller's results ("tail-call"), and has none to take; in a function
// without a result whose callee returns a value it stays a call, whose
// results are dropped before the return, since a
// return_call needs the callee's results to be the caller's.
func (e *wasmEmitter) emitCall(block, i int) (int, error) {
	b := &e.blocks[block]
	ins := b.program.Instructions
	in := &ins[i]
	e.calls = true
	if len(in.Args) == 0 {
		return 0, fmt.Errorf("wasm: a call without a target: %w", ErrInvalidFunction)
	}
	sig := b.callType(b.calls[i])
	if len(sig.Params) != len(in.Args)-1 {
		return 0, fmt.Errorf("wasm: a call of %d arguments to a signature of %d: %w", len(in.Args)-1, len(sig.Params), ErrInvalidFunction)
	}
	tail := b.step.Term == ir.TermTailCall && b.calls[i] == len(b.segment.ops)-1
	// voidTail: the tail call of a function without a result to a callee
	// with results, which is no return_call (ir.TermTailCall: the callee's
	// result is ignored).
	voidTail := tail && len(e.results) == 0 && len(sig.Results) != 0
	if voidTail {
		tail = false
	}
	if tail {
		sig.Results = e.results
	}
	for k, arg := range in.Args[1:] {
		if err := e.push(block, arg, wasmWordType(sig.Params[k])); err != nil {
			return 0, err
		}
	}
	target := in.Args[0]
	direct, indirect := targetwasm.Call, targetwasm.CallIndirect
	if tail {
		direct, indirect = targetwasm.ReturnCall, targetwasm.ReturnCallIndirect
	}
	call := wasmInsn{kind: wasmSymbol, op: direct, encoding: machine.RelocWasmFunctionIndex, symbol: b.program.Values[target].Symbol,
		pops: uint16(len(sig.Params)), pushes: uint16(len(sig.Results))}
	if b.kind(target) != wasmSymbolic {
		if err := e.push(block, target, targetwasm.I32); err != nil {
			return 0, err
		}
		call = wasmInsn{kind: wasmSymbol, op: indirect, encoding: machine.RelocWasmTypeIndex, symbol: wasmTypeName(sig),
			pops: uint16(len(sig.Params) + 1), pushes: uint16(len(sig.Results))}
	}
	if tail {
		// The callee takes the caller's frame, so the stack areas end here.
		e.leaveFrame()
	}
	e.body.code = append(e.body.code, call)
	further := 0
	for i+1+further < len(ins) && ins[i+1+further].Op == mCallResult {
		further++
	}
	if tail {
		return further, nil
	}
	if voidTail {
		for range sig.Results {
			e.op(targetwasm.Drop)
		}
		e.leaveFrame()
		e.op(targetwasm.Return)
		return further, nil
	}
	// The results come off the stack last first.
	for k := len(sig.Results) - 1; k >= 1; k-- {
		dst := -1
		for _, r := range ins[i+1 : i+1+further] {
			if int(r.Disp) == k {
				dst = r.Dst
			}
		}
		if dst < 0 {
			e.op(targetwasm.Drop)
			continue
		}
		e.result(block, dst, wasmWordType(sig.Results[k]))
	}
	if len(sig.Results) != 0 {
		e.result(block, in.Dst, wasmWordType(sig.Results[0]))
	}
	return further, nil
}

// wasmTypeName is the canonical name of sig's Wasm function type
// (backend/target/wasm, "Canonical type names"), which a type index
// relocation names.
func wasmTypeName(sig abi.Signature) string {
	var b strings.Builder
	b.WriteString("type:")
	for k, w := range sig.Params {
		if k != 0 {
			b.WriteByte(',')
		}
		b.WriteString(wasmWordType(w).String())
	}
	b.WriteString("->")
	for k, w := range sig.Results {
		if k != 0 {
			b.WriteByte(',')
		}
		b.WriteString(wasmWordType(w).String())
	}
	return b.String()
}

// Floating point.

var wasmFloatOps = map[ir.Opcode][2]targetwasm.Opcode{
	ir.OpFAdd: {targetwasm.F32Add, targetwasm.F64Add},
	ir.OpFSub: {targetwasm.F32Sub, targetwasm.F64Sub},
	ir.OpFMul: {targetwasm.F32Mul, targetwasm.F64Mul},
	ir.OpFDiv: {targetwasm.F32Div, targetwasm.F64Div},
	ir.OpFMin: {targetwasm.F32Min, targetwasm.F64Min},
	ir.OpFMax: {targetwasm.F32Max, targetwasm.F64Max},
}

// wasmFloatIntrinsics are the float intrinsics selected whole on Wasm
// (wasmSelection.floatIntrinsic), binary32 then binary64.
var wasmFloatIntrinsics = map[intrinsic.ID][2]targetwasm.Opcode{
	intrinsic.FFloor:       {targetwasm.F32Floor, targetwasm.F64Floor},
	intrinsic.FCeil:        {targetwasm.F32Ceil, targetwasm.F64Ceil},
	intrinsic.FTrunc:       {targetwasm.F32Trunc, targetwasm.F64Trunc},
	intrinsic.FRoundToEven: {targetwasm.F32Nearest, targetwasm.F64Nearest},
	intrinsic.FCopySign:    {targetwasm.F32Copysign, targetwasm.F64Copysign},
}

func (e *wasmEmitter) emitFloatBinary(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	ops, ok := wasmFloatOps[in.Arithmetic]
	if in.Arithmetic == ir.OpIntrinsic {
		// FCopySign, selected whole (floatIntrinsicTarget): copysign keeps
		// a NaN's payload, as the intrinsic does, and so does each
		// reinterpretation of an operand held as an integer.
		ops, ok = wasmFloatIntrinsics[intrinsic.ID(in.Imm)]
	}
	if !ok {
		return wasmUnsupported("float operation %v", in.Arithmetic)
	}
	e.floats = true
	ft := wasmFloatType(in.Bits)
	if err := e.push(block, in.A, ft); err != nil {
		return err
	}
	if err := e.push(block, in.B, ft); err != nil {
		return err
	}
	e.op(wasmOpFor(ops, ft))
	e.coerce(ft, t)
	return nil
}

func (e *wasmEmitter) emitFloatUnary(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	e.floats = true
	ft := wasmFloatType(in.Bits)
	switch in.Arithmetic {
	case ir.OpFSqrt:
		if err := e.push(block, in.A, ft); err != nil {
			return err
		}
		e.op(pick(ft, targetwasm.F32Sqrt, targetwasm.F64Sqrt))
		e.coerce(ft, t)
		return nil
	case ir.OpFConvert:
		return e.convertFormat(block, in.A, in.Bits, t)
	case ir.OpIntrinsic:
		// A rounding function selected whole (floatIntrinsicTarget).
		if intrinsic.ID(in.Imm) == intrinsic.FRound {
			return e.roundHalfAway(block, in.A, ft, t)
		}
		ops, ok := wasmFloatIntrinsics[intrinsic.ID(in.Imm)]
		if !ok || intrinsic.ID(in.Imm) == intrinsic.FCopySign {
			break
		}
		if err := e.push(block, in.A, ft); err != nil {
			return err
		}
		e.op(wasmOpFor(ops, ft))
		e.coerce(ft, t)
		return nil
	}
	return wasmUnsupported("float operation %v", in.Arithmetic)
}

// roundHalfAway pushes a, a float of type ft, rounded to an integer with
// ties away from zero (FRound), as type t. Wasm has no such instruction;
// with r = trunc(a), the result is
//
//	r + copysign(|a - r| >= 0.5 ? 1 : 0, r)
//
// in 26 bytes at binary64 and 22 at binary32 besides a's two reads, and it
// is exact. Let p be the format's precision (53, or 24), so every float of
// magnitude 2^(p-1) or more is an integer:
//
//   - a - r is exact, a's fractional part: a and r share their sign, and
//     for |a| >= 1, |r| <= |a| < 2|r| (Sterbenz); for |a| < 1, r is a zero
//     and a - r is a (a - (-0) included); an integer a gives +0;
//   - so the compare is whether ties away from zero rounds |a| up, and then
//     |r| < 2^(p-1) (an integer at or beyond it has no fraction), so r + 1
//     with r's sign is exact, and also an integer;
//   - trunc keeps a's sign, zeros included, so copysign takes a's sign from
//     r, and a sum of operands of one sign has that sign: a in (-0.5, -0]
//     gives -0 + -0, -0;
//   - an infinity gives inf - inf, a NaN, which compares false, so the
//     result is r + ±0, the infinity; a NaN stays a NaN, its payload the
//     target's, as the other rounding functions have it.
//
// The scratch local holds r, which three instructions read.
func (e *wasmEmitter) roundHalfAway(block, a int, ft, t targetwasm.ValType) error {
	half := uint64(0x3fe0000000000000)
	if ft == targetwasm.F32 {
		half = 0x3f000000
	}
	r := e.scratch(ft)
	if err := e.push(block, a, ft); err != nil {
		return err
	}
	e.op(pick(ft, targetwasm.F32Trunc, targetwasm.F64Trunc))
	e.tee(r)
	if err := e.push(block, a, ft); err != nil {
		return err
	}
	e.get(r)
	e.op(pick(ft, targetwasm.F32Sub, targetwasm.F64Sub), pick(ft, targetwasm.F32Abs, targetwasm.F64Abs))
	e.constant(ft, half)
	e.op(pick(ft, targetwasm.F32Ge, targetwasm.F64Ge), pick(ft, targetwasm.F32ConvertI32U, targetwasm.F64ConvertI32U))
	e.get(r)
	e.op(pick(ft, targetwasm.F32Copysign, targetwasm.F64Copysign), pick(ft, targetwasm.F32Add, targetwasm.F64Add))
	e.releaseLocal(ft, r)
	e.coerce(ft, t)
	return nil
}

// convertFormat pushes a, a float of the other format, converted to a
// bits-wide float. A NaN keeps its sign and payload, quietened, as x86 and
// arm64 have it, with integer code (wasmgen's convertFormat): Wasm's
// promote and demote may give another NaN. This is the target's choice; the
// IR leaves a NaN's payload to the target.
func (e *wasmEmitter) convertFormat(block, a int, bits uint8, t targetwasm.ValType) error {
	from := 96 - bits
	it := wasmIntType(from)
	abs, inf := uint64(0x7fffffff), uint64(0x7f800000)
	if from == 64 {
		abs, inf = 0x7fffffffffffffff, 0x7ff0000000000000
	}
	result := wasmIntType(bits)
	// select(nan, converted, isNaN): the NaN's sign, and its payload where
	// it lands, first.
	if bits == 32 {
		if err := e.push(block, a, targetwasm.I64); err != nil {
			return err
		}
		e.i64(32)
		e.op(targetwasm.I64ShrU, targetwasm.I32WrapI64)
		e.i32(0x80000000)
		e.op(targetwasm.I32And)
		if err := e.push(block, a, targetwasm.I64); err != nil {
			return err
		}
		e.i64(29)
		e.op(targetwasm.I64ShrU, targetwasm.I32WrapI64)
		e.i32(0x007fffff)
		e.op(targetwasm.I32And, targetwasm.I32Or)
		e.i32(0x7fc00000)
		e.op(targetwasm.I32Or)
	} else {
		if err := e.push(block, a, targetwasm.I32); err != nil {
			return err
		}
		e.i32(0x80000000)
		e.op(targetwasm.I32And, targetwasm.I64ExtendI32U)
		e.i64(32)
		e.op(targetwasm.I64Shl)
		if err := e.push(block, a, targetwasm.I32); err != nil {
			return err
		}
		e.i32(0x007fffff)
		e.op(targetwasm.I32And, targetwasm.I64ExtendI32U)
		e.i64(29)
		e.op(targetwasm.I64Shl, targetwasm.I64Or)
		e.i64(0x7ff8000000000000)
		e.op(targetwasm.I64Or)
	}
	// The converted value, as the result format's integer.
	ft := wasmFloatType(bits)
	if err := e.push(block, a, wasmFloatType(from)); err != nil {
		return err
	}
	e.op(pick(ft, targetwasm.F32DemoteF64, targetwasm.F64PromoteF32))
	e.coerce(ft, result)
	// a is a NaN when its magnitude's bits exceed the infinity's.
	if err := e.push(block, a, it); err != nil {
		return err
	}
	e.constant(it, abs)
	e.op(pick(it, targetwasm.I32And, targetwasm.I64And))
	e.constant(it, inf)
	e.op(pick(it, targetwasm.I32GtU, targetwasm.I64GtU), targetwasm.Select)
	e.coerce(result, t)
	return nil
}

func (e *wasmEmitter) emitIntToFloat(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	e.floats = true
	from := uint8(in.Imm)
	it := wasmIntType(from)
	ft := wasmFloatType(in.Bits)
	if err := e.push(block, in.A, it); err != nil {
		return err
	}
	signed := in.Arithmetic == ir.OpFFromSigned
	var o targetwasm.Opcode
	switch {
	case ft == targetwasm.F32 && it == targetwasm.I32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.F32ConvertI32S, false: targetwasm.F32ConvertI32U}[signed]
	case ft == targetwasm.F32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.F32ConvertI64S, false: targetwasm.F32ConvertI64U}[signed]
	case it == targetwasm.I32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.F64ConvertI32S, false: targetwasm.F64ConvertI32U}[signed]
	default:
		o = map[bool]targetwasm.Opcode{true: targetwasm.F64ConvertI64S, false: targetwasm.F64ConvertI64U}[signed]
	}
	e.op(o)
	e.coerce(ft, t)
	return nil
}

// emitFloatToInt is trunc_sat, which is ConversionSaturate exactly; it
// serves ConversionNative too.
func (e *wasmEmitter) emitFloatToInt(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	e.floats = true
	ft := wasmFloatType(uint8(in.Disp))
	it := wasmIntType(in.Bits)
	if err := e.push(block, in.A, ft); err != nil {
		return err
	}
	signed := in.Arithmetic == ir.OpFToSigned
	o := targetwasm.I32TruncSatF32S
	switch {
	case it == targetwasm.I32 && ft == targetwasm.F32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.I32TruncSatF32S, false: targetwasm.I32TruncSatF32U}[signed]
	case it == targetwasm.I32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.I32TruncSatF64S, false: targetwasm.I32TruncSatF64U}[signed]
	case ft == targetwasm.F32:
		o = map[bool]targetwasm.Opcode{true: targetwasm.I64TruncSatF32S, false: targetwasm.I64TruncSatF32U}[signed]
	default:
		o = map[bool]targetwasm.Opcode{true: targetwasm.I64TruncSatF64S, false: targetwasm.I64TruncSatF64U}[signed]
	}
	e.op(o)
	e.coerce(it, t)
	return nil
}

// wasmFloatCompares are the ordered comparisons, f32 then f64.
var wasmFloatCompares = map[op.FloatCondition][2]targetwasm.Opcode{
	ir.FloatEqual:        {targetwasm.F32Eq, targetwasm.F64Eq},
	ir.FloatLess:         {targetwasm.F32Lt, targetwasm.F64Lt},
	ir.FloatLessEqual:    {targetwasm.F32Le, targetwasm.F64Le},
	ir.FloatGreater:      {targetwasm.F32Gt, targetwasm.F64Gt},
	ir.FloatGreaterEqual: {targetwasm.F32Ge, targetwasm.F64Ge},
}

// emitFloatCompare emits a comparison as Wasm's ordered ones combine into
// it: the conditions come in pairs, the odd one the negation of the even.
func (e *wasmEmitter) emitFloatCompare(block int, in *machine.SelectedInstruction, t targetwasm.ValType) error {
	e.floats = true
	ft := wasmFloatType(in.Bits)
	condition := ir.FloatCondition(in.Imm)
	leaf := func(c op.FloatCondition, x, y int) error {
		if err := e.push(block, x, ft); err != nil {
			return err
		}
		if err := e.push(block, y, ft); err != nil {
			return err
		}
		e.op(wasmOpFor(wasmFloatCompares[c], ft))
		return nil
	}
	a, b := in.A, in.B
	var err error
	switch condition &^ 1 {
	case ir.FloatEqual, ir.FloatLess, ir.FloatLessEqual, ir.FloatGreater, ir.FloatGreaterEqual:
		err = leaf(condition&^1, a, b)
	case ir.FloatOrdered:
		if err = leaf(ir.FloatEqual, a, a); err == nil {
			if err = leaf(ir.FloatEqual, b, b); err == nil {
				e.op(targetwasm.I32And)
			}
		}
	case ir.FloatOrderedNotEqual:
		if err = leaf(ir.FloatLess, a, b); err == nil {
			if err = leaf(ir.FloatGreater, a, b); err == nil {
				e.op(targetwasm.I32Or)
			}
		}
	default:
		return fmt.Errorf("wasm: float condition %d: %w", condition, ErrInvalidFunction)
	}
	if err != nil {
		return err
	}
	if condition&1 != 0 {
		e.op(targetwasm.I32Eqz)
	}
	e.coerce(targetwasm.I32, t)
	return nil
}
