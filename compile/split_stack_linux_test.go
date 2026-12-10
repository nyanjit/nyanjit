//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64) && go1.26 && !go1.28 && !nyanjit_no_split_prologue

package compile_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// Split prologues (compile/split_prologue.go): every Go-managed function
// checks its frame against g.stackguard0 and grows the goroutine stack, so
// generated code may recurse through BindGroup and keep frames of any size.

// splitPipelines are the lowerings a split prologue must survive: the
// baseline tier, the optimized tier (the baseline engine) and the SSA
// pipeline that TierOptimized falls back to.
var splitPipelines = []struct {
	name string
	tier compile.Tier
	ssa  bool
}{
	{"baseline", compile.TierBaseline, false},
	{"optimized", compile.TierOptimized, false},
	{"ssa", compile.TierOptimized, true},
}

func managedGo(available int) compile.Func {
	return compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: available}}
}

// splitTemplate lowers build for the pipeline and returns its template.
func splitTemplate(t *testing.T, tier compile.Tier, ssa bool, f compile.Func, build func(*n.Builder)) *execution.Template {
	t.Helper()
	if ssa {
		compile.WithSSAPipeline(t)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilderFor(target, f)
	build(b)
	u, err := b.Lower()
	if err != nil {
		t.Fatal(err)
	}
	template, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	return template
}

// splitSignatureTemplate is splitTemplate for an entry with Signature sig:
// the Builder finishes the program, which Lower lowers.
func splitSignatureTemplate(t *testing.T, tier compile.Tier, ssa bool, f compile.Func, sig abi.Signature, build func(*n.Builder)) *execution.Template {
	t.Helper()
	if ssa {
		compile.WithSSAPipeline(t)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if p, err = withSignature(p, sig); err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatal(err)
	}
	template, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	return template
}

func needSplit(t *testing.T) {
	t.Helper()
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
}

// onFreshGoroutine runs f on a new goroutine, whose stack starts small.
func onFreshGoroutine(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	<-done
}

// recursive builds f(d) = d == 0 ? leaf(0) : f(d-1) + d through the symbol
// self, keeping d in a stack area of areaWords words across the call, and
// calling leaf (a Go function of one argument) at the bottom.
func recursive(areaWords int, self string, leaf bool) func(*n.Builder) {
	return func(b *n.Builder) {
		depth := b.Param()
		var area n.Data
		switch areaWords {
		case 128:
			area = n.StackData[[128]uint64](b)
		case 512:
			area = n.StackData[[512]uint64](b)
		default:
			area = n.StackData[[4]uint64](b)
		}
		base, rec := b.NewLabel(), b.NewLabel()
		b.Branch(b.IsZero(depth), base)
		b.Jump(rec)
		b.Bind(rec)
		area.At("[3]").Store(depth)
		sum := b.CallGo(b.CastNative(b.Symbol(self)), b.Sub(depth, b.Const(1)))
		b.Return(b.Add(sum, area.At("[3]").Load()))
		b.Bind(base)
		if leaf {
			b.Return(b.CallGo(b.CastNative(b.Symbol("leaf")), depth))
		} else {
			b.Return(b.Const(0))
		}
	}
}

func recursionFunc(t *testing.T, code *execution.Code) func(uint64) uint64 {
	t.Helper()
	if runtime.GOARCH == "386" {
		var fn func(uint64) uint64
		if err := code.Func(&fn); err != nil {
			t.Fatal(err)
		}
		return fn
	}
	var fn func(uint64) uint64
	if err := code.Func(&fn); err != nil {
		t.Fatal(err)
	}
	return fn
}

// TestSplitStackSelfRecursion recurses 20,000 times through a one-member
// group with 1 KiB frames on a fresh goroutine: the stack grows to tens of
// megabytes, which every frame copy must survive.
func TestSplitStackSelfRecursion(t *testing.T) {
	needSplit(t)
	const depth = 20000
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), recursive(128, "self", false))
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			var got uint64
			onFreshGoroutine(func() { got = fn(depth) })
			if want := uint64(depth * (depth + 1) / 2); got != want {
				t.Fatalf("f(%d) = %d, want %d", depth, got, want)
			}
			// Code.Call enters through the managed trampoline.
			for _, d := range []uintptr{0, 1, 3000} {
				var r uintptr
				var err error
				onFreshGoroutine(func() { r, err = codes[0].Call(execution.Words(uint64(d))...) })
				if err != nil || uint64(r) != uint64(d*(d+1)/2) && runtime.GOARCH != "386" {
					t.Fatalf("Call(%d) = %d, %v", d, r, err)
				}
			}
		})
	}
}

