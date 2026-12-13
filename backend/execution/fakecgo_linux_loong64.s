//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The hooks and thread entry use the C ABI on system or pthread stacks.
#include "fakecgo_linux.h"

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R5, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..159 hold pointers, stack size, pthread_t and timespec,
// followed by pthread_attr_t (160), all signals (240), old mask (368).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R3, R12
	ADDV	$-496, R3, R13
	MOVV	$-16, R14
	AND	R14, R13, R3
	MOVV	R1, 0(R3)
	MOVV	R12, 8(R3)
	MOVV	R4, R12
	MOVV	R12, 96(R3)
	MOVV	$24, R4
	JAL	nj_malloc(SB)
	MOVV	$0, R12
	BEQ	R4, R12, fatal
	MOVV	R4, 104(R3)
	MOVV	96(R3), R12
	MOVV	0(R12), R13
	MOVV	R13, 0(R4)
	MOVV	8(R12), R13
	MOVV	R13, 8(R4)
	MOVV	16(R12), R13
	MOVV	R13, 16(R4)
	ADDV	$240, R3, R4
	JAL	nj_sigfillset(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	MOVV	$2, R4
	ADDV	$240, R3, R5
	ADDV	$368, R3, R6
	JAL	nj_pthread_sigmask(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	ADDV	$160, R3, R4
	JAL	nj_pthread_attr_init(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	ADDV	$160, R3, R4
	ADDV	$112, R3, R5
	JAL	nj_pthread_attr_getstacksize(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	MOVV	104(R3), R12
	MOVV	0(R12), R12
	MOVV	112(R3), R4
	MOVV	R4, 8(R12)
	ADDV	$160, R3, R4
	JAL	nj_pthread_attr_destroy(SB)
	// Retry EAGAIN with a 1..20 ms backoff.
	MOVV	$0, R4
	MOVV	R4, 128(R3)
	MOVV	R4, 136(R3)
retry:
	ADDV	$120, R3, R4
	MOVV	$0, R5
	MOVV	$entry<>(SB), R6
	MOVV	104(R3), R7
	JAL	nj_pthread_create(SB)
	MOVV	$0, R12
	BEQ	R4, R12, created
	MOVV	$11, R12
	BNE	R4, R12, fatal
	MOVV	136(R3), R4
	MOVV	$20000000, R12
	BEQ	R4, R12, fatal
	ADDV	$1000000, R4, R4
	MOVV	R4, 136(R3)
	ADDV	$128, R3, R4
	MOVV	$0, R5
	JAL	nj_nanosleep(SB)
	JMP	retry
created:
	MOVV	120(R3), R4
	JAL	nj_pthread_detach(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	MOVV	$2, R4
	ADDV	$368, R3, R5
	MOVV	$0, R6
	JAL	nj_pthread_sigmask(SB)
	MOVV	$0, R12
	BNE	R4, R12, fatal
	MOVV	0(R3), R1
	MOVV	8(R3), R12
	MOVV	R12, R3
	RET
fatal:
	JAL	nj_abort(SB)
	JMP	fatal

// pthread start routine. Preserve the C nonvolatile registers across
// setg_gcc and mstart, which may return when the runtime retires an M.

TEXT entry<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R3, R12
	ADDV	$-256, R3, R13
	MOVV	$-16, R14
	AND	R14, R13, R3
	MOVV	R1, 0(R3)
	MOVV	R12, 8(R3)
	MOVV	g, 64(R3)
	MOVV	R23, 72(R3)
	MOVV	R24, 80(R3)
	MOVV	R25, 88(R3)
	MOVV	R26, 96(R3)
	MOVV	R27, 104(R3)
	MOVV	R28, 112(R3)
	MOVV	R29, 120(R3)
	MOVV	R30, 128(R3)
	MOVV	R31, 136(R3)
	MOVD	F24, 144(R3)
	MOVD	F25, 152(R3)
	MOVD	F26, 160(R3)
	MOVD	F27, 168(R3)
	MOVD	F28, 176(R3)
	MOVD	F29, 184(R3)
	MOVD	F30, 192(R3)
	MOVD	F31, 200(R3)
	MOVV	R4, R12
	MOVV	0(R12), R13
	MOVV	R13, 32(R3)
	MOVV	16(R12), R13
	MOVV	R13, 48(R3)
	MOVV	R12, R4
	JAL	nj_free(SB)
	MOVV	setg<>(SB), R13
	MOVV	$0, R12
	BEQ	R13, R12, missing
	MOVV	32(R3), R4
	JAL	(R13)
	MOVV	48(R3), R13
	JAL	(R13)
	MOVV	$0, R4
	MOVD	200(R3), F31
	MOVD	192(R3), F30
	MOVD	184(R3), F29
	MOVD	176(R3), F28
	MOVD	168(R3), F27
	MOVD	160(R3), F26
	MOVD	152(R3), F25
	MOVD	144(R3), F24
	MOVV	136(R3), R31
	MOVV	128(R3), R30
	MOVV	120(R3), R29
	MOVV	112(R3), R28
	MOVV	104(R3), R27
	MOVV	96(R3), R26
	MOVV	88(R3), R25
	MOVV	80(R3), R24
	MOVV	72(R3), R23
	MOVV	64(R3), g
	MOVV	0(R3), R1
	MOVV	8(R3), R12
	MOVV	R12, R3
	RET
missing:
	JAL	nj_abort(SB)
	JMP	missing

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R3, R12
	ADDV	$-64, R3, R13
	MOVV	$-16, R14
	AND	R14, R13, R3
	MOVV	R1, 0(R3)
	MOVV	R12, 8(R3)
	MOVV	R4, R12
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	MOVV	$1, R6
	JAL	nj_setenv(SB)
	MOVV	0(R3), R1
	MOVV	8(R3), R12
	MOVV	R12, R3
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	MOVV	R3, R12
	ADDV	$-64, R3, R13
	MOVV	$-16, R14
	AND	R14, R13, R3
	MOVV	R1, 0(R3)
	MOVV	R12, 8(R3)
	MOVV	R4, R12
	MOVV	0(R12), R4
	JAL	nj_unsetenv(SB)
	MOVV	0(R3), R1
	MOVV	8(R3), R12
	MOVV	R12, R3
	RET

// syscall passes argset {uintptr *args, uintptr retval}. On -1
// return the calling thread's errno in retval.

#define CRED_ENTER \
	MOVV	R3, R12; \
	ADDV	$-64, R3, R13; \
	MOVV	$-16, R14; \
	AND	R14, R13, R3; \
	MOVV	R1, 0(R3); \
	MOVV	R12, 8(R3); \
	MOVV	R4, R12; \
	MOVV	R12, 32(R3); \
	MOVV	0(R12), R12

#define CRED_RETURN \
	MOVV	$0, R12; \
	BEQ	R4, R12, store; \
	JAL	nj___errno_location(SB); \
	MOVWU	0(R4), R4; \
store:	MOVV	32(R3), R12; \
	MOVV	R4, 8(R12); \
	MOVV	0(R3), R1; \
	MOVV	8(R3), R12; \
	MOVV	R12, R3; \
	RET

TEXT setegid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	JAL	nj_setegid(SB)
	CRED_RETURN

TEXT seteuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	JAL	nj_seteuid(SB)
	CRED_RETURN

TEXT setgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	JAL	nj_setgid(SB)
	CRED_RETURN

TEXT setgroups<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	JAL	nj_setgroups(SB)
	CRED_RETURN

TEXT setregid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	JAL	nj_setregid(SB)
	CRED_RETURN

TEXT setresgid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	MOVV	16(R12), R6
	JAL	nj_setresgid(SB)
	CRED_RETURN

TEXT setresuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	MOVV	16(R12), R6
	JAL	nj_setresuid(SB)
	CRED_RETURN

TEXT setreuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	MOVV	8(R12), R5
	JAL	nj_setreuid(SB)
	CRED_RETURN

TEXT setuid<>(SB),NOSPLIT|NOFRAME,$0
	CRED_ENTER
	MOVV	0(R12), R4
	JAL	nj_setuid(SB)
	CRED_RETURN
