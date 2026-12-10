package irconform

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// Several result words (R3 stage 3). These cases are Go-ABI functions:
// Check compiles a program whose Signature returns several words (other
// than a 128-bit pair) or that calls Go as a Go-ABI function, Go-managed
// when it calls, reads its results with Code.CallResults, and gives the
// interpreter the Go helper below through Options.CallResults.

//go:noinline
func multiHelper(a uint64, b uint32) (uint64, uint8, float64, int16) {
	return a*3 + uint64(b), uint8(a >> 3), float64(int64(a)) / 4, int16(b) - 7
}

// multiHelperSignature is multiHelper's.
var multiHelperSignature = abi.Signature{
	Params:  []abi.Word{{Bits: 64}, {Bits: 32}},
	Results: []abi.Word{{Bits: 64}, {Bits: 8}, {Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordSigned, Bits: 16}},
}

// multiHelperAddress is multiHelper's entry, which the cases call.
var multiHelperAddress = uint64(reflect.ValueOf(multiHelper).Pointer())

// multiCalls runs the calls of the cases in the interpreter.
func multiCalls(c irinterp.Call) ([]uint64, error) {
	if c.Target != multiHelperAddress || !c.Signature.Equal(multiHelperSignature) {
		return nil, irinterp.ErrUnsupported
	}
	r0, r1, r2, r3 := multiHelper(c.Args[0], uint32(c.Args[1]))
	return []uint64{r0, uint64(r1), math.Float64bits(r2), uint64(uint16(r3))}, nil
}

func multiResultCases() []Case {
	u64, u32, u8 := abi.Word{Bits: 64}, abi.Word{Bits: 32}, abi.Word{Bits: 8}
	i16, i32 := abi.Word{Kind: abi.WordSigned, Bits: 16}, abi.Word{Kind: abi.WordSigned, Bits: 32}
	f32, f64 := abi.Word{Kind: abi.WordFloat, Bits: 32}, abi.Word{Kind: abi.WordFloat, Bits: 64}
	inputs := [][]uint64{}
	for i, x := range edges(64) {
		inputs = append(inputs, []uint64{x, edges(32)[(i+3)%10]})
	}
	return []Case{
		{Name: "multi/returns", Inputs: inputs, Signature: abi.Signature{Params: []abi.Word{u64, u32}, Results: []abi.Word{u64, i32, u8, f64, f32, u64}},
			Build: built(func(b *nyanjit.Builder) {
				x, y := b.ParamBits(64), b.ParamBits(32)
				b.Return(b.Add(x, b.CastUnsigned(y, 64)), y, b.CastUnsigned(x, 8), x, y, b.Mul(x, x))
			})},
		{Name: "multi/returns-branch", Inputs: inputs, Signature: abi.Signature{Params: []abi.Word{u64, u32}, Results: []abi.Word{u32, u64, u8}},
			Build: built(func(b *nyanjit.Builder) {
				x, y := b.ParamBits(64), b.ParamBits(32)
				odd := b.NewLabel()
				b.Branch(b.Compare(b.And(x, b.Const(1)), ir.BranchNotEqual, b.Const(0)), odd)
				b.Return(y, x, b.ConstBits(8, 1))
				b.Bind(odd)
				b.Return(b.Add(y, b.ConstBits(32, 5)), b.Sub(x, b.Const(9)), b.CastUnsigned(y, 8))
			})},
		{Name: "multi/go-call", Inputs: inputs, Signature: abi.Signature{Params: []abi.Word{u64, u32}, Results: []abi.Word{i16, u64, f64, u8}},
			Build: built(func(b *nyanjit.Builder) {
				x, y := b.ParamBits(64), b.ParamBits(32)
				v := b.Call(abi.Go, b.ConstNative(uint64(multiHelperAddress)), multiHelperSignature, x, y)
				b.Return(v[3], b.Add(v[0], b.CastUnsigned(v[1], 64)), v[2], v[1])
			})},
	}
}

// multiResultProgram reports whether p is a multi-result case: a
// Signature of several result words other than a 128-bit pair, or a Go
// call.
func multiResultProgram(p *ir.SealedProgram) (multi, calls bool) {
	for _, ins := range p.Instructions() {
		calls = calls || ins.Op == ir.OpCallGo
	}
	results := p.Signature().Results
	pair := len(results) == 2 && results[0] == abi.Word{Bits: 64} && results[1] == abi.Word{Bits: 64}
	return calls || len(results) > 1 && !pair, calls
}

// checkMulti is check for a multi-result case: a Go-ABI function,
// Go-managed when it calls, whose result words Code.CallResults reads.
func checkMulti(t testing.TB, target compile.Target, c Case, program *ir.SealedProgram, calls, harden bool) {
	t.Helper()
	if c.Buffer != 0 {
		t.Fatalf("%s: a multi-result case with a buffer", c.Name)
	}
	f := compile.Func{ABI: abi.Go, Harden: harden, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: stack}}
	if calls {
		f.Context, f.AssumePointerFree = compile.ContextGoManaged, true
	}
	unit, err := compile.Lower(target, program, f)
	var code *execution.Code
	if err == nil {
		var template *execution.Template
		if template, err = unit.Template(); err == nil {
			code, err = template.Bind(nil)
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, compile.ErrUnsupported) && strings.Contains(err.Error(), "several Go-ABI result words"):
		t.Skipf("%s: %v", c.Name, err)
	case errors.Is(err, compile.ErrCPUUnsupported):
		t.Skipf("%s: %v", c.Name, err)
	case errors.Is(err, compile.ErrUnsupported) && harden:
		t.Skipf("%s: %s: %v", c.Name, hardenUnsupported, err)
	case errors.Is(err, compile.ErrUnsupported) && target.Spec().Tier == compile.TierBaseline:
		t.Skipf("%s: %s: %v", c.Name, BaselineGap, err)
	default:
		t.Fatalf("%s: %v", c.Name, err)
	}
	defer code.Close()
	var widths []uint8
	for _, ins := range program.Instructions() {
		if ins.Op == ir.OpParam {
			widths = append(widths, ins.ValueType().LaneBits)
		}
	}
	results := program.Signature().Results
	native := 0
	for _, w := range results {
		native++
		if w.Bits == 64 && unsafe.Sizeof(uintptr(0)) == 4 {
			native++
		}
	}
	for _, input := range c.Inputs {
		words := make([]any, len(input))
		for i, x := range input {
			words[i] = argument(widths[i], x)
		}
		raw := make([]uintptr, native)
		if err := code.CallResults(raw, execution.Words(words...)...); err != nil {
			t.Fatalf("%s%v: call: %v", c.Name, input, err)
		}
		got := make([]uint64, len(results))
		k := 0
		for i, w := range results {
			got[i] = uint64(raw[k])
			k++
			if w.Bits == 64 && unsafe.Sizeof(uintptr(0)) == 4 {
				got[i] |= uint64(raw[k]) << 32
				k++
			}
			got[i] &= mask(w.Bits)
		}
		want, err := irinterp.Run(program, input, &irinterp.Options{CallResults: multiCalls})
		if err != nil {
			t.Fatalf("%s%v: interpreter: %v", c.Name, input, err)
		}
		if want.Unspecified {
			continue
		}
		expected := want.Values
		if expected == nil {
			expected = []uint64{want.Lo}
		}
		for i := range got {
			if i >= len(expected) || got[i] != expected[i] {
				t.Errorf("%s%s on %s: native %#x, interpreter %#x", c.Name, hexes(input), target.Architecture(), got, expected)
				break
			}
		}
	}
}
