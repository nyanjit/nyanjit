//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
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
