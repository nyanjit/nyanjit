#include "textflag.h"
#include "go_asm.h"
TEXT ·stackCaller(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVDU	R1, -64(R1)
	MOVD	R14, 32(R1)
	MOVD	R15, 40(R1)
	MOVD	R16, 48(R1)
	MOVD	R3, R14
	MOVD	R1, R15
	MOVD	stackCall_nstack(R14), R16
	SLD	$3, R16, R7
	ADD	$111, R7
	SRD	$4, R7
	SLD	$4, R7
	SUB	R7, R1, R8
	MOVD	R1, 0(R8)
	MOVD	R8, R1
	MOVD	R2, 24(R1)
	CMP	R16, $0
	BEQ	load
	ADD	$stackCall_stack, R14, R9
	ADD	$96, R1, R10
loop:
	MOVD	0(R9), R11
	MOVD	R11, 0(R10)
	ADD	$8, R9
	ADD	$8, R10
	SUB	$1, R16
	CMP	R16, $0
	BNE	loop
load:
	FMOVD	(stackCall_floats+0)(R14), F1
	FMOVD	(stackCall_floats+8)(R14), F2
	FMOVD	(stackCall_floats+16)(R14), F3
	FMOVD	(stackCall_floats+24)(R14), F4
	FMOVD	(stackCall_floats+32)(R14), F5
	FMOVD	(stackCall_floats+40)(R14), F6
	FMOVD	(stackCall_floats+48)(R14), F7
	FMOVD	(stackCall_floats+56)(R14), F8
	FMOVD	(stackCall_floats+64)(R14), F9
	FMOVD	(stackCall_floats+72)(R14), F10
	FMOVD	(stackCall_floats+80)(R14), F11
	FMOVD	(stackCall_floats+88)(R14), F12
	FMOVD	(stackCall_floats+96)(R14), F13
	MOVD	(stackCall_ints+0)(R14), R3
	MOVD	(stackCall_ints+8)(R14), R4
	MOVD	(stackCall_ints+16)(R14), R5
	MOVD	(stackCall_ints+24)(R14), R6
	MOVD	(stackCall_ints+32)(R14), R7
	MOVD	(stackCall_ints+40)(R14), R8
	MOVD	(stackCall_ints+48)(R14), R9
	MOVD	(stackCall_ints+56)(R14), R10
	MOVD	stackCall_target(R14), R12
	MOVD	R12, CTR
	BL	(CTR)
	MOVD	24(R1), R2
	XOR	R0, R0
	MOVD	R3, (stackCall_ret+0)(R14)
	MOVD	R4, (stackCall_ret+8)(R14)
	FMOVD	F1, stackCall_fret(R14)
	MOVD	R15, R1
	MOVD	32(R1), R14
	MOVD	40(R1), R15
	MOVD	48(R1), R16
	ADD	$64, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	XOR	R0, R0
	RET
