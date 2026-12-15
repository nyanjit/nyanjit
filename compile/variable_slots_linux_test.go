//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/cpuprofile"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func scopeSlotFunc(stack abi.StackPractice) compile.Func {
	f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack}}
	if stack == abi.StackPlatform {
		f.Context, f.Stack.BytesAvailable = compile.ContextForeign, 65536
	}
	return f
}

func TestScopeRelativeSiblingCapacity(t *testing.T) {
	requireForeign(t)
	compile.WithoutVarPromotion(t)
	b := n.NewBuilder()
	acc := b.Var(b.ParamBits(32))
	for i := range 4100 {
		b.Enter()
		v := b.Var(b.ConstBits(32, uint64(i+1)))
		b.Set(acc, b.Add(b.Get(acc), b.Get(v)))
		b.Leave()
	}
	b.Return(b.Get(acc))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"386", "amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, stack := range []abi.StackPractice{abi.StackPlatform, abi.StackNoUse} {
			f := scopeSlotFunc(stack)
			u, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierOptimized}, f)
			if err != nil {
				t.Fatalf("%s/%d: %v", arch, stack, err)
			}
			if arch != runtime.GOARCH {
				continue
			}
			tp, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tp.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := code.Call(3)
			code.Close()
			if err != nil || got != 3+4100*4101/2 {
				t.Fatalf("%s/%d: got %d, %v", arch, stack, got, err)
			}
		}
	}
}

// scopeSlotProgram keeps differently sized homes alive in ancestors, re-enters
// sibling scopes through a loop, and reads exported values after another
// sibling has reused the storage. Inner control flow creates immutable captures.
func scopeSlotProgram(seed, siblings int) *ir.SealedProgram {
	b := n.NewBuilder()
	x := b.Param()
	acc := b.Var(x)
	count := b.Var(b.ConstBits(32, uint64(2+seed%2)))
	head, done := b.NewLabel(), b.NewLabel()
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(count)), done)
	for sibling := range siblings {
		before := b.Add(b.Get(acc), b.Const(uint64(seed+sibling+1)))
		b.Enter()
		wide := b.Var(b.Add(before, b.Const(1<<40)))
		narrow := b.Var(b.ConstBits(32, uint64(seed*17+sibling)))
		f32 := b.Var(b.Float32(1.25))
		f64 := b.Var(b.Float64(-2.5))
		vector := b.Var(b.Splat(ir.Vec(4, 32), b.ConstBits(32, uint64(seed+sibling+3))))
		innerCount := b.Var(b.ConstBits(32, 2))
		loop, exit := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.IsZero(b.Get(innerCount)), exit)
		b.Set(wide, b.Add(b.Get(wide), before))
		b.Set(narrow, b.Add(b.Get(narrow), b.ConstBits(32, 7)))
		b.Set(f32, b.FAdd(b.Get(f32), b.Float32(0.5)))
		b.Set(f64, b.FAdd(b.Get(f64), b.Float64(0.25)))
		b.Set(vector, b.Add(b.RotateRight(b.Get(vector), uint8(1+seed%7)), b.Get(vector)))
		for nested := range 2 {
			b.Enter()
			v := b.Var(b.Xor(b.Get(wide), b.Const(uint64(nested+1))))
			w := b.Var(b.ConstBits(16, uint64(seed+nested+19)))
			b.Set(acc, b.Xor(b.Get(acc), b.Add(b.Get(v), b.CastUnsigned(b.Get(w), 64))))
			b.Leave()
		}
		b.Set(innerCount, b.Sub(b.Get(innerCount), b.ConstBits(32, 1)))
		b.Jump(loop)
		b.Bind(exit)
		exported := b.Xor(b.Get(wide), b.CastUnsigned(b.Get(narrow), 64))
		exported = b.Xor(exported, b.CastUnsigned(b.Get(f32), 64))
		exported = b.Xor(exported, b.Get(f64))
		exported = b.Xor(exported, b.CastUnsigned(b.ExtractLane(b.Get(vector), uint16(seed%4)), 64))
		b.Leave(exported)
		b.Enter()
		other := b.Var(b.Add(b.Get(acc), b.Const(uint64(sibling+73))))
		b.Set(acc, b.Xor(b.Get(acc), b.Get(other)))
		b.Leave()
		b.Set(acc, b.Xor(b.Get(acc), b.ReverseBytes(exported)))
	}
	b.Set(count, b.Sub(b.Get(count), b.ConstBits(32, 1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(acc))
	p, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return p
}

func TestScopeRelativeExecution(t *testing.T) {
	requireForeign(t)
	compile.WithoutVarPromotion(t)
	for seed := range 16 {
		p := scopeSlotProgram(seed, 6+seed%7)
		captured := false
		for _, v := range p.Variables() {
			captured = captured || v.Immutable
		}
		if !captured {
			t.Fatal("generator did not create captures")
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, stack := range []abi.StackPractice{abi.StackPlatform, abi.StackNoUse} {
				t.Run(fmt.Sprintf("seed%d/tier%d/stack%d", seed, tier, stack), func(t *testing.T) {
					code, err := n.Compile(p, compile.TargetSpec{Tier: tier, CPU: cpuprofile.Host()}, scopeSlotFunc(stack))
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					for _, x := range []uint64{0, 1, 0x123456789abcdef0, ^uint64(0)} {
						want, err := irinterp.Run(p, []uint64{x}, nil)
						if err != nil {
							t.Fatal(err)
						}
						lo, hi, err := code.CallPair(execution.Words(x)...)
						got := uint64(lo)
						if runtime.GOARCH == "386" {
							got = execution.Wide(lo, hi)
						}
						if err != nil || !want.Matches(got, 0) {
							t.Fatalf("x=%#x: got %#x, %v; want %s", x, got, err, want)
						}
					}
				})
			}
		}
	}
}
