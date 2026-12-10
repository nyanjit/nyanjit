#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is a C ABI function that runtime.cgocall runs on the
// system stack (foreign_call_linux.go), entered with SP 8 mod 16. BX holds
// the frame and R12 the goroutine stack's top before the call; with R13
// they are callee-saved in the SysV ABI. Arguments 7 and 8 go on the stack.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	PUSHQ	BX
	PUSHQ	R12
	PUSHQ	R13
	SUBQ	$32, SP
	MOVQ	DI, BX
	CALL	_cgo_topofstack(SB)
	MOVQ	AX, R12
	MOVQ	(foreignFrame_args+0)(BX), X0
	MOVQ	(foreignFrame_args+8)(BX), X1
	MOVQ	(foreignFrame_args+16)(BX), X2
	MOVQ	(foreignFrame_args+24)(BX), X3
	MOVQ	(foreignFrame_args+32)(BX), X4
	MOVQ	(foreignFrame_args+40)(BX), X5
	MOVQ	(foreignFrame_args+48)(BX), X6
	MOVQ	(foreignFrame_args+56)(BX), X7
	MOVQ	(foreignFrame_args+0)(BX), DI
	MOVQ	(foreignFrame_args+8)(BX), SI
	MOVQ	(foreignFrame_args+16)(BX), DX
	MOVQ	(foreignFrame_args+24)(BX), CX
	MOVQ	(foreignFrame_args+32)(BX), R8
	MOVQ	(foreignFrame_args+40)(BX), R9
	MOVQ	(foreignFrame_args+48)(BX), R10
	MOVQ	R10, 0(SP)
	MOVQ	(foreignFrame_args+56)(BX), R10
	MOVQ	R10, 8(SP)
	MOVQ	foreignFrame_target(BX), R11
	XORL	AX, AX // a variadic callee receives no vector arguments
	CALL	R11
	MOVQ	AX, R13
	MOVQ	DX, 16(SP)
	CALL	_cgo_topofstack(SB)
	SUBQ	R12, AX
	ADDQ	AX, BX
	MOVQ	R13, foreignFrame_lo(BX)
	MOVQ	16(SP), DX
	MOVQ	DX, foreignFrame_hi(BX)
	ADDQ	$32, SP
	POPQ	R13
	POPQ	R12
	POPQ	BX
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $8
DATA ·foreignThunkABI0(SB)/8, $foreignThunk<>(SB)
