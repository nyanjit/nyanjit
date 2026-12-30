//go:build linux

package faulthandler

// The Linux half of the handler (handler.go): the signal frame's layout,
// rt_sigaction and the signal each kind of fault raises.

import (
	"runtime"
	"syscall"
	"unsafe"
)

// signalOffsets gives the target's Linux signal frame layout.
func signalOffsets() signalLayout {
	switch runtime.GOARCH {
	case "arm64":
		return signalLayout{pc: 440, carrier: 312, regs: -1, addr: 16}
	case "amd64":
		return signalLayout{pc: 168, carrier: 64, regs: -1, addr: 16}
	case "386":
		return signalLayout{pc: 76, carrier: 60, regs: -1, addr: 12}
	case "riscv64":
		return signalLayout{pc: 176, carrier: 400, regs: -1, addr: 16}
	case "loong64":
		return signalLayout{pc: 176, carrier: 280, regs: -1, addr: 16}
	case "ppc64le":
		return signalLayout{pc: 256, carrier: 96, regs: 224, addr: 16}
	}
	return signalLayout{pc: -1}
}

// signalAction holds the kernel's struct sigaction, whose first word
// is the handler.
type signalAction [64]byte

// getAction reads sig's action into old by raw system call.
func getAction(sig syscall.Signal, old *signalAction) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), 0, uintptr(unsafe.Pointer(&old[0])), 8, 0, 0); e != 0 {
		return e
	}
	return nil
}

// setAction installs action for sig by raw system call.
func setAction(sig syscall.Signal, action *signalAction) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&action[0])), 0, 8, 0, 0); e != 0 {
		return e
	}
	return nil
}

// Expected is the signal a fault of kind raises: on Linux, SIGSEGV
// (SEGV_ACCERR) for both a guard page and a store to a read-only page (seen
// on arm64 natively and on the other five targets under QEMU user mode).
func Expected(kind string) syscall.Signal {
	switch kind {
	case Guard, ReadOnly:
		return syscall.SIGSEGV
	}
	return 0
}
