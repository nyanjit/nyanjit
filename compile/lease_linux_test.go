//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func mustLease(tb testing.TB, c *execution.Code) *execution.Lease {
	tb.Helper()
	l, err := c.Lease()
	if err != nil {
		tb.Fatal(err)
	}
	return l
}

// leaseFixed calls l with args through call1 … call4 (call for none).
func leaseFixed(l *execution.Lease, args ...uintptr) (uintptr, error) {
	switch len(args) {
	case 1:
		return l.Call1(args[0])
	case 2:
		return l.Call2(args[0], args[1])
	case 3:
		return l.Call3(args[0], args[1], args[2])
	case 4:
		return l.Call4(args[0], args[1], args[2], args[3])
	}
	return l.Call(args...)
}

// leaseAdd1 is a fresh C entry x+1 whose Finalizers set ran (counting runs).
func leaseAdd1(tb testing.TB, ran *atomic.Int32) *execution.Code {
	tb.Helper()
	program := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: callNative}, {Op: ir.OpConst, Bits: callNative, Imm: 1}, {Op: ir.OpAdd, Bits: callNative, A: 0, B: 1}}, Result: 2,
		Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { ran.Add(1) })}}
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
	if err != nil {
		tb.Fatal(err)
	}
	return code
}

// TestLeaseMatchesCall checks every lease call against Code.Call, for 4
// entry kinds x 0-4 argument words, and ErrArity.
func TestLeaseMatchesCall(t *testing.T) {
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			c := callEntry(t, kind, arity)
			l := mustLease(t, c)
			args := []uintptr{11, 200, 3000, 40000}[:arity]
			want, err := c.Call(args...)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := leaseFixed(l, args...); err != nil || got != want {
				t.Fatalf("%s/%d: lease fixed = %d, %v; Call = %d", callKinds[kind].name, arity, got, err, want)
			}
			if got, err := l.Call(args...); err != nil || got != want {
				t.Fatalf("%s/%d: lease call = %d, %v; Call = %d", callKinds[kind].name, arity, got, err, want)
			}
			if arity != 1 {
				if _, err := l.Call1(1); err != execution.ErrArity {
					t.Fatalf("%s/%d: lease call1 = %v, want ErrArity", callKinds[kind].name, arity, err)
				}
			}
			l.Release()
		}
	}
}

// TestLeaseFloatEntry: an entry outside the fixed plan (a float
// parameter) takes Call's general path through the lease.
func TestLeaseFloatEntry(t *testing.T) {
	b := n.NewBuilder()
	x := b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: 64})
	b.Return(b.FToUnsigned(b.FAdd(x, b.Float64(2)), 64))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	c, err := n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	l := mustLease(t, c)
	defer l.Release()
	args := execution.Words(float64(40))
	want, err := c.Call(args...)
	if err != nil || want != 42 {
		t.Fatalf("Call = %d, %v", want, err)
	}
	if got, err := l.Call(args...); err != nil || got != want {
		t.Fatalf("lease call = %d, %v; want %d", got, err, want)
	}
}

