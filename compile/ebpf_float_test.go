package compile_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfLinked lowers functions for eBPF along path, the first being the entry,
// and links them with ebpf.Link, which adds the softfloat functions they
// call.
func ebpfLinked(t *testing.T, path ebpfPath, functions ...ebpfFunc) []byte {
	t.Helper()
	return ebpfLinkedWith(t, path.target(t), ebpfFuncOptions(), nil, functions...)
}

// ebpfLinkedWith is ebpfLinked on target with the Func options f, and
// bindings for the symbols that are not functions.
func ebpfLinkedWith(t *testing.T, target compile.Target, f compile.Func, bindings map[string]uint64, functions ...ebpfFunc) []byte {
	t.Helper()
	var link []targetebpf.LinkFunction
	for _, fn := range functions {
		u, err := compile.Lower(target, fn.program, f)
		if err != nil {
			t.Fatalf("%s: %v", fn.name, err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bytes(nil)
		if err != nil && len(tpl.Relocations()) == 0 {
			t.Fatal(err)
		}
		if err != nil {
			// Unresolved relocations: take the bytes as encoded, with
			// placeholders Link replaces.
			placeholders := map[string]uint64{}
			for _, r := range tpl.Relocations() {
				placeholders[r.Symbol] = 1
			}
			if code, err = tpl.Bytes(placeholders); err != nil {
				t.Fatal(err)
			}
		}
		link = append(link, targetebpf.LinkFunction{Name: fn.name, Code: code, Relocations: tpl.Relocations(), StackBytes: u.Report().StackBytes()})
	}
	p, err := targetebpf.Link(link, bindings)
	if err != nil {
		t.Fatal(err)
	}
	return p.Code
}

// floatSpecials are operands every floating-point test includes, as bit
// patterns of the format.
func floatSpecials(w uint8) []uint64 {
	if w == 32 {
		return []uint64{0, 0x80000000, 1, 0x80000001, 0x007fffff, 0x00800000, 0x3f800000, 0xbf800000, 0x3f800001,
			0x40490fdb, 0x7f7fffff, 0xff7fffff, 0x7f800000, 0xff800000, 0x7fc00000, 0xffc00000, 0x7fa00005,
			0x4f000000, 0xcf000000, 0x5f800000, 0x3effffff, 0x3f000000, 0xc2f6e979}
	}
	return []uint64{0, 1 << 63, 1, 1<<63 | 1, 0x000fffffffffffff, 0x0010000000000000, 0x3ff0000000000000, 0xbff0000000000000,
		0x3ff0000000000001, 0x400921fb54442d18, 0x7fefffffffffffff, 0xffefffffffffffff, 0x7ff0000000000000, 0xfff0000000000000,
		0x7ff8000000000000, 0xfff8000000000000, 0x7ff4000000000005, 0x43e0000000000000, 0xc3e0000000000000,
		0x41e0000000000000, 0x43f0000000000000, 0x3fe0000000000000, 0xc05edd2f1a9fbe77}
}

// floatNaN reports whether bits is a NaN of width w.
func floatNaN(bits uint64, w uint8) bool {
	if w == 32 {
		return bits&0x7f800000 == 0x7f800000 && bits&0x7fffff != 0
	}
	return bits&0x7ff0000000000000 == 0x7ff0000000000000 && bits&0xfffffffffffff != 0
}

// TestEBPFFloat lowers floating-point operations for eBPF, which become
// calls of the softfloat functions ebpf.Link adds, and compares their
// results with irinterp's host arithmetic. A NaN result matches any NaN:
// the IR leaves NaN bits to the target. (Conversions between the formats
// keep the payload on eBPF, as builder's recipe tests check, where the host
// may give the default NaN.)
func TestEBPFFloat(t *testing.T) {
	type operation struct {
		name    string
		in, out uint8 // widths of the operands and the result, 0 for the format
		nan     bool  // the result is a float of the format
		build   func(b *n.Builder, x, y, z n.Value, w uint8) n.Value
	}
	operations := []operation{
		{"add", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FAdd(x, y) }},
		{"sub", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FSub(x, y) }},
		{"mul", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FMul(x, y) }},
		{"div", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FDiv(x, y) }},
		{"sqrt", 0, 0, true, func(b *n.Builder, x, _, _ n.Value, _ uint8) n.Value { return b.FSqrt(x) }},
		{"fma", 0, 0, true, func(b *n.Builder, x, y, z n.Value, _ uint8) n.Value { return b.FMA(x, y, z) }},
		{"min", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FMin(x, y) }},
		{"max", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FMax(x, y) }},
		{"convert", 0, 0, true, func(b *n.Builder, x, _, _ n.Value, w uint8) n.Value { return b.FConvert(x, 96-w) }},
		{"neg-add", 0, 0, true, func(b *n.Builder, x, y, _ n.Value, _ uint8) n.Value { return b.FNeg(b.FAdd(b.FAbs(x), y)) }},
	}
	for _, iw := range []uint8{32, 64} {
		operations = append(operations,
			operation{fmt.Sprintf("fromsigned%d", iw), iw, 0, false, func(b *n.Builder, x, _, _ n.Value, w uint8) n.Value { return b.FFromSigned(x, w) }},
			operation{fmt.Sprintf("fromunsigned%d", iw), iw, 0, false, func(b *n.Builder, x, _, _ n.Value, w uint8) n.Value { return b.FFromUnsigned(x, w) }})
	}
	for _, iw := range []uint8{32, 64} {
		operations = append(operations,
			operation{fmt.Sprintf("tosigned%d", iw), 0, iw, false, func(b *n.Builder, x, _, _ n.Value, _ uint8) n.Value { return b.FToSigned(x, iw) }},
			operation{fmt.Sprintf("tounsigned%d", iw), 0, iw, false, func(b *n.Builder, x, _, _ n.Value, _ uint8) n.Value { return b.FToUnsigned(x, iw) }})
	}
	for c := ir.FloatEqual; c <= ir.FloatUnorderedEqual; c++ {
		operations = append(operations, operation{fmt.Sprintf("compare%d", c), 0, 64, false, func(b *n.Builder, x, _, z n.Value, _ uint8) n.Value {
			return b.CastUnsigned(b.FCompare(x, c, z), 64)
		}})
	}
	r := rand.New(rand.NewPCG(1, 2))
	for _, w := range []uint8{32, 64} {
		for _, o := range operations {
			t.Run(fmt.Sprintf("%d/%s", w, o.name), func(t *testing.T) {
				in := o.in
				if in == 0 {
					in = w
				}
				b := n.NewBuilder()
				x, y, z := b.ParamBits(in), b.ParamBits(in), b.ParamBits(in)
				v := o.build(b, x, y, z, w)
				if v.Bits() != 64 {
					v = b.CastUnsigned(v, 64)
				}
				b.Return(v)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				for _, path := range ebpfPaths {
					t.Run(path.name, func(t *testing.T) {
						path.begin(t)
						ebpfFloatRun(t, o.nan, o.in != 0, in, outWidth(o.out, o.name, w), p, ebpfLinked(t, path, ebpfFunc{"entry", p}), r)
					})
				}
			})
		}
	}
}

