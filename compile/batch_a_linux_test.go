//go:build linux

package compile_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBatchALoop runs a loop over Wasm SIMD's hot shapes through the batch A
// Builder methods: f32x4 multiply-add in a vector Var, u8 to u16 widening
// and saturating narrowing, i32x4 signed maximum, a reinterpretation, and
// float compares selecting lanes; at both tiers, with native vectors and
// with VectorsOff, against the IR interpreter.
func TestBatchALoop(t *testing.T) {
	f4, i4, u16, u8 := ir.Vec(4, 32), ir.Vec(4, 32), ir.Vec(8, 16), ir.Vec(16, 8)
	b := n.NewBuilder()
	base, count := b.ParamNative(), b.ParamNative()
	at := func(k int) n.Value { return b.Add(base, b.ConstNative(uint64(16*k))) }
	acc := b.Var(b.VLoad(f4, at(0)))
	best := b.Var(b.VLoad(i4, at(1)))
	bytes := b.Var(b.VLoad(u8, at(2)))
	i := b.Var(count)
	loop := b.NewLabel()
	b.Bind(loop)
	x, y := b.VLoad(f4, at(3)), b.VLoad(f4, at(4))
	sum := b.FAdd(b.FMul(x, y), b.Get(acc))
	// Keep lanes finite: clamp each to [-1e6, 1e6].
	limit := b.Reinterpret(f4, b.Splat(i4, b.ConstBits(32, uint64(math.Float32bits(1e6)))))
	sum = b.FMax(b.FMin(sum, limit), b.FSub(b.Reinterpret(f4, b.Splat(i4, b.ConstBits(32, 0))), limit))
	b.Set(acc, b.SelectLanes(b.VFCompare(sum, ir.FloatLess, b.Get(acc)), b.Get(acc), sum))
	b.Set(best, b.MaxSigned(b.Get(best), b.Reinterpret(i4, sum)))
	v := b.Get(bytes)
	low, high := b.WidenHalfLanes(v, false), b.WidenHalfLanes(v, true)
	low = b.Add(low, b.Splat(u16, b.ConstBits(16, 200)))
	high = b.Sub(high, b.Splat(u16, b.ConstBits(16, 100)))
	b.Set(bytes, b.Xor(b.NarrowLanesUnsigned(low, high), b.Reinterpret(u8, b.MinUnsigned(b.Get(best), b.Reinterpret(i4, v)))))
	next := b.Sub(b.Get(i), b.ConstNative(1))
	b.Set(i, next)
	b.Branch(b.Compare(next, ir.BranchNotEqual, b.ConstNative(0)), loop)
	b.VStore(at(5), b.Get(acc))
	b.VStore(at(6), b.Get(best))
	b.VStore(at(7), b.Get(bytes))
	b.Return(b.CastNative(b.ExtractLane(b.FToSignedWith(ir.ConversionSaturate, b.Get(acc), 32), 1)))
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	buffer := func() []byte {
		out := onHeap(make([]byte, 8*16))
		for k := range out {
			out[k] = byte(k*91 + 7)
		}
		for k := range 4 {
			binary.LittleEndian.PutUint32(out[k*4:], math.Float32bits(float32(k)-1.5))
			binary.LittleEndian.PutUint32(out[48+k*4:], math.Float32bits(float32(k)*0.75+0.5))
			binary.LittleEndian.PutUint32(out[64+k*4:], math.Float32bits(2-float32(k)))
		}
		return out
	}
	for _, count := range []uint64{1, 3, 8} {
		want := buffer()
		r, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(&want[0]))), count}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range []compile.TargetSpec{{Tier: compile.TierBaseline}, {}, {Tier: compile.TierBaseline, Vectors: compile.VectorsOff()}, {Vectors: compile.VectorsOff()}} {
			code, err := n.Compile(p, spec, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%v: %v", spec, err)
			}
			got := buffer()
			result, err := code.Call(uintptr(unsafe.Pointer(&got[0])), uintptr(count))
			code.Close()
			if err != nil {
				t.Fatal(err)
			}
			if uint64(result)&0xffffffff != r.Lo&0xffffffff || !slices.Equal(got, want) {
				t.Errorf("%v count %d: result %#x, want %#x; memory equal %v", spec, count, result, r.Lo, slices.Equal(got, want))
			}
		}
	}
}

