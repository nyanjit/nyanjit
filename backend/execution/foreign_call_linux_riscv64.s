#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is a C ABI function that runtime.cgocall runs on the
// system stack (foreign_call_linux.go). asmcgocall may enter it with SP only
// 8-byte aligned, so it opens an aligned frame and keeps the incoming SP
// there. X8 (s0) holds the frame and X9 (s1) the goroutine stack's top
// before the call; both are callee-saved.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	MOV	SP, X5
	SUB	$48, SP
	AND	$-16, SP
	MOV	RA, 0(SP)
	MOV	X5, 8(SP)
	MOV	X8, 16(SP)
	MOV	X9, 24(SP)
	MOV	X10, X8
	CALL	_cgo_topofstack(SB)
	MOV	X10, X9
	MOVD	(foreignFrame_args+0)(X8), F10
	MOVD	(foreignFrame_args+8)(X8), F11
	MOVD	(foreignFrame_args+16)(X8), F12
	MOVD	(foreignFrame_args+24)(X8), F13
	MOVD	(foreignFrame_args+32)(X8), F14
	MOVD	(foreignFrame_args+40)(X8), F15
	MOVD	(foreignFrame_args+48)(X8), F16
	MOVD	(foreignFrame_args+56)(X8), F17
	MOV	(foreignFrame_args+0)(X8), X10
	MOV	(foreignFrame_args+8)(X8), X11
	MOV	(foreignFrame_args+16)(X8), X12
	MOV	(foreignFrame_args+24)(X8), X13
	MOV	(foreignFrame_args+32)(X8), X14
	MOV	(foreignFrame_args+40)(X8), X15
	MOV	(foreignFrame_args+48)(X8), X16
	MOV	(foreignFrame_args+56)(X8), X17
	MOV	foreignFrame_target(X8), X5
	JALR	RA, (X5)
	MOV	X10, 32(SP)
	MOV	X11, 40(SP)
	CALL	_cgo_topofstack(SB)
	SUB	X9, X10, X10
	ADD	X10, X8, X8
	MOV	32(SP), X10
	MOV	40(SP), X11
	MOV	X10, foreignFrame_lo(X8)
	MOV	X11, foreignFrame_hi(X8)
	MOV	16(SP), X8
	MOV	24(SP), X9
	MOV	0(SP), RA
	MOV	8(SP), X5
	MOV	X5, SP
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $8
DATA ·foreignThunkABI0(SB)/8, $foreignThunk<>(SB)
