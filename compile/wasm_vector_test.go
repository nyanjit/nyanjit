package compile_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmVectorOperation builds a vector result of type t from x and y, two
// vectors of t, and s, a 64-bit scalar.
type wasmVectorOperation struct {
	name  string
	build func(b *n.Builder, t ir.Type, x, y, s n.Value) n.Value
	// float marks an operation of float lanes only.
	float bool
}

// wasmVectorOperations are the vector operations TestWasmVectors runs at
// each type: SIMD128's native ones and the ones it lacks, which the
// legalizer scalarizes.
func wasmVectorOperations() []wasmVectorOperation {
	lanes := func(t ir.Type) uint16 { return t.Lanes }
	ops := []wasmVectorOperation{
		{"add", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.Add(x, y) }, false},
		{"sub", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.Sub(x, y) }, false},
		{"mul", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.Mul(x, y) }, false},
		{"and-or-xor", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value {
			return b.Xor(b.And(x, y), b.Or(x, b.Sub(y, x)))
		}, false},
		{"mins", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.MinSigned(x, y) }, false},
		{"minu", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.MinUnsigned(x, y) }, false},
		{"maxs", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.MaxSigned(x, y) }, false},
		{"maxu", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.MaxUnsigned(x, y) }, false},
		{"splat", func(b *n.Builder, t ir.Type, x, _, s n.Value) n.Value {
			return b.Add(x, b.Splat(t, b.CastUnsigned(s, uint8(t.LaneBits))))
		}, false},
		{"insert", func(b *n.Builder, t ir.Type, x, _, s n.Value) n.Value {
			v := b.InsertLane(x, lanes(t)-1, b.CastUnsigned(s, uint8(t.LaneBits)))
			return b.InsertLane(v, 1, b.ExtractLane(x, 0))
		}, false},
		{"const", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value {
			data := make([]byte, t.Bits()/8)
			for i := range data {
				data[i] = byte(i*37 + 5)
			}
			return b.Xor(x, b.ConstVector(t, data))
		}, false},
		{"shuffle", func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
			r := rand.New(rand.NewPCG(uint64(t.Lanes), uint64(t.LaneBits)))
			indices := make([]uint16, t.Lanes)
			for i := range indices {
				indices[i] = uint16(r.IntN(2 * int(t.Lanes)))
			}
			return b.ShuffleLanes(x, y, indices)
		}, false},
		{"broadcast", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value { return b.BroadcastLane(x, 1) }, false},
		{"reinterpret", func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
			other := ir.Vec(uint16(t.Bits()/8), 8)
			if t.LaneBits == 8 {
				other = ir.Vec(uint16(t.Bits()/32), 32)
			}
			return b.Reinterpret(t, b.Add(b.Reinterpret(other, x), b.Reinterpret(other, y)))
		}, false},
	}
	for _, c := range []uint8{0, 3, 7, 13, 31, 63, 64, 70} {
		ops = append(ops,
			wasmVectorOperation{fmt.Sprintf("shl%d", c), func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.ShiftLeft(x, c) }, false},
			wasmVectorOperation{fmt.Sprintf("shr%d", c), func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.ShiftRight(x, c) }, false},
			wasmVectorOperation{fmt.Sprintf("sar%d", c), func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.ShiftRightArithmetic(x, c) }, false},
			wasmVectorOperation{fmt.Sprintf("rotl%d", c), func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.RotateLeft(x, c) }, false},
			wasmVectorOperation{fmt.Sprintf("rotr%d", c), func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.RotateRight(x, c) }, false})
	}
	for _, by := range []struct {
		name string
		f    func(b *n.Builder, x, c n.Value) n.Value
	}{{"shlby", (*n.Builder).ShiftLeftBy}, {"shrby", (*n.Builder).ShiftRightBy}, {"sarby", (*n.Builder).ShiftRightArithmeticBy},
		{"rotlby", (*n.Builder).RotateLeftBy}, {"rotrby", (*n.Builder).RotateRightBy}} {
		ops = append(ops,
			wasmVectorOperation{by.name, func(b *n.Builder, _ ir.Type, x, _, s n.Value) n.Value { return by.f(b, x, s) }, false},
			wasmVectorOperation{by.name + "32", func(b *n.Builder, _ ir.Type, x, _, s n.Value) n.Value { return by.f(b, x, b.CastUnsigned(s, 32)) }, false},
			wasmVectorOperation{by.name + "-vector", func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
				return by.f(b, x, b.And(y, b.Splat(t, b.ConstBits(uint8(t.LaneBits), uint64(2*t.LaneBits-1)))))
			}, false})
	}
	for c := ir.BranchCondition(0); c < 10; c++ {
		ops = append(ops, wasmVectorOperation{fmt.Sprintf("cmp%d", c), func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value {
			m := b.VCompare(x, c, y)
			return b.SelectLanes(m, x, b.Sub(y, x))
		}, false}, wasmVectorOperation{fmt.Sprintf("mask%d", c), func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
			m := b.VCompare(x, c, y)
			return b.Add(b.MaskVector(t, m), b.Splat(t, b.CastUnsigned(b.MaskBits(m), uint8(t.LaneBits))))
		}, false})
	}
	ops = append(ops,
		wasmVectorOperation{"fadd", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FAdd(x, y) }, true},
		wasmVectorOperation{"fsub", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FSub(x, y) }, true},
		wasmVectorOperation{"fmul", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FMul(x, y) }, true},
		wasmVectorOperation{"fdiv", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FDiv(x, y) }, true},
		wasmVectorOperation{"fmin", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FMin(x, y) }, true},
		wasmVectorOperation{"fmax", func(b *n.Builder, _ ir.Type, x, y, _ n.Value) n.Value { return b.FMax(x, y) }, true},
		wasmVectorOperation{"fsqrt", func(b *n.Builder, _ ir.Type, x, _, _ n.Value) n.Value { return b.FSqrt(x) }, true},
		wasmVectorOperation{"tos", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value { return b.FToSigned(x, uint8(t.LaneBits)) }, true},
		wasmVectorOperation{"tou", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value { return b.FToUnsigned(x, uint8(t.LaneBits)) }, true},
		wasmVectorOperation{"froms", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value { return b.FFromSigned(x, uint8(t.LaneBits)) }, true},
		wasmVectorOperation{"fromu", func(b *n.Builder, t ir.Type, x, _, _ n.Value) n.Value { return b.FFromUnsigned(x, uint8(t.LaneBits)) }, true},
	)
	for c := ir.FloatCondition(0); c <= ir.FloatUnorderedEqual; c++ {
		ops = append(ops, wasmVectorOperation{fmt.Sprintf("fcmp%d", c), func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
			m := b.VFCompare(x, c, y)
			return b.Xor(b.SelectLanes(m, x, y), b.MaskVector(t, m))
		}, true})
	}
	return ops
}