// TestBatchABuilderRejects checks the batch A Builder methods' shape rules.
func TestBatchABuilderRejects(t *testing.T) {
	f4, i8 := ir.Vec(4, 32), ir.Vec(16, 8)
	for name, build := range map[string]func(b *builder.Builder, x, y builder.Value) error{
		"Reinterpret to another width": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.Reinterpret(ir.Vec(2, 32), x)
			return err
		},
		"FMin of byte lanes": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.FMin(y, y)
			return err
		},
		"MinSigned of two types": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.MinSigned(x, y)
			return err
		},
		"VFCompare of byte lanes": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.VFCompare(y, ir.FloatLess, y)
			return err
		},
		"VFCompare condition": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.VFCompare(x, ir.FloatUnorderedEqual+1, x)
			return err
		},
		"MaskVector lane count": func(b *builder.Builder, x, y builder.Value) error {
			m, err := b.VFCompare(x, ir.FloatLess, x)
			if err != nil {
				return nil
			}
			_, err = b.MaskVector(i8, m)
			return err
		},
		"SelectLanes lane count": func(b *builder.Builder, x, y builder.Value) error {
			m, err := b.VFCompare(x, ir.FloatLess, x)
			if err != nil {
				return nil
			}
			_, err = b.SelectLanes(m, y, y)
			return err
		},
		"NarrowLanesSigned of bytes": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.NarrowLanesSigned(y, y)
			return err
		},
		"WidenHalfLanes of 64-bit lanes": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.WidenHalfLanes(must2(b.Reinterpret(ir.Vec(2, 64), x)), false)
			return err
		},
		"FFromSigned to another width": func(b *builder.Builder, x, y builder.Value) error {
			_, err := b.FFromSigned(x, 64)
			return err
		},
	} {
		b := builder.NewBuilder()
		address, err := b.ParamNative()
		if err != nil {
			t.Fatal(err)
		}
		x, _ := b.VLoad(f4, address)
		y, _ := b.VLoad(i8, address)
		if err := build(b, x, y); !errors.Is(err, builder.ErrInvalidFunction) {
			t.Errorf("%s: %v, want ErrInvalidFunction", name, err)
		}
	}
}

func must2(v builder.Value, err error) builder.Value { return v }

// TestBatchAFloatLaneEdges runs every float lane operation on every pair of
// edge values (signed zeros, infinities, NaN, integer range limits) at both
// tiers inside a loop, so the engine lowers them natively where it can,
// against the IR interpreter. NaN results become zero lanes, since their
// bits are unspecified.
func TestBatchAFloatLaneEdges(t *testing.T) {
	edges := []float64{0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1), math.NaN(), 1.5, -2.5, 3e9, -3e9, 1e19, -1e19, 2147483520, 4294967040}
	ops := []ir.Opcode{ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax, ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned}
	for _, w := range []uint8{32, 64} {
		typ := ir.Vec(128/uint16(w), w)
		for _, o := range ops {
			b := n.NewBuilder()
			base, count := b.ParamNative(), b.ParamNative()
			i := b.Var(count)
			loop := b.NewLabel()
			b.Bind(loop)
			x, y := b.VLoad(typ, base), b.VLoad(typ, b.Add(base, b.ConstNative(16)))
			var z n.Value
			float := true
			switch o {
			case ir.OpFAdd:
				z = b.FAdd(x, y)
			case ir.OpFSub:
				z = b.FSub(x, y)
			case ir.OpFMul:
				z = b.FMul(x, y)
			case ir.OpFDiv:
				z = b.FDiv(x, y)
			case ir.OpFMin:
				z = b.FMin(x, y)
			case ir.OpFMax:
				z = b.FMax(x, y)
			case ir.OpFSqrt:
				z = b.FSqrt(x)
			case ir.OpFFromSigned:
				z = b.FFromSigned(x, w)
			case ir.OpFFromUnsigned:
				z = b.FFromUnsigned(x, w)
			case ir.OpFToSigned:
				z, float = b.FToSignedWith(ir.ConversionSaturate, x, w), false
			default:
				z, float = b.FToUnsignedWith(ir.ConversionSaturate, x, w), false
			}
			if float {
				z = b.SelectLanes(b.VFCompare(z, ir.FloatUnordered, z), b.ConstVector(typ, make([]byte, 16)), z)
			}
			b.VStore(b.Add(base, b.ConstNative(32)), z)
			next := b.Sub(b.Get(i), b.ConstNative(1))
			b.Set(i, next)
			b.Branch(b.Compare(next, ir.BranchNotEqual, b.ConstNative(0)), loop)
			b.Return(b.ConstNative(0))
			p, err := testFinishRaw(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatalf("%v %v: %v", o, tier, err)
				}
				lanes := int(typ.Lanes)
				// Every (x, y) pair of edges, lanes pairs per run.
				var pairs [][2]float64
				for _, a := range edges {
					for _, c := range edges {
						pairs = append(pairs, [2]float64{a, c})
					}
				}
				for k := 0; k < len(pairs); k += lanes {
					buffer := func() []byte {
						out := make([]byte, 48)
						for j := range lanes {
							pair := pairs[(k+j)%len(pairs)]
							for v := range 2 {
								if w == 32 {
									binary.LittleEndian.PutUint32(out[16*v+4*j:], math.Float32bits(float32(pair[v])))
								} else {
									binary.LittleEndian.PutUint64(out[16*v+8*j:], math.Float64bits(pair[v]))
								}
							}
						}
						return out
					}
					want, got := buffer(), buffer()
					if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(&want[0]))), 1}, nil); err != nil {
						t.Fatal(err)
					}
					if _, err := code.Call(uintptr(unsafe.Pointer(&got[0])), 1); err != nil {
						t.Fatal(err)
					}
					if !slices.Equal(got, want) {
						t.Errorf("%v of %d-bit lanes, %v, pairs %v: % x, want % x", o, w, tier, pairs[k:min(k+lanes, len(pairs))], got[32:], want[32:])
					}
				}
				code.Close()
			}
		}
	}
}

