//go:build linux || darwin

#include "textflag.h"
#include "funcdata.h"

// Register file slots, 8 bytes each:
//	0..8 X19..X27  9 X29  10..17 D8..D15  18/19 SP  20/21 g (X28)
// The frame makes the assembler save and restore LR and the caller's X29.
// Go keeps that X29 just below SP, where an AAPCS64 callee may build its own
// frame, so the call runs 16 bytes lower. The gap's first word repeats the
// saved LR, where Go's unwinder looks for this frame's return address.
TEXT ·Call(SB),NOSPLIT,$16-32
	NO_LOCAL_POINTERS
	MOVD regs+16(FP), R10
	MOVD RSP, R11
	MOVD R11, 144(R10)
	MOVD g, 160(R10)
	MOVD entry+0(FP), R9
	MOVD arg+8(FP), R0
	FMOVD 80(R10), F8
	FMOVD 88(R10), F9
	FMOVD 96(R10), F10
	FMOVD 104(R10), F11
	FMOVD 112(R10), F12
	FMOVD 120(R10), F13
	FMOVD 128(R10), F14
	FMOVD 136(R10), F15
	MOVD 0(R10), R19
	MOVD 8(R10), R20
	MOVD 16(R10), R21
	MOVD 24(R10), R22
	MOVD 32(R10), R23
	MOVD 40(R10), R24
	MOVD 48(R10), R25
	MOVD 56(R10), R26
	MOVD 64(R10), R27
	MOVD 72(R10), R29
	SUB $16, RSP
	MOVD R30, 0(RSP)
	CALL (R9)
	ADD $16, RSP
	MOVD regs+16(FP), R10
	MOVD R19, 0(R10)
	MOVD R20, 8(R10)
	MOVD R21, 16(R10)
	MOVD R22, 24(R10)
	MOVD R23, 32(R10)
	MOVD R24, 40(R10)
	MOVD R25, 48(R10)
	MOVD R26, 56(R10)
	MOVD R27, 64(R10)
	MOVD R29, 72(R10)
	FMOVD F8, 80(R10)
	FMOVD F9, 88(R10)
	FMOVD F10, 96(R10)
	FMOVD F11, 104(R10)
	FMOVD F12, 112(R10)
	FMOVD F13, 120(R10)
	FMOVD F14, 128(R10)
	FMOVD F15, 136(R10)
	MOVD RSP, R11
	MOVD R11, 152(R10)
	MOVD g, 168(R10)
	MOVD 160(R10), g
	MOVD R0, ret+24(FP)
	RET

TEXT ·ClobberFP(SB),NOSPLIT,$0-16
	FMOVD arg+0(FP), F8
	FMOVD arg+0(FP), F9
	FMOVD arg+0(FP), F10
	FMOVD arg+0(FP), F11
	FMOVD arg+0(FP), F12
	FMOVD arg+0(FP), F13
	FMOVD arg+0(FP), F14
	FMOVD arg+0(FP), F15
	MOVD arg+0(FP), R0
	ADD $1, R0
	MOVD R0, ret+8(FP)
	RET
