#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// callGo386Results calls a 386 Go ABI function of several results: its
// result area directly follows the block's words argument words, and eighteen
// words of it (nine 64-bit results) are copied to rgp. The frame holds sixteen
// argument words and eighteen result words, then the saved registers. EBP
// supplies workspace.
TEXT ·callGo386Results(SB),NOSPLIT,$160-8
	NO_LOCAL_POINTERS
	MOVL BX, 144(SP)
	MOVL SI, 148(SP)
	MOVL DI, 152(SP)
	MOVL BP, 156(SP)
	MOVL block+0(FP), BX
	MOVL workspace+4(FP), BP
	MOVL floatCall_gp+0(BX), CX
	MOVL CX, 0(SP)
	MOVL floatCall_gp+4(BX), CX
	MOVL CX, 4(SP)
	MOVL floatCall_gp+8(BX), CX
	MOVL CX, 8(SP)
	MOVL floatCall_gp+12(BX), CX
	MOVL CX, 12(SP)
	MOVL floatCall_gp+16(BX), CX
	MOVL CX, 16(SP)
	MOVL floatCall_gp+20(BX), CX
	MOVL CX, 20(SP)
	MOVL floatCall_gp+24(BX), CX
	MOVL CX, 24(SP)
	MOVL floatCall_gp+28(BX), CX
	MOVL CX, 28(SP)
	MOVL floatCall_gp+32(BX), CX
	MOVL CX, 32(SP)
	MOVL floatCall_gp+36(BX), CX
	MOVL CX, 36(SP)
	MOVL floatCall_gp+40(BX), CX
	MOVL CX, 40(SP)
	MOVL floatCall_gp+44(BX), CX
	MOVL CX, 44(SP)
	MOVL floatCall_gp+48(BX), CX
	MOVL CX, 48(SP)
	MOVL floatCall_gp+52(BX), CX
	MOVL CX, 52(SP)
	MOVL floatCall_gp+56(BX), CX
	MOVL CX, 56(SP)
	MOVL floatCall_gp+60(BX), CX
	MOVL CX, 60(SP)
	MOVL floatCall_target(BX), AX
	CALL AX
	MOVL block+0(FP), BX
	MOVL multiCall_words(BX), CX
	SHLL $2, CX
	MOVL SP, SI
	ADDL CX, SI
	MOVL 0(SI), DX
	MOVL DX, multiCall_rgp+0(BX)
	MOVL 4(SI), DX
	MOVL DX, multiCall_rgp+4(BX)
	MOVL 8(SI), DX
	MOVL DX, multiCall_rgp+8(BX)
	MOVL 12(SI), DX
	MOVL DX, multiCall_rgp+12(BX)
	MOVL 16(SI), DX
	MOVL DX, multiCall_rgp+16(BX)
	MOVL 20(SI), DX
	MOVL DX, multiCall_rgp+20(BX)
	MOVL 24(SI), DX
	MOVL DX, multiCall_rgp+24(BX)
	MOVL 28(SI), DX
	MOVL DX, multiCall_rgp+28(BX)
	MOVL 32(SI), DX
	MOVL DX, multiCall_rgp+32(BX)
	MOVL 36(SI), DX
	MOVL DX, multiCall_rgp+36(BX)
	MOVL 40(SI), DX
	MOVL DX, multiCall_rgp+40(BX)
	MOVL 44(SI), DX
	MOVL DX, multiCall_rgp+44(BX)
	MOVL 48(SI), DX
	MOVL DX, multiCall_rgp+48(BX)
	MOVL 52(SI), DX
	MOVL DX, multiCall_rgp+52(BX)
	MOVL 56(SI), DX
	MOVL DX, multiCall_rgp+56(BX)
	MOVL 60(SI), DX
	MOVL DX, multiCall_rgp+60(BX)
	MOVL 64(SI), DX
	MOVL DX, multiCall_rgp+64(BX)
	MOVL 68(SI), DX
	MOVL DX, multiCall_rgp+68(BX)
	MOVL 156(SP), BP
	MOVL 152(SP), DI
	MOVL 148(SP), SI
	MOVL 144(SP), BX
	RET
