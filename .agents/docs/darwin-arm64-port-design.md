# darwin/arm64 port: design

Status: approved 2026-12-30 with the recommended answers (sections 3.1-3.5 and 4). Base: faa2105.

## 1. Goal and scope

NyanJIT runs generated arm64 code in-process on macOS (darwin/arm64), with `CGO_ENABLED=0`. NyanVM is the first consumer. It runs the tests on dengaku.local (M1 Max, macOS 26.5.2, 16 KiB pages), which is reached over ssh and has no Go toolchain.

NyanVM uses:
- `compile.NewTarget` with `Architecture: "arm64"` and `TierBaseline`;
- `Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 2048}}`;
- `Template.Bytes`;
- `execution.NewArena` (64 MiB), with `Arena.BindAll` called from several goroutines (under its own mutex) while other threads run code from the same arena;
- `Code.Close`;
- its own trampoline (`bt/enter_arm64.s`), which enters the code through `Code.EntryAddress`, with pointer and 64-bit arguments only.

Out of scope:
- binaries signed with the hardened runtime (stage 3);
- darwin/amd64;
- iOS;
- system calls from generated code (`Syscall` keeps the Linux convention and stays `ContextExternal` only).

## 2. What exists today

- **The build works, but nothing runs.** `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...` and `go vet` already pass in both modules: every Linux file has a `!linux` stub. darwin therefore gets the stubs, and fails only at run time:
  - `NewArena` returns `ErrUnsupported` (`backend/execution/memory_unsupported.go:25`).
  - `Unit.Template` refuses native emission off Linux (`compile/backend_target.go:41`).
  - Foreign binds fail, because `foreignSupported()` is false (`backend/execution/code.go:287`).
- **There is no OS dimension** in `TargetSpec`, `abi.CallSpec` or `CodeOptions`. The host OS is read only by `runtime.GOOS != "linux"` checks: `compile/backend_target.go:18,41` and `backend/abi/preflight.go:10,31,101`.
- **The probe passed 4 of 4 cases** (`.agents-workspace/tmp/darwin-probe/`, run by NyanVM on the Mac): a cgo-free Go binary can reach libSystem through `cgo_import_dynamic` trampolines and `syscall.syscall`.
  1. `MAP_JIT`, written between `pthread_jit_write_protect_np(0)` and `(1)`, `sys_icache_invalidate`, then called on the writing thread;
  2. the same code called from a thread that never touched the protection;
  3. one thread rewriting code on the same page and on the next page while another thread ran code on that page: 70 M runs, about 100 k of them during write windows, 0 errors in 6 runs;
  4. plain mmap RW, then `mprotect` RX.

The full inventory of Linux-only files, with line references, is in `.agents-workspace/tmp/darwin-survey/survey.md` (a scratch file, not committed). The design below is drawn from it.

## 3. Decisions

### 3.1 Memory: keep the RW to RX scheme; MAP_JIT later

The arena already never writes a page that can be executing:
- `BindAll`, `Batch.Flush` and `BindIn` take pages from the free list, which no `Code` holds.
- They commit those pages RW, write and relocate the code, flush the I-cache, then seal the pages RX.
- A page shared with a closed neighbour stays RX until its last `Code` closes (`execution.go:16-18`, `batch.go:37-40`).

Probe case 4 proves this sequence on darwin. NyanVM thought it needs case 3, because several bodies share a page. But NyanJIT never writes into a page that already holds sealed code: every bind starts on fresh pages. So case 4 is enough for arenas.

| hook | darwin, stage 1 |
|---|---|
| `reserveArena` | mmap `PROT_NONE`, `MAP_PRIVATE\|MAP_ANON` |
| `commitPages` | mprotect RW |
| `makeExecutable` | `sys_icache_invalidate` (libSystem), then mprotect RX |
| `decommitPages` | mmap `MAP_FIXED\|MAP_PRIVATE\|MAP_ANON`, `PROT_NONE`, over the run |
| `mapCode`, `reserveCode`, `Scratch` | as Linux (mmap RW, then mprotect RX) |

