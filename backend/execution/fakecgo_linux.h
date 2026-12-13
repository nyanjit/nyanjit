// Hook variables override the runtime and syscall packages' BSS symbols.
// The pthread key remains zero. There is no _cgo_bindm destructor.
#ifdef GOARCH_386
#define PTR 4
#else
#define PTR 8
#endif

GLOBL _cgo_init(SB), NOPTR, $PTR
DATA _cgo_init(SB)/PTR, $init<>(SB)
GLOBL _cgo_notify_runtime_init_done(SB), NOPTR, $PTR
DATA _cgo_notify_runtime_init_done(SB)/PTR, $notify<>(SB)
GLOBL _cgo_thread_start(SB), NOPTR, $PTR
DATA _cgo_thread_start(SB)/PTR, $start<>(SB)
GLOBL _cgo_pthread_key_created(SB), NOPTR, $PTR
DATA _cgo_pthread_key_created(SB)/PTR, $key<>(SB)
GLOBL key<>(SB), NOPTR, $PTR
GLOBL setg<>(SB), NOPTR, $PTR
GLOBL runtime·_cgo_setenv(SB), NOPTR, $PTR
DATA runtime·_cgo_setenv(SB)/PTR, $setenv<>(SB)
GLOBL runtime·_cgo_unsetenv(SB), NOPTR, $PTR
DATA runtime·_cgo_unsetenv(SB)/PTR, $unsetenv<>(SB)
GLOBL syscall·cgo_libc_setegid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setegid(SB)/PTR, $setegid<>(SB)
GLOBL syscall·cgo_libc_seteuid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_seteuid(SB)/PTR, $seteuid<>(SB)
GLOBL syscall·cgo_libc_setgid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setgid(SB)/PTR, $setgid<>(SB)
GLOBL syscall·cgo_libc_setgroups(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setgroups(SB)/PTR, $setgroups<>(SB)
GLOBL syscall·cgo_libc_setregid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setregid(SB)/PTR, $setregid<>(SB)
GLOBL syscall·cgo_libc_setresgid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setresgid(SB)/PTR, $setresgid<>(SB)
GLOBL syscall·cgo_libc_setresuid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setresuid(SB)/PTR, $setresuid<>(SB)
GLOBL syscall·cgo_libc_setreuid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setreuid(SB)/PTR, $setreuid<>(SB)
GLOBL syscall·cgo_libc_setuid(SB), NOPTR, $PTR
DATA syscall·cgo_libc_setuid(SB)/PTR, $setuid<>(SB)
