package compile

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
)

// The WebAssembly emitter writes a function body as a list of wasmInsn and
// renders it through backend/target/wasm's assemblers once it knows every
// local: an instruction names a local by its id, and rendering numbers the
// declared locals by type, as the body's local declarations group them.

// wasmInsnKind says which assembler method renders a wasmInsn.
type wasmInsnKind uint8

const (
	wasmPlain   wasmInsnKind = iota // Op
	wasmLocal                       // Index with a local id in value
	wasmIndex                       // Index with value: br, br_if
	wasmBlock                       // Block, Loop or If with an empty type
	wasmTable                       // BrTable: table, and the default in value
	wasmMemory                      // Memory: align, and the offset in value
	wasmI32                         // I32Const
	wasmI64                         // I64Const
	wasmF32                         // F32Const
	wasmF64                         // F64Const
	wasmSymbol                      // Symbol: encoding and symbol
	wasmLane                        // Lane: the lane in value
	wasmV128                        // V128Const: the bytes in data
	wasmShuffle                     // Shuffle: the lanes in data
)

// wasmInsn is one Wasm instruction of a body being emitted.
type wasmInsn struct {
	table    []uint32
	data     *[16]byte
	symbol   string
	value    uint64
	op       targetwasm.Opcode
	align    uint32
	encoding machine.RelocationEncoding
	kind     wasmInsnKind
	// For RegStackify (wasm_stackify.go): a local.set of a value's own
	// definition is a candidate; a local.get of such a value names the
	// set it reads, by 1 + its index (0 for none). A call's pops and
	// pushes are its operands, the target included, and its results.
	candidate    bool
	def          int32
	pops, pushes uint16
}

// wasmAssembler is what ByteAssembler and TextAssembler both have of the
// methods the emitter renders through.
type wasmAssembler interface {
	Locals([]targetwasm.Local)
	Op(targetwasm.Opcode)
	Index(targetwasm.Opcode, uint32)
	Block(targetwasm.Opcode, targetwasm.BlockType)
	BrTable([]uint32, uint32)
	Memory(targetwasm.Opcode, uint32, uint64)
	I32Const(int32)
	I64Const(int64)
	F32Const(uint32)
	F64Const(uint64)
	Symbol(targetwasm.Opcode, machine.RelocationEncoding, string)
	Lane(targetwasm.Opcode, uint8)
	V128Const([16]byte)
	Shuffle([16]byte)
	Bytes() []byte
	Relocations() []machine.Relocation
}

// wasmTypeOrder is the order in which a body declares its locals.
var wasmTypeOrder = [...]targetwasm.ValType{targetwasm.I32, targetwasm.I64, targetwasm.F32, targetwasm.F64, targetwasm.V128}

// wasmBody is a lowered body: the parameters' types, the declared locals'
// types by id (after the parameters) and the instructions, without the
// final end.
type wasmBody struct {
	params []targetwasm.ValType
	locals []targetwasm.ValType
	code   []wasmInsn
}

// render renders b through a, ending it with the body's end.
func (b *wasmBody) render(a wasmAssembler) {
	// Declared locals are numbered after the parameters, grouped by type.
	index := make([]uint32, len(b.locals))
	var runs []targetwasm.Local
	next := uint32(len(b.params))
	for _, t := range wasmTypeOrder {
		count := uint32(0)
		for id, lt := range b.locals {
			if lt == t {
				index[id] = next + count
				count++
			}
		}
		if count != 0 {
			runs = append(runs, targetwasm.Local{Count: count, Type: t})
			next += count
		}
	}
	a.Locals(runs)
	params := uint64(len(b.params))
	for _, ins := range b.code {
		switch ins.kind {
		case wasmPlain:
			a.Op(ins.op)
		case wasmLocal:
			local := uint32(ins.value)
			if ins.value >= params {
				local = index[ins.value-params]
			}
			a.Index(ins.op, local)
		case wasmIndex:
			a.Index(ins.op, uint32(ins.value))
		case wasmBlock:
			a.Block(ins.op, targetwasm.BlockType{})
		case wasmTable:
			a.BrTable(ins.table, uint32(ins.value))
		case wasmMemory:
			a.Memory(ins.op, ins.align, ins.value)
		case wasmI32:
			a.I32Const(int32(uint32(ins.value)))
		case wasmI64:
			a.I64Const(int64(ins.value))
		case wasmF32:
			a.F32Const(uint32(ins.value))
		case wasmF64:
			a.F64Const(ins.value)
		case wasmSymbol:
			a.Symbol(ins.op, ins.encoding, ins.symbol)
		case wasmLane:
			a.Lane(ins.op, uint8(ins.value))
		case wasmV128:
			a.V128Const(*ins.data)
		case wasmShuffle:
			a.Shuffle(*ins.data)
		}
	}
	a.Op(targetwasm.End)
}