Notes:
- **Decommit by a fixed remap.** On Linux, `MADV_DONTNEED` zero-fills anonymous pages. That gives a recommitted page zeros (arm64 UDF) outside the newly written bytes. On darwin, `MADV_DONTNEED` returns 0 but leaves the contents, and they are still there after recommit (NyanVM's probe 3, below). A fixed remap gives the Linux result on both points: the memory goes back to the system and the page reads as zero.
- **The whole sequence is measured.** NyanVM's probe 3 ran this table's sequence on the M1 Max, with Go 1.27.5, 3 runs, all passing:
  - 64 MiB `PROT_NONE`; one page made RW; code written; `sys_icache_invalidate` through `syscall.rawSyscall`; RX; the code run on another thread; a `MAP_FIXED` remap to `PROT_NONE`;
  - 20,000 reuses of one page, each with new code, while two goroutines ran code in both neighbouring pages, with SIGPROF on and GCs running;
  - every recommitted page read as zero;
  - 26-34 µs per cycle including the hand-over between threads, and 4,093 one-page binds at about 5 µs each.
- **I-cache.** `sys_icache_invalidate` is the documented interface and the probe proved it. The Linux path issues EL0 `DC CVAU`/`IC IVAU` (`call_linux_arm64.s:94`), and Apple's documents do not cover that, so darwin uses the libSystem call. It is reached through `syscall.rawSyscall`: no scheduler transition, one call per bind.
- **The page size is 16 KiB.** Every place already uses `pageSize()` (only the stub returns 4096), so nothing changes in the code. Each bind takes at least one 16 KiB page, so a 64 MiB arena holds 4,096 runs, a quarter of the 16,384 it holds with 4 KiB pages. NyanVM gets `ErrArenaFull` after a quarter as many `BindAll` calls. It may need a larger arena on darwin, which costs only address space, since pages are committed when they are taken.
- **`Madvise`** is not in std `syscall` on darwin. The darwin file does not need it once decommit is a remap.

`MAP_JIT` with `pthread_jit_write_protect_np` is needed only under the hardened runtime with the allow-jit entitlement (stage 3, section 5). It would cost more:
- a locked OS thread for every write window;
- a writer thread that cannot run generated code during its window. A generated signal handler could fault on that thread (NyanVM installs none on macOS).

### 3.2 Foreign entries: the darwin runtime's libc-call path, no fake cgo

- **Why Linux needs fake cgo.** On Linux, `Code.Call` of a Foreign entry and `CallForeign` go through `runtime.cgocall` onto the system stack, which requires `runtime.iscgo`. That is the reason for the fake cgo (`fakecgo_linux*`).
- **What darwin has instead.** The darwin runtime has its own transition for libSystem calls: `syscall.syscall` reaches `entersyscall` and `libcCall`, and `asmcgocall` runs the call on g0. That path works without `iscgo`. The symbols are push-linknamed for golang.org/x/sys (`syscall/syscall_darwin.go:380-456`).
- **How darwin uses it.** `callForeign` calls the existing `foreignThunk(frame)` through `syscall.syscall`, as a C function with one argument. The thunk keeps the argument loading, the D-register mirroring and the result pairs it already has. Its `_cgo_topofstack` adjustment does nothing without callbacks, and it links on darwin, because the runtime defines the symbol on every OS.
- **What changes.** `foreignSupported()` becomes true on darwin/arm64. `floatForeignC` takes the same route, one argument, in stage 2.
- **Side effects, accepted.** I read `runtime·syscallN_trampoline` (go1.27.4, `runtime/sys_darwin_arm64.s:484`).
  - It always calls `libc_error` after the call to read `errno`.
  - For 3, 4 or 6 arguments, it stores R2 or R3 at 0(RSP), in 16 bytes it reserved for itself. `syscall.syscall` passes 3, so this happens on every call, below the thunk's frame.
  - Neither touches state that NyanJIT owns.
- **X29.** The thunk opens no frame record of its own. It leaves X29 pointing at its caller's record, so the chain stays valid; generated code opens its own record.
- **The frame.** It is a local of `callForeign` on the goroutine stack. The stack cannot move while the goroutine is in a system call, as under `cgocall`.
- **NyanVM** does not use `Code.Call`. It needs only the bind gate. NyanJIT's own darwin tests use `Code.Call`.

**Update after stage 2.** Callbacks need `runtime.cgocall`: after a callback, the runtime leaves `m.incgo` set, and only `cgocall`'s caller clears it. Stage 2 therefore adds a darwin fake cgo. It is on by default, as on Linux; the user chose this on 2026-12-30. In the default build every C call, Foreign entries included, goes through `runtime.cgocall`. The libSystem path described above is what `-tags nyanjit_no_fakecgo` builds get, and there callbacks and the managed C bridges return `ErrUnsupported`.

**Foreign stack limit.** On Linux a Foreign frame may be up to 1 MiB (`code.go:266-270`), because it runs on the thread stack. On darwin, g0 of a thread that Go creates is its pthread stack, and the runtime keeps the default size (`runtime/os_darwin.go:236-241`), which is 512 KiB for secondary threads. `pthread_get_stacksize_np` reports 524 KiB on Go's threads (NyanVM's probe 3). The darwin limit is therefore 256 KiB, leaving the rest for the runtime and the probes. NyanVM uses 2048 bytes. Frames above 4096 bytes probe the stack at a 4 KiB stride, so they also hit darwin's 16 KiB guard page.

