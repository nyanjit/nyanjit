//go:build darwin && arm64

package execution

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// darwin keeps Linux's scheme: code is written to private anonymous pages
// mapped or committed read-write, and mprotect seals them read-only and
// executable. That needs no MAP_JIT, which only a binary signed with the
// hardened runtime and its allow-jit entitlement requires.

func mapCode(code []byte, relocate func([]byte) error) ([]byte, error) {
	mem, err := syscall.Mmap(-1, 0, len(code), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return nil, err
	}
	if err := fillCode(mem, code, relocate); err != nil {
		_ = syscall.Munmap(mem)
		return nil, err
	}
	return mem, nil
}

// fillCode copies code into the writable, page-aligned mem, relocates it in
// place and makes mem executable.
func fillCode(mem, code []byte, relocate func([]byte) error) error {
	if err := writeCode(mem, code, relocate); err != nil {
		return err
	}
	return makeExecutable(mem, len(code))
}

func unmapCode(mem []byte) error { return syscall.Munmap(mem) }

// reserveCode maps size writable bytes for code whose contents depend on
// where it is mapped; fillCode then seals it.
func reserveCode(size int) ([]byte, error) {
	return syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
}

func pageSize() int { return syscall.Getpagesize() }

// reserveArena reserves inaccessible address space; pages are committed
// when they are taken.
func reserveArena(size int) ([]byte, error) {
	return syscall.Mmap(-1, 0, size, syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
}

func unreserveArena(mem []byte) error { return syscall.Munmap(mem) }

// commitPages makes arena pages writable for fillCode.
func commitPages(pages []byte) error {
	return syscall.Mprotect(pages, syscall.PROT_READ|syscall.PROT_WRITE)
}

// decommitPages makes arena pages inaccessible and discards their contents
// by mapping fresh inaccessible anonymous memory over them. darwin's
// MADV_DONTNEED keeps the contents, which a recommitted page would still
// hold; the fixed mapping returns the memory to the system, and the page
// reads as zeros (arm64 UDF) when it is committed again, as on Linux.
func decommitPages(pages []byte) error {
	address := uintptr(unsafe.Pointer(&pages[0]))
	return mmapFixed(address, uintptr(len(pages)), syscall.PROT_NONE, syscall.MAP_FIXED|syscall.MAP_PRIVATE|syscall.MAP_ANON)
}

// foreignStackLimit bounds a Foreign entry's frame. Foreign code runs on
// the system stack, which on darwin is the pthread stack of a thread the Go
// runtime created: 512 KiB for secondary threads, with the rest left to
// the runtime and the libSystem call path.
const foreignStackLimit = 256 << 10

// hostEntryError refuses, when the code is bound, the entry kinds whose
// call boundaries darwin does not have yet: float words, which Code.Call
// routes through floating point registers; several Go results; and
// Go-managed code, which registers with the Go runtime.
func hostEntryError(options *CodeOptions) error {
	switch {
	case options.hasFloats():
		return fmt.Errorf("entries with float words on darwin: %w", ErrUnsupported)
	case options.ABI == abi.Go && len(options.Signature.Results) > 1:
		return fmt.Errorf("entries of several Go results on darwin: %w", ErrUnsupported)
	case options.GoManaged:
		return fmt.Errorf("binding Go-managed code on darwin: %w", ErrUnsupported)
	}
	return nil
}
