//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineVectorControlRandom runs random programs that keep vectors
// in Vars across loops, diamonds and C calls, and reuse vectors defined
// before the loop, at both tiers, against the same program with
// VectorsOff, whose vectors are scalar lanes: the engine keeps them as
// native 128-bit pieces across blocks, keeps the loop's vector constants
// in pinned registers, and keeps the Vars in registers through loops
// that call (a yield block, an inner loop of calls, a call before the
// loop). The callee clobbers every caller-saved
// vector register, and the upper halves of the callee-saved ones, as C
// allows.
func TestBaselineVectorControlRandom(t *testing.T) {
	requireForeign(t)
	clobber := vectorClobberer(t)
	defer clobber.Close()
	callback, err := clobber.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	seeds := 240
	if testing.Short() {
		seeds = 60
	}
	failures := 0
	for seed := range seeds {
		r := rand.New(rand.NewSource(int64(seed)))
		g := newVectorProgramGen(r, rand.New(rand.NewSource(int64(seed)+1<<20)), rand.New(rand.NewSource(int64(seed)+2<<20)), callback)
		p, err := testFinishRaw(g.b)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, count := range []uintptr{1, 4} {
				want, wantBuf := g.run(t, p, compile.TargetSpec{Tier: tier, Vectors: compile.VectorsOff()}, count)
				got, gotBuf := g.run(t, p, compile.TargetSpec{Tier: tier}, count)
				if got != want || !slices.Equal(gotBuf, wantBuf) {
					if failures++; failures <= 10 {
						t.Errorf("seed %d %v %v count %d: result %#x, want %#x; memory equal %v", seed, g.typ, tier, count, got, want, slices.Equal(gotBuf, wantBuf))
					}
				}
			}
		}
	}
}

