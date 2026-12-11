#include "textflag.h"
#include "go_asm.h"
TEXT ·regChecker(SB),NOSPLIT|NOFRAME,$0
	SUBL	$48, SP
	MOVL	52(SP), AX
	MOVL	BX, 16(SP)
	MOVL	SI, 20(SP)
	MOVL	DI, 24(SP)
	MOVL	BP, 28(SP)
	MOVL	AX, 32(SP)
	MOVL	(regCheck_sent+0)(AX), BX
	MOVL	(regCheck_sent+8)(AX), SI
	MOVL	(regCheck_sent+16)(AX), DI
	MOVL	(regCheck_sent+24)(AX), BP
	MOVL	(regCheck_hdr+8)(AX), CX
	MOVL	CX, 0(SP)
	MOVL	(regCheck_hdr+0)(AX), CX
	CALL	CX
	MOVL	32(SP), CX
	MOVL	AX, (regCheck_hdr+16)(CX)
	MOVL	BX, (regCheck_after+0)(CX)
	MOVL	SI, (regCheck_after+8)(CX)
	MOVL	DI, (regCheck_after+16)(CX)
	MOVL	BP, (regCheck_after+24)(CX)
	MOVL	16(SP), BX
	MOVL	20(SP), SI
	MOVL	24(SP), DI
	MOVL	28(SP), BP
	ADDL	$48, SP
	RET
