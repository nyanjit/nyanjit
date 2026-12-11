#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	PUSHQ	BP
	MOVQ	SP, BP
	PUSHQ	BX
	PUSHQ	R12
	MOVQ	DI, BX
	MOVQ	stackCall_nstack(BX), CX
	MOVQ	CX, AX
	SHLQ	$3, AX
	ADDQ	$15, AX
	ANDQ	$-16, AX
	SUBQ	AX, SP
	LEAQ	stackCall_stack(BX), SI
	MOVQ	SP, DI
	REP
	MOVSQ
	MOVQ	(stackCall_floats+0)(BX), X0
	MOVQ	(stackCall_floats+8)(BX), X1
	MOVQ	(stackCall_floats+16)(BX), X2
	MOVQ	(stackCall_floats+24)(BX), X3
	MOVQ	(stackCall_floats+32)(BX), X4
	MOVQ	(stackCall_floats+40)(BX), X5
	MOVQ	(stackCall_floats+48)(BX), X6
	MOVQ	(stackCall_floats+56)(BX), X7
	MOVQ	(stackCall_ints+0)(BX), DI
	MOVQ	(stackCall_ints+8)(BX), SI
	MOVQ	(stackCall_ints+16)(BX), DX
	MOVQ	(stackCall_ints+24)(BX), CX
	MOVQ	(stackCall_ints+32)(BX), R8
	MOVQ	(stackCall_ints+40)(BX), R9
	MOVQ	stackCall_target(BX), R11
	XORL	AX, AX
	CALL	R11
	MOVQ	AX, (stackCall_ret+0)(BX)
	MOVQ	DX, (stackCall_ret+8)(BX)
	MOVQ	X0, stackCall_fret(BX)
	LEAQ	-16(BP), SP
	POPQ	R12
	POPQ	BX
	POPQ	BP
	RET
