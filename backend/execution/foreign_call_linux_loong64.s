#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is a C ABI function that runtime.cgocall runs on the
// system stack (foreign_call_linux.go). asmcgocall may enter it with SP only
// 8-byte aligned, so it opens an aligned frame and keeps the incoming SP
// there. R23 (s0) holds the frame and R24 (s1) the goroutine stack's top
// before the call; both are callee-saved.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R3, R12
	ADDV	$-48, R3
	MOVV	$-16, R13
	AND	R13, R3
	MOVV	R1, 0(R3)
	MOVV	R12, 8(R3)
	MOVV	R23, 16(R3)
	MOVV	R24, 24(R3)
	MOVV	R4, R23
	JAL	_cgo_topofstack(SB)
	MOVV	R4, R24
	MOVD	(foreignFrame_args+0)(R23), F0
	MOVD	(foreignFrame_args+8)(R23), F1
	MOVD	(foreignFrame_args+16)(R23), F2
	MOVD	(foreignFrame_args+24)(R23), F3
	MOVD	(foreignFrame_args+32)(R23), F4
	MOVD	(foreignFrame_args+40)(R23), F5
	MOVD	(foreignFrame_args+48)(R23), F6
	MOVD	(foreignFrame_args+56)(R23), F7
	MOVV	(foreignFrame_args+0)(R23), R4
	MOVV	(foreignFrame_args+8)(R23), R5
	MOVV	(foreignFrame_args+16)(R23), R6
	MOVV	(foreignFrame_args+24)(R23), R7
	MOVV	(foreignFrame_args+32)(R23), R8
	MOVV	(foreignFrame_args+40)(R23), R9
	MOVV	(foreignFrame_args+48)(R23), R10
	MOVV	(foreignFrame_args+56)(R23), R11
	MOVV	foreignFrame_target(R23), R12
	JAL	(R12)
	MOVV	R4, 32(R3)
	MOVV	R5, 40(R3)
	JAL	_cgo_topofstack(SB)
	SUBVU	R24, R4, R4
	ADDV	R4, R23, R23
	MOVV	32(R3), R4
	MOVV	40(R3), R5
	MOVV	R4, foreignFrame_lo(R23)
	MOVV	R5, foreignFrame_hi(R23)
	MOVV	16(R3), R23
	MOVV	24(R3), R24
	MOVV	0(R3), R1
	MOVV	8(R3), R12
	MOVV	R12, R3
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $8
DATA ·foreignThunkABI0(SB)/8, $foreignThunk<>(SB)
