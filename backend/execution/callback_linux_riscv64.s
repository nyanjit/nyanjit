#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_linux_riscv64.go)
// lands, called as a C function with the callback index in X5. It saves the
// C callee-saved registers (RA, X8, X9, X18-X27, F8, F9, F18-F27), spills
// the argument registers into a callbackFrame, loads g, enters the runtime
// with cgocallback(dispatch, frame, 0) and returns the frame's result in X10
// and F10.
//
// Frame: 8..31 cgocallback's arguments, 32 RA, 40 the saved X registers,
// 136 the saved F registers, 232 the callbackFrame. The frame is opened and
// closed through X6 rather than by adjusting SP, so the linker's nosplit
// analysis does not charge it to a goroutine stack: this code always runs on
// a C stack (a system stack or a thread C created), never a goroutine's.
#define CB 232
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	ADD	$-FRAME, X2, X6
	MOV	X2, X7
	MOV	X6, X2
	MOV	RA, 32(X2)
	MOV	X8, 40(X2)
	MOV	X9, 48(X2)
	MOV	X18, 56(X2)
	MOV	X19, 64(X2)
	MOV	X20, 72(X2)
	MOV	X21, 80(X2)
	MOV	X22, 88(X2)
	MOV	X23, 96(X2)
	MOV	X24, 104(X2)
	MOV	X25, 112(X2)
	MOV	X26, 120(X2)
	MOV	g, 128(X2)
	MOVD	F8, 136(X2)
	MOVD	F9, 144(X2)
	MOVD	F18, 152(X2)
	MOVD	F19, 160(X2)
	MOVD	F20, 168(X2)
	MOVD	F21, 176(X2)
	MOVD	F22, 184(X2)
	MOVD	F23, 192(X2)
	MOVD	F24, 200(X2)
	MOVD	F25, 208(X2)
	MOVD	F26, 216(X2)
	MOVD	F27, 224(X2)
	MOV	X5, (CB+callbackFrame_index)(X2)
	MOV	X7, (CB+callbackFrame_stack)(X2)
	MOV	X10, (CB+callbackFrame_ints+0)(X2)
	MOV	X11, (CB+callbackFrame_ints+8)(X2)
	MOV	X12, (CB+callbackFrame_ints+16)(X2)
	MOV	X13, (CB+callbackFrame_ints+24)(X2)
	MOV	X14, (CB+callbackFrame_ints+32)(X2)
	MOV	X15, (CB+callbackFrame_ints+40)(X2)
	MOV	X16, (CB+callbackFrame_ints+48)(X2)
	MOV	X17, (CB+callbackFrame_ints+56)(X2)
	MOVD	F10, (CB+callbackFrame_floats+0)(X2)
	MOVD	F11, (CB+callbackFrame_floats+8)(X2)
	MOVD	F12, (CB+callbackFrame_floats+16)(X2)
	MOVD	F13, (CB+callbackFrame_floats+24)(X2)
	MOVD	F14, (CB+callbackFrame_floats+32)(X2)
	MOVD	F15, (CB+callbackFrame_floats+40)(X2)
	MOVD	F16, (CB+callbackFrame_floats+48)(X2)
	MOVD	F17, (CB+callbackFrame_floats+56)(X2)
	CALL	runtime·load_g(SB)
	MOV	·callbackDispatchFV(SB), X10
	MOV	(X10), X10
	MOV	X10, 8(X2)
	ADD	$CB, X2, X11
	MOV	X11, 16(X2)
	MOV	ZERO, 24(X2)
	CALL	runtime·cgocallback(SB)
	MOV	(CB+callbackFrame_result+0)(X2), X10
	MOV	(CB+callbackFrame_result+8)(X2), X11
	MOVD	(CB+callbackFrame_fresult)(X2), F10
	MOV	40(X2), X8
	MOV	48(X2), X9
	MOV	56(X2), X18
	MOV	64(X2), X19
	MOV	72(X2), X20
	MOV	80(X2), X21
	MOV	88(X2), X22
	MOV	96(X2), X23
	MOV	104(X2), X24
	MOV	112(X2), X25
	MOV	120(X2), X26
	MOV	128(X2), g
	MOVD	136(X2), F8
	MOVD	144(X2), F9
	MOVD	152(X2), F18
	MOVD	160(X2), F19
	MOVD	168(X2), F20
	MOVD	176(X2), F21
	MOVD	184(X2), F22
	MOVD	192(X2), F23
	MOVD	200(X2), F24
	MOVD	208(X2), F25
	MOVD	216(X2), F26
	MOVD	224(X2), F27
	MOV	32(X2), RA
	ADD	$FRAME, X2, X6
	MOV	X6, X2
	RET

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $8
DATA ·callbackEntryABI0(SB)/8, $callbackEntry<>(SB)