// TestSplitStackMutualRecursion binds even and odd as one group, and a DAG
// across separate Binds: the caller binds the callee's EntryAddress.
func TestSplitStackMutualRecursion(t *testing.T) {
	needSplit(t)
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			parity := func(self, other string, zero uint64) func(*n.Builder) {
				return func(b *n.Builder) {
					d := b.Param()
					area := n.StackData[[128]uint64](b)
					base, rec := b.NewLabel(), b.NewLabel()
					b.Branch(b.IsZero(d), base)
					b.Jump(rec)
					b.Bind(rec)
					area.At("[7]").Store(d)
					r := b.CallGo(b.CastNative(b.Symbol(other)), b.Sub(d, b.Const(1)))
					b.Return(b.Add(r, b.Sub(area.At("[7]").Load(), area.At("[7]").Load())))
					b.Bind(base)
					b.Return(b.Const(zero))
				}
			}
			even := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), parity("even", "odd", 1))
			odd := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), parity("odd", "even", 0))
			codes, err := execution.BindGroup([]execution.Member{{Name: "even", Template: even}, {Name: "odd", Template: odd}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			isEven, isOdd := recursionFunc(t, codes[0]), recursionFunc(t, codes[1])
			onFreshGoroutine(func() {
				for _, d := range []uint64{0, 1, 2, 7, 10000, 10001} {
					if got, want := isEven(d), 1-d%2; got != want {
						t.Errorf("even(%d) = %d", d, got)
					}
					if got, want := isOdd(d), d%2; got != want {
						t.Errorf("odd(%d) = %d", d, got)
					}
				}
			})
			// A DAG across Binds: the caller binds even's entry.
			caller := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), func(b *n.Builder) {
				d := b.Param()
				b.Return(b.Add(b.CallGo(b.CastNative(b.Symbol("even")), d), b.Const(10)))
			})
			entry, err := codes[0].EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			code, err := caller.Bind(execution.Symbols{"even": uint64(entry)})
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, code)
			onFreshGoroutine(func() {
				if got := fn(5000); got != 11 {
					t.Errorf("caller(5000) = %d", got)
				}
			})
		})
	}
}

var splitLeafCalls atomic.Int64

// splitGCLeaf collects garbage at the bottom of a recursion.
func splitGCLeaf(x uint64) uint64 {
	splitLeafCalls.Add(1)
	runtime.GC()
	return x + 1
}

// TestSplitStackGarbageCollection recurses with runtime.GC at the leaves and
// GOGC=1 while other goroutines allocate, returns so that the stack can
// shrink, and recurses again.
func TestSplitStackGarbageCollection(t *testing.T) {
	needSplit(t)
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var keep [][]byte
			for {
				select {
				case <-stop:
					return
				default:
				}
				keep = append(keep, make([]byte, 1<<12))
				if len(keep) > 256 {
					keep = nil
					runtime.GC()
				}
			}
		}()
	}
	defer func() {
		close(stop)
		wg.Wait()
	}()
	leaf := uint64(reflect.ValueOf(splitGCLeaf).Pointer())
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), recursive(128, "self", true))
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": leaf})
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			onFreshGoroutine(func() {
				for round := range 4 {
					d := uint64(2000 + 1000*round)
					if got, want := fn(d), d*(d+1)/2+1; got != want {
						t.Errorf("round %d: f(%d) = %d, want %d", round, d, got, want)
					}
					runtime.GC() // the stack may shrink now
				}
			})
		})
	}
}

type splitPanic struct{ depth uint64 }

func splitPanicLeaf(x uint64) uint64 { panic(splitPanic{x}) }

// TestSplitStackPanicUnwinds panics in a Go callee below a deep generated
// chain, recovers above it and reuses the goroutine.
func TestSplitStackPanicUnwinds(t *testing.T) {
	needSplit(t)
	leaf := uint64(reflect.ValueOf(splitPanicLeaf).Pointer())
	template := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<16), recursive(128, "self", true))
	codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": leaf})
	if err != nil {
		t.Fatal(err)
	}
	fn := recursionFunc(t, codes[0])
	onFreshGoroutine(func() {
		for range 3 {
			func() {
				defer func() {
					if r, ok := recover().(splitPanic); !ok || r.depth != 0 {
						t.Errorf("recovered %v", r)
					}
				}()
				fn(3000)
				t.Error("no panic")
			}()
		}
	})
}

var splitCallers []string

func splitCallersLeaf(x uint64) uint64 {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	splitCallers = splitCallers[:0]
	for {
		frame, more := frames.Next()
		splitCallers = append(splitCallers, frame.Function)
		if !more {
			break
		}
	}
	return x
}

// TestSplitStackCallers walks runtime.Callers from a Go callee through
// generated frames after the stack grew.
func TestSplitStackCallers(t *testing.T) {
	needSplit(t)
	leaf := uint64(reflect.ValueOf(splitCallersLeaf).Pointer())
	template := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<16), recursive(512, "self", true))
	codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": leaf})
	if err != nil {
		t.Fatal(err)
	}
	fn := recursionFunc(t, codes[0])
	onFreshGoroutine(func() { fn(20) })
	generated, found := 0, false
	for _, name := range splitCallers {
		if name == "nyanjit.generated" {
			generated++
		}
		found = found || strings.HasSuffix(name, "TestSplitStackCallers.func1")
	}
	if generated < 20 || !found {
		t.Fatalf("callers %q: %d generated frames, caller found %t", splitCallers, generated, found)
	}
}

