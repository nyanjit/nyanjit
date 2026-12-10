package execution

import (
	"testing"
	"unsafe"
)

// TestLeaseCallsAreUintptrEscapes: the lease calls must be uintptrescapes,
// so uintptr(unsafe.Pointer(&local)) in the call expression moves local to
// the heap (one allocation; the variadic call allocates its slice too),
// whatever the call then returns: a nil lease returns ErrClosed after the
// escape.
func TestLeaseCallsAreUintptrEscapes(t *testing.T) {
	var l *Lease
	for name, call := range map[string]func(){
		"Call":  func() { var local uint64; l.Call(uintptr(unsafe.Pointer(&local))) },
		"Call1": func() { var local uint64; l.Call1(uintptr(unsafe.Pointer(&local))) },
		"Call2": func() { var local uint64; l.Call2(0, uintptr(unsafe.Pointer(&local))) },
		"Call3": func() { var local uint64; l.Call3(0, 0, uintptr(unsafe.Pointer(&local))) },
		"Call4": func() { var local uint64; l.Call4(0, 0, 0, uintptr(unsafe.Pointer(&local))) },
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
