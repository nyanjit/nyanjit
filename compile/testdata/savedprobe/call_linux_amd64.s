#include "textflag.h"
#include "funcdata.h"

// Register file slots, 8 bytes each:
//	0 RBX  1 RBP  2 R12  3 R13  4 R15  5/6 SP  7/8 g (R14)
// The frame makes the assembler save and restore the caller's BP. The call
// is aligned to 16 bytes with constant SP changes.
TEXT ·Call(SB),NOSPLIT,$8-32
	NO_LOCAL_POINTERS
	MOVQ regs+16(FP), AX
	MOVQ SP, 40(AX)
	MOVQ R14, 56(AX)
	MOVQ entry+0(FP), R11
	MOVQ arg+8(FP), DI
	MOVQ 0(AX), BX
	MOVQ 8(AX), BP
	MOVQ 16(AX), R12
	MOVQ 24(AX), R13
	MOVQ 32(AX), R15
	TESTQ $15, SP
	JEQ aligned
	SUBQ $8, SP
	CALL R11
	ADDQ $8, SP
	JMP called
aligned:
	CALL R11
called:
	MOVQ AX, ret+24(FP)
	MOVQ regs+16(FP), AX
	MOVQ BX, 0(AX)
	MOVQ BP, 8(AX)
	MOVQ R12, 16(AX)
	MOVQ R13, 24(AX)
	MOVQ R15, 32(AX)
	MOVQ SP, 48(AX)
	MOVQ R14, 64(AX)
	MOVQ 56(AX), R14
	XORPS X15, X15
	RET
