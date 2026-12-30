#include "textflag.h"

// Trampolines into libSystem (memory_darwin_arm64.go), entered as C
// functions through the runtime's libSystem call path.

TEXT icacheInvalidate<>(SB),NOSPLIT|NOFRAME,$0-0
	JMP	nj_sys_icache_invalidate(SB)
GLOBL ·icacheInvalidateTrampoline(SB), NOPTR|RODATA, $8
DATA ·icacheInvalidateTrampoline(SB)/8, $icacheInvalidate<>(SB)

TEXT mmap<>(SB),NOSPLIT|NOFRAME,$0-0
	JMP	nj_mmap(SB)
GLOBL ·mmapTrampoline(SB), NOPTR|RODATA, $8
DATA ·mmapTrampoline(SB)/8, $mmap<>(SB)

// machVMRegion(args) calls mach_vm_region(mach_task_self_, args.address,
// args.size, args.flavor, args.info, args.count, args.object), as the
// runtime's mach_vm_region_trampoline does.
TEXT machVMRegion<>(SB),NOSPLIT,$0
	MOVD	0(R0), R1	// address
	MOVD	8(R0), R2	// size
	MOVW	16(R0), R3	// flavor
	MOVD	24(R0), R4	// info
	MOVD	32(R0), R5	// count
	MOVD	40(R0), R6	// object
	MOVD	$nj_mach_task_self_(SB), R0
	MOVW	0(R0), R0
	BL	nj_mach_vm_region(SB)
	RET
GLOBL ·machVMRegionTrampoline(SB), NOPTR|RODATA, $8
DATA ·machVMRegionTrampoline(SB)/8, $machVMRegion<>(SB)

// dlsym(name) calls dlsym(RTLD_DEFAULT, name).
TEXT dlsym<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	R0, R1
	MOVD	$-2, R0	// RTLD_DEFAULT
	JMP	nj_dlsym(SB)
GLOBL ·dlsymTrampoline(SB), NOPTR|RODATA, $8
DATA ·dlsymTrampoline(SB)/8, $dlsym<>(SB)
