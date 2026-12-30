//go:build (linux || (darwin && arm64)) && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64) && go1.26 && !go1.28 && !nyanjit_no_split_prologue

package varfuzz

import (
	"math"
	"math/rand"
	"reflect"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

//go:noinline
func multiFuzzCallee(a uint64, b uint32, c int16) (uint64, int8, float64, uint32, uint16) {
	maybeGC()
	return a ^ uint64(b)<<7, int8(c) - int8(a), float64(int64(a)) * 0.5, b + uint32(c), uint16(a >> 9)
}

var multiFuzzSignature = abi.Signature{
	Params:  []abi.Word{{Bits: 64}, {Bits: 32}, {Kind: abi.WordSigned, Bits: 16}},
	Results: []abi.Word{{Bits: 64}, {Kind: abi.WordSigned, Bits: 8}, {Kind: abi.WordFloat, Bits: 64}, {Bits: 32}, {Bits: 16}},
}

// TestMultiResultFuzz generates Go-ABI functions that call a Go function of
// five result words and return a random choice of values derived from its
// results and their parameters, two to six words of random widths and
// kinds, from one or two returns, and compares every result word, which
// Code.CallResults reads, with the interpreter's (Options.CallResults), at
// both tiers.
func TestMultiResultFuzz(t *testing.T) {
	seeds := 200
	if testing.Short() {
		seeds = 40
	}
	if s := strconv.IntSize; s == 32 {
		seeds /= 2
	}
	callee := uint64(reflect.ValueOf(multiFuzzCallee).Pointer())
	calls := func(c irinterp.Call) ([]uint64, error) {
		r0, r1, r2, r3, r4 := multiFuzzCallee(c.Args[0], uint32(c.Args[1]), int16(c.Args[2]))
		return []uint64{r0, uint64(uint8(r1)), math.Float64bits(r2), uint64(r3), uint64(r4)}, nil
	}
	f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	for seed := range seeds {
		rng := rand.New(rand.NewSource(int64(seed)))
		count := 2 + rng.Intn(5)
		results := make([]abi.Word, count)
		kinds := []abi.Word{{Bits: 8}, {Kind: abi.WordSigned, Bits: 16}, {Bits: 32}, {Kind: abi.WordSigned, Bits: 64}, {Bits: 64}, {Kind: abi.WordFloat, Bits: 64}}
		for k := range results {
			results[k] = kinds[rng.Intn(len(kinds))]
		}
		branch := rng.Intn(2) == 0
		picks := make([][2]int, 2*count)
		for k := range picks {
			picks[k] = [2]int{rng.Intn(8), rng.Intn(8)}
		}
		build := func(b *n.Builder) {
			x, y := b.ParamBits(64), b.ParamBits(32)
			v := b.Call(abi.Go, b.ConstNative(uint64(callee)), multiFuzzSignature, x, y, b.CastUnsigned(y, 16))
			pool := []n.Value{v[0], b.CastUnsigned(v[1], 64), v[2], b.CastUnsigned(v[3], 64), b.CastUnsigned(v[4], 64), x, b.CastUnsigned(y, 64), b.Add(v[0], x)}
			values := func(offset int) []n.Value {
				out := make([]n.Value, count)
				for k, w := range results {
					p := picks[offset+k]
					x := b.Xor(pool[p[0]], b.Mul(pool[p[1]], b.Const(uint64(2*k+1))))
					if w.Bits < 64 {
						x = b.CastUnsigned(x, w.Bits)
					}
					out[k] = x
				}
				return out
			}
			b.Results(results...)
			if branch {
				other := b.NewLabel()
				b.Branch(b.Compare(b.And(x, b.Const(1)), ir.BranchEqual, b.Const(0)), other)
				b.Return(values(count)...)
				b.Bind(other)
			}
			b.Return(values(0)...)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			b := n.NewBuilder()
			build(b)
			p, err := b.Finish()
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			unit, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("seed %d tier %d: %v", seed, tier, err)
			}
			template, err := unit.Template()
			if err != nil {
				t.Fatalf("seed %d tier %d: %v", seed, tier, err)
			}
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatalf("seed %d tier %d: %v", seed, tier, err)
			}
			native := count
			if strconv.IntSize == 32 {
				for _, w := range results {
					if w.Bits == 64 {
						native++
					}
				}
			}
			for in := range 4 {
				a, c := rng.Uint64(), uint64(rng.Uint32())
				if in == 0 {
					a |= 1
				}
				raw := make([]uintptr, native)
				if err := code.CallResults(raw, execution.Words(a, uint32(c))...); err != nil {
					t.Fatalf("seed %d tier %d: %v", seed, tier, err)
				}
				want, err := irinterp.Run(p, []uint64{a, c}, &irinterp.Options{CallResults: calls})
				if err != nil {
					t.Fatalf("seed %d: interpreter: %v", seed, err)
				}
				expected := want.Values
				if expected == nil {
					// Two 64-bit words are the interpreter's 128-bit pair.
					expected = []uint64{want.Lo, want.Hi}
				}
				k := 0
				for i, w := range results {
					got := uint64(raw[k])
					k++
					if w.Bits == 64 && strconv.IntSize == 32 {
						got |= uint64(raw[k]) << 32
						k++
					}
					if w.Bits < 64 {
						got &= 1<<w.Bits - 1
					}
					if !want.Unspecified && got != expected[i] {
						t.Fatalf("seed %d tier %d input %#x %#x: result %d (%+v) native %#x, interpreter %#x", seed, tier, a, c, i, w, got, expected[i])
					}
				}
			}
			code.Close()
		}
	}
}