// TestLeaseCloseRaces: 8 goroutines call through leases (one shared, the
// others their own) while Close runs. Calls after Close return ErrClosed,
// new leases are refused, the Finalizers wait for the last release and
// run once.
func TestLeaseCloseRaces(t *testing.T) {
	for round := range 64 {
		var ran atomic.Int32
		code := leaseAdd1(t, &ran)
		shared := mustLease(t, code)
		start := make(chan struct{})
		var wg sync.WaitGroup
		leases := make([]*execution.Lease, 8)
		for w := range leases {
			leases[w] = shared
			if w%2 == 1 {
				leases[w] = mustLease(t, code)
			}
			wg.Go(func() {
				<-start
				l := leases[w]
				for i := range 512 {
					r, err := l.Call1(uintptr(i))
					switch {
					case err == execution.ErrClosed:
						return
					case err != nil || r != uintptr(i)+1:
						t.Errorf("round %d: %d, %v", round, r, err)
						return
					}
				}
			})
		}
		wg.Go(func() {
			<-start
			runtime.Gosched()
			if err := code.Close(); err != nil {
				t.Error(err)
			}
		})
		close(start)
		wg.Wait()
		if _, err := shared.Call1(1); err != execution.ErrClosed {
			t.Fatalf("round %d: lease call after Close: %v", round, err)
		}
		if _, err := code.Lease(); err != execution.ErrClosed {
			t.Fatalf("round %d: lease after Close: %v", round, err)
		}
		released := map[*execution.Lease]bool{}
		for _, l := range leases {
			if ran.Load() != 0 {
				t.Fatalf("round %d: Finalizers ran with leases held", round)
			}
			if !released[l] {
				released[l] = true
				l.Release()
			}
		}
		if got := ran.Load(); got != 1 {
			t.Fatalf("round %d: Finalizers ran %d times after the last release", round, got)
		}
	}
}

// TestLeaseReleaseOnce: a second release of one lease, sequential or
// concurrent, must not end other admissions; calls after release fail.
func TestLeaseReleaseOnce(t *testing.T) {
	var ran atomic.Int32
	code := leaseAdd1(t, &ran)
	a, b := mustLease(t, code), mustLease(t, code)
	a.Release()
	a.Release()
	if _, err := a.Call1(1); err != execution.ErrClosed {
		t.Fatalf("call after release (Code open): %v", err)
	}
	if r, err := b.Call1(1); err != nil || r != 2 {
		t.Fatalf("other lease = %d, %v", r, err)
	}
	// Concurrent releases of one lease end its admission once: only the
	// one that wins released touches the lease's code (race-free).
	for range 2000 {
		c := mustLease(t, code)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				<-start
				c.Release()
			})
		}
		close(start)
		wg.Wait()
	}
	if err := code.Close(); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 0 {
		t.Fatal("a repeated release ended another lease's admission: Finalizers ran with a lease held")
	}
	b.Release()
	if ran.Load() != 1 {
		t.Fatalf("Finalizers ran %d times after the last release", ran.Load())
	}
}

// TestLeasePanic: a Go panic under a lease call unwinds through the
// generated frames; the lease keeps its admission and stays usable, and
// Close's Finalizers wait for its release.
func TestLeasePanic(t *testing.T) {
	var ran atomic.Int32
	program := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: callNative},
		{Op: ir.OpConst, Bits: callNative, Imm: uint64(reflect.ValueOf(callPanicker).Pointer())},
		{Op: ir.OpCallGo, Bits: callNative, Args: []int{1, 0}},
	}, Result: 2, Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { ran.Add(1) })}}
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	if err != nil {
		t.Fatal(err)
	}
	l := mustLease(t, code)
	for range 3 {
		func() {
			defer func() {
				if v := recover(); v != "boom" {
					t.Fatalf("recovered %v", v)
				}
			}()
			l.Call1(13)
			t.Fatal("no panic")
		}()
		if r, err := l.Call1(4); err != nil || r != 5 {
			t.Fatalf("after the panic: %d, %v", r, err)
		}
	}
	if err := code.Close(); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 0 {
		t.Fatal("Finalizers ran with the lease held")
	}
	if _, err := l.Call1(4); err != execution.ErrClosed {
		t.Fatalf("after Close: %v", err)
	}
	l.Release()
	if ran.Load() != 1 {
		t.Fatal("Finalizers did not run at the release")
	}
}

var leaseVictim struct {
	code *execution.Code
	ran  atomic.Int32
	bad  atomic.Bool
}

// leaseCloseAndCollect closes the victim Code from inside a call through a
// lease that nothing else references, collects garbage and lets cleanups
// run; the Finalizers must still wait for the call.
func leaseCloseAndCollect(x uintptr) uintptr {
	_ = leaseVictim.code.Close()
	for range 20 {
		runtime.GC()
		runtime.Gosched()
	}
	if leaseVictim.ran.Load() != 0 {
		leaseVictim.bad.Store(true)
	}
	return x + 1
}

