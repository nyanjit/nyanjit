//go:build linux

package scenariofuzz

// The Linux half of the test signal handler (fault_handler_host_test.go):
// the signal frame's layout and rt_sigaction.

import (
	"runtime"
	"syscall"
	"unsafe"
)

// faultSignalOffsets gives the target's Linux signal frame layout.
func faultSignalOffsets() faultSignalLayout {
	switch runtime.GOARCH {
	case "arm64":
		return faultSignalLayout{pc: 440, carrier: 312, regs: -1, addr: 16}
	case "amd64":
		return faultSignalLayout{pc: 168, carrier: 64, regs: -1, addr: 16}
	case "386":
		return faultSignalLayout{pc: 76, carrier: 60, regs: -1, addr: 12}
	case "riscv64":
		return faultSignalLayout{pc: 176, carrier: 400, regs: -1, addr: 16}
	case "loong64":
		return faultSignalLayout{pc: 176, carrier: 280, regs: -1, addr: 16}
	case "ppc64le":
		return faultSignalLayout{pc: 256, carrier: 96, regs: 224, addr: 16}
	}
	return faultSignalLayout{pc: -1}
}

// faultSignalAction holds the kernel's struct sigaction, whose first word
// is the handler.
type faultSignalAction [64]byte

// faultGetAction reads sig's action into old by raw system call.
func faultGetAction(sig syscall.Signal, old *faultSignalAction) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), 0, uintptr(unsafe.Pointer(&old[0])), 8, 0, 0); e != 0 {
		return e
	}
	return nil
}

// faultSetAction installs action for sig by raw system call.
func faultSetAction(sig syscall.Signal, action *faultSignalAction) error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&action[0])), 0, 8, 0, 0); e != 0 {
		return e
	}
	return nil
}
