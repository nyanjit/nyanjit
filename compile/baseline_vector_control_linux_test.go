//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"slices"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestBaselineVectorLoops runs loops that keep vectors in Vars and reuse
// vectors defined before the loop (threaded through label parameters),
// with enough of them live to spill, at both tiers against the IR
// interpreter: the engine keeps them as native 128-bit pieces across
// blocks.
func TestBaselineVectorLoops(t *testing.T) {
	for _, typ := range []ir.Type{ir.Vec(4, 32), ir.Vec(16, 8), ir.Vec(8, 16), ir.Vec(2, 64), ir.Vec(8, 32)} {
		for _, live := range []int{1, 4, 20} {
			p := vectorLoopProgram(t, typ, live)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				name := fmt.Sprintf("%v/%d/%v", typ, live, tier)
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, count := range []uint64{1, 2, 7} {
					want, got := vectorLoopBuffer(live, typ), vectorLoopBuffer(live, typ)
					r, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(&want[0]))), count}, nil)
					if err != nil {
						t.Fatal(err)
					}
					result, err := code.Call(uintptr(unsafe.Pointer(&got[0])), uintptr(count))
					if err != nil {
						t.Fatal(err)
					}
					if uint64(result) != r.Lo {
						t.Errorf("%s count %d: result %#x, want %#x", name, count, result, r.Lo)
					}
					for i := range want {
						if got[i] != want[i] {
							t.Errorf("%s count %d: byte %d = %#x, want %#x", name, count, i, got[i], want[i])
							break
						}
					}
				}
				code.Close()
			}
		}
	}
}

func vectorLoopBuffer(live int, typ ir.Type) []byte {
	out := make([]byte, (live+2)*int(typ.Bits()/8))
	for i := range out {
		out[i] = byte(i*37 + 11)
	}
	return out
}

// vectorLoopProgram loads live vectors before a loop, keeps an accumulator
// in a Var, and folds every loaded vector into it on each of count
// iterations; it stores the accumulator after the loads and returns one
// of its lanes.
func vectorLoopProgram(t *testing.T, typ ir.Type, live int) *ir.SealedProgram {
	t.Helper()
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	size := uint64(typ.Bits() / 8)
	base := must(b.ParamBits(64))
	count := must(b.ParamBits(64))
	at := func(k int) builder.Value {
		return must(b.Add(base, must(b.ConstBits(64, uint64(k)*size))))
	}
	loaded := make([]builder.Value, live)
	for k := range loaded {
		loaded[k] = must(b.VLoad(typ, at(k)))
	}
	acc, err := b.Var(must(b.VLoad(typ, at(live))))
	do(err)
	i, err := b.Var(count)
	do(err)
	loop := b.NewLabel()
	do(b.Bind(loop))
	a := must(b.Get(acc))
	for k, x := range loaded {
		switch k % 3 {
		case 0:
			a = must(b.Add(a, x))
		case 1:
			a = must(b.Xor(a, x))
		default:
			a = must(b.Sub(a, x))
		}
	}
	a = must(b.RotateLeft(a, 3))
	do(b.Set(acc, a))
	next := must(b.Sub(must(b.Get(i)), must(b.ConstBits(64, 1))))
	do(b.Set(i, next))
	pred, err := b.CompareImmediate(next, ir.BranchNotEqual, 0)
	do(err)
	do(b.Branch(pred, loop))
	final := must(b.Get(acc))
	do(b.VStore(at(live+1), final))
	do(b.Return(must(b.CastUnsigned(must(b.ExtractLane(final, 1)), 64))))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestBaselineShufflePressure runs a general two-source byte shuffle, or a
// mask packing, while 31 vectors are live, at both tiers, against the IR
// interpreter: NEON builds the shuffle's index table, and packs the mask,
// in V30, which the engine then must not allocate.
func TestBaselineShufflePressure(t *testing.T) {
	typ := ir.Vec(16, 8)
	lanes := []uint16{0x0f, 0x18, 0x01, 0x1a, 0x03, 0x0a, 0x11, 0x03, 0x1c, 0x13, 0x05, 0x00, 0x17, 0x0e, 0x07, 0x12}
	for _, shape := range []struct {
		live int
		mask bool
	}{{8, false}, {29, false}, {31, false}, {8, true}, {31, true}} {
		live := shape.live
		b := n.NewBuilder()
		base := b.ParamNative()
		vs := make([]n.Value, live)
		for k := range vs {
			vs[k] = b.VLoad(typ, b.Add(base, b.ConstNative(uintptr(16*k))))
		}
		var acc n.Value
		if shape.mask {
			bits := b.MaskBits(b.VCompare(vs[0], ir.BranchBelow, vs[1]))
			acc = b.Splat(typ, b.CastUnsigned(bits, 8))
		} else {
			acc = b.ShuffleLanes(vs[0], vs[1], lanes)
		}
		for _, v := range vs {
			acc = b.Add(b.Xor(acc, v), v)
		}
		b.VStore(base, acc)
		b.Return(b.ConstNative(0))
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			// The listing re-renders the shuffle, from the unit alone.
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := u.Listing(); err != nil {
				t.Errorf("%d live, %v: listing: %v", live, tier, err)
			}
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			want, got := vectorLoopBuffer(live, typ), vectorLoopBuffer(live, typ)
			if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(&want[0])))}, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := code.Call(uintptr(unsafe.Pointer(&got[0]))); err != nil {
				t.Fatal(err)
			}
			code.Close()
			if !slices.Equal(got[:16], want[:16]) {
				t.Errorf("%d live, %v: % x, want % x", live, tier, got[:16], want[:16])
			}
		}
	}
}
