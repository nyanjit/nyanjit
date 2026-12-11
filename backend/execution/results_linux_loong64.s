#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Trampolines of a Go entry of several result words: they load F0-F7 and
// R4-R11, enter the code and store every result register Go's assignment
// can use (R4-R19 and F0-F7) in a multiCall; R20 keeps the block and then
// the target. The frames are callFloat's and callFloatManaged's (the latter
// with the split prologue's spill area).

TEXT ·callResults(SB),NOSPLIT,$32-16
	NO_LOCAL_POINTERS
	MOVV R1, 0(R3)
	MOVV R23, 8(R3)
	MOVV block+0(FP), R20
	MOVV workspace+8(FP), R23
	MOVD floatCall_fp+0(R20), F0
	MOVD floatCall_fp+8(R20), F1
	MOVD floatCall_fp+16(R20), F2
	MOVD floatCall_fp+24(R20), F3
	MOVD floatCall_fp+32(R20), F4
	MOVD floatCall_fp+40(R20), F5
	MOVD floatCall_fp+48(R20), F6
	MOVD floatCall_fp+56(R20), F7
	MOVV floatCall_gp+0(R20), R4
	MOVV floatCall_gp+8(R20), R5
	MOVV floatCall_gp+16(R20), R6
	MOVV floatCall_gp+24(R20), R7
	MOVV floatCall_gp+32(R20), R8
	MOVV floatCall_gp+40(R20), R9
	MOVV floatCall_gp+48(R20), R10
	MOVV floatCall_gp+56(R20), R11
	MOVV floatCall_target(R20), R20
	JAL (R20)
	MOVV 8(R3), R23
	MOVV 0(R3), R1
	MOVV block+0(FP), R20
	MOVV R4, multiCall_rgp+0(R20)
	MOVV R5, multiCall_rgp+8(R20)
	MOVV R6, multiCall_rgp+16(R20)
	MOVV R7, multiCall_rgp+24(R20)
	MOVV R8, multiCall_rgp+32(R20)
	MOVV R9, multiCall_rgp+40(R20)
	MOVV R10, multiCall_rgp+48(R20)
	MOVV R11, multiCall_rgp+56(R20)
	MOVV R12, multiCall_rgp+64(R20)
	MOVV R13, multiCall_rgp+72(R20)
	MOVV R14, multiCall_rgp+80(R20)
	MOVV R15, multiCall_rgp+88(R20)
	MOVV R16, multiCall_rgp+96(R20)
	MOVV R17, multiCall_rgp+104(R20)
	MOVV R18, multiCall_rgp+112(R20)
	MOVV R19, multiCall_rgp+120(R20)
	MOVD F0, multiCall_rfp+0(R20)
	MOVD F1, multiCall_rfp+8(R20)
	MOVD F2, multiCall_rfp+16(R20)
	MOVD F3, multiCall_rfp+24(R20)
	MOVD F4, multiCall_rfp+32(R20)
	MOVD F5, multiCall_rfp+40(R20)
	MOVD F6, multiCall_rfp+48(R20)
	MOVD F7, multiCall_rfp+56(R20)
	RET

TEXT ·callResultsManaged(SB),NOSPLIT,$80-16
	NO_LOCAL_POINTERS
	MOVV R1, 0(R3)
	MOVV R23, 72(R3)
	MOVV block+0(FP), R20
	MOVV workspace+8(FP), R23
	MOVD floatCall_fp+0(R20), F0
	MOVD floatCall_fp+8(R20), F1
	MOVD floatCall_fp+16(R20), F2
	MOVD floatCall_fp+24(R20), F3
	MOVD floatCall_fp+32(R20), F4
	MOVD floatCall_fp+40(R20), F5
	MOVD floatCall_fp+48(R20), F6
	MOVD floatCall_fp+56(R20), F7
	MOVV floatCall_gp+0(R20), R4
	MOVV floatCall_gp+8(R20), R5
	MOVV floatCall_gp+16(R20), R6
	MOVV floatCall_gp+24(R20), R7
	MOVV floatCall_gp+32(R20), R8
	MOVV floatCall_gp+40(R20), R9
	MOVV floatCall_gp+48(R20), R10
	MOVV floatCall_gp+56(R20), R11
	MOVV floatCall_target(R20), R20
	JAL (R20)
	MOVV 72(R3), R23
	MOVV 0(R3), R1
	MOVV block+0(FP), R20
	MOVV R4, multiCall_rgp+0(R20)
	MOVV R5, multiCall_rgp+8(R20)
	MOVV R6, multiCall_rgp+16(R20)
	MOVV R7, multiCall_rgp+24(R20)
	MOVV R8, multiCall_rgp+32(R20)
	MOVV R9, multiCall_rgp+40(R20)
	MOVV R10, multiCall_rgp+48(R20)
	MOVV R11, multiCall_rgp+56(R20)
	MOVV R12, multiCall_rgp+64(R20)
	MOVV R13, multiCall_rgp+72(R20)
	MOVV R14, multiCall_rgp+80(R20)
	MOVV R15, multiCall_rgp+88(R20)
	MOVV R16, multiCall_rgp+96(R20)
	MOVV R17, multiCall_rgp+104(R20)
	MOVV R18, multiCall_rgp+112(R20)
	MOVV R19, multiCall_rgp+120(R20)
	MOVD F0, multiCall_rfp+0(R20)
	MOVD F1, multiCall_rfp+8(R20)
	MOVD F2, multiCall_rfp+16(R20)
	MOVD F3, multiCall_rfp+24(R20)
	MOVD F4, multiCall_rfp+32(R20)
	MOVD F5, multiCall_rfp+40(R20)
	MOVD F6, multiCall_rfp+48(R20)
	MOVD F7, multiCall_rfp+56(R20)
	RET

