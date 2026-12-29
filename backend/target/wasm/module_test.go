package wasm

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

var (
	w32 = abi.Word{Bits: 32}
	w64 = abi.Word{Bits: 64}
)

func sig(params []abi.Word, results ...abi.Word) abi.Signature {
	return abi.Signature{Params: params, Results: results}
}

// add assembles a function with build, which appends the body without its
// final end, and adds it to m.
func add(t *testing.T, m *Module, name string, s abi.Signature, locals []Local, build func(a *ByteAssembler)) uint32 {
	t.Helper()
	a := NewByteAssembler()
	a.Locals(locals)
	build(a)
	a.Op(End)
	if a.err != nil {
		t.Fatalf("%s: %v", name, a.err)
	}
	index, err := m.Add(Function{Name: name, Signature: s, Code: a.Bytes(), Relocations: a.Relocations()})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return index
}

func i64(v string) nodeArg { return nodeArg{Type: "i64", Value: v} }
func i32(v string) nodeArg { return nodeArg{Type: "i32", Value: v} }

// buildModule is the module of TestModuleUnderNode.
func buildModule(t *testing.T) *Module {
	m := &Module{Pages: 1, ReservedAt: 1024, ReservedBytes: 4096 + 7}

	// Integer arithmetic: a*b + c, and an i32 difference.
	add(t, m, "mad", sig([]abi.Word{w64, w64, w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Index(LocalGet, 1)
		a.Op(I64Mul)
		a.Index(LocalGet, 2)
		a.Op(I64Add)
	})
	add(t, m, "sub32", sig([]abi.Word{w32, w32}, w32), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Index(LocalGet, 1)
		a.Op(I32Sub)
	})

	// A loop with br_if: the sum of 1..n.
	add(t, m, "sum", sig([]abi.Word{w64}, w64), []Local{{Count: 1, Type: I64}}, func(a *ByteAssembler) {
		a.Block(Block, BlockType{})
		a.Block(Loop, BlockType{})
		a.Index(LocalGet, 0)
		a.Op(I64Eqz)
		a.Index(BrIf, 1)
		a.Index(LocalGet, 1)
		a.Index(LocalGet, 0)
		a.Op(I64Add)
		a.Index(LocalSet, 1)
		a.Index(LocalGet, 0)
		a.I64Const(1)
		a.Op(I64Sub)
		a.Index(LocalSet, 0)
		a.Index(Br, 0)
		a.Op(End)
		a.Op(End)
		a.Index(LocalGet, 1)
	})

	// br_table: 10, 20 or 30 for 0, 1 or 2, else 99.
	add(t, m, "switch", sig([]abi.Word{w32}, w32), nil, func(a *ByteAssembler) {
		a.Block(Block, BlockType{})
		a.Block(Block, BlockType{})
		a.Block(Block, BlockType{})
		a.Block(Block, BlockType{})
		a.Index(LocalGet, 0)
		a.BrTable([]uint32{0, 1, 2}, 3)
		a.Op(End)
		a.I32Const(10)
		a.Op(Return)
		a.Op(End)
		a.I32Const(20)
		a.Op(Return)
		a.Op(End)
		a.I32Const(30)
		a.Op(Return)
		a.Op(End)
		a.I32Const(99)
	})

	// A call between two functions, and a call_indirect through a table
	// index.
	add(t, m, "twice", sig([]abi.Word{w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.I64Const(2)
		a.Op(I64Mul)
	})
	add(t, m, "twicePlusOne", sig([]abi.Word{w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "twice")
		a.I64Const(1)
		a.Op(I64Add)
	})
	add(t, m, "indirect", sig([]abi.Word{w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Symbol(I32Const, machine.RelocWasmTableIndex, "twicePlusOne")
		a.Symbol(CallIndirect, machine.RelocWasmTypeIndex, "type:i64->i64")
	})
	add(t, m, "tableIndex", sig(nil, w32), nil, func(a *ByteAssembler) {
		a.Symbol(I32Const, machine.RelocWasmTableIndex, "twicePlusOne")
	})

	// Memory: store v at addr, then read its second byte and the word.
	add(t, m, "loadStore", sig([]abi.Word{w32, w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Index(LocalGet, 1)
		a.Memory(I64Store, 3, 0)
		a.Index(LocalGet, 0)
		a.Memory(I64Load8U, 0, 1)
		a.Index(LocalGet, 0)
		a.Memory(I64Load, 0, 0)
		a.Op(I64Add)
	})

	// The shadow stack: a 16-byte frame holds x, read back plus the frame's
	// address, 16 below the stack's top.
	add(t, m, "stack", sig([]abi.Word{w64}, w64), []Local{{Count: 1, Type: I32}}, func(a *ByteAssembler) {
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
		a.I32Const(16)
		a.Op(I32Sub)
		a.Index(LocalTee, 1)
		a.Symbol(GlobalSet, machine.RelocWasmGlobalIndex, stackPointer)
		a.Index(LocalGet, 1)
		a.Index(LocalGet, 0)
		a.Memory(I64Store, 3, 8)
		a.Index(LocalGet, 1)
		a.Memory(I64Load, 3, 8)
		a.Index(LocalGet, 1)
		a.I32Const(16)
		a.Op(I32Add)
		a.Symbol(GlobalSet, machine.RelocWasmGlobalIndex, stackPointer)
		a.Index(LocalGet, 1)
		a.Op(I64ExtendI32U)
		a.Op(I64Add)
	})
	add(t, m, "stackTop", sig(nil, w32), nil, func(a *ByteAssembler) {
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
	})

	// Multi-value results, returned and through a block of a type index.
	add(t, m, "pair", sig([]abi.Word{w64}, w64, w32), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.I64Const(1)
		a.Op(I64Add)
		a.Index(LocalGet, 0)
		a.Op(I32WrapI64)
	})
	add(t, m, "usePair", sig([]abi.Word{w64}, w64), nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Block(Block, BlockType{Type: "type:i64->i64,i32"})
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "pair")
		a.Op(End)
		a.Op(I64ExtendI32U)
		a.Op(I64Add)
	})

	// SIMD: lane 2 of (1, 2, 3, 4) + (10, 20, 30, 40) as i32x4.
	add(t, m, "simd", sig(nil, w32), nil, func(a *ByteAssembler) {
		var x, y [16]byte
		for i := range 4 {
			binary.LittleEndian.PutUint32(x[4*i:], uint32(i+1))
			binary.LittleEndian.PutUint32(y[4*i:], uint32(10*(i+1)))
		}
		a.V128Const(x)
		a.V128Const(y)
		a.Op(I32x4Add)
		a.Lane(I32x4ExtractLane, 2)
	})
	return m
}

