#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// The trampoline of a Go entry of several result words loads F1-F8 and
// R3-R10, enters the code as callFloat does and stores every result register
// Go's assignment can use (R3-R10, R14-R17 and F1-F8) in a multiCall.
TEXT ·callResults(SB),NOSPLIT,$112-16
	NO_LOCAL_POINTERS
	MOVD R29, 112(R1)
	MOVD R2, 120(R1)
	MOVD block+0(FP), R11
	MOVD workspace+8(FP), R29
	FMOVD floatCall_fp+0(R11), F1
	FMOVD floatCall_fp+8(R11), F2
	FMOVD floatCall_fp+16(R11), F3
	FMOVD floatCall_fp+24(R11), F4
	FMOVD floatCall_fp+32(R11), F5
	FMOVD floatCall_fp+40(R11), F6
	FMOVD floatCall_fp+48(R11), F7
	FMOVD floatCall_fp+56(R11), F8
	MOVD floatCall_target(R11), R12
	MOVD floatCall_gp+0(R11), R3
	MOVD floatCall_gp+8(R11), R4
	MOVD floatCall_gp+16(R11), R5
	MOVD floatCall_gp+24(R11), R6
	MOVD floatCall_gp+32(R11), R7
	MOVD floatCall_gp+40(R11), R8
	MOVD floatCall_gp+48(R11), R9
	MOVD floatCall_gp+56(R11), R10
	XOR R0, R0
	MOVD R12, CTR
	ANDCC $15, R1, R11
	BEQ resultsAligned
	MOVD 0(R1), R11
	MOVD R11, -8(R1)
	ADD $-8, R1
	BL (CTR)
	ADD $8, R1
	BR resultsDone
resultsAligned:
	BL (CTR)
resultsDone:
	XOR R0, R0
	MOVD 112(R1), R29
	MOVD 120(R1), R2
	MOVD block+0(FP), R11
	MOVD R3, multiCall_rgp+0(R11)
	MOVD R4, multiCall_rgp+8(R11)
	MOVD R5, multiCall_rgp+16(R11)
	MOVD R6, multiCall_rgp+24(R11)
	MOVD R7, multiCall_rgp+32(R11)
	MOVD R8, multiCall_rgp+40(R11)
	MOVD R9, multiCall_rgp+48(R11)
	MOVD R10, multiCall_rgp+56(R11)
	MOVD R14, multiCall_rgp+64(R11)
	MOVD R15, multiCall_rgp+72(R11)
	MOVD R16, multiCall_rgp+80(R11)
	MOVD R17, multiCall_rgp+88(R11)
	FMOVD F1, multiCall_rfp+0(R11)
	FMOVD F2, multiCall_rfp+8(R11)
	FMOVD F3, multiCall_rfp+16(R11)
	FMOVD F4, multiCall_rfp+24(R11)
	FMOVD F5, multiCall_rfp+32(R11)
	FMOVD F6, multiCall_rfp+40(R11)
	FMOVD F7, multiCall_rfp+48(R11)
	FMOVD F8, multiCall_rfp+56(R11)
	RET
