//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package execution

import "unsafe"

// The Go-to-C transition. A C call is one runtime.cgocall of foreignThunk,
// the runtime's own transition, without the pooled 32-word block and variadic
// copy of a general FFI call. cgocall runs the thunk on the system stack with
// the frame's address as its C argument; the thunk loads the arguments (and
// mirrors the integer words into the floating point argument registers, as
// purego did), calls the target and stores both result registers into the
// frame.
//
// The frame is on the calling goroutine's stack. A Go callback during the C
// call may grow or shrink that stack and move the frame, so the thunk stores
// the results at the frame's address adjusted by the change of the stack's
// top (_cgo_topofstack before and after the call), as cgo's generated
// wrappers do. The frame holds no pointers: the stack copy does not adjust
// the words, which are the caller's to keep valid (see Words).
//
// Runtime coupling, all of it also relied on by purego: the pushed linkname
// runtime.cgocall (its signature is a runtime promise), _cgo_topofstack (the
// runtime's C ABI function that every cgo wrapper calls), and the callback
// path (callback_cgo.go), whose cgocallback needs the m.incgo state
// cgocall sets. runtime.cgocall throws unless iscgo is set by runtime/cgo,
// fakecgo_linux.go, fakecgo_darwin.go or another provider.

//go:linkname runtimeCgocall runtime.cgocall
//go:noescape
func runtimeCgocall(fn uintptr, arg unsafe.Pointer) int32

// foreignThunkABI0 is the address of foreignThunk (foreign_call_linux_*.s,
// foreign_call_arm64.s on arm64).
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