// vectorClobberer compiles a C function of x that keeps 30 vectors live,
// so it writes every vector register the engine allocates, and returns a
// lane of their combination.
func vectorClobberer(t *testing.T) *execution.Code {
	t.Helper()
	b := n.NewBuilder()
	x := b.CastUnsigned(b.ParamNative(), 32)
	typ := ir.Vec(4, 32)
	vs := make([]n.Value, 30)
	for k := range vs {
		vs[k] = b.Splat(typ, b.Add(x, b.ConstBits(32, uint64(k)*0x01010101)))
	}
	acc := vs[0]
	for _, v := range vs[1:] {
		acc = b.Xor(b.RotateLeft(acc, 1), v)
	}
	for _, v := range vs {
		acc = b.Add(acc, v)
	}
	b.Return(b.CastNative(b.ExtractLane(acc, 2)))
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

type vectorProgramGen struct {
	r        *rand.Rand
	b        *n.Builder
	typ      ir.Type
	size     int
	vars     []n.Var
	outer    []n.Value
	scalar   n.Var
	callback uintptr
	calls    bool
	slots    int // vectors in the buffer
	// consts draws, from its own source, the constants that the engine
	// pins (pinVectors): splats of constants, and vector constants that
	// repeat inside the loop and after it, after a call. seen holds their
	// bytes.
	consts *rand.Rand
	seen   [][]byte
}

// The loop shapes newVectorProgramGen draws, from a third source, when the
// program calls: a call before the loop, so the Vars enter it from their
// homes; an inner loop of calls that reads no vector; a yield block that
// calls before every fourth back edge.
const (
	shapeCallBefore = 1 << iota
	shapeInnerCalls
	shapeYield
)

var randomVectorTypes = []ir.Type{ir.Vec(16, 8), ir.Vec(8, 16), ir.Vec(4, 32), ir.Vec(2, 64), ir.Vec(8, 32), ir.Vec(4, 64)}

func newVectorProgramGen(r, consts, shapes *rand.Rand, callback uintptr) *vectorProgramGen {
	g := &vectorProgramGen{r: r, b: n.NewBuilder(), callback: callback, consts: consts}
	g.typ = randomVectorTypes[r.Intn(len(randomVectorTypes))]
	g.size = int(g.typ.Bits() / 8)
	g.calls = r.Intn(3) == 0
	b := g.b
	base, count := b.ParamNative(), b.ParamNative()
	at := func(k int) n.Value { return b.Add(base, b.ConstNative(uint64(k*g.size))) }
	nv, no := 1+r.Intn(6), r.Intn(4)
	if r.Intn(4) == 0 {
		// More vectors than registers: label parameters in slots.
		no = 30 + r.Intn(12)
	}
	g.slots = 2*nv + no + 4
	for k := range nv {
		g.vars = append(g.vars, b.Var(b.VLoad(g.typ, at(k))))
	}
	for k := range no {
		g.outer = append(g.outer, b.VLoad(g.typ, at(nv+k)))
	}
	g.scalar = b.Var(b.ConstBits(64, r.Uint64()))
	i := b.Var(count)
	shape := 0
	if g.calls {
		shape = shapes.Intn(8)
	}
	j := b.Var(b.ConstNative(0))
	if shape&shapeCallBefore != 0 {
		b.Set(g.scalar, b.Xor(b.Get(g.scalar), b.CastUnsigned(b.CallC(b.ConstNative(uint64(g.callback)), b.ConstNative(3)), 64)))
	}
	loop := b.NewLabel()
	b.Bind(loop)
	// A constant built where the loop starts, which every later block in
	// it and the returning block may read.
	head := g.constant()
	if consts.Intn(2) == 0 {
		v := g.vars[consts.Intn(len(g.vars))]
		b.Set(v, b.Add(b.Get(v), head))
	}
	g.statements(2+r.Intn(8), i, at, nv+no, 0)
	if shape&shapeInnerCalls != 0 {
		inner, done := b.NewLabel(), b.NewLabel()
		b.Set(j, b.ConstNative(0))
		b.Bind(inner)
		b.Branch(b.CompareImmediate(b.Get(j), ir.BranchAboveEqual, 2), done)
		b.Set(g.scalar, b.Add(b.Get(g.scalar), b.CastUnsigned(b.CallC(b.ConstNative(uint64(g.callback)), b.Get(j)), 64)))
		b.Set(j, b.Add(b.Get(j), b.ConstNative(1)))
		b.Jump(inner)
		b.Bind(done)
		g.statements(1+r.Intn(3), i, at, nv+no, 0)
	}
	next := b.Sub(b.Get(i), b.ConstNative(1))
	b.Set(i, next)
	if shape&shapeYield != 0 {
		slow, exit := b.NewLabel(), b.NewLabel()
		b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(3))), slow)
		b.Branch(b.Compare(b.Get(i), ir.BranchNotEqual, b.ConstNative(0)), loop)
		b.Jump(exit)
		b.Bind(slow)
		b.Set(g.scalar, b.RotateLeft(b.Xor(b.Get(g.scalar), b.CastUnsigned(b.CallC(b.ConstNative(uint64(g.callback)), b.Get(i)), 64)), 3))
		b.Branch(b.Compare(b.Get(i), ir.BranchNotEqual, b.ConstNative(0)), loop)
		b.Bind(exit)
	} else {
		b.Branch(b.Compare(next, ir.BranchNotEqual, b.ConstNative(0)), loop)
	}
	if consts.Intn(2) == 0 {
		// The returning block reads loop constants again, after a call
		// when the program calls: the head constant's own value, and a new
		// vector constant with a loop constant's bits.
		if g.calls {
			b.Set(g.scalar, b.Xor(b.Get(g.scalar), b.CastUnsigned(b.CallC(b.ConstNative(uint64(g.callback)), b.ConstNative(5)), 64)))
		}
		v := g.vars[consts.Intn(len(g.vars))]
		b.Set(v, b.Xor(b.Get(v), head))
		b.Set(v, b.Sub(b.Get(v), b.ConstVector(g.typ, g.seen[consts.Intn(len(g.seen))])))
	}
	for k, v := range g.vars {
		b.VStore(at(nv+no+4+k), b.Get(v))
	}
	b.Return(b.CastNative(b.Get(g.scalar)))
	return g
}

// constant returns a vector constant: a splat of a constant, or a vector
// constant, new or one the program already built.
func (g *vectorProgramGen) constant() n.Value {
	b, r := g.b, g.consts
	if len(g.seen) != 0 && r.Intn(2) == 0 {
		return b.ConstVector(g.typ, g.seen[r.Intn(len(g.seen))])
	}
	x := r.Uint64() >> (64 - g.typ.LaneBits)
	data := make([]byte, g.size)
	for k := range data {
		data[k] = byte(x >> (8 * (k % int(g.typ.LaneBits/8))))
	}
	g.seen = append(g.seen, data)
	if r.Intn(2) == 0 {
		return b.Splat(g.typ, b.ConstBits(g.typ.LaneBits, x))
	}
	return b.ConstVector(g.typ, data)
}

func (g *vectorProgramGen) pick() n.Var { return g.vars[g.r.Intn(len(g.vars))] }

// operand returns a vector to combine: a Var, a vector loaded before the
// loop, or a splat of the scalar Var.
func (g *vectorProgramGen) operand() n.Value {
	b := g.b
	if g.consts.Intn(4) == 0 {
		return g.constant()
	}
	switch k := g.r.Intn(5); {
	case k == 0 && len(g.outer) != 0:
		return g.outer[g.r.Intn(len(g.outer))]
	case k == 1:
		return b.Splat(g.typ, b.CastUnsigned(b.Get(g.scalar), g.typ.LaneBits))
	case k == 2:
		data := make([]byte, g.size)
		g.r.Read(data)
		return b.ConstVector(g.typ, data)
	}
	return b.Get(g.pick())
}

