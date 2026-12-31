//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"errors"
	"fmt"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// deadSetCallees are the C functions deadSetProgram calls: f(x) = 3x + 1,
// and g(p) = 5*p[0] + 7, which reads a word through its argument.
func deadSetModel(c irinterp.Call, f uint64) uint64 {
	if c.Target == f {
		return 3*c.Args[0] + 1
	}
	return 5*(*(*uint64)(unsafe.Add(nil, uintptr(c.Args[0])))) + 7
}

// deadSetProgram builds a pseudo-random function of (x, y, f, g) from seed
// whose few Vars weigh enough, inside a loop, to be pinned, and are set in
// many blocks. Its Sets are often dead in their blocks: followed by another
// Set of the Var, or last while the Var is not live out. Others look dead
// in their block but are read on a later path: by one arm of a branch, the
// next iteration through the back edge, or after a call. One region stores
// a Var's value to a stack local whose address g reads.
func deadSetProgram(seed uint64) func(*n.Builder) {
	return func(b *n.Builder) {
		rng := seed*0x9e3779b97f4a7c15 + 0x6a09e667f3bcc909
		next := func(m int) int {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			return int(rng>>33) % m
		}
		x, y, f, g := b.Param(), b.Param(), b.ParamNative(), b.ParamNative()
		count := 2 + next(6)
		vs := make([]n.Var, count)
		for k := range vs {
			vs[k] = b.Var(b.Const(uint64(next(1000))))
		}
		h := b.Var(b.Const(0xcbf29ce484222325))
		i := b.Var(b.And(y, b.Const(3)))
		local := n.StackData[uint64](b)
		mix := func(z n.Value) { b.Set(h, b.Add(b.Mul(b.Get(h), b.Const(0x100000001b3)), z)) }
		value := func(k int) n.Value {
			switch next(3) {
			case 0:
				return b.Add(b.Get(vs[k]), x)
			case 1:
				return b.Xor(b.Get(vs[next(count)]), b.Get(h))
			}
			return b.Const(uint64(next(1 << 20)))
		}
		top, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Jump(top)
		b.Bind(top)
		mix(b.Get(vs[next(count)]))
		b.Branch(b.IsZero(b.Get(i)), done)
		b.Jump(body)
		b.Bind(body)
		for range 2 + next(5) {
			k := next(count)
			switch next(6) {
			case 0: // two Sets in a block, a Get between
				b.Set(vs[k], value(k))
				mix(b.Get(vs[k]))
				b.Set(vs[k], value(k))
			case 1: // read on one arm only, set again on the other
				b.Set(vs[k], value(k))
				other, join := b.NewLabel(), b.NewLabel()
				b.Branch(b.CompareImmediate(b.And(b.Get(h), b.Const(1)), ir.BranchEqual, 0), other)
				first := next(2) == 0 // which arm reads
				if first {
					mix(b.Get(vs[k]))
				} else {
					b.Set(vs[k], value(k))
				}
				b.Jump(join)
				b.Bind(other)
				if first {
					b.Set(vs[k], value(k))
				} else {
					mix(b.Get(vs[k]))
				}
				b.Bind(join)
			case 2: // a call between Sets
				b.Set(vs[k], value(k))
				mix(b.CallC(f, b.Get(vs[k])))
				if next(2) == 0 {
					b.Set(vs[k], value(k))
				}
			case 3: // a Set dead in its block, read through the back edge or not at all
				b.Set(vs[k], value(k))
				next2 := b.NewLabel()
				b.Jump(next2)
				b.Bind(next2)
			case 4: // a stack local whose address a call reads
				b.Set(vs[k], value(k))
				local.Store(b.Get(vs[k]))
				b.Set(vs[k], value(k))
				mix(b.CallC(g, b.CastUnsigned(local.Addr(), 64)))
			case 5: // a Set that the next block overwrites on every path
				b.Set(vs[k], value(k))
				join := b.NewLabel()
				b.Branch(b.IsZero(x), join)
				mix(x)
				b.Bind(join)
				b.Set(vs[k], value(k))
			}
		}
		b.Set(i, b.Sub(b.Get(i), b.Const(1)))
		b.Jump(top)
		b.Bind(done)
		for k := range vs {
			mix(b.Get(vs[k]))
		}
		b.Return(b.Get(h))
	}
}

// deadSetSeeds is the number of programs TestBaselineDeadSetRun runs.
const deadSetSeeds = 400

// TestBaselineDeadSetRun runs deadSetProgram at both tiers, with and
// without SkipDeadVarInitializers, against the IR interpreter.
func TestBaselineDeadSetRun(t *testing.T) {
	f := deadSetCallee(t, func(b *n.Builder) { b.Return(b.Add(b.Mul(b.Param(), b.Const(3)), b.Const(1))) })
	g := deadSetCallee(t, func(b *n.Builder) {
		b.Return(b.Add(b.Mul(b.Load64(b.CastNative(b.Param())), b.Const(5)), b.Const(7)))
	})
	model := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return deadSetModel(c, uint64(f)), nil }}
	failed, ran := 0, 0
	for seed := range uint64(deadSetSeeds) {
		b := n.NewBuilder()
		deadSetProgram(seed)(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		f, r := deadSetCheck(t, fmt.Sprintf("seed %d", seed), p, model, func(x, y uint64) []uint64 { return []uint64{x, y, uint64(f), uint64(g)} })
		failed += f
		ran += r
	}
	if failed != 0 {
		t.Errorf("%d of %d programs failed", failed, deadSetSeeds)
	}
	if ran == 0 {
		t.Fatal("nothing ran")
	}
	t.Logf("%d configurations of %d programs ran", ran, deadSetSeeds)
}

