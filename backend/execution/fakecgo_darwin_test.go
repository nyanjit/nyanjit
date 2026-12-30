//go:build darwin && arm64 && !cgo && !nyanjit_no_fakecgo

package execution

import (
	"runtime"
	"sync"
	"testing"
)

// TestFakeCgoThreads checks the darwin fake cgo: the runtime sees a cgo
// runtime, and threads it starts through _cgo_thread_start
// (fakecgo_darwin_arm64.s) run goroutines and C calls, with callbacks into
// Go from each.
func TestFakeCgoThreads(t *testing.T) {
	if !runtimeIsCgo {
		t.Fatal("runtime.iscgo is false")
	}
	inner, err := RegisterForeignCallback(func(x uintptr) uintptr { return x + 1 })
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			// A locked goroutine forces the runtime to start more threads.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			for k := range 100 {
				c := &stackCall{target: inner}
				x := uintptr(i*1000 + k)
				setUintptrArgs(c, x)
				callC(t, c)
				if c.ret[0] != x+1 {
					t.Errorf("callback returned %d, want %d", c.ret[0], x+1)
					return
				}
			}
		}()
	}
	group.Wait()
}
