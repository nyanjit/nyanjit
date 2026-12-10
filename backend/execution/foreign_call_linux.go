//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import "unsafe"

// The Go-to-C transition. A C call is one
// runtime.cgocall of foreignThunk, the runtime's own transition, which
// purego.SyscallN also makes, without SyscallN's pooled 32-word block and
// variadic copy. cgocall runs the thunk on the system stack with the frame's
// address as its C argument; the thunk loads the arguments (and, as SyscallN
// did, mirrors the integer words into the floating point argument
// registers), calls the target and stores both result registers into the
// frame.
//
// The frame is on the calling goroutine's stack. A Go callback during the C
// call may grow or shrink that stack and move the frame, so the thunk stores
// the results at the frame's address adjusted by the change of the stack's
// top (_cgo_topofstack before and after the call), as cgo's generated
// wrappers do. The frame holds no pointers: the stack copy does not adjust
// the words, which are the caller's to keep valid (see Words).
//
// Runtime coupling, all of it already relied on by purego.SyscallN: the
// pushed linkname runtime.cgocall (its signature is a runtime promise),
// _cgo_topofstack (the runtime's C ABI function that every cgo wrapper
// calls), and the callback path of purego.NewCallback, whose crosscall2 and
// cgocallback need the m.incgo state cgocall sets. runtime.cgocall throws
// unless iscgo is set, which runtime/cgo does in cgo builds and purego's
// internal/fakecgo does in CGO_ENABLED=0 ones: this package must keep
// importing purego for that (foreign_linux.go).

//go:linkname runtimeCgocall runtime.cgocall
//go:noescape
func runtimeCgocall(fn uintptr, arg unsafe.Pointer) int32

// foreignThunkABI0 is the address of foreignThunk (foreign_call_linux_*.s).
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
	runtimeCgocall(foreignThunkABI0, unsafe.Pointer(&f))
	return f.lo, f.hi
}
