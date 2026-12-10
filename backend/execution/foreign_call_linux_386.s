#include "textflag.h"
#include "go_asm.h"

// foreignThunk(frame) is a cdecl function that runtime.cgocall runs on the
// system stack (foreign_call_linux.go), entered with SP 12 mod 16 and the
// frame at 4(SP). BX holds the frame and SI the goroutine stack's top
// before the call; both are callee-saved, as are DI and BP, which the
// thunk does not touch. All sixteen argument words go on the stack, which
// is 16-byte aligned at the call; the result is EDX:EAX.
TEXT foreignThunk<>(SB),NOSPLIT|NOFRAME,$0
	PUSHL	BX
	PUSHL	SI
	PUSHL	DI
	SUBL	$80, SP
	MOVL	96(SP), BX
	CALL	_cgo_topofstack(SB)
	MOVL	AX, SI
	MOVL	(foreignFrame_args+0)(BX), AX
	MOVL	AX, 0(SP)
	MOVL	(foreignFrame_args+4)(BX), AX
	MOVL	AX, 4(SP)
	MOVL	(foreignFrame_args+8)(BX), AX
	MOVL	AX, 8(SP)
	MOVL	(foreignFrame_args+12)(BX), AX
	MOVL	AX, 12(SP)
	MOVL	(foreignFrame_args+16)(BX), AX
	MOVL	AX, 16(SP)
	MOVL	(foreignFrame_args+20)(BX), AX
	MOVL	AX, 20(SP)
	MOVL	(foreignFrame_args+24)(BX), AX
	MOVL	AX, 24(SP)
	MOVL	(foreignFrame_args+28)(BX), AX
	MOVL	AX, 28(SP)
	MOVL	(foreignFrame_args+32)(BX), AX
	MOVL	AX, 32(SP)
	MOVL	(foreignFrame_args+36)(BX), AX
	MOVL	AX, 36(SP)
	MOVL	(foreignFrame_args+40)(BX), AX
	MOVL	AX, 40(SP)
	MOVL	(foreignFrame_args+44)(BX), AX
	MOVL	AX, 44(SP)
	MOVL	(foreignFrame_args+48)(BX), AX
	MOVL	AX, 48(SP)
	MOVL	(foreignFrame_args+52)(BX), AX
	MOVL	AX, 52(SP)
	MOVL	(foreignFrame_args+56)(BX), AX
	MOVL	AX, 56(SP)
	MOVL	(foreignFrame_args+60)(BX), AX
	MOVL	AX, 60(SP)
	MOVL	foreignFrame_target(BX), AX
	CALL	AX
	MOVL	AX, 64(SP)
	MOVL	DX, 68(SP)
	CALL	_cgo_topofstack(SB)
	SUBL	SI, AX
	ADDL	AX, BX
	MOVL	64(SP), AX
	MOVL	AX, foreignFrame_lo(BX)
	MOVL	68(SP), DX
	MOVL	DX, foreignFrame_hi(BX)
	ADDL	$80, SP
	POPL	DI
	POPL	SI
	POPL	BX
	RET

GLOBL ·foreignThunkABI0(SB), NOPTR|RODATA, $4
DATA ·foreignThunkABI0(SB)/4, $foreignThunk<>(SB)
