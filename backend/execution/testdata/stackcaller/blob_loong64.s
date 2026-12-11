#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	ADDV	$-32, R3
	MOVV	R1, 0(R3)
	MOVV	R23, 8(R3)
	MOVV	R24, 16(R3)
	MOVV	R4, R23
	MOVV	R3, R24
	MOVV	stackCall_nstack(R23), R12
	SLLV	$3, R12, R13
	ADDV	$15, R13
	MOVV	$-16, R14
	AND	R14, R13
	SUBVU	R13, R3
	BEQ	R12, R0, load
	ADDV	$stackCall_stack, R23, R15
	MOVV	R3, R17
loop:
	MOVV	0(R15), R16
	MOVV	R16, 0(R17)
	ADDV	$8, R15
	ADDV	$8, R17
	ADDV	$-1, R12
	BNE	R12, R0, loop
load:
	MOVD	(stackCall_floats+0)(R23), F0
	MOVD	(stackCall_floats+8)(R23), F1
	MOVD	(stackCall_floats+16)(R23), F2
	MOVD	(stackCall_floats+24)(R23), F3
	MOVD	(stackCall_floats+32)(R23), F4
	MOVD	(stackCall_floats+40)(R23), F5
	MOVD	(stackCall_floats+48)(R23), F6
	MOVD	(stackCall_floats+56)(R23), F7
	MOVV	(stackCall_ints+0)(R23), R4
	MOVV	(stackCall_ints+8)(R23), R5
	MOVV	(stackCall_ints+16)(R23), R6
	MOVV	(stackCall_ints+24)(R23), R7
	MOVV	(stackCall_ints+32)(R23), R8
	MOVV	(stackCall_ints+40)(R23), R9
	MOVV	(stackCall_ints+48)(R23), R10
	MOVV	(stackCall_ints+56)(R23), R11
	MOVV	stackCall_target(R23), R20
	JAL	(R20)
	MOVV	R4, (stackCall_ret+0)(R23)
	MOVV	R5, (stackCall_ret+8)(R23)
	MOVD	F0, stackCall_fret(R23)
	MOVV	R24, R3
	MOVV	0(R3), R1
	MOVV	8(R3), R23
	MOVV	16(R3), R24
	ADDV	$32, R3
	RET
