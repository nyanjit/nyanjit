//go:build darwin && arm64

package execution

import (
	"fmt"
	"unsafe"
)

// The Go-to-C transition on darwin. The darwin runtime calls libSystem
// through syscall.syscall, which enters a system call (entersyscall) and
// runs the function on the system stack (libcCall, asmcgocall) without
// runtime/cgo, so a C call needs no fake cgo here. A C call is one
// syscall.syscall of foreignThunk (foreign_call_arm64.s), a C function of
// one argument, the frame; the thunk loads the arguments, mirrors the
// integer words into the floating point argument registers, calls the
// target and stores both result registers into the frame.
//
// The frame is on the calling goroutine's stack, which cannot move while
// the goroutine is in the system call; no Go callback can run during the
// call, since darwin has no RegisterForeignCallback yet. The runtime's
// libSystem trampoline reads errno after the call and, for three
// arguments, also stores the third at the bottom of its own frame: neither
// touches state this package owns.
//
// Runtime coupling, as golang.org/x/sys/unix has it: the pushed linkname
// syscall.syscall (memory_darwin_arm64.go) and _cgo_topofstack, which the
// runtime defines on every OS.

// foreignThunkABI0 is the address of foreignThunk (foreign_call_arm64.s).
var foreignThunkABI0 uintptr

// foreignFrame is one C call, laid out for foreignThunk.
type foreignFrame struct {
	target uintptr
	args   ArgumentWords
	lo, hi uintptr
}

func callForeign(address uintptr, args []uintptr) (uintptr, uintptr) {
	if len(args) > MaxArgumentWords {
		panic(ErrArity)
	}
	f := foreignFrame{target: address}
	copy(f.args[:], args)
	syscallSyscall(foreignThunkABI0, uintptr(unsafe.Pointer(&f)), 0, 0)
	return f.lo, f.hi
}

func foreignSupported() bool { return true }

func foreignUnavailable() error { return ErrUnsupported }

func registerForeignCallback(any) (uintptr, error) {
	return 0, fmt.Errorf("foreign callbacks on darwin: %w", ErrUnsupported)
}
