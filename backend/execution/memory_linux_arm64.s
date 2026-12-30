#include "textflag.h"

// Flush data and instruction cache lines for [start, end). Advancing by four
// bytes is safe across the cache-line sizes supported by arm64; the cache
// maintenance instructions round each address down to the containing line.
TEXT ·flushICache(SB),NOSPLIT,$0-16
	MOVD start+0(FP), R0
	MOVD end+8(FP), R1
flushData:
	CMP R0, R1
	BHS flushDataDone
	WORD $0xd50b7b20 // DC CVAU, R0
	ADD $4, R0
	B flushData
flushDataDone:
	WORD $0xd5033b9f // DSB ISH
	MOVD start+0(FP), R0
flushInstruction:
	CMP R0, R1
	BHS flushInstructionDone
	WORD $0xd50b7520 // IC IVAU, R0
	ADD $4, R0
	B flushInstruction
flushInstructionDone:
	WORD $0xd5033b9f // DSB ISH
	WORD $0xd5033fdf // ISB
	RET
