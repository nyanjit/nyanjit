package execution

import (
	"testing"
	"unsafe"
)

// TestCalleeCallsAreNotUintptrEscapes: Callee.Call and CallResults are not
// uintptrescapes (a pointer word is not a root): uintptr(unsafe.Pointer(&local))
// in the call expression leaves local on the stack and the call allocates
// nothing, also for a nil Callee, which returns ErrClosed.
func TestCalleeCallsAreNotUintptrEscapes(t *testing.T) {
	var e *Callee
	results := make([]uintptr, 1)
	for name, call := range map[string]func(){
		"Call":        func() { var local uint64; e.Call(uintptr(unsafe.Pointer(&local))) },
		"Call4":       func() { var local uint64; e.Call(0, 0, 0, uintptr(unsafe.Pointer(&local))) },
		"CallResults": func() { var local uint64; e.CallResults(results, uintptr(unsafe.Pointer(&local))) },
	} {
		if got := testing.AllocsPerRun(10, call); got != 0 {
			t.Errorf("%s: %v allocations; want 0", name, got)
		}
	}
}