// TestLeaseKeptAliveDuringCall: the lease's GC cleanup must not end its
// admission while a call through it runs, although the caller holds no
// other reference to the lease. Afterwards the unreachable lease is
// collected and its admission ends: a forgotten lease does not block the
// Finalizers forever.
func TestLeaseKeptAliveDuringCall(t *testing.T) {
	program := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: callNative},
		{Op: ir.OpConst, Bits: callNative, Imm: uint64(reflect.ValueOf(leaseCloseAndCollect).Pointer())},
		{Op: ir.OpCallGo, Bits: callNative, Args: []int{1, 0}},
	}, Result: 2, Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { leaseVictim.ran.Add(1) })}}
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	if err != nil {
		t.Fatal(err)
	}
	leaseVictim.code = code
	func() {
		r, err := mustLease(t, code).Call1(4)
		if err != nil || r != 5 {
			t.Errorf("call = %d, %v", r, err)
		}
	}()
	if leaseVictim.bad.Load() {
		t.Fatal("the lease's cleanup ended its admission during a call: Finalizers ran under it")
	}
	// Cleanups run on their own goroutine: give it time under load (QEMU).
	for deadline := time.Now().Add(10 * time.Second); leaseVictim.ran.Load() == 0 && time.Now().Before(deadline); {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if leaseVictim.ran.Load() != 1 {
		t.Fatal("an unreachable lease kept its admission: Finalizers did not run")
	}
}

// TestLeaseEscapesStackAddress: uintptr(unsafe.Pointer(&local)) through
// the lease calls must keep local in the heap (uintptrescapes).
func TestLeaseEscapesStackAddress(t *testing.T) {
	code := callManaged(t, "escape", func(b *n.Builder) {
		p := b.ParamNative()
		v := b.CallGo(b.ConstNative(uint64(reflect.ValueOf(callWriteAfterMove).Pointer())), b.Const(1))
		b.Store64(p, v)
		b.Return(b.Const(0))
	})
	l := mustLease(t, code)
	defer l.Release()
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			var local uint64
			var err error
			if g%2 == 0 {
				_, err = l.Call1(uintptr(unsafe.Pointer(&local)))
			} else {
				_, err = l.Call(uintptr(unsafe.Pointer(&local)))
			}
			if err != nil {
				t.Error(err)
			}
			if local != 99 {
				t.Errorf("local = %d after the call; want 99", local)
			}
		})
	}
	wg.Wait()
}

// TestLeaseWorkspace: one lease shared by 8 goroutines calling a
// StackNoUse entry under register pressure: each call needs a workspace of
// its own.
func TestLeaseWorkspace(t *testing.T) {
	program := &ir.Program{}
	add := func(ins ir.Instruction) int {
		program.Instructions = append(program.Instructions, ins)
		return len(program.Instructions) - 1
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: callNative})
	var live []int
	var coefficient uint64
	for i := range 48 {
		k := add(ir.Instruction{Op: ir.OpConst, Bits: callNative, Imm: uint64(i*7 + 3)})
		live = append(live, add(ir.Instruction{Op: ir.OpMul, Bits: callNative, A: x, B: k}))
		coefficient += uint64(i*7 + 3)
	}
	sum := live[len(live)-1]
	for i := len(live) - 2; i >= 0; i-- {
		sum = add(ir.Instruction{Op: ir.OpAdd, Bits: callNative, A: sum, B: live[i]})
	}
	program.Result = sum
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackNoUse}})
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	l := mustLease(t, code)
	defer l.Release()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 20000 {
				x := uintptr(g*100000 + i)
				want := uintptr(uint64(x) * coefficient)
				var r uintptr
				var err error
				if i%2 == 0 {
					r, err = l.Call1(x)
				} else {
					r, err = l.Call(x)
				}
				if err != nil || r != want {
					t.Errorf("f(%d) = %d, %v; want %d", x, r, err, want)
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestLeaseReleaseRacesCallDemo is misuse on purpose: a release racing
// calls through its lease. Run it alone with -race and LEASE_RACE_DEMO=1;
// the race detector must report it.
func TestLeaseReleaseRacesCallDemo(t *testing.T) {
	if os.Getenv("LEASE_RACE_DEMO") == "" {
		t.Skip("LEASE_RACE_DEMO not set")
	}
	var ran atomic.Int32
	code := leaseAdd1(t, &ran)
	defer code.Close()
	keep := mustLease(t, code) // keeps the mapping: the demo itself stays memory safe
	defer keep.Release()
	l := mustLease(t, code)
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 1000 {
			l.Call1(uintptr(i))
		}
	})
	wg.Go(func() {
		runtime.Gosched()
		l.Release()
	})
	wg.Wait()
}

