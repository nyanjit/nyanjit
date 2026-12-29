package wasm

import (
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

func TestLEB(t *testing.T) {
	for _, c := range []struct {
		v    uint64
		want string
	}{
		{0, "00"}, {1, "01"}, {127, "7f"}, {128, "8001"}, {16383, "ff7f"}, {16384, "808001"},
		{math.MaxUint32, "ffffffff0f"}, {math.MaxUint64, "ffffffffffffffffff01"},
	} {
		if got := hex.EncodeToString(appendULEB(nil, c.v)); got != c.want {
			t.Errorf("ULEB %d = %s, want %s", c.v, got, c.want)
		}
		if c.v <= math.MaxUint32 {
			if v, at, ok := readULEB(appendULEB(nil, c.v), 0); !ok || uint64(v) != c.v || at != len(c.want)/2 {
				t.Errorf("readULEB %d: %d, %d, %v", c.v, v, at, ok)
			}
		}
	}
	for _, c := range []struct {
		v    int64
		want string
	}{
		{0, "00"}, {63, "3f"}, {64, "c000"}, {-1, "7f"}, {-64, "40"}, {-65, "bf7f"}, {8191, "ff3f"}, {8192, "80c000"},
		{math.MaxInt32, "ffffffff07"}, {math.MinInt32, "8080808078"},
		{math.MaxInt64, "ffffffffffffffffff00"}, {math.MinInt64, "8080808080808080807f"},
	} {
		if got := hex.EncodeToString(appendSLEB(nil, c.v)); got != c.want {
			t.Errorf("SLEB %d = %s, want %s", c.v, got, c.want)
		}
	}
	if _, _, ok := readULEB([]byte{0xff, 0xff, 0xff, 0xff, 0x1f}, 0); ok {
		t.Error("readULEB took a value beyond 32 bits")
	}
	if _, _, ok := readULEB([]byte{0x80, 0x80}, 0); ok {
		t.Error("readULEB took a truncated value")
	}

	field := make([]byte, paddedSize)
	for _, c := range []struct {
		v    uint32
		want string
	}{{0, "8080808000"}, {1, "8180808000"}, {0x12345678, "f8acd19101"}, {math.MaxUint32, "ffffffff0f"}} {
		putPaddedULEB(field, c.v)
		if got := hex.EncodeToString(field); got != c.want || !padded(field) {
			t.Errorf("padded ULEB %#x = %s, want %s", c.v, got, c.want)
		}
		if v, at, ok := readULEB(field, 0); !ok || v != c.v || at != paddedSize {
			t.Errorf("padded ULEB %#x reads as %#x", c.v, v)
		}
	}
	for _, c := range []struct {
		v    int32
		want string
	}{{0, "8080808000"}, {1, "8180808000"}, {-1, "ffffffff7f"}, {math.MaxInt32, "ffffffff07"}, {math.MinInt32, "8080808078"}} {
		putPaddedSLEB(field, c.v)
		if got := hex.EncodeToString(field); got != c.want || !padded(field) {
			t.Errorf("padded SLEB %d = %s, want %s", c.v, got, c.want)
		}
	}
	if padded([]byte{0x80, 0x80, 0x80, 0x00, 0x00}) || padded([]byte{0x80, 0x80, 0x80, 0x80, 0x80}) {
		t.Error("padded took a short or unterminated field")
	}
}

func TestSymbolRelocations(t *testing.T) {
	a := NewByteAssembler()
	a.Locals([]Local{{Count: 2, Type: I64}})
	a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, "__stack_pointer")
	a.Symbol(I32Const, machine.RelocWasmTableIndex, "f")
	a.Symbol(CallIndirect, machine.RelocWasmTypeIndex, "type:i64,i64->i64")
	a.Block(Block, BlockType{Type: "type:->i32,i64"})
	a.Symbol(Call, machine.RelocWasmFunctionIndex, "g")
	a.Symbol(I32Const, machine.RelocWasmMemoryAddress, "d")
	a.Op(End)
	a.Symbol(ReturnCall, machine.RelocWasmFunctionIndex, "g")
	a.Op(End)
	const want = "01027e" + "238080808000" + "418080808000" + "11808080800000" + "028080808000" +
		"108080808000" + "418080808000" + "0b" + "128080808000" + "0b"
	if got := hex.EncodeToString(a.Bytes()); got != want {
		t.Fatalf("bytes %s, want %s", got, want)
	}
	wantRelocations := []machine.Relocation{
		{Symbol: "__stack_pointer", Offset: 4, Encoding: machine.RelocWasmGlobalIndex},
		{Symbol: "f", Offset: 10, Encoding: machine.RelocWasmTableIndex},
		{Symbol: "type:i64,i64->i64", Offset: 16, Encoding: machine.RelocWasmTypeIndex},
		{Symbol: "type:->i32,i64", Offset: 23, Encoding: machine.RelocWasmTypeIndex},
		{Symbol: "g", Offset: 29, Encoding: machine.RelocWasmFunctionIndex},
		{Symbol: "d", Offset: 35, Encoding: machine.RelocWasmMemoryAddress},
		{Symbol: "g", Offset: 42, Encoding: machine.RelocWasmFunctionIndex},
	}
	if got := a.Relocations(); !slices.Equal(got, wantRelocations) {
		t.Fatalf("relocations %+v, want %+v", got, wantRelocations)
	}
	code := a.Bytes()
	for _, r := range a.Relocations() {
		if !padded(code[r.Offset:]) || !relocationSite(r.Encoding, code[r.Offset-1]) {
			t.Errorf("relocation %+v is not at a padded field of its instruction", r)
		}
	}
}

