//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOV	X11, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	MOV	X2, X5
	ADD	$-496, X2, X6
	AND	$-16, X6, X2
	MOV	RA, 0(X2)
	MOV	X5, 8(X2)
	MOV	X10, X5
	MOV	X5, 96(X2)
	MOV	$24, X10
	CALL	nj_malloc(SB)
	MOV	$0, X5
	BEQ	X10, X5, fatal
	MOV	X10, 104(X2)
	MOV	96(X2), X5
	MOV	0(X5), X6
	MOV	X6, 0(X10)
	MOV	8(X5), X6
	MOV	X6, 8(X10)
	MOV	16(X5), X6
	MOV	X6, 16(X10)
	ADD	$240, X2, X10
	CALL	nj_sigfillset(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	MOV	$2, X10
	ADD	$240, X2, X11
	ADD	$368, X2, X12
	CALL	nj_pthread_sigmask(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	ADD	$160, X2, X10
	CALL	nj_pthread_attr_init(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	ADD	$160, X2, X10
	ADD	$112, X2, X11
	CALL	nj_pthread_attr_getstacksize(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	MOV	104(X2), X5
	MOV	0(X5), X5
	MOV	112(X2), X10
	MOV	X10, 8(X5)
	ADD	$160, X2, X10
	CALL	nj_pthread_attr_destroy(SB)
	// Retry EAGAIN with a 1..20 ms backoff.
	MOV	$0, X10
	MOV	X10, 128(X2)
	MOV	X10, 136(X2)
retry:
	ADD	$120, X2, X10
	MOV	$0, X11
	MOV	$entry<>(SB), X12
	MOV	104(X2), X13
	CALL	nj_pthread_create(SB)
	MOV	$0, X5
	BEQ	X10, X5, created
	MOV	$11, X5
	BNE	X10, X5, fatal
	MOV	136(X2), X10
	MOV	$20000000, X5
	BEQ	X10, X5, fatal
	ADD	$1000000, X10, X10
	MOV	X10, 136(X2)
	ADD	$128, X2, X10
	MOV	$0, X11
	CALL	nj_nanosleep(SB)
	JMP	retry
created:
	MOV	120(X2), X10
	CALL	nj_pthread_detach(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	MOV	$2, X10
	ADD	$368, X2, X11
	MOV	$0, X12
	CALL	nj_pthread_sigmask(SB)
	MOV	$0, X5
	BNE	X10, X5, fatal
	MOV	0(X2), RA
	MOV	8(X2), X5
	MOV	X5, X2
	RET
fatal:
	CALL	nj_abort(SB)
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	MOV	X2, X5
	ADD	$-256, X2, X6
	AND	$-16, X6, X2
	MOV	RA, 0(X2)
	MOV	X5, 8(X2)
	MOV	X8, 64(X2)
	MOV	X9, 72(X2)
	MOV	X18, 80(X2)
	MOV	X19, 88(X2)
	MOV	X20, 96(X2)
	MOV	X21, 104(X2)
	MOV	X22, 112(X2)
	MOV	X23, 120(X2)
	MOV	X24, 128(X2)
	MOV	X25, 136(X2)
	MOV	X26, 144(X2)
	MOV	g, 152(X2)
	MOVD	F8, 160(X2)
	MOVD	F9, 168(X2)
	MOVD	F18, 176(X2)
	MOVD	F19, 184(X2)
	MOVD	F20, 192(X2)
	MOVD	F21, 200(X2)
	MOVD	F22, 208(X2)
	MOVD	F23, 216(X2)
	MOVD	F24, 224(X2)
	MOVD	F25, 232(X2)
	MOVD	F26, 240(X2)
	MOVD	F27, 248(X2)
	MOV	X10, X5
	MOV	0(X5), X6
	MOV	X6, 32(X2)
	MOV	16(X5), X6
	MOV	X6, 48(X2)
	MOV	X5, X10
	CALL	nj_free(SB)
	MOV	setg<>(SB), X6
	MOV	$0, X5
	BEQ	X6, X5, missing
	MOV	32(X2), X10
	JALR	RA, (X6)
	MOV	48(X2), X6
	JALR	RA, (X6)
	MOV	$0, X10
	MOVD	248(X2), F27
	MOVD	240(X2), F26
	MOVD	232(X2), F25
	MOVD	224(X2), F24
	MOVD	216(X2), F23
	MOVD	208(X2), F22
	MOVD	200(X2), F21
	MOVD	192(X2), F20
	MOVD	184(X2), F19
	MOVD	176(X2), F18
	MOVD	168(X2), F9
	MOVD	160(X2), F8
	MOV	152(X2), g
	MOV	144(X2), X26
	MOV	136(X2), X25
	MOV	128(X2), X24
	MOV	120(X2), X23
	MOV	112(X2), X22
	MOV	104(X2), X21
	MOV	96(X2), X20
	MOV	88(X2), X19
	MOV	80(X2), X18
	MOV	72(X2), X9
	MOV	64(X2), X8
	MOV	0(X2), RA
	MOV	8(X2), X5
	MOV	X5, X2
	RET
missing:
	CALL	nj_abort(SB)
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	MOV	X2, X5
	ADD	$-64, X2, X6
	AND	$-16, X6, X2
	MOV	RA, 0(X2)
	MOV	X5, 8(X2)
	MOV	X10, X5
	MOV	0(X5), X10
	MOV	8(X5), X11
	MOV	$1, X12
	CALL	nj_setenv(SB)
	MOV	0(X2), RA
	MOV	8(X2), X5
	MOV	X5, X2
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	MOV	X2, X5
	ADD	$-64, X2, X6
	AND	$-16, X6, X2
	MOV	RA, 0(X2)
	MOV	X5, 8(X2)
	MOV	X10, X5
	MOV	0(X5), X10
	CALL	nj_unsetenv(SB)
	MOV	0(X2), RA
	MOV	8(X2), X5
	MOV	X5, X2
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	MOV	X2, X5; \
	ADD	$-64, X2, X6; \
	AND	$-16, X6, X2; \
	MOV	RA, 0(X2); \
	MOV	X5, 8(X2); \
	MOV	X10, X5; \
	MOV	X5, 32(X2); \
	MOV	0(X5), X5

#define CRED_RETURN \
	MOV	$0, X5; \
	BEQ	X10, X5, store; \
	CALL	nj___errno_location(SB); \
	MOVWU	0(X10), X10; \
store:	MOV	32(X2), X5; \
	MOV	X10, 8(X5); \
	MOV	0(X2), RA; \
	MOV	8(X2), X5; \
	MOV	X5, X2; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	CALL	nj_setegid(SB)
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	CALL	nj_seteuid(SB)
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	CALL	nj_setgid(SB)
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	MOV	8(X5), X11
	CALL	nj_setgroups(SB)
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	MOV	8(X5), X11
	CALL	nj_setregid(SB)
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	MOV	8(X5), X11
	MOV	16(X5), X12
	CALL	nj_setresgid(SB)
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	MOV	8(X5), X11
	MOV	16(X5), X12
	CALL	nj_setresuid(SB)
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	MOV	8(X5), X11
	CALL	nj_setreuid(SB)
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOV	0(X5), X10
	CALL	nj_setuid(SB)
	CRED_RETURN
