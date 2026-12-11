#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Go ABIInternal trampolines of a Go entry of several result words: they
// load the argument registers of callGoFloat (AX, BX, CX, DI, SI, R8 and
// X0-X7), enter the code and store every result register Go's assignment
// can use (AX, BX, CX, DI, SI, R8, R9 and X0-X7) in a multiCall. R10 is the
// workspace. The managed one reserves the spill area of a split prologue,
// as callGoManaged.

TEXT ·callGoResults(SB),NOSPLIT,$0-16
	NO_LOCAL_POINTERS
	MOVQ block+0(FP), DX
	MOVQ workspace+8(FP), R10
	MOVSD floatCall_fp+0(DX), X0
	MOVSD floatCall_fp+8(DX), X1
	MOVSD floatCall_fp+16(DX), X2
	MOVSD floatCall_fp+24(DX), X3
	MOVSD floatCall_fp+32(DX), X4
	MOVSD floatCall_fp+40(DX), X5
	MOVSD floatCall_fp+48(DX), X6
	MOVSD floatCall_fp+56(DX), X7
	MOVQ floatCall_target(DX), R11
	MOVQ floatCall_gp+0(DX), AX
	MOVQ floatCall_gp+8(DX), BX
	MOVQ floatCall_gp+16(DX), CX
	MOVQ floatCall_gp+24(DX), DI
	MOVQ floatCall_gp+32(DX), SI
	MOVQ floatCall_gp+40(DX), R8
	CALL R11
	MOVQ block+0(FP), R11
	MOVQ AX, multiCall_rgp+0(R11)
	MOVQ BX, multiCall_rgp+8(R11)
	MOVQ CX, multiCall_rgp+16(R11)
	MOVQ DI, multiCall_rgp+24(R11)
	MOVQ SI, multiCall_rgp+32(R11)
	MOVQ R8, multiCall_rgp+40(R11)
	MOVQ R9, multiCall_rgp+48(R11)
	MOVSD X0, multiCall_rfp+0(R11)
	MOVSD X1, multiCall_rfp+8(R11)
	MOVSD X2, multiCall_rfp+16(R11)
	MOVSD X3, multiCall_rfp+24(R11)
	MOVSD X4, multiCall_rfp+32(R11)
	MOVSD X5, multiCall_rfp+40(R11)
	MOVSD X6, multiCall_rfp+48(R11)
	MOVSD X7, multiCall_rfp+56(R11)
	RET

TEXT ·callGoResultsManaged(SB),NOSPLIT,$64-16
	NO_LOCAL_POINTERS
	MOVQ block+0(FP), DX
	MOVQ workspace+8(FP), R10
	MOVSD floatCall_fp+0(DX), X0
	MOVSD floatCall_fp+8(DX), X1
	MOVSD floatCall_fp+16(DX), X2
	MOVSD floatCall_fp+24(DX), X3
	MOVSD floatCall_fp+32(DX), X4
	MOVSD floatCall_fp+40(DX), X5
	MOVSD floatCall_fp+48(DX), X6
	MOVSD floatCall_fp+56(DX), X7
	MOVQ floatCall_target(DX), R11
	MOVQ floatCall_gp+0(DX), AX
	MOVQ floatCall_gp+8(DX), BX
	MOVQ floatCall_gp+16(DX), CX
	MOVQ floatCall_gp+24(DX), DI
	MOVQ floatCall_gp+32(DX), SI
	MOVQ floatCall_gp+40(DX), R8
	CALL R11
	MOVQ block+0(FP), R11
	MOVQ AX, multiCall_rgp+0(R11)
	MOVQ BX, multiCall_rgp+8(R11)
	MOVQ CX, multiCall_rgp+16(R11)
	MOVQ DI, multiCall_rgp+24(R11)
	MOVQ SI, multiCall_rgp+32(R11)
	MOVQ R8, multiCall_rgp+40(R11)
	MOVQ R9, multiCall_rgp+48(R11)
	MOVSD X0, multiCall_rfp+0(R11)
	MOVSD X1, multiCall_rfp+8(R11)
	MOVSD X2, multiCall_rfp+16(R11)
	MOVSD X3, multiCall_rfp+24(R11)
	MOVSD X4, multiCall_rfp+32(R11)
	MOVSD X5, multiCall_rfp+40(R11)
	MOVSD X6, multiCall_rfp+48(R11)
	MOVSD X7, multiCall_rfp+56(R11)
	RET

