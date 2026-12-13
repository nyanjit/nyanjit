//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	R1, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$496, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R0, R9
	MOVD	R9, 96(RSP)
	MOVD	$24, R0
	CALL	nj_malloc(SB)
	CMP	$0, R0
	BEQ	fatal
	MOVD	R0, 104(RSP)
	MOVD	96(RSP), R9
	MOVD	0(R9), R10
	MOVD	R10, 0(R0)
	MOVD	8(R9), R10
	MOVD	R10, 8(R0)
	MOVD	16(R9), R10
	MOVD	R10, 16(R0)
	ADD	$240, RSP, R0
	CALL	nj_sigfillset(SB)
	CMPW	$0, R0
	BNE	fatal
	MOVD	$2, R0
	ADD	$240, RSP, R1
	ADD	$368, RSP, R2
	CALL	nj_pthread_sigmask(SB)
	CMPW	$0, R0
	BNE	fatal
	ADD	$160, RSP, R0
	CALL	nj_pthread_attr_init(SB)
	CMPW	$0, R0
	BNE	fatal
	ADD	$160, RSP, R0
	ADD	$112, RSP, R1
	CALL	nj_pthread_attr_getstacksize(SB)
	CMPW	$0, R0
	BNE	fatal
	MOVD	104(RSP), R9
	MOVD	0(R9), R9
	MOVD	112(RSP), R0
	MOVD	R0, 8(R9)
	ADD	$160, RSP, R0
	CALL	nj_pthread_attr_destroy(SB)
	// Retry EAGAIN with a 1..20 ms backoff.
	MOVD	$0, R0
	MOVD	R0, 128(RSP)
	MOVD	R0, 136(RSP)
retry:
	ADD	$120, RSP, R0
	MOVD	$0, R1
	MOVD	$entry<>(SB), R2
	MOVD	104(RSP), R3
	CALL	nj_pthread_create(SB)
	CMPW	$0, R0
	BEQ	created
	CMP	$11, R0
	BNE	fatal
	MOVD	136(RSP), R0
	CMP	$20000000, R0
	BEQ	fatal
	ADD	$1000000, R0, R0
	MOVD	R0, 136(RSP)
	ADD	$128, RSP, R0
	MOVD	$0, R1
	CALL	nj_nanosleep(SB)
	JMP	retry
created:
	MOVD	120(RSP), R0
	CALL	nj_pthread_detach(SB)
	CMPW	$0, R0
	BNE	fatal
	MOVD	$2, R0
	ADD	$368, RSP, R1
	MOVD	$0, R2
	CALL	nj_pthread_sigmask(SB)
	CMPW	$0, R0
	BNE	fatal
	LDP	0(RSP), (R29, R30)
	ADD	$496, RSP
	RET
fatal:
	CALL	nj_abort(SB)
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$256, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R19, 64(RSP)
	MOVD	R20, 72(RSP)
	MOVD	R21, 80(RSP)
	MOVD	R22, 88(RSP)
	MOVD	R23, 96(RSP)
	MOVD	R24, 104(RSP)
	MOVD	R25, 112(RSP)
	MOVD	R26, 120(RSP)
	MOVD	R27, 128(RSP)
	MOVD	g, 136(RSP)
	FMOVD	F8, 144(RSP)
	FMOVD	F9, 152(RSP)
	FMOVD	F10, 160(RSP)
	FMOVD	F11, 168(RSP)
	FMOVD	F12, 176(RSP)
	FMOVD	F13, 184(RSP)
	FMOVD	F14, 192(RSP)
	FMOVD	F15, 200(RSP)
	MOVD	R0, R9
	MOVD	0(R9), R10
	MOVD	R10, 32(RSP)
	MOVD	16(R9), R10
	MOVD	R10, 48(RSP)
	MOVD	R9, R0
	CALL	nj_free(SB)
	MOVD	setg<>(SB), R10
	CMP	$0, R10
	BEQ	missing
	MOVD	32(RSP), R0
	CALL	(R10)
	MOVD	48(RSP), R10
	CALL	(R10)
	MOVD	$0, R0
	FMOVD	200(RSP), F15
	FMOVD	192(RSP), F14
	FMOVD	184(RSP), F13
	FMOVD	176(RSP), F12
	FMOVD	168(RSP), F11
	FMOVD	160(RSP), F10
	FMOVD	152(RSP), F9
	FMOVD	144(RSP), F8
	MOVD	136(RSP), g
	MOVD	128(RSP), R27
	MOVD	120(RSP), R26
	MOVD	112(RSP), R25
	MOVD	104(RSP), R24
	MOVD	96(RSP), R23
	MOVD	88(RSP), R22
	MOVD	80(RSP), R21
	MOVD	72(RSP), R20
	MOVD	64(RSP), R19
	LDP	0(RSP), (R29, R30)
	ADD	$256, RSP
	RET
missing:
	CALL	nj_abort(SB)
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$64, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R0, R9
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	MOVD	$1, R2
	CALL	nj_setenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$64, RSP
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$64, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R0, R9
	MOVD	0(R9), R0
	CALL	nj_unsetenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$64, RSP
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	SUB	$64, RSP; \
	STP	(R29, R30), 0(RSP); \
	MOVD	RSP, R29; \
	MOVD	R0, R9; \
	MOVD	R9, 32(RSP); \
	MOVD	0(R9), R9

#define CRED_RETURN \
	CMPW	$0, R0; \
	BEQ	store; \
	CALL	nj___errno_location(SB); \
	MOVWU	0(R0), R0; \
store:	MOVWU	R0, R0; \
	MOVD	32(RSP), R9; \
	MOVD	R0, 8(R9); \
	LDP	0(RSP), (R29, R30); \
	ADD	$64, RSP; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	CALL	nj_setegid(SB)
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	CALL	nj_seteuid(SB)
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	CALL	nj_setgid(SB)
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	CALL	nj_setgroups(SB)
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	CALL	nj_setregid(SB)
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	MOVD	16(R9), R2
	CALL	nj_setresgid(SB)
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	MOVD	16(R9), R2
	CALL	nj_setresuid(SB)
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	CALL	nj_setreuid(SB)
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVD	0(R9), R0
	CALL	nj_setuid(SB)
	CRED_RETURN
