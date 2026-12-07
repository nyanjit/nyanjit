#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// Go-managed code begins with a split prologue, whose slow path spills the
// register arguments to the caller's spill area at 8(SP) on entry, above the
// return address, as a Go caller reserves it. These trampolines reserve
// eight words there; the unmanaged ones keep no frame, so that their callees
// stay within the nosplit allowance (store_pointer.go).

// Go ABIInternal integer arguments are AX, BX, CX, DI, SI and R8.
TEXT ·callGoManaged(SB),NOSPLIT,$64-32
	NO_LOCAL_POINTERS
	MOVQ address+0(FP), R11
	MOVQ args+8(FP), DX
	MOVQ 0(DX), AX
	MOVQ 8(DX), BX
	MOVQ 16(DX), CX
	MOVQ 24(DX), DI
	MOVQ 32(DX), SI
	MOVQ 40(DX), R8
	MOVQ workspace+16(FP), R10
	CALL R11
	MOVQ AX, ret+24(FP)
	RET

// C ABI arguments, and a result pair: low in AX and high in DX.
TEXT ·callManaged(SB),NOSPLIT,$64-40
	NO_LOCAL_POINTERS
	MOVQ address+0(FP), AX
	MOVQ args+8(FP), R11
	MOVQ workspace+16(FP), R10
	MOVQ 0(R11), DI
	MOVQ 8(R11), SI
	MOVQ 16(R11), DX
	MOVQ 24(R11), CX
	MOVQ 32(R11), R8
	MOVQ 40(R11), R9
	CALL AX
	MOVQ AX, ret+24(FP)
	MOVQ DX, ret1+32(FP)
	RET

TEXT ·callGoFloatManaged(SB),NOSPLIT,$64-16
	NO_LOCAL_POINTERS
	MOVQ block+0(FP), DX
	MOVQ workspace+8(FP), R10
	MOVSD floatCall_fp+0(DX), X0
	MOVSD floatCall_fp+8(DX), X1
	MOVSD floatCall_fp+16(DX), X2
	MOVSD floatCall_fp+24(DX), X3
	MOVSD floatCall_fp+32(DX), X4
	MOVSD floatCall_fp+40(DX), X5
	MOVSD floatCall_fp+48(DX), X6
	MOVSD floatCall_fp+56(DX), X7
	MOVQ floatCall_target(DX), R11
	MOVQ floatCall_gp+0(DX), AX
	MOVQ floatCall_gp+8(DX), BX
	MOVQ floatCall_gp+16(DX), CX
	MOVQ floatCall_gp+24(DX), DI
	MOVQ floatCall_gp+32(DX), SI
	MOVQ floatCall_gp+40(DX), R8
	CALL R11
	MOVQ block+0(FP), R11
	MOVQ AX, floatCall_lo(R11)
	MOVQ DX, floatCall_hi(R11)
	MOVSD X0, floatCall_fpResult(R11)
	RET

TEXT ·callFloatManaged(SB),NOSPLIT,$64-16
	NO_LOCAL_POINTERS
	MOVQ block+0(FP), R11
	MOVQ workspace+8(FP), R10
	MOVSD floatCall_fp+0(R11), X0
	MOVSD floatCall_fp+8(R11), X1
	MOVSD floatCall_fp+16(R11), X2
	MOVSD floatCall_fp+24(R11), X3
	MOVSD floatCall_fp+32(R11), X4
	MOVSD floatCall_fp+40(R11), X5
	MOVSD floatCall_fp+48(R11), X6
	MOVSD floatCall_fp+56(R11), X7
	MOVQ floatCall_gp+0(R11), DI
	MOVQ floatCall_gp+8(R11), SI
	MOVQ floatCall_gp+16(R11), DX
	MOVQ floatCall_gp+24(R11), CX
	MOVQ floatCall_gp+32(R11), R8
	MOVQ floatCall_gp+40(R11), R9
	MOVQ floatCall_target(R11), AX
	CALL AX
	MOVQ block+0(FP), R11
	MOVQ AX, floatCall_lo(R11)
	MOVQ DX, floatCall_hi(R11)
	MOVSD X0, floatCall_fpResult(R11)
	RET