// deadSetCallee compiles a C function of one 64-bit argument and returns
// its entry address.
func deadSetCallee(t *testing.T, build func(*n.Builder)) uintptr {
	t.Helper()
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { code.Close() })
	addr, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

// deadSetCheck runs p at both tiers, with and without
// SkipDeadVarInitializers, against the interpreter for a few (x, y), whose
// arguments args returns, and returns 1 if any configuration failed, and
// the number of configurations that ran.
func deadSetCheck(t *testing.T, name string, p *ir.SealedProgram, model *irinterp.Options, args func(x, y uint64) []uint64) (int, int) {
	t.Helper()
	failed, ran := 0, 0
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, skip := range []bool{false, true} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Context: compile.ContextForeign, SkipDeadVarInitializers: skip, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}})
			if errors.Is(err, compile.ErrBackendLimit) {
				continue // 386 bounds a native frame at 240 bytes
			}
			if err != nil {
				t.Errorf("%s tier %v skip %v: %v", name, tier, skip, err)
				failed = 1
				continue
			}
			ran++
			for _, in := range [][2]uint64{{0, 0}, {1, 1}, {2, 3}, {5, 6}, {0xff, 7}, {1 << 40, 0x12}, {^uint64(0), 0x2b}} {
				a := args(in[0], in[1])
				want, err := irinterp.Run(p, a, model)
				if err != nil {
					t.Fatalf("%s: interpreter: %v", name, err)
				}
				words := []any{a[0], a[1]}
				for _, w := range a[2:] {
					words = append(words, uintptr(w))
				}
				lo, hi, err := code.CallPair(execution.Words(words...)...)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if got := execution.Wide(lo, hi); !want.Matches(got, 0) {
					t.Errorf("%s tier %v skip %v f(%#x, %#x) = %#x, want %v", name, tier, skip, in[0], in[1], got, want)
					failed = 1
					break
				}
			}
			code.Close()
		}
	}
	return failed, ran
}

// TestBaselineDeadSetFaultEdge runs a loop whose pinned Var is set, to a
// copy of another, before an access and set again after it: the first Set is read only on the
// access's fault edge, by the handler, and the second makes the part dead
// on exit from the access's normal successor. The handler must see the
// first Set's value.
func TestBaselineDeadSetFaultEdge(t *testing.T) {
	requireForeign(t)
	h := faulthandler.Install(t)
	defer h.Report(t)
	_, page, guard := faulthandler.Pages(t)
	build := func(b *n.Builder) {
		base, count := b.ParamNative(), b.Param()
		v, w, i := b.Var(b.Const(0)), b.Var(b.Const(1)), b.Var(b.Const(0))
		top, body, done, handler := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Jump(top)
		b.Bind(top)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		b.Jump(body)
		b.Bind(body)
		// The value is already in w's register: the Set is a move into
		// v's, which only the fault edge reads.
		b.Set(v, b.Get(w))
		x := b.Load64(b.Add(base, b.CastNative(b.ShiftLeft(b.Get(i), 3))))
		b.OnFault(handler)
		b.Set(v, x)
		b.Set(w, b.Add(b.Xor(b.Get(w), b.Get(v)), b.Get(i)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(top)
		b.Bind(done)
		b.Return(b.Get(w))
		b.Bind(handler)
		b.Return(b.Add(b.Mul(b.Get(v), b.Const(1000)), b.Get(i)))
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	words := (guard - page) / 8
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, skip := range []bool{false, true} {
			name := fmt.Sprintf("tier %v skip %v", tier, skip)
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, SkipDeadVarInitializers: skip, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			table, err := u.FaultTable()
			if err != nil {
				t.Fatal(err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			remove := h.Add(t, table, entry)
			for _, start := range []uintptr{0, 1, 3, words - 1} {
				base := guard - 8*(words-start)
				for _, c := range []uint64{0, 1, uint64(words - start), uint64(words-start) + 2} {
					model := &irinterp.Options{Fault: func(address uint64, _ int, _ bool) (uint64, bool) {
						return address, address >= uint64(guard)
					}}
					want, err := irinterp.Run(p, []uint64{uint64(base), c}, model)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(execution.Words(base, c)...)
					if err != nil {
						t.Fatal(err)
					}
					if got := execution.Wide(lo, hi); !want.Matches(got, 0) {
						t.Errorf("%s base %#x count %d: %#x, want %v", name, base, c, got, want)
					}
				}
			}
			remove()
			code.Close()
		}
	}
}
