//go:build linux && (amd64 || arm64)

package nyanjit_test

// Compile and run cost of async-safe scopes: a loop kernel lowered with its
// scope marked and unmarked. Each run benchmark binds once per process and
// reuses the Code (goregister.MaxRegisteredFunctions).

import (
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// asyncBenchKernels build loop kernels in a scope, marked when mark is set.
var asyncBenchKernels = map[string]func(b *nyanjit.Builder, mark bool){
	// sum: x += i ^ (i >> 3) for i < n.
	"sum": func(b *nyanjit.Builder, mark bool) {
		n := b.Param()
		x, i := b.Var(b.Const(0)), b.Var(b.Const(0))
		asyncBenchScope(b, mark)
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		b.Set(x, b.Add(b.Get(x), b.Xor(b.Get(i), b.ShiftRight(b.Get(i), 3))))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// pressure: 24 integer and 8 float accumulators, which reach arm64 X27
	// when it is allocatable.
	"pressure": func(b *nyanjit.Builder, mark bool) {
		const vars, fvars = 24, 8
		n := b.Param()
		i := b.Var(b.Const(0))
		a := make([]nyanjit.Var, vars)
		for k := range a {
			a[k] = b.Var(b.Const(uint64(k + 1)))
		}
		f := make([]nyanjit.Var, fvars)
		for k := range f {
			f[k] = b.Var(b.Float64(float64(k) + 0.5))
		}
		asyncBenchScope(b, mark)
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		for k := range a {
			b.Set(a[k], b.Add(b.Get(a[k]), b.Xor(b.Get(a[(k+1)%vars]), b.Get(i))))
		}
		for k := range f {
			b.Set(f[k], b.FAdd(b.FMul(b.Get(f[k]), b.Float64(0.999)), b.Get(f[(k+1)%fvars])))
		}
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		x := b.Get(a[0])
		for _, w := range a[1:] {
			x = b.Xor(x, b.Get(w))
		}
		for _, w := range f {
			x = b.Xor(x, b.FToSigned(b.Get(w), 64))
		}
		b.Return(x)
	},
}

// asyncBenchSpec is the benchmarks' target: TierBaseline, or TierOptimized
// with ASYNC_BENCH_TIER=optimized (with NYANJIT_INTERNAL_OPTIMIZED=ssa, the
// SSA pipeline).
func asyncBenchSpec() compile.TargetSpec {
	if asyncEnv("BENCH_TIER") == "optimized" {
		return compile.TargetSpec{Tier: compile.TierOptimized}
	}
	return compile.TargetSpec{Tier: compile.TierBaseline}
}

func asyncBenchScope(b *nyanjit.Builder, mark bool) {
	if mark {
		b.Enter(builder.AsyncSafe)
	} else {
		b.Enter()
	}
}

func asyncBenchUnit(tb testing.TB, target compile.Target, kernel string, mark bool) *compile.Unit {
	b := nyanjit.NewBuilderFor(target, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}})
	asyncBenchKernels[kernel](b, mark)
	u, err := b.Lower()
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

// BenchmarkAsyncCompile is Lower and Template of each kernel.
func BenchmarkAsyncCompile(b *testing.B) {
	target, err := compile.NewTarget(asyncBenchSpec())
	if err != nil {
		b.Fatal(err)
	}
	for _, k := range []string{"sum", "pressure"} {
		for _, mark := range []bool{false, true} {
			b.Run(k+map[bool]string{true: "/marked", false: "/plain"}[mark], func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := asyncBenchUnit(b, target, k, mark).Template(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

var asyncBenchCodes = map[string]*execution.Code{}

// BenchmarkAsyncRun runs each kernel for 10^6 iterations.
func BenchmarkAsyncRun(b *testing.B) {
	for _, k := range []string{"sum", "pressure"} {
		for _, mark := range []bool{false, true} {
			b.Run(k+map[bool]string{true: "/marked", false: "/plain"}[mark], func(b *testing.B) {
				key := b.Name()
				code := asyncBenchCodes[key]
				if code == nil {
					target, err := compile.NewTarget(asyncBenchSpec())
					if err != nil {
						b.Fatal(err)
					}
					tmpl, err := asyncBenchUnit(b, target, k, mark).Template()
					if err != nil {
						b.Fatal(err)
					}
					if code, err = tmpl.Bind(nil); err != nil {
						b.Fatal(err)
					}
					asyncBenchCodes[key] = code
				}
				var fn func(uint64) uint64
				if err := code.Func(&fn); err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					fn(1_000_000)
				}
			})
		}
	}
}
