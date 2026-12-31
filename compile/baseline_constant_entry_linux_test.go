//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
	"github.com/nyanjit/nyanjit/opt"
)

var _ = opt.Pass(nil)

// constantEntryCallee is the C function the constant-entry programs call:
// f(x) = 3x + 1.
func constantEntryCallee(x uint64) uint64 { return 3*x + 1 }

// constantEntryProgram builds a pseudo-random function of (x, y, callee)
// from seed whose Vars are often constants on the first edge into a block:
// declared from constants, set to constants that differ per arm of
// diamonds and of if-else chains, before loops that the entry enters from
// outside (some with calls, some reading the Var only after the loop), as
// 32- and 64-bit integers, FP values and, with vectors, 128-bit vectors;
// a seed may declare more Vars than the targets have registers. It returns
// a hash of every Var.
func constantEntryProgram(seed uint64, vectors bool) func(*n.Builder) {
	return func(b *n.Builder) {
		rng := seed*0x9e3779b97f4a7c15 + 0x2545f4914f6cdd1d
		next := func(m int) int {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			return int(rng>>33) % m
		}
		x, y, callee := b.Param(), b.Param(), b.ParamNative()
		consts := []uint64{0, 1, 5, 0xffff, 0xffffffff, 0x8000000000000000, 0x123456789abcdef1, ^uint64(0), 4096, 77}
		type cvar struct {
			v    n.Var
			kind int // 0: 64-bit, 1: 32-bit, 2: FP, 3: vector
		}
		count := 2 + next(6)
		if next(4) == 0 {
			count = 24 + next(12) // more than any target pins
		}
		vs := make([]cvar, count)
		constant := func(kind int) n.Value {
			switch kind {
			case 1:
				return b.ConstBits(32, consts[next(len(consts))]&0xffffffff)
			case 2:
				return b.Float64([]float64{0, 1, -2.5, 3.25, 1e10}[next(5)])
			case 3:
				data := make([]byte, 16)
				binary.LittleEndian.PutUint64(data, consts[next(len(consts))])
				binary.LittleEndian.PutUint64(data[8:], consts[next(len(consts))])
				return b.ConstVector(ir.Vec(2, 64), data)
			}
			return b.Const(consts[next(len(consts))])
		}
		for k := range vs {
			kind := next(4)
			if kind == 3 && !vectors {
				kind = 0
			}
			vs[k] = cvar{kind: kind}
			vs[k].v = b.Var(constant(kind))
		}
		// value computes a new value for Var k from the inputs.
		value := func(k int) n.Value {
			c := vs[k]
			switch c.kind {
			case 1:
				return b.Add(b.Get(c.v), b.CastUnsigned(x, 32))
			case 2:
				return b.FAdd(b.Get(c.v), b.Float64(0.5))
			case 3:
				return b.InsertLane(b.Get(c.v), uint16(next(2)), b.Xor(x, y))
			}
			return b.Add(b.Xor(b.Get(c.v), x), y)
		}
		assign := func() {
			for range 1 + next(3) {
				k := next(count)
				if next(2) == 0 {
					b.Set(vs[k].v, constant(vs[k].kind))
				} else {
					b.Set(vs[k].v, value(k))
				}
			}
		}
		read := func(k int) n.Value {
			c := vs[k]
			switch c.kind {
			case 1:
				return b.CastUnsigned(b.Get(c.v), 64)
			case 3:
				return b.Xor(b.ExtractLane(b.Get(c.v), 0), b.ExtractLane(b.Get(c.v), 1))
			}
			return b.Get(c.v)
		}
		h := b.Var(b.Const(0xcbf29ce484222325))
		// Vars are declared at the entry: the loops take their counters here.
		counters := make([]n.Var, 6)
		for k := range counters {
			counters[k] = b.Var(b.Const(0))
		}
		mix := func(z n.Value) { b.Set(h, b.Add(b.Mul(b.Get(h), b.Const(0x100000001b3)), z)) }
		for region := range 2 + next(4) {
			switch next(4) {
			case 0: // a diamond
				other, join := b.NewLabel(), b.NewLabel()
				b.Branch(b.CompareImmediate(b.And(x, b.Const(uint64(1)<<next(4))), ir.BranchEqual, 0), other)
				assign()
				b.Jump(join)
				b.Bind(other)
				assign()
				b.Bind(join)
				mix(read(next(count)))
			case 1: // an if-else chain, a constant per arm
				join := b.NewLabel()
				k := next(count)
				for arm := range 2 + next(3) {
					skip := b.NewLabel()
					b.Branch(b.CompareImmediate(b.And(y, b.Const(7)), ir.BranchNotEqual, int64(arm)), skip)
					b.Set(vs[k].v, constant(vs[k].kind))
					b.Jump(join)
					b.Bind(skip)
				}
				b.Jump(join)
				b.Bind(join)
				mix(read(k))
			case 2: // a loop entered from outside after constant Sets
				k := next(count)
				b.Set(vs[k].v, constant(vs[k].kind))
				i := counters[region]
				b.Set(i, b.And(y, b.Const(3)))
				top, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
				b.Jump(top)
				b.Bind(top)
				b.Branch(b.IsZero(b.Get(i)), done)
				b.Jump(body)
				b.Bind(body)
				if next(2) == 0 {
					mix(read(k)) // otherwise k is read only after the loop
				}
				if next(2) == 0 {
					mix(b.CallC(callee, b.Get(h)))
				}
				if next(3) == 0 {
					assign()
				}
				b.Set(i, b.Sub(b.Get(i), b.Const(1)))
				b.Jump(top)
				b.Bind(done)
				mix(read(k))
			case 3: // a call between a constant Set and a join
				join := b.NewLabel()
				assign()
				b.Branch(b.IsZero(b.And(x, b.Const(2))), join)
				mix(b.CallC(callee, read(next(count))))
				assign()
				b.Jump(join)
				b.Bind(join)
			}
		}
		for k := range vs {
			mix(read(k))
		}
		b.Return(b.Get(h))
	}
}

