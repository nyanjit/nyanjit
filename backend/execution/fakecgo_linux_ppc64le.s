//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	R31, R9
	MOVD	R4, setg<>(SB)
	MOVD	R9, R31
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVW	CR, R0
	MOVD	R0, 8(R1)
	ADD	$-496, R1, R12
	MOVD	R1, 0(R12)
	MOVD	R12, R1
	MOVD	R2, 24(R1)
	MOVD	$0, R0
	MOVD	R3, R11
	MOVD	R11, 96(R1)
	MOVD	$24, R3
	CALL	nj_malloc(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BEQ	fatal
	MOVD	R3, 104(R1)
	MOVD	96(R1), R11
	MOVD	0(R11), R12
	MOVD	R12, 0(R3)
	MOVD	8(R11), R12
	MOVD	R12, 8(R3)
	MOVD	16(R11), R12
	MOVD	R12, 16(R3)
	ADD	$240, R1, R3
	CALL	nj_sigfillset(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	MOVD	$2, R3
	ADD	$240, R1, R4
	ADD	$368, R1, R5
	CALL	nj_pthread_sigmask(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	ADD	$160, R1, R3
	CALL	nj_pthread_attr_init(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	ADD	$160, R1, R3
	ADD	$112, R1, R4
	CALL	nj_pthread_attr_getstacksize(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	MOVD	104(R1), R11
	MOVD	0(R11), R11
	MOVD	112(R1), R3
	MOVD	R3, 8(R11)
	ADD	$160, R1, R3
	CALL	nj_pthread_attr_destroy(SB)
	WORD	$0x60000000 // TOC restore slot
	// Retry EAGAIN with a 1..20 ms backoff.
	MOVD	$0, R3
	MOVD	R3, 128(R1)
	MOVD	R3, 136(R1)
retry:
	ADD	$120, R1, R3
	MOVD	$0, R4
	MOVD	$entry<>(SB), R5
	MOVD	104(R1), R6
	CALL	nj_pthread_create(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BEQ	created
	CMP	R3, $11
	BNE	fatal
	MOVD	136(R1), R3
	MOVD	$0, R0 // Go constant expansions assume zero, libc may change R0
	MOVD	$20000000, R11
	CMP	R3, R11
	BEQ	fatal
	ADD	$1000000, R3, R3
	MOVD	R3, 136(R1)
	ADD	$128, R1, R3
	MOVD	$0, R4
	CALL	nj_nanosleep(SB)
	WORD	$0x60000000 // TOC restore slot
	JMP	retry
created:
	MOVD	120(R1), R3
	CALL	nj_pthread_detach(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	MOVD	$2, R3
	ADD	$368, R1, R4
	MOVD	$0, R5
	CALL	nj_pthread_sigmask(SB)
	WORD	$0x60000000 // TOC restore slot
	CMP	R3, $0
	BNE	fatal
	MOVD	24(R1), R2
	ADD	$496, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	MOVD	8(R1), R0
	MOVW	R0, CR
	MOVD	$0, R0
	RET
fatal:
	CALL	nj_abort(SB)
	WORD	$0x60000000 // TOC restore slot
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVW	CR, R0
	MOVD	R0, 8(R1)
	ADD	$-544, R1, R12
	MOVD	R1, 0(R12)
	MOVD	R12, R1
	MOVD	R2, 24(R1)
	MOVD	$0, R0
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
	MOVD	R3, R11
	MOVD	0(R11), R12
	MOVD	R12, 32(R1)
	MOVD	16(R11), R12
	MOVD	R12, 48(R1)
	MOVD	R11, R3
	CALL	nj_free(SB)
	WORD	$0x60000000 // TOC restore slot
	MOVD	setg<>(SB), R12
	CMP	R12, $0
	BEQ	missing
	MOVD	32(R1), R3
	MOVD	R12, CTR
	BL	(CTR)
	MOVD	32(R1), g // setg_gcc restores the incoming R30 after setting TLS
	MOVD	$0, R0
	MOVD	48(R1), R12
	MOVD	R12, CTR
	BL	(CTR)
	MOVD	$0, R3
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
	MOVD	24(R1), R2
	ADD	$544, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	MOVD	8(R1), R0
	MOVW	R0, CR
	MOVD	$0, R0
	RET
missing:
	CALL	nj_abort(SB)
	WORD	$0x60000000 // TOC restore slot
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVW	CR, R0
	MOVD	R0, 8(R1)
	ADD	$-64, R1, R12
	MOVD	R1, 0(R12)
	MOVD	R12, R1
	MOVD	R2, 24(R1)
	MOVD	$0, R0
	MOVD	R3, R11
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	MOVD	$1, R5
	CALL	nj_setenv(SB)
	WORD	$0x60000000 // TOC restore slot
	MOVD	24(R1), R2
	ADD	$64, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	MOVD	8(R1), R0
	MOVW	R0, CR
	MOVD	$0, R0
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	LR, R0
	MOVD	R0, 16(R1)
	MOVW	CR, R0
	MOVD	R0, 8(R1)
	ADD	$-64, R1, R12
	MOVD	R1, 0(R12)
	MOVD	R12, R1
	MOVD	R2, 24(R1)
	MOVD	$0, R0
	MOVD	R3, R11
	MOVD	0(R11), R3
	CALL	nj_unsetenv(SB)
	WORD	$0x60000000 // TOC restore slot
	MOVD	24(R1), R2
	ADD	$64, R1
	MOVD	16(R1), R0
	MOVD	R0, LR
	MOVD	8(R1), R0
	MOVW	R0, CR
	MOVD	$0, R0
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	MOVD	LR, R0; \
	MOVD	R0, 16(R1); \
	MOVW	CR, R0; \
	MOVD	R0, 8(R1); \
	ADD	$-64, R1, R12; \
	MOVD	R1, 0(R12); \
	MOVD	R12, R1; \
	MOVD	R2, 24(R1); \
	MOVD	$0, R0; \
	MOVD	R3, R11; \
	MOVD	R11, 32(R1); \
	MOVD	0(R11), R11

#define CRED_RETURN \
	CMP	R3, $0; \
	BEQ	store; \
	CALL	nj___errno_location(SB); \
	WORD	$0x60000000; \
	MOVWZ	0(R3), R3; \
store:	MOVD	32(R1), R11; \
	MOVD	R3, 8(R11); \
	MOVD	24(R1), R2; \
	ADD	$64, R1; \
	MOVD	16(R1), R0; \
	MOVD	R0, LR; \
	MOVD	8(R1), R0; \
	MOVW	R0, CR; \
	MOVD	$0, R0; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	CALL	nj_setegid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	CALL	nj_seteuid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	CALL	nj_setgid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	CALL	nj_setgroups(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	CALL	nj_setregid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	MOVD	16(R11), R5
	CALL	nj_setresgid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	MOVD	16(R11), R5
	CALL	nj_setresuid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	MOVD	8(R11), R4
	CALL	nj_setreuid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R11), R3
	CALL	nj_setuid(SB)
	WORD	$0x60000000 // TOC restore slot
	CRED_RETURN
