#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_linux_amd64.go)
// lands, called as a C function with the callback index in R11. It saves
// the C callee-saved registers (BX, BP, R12-R15), spills the argument
// registers into a callbackFrame, enters the runtime with
// cgocallback(dispatch, frame, 0) and returns the frame's result in AX and
// X0.
//
// Frame: 0..23 cgocallback's arguments, 24 BX, R12-R15 and BP, 72 the
// callbackFrame. BP is chained to the saved BP as in cgo's crosscall2.
#define CB 72
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$FRAME, SP
	MOVQ	BX, 24(SP)
	MOVQ	R12, 32(SP)
	MOVQ	R13, 40(SP)
	MOVQ	R14, 48(SP)
	MOVQ	R15, 56(SP)
	MOVQ	BP, 64(SP)
	LEAQ	64(SP), BP
	MOVQ	R11, (CB+callbackFrame_index)(SP)
	LEAQ	(FRAME+8)(SP), AX
	MOVQ	AX, (CB+callbackFrame_stack)(SP)
	MOVQ	DI, (CB+callbackFrame_ints+0)(SP)
	MOVQ	SI, (CB+callbackFrame_ints+8)(SP)
	MOVQ	DX, (CB+callbackFrame_ints+16)(SP)
	MOVQ	CX, (CB+callbackFrame_ints+24)(SP)
	MOVQ	R8, (CB+callbackFrame_ints+32)(SP)
	MOVQ	R9, (CB+callbackFrame_ints+40)(SP)
	MOVQ	X0, (CB+callbackFrame_floats+0)(SP)
	MOVQ	X1, (CB+callbackFrame_floats+8)(SP)
	MOVQ	X2, (CB+callbackFrame_floats+16)(SP)
	MOVQ	X3, (CB+callbackFrame_floats+24)(SP)
	MOVQ	X4, (CB+callbackFrame_floats+32)(SP)
	MOVQ	X5, (CB+callbackFrame_floats+40)(SP)
	MOVQ	X6, (CB+callbackFrame_floats+48)(SP)
	MOVQ	X7, (CB+callbackFrame_floats+56)(SP)
	MOVQ	·callbackDispatchFV(SB), AX
	MOVQ	(AX), AX
	MOVQ	AX, 0(SP)
	LEAQ	CB(SP), AX
	MOVQ	AX, 8(SP)
	MOVQ	$0, 16(SP)
	CALL	runtime·cgocallback(SB)
	MOVQ	(CB+callbackFrame_result+0)(SP), AX
	MOVQ	(CB+callbackFrame_result+8)(SP), DX
	MOVQ	(CB+callbackFrame_fresult)(SP), X0
	MOVQ	24(SP), BX
	MOVQ	32(SP), R12
	MOVQ	40(SP), R13
	MOVQ	48(SP), R14
	MOVQ	56(SP), R15
	MOVQ	64(SP), BP
	ADDQ	$FRAME, SP
	RET

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $8
DATA ·callbackEntryABI0(SB)/8, $callbackEntry<>(SB)
