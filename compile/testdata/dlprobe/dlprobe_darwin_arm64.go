// Package dlprobe gives darwin tests libSystem's dlsym, a C function, to
// find the C functions they call.
package dlprobe

//go:cgo_import_dynamic nj_dlprobe_dlsym dlsym "/usr/lib/libSystem.B.dylib"

// Dlsym is the address of a C ABI trampoline to dlsym(handle, name).
var Dlsym uintptr

// Default is RTLD_DEFAULT, the handle that searches every loaded image.
const Default = ^uintptr(1)
