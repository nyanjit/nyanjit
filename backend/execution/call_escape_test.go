package execution

import (
	"testing"
	"unsafe"
)

// TestCallsAreUintptrEscapes: Call and Call1 … Call4 must be
// uintptrescapes, so uintptr(unsafe.Pointer(&local)) in the call expression
// moves local to the heap (one allocation; the variadic Call allocates its
// slice too), whatever the call then returns: a nil Code returns ErrClosed
// after the escape.
func TestCallsAreUintptrEscapes(t *testing.T) {
	var c *Code
	for name, call := range map[string]func(){
		"Call":  func() { var local uint64; c.Call(uintptr(unsafe.Pointer(&local))) },
		"Call1": func() { var local uint64; c.Call1(uintptr(unsafe.Pointer(&local))) },
		"Call2": func() { var local uint64; c.Call2(0, uintptr(unsafe.Pointer(&local))) },
		"Call3": func() { var local uint64; c.Call3(0, 0, uintptr(unsafe.Pointer(&local))) },
		"Call4": func() { var local uint64; c.Call4(0, 0, 0, uintptr(unsafe.Pointer(&local))) },
	} {
		want := 1.0
		if name == "Call" {
			want = 2
		}
		if got := testing.AllocsPerRun(10, call); got != want {
			t.Errorf("%s: %v allocations; want %v (with the escaped local)", name, got, want)
		}
	}
}