// TestSplitStackSpillLayout calls a generated func(int32, int32, int64,
// float32) int64 from Go at every stack depth (splitAtDepths), so that some
// calls run the slow path: its spills must use the Go caller's packed spill
// area exactly (20 bytes here), leaving the caller's locals above it.
func TestSplitStackSpillLayout(t *testing.T) {
	needSplit(t)
	if runtime.GOARCH == "386" {
		t.Skip("386 passes arguments on the stack")
	}
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			f := managedGo(1 << 16)
			sig := abi.Signature{
				Params:  []abi.Word{{Kind: abi.WordSigned, Bits: 32}, {Kind: abi.WordSigned, Bits: 32}, {Kind: abi.WordSigned, Bits: 64}, {Kind: abi.WordFloat, Bits: 32}},
				Results: []abi.Word{{Kind: abi.WordSigned, Bits: 64}},
			}
			template := splitSignatureTemplate(t, p.tier, p.ssa, f, sig, func(b *n.Builder) {
				a, c := b.ParamBits(32), b.ParamBits(32)
				d, e := b.ParamBits(64), b.ParamBits(32)
				area := n.StackData[[512]uint64](b)
				area.At("[9]").Store(d)
				sum := b.Add(b.CastUnsigned(a, 64), b.Mul(b.CastUnsigned(c, 64), b.Const(3)))
				sum = b.Add(sum, b.Mul(area.At("[9]").Load(), b.Const(5)))
				b.Return(b.Add(sum, b.Mul(b.CastUnsigned(e, 64), b.Const(7))))
			})
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			var fn func(int32, int32, int64, float32) int64
			if err := code.Func(&fn); err != nil {
				t.Fatal(err)
			}
			want := int64(0xfffffff9) + 3*11 + 5*(1<<40) + 7*int64(0x3fc00000)
			splitAtDepths(func() {
				if got, ok := splitSpillCall(fn, 0x5eed0000); got != want || !ok {
					t.Errorf("fn = %#x, want %#x; caller locals intact: %t", got, want, ok)
				}
			})
		})
	}
}

// splitSpillCall calls fn with a guard array in memory right above its
// outgoing argument area, which is fn's spill area alone (24 bytes; the
// only other call takes 16).
//
//go:noinline
func splitSpillCall(fn func(int32, int32, int64, float32) int64, seed uint64) (int64, bool) {
	var guard [8]uint64
	for i := range guard {
		guard[i] = seed + uint64(i)
	}
	got := fn(-7, 11, 1<<40, 1.5)
	return got, splitGuardIntact(&guard, seed)
}

//go:noinline
func splitGuardIntact(guard *[8]uint64, seed uint64) bool {
	for i, g := range guard {
		if g != seed+uint64(i) {
			return false
		}
	}
	return true
}

// TestSplitStackExhaustion recurses without bound in a subprocess, which
// must stop with the runtime's stack-limit fatal error.
func TestSplitStackExhaustion(t *testing.T) {
	needSplit(t)
	if os.Getenv("NYANJIT_SPLIT_EXHAUST") == "1" {
		debug.SetMaxStack(64 << 20)
		b := func(b *n.Builder) {
			d := b.Param()
			area := n.StackData[[128]uint64](b)
			area.At("[1]").Store(d)
			r := b.CallGo(b.CastNative(b.Symbol("self")), b.Add(d, b.Const(1)))
			b.Return(b.Add(r, area.At("[1]").Load()))
		}
		template := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<16), b)
		codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		fn := recursionFunc(t, codes[0])
		onFreshGoroutine(func() { fn(0) })
		t.Fatal("unbounded recursion returned")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSplitStackExhaustion$", "-test.count=1")
	cmd.Env = append(os.Environ(), "NYANJIT_SPLIT_EXHAUST=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "goroutine stack exceeds") {
		t.Fatalf("subprocess: %v\n%.2000s", err, out)
	}
}

