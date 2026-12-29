package wasm

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestErr checks the assemblers' Err: nil until the first invalid call,
// then that call's error, which later calls keep.
func TestErr(t *testing.T) {
	a, text := NewByteAssembler(), NewTextAssembler()
	for _, x := range []interface {
		Index(Opcode, uint32)
		Err() error
		Op(Opcode)
	}{a, text} {
		x.Index(LocalGet, 0)
		if err := x.Err(); err != nil {
			t.Fatalf("Err after a valid call: %v", err)
		}
		x.Index(I32Add, 1)
		err := x.Err()
		if !errors.Is(err, machine.ErrInvalidInstruction) {
			t.Fatalf("Err after an invalid call: %v", err)
		}
		x.Op(Nop)
		if x.Err() != err {
			t.Errorf("Err changed after a later call: %v", x.Err())
		}
	}
	if !strings.Contains(text.String(), ";; error: ") {
		t.Errorf("the listing does not end with the error:\n%s", text.String())
	}
}

// TestStrings checks Opcode.String and ValType.String: the text format's
// names, and a hexadecimal form for other values.
func TestStrings(t *testing.T) {
	for op, want := range map[Opcode]string{I32Add: "i32.add", I64TruncSatF64U: "i64.trunc_sat_f64_u", I8x16Shuffle: "i8x16.shuffle",
		ReturnCallIndirect: "return_call_indirect", 0x06: "opcode(0x6)"} {
		if got := op.String(); got != want {
			t.Errorf("%#x: %q, want %q", uint32(op), got, want)
		}
	}
	for v, want := range map[ValType]string{I32: "i32", F64: "f64", V128: "v128", FuncRef: "funcref", 0x40: "valtype(0x40)"} {
		if got := v.String(); got != want {
			t.Errorf("%#x: %q, want %q", byte(v), got, want)
		}
	}
}

// TestPolicyBarrier checks that the ordering barriers hold by themselves
// on single-threaded Wasm 2.0, and that the others are unavailable.
func TestPolicyBarrier(t *testing.T) {
	p := NewPolicy(abi.ResolvedCPU{})
	for _, kind := range []machine.Barrier{machine.BarrierMemory, machine.BarrierLoad, machine.BarrierStore} {
		if got := p.Barrier(kind); got != machine.BarrierArchitectural {
			t.Errorf("barrier %d: %d", kind, got)
		}
	}
	for _, kind := range []machine.Barrier{machine.BarrierSpeculation, machine.BarrierInstruction} {
		if got := p.Barrier(kind); got != machine.BarrierUnavailable {
			t.Errorf("barrier %d: %d", kind, got)
		}
	}
}

// TestReservedNames checks that NyanJIT's own names are refused for added
// and declared functions.
func TestReservedNames(t *testing.T) {
	var m Module
	a := NewByteAssembler()
	a.Op(End)
	if _, err := m.Add(Function{Name: "__nyanjit_softfloat_fma64", Code: a.Bytes()}); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("Add: %v", err)
	}
	if err := m.Declare("__nyanjit_math_pi4", sig(nil)); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("Declare: %v", err)
	}
}

// fmaCaller adds name(x, y, z) = fma<bits>(x, y, z), of float words, which
// calls the softfloat function on the bit patterns.
func fmaCaller(t *testing.T, m *Module, name string, bits uint8) {
	f := abi.Word{Kind: abi.WordFloat, Bits: bits}
	add(t, m, name, sig([]abi.Word{f, f, f}, f), nil, func(a *ByteAssembler) {
		for k := range uint32(3) {
			a.Index(LocalGet, k)
			if bits == 32 {
				a.Op(I32ReinterpretF32)
				a.Op(I64ExtendI32U)
			} else {
				a.Op(I64ReinterpretF64)
			}
		}
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "__nyanjit_softfloat_fma"+strconv.Itoa(int(bits)))
		if bits == 32 {
			a.Op(I32WrapI64)
			a.Op(F32ReinterpretI32)
		} else {
			a.Op(F64ReinterpretI64)
		}
	})
}

// TestSoftfloat checks that Add brings in the softfloat FMA functions a
// function calls, once per module and unexported, and that they round
// once.
func TestSoftfloat(t *testing.T) {
	m := &Module{Pages: 1}
	fmaCaller(t, m, "fma64", 64)
	fmaCaller(t, m, "again64", 64)
	fmaCaller(t, m, "fma32", 32)
	if len(m.functions) != 5 {
		t.Fatalf("%d functions, want 3 and the two softfloat functions", len(m.functions))
	}
	code, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(code), "__nyanjit_softfloat") {
		t.Error("a softfloat function is exported")
	}
	// 1 + 2^-52 squared minus 1 is 2^-51 + 2^-104: one rounding keeps
	// the low term, two would lose it.
	x := math.Float64frombits(0x3ff0000000000001)
	f64 := func(v float64) nodeArg { return nodeArg{Type: "f64", Value: strconv.FormatFloat(v, 'g', -1, 64)} }
	f32 := func(v float32) nodeArg {
		return nodeArg{Type: "f32", Value: strconv.FormatFloat(float64(v), 'g', -1, 32)}
	}
	y := float32(math.Float32frombits(0x3f800001))
	_, _, replies := nodeRun(t, [][]byte{code}, []nodeCase{
		{Func: "fma64", Args: []nodeArg{f64(x), f64(x), f64(-1)}},
		{Func: "again64", Args: []nodeArg{f64(2), f64(3), f64(1)}},
		{Func: "fma32", Args: []nodeArg{f32(y), f32(y), f32(-1)}},
	})
	for i, want := range []float64{math.FMA(x, x, -1), 7, float64(float32(math.FMA(float64(y), float64(y), -1)))} {
		got, err := strconv.ParseFloat(strings.Join(replies[i].Results, ""), 64)
		if replies[i].Error != "" || err != nil || got != want {
			t.Errorf("case %d: %+v, want %v", i, replies[i], want)
		}
	}
}