// TestBatchAStraightLine exercises vector legalization without a loop or Var
// forcing the engine. Both tiers must match the interpreter.
func TestBatchAStraightLine(t *testing.T) {
	requireForeign(t)
	for _, width := range []uint8{8, 16, 32, 64} {
		shape := ir.Vec(128/uint16(width), width)
		type vectorCase struct {
			name string
			op   ir.Opcode
			make func(*n.Builder, n.Value, n.Value) n.Value
		}
		cases := []vectorCase{
			{"min-s", ir.OpMinSigned, (*n.Builder).MinSigned},
			{"max-u", ir.OpMaxUnsigned, (*n.Builder).MaxUnsigned},
			{"compare-select", ir.OpSelect, func(b *n.Builder, x, y n.Value) n.Value {
				return b.SelectLanes(b.VCompare(x, ir.BranchLess, y), x, y)
			}},
			{"left", ir.OpShiftLeft, func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftLeft(x, 3) }},
			{"arithmetic-right", ir.OpShiftRightArithmetic, func(b *n.Builder, x, _ n.Value) n.Value {
				return b.ShiftRightArithmetic(x, 3)
			}},
			{"reinterpret", ir.OpVReinterpret, func(b *n.Builder, x, _ n.Value) n.Value {
				to := uint8(8)
				if width == to {
					to = 32
				}
				return b.Reinterpret(ir.Vec(128/uint16(to), to), x)
			}},
		}
		if width > 8 {
			cases = append(cases, vectorCase{"narrow-s", ir.OpVNarrowSigned, (*n.Builder).NarrowLanesSigned})
		}
		if width >= 32 {
			cases = append(cases,
				vectorCase{"float-add", ir.OpFAdd, (*n.Builder).FAdd},
				vectorCase{"from-signed", ir.OpFFromSigned, func(b *n.Builder, x, _ n.Value) n.Value { return b.FFromSigned(x, width) }},
				vectorCase{"to-signed", ir.OpFToSigned, func(b *n.Builder, x, _ n.Value) n.Value {
					return b.FToSignedWith(ir.ConversionSaturate, x, width)
				}},
			)
		}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%s/%d", tc.name, width), func(t *testing.T) {
				b := n.NewBuilder()
				base := b.ParamNative()
				at := func(k uint64) n.Value { return b.Add(base, b.ConstNative(k)) }
				x, y := b.VLoad(shape, base), b.VLoad(shape, at(16))
				b.VStore(at(32), tc.make(b, x, y))
				b.Return(b.ConstNative(0))
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				fn := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
				buffer := func(seed byte) []byte {
					data := onHeap(make([]byte, 48))
					for k := range data {
						data[k] = byte(k*91+7) ^ seed
					}
					if tc.op == ir.OpFAdd || tc.op == ir.OpFToSigned {
						for k := 0; k < 32; k += int(width / 8) {
							v := float64(int(seed)+k-128) * 0.125
							if width == 32 {
								binary.LittleEndian.PutUint32(data[k:], math.Float32bits(float32(v)))
							} else {
								binary.LittleEndian.PutUint64(data[k:], math.Float64bits(v))
							}
						}
					}
					return data
				}
				var baseline abi.VectorLowering
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					unit, err := compile.Lower(target, p, fn)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, op := range unit.Report().VectorOperations() {
						if ir.Opcode(op.Operation) != tc.op {
							continue
						}
						found = true
						t.Logf("tier %d: %v", tier, op.Lowering)
						if tier == compile.TierBaseline {
							baseline = op.Lowering
						} else if baseline != abi.Scalarized && op.Lowering == abi.Scalarized && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") != "ssa" {
							t.Errorf("optimized tier scalarized a baseline native operation")
						}
					}
					if !found {
						t.Fatal("missing vector operation report")
					}
					tmpl, err := unit.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tmpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					for _, seed := range []byte{0, 1, 64, 127, 255} {
						want, got := buffer(seed), buffer(seed)
						if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(&want[0])))}, nil); err != nil {
							t.Fatal(err)
						}
						if _, err := code.Call(uintptr(unsafe.Pointer(&got[0]))); err != nil {
							t.Fatal(err)
						}
						if !slices.Equal(got, want) {
							t.Errorf("tier %d seed %d: %x, want %x", tier, seed, got[32:], want[32:])
						}
					}
					code.Close()
				}
			})
		}
	}
}