// outWidth is the width of an operation's result: out, or the format's.
func outWidth(out uint8, name string, w uint8) uint8 {
	if out != 0 {
		return out
	}
	if name == "convert" {
		return 96 - w
	}
	return w
}

// ebpfFloatRun runs code for p over operands of width in, integers when
// integer is set, and compares with irinterp; nan lets a NaN result of
// width out match any NaN.
func ebpfFloatRun(t *testing.T, nan, integer bool, in, out uint8, p ir.Input, code []byte, r *rand.Rand) {
	operands := floatSpecials(in)
	if integer {
		operands = []uint64{0, 1, 2, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0x7fffffff, 0x80000000, 0xffffffff, 1<<53 + 1, 1<<63 - 1, 1 << 63, ^uint64(0)}
	}
	mask := ^uint64(0) >> (64 - in)
	for range 40 {
		operands = append(operands, r.Uint64()&mask)
	}
	failures := 0
	for i, xv := range operands {
		xv &= mask
		yv, zv := operands[(i*7+3)%len(operands)]&mask, operands[(i*13+5)%len(operands)]&mask
		want, err := irinterp.Run(p, []uint64{xv, yv, zv}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := runVM(code, 0, [5]uint64{xv, yv, zv}, nil, 1<<20)
		ok := err == nil && (got == want.Lo || nan && floatNaN(got, out) && floatNaN(want.Lo, out))
		if !ok && failures < 4 {
			failures++
			t.Errorf("%#x, %#x, %#x: got %#x (%v), want %#x", xv, yv, zv, got, err, want.Lo)
		}
	}
}

// TestEBPFFloatWords checks floating-point parameters, results and call
// words, which travel in integer registers on eBPF, and a vector of float
// lanes, which the legalizer scalarizes into softfloat calls.
func TestEBPFFloatWords(t *testing.T) {
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	callee := n.NewBuilder()
	callee.Results(f64)
	a, c := callee.ParamWord(f64), callee.ParamWord(f64)
	callee.Return(callee.FMul(callee.FAdd(a, c), a))
	leaf, err := callee.Finish()
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	b.Results(f64)
	x, y := b.ParamWord(f64), b.ParamWord(f64)
	r := b.Call(abi.C, b.Symbol("leaf"), abi.Signature{Params: []abi.Word{f64, f64}, Results: []abi.Word{f64}}, x, y)[0]
	v := b.FAdd(b.Splat(ir.Vec(2, 64), r), b.Splat(ir.Vec(2, 64), y))
	b.Return(b.FSub(b.ExtractLane(v, 1), x))
	entry, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			code := ebpfLinked(t, path, ebpfFunc{"entry", entry}, ebpfFunc{"leaf", leaf})
			for _, args := range [][2]float64{{1, 2}, {0.5, -3.25}, {1e300, 1e10}, {-0.0, 0}} {
				xv, yv := args[0], args[1]
				want := ((xv+yv)*xv + yv) - xv
				got, err := runVM(code, 0, [5]uint64{f64bits(xv), f64bits(yv)}, nil, 1<<20)
				if err != nil || got != f64bits(want) {
					t.Errorf("%v, %v: got %#x (%v), want %#x", xv, yv, got, err, f64bits(want))
				}
			}
		})
	}
}

