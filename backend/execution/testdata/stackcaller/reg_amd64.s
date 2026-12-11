#include "textflag.h"
#include "go_asm.h"
TEXT ·regChecker(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$72, SP
	MOVQ	BX, 0(SP)
	MOVQ	BP, 8(SP)
	MOVQ	R12, 16(SP)
	MOVQ	R13, 24(SP)
	MOVQ	R14, 32(SP)
	MOVQ	R15, 40(SP)
	MOVQ	DI, 48(SP)
	MOVQ	DI, AX
	MOVQ	(regCheck_sent+0)(AX), BX
	MOVQ	(regCheck_sent+8)(AX), BP
	MOVQ	(regCheck_sent+16)(AX), R12
	MOVQ	(regCheck_sent+24)(AX), R13
	MOVQ	(regCheck_sent+32)(AX), R14
	MOVQ	(regCheck_sent+40)(AX), R15
	MOVQ	(regCheck_hdr+8)(AX), DI
	MOVQ	(regCheck_hdr+0)(AX), R11
	XORL	AX, AX
	CALL	R11
	MOVQ	48(SP), CX
	MOVQ	AX, (regCheck_hdr+16)(CX)
	MOVQ	BX, (regCheck_after+0)(CX)
	MOVQ	BP, (regCheck_after+8)(CX)
	MOVQ	R12, (regCheck_after+16)(CX)
	MOVQ	R13, (regCheck_after+24)(CX)
	MOVQ	R14, (regCheck_after+32)(CX)
	MOVQ	R15, (regCheck_after+40)(CX)
	MOVQ	0(SP), BX
	MOVQ	8(SP), BP
	MOVQ	16(SP), R12
	MOVQ	24(SP), R13
	MOVQ	32(SP), R14
	MOVQ	40(SP), R15
	ADDQ	$72, SP
	RET