// TestSplitStackBindRejects keeps generated CallGo targets to the exact
// entries of bound split Go-ABI Codes.
func TestSplitStackBindRejects(t *testing.T) {
	needSplit(t)
	callee := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) })
	code, err := callee.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	cf := managedGo(1 << 10)
	cf.ABI = abi.C
	cCallee := splitTemplate(t, compile.TierOptimized, false, cf, func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) })
	cCode, err := cCallee.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	cEntry, err := cCode.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	native := managedGo(1 << 10)
	native.Context = compile.ContextNative
	leaf := splitTemplate(t, compile.TierOptimized, false, native, func(b *n.Builder) { b.Return(b.Param()) })
	leafCode, err := leaf.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	leafEntry, err := leafCode.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	caller := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
		b.Return(b.CallGo(b.CastNative(b.Symbol("callee")), b.Param()))
	})
	good, err := caller.Bind(execution.Symbols{"callee": uint64(entry)})
	if err != nil {
		t.Fatalf("split Go entry rejected: %v", err)
	}
	if r, err := good.Call(execution.Words(uint64(41))...); err != nil || r != 42 {
		t.Fatalf("Call = %d, %v", r, err)
	}
	for name, target := range map[string]uintptr{"interior": entry + 4, "C entry": cEntry, "ContextNative": leafEntry} {
		if c, err := caller.Bind(execution.Symbols{"callee": uint64(target)}); !errors.Is(err, compile.ErrInvalidFunction) {
			if c != nil {
				c.Close()
			}
			t.Errorf("%s target: %v, want ErrInvalidFunction", name, err)
		}
	}
	if _, err := execution.BindGroup([]execution.Member{{Name: "leaf", Template: leaf}}, nil); err == nil {
		t.Error("a ContextNative member was accepted")
	}
}

// TestSplitStackAreaBridge makes area-bridge C calls (a C callee given the
// address of a stack area) at every level of a recursion that grows the
// stack: each bridge copies the areas of the frame that is live then.
func TestSplitStackAreaBridge(t *testing.T) {
	setupBridgeCallees(t)
	if bridgeCallees.err != nil {
		t.Fatal(bridgeCallees.err)
	}
	fill := bridgeCallees.fill
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), func(b *n.Builder) {
				d := b.Param()
				area := n.StackData[[128]uint64](b)
				// fill(p, seed) returns p[0]+...+p[8] and sets p[i] = seed+i.
				b.CallC(b.ConstNative(uint64(fill)), area.Addr(), d)
				second := native(b, b.CallC(b.ConstNative(uint64(fill)), area.Addr(), d))
				base, rec := b.NewLabel(), b.NewLabel()
				b.Branch(b.IsZero(d), base)
				b.Jump(rec)
				b.Bind(rec)
				r := b.CallGo(b.CastNative(b.Symbol("self")), b.Sub(d, b.Const(1)))
				b.Return(b.Add(b.Add(r, second), area.At("[3]").Load()))
				b.Bind(base)
				b.Return(second)
			})
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			for _, d := range []uint64{0, 1, 500} {
				want := uint64(0)
				for k := uint64(0); k <= d; k++ {
					want += 9*k + 36
					if k > 0 {
						want += k + 3
					}
				}
				var got uint64
				onFreshGoroutine(func() { got = fn(d) })
				if got != want {
					t.Errorf("f(%d) = %d, want %d", d, got, want)
				}
			}
		})
	}
}

// TestSplitStackRetainsCalleeFinalizers: a caller bound to a generated
// callee keeps the callee's Finalizers share, so closing the callee first
// does not release resources the caller's calls still reach.
func TestSplitStackRetainsCalleeFinalizers(t *testing.T) {
	needSplit(t)
	callee := finished(t, func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) }).Clone()
	finalized := 0
	callee.Finalizers = backend.Finalizers{backend.FinalizerFunc(func() { finalized++ })}
	template, err := lowerTemplate(callee, compile.TargetSpec{}, managedGo(1<<10))
	if err != nil {
		t.Fatal(err)
	}
	code, err := template.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	caller := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
		b.Return(b.CallGo(b.CastNative(b.Symbol("callee")), b.Param()))
	})
	bound, err := caller.Bind(execution.Symbols{"callee": uint64(entry)})
	if err != nil {
		t.Fatal(err)
	}
	if err := code.Close(); err != nil || finalized != 0 {
		t.Fatalf("closing the callee ran its Finalizers under a live caller: %v, %d", err, finalized)
	}
	if r, err := bound.Call(execution.Words(uint64(1))...); err != nil || r != 2 {
		t.Fatalf("Call = %d, %v", r, err)
	}
	if err := bound.Close(); err != nil || finalized != 1 {
		t.Fatalf("closing the caller: %v, Finalizers ran %d times", err, finalized)
	}
	// The callee's resources are gone: binding to it again fails.
	if c, err := caller.Bind(execution.Symbols{"callee": uint64(entry)}); !errors.Is(err, execution.ErrClosed) {
		if c != nil {
			c.Close()
		}
		t.Fatalf("Bind after the callee's Finalizers ran: %v", err)
	}
}

// splitAtDepths runs call at every Go stack depth from 0 to 255 (in
// 64-byte frames) on fresh goroutines, so that wherever a goroutine's stack
// starts, some calls begin close to its end and take the slow path.
func splitAtDepths(call func()) {
	for depth := range 256 {
		onFreshGoroutine(func() { splitDescend(depth, call) })
	}
}

