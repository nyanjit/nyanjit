//go:build !cgo && !nyanjit_no_fakecgo && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import _ "unsafe"

// Supply the runtime/cgo hooks in a binary built without cgo. The runtime
// needs these before package initialization. The assembly runs under the C
// ABI, sometimes without a g. See runtime/cgo.go and runtime/cgo/libcgo.h.
// We don't bind an M to a pthread key. Each callback on a foreign thread
// borrows an M for its duration, so there is no crosscall2 destructor.
//
//go:linkname runtimeIsCgo runtime.iscgo
var runtimeIsCgo = true

//go:linkname setCrosscall2 runtime.set_crosscall2
var setCrosscall2 = func() {}

//go:cgo_import_dynamic nj_malloc malloc "libc.so.6"
//go:cgo_import_dynamic nj_free free "libc.so.6"
//go:cgo_import_dynamic nj_abort abort "libc.so.6"
//go:cgo_import_dynamic nj_sigfillset sigfillset "libc.so.6"
//go:cgo_import_dynamic nj_pthread_sigmask pthread_sigmask "libpthread.so.0"
//go:cgo_import_dynamic nj_pthread_attr_init pthread_attr_init "libpthread.so.0"
//go:cgo_import_dynamic nj_pthread_attr_getstacksize pthread_attr_getstacksize "libpthread.so.0"
//go:cgo_import_dynamic nj_pthread_attr_destroy pthread_attr_destroy "libpthread.so.0"
//go:cgo_import_dynamic nj_pthread_create pthread_create "libpthread.so.0"
//go:cgo_import_dynamic nj_pthread_detach pthread_detach "libpthread.so.0"
//go:cgo_import_dynamic nj_nanosleep nanosleep "libc.so.6"
//go:cgo_import_dynamic nj_setenv setenv "libc.so.6"
//go:cgo_import_dynamic nj_unsetenv unsetenv "libc.so.6"
//go:cgo_import_dynamic nj___errno_location __errno_location "libc.so.6"
//go:cgo_import_dynamic nj_setegid setegid "libc.so.6"
//go:cgo_import_dynamic nj_seteuid seteuid "libc.so.6"
//go:cgo_import_dynamic nj_setgid setgid "libc.so.6"
//go:cgo_import_dynamic nj_setgroups setgroups "libc.so.6"
//go:cgo_import_dynamic nj_setregid setregid "libc.so.6"
//go:cgo_import_dynamic nj_setresgid setresgid "libc.so.6"
//go:cgo_import_dynamic nj_setresuid setresuid "libc.so.6"
//go:cgo_import_dynamic nj_setreuid setreuid "libc.so.6"
//go:cgo_import_dynamic nj_setuid setuid "libc.so.6"
//go:cgo_import_dynamic _ _ "libpthread.so.0"
//go:cgo_import_dynamic _ _ "libc.so.6"