func TestBlockTypes(t *testing.T) {
	a := NewByteAssembler()
	a.Block(Block, BlockType{})
	a.Block(Loop, BlockType{Value: I32})
	a.Block(If, BlockType{Value: ExternRef})
	a.Op(Else)
	a.Op(End)
	a.Op(End)
	a.Op(End)
	a.Op(End)
	if got := hex.EncodeToString(a.Bytes()); got != "000240037f046f050b0b0b0b" {
		t.Fatalf("bytes %s", got)
	}
	for name, bad := range map[string]BlockType{
		"no type":        {Value: 0x40},
		"both":           {Value: I32, Type: "type:->i32"},
		"not canonical":  {Type: "type:i32"},
		"unknown":        {Type: "type:i31->"},
		"spaces":         {Type: "type: i32->"},
		"trailing comma": {Type: "type:i32,->"},
	} {
		a := NewByteAssembler()
		a.Block(Block, bad)
		if a.Bytes() != nil || a.err == nil {
			t.Errorf("%s: block type %+v accepted", name, bad)
		}
	}
}

func TestTypeNames(t *testing.T) {
	for _, name := range []string{"type:->", "type:i64,i64->i64", "type:->i32", "type:i32->", "type:f32,f64,v128->funcref,externref"} {
		f, ok := parseTypeName(name)
		if !ok || f.name() != name {
			t.Errorf("%s: %+v, %v", name, f, ok)
		}
	}
	sig := abi.Signature{
		Params: []abi.Word{{Kind: abi.WordUnsigned, Bits: 8}, {Kind: abi.WordSigned, Bits: abi.NativeWidth}, {Bits: 64},
			{Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordPointer, Bits: abi.NativeWidth}, {Kind: abi.WordPointer, Bits: 64}},
		Results: []abi.Word{{Bits: 64}, {Bits: 32}},
	}
	if f, ok := signatureType(sig); !ok || f.name() != "type:i32,i32,i64,f32,f64,i32,i64->i64,i32" {
		t.Errorf("signature type %s, %v", f.name(), ok)
	}
	for _, w := range []abi.Word{{Kind: abi.WordFloat, Bits: 16}, {Kind: abi.WordFloat, Bits: abi.NativeWidth}, {Bits: 12}, {Kind: 9, Bits: 32}} {
		if _, ok := signatureType(abi.Signature{Params: []abi.Word{w}}); ok {
			t.Errorf("word %+v has a Wasm type", w)
		}
	}
}

