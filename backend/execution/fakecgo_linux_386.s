//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVL	8(SP), AX
	MOVL	AX, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	SUBL	$508, SP
	MOVL	BP, 504(SP)
	LEAL	504(SP), BP
	MOVL	512(SP), CX
	MOVL	CX, 96(SP)
	MOVL	$12, AX
	MOVL	AX, 0(SP)
	CALL	nj_malloc(SB)
	CMPL	AX, $0
	JE	fatal
	MOVL	AX, 104(SP)
	MOVL	96(SP), CX
	MOVL	0(CX), DX
	MOVL	DX, 0(AX)
	MOVL	4(CX), DX
	MOVL	DX, 4(AX)
	MOVL	8(CX), DX
	MOVL	DX, 8(AX)
	LEAL	240(SP), AX
	MOVL	AX, 0(SP)
	CALL	nj_sigfillset(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVL	$2, AX
	MOVL	AX, 0(SP)
	LEAL	240(SP), AX
	MOVL	AX, 4(SP)
	LEAL	368(SP), AX
	MOVL	AX, 8(SP)
	CALL	nj_pthread_sigmask(SB)
	CMPL	AX, $0
	JNE	fatal
	// glibc 2.0 initializes only the old, shorter attribute layout.
	MOVL	$0, AX
	MOVL	AX, 160(SP)
	MOVL	AX, 164(SP)
	MOVL	AX, 168(SP)
	MOVL	AX, 172(SP)
	MOVL	AX, 176(SP)
	MOVL	AX, 180(SP)
	MOVL	AX, 184(SP)
	MOVL	AX, 188(SP)
	MOVL	AX, 192(SP)
	MOVL	AX, 196(SP)
	MOVL	AX, 200(SP)
	MOVL	AX, 204(SP)
	MOVL	AX, 208(SP)
	MOVL	AX, 212(SP)
	MOVL	AX, 216(SP)
	MOVL	AX, 220(SP)
	LEAL	160(SP), AX
	MOVL	AX, 0(SP)
	CALL	nj_pthread_attr_init(SB)
	CMPL	AX, $0
	JNE	fatal
	LEAL	160(SP), AX
	MOVL	AX, 0(SP)
	LEAL	112(SP), AX
	MOVL	AX, 4(SP)
	CALL	nj_pthread_attr_getstacksize(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVL	104(SP), CX
	MOVL	0(CX), CX
	MOVL	112(SP), AX
	MOVL	AX, 4(CX)
	LEAL	160(SP), AX
	MOVL	AX, 0(SP)
	CALL	nj_pthread_attr_destroy(SB)
	// Retry EAGAIN with a 1..20 ms backoff.
	MOVL	$0, AX
	MOVL	AX, 128(SP)
	MOVL	AX, 132(SP)
retry:
	LEAL	120(SP), AX
	MOVL	AX, 0(SP)
	MOVL	$0, AX
	MOVL	AX, 4(SP)
	MOVL	$entry<>(SB), AX
	MOVL	AX, 8(SP)
	MOVL	104(SP), AX
	MOVL	AX, 12(SP)
	CALL	nj_pthread_create(SB)
	CMPL	AX, $0
	JE	created
	CMPL	AX, $11
	JNE	fatal
	MOVL	132(SP), AX
	CMPL	AX, $20000000
	JE	fatal
	LEAL	1000000(AX), AX
	MOVL	AX, 132(SP)
	LEAL	128(SP), AX
	MOVL	AX, 0(SP)
	MOVL	$0, AX
	MOVL	AX, 4(SP)
	CALL	nj_nanosleep(SB)
	JMP	retry
created:
	MOVL	120(SP), AX
	MOVL	AX, 0(SP)
	CALL	nj_pthread_detach(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVL	$2, AX
	MOVL	AX, 0(SP)
	LEAL	368(SP), AX
	MOVL	AX, 4(SP)
	MOVL	$0, AX
	MOVL	AX, 8(SP)
	CALL	nj_pthread_sigmask(SB)
	CMPL	AX, $0
	JNE	fatal
	MOVL	504(SP), BP
	ADDL	$508, SP
	RET
fatal:
	CALL	nj_abort(SB)
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	SUBL	$268, SP
	MOVL	BP, 264(SP)
	LEAL	264(SP), BP
	MOVL	BX, 64(SP)
	MOVL	SI, 72(SP)
	MOVL	DI, 80(SP)
	MOVL	272(SP), CX
	MOVL	0(CX), DX
	MOVL	DX, 32(SP)
	MOVL	8(CX), DX
	MOVL	DX, 48(SP)
	MOVL	CX, AX
	MOVL	AX, 0(SP)
	CALL	nj_free(SB)
	MOVL	setg<>(SB), DX
	CMPL	DX, $0
	JE	missing
	MOVL	32(SP), AX
	MOVL	AX, 0(SP)
	CALL	DX
	MOVL	48(SP), DX
	CALL	DX
	MOVL	$0, AX
	MOVL	80(SP), DI
	MOVL	72(SP), SI
	MOVL	64(SP), BX
	MOVL	264(SP), BP
	ADDL	$268, SP
	RET
missing:
	CALL	nj_abort(SB)
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	SUBL	$76, SP
	MOVL	BP, 72(SP)
	LEAL	72(SP), BP
	MOVL	80(SP), CX
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	MOVL	$1, AX
	MOVL	AX, 8(SP)
	CALL	nj_setenv(SB)
	MOVL	72(SP), BP
	ADDL	$76, SP
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	SUBL	$76, SP
	MOVL	BP, 72(SP)
	LEAL	72(SP), BP
	MOVL	80(SP), CX
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	CALL	nj_unsetenv(SB)
	MOVL	72(SP), BP
	ADDL	$76, SP
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	SUBL	$76, SP; \
	MOVL	BP, 72(SP); \
	LEAL	72(SP), BP; \
	MOVL	80(SP), CX; \
	MOVL	CX, 32(SP); \
	MOVL	0(CX), CX

#define CRED_RETURN \
	CMPL	AX, $0; \
	JE	store; \
	CALL	nj___errno_location(SB); \
	MOVL	0(AX), AX; \
store:	MOVL	32(SP), CX; \
	MOVL	AX, 4(CX); \
	MOVL	72(SP), BP; \
	ADDL	$76, SP; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	CALL	nj_setegid(SB)
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	CALL	nj_seteuid(SB)
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	CALL	nj_setgid(SB)
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	CALL	nj_setgroups(SB)
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	CALL	nj_setregid(SB)
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	MOVL	8(CX), AX
	MOVL	AX, 8(SP)
	CALL	nj_setresgid(SB)
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	MOVL	8(CX), AX
	MOVL	AX, 8(SP)
	CALL	nj_setresuid(SB)
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	MOVL	4(CX), AX
	MOVL	AX, 4(SP)
	CALL	nj_setreuid(SB)
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVL	0(CX), AX
	MOVL	AX, 0(SP)
	CALL	nj_setuid(SB)
	CRED_RETURN
