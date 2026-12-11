#include "textflag.h"
#include "go_asm.h"

// callbackEntry is where every callback stub (callback_linux_386.go) lands,
// called as a cdecl function with the callback index in ECX. It saves the
// C callee-saved registers (EBX, ESI, EDI, EBP), enters the runtime with
// cgocallback(dispatch, frame, 0) and returns the frame's result in EAX:EDX
// or, for a float result, in ST0.
//
// Frame: 0..11 cgocallback's arguments, 12 EBX, ESI, EDI and EBP, 28 the
// callbackFrame.
#define CB 28
#define FRAME ((CB+callbackFrame__size+15)&-16)

TEXT callbackEntry<>(SB),NOSPLIT|NOFRAME,$0
	SUBL	$FRAME, SP
	MOVL	BX, 12(SP)
	MOVL	SI, 16(SP)
	MOVL	DI, 20(SP)
	MOVL	BP, 24(SP)
	MOVL	CX, (CB+callbackFrame_index)(SP)
	LEAL	(FRAME+4)(SP), AX
	MOVL	AX, (CB+callbackFrame_stack)(SP)
	MOVL	$0, (CB+callbackFrame_rkind)(SP)
	MOVL	·callbackDispatchFV(SB), AX
	MOVL	(AX), AX
	MOVL	AX, 0(SP)
	LEAL	CB(SP), AX
	MOVL	AX, 4(SP)
	MOVL	$0, 8(SP)
	CALL	runtime·cgocallback(SB)
	MOVL	(CB+callbackFrame_result+0)(SP), AX
	MOVL	(CB+callbackFrame_result+4)(SP), DX
	MOVL	(CB+callbackFrame_rkind)(SP), CX
	CMPL	CX, $1
	JEQ	float32result
	CMPL	CX, $2
	JEQ	float64result
done:
	MOVL	12(SP), BX
	MOVL	16(SP), SI
	MOVL	20(SP), DI
	MOVL	24(SP), BP
	ADDL	$FRAME, SP
	RET
float32result:
	FMOVF	(CB+callbackFrame_fresult)(SP), F0
	JMP	done
float64result:
	FMOVD	(CB+callbackFrame_fresult)(SP), F0
	JMP	done

GLOBL ·callbackEntryABI0(SB), NOPTR|RODATA, $4
DATA ·callbackEntryABI0(SB)/4, $callbackEntry<>(SB)
