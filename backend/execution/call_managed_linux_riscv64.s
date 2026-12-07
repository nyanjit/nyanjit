#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Go-managed code begins with a split prologue, whose slow path spills the
// register arguments to the caller's spill area at 8(SP) on entry, as a Go
// caller reserves it. These trampolines keep call's frame words below and
// above eight spill words: the return address at 0(SP) and the workspace
// register at 72(SP).
TEXT ·callManaged(SB),NOSPLIT,$80-40
	NO_LOCAL_POINTERS
	MOV RA, 0(SP)
	MOV X9, 72(SP)
	MOV address+0(FP), X31
	MOV args+8(FP), X30
	MOV workspace+16(FP), X9
	MOV 0(X30), X10
	MOV 8(X30), X11
	MOV 16(X30), X12
	MOV 24(X30), X13
	MOV 32(X30), X14
	MOV 40(X30), X15
	MOV 48(X30), X16
	MOV 56(X30), X17
	JALR RA, (X31)
	MOV 72(SP), X9
	MOV 0(SP), RA
	MOV X10, ret+24(FP)
	MOV X11, ret1+32(FP)
	RET

TEXT ·callFloatManaged(SB),NOSPLIT,$80-16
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
	MOV X10, floatCall_lo(X30)
	MOV X11, floatCall_hi(X30)
	MOVD F10, floatCall_fpResult(X30)
	RET
