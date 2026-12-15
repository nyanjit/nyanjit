//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"errors"
	"math/rand"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func callCycleLeaf(t *testing.T, arity int) *execution.Code {
	b := n.NewBuilder()
	r := b.ConstBits(32, 0)
	for i := 0; i < arity; i++ {
		bits := uint8(32)
		if i == 0 {
			bits = uint8(unsafe.Sizeof(uintptr(0)) * 8)
		}
		a := b.ParamBits(bits)
		a = b.CastUnsigned(a, 32)
		if i > 0 {
			r = b.Add(r, b.Mul(a, b.ConstBits(32, uint64(2*i+3))))
		}
	}
	b.Return(b.CastUnsigned(r, 64))
	p, e := b.Finish()
	if e != nil {
		t.Fatal(e)
	}
	c, e := n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if e != nil {
		t.Fatal(e)
	}
	return c
}

// callCycleProgram keeps loop-carried Vars live across a six-argument C
// call, or an eight-argument one when wide is set. Select needs two literal registers, and the dynamic call target
// and mixed-width arguments leave little room to break a register cycle.
func callCycleProgram(seed int64, nv int, wide bool) (*ir.SealedProgram, error) {
	r := rand.New(rand.NewSource(seed))
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z0, w0, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	vs := []n.Var{b.Var(x), b.Var(y), b.Var(z0), b.Var(w0), b.Var(count)}
	for i := 5; i < nv; i++ {
		vs = append(vs, b.Var(b.Add(x, b.ConstBits(32, uint64(i)))))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	b.Jump(loop)
	b.Bind(loop)
	b.Branch(b.IsZero(b.Get(vs[4])), done)
	perm := r.Perm(nv - 5)
	a := b.Get(vs[5+perm[0]])
	z := b.Get(vs[5+perm[1]])
	c := b.Get(vs[4])
	args := []n.Value{ctx, b.Get(vs[0]), a, z, c, b.Select(c, b.ConstBits(32, 5), b.ConstBits(32, 1))}
	if wide {
		args = append(args, b.Select(b.Xor(c, b.ConstBits(32, 3)), b.ConstBits(32, 7), b.ConstBits(32, 11)), b.Select(b.Xor(c, b.ConstBits(32, 5)), b.ConstBits(32, 13), b.ConstBits(32, 17)))
	}
	got := b.CastUnsigned(b.CallC(b.Xor(ctx, b.ConstNative(0x5555)), args...), 32)
	// A fresh block reads the homes after the call instead of forwarding
	// a value read before the shuffle.
	after := b.NewLabel()
	b.Jump(after)
	b.Bind(after)
	b.Set(vs[5+perm[3]], b.Add(got, b.Get(vs[1])))
	for i, v := range vs {
		if i == 4 {
			b.Set(v, b.Sub(b.Get(v), b.ConstBits(32, 1)))
		} else {
			b.Set(v, b.Add(b.Get(v), b.ConstBits(32, uint64(i+1))))
		}
	}
	b.Jump(loop)
	b.Bind(done)
	sum := b.Get(vs[0])
	for _, v := range vs[1:] {
		sum = b.Add(sum, b.Get(v))
	}
	b.Return(sum)
	return b.Finish()
}

func TestCallCyclePreservesVarHomes(t *testing.T) { requireForeign(t); testCallCycleHomes(t, false) }

func TestCallCyclePreservesVarHomesEightArguments(t *testing.T) {
	requireForeign(t)
	if runtime.GOARCH == "amd64" {
		t.Skip("amd64 C entries accept at most six arguments")
	}
	testCallCycleHomes(t, true)
}

func testCallCycleHomes(t *testing.T, wide bool) {
	arity, seeds := 6, int64(32)
	if wide {
		arity, seeds = 8, 24
	}
	c := callCycleLeaf(t, arity)
	defer c.Close()
	addr, e := c.EntryAddress()
	if e != nil {
		t.Fatal(e)
	}
	// Live Vars force stack homes as well as preserved register homes.
	// Different permutations vary the parallel call moves without depending
	// on an assembly listing or a particular register name.
	for seed := int64(0); seed < seeds; seed++ {
		nv := 10 + int(seed%12)
		p, e := callCycleProgram(seed, nv, wide)
		if e != nil {
			t.Fatal(e)
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, harden := range []bool{false, true} {
				tg, e := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if e != nil {
					t.Fatal(e)
				}
				f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}, Harden: harden}
				u, e := compile.Lower(tg, p, f)
				if harden && !hardensControl() {
					if !errors.Is(e, compile.ErrUnsupported) {
						t.Fatalf("unsupported hardening control accepted: %v", e)
					}
					continue
				}
				if e != nil {
					t.Fatal(e)
				}
				tpl, e := u.Template()
				if e != nil {
					t.Fatal(e)
				}
				code, e := tpl.Bind(nil)
				if e != nil {
					t.Fatal(e)
				}
				defer code.Close()
				for _, in := range [][]uint64{{77, 9, 0x22fa0, 16, 31, 1}, {88, 11, 0x8765, 8, 17, 2}, {99, 0x12345678, 0x1234, 3, 2, 5}} {
					in[0] = uint64(addr) ^ 0x5555
					want, e := irinterp.Run(p, in, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) {
						var x uint64
						for i, a := range c.Args {
							if i == 0 {
								continue
							}
							x += a * uint64(2*i+3)
						}
						return x & 0xffffffff, nil
					}})
					if e != nil {
						t.Fatal(e)
					}
					got, _, e := code.CallPair(execution.Words(uintptr(in[0]), uint32(in[1]), uint32(in[2]), uint32(in[3]), uint32(in[4]), uint32(in[5]))...)
					if e != nil {
						t.Fatal(e)
					}
					if !want.Matches(uint64(got), 0) {
						t.Fatalf("seed=%d tier=%d harden=%v in=%x got=%x want=%v instructions=%d Vars=%d", seed, tier, harden, in, got, want, len(p.Clone().Instructions), len(p.Clone().Variables))
					}
				}
			}
		}
	}
}

// TestCallCycleSavedHomeFrame uses permutations where the extra cycle
// slot would cross a stack alignment boundary. Keep the frame bound loose
// in the direction of improvements to allocation.
func TestCallCycleSavedHomeFrame(t *testing.T) {
	compile.WithSSAPipeline(t)
	for _, tc := range []struct {
		arch  string
		seed  int64
		frame int
	}{{"loong64", 4, 224}, {"riscv64", 5, 256}} {
		t.Run(tc.arch, func(t *testing.T) {
			p, err := callCycleProgram(tc.seed, 10+int(tc.seed%12), false)
			if err != nil {
				t.Fatal(err)
			}
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: tc.arch, Tier: compile.TierOptimized})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Report().StackBytes(); got > tc.frame {
				t.Fatalf("cycle frame %d bytes, want at most %d", got, tc.frame)
			}
		})
	}
}