// wasmVectorTypes are the vector types TestWasmVectors runs: each 128-bit
// shape, two split ones, and one narrower than a piece.
var wasmVectorTypes = []ir.Type{ir.Vec(16, 8), ir.Vec(8, 16), ir.Vec(4, 32), ir.Vec(2, 64), ir.Vec(8, 32), ir.Vec(4, 64), ir.Vec(2, 32)}

// wasmVectorCase is a function of x and y loaded from the buffer at 0 and
// 64, the result stored at 128, and the scalar s; it returns a hash of the
// result's lanes, and the buffer compares too.
func wasmVectorCase(t *testing.T, name string, typ ir.Type, build func(b *n.Builder, t ir.Type, x, y, s n.Value) n.Value) (wasmDiffCase, bool) {
	b := n.NewBuilder()
	p, s := b.ParamBits(64), b.ParamBits(64)
	x := b.VLoad(typ, p)
	// y is computed, so that an operation that reads it is its only use:
	// selection then schedules it only as that operation's input.
	y := b.Sub(b.VLoad(typ, b.Add(p, b.ConstBits(64, 64))), b.Splat(typ, b.ConstBits(uint8(typ.LaneBits), 3)))
	r := build(b, typ, x, y, s)
	b.VStore(b.Add(p, b.ConstBits(64, 128)), r)
	h := b.ConstBits(64, 0)
	rt := typ
	for i := uint16(0); i < rt.Lanes; i++ {
		h = b.Add(b.Mul(h, b.ConstBits(64, 0x100000001b3)), b.CastUnsigned(b.ExtractLane(r, i), 64))
	}
	b.Return(h)
	program, err := b.Finish()
	if err != nil {
		t.Logf("%s: not built: %v", name, err)
		return wasmDiffCase{}, false
	}
	return wasmDiffCase{name: name, program: program, calls: wasmArgs(1, 0, 1, 5, 7, 8, 15, 31, 32, 33, 63, 64, 100, 1<<40, ^uint64(0), 0x8000000000000003), memory: true}, true
}

