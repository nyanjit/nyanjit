#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	SUB	$32, RSP
	STP	(R29, R30), 0(RSP)
	STP	(R19, R20), 16(RSP)
	MOVD	RSP, R29
	MOVD	R0, R19
	MOVD	RSP, R20
	MOVD	stackCall_nstack(R19), R9
	LSL	$3, R9, R10
	ADD	$15, R10
	AND	$-16, R10
	SUB	R10, R20, R11
	MOVD	R11, RSP
	CBZ	R9, load
	ADD	$stackCall_stack, R19, R12
	MOVD	RSP, R13
loop:
	MOVD.P	8(R12), R14
	MOVD.P	R14, 8(R13)
	SUB	$1, R9
	CBNZ	R9, loop
load:
	FMOVD	(stackCall_floats+0)(R19), F0
	FMOVD	(stackCall_floats+8)(R19), F1
	FMOVD	(stackCall_floats+16)(R19), F2
	FMOVD	(stackCall_floats+24)(R19), F3
	FMOVD	(stackCall_floats+32)(R19), F4
	FMOVD	(stackCall_floats+40)(R19), F5
	FMOVD	(stackCall_floats+48)(R19), F6
	FMOVD	(stackCall_floats+56)(R19), F7
	MOVD	(stackCall_ints+0)(R19), R0
	MOVD	(stackCall_ints+8)(R19), R1
	MOVD	(stackCall_ints+16)(R19), R2
	MOVD	(stackCall_ints+24)(R19), R3
	MOVD	(stackCall_ints+32)(R19), R4
	MOVD	(stackCall_ints+40)(R19), R5
	MOVD	(stackCall_ints+48)(R19), R6
	MOVD	(stackCall_ints+56)(R19), R7
	MOVD	stackCall_target(R19), R9
	BL	(R9)
	MOVD	R0, (stackCall_ret+0)(R19)
	MOVD	R1, (stackCall_ret+8)(R19)
	FMOVD	F0, stackCall_fret(R19)
	MOVD	R20, RSP
	LDP	0(RSP), (R29, R30)
	LDP	16(RSP), (R19, R20)
	ADD	$32, RSP
	RET
