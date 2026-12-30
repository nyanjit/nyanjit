//go:build !cgo && !nyanjit_no_fakecgo

#include "textflag.h"

// The runtime/cgo hooks for darwin (fakecgo_darwin.go). They and the
// thread entry use the C ABI on system or pthread stacks, never touch X18
// (Apple's platform register), and open a frame record at their SP.

GLOBL _cgo_init(SB), NOPTR, $8
DATA _cgo_init(SB)/8, $init<>(SB)
GLOBL _cgo_notify_runtime_init_done(SB), NOPTR, $8
DATA _cgo_notify_runtime_init_done(SB)/8, $notify<>(SB)
GLOBL _cgo_thread_start(SB), NOPTR, $8
DATA _cgo_thread_start(SB)/8, $start<>(SB)
GLOBL _cgo_pthread_key_created(SB), NOPTR, $8
DATA _cgo_pthread_key_created(SB)/8, $key<>(SB)
GLOBL key<>(SB), NOPTR, $8
GLOBL setg<>(SB), NOPTR, $8
GLOBL runtime·_cgo_setenv(SB), NOPTR, $8
DATA runtime·_cgo_setenv(SB)/8, $setenv<>(SB)
GLOBL runtime·_cgo_unsetenv(SB), NOPTR, $8
DATA runtime·_cgo_unsetenv(SB)/8, $unsetenv<>(SB)

TEXT notify<>(SB),NOSPLIT|NOFRAME,$0
	RET

// _cgo_init(g, setg_gcc, NULL, NULL): rt0_go has set up g's TLS slot
// already (runtime.tlsinit), so only setg_gcc is kept, for new threads.
TEXT init<>(SB),NOSPLIT|NOFRAME,$0
	MOVD	R1, setg<>(SB)
	RET

// Copy ThreadStart {g, tls, fn} before the runtime reuses it. Frame
// slots 96..143 hold the argument, the copy, the stack size, pthread_t
// and a timespec, followed by pthread_attr_t (144, 64 bytes), all
// signals (208, a 32-bit sigset_t) and the old mask (216).

TEXT start<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$224, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R0, 96(RSP)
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
	MOVW	$-1, R0
	MOVW	R0, 208(RSP)
	MOVD	$3, R0	// SIG_SETMASK
	ADD	$208, RSP, R1
	ADD	$216, RSP, R2
	CALL	nj_pthread_sigmask(SB)
	CMPW	$0, R0
	BNE	fatal
	ADD	$144, RSP, R0
	CALL	nj_pthread_attr_init(SB)
	CMPW	$0, R0
	BNE	fatal
	ADD	$144, RSP, R0
	ADD	$112, RSP, R1
	CALL	nj_pthread_attr_getstacksize(SB)
	CMPW	$0, R0
	BNE	fatal
	// Leave g.stack.lo zero and set g.stack.hi to the size; mstart does
	// the rest.
	MOVD	104(RSP), R9
	MOVD	0(R9), R9
	MOVD	112(RSP), R0
	MOVD	R0, 8(R9)
	ADD	$144, RSP, R0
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
	CMPW	$35, R0	// EAGAIN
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
	MOVD	$3, R0	// SIG_SETMASK
	ADD	$216, RSP, R1
	MOVD	$0, R2
	CALL	nj_pthread_sigmask(SB)
	CMPW	$0, R0
	BNE	fatal
	LDP	0(RSP), (R29, R30)
	ADD	$224, RSP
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

// setenv and unsetenv take {name, value} and {name}.

TEXT setenv<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$16, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	R0, R9
	MOVD	0(R9), R0
	MOVD	8(R9), R1
	MOVD	$1, R2
	CALL	nj_setenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$16, RSP
	RET

TEXT unsetenv<>(SB),NOSPLIT|NOFRAME,$0
	SUB	$16, RSP
	STP	(R29, R30), 0(RSP)
	MOVD	RSP, R29
	MOVD	0(R0), R0
	CALL	nj_unsetenv(SB)
	LDP	0(RSP), (R29, R30)
	ADD	$16, RSP
	RET
