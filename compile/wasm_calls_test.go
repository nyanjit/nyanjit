package compile_test

import (
	"fmt"
	"math"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestWasmCalls lowers direct calls for Wasm into one module: values live
// across calls, narrow signed and unsigned words, float words, a callee of
// two results (multi-value) and an unused result, and compares node's
// results with a Go model.
func TestWasmCalls(t *testing.T) {
	finish := func(b *n.Builder) *ir.SealedProgram {
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	c64 := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	u64, s8, u16 := abi.Word{Bits: 64}, abi.Word{Kind: abi.WordSigned, Bits: 8}, abi.Word{Bits: 16}
	f64, f32 := abi.Word{Kind: abi.WordFloat, Bits: 64}, abi.Word{Kind: abi.WordFloat, Bits: 32}

	// leaf(x, y) = x*3 + y ^ 0x55.
	b := n.NewBuilder()
	x, y := b.ParamBits(64), b.ParamBits(64)
	b.Return(b.Xor(b.Add(b.Mul(x, c64(b, 3)), y), c64(b, 0x55)))
	leaf := finish(b)
	leafModel := func(x, y uint64) uint64 { return (x*3 + y) ^ 0x55 }

	// live(x, y): values live across two calls.
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	a, c := b.Mul(x, c64(b, 7)), b.Add(y, c64(b, 1))
	r := b.CallC(b.Symbol("leaf"), x, a)
	r = b.CallC(b.Symbol("leaf"), r, c)
	b.Return(b.Add(b.Add(r, a), b.Mul(c, x)))
	live := finish(b)
	liveModel := func(x, y uint64) uint64 {
		a, c := x*7, y+1
		return leafModel(leafModel(x, a), c) + a + c*x
	}

	// narrow(s, u) returns s (sign-extended to 32 bits) + u*2 as 32 bits.
	b = n.NewBuilder()
	s, u := b.ParamWord(s8), b.ParamWord(u16)
	b.Results(abi.Word{Kind: abi.WordSigned, Bits: 32})
	b.Return(b.Add(b.CastUnsigned(b.SignExtend(s, 8), 32), b.Mul(b.CastUnsigned(u, 32), b.ConstBits(32, 2))))
	narrow := finish(b)
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	rs := b.Call(abi.C, b.Symbol("narrow"), abi.Signature{Params: []abi.Word{s8, u16}, Results: []abi.Word{{Kind: abi.WordSigned, Bits: 32}}},
		b.CastUnsigned(x, 8), b.CastUnsigned(y, 16))
	b.Return(b.SignExtend(rs[0], 32))
	callsNarrow := finish(b)
	narrowModel := func(x, y uint64) uint64 { return uint64(int64(int32(int32(int8(x)) + int32(uint16(y))*2))) }

	// pair(x, y) returns x+y and x*y, two words.
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	b.Return(b.Add(x, y), b.Mul(x, y))
	pair := finish(b)
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	rs = b.Call(abi.C, b.Symbol("pair"), abi.Signature{Params: []abi.Word{u64, u64}, Results: []abi.Word{u64, u64}}, x, y)
	rs2 := b.Call(abi.C, b.Symbol("pair"), abi.Signature{Params: []abi.Word{u64, u64}, Results: []abi.Word{u64, u64}}, rs[1], x)
	b.Return(b.Xor(b.Xor(rs[0], b.Mul(rs[1], c64(b, 3))), rs2[1]))
	callsPair := finish(b)
	pairModel := func(x, y uint64) uint64 { return (x + y) ^ (x*y)*3 ^ (x * y * x) }

	// fsum(a, b) = a + b, binary64 and binary32 words.
	b = n.NewBuilder()
	fa, fb := b.ParamWord(f64), b.ParamWord(f32)
	b.Results(f64)
	b.Return(b.FAdd(fa, b.FConvert(fb, 64)))
	fsum := finish(b)
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	rs = b.Call(abi.C, b.Symbol("fsum"), abi.Signature{Params: []abi.Word{f64, f32}, Results: []abi.Word{f64}}, b.FFromUnsigned(x, 64), b.FFromUnsigned(b.CastUnsigned(y, 32), 32))
	b.Return(rs[0])
	callsFloat := finish(b)
	floatModel := func(x, y uint64) uint64 { return math.Float64bits(float64(x) + float64(float32(uint32(y)))) }

	// drop(x, y) ignores a result.
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	b.CallC(b.Symbol("leaf"), x, y)
	b.Return(b.Sub(x, y))
	drop := finish(b)

	target := wasmTarget(t, compile.TierOptimized)
	module, lowered := wasmModule(t, target, wasmFuncOptions(), 1,
		wasmFunc{"leaf", leaf}, wasmFunc{"live", live}, wasmFunc{"narrow", narrow}, wasmFunc{"callsNarrow", callsNarrow},
		wasmFunc{"pair", pair}, wasmFunc{"callsPair", callsPair}, wasmFunc{"fsum", fsum}, wasmFunc{"callsFloat", callsFloat},
		wasmFunc{"drop", drop})
	models := map[string]func(x, y uint64) uint64{
		"live": liveModel, "callsNarrow": narrowModel, "callsPair": pairModel, "callsFloat": floatModel,
		"drop": func(x, y uint64) uint64 { return x - y },
	}
	names := []string{"live", "callsNarrow", "callsPair", "callsFloat", "drop"}
	operands := wasmOperands()
	var groups []wasmGroup
	for _, name := range names {
		g := wasmGroup{}
		for _, xy := range operands {
			g.Calls = append(g.Calls, wasmCallOf(name, lowered[name].function.Signature, xy[0], xy[1]))
		}
		groups = append(groups, g)
	}
	// pair itself, from JavaScript: two results.
	g := wasmGroup{}
	for _, xy := range operands {
		g.Calls = append(g.Calls, wasmCallOf("pair", lowered["pair"].function.Signature, xy[0], xy[1]))
	}
	groups = append(groups, g)
	replies := wasmRun(t, [][]byte{module}, groups)
	for k, name := range names {
		if replies[k].Error != "" {
			t.Fatalf("%s: %s", name, replies[k].Error)
		}
		for i, xy := range operands {
			got, err := replies[k].Calls[i].value(0)
			if want := models[name](xy[0], xy[1]); err != nil || got != want {
				t.Errorf("%s(%#x, %#x): got %#x (%v), want %#x\n%s", name, xy[0], xy[1], got, err, want, lowered[name].listing)
				break
			}
		}
	}
	for i, xy := range operands {
		reply := replies[len(names)].Calls[i]
		if reply.Error != "" || len(reply.Results) != 2 || reply.Results[0] != strconv.FormatUint(xy[0]+xy[1], 10) || reply.Results[1] != strconv.FormatUint(xy[0]*xy[1], 10) {
			t.Errorf("pair(%#x, %#x): %+v", xy[0], xy[1], reply)
			break
		}
	}
	if sig := fmt.Sprint(lowered["fsum"].function.Signature); sig == "" {
		t.Error("fsum: no signature")
	}
}
