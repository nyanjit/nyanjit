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

TEXT ·callManagedFloatSplit(SB),NOSPLIT,$64-16
	NO_LOCAL_POINTERS
	MOVD block+0(FP), R10
	MOVD workspace+8(FP), R8
	FMOVD floatCall_fp+0(R10), F0
	FMOVD floatCall_fp+8(R10), F1
	FMOVD floatCall_fp+16(R10), F2
	FMOVD floatCall_fp+24(R10), F3
	FMOVD floatCall_fp+32(R10), F4
	FMOVD floatCall_fp+40(R10), F5
	FMOVD floatCall_fp+48(R10), F6
	FMOVD floatCall_fp+56(R10), F7
	MOVD floatCall_gp+0(R10), R0
	MOVD floatCall_gp+8(R10), R1
	MOVD floatCall_gp+16(R10), R2
	MOVD floatCall_gp+24(R10), R3
	MOVD floatCall_gp+32(R10), R4
	MOVD floatCall_gp+40(R10), R5
	MOVD floatCall_gp+48(R10), R6
	MOVD floatCall_gp+56(R10), R7
	MOVD floatCall_target(R10), R9
	CALL (R9)
	MOVD block+0(FP), R10
	MOVD R0, floatCall_lo(R10)
	MOVD R1, floatCall_hi(R10)
	FMOVD F0, floatCall_fpResult(R10)
	RET
