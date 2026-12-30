#include "textflag.h"

// R19 is callee-saved under the C ABI and keeps the Go stack pointer across
// the call; R28 (g) is callee-saved too.
TEXT ·Enter(SB), 0, $8192-32
	MOVD	fn+0(FP), R16
	MOVD	x0+8(FP), R0
	MOVD	x1+16(FP), R1
	MOVD	RSP, R19
	ADD	$8176, R19, R20
	AND	$~15, R20
	MOVD	R20, RSP
	CALL	(R16)
	MOVD	R19, RSP
	MOVD	R0, ret+24(FP)
	RET
