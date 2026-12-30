//go:build darwin && arm64

package execution

import (
	"syscall"
	"unsafe"
)

// libSystem functions, reached through the trampolines of
// memory_darwin_arm64.s and the darwin runtime's libSystem call path
// (syscall.syscall and its variants), the way golang.org/x/sys/unix calls
// them without cgo.

//go:cgo_import_dynamic nj_sys_icache_invalidate sys_icache_invalidate "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_mmap mmap "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_mach_vm_region mach_vm_region "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_mach_task_self_ mach_task_self_ "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic nj_dlsym dlsym "/usr/lib/libSystem.B.dylib"

// The trampolines' addresses (memory_darwin_arm64.s).
var (
	icacheInvalidateTrampoline uintptr
	mmapTrampoline             uintptr
	// machVMRegionTrampoline is mach_vm_region(mach_task_self_, ...) with
	// its other arguments in a machVMRegionArgs; only tests use it.
	machVMRegionTrampoline uintptr
	// dlsymTrampoline is dlsym(RTLD_DEFAULT, name); only tests use it, to
	// find libSystem functions to call.
	dlsymTrampoline uintptr
)

//go:linkname syscallSyscall syscall.syscall
func syscallSyscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

//go:linkname syscallSyscall6X syscall.syscall6X
func syscallSyscall6X(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

//go:linkname syscallRawSyscall syscall.rawSyscall
func syscallRawSyscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

// makeExecutable seals mem read-only and executable after its first n bytes
// were written. sys_icache_invalidate, libSystem's documented interface,
// cleans the data cache and invalidates the instruction cache for those
// bytes; it is called without a scheduler transition.
func makeExecutable(mem []byte, n int) error {
	syscallRawSyscall(icacheInvalidateTrampoline, uintptr(unsafe.Pointer(&mem[0])), uintptr(n), 0)
	return syscall.Mprotect(mem, syscall.PROT_READ|syscall.PROT_EXEC)
}

// mmapFixed maps n bytes of anonymous memory at address, replacing what was
// mapped there.
func mmapFixed(address, n uintptr, prot, flags int) error {
	r, _, err := syscallSyscall6X(mmapTrampoline, address, n, uintptr(prot), uintptr(flags), ^uintptr(0), 0)
	if err != 0 {
		return err
	}
	if r != address {
		return syscall.EINVAL
	}
	return nil
}

// machVMRegionArgs are mach_vm_region's arguments after the task, for
// machVMRegionTrampoline.
type machVMRegionArgs struct {
	address *uint64
	size    *uint64
	flavor  int32
	info    unsafe.Pointer
	count   *uint32
	object  *uint32
}
