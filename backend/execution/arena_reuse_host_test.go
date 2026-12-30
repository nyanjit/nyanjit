//go:build (linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)) || (darwin && arm64)

package execution

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

// TestArenaDecommitReadsZero checks that a page released by a Code and
// committed again holds nothing of the earlier code: the bytes after the
// new code read as zero (on arm64 UDF), through BindIn and BindAll. darwin's
// MADV_DONTNEED would keep them, so its decommit maps fresh pages instead.
func TestArenaDecommitReadsZero(t *testing.T) {
	for _, all := range []bool{false, true} {
		a, err := NewArena(2 * pageSize())
		if err != nil {
			t.Fatal(err)
		}
		bind := func(tm *Template) *Code {
			t.Helper()
			if !all {
				c, err := tm.BindIn(a, nil)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			codes, err := a.BindAll([]*Template{tm}, nil)
			if err != nil {
				t.Fatal(err)
			}
			return codes[0]
		}
		// Nops over most of the page, then a short code at the same place.
		nop := len(returnBytes(0, 1)) - len(returnBytes(0, 0))
		big := bind(returnTemplate(1, a.page*3/4/nop, false))
		first := Entry(big.mem)
		if got, err := big.Call(); err != nil || got != 1 {
			t.Fatalf("all=%v: big code = %d, %v", all, got, err)
		}
		big.Close()
		small := bind(returnTemplate(2, 0, false))
		if Entry(small.mem) != first {
			t.Fatalf("all=%v: rebound at %#x, want %#x", all, Entry(small.mem), first)
		}
		if got, err := small.Call(); err != nil || got != 2 {
			t.Fatalf("all=%v: small code = %d, %v", all, got, err)
		}
		page := a.mem[:a.page]
		for i := len(returnBytes(2, 0)); i < len(page); i++ {
			if page[i] != 0 {
				t.Fatalf("all=%v: byte %d of the recommitted page is %#x, want 0", all, i, page[i])
			}
		}
		small.Close()
		checkArenaEmpty(t, a)
		a.Close()
	}
}

// TestArenaPageReuseWhileNeighboursRun closes the Code on a page and binds
// new code there, over and over, and runs each new code on a thread other
// than the binding one while two more threads keep running the Codes on the
// pages either side. A stale instruction cache would return an earlier
// code's result.
func TestArenaPageReuseWhileNeighboursRun(t *testing.T) {
	a, err := NewArena(3 * pageSize())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	left, err := returnTemplate(7, 0, false).BindIn(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	middle, err := returnTemplate(8, 0, false).BindIn(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := returnTemplate(9, 0, false).BindIn(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	place := Entry(middle.mem)
	if Entry(left.mem) != place-uintptr(a.page) || Entry(right.mem) != place+uintptr(a.page) {
		t.Fatalf("pages at %#x, %#x, %#x are not adjacent", Entry(left.mem), place, Entry(right.mem))
	}
	var stop atomic.Bool
	var neighbours sync.WaitGroup
	var neighbourCalls atomic.Int64
	for _, c := range []struct {
		code *Code
		want uintptr
	}{{left, 7}, {right, 9}} {
		neighbours.Go(func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			for !stop.Load() {
				if got, err := c.code.Call(); err != nil || got != c.want {
					t.Errorf("neighbour = %d, %v; want %d", got, err, c.want)
					return
				}
				neighbourCalls.Add(1)
			}
		})
	}
	// The runner owns its thread, and the binder owns another.
	codes, results := make(chan *Code), make(chan uintptr)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		for c := range codes {
			got, err := c.Call()
			if err != nil {
				t.Errorf("Call: %v", err)
			}
			results <- got
		}
	}()
	rounds := 2000
	if testing.Short() {
		rounds = 200
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		for i := range rounds {
			middle.Close()
			// returnBytes takes values below 2048 on every target (riscv64's
			// addi immediate); consecutive rounds still differ.
			k := uint16(100 + i%1900)
			// Vary where the new code's instructions fall on the page too.
			middle, err = returnTemplate(k, i%5, false).BindIn(a, nil)
			if err != nil {
				t.Errorf("round %d: %v", i, err)
				return
			}
			if Entry(middle.mem) != place {
				t.Errorf("round %d: rebound at %#x, want %#x", i, Entry(middle.mem), place)
				return
			}
			codes <- middle
			if got := <-results; got != uintptr(k) {
				t.Errorf("round %d: the new code returned %d, want %d", i, got, k)
				return
			}
		}
	}()
	<-done
	close(codes)
	stop.Store(true)
	neighbours.Wait()
	if neighbourCalls.Load() == 0 {
		t.Fatal("the neighbours never ran")
	}
	for _, c := range []*Code{left, middle, right} {
		c.Close()
	}
	checkArenaEmpty(t, a)
}