// constantEntrySeeds is the number of programs TestBaselineConstantEntryRun
// runs.
const constantEntrySeeds = 400

// TestBaselineConstantEntryRun runs constantEntryProgram at both tiers, with
// and without SkipDeadVarInitializers, against the IR interpreter, which
// models the callee.
func TestBaselineConstantEntryRun(t *testing.T) {
	callee := constantEntryCalleeCode(t)
	vectors := true
	failed, ran := 0, 0
	for seed := range uint64(constantEntrySeeds) {
		b := n.NewBuilder()
		constantEntryProgram(seed, vectors)(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		f, r := constantEntryCheck(t, fmt.Sprintf("seed %d", seed), p, callee)
		failed += f
		ran += r
	}
	if failed != 0 {
		t.Errorf("%d of %d programs failed", failed, constantEntrySeeds)
	}
	if ran == 0 {
		t.Fatal("nothing ran")
	}
	t.Logf("%d configurations of %d programs ran", ran, constantEntrySeeds)
}

// constantEntryCalleeCode compiles constantEntryCallee and returns its entry
// address.
func constantEntryCalleeCode(t *testing.T) uintptr {
	t.Helper()
	b := n.NewBuilder()
	b.Return(b.Add(b.Mul(b.Param(), b.Const(3)), b.Const(1)))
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

// constantEntryCheck runs p(x, y, callee) at both tiers, with and without
// SkipDeadVarInitializers, against the interpreter and reports each
// mismatch; it returns 1 if any configuration failed, and the number of
// configurations that ran.
func constantEntryCheck(t *testing.T, name string, p *ir.SealedProgram, callee uintptr) (int, int) {
	t.Helper()
	model := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return constantEntryCallee(c.Args[0]), nil }}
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
				want, err := irinterp.Run(p, []uint64{in[0], in[1], uint64(callee)}, model)
				if err != nil {
					t.Fatalf("%s: interpreter: %v", name, err)
				}
				lo, hi, err := code.CallPair(execution.Words(in[0], in[1], callee)...)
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