// BenchmarkLeaseEnter is BenchmarkFCEnter through a lease: call1 … call4
// ("fixed"), and call ("call").
func BenchmarkLeaseEnter(b *testing.B) {
	callSkip(b)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			for _, form := range []string{"fixed", "call"} {
				if arity == 0 && form == "fixed" {
					continue
				}
				b.Run(fmt.Sprintf("%s/%d/lease-%s", callKinds[kind].name, arity, form), func(b *testing.B) {
					c := callEntry(b, kind, arity)
					l := mustLease(b, c)
					defer l.Release()
					var r uintptr
					var err error
					b.ReportAllocs()
					b.ResetTimer()
					switch {
					case arity == 0:
						for range b.N {
							r, err = l.Call()
						}
					case form == "call" && arity == 1:
						for i := range b.N {
							r, err = l.Call(uintptr(i))
						}
					case form == "call" && arity == 2:
						for i := range b.N {
							r, err = l.Call(uintptr(i), 2)
						}
					case form == "call" && arity == 3:
						for i := range b.N {
							r, err = l.Call(uintptr(i), 2, 3)
						}
					case form == "call" && arity == 4:
						for i := range b.N {
							r, err = l.Call(uintptr(i), 2, 3, 4)
						}
					case arity == 1:
						for i := range b.N {
							r, err = l.Call1(uintptr(i))
						}
					case arity == 2:
						for i := range b.N {
							r, err = l.Call2(uintptr(i), 2)
						}
					case arity == 3:
						for i := range b.N {
							r, err = l.Call3(uintptr(i), 2, 3)
						}
					case arity == 4:
						for i := range b.N {
							r, err = l.Call4(uintptr(i), 2, 3, 4)
						}
					}
					if err != nil {
						b.Fatal(err)
					}
					callSink = r
				})
			}
		}
	}
}

// BenchmarkLeaseLocked is nyancc's shape: a read lock around each call,
// through Code (fixed call1) or a lease.
func BenchmarkLeaseLocked(b *testing.B) {
	callSkip(b)
	c := callEntry(b, 0, 1)
	var mu sync.RWMutex
	b.Run("go/1/rlock-fixed", func(b *testing.B) {
		var r uintptr
		for i := range b.N {
			mu.RLock()
			r, _ = c.Call1(uintptr(i))
			mu.RUnlock()
		}
		callSink = r
	})
	b.Run("go/1/rlock-lease", func(b *testing.B) {
		l := mustLease(b, c)
		defer l.Release()
		var r uintptr
		for i := range b.N {
			mu.RLock()
			r, _ = l.Call1(uintptr(i))
			mu.RUnlock()
		}
		callSink = r
	})
}

// BenchmarkLeaseTake is taking and releasing one lease (the admission
// plus the GC cleanup's registration and Stop).
func BenchmarkLeaseTake(b *testing.B) {
	callSkip(b)
	c := callEntry(b, 0, 1)
	b.ReportAllocs()
	for range b.N {
		l, err := c.Lease()
		if err != nil {
			b.Fatal(err)
		}
		l.Release()
	}
}