// TestAssemblerErrors checks that the first invalid call is kept, later
// calls are ignored, and Bytes and Relocations are nil after it.
func TestAssemblerErrors(t *testing.T) {
	for name, build := range map[string]func(a *ByteAssembler){
		"unknown opcode":     func(a *ByteAssembler) { a.Op(0x06) },
		"prefix as opcode":   func(a *ByteAssembler) { a.Op(0xfc) },
		"wrong kind":         func(a *ByteAssembler) { a.Index(I32Add, 1) },
		"const by Op":        func(a *ByteAssembler) { a.Op(F64Const) },
		"else outside if":    func(a *ByteAssembler) { a.Block(Block, BlockType{}); a.Op(Else) },
		"second else":        func(a *ByteAssembler) { a.Block(If, BlockType{}); a.Op(Else); a.Op(Else) },
		"after end":          func(a *ByteAssembler) { a.Op(End); a.Op(Nop) },
		"br too deep":        func(a *ByteAssembler) { a.Block(Block, BlockType{}); a.Index(Br, 2) },
		"br_table too deep":  func(a *ByteAssembler) { a.BrTable([]uint32{0, 1}, 0) },
		"locals late":        func(a *ByteAssembler) { a.Op(Nop); a.Locals([]Local{{1, I32}}) },
		"locals twice":       func(a *ByteAssembler) { a.Locals(nil); a.Locals(nil) },
		"too many locals":    func(a *ByteAssembler) { a.Locals([]Local{{math.MaxUint32, I32}, {1, I64}}) },
		"local type":         func(a *ByteAssembler) { a.Locals([]Local{{1, 0x40}}) },
		"alignment":          func(a *ByteAssembler) { a.Memory(I64Load, 4, 0) },
		"lane":               func(a *ByteAssembler) { a.Lane(I64x2ExtractLane, 2) },
		"memory lane":        func(a *ByteAssembler) { a.MemoryLane(V128Load32Lane, 2, 0, 4) },
		"shuffle lane":       func(a *ByteAssembler) { a.Shuffle([16]byte{15: 32}) },
		"select type":        func(a *ByteAssembler) { a.SelectTyped(0) },
		"ref.null type":      func(a *ByteAssembler) { a.RefNull(V128) },
		"symbol empty":       func(a *ByteAssembler) { a.Symbol(Call, machine.RelocWasmFunctionIndex, "") },
		"symbol on ref.func": func(a *ByteAssembler) { a.Symbol(RefFunc, machine.RelocWasmFunctionIndex, "f") },
		"symbol native":      func(a *ByteAssembler) { a.Symbol(Call, machine.RelocARM64Branch26, "f") },
	} {
		a := NewByteAssembler()
		build(a)
		err := a.err
		a.Op(Nop)
		a.I32Const(1)
		if err == nil || a.err != err || !errors.Is(err, machine.ErrInvalidInstruction) {
			t.Errorf("%s: error %v, then %v", name, err, a.err)
		}
		if a.Bytes() != nil || a.Relocations() != nil {
			t.Errorf("%s: bytes after an error", name)
		}
		var m Module
		if _, err := m.Add(Function{Name: "f", Code: a.Bytes()}); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s: Add took the failed code: %v", name, err)
		}
	}
	if got := NewByteAssembler().Bytes(); hex.EncodeToString(got) != "00" {
		t.Errorf("an empty assembler gives % x", got)
	}
}

func TestTextListing(t *testing.T) {
	a := NewTextAssembler()
	a.Locals([]Local{{Count: 2, Type: I64}, {Count: 1000, Type: V128}})
	a.Block(Block, BlockType{})
	a.Block(Loop, BlockType{Value: I64})
	a.Index(LocalGet, 0)
	a.Memory(I64Load, 3, 16)
	a.Memory(I32Load16U, 0, 0)
	a.Index(BrIf, 1)
	a.Block(If, BlockType{Type: "type:i32,i64->i64"})
	a.I64Const(-5)
	a.Op(Else)
	a.F64Const(math.Float64bits(1.5))
	a.F32Const(0x7fc00001)
	a.Op(End)
	a.BrTable([]uint32{0, 1}, 2)
	a.Op(End)
	a.Op(End)
	a.Symbol(Call, machine.RelocWasmFunctionIndex, "b_10")
	a.Symbol(CallIndirect, machine.RelocWasmTypeIndex, "type:i64,i64->i64")
	a.Symbol(I32Const, machine.RelocWasmTableIndex, "f")
	a.Indices(CallIndirect, 3, 0)
	a.Lane(I8x16ExtractLaneU, 3)
	a.MemoryLane(V128Load16Lane, 0, 0, 7)
	a.RefNull(FuncRef)
	a.SelectTyped(F32)
	a.Index(MemorySize, 0)
	a.Op(End)
	const want = `(local i64 i64)
(local v128 ...) ;; 1000 locals
block
  loop (result i64)
    local.get 0
    i64.load offset=16
    i32.load16_u align=1
    br_if 1
    if (type $"type:i32,i64->i64")
      i64.const -5
    else
      f64.const 0x1.8p+00
      f32.const nan:0x400001
    end
    br_table 0 1 2
  end
end
call $b_10
call_indirect (type $"type:i64,i64->i64")
i32.const 0 ;; table index of $f
call_indirect 0 (type 3)
i8x16.extract_lane_u 3
v128.load16_lane align=1 7
ref.null func
select (result f32)
memory.size
end
`
	if got := a.String(); got != want {
		t.Errorf("listing:\n%s\nwant:\n%s", got, want)
	}
	b := NewTextAssembler()
	b.Op(Nop)
	b.Index(Br, 3)
	b.Op(Nop)
	if got := b.String(); got != "nop\n;; error: wasm: br 3 with 0 blocks open: machine: invalid instruction operand\n" {
		t.Errorf("listing after an error: %q", got)
	}
}
