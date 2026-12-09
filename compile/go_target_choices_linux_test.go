//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

//go:noinline
func choiceGoFirst(x uint64) uint64 { return x + 1 }

//go:noinline
func choiceGoSecond(x uint64) uint64 { return x ^ 0x5a }

func goChoiceBody(b *n.Builder, shape string, first, second n.Value) {
	condition, x := b.Param(), b.Param()
	var target n.Value
	switch shape {
	case "select":
		target = b.Select(condition, second, first)
	case "mutable", "capture":
		fn := b.Var(first)
		if shape == "capture" {
			b.Enter()
		}
		b.Set(fn, b.Select(condition, second, b.Get(fn)))
		target = b.Get(fn)
	case "loop":
		fn := b.Var(first)
		left := b.Var(b.And(condition, b.Const(3)))
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.IsZero(b.Get(left)), done)
		b.Set(fn, b.Select(b.And(b.Get(left), b.Const(1)), second, b.Get(fn)))
		b.Set(left, b.Sub(b.Get(left), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		target = b.Get(fn)
	default:
		panic(shape)
	}
	r := b.CallGo(target, x)
	if shape == "capture" {
		b.Leave(r)
	}
	b.Return(r)
}

func goChoiceTemplate(t *testing.T, tier compile.Tier, shape string, streamed, symbolic bool) *execution.Template {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}
	b := n.NewBuilder()
	if streamed {
		b = n.NewBuilderFor(target, f)
	}
	first, second := n.Value{}, n.Value{}
	if symbolic {
		first, second = b.CastNative(b.Symbol("first")), b.CastNative(b.Symbol("second"))
	} else {
		first = b.ConstNative(uint64(reflect.ValueOf(choiceGoFirst).Pointer()))
		second = b.ConstNative(uint64(reflect.ValueOf(choiceGoSecond).Pointer()))
	}
	goChoiceBody(b, shape, first, second)
	var u *compile.Unit
	if streamed {
		u, err = b.Lower()
	} else {
		p, finishErr := b.Finish()
		if finishErr != nil {
			t.Fatal(finishErr)
		}
		u, err = compile.Lower(target, p, f)
	}
	if err != nil {
		t.Fatal(err)
	}
	template, err := u.Template()
	if managedUnsupported(err) {
		t.Skip("Go-managed code needs runtime integration:", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return template
}

func TestGoCallFixedTargetChoices(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, shape := range []string{"select", "mutable", "capture", "loop"} {
			for _, streamed := range []bool{false, true} {
				for _, symbolic := range []bool{false, true} {
					t.Run(fmt.Sprintf("tier%d/%s/stream%v/symbol%v", tier, shape, streamed, symbolic), func(t *testing.T) {
						template := goChoiceTemplate(t, tier, shape, streamed, symbolic)
						bindings := map[string]uint64{}
						if symbolic {
							bindings["first"] = uint64(reflect.ValueOf(choiceGoFirst).Pointer())
							bindings["second"] = uint64(reflect.ValueOf(choiceGoSecond).Pointer())
						}
						code, err := template.Bind(bindings)
						if managedUnsupported(err) {
							t.Skip("Go-managed code needs runtime integration:", err)
						}
						if err != nil {
							t.Fatal(err)
						}
						defer code.Close()
						for _, condition := range []uint64{0, 1, 2, 7} {
							for _, x := range []uint64{0, 41, 1<<40 + 3, ^uint64(0)} {
								want := choiceGoFirst(x)
								if condition != 0 {
									want = choiceGoSecond(x)
								}
								checkedIndexResult(t, code, want, condition, x)
							}
						}
					})
				}
			}
		}
	}
}

func TestGoCallChoicesValidateEveryBinding(t *testing.T) {
	leafBuilder := n.NewBuilder()
	leafBuilder.Return(leafBuilder.Const(1))
	leafProgram, err := leafBuilder.Finish()
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := n.Compile(leafProgram, compile.TargetSpec{}, compile.Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	defer leaf.Close()
	entry, err := leaf.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	first := uint64(reflect.ValueOf(choiceGoFirst).Pointer())
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, shape := range []string{"select", "mutable", "capture", "loop"} {
			template := goChoiceTemplate(t, tier, shape, false, true)
			for _, bad := range []uint64{0, 1, first + 1, uint64(entry), uint64(reflect.ValueOf(execution.Call).Pointer())} {
				code, err := template.Bind(map[string]uint64{"first": first, "second": bad})
				if code != nil {
					code.Close()
				}
				if !errors.Is(err, compile.ErrInvalidFunction) {
					t.Fatalf("tier%d/%s bad target %#x accepted: %v", tier, shape, bad, err)
				}
			}
		}
	}
	runtime.KeepAlive(leaf)
}

func TestGoCallChoicesRejectDynamicSources(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, shape := range []string{"select", "initializer", "later-write", "arithmetic", "load", "narrow-cast"} {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}
			b := n.NewBuilder()
			condition, x, dynamic := b.Param(), b.Param(), b.ParamNative()
			fixed := b.ConstNative(uint64(reflect.ValueOf(choiceGoFirst).Pointer()))
			var fn n.Value
			var late n.Var
			switch shape {
			case "select":
				fn = b.Select(condition, fixed, dynamic)
			case "initializer":
				v := b.Var(dynamic)
				b.Set(v, fixed)
				fn = b.Get(v)
			case "later-write":
				late = b.Var(fixed)
				fn = b.Get(late)
			case "arithmetic":
				fn = b.Xor(fixed, dynamic)
			case "load":
				fn = b.CastNative(b.Load64(dynamic))
			case "narrow-cast":
				fn = b.CastNative(b.CastUnsigned(fixed, 16))
			}
			r := b.CallGo(fn, x)
			if shape == "later-write" {
				b.Set(late, dynamic)
			}
			b.Return(r)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, f)
			if err == nil {
				_, err = u.Template()
			}
			if !errors.Is(err, compile.ErrInvalidFunction) {
				t.Fatalf("tier%d/%s dynamic source accepted: %v", tier, shape, err)
			}
		}
	}
}

func TestGoCallChoicesSurviveStackGrowth(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, shape := range []string{"select", "mutable", "capture", "loop"} {
			template := goChoiceTemplate(t, tier, shape, false, true)
			code, err := template.Bind(map[string]uint64{
				"first": uint64(reflect.ValueOf(fpGrowAndGC).Pointer()), "second": uint64(reflect.ValueOf(choiceGoSecond).Pointer()),
			})
			if managedUnsupported(err) {
				t.Skip("Go-managed code needs runtime integration:", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			const x = uint64(1<<40 + 7)
			type result struct {
				value uint64
				err   error
			}
			done := make(chan result, 1)
			go func() {
				lo, hi, err := code.CallPair(execution.Words(uint64(0), x)...)
				done <- result{execution.Wide(lo, hi), err}
			}()
			got := <-done
			code.Close()
			if got.err != nil || got.value != x {
				t.Fatalf("tier%d/%s stack growth: %#x, %v; want %#x", tier, shape, got.value, got.err, x)
			}
		}
	}
}
