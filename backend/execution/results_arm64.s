//go:build linux || darwin

#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Trampolines of a Go entry of several result words: they load X0-X7 and
// V0-V7 (C and Go ABIInternal share them), enter the code and store every
// result register Go's assignment can use (X0-X8 and V0-V7) in a multiCall.
// Like call, unmanaged code runs 16 bytes lower; Go-managed code is entered
// at this frame's SP, with eight spill words above it for a split prologue
// (callManagedSplit).

TEXT ·callResults(SB),NOSPLIT,$0-16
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
	SUB $16, RSP
	MOVD R30, 0(RSP)
	CALL (R9)
	ADD $16, RSP
	MOVD block+0(FP), R10
	MOVD R0, multiCall_rgp+0(R10)
	MOVD R1, multiCall_rgp+8(R10)
	MOVD R2, multiCall_rgp+16(R10)
	MOVD R3, multiCall_rgp+24(R10)
	MOVD R4, multiCall_rgp+32(R10)
	MOVD R5, multiCall_rgp+40(R10)
	MOVD R6, multiCall_rgp+48(R10)
	MOVD R7, multiCall_rgp+56(R10)
	MOVD R8, multiCall_rgp+64(R10)
	FMOVD F0, multiCall_rfp+0(R10)
	FMOVD F1, multiCall_rfp+8(R10)
	FMOVD F2, multiCall_rfp+16(R10)
	FMOVD F3, multiCall_rfp+24(R10)
	FMOVD F4, multiCall_rfp+32(R10)
	FMOVD F5, multiCall_rfp+40(R10)
	FMOVD F6, multiCall_rfp+48(R10)
	FMOVD F7, multiCall_rfp+56(R10)
	RET

TEXT ·callResultsManaged(SB),NOSPLIT,$0-16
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
	MOVD R0, multiCall_rgp+0(R10)
	MOVD R1, multiCall_rgp+8(R10)
	MOVD R2, multiCall_rgp+16(R10)
	MOVD R3, multiCall_rgp+24(R10)
	MOVD R4, multiCall_rgp+32(R10)
	MOVD R5, multiCall_rgp+40(R10)
	MOVD R6, multiCall_rgp+48(R10)
	MOVD R7, multiCall_rgp+56(R10)
	MOVD R8, multiCall_rgp+64(R10)
	FMOVD F0, multiCall_rfp+0(R10)
	FMOVD F1, multiCall_rfp+8(R10)
	FMOVD F2, multiCall_rfp+16(R10)
	FMOVD F3, multiCall_rfp+24(R10)
	FMOVD F4, multiCall_rfp+32(R10)
	FMOVD F5, multiCall_rfp+40(R10)
	FMOVD F6, multiCall_rfp+48(R10)
	FMOVD F7, multiCall_rfp+56(R10)
	RET

TEXT ·callResultsManagedSplit(SB),NOSPLIT,$64-16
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
	MOVD R0, multiCall_rgp+0(R10)
	MOVD R1, multiCall_rgp+8(R10)
	MOVD R2, multiCall_rgp+16(R10)
	MOVD R3, multiCall_rgp+24(R10)
	MOVD R4, multiCall_rgp+32(R10)
	MOVD R5, multiCall_rgp+40(R10)
	MOVD R6, multiCall_rgp+48(R10)
	MOVD R7, multiCall_rgp+56(R10)
	MOVD R8, multiCall_rgp+64(R10)
	FMOVD F0, multiCall_rfp+0(R10)
	FMOVD F1, multiCall_rfp+8(R10)
	FMOVD F2, multiCall_rfp+16(R10)
	FMOVD F3, multiCall_rfp+24(R10)
	FMOVD F4, multiCall_rfp+32(R10)
	FMOVD F5, multiCall_rfp+40(R10)
	FMOVD F6, multiCall_rfp+48(R10)
	FMOVD F7, multiCall_rfp+56(R10)
	RET
