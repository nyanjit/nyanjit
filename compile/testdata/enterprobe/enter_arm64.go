// Package enterprobe enters generated C code the way NyanVM does
// (nyanvm/bt/enter_arm64.s): from a Go assembly function on the goroutine
// stack, with SP moved into its own reserved frame, and not through
// execution's call path.
package enterprobe

// Enter calls the C ABI entry at fn with x0 and x1 and returns x0. The
// code may use up to 8 KiB of stack below the frame's top.
func Enter(fn, x0, x1 uintptr) uintptr