func f64bits(f float64) uint64 { return math.Float64bits(f) }

// TestEBPFFloatWordsOnly checks a function whose float words only pass
// through, with no floating-point operation for the legalizer to see.
func TestEBPFFloatWordsOnly(t *testing.T) {
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	callee := n.NewBuilder()
	callee.Results(f64)
	callee.ParamWord(f64)
	callee.Return(callee.ParamWord(f64))
	leaf, err := callee.Finish()
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	b.Results(f64)
	x, y := b.ParamWord(f64), b.ParamWord(f64)
	b.Return(b.Call(abi.C, b.Symbol("leaf"), abi.Signature{Params: []abi.Word{f64, f64}, Results: []abi.Word{f64}}, y, x)[0])
	entry, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			code := ebpfLinked(t, path, ebpfFunc{"entry", entry}, ebpfFunc{"leaf", leaf})
			if got, err := runVM(code, 0, [5]uint64{f64bits(1.5), f64bits(-2)}, nil, 1<<16); err != nil || got != f64bits(1.5) {
				t.Errorf("got %#x (%v), want %#x", got, err, f64bits(1.5))
			}
		})
	}
}

// TestEBPFProductError checks OpFProductError, which raw IR may hold:
// the exact residual of a binary64 product, here fma(A, B, -C).
func TestEBPFProductError(t *testing.T) {
	p := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpFMul, Bits: 64, A: 0, B: 1},
		{Op: ir.OpFProductError, Bits: 64, A: 0, B: 1, C: 2},
	}, Result: 3}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			code := ebpfLinked(t, path, ebpfFunc{"entry", p})
			for _, args := range [][2]float64{{1.0 / 3, 3}, {0.1, 0.7}, {1e10 + 1, 1e10 - 1}, {2, 4}} {
				x, y := args[0], args[1]
				want := math.FMA(x, y, -(x * y))
				got, err := runVM(code, 0, [5]uint64{f64bits(x), f64bits(y)}, nil, 1<<20)
				if err != nil || got != f64bits(want) {
					t.Errorf("%v, %v: got %#x (%v), want %#x", x, y, got, err, f64bits(want))
				}
			}
		})
	}
}
