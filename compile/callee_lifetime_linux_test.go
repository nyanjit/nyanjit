//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/execution"
)

// TestCalleeCloseAndRelease: Close never blocks while a Callee is held;
// calls then fail, the Finalizers wait for the Release, 8 concurrent
// Releases end the admission once, and they run once.
func TestCalleeCloseAndRelease(t *testing.T) {
	var ran atomic.Int32
	c := calleeAdd1(t, &ran)
	e := mustCallee(t, c)
	if got, err := e.Call(1); err != nil || got != 2 {
		t.Fatalf("%d, %v", got, err)
	}
	c.Close()
	if _, err := e.Call(1); err != execution.ErrClosed {
		t.Fatalf("after Close: %v", err)
	}
	if err := e.CallResults(make([]uintptr, 1), 1); err != execution.ErrClosed {
		t.Fatalf("CallResults after Close: %v", err)
	}
	if _, err := c.Callee(); err != execution.ErrClosed {
		t.Fatalf("Callee after Close: %v", err)
	}
	if ran.Load() != 0 {
		t.Fatal("Finalizers ran before Release")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(e.Release)
	}
	wg.Wait()
	e.Release()
	if ran.Load() != 1 {
		t.Fatalf("Finalizers ran %d times", ran.Load())
	}
	if _, err := e.Call(1); err != execution.ErrClosed {
		t.Fatalf("after Release: %v", err)
	}
}

// TestCalleeConcurrentClose: 8 goroutines call through one Callee while
// Close runs; Release follows the join.
func TestCalleeConcurrentClose(t *testing.T) {
	for round := range 32 {
		var ran atomic.Int32
		c := calleeAdd1(t, &ran)
		e := mustCallee(t, c)
		var wg sync.WaitGroup
		var wrong atomic.Int32
		for g := range 8 {
			wg.Go(func() {
				for i := range 2000 {
					got, err := e.Call(uintptr(i))
					if err == nil && got != uintptr(i)+1 || err != nil && err != execution.ErrClosed {
						wrong.Add(1)
					}
					if g == 0 && i == 100*(round%5) {
						c.Close()
					}
				}
			})
		}
		wg.Wait()
		if ran.Load() != 0 {
			t.Fatalf("round %d: Finalizers ran before Release", round)
		}
		e.Release()
		if wrong.Load() != 0 || ran.Load() != 1 {
			t.Fatalf("round %d: wrong=%d ran=%d", round, wrong.Load(), ran.Load())
		}
	}
}

// TestCalleeCollected: an unreleased Callee ends its admission when
// collected.
func TestCalleeCollected(t *testing.T) {
	var ran atomic.Int32
	c := calleeAdd1(t, &ran)
	func() {
		e := mustCallee(t, c)
		e.Call(1)
	}()
	c.Close()
	for i := 0; i < 1000 && ran.Load() == 0; i++ {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if ran.Load() != 1 {
		t.Fatalf("Finalizers ran %d times after collection", ran.Load())
	}
}

// TestCalleeCallAllocs: Callee.Call allocates nothing at a call site, with
// literal words or a slice spread; Code.Call does (uintptrescapes).
func TestCalleeCallAllocs(t *testing.T) {
	for _, kind := range []int{0, 2} {
		c := callEntry(t, kind, 4)
		e := mustCallee(t, c)
		words := []uintptr{1, 2, 3, 4}
		var sink uintptr
		if n := testing.AllocsPerRun(1000, func() { sink, _ = e.Call(1, 2, 3, uintptr(sink)) }); n != 0 {
			t.Fatalf("kind %d: Call(literal words): %v allocs", kind, n)
		}
		if n := testing.AllocsPerRun(1000, func() { sink, _ = e.Call(words...) }); n != 0 {
			t.Fatalf("kind %d: Call(slice...): %v allocs", kind, n)
		}
		if n := testing.AllocsPerRun(1000, func() { sink, _ = c.Call(1, 2, 3, 4) }); n == 0 {
			t.Fatal("Code.Call is expected to allocate (uintptrescapes)")
		}
		e.Release()
	}
}

// TestCalleeDroppedWhileCallsInFlight: Close plus dropping the Callee while
// calls are in flight on several goroutines, with forced GC: no crash, the
// Finalizers wait for the last call, and run once after they finish.
func TestCalleeDroppedWhileCallsInFlight(t *testing.T) {
	for round := range 2 {
		var ran atomic.Int32
		c := calleeAdd1(t, &ran)
		e := mustCallee(t, c)
		var started, done sync.WaitGroup
		var stop atomic.Bool
		var wrong atomic.Int32
		for range 8 {
			started.Add(1)
			done.Add(1)
			go func(e *execution.Callee) { // the goroutine's own reference
				defer done.Done()
				started.Done()
				for i := uintptr(0); !stop.Load(); i++ {
					if got, err := e.Call(i); err == nil && got != i+1 || err != nil && err != execution.ErrClosed {
						wrong.Add(1)
					}
				}
			}(e)
		}
		started.Wait()
		c.Close()
		e = nil // the program drops its reference
		for range 5 {
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
		if ran.Load() != 0 {
			t.Fatalf("round %d: mapping released while calls were still running", round)
		}
		stop.Store(true)
		done.Wait()
		for i := 0; i < 2000 && ran.Load() == 0; i++ {
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
		if ran.Load() != 1 || wrong.Load() != 0 {
			t.Fatalf("round %d: ran=%d wrong=%d", round, ran.Load(), wrong.Load())
		}
	}
}
