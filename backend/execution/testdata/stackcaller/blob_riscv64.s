#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	ADD	$-32, X2
	MOV	RA, 0(X2)
	MOV	X8, 8(X2)
	MOV	X9, 16(X2)
	MOV	X10, X8
	MOV	X2, X9
	MOV	stackCall_nstack(X8), X5
	SLL	$3, X5, X6
	ADD	$15, X6
	AND	$-16, X6
	SUB	X6, X2
	BEQZ	X5, load
	ADD	$stackCall_stack, X8, X7
	MOV	X2, X30
loop:
	MOV	0(X7), X29
	MOV	X29, 0(X30)
	ADD	$8, X7
	ADD	$8, X30
	ADD	$-1, X5
	BNEZ	X5, loop
load:
	MOVD	(stackCall_floats+0)(X8), F10
	MOVD	(stackCall_floats+8)(X8), F11
	MOVD	(stackCall_floats+16)(X8), F12
	MOVD	(stackCall_floats+24)(X8), F13
	MOVD	(stackCall_floats+32)(X8), F14
	MOVD	(stackCall_floats+40)(X8), F15
	MOVD	(stackCall_floats+48)(X8), F16
	MOVD	(stackCall_floats+56)(X8), F17
	MOV	(stackCall_ints+0)(X8), X10
	MOV	(stackCall_ints+8)(X8), X11
	MOV	(stackCall_ints+16)(X8), X12
	MOV	(stackCall_ints+24)(X8), X13
	MOV	(stackCall_ints+32)(X8), X14
	MOV	(stackCall_ints+40)(X8), X15
	MOV	(stackCall_ints+48)(X8), X16
	MOV	(stackCall_ints+56)(X8), X17
	MOV	stackCall_target(X8), X5
	JALR	RA, (X5)
	MOV	X10, (stackCall_ret+0)(X8)
	MOV	X11, (stackCall_ret+8)(X8)
	MOVD	F10, stackCall_fret(X8)
	MOV	X9, X2
	MOV	0(X2), RA
	MOV	8(X2), X8
	MOV	16(X2), X9
	ADD	$32, X2
	RET
