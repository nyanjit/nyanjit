#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Go-managed code begins with a split prologue, whose slow path spills the
// register arguments to the caller's spill area at 8(R3) on entry, as a Go
// caller reserves it. These trampolines keep call's frame words below and
// above eight spill words: the return address at 0(R3) and the workspace
// register at 72(R3).
TEXT ·callManaged(SB),NOSPLIT,$80-40
	NO_LOCAL_POINTERS
	MOVV R1, 0(R3)
	MOVV R23, 72(R3)
	MOVV address+0(FP), R20
	MOVV args+8(FP), R19
	MOVV workspace+16(FP), R23
	MOVV 0(R19), R4
	MOVV 8(R19), R5
	MOVV 16(R19), R6
	MOVV 24(R19), R7
	MOVV 32(R19), R8
	MOVV 40(R19), R9
	MOVV 48(R19), R10
	MOVV 56(R19), R11
	JAL (R20)
	MOVV 72(R3), R23
	MOVV 0(R3), R1
	MOVV R4, ret+24(FP)
	MOVV R5, ret1+32(FP)
	RET

TEXT ·callFloatManaged(SB),NOSPLIT,$80-16
	NO_LOCAL_POINTERS
	MOVV R1, 0(R3)
	MOVV R23, 72(R3)
	MOVV block+0(FP), R19
	MOVV workspace+8(FP), R23
	MOVD floatCall_fp+0(R19), F0
	MOVD floatCall_fp+8(R19), F1
	MOVD floatCall_fp+16(R19), F2
	MOVD floatCall_fp+24(R19), F3
	MOVD floatCall_fp+32(R19), F4
	MOVD floatCall_fp+40(R19), F5
	MOVD floatCall_fp+48(R19), F6
	MOVD floatCall_fp+56(R19), F7
	MOVV floatCall_target(R19), R20
	MOVV floatCall_gp+0(R19), R4
	MOVV floatCall_gp+8(R19), R5
	MOVV floatCall_gp+16(R19), R6
	MOVV floatCall_gp+24(R19), R7
	MOVV floatCall_gp+32(R19), R8
	MOVV floatCall_gp+40(R19), R9
	MOVV floatCall_gp+48(R19), R10
	MOVV floatCall_gp+56(R19), R11
	JAL (R20)
	MOVV 72(R3), R23
	MOVV 0(R3), R1
	MOVV block+0(FP), R19
	MOVV R4, floatCall_lo(R19)
	MOVV R5, floatCall_hi(R19)
	MOVD F0, floatCall_fpResult(R19)
	RET
