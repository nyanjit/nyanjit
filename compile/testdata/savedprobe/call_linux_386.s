#include "textflag.h"
#include "funcdata.h"

// Register file slots, 4 bytes each:
//	0 EBX  1 ESI  2 EDI  3 EBP  4/5 SP  6/7 g (the TLS slot)
// The argument word is at 0(SP), above the return address.
TEXT ·Call(SB),NOSPLIT,$4-16
	NO_LOCAL_POINTERS
	MOVL arg+4(FP), CX
	MOVL CX, 0(SP)
	MOVL regs+8(FP), AX
	MOVL SP, 16(AX)
	MOVL TLS, CX
	MOVL 0(CX)(TLS*1), CX
	MOVL CX, 24(AX)
	MOVL 0(AX), BX
	MOVL 4(AX), SI
	MOVL 8(AX), DI
	MOVL 12(AX), BP
	MOVL entry+0(FP), AX
	CALL AX
	MOVL regs+8(FP), CX
	MOVL BX, 0(CX)
	MOVL SI, 4(CX)
	MOVL DI, 8(CX)
	MOVL BP, 12(CX)
	MOVL SP, 20(CX)
	MOVL TLS, BX
	MOVL 0(BX)(TLS*1), BX
	MOVL BX, 28(CX)
	MOVL AX, ret+12(FP)
	RET
