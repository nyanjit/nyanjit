package execution

import (
	"runtime"
	"sync/atomic"
)

// A Lease holds one admission of a Code, the reference a call in progress
// holds, from Code.Lease until Release, so calls through it skip Call's
// per-call admission (two atomic read-modify-writes). While it is held, the
// Code's mapping and its share of CodeOptions.Finalizers stay as during a
// call: Close does not wait for it, but reclamation and the Finalizers wait
// for its Release.
//
// Calls through a Lease are Code.Call's: the same entries, errors, result
// extension, a workspace per call, and panics from Go callbacks unwinding
// through them. After Close they return ErrClosed, as do calls after
// Release. Any number of goroutines may call through one Lease at once.
//
// Release must happen after every call through the Lease has returned, for
// example under the lock that orders those calls: a call racing Release may
// run in a reclaimed mapping (the race detector reports it). A Lease that is
// never released keeps the mapping and the Finalizers while it is reachable;
// once it is unreachable the garbage collector releases it at an unspecified
// time. Unlike FuncLease, a Lease is released explicitly.
type Lease struct {
	// Calls read code without synchronization and Release writes it, hence
	// the ordering contract above: a second Release, concurrent or not, is
	// a no-op because only the Release that sets released touches code, so a
	// double Release never ends the admission of another call or lease.
	code     *Code       // nil once released
	released atomic.Bool // set by the Release that ends the admission
	cleanup  runtime.Cleanup
}

// Lease takes one admission of c. It returns ErrClosed after Close.
func (c *Code) Lease() (*Lease, error) {
	if c == nil || c.entry == 0 || !c.beginCall() {
		return nil, ErrClosed
	}
	l := &Lease{code: c}
	// An unreachable lease can have no call in progress (every call keeps
	// it alive), so the collector may end a forgotten admission.
	l.cleanup = runtime.AddCleanup(l, (*Code).endCall, c)
	return l, nil
}

// Release ends l's admission. When l's Code is closed and this was its last
// call or lease, Release reclaims the mapping and may run the Finalizers.
// Release is safe to call more than once, also concurrently; later calls
// through l return ErrClosed. See Lease for its ordering with calls.
func (l *Lease) Release() {
	if l == nil || !l.released.CompareAndSwap(false, true) {
		return
	}
	c := l.code
	l.code = nil
	l.cleanup.Stop()
	c.endCall()
}

// admitted returns l's Code when a call may enter it: l is not released
// and its Code is not closed.
func (l *Lease) admitted() *Code {
	if l == nil {
		return nil
	}
	c := l.code
	if c == nil || c.state.Load()&codeClosed != 0 {
		return nil
	}
	return c
}

// Call is Code.Call through l.
//
//go:uintptrescapes
func (l *Lease) Call(args ...uintptr) (uintptr, error) {
	c := l.admitted()
	if c == nil {
		return 0, ErrClosed
	}
	var lo uintptr
	var err error
	if c.fixed.words >= 0 && len(args) <= MaxArgumentWords {
		var words ArgumentWords
		copy(words[:], args)
		lo, err = c.enterFixed(&words, len(args), true)
		lo, _ = c.result.apply(lo, 0)
	} else if lo, _, err = c.callAdmitted(false, args); err == nil {
		lo, _ = c.result.apply(lo, 0)
	}
	// A Words result owns the Go memory its words address; the lease's
	// cleanup must not end the admission while the call runs.
	runtime.KeepAlive(args)
	runtime.KeepAlive(l)
	return lo, err
}

// Call1 is Code.Call1 through l: it allocates nothing.
//
//go:uintptrescapes
func (l *Lease) Call1(a0 uintptr) (uintptr, error) { return l.callFixed(1, a0, 0, 0, 0) }

// Call2 is Call1 for two argument words.
//
//go:uintptrescapes
func (l *Lease) Call2(a0, a1 uintptr) (uintptr, error) { return l.callFixed(2, a0, a1, 0, 0) }

// Call3 is Call1 for three argument words.
//
//go:uintptrescapes
func (l *Lease) Call3(a0, a1, a2 uintptr) (uintptr, error) { return l.callFixed(3, a0, a1, a2, 0) }

// Call4 is Call1 for four argument words.
//
//go:uintptrescapes
func (l *Lease) Call4(a0, a1, a2, a3 uintptr) (uintptr, error) {
	return l.callFixed(4, a0, a1, a2, a3)
}

// callFixed is Call of the first n of a0 … a3.
func (l *Lease) callFixed(n int, a0, a1, a2, a3 uintptr) (uintptr, error) {
	c := l.admitted()
	if c == nil {
		return 0, ErrClosed
	}
	var lo uintptr
	var err error
	if c.fixed.words < 0 {
		args := [4]uintptr{a0, a1, a2, a3}
		if lo, _, err = c.callAdmitted(false, args[:n]); err == nil {
			lo, _ = c.result.apply(lo, 0)
		}
	} else {
		var words ArgumentWords
		words[0], words[1], words[2], words[3] = a0, a1, a2, a3
		lo, err = c.enterFixed(&words, n, true)
		lo, _ = c.result.apply(lo, 0)
	}
	// The lease's cleanup must not end the admission while the call runs.
	runtime.KeepAlive(l)
	return lo, err
}
