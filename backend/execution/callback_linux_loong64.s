#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_linux_loong64.go)
// lands, called as a C function with the callback index in R12. It saves
// the C callee-saved registers (R1, R22-R31, F24-F31), spills the argument
// registers into a callbackFrame, loads g, enters the runtime with
// cgocallback(dispatch, frame, 0) and returns the frame's result in R4 and
// F0.
//
// Frame: 8..31 cgocallback's arguments, 32 the saved R22-R31, 112 the saved
// F24-F31, 176 R1, 184 the callbackFrame.
#define CB 184
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	ADDV	$-FRAME, R3
	MOVV	g, 32(R3)
	MOVV	R23, 40(R3)
	MOVV	R24, 48(R3)
	MOVV	R25, 56(R3)
	MOVV	R26, 64(R3)
	MOVV	R27, 72(R3)
	MOVV	R28, 80(R3)
	MOVV	R29, 88(R3)
	MOVV	R30, 96(R3)
	MOVV	R31, 104(R3)
	MOVD	F24, 112(R3)
	MOVD	F25, 120(R3)
	MOVD	F26, 128(R3)
	MOVD	F27, 136(R3)
	MOVD	F28, 144(R3)
	MOVD	F29, 152(R3)
	MOVD	F30, 160(R3)
	MOVD	F31, 168(R3)
	MOVV	R1, 176(R3)
	MOVV	R12, (CB+callbackFrame_index)(R3)
	ADDV	$FRAME, R3, R13
	MOVV	R13, (CB+callbackFrame_stack)(R3)
	MOVV	R4, (CB+callbackFrame_ints+0)(R3)
	MOVV	R5, (CB+callbackFrame_ints+8)(R3)
	MOVV	R6, (CB+callbackFrame_ints+16)(R3)
	MOVV	R7, (CB+callbackFrame_ints+24)(R3)
	MOVV	R8, (CB+callbackFrame_ints+32)(R3)
	MOVV	R9, (CB+callbackFrame_ints+40)(R3)
	MOVV	R10, (CB+callbackFrame_ints+48)(R3)
	MOVV	R11, (CB+callbackFrame_ints+56)(R3)
	MOVD	F0, (CB+callbackFrame_floats+0)(R3)
	MOVD	F1, (CB+callbackFrame_floats+8)(R3)
	MOVD	F2, (CB+callbackFrame_floats+16)(R3)
	MOVD	F3, (CB+callbackFrame_floats+24)(R3)
	MOVD	F4, (CB+callbackFrame_floats+32)(R3)
	MOVD	F5, (CB+callbackFrame_floats+40)(R3)
	MOVD	F6, (CB+callbackFrame_floats+48)(R3)
	MOVD	F7, (CB+callbackFrame_floats+56)(R3)
	JAL	runtime·load_g(SB)
	MOVV	·callbackDispatchFV(SB), R4
	MOVV	(R4), R4
	MOVV	R4, 8(R3)
	ADDV	$CB, R3, R5
	MOVV	R5, 16(R3)
	MOVV	R0, 24(R3)
	JAL	runtime·cgocallback(SB)
	MOVV	(CB+callbackFrame_result+0)(R3), R4
	MOVV	(CB+callbackFrame_result+8)(R3), R5
	MOVD	(CB+callbackFrame_fresult)(R3), F0
	MOVV	32(R3), g
	MOVV	40(R3), R23
	MOVV	48(R3), R24
	MOVV	56(R3), R25
	MOVV	64(R3), R26
	MOVV	72(R3), R27
	MOVV	80(R3), R28
	MOVV	88(R3), R29
	MOVV	96(R3), R30
	MOVV	104(R3), R31
	MOVD	112(R3), F24
	MOVD	120(R3), F25
	MOVD	128(R3), F26
	MOVD	136(R3), F27
	MOVD	144(R3), F28
	MOVD	152(R3), F29
	MOVD	160(R3), F30
	MOVD	168(R3), F31
	MOVV	176(R3), R1
	ADDV	$FRAME, R3
	RET

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $8
DATA ·callbackEntryABI0(SB)/8, $callbackEntry<>(SB)
