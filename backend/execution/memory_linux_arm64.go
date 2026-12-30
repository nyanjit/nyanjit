//go:build linux && arm64

package execution

import (
	"syscall"
	"unsafe"
)

// makeExecutable seals mem read-only and executable after its first n bytes
// were written.
func makeExecutable(mem []byte, n int) error {
	start := uintptr(unsafe.Pointer(&mem[0]))
	flushICache(start, start+uintptr(n))
	return syscall.Mprotect(mem, syscall.PROT_READ|syscall.PROT_EXEC)
}

// flushICache cleans the data cache to PoU and invalidates the instruction
// cache with DSB/ISB on the publishing thread. Publication relies on Linux's
// executable-mapping transition and coherent Inner Shareable caches for other
// threads; it does not provide a process-wide membarrier or support live patching.
func flushICache(start, end uintptr)