// pi4Reader adds name() = the address of the math functions' table, and
// word(k) = its word k.
func pi4Reader(t *testing.T, m *Module, prefix string) {
	add(t, m, prefix+"address", sig(nil, w32), nil, func(a *ByteAssembler) {
		a.Symbol(I32Const, machine.RelocWasmMemoryAddress, mathPi4)
	})
	add(t, m, prefix+"word", sig([]abi.Word{w32}, w64), nil, func(a *ByteAssembler) {
		a.Symbol(I32Const, machine.RelocWasmMemoryAddress, mathPi4)
		a.Index(LocalGet, 0)
		a.I32Const(8)
		a.Op(I32Mul)
		a.Op(I32Add)
		a.Memory(I64Load, 3, 0)
	})
}

// TestDataSymbols checks NyanJIT's data symbols in a module: the math
// functions' table at the start of the reserved area, aligned, as a data
// segment, below the shadow stack; and the errors of an area too small.
func TestDataSymbols(t *testing.T) {
	m := &Module{Pages: 1, ReservedAt: 1028, ReservedBytes: 4096}
	pi4Reader(t, m, "")
	add(t, m, "sp", sig(nil, w32), nil, func(a *ByteAssembler) {
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
	})
	code, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	cases := []nodeCase{{Func: "address"}, {Func: "sp"}, {Func: "address", Reads: []nodeSpan{{At: 1032, Len: 8 * uint32(len(pi4))}}}}
	for k := range pi4 {
		cases = append(cases, nodeCase{Func: "word", Args: []nodeArg{i32(strconv.Itoa(k))}})
	}
	_, _, replies := nodeRun(t, [][]byte{code}, cases)
	if got := strings.Join(replies[0].Results, ""); got != "1032" {
		t.Errorf("the table is at %s, want 1032, the reserved area's start aligned to 8", got)
	}
	if got := strings.Join(replies[1].Results, ""); got != strconv.Itoa((1028+4096)&^15) {
		t.Errorf("the stack pointer is %s", got)
	}
	if reads := replies[2].Reads; len(reads) != 1 || binary.LittleEndian.Uint64(reads[0][8:]) != pi4[1] {
		t.Errorf("the memory does not hold the table: %v", replies[2])
	}
	for k, want := range pi4 {
		// node gives an i64 signed.
		if got := strings.Join(replies[3+k].Results, ""); got != strconv.FormatInt(int64(want), 10) {
			t.Errorf("word %d: %s, want %#x", k, got, want)
		}
	}
	for name, c := range map[string]Module{
		"no reserved area":   {Pages: 1},
		"area too small":     {Pages: 1, ReservedAt: 1024, ReservedBytes: 100},
		"area beyond memory": {Pages: 1, ReservedAt: 65500, ReservedBytes: 200},
		"no room for stack":  {Pages: 1, ReservedAt: 1024, ReservedBytes: 8 * uint32(len(pi4))},
	} {
		pi4Reader(t, &c, "")
		add(t, &c, "sp", sig(nil, w32), nil, func(a *ByteAssembler) {
			a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
		})
		if _, err := c.Encode(); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestObjectNyanJITSymbols links two objects that both carry the softfloat
// FMA function and the math functions' table, weak and hidden, and runs
// the result: the linker keeps one of each.
func TestObjectNyanJITSymbols(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, prefix := range []string{"a_", "b_"} {
		m := &Module{}
		pi4Reader(t, m, prefix)
		fmaCaller(t, m, prefix+"fma", 64)
		code, err := m.Object()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, prefix+"o")
		if err := os.WriteFile(path, code, 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	ld := linker(t)
	out := filepath.Join(dir, "out.wasm")
	args := append(ld[1:], "--no-entry", "--export=a_word", "--export=b_word", "--export=a_address", "--export=b_address", "--export=a_fma", "--export=b_fma",
		"--export-memory", "-o", out)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(ctx, ld[0], append(args, paths...)...).CombinedOutput(); err != nil || len(output) != 0 {
		t.Fatalf("wasm-ld: %v\n%s", err, output)
	}
	linked, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	f64 := func(v float64) nodeArg { return nodeArg{Type: "f64", Value: strconv.FormatFloat(v, 'g', -1, 64)} }
	_, _, replies := nodeRun(t, [][]byte{linked}, []nodeCase{
		{Func: "a_address"}, {Func: "b_address"},
		{Func: "a_word", Args: []nodeArg{i32("3")}}, {Func: "b_word", Args: []nodeArg{i32("19")}},
		{Func: "a_fma", Args: []nodeArg{f64(2), f64(3), f64(1)}}, {Func: "b_fma", Args: []nodeArg{f64(-2), f64(3), f64(1)}},
	})
	for i, r := range replies {
		if r.Error != "" {
			t.Fatalf("case %d: %s", i, r.Error)
		}
	}
	if replies[0].Results[0] != replies[1].Results[0] {
		t.Errorf("two copies of the table: at %s and %s", replies[0].Results[0], replies[1].Results[0])
	}
	for i, want := range []string{strconv.FormatInt(int64(pi4[3]), 10), strconv.FormatInt(int64(pi4[19]), 10), "7", "-5"} {
		if got := replies[2+i].Results[0]; got != want {
			t.Errorf("case %d: %s, want %s", 2+i, got, want)
		}
	}
}