// TestModuleUnderNode builds a module by hand and runs its functions under
// node.
func TestModuleUnderNode(t *testing.T) {
	code, err := buildModule(t).Encode()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		c    nodeCase
		want string
	}{
		{nodeCase{Func: "mad", Args: []nodeArg{i64("6"), i64("7"), i64("-50")}}, "-8"},
		{nodeCase{Func: "mad", Args: []nodeArg{i64("4294967296"), i64("4294967296"), i64("1")}}, "1"},
		{nodeCase{Func: "sub32", Args: []nodeArg{i32("3"), i32("5")}}, "-2"},
		{nodeCase{Func: "sum", Args: []nodeArg{i64("100")}}, "5050"},
		{nodeCase{Func: "sum", Args: []nodeArg{i64("0")}}, "0"},
		{nodeCase{Func: "switch", Args: []nodeArg{i32("0")}}, "10"},
		{nodeCase{Func: "switch", Args: []nodeArg{i32("1")}}, "20"},
		{nodeCase{Func: "switch", Args: []nodeArg{i32("2")}}, "30"},
		{nodeCase{Func: "switch", Args: []nodeArg{i32("3")}}, "99"},
		{nodeCase{Func: "switch", Args: []nodeArg{i32("-1")}}, "99"},
		{nodeCase{Func: "twicePlusOne", Args: []nodeArg{i64("20")}}, "41"},
		{nodeCase{Func: "indirect", Args: []nodeArg{i64("5")}}, "11"},
		{nodeCase{Func: "tableIndex"}, "1"},
		{nodeCase{Func: "loadStore", Args: []nodeArg{i32("64"), i64("1027")}, Reads: []nodeSpan{{At: 64, Len: 8}}}, "1031"},
		{nodeCase{Func: "stack", Args: []nodeArg{i64("7")}}, "5111"}, // 7 + 5120 - 16
		{nodeCase{Func: "stackTop"}, "5120"},
		{nodeCase{Func: "pair", Args: []nodeArg{i64("41")}}, "42,41"},
		{nodeCase{Func: "usePair", Args: []nodeArg{i64("41")}}, "83"},
		{nodeCase{Func: "simd"}, "33"},
	}
	var nodeCases []nodeCase
	for _, c := range cases {
		nodeCases = append(nodeCases, c.c)
	}
	valid, errs, replies := nodeRun(t, [][]byte{code}, nodeCases)
	if !valid[0] {
		t.Fatalf("the module does not validate: %s", errs[0])
	}
	for i, c := range cases {
		r := replies[i]
		if r.Error != "" || strings.Join(r.Results, ",") != c.want {
			t.Errorf("%s%v: %+v, want %s", c.c.Func, c.c.Args, r, c.want)
		}
	}
	if r := replies[13]; len(r.Reads) != 1 || binary.LittleEndian.Uint64(r.Reads[0]) != 1027 {
		t.Errorf("memory reads %v", r.Reads)
	}
}

