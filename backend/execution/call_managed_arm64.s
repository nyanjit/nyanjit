//go:build linux || darwin

#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Go-managed code with a split prologue is entered as by callManaged, at
// this frame's SP with no gap, but with eight spill words above it: its slow
// path spills the register arguments to the caller's spill area at 8(RSP)
// on entry, as a Go caller reserves it. The trampolines without them stay
// for code without split prologues (split_off.go).

TEXT ·callManagedSplit(SB),NOSPLIT,$64-32
	NO_LOCAL_POINTERS
	MOVD args+8(FP), R10
	MOVD workspace+16(FP), R8
	MOVD 0(R10), R0
	MOVD 8(R10), R1
	MOVD 16(R10), R2
	MOVD 24(R10), R3
	MOVD 32(R10), R4
	MOVD 40(R10), R5
	MOVD 48(R10), R6
	MOVD 56(R10), R7
	MOVD address+0(FP), R9
	CALL (R9)
	MOVD R0, ret+24(FP)
	RET

TEXT ·callPairManagedSplit(SB),NOSPLIT,$64-40
	NO_LOCAL_POINTERS
	MOVD args+8(FP), R10
	MOVD workspace+16(FP), R8
	MOVD 0(R10), R0
	MOVD 8(R10), R1
	MOVD 16(R10), R2
	MOVD 24(R10), R3
	MOVD 32(R10), R4
	MOVD 40(R10), R5
	MOVD 48(R10), R6
	MOVD 56(R10), R7
	MOVD address+0(FP), R9
	CALL (R9)
	MOVD R0, ret+24(FP)
	MOVD R1, ret1+32(FP)
	RET
