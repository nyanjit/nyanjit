//go:build linux || darwin

#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is a C ABI function that runtime.cgocall
// (foreign_call_cgo.go) or, on darwin without a cgo runtime,
// syscall.syscall (foreign_darwin.go) runs on the system stack. R19 holds
// the frame and R20 the goroutine stack's top before the call; both are
// callee-saved in AAPCS64 and Apple's arm64 convention, so the thunk saves
// them for its caller. It opens no frame record: R29 keeps addressing its
// caller's. Without callbacks into Go (the libSystem path has none) the
// stack-top adjustment is zero.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$48, RSP
	MOVD	R30, 0(RSP)
	MOVD	R19, 8(RSP)
	MOVD	R20, 16(RSP)
	MOVD	R0, R19
	BL	_cgo_topofstack(SB)
	MOVD	R0, R20
	FMOVD	(foreignFrame_args+0)(R19), F0
	FMOVD	(foreignFrame_args+8)(R19), F1
	FMOVD	(foreignFrame_args+16)(R19), F2
	FMOVD	(foreignFrame_args+24)(R19), F3
	FMOVD	(foreignFrame_args+32)(R19), F4
	FMOVD	(foreignFrame_args+40)(R19), F5
	FMOVD	(foreignFrame_args+48)(R19), F6
	FMOVD	(foreignFrame_args+56)(R19), F7
	LDP	(foreignFrame_args+0)(R19), (R0, R1)
	LDP	(foreignFrame_args+16)(R19), (R2, R3)
	LDP	(foreignFrame_args+32)(R19), (R4, R5)
	LDP	(foreignFrame_args+48)(R19), (R6, R7)
	MOVD	foreignFrame_target(R19), R9
	BL	(R9)
	MOVD	R0, 24(RSP)
	MOVD	R1, 32(RSP)
	BL	_cgo_topofstack(SB)
	SUB	R20, R0, R0
	ADD	R0, R19, R19
	MOVD	24(RSP), R0
	MOVD	32(RSP), R1
	MOVD	R0, foreignFrame_lo(R19)
	MOVD	R1, foreignFrame_hi(R19)
	MOVD	16(RSP), R20
	MOVD	8(RSP), R19
	MOVD	0(RSP), R30
	ADD	$48, RSP
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $8
DATA ·foreignThunkABI0(SB)/8, $foreignThunk<>(SB)