//go:noinline
func splitDescend(depth int, call func()) uint64 {
	var pad [6]uint64
	pad[depth%6] = uint64(depth)
	if depth > 0 {
		return splitDescend(depth-1, call) + pad[depth%6]
	}
	call()
	return pad[0]
}

// TestSplitStackTrampolineSpill enters a Go-managed function of the most
// register arguments through Code.Call, whose trampoline reserves the spill
// area the slow path writes, at every stack depth.
func TestSplitStackTrampolineSpill(t *testing.T) {
	needSplit(t)
	arity := abi.MaxArgumentsFor(runtime.GOARCH)
	for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
		f := managedGo(1 << 16)
		f.ABI = flavor
		template := splitTemplate(t, compile.TierOptimized, false, f, func(b *n.Builder) {
			area := n.StackData[[512]uint64](b)
			sum := b.Const(0)
			for k := range arity {
				x := b.Param()
				area.At(fmt.Sprintf("[%d]", 10*k)).Store(x)
				sum = b.Add(sum, b.Mul(area.At(fmt.Sprintf("[%d]", 10*k)).Load(), b.Const(uint64(k+1))))
			}
			b.Return(sum)
		})
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		args := make([]any, arity)
		want := uint64(0)
		for k := range args {
			args[k] = uint64(1000 + k)
			want += uint64(1000+k) * uint64(k+1)
		}
		splitAtDepths(func() {
			r, _, err := code.CallPair(execution.Words(args...)...)
			if err != nil || uint64(r) != want&uint64(^uintptr(0)) {
				t.Errorf("%v: Call = %#x, %v, want %#x", flavor, r, err, want)
			}
		})
	}
}

//go:noinline
func splitPointerCaller(fn func(uint64) uint64, d uint64) bool {
	var local [4]uint64
	p := &local[1]
	*p = 7
	fn(d)
	// The stack moved during fn: the copy adjusted p only if every frame
	// between fn's and this one unwound correctly.
	return p == &local[1] && *p == 7
}

// TestSplitStackCallerPointers keeps a pointer to the Go caller's own
// stack live across a generated recursion that grows the stack from its
// slow paths: the stack copy adjusts it only when the generated frames,
// the slow path's included, describe their SP deltas exactly.
func TestSplitStackCallerPointers(t *testing.T) {
	needSplit(t)
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), recursive(128, "self", false))
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			splitAtDepths(func() {
				if !splitPointerCaller(fn, 64) {
					t.Error("a stack pointer in the Go caller was not adjusted")
				}
			})
		})
	}
}

