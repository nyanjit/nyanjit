package wasm

import (
	"encoding/binary"
	"fmt"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// ByteAssembler encodes one function body. Its methods append one
// instruction each; relocated operands are padded 5-byte LEBs.
//
// The first invalid call records an error, and the assembler ignores every
// later call: Bytes and Relocations then return nil (doc.go, "Errors").
type ByteAssembler struct {
	code        []byte
	relocations []machine.Relocation
	err         error

	// declared is set once the locals are in code, by Locals or, as an
	// empty list, by the first instruction.
	declared bool
	// frames are the open blocks, innermost last: whether each is an if
	// still without its else.
	frames []bool
	// closed is set by the end of the function's own body.
	closed bool
}

// NewByteAssembler returns an assembler for one function body.
func NewByteAssembler() *ByteAssembler { return &ByteAssembler{} }

// fail records the first error.
func (a *ByteAssembler) fail(format string, args ...any) {
	if a.err == nil {
		a.err = fmt.Errorf("wasm: "+format+": %w", append(args, machine.ErrInvalidInstruction)...)
	}
}

// ready reports whether an instruction may follow, declaring the empty list
// of locals when Locals was not called.
func (a *ByteAssembler) ready() bool {
	if a.err != nil {
		return false
	}
	if a.closed {
		a.fail("instruction after the function's end")
		return false
	}
	if !a.declared {
		a.code = append(a.code, 0)
		a.declared = true
	}
	return true
}

// begin checks that op takes the immediates of kind and appends its opcode.
func (a *ByteAssembler) begin(op Opcode, kinds ...immKind) *opcodeInfo {
	if !a.ready() {
		return nil
	}
	info := lookup(op)
	if info == nil {
		a.fail("%s is no instruction", op.String())
		return nil
	}
	for _, kind := range kinds {
		if info.kind == kind {
			a.code = appendOpcode(a.code, op)
			return info
		}
	}
	a.fail("%s takes other immediates", info.name)
	return nil
}

// Locals declares the function's locals; it comes before any instruction.
func (a *ByteAssembler) Locals(locals []Local) {
	if a.err != nil {
		return
	}
	if a.declared {
		a.fail("locals after the first instruction")
		return
	}
	var total uint64
	for _, l := range locals {
		if !l.Type.valid() {
			a.fail("local of invalid type %s", l.Type.String())
			return
		}
		total += uint64(l.Count)
	}
	if total > 0xffffffff {
		a.fail("%d locals", total)
		return
	}
	a.code = appendULEB(a.code, uint64(len(locals)))
	for _, l := range locals {
		a.code = append(appendULEB(a.code, uint64(l.Count)), byte(l.Type))
	}
	a.declared = true
}

// Op appends an instruction with no immediate. An End closes the innermost
// block, or with none open the function's body, after which nothing may
// follow; an Else must be in an if.
func (a *ByteAssembler) Op(op Opcode) {
	if a.err != nil {
		return
	}
	switch op {
	case End:
		if a.begin(op, immNone) == nil {
			return
		}
		if n := len(a.frames); n != 0 {
			a.frames = a.frames[:n-1]
		} else {
			a.closed = true
		}
		return
	case Else:
		if n := len(a.frames); !a.closed && (n == 0 || !a.frames[n-1]) {
			a.fail("else outside an if")
			return
		}
		if a.begin(op, immNone) != nil {
			a.frames[len(a.frames)-1] = false
		}
		return
	}
	a.begin(op, immNone)
}

// Index appends an instruction with one index: local.get/set/tee,
// global.get/set, br, br_if, call, ref.func, the table and data
// instructions with one index, and memory.size/grow/fill (memory index).
func (a *ByteAssembler) Index(op Opcode, index uint32) {
	if (op == Br || op == BrIf) && a.err == nil && !a.closed && uint64(index) > uint64(len(a.frames)) {
		a.fail("%s %d with %d blocks open", op.String(), index, len(a.frames))
		return
	}
	if a.begin(op, immIndex) != nil {
		a.code = appendULEB(a.code, uint64(index))
	}
}

// Indices appends one with two: call_indirect (type, table), table.copy,
// table.init, memory.copy and memory.init. They are in the binary format's
// order: call_indirect and return_call_indirect take the type and the
// table, table.init the element segment and the table, memory.init the data
// segment and the memory, and table.copy and memory.copy the destination
// and the source.
func (a *ByteAssembler) Indices(op Opcode, first, second uint32) {
	if a.begin(op, immIndices) != nil {
		a.code = appendULEB(appendULEB(a.code, uint64(first)), uint64(second))
	}
}

// Block appends a block, loop or if, which a later End closes. A Type
// names a function type canonically (doc.go) and is relocated to its index.
func (a *ByteAssembler) Block(op Opcode, t BlockType) {
	if a.err != nil {
		return
	}
	switch {
	case t.Type != "":
		if _, ok := parseTypeName(t.Type); !ok || t.Value != 0 {
			a.fail("block type %q, %s", t.Type, t.Value.String())
			return
		}
	case t.Value != 0 && !t.Value.valid():
		a.fail("block of invalid type %s", t.Value.String())
		return
	}
	if a.begin(op, immBlock) == nil {
		return
	}
	switch {
	case t.Type != "":
		a.relocations = append(a.relocations, machine.Relocation{Symbol: t.Type, Offset: len(a.code), Encoding: machine.RelocWasmTypeIndex})
		a.code = appendPadded(a.code)
	case t.Value == 0:
		a.code = append(a.code, blockEmpty)
	default:
		a.code = append(a.code, byte(t.Value))
	}
	a.frames = append(a.frames, op == If)
}

// BrTable appends a br_table to targets, or otherwise for an index beyond
// them. Each is a depth, at most the number of blocks open.
func (a *ByteAssembler) BrTable(targets []uint32, otherwise uint32) {
	if a.err == nil && !a.closed {
		deepest := otherwise
		for _, t := range targets {
			deepest = max(deepest, t)
		}
		if uint64(deepest) > uint64(len(a.frames)) {
			a.fail("br_table to %d with %d blocks open", deepest, len(a.frames))
			return
		}
	}
	if a.begin(BrTable, immBrTable) == nil {
		return
	}
	a.code = appendULEB(a.code, uint64(len(targets)))
	for _, t := range targets {
		a.code = appendULEB(a.code, uint64(t))
	}
	a.code = appendULEB(a.code, uint64(otherwise))
}

// RefNull appends a ref.null of FuncRef or ExternRef.
func (a *ByteAssembler) RefNull(t ValType) {
	if a.err == nil && t != FuncRef && t != ExternRef {
		a.fail("ref.null %s", t.String())
		return
	}
	if a.begin(RefNull, immRefNull) != nil {
		a.code = append(a.code, byte(t))
	}
}

// SelectTyped appends a select with its result type t.
func (a *ByteAssembler) SelectTyped(t ValType) {
	if a.err == nil && !t.valid() {
		a.fail("select of invalid type %s", t.String())
		return
	}
	if a.begin(SelectTyped, immSelect) != nil {
		a.code = append(a.code, 1, byte(t))
	}
}

// Memory appends a load or store; align is log2 of the alignment, and the
// offset is 64 bits wide for memory64. The alignment may not exceed the
// access's natural one.
func (a *ByteAssembler) Memory(op Opcode, align uint32, offset uint64) {
	info := a.begin(op, immMemory)
	if info == nil {
		return
	}
	if align > uint32(info.natural) {
		a.fail("%s with an alignment of 2**%d", info.name, align)
		return
	}
	a.code = appendULEB(appendULEB(a.code, uint64(align)), offset)
}

// MemoryLane appends a v128 lane load or store, Lane an extract or replace.
func (a *ByteAssembler) MemoryLane(op Opcode, align uint32, offset uint64, lane uint8) {
	info := a.begin(op, immMemoryLane)
	if info == nil {
		return
	}
	if align > uint32(info.natural) || lane >= info.lanes {
		a.fail("%s with an alignment of 2**%d and lane %d", info.name, align, lane)
		return
	}
	a.code = append(appendULEB(appendULEB(a.code, uint64(align)), offset), lane)
}

// Lane appends a lane extract or replace.
func (a *ByteAssembler) Lane(op Opcode, lane uint8) {
	info := a.begin(op, immLane)
	if info == nil {
		return
	}
	if lane >= info.lanes {
		a.fail("%s of lane %d", info.name, lane)
		return
	}
	a.code = append(a.code, lane)
}

// I32Const appends an i32.const of v, a LEB128 s32.
func (a *ByteAssembler) I32Const(v int32) {
	if a.begin(I32Const, immConst) != nil {
		a.code = appendSLEB(a.code, int64(v))
	}
}

// I64Const appends an i64.const of v, a LEB128 s64.
func (a *ByteAssembler) I64Const(v int64) {
	if a.begin(I64Const, immConst) != nil {
		a.code = appendSLEB(a.code, v)
	}
}

// F32Const appends an f32.const of an IEEE binary32 bit pattern.
func (a *ByteAssembler) F32Const(bits uint32) {
	if a.begin(F32Const, immConst) != nil {
		a.code = binary.LittleEndian.AppendUint32(a.code, bits)
	}
}

// F64Const appends an f64.const of an IEEE binary64 bit pattern.
func (a *ByteAssembler) F64Const(bits uint64) {
	if a.begin(F64Const, immConst) != nil {
		a.code = binary.LittleEndian.AppendUint64(a.code, bits)
	}
}

// V128Const appends a v128.const of bytes, in memory order.
func (a *ByteAssembler) V128Const(bytes [16]byte) {
	if a.begin(V128Const, immConst) != nil {
		a.code = append(a.code, bytes[:]...)
	}
}

// Shuffle appends an i8x16.shuffle; each lane is below 32.
func (a *ByteAssembler) Shuffle(lanes [16]byte) {
	if a.err == nil {
		for _, l := range lanes {
			if l >= 32 {
				a.fail("i8x16.shuffle of lane %d", l)
				return
			}
		}
	}
	if a.begin(I8x16Shuffle, immShuffle) != nil {
		a.code = append(a.code, lanes[:]...)
	}
}

// symbolForm reports whether op takes a relocated operand of encoding.
func symbolForm(op Opcode, encoding machine.RelocationEncoding) bool {
	switch encoding {
	case machine.RelocWasmFunctionIndex:
		return op == Call || op == ReturnCall
	case machine.RelocWasmTypeIndex:
		return op == CallIndirect || op == ReturnCallIndirect
	case machine.RelocWasmGlobalIndex:
		return op == GlobalGet || op == GlobalSet
	case machine.RelocWasmTableIndex, machine.RelocWasmMemoryAddress:
		return op == I32Const
	}
	return false
}

// Symbol appends op with a relocated operand: a call or return_call
// (function index), call_indirect through table 0 (type index of the named
// signature), global.get/set, or i32.const (table index or data address).
// The structure (the depths of br targets) is the caller's to track.
func (a *ByteAssembler) Symbol(op Opcode, encoding machine.RelocationEncoding, symbol string) {
	if a.err != nil {
		return
	}
	if !symbolForm(op, encoding) || symbol == "" {
		a.fail("%s of %q with relocation %d", op.String(), symbol, encoding)
		return
	}
	if encoding == machine.RelocWasmTypeIndex {
		if _, ok := parseTypeName(symbol); !ok {
			a.fail("%s of type %q", op.String(), symbol)
			return
		}
	}
	if a.begin(op, immIndex, immIndices, immConst) == nil {
		return
	}
	a.relocations = append(a.relocations, machine.Relocation{Symbol: symbol, Offset: len(a.code), Encoding: encoding})
	a.code = appendPadded(a.code)
	if encoding == machine.RelocWasmTypeIndex {
		a.code = append(a.code, 0) // table 0
	}
}

// Bytes returns the locals and body, without the size: valid until the
// next call, or nil after an error.
func (a *ByteAssembler) Bytes() []byte {
	if a.err != nil {
		return nil
	}
	if !a.declared {
		a.code = append(a.code, 0)
		a.declared = true
	}
	return a.code
}

// Err returns the error of the first invalid call, or nil.
func (a *ByteAssembler) Err() error { return a.err }

// Relocations returns the relocated operands, at offsets into Bytes, or nil
// after an error.
func (a *ByteAssembler) Relocations() []machine.Relocation {
	if a.err != nil {
		return nil
	}
	return a.relocations
}
