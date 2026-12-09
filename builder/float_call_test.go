package builder

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestCallRecordsSignature records the call's Signature on the instruction
// and a result's width in Bits.
func TestCallRecordsSignature(t *testing.T) {
	for _, result := range []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordSigned, Bits: 16}} {
		for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
			b := NewBuilder()
			x, _ := b.ParamBits(32)
			n, _ := b.Param()
			target, _ := b.ConstNative(0x1000)
			sig := abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 32}, {Bits: 64}}, Results: []abi.Word{result}}
			values, err := b.Call(flavor, target, sig, x, n)
			if err != nil {
				t.Fatal(err)
			}
			sig.Params[0].Kind = abi.WordSigned // Call keeps its own copy
			if len(values) != 1 || values[0].Type().LaneBits != result.Bits {
				t.Fatalf("%v %+v: results %v", flavor, result, values)
			}
			if err := b.Return(values[0]); err != nil {
				t.Fatal(err)
			}
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			want := abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 32}, {Bits: 64}}, Results: []abi.Word{result}}
			ins := p.Instructions()[p.Result()]
			if op := map[abi.Flavor]ir.Opcode{abi.C: ir.OpCallC, abi.Go: ir.OpCallGo}[flavor]; ins.Op != op || ins.Imm != 0 || ins.Signature == nil || !ins.Signature.Equal(want) {
				t.Errorf("%v: call %+v, want Signature %+v", flavor, ins, want)
			}
		}
	}
}

func TestCallWithoutResults(t *testing.T) {
	b := NewBuilder()
	x, _ := b.Param()
	target, _ := b.ConstNative(0x1000)
	values, err := b.Call(abi.Go, target, abi.Signature{Params: []abi.Word{{Bits: 64}}}, x)
	if err != nil || len(values) != 0 {
		t.Fatalf("Call = %v, %v; want no values", values, err)
	}
	if err := b.Return(x); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(); err != nil {
		t.Fatal(err)
	}
}

func TestCallRejects(t *testing.T) {
	b := NewBuilder()
	x, _ := b.ParamBits(16)
	y, _ := b.Param()
	target, _ := b.ConstNative(0x1000)
	float := abi.Word{Kind: abi.WordFloat, Bits: 64}
	nine := abi.Signature{Params: make([]abi.Word, 9)}
	args := make([]Value, 9)
	for i := range args {
		nine.Params[i] = float
		args[i] = y
	}
	for name, c := range map[string]struct {
		flavor abi.Flavor
		sig    abi.Signature
		args   []Value
		want   error
	}{
		"more words":       {abi.Go, abi.Signature{Params: []abi.Word{float, float}}, []Value{y}, ErrInvalidFunction},
		"16-bit float":     {abi.Go, abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 16}}}, []Value{x}, ErrInvalidFunction},
		"width":            {abi.Go, abi.Signature{Params: []abi.Word{{Bits: 32}}}, []Value{y}, ErrInvalidFunction},
		"two C results":    {abi.C, abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 32}, {Bits: 32}}}, []Value{y}, ErrInvalidFunction},
		"33 results":       {abi.Go, abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: make([]abi.Word, 33)}, []Value{y}, ErrInvalidFunction},
		"C pointer":        {abi.C, abi.Signature{Params: []abi.Word{{Kind: abi.WordPointer, Bits: 64}}}, []Value{y}, ErrInvalidFunction},
		"C pointer result": {abi.C, abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Kind: abi.WordPointer, Bits: 64}}}, []Value{y}, ErrInvalidFunction},
		"flavor":           {abi.Flavor(9), abi.Signature{Params: []abi.Word{{Bits: 64}}}, []Value{y}, ErrInvalidFunction},
		"nine floats":      {abi.Go, nine, args, ErrBackendLimit},
	} {
		if _, err := b.Call(c.flavor, target, c.sig, c.args...); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// CallWithEffect takes its convention and Signature from the effect.
	sig := abi.Signature{Params: []abi.Word{float}, Results: []abi.Word{float}}
	effect, err := abi.PreflightCall(abi.CallSpec{Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
	if err != nil {
		t.Fatal(err)
	}
	values, err := b.CallWithEffect(target, effect, y)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Return(values[0]); err != nil {
		t.Fatal(err)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if ins := p.Instructions()[p.Result()]; ins.Op != ir.OpCallC || ins.Signature == nil || !ins.Signature.Equal(sig) || ins.Effect == nil {
		t.Errorf("CallWithEffect: %+v, want Signature %+v", ins, sig)
	}
}

// TestResultsAndReturn checks declared result words against each return.
func TestResultsAndReturn(t *testing.T) {
	b := NewBuilder()
	x, _ := b.ParamWord(abi.Word{Kind: abi.WordSigned, Bits: 32})
	f, _ := b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: 64})
	p, _ := b.ParamWord(abi.Word{Kind: abi.WordPointer, Bits: ir.NativeWidth})
	if err := b.Results(abi.Word{Kind: abi.WordSigned, Bits: 64}); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(x); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("a 32-bit return of a 64-bit result: %v", err)
	}
	if err := b.Return(f); err != nil {
		t.Fatal(err)
	}
	if err := b.Results(abi.Word{Bits: 64}); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("Results after Return: %v", err)
	}
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	want := abi.Signature{
		Params:  []abi.Word{{Kind: abi.WordSigned, Bits: 32}, {Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordPointer, Bits: ir.NativeWidth}},
		Results: []abi.Word{{Kind: abi.WordSigned, Bits: 64}},
	}
	if got := program.Signature(); !got.Equal(want) {
		t.Fatalf("Signature %+v, want %+v", got, want)
	}
	_ = p
	many := make([]abi.Word, 33)
	for i := range many {
		many[i] = abi.Word{Bits: 64}
	}
	for name, words := range map[string][]abi.Word{
		"33 words":     many,
		"invalid word": {{Kind: abi.WordFloat, Bits: 8}},
	} {
		if err := NewBuilder().Results(words...); !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("Results %s: %v", name, err)
		}
	}
	if _, err := NewBuilder().ParamWord(abi.Word{Kind: abi.WordPointer, Bits: 16}); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("ParamWord of a 16-bit pointer: %v", err)
	}
	// Two 64-bit halves return a 128-bit result.
	b = NewBuilder()
	lo, _ := b.Param()
	hi, _ := b.Param()
	if err := b.Return(lo, hi); err != nil {
		t.Fatal(err)
	}
	if program, err = b.Finish(); err != nil || len(program.ResultParts()) != 2 {
		t.Fatalf("pair return: %v, %v", program, err)
	}
	b = NewBuilder()
	if err := b.Return(); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("no values: %v", err)
	}
	// Several scalars return several result words; a declared count must
	// match.
	b = NewBuilder()
	lo, _ = b.Param()
	if err := b.Return(lo, lo, lo); err != nil {
		t.Fatalf("three values: %v", err)
	}
	if program, err = b.Finish(); err != nil || len(program.ResultParts()) != 3 {
		t.Fatalf("three values: %v, %v", program, err)
	}
	b = NewBuilder()
	lo, _ = b.Param()
	if err := b.Results(abi.Word{Bits: 64}, abi.Word{Bits: 64}); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(lo, lo, lo); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("three values for two words: %v", err)
	}
}