func (g *vectorProgramGen) statements(count int, i n.Var, at func(int) n.Value, stores, depth int) {
	b, r := g.b, g.r
	lanes := uint16(g.typ.Lanes)
	for range count {
		if g.consts.Intn(8) == 0 {
			// A Var takes a pinned constant itself: its home and the
			// loop's edges receive the pinned register.
			b.Set(g.pick(), g.constant())
		}
		switch k := r.Intn(17); k {
		case 15:
			// Integer minimum and maximum.
			x, y := b.Get(g.pick()), g.operand()
			switch r.Intn(4) {
			case 0:
				b.Set(g.pick(), b.MinSigned(x, y))
			case 1:
				b.Set(g.pick(), b.MinUnsigned(x, y))
			case 2:
				b.Set(g.pick(), b.MaxSigned(x, y))
			default:
				b.Set(g.pick(), b.MaxUnsigned(x, y))
			}
		case 16:
			// Saturating narrowing, viewed back as the program's type.
			if g.typ.LaneBits < 16 {
				continue
			}
			x, y := b.Get(g.pick()), g.operand()
			z := b.NarrowLanesSigned(x, y)
			if r.Intn(2) == 0 {
				z = b.NarrowLanesUnsigned(x, y)
			}
			b.Set(g.pick(), b.Reinterpret(g.typ, z))
		case 14:
			// Float lanes. A NaN lane's bits are unspecified, so NaN lanes
			// become zero (through a native mask) before they are kept.
			if g.typ.LaneBits < 32 {
				continue
			}
			x, y, w := b.Get(g.pick()), g.operand(), g.typ.LaneBits
			if r.Intn(2) == 0 {
				// Signed zeros, infinities, a NaN and values beyond the
				// integer ranges.
				edges := []float64{0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1), math.NaN(), 3e9, -3e9, 1e19, 0.75}
				data := make([]byte, g.size)
				for k := 0; k < len(data); k += int(w / 8) {
					e := edges[r.Intn(len(edges))]
					if w == 32 {
						binary.LittleEndian.PutUint32(data[k:], math.Float32bits(float32(e)))
					} else {
						binary.LittleEndian.PutUint64(data[k:], math.Float64bits(e))
					}
				}
				y = b.ConstVector(g.typ, data)
				switch r.Intn(3) {
				case 0:
					x, y = y, x
				case 1:
					// Both edges: opposite zeros and two NaNs meet.
					r.Shuffle(len(data)/int(w/8), func(i, j int) {
						k, l := i*int(w/8), j*int(w/8)
						for m := range int(w / 8) {
							data[k+m], data[l+m] = data[l+m], data[k+m]
						}
					})
					x = b.ConstVector(g.typ, data)
				}
			}
			var z n.Value
			float := true
			switch r.Intn(10) {
			case 0:
				z = b.FAdd(x, y)
			case 1:
				z = b.FSub(x, y)
			case 2:
				z = b.FMul(x, b.FAdd(y, x))
			case 3:
				z = b.FDiv(x, y)
			case 4:
				z = b.FMin(x, y)
			case 5:
				z = b.FMax(x, y)
			case 6:
				z = b.FSqrt(x)
			case 7:
				z = b.FFromSigned(x, w)
				if r.Intn(2) == 0 {
					z = b.FFromUnsigned(x, w)
				}
			case 8:
				z, float = b.FToSignedWith(ir.ConversionSaturate, x, w), false
			default:
				z, float = b.FToUnsignedWith(ir.ConversionSaturate, x, w), false
			}
			if float {
				z = b.SelectLanes(b.VFCompare(z, ir.FloatUnordered, z), b.ConstVector(g.typ, make([]byte, g.size)), z)
			}
			b.Set(g.pick(), z)
		case 12:
			// A compare whose mask selects lanes or becomes a vector.
			x, y := b.Get(g.pick()), g.operand()
			m := b.VCompare(x, ir.BranchCondition(r.Intn(int(ir.BranchAbove)+1)), y)
			if g.typ.LaneBits >= 32 && r.Intn(2) == 0 {
				f := ir.Vec(g.typ.Lanes, g.typ.LaneBits)
				m = b.VFCompare(b.Reinterpret(f, x), ir.FloatCondition(r.Intn(int(ir.FloatUnorderedEqual)+1)), b.Reinterpret(f, y))
			}
			if r.Intn(2) == 0 {
				b.Set(g.pick(), b.SelectLanes(m, x, b.Get(g.pick())))
			} else {
				b.Set(g.pick(), b.Xor(b.MaskVector(g.typ, m), y))
			}
		case 13:
			m := b.VCompare(b.Get(g.pick()), ir.BranchCondition(r.Intn(int(ir.BranchAbove)+1)), g.operand())
			b.Set(g.scalar, b.Add(b.Get(g.scalar), b.CastUnsigned(b.MaskBits(m), 64)))
		case 10:
			// A shuffle of two vectors: interleaves, rotations, broadcasts
			// and arbitrary patterns.
			lanes := make([]uint16, lanes)
			pattern := r.Intn(3)
			for i := range lanes {
				switch pattern {
				case 0:
					lanes[i] = uint16(r.Intn(2 * len(lanes)))
				case 1:
					lanes[i] = uint16((i + 3) % (2 * len(lanes)))
				default:
					lanes[i] = uint16(i/2 + len(lanes)*(i%2))
				}
			}
			b.Set(g.pick(), b.ShuffleLanes(b.Get(g.pick()), g.operand(), lanes))
		case 11:
			if g.typ.LaneBits > 32 {
				continue
			}
			v := b.Get(g.pick())
			var w n.Value
			if r.Intn(2) == 0 {
				w = b.WidenHalfLanes(v, r.Intn(2) == 0)
			} else {
				w = b.WidenHalfLanesSigned(v, r.Intn(2) == 0)
			}
			b.Set(g.pick(), b.Reinterpret(g.typ, w))
		case 8:
			// A swap: a parallel-move cycle where both stay in registers.
			x, y := g.pick(), g.pick()
			a, c := b.Get(x), b.Get(y)
			b.Set(x, c)
			b.Set(y, a)
		case 9:
			// Gets still read after their Var changes.
			x := g.pick()
			a, c := b.Get(x), b.Get(x)
			b.Set(x, b.Add(a, g.operand()))
			b.Set(g.pick(), b.Xor(a, b.Get(x)))
			b.Set(g.pick(), b.Sub(c, a))
		case 0, 1:
			x, y := b.Get(g.pick()), g.operand()
			var z n.Value
			switch r.Intn(5) {
			case 0:
				z = b.Add(x, y)
			case 1:
				z = b.Sub(x, y)
			case 2:
				z = b.Xor(x, y)
			case 3:
				z = b.And(x, b.Or(y, x))
			default:
				z = b.Mul(x, y)
			}
			b.Set(g.pick(), z)
		case 2:
			x := b.Get(g.pick())
			c := uint8(r.Intn(int(g.typ.LaneBits)))
			switch r.Intn(4) {
			case 0:
				x = b.ShiftLeft(x, c)
			case 1:
				x = b.ShiftRight(x, c)
			case 2:
				x = b.ShiftRightArithmetic(x, c)
			default:
				x = b.RotateLeft(x, c)
			}
			b.Set(g.pick(), x)
		case 3:
			if depth > 1 {
				continue
			}
			other, join := b.NewLabel(), b.NewLabel()
			b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(1))), other)
			g.statements(1+r.Intn(3), i, at, stores, depth+1)
			b.Jump(join)
			b.Bind(other)
			g.statements(1+r.Intn(3), i, at, stores, depth+1)
			b.Bind(join)
		case 4:
			if !g.calls {
				continue
			}
			lane := b.CastNative(b.CastUnsigned(b.ExtractLane(b.Get(g.pick()), uint16(r.Intn(int(lanes)))), 64))
			b.Set(g.scalar, b.Xor(b.Get(g.scalar), b.CastUnsigned(b.CallC(b.ConstNative(uint64(g.callback)), lane), 64)))
		case 5:
			v := g.pick()
			b.Set(v, b.InsertLane(b.Get(v), uint16(r.Intn(int(lanes))), b.CastUnsigned(b.Get(g.scalar), g.typ.LaneBits)))
		case 6:
			b.VStore(at(stores+r.Intn(4)), b.Get(g.pick()))
		default:
			lane := b.CastUnsigned(b.ExtractLane(b.Get(g.pick()), uint16(r.Intn(int(lanes)))), 64)
			b.Set(g.scalar, b.Add(b.RotateLeft(b.Get(g.scalar), 7), lane))
		}
	}
}

// run compiles p for spec and runs it on a fresh buffer.
func (g *vectorProgramGen) run(t *testing.T, p *ir.Program, spec compile.TargetSpec, count uintptr) (uintptr, []byte) {
	t.Helper()
	buf := make([]byte, g.slots*g.size)
	for k := range buf {
		buf[k] = byte(k*131 + 29)
	}
	code, err := n.Compile(p, spec, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}})
	if err != nil {
		t.Fatalf("%v: %v", spec, err)
	}
	defer code.Close()
	got, err := code.Call(execution.Words(uintptr(unsafe.Pointer(&buf[0])), count)...)
	if err != nil {
		t.Fatal(fmt.Errorf("%v: %w", spec, err))
	}
	return got, buf
}
