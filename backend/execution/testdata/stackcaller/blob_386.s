#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	PUSHL	BP
	MOVL	SP, BP
	PUSHL	BX
	PUSHL	SI
	PUSHL	DI
	MOVL	8(BP), BX
	MOVL	stackCall_nstack(BX), CX
	MOVL	CX, AX
	SHLL	$2, AX
	ADDL	$15, AX
	ANDL	$-16, AX
	SUBL	AX, SP
	ANDL	$-16, SP
	LEAL	stackCall_stack(BX), SI
	MOVL	SP, DI
	REP
	MOVSL
	MOVL	stackCall_target(BX), AX
	CALL	AX
	MOVL	AX, (stackCall_ret+0)(BX)
	MOVL	DX, (stackCall_ret+4)(BX)
	MOVL	stackCall_mode(BX), CX
	CMPL	CX, $1
	JEQ	f32
	CMPL	CX, $2
	JEQ	f64
done:
	LEAL	-12(BP), SP
	POPL	DI
	POPL	SI
	POPL	BX
	POPL	BP
	RET
f32:
	FMOVFP	F0, stackCall_fret(BX)
	JMP	done
f64:
	FMOVDP	F0, stackCall_fret(BX)
	JMP	done
