#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Trampolines of a Go entry of several result words: they load F10-F17 and
// X10-X17, enter the code and store every result register Go's assignment
// can use (X10-X17, X8 and F10-F17) in a multiCall. The frames are
// callFloat's and callFloatManaged's (the latter with the split prologue's
// spill area).

TEXT ·callResults(SB),NOSPLIT,$32-16
	NO_LOCAL_POINTERS
	MOV RA, 0(SP)
	MOV X9, 8(SP)
	MOV block+0(FP), X30
	MOV workspace+8(FP), X9
	MOVD floatCall_fp+0(X30), F10
	MOVD floatCall_fp+8(X30), F11
	MOVD floatCall_fp+16(X30), F12
	MOVD floatCall_fp+24(X30), F13
	MOVD floatCall_fp+32(X30), F14
	MOVD floatCall_fp+40(X30), F15
	MOVD floatCall_fp+48(X30), F16
	MOVD floatCall_fp+56(X30), F17
	MOV floatCall_target(X30), X31
	MOV floatCall_gp+0(X30), X10
	MOV floatCall_gp+8(X30), X11
	MOV floatCall_gp+16(X30), X12
	MOV floatCall_gp+24(X30), X13
	MOV floatCall_gp+32(X30), X14
	MOV floatCall_gp+40(X30), X15
	MOV floatCall_gp+48(X30), X16
	MOV floatCall_gp+56(X30), X17
	JALR RA, (X31)
	MOV 8(SP), X9
	MOV 0(SP), RA
	MOV block+0(FP), X30
	MOV X10, multiCall_rgp+0(X30)
	MOV X11, multiCall_rgp+8(X30)
	MOV X12, multiCall_rgp+16(X30)
	MOV X13, multiCall_rgp+24(X30)
	MOV X14, multiCall_rgp+32(X30)
	MOV X15, multiCall_rgp+40(X30)
	MOV X16, multiCall_rgp+48(X30)
	MOV X17, multiCall_rgp+56(X30)
	MOV X8, multiCall_rgp+64(X30)
	MOVD F10, multiCall_rfp+0(X30)
	MOVD F11, multiCall_rfp+8(X30)
	MOVD F12, multiCall_rfp+16(X30)
	MOVD F13, multiCall_rfp+24(X30)
	MOVD F14, multiCall_rfp+32(X30)
	MOVD F15, multiCall_rfp+40(X30)
	MOVD F16, multiCall_rfp+48(X30)
	MOVD F17, multiCall_rfp+56(X30)
	RET

TEXT ·callResultsManaged(SB),NOSPLIT,$80-16
	NO_LOCAL_POINTERS
	MOV RA, 0(SP)
	MOV X9, 72(SP)
	MOV block+0(FP), X30
	MOV workspace+8(FP), X9
	MOVD floatCall_fp+0(X30), F10
	MOVD floatCall_fp+8(X30), F11
	MOVD floatCall_fp+16(X30), F12
	MOVD floatCall_fp+24(X30), F13
	MOVD floatCall_fp+32(X30), F14
	MOVD floatCall_fp+40(X30), F15
	MOVD floatCall_fp+48(X30), F16
	MOVD floatCall_fp+56(X30), F17
	MOV floatCall_target(X30), X31
	MOV floatCall_gp+0(X30), X10
	MOV floatCall_gp+8(X30), X11
	MOV floatCall_gp+16(X30), X12
	MOV floatCall_gp+24(X30), X13
	MOV floatCall_gp+32(X30), X14
	MOV floatCall_gp+40(X30), X15
	MOV floatCall_gp+48(X30), X16
	MOV floatCall_gp+56(X30), X17
	JALR RA, (X31)
	MOV 72(SP), X9
	MOV 0(SP), RA
	MOV block+0(FP), X30
	MOV X10, multiCall_rgp+0(X30)
	MOV X11, multiCall_rgp+8(X30)
	MOV X12, multiCall_rgp+16(X30)
	MOV X13, multiCall_rgp+24(X30)
	MOV X14, multiCall_rgp+32(X30)
	MOV X15, multiCall_rgp+40(X30)
	MOV X16, multiCall_rgp+48(X30)
	MOV X17, multiCall_rgp+56(X30)
	MOV X8, multiCall_rgp+64(X30)
	MOVD F10, multiCall_rfp+0(X30)
	MOVD F11, multiCall_rfp+8(X30)
	MOVD F12, multiCall_rfp+16(X30)
	MOVD F13, multiCall_rfp+24(X30)
	MOVD F14, multiCall_rfp+32(X30)
	MOVD F15, multiCall_rfp+40(X30)
	MOVD F16, multiCall_rfp+48(X30)
	MOVD F17, multiCall_rfp+56(X30)
	RET