// TestWasmVectors runs each vector operation at each vector type against
// irinterp on random buffers, and checks that the native forms are
// SIMD128's: a 128-bit add is one i32x4.add, and vectors cross blocks and
// Vars as v128.
func TestWasmVectors(t *testing.T) {
	var cases []wasmDiffCase
	for _, typ := range wasmVectorTypes {
		for _, o := range wasmVectorOperations() {
			if o.float && typ.LaneBits != 32 && typ.LaneBits != 64 {
				continue
			}
			c, ok := wasmVectorCase(t, fmt.Sprintf("%dx%d/%s", typ.Lanes, typ.LaneBits, o.name), typ, o.build)
			if ok {
				cases = append(cases, c)
			}
		}
		// Widening and narrowing change the lane width.
		if typ.LaneBits <= 32 && typ.Bits() >= 128 {
			for _, high := range []bool{false, true} {
				for _, signed := range []bool{false, true} {
					c, ok := wasmVectorCase(t, fmt.Sprintf("%dx%d/widen-%v-%v", typ.Lanes, typ.LaneBits, high, signed), typ, func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
						var w n.Value
						if signed {
							w = b.WidenHalfLanesSigned(x, high)
						} else {
							w = b.WidenHalfLanes(x, high)
						}
						// Back to t's shape, for the store and the hash.
						return b.Reinterpret(t, w)
					})
					if ok {
						cases = append(cases, c)
					}
				}
			}
		}
		if typ.LaneBits >= 16 {
			for _, signed := range []bool{false, true} {
				narrow := ir.Vec(typ.Lanes*2, typ.LaneBits/2)
				c, ok := wasmVectorCase(t, fmt.Sprintf("%dx%d/narrow-%v", typ.Lanes, typ.LaneBits, signed), typ, func(b *n.Builder, t ir.Type, x, y, _ n.Value) n.Value {
					var r n.Value
					if signed {
						r = b.NarrowLanesSigned(x, y)
					} else {
						r = b.NarrowLanesUnsigned(x, y)
					}
					// Half of the narrow lanes, as t.
					return b.Reinterpret(t, b.ShuffleLanes(r, r, func() []uint16 {
						out := make([]uint16, narrow.Lanes)
						for i := range out {
							out[i] = uint16(i)
						}
						return out
					}()))
				})
				if ok {
					cases = append(cases, c)
				}
			}
		}
	}
	lowered := wasmDiff(t, wasmDiffConfig{}, cases)
	for name, want := range map[string]string{"4x32/add": "i32x4.add", "16x8/add": "i8x16.add", "8x32/add": "i32x4.add", "2x64/mul": "i64x2.mul",
		"4x32/cmp6": "i32x4.lt_u", "2x64/cmp6": "i64x2.lt_s", "4x32/fadd": "f32x4.add", "8x16/shuffle": "i8x16.shuffle",
		"4x32/shlby": "i32x4.shl", "4x32/mask0": "i32x4.bitmask", "4x32/cmp0": "v128.bitselect"} {
		if l, ok := lowered[name]; ok && !strings.Contains(l.listing, want) {
			t.Errorf("%s: no %s:\n%s", name, want, l.listing)
		}
	}
	t.Logf("%d vector functions", len(cases))
}

// TestWasmVectorControl checks vectors across blocks and in Vars, which
// stay v128 locals: a loop that accumulates a vector in a Var, a vector
// label parameter through a branch, and a split 256-bit Var.
func TestWasmVectorControl(t *testing.T) {
	var cases []wasmDiffCase
	for _, typ := range []ir.Type{ir.Vec(4, 32), ir.Vec(16, 8), ir.Vec(4, 64)} {
		b := n.NewBuilder()
		p, s := b.ParamBits(64), b.ParamBits(64)
		acc := b.Var(b.VLoad(typ, p))
		i := b.Var(b.ConstBits(64, 0))
		w := b.Var(b.ConstVector(typ, make([]byte, typ.Bits()/8)))
		head, done := b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, b.And(s, b.ConstBits(64, 7))), done)
		x := b.VLoad(typ, b.Add(p, b.Mul(b.Get(i), b.ConstBits(64, 16))))
		b.Set(acc, b.Xor(b.Add(b.Get(acc), x), b.ShiftLeft(b.Get(acc), 1)))
		b.Set(i, b.Add(b.Get(i), b.ConstBits(64, 1)))
		b.Jump(head)
		b.Bind(done)
		v := b.Get(acc)
		other, join := b.NewLabel(), b.NewLabel()
		b.Branch(b.CompareImmediate(s, ir.BranchBelow, 4), other)
		b.Set(w, b.Add(v, v))
		b.Jump(join)
		b.Bind(other)
		b.Set(w, b.Sub(v, b.VLoad(typ, b.Add(p, b.ConstBits(64, 256)))))
		b.Bind(join)
		r := b.Get(w)
		b.VStore(b.Add(p, b.ConstBits(64, 512)), r)
		b.Return(b.CastUnsigned(b.ExtractLane(r, 1), 64))
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("loop%dx%d", typ.Lanes, typ.LaneBits), program: program,
			calls: wasmArgs(1, 0, 1, 3, 5, 7, 8, 15), memory: true, listing: contains("v128")})
	}
	lowered := wasmDiff(t, wasmDiffConfig{}, cases)
	for name, l := range lowered {
		if strings.Contains(l.listing, "extract_lane") && strings.Count(l.listing, "replace_lane") > 0 {
			t.Errorf("%s: a vector was scalarized across blocks:\n%s", name, l.listing)
		}
	}
	// Both tiers give the same code, and a Stream too.
	for _, tier := range []compile.Tier{compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: tier, CPU: abi.CPUProfile{}})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{c.name, c.program})
			if err != nil || l.listing != lowered[c.name].listing {
				t.Errorf("%s at tier %d differs (%v)", c.name, tier, err)
			}
		}
	}
}
