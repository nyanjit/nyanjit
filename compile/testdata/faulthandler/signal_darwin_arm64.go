package faulthandler

// The darwin/arm64 half of the handler (handler.go): the signal frame's
// layout and libSystem's sigaction, which the program calls as Go does
// (go1.27.4, runtime/sys_darwin.go): darwin has no stable system call
// interface, and libSystem's sigaction installs its own signal trampoline,
// which calls the handler and then sigreturn.

import (
	"fmt"
	"sync"
	"syscall"

	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile/testdata/dlprobe"
)

// signalOffsets gives darwin/arm64's signal frame layout (go1.27.4,
// runtime/defs_darwin_arm64.go): siginfo's si_addr follows six 32-bit
// fields, at 24; ucontext's uc_mcontext, at 48, points to the mcontext64,
// whose exception state (far, esr, exception) takes 16 bytes before the
// thread state x[0..28], fp, lr, sp, pc, so X16 is at 16+8*16 = 144 and
// the PC at 16+8*32 = 272.
func signalOffsets() signalLayout {
	return signalLayout{pc: 272, carrier: 144, regs: 48, addr: 24}
}

// signalAction holds libSystem's struct sigaction (the runtime's
// usigactiont): the handler, then the 32-bit mask and flags. Go sets the
// flags to SA_SIGINFO|SA_ONSTACK|SA_RESTART and the mask to all signals.
type signalAction [16]byte

var (
	sigactionOnce sync.Once
	sigaction     uintptr
)

// sigactionCall calls libSystem's sigaction(sig, action, old) through
// CallForeign; a nil action or old passes NULL.
func sigactionCall(sig syscall.Signal, action, old *signalAction) error {
	sigactionOnce.Do(func() {
		name := []byte("sigaction\x00")
		sigaction = execution.CallForeign(dlprobe.Dlsym, execution.Words(dlprobe.Default, &name[0]))
	})
	if sigaction == 0 {
		return fmt.Errorf("dlsym sigaction: not found")
	}
	args := []any{uintptr(sig), uintptr(0), uintptr(0)}
	if action != nil {
		args[1] = &action[0]
	}
	if old != nil {
		args[2] = &old[0]
	}
	if r := execution.CallForeign(sigaction, execution.Words(args...)); int32(r) != 0 {
		return fmt.Errorf("sigaction(%d) returned %d", sig, int32(r))
	}
	return nil
}

// getAction reads sig's action into old.
func getAction(sig syscall.Signal, old *signalAction) error {
	return sigactionCall(sig, nil, old)
}

// setAction installs action for sig.
func setAction(sig syscall.Signal, action *signalAction) error {
	return sigactionCall(sig, action, nil)
}

// Expected is the signal a fault of kind raises, where the tests require
// one. On darwin they require none: an M1 Max run (2026-12-30) saw SIGBUS
// for both a guard page and a store to a read-only page
// (docs/fault-tables.md), and Report logs what each fault raised.
func Expected(kind string) syscall.Signal { return 0 }