// TestBindGroupRejects covers BindGroup's argument errors and the counting
// of one registration per group.
func TestBindGroupRejects(t *testing.T) {
	needSplit(t)
	member := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
		b.Return(b.CallGo(b.CastNative(b.Symbol("other")), b.Param()))
	})
	other := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(2))) })
	for name, test := range map[string]struct {
		members  []execution.Member
		bindings execution.Symbols
	}{
		"empty":          {nil, nil},
		"unnamed member": {[]execution.Member{{Name: "", Template: other}}, nil},
		"duplicate name": {[]execution.Member{{Name: "other", Template: other}, {Name: "other", Template: other}}, nil},
		"nil template":   {[]execution.Member{{Name: "x"}}, nil},
		"unbound symbol": {[]execution.Member{{Name: "member", Template: member}}, nil},
		"unused binding": {[]execution.Member{{Name: "member", Template: member}, {Name: "other", Template: other}}, execution.Symbols{"unused": 1}},
	} {
		if codes, err := execution.BindGroup(test.members, test.bindings); err == nil {
			t.Errorf("%s: accepted %d codes", name, len(codes))
		}
	}
	used, _ := goregister.RegisteredFunctions()
	codes, err := execution.BindGroup([]execution.Member{{Name: "member", Template: member}, {Name: "other", Template: other}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := goregister.RegisteredFunctions(); after != used+1 {
		t.Errorf("a group of two took %d registrations", after-used)
	}
	if r, err := codes[0].Call(execution.Words(uint64(40))...); err != nil || r != 42 {
		t.Errorf("member(40) = %d, %v", r, err)
	}
	// A member of a bound group is a CallGo target for later Binds.
	entry, err := codes[1].EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	later, err := member.Bind(execution.Symbols{"other": uint64(entry)})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := later.Call(execution.Words(uint64(1))...); err != nil || r != 3 {
		t.Errorf("later(1) = %d, %v", r, err)
	}
}

// finalizedTemplate lowers build as a Go-managed function whose program
// carries a Finalizer counting into count.
func finalizedTemplate(t *testing.T, count *int, build func(*n.Builder)) *execution.Template {
	t.Helper()
	p := finished(t, build).Clone()
	p.Finalizers = backend.Finalizers{backend.FinalizerFunc(func() { *count++ })}
	template, err := lowerTemplate(p, compile.TargetSpec{}, managedGo(1<<10))
	if err != nil {
		t.Fatal(err)
	}
	return template
}

// TestSplitStackRetainsTransitively binds Y -> X -> E and closes the three
// Codes in every order (security review R2, H1): a callee's Finalizers run
// only once nothing that can reach it is open, so closing X does not free
// E's resources while Y can still call E through X.
func TestSplitStackRetainsTransitively(t *testing.T) {
	needSplit(t)
	orders := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	for _, order := range orders {
		var finalized [3]int // E, X, Y
		e := finalizedTemplate(t, &finalized[0], func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) })
		x := finalizedTemplate(t, &finalized[1], func(b *n.Builder) {
			b.Return(b.Add(b.CallGo(b.CastNative(b.Symbol("e")), b.Param()), b.Const(10)))
		})
		y := finalizedTemplate(t, &finalized[2], func(b *n.Builder) {
			b.Return(b.Add(b.CallGo(b.CastNative(b.Symbol("x")), b.Param()), b.Const(100)))
		})
		var codes [3]*execution.Code
		var err error
		if codes[0], err = e.Bind(nil); err != nil {
			t.Fatal(err)
		}
		entry := func(c *execution.Code) uint64 {
			address, err := c.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			return uint64(address)
		}
		if codes[1], err = x.Bind(execution.Symbols{"e": entry(codes[0])}); err != nil {
			t.Fatal(err)
		}
		if codes[2], err = y.Bind(execution.Symbols{"x": entry(codes[1])}); err != nil {
			t.Fatal(err)
		}
		closed := [3]bool{}
		for _, k := range order {
			if err := codes[k].Close(); err != nil {
				t.Fatal(err)
			}
			closed[k] = true
			// A Code's resources live while it, or a Code that can reach
			// it, is open.
			want := [3]int{}
			for i := range want {
				live := false
				for j := i; j < 3; j++ {
					live = live || !closed[j]
				}
				if !live {
					want[i] = 1
				}
			}
			if finalized != want {
				t.Fatalf("order %v, after closing %d: Finalizers ran %v, want %v", order, k, finalized, want)
			}
			if !closed[2] {
				if r, err := codes[2].Call(execution.Words(uint64(1))...); err != nil || r != 112 {
					t.Fatalf("order %v: Y(1) = %d, %v", order, r, err)
				}
			}
		}
	}
}