### 3.3 Apple's arm64 C rules

Apple's C calling rules differ from AAPCS64 (Linux) in these points:

| rule | NyanJIT today | darwin |
|---|---|---|
| X18 is reserved | never allocated; the trampolines do not touch it; `foreign` wrappers save and restore it, which is harmless | no change |
| the caller extends 8/16-bit arguments to 32 bits | arm64 extends signed narrow outbound C arguments nowhere (`compile/signed_words.go:38-51`); unsigned ones are already zero-extended | **stage 1: arm64 sign-extends 8/16-bit signed outbound C arguments on every OS** |
| stack arguments packed by natural alignment | arm64 C arity is at most 8 integer and 8 float words, so generated code passes no stack arguments | no change; callback decoding (stage 2) must follow Apple's packing |
| variadic arguments go on the stack | no variadic C calls on arm64 | document as unsupported on darwin |
| X29 always addresses a valid frame record | C frames on the platform stack keep the record; frameless leaves and tails leave X29 alone | no change; a darwin test walks the frame chain |
| red zone | NyanJIT never writes below SP | no change (Apple's documents give 128 bytes; unverified, and it does not matter here) |

**Recommended: extending on every OS.** AAPCS64 leaves the upper bits of a narrow argument unspecified, so extending them is valid on Linux too, at one `SXTB` or `SXTH` per such argument. This keeps arm64 one target with one listing, and needs no OS field.

Only arm64 listings with a call that passes a signed 8- or 16-bit word change. The jitbench harnesses use no `WordSigned` word at all (checked). The stage 1 differential reports how many varfuzz rows change. The rule is the one-line `signExtendsArgument` case that amd64 already has, and both tiers read it through `signedCallArguments`.

**Alternative: an OS dimension.** A `TargetSpec` field that selects Apple's rules, for example `OS string`, would be a new exported identifier. The only other rules it would carry are system calls and variadic calls, and neither is supported in-process. Not recommended.

### 3.4 The host gate

- `compile/backend_target.go` accepts darwin/arm64 as a native host.
- An empty `Architecture` on darwin/arm64 means `"arm64"`.
- `abi.PreflightCall` with an empty `Architecture` accepts darwin/arm64.
- Tests that check `runtime.GOOS == "linux"` to decide whether they can run code change to a helper that is true on linux and on darwin/arm64.

### 3.5 Host CPU features

`backend/cpuprofile` reads `golang.org/x/sys/cpu`. At the pinned v0.31.0, darwin/arm64 has no detection, so a darwin host profile (empty `Architecture`) has no LSE, CRC32 or other extensions. Detection through sysctl arrives in v0.42.0.

A bump is a dependency change, so it is stage 3 unless you want it earlier. NyanVM names `Architecture` explicitly and gets the baseline profile on both OSes.

## 4. Stage 1: NyanVM's milestone

Changes:
1. `backend/execution`:
   - `memory_darwin.go`, `memory_darwin_arm64.go` and the libSystem trampolines (section 3.1);
   - the arm64 call `.s` files built on linux or darwin;
   - darwin `foreign_*` and `scratch` files (section 3.2);
   - the stub constraints narrowed.
2. `compile/backend_target.go` and `backend/abi/preflight.go`: the host gate (section 3.4).
3. `compile/signed_words.go`: arm64 sign extension of narrow signed outbound C arguments (section 3.3), with a test.
4. Tests built for darwin:
   - `backend/execution`: `TestBindAllConcurrent`, the arena tests, the batch tests except Go-managed, `code_close_race`, `frame_pointer`, `native_words` and `finalizer`. On darwin, a `mach_vm_region` query takes the place of `/proc/self/maps`, so the no-W+X assertion still runs there.
     - It uses `mach_task_self_`, as the runtime does (`runtime/sys_darwin.go:602`).
     - Go has no test-only assembly, so its trampoline is an unexported function in the darwin production files, used only by tests.
   - `compile`: `TestArenaConcurrentBindings`, the call-entry tests, and a new test of NyanVM's shape. That test lowers a ContextForeign `abi.C` function with `StackPlatform`/2048, with pointer and 64-bit parameters, at both tiers. It binds it from several goroutines into a 64 MiB arena while other goroutines call earlier codes, through `Code.Call` and through a raw entry trampoline like NyanVM's. Then it closes everything and checks that the arena drains.
   - A darwin check that decommitted pages read as zero after recommit.
   - Page reuse: close a code, bind other code at the same address and run it on another thread, while neighbouring pages keep running. This is the test that would show a stale I-cache.
   - Raw templates: `NewTemplate(bytes, nil, nil, CodeOptions{}, goregister.Frame{})` and `CodeOptions{ABI: abi.C, StackBytes: n}`. NyanVM binds the first at start-up, and puts it before compiled bodies as filler. If that bind fails, NyanVM stays on its interpreter without saying so.
   - The deferred paths (item 5): each returns `ErrUnsupported` when bound.
5. Paths left for stage 2 fail when bound, not when called. `enterFloat`, `enterForeignFloat` and `enterResults` panic with `ErrUnsupported` in the `*_other.go` files. Their comment says `NewCode` rejects such hosts first, which stops being true once darwin/arm64 passes the host gate and `foreignSupported()` holds. On darwin/arm64, binding any of these returns `ErrUnsupported`:
   - float entries;
   - multi-result entries;
   - Go-managed binds;
   - `RegisterForeignCallback`.
6. Docs:
   - README's platform statements: darwin/arm64 is listed as experimental, for the stage 1 paths, and `ErrUnsupported`'s doc says what darwin does not support yet;
   - the `TargetSpec.Architecture` comment ("selects the Linux target");
   - `docs/fault-tables.md`, which says its handler protocol is Linux-only until stage 3;
   - a JOURNAL entry and TODO items for stages 2 and 3.

Delivery:
- `go test -c` binaries for darwin/arm64, with `CGO_ENABLED=0`, in a scratch folder under `.agents-workspace/tmp`;
- their sources (or the commit), the command lines, expected results and run times;
- each binary bounded with `-test.timeout`.

NyanVM reads them, runs them on the Mac and returns the full output and exit codes. Once the round passes, NyanVM gets either a scratch tree to use read-only through a `replace`, or a pushed commit, as you decide.

Gate on Linux: as for any compile change. That means vet (also for 386), the root, `compile`, `builder`, `integration` and `backend` suites, the arm64 and amd64 QEMU runs of the changed packages, and a listing differential on all six targets at both tiers. Only the narrow signed-argument calls on arm64 may change.

## 5. Later stages

- **Stage 2, Go-managed code and callbacks:**
  - `backend/goregister` on darwin: the moduledata mirrors should be OS-independent, but Mach-O text layout needs a darwin test first;
  - managed entries, multi-result and float entries;
  - a darwin fake cgo (libSystem imports, `__error`, no `setres*id`, darwin's TLS contract for `_cgo_init`) for `RegisterForeignCallback` and the managed C bridges;
  - callback argument decoding with Apple's stack packing.
- **Stage 3, the rest:**
  - the fault-table handler protocol for darwin in `docs/fault-tables.md`, and a darwin reference handler. darwin differs here: `si_addr` is at offset 24; `uc_mcontext` is a pointer, with X16 at +144 and PC at +272; `sigaction` must go through libSystem; SIGBUS and SIGSEGV must both be hooked.
  - hardened-runtime binaries (result, 2026-12-30: the `allow-unsigned-executable-memory` entitlement lets the mprotect scheme run, and `allow-jit` alone gets the process killed, so `MAP_JIT` was not needed). First try the `com.apple.security.cs.allow-unsigned-executable-memory` entitlement (unchecked, from NyanVM's memory of Apple's documents), which may permit the mprotect scheme there as well. Only if it does not, `MAP_JIT`. Whether `MAP_JIT` is chosen automatically (for example, when mprotect RX fails) or by an option is decided then; an option would be new API.
  - the x/sys bump for CPU features;
  - a README target table row and a darwin entry in `e2e/README.md`.

## 6. Risks

- **Mac access.** Every darwin result depends on NyanVM's runs on one Mac. There is no QEMU path for darwin and no CI.
- **Go runtime internals.** `syscall.syscall` reaching g0 depends on Go's darwin internals, as golang.org/x/sys/unix does too. A Go release that changes `libcCall` would break the Foreign path. The darwin tests catch that.
- **Arena capacity.** With 16 KiB pages, a 64 MiB arena holds a quarter as many binds (section 3.1). For NyanVM running bash, 968 binds with 2.7 MiB of code take 15.5 MiB, compared with 4.6 MiB on 4 KiB pages. NyanVM accepts this; packing its binds is its own work.
- **Async preemption and profiling signals in generated code.** darwin's `sigtramp` reloads g from TLS on every signal, so signals in generated code behave at least as on Linux. The concurrent tests run with the default preemption.
