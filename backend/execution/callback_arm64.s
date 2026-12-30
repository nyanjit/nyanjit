//go:build linux || (darwin && (cgo || !nyanjit_no_fakecgo))

#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_arm64.go)
// lands, called as a C function with the callback index in R9. It saves the
// C callee-saved registers (R19-R30, D8-D15), spills the argument registers
// into a callbackFrame, enters the runtime with cgocallback(dispatch, frame,
// 0) and returns the frame's result in R0 and D0.
//
// Frame: 8..31 cgocallback's arguments, 32 R19-R28, 112 D8-D15, 176 R29 and
// R30, 192 the callbackFrame.
#define CB 192
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$FRAME, RSP
	STP	(R19, R20), 32(RSP)
	STP	(R21, R22), 48(RSP)
	STP	(R23, R24), 64(RSP)
	STP	(R25, R26), 80(RSP)
	STP	(R27, g), 96(RSP)
	FSTPD	(F8, F9), 112(RSP)
	FSTPD	(F10, F11), 128(RSP)
	FSTPD	(F12, F13), 144(RSP)
	FSTPD	(F14, F15), 160(RSP)
	STP	(R29, R30), 176(RSP)
	ADD	$CB, RSP, R10
	MOVD	R9, callbackFrame_index(R10)
	ADD	$FRAME, RSP, R11
	MOVD	R11, callbackFrame_stack(R10)
	STP	(R0, R1), (callbackFrame_ints+0)(R10)
	STP	(R2, R3), (callbackFrame_ints+16)(R10)
	STP	(R4, R5), (callbackFrame_ints+32)(R10)
	STP	(R6, R7), (callbackFrame_ints+48)(R10)
	FSTPD	(F0, F1), (callbackFrame_floats+0)(R10)
	FSTPD	(F2, F3), (callbackFrame_floats+16)(R10)
	FSTPD	(F4, F5), (callbackFrame_floats+32)(R10)
	FSTPD	(F6, F7), (callbackFrame_floats+48)(R10)
	BL	runtime·load_g(SB)
	MOVD	·callbackDispatchFV(SB), R0
	MOVD	(R0), R0
	ADD	$CB, RSP, R1
	MOVD	R0, 8(RSP)
	MOVD	R1, 16(RSP)
	MOVD	ZR, 24(RSP)
	BL	runtime·cgocallback(SB)
	ADD	$CB, RSP, R10
	MOVD	callbackFrame_result(R10), R0
	FMOVD	callbackFrame_fresult(R10), F0
	LDP	32(RSP), (R19, R20)
	LDP	48(RSP), (R21, R22)
	LDP	64(RSP), (R23, R24)
	LDP	80(RSP), (R25, R26)
	LDP	96(RSP), (R27, g)
	FLDPD	112(RSP), (F8, F9)
	FLDPD	128(RSP), (F10, F11)
	FLDPD	144(RSP), (F12, F13)
	FLDPD	160(RSP), (F14, F15)
	LDP	176(RSP), (R29, R30)
	ADD	$FRAME, RSP
	RET

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $8
DATA ·callbackEntryABI0(SB)/8, $callbackEntry<>(SB)
