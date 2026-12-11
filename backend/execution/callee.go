package execution

import (
	"runtime"
	"sync/atomic"
)

// A Callee holds one admission of a Code, the reference a call in progress
// holds, from Code.Callee until Release, so calls through it skip Code.Call's
// per-call admission (two atomic read-modify-writes). While it is held, the
// Code's mapping and its share of CodeOptions.Finalizers stay as during a
// call: Close does not wait for it and never blocks, but reclamation and the
// Finalizers wait for its Release.
//
// Calls through a Callee are Code.Call's: the same entries (Go ABI, native C,
// foreign, managed, workspace and float-passing ones), errors, result
// extension, a workspace per call, and panics from Go callbacks unwinding
// through them. After the Code's Close, or after Release, they return
// ErrClosed. Any number of goroutines may call through one Callee at once.
// The path an entry takes (a fixed-arity one, or the general one for float,
// two-word and 386 Go entries) is chosen once, by Code.Callee.
//
// Release must happen after every call through the Callee has returned, for
// example under the lock that orders those calls or after a WaitGroup: a call
// racing Release may run in a reclaimed mapping (the race detector reports
// the race). That is the only obligation. A Callee that is never released
// keeps the mapping and the Finalizers while it is reachable; once it is
// unreachable the garbage collector releases it at an unspecified time, so
// forgetting Release defers reclamation and is safe. Every call keeps its
// Callee reachable until it returns, so a program that holds one Callee per
// export ends its lifetime by Code.Close on each Code (calls then return
// ErrClosed) and by dropping its references to the Callees: the collector
// ends each admission only after the last call through it. Call Release only
// when the program itself orders it after every call (its own lock or a
// WaitGroup); a loop of Release at Close that lock-free callers can race is
// not safe.
type Callee struct {
	// Calls read code without synchronization and Release writes it, hence
	// the ordering contract above: a second Release, concurrent or not, is
	// a no-op because only the Release that sets released touches code, so a
	// double Release never ends the admission of another call or callee.
	code     *Code       // nil once released
	released atomic.Bool // set by the Release that ends the admission
	cleanup  runtime.Cleanup
	// The plan, fixed before e is published: the fixed-arity path's words,
	// or -1 for the general path, and the entry's argument words.
	fixed int8
	arity int
}

// Callee takes one admission of c and returns it as a Callee. It returns
// ErrClosed after Close. It accepts every entry, whatever its result width.
func (c *Code) Callee() (*Callee, error) {
	if c == nil || c.entry == 0 || !c.beginCall() {
		return nil, ErrClosed
	}
	e := &Callee{code: c, fixed: c.fixed.words, arity: c.argumentWords()}
	// An unreachable callee can have no call in progress (every call keeps
	// it alive), so the collector may end a forgotten admission.
	e.cleanup = runtime.AddCleanup(e, (*Code).endCall, c)
	return e, nil
}

// Arity is the number of native argument words the entry takes (two for a
// 64-bit word on 32-bit hosts); 0 for a nil or released Callee.
func (e *Callee) Arity() int {
	if e == nil || e.released.Load() {
		return 0
	}
	return e.arity
}

// Release ends e's admission. When the Code is closed and this was its last
// call or admission, Release reclaims the mapping and may run the Finalizers.
// Release is idempotent, safe to call concurrently, never waits, and is a
// no-op on nil. Calls through e after it return ErrClosed. See Callee for
// its ordering with calls.
func (e *Callee) Release() {
	if e == nil || !e.released.CompareAndSwap(false, true) {
		return
	}
	c := e.code
	e.code = nil
	e.cleanup.Stop()
	c.endCall()
}

// admitted returns e's Code when a call may enter it: e is not released
// and its Code is not closed.
func (e *Callee) admitted() *Code {
	if e == nil {
		return nil
	}
	c := e.code
	if c == nil || c.state.Load()&codeClosed != 0 {
		return nil
	}
	return c
}

// Call is Code.Call through e, for an entry of one result word (Call's
// ErrResultWidth otherwise; CallResults serves the others). It allocates
// nothing: the variadic array stays on the caller's stack and args are not
// retained. Unlike Code.Call it is not //go:uintptrescapes, so a pointer
// word is not a root and does not make its object escape (the compiler may
// keep an object only reached this way on the stack): keep every pointed-to
// object reachable with runtime.KeepAlive until Call returns, and do not
// pass stack addresses to code that can call back into Go. Its errors are
// Code.Call's: ErrArity when len(args) is not Arity, ErrResultWidth,
// Scratch's error, and ErrClosed.
func (e *Callee) Call(args ...uintptr) (uintptr, error) {
	c := e.admitted()
	if c == nil {
		return 0, ErrClosed
	}
	var lo uintptr
	var err error
	if e.fixed >= 0 && len(args) <= MaxArgumentWords {
		var words ArgumentWords
		// A switch beats copy's call for the usual few words.
		switch len(args) {
		case 4:
			words[3] = args[3]
			fallthrough
		case 3:
			words[2] = args[2]
			fallthrough
		case 2:
			words[1] = args[1]
			fallthrough
		case 1:
			words[0] = args[0]
		default:
			copy(words[:], args)
		}
		lo, err = c.enterFixed(&words, len(args), int(e.fixed), true)
		lo, _ = c.result.apply(lo, 0)
	} else if lo, _, err = c.callAdmitted(false, args); err == nil {
		lo, _ = c.result.apply(lo, 0)
	}
	// The callee's cleanup must not end the admission while the call runs.
	runtime.KeepAlive(e)
	return lo, err
}

// CallResults is Code.CallResults through e: any number of result words (a
// C entry's two, 64-bit results on 386, a Go entry's several), one native
// word per result word in results, ErrResultWidth when len(results) differs
// from the entry's result words. Like Call it allocates nothing, retains
// neither slice, and is not //go:uintptrescapes: keep pointed-to objects
// reachable until it returns, and pass no stack addresses to code that can
// call back into Go.
func (e *Callee) CallResults(results []uintptr, args ...uintptr) error {
	c := e.admitted()
	if c == nil {
		return ErrClosed
	}
	err := c.callResults(results, args)
	runtime.KeepAlive(e)
	return err
}
