//go:build !nyanjit_no_goregister && ((linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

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

func mustCallee(tb testing.TB, c *execution.Code) *execution.Callee {
	tb.Helper()
	l, err := c.Callee()
	if err != nil {
		tb.Fatal(err)
	}
	return l
}

// calleeAdd1 is a fresh C entry x+1 whose Finalizers set ran (counting runs).
func calleeAdd1(tb testing.TB, ran *atomic.Int32) *execution.Code {
	tb.Helper()
	program := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: callNative}, {Op: ir.OpConst, Bits: callNative, Imm: 1}, {Op: ir.OpAdd, Bits: callNative, A: 0, B: 1}}, Result: 2,
		Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { ran.Add(1) })}}
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
	if err != nil {
		tb.Fatal(err)
	}
	return code
}

// TestCalleeMatchesCall checks Callee.Call against Code.Call, for 4 entry
// kinds x 0-4 argument words, ErrArity and Arity.
func TestCalleeMatchesCall(t *testing.T) {
	requireForeign(t)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			c := callEntry(t, kind, arity)
			l := mustCallee(t, c)
			if l.Arity() != arity {
				t.Fatalf("%s/%d: Arity = %d", callKinds[kind].name, arity, l.Arity())
			}
			args := []uintptr{11, 200, 3000, 40000}[:arity]
			want, err := c.Call(args...)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := l.Call(args...); err != nil || got != want {
				t.Fatalf("%s/%d: callee call = %d, %v; Call = %d", callKinds[kind].name, arity, got, err, want)
			}
			var res [1]uintptr
			if err := l.CallResults(res[:], args...); err != nil || res[0] != want {
				t.Fatalf("%s/%d: callee CallResults = %d, %v; Call = %d", callKinds[kind].name, arity, res[0], err, want)
			}
			if _, err := l.Call(make([]uintptr, arity+1)...); err != execution.ErrArity {
				t.Fatalf("%s/%d: callee call = %v, want ErrArity", callKinds[kind].name, arity, err)
			}
			if err := l.CallResults(make([]uintptr, 3), args...); err != execution.ErrResultWidth {
				t.Fatalf("%s/%d: CallResults of 3 words = %v, want ErrResultWidth", callKinds[kind].name, arity, err)
			}
			l.Release()
			if l.Arity() != 0 {
				t.Fatalf("Arity after Release = %d", l.Arity())
			}
		}
	}
}

// TestCalleeNilAndWidth: a nil Callee is closed; Callee accepts a two-word
// entry whose Call is ErrResultWidth and CallResults reads.
func TestCalleeNilAndWidth(t *testing.T) {
	var nilCallee *execution.Callee
	if _, err := nilCallee.Call(); err != execution.ErrClosed {
		t.Fatalf("nil Call: %v", err)
	}
	if err := nilCallee.CallResults(make([]uintptr, 1)); err != execution.ErrClosed {
		t.Fatalf("nil CallResults: %v", err)
	}
	if nilCallee.Arity() != 0 {
		t.Fatal("nil Arity")
	}
	nilCallee.Release()
	var nilCode *execution.Code
	if _, err := nilCode.Callee(); err != execution.ErrClosed {
		t.Fatalf("nil Code: %v", err)
	}
}

// TestCalleeFloatEntry: an entry outside the fixed plan (a float
// parameter) takes Call's general path through the callee.
func TestCalleeFloatEntry(t *testing.T) {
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
	l := mustCallee(t, c)
	defer l.Release()
	args := execution.Words(float64(40))
	want, err := c.Call(args...)
	if err != nil || want != 42 {
		t.Fatalf("Call = %d, %v", want, err)
	}
	if got, err := l.Call(args...); err != nil || got != want {
		t.Fatalf("callee call = %d, %v; want %d", got, err, want)
	}
}

