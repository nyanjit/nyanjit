#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_linux_ppc64le.go)
// lands, called as an ELFv2 function with the callback index in R11. It
// saves what C expects a callee to preserve (R14-R31, F14-F31, V20-V31, CR
// and LR; Go does not preserve all of them, V20 among them), spills the
// argument registers into a callbackFrame, loads g, enters the runtime with
// cgocallback(dispatch, frame, 0) and returns the frame's result in R3 and
// F1. The TOC (R2) is saved at 24(R1) for the linker's call-site restores;
// C restores its own after the call.
//
// Frame: 0..31 linkage (CR and LR go to the caller's frame), 32..55
// cgocallback's arguments, 64 R14-R31, 208 F14-F31, 352 V20-V31, 544 the
// callbackFrame. The frame is opened without adjusting R1 in an instruction
// the assembler tracks, so the linker's nosplit analysis does not charge it
// to a goroutine stack: this code always runs on a C stack (a system stack or
// a thread C created), never a goroutine's.
#define CB 544
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVW	CR, R0
	MOVD	R0, 8(R1)
	ADD	$-FRAME, R1, R12
	MOVD	R1, 0(R12)
	MOVD	R12, R1
	MOVD	R2, 24(R1)
	MOVD	R14, 64(R1)
	MOVD	R15, 72(R1)
	MOVD	R16, 80(R1)
	MOVD	R17, 88(R1)
	MOVD	R18, 96(R1)
	MOVD	R19, 104(R1)
	MOVD	R20, 112(R1)
	MOVD	R21, 120(R1)
	MOVD	R22, 128(R1)
	MOVD	R23, 136(R1)
	MOVD	R24, 144(R1)
	MOVD	R25, 152(R1)
	MOVD	R26, 160(R1)
	MOVD	R27, 168(R1)
	MOVD	R28, 176(R1)
	MOVD	R29, 184(R1)
	MOVD	g, 192(R1)
	MOVD	R31, 200(R1)
	FMOVD	F14, 208(R1)
	FMOVD	F15, 216(R1)
	FMOVD	F16, 224(R1)
	FMOVD	F17, 232(R1)
	FMOVD	F18, 240(R1)
	FMOVD	F19, 248(R1)
	FMOVD	F20, 256(R1)
	FMOVD	F21, 264(R1)
	FMOVD	F22, 272(R1)
	FMOVD	F23, 280(R1)
	FMOVD	F24, 288(R1)
	FMOVD	F25, 296(R1)
	FMOVD	F26, 304(R1)
	FMOVD	F27, 312(R1)
	FMOVD	F28, 320(R1)
	FMOVD	F29, 328(R1)
	FMOVD	F30, 336(R1)
	FMOVD	F31, 344(R1)
	MOVD	$352, R0
	STVX	V20, (R0)(R1)
	MOVD	$368, R0
	STVX	V21, (R0)(R1)
	MOVD	$384, R0
	STVX	V22, (R0)(R1)
	MOVD	$400, R0
	STVX	V23, (R0)(R1)
	MOVD	$416, R0
	STVX	V24, (R0)(R1)
	MOVD	$432, R0
	STVX	V25, (R0)(R1)
	MOVD	$448, R0
	STVX	V26, (R0)(R1)
	MOVD	$464, R0
	STVX	V27, (R0)(R1)
	MOVD	$480, R0
	STVX	V28, (R0)(R1)
	MOVD	$496, R0
	STVX	V29, (R0)(R1)
	MOVD	$512, R0
	STVX	V30, (R0)(R1)
	MOVD	$528, R0
	STVX	V31, (R0)(R1)
	MOVD	R11, (CB+callbackFrame_index)(R1)
	MOVD	R3, (CB+callbackFrame_ints+0)(R1)
	MOVD	R4, (CB+callbackFrame_ints+8)(R1)
	MOVD	R5, (CB+callbackFrame_ints+16)(R1)
	MOVD	R6, (CB+callbackFrame_ints+24)(R1)
	MOVD	R7, (CB+callbackFrame_ints+32)(R1)
	MOVD	R8, (CB+callbackFrame_ints+40)(R1)
	MOVD	R9, (CB+callbackFrame_ints+48)(R1)
	MOVD	R10, (CB+callbackFrame_ints+56)(R1)
	FMOVD	F1, (CB+callbackFrame_floats+0)(R1)
	FMOVD	F2, (CB+callbackFrame_floats+8)(R1)
	FMOVD	F3, (CB+callbackFrame_floats+16)(R1)
	FMOVD	F4, (CB+callbackFrame_floats+24)(R1)
	FMOVD	F5, (CB+callbackFrame_floats+32)(R1)
	FMOVD	F6, (CB+callbackFrame_floats+40)(R1)
	FMOVD	F7, (CB+callbackFrame_floats+48)(R1)
	FMOVD	F8, (CB+callbackFrame_floats+56)(R1)
	FMOVD	F9, (CB+callbackFrame_floats+64)(R1)
	FMOVD	F10, (CB+callbackFrame_floats+72)(R1)
	FMOVD	F11, (CB+callbackFrame_floats+80)(R1)
	FMOVD	F12, (CB+callbackFrame_floats+88)(R1)
	FMOVD	F13, (CB+callbackFrame_floats+96)(R1)
	ADD	$(FRAME+96), R1, R3
	MOVD	R3, (CB+callbackFrame_stack)(R1)
	MOVD	$0, R0
	BL	runtime·load_g(SB)
	MOVD	·callbackDispatchFV(SB), R3
	MOVD	(R3), R3
	MOVD	R3, 32(R1)
	ADD	$CB, R1, R4
	MOVD	R4, 40(R1)
	MOVD	$0, R5
	MOVD	R5, 48(R1)
	BL	runtime·cgocallback(SB)
	MOVD	24(R1), R2
	MOVD	(CB+callbackFrame_result+0)(R1), R3
	MOVD	(CB+callbackFrame_result+8)(R1), R4
	FMOVD	(CB+callbackFrame_fresult)(R1), F1
	MOVD	64(R1), R14
	MOVD	72(R1), R15
	MOVD	80(R1), R16
	MOVD	88(R1), R17
	MOVD	96(R1), R18
	MOVD	104(R1), R19
	MOVD	112(R1), R20
	MOVD	120(R1), R21
	MOVD	128(R1), R22
	MOVD	136(R1), R23
	MOVD	144(R1), R24
	MOVD	152(R1), R25
	MOVD	160(R1), R26
	MOVD	168(R1), R27
	MOVD	176(R1), R28
	MOVD	184(R1), R29
	MOVD	192(R1), g
	MOVD	200(R1), R31
	FMOVD	208(R1), F14
	FMOVD	216(R1), F15
	FMOVD	224(R1), F16
	FMOVD	232(R1), F17
	FMOVD	240(R1), F18
	FMOVD	248(R1), F19
	FMOVD	256(R1), F20
	FMOVD	264(R1), F21
	FMOVD	272(R1), F22
	FMOVD	280(R1), F23
	FMOVD	288(R1), F24
	FMOVD	296(R1), F25
	FMOVD	304(R1), F26
	FMOVD	312(R1), F27
	FMOVD	320(R1), F28
	FMOVD	328(R1), F29
	FMOVD	336(R1), F30
	FMOVD	344(R1), F31
	MOVD	$352, R0
	LVX	(R0)(R1), V20
	MOVD	$368, R0
	LVX	(R0)(R1), V21
	MOVD	$384, R0
	LVX	(R0)(R1), V22
	MOVD	$400, R0
	LVX	(R0)(R1), V23
	MOVD	$416, R0
	LVX	(R0)(R1), V24
	MOVD	$432, R0
	LVX	(R0)(R1), V25
	MOVD	$448, R0
	LVX	(R0)(R1), V26
	MOVD	$464, R0
	LVX	(R0)(R1), V27
	MOVD	$480, R0
	LVX	(R0)(R1), V28
	MOVD	$496, R0
	LVX	(R0)(R1), V29
	MOVD	$512, R0
	LVX	(R0)(R1), V30
	MOVD	$528, R0
	LVX	(R0)(R1), V31
	ADD	$FRAME, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	MOVD	8(R1), R0
	MOVW	R0, CR
	MOVD	$0, R0
	RET

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $8
DATA ·callbackEntryABI0(SB)/8, $callbackEntry<>(SB)