// TestSplitStackGroupRetains: a BindGroup's members share their Finalizers'
// lifetime, which a Code bound to a member extends.
func TestSplitStackGroupRetains(t *testing.T) {
	needSplit(t)
	for _, callerFirst := range []bool{false, true} {
		var finalized [3]int
		parity := func(other string, zero uint64) func(*n.Builder) {
			return func(b *n.Builder) {
				d := b.Param()
				base, rec := b.NewLabel(), b.NewLabel()
				b.Branch(b.IsZero(d), base)
				b.Jump(rec)
				b.Bind(rec)
				b.Return(b.CallGo(b.CastNative(b.Symbol(other)), b.Sub(d, b.Const(1))))
				b.Bind(base)
				b.Return(b.Const(zero))
			}
		}
		even := finalizedTemplate(t, &finalized[0], parity("odd", 1))
		odd := finalizedTemplate(t, &finalized[1], parity("even", 0))
		codes, err := execution.BindGroup([]execution.Member{{Name: "even", Template: even}, {Name: "odd", Template: odd}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		entry, err := codes[1].EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		caller := finalizedTemplate(t, &finalized[2], func(b *n.Builder) {
			b.Return(b.CallGo(b.CastNative(b.Symbol("odd")), b.Param()))
		})
		bound, err := caller.Bind(execution.Symbols{"odd": uint64(entry)})
		if err != nil {
			t.Fatal(err)
		}
		if callerFirst {
			bound.Close()
			codes[0].Close()
			if finalized != [3]int{0, 0, 1} {
				t.Fatalf("one member open: %v", finalized)
			}
			codes[1].Close()
			if finalized != [3]int{1, 1, 1} {
				t.Fatalf("all closed: %v", finalized)
			}
			continue
		}
		codes[0].Close()
		codes[1].Close()
		if finalized != [3]int{} {
			t.Fatalf("members closed under a live caller: %v", finalized)
		}
		if r, err := bound.Call(execution.Words(uint64(7))...); err != nil || r != 1 {
			t.Fatalf("caller(7) = %d, %v", r, err)
		}
		bound.Close()
		if finalized != [3]int{1, 1, 1} {
			t.Fatalf("all closed: %v", finalized)
		}
	}
}

// TestSplitStackCallSignatures: Bind compares a generated CallGo target's
// signature with the call's (security review R2, M1). On 386 a callee with
// more parameters than the call passes would write its result into the
// caller's frame; everywhere a mismatch is ErrInvalidFunction.
func TestSplitStackCallSignatures(t *testing.T) {
	needSplit(t)
	eight := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
		sum := b.Const(0)
		for range 6 {
			sum = b.Add(sum, b.Param())
		}
		b.Return(sum)
	})
	callee, err := eight.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := callee.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	floatSig := abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}
	floatCallee, err := splitSignatureTemplate(t, compile.TierOptimized, false, managedGo(1<<10), floatSig, func(b *n.Builder) { b.Return(b.CastUnsigned(b.Param(), 64)) }).Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	floatEntry, err := floatCallee.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	call := func(arity int, floats uint64) *execution.Template {
		return splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
			x := b.Param()
			// A stack area above the call's arguments, whose canaries a
			// misplaced 386 result would overwrite.
			area := n.StackData[[8]uint64](b)
			for k := range 8 {
				area.At(fmt.Sprintf("[%d]", k)).Store(b.Const(uint64(0xc0de00 + k)))
			}
			args := make([]n.Value, arity)
			for k := range args {
				args[k] = x
			}
			r := floatCall(b, abi.Go, b.CastNative(b.Symbol("callee")), floats, args...)
			for k := range 8 {
				r = b.Add(r, b.Xor(area.At(fmt.Sprintf("[%d]", k)).Load(), b.Const(uint64(0xc0de00+k))))
			}
			b.Return(r)
		})
	}
	for _, c := range []struct {
		arity  int
		floats uint64
		target uint64
		ok     bool
	}{
		{6, 0, uint64(entry), true},
		{1, 0, uint64(entry), false},
		{0, 0, uint64(entry), false},
		{7, 0, uint64(entry), false},
		{1, fArg(0), uint64(floatEntry), true},
		{1, 0, uint64(floatEntry), false},
		{6, fResult64, uint64(entry), false},
	} {
		code, err := call(c.arity, c.floats).Bind(execution.Symbols{"callee": c.target})
		if !c.ok {
			if !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("arity %d floats %#x: Bind = %v, want ErrInvalidFunction", c.arity, uint64(c.floats), err)
			}
			if code != nil {
				code.Close()
			}
			continue
		}
		if err != nil {
			t.Fatalf("arity %d floats %#x: %v", c.arity, uint64(c.floats), err)
		}
		if c.arity == 6 {
			if r, err := code.Call(execution.Words(uint64(3))...); err != nil || r != 18 {
				t.Errorf("matching call = %d, %v; the canaries changed if it is off", r, err)
			}
		}
		code.Close()
	}
}

// TestSplitRawCallRefused: the package-level raw call helpers refuse a bound
// split entry, whose slow path their trampolines cannot hold (security
// review R2, L1).
func TestSplitRawCallRefused(t *testing.T) {
	needSplit(t)
	// Both ABIs: a C-ABI Go-managed entry has a split prologue too (L1b).
	for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
		f := managedGo(1 << 10)
		f.ABI = flavor
		code, err := splitTemplate(t, compile.TierOptimized, false, f, func(b *n.Builder) { b.Return(b.Param()) }).Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		entry, err := code.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		var words execution.ArgumentWords
		for name, call := range map[string]func(){
			"Call":              func() { execution.Call(flavor, entry, &words, 0) },
			"CallWithArity":     func() { execution.CallWithArity(flavor, entry, &words, 0, 1) },
			"CallPairWithArity": func() { execution.CallPairWithArity(flavor, entry, &words, 0, 1) },
		} {
			func() {
				defer func() {
					if r, _ := recover().(error); !errors.Is(r, execution.ErrInvalidCodeOptions) {
						t.Errorf("%v %s: recovered %v", flavor, name, r)
					}
				}()
				call()
			}()
		}
	}
}

// TestSplitRawFrameChecked: raw bytes that claim a split prologue without
// one do not bind (security review R2, L2): goregister decodes the check.
func TestSplitRawFrameChecked(t *testing.T) {
	needSplit(t)
	word := []byte{0xc3}
	switch runtime.GOARCH {
	case "arm64":
		word = []byte{0xc0, 0x03, 0x5f, 0xd6}
	case "riscv64":
		word = []byte{0x67, 0x80, 0, 0}
	case "loong64":
		word = []byte{0x20, 0, 0, 0x4c}
	case "ppc64le":
		word = []byte{0x20, 0, 0x80, 0x4e}
	}
	code := bytes.Repeat(word, 64/len(word))
	options := execution.CodeOptions{ABI: abi.Go, GoManaged: true, StackBytes: 1024}
	if runtime.GOARCH == "386" {
		options.StackBytes = 512
	}
	frame := goregister.Frame{Name: "raw.split", CodeBytes: len(code), FrameBytes: options.StackBytes,
		SP: []goregister.SPPoint{{PC: 0, Delta: 0}}, PointerFree: true, Splittable: true}
	if runtime.GOARCH == "386" {
		frame.ArgBytes = 8
	}
	c, err := execution.NewTemplate(code, nil, nil, options, frame).Bind(nil)
	if !errors.Is(err, compile.ErrInvalidFunction) {
		if c != nil {
			c.Close()
		}
		t.Fatalf("Bind of a frame claiming a split prologue: %v, want ErrInvalidFunction", err)
	}
}