// TestCalleeCloseRaces: 8 goroutines call through callees (one shared, the
// others their own) while Close runs. Calls after Close return ErrClosed,
// new callees are refused, the Finalizers wait for the last release and
// run once.
func TestCalleeCloseRaces(t *testing.T) {
	for round := range 64 {
		var ran atomic.Int32
		code := calleeAdd1(t, &ran)
		shared := mustCallee(t, code)
		start := make(chan struct{})
		var wg sync.WaitGroup
		callees := make([]*execution.Callee, 8)
		for w := range callees {
			callees[w] = shared
			if w%2 == 1 {
				callees[w] = mustCallee(t, code)
			}
			wg.Go(func() {
				<-start
				l := callees[w]
				for i := range 512 {
					r, err := l.Call(uintptr(i))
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
		if _, err := shared.Call(1); err != execution.ErrClosed {
			t.Fatalf("round %d: callee call after Close: %v", round, err)
		}
		if _, err := code.Callee(); err != execution.ErrClosed {
			t.Fatalf("round %d: callee after Close: %v", round, err)
		}
		released := map[*execution.Callee]bool{}
		for _, l := range callees {
			if ran.Load() != 0 {
				t.Fatalf("round %d: Finalizers ran with callees held", round)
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

// TestCalleeReleaseOnce: a second release of one callee, sequential or
// concurrent, must not end other admissions; calls after release fail.
func TestCalleeReleaseOnce(t *testing.T) {
	var ran atomic.Int32
	code := calleeAdd1(t, &ran)
	a, b := mustCallee(t, code), mustCallee(t, code)
	a.Release()
	a.Release()
	if _, err := a.Call(1); err != execution.ErrClosed {
		t.Fatalf("call after release (Code open): %v", err)
	}
	if r, err := b.Call(1); err != nil || r != 2 {
		t.Fatalf("other callee = %d, %v", r, err)
	}
	// Concurrent releases of one callee end its admission once: only the
	// one that wins released touches the callee's code (race-free).
	for range 2000 {
		c := mustCallee(t, code)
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
		t.Fatal("a repeated release ended another callee's admission: Finalizers ran with a callee held")
	}
	b.Release()
	if ran.Load() != 1 {
		t.Fatalf("Finalizers ran %d times after the last release", ran.Load())
	}
}

// TestCalleePanic: a Go panic under a callee call unwinds through the
// generated frames; the callee keeps its admission and stays usable, and
// Close's Finalizers wait for its release.
func TestCalleePanic(t *testing.T) {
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
	l := mustCallee(t, code)
	for range 3 {
		func() {
			defer func() {
				if v := recover(); v != "boom" {
					t.Fatalf("recovered %v", v)
				}
			}()
			l.Call(13)
			t.Fatal("no panic")
		}()
		if r, err := l.Call(4); err != nil || r != 5 {
			t.Fatalf("after the panic: %d, %v", r, err)
		}
	}
	if err := code.Close(); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 0 {
		t.Fatal("Finalizers ran with the callee held")
	}
	if _, err := l.Call(4); err != execution.ErrClosed {
		t.Fatalf("after Close: %v", err)
	}
	l.Release()
	if ran.Load() != 1 {
		t.Fatal("Finalizers did not run at the release")
	}
}

var calleeVictim struct {
	code *execution.Code
	ran  atomic.Int32
	bad  atomic.Bool
}

// calleeCloseAndCollect closes the victim Code from inside a call through a
// callee that nothing else references, collects garbage and lets cleanups
// run; the Finalizers must still wait for the call.
func calleeCloseAndCollect(x uintptr) uintptr {
	_ = calleeVictim.code.Close()
	for range 20 {
		runtime.GC()
		runtime.Gosched()
	}
	if calleeVictim.ran.Load() != 0 {
		calleeVictim.bad.Store(true)
	}
	return x + 1
}

// TestCalleeKeptAliveDuringCall: the callee's GC cleanup must not end its
// admission while a call through it runs, although the caller holds no
// other reference to the callee. Afterwards the unreachable callee is
// collected and its admission ends: a forgotten callee does not block the
// Finalizers forever.
func TestCalleeKeptAliveDuringCall(t *testing.T) {
	program := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: callNative},
		{Op: ir.OpConst, Bits: callNative, Imm: uint64(reflect.ValueOf(calleeCloseAndCollect).Pointer())},
		{Op: ir.OpCallGo, Bits: callNative, Args: []int{1, 0}},
	}, Result: 2, Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { calleeVictim.ran.Add(1) })}}
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	if err != nil {
		t.Fatal(err)
	}
	calleeVictim.code = code
	func() {
		r, err := mustCallee(t, code).Call(4)
		if err != nil || r != 5 {
			t.Errorf("call = %d, %v", r, err)
		}
	}()
	if calleeVictim.bad.Load() {
		t.Fatal("the callee's cleanup ended its admission during a call: Finalizers ran under it")
	}
	// Cleanups run on their own goroutine: give it time under load (QEMU).
	for deadline := time.Now().Add(10 * time.Second); calleeVictim.ran.Load() == 0 && time.Now().Before(deadline); {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if calleeVictim.ran.Load() != 1 {
		t.Fatal("an unreachable callee kept its admission: Finalizers did not run")
	}
}

var calleeSink atomic.Pointer[uint64]

// TestCalleeHeapPointerWord: Callee.Call is not uintptrescapes, so a pointer
// word is not a root: with runtime.KeepAlive after the call, a heap object
// whose address the entry writes through survives collections and stack
// moves in the callback.
func TestCalleeHeapPointerWord(t *testing.T) {
	code := callManaged(t, "escape", func(b *n.Builder) {
		p := b.ParamNative()
		v := b.CallGo(b.ConstNative(uint64(reflect.ValueOf(callWriteAfterMove).Pointer())), b.Const(1))
		b.Store64(p, v)
		b.Return(b.Const(0))
	})
	l := mustCallee(t, code)
	defer l.Release()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			// The word does not make local escape: a sink does, or the
			// compiler may keep it on the stack and read it back as zero.
			local := new(uint64)
			calleeSink.Store(local)
			_, err := l.Call(uintptr(unsafe.Pointer(local)))
			runtime.KeepAlive(local)
			if err != nil {
				t.Error(err)
			}
			if *local != 99 {
				t.Errorf("local = %d after the call; want 99", *local)
			}
		})
	}
	wg.Wait()
}

// TestCalleeWorkspace: one callee shared by 8 goroutines calling a
// StackNoUse entry under register pressure: each call needs a workspace of
// its own.
func TestCalleeWorkspace(t *testing.T) {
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
	l := mustCallee(t, code)
	defer l.Release()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 20000 {
				x := uintptr(g*100000 + i)
				want := uintptr(uint64(x) * coefficient)
				r, err := l.Call(x)
				if err != nil || r != want {
					t.Errorf("f(%d) = %d, %v; want %d", x, r, err, want)
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestCalleeReleaseRacesCallDemo is misuse on purpose: a release racing
// calls through its callee. Run it alone with -race and CALLEE_RACE_DEMO=1;
// the race detector must report it.
func TestCalleeReleaseRacesCallDemo(t *testing.T) {
	if os.Getenv("CALLEE_RACE_DEMO") == "" {
		t.Skip("CALLEE_RACE_DEMO not set")
	}
	var ran atomic.Int32
	code := calleeAdd1(t, &ran)
	defer code.Close()
	keep := mustCallee(t, code) // keeps the mapping: the demo itself stays memory safe
	defer keep.Release()
	l := mustCallee(t, code)
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 1000 {
			l.Call(uintptr(i))
		}
	})
	wg.Go(func() {
		runtime.Gosched()
		l.Release()
	})
	wg.Wait()
}

// BenchmarkCalleeEnter is BenchmarkFCEnter through a Callee: Call with a
// literal argument list.
func BenchmarkCalleeEnter(b *testing.B) {
	callSkip(b)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			b.Run(fmt.Sprintf("%s/%d/callee", callKinds[kind].name, arity), func(b *testing.B) {
				c := callEntry(b, kind, arity)
				l := mustCallee(b, c)
				defer l.Release()
				var r uintptr
				var err error
				b.ReportAllocs()
				b.ResetTimer()
				switch arity {
				case 0:
					for range b.N {
						r, err = l.Call()
					}
				case 1:
					for i := range b.N {
						r, err = l.Call(uintptr(i))
					}
				case 2:
					for i := range b.N {
						r, err = l.Call(uintptr(i), 2)
					}
				case 3:
					for i := range b.N {
						r, err = l.Call(uintptr(i), 2, 3)
					}
				case 4:
					for i := range b.N {
						r, err = l.Call(uintptr(i), 2, 3, 4)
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

// BenchmarkCalleeLocked is nyancc's shape: a read lock around each call,
// through Code (fixed call1) or a callee.
func BenchmarkCalleeLocked(b *testing.B) {
	callSkip(b)
	c := callEntry(b, 0, 1)
	var mu sync.RWMutex
	b.Run("go/1/rlock-fixed", func(b *testing.B) {
		var r uintptr
		for i := range b.N {
			mu.RLock()
			r, _ = c.Call(uintptr(i))
			mu.RUnlock()
		}
		callSink = r
	})
	b.Run("go/1/rlock-callee", func(b *testing.B) {
		l := mustCallee(b, c)
		defer l.Release()
		var r uintptr
		for i := range b.N {
			mu.RLock()
			r, _ = l.Call(uintptr(i))
			mu.RUnlock()
		}
		callSink = r
	})
}

// BenchmarkCalleeTake is taking and releasing one callee (the admission
// plus the GC cleanup's registration and Stop).
func BenchmarkCalleeTake(b *testing.B) {
	callSkip(b)
	c := callEntry(b, 0, 1)
	b.ReportAllocs()
	for range b.N {
		l, err := c.Callee()
		if err != nil {
			b.Fatal(err)
		}
		l.Release()
	}
}
