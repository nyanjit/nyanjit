//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVQ	SI, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$504, SP
	MOVQ	BP, 496(SP)
	LEAQ	496(SP), BP
	MOVQ	DI, R10
	MOVQ	R10, 96(SP)
	MOVQ	$24, DI
	CALL	nj_malloc(SB)
	CMPQ	AX, $0
	JE	fatal
	MOVQ	AX, 104(SP)
	MOVQ	96(SP), R10
	MOVQ	0(R10), R11
	MOVQ	R11, 0(AX)
	MOVQ	8(R10), R11
	MOVQ	R11, 8(AX)
	MOVQ	16(R10), R11
	MOVQ	R11, 16(AX)
	LEAQ	240(SP), DI
	CALL	nj_sigfillset(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVQ	$2, DI
	LEAQ	240(SP), SI
	LEAQ	368(SP), DX
	CALL	nj_pthread_sigmask(SB)
	CMPL	AX, $0
	JNE	fatal
	LEAQ	160(SP), DI
	CALL	nj_pthread_attr_init(SB)
	CMPL	AX, $0
	JNE	fatal
	LEAQ	160(SP), DI
	LEAQ	112(SP), SI
	CALL	nj_pthread_attr_getstacksize(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVQ	104(SP), R10
	MOVQ	0(R10), R10
	MOVQ	112(SP), AX
	MOVQ	AX, 8(R10)
	LEAQ	160(SP), DI
	CALL	nj_pthread_attr_destroy(SB)
	// Retry EAGAIN with a 1..20 ms backoff.
	MOVQ	$0, AX
	MOVQ	AX, 128(SP)
	MOVQ	AX, 136(SP)
retry:
	LEAQ	120(SP), DI
	MOVQ	$0, SI
	MOVQ	$entry<>(SB), DX
	MOVQ	104(SP), CX
	CALL	nj_pthread_create(SB)
	CMPL	AX, $0
	JE	created
	CMPQ	AX, $11
	JNE	fatal
	MOVQ	136(SP), AX
	CMPQ	AX, $20000000
	JE	fatal
	LEAQ	1000000(AX), AX
	MOVQ	AX, 136(SP)
	LEAQ	128(SP), DI
	MOVQ	$0, SI
	CALL	nj_nanosleep(SB)
	JMP	retry
created:
	MOVQ	120(SP), DI
	CALL	nj_pthread_detach(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVQ	$2, DI
	LEAQ	368(SP), SI
	MOVQ	$0, DX
	CALL	nj_pthread_sigmask(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVQ	496(SP), BP
	ADDQ	$504, SP
	RET
fatal:
	CALL	nj_abort(SB)
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$264, SP
	MOVQ	BP, 256(SP)
	LEAQ	256(SP), BP
	MOVQ	BX, 64(SP)
	MOVQ	R12, 72(SP)
	MOVQ	R13, 80(SP)
	MOVQ	R14, 88(SP)
	MOVQ	R15, 96(SP)
	MOVQ	DI, R10
	MOVQ	0(R10), R11
	MOVQ	R11, 32(SP)
	MOVQ	16(R10), R11
	MOVQ	R11, 48(SP)
	MOVQ	R10, DI
	CALL	nj_free(SB)
	MOVQ	setg<>(SB), R11
	CMPQ	R11, $0
	JE	missing
	MOVQ	32(SP), DI
	CALL	R11
	MOVQ	48(SP), R11
	CALL	R11
	MOVQ	$0, AX
	MOVQ	96(SP), R15
	MOVQ	88(SP), R14
	MOVQ	80(SP), R13
	MOVQ	72(SP), R12
	MOVQ	64(SP), BX
	MOVQ	256(SP), BP
	ADDQ	$264, SP
	RET
missing:
	CALL	nj_abort(SB)
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$72, SP
	MOVQ	BP, 64(SP)
	LEAQ	64(SP), BP
	MOVQ	DI, R10
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	MOVQ	$1, DX
	CALL	nj_setenv(SB)
	MOVQ	64(SP), BP
	ADDQ	$72, SP
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	SUBQ	$72, SP
	MOVQ	BP, 64(SP)
	LEAQ	64(SP), BP
	MOVQ	DI, R10
	MOVQ	0(R10), DI
	CALL	nj_unsetenv(SB)
	MOVQ	64(SP), BP
	ADDQ	$72, SP
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	SUBQ	$72, SP; \
	MOVQ	BP, 64(SP); \
	LEAQ	64(SP), BP; \
	MOVQ	DI, R10; \
	MOVQ	R10, 32(SP); \
	MOVQ	0(R10), R10

#define CRED_RETURN \
	CMPL	AX, $0; \
	JE	store; \
	CALL	nj___errno_location(SB); \
	MOVL	0(AX), AX; \
store:	MOVL	AX, AX; \
	MOVQ	32(SP), R10; \
	MOVQ	AX, 8(R10); \
	MOVQ	64(SP), BP; \
	ADDQ	$72, SP; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	CALL	nj_setegid(SB)
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	CALL	nj_seteuid(SB)
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	CALL	nj_setgid(SB)
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	CALL	nj_setgroups(SB)
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	CALL	nj_setregid(SB)
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	MOVQ	16(R10), DX
	CALL	nj_setresgid(SB)
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	MOVQ	16(R10), DX
	CALL	nj_setresuid(SB)
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	CALL	nj_setreuid(SB)
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVQ	0(R10), DI
	CALL	nj_setuid(SB)
	CRED_RETURN
