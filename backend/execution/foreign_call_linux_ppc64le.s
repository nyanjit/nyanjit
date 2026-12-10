#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is an ELFv2 C function that runtime.cgocall runs on
// the system stack (foreign_call_linux.go) with the frame in R3. Its
// 128-byte frame has the linkage area, a parameter save area for variadic
// callees (32..95), callee-saved R14 (the frame) and R15 (the goroutine
// stack's top before the call) at 96 and 104, and the results at 112 and
// 120 while _cgo_topofstack runs. LR goes to the caller's save slot and the
// TOC to 24(R1). C may leave R0 nonzero; Go code expects zero.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVDU	R1, -128(R1)
	MOVD	R2, 24(R1)
	MOVD	R14, 96(R1)
	MOVD	R15, 104(R1)
	MOVD	R3, R14
	XOR	R0, R0
	BL	_cgo_topofstack(SB)
	MOVD	R3, R15
	FMOVD	(foreignFrame_args+0)(R14), F1
	FMOVD	(foreignFrame_args+8)(R14), F2
	FMOVD	(foreignFrame_args+16)(R14), F3
	FMOVD	(foreignFrame_args+24)(R14), F4
	FMOVD	(foreignFrame_args+32)(R14), F5
	FMOVD	(foreignFrame_args+40)(R14), F6
	FMOVD	(foreignFrame_args+48)(R14), F7
	FMOVD	(foreignFrame_args+56)(R14), F8
	MOVD	(foreignFrame_args+0)(R14), R3
	MOVD	(foreignFrame_args+8)(R14), R4
	MOVD	(foreignFrame_args+16)(R14), R5
	MOVD	(foreignFrame_args+24)(R14), R6
	MOVD	(foreignFrame_args+32)(R14), R7
	MOVD	(foreignFrame_args+40)(R14), R8
	MOVD	(foreignFrame_args+48)(R14), R9
	MOVD	(foreignFrame_args+56)(R14), R10
	MOVD	foreignFrame_target(R14), R12
	MOVD	R12, CTR
	BL	(CTR)
	MOVD	24(R1), R2
	XOR	R0, R0
	MOVD	R3, 112(R1)
	MOVD	R4, 120(R1)
	BL	_cgo_topofstack(SB)
	SUB	R15, R3, R3
	ADD	R3, R14, R14
	MOVD	112(R1), R3
	MOVD	120(R1), R4
	MOVD	R3, foreignFrame_lo(R14)
	MOVD	R4, foreignFrame_hi(R14)
	MOVD	96(R1), R14
	MOVD	104(R1), R15
	ADD	$128, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	XOR	R0, R0
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $8
DATA ·foreignThunkABI0(SB)/8, $foreignThunk<>(SB)
