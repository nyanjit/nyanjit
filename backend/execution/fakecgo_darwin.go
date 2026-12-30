//go:build !cgo && !nyanjit_no_fakecgo && darwin && arm64

package execution

import _ "unsafe"

// Supply the runtime/cgo hooks in a darwin binary built without cgo, as
// fakecgo_linux.go does on Linux, so that runtime.cgocall and cgocallback
// work: C calls, the managed C gateways and RegisterForeignCallback. The
// runtime needs these before package initialization. The assembly
// (fakecgo_darwin_arm64.s) runs under the C ABI, sometimes without a g. See
// runtime/cgo.go, runtime/cgo/gcc_unix.c and runtime/cgo/pthread_unix.c.
//
// darwin differs from Linux in these points:
//   - TLS: rt0_go allocates g's TLS slot itself on darwin (runtime.tlsinit,
//     a pthread key read through TPIDRRO_EL0 by load_g and save_g whether or
//     not iscgo is set), before it calls _cgo_init, so _cgo_init only keeps
//     setg_gcc, which a new thread calls to store its g in that slot.
//   - Threads: _cgo_thread_start creates them with pthread_create and the
//     default attributes, whose 512 KiB stack is what the darwin runtime
//     gives its threads without cgo (runtime/os_darwin.go newosproc), so
//     foreignStackLimit holds on either path. Real cgo copies the creating
//     thread's stack size instead.
//   - The libraries: everything comes from libSystem; sigset_t is 32 bits,
//     SIG_SETMASK is 3 and EAGAIN is 35.
//   - No credential hooks: darwin's syscall package calls setuid and its
//     kin itself, so there are no syscall.cgo_libc_set*id hooks and nothing
//     reads errno (libSystem's __error).
//
// purego's internal/fakecgo (github.com/ebitengine/purego, Apache-2.0) is
// the cgo-free darwin implementation this was checked against.
//
// We don't bind an M to a pthread key. Each callback on a foreign thread
// borrows an M for its duration, so there is no crosscall2 destructor.
//
//go:linkname runtimeIsCgo runtime.iscgo
var runtimeIsCgo = true

//go:linkname setCrosscall2 runtime.set_crosscall2
var setCrosscall2 = func() {}

//go:cgo_import_dynamic nj_malloc malloc "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_free free "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_abort abort "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_sigmask pthread_sigmask "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_attr_init pthread_attr_init "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_attr_getstacksize pthread_attr_getstacksize "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_attr_destroy pthread_attr_destroy "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_create pthread_create "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_pthread_detach pthread_detach "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_nanosleep nanosleep "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_setenv setenv "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_unsetenv unsetenv "/usr/lib/libSystem.B.dylib"