// TestModuleText checks that a text assembler gives the same bytes as a
// byte assembler for a module's function, so a listing is of the code.
func TestModuleText(t *testing.T) {
	build := func(a assembler) {
		a.Locals([]Local{{Count: 1, Type: I32}})
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
		a.Index(LocalSet, 0)
		a.Block(Block, BlockType{Type: "type:->i64"})
		a.I64Const(3)
		a.Op(End)
		a.Op(End)
	}
	b, text := NewByteAssembler(), NewTextAssembler()
	build(b)
	build(text)
	if string(b.Bytes()) != string(text.Bytes()) || len(text.Relocations()) != 2 {
		t.Fatalf("text assembler gave % x, %v", text.Bytes(), text.Relocations())
	}
}

func TestModuleErrors(t *testing.T) {
	body := func(build func(a *ByteAssembler)) Function {
		a := NewByteAssembler()
		build(a)
		a.Op(End)
		return Function{Name: "f", Signature: sig(nil), Code: a.Bytes(), Relocations: a.Relocations()}
	}
	call := func(name string) func(a *ByteAssembler) {
		return func(a *ByteAssembler) { a.Symbol(Call, machine.RelocWasmFunctionIndex, name) }
	}
	for name, c := range map[string]struct {
		module   Module
		function Function
		sentinel error
	}{
		"unknown call": {function: body(call("g")), sentinel: machine.ErrUnboundSymbol},
		"unknown table index": {function: body(func(a *ByteAssembler) {
			a.Symbol(I32Const, machine.RelocWasmTableIndex, "g")
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"unknown global": {function: body(func(a *ByteAssembler) {
			a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, "__heap_base")
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"data address": {module: Module{Pages: 1, ReservedBytes: 1024}, function: body(func(a *ByteAssembler) {
			a.Symbol(I32Const, machine.RelocWasmMemoryAddress, "table")
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"no reserved area": {module: Module{Pages: 1}, function: body(func(a *ByteAssembler) {
			a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"reserved area beyond memory": {module: Module{Pages: 1, ReservedAt: 65000, ReservedBytes: 1024}, function: body(func(a *ByteAssembler) {
			a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"reserved area below 16 bytes": {module: Module{Pages: 1, ReservedAt: 17, ReservedBytes: 14}, function: body(func(a *ByteAssembler) {
			a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
			a.Op(Drop)
		}), sentinel: backend.ErrInvalidFunction},
		"too many pages": {module: Module{Pages: 65537}, function: body(func(*ByteAssembler) {}), sentinel: backend.ErrInvalidFunction},
	} {
		m := c.module
		if _, err := m.Add(c.function); err != nil {
			t.Errorf("%s: Add: %v", name, err)
			continue
		}
		if _, err := m.Encode(); !errors.Is(err, c.sentinel) {
			t.Errorf("%s: Encode: %v, want %v", name, err, c.sentinel)
		}
	}

	good := body(call("f"))
	for name, f := range map[string]Function{
		"no name":         {Signature: good.Signature, Code: good.Code},
		"memory's name":   {Name: "memory", Code: good.Code},
		"invalid UTF-8":   {Name: "\xff", Code: good.Code},
		"no code":         {Name: "g"},
		"no end":          {Name: "g", Code: []byte{0, byte(Nop)}},
		"bad locals":      {Name: "g", Code: []byte{1, 1, 0x40, byte(End)}},
		"bad signature":   {Name: "g", Signature: sig([]abi.Word{{Kind: abi.WordFloat, Bits: 16}}), Code: good.Code},
		"duplicate":       {Name: "f", Code: good.Code},
		"wrong offset":    {Name: "g", Code: good.Code, Relocations: []machine.Relocation{{Symbol: "f", Offset: 1, Encoding: machine.RelocWasmFunctionIndex}}},
		"wrong encoding":  {Name: "g", Code: good.Code, Relocations: []machine.Relocation{{Symbol: "f", Offset: 2, Encoding: machine.RelocWasmGlobalIndex}}},
		"native encoding": {Name: "g", Code: good.Code, Relocations: []machine.Relocation{{Symbol: "f", Offset: 2, Encoding: machine.RelocAMD64PCRel32}}},
		"overlapping": {Name: "g", Code: good.Code, Relocations: []machine.Relocation{
			{Symbol: "f", Offset: 2, Encoding: machine.RelocWasmFunctionIndex}, {Symbol: "f", Offset: 2, Encoding: machine.RelocWasmFunctionIndex}}},
		"no symbol": {Name: "g", Code: good.Code, Relocations: []machine.Relocation{{Offset: 2, Encoding: machine.RelocWasmFunctionIndex}}},
	} {
		var m Module
		if _, err := m.Add(good); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Add(f); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s: Add: %v", name, err)
		}
	}

	// A self-contained module: Encode works, and an added function's index
	// is its position.
	var m Module
	if i, err := m.Add(good); err != nil || i != 0 {
		t.Fatal(i, err)
	}
	g := good
	g.Name = "g"
	if i, err := m.Add(g); err != nil || i != 1 {
		t.Fatal(i, err)
	}
	if _, err := m.Encode(); err != nil {
		t.Fatal(err)
	}
	// A declared function is still no function of the module for Encode.
	if err := m.declare("h", sig(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(body(call("h"))); err == nil {
		t.Fatal("Add took a second f")
	}
	h := body(call("h"))
	h.Name = "callsH"
	if _, err := m.Add(h); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Encode(); !errors.Is(err, machine.ErrUnboundSymbol) {
		t.Fatalf("Encode with a declared call: %v", err)
	}
	if err := m.declare("g", sig(nil)); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Fatalf("declare of a defined function: %v", err)
	}
}

// relaxedSigs are relaxed SIMD's operand counts, all of v128 to v128, from
// the Wasm 3.0 draft.
var relaxedSigs = map[Opcode]int{
	I8x16RelaxedSwizzle: 2, I32x4RelaxedTruncF32x4S: 1, I32x4RelaxedTruncF32x4U: 1, I32x4RelaxedTruncF64x2SZero: 1,
	I32x4RelaxedTruncF64x2UZero: 1, F32x4RelaxedMadd: 3, F32x4RelaxedNmadd: 3, F64x2RelaxedMadd: 3, F64x2RelaxedNmadd: 3,
	I8x16RelaxedLaneselect: 3, I16x8RelaxedLaneselect: 3, I32x4RelaxedLaneselect: 3, I64x2RelaxedLaneselect: 3,
	F32x4RelaxedMin: 2, F32x4RelaxedMax: 2, F64x2RelaxedMin: 2, F64x2RelaxedMax: 2, I16x8RelaxedQ15mulrS: 2,
	I16x8RelaxedDotI8x16I7x16S: 2, I32x4RelaxedDotI8x16I7x16AddS: 3,
}

// pushZero appends a zero of type t.
func pushZero(a *ByteAssembler, t string) {
	switch t {
	case "i32":
		a.I32Const(0)
	case "i64":
		a.I64Const(0)
	case "f32":
		a.F32Const(0)
	case "f64":
		a.F64Const(0)
	case "v128":
		a.V128Const([16]byte{})
	}
}

// TestOpcodesValidate checks every instruction of a fixed type against
// node's validator: each in a function that pushes zeros of its operand
// types, which must validate, and of another first operand type, which must
// not. So node agrees on every such opcode's operands and immediates.
func TestOpcodesValidate(t *testing.T) {
	one, fc, fd := nyanheftSigs()
	sigs := map[Opcode]nyanheftSig{}
	for prefix, table := range map[Opcode]map[int]nyanheftSig{0: one, 0xfc: fc, 0xfd: fd} {
		for sub, s := range table {
			sigs[prefix<<24|Opcode(sub)] = s
		}
	}
	for op, n := range relaxedSigs {
		sigs[op] = nyanheftSig{natural: -1, in: strings.TrimSuffix(strings.Repeat("v128,", n), ","), result: "v128"}
	}
	var modules [][]byte
	var names []string
	for i := range opcodeTable {
		info := &opcodeTable[i]
		s, ok := sigs[info.op]
		if !ok {
			continue
		}
		for _, wrong := range []bool{false, true} {
			a := NewByteAssembler()
			for j, in := range strings.Split(s.in, ",") {
				if wrong && j == 0 {
					in = map[string]string{"i32": "i64", "i64": "i32", "f32": "i32", "f64": "i32", "v128": "i32"}[in]
				}
				pushZero(a, in)
			}
			switch info.kind {
			case immMemory:
				a.Memory(info.op, uint32(info.natural), 0)
			case immMemoryLane:
				a.MemoryLane(info.op, uint32(info.natural), 0, info.lanes-1)
			case immLane:
				a.Lane(info.op, info.lanes-1)
			case immNone:
				a.Op(info.op)
			default:
				t.Fatalf("%s: kind %d", info.name, info.kind)
			}
			if s.result != "" {
				a.Op(Drop)
			}
			a.Op(End)
			var m Module
			if _, err := m.Add(Function{Name: "f", Code: a.Bytes(), Relocations: a.Relocations()}); err != nil {
				t.Fatalf("%s: %v", info.name, err)
			}
			code, err := m.Encode()
			if err != nil {
				t.Fatal(err)
			}
			modules = append(modules, code)
			names = append(names, info.name)
		}
	}
	if len(modules) < 2*400 {
		t.Fatalf("%d modules", len(modules))
	}
	valid, errs, _ := nodeRun(t, modules, nil)
	for i, ok := range valid {
		if wrong := i%2 == 1; ok == wrong {
			t.Errorf("%s (ill-typed %v): valid %v: %s", names[i], wrong, ok, errs[i])
		}
	}
}
