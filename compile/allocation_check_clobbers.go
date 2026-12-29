//go:build nyanjit_alloc_check

package compile

import (
	"fmt"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// These witnesses deliberately do not consult backend/abi or target call
// effects. Register-name lookup only translates architectural names to the
// machine stream's numbering; it does not decide preservation.
//
// C sources (register convention/function calling sequence):
//   - amd64: https://gitlab.com/x86-psABIs/x86-64-ABI
//   - 386: https://gitlab.com/x86-psABIs/i386-ABI
//   - arm64: https://github.com/ARM-software/abi-aa/blob/main/aapcs64/aapcs64.rst
//   - riscv64: https://riscv-non-isa.github.io/riscv-elf-psabi-doc/
//   - loong64: https://github.com/loongson/LoongArch-Documentation/blob/main/docs/LoongArch-ELF-ABI-EN.adoc
//   - ppc64le: https://openpowerfoundation.org/specifications/64bitelfabi/
//   - ebpf: RFC 9669, registers and calling convention: a call clobbers
//     R0-R5, and R6-R9 are preserved (the VM restores them for the
//     caller). eBPF has no Go ABI, FP registers or system calls.
//
// Go uses ABIInternal's scratch/non-callee-save rule, excluding its fixed
// stack/frame/goroutine/platform state. 386 uses its stack-based ABI0.
// Source: https://go.dev/src/cmd/compile/abi-internal.md
// X15's boundary zero value is not a preserved caller token: ABIInternal
// function bodies may use it as scratch, and ABI0 wrappers initialize it.
// PPC ELFv2 indirect calls also overwrite the TOC in R2; the caller restores it
// (Go runtime/asm_ppc64x.s, asmcgocall), so it belongs to the C clobber set.
// This table is an independent convention witness, not an ISA decoder.
var allocationCallWitness = map[string]struct {
	c, goCall string
	cFP       string
	goFP      int
}{
	"amd64":   {"RAX RCX RDX RSI RDI R8 R9 R10 R11", "RAX RBX RCX RDX RSI RDI R8 R9 R10 R11 R12 R13 R15", "0:16", 16},
	"386":     {"EAX ECX EDX", "EAX ECX EDX EBX EBP ESI EDI", "0:8", 8},
	"arm64":   {"X0 X1 X2 X3 X4 X5 X6 X7 X8 X9 X10 X11 X12 X13 X14 X15 X16 X17 X18 X30", "X0 X1 X2 X3 X4 X5 X6 X7 X8 X9 X10 X11 X12 X13 X14 X15 X16 X17 X19 X20 X21 X22 X23 X24 X25 X26 X27 X30", "0:8 16:32", 32},
	"riscv64": {"X1 X5 X6 X7 X10 X11 X12 X13 X14 X15 X16 X17 X28 X29 X30 X31", "X1 X5 X6 X7 X8 X9 X10 X11 X12 X13 X14 X15 X16 X17 X18 X19 X20 X21 X22 X23 X24 X25 X26 X28 X29 X30 X31", "0:8 10:18 28:32", 32},
	"loong64": {"R1 R4 R5 R6 R7 R8 R9 R10 R11 R12 R13 R14 R15 R16 R17 R18 R19 R20", "R1 R4 R5 R6 R7 R8 R9 R10 R11 R12 R13 R14 R15 R16 R17 R18 R19 R20 R21 R23 R24 R25 R26 R27 R28 R29 R30 R31", "0:24", 32},
	"ppc64le": {"R0 R2 R3 R4 R5 R6 R7 R8 R9 R10 R11 R12", "R3 R4 R5 R6 R7 R8 R9 R10 R11 R12 R14 R15 R16 R17 R18 R19 R20 R21 R22 R23 R24 R25 R26 R27 R28 R29 R31", "0:14", 32},
	"ebpf":    {"R0 R1 R2 R3 R4 R5", "R0 R1 R2 R3 R4 R5", "", 0},
}

// Ordinary returning Linux syscall witnesses use the kernel's own vDSO
// inline-asm contracts. An output/clobber invalidates that register; omitted
// registers are preserved by the compiler contract. Sources (Linux v7.0):
//   - amd64/386: arch/x86/include/asm/vdso/sys_call.h, _VDSO_SYSCALL and
//     __sys_clobber. Both write AX; SYSCALL additionally replaces RCX/R11.
//   - arm64: arch/arm64/include/asm/vdso/gettimeofday.h, the fallback SVC
//     wrappers have only X0 as a register output and no register clobbers.
//   - riscv64: arch/riscv/include/asm/vdso/gettimeofday.h, the ECALL wrappers
//     have only A0 as a register output and no register clobbers.
//   - ppc64le: arch/powerpc/include/asm/vdso/gettimeofday.h, do_syscall_2
//     writes R0/R3/R4 and clobbers R5-R12. Its CR0/CTR clobbers are outside
//     this GP-token model, as are flags on the other targets.
//   - loong64: arch/loongarch/include/asm/vdso/gettimeofday.h, the SYSCALL
//     wrappers write A0/R4 and explicitly clobber T0-T8/R12-R20. The offline
//     sources do not include the complete entry/return path, so conservatively
//     invalidate RA/R1 and all A0-A7/R4-R11 too. The old asm/syscall.h source
//     described result access, not preservation; it did not justify R4 alone.
//
// These are convention witnesses, not a proof of every kernel handler.
// Context-restoring syscalls such as rt_sigreturn are outside this model.
var allocationSyscallWitness = map[string]string{
	"amd64":   "RAX RCX R11",
	"386":     "EAX",
	"arm64":   "X0",
	"riscv64": "X10",
	"loong64": "R1 R4 R5 R6 R7 R8 R9 R10 R11 R12 R13 R14 R15 R16 R17 R18 R19 R20",
	"ppc64le": "R0 R3 R4 R5 R6 R7 R8 R9 R10 R11 R12",
}

func allocationIndependentClobbers(target machineTarget, p machine.Instruction) []physReg {
	arch := target.Architecture()
	witness, ok := allocationCallWitness[arch]
	if !ok {
		panic("allocation checker: missing independent clobber witness for " + arch)
	}
	general, fpRanges := witness.c, witness.cFP
	if p.Op == machine.OpCallGo {
		general, fpRanges = witness.goCall, fmt.Sprintf("0:%d", witness.goFP)
	}
	if p.Op == machine.OpSyscall {
		general, fpRanges = allocationSyscallWitness[arch], ""
	}
	out := make([]physReg, 0, 64)
	for _, name := range strings.Fields(general) {
		if r, ok := physicalRegistersByArchitecture[arch][name]; ok {
			out = append(out, r)
		}
	}
	for _, limits := range strings.Fields(fpRanges) {
		var low, high int
		if _, err := fmt.Sscanf(limits, "%d:%d", &low, &high); err != nil {
			panic(err)
		}
		for n := low; n < high; n++ {
			out = append(out, backend.VectorRegister(uint8(n)))
		}
	}
	return out
}

// C conventions preserve only the scalar 64-bit part in these FP/vector
// banks. Wider tokens must not survive by borrowing scalar preservation.
// Sources: AAPCS64 6.1.2; RISC-V psABI floating-point convention (ABI_FLEN);
// LoongArch LP64D FRLEN=64; ELFv2 VSR14-VSR31 scalar/nonvolatile halves.
func allocationIndependentPreservedBits(target machineTarget, p machine.Instruction, r physReg) uint8 {
	if p.Op != machine.OpCallC && p.Op != machine.OpCallSymbol || !backend.IsVectorRegister(r) {
		return 0
	}
	for n := 0; n < 32; n++ {
		if r != backend.VectorRegister(uint8(n)) {
			continue
		}
		switch target.Architecture() {
		case "arm64":
			if n >= 8 && n < 16 {
				return 64
			}
		case "riscv64":
			if n == 8 || n == 9 || n >= 18 && n < 28 {
				return 64
			}
		case "loong64":
			if n >= 24 {
				return 64
			}
		case "ppc64le":
			if n >= 14 {
				return 64
			}
		}
	}
	return 0
}