type splitCountingFinalizer struct{ runs *int }

func (f *splitCountingFinalizer) Finalize() { *f.runs++ }

// TestSplitRegistryDropsFinalizers: once a split Code's Finalizers have run,
// the registry of CallGo targets keeps no reference to them (security
// review R2, L3): the list becomes garbage.
func TestSplitRegistryDropsFinalizers(t *testing.T) {
	needSplit(t)
	collected := make(chan struct{})
	runs := 0
	func() {
		p := finished(t, func(b *n.Builder) { b.Return(b.Param()) }).Clone()
		f := &splitCountingFinalizer{runs: &runs}
		runtime.AddCleanup(f, func(ch chan struct{}) { close(ch) }, collected)
		p.Finalizers = backend.Finalizers{f}
		template, err := lowerTemplate(p, compile.TargetSpec{}, managedGo(1<<10))
		if err != nil {
			t.Fatal(err)
		}
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := code.Close(); err != nil || runs != 1 {
			t.Fatalf("Close: %v, Finalizers ran %d times", err, runs)
		}
	}()
	for range 20 {
		runtime.GC()
		select {
		case <-collected:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("the registry keeps a closed split Code's Finalizers alive")
}

// TestSplitCallSignatureCountsDefaultWidth: an OpCallGo argument whose
// instruction leaves Bits zero is 64 bits wide, two native words on 386; the
// SSA pipeline's call signature counts it so, and the call binds (security
// review R2, I7).
func TestSplitCallSignatureCountsDefaultWidth(t *testing.T) {
	needSplit(t)
	callee := splitTemplate(t, compile.TierOptimized, false, managedGo(1<<10), func(b *n.Builder) {
		b.Return(b.Add(b.Param(), b.Const(1)))
	})
	code, err := callee.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	pointer := uint8(64)
	if runtime.GOARCH == "386" {
		pointer = 32
	}
	p := &ir.Program{Result: 3, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Imm: 41}, // Bits 0: 64 bits
		{Op: ir.OpConst, Bits: pointer, Symbol: "callee"},
		{Op: ir.OpCallGo, Bits: 64, Args: []int{2, 1}},
	}}
	for _, ssa := range []bool{false, true} {
		t.Run(fmt.Sprint("ssa=", ssa), func(t *testing.T) {
			if ssa {
				compile.WithSSAPipeline(t)
			}
			template, err := lowerTemplate(p, compile.TargetSpec{}, managedGo(1<<10))
			if err != nil {
				t.Fatal(err)
			}
			caller, err := template.Bind(execution.Symbols{"callee": uint64(entry)})
			if err != nil {
				t.Fatalf("a matching call with a Bits-0 argument: %v", err)
			}
			defer caller.Close()
			if r, err := caller.Call(execution.Words(uint64(0))...); err != nil || r != 42 {
				t.Fatalf("caller = %d, %v", r, err)
			}
		})
	}
}

// TestSplitStackProbedFrames runs Go-managed frames above 4096 bytes,
// whose prologues probe the stack below SP before SP moves (the probes are
// unconditional; the split check has already made room), in every
// pipeline: the runtime's unwinder walks them (their Go frame tables take
// the probes' bytes into account), the stack grows under them, and a panic
// unwinds through them.
func TestSplitStackProbedFrames(t *testing.T) {
	needSplit(t)
	callers := uint64(reflect.ValueOf(splitCallersLeaf).Pointer())
	panics := uint64(reflect.ValueOf(splitPanicLeaf).Pointer())
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), recursive(512, "self", true))
			if frame := template.Report().StackBytes(); frame <= 4096 {
				t.Fatalf("frame %d, want one above 4096", frame)
			}
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": callers})
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			var got uint64
			onFreshGoroutine(func() { got = fn(2000) })
			if want := uint64(2000 * 2001 / 2); got != want {
				t.Fatalf("f(2000) = %d, want %d", got, want)
			}
			generated := 0
			for _, name := range splitCallers {
				if name == "nyanjit.generated" {
					generated++
				}
			}
			if generated < 20 {
				t.Fatalf("callers %q: %d generated frames", splitCallers, generated)
			}
			codes, err = execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": panics})
			if err != nil {
				t.Fatal(err)
			}
			fn = recursionFunc(t, codes[0])
			onFreshGoroutine(func() {
				defer func() {
					if r, ok := recover().(splitPanic); !ok || r.depth != 0 {
						t.Errorf("recovered %v", r)
					}
				}()
				fn(300)
				t.Error("no panic")
			})
		})
	}
}
