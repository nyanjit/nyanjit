# NyanJIT

[![CI](https://github.com/nyanjit/nyanjit/actions/workflows/ci.yml/badge.svg)](https://github.com/nyanjit/nyanjit/actions/workflows/ci.yml)
[![Linux E2E](https://github.com/nyanjit/nyanjit/actions/workflows/e2e-linux.yml/badge.svg)](https://github.com/nyanjit/nyanjit/actions/workflows/e2e-linux.yml)

<img src="assets/nyanjit-logo-29x23-large.png" width="324" />

## What is NyanJIT

NyanJIT builds, compiles and runs native integer, floating point and SIMD code from Go without cgo. You describe a function with the `nyanjit.Builder`, or emit NyanJIT IR directly from your own front end. NyanJIT selects instructions, allocates registers, lays out and encodes the code, and gives you a callable function, an assembly listing or relocatable bytes.

Linux/amd64 and Linux/arm64 are the primary targets. Linux/386 (i686 + SSE2), Linux/riscv64, Linux/ppc64le (POWER8+, ELFv2) and Linux/loong64 (LA64 v1.0, optional LSX) have experimental backends with floating point arithmetic. The modules support Go 1.26 and 1.27, the managed-call path included (split prologues, Go calls of several result words, the write barrier and async-safe scopes are verified for both releases; other releases build, without them). Verified with Go 1.26.11 and 1.27.4; each release's later patch releases are accepted unchecked. Big-endian Linux/ppc64 is not supported: it builds, but reports the unsupported error like other unsupported platforms.

darwin/arm64 (macOS on Apple silicon, `CGO_ENABLED=0`) is experimental. It has the entry kinds of Linux/arm64: C ABI, `ContextGoManaged` and `ContextForeign` code, float words, Go entries of several results, `RegisterForeignCallback` and the C calls of Go-managed code. Code is written to pages mapped read-write and sealed read-execute with `mprotect`, without `MAP_JIT`. A binary signed with the hardened runtime needs the `com.apple.security.cs.allow-unsigned-executable-memory` entitlement. Without it, macOS kills the process the first time NyanJIT makes a page executable or runs code from it, so the program cannot catch the refusal and fall back. `com.apple.security.cs.allow-jit` alone does not suffice, because it covers only `MAP_JIT` memory. As on Linux, a build without cgo supplies the runtime's cgo hooks itself (see [Safety / trust model](#safety--trust-model)), so C calls run through `runtime.cgocall`; built with `nyanjit_no_fakecgo` and without cgo, C calls take the darwin runtime's libSystem call path instead, and `RegisterForeignCallback` and Go-managed C calls return `execution.ErrUnsupported`. Foreign code runs on the system stack, and its frame may be up to 256 KiB. arm64 code follows Apple's C rules on every OS (it sign-extends narrow signed C arguments, which AAPCS64 allows, and callbacks read stack arguments packed by their natural size and alignment), except that NyanJIT makes no variadic C calls, whose arguments Apple passes on the stack. `Syscall` keeps the Linux convention. Pages are 16 KiB, so each binding takes at least 16 KiB of an arena.

On darwin/arm64, [faulting accesses](docs/fault-tables.md) work with darwin's handler protocol ([darwin/arm64](docs/fault-tables.md#darwinarm64): `sigaction` through libSystem, both `SIGBUS` and `SIGSEGV`, darwin's signal frame), and the host CPU profile (an empty `TargetSpec.Architecture`) carries the extensions `golang.org/x/sys/cpu` reads from the `hw.optional` sysctls, LSE, LRCPC, CRC32, SHA-1, SHA-256, AES and PMULL on every Apple M-series core. There is no CI for darwin: its tests are built for darwin/arm64 and run by hand on a Mac ([e2e notes](e2e/README.md#darwinarm64)). As on Linux, a darwin program that links both NyanJIT and purego, directly or through a dependency, fails to link with "duplicated definition of symbol _cgo_init" (each supplies the runtime's cgo hooks) unless it builds with `-tags nyanjit_no_fakecgo`, which keeps NyanJIT's C calls but drops its callbacks (see [Safety / trust model](#safety--trust-model)).

| Platform | Status | Runs generated code |
| --- | --- | --- |
| Linux/amd64, Linux/arm64 | primary | yes |
| Linux/386 (i686 + SSE2), riscv64, ppc64le (POWER8+, ELFv2), loong64 (LA64 v1.0) | experimental | yes |
| darwin/arm64 (`CGO_ENABLED=0`) | experimental, no CI | yes: the entry kinds of Linux/arm64, callbacks, fault tables and host CPU detection; not `Syscall` or variadic C calls; hardened-runtime binaries need the `allow-unsigned-executable-memory` entitlement; with purego linked, only with `-tags nyanjit_no_fakecgo` |
| Linux/ppc64 (big-endian), every other OS and architecture | unsupported | no: builds, and returns `ErrUnsupported` |

## Design

NyanJIT is meant to be embedded: as a JIT in an interpreter, query engine, emulator or codec, and as the native back end of other IR-to-native projects. The public API follows from that.

- **Pure Go, explicit effects.** There is no cgo and no patched toolchain. Generated code calls C, Go and system calls directly, and every call carries an explicit description of the registers, memory and stack it touches. Managed frames are registered with the Go runtime, so Go callees can grow the stack, run the GC and unwind panics.
- **An immutable program is the unit of work.** `Finish` (or `ir.Seal`) validates a program once and returns an immutable `*ir.SealedProgram` together with its analyses. Every later step can trust it without copying or validating it again, and the same program can be compiled concurrently for different targets.
- **Lower once, take what you need.** `compile.Lower` selects, allocates and lays out a function once. The report, the listing and the encoded template are all lazy views of that one result. A listing describes exactly the bytes the template encodes, and asking for a report never encodes anything.
- **A shared, reentrant `Target`.** `compile.NewTarget` resolves the target once (architecture, CPU features, vector policy). A `compile.Target` holds the state that makes every lowering cheaper, such as a pool of reusable compilation buffers, and any number of goroutines share one. Without `Harden`, the same program and function settings give identical output regardless of concurrency or compilation history. `Harden` deliberately randomizes each lowering.
- **No SSA construction for the client, SSA-friendly inside.** Values are defined once and are usable in every block their definition dominates. In the Builder, values that differ by path merge through scoped `Var`s, so front ends never write phis. The baseline engine, which both tiers use, keeps them in homes cached in registers and builds no SSA at all; only the SSA pipeline, which the optimized tier keeps for programs with vector operations and for programs the engine refuses, promotes them to SSA values. Raw IR (`ir.ProgramBuilder`) keeps SSA block parameters, so an SSA front end can map phis directly onto them.
- **Layered, public building blocks.** Everything shared between packages is a designed public API: there are no `internal/` packages. The lower layers, from ABIs and CPU profiles to encoders, the machine instruction stream, register allocation and executable memory, form a separate module, `nyanjit/backend`, that does not depend on NyanJIT's IR. Measurement and checking tools live under `instrument/`.
- **One name, one home.** Each type and constant is defined in exactly one package. The root package holds the Builder, its `Data` views and a one-shot `Compile`.

## Getting started

```sh
go get github.com/nyanjit/nyanjit
```

```go
package main

import (
    "fmt"
    "log"

    "github.com/nyanjit/nyanjit"
    "github.com/nyanjit/nyanjit/backend/abi"
    "github.com/nyanjit/nyanjit/compile"
)

func main() {
    b := nyanjit.NewBuilder()
    b.Return(b.Add(b.ParamNative(), b.ParamNative()))
    program, err := b.Finish()
    if err != nil { log.Fatal(err) }

    code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C})
    if err != nil { log.Fatal(err) }
    defer code.Close()

    result, err := code.Call(20, 22)
    if err != nil { log.Fatal(err) }
    fmt.Println(result) // 42
}
```

`nyanjit.Compile(program, spec, f)` lowers the program and binds it into executable memory. It uses the shared `Target` for the spec, so repeated calls benefit from the cached target state too.

### Examples

| Example | Run | Shows |
| --- | --- | --- |
| [add](examples/add/main.go) | `go run ./examples/add` | Builder, compilation, and `Code.Call`. |
| [sha256](examples/sha256/main.go) | `go run ./examples/sha256` | Four independent SHA-256 messages in portable SIMD lanes; native SSE2/NEON/LSX shifts and rotations. |
| [vectors](examples/vectors/main.go) | `go run ./examples/vectors` | AXPY over `int16` slices in `Vec(8, 16)` lanes with a scalar tail, compiled with `VectorsAuto` and `VectorsOff`: equal results, each operation's lowering class and the host's vector instructions. |
| [scopes](examples/scopes/main.go) | `go run ./examples/scopes` | `Enter`/`Leave`, temporary lifetimes, and exporting a value. |
| [aggregates](examples/aggregates) | `go run ./examples/aggregates` | Struct, array and slice parameters through `Data` views. |
| [dctlogo](examples/dctlogo/main.go) | `go run ./examples/dctlogo` | Generated FP64 inverse DCT with square root, cosine, and nested loops. |
| [elfwrite](examples/elfwrite/main.go) | `go run ./examples/elfwrite /tmp/elfwrite` | A standalone Linux ELF and assembly listing. |
| [snake](examples/snake/main.go) | `go run ./examples/snake` | Game rules built with labels and predicates. |
| [snake_termbox](examples/snake_termbox/main.go) | `go -C examples/snake_termbox run .` | Interactive rendering and managed Go ABI calls (Linux amd64, arm64 and riscv64). |
| [stackvm](examples/stackvm/main.go) | `go run ./examples/stackvm` | One stack bytecode and interpreter with backend (`-alloc online` or `batch`) and SSA IR (`-frontend ir`) compilers; `-S -arch riscv64` prints a listing. Unsigned `Div` returns zero for a zero divisor. |
| [barriers](examples/barriers/main.go) | `go run ./examples/barriers` | `machine.OpBarrier` guarantees and each target's `Policy.Barrier`: a bounds-checked lookup hardened with speculation barriers (`Func.Harden`), and a store-buffering litmus test that `BarrierMemory` forbids. |
| [writebarrier](examples/writebarrier/main.go) | `go run -tags nyanjit_go_write_barrier ./examples/writebarrier` | `StorePointer` in a `ContextGoManaged` function reversing a Go linked list while the collector runs; every node survives, and `-plain` (`Store64`) loses nodes. Linux amd64 and arm64, Go 1.26 or 1.27. |
| [preemption](examples/preemption/main.go) | `go run ./examples/preemption` | A call-free spin loop in `Enter(builder.AsyncSafe)` that the runtime preempts under `GOMAXPROCS(1)`, so another goroutine and `runtime.GC` run; `-control` shows the unmarked loop never returning. Go 1.26 or 1.27. |
| [checkpoints](examples/checkpoints/main.go) | `go run ./examples/checkpoints` | `Checkpoint` and `Resume` as setjmp/longjmp: an error escape from deep recursion of generated C functions, with a key loaded from a per-process secret. |
| [unwind](examples/unwind/main.go) | `go run ./examples/unwind` | `Unit.FrameTable` rows interleaved with the listing, and the `.eh_frame` CIE and FDE instructions they encode to; `-arch` selects any of the six targets. |

`snake_termbox` is a separate module, keeping `termbox-go` out of the library module. `stackvm` belongs to the root module so both compilation paths share its programs, tests and benchmarks.

## Comparison with other projects

| Project | Main focus | Difference here |
| --- | --- | --- |
| [gojit](https://github.com/nelhage/gojit) | Hack-day amd64 JIT toolkit: RWX memory, a minimal assembler, and a Brainfuck JIT | Callers write amd64 instructions themselves; there is no IR, instruction selection, or register allocation. Code goes into a read-write-execute `mmap` region. A Go assembly trampoline jumps into it on the goroutine stack, or a cgo path calls it with the C ABI. `BuildTo` hands the code a pointer to the Go argument frame. It is tested only on amd64. NyanJIT builds target-independent IR, allocates registers, emits for six architectures, and seals code read-execute before running it. |
| [aabalke/gojit](https://github.com/aabalke/gojit) | Revival of nelhage/gojit for Go 1.17+ on amd64; used by the [guac](https://github.com/aabalke/guac) GB/GBA/NDS emulator, whose author reports a 2–4× CPU speedup | Callers still emit amd64 machine code themselves. Code runs on the goroutine stack behind a Go assembly trampoline. `CallFunc` reaches Go by jumping to a `gocall` label inside that trampoline, so the garbage collector and stack growth see a valid Go frame. NyanJIT emits Go calls itself from target-independent IR on six architectures. Go-managed frames are registered with the runtime, so callees may grow the stack and run the GC. |
| [go-jit](https://github.com/goccy/go-jit) | cgo bindings to a vendored GNU libjit (archived, work in progress) | Typed builder calls map one-to-one onto libjit. libjit performs its own optimization, register allocation, and code generation for x86-64, x86, and ARM, with an interpreter fallback. Compiled functions run through cgo; Go callbacks re-enter Go through cgo `crosscall2`. NyanJIT is pure Go with no C toolchain. Its own selection and allocation passes take an inspectable IR snapshot, and calls carry explicit clobber and effect descriptions. |
| [jit-compiler](https://github.com/bspaans/jit-compiler) | Experimental compiler from a small Go/C-like language to x86-64 | Parsed source (integers, `float64`, arrays, structs, `if`/`while`, calls, syscalls) is lowered through its own IR and x86-64 encoder with the System V ABI. Its register allocator "works until you run out of registers", and there is no stack allocation. NyanJIT has no surface language. It spills under pressure and lowers one IR to six architectures. |
| [cel-go `jit`](https://pkg.go.dev/github.com/taichimaeda/cel-go/jit) | Native evaluation of boolean CEL expressions (a fork of cel-go) | A checked CEL AST is translated to three-address IR, given linear-scan register allocation, and rewritten with spill loads and stores. It is then emitted as amd64 code and called as `func(unsafe.Pointer) bool` on a typed activation struct. NyanJIT is a general-purpose builder with labeled control flow, scopes and variables, calls, and SIMD, and it targets six architectures. |
| [sonic](https://github.com/bytedance/sonic) | JSON encoder and decoder specialized per Go type | Codec programs are assembled for amd64 with [golang-asm](https://github.com/twitchyliquid64/golang-asm), the Go toolchain's assembler as a library. They are installed through sonic's `loader`, which registers code with function metadata and stack maps for arguments and locals in Go's module data. `Pretouch` hides first-use compilation latency. NyanJIT's `goregister` also registers frames with the runtime, but requires pointer-free values. Its code comes from instruction selection and register allocation over a general IR rather than a fixed codec template. |
| [memcp](https://github.com/launix-de/memcp) | In-memory SQL database whose Scheme procedures and query plans can be compiled to native code (experimental) | A generator (`jitgen`) produces shared emitters. Each amd64, arm64, or riscv64 backend performs instruction selection and register assignment, keeping persistent register homes across control-flow paths and Go-call boundaries. Code is written straight into executable memory. The JIT needs a patched Go toolchain (`GOEXPERIMENT=jit` with a `runtime/jit` fork for foreign frames); otherwise memcp interprets. NyanJIT builds with the stock toolchain. Its variable homes follow lexical scopes, and it compiles a caller-built IR rather than a Scheme dialect. |
| [musql](https://github.com/samyfodil/musql) | Pure-Go SQLite-compatible database with columnar storage and a JIT | `internal/jit` compiles SQLite-style VDBE bytecode and columnar scan filters to amd64 and arm64, with SSE/AVX2/NEON variants and its own register allocator. Execution enters native code at any program counter and falls back to the interpreter for instructions it cannot compile. NyanJIT is not tied to one bytecode. It compiles a whole program or rejects it with an error, and has no interpreter fallback. |
| [riscv-emu-golang](https://github.com/glycerine/riscv-emu-golang) | Pure-Go RISC-V (RV64GC) emulator with a dynamic binary translator | Guest RISC-V code is translated to amd64 or arm64 at runtime; the author reports about an 8× speedup over its interpreter. Its `abjit` trampoline follows aabalke/gojit to call Go without cgo. NyanJIT is a general code generator rather than a guest-to-host translator, and it lowers one IR to six host architectures. |
| [wazero](https://github.com/wazero/wazero) | WebAssembly runtime; its optimizing engine (wazevo) compiles whole modules before execution | wazevo translates Wasm into an SSA IR with block parameters and runs CFG passes. It lowers to amd64/arm64 and allocates registers with function-wide liveness analysis, placing spills at the common ancestor of reloads. Code runs on a wazero-managed stack and leaves through exit codes for host calls, memory growth, and stack growth. NyanJIT never builds SSA itself, but its IR is SSA-friendly: values are usable wherever their definition dominates, and raw IR merges through block parameters as in wazevo (Builder programs merge through Vars). It allocates per block, with edge arguments and scope-lifetime variable homes instead of global liveness. Go-ABI code runs on the goroutine stack, and managed frames are registered with the runtime. |
| [wago](https://github.com/wago-org/wago) | Pure-Go WebAssembly runtime with a single-pass compiler | Code generation and register allocation are fused into one forward pass over a symbolic value stack, following WARP's Valent-Block technique. Control-flow joins agree on frame slots, and there is no IR on the production path. Code runs on an off-heap execution stack, and synchronous host calls yield back to Go. NyanJIT keeps a reusable IR snapshot and separate selection, allocation, and emission passes across six architectures. Its code calls C, Go, and syscalls directly with explicit call effects. |
| [go-xla](https://github.com/gomlx/go-xla) | Go bindings for OpenXLA StableHLO and PJRT | Programs are tensor dataflow graphs built as StableHLO. A dynamically loaded PJRT plugin compiles them with XLA for a CPU, GPU, or TPU, and data moves through host and device buffers. NyanJIT compiles scalar and SIMD instruction streams to host machine code that runs in-process on Go memory. |

Related projects outside the table: [frugal](https://github.com/cloudwego/frugal) had a Thrift codec JIT, disabled by default in v0.2.4 and removed in v0.3.0. [goloader](https://github.com/eh-steve/goloader) compiles Go source with a patched compiler and links the objects into the running process; this is runtime loading, not instruction-level code generation. [wasmtime-go](https://github.com/bytecodealliance/wasmtime-go) and [wasmer-go](https://github.com/wasmerio/wasmer-go) reach Rust JIT backends (Cranelift; Singlepass, Cranelift, or LLVM) through cgo.

## JIT concepts

The Builder describes values and control flow independently of the target machine. `Finish` validates the program and returns an immutable sealed program. Lowering follows **instruction selection → register allocation and spill scheduling → layout → byte or text assembly**. Selection may fold arithmetic into memory addresses, use immediates, or reuse arithmetic flags for a following branch. [The value and call reference](docs/virtual-register-design.md) describes lifetime rules, listings and ABI constraints.

Variable homes follow scope lifetimes; selected virtual values receive registers, spill slots or rematerialized constants. The spill scheduler preserves live values around fixed-register instructions and calls using their declared effects. Layout then resolves branches, pools and relocations before an assembler renders the instructions.

Native loads and stores require an address valid for the entire access, except that one guarded with `OnFault` may fault into a handler block ([Faulting accesses](#faulting-accesses)). `Store8` accepts 8-, 16-, 32- or 64-bit scalar values, `Store16` accepts 16- or 64-bit values, and `Store32` accepts 32- or 64-bit values; each stores only the low bytes. `Store64` accepts only 64-bit values. Cast other widths explicitly before a store; the same width rules apply to raw IR. `Load64` and `Store64` use the target's native word representation, while `LoadBits` and `StoreBits` are little-endian at every width, including 128 bits. `ReverseBytes(x)` reverses the byte order of a 16-, 32-, 64- or 128-bit value (`BSWAP`, `REV`, `rev8` with Zbb, `revb.*`); raw IR loads and stores may also be big-endian at every width. IR memory operations record byte order explicitly, so addressing selection cannot change it. Use `code.Call(execution.Words(&buffer[0])...)` for an output buffer, after ensuring it is nonempty: the argument frame keeps its memory alive, and heap objects do not move, so pinning is unnecessary.

`Prefetch(address, ir.PrefetchRead)` or `ir.PrefetchWrite` hints that an address will soon be read or written. It is only a hint: it never faults, even for nil or an unmapped address, has no effect on results, and takes no locality options. It stays in order with memory operations and is never removed. The instructions per target are in [the parity notes](docs/backend-parity.md#prefetch).

`Hint(ir.HintSpinPause)` emits the target's spin-wait hint at that point, for one poll of a spin loop such as PostgreSQL's `spin_delay`: PAUSE on amd64 and 386, ISB on arm64, `pause` on riscv64, `ibar 0` on loong64 and `or 27,27,27` on ppc64le. `Hint(ir.HintNop)` emits the target's no-op. A hint changes no register, flag or memory and orders no memory. It is never removed or moved across memory operations or calls. The instructions per target are in [the parity notes](docs/backend-parity.md#hints).

`AtomicLoad(address, bits)`, `AtomicStore`, `AtomicAdd`, `AtomicAnd`, `AtomicOr`, `AtomicXor`, `AtomicSwap` and `AtomicCompareSwap(address, expected, replacement)` are sequentially consistent atomics of 8, 16, 32 or 64 bits, as Go's `sync/atomic` is, on every target and at both tiers; `Fence()` is a sequentially consistent fence. `AtomicLoadOrder(address, bits, ir.MemoryOrderAcquire)`, `AtomicStoreOrder(address, value, ir.MemoryOrderRelease)` and `FenceOrder(ir.MemoryOrderAcquire)` or `FenceOrder(ir.MemoryOrderStoreStore)` are the one-way orders, for code such as a lifter of x86 memory accesses: on arm64 they are LDAPR (LDAR without `lrcpc`), STLR, `DMB ISHLD` and `DMB ISHST`, and on x86 plain moves and no instruction (see [ir.md](./docs/ir.md)). Loads and read-modify-write operations return the old value, zero-extended; stores and fences return no value. They order plain loads and stores around them, so generated code and Go code can share memory through them. The address must be naturally aligned (see [Safety / trust model](#safety--trust-model)). Like calls, atomics expire indexed Data views.

### Lowering examples

Each row starts with `b := nyanjit.NewBuilder()` and uses the default `abi.StackNoUse` policy. The listings were generated on a 64-bit host with explicit `amd64` and `arm64` targets and byte offsets omitted. Both use destination-first syntax; amd64 uses Intel syntax, and ARM64 prefixes immediates with `#`. The C ABI supplies integer arguments in `RDI`, `RSI` and `RDX` on amd64 and `X0`, `X1` and `X2` on ARM64; results return in `RAX` and `X0`, respectively. Variables can occupy registers or spill slots; these examples fit in registers. Register choices can change as the allocator evolves.

| Example | Builder snippet | amd64 assembly | ARM64 assembly | Lowering |
| --- | --- | --- | --- | --- |
| Constant | `b.Return(b.Const(42))` | `mov EAX, 0x2a`<br>`ret` | `movz X0, #0x2a`<br>`ret` | amd64 uses a 32-bit move that zero-extends into RAX; ARM64 uses movz to place a 16-bit immediate in X0 and zero the other bits. |
| Integer addition | `x, y := b.Param(), b.Param()`<br>`b.Return(b.Add(x, y))` | `mov RAX, RDI`<br>`add RAX, RSI`<br>`ret` | `add X0, X0, X1`<br>`ret` | amd64 copies the first argument into RAX before a two-operand add. ARM64 uses a three-operand add and returns directly in X0. |
| Immediate addition | `x := b.Param()`<br>`b.Return(b.Add(x, b.Const(7)))` | `mov RAX, RDI`<br>`add RAX, 7`<br>`ret` | `add X0, X0, #7`<br>`ret` | The constant becomes an immediate operand on both targets. ARM64 can update the argument in its return register directly. |
| Mutable variable | `x := b.ParamNative()`<br>`v := b.Var(x)`<br>`b.Set(v, b.Add(b.Get(v), b.ConstNative(7)))`<br>`b.Return(b.Get(v))` | `add RDI, 7`<br>`mov RAX, RDI`<br>`ret` | `add X0, X0, #7`<br>`ret` | The variable stays in RDI on amd64 and X0 on ARM64. Get and Set need no separate copies for this update; ARM64 returns directly from its register home. |
| Snapshot before Set | `x := b.ParamNative()`<br>`v := b.Var(x)`<br>`before := b.Get(v)`<br>`b.Set(v, b.Add(before, b.ConstNative(7)))`<br>`b.Return(b.Add(before, b.Get(v)))` | `mov RAX, RDI`<br>`add RAX, 7`<br>`mov RCX, RDI`<br>`mov RDI, RAX`<br>`mov RAX, RCX`<br>`add RAX, RDI`<br>`ret` | `add X1, X0, #7`<br>`mov X2, X0`<br>`mov X0, X1`<br>`add X2, X2, X0`<br>`mov X0, X2`<br>`ret` | The old snapshot is preserved in RCX on amd64 and X2 on ARM64 before Set replaces the variable's home; the result is `2*x + 7`. |
| Increment | `x := b.Param()`<br>`b.Return(b.Add(x, b.Const(1)))` | `mov RAX, RDI`<br>`inc RAX`<br>`ret` | `add X0, X0, #1`<br>`ret` | amd64 selects inc. ARM64 uses add with immediate 1; it has no dedicated increment instruction. |
| Scaled expression | `base, index := b.Param(), b.Param()`<br>`b.Return(base.Add(index.MulConst(8)).Add(b.Literal(16)))` | `lea RAX, [RDI + RSI*8 + 16]`<br>`ret` | `add X0, X0, X1, lsl #3`<br>`add X0, X0, #16`<br>`ret` | amd64 combines the whole expression into lea. ARM64 folds the scale into a shifted-register add, then adds the displacement separately. |
| Folded memory address | `base, index := b.Param(), b.Param()`<br>`b.Return(b.Load64(base.Add(index.MulConst(8)).Add(b.Literal(16))))` | `mov RAX, qword ptr [RDI + RSI*8 + 16]`<br>`ret` | `add X0, X0, X1, lsl #3`<br>`ldr X0, [X0, #16]`<br>`ret` | amd64 folds base, scaled index and displacement into one load. ARM64 computes base + (index << 3) first, then uses ldr with displacement 16. |
| Conditional selection | `condition, x, y := b.Param(), b.Param(), b.Param()`<br>`b.Return(b.Select(condition, x, y))` | `mov RAX, RDX`<br>`test RDI, RDI`<br>`cmovne RAX, RSI`<br>`ret` | `cmp X0, #0`<br>`csel X0, X1, X2, ne`<br>`ret` | A nonzero condition selects x: test/cmovne on amd64, cmp/csel on ARM64. Both avoid a branch. |
| Scope export | `x := b.ParamNative()`<br>`b.Enter()`<br>`shifted := b.Add(x, b.ConstNative(2))`<br>`scaled := b.Mul(shifted, b.ConstNative(3))`<br>`b.Leave(scaled)`<br>`b.Return(b.Add(scaled, x))` | `mov RAX, RDI`<br>`add RAX, 2`<br>`mov ECX, 0x3`<br>`imul RAX, RCX`<br>`add RAX, RDI`<br>`ret` | `add X1, X0, #2`<br>`movz X2, #0x3`<br>`mul X1, X1, X2`<br>`add X1, X1, X0`<br>`mov X0, X1`<br>`ret` | Enter and Leave control value lifetimes without adding scope instructions. ARM64 uses separate destination and source operands for arithmetic. |
| FP64 addition | `x, y := b.ParamBits(64), b.ParamBits(64)`<br>`b.Return(b.FAdd(x, y))` | `movq xmm3, RDI`<br>`movq xmm4, RSI`<br>`addsd xmm3, xmm4`<br>`movq RAX, xmm3`<br>`ret` | `fmov D0, X0`<br>`fmov D1, X1`<br>`fadd D0, D0, D1`<br>`fmov X0, D0`<br>`ret` | Integer-register bit patterns move through XMM registers on amd64 and D registers on ARM64 for arithmetic, then return through an integer register. |

See [Advanced usage](#advanced-usage) for generating these listings and inspecting reports.

### Values

Values are typed: integers of 8–128 bits, IEEE 754 bit patterns, vectors and masks. Values from different builders cannot mix. An arithmetic expression such as `base.Add(index.MulConst(8))` is materialized at its use, so the target can choose instructions and addressing modes.

`ParamNative` declares a native-width entry parameter; `ParamBits` chooses an explicit scalar width. Both are unsigned integer words of the entry's `abi.Signature`; `ParamWord(abi.Word{Kind, Bits})` declares a parameter of another kind (`abi.WordSigned`, `abi.WordFloat` or `abi.WordPointer`), and `Results(words...)` declares the result words before the first `Return` (see [Call boundaries](#call-boundaries-signatures)). Loads, stores and calls are ordered operations. Struct, array and slice parameters have typed `Data` views; see [Struct, array and slice parameters](#struct-array-and-slice-parameters).

### Labels and blocks

Labels and blocks define control flow. The function starts in an implicit entry block. `NewLabel` may be called before or after entry instructions. `Bind(label)` starts a block; if the current block is still open and nonempty, it supplies an implicit jump to the label. `Jump(label)` ends the current block. `Branch(p, label)` continues at the label when `p` holds; otherwise execution continues after the call, in a new block. A two-way branch is `Branch(p, a)` followed by `Jump(c)`, which lowers to one conditional branch. An empty predicate makes `Branch` an unconditional jump. `Switch(selector, cases, otherwise)` ends the block with a bounded multi-way jump: a selector below `len(cases)`, compared unsigned, continues at `cases[selector]`, and any other value at `otherwise`; labels may repeat, and each case counts as one predicate node. There are no label addresses or computed jumps: threaded interpreter dispatch is a `Switch` at the end of each handler. Labels take no parameters. In a function with parameters, no edge may return to the entry block: a label bound before the first instruction is the entry label, so a loop that jumps back to it makes `Finish` fail. Read the parameters first, then bind the loop header.

A Label belongs to the Builder that created it and to the scope that was current at `NewLabel`; edges may target only labels of the current scope. The zero `Label` is invalid, and a Label of another Builder, including one from an earlier run of a generator, is rejected with an error wrapping `compile.ErrInvalidFunction`.

A value is usable in every block its definition dominates, so it needs no plumbing through the blocks between. Values that differ by path merge through Vars (below). `Finish` checks dominance and returns an `*ir.ValidationError` for a use its definition does not dominate.

Signed `max(x, y)` at native integer width, with a Var carrying the result. `x` and `y` are defined in the entry block, which dominates both arms:

```go
b := nyanjit.NewBuilder()
x, y := b.ParamNative(), b.ParamNative()
r := b.Var(y)
pickX, done := b.NewLabel(), b.NewLabel()
b.Branch(b.Compare(x, ir.BranchGreater, y), pickX)
b.Jump(done)
b.Bind(pickX)
b.Set(r, x) // x dominates this block
b.Bind(done) // implicit edge from the open block
b.Return(b.Get(r))
program, err := b.Finish()
```

### Variables

Variables from `Var(initial)` hold mutable state for the lifetime of their scope. `Get(v)` reads a snapshot, and `Set(v, value)` replaces the stored value without changing earlier snapshots; the value must have the variable's type. A variable behaves as one home for its whole scope; the SSA pipeline may promote it to SSA values, and the baseline engine keeps it in a register or spill slot. Declare variables in their scope's entry sequence, before its first `Jump`, `Branch` or `Return`.

`nyanjit.ValueCell(b, &v)` and `nyanjit.SliceCell(b, s)` capture Go memory for read-only access without copying it, and return `Data` views like those of `ValueParam` and `SliceParam` (see [Struct, array and slice parameters](#struct-array-and-slice-parameters)) whose addresses are compiled in instead of passed. `ValueCell` takes a pointer-free scalar, struct or array, as `StackData` does. `SliceCell` takes the element types `SliceParam` does; its `Len` is the captured length, and `Index` checks bounds against it. `Store` on either view, or on any view derived from it, is rejected. Both pin the memory they capture and register its release as a Finalizer on the program, so there is nothing to unpin: the pins end when the last `Code` built from the program is closed, however many Units, Templates and Codes the program was lowered and bound into, and a later `Bind` returns `execution.ErrClosed`. A program that is never bound keeps its pins until it, and everything lowered from it, becomes unreachable. Go code must not write the captured memory while generated code may read it. The views load each field at its natural Go alignment, as for `ValueParam`. `builder.ValueCell` and `builder.SliceCell` are the same constructors on `builder.Builder`, returning an error; a copy of a `builder.Builder` pins the captured memory again for its own program.

For example, this function reads an indexed element and adds a captured value, using the imports from the getting-started example:

```go
values := []uint32{10, 20, 30}
offset := uint32(7)
b := nyanjit.NewBuilder()
index := b.ParamNative()
outOfBounds := b.NewLabel()
value := nyanjit.SliceCell(b, values).Index(index, outOfBounds).Load()
b.Return(b.CastNative(b.Add(value, nyanjit.ValueCell(b, &offset).Load())))
b.Bind(outOfBounds)
b.Return(b.ConstNative(0))
program, err := b.Finish()
if err != nil { log.Fatal(err) }

code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C})
if err != nil { log.Fatal(err) }
defer code.Close() // also unpins values and offset
result, err := code.Call(1)
if err != nil { log.Fatal(err) }
fmt.Println(result) // 27; an out-of-bounds index returns 0
```

A loop with variables, summing 1 through `n` for nonnegative `n`:

```go
b := nyanjit.NewBuilder()
n := b.ParamNative()
acc, i := b.Var(b.ConstNative(0)), b.Var(n)
loop, done := b.NewLabel(), b.NewLabel()
b.Bind(loop)
b.Branch(b.IsZero(b.Get(i)), done) // false falls through to the body
b.Set(acc, b.Add(b.Get(acc), b.Get(i)))
b.Set(i, b.Sub(b.Get(i), b.ConstNative(1)))
b.Jump(loop)
b.Bind(done)
b.Return(b.Get(acc))
program, err := b.Finish()
```

`Bind(loop)` supplies an implicit edge from the entry code to the loop header, so no initial `Jump(loop)` is needed. Vars are the Builder's only way to carry loop state and to merge values that differ by path. A front end that already has SSA form with phis can emit raw IR with `ir.ProgramBuilder` instead, whose blocks take parameters (see [Emitting IR directly](#emitting-ir-directly)). See [examples/add](examples/add/main.go) for a runnable Builder example.

### Scopes

Scopes from `Enter` and `Leave` bound the lifetimes of variables and values. `Enter` opens a nested scope; `Leave(v...)` exports the listed values to the parent scope. Other values created inside the scope expire at `Leave`. Variables from outer scopes remain accessible inside nested scopes; inner variables expire at `Leave`. Branches cannot skip a scope boundary. Scopes are optional: root-scope labels describe any control-flow graph.

```go
b := nyanjit.NewBuilder()
x := b.ParamNative()
b.Enter()
shifted := b.Add(x, b.ConstNative(2))
scaled := b.Mul(shifted, b.ConstNative(3))
b.Leave(scaled) // export scaled; shifted and the constants expire
b.Return(b.Add(scaled, x)) // (x + 2) * 3 + x
program, err := b.Finish()
```

Using `shifted` after `Leave` makes `Finish` return an `*ir.ValidationError`. Call `Leave()` without arguments when no local values need to survive. For nested scopes, export a value at each boundary it must cross. When the entered scope contains a jump or branch, `Enter` also terminates the preceding block; a scope containing only straight-line code stays in the same block. Run `go run ./examples/scopes` for the complete example.

### Predicates

Predicates combine comparisons with `And`, `Or` and `Not` with no depth limit. `Branch` rejects predicates above `ir.MaxPredicateNodes` (16,384) expanded nodes, counting each use of a shared subtree; `Finish` then returns a `LimitError` with `Kind` `LimitPredicateNodes`.

`Compare`, `CompareImmediate` and `IsZero` build conditions for `Branch`. Predicate methods `And`, `Or` and `Not` compose them. `Branch` continues after the call when the predicate is false; follow it with `Jump` to select one of two labels.

`Overflow(v)` tests signed overflow of the `Add`, `Sub` or `Mul` that defined `v`: the exact result does not fit `v`'s width. It is built from ordinary operations and anchored to `v`, so a branch on it uses `JO` or `B.VS` when the target still holds the arithmetic's flags (amd64, arm64 and 386 sums and differences of 32 or 64 bits, amd64 64-bit and 386 32-bit products); `PredicateValue(b.Overflow(v), w)` is its value.

`CompareValue(x, condition, y)` returns the comparison as a value, 1 or 0 at the operands' width (64 bits for 128-bit operands); signed conditions compare at the operands' own width. `PredicateValue(p, bits)` turns any predicate, `And`/`Or`/`Not` trees included, into a 1 or 0 of `bits` (8, 16, 32 or 64) without a branch, evaluating every comparison. `Select(b.PredicateValue(p, 64), x, y)` is a branchless select; a select on a single comparison compiles to a compare and `CMOVcc`, `CSEL` or `isel` where the target has one.

### Arithmetic

Integer and floating point operations share `Value` handles. The operation determines how their bits are interpreted.

#### Integer widths and shifts

Integer values carry a width of 8, 16, 32, 64 or 128 bits, or are native: `ParamNative`, `ConstNative`, `CastNative` (and `ParamBits`, `ConstBits` and `CastUnsigned` with `ir.NativeWidth`) give values of the target's pointer width, which lowering resolves to 32 bits on 386 and 64 bits elsewhere, whatever host builds the program ([docs/ir.md §3.1](docs/ir.md#31-native-values)). Native values mix only with native values: `Add` of a native and a 64-bit value is rejected, so cast at the boundary. Addresses, `Symbol`, `StackData` addresses, `ReturnAddress`, `FrameAddress` and checkpoint operands are native; address operands also accept 64- and 32-bit values. A `ConstNative` value must fit 32 bits (as a zero or sign extension) to lower for 386. `Value.Bits()` is 0 for a native value; compare `Type()` with `ir.Native()`. Arithmetic wraps at the value width. Logical shifts return zero for counts of at least the width, and arithmetic right shifts fill with the sign bit. Rotations reduce the count modulo the width. The `*By` methods take a `Value` count.

`Mul` keeps the low half of a product. `MulHigh` and `MulHighSigned` return the high half of the full unsigned or signed double-width product of two integers of 8, 16, 32 or 64 bits; together with `Mul` they give the whole product.

#### Integer division

`Div` and `Rem` divide unsigned integers of 8, 16, 32 or 64 bits toward zero, and `DivSigned` and `RemSigned` signed ones; a signed remainder has the dividend's sign. No division traps by default: dividing by zero gives a quotient of 0 and a remainder equal to the dividend, and the signed `MIN / -1` gives `MIN` with remainder 0. `SetDivisionSemantics` changes that for later divisions, and `DivWith` and the other `...With` forms for one operation: `ir.DivisionAllOnes` gives an all-ones quotient for a zero divisor, as RISC-V does, and `ir.DivisionUnchecked` emits the bare instruction for front ends that have checked the divisor themselves; it may trap otherwise. 128-bit values have no division.

#### Inline functions

`Builder.Intrinsic` accepts a function ID from `backend/intrinsic` and its operands. Scalar math, carryless multiplication and [packed reciprocal estimates](docs/intrinsics.md#packed-estimates-and-register-clears) are available in every build. For explicit amd64 AVX register clears, use `VZeroUpper` and `VZeroAll`. Every build recognizes CRC32C and SHA-1/SHA-256 IDs. Lowering them requires `-tags nyanjit_crypto`. Use typed Builder methods for floating-point arithmetic, conversions and comparisons. The [intrinsic reference](docs/intrinsics.md) describes operand types, CPU features and fallback behavior.

#### Floating point arithmetic

Floating point values are IEEE 754 bit patterns in ordinary `Value`s. `Float32` and `Float64` create constants. `FAdd`, `FSub`, `FMul` and `FDiv` operate on two matching 32- or 64-bit values. Use `ParamBits(32)` or `ParamBits(64)` for inputs, pass their bits to `Code.Call`, and reinterpret the returned bits with `math.Float32frombits` or `math.Float64frombits`. By default, ABI boundaries pass these bit patterns as integers. For native floating-point parameters and results, declare `abi.WordFloat` words: `ParamWord` and `Results` for an entry, and the `abi.Signature` of `Call` for an outgoing call (see [Call boundaries](#call-boundaries-signatures)).

For example, with `math` and `github.com/nyanjit/nyanjit/backend/execution` added to the imports from the getting-started example:

```go
b := nyanjit.NewBuilder()
x, y := b.ParamBits(64), b.ParamBits(64)
b.Return(b.FAdd(x, y))
program, err := b.Finish()
if err != nil { log.Fatal(err) }

code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C})
if err != nil { log.Fatal(err) }
defer code.Close()

// Words splits each 64-bit argument (here float64) into two words on 32-bit hosts;
// CallPair and Wide return the 64-bit result portably.
lo, hi, err := code.CallPair(execution.Words(1.5, 2.25)...)
if err != nil { log.Fatal(err) }
fmt.Println(math.Float64frombits(execution.Wide(lo, hi))) // 3.75
```

`FMA(x, y, z)` requests a hardware-fused `x*y+z` with one rounding step. A deferred expression such as `x.FMul(y).FAdd(z)` is contracted to one FMA instruction when its multiply has one use and the CPU supports FMA; otherwise it remains a multiply followed by an add. Explicitly emitted `FMul` and `FAdd` keep separate rounding. Arithmetic follows the current CPU floating point environment.

`FCompare(x, condition, y)` compares two floats of the same width and returns 1 or 0 at that width; `FComparePredicate` gives the same comparison as a `Branch` predicate. The conditions are IEEE 754 relations: `ir.FloatEqual`, `ir.FloatLess` and the others are false when an operand is NaN, `ir.FloatNotEqual` is true then as Go's `!=` is, and each condition has its negation (`ir.FloatUnorderedGreaterEqual` for `FloatLess`) and `ir.FloatOrdered`/`ir.FloatUnordered` test for NaN.

`FNeg(x)` flips the sign bit and `FAbs(x)` clears it, and `FCopySign(x, y)` gives `x` with the sign of `y`. They are exact IEEE 754 sign operations that keep NaN payloads, built as `Xor`, `And` and `Or` with the sign mask; on values in floating-point registers selection keeps them there, as the target's sign instructions where it has them (x86 `XORPD`/`ANDPD`, arm64 `FNEG`/`FABS`, riscv64 `fsgnjn`/`fsgnjx`, ppc64le and loong64 `fneg`/`fabs`).

`FSqrt` uses hardware square root, and `FConvert(x, bits)` converts between binary32 and binary64. `FFromSigned(x, bits)` and `FFromUnsigned(x, bits)` convert a 32- or 64-bit integer to a float of `bits`, and `FToSigned(x, bits)` and `FToUnsigned(x, bits)` truncate a float toward zero to an integer of `bits`. A NaN or out-of-range value saturates by default (NaN gives 0); `SetConversionSemantics` or the `...With` forms choose the target's native result instead. The math API (`FSin`, `FCos`, `FTan`, `FAsin`, `FAcos`, `FAtan`, `FAtan2`, `FSinh`, `FCosh`, `FTanh` and their inverses, `FExp`, `FExp2`, `FExpm1`, `FLog`, `FLog2`, `FLog10`, `FLog1p`, `FPow`, `FCbrt`, `FHypot` and rounding functions) expands inline into portable algorithms and also composes deferred `Value` expressions. The expansions include full-range trigonometric argument reduction and special-value handling, and make no helper calls; their stack/workspace needs depend on register pressure. Binary32 inputs are widened for evaluation and rounded back to binary32.

Floating point arithmetic is emitted on all six targets:

- **386:** requires SSE2. Values stay in XMM registers, with integer words or pairs at ABI boundaries, and FP variables and label parameters can use XMM homes. Constants use a shared read-only pool whose absolute loads are rebased for each binding. Explicit FMA is unsupported (`ErrBackendLimit`). System calls are `INT 0x80` (see [FFI / system calls](#ffi--system-calls)).
- **amd64:** FMA requires FMA3. An explicit amd64 target uses baseline instructions; set `CPU: abi.CPUProfile{Extensions: []string{"fma"}}` to permit FMA3/AVX and multiply-add contraction.
- **ppc64le:** uses POWER8 instructions for FP32 and FP64, including single-precision FMA.
- **loong64:** uses baseline scalar FP and FMA, keeps values and variables in f8–f23, and loads shared literal pools with PCADDU12I + FLD.

`Report.FPStatusModified()` reports possible floating point status changes separately from integer flags, and `ClobberedFPRegisters()` lists the floating point registers the code modifies.

### Calling Go code from within

`CallGo(target, args...)` emits a call from generated code to a compatible Go function with scalar arguments and one integer result. `Call(abi.Go, target, sig, args...)` calls one with any words, including several results: a Go helper returning `(int64, error)` is `abi.Signature{Params: ..., Results: []abi.Word{i64, ptr, ptr}}` (an interface is two `WordPointer` words) and returns three `Value`s, which take Go's result registers, integer and pointer words from the first integer one, float words from the first FP one (on 386 its ABI0 stack slots). Strings, slices, interfaces and structs are their words in Go's register order (`execution.WordsOf`). A Go pointer a Go call returns stays in registers: lowering rejects one that is live across another call, stored without `StorePointer`, passed to C, or returned or passed at a word that is not a `WordPointer` ([docs/ir.md §4.6](docs/ir.md#46-calls-and-system-calls)). Several Go result words are verified for Go 1.26 and 1.27, like split prologues. Compile the caller with `Context: compile.ContextGoManaged`, `AssumePointerFree: true` and a platform stack policy. Binding registers the generated frame so Go callees can grow the stack, run GC and unwind panics.

Every `ContextGoManaged` function begins with Go's split prologue, as a compiled Go function does: it compares its frame with the goroutine's stack guard and, when the stack is too small, saves its register arguments in the caller's spill area, calls the runtime to grow the stack and starts again. Its frame therefore has no size limit of its own beyond `StackPolicy.BytesAvailable`, the 4,096 spill words and a 1 MiB sanity bound, and a goroutine runs out of stack only with the runtime's ordinary "goroutine stack exceeds" fatal error. The check costs two to four instructions per call; the slow path is out of line. A bound Go-ABI Go-managed `Code` is itself a valid `CallGo` target: bind the callee first and pass its `EntryAddress` as a symbol. For recursion, self or mutual, bind the functions together with `execution.BindGroup`: each member's symbols resolve first to the members' entries by `Member.Name`, the group is one mapping and one runtime registration, and it returns one `Code` per member. `Bind` rejects a generated target whose entry signature differs from the call's in any word, kinds and widths included, or whose `WordPointer` parameter is live across a call (a generated caller cannot root it, a Go caller's `Func` wrapper does). A caller's `Code` keeps a share of its generated callees' `Finalizers`, transitively, so closing a callee does not release resources that an open caller can still reach through any chain of calls; a group's members share theirs. The split prologue is verified for Go 1.26 and 1.27: built with another Go release, or with `-tags nyanjit_no_split_prologue`, Go-managed functions keep their earlier behaviour (no stack check, frames within 640 bytes, 240 on 386, and no generated `CallGo` targets or `BindGroup`).

```go
codes, err := execution.BindGroup([]execution.Member{
	{Name: "even", Template: even}, // calls b.Symbol("odd")
	{Name: "odd", Template: odd},   // calls b.Symbol("even")
}, nil)
```

A `ContextExternal` unit with `ABI: abi.Go` may also contain Go calls, but its template registers no frame with this process's Go runtime: running those bytes needs an environment that provides a compatible Go ABI and runtime integration. For Go calls in this process, use `ContextGoManaged` and `Bind` as above. Mapping an external unit's bytes here through a raw path (for example `execution.NewCode` without a registrar) does not register the frame, and turning off asynchronous preemption does not make it safe: GC and stack growth in the callee still unwind through the unregistered caller and abort the process.

Callable targets must be fixed, closure-free Go function entries supplied as constants or symbol bindings. Closures and interface methods are outside this scalar contract. See [Safety / trust model](#safety--trust-model) for target and lifetime requirements, and [snake_termbox](examples/snake_termbox/main.go) for a complete managed-call example.

### FFI / system calls

`CallC(target, args...)` emits a call through the platform C ABI. Use `ContextForeign` for generated C entries running in a foreign thread context, or `ContextGoManaged` to reach C through the runtime gateway from a registered Go frame. The `foreign` package describes native function pointers and registers Go callbacks with C signatures.

`CallC` arguments are unsigned integers and follow the target psABI for their IR widths. Values of 8 or 16 bits are zero-extended. On loong64 and riscv64 a 32-bit argument is sign-extended to 64 bits, including `uint32` bit patterns. For a signed `char`, `short` or `int` parameter, call through `Call` with an `abi.WordSigned` word: lowering sign-extends it as the psABI has the caller do (8- and 16-bit ones on amd64 and 386, 8-, 16- and 32-bit ones on ppc64le, riscv64 and loong64, none on arm64, whose callees extend). A C entry with a narrow `WordSigned` result returns it sign-extended, as riscv64, loong64 and ppc64le C callers expect (except a 32-bit one on arm64 and amd64, whose psABIs leave the upper half unspecified; riscv64 and loong64 also return a 32-bit `WordUnsigned` result sign-extended from bit 31, as their psABIs extend `unsigned int`), while `Code.Call` returns a narrow result extended by its kind; its narrow parameters, and a C call's narrow result, are zero-extended at their width whatever the other side left above them. The rules per target are in [docs/ir.md §1.1](docs/ir.md#11-signatures). Pass a 64-bit IR value (for example `b.CastUnsigned(x, 64)`) for a 64-bit C parameter. Functions that call each other can agree to keep narrow integers zero-extended instead: a function compiled with `compile.Func.ZeroExtendedNarrow` takes its narrow integer parameters zero-extended without extending them again (except on riscv64 and loong64, where it still does, since tail calls pass 32-bit arguments sign-extended) and returns narrow integer results zero-extended, `WordSigned` ones and 32-bit ones on riscv64 and loong64 too, and a call whose `abi.CallEffect` sets `ZeroExtendedNarrow` passes narrow arguments of either kind zero-extended (also on loong64 and riscv64) and reads the narrow result as it is. A caller that passes other upper bits to such a function gets undefined behavior.

`Syscall(number, args...)` emits a raw Linux system call with up to six arguments and returns its raw result, including negative error values. Use `ContextExternal` for code written to an executable or otherwise run outside this process; link its template with `Bytes` or `LinkAt`. `Code.Call` does not provide the runtime transition for raw syscalls. [examples/elfwrite](examples/elfwrite/main.go) shows a standalone Linux executable. On 386 a system call is `INT 0x80` and passes only the low 32 bits of the number and of each argument; split a 64-bit kernel argument into words yourself, as libc does for `_llseek`. Its result is EAX sign-extended, so `-errno` and the unsigned error test `r >= -4095` read as on the 64-bit targets; truncate the result to 32 bits for the raw value, such as an `mmap2` address.

`CallWithEffect(target, effect, args...)` accepts an explicit `abi.CallEffect` instead of conservative ABI clobbers; the call takes its convention from `effect.ABI` and its signature from `effect.Signature`. The effect must cover every transitive callee. An effect that clobbers registers the C convention preserves makes a C-ABI function save and restore them; one that clobbers the stack pointer, a thread or global pointer, g, the frame pointer or a register lowering reserves is `ErrInvalidFunction` in every context ([docs/ir.md](docs/ir.md) §4.6): call such a function through `foreign.Wrap`, whose wrapper saves and restores the preserved registers its effect declares clobbered. Calls and syscalls require `abi.StackPlatform`.

#### Call boundaries (signatures)

An `abi.Signature` lists the words of a call boundary: `Params` and `Results`, each an `abi.Word{Kind, Bits}`. The kinds are `abi.WordUnsigned` (the zero value), `abi.WordSigned`, `abi.WordFloat` (an IEEE binary32 or binary64 pattern that travels in a floating point register) and `abi.WordPointer` (a Go pointer of the target's pointer width, which C calls and C entry results reject). A 128-bit integer is two 64-bit `WordUnsigned` words, low first. `CallC`, `CallGo` and the `Param*` methods describe unsigned integer words; `Call(flavor, target, sig, args...)` takes any signature and returns one `Value` per result word. For example, `b.Call(abi.C, fma, abi.Signature{Params: []abi.Word{f64, f64, f64}, Results: []abi.Word{f64}}, x, y, z)` with `f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}` calls libm `fma`. At most 8 float words may be passed. The words describe a prototyped callee; amd64 also sets `AL` for variadic ones, while on riscv64, loong64 and ppc64le a variadic `double` is passed as a `WordUnsigned` word. On 386, a C float result arrives in x87 `ST(0)`, whose load quiets a signaling NaN. `foreign.New(address, sig, effect)` records a signature for `foreign.Call`. A C call returns one word, or on a 64-bit target a 128-bit integer's two 64-bit `WordUnsigned` halves; a Go call returns as many words as Go's register ABI does (up to the target's Go call argument count of integer words and 8 float words; 9 words on 386), each further word after the first an `ir.OpCallResult` directly after the call. A C boundary extends narrow `WordSigned` words as described above; Go boundaries extend nothing.

The entry's signature is `ir.Program.Signature`, which the Builder fills as parameters and results are declared; a nil list is derived as unsigned words of the IR widths. `Unit.Report().Signature()` and `execution.CodeOptions.Signature` carry it to execution: `Code.Call` and `CallPair` route `WordFloat` words through FP registers, and `Code.Func` compares the Go function type's words (`execution.SignatureOf`) with it, signedness included: an `int8` parameter needs a `WordSigned` word and a `uint8` one a `WordUnsigned` word.

`TailCallC(target, args...)` ends the current block with a tail call: it calls `target` through the C ABI, as `CallC` does, and returns the callee's result as the function's own. The callee may return nothing (a C `void` function); the function's result is then unspecified, for callers that ignore it. The callee reuses the caller's frame, so mutually tail-calling functions run in constant stack, except on WebAssembly in a function without a result (`Results()` with no words), where a tail call to a callee that returns a value is a call, a `drop` and a `return`, since `return_call` needs the callee's results to be the caller's (docs/ir.md §5.1). Tail calls require `Func.ABI` `abi.C` in `ContextForeign` or `ContextExternal`; `ContextNative` and `ContextGoManaged` reject them with `ErrUnsupported`. Arguments must fit in the C argument registers (`LimitArguments` otherwise). On 386, where C arguments are stack words, the callee may take at most as many words as the function's own parameters, whose slots it reuses. Floating-point arguments are not supported yet. Under `Func.Harden` a tail call counts as control flow, so riscv64 and loong64 reject it.

### ABI / architecture dependent configuration

`Func.ABI` selects the generated function's entry convention; each `CallC`, `CallGo`, `Call` and `Syscall` selects its callee convention independently. The `WordFloat` words of the entry's `abi.Signature` travel in floating point registers, so an entry can be a `func(float64) float64`: `Code.Call` and `CallPair` route those words through FP registers, `Code.Func` accepts `float32`/`float64` exactly where the signature lists them, and `Unit.Report().ArgumentLocations()` and `ResultLocations()` name the FP registers. Managed frames require pointer-free generated values and a supported Go runtime. `compile.PreflightCall` reports call locations and conservative clobbers, and `Unit.Report()` reports the generated body's register, memory, stack and workspace effects.

Supported targets are `amd64`, `arm64`, `386`, `riscv64`, `loong64` and `ppc64le` (big-endian `ppc64` is rejected). `ebpf` (RFC 9669 bytecode for userspace VMs such as rbpf) is in progress: it lowers `ContextExternal` C functions at both tiers and through a `compile.Stream`, with every call direct to a symbol, and refuses with `ErrUnsupported` what a VM cannot run (Go calls, system calls, tail calls, fault edges, `Harden`, the portable math functions). Floating point becomes calls of software floating-point functions, and float words travel in integer registers; `ebpf.Link` links a program's functions and adds the software ones it calls. `TargetSpec.RegionBits` confines every access to a region whose base each function takes as a hidden first argument in R1 (parameters then take R2-R5), and the CPU extensions `"v4"` (signed division, sign-extending loads, `gotol` for branches beyond 16 bits) and `"atomics"` (real atomic instructions; without it atomics are plain accesses, correct for one thread) are opt-in. `wasm` (WebAssembly 2.0) lowers `ContextExternal` C functions at both tiers and through a `compile.Stream`, with the same code each way, into Wasm function bodies (locals, structured control flow, multi-value calls), which `wasm.Module` collects into a module or a relocatable object; a unit's `Template().Bytes` gives the body and `Relocations` its index relocations. Its native width is 32 bits. 128-bit vectors are SIMD128 `v128` values, in locals, label parameters and Vars, and wider ones are split; a function symbol used as a value is its index in table 0, and a call through an address is `call_indirect`; stack areas live on the shadow stack at `__stack_pointer`; `OpFMA` calls a software function that `wasm.Module.Add` brings into the module, and the math functions' table is a data symbol the module places in its reserved area (`Module.ReservedAt`, `ReservedBytes`); atomics are plain accesses and fences nothing, since 2.0 runs one thread. `FFloor`, `FCeil`, `FTrunc`, `FRoundToEven` and `FCopySign` are Wasm's `floor`, `ceil`, `trunc`, `nearest` and `copysign`; `FRound` and the other math functions expand inline as on every target. Tail calls need the CPU extension `"tail-call"` (`return_call`). It refuses with `ErrUnsupported` what an engine cannot run (Go and system calls, fault edges, checkpoints, frame queries, `Harden`, contexts other than `ContextExternal`), tail calls without the extension, and `"memory64"`. An explicit architecture defaults to its baseline CPU, including on the host. Leaving the architecture empty detects host CPU features. Native values (`ParamNative`, `ConstNative`, addresses) take the target's pointer width, so one program built on any host lowers for every target; `Data` views, `StackData` and cells embed the building process's Go layouts and lower only for targets of its pointer width. Callable code requires the host target, and so do the templates of every context except `ContextExternal`: an external unit encodes for any supported target and CPU profile, since it never runs in this process.

The stack policy chooses where spills live. `abi.StackNoUse` leaves the stack pointer unchanged and uses the workspace that `Code.Call` supplies. Such a function is not a plain C function, even with `abi.C`: when its report lists `WorkspaceBytes`, it expects the workspace's address in `Report.WorkspaceRegister` and may keep spills and callee-saved registers there (on 386 it saves EBX at `[EBP]`). A C caller that enters it through `EntryAddress` does not supply that register, so compile a function that C code calls with `abi.StackPlatform`. `abi.StackPlatform` permits a bounded stack frame of up to `StackPolicy.BytesAvailable` bytes. The budget includes ABI frame overhead as well as spill slots; arm64 reserves both a saved link-register word and a saved frame-pointer word (with 16-byte alignment), so 128 bytes permits fewer spills than 128 bytes of value storage. Outbound calls and system calls require `StackPlatform`.

See [CPU profiles](docs/cpu-profiles.md) for ISA selection and [backend parity](docs/backend-parity.md) for native integer operations, flag reuse and validation.

#### Call contexts

`Func.Context` says how the generated function is entered and what it may call. `Lower` checks the program against it:

| Context | Entered from | Outbound calls |
| --- | --- | --- |
| `compile.ContextNative` (default) | anywhere, through `Code.Call` | none |
| `compile.ContextForeign` | a C call in a foreign (non-Go-managed) thread context | C functions |
| `compile.ContextGoManaged` | a Go-managed call chain (a Go call, or a C entry reached through a Go runtime callback) | Go functions directly, C functions through the runtime gateway. The frame is registered with the Go runtime when bound; generated values must be pointer-free (`AssumePointerFree`). |
| `compile.ContextExternal` | outside this process, for example from an executable file | system calls and C calls to symbols resolved when linking. Use `Bytes` or `LinkAt`. `Bind` returns `ErrInvalidCodeOptions` for [direct branch relocations](#direct-calls-in-object-code) and `ErrExternalCallOnly` otherwise. Its template encodes for any target and CPU profile, and carries the table inline math reads in its own code. |

#### Argument and result words

How `Code.Call` and its variants pass words:

- `Code.Call` takes native ABI words (`uintptr`) and returns the first result word. Pointer and `ParamNative` arguments are one word everywhere. A narrow integer result is returned extended by its `abi.Signature` kind on every target, whatever the code left in the register: a `WordUnsigned` result zero-extended, a `WordSigned` one sign-extended.
- On 386, 8-, 16- and 32-bit parameters take one stack word, and 64-bit parameters take two consecutive words, low word first (cdecl). For a Go entry `Call` packs adjacent narrow words into one stack word, as Go's ABI0 does.
- `CallPair` returns a full 64-bit result: from EAX:EDX for C entries, or the two-word result slot for Go entries. For a narrow integer result its high word extends the low word by kind, so `execution.Wide` gives the 64-bit value.
- `execution.Words` builds the argument words from each value's type: `int64`, `uint64` and `float64` are 64-bit values, while `int`, `uint`, `uintptr`, `bool`, `float32` and narrower integers take one word. Give 64-bit constants an explicit type, as in `uint64(35)`; an untyped constant becomes a native `int`. On 64-bit hosts every scalar is one word.
- Struct and array values become the addresses of read-only boxed copies; pointers to them become writable addresses. A slice becomes the address of a boxed header, with writable elements. These aggregates may recursively contain integers, bools, floats, structs, arrays and slices. Pointers inside aggregates, `unsafe.Pointer`, strings, maps, interfaces, chans, funcs and complex numbers are rejected with a field path. Typed root pointers to transferable scalars or aggregates are accepted. A result holding aggregate addresses keeps the roots and their reachable slice backing arrays alive.
- For every entry kind, pass the original `Words` result directly to `Call` or `CallPair`; copying its words with `append` drops ownership.

#### PPC64LE specifics

- **ABI.** C entries and C callees use ELFv2, and C function pointers are global code entries. `Code.EntryAddress` returns raw generated code.
- **CPU level.** Set `TargetSpec.CPU.Level` to `"power8"` (the default), `"power9"` or `"power10"`. POWER9 and POWER10 contract a single-use integer multiply followed by an add into `MADDLD`, for widths of 8, 16, 32 or 64 bits; narrower results keep their modular semantics. Native compilation checks the kernel's CPU capabilities and rejects an unavailable level; cross-target assembly text can use any supported level. `Report.CPU()` records the resolved level and extensions.
- **Wide arithmetic.** Native register-count shifts and rotations, carry chains for wide addition and subtraction, and high-product instructions for wide multiplication.
- **Flag reuse.** Arithmetic predicates reuse CR0 sign/zero and XER carry/borrow when their value and width still match, so a decrement followed by a nonzero branch can emit `addic.` and `bne`. POWER9/10 can also reuse 32-bit carry through XER.CA32.
- **Compact loops.** `PreferCompactLoops` selects `mtctr` / `bdnz` for eligible countdown loops. Counter uses in the body, live decrement flags, calls, side entries and competing CTR loops keep ordinary arithmetic branches. `Unit.RegisterScopes()` reports the opportunities, and emitted reports list actual CTR clobbers.
- **Callbacks.** Callbacks are NyanJIT's own stubs, entered through `runtime.cgocallback`; C-created threads can enter through them with or without cgo, the runtime lending each an M for the duration of a callback. Registered callback mappings stay alive for the process lifetime.
- **Managed frames.** They reserve all twelve Go argument homes and preserve the C nonvolatile GPR, FP, vector and condition resources for C entries; their split prologue lets them exceed the nosplit allowance (see [Calling Go code from within](#calling-go-code-from-within)). Supply at least 640 bytes of stack budget for a managed C entry.

### SIMD

`ir.Type` distinguishes scalars, vectors and boolean masks. `Value.Bits()` returns the total width as `uint16`; scalar-width APIs use `value.Type().LaneBits`.

```go
b := nyanjit.NewBuilder()
dst, a, c := b.ParamNative(), b.ParamNative(), b.ParamNative()
t := ir.Vec(4, 32)
b.VStore(dst, b.Add(b.VLoad(t, a), b.VLoad(t, c)))
b.Return(b.Literal(0))
program, err := b.Finish()
```

Matching vectors use the ordinary integer arithmetic, bitwise, shift and rotation methods, plus `VLoad`, `VStore`, `Splat`, `ConstVector`, lane extraction and insertion, integer comparisons and `MaskBits`. `ShuffleLanes(x, y, lanes)` picks lane `lanes[i]` of `x‖y`, `BroadcastLane` repeats one lane, `WidenLanes`/`WidenLanesSigned` zero- or sign-extend every lane to twice its width, and `WidenHalfLanes`/`WidenHalfLanesSigned` one half of the lanes. `Reinterpret` views a vector as another type of the same width. Float lanes take `FAdd`, `FSub`, `FMul`, `FDiv`, `FSqrt`, `FMin`, `FMax` (IEEE 754-2019 minimum and maximum, also on scalars), the integer conversions at their own lane width, and `VFCompare`. `MinSigned`, `MinUnsigned`, `MaxSigned` and `MaxUnsigned` work on scalars and integer lanes, and `NarrowLanesSigned`/`NarrowLanesUnsigned` narrow two vectors into one with saturation. A mask selects lanes with `SelectLanes` and becomes a vector of all-ones lanes with `MaskVector`. SSE2 on amd64/386, NEON on arm64 and LSX on loong64 execute supported operations in vector registers, as VSX/VMX on ppc64le does through the baseline engine. Wider vectors are split, and other operations or targets use scalar lanes. Loads and stores allow unaligned addresses and place lane zero at the lowest address.

`TargetSpec.Vectors` selects the vector policy:

| Policy | Meaning |
| --- | --- |
| `compile.VectorsAuto()` (the zero value) | Use the baseline SIMD the host or explicit target supports. |
| `compile.VectorsOff()` | Scalar lanes only; useful for testing. |
| `compile.VectorsRequire("pclmulqdq")`, `VectorsRequire("lsx")`, … | Require the extensions, which become part of the CPU contract. `NewTarget` fails with `ErrCPUUnsupported` when an explicit CPU profile lacks them, and native templates fail when the host does. |

Each vector operation appears in `Report.VectorOperations()` as Native, Expanded, Split or Scalarized.

Target details:

- **386:** integer SIMD and scalar FP share five XMM homes (XMM3–7), and vector spills occupy 16 bytes.
- **x86:** `pclmulqdq` enables carryless multiplication on both amd64 and 386.
- **x86 shuffles:** SSE2 has no general byte shuffle (`PSHUFB` needs SSSE3), so an 8- or 16-bit shuffle that is not a broadcast, a `PUNPCK*` interleave, a `PSHUFLW`/`PSHUFHW` word pattern or a wider-lane shuffle is built lane by lane. NEON (`TBL`) and LSX (`vshuf.b`) shuffle any 128-bit pattern.
- **arm64:** `pmull` (FEAT_PMULL) enables carryless multiplication with PMULL/PMULL2; it implies `neon`.
- **loong64:** LSX supports 128-bit integer lanes, full-count shifts and rotates, and byte masks. It shares sixteen f8–f23 homes with scalar FP, and spills complete vectors across C and Go calls. An explicit CPU profile must include LSX. LASX profiles imply LSX, but 256-bit LASX emission is not implemented.
- **ppc64le:** the baseline engine lowers vectors natively at both tiers, with the default vector policy: `compile.TierOptimized` keeps a program on the engine when it has a native piece, since the SSA pipeline scalarizes ppc64le vectors. `VectorInfo` describes the pieces the engine lowers natively, and `VectorsRequire("vsx")` requires VSX, which every POWER8 or later profile has. The engine keeps vectors in the VMX registers v3–v19 (C callees preserve v20–v31, and v0–v1 are temporaries), spills them before calls, and lists the VMX registers it writes among `ClobberedFPRegisters` (`V3`). POWER8 loads and stores swap doublewords (`lxvd2x`, `xxswapd`); POWER9 uses `lxvx`/`stxvx`, and POWER10 multiplies 64-bit lanes (`vmulld`).

Use `Var` to carry vectors and masks across blocks. A mask is stored with `b.Var(m.Value())` and read with `b.Get(v).Mask()`. The baseline engine keeps vectors of whole 128-bit pieces native across blocks and in Vars; masks there, and every vector in the SSA pipeline's control programs, become scalar lanes. See the [SIMD reference](docs/simd-design.md) for semantics, examples and target support.

## Calling generated code from Go

Using the addition program from [Getting started](#getting-started), compile a Go ABI entry and expose it as a typed Go function:

```go
code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{
    ABI:   abi.Go,
    Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240},
})
if err != nil { log.Fatal(err) }
var add func(uintptr, uintptr) uintptr // matches the ParamNative inputs above
if err := code.Func(&add); err != nil { log.Fatal(err) }
fmt.Println(add(20, 22)) // 42
```

`Code.Func(&f)` writes a checked function value into the caller's function variable. It returns `ErrSignature` for a nil or invalid destination, and leaves the variable unchanged on error.

- The function type's words (`execution.SignatureOf`) must equal the entry's `abi.Signature` parameter words, kinds included: integers of the compiled widths and signedness (`Param` and `ParamBits` declare unsigned words, so use `uint64`, or declare `abi.WordSigned` with `ParamWord` for `int64`), `float32`/`float64` for `WordFloat` words, `*T` parameters for transferable structs or arrays matching the exact type recorded by `PointerParam`, and other pointers at `WordPointer` words. By-value strings, slices, interfaces, structs and one-element arrays are their words in Go's register order (a string is a `WordPointer` and a `WordUnsigned` length, a slice a `WordPointer` and two lengths, an interface two `WordPointer`s, a struct its fields); arrays of more elements, zero-size types and booleans are rejected. The results must be the entry's result words, kinds included, so a Go-ABI function declared with `Results(i64, ptr, ptr)` is a `func(...) (int64, error)`; with one result word the older rule still holds (one integer of any width of the word's kind, or a float of its width). On 386, Go's ABI0 frame for the type must place every word where the entry expects it (a struct's trailing padding can move later words), and one result must be a 64-bit value. Several result words need Go 1.26 or 1.27.
- The code must not need a workspace, so compile it with `StackPlatform`.
- The function value retains its `Code` and permanently quarantines the mapping, so existing function values remain callable after `Close`. New calls through the closed `Code` fail.
- A Go-ABI function returns several results directly to its Go caller; `Code.Call` and `CallPair` copy one or two words and return `execution.ErrResultWidth` for it. `Code.CallResults(results, args...)` (and `Callee.CallResults`) takes raw words as `Call` does and stores every result word in `results` (one native word per word, two for a 64-bit word on 386), narrow integers extended by kind. It serves every entry: one-word results, a C entry's two-word result, 64-bit results on 386, and a Go entry's several results, which a per-target trampoline reads from Go's result registers (on 386 its ABI0 result area) without reflection and without allocating beyond `Code.CallResults`' own `//go:uintptrescapes` slice; a Go entry that needs a workspace gets one per call.
- One obvious way per use. A one-off call: `Code.Call(args...)`, which takes its argument words as a variadic slice and allocates once per call (it is `//go:uintptrescapes`, so a `uintptr(unsafe.Pointer(p))` argument keeps `p` alive), or `Code.Call1` to `Call4`, which take one to four words as parameters and allocate nothing; they are `Call` otherwise (same entries, errors, result extension, workspace per call, `Close` behaviour and `//go:uintptrescapes`), and an entry of another arity gets `ErrArity`. Use `Call()` for no arguments, which already allocates nothing. Hot or concurrent calls on one entry: `Code.Callee`. Several result words: `CallResults`. A typed Go function value: `Code.Func` where the mapping may live for the process, `Code.LeafFunc` where it must be reclaimable (trusted, leaf only). A raw address of a mapping: `execution.Call`. A C function pointer this process does not own: `execution.CallForeign` and `CallForeignPair`.
- `Code.Callee()` returns a `*Callee`, one admission of the `Code` (the reference a call in progress holds) kept until `Callee.Release`, so calls through it (`Callee.Call` and `Callee.CallResults`, with `Code.Call`'s entries, errors, result extension, workspace per call and panics) skip `Call`'s per-call admission (two atomic read-modify-writes: about 22 ns against 7 ns for a call on the measured arm64 core, and about 3 ns against 75 ns per call over all goroutines when several share one entry, since the admission's two read-modify-writes serialize on one cache line). `Callee()` accepts every entry and chooses its call path once; `Arity` is the entry's argument words. `Callee.Call` and `CallResults` take their words as variadic or slice parameters and allocate nothing, but unlike `Code.Call` they are not `//go:uintptrescapes`: a pointer word is not a root, so keep pointed-to objects reachable (`runtime.KeepAlive`) until the call returns, and do not pass stack addresses to code that can call back into Go. While a Callee is held the mapping and the `CodeOptions.Finalizers` stay as during a call: `Close` never blocks on it, but reclamation and the Finalizers wait for its `Release`. After `Close` (or `Release`) calls through the Callee return `ErrClosed`; `Code.Callee` after `Close` returns `ErrClosed`. Any number of goroutines may call through one Callee. `Release` is idempotent, safe to call concurrently and never waits, but it must happen after every call through the Callee has returned (for example under the lock that orders them, or after a WaitGroup): a call racing `Release` may run in a reclaimed mapping, and the race detector reports it. That is the only obligation: a Callee that is never released keeps the mapping and the Finalizers while it is reachable, and once it is unreachable the garbage collector releases it at an unspecified time, never while a call through it runs. A program that holds one Callee per export therefore ends its lifetime by calling `Code.Close` on each `Code` (calls then return `ErrClosed` at once) and dropping its references to the Callees; call `Release` only where the program itself orders it after every call. Unlike `FuncLease`, a `Callee` is released explicitly or by the collector.
- Signatures with pointer words use a Go wrapper that rejects nil `PointerParam` arguments and keeps the arguments reachable for the entire native call, including across callbacks. Generated frames have no pointer maps, so callbacks must not replace reachable slices whose elements generated code is still using. Other memory can be passed as a pinned `uintptr`.

### Struct, array and slice parameters

`ValueParam[T](b)` takes a struct or array by value, `PointerParam[T](b)` takes `*T`, and `SliceParam[E](b)` takes `[]E`. Each consumes one native entry parameter and returns a `Data` view. Layouts, offsets, alignment and element strides come from the host Go type; they are not target-independent wire formats, so the program records the host's pointer width (`ir.Program.HostPointerBits`) and lowers only for targets of that width, and a Builder bound to a target of another width (`NewBuilderFor`) refuses the views. Addresses (`Addr`, `Base`, `Index`) and `int`, `uint` and `uintptr` fields are native values, as is a slice's `Len`.

```go
type Item struct { ID uint32; Score float64 }
type Args struct { Count uint32; Items []Item; Grid [4][4]uint8 }

b := nyanjit.NewBuilder()
args := nyanjit.ValueParam[Args](b)
out := nyanjit.PointerParam[[2]uint64](b)
ids := nyanjit.SliceParam[uint32](b)
out.At("[0]").Store(b.CastUnsigned(args.Field("Count"), 64))
out.At("[1]").Store(b.CastUnsigned(ids.Len(), 64))
b.Return(b.CastUnsigned(args.Field("Grid[1][2]"), 64))
// Compile as usual, then call code.Call(execution.Words(argsValue, &outputArray, idSlice)...).
```

`At(path)` returns another view; `Field(path)` is `At(path).Load()`. Paths use declared field names, dots and constant array indexes, including `"[2].ID"` for an array root. A path stops at a slice header: use `args.At("Items").Index(i, outOfBounds)` for slice elements. `Load` is for scalar leaves; integers are zero-extended at their width (use `SignExtend` for signed arithmetic), bools have width 8, and floats use the bit-pattern Values expected by `FAdd` and the other FP operations. `Store(value)` requires the matching scalar width. Aggregate values and slice headers cannot be stored, so this API never stores Go pointers or needs a write barrier.

| Region | Writable through `Store` |
|---|---|
| Struct/array copy supplied to `ValueParam` | No |
| Target of `PointerParam` | Yes |
| Backing array of a slice, wherever its header lives | Yes |
| Memory captured by `ValueCell` or `SliceCell`, slice backing arrays within it included | No |
| Fields/elements within a region | Inherit that region's rule |

`Len()` returns a native-width array length or freshly reads slice length. `Index(i, outOfBounds)` branches to the supplied label on unsigned bounds failure, then resumes in a fresh in-bounds block with an element view. The branch is mandatory; there is no bounds predicate to discard. Values defined before the bounds branch remain usable by dominance; use Vars for mutable loop state:

```go
done := b.NewLabel()
elem := args.At("Items").Index(b.Get(index), done)
score := elem.Field("Score")
elem.At("Score").Store(b.FAdd(score, b.Float64(1)))
// ... finish this block, then Bind(done) to handle bounds failure.
```

`IndexedAddress(base, index, count, scale, outOfBounds)` applies the same branch rule to raw addresses. Its three scalar operands must have the same width. The raw address still requires a valid backing allocation and the caller's lifetime discipline.

Root views and their `At` descendants keep their base in an entry `Var`, so they work after `Bind` and inside loops. Indexed views and indexed addresses cannot cross block boundaries, including by dominance, through arithmetic aliases or through Vars, and expire at every call or syscall. Take a fresh `Index` in the destination block, including the other arm of a branch. A raw `Store64`/`Load64` address round-trip bypasses borrow tracking and belongs to the trusted raw-memory contract. `Rebase` preserves the original indexed block and cannot revive an expired view; obtain a fresh `Index` after a callback. `Base` excludes the view's static offset and `Rebase` preserves it; `Addr()` includes the offset. Raw stores through an address bypass the checks: writing into a read-only region is undefined, and Go pointer words and slice headers must not be stored. Reads, slice lengths and slice data pointers are not cached; keep a length or an address in your own `Var` if you need a snapshot. Nil and empty slices have no valid element index.

`StackData[T](b)` declares a zeroed (unless `Func.SkipStackAreaZeroing` is set), function-lifetime `T` in the generated function's frame (or in the workspace without a platform stack) and returns a writable `Data` view of it, with the same `At`, `Field`, `Index` and `Len`. `T` must be a pointer-free scalar, struct or array; its Go size and alignment give the area's. Each access computes the address afresh, so the view works in any block. Raw IR declares the same storage with `Program.StackAreas` and `OpStackAddress` ([docs/ir.md](docs/ir.md) §4.5).

```go
counts := nyanjit.StackData[[16]uint32](b)
slot := counts.Index(b.And(x, b.Const(15)), outOfBounds)
slot.Store(b.Add(slot.Load(), b.ConstBits(32, 1)))
```

`Call`/`CallPair` keep the original `Words` frame and its pointer/aggregate roots alive until the call returns. Callers must match the compiled logical types; `Words` checks transferable memory shapes, and `Func` additionally checks its signature. Callbacks must not reallocate or replace borrowed slice backing arrays while generated code holds their addresses (including any growing `append`). Indexed Data operations require a fresh `Index` after the callback; raw saved addresses and rebased roots remain the host's responsibility. See [examples/aggregates](examples/aggregates) for a complete loop using all three parameter forms. The lower-level `builder` package exposes the same API with explicit errors.

## Compiler details

Use the compilation stages directly when you need repeated bindings, cross-target inspection, symbol linking or a front end that emits IR.

- A **program** is validated IR,
- A **target** resolves architecture and CPU policy,
- A **unit** owns one lowering, and
- A **template** owns its encoded relocatable body.
- Executable **code** is created by binding a template.

### Targets, units and templates

- **`compile.TargetSpec`** says what to generate for:
  - `Architecture` (empty means the host);
  - `CPU` (an `abi.CPUProfile`; zero means the detected host CPU when `Architecture` is empty, except on ppc64le, and the target's baseline whenever `Architecture` is set, even to the host's own: pass `cpuprofile.Host()` for the host's extensions there);
  - `Vectors` ([SIMD](#simd));
  - `Tier`. Both tiers lower with the baseline engine, which builds no SSA: it records the function in a compact form, computes liveness once, and allocates and encodes in one forward pass. At `compile.TierOptimized`, the zero value, `compile.Lower` passes programs with vector operations, which it lowers natively in straight-line programs without Vars (the engine keeps the others in which it has a native piece, and on ppc64le every such program), and programs the engine refuses (a backend limit, an operation it does not implement) to the SSA pipeline, which builds SSA IR, promotes Vars and allocates registers for the whole function. A `ContextNative` entry, which runs on a goroutine stack without a stack check, whose engine frame is over the limit `Bind` enforces (640 bytes, 240 on 386, see [Safety / trust model](#safety--trust-model)) takes the SSA pipeline's unit when that unit's frame fits. A Stream at this tier lowers each block with the engine as it arrives, checks it against every IR rule as `Func.CheckSegments` does, and also records the function, which it seals for the SSA pipeline to lower when `compile.Lower` would. `compile.TierBaseline` uses the engine alone: `compile.Lower` lowers vector operations on arm64, amd64, loong64 (with LSX) and ppc64le natively, keeping vectors of whole 128-bit pieces native across blocks and in Vars, where the engine encodes them (loads, stores, splats, lane extracts and inserts, add, sub, and, or, xor, some multiplies, shifts and rotations by a constant: of every lane width on arm64, loong64 and ppc64le, and of 16-, 32- and 64-bit lanes on amd64 (arithmetic right shifts to 32 bits); constants from the literal pool on arm64 and amd64; shuffles and widening extends on arm64, amd64 and loong64; on arm64, amd64 and loong64, integer and float compares as masks of all-ones lanes, mask selects, masks as vectors and mask bits, when every use of the mask is one of these; float lane arithmetic, square root, IEEE minimum and maximum and same-width conversions on arm64, and on amd64 the same except conversions of 64-bit lanes and to unsigned integers; integer minimum and maximum and saturating narrowing on arm64, and on amd64 where SSE2 has them (signed bytes, halfwords and doublewords, unsigned bytes; narrowing to bytes, and signed to halfwords); and reinterpretation, which costs nothing) and scalarizes the rest and every other vector, and its Streams lower each block as it arrives, which compiles a Builder's function 1.5 to 2 times faster than lowering it as a sealed program (see [Performance](#performance)). Both tiers accept the same programs and compute the same results; backend limits (spill words, frame size, branch range) can differ, and a baseline `*compile.LimitError` means the function should be compiled at `TierOptimized`. Baseline engines exist for amd64, arm64, 386, riscv64, ppc64le, loong64 and ebpf; `NewTarget` returns `compile.ErrUnsupported` elsewhere. Go-managed and hardened functions run at both tiers: the baseline registers the same pointer-free frame and gives the same hardening guarantees.
  - `LoopAlignment` pads before loop headers so they start at a multiple of 16 bytes by default (0 means 16); set it to 32 or 64 for wider alignment, or 1 for no padding. Both tiers align headers relative to the generated body. `Template.Bind`, `Template.BindIn` and `Arena.BindAll` place non-hardened bodies at least 64-byte aligned. Hardened entries are only guaranteed 16-byte alignment, so 32- and 64-byte relative alignment need not also be absolute. When placing output from `Bytes` or `LinkAt` yourself, start each body at a multiple of the selected alignment. Padding increases code size and can affect performance. A function near a branch or literal reach limit may exceed that limit when padding is enabled; set `LoopAlignment` to 1 to opt out.
- **`compile.NewTarget(spec)`** validates the spec and returns a `compile.Target`. A Target is safe for concurrent use and holds what every lowering for it shares: the resolved CPU profile and vector policy, and a pool of compilation buffers. Equal specs return the same shared Target. Without `Harden`, the same program and function settings give identical code from a fresh Target, a warm one, or one under concurrent load. `target.Vectors()` describes the SIMD baseline it will use.
- **`compile.Func`** describes one function:
  - `ABI` (`abi.C` or `abi.Go`) and `Context` ([call contexts](#call-contexts));
  - `Stack`, a `compile.StackPolicy{Practice, Pointer, BytesAvailable}`;
  - `AssumePointerFree`, `PreferCompactLoops`, `Harden`;
  - `PreferSelectReturns` lets optimized arm64 replace an eligible two-way return branch with `CSEL`. Use it for unpredictable outcomes when both results are already in registers. A predictable branch can be faster in a dependent loop. Explicit `Builder.Select` is independent.
  - `MinJumpTableRanges` sets the minimum number of adjacent runs with distinct destinations at their boundaries. Zero uses eight runs. `MinValueTableCases` permits an entry switch returning constants to use a data lookup, counting reachable indices before coalescing. Zero leaves that optimization off. Each accepts -1 to disable its strategy. `Harden` disables both tables and the return rewrite. See [switch lowering](docs/ir.md) for the other eligibility checks.
  - `SkipDeadVarInitializers`, which lets the baseline engine skip a Var's initial value where nothing reads it before the Var is set. By default every initial value is written, to the Var's pinned register or its home at the declaration, so a frame holds no stale data from earlier code there (a Var that lives in registers alone gets no home, so a leaf's frame holds no home only its zero would fill); `Harden` ignores the option. A front end that gives every local an initial value it rarely reads (Wasm locals) saves the moves and stores by setting it;
  - `SkipStackAreaZeroing`, which leaves the stack areas (`StackData`, `Program.StackAreas`) unzeroed at entry: an area holds whatever its frame or workspace bytes held, other callers' data included, until the program stores to it. By default every area starts zeroed. A front end whose locals have no defined initial value (C automatic objects without an initializer) saves the stores by setting it; `Harden` ignores the option. The optimized tier's SSA pipeline keeps one store, to the last area word, which sizes its frame;
  - `LateBlockSearchDepth`, which bounds how far the baseline engine searches back through predecessors when the next block in layout order has not yet been reached by any edge (a loop block entered only from a block later in the layout, as a translator's budget-checked back edge makes). The engine then allocates a predecessor first, so that its edge sets the block's entry registers instead of every value starting in memory, and puts the code back in layout order. Zero, the default, considers only the block's immediate predecessors that an edge has already reached; each further level also tries predecessors of unreached predecessors. A negative value is `ErrInvalidFunction`; code is unchanged when every block is reached before it is allocated, and the SSA pipeline ignores the option;
  - `MathNaN`, the NaN rules of the portable math functions: `compile.MathNaNGo`, the zero value, gives Go's `math` results, and `compile.MathNaNQuiet` quiets every signaling NaN as IEEE 754 and C do ([inline functions](docs/intrinsics.md#nan-rules));
  - `Constants`, compile-time values for [symbols](#symbols);
  - `CheckSegments`, which makes a `TierBaseline` Stream check every IR rule (see `compile.NewStream` below).
- **`nyanjit.NewBuilderFor(target, f)`** returns a Builder bound to a Target and function settings; `b.Lower()` returns its `*compile.Unit`. The same generator code runs against either tier: at `TierBaseline` each block is lowered as the Builder finishes it and no `ir.Program` is ever built, and at `TierOptimized` the function is lowered as `compile.Lower` would. `Finish` on a bound Builder returns an error; use an unbound `NewBuilder()` when you need an `*ir.SealedProgram`. To tier up, call the generator again with a Builder for the other Target.
- **`compile.NewStream(target, f)`** is the engine behind a bound Builder, open to raw-IR front ends too: `Segment(seg)` takes each `ir.Segment` (one terminated block, in layout order), and `Unit()` ends the function. A `TierOptimized` Stream rejects what `ir.Seal` rejects. A `TierBaseline` Stream checks only what the baseline engine relies on, unless `f.CheckSegments` is set: it then checks every IR rule as the segments arrive, which costs 1.02 to 1.5 times its compile time, most in functions with many Vars and scopes. A front end whose segments may break IR rules sets it, or seals the program and calls `compile.Lower`.
- **`compile.Lower(target, program, f)`** selects instructions, allocates registers and fixes offsets once. A `Unit`'s outputs are lazy and safe to request concurrently; a Unit never owns executable memory. In a unit the SSA pipeline lowers, `Listing` shows concrete runtime gateways so its offsets match the template; `ListingSymbolic` names them instead, so it reads the same on every host. In a unit the baseline engine lowers, a gateway's address load has a fixed length, so `Listing` names the gateways too and equals `ListingSymbolic`, with the template's offsets. `RegisterScopes` reports register use per value scope, including optional CTR loop opportunities on ppc64le, for `TierOptimized` units; a `TierBaseline` unit returns `compile.ErrUnsupported`. `FrameTable` describes the code's frames for native unwinders (see [Unwinding through generated code](#unwinding-through-generated-code)).
- **Reports** are `abi.Report` values: read-only views with one getter per field (`CodeBytes()`, `ClobberedRegisters()`, …). Getters return the caller's own copies, and `Snapshot()` returns every field as an `abi.EmissionReport`. A unit and its template share one report; nothing copies it until you ask.
- **`execution.Template`** holds the encoded bytes, relocations and report. `Bind(symbols)` creates an independent executable mapping; `Bytes(symbols)` returns linked bytes when no mapping address is needed, and `LinkAt(symbols, base)` links for a known address.
- **`execution.Arena`** keeps related functions in one address range: `arena, err := execution.NewArena(size)` reserves it, and `template.BindIn(arena, symbols)` binds into whole pages of it instead of a new mapping. `codes, err := arena.BindAll(templates, symbols)` packs several templates into one run of pages with a single write-to-execute transition; neighbouring `Code`s share boundary pages, and a page is returned when the last `Code` on it is closed. No page is ever writable and executable at once. Free pages are inaccessible and commit no memory. Closing a `Code` returns its pages; `arena.Close()` stops new bindings and releases the range once the last `Code` in it is closed. Go-managed code keeps its pages for the process lifetime. A full arena returns `execution.ErrArenaFull`.
  - **`execution.Batch`** queues templates that arrive over time and binds them with one write-to-execute transition: `batch := execution.NewBatch()`, `batch.Add(template, symbols)` links the template and queues it (it returns the index of its `Code` in the next flush; unused bindings are ignored, a missing one is `machine.ErrUnboundSymbol`), and `codes, err := batch.Flush(arena)` binds everything queued exactly as `arena.BindAll` would and returns the `Code`s in `Add` order, after which the batch is empty and reusable. `Len` and `Size` (the queued image bytes with slot padding) let the caller flush at a threshold; `Discard` drops the queue. Use `Template.Bind` or `BindIn` for a `Code` that must run now, `Arena.BindAll` when the templates are all in hand, and `Batch` when they accumulate and need not run until a later flush: it costs what `BindAll` costs at every batch size, and 3 times (batches of 4) to 8 times (batches of 64) less than one `BindIn` per template: the cost is the write-to-execute `mprotect`, one per flush instead of one per `Code`. `Code`s of one flush share pages; `Code`s of different flushes never do, so a flush of one template is a `BindIn`, and flush as many as the caller can hold. A `Batch` is not safe for concurrent use. After `ErrArenaFull` the queue is intact and can be flushed into another arena; after any other error it is empty. The pending window is not a writable code page: queued code is a private heap image (the same bytes a `Template` already holds), no page of any arena is touched or made writable before `Flush`, and each page keeps its life of inaccessible, then writable and not executable, then executable and never written again. A queued template holds a `Finalizers` share until `Flush` or `Discard`; a `Code` cannot exist, and so cannot be called, before its flush.

### Programs

`Finish` returns an immutable `*ir.SealedProgram` containing validated IR and reusable source analyses. The root Builder defers its first construction error until `Finish`; the lower-level `builder.Builder` returns errors at each operation.

- **Accessors** (`Len`, `Arity`, `Signature`, `Result`, `Instructions`, `Variables`, `ScopeExits`, `Control`, `ResultParts`, `ParameterTypes`, `Finalizers`, `StackAreas`) expose the program's data without copying. Read borrowed storage, but never modify it: compilers trust the validation done at sealing.
- **`Analysis()`** provides query methods including `ScopeAt`, `Parent`, `Bounds`, `Locals`, `VarUses`, `VarSets`, `Uses`, `LastUse`, `Dominates`, `HasLoop`, `IsFloating` and `LabelFloating`. Some analyses are computed lazily and cached on first use.
- **`ir.Seal(p)`** validates a hand-built `*ir.Program` and copies it, so you can keep using `p`. **`ir.SealOwned(p)`** validates and takes ownership without copying; don't use `p` afterwards. **`ir.Analyze(p)`** analyzes a valid program you keep owning.
- **`Clone()`** returns an independent, editable `*ir.Program`, for tools that change a program and seal it again.

Compiler entry points accept `ir.Input`, so a raw `*ir.Program` also works; it is detached and validated on each compilation, so seal it once when you compile it repeatedly. A sealed program can be compiled concurrently with different targets; target-specific lowering stays local to each unit. See [sealed programs](docs/sealed-programs.md). Optional IR-to-IR rewrites live in [`opt`](docs/opt.md): apply `opt.Pipeline{opt.SharedPredicates{}}` before compiling to reduce shared predicate graphs when the comparison count drops. Rewrites can grow optimized code, frames and register needs, and can reject where the original compiled; keep the original as a fallback (see the [pass caveats](docs/opt.md#shared-predicates)). Compilation runs no optional passes by default.

### Usage

The examples here use the `program` produced in [Getting started](#getting-started).

### Lowering, inspecting and binding

Use the steps directly when you compile many functions, want more than callable code, or want control over each step:

```go
target, err := compile.NewTarget(compile.TargetSpec{}) // host; CPU features resolved once
if err != nil { log.Fatal(err) }
// Share target between goroutines; it is safe for concurrent use.

unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
if err != nil { log.Fatal(err) }
report := unit.Report()          // registers, stack/workspace, clobbers, CPU requirements; no encoding
listing, err := unit.Listing()   // exactly the instructions and offsets that Template encodes
if err != nil { log.Fatal(err) }
template, err := unit.Template() // *execution.Template, encoded on first request
if err != nil { log.Fatal(err) }
code, err := template.Bind(nil)  // a new executable mapping; bind as many times as you need
if err != nil { log.Fatal(err) }
defer code.Close()
```

### Cross-target listings

A unit for any supported target can be listed from any host. Select the target with `TargetSpec.Architecture`; leave it empty for the host:

```go
target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64"})
if err != nil { log.Fatal(err) }
unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
if err != nil { log.Fatal(err) }
listing, err := unit.Listing()
if err != nil { log.Fatal(err) }
fmt.Print(listing)
```

**Cross-target units** give exact reports and listings. When the SSA pipeline lowers them, Go-managed programs with outbound C calls need the target host's gateways for `Listing`, so cross-target they support `ListingSymbolic` only; the baseline engine's `Listing` is symbolic and works for any target. Templates of `ContextExternal` units encode for any supported target and any CPU profile valid for it, with the same bytes the target would produce for itself; `Bind` still refuses them, so the caller runs them on a matching CPU. Templates of the other contexts require the host target (on Linux, or on darwin/arm64) and a CPU profile the host supports, because they embed this process's runtime state.

When the program calls C from Go-managed code, the listing has two forms:

- `Unit.Listing()` shows the concrete gateway addresses, matching the template byte for byte.
- `Unit.ListingSymbolic()` shows symbolic gateway names, the form used for cross-target listings. In a unit the SSA pipeline lowers, its offsets can differ from linked byte offsets when symbol constants or gateway addresses use different expansion lengths; in one the baseline engine lowers, it equals `Listing`.

### Symbols

`b.Symbol(name)` is a value whose number is supplied later, in one of two ways:

- **At bind or link time:** `template.Bind(execution.Symbols{"puts": addr})` patches the relocations, so one template can be bound to different addresses.
- **At compile time:** `compile.Func{Constants: map[string]uint64{"k": 7}}` substitutes the value before lowering. The generated code can then specialise on it, for example by using an immediate operand or folding an address.

#### Direct calls in object code

For an external function, set `compile.Func.PCRelativeSymbols` to true
and pass the bare symbol to the call, for example
`b.CallC(b.Symbol("mix"), x)`. Both tiers emit a direct call on arm64,
amd64 and 386, whether the shared engine or the SSA pipeline lowers the
function. Arm64 also supports direct C tail branches; a tail call to a
symbol on amd64 and 386 stays indirect. Loading a function pointer from a
symbol slot still gives an indirect call. Other targets keep their usual
call sequences. The option requires `compile.ContextExternal`.

An object writer can use `Template.Bytes` with nonzero symbol bindings.
The branch displacements stay zero for the linker. Use
`Template.Relocations` to locate each field.

| Encoding | Offset | Displacement |
|---|---|---|
| `machine.RelocARM64Branch26` | Start of BL or B | Signed 26-bit word displacement from the instruction |
| `machine.RelocAMD64PCRel32`, `machine.Reloc386PCRel32` | Start of the four-byte field | Signed byte displacement from the end of the field |

For a known load address, `Template.LinkAt` resolves the branches and
rejects unreachable or misaligned targets with `backend.ErrInvalidFunction`.
A template with direct branch relocations rejects `Bind` and `BindIn` with
`execution.ErrInvalidCodeOptions`. Leave the option off for JIT binding.

### Errors

Each entry point's documentation lists its errors:

- `NewTarget`: an unknown architecture matches `compile.ErrUnsupported` and names it; CPU-profile errors and an unknown `Tier` match both `compile.ErrInvalidFunction` and `abi.ErrInvalidSpec`; an extension beyond an explicit CPU profile matches `ErrCPUUnsupported`; an unusable vector extension matches `compile.ErrBackendLimit`.
- `Lower`: the call-context checks (`ErrExternalCallOnly`, `ErrUnsupportedABI`, `ErrStackRequired`, `ErrPointerMapsRequired`), invalid constants (`ErrUnboundSymbol`, `ErrInvalidFunction`), programs that exceed the target (`ErrBackendLimit`) and constructs it does not lower (`ErrUnsupported`). Its `ErrUnsupported` and `ErrBackendLimit` errors name what they refuse, such as the stack-address rule broken or the limit and its values; an `ErrUnsupported` refusal ends with "nyanjit: unsupported", not with the sentinel's own text about native execution, and still matches it with `errors.Is`.
- `execution.BindGroup`: `ErrInvalidCodeOptions` names the member and why it cannot join: not a `ContextGoManaged` template, or no split prologue in this build (Go 1.26 or 1.27 without `nyanjit_no_split_prologue` gives them one).
- `Unit.Template`: the managed-frame limit (`ErrBackendLimit`) and host requirements (`ErrUnsupported`, `ErrCPUUnsupported`).

Validation failures are an `*ir.ValidationError{Index, Op, Rule}` wrapping `ir.ErrInvalidProgram` (and matching `ErrInvalidFunction`), which names the offending instruction (`Index` is -1 for a rule about a step, label, scope or Var). When a backend limit has a number, the error is a `*compile.LimitError{Kind, Needed, Limit, Arch, Detail}` wrapping `ErrBackendLimit`, so a front end can split or restructure the work: `LimitArguments` (entry parameters and outbound call arguments, the same in both tiers and from `compile.PreflightCall`), `LimitSpillWords`, `LimitFrameBytes` (a Go-managed frame above the target's limit), `LimitPredicateNodes`, `LimitBranchRange` (arm64 branch and literal reach) and `LimitCrossBlockValues` (the work of carrying values across blocks, at most 8 units per instruction of the lowered program plus 65,536). `Needed` can be a lower bound when counting stopped at the limit; zero means unknown. The root Builder's own checks (entry parameters, call arguments, predicate size) report a `LimitError` from `Finish` too; the lower-level `builder.Builder` returns them as `ErrBackendLimit` with the numbers in the message.

## Advanced usage

### Emitting IR directly

A front end with its own IR can skip the Builder and emit NyanJIT IR. [docs/ir.md](docs/ir.md) specifies every opcode's operands, widths and semantics, together with the value, block, scope, variable and predicate rules. `ir.ProgramBuilder` is a thin appender for SSA-style front ends; unlike the Builder, its blocks take parameters, which incoming edges supply. Instructions can be appended to any open block, operands name earlier instructions by the IDs the builder returns, and `Seal` lays the reachable blocks out in reverse postorder:

```go
pb := ir.NewProgramBuilder()
entry := pb.Entry()
n := pb.Param(entry, ir.Scalar(64))
loop := pb.NewBlock(ir.Scalar(64)) // one block parameter
done := pb.NewBlock()
pb.Jump(entry, loop, n)
i := pb.BlockParam(loop, 0)
one := pb.Append(loop, ir.Instruction{Op: ir.OpConst, Imm: 1})
next := pb.Append(loop, ir.Instruction{Op: ir.OpSub, A: i, B: one})
pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: next},
    done, nil, loop, []int{next})
pb.Return(done, n) // n is defined in the entry block, which dominates done
program, err := pb.Seal() // validates and returns *ir.SealedProgram
```

The result compiles like a Builder program. `pb.Switch(from, selector, cases, otherwise, args...)` ends a block with a bounded `TermSwitch`, passing `args` to every destination. A `*ir.ValidationError` from `Seal` carries the builder's instruction ID. To check a front end, compare against `instrument/irinterp` (a reference interpreter for the IR), or run `instrument/irconform`, which executes programs on the host target and compares the results with the interpreter. See [examples/stackvm/ir.go](examples/stackvm/ir.go) for a bytecode front end (`go run ./examples/stackvm -frontend ir`).

### Using the backend module on its own

Projects with their own IR, control model or calling scheme can use `nyanjit/backend` without NyanJIT's IR:

- **`abi` and `cpuprofile`** classify calls, describe call effects and resolve CPU profiles.
- **`target/...`** provides each ISA's register file, policy and assemblers. The encoder API is the generic one: build `machine.Instruction` values and visit them with a target's byte or text assembler (ppc64 expands each instruction with `Emitter.Expand` first). Each target's `FORMS.md` (for example [backend/target/amd64/FORMS.md](backend/target/amd64/FORMS.md)) lists the instruction forms it accepts, their operand constraints and encoded sizes, and `backend/target/forms_test.go` assembles every row.
- **`machine`** handles layout, branch relaxation, literal pools and relocations. Architecture-specific stream passes sit behind two optional interfaces that target policies implement: `machine.LoopFuser` (countdown loops into LOOP on amd64, CTR loops on ppc64le and register-zero branches on arm64, riscv64 and loong64) and `machine.FlagElider` (unread CR0 and XER updates on ppc64le; on amd64 and 386, LEA for additions whose flags no path reads and whose destination differs from the first operand, saving the MOV before the two-address form; on 386 also MOVZX instead of the AND that zero-extends an 8- or 16-bit result).
- **`regalloc`** allocates registers for a linear instruction sequence.
  - `regalloc.Residency` takes the values and the positions where each is read. The front end then walks the sequence, asking it to load inputs (`Ensure`), free them at their last use (`Consume`), pick result registers (`Choose`) and free fixed registers (`Evict`). It spills the value used furthest in the future, rematerializes constants, reuses dead slots, and emits spills, reloads and moves through a `Mover` the front end supplies. Blocks are allocated one at a time and joined with `PlanEdgeTransfer`.
  - A `regalloc.Allocator` instead takes a whole `regalloc.Function`: values, the operands of each position with fixed, tied and early-clobber constraints and preferred registers, calls as `abi.CallEffect`s, the entry as an `abi.EntryLayout`, and blocks whose parameters receive edge arguments. The front end walks it in layout order and the allocator emits its spills, reloads, moves and edge transfers through the front end's `Mover`. `regalloc.Batch` allocates the whole function at once with liveness and live-range splitting;
  - `regalloc.Online` allocates as the front end walks, keeping values that cross blocks in home slots;
  - `regalloc.Verify` checks any implementation.
- **`sequence`** composes target-independent instruction sequences, the resume-record `Checkpoint`, `CheckpointStart` and `Resume`, from machine primitives every target encodes through its assembler's `Control`; each target's `Sequences()` describes its registers.
- **`execution` and `goregister`** map the code, register Go frames (each target's `GoFrame` describes them) and call into C (`execution.CallForeign`).

`machine.Stream.AppendMeasured(ins, size, modified)` accepts a known nonnegative encoded size and a conservative Sign/Zero/Carry/Other mask for the exact instruction and target configuration. It skips target callbacks, invalidates facts for the changed flags and preserves the others. It creates no arithmetic facts for `BindFlagValue`.

The backend path of [examples/stackvm](examples/stackvm/compile.go) compiles a small stack bytecode with these packages alone; its IR path compiles the same programs with `ir.ProgramBuilder`. [backend/README.md](backend/README.md) walks through writing a front end and lists the toolkit's ownership and borrowing contracts.

### Storing Go pointers

Generated code may keep Go pointers in Go heap memory only through `StorePointer(address, pointer)` (IR `OpStorePointer`, see [the IR reference](docs/ir.md#411-pointer-stores)), which stores a 64-bit Go pointer or nil with Go's write barrier, as compiled Go code does: while the garbage collector marks, it first records the new pointer and the old `*address` in the runtime's write-barrier buffer. `Store64` and the other stores emit no barrier: a Go pointer they move between heap objects can be lost by a concurrent mark and freed while still reachable.

- **Build tag.** Lowering exists only in builds with `-tags nyanjit_go_write_barrier` on linux/amd64 and linux/arm64, without `nyanjit_no_goregister`, and only with Go releases whose barrier protocol nyanjit has verified: Go 1.26 and 1.27. Everywhere else `compile.Lower` and Streams return an error wrapping `compile.ErrUnsupported` that names the tag; the Builders and IR validation accept the operation in every build.
- **Where.** Go-ABI functions (`abi.Go`) of `ContextNative`, entered through `LeafFunc` or `Func`, or of `ContextGoManaged`, with a platform stack, at both tiers and in `compile.Emitter` fragments; the baseline engine and the SSA pipeline both lower them. The C ABI, `ContextForeign` and `ContextExternal` return `ErrUnsupported`.
- **Cost.** The fast path loads the flag `runtime.writeBarrier`, branches on it and stores. While the GC marks, an out-of-line path saves the registers the runtime may clobber, calls `runtime.gcWriteBarrier2`, fills the buffer slots and restores them. The function has a frame. A `ContextNative` function has no stack check, so its stack (`StackBytes` plus `CallStackBytes`) is limited to 464 bytes on arm64 and 576 on amd64, so that the runtime's barrier frames fit in Go's nosplit stack allowance; `Lower` returns a `*compile.LimitError` above that. A `ContextGoManaged` function's split prologue leaves that allowance below its frame, so no such limit applies to it.
- **Composite values.** A Go interface is two pointer words: store both with `StorePointer`, the type word too, since types built with `reflect` live in the GC heap. A string or slice header barriers only its data pointer; its length and capacity are plain `Store64`s.

**Go runtime contract.** Code entered through `LeafFunc` or `Func` that makes no `CallGo` and is not `ContextGoManaged` contains no GC safe point: the goroutine is not asynchronously preempted, its stack is not scanned or moved while the code runs, and `runtime.writeBarrier` does not change. A `CallGo` ends this guarantee. A `ContextGoManaged` function is registered with every PC unsafe for asynchronous preemption unless its program marks scopes async-safe (`Enter(builder.AsyncSafe)`, `ir.ScopeExit.AsyncSafe`). Then the runtime may stop it inside those scopes as it stops compiled Go code: it runs other goroutines and the collector, and the write-barrier flag may change. It neither moves nor shrinks the stack there, so stack-area addresses stay valid. It scans the frame and the registers conservatively, so the frame still needs no pointer maps. On ppc64le the runtime restores only the floating-point half of the vector registers and returns through CTR, so nyanjit makes no PC safe where a vector register or a CTR loop count is live. Async-safe scopes take effect on Go 1.26 and 1.27 only; other releases ignore the mark and leave the code unpreemptible. This rests on the Go runtime's behaviour, verified for the supported Go releases (the runtime preempts asynchronously only at PCs with function metadata that marks them safe, generated code other than a `ContextGoManaged` function's has no stack check, an asynchronous stop never copies the stack, and the write-barrier flag changes only with the world stopped), not on a promise of the Go specification.

### Checkpoints: setjmp, longjmp and contexts

`Checkpoint(record, key)` saves where the function is into a *resume record* and returns 0; a later `Resume(record, value, key)` returns from that checkpoint again, with `value`. `CheckpointStart(record, stackTop, entry, key)` fills a record for a function that has not started yet: resuming it calls `entry` on the stack below `stackTop`. One record type covers C's `setjmp`/`longjmp` and the `makecontext`/`swapcontext` family (IR `OpCheckpoint`, `OpCheckpointStart` and `TermResume`; see [the IR reference](docs/ir.md#49-checkpoints)).

- **Record.** Three native words, word-aligned, anywhere in memory the program owns: the resume PC, the stack pointer and a check word. The function that checkpoints saves every callee-saved register in its prologue and keeps its live values in its own frame, so the record holds nothing else.
- **Key.** The PC and stack pointer are scrambled with a key, and the check word covers both. `Resume` recomputes it and traps on a mismatch (SIGTRAP on arm64, riscv64, loong64 and ppc64le; SIGILL on amd64 and 386), so a record overwritten by a bug or by an attacker without the key stops the process instead of jumping. The key is an operand the program supplies, such as a load of a per-process secret filled from `getrandom`; a key that is a constant (`OpConst`) fails validation, because it would be the same in every run of an AOT binary. A `Checkpoint` and its `Resume` must use the same key.
- **Value.** `Resume` delivers its value as it is; C's rule that a `longjmp` of 0 returns 1 is the front end's.
- **Where.** Functions with the C ABI in `ContextForeign` or `ContextExternal` that have a platform stack, on all six targets and at both tiers; elsewhere `Lower` returns `ErrUnsupported`. Goroutine stacks are excluded: the runtime moves them, and a goroutine can change threads.
- **The caller's contract.** The checkpointing frame must still be live (not returned, not replaced by a tail call); a resume must not cross Go frames, a `Code.Call` gateway, a cgo or system-stack transition or a signal frame, and must stay on the same thread. A `CheckpointStart` entry is a C function of one native-width argument that never returns, and its stack must hold the `StackPolicy.BytesAvailable` of every function that runs on it. Put a `PROT_NONE` guard of at least 4 KiB directly below that stack: a frame above 4096 bytes probes the stack as it opens (see [Safety / trust model](#safety--trust-model)), which turns an overflow into a fault in the guard only when there is one. Vars changed after a checkpoint have unspecified values after a resumed return (C 7.13.2.1p3), and floating-point control state (rounding mode) is not restored, as with C's `setjmp`.

`backend/sequence` builds the three instruction sequences from five machine primitives (`OpStackPointer`, `OpSetStackPointer`, `OpLocalAddress`, `OpJumpRegister`, `OpTrap`), which every target encodes; each target's `Sequences()` names its registers.

### Faulting accesses

A load, store or atomic operation followed by `OnFault(handler)` ends its block at the access: the code after the call continues when it completes, and `handler` receives control when it faults and the program's own signal handler resumes the function there, with every value live at the access intact; `FaultAddress()`, first in the handler block, reads the fault address the signal handler passed (IR `TermAccess` and `OpFaultAddress`; see [the IR reference](docs/ir.md#412-faulting-accesses)). A binary translator or a runtime with guard pages emits the plain instruction instead of a software check.

- **Table.** `Unit.FaultTable()` lists `[Start, End) -> Target` code offsets per access and the register (`AddressRegister`, a DWARF number) that carries the fault address. nyanjit installs no signal handler: the program installs one ahead of Go's that looks the faulting PC up and resumes at the target. [docs/fault-tables.md](docs/fault-tables.md) gives the handler's contract and a reference handler.
- **Where.** Every context but `ContextGoManaged`, on all six targets, at both tiers (the baseline engine lowers them; the SSA pipeline and `compile.Emitter` refuse them). Plain loads and stores of every width, native 128-bit vector loads and stores on arm64, amd64, loong64 and ppc64le, and atomic operations of every width and order but fences; accesses lowering would split and `StorePointer` cannot be guarded.
- **Stores.** A faulting store that lies in one page wrote nothing; one that crosses into an inaccessible page, a vector store or a split store may have written its bytes in accessible memory.

### Return and frame addresses

`ReturnAddress()` is the address the current function returns to, and `FrameAddress()` its canonical frame address, DWARF's CFA: the stack pointer at the call site just before the call (IR `OpReturnAddress` and `OpFrameAddress`; see [the IR reference](docs/ir.md#410-frame-values)). A runtime that keeps its own unwind chain can compare a return address with its code ranges to tell its own callers from native ones.

`ReturnAddress` lowers in every ABI and context: through the `Code.Call` gateway it points into the gateway, and in Go-ABI code it is a Go return PC. `FrameAddress` lowers only where checkpoints do, since goroutine stacks move. Both lower on all six targets at both tiers.

### Unwinding through generated code

`Unit.FrameTable()` describes, at every instruction boundary, where the caller's frame is: the CFA as an offset from the stack pointer, and where the return address and the callee-saved registers the code changes are saved. Each row is a full state from its offset on, in DWARF register numbers, so a front end that writes ELF files turns it into `.eh_frame` records: one CIE per target and one FDE per unit over `[0, CodeBytes)`. `backtrace()`, `_Unwind_Backtrace`, C++ exceptions, gdb and `perf --call-graph=dwarf` then unwind through the generated code.

| target | CFA register | return column | callee-saved columns |
|---|---|---|---|
| amd64 | 7 (RSP) | 16, at CFA-8 | 3, 6, 12-15 |
| 386 | 4 (ESP) | 8, at CFA-4 | 3, 5, 6, 7 |
| arm64 | 31 (SP) | 30 (X30) | 19-29, 72-79 (D8-D15) |
| riscv64 | 2 (SP) | 1 (RA) | 8, 9, 18-27, 40, 41, 50-59 |
| loong64 | 3 (SP) | 1 (RA) | 22-31, 56-63 |
| ppc64le | 1 (R1) | 65 (LR) | 14-31, 46-63, 97-108 (V20-V31), 70-72 (CR2-CR4) |

- **Building the records.** The CIE states `Rows[0]` (the CFA, and on amd64 and 386 the return address in memory); for each later row the FDE advances to its offset and emits the differences: `DW_CFA_def_cfa_offset`, `DW_CFA_offset_extended_sf` for a save added, `DW_CFA_restore_extended` for one removed. An `Undefined` row is `DW_CFA_undefined` of the return column, and the row after it restates its whole state.
- **Offsets.** They are final once `Lower` returns: linking only patches relocation fields, and hardening's randomized entry moves the whole body at `Bind`.
- **Coverage.** Both tiers and both pipelines on all six targets, Streams through `Stream.Unit`, every frame shape (probed large frames, the arm64 frame record, ppc64le ELFv2 frames, the 386 pushes), every epilogue and tail call, the stubs after the epilogue, and checkpoints: the end of a `Resume`, after SP moves to the resumed stack, is `Undefined`.
- **Not described.** `ContextGoManaged` units (the Go runtime unwinds them; `ErrUnsupported`), units that keep callee-saved registers in an `abi.StackNoUse` workspace (`ErrUnsupported`), `Emitter.Emit` output, ppc64le VRSAVE, and the data after `CodeBytes`.

[docs/frame-tables.md](docs/frame-tables.md) gives the row model at each frame operation and the record layout.

## Safety / trust model

Building or calling native code with nyanjit is equivalent to using Go's `unsafe` package. It is not a sandbox for untrusted programs. IR validation checks graph structure, operand types, widths and resource limits; it cannot prove memory addresses, native code bytes, callee contracts or loop termination. A `TierBaseline` Stream validates raw segments that way only with `Func.CheckSegments`.

`Load*`/`Store*` on computed addresses, `Data.Addr`/`Base`/`Rebase`, raw `execution.NewCode`/`Map`, relocation bindings, `EntryAddress`, `Func`, and `goregister.RuntimeEntry` are trusted escape hatches. So is the storage a `SealedProgram` lends out (`Instructions`, `Variables`, `Control` and the slices they reach): compilers trust the validation done at sealing, and an edit, even an ordinary assignment to `Instructions()[i]`, can compile into code that reads arbitrary registers or memory. Use `Clone` for an editable copy. Incorrect addresses, stack metadata or `CallEffect` clobber sets can corrupt memory or runtime state. Registered frames have no pointer stack maps. Go addresses passed to generated code must refer to live, heap-resident objects. `Code.Call` and `CallPair` are raw escape hatches for every entry kind, including managed and aggregate entries. Use `code.Call(execution.Words(&value)...)`: `Words` moves pointer targets to the non-moving heap and retains roots through callbacks and stack growth, while `Call` keeps the original words frame alive until it returns. Do not copy the words and discard the original result. Hand-built `uintptr` addresses remain the caller's responsibility. Direct raw pointer conversions benefit from `//go:uintptrescapes`; Go does not propagate that directive through interface method signatures, so use `Words` for pointer arguments.

Data views check host Go layouts and constant paths/indexes. Dynamic `Index(i, outOfBounds)` and `IndexedAddress` emit the unsigned bounds branch themselves and return only in the in-bounds block. Indexed Data views expire at calls/syscalls and atomics; take a fresh Index after a callback. Atomic operations require a naturally aligned address; a misaligned one is invalid and may raise SIGBUS (arm64, riscv64, ppc64le, loong64) or be non-atomic (x86 split locks, fatal under Linux `split_lock_detect=fatal`; 386 64-bit atomics). Front ends that let end-user input choose atomic addresses must derive them from aligned views (for example `Data.Index` over `[]uint64`: Go heap objects of 8 bytes or more are 8-aligned) or mask them. On 386, Go struct fields of type `uint64` are only 4-aligned, the same rule as for `sync/atomic` there. Aggregate entry types are checked exactly by `Code.Func`. `Call`/`CallPair` do not check logical Go types: matching the compiled parameter types, layouts and pointer lifetimes is the caller's contract. `Words` rejects unsupported Go memory shapes and nil aggregate pointers, but cannot compare them with a compiled signature. A pointer-typed `Func` rejects nil in a Go wrapper with `execution.ErrArgumentType`. Nil slice values remain valid empty inputs. Pass logical aggregate values with `code.Call(execution.Words(value, &output, slice)...)`. Type metadata is process-local; JSON is not an aggregate-program serialization format. Raw IR/native-width scalar parameters and raw byte mapping remain trusted APIs. Relocation symbol bindings must be nonzero; use literal `OpConst` for numeric zero. Predicates have a program-wide budget of 16,384 expanded nodes, checked before lowering shared graphs.

Embedders using NaN boxing must canonicalize NaNs: floating point operations do not promise canonical NaN payloads. Keep `compile.TargetSpec`, `compile.Func`, symbol bindings and `CallEffect` contracts under host control, never end-user input. Callbacks must not invalidate borrowed arrays by replacing or growing slices. Hosts must emit their own iteration/work limits: a Go context cancellation or timeout cannot interrupt a running JIT loop. Compile time and memory grow with program size, roughly a kilobyte per lowered instruction, so bound the IR accepted from end users. Some operations lower to many instructions: without a native carryless multiply (x86 `pclmulqdq`, arm64 `pmull`), each `CarrylessMul` becomes about 500 scalar instructions, and vector lowering returns `ErrBackendLimit` once its scalar program exceeds 64 instructions per IR instruction plus 131,072. Builder math functions such as `FSin` expand to a few hundred instructions when they are built.

Stack areas (`StackData`, `OpStackAddress`) are zeroed at every entry, so generated code never reads what earlier frames left on the stack, including return addresses and other callers' data, unless the function sets `Func.SkipStackAreaZeroing`, which `Harden` ignores. They count toward the frame budgets below, `StackPolicy.BytesAvailable` and the 4,096 spill words, or toward `Report.WorkspaceBytes` with `abi.StackNoUse`. Their contents must be pointer-free: no write barrier or pointer map covers them, and `OpStorePointer` with an area's address, or a value derived from one, as its address or value is an invalid function (`ErrInvalidFunction`) in every context. A call can move the goroutine stack: the areas' contents move with the frame, but an address the frame kept in a register, a spill, a Var or memory across the call still points into the old stack. A `ContextGoManaged` function that has stack areas and makes calls therefore lowers only when no value derived from an area's address (`OpStackAddress` and the arithmetic, `Select`s and label parameters computed from it) is live across a call; it computes the address again after each call, as `StackData` views do for every access other than an `Index` result. Such a value may be an access's address, an operand of arithmetic, a comparison or a branch, a label argument, or a pointer-wide argument of a C call; storing it, setting it in a Var, exporting it from a scope, passing it to a Go call or a system call, or calling it is `ErrUnsupported`. A C call with such an argument gives its callee a copy of the function's areas instead of the stack: the areas are copied into a buffer that keeps every address's offset modulo the areas' largest alignment (at least 16), so an aligned area stays aligned in the copy, each argument that points into them is translated into the buffer, and after the call the buffer is copied back over the areas, wherever the stack has moved meanwhile. The address the callee receives is valid only for that call: an object whose address a callee keeps across calls must live in heap or C memory. The callee's writes reach the function's areas when the call returns, not before: a Go callback during the call sees them only through the address the callee hands it, which is the copy. Buffers are pooled and cleared when they return to the pool, except in hardened functions, which take a fresh one for every call. Each such call costs two copies of the areas and a call record of three words plus one per argument in the frame; a call whose arguments are all clean takes the plain gateway. The difference of two addresses of the function's areas is a plain offset that may live across calls, and so are an address's low bits below 16 (`address & 15`, an alignment test), which a stack move never changes. An address rounded down to an alignment of at most 2,048 bytes (`address & ^63`, a mask that clears only bits below 2,048) is still an address of the frame, under the same rules as the address itself, so its low bits (`(address & ^63) & 15`) are a plain value again; a goroutine stack moves by a multiple of 2,048 bytes. Any other mix with a stack address, such as the difference with a heap address or an address rounded to 4,096, stays tainted. No `ContextGoManaged` function, with calls or without, may return such a value (`ErrUnsupported`): it dangles once the function returns, and the Go caller could take it for a pointer. In the other contexts an area's address may be passed to a C callee that does not keep it, or returned; after the function returns it is a dangling number, the host's responsibility like any other integer. Raw `OpStackAddress` is a trusted API, as computed-address loads are; `StackData` views add the bounds-checked `Index` and the hardened clamp.

Callable templates enforce actual stack use at Bind: goroutine-stack entries without a stack check (`ContextNative`) are limited to 640 bytes (240 on 386), including outgoing call space, regardless of `StackPolicy.BytesAvailable`. Larger frames return `ErrBackendLimit`. `ContextGoManaged` functions check their own frames in their split prologue (see [Calling Go code from within](#calling-go-code-from-within)): the runtime grows the goroutine stack for them, by induction every frame is either checked or runs within Go's 800-byte nosplit allowance below a checked one, and exhausting the stack is the runtime's "goroutine stack exceeds" fatal error, which stops the whole process: a host that compiles recursive programs from untrusted input must bound their recursion depth in the IR, for example with a depth parameter or counter checked before each recursive `CallGo`. Their split prologue's slow path, which runs before the prologue saves anything, clobbers every register but the stack pointer, frame pointer, link register and g, the C callee-saved ones included: a Go-managed C entry may be entered only through nyanjit's trampolines (`Code.Call` and `CallPair`), which preserve nothing across the call and provide g and the spill area, never from C code or through a raw entry address; the package-level `execution.Call` helpers panic for a bound Go-managed entry with a split prologue. Its `Report` therefore lists, besides what the body writes, every register a Go call may clobber (the stack check's scratch registers, the slow path's link moves and the link register included), as a `ContextGoManaged` function's report always does. A `ContextNative` function with `OpStorePointer` is limited to 464 bytes on arm64 and 576 on amd64, checked by `Lower` and `Emitter` (see [Storing Go pointers](#storing-go-pointers)). Foreign entries use a thread stack, whose guard page an overflowing frame must not skip: every frame above 4096 bytes, at both tiers and in every context, probes the stack as it opens, storing at most 4096 bytes below the last address it touched (on riscv64 and loong64, 2032 bytes below the entry first, then every 4064 bytes), down to its bottom, before the stack pointer moves once; frames of 4096 bytes or less are unchanged. A thread stack's guard is at least one 4 KiB page, so an overflow faults in the guard instead of writing below it. Bind accepts foreign frames up to 1 MiB, the frame bound of every target (256 KiB on darwin/arm64, whose secondary threads have 512 KiB stacks); `ContextExternal` functions, which are never bound, get the same probes. The probes may reach 1 MiB below the stack pointer: on a grows-down main-thread stack, older kernels (x86 before Linux 4.20) refuse to grow the stack for such accesses, which crashes the process instead of corrupting memory. Raw `execution.NewCode` code may declare a foreign frame of up to 1 MiB (256 KiB on darwin/arm64), and code whose frame is above 4096 bytes must probe the stack itself. `CallC` chains between generated foreign functions have no total stack bound; the host must bound their nesting and recursion. A chain of `TailCallC` calls uses one frame, so code that recurses only through tail calls needs no such bound. Lower, listings and raw byte emission may describe larger bodies; placing such bytes on an execution stack is an unsafe caller responsibility. Raw `execution.CodeOptions.StackBytes` must declare the actual stack bound.

`compile.Func.Harden` is an opt-in mode for constant blinding, randomized entry placement and bounds-edge speculation protection. Blinding and mapping placement support all six targets; hardened control-flow programs support amd64, 386, arm64 and ppc64le, and return `ErrUnsupported` on riscv64 and loong64, which define no speculation barrier. Both tiers give these guarantees and accept the same hardened programs; their code differs. See [optional hardening](docs/optional-hardening-design.md) for the target contracts, costs and limits.

Callable `CallGo` targets must be fixed, closure-free, splittable Go function entries, supplied as constants or symbol bindings: ordinary Go functions, or the exact entries of bound Go-ABI `ContextGoManaged` `Code`s (`EntryAddress`, or `BindGroup` members), whose split prologues make them splittable, called with their own signature. Target proof recognizes constants, symbols, native-width casts, `Select`, and scalar Vars (including mutable and captured Vars) whose initializer and every assignment have fixed targets. Every candidate is checked at `Bind`, including candidates on unreachable paths or assigned after the call. Targets derived from parameters, loads, arithmetic or label parameters remain invalid. Dynamic targets, interior PCs and other generated entries (C-ABI Go-managed, `ContextNative`, foreign, raw `NewCode` mappings) are rejected, so every generated frame on the goroutine stack checks the stack or runs within the nosplit allowance below one that did. Known runtime, reflection, execution and purego trampolines are rejected. Entry metadata cannot prove arbitrary host functions are splittable: the host must never supply NOSPLIT forwarders that enter generated code. Use an ordinary Go callback to return to the checked `Code` API when reentry is needed. Raw byte emission, `EntryAddress` and the package-level `execution.Call` are trusted paths that bypass stack, managed-entry, aggregate-type and lifetime checks.

In a CGO_ENABLED=0 build, `backend/execution` supplies the Go runtime's cgo hooks
itself, so the binary is dynamically linked against `libc.so.6` and
`libpthread.so.0`. A binary can hold only one such provider: if it also links
purego (whose `internal/fakecgo` is another), build with
`-tags=nyanjit_no_fakecgo`; the link otherwise fails with "duplicated definition
of symbol _cgo_init". With CGO_ENABLED=1, `runtime/cgo` provides them. On
darwin/arm64 the hooks come from `/usr/lib/libSystem.B.dylib`, which every
darwin binary links. A darwin build with `-tags=nyanjit_no_fakecgo` and
CGO_ENABLED=0 makes its C calls through the darwin runtime's libSystem call
path, whether or not another provider is linked; there,
`RegisterForeignCallback` and the C calls of `ContextGoManaged` code return
errors matching `execution.ErrUnsupported`.

For a static Linux executable that needs no Go-to-C transitions, use
`CGO_ENABLED=0 go build -tags=nyanjit_no_fakecgo ./examples/add`.
This omits NyanJIT's provider. Other dependencies can still introduce
dynamic linking. Without any provider, native calls like the example's
C-ABI entry work, but binding foreign code and registering foreign
callbacks return errors matching `execution.ErrUnsupported`.
`execution.CallForeign` panics with a matching error.

Managed `Bind` permanently retains code and metadata even after `Close`. Reuse bound code; registration is capped at `goregister.MaxRegisteredFunctions` (4,096 per process; a `BindGroup` takes one), with `ErrRegistrationLimit` and `RegisteredFunctions` for graceful exhaustion. A registration is permanent: the Go runtime cannot unregister a module, so each Go-managed `Bind` or `BindGroup` (each bound program or group) keeps its registration for the life of the process, and `Close` does not return it. A host that binds Go-managed code repeatedly runs out after 4,096 bindings; bind once and reuse, or group functions with `BindGroup`. A `ContextGoManaged` loop without Go calls delays GC and stop-the-world operations until it ends, unless it runs in an async-safe scope (`Builder.Enter(builder.AsyncSafe)`). Then the runtime preempts it as it preempts compiled Go code, within about one scheduler tick (10 ms) for a time slice and a few microseconds for a collection. The exceptions are: on ppc64le, the code between a vector's computation and its last use (the runtime saves no vector register there, so a marked scope keeps vectors in memory where each of its blocks begins, and its loops do not count in CTR: a loop whose body is mostly vector code has few preemptible points and may run several scheduler ticks before it stops); Go releases other than 1.26 and 1.27; processes run with `GODEBUG=asyncpreemptoff=1`; and the compiler's own uninterruptible sequences inside the scope (frame entry and exit, write barriers). Code outside async-safe scopes, and every function of the other contexts, is never preempted asynchronously: do not run unbounded loops there in-process. Build with `-tags=nyanjit_no_goregister` to exclude the Go registration linknames; managed binding then returns `compile.ErrUnsupported`. Registration must not run concurrently with cgo `plugin.Open`: the Go runtime's plugin loader and JIT registrar do not share a lock; serialize those operations in the application.

## Packages

| Package | Module | Role |
| --- | --- | --- |
| `nyanjit` | main | `Builder` (with `Value`, `Var`, `Label`, `Predicate`, `VMask`), `Data` views for struct, array and slice parameters and for captured Go memory (`ValueCell`, `SliceCell`), and the one-shot `Compile`. |
| `nyanjit/builder` | main | The Builder's implementation, returning an error from each operation instead of deferring it to `Finish`. |
| `nyanjit/ir` | main | The IR, its specification and validation. Also `SealedProgram` and `Analysis`, plus `ProgramBuilder` for front ends that emit IR directly. |
| `nyanjit/compile` | main | `NewTarget`, `Target`, `Func`, `Lower`, `Unit` and `Emitter`: lowering NyanJIT IR to native code. |
| `nyanjit/foreign` | main | C ABI foreign functions and Go callbacks as call targets. |
| `nyanjit/instrument/...` | main | Instrumentation only: `workload` (benchmark programs), `abicheck` (checks that callee-saved registers survive), `irinterp` (reference interpreter) and `irconform` (conformance suite). Production code must not import these packages. |
| `nyanjit/backend/op` | backend | Operation vocabulary: opcodes, conditions, byte orders. |
| `nyanjit/backend/abi` | backend | Calling conventions, call effects, CPU profiles, stack policies, emission reports. |
| `nyanjit/backend/target/...` | backend | Per-ISA register files, policies, assemblers (bytes and text), sizes and Go frames. |
| `nyanjit/backend/machine` | backend | IR-independent machine instruction stream: labels, layout, branch relaxation, literal pools, relocations. |
| `nyanjit/backend/sequence` | backend | Target-independent instruction sequences built from machine primitives: the resume-record `Checkpoint`, `CheckpointStart` and `Resume`. |
| `nyanjit/backend/regalloc` | backend | Register allocation: the `Allocator` protocol (`Batch`, `Online`, `Verify`), the client-driven `Residency` and their primitives. |
| `nyanjit/backend/execution` | backend | Executable memory, `Template`, `Arena`, `Bind`, `Code`, typed Go function views. |
| `nyanjit/backend/goregister` | backend | Go runtime frame registration. |
| `nyanjit/backend/cpuprofile` | backend | Host ISA feature detection. |

Each package imports only packages below it:

```text
cell, foreign                     helpers built on the Builder
nyanjit (root)                    Builder and Compile
builder                           the Builder's implementation
compile                           NewTarget, Lower, Unit, Emitter; selection from IR into machine instructions
ir                                sealed programs and their analyses
──────────────────────────────── backend module ────────────────────────────────
cpuprofile                        host ISA feature discovery
execution                         executable memory and the call boundary
target/amd64 … target/riscv64     per-architecture policy, sizes, assemblers and Go frames
sequence                          instruction sequences composed from machine primitives
machine                           selected instructions, the stream and its layout
abi, regalloc, goregister         ABIs and reports, register allocation, Go runtime registration
op                                operation vocabulary: opcodes, conditions, byte orders
```

The main module requires `backend`; `backend` never imports NyanJIT's IR, Builder or compiler, and `backend/go.mod` does not require the main module. A test (`instrument/imports_test.go`) checks both on every Linux target, test files included. `ir` re-exports the `op` vocabulary under the same names (`ir.OpAdd` is `op.OpAdd`), so IR code does not import `op`. The `instrument/` packages sit outside the stack: they may import anything, and only tests, benchmarks, examples and other `instrument/` packages may import them.

All of these packages are public, supported APIs. NyanJIT is not published yet, so exported APIs may still change. Construct exported structs with keyed fields: field order is not part of the API. `go vet` flags unkeyed literals of imported structs.

## FAQ

**Can I inspect code without executing it?** Yes. `Unit.Report` and `Unit.Listing` never encode or map anything. `Unit.Template` gives bytes, relocation records and the report; `Template.Bytes` returns fully linked bytes when a mapping address is unnecessary. For 386 literal-pool loads it returns `compile.ErrCodeBaseRequired`; use `Template.Bind` to map and link automatically, or `Template.LinkAt` when the final address is known. Lower code meant for another process (an executable file, for example) with `compile.ContextExternal`, which permits system calls and encodes for any target. An external unit that uses `FSin`, `FCos` or `FTan` carries their 4/π table after its code; on 386 its address is absolute, so `Bytes` returns `compile.ErrCodeBaseRequired` and `LinkAt` links it.

**Can generated code call Go functions?** Yes, with `Func{Context: compile.ContextGoManaged}`, which registers the pointer-free generated frame with the Go runtime. A C ABI entry can reach this path through a Go runtime callback trampoline. Arbitrary foreign threads cannot call Go through generated code.

**When is a value invalid in another block?** When its definition does not dominate that block, for example a value defined in one arm of a branch and used after the arms merge. Keep it in a `Var`, set on each arm. Values created inside a scope also expire at its `Leave` unless they are exported.

**Is a `Target` safe to share?** Yes. It is meant to be shared: its buffer pool is what makes repeated compilation cheap, and `NewTarget` returns the same Target for equal specs. With `Harden` disabled, the same program and function settings give identical output whether a Target is fresh or warm, and with or without concurrent use.

**Which targets can execute code?** Linux/amd64 and Linux/arm64 are primary. Linux/386, riscv64, ppc64le (POWER8+) and loong64 are experimental, and so is darwin/arm64, with the entry kinds of Linux/arm64 (see [What is NyanJIT](#what-is-nyanjit)). All six support integer, memory, control-flow, ABI and FP32/FP64 operations; ppc64le and loong64 also support C calls and callbacks and registered pointer-free Go calls. Unsupported lowering returns an error.

## Development

The repository holds several modules: the main module, `backend/`, `e2e/`, `e2e/ppc64cgo/` and `examples/snake_termbox/`. A `go.work` at the root joins them, so edits in `backend/` are seen by the main module without a release. `go test ./...` at the root does not descend into the other modules; test the toolkit with `go -C backend test ./...`. CI also tests each module with `GOWORK=off`, where the main module finds the toolkit through the `replace` in its `go.mod`, so nothing depends on resolution that only the workspace provides. `scripts/vet-all.sh` vets the main and backend modules for every supported Linux architecture, plus the unsupported linux/ppc64 and openbsd/ppc64 build stubs. It also vets snake_termbox on its supported architectures and the E2E harness on the host.

Prefer unexported implementation helpers in the package that uses them. Do not add `internal/` packages: anything shared between packages is a designed public API, and measurement or checking tools go under `instrument/`.

### Performance

CI runs compile-time scaling gates (`NYANJIT_PERF_SCALING=1`) for the workloads in `instrument/workload`. These bound growth for the tested shapes and sizes. Large programs can exceed scratch-retention budgets and regrow buffers on each compilation; [TODO.md](TODO.md#compile-time-scaling-found-in-review-2026-10-24) records those measurements and the alias-chain allocation fix.

A shared `Target` reuses compilation buffers across lowerings and goroutines. Each lowering leases private scratch storage from its target's pool; lazy outputs own their storage. The pool drops pointer-bearing machine buffers over 1 MiB individually, then applies retention budgets of 32 MiB per entry and 4 MiB per remaining buffer. When an earlier lowering within the last 16 also needed machine or selection buffers over 1 MiB, the demand recurs: those buffers stay, bounded only by the 32 MiB entry budget, so a repeated large lowering reuses its instruction streams instead of regrowing them. Each buffer records its own demand, including demand whose buffer was dropped, so a regrown stream doubles straight toward it. While retained scratch exceeds 256 KiB, its recent high-water mark decays by one sixteenth per compile. Slice buffers over 4 KiB whose capacity exceeds four times that mark are discarded individually; scope maps follow the same policy using entry counts. When the total budget is exceeded, the largest releasable buffers and individual scope rows are discarded first until it is met; unrelated smaller buffers stay reusable. This preserves reuse across big/tiny alternations while shedding excess capacity after sustained smaller workloads. The Go garbage collector may discard pooled storage at any collection, so reuse is an optimization rather than a lifetime guarantee. Runtime unwind tables are generated only for managed templates.

#### Optimized Stream compilation

On one Linux arm64 core with Go 1.27.4, optimized Stream compilation took
11.5% less time across the seven jitbench kernels at both integer widths
(geometric mean, Builder creation through Lower). Baseline compilation took
1.4% less time. These measurements compare the three shared-engine changes
in 1d52bbe, 8adc4c5 and c31ccc4 against ed83a42 in isolation.

The benefit depends on the workload. Replaying 158 scalar functions at the
optimized tier took 26.3% less time and reduced allocations from 13.28 MB
to 4.06 MB per pass. The full 166-function nyanvm replay with its usual
tier choices took 2.84 ms in both builds. Both replays included Template
and FaultTable. A test forcing [late SSA fallback](docs/dual-tier-design.md#segment-front-ends)
took 1.9% longer to compile. These figures measure compiler work only.

A separate follow-up measured the cost of expanding compact instructions
directly into the destination array. Against 19d3e1a, the 607-instruction
fallback case took 1.6% less time to compile and 2.8% less time including
the first `RegisterScopes` call. Repeated queries on that SSA Unit were
flat. On a 1,125-instruction scalar Stream that stayed on the shared
engine, repeated queries took 23.8% less time. Each query on that path
expands the compact recording. These are paired medians from eight short
runs on one Linux arm64 core.

#### Nested loop compilation

On one Linux arm64 core, compiling the `nested-loops` workload at depth
1,600 took 3.66–3.67 ms after the loop analysis and alignment changes,
down from 49.48–49.69 ms at 1510633. In two runs of `TestPrepareScaling`,
fitted growth per doubling fell from 3.67× to 2.20–2.21× across depths
200, 400, 800 and 1,600. The test uses prebuilt IR and excludes executable
mapping. These results apply to the tested depths. Liveness storage still
grows with both the block count and the number of variable parts.

#### Foreign callback cost

A Go to C to Go round trip through `execution.CallForeign` and an identity-plus-one
callback takes 75.7 ns with zero allocations on Linux/arm64 (Cortex-X925, Go 1.27.4,
CGO_ENABLED=0, GOMAXPROCS=1, median of five 500 ms runs of
`compile.BenchmarkCallForeignCallback`). Registration is outside the timed loop.

#### Comparison with other JIT compilers

The harnesses in [instrument/jitbench](instrument/jitbench/README.md) build the same kernels with each engine's own API and check that they return the same results; `instrument/jitbench/run.sh` runs them all and prints tables like these. The measurements were taken on one Arm Cortex-X925 core under Linux, with one kernel per process, using sljit 39c508d, TPDE-LLVM 9779acf with LLVM 19 IR, and Cranelift 0.137. **Compile** is the time from IR construction through finished machine code. For TPDE and Cranelift it includes building their IR, and for NyanJIT it ends at `Lower` (building the Template adds 0.3–0.4 µs at the baseline tier). It excludes mapping the code executable, which costs about 5 µs per small function for NyanJIT, 7 µs for TPDE and 8 µs for Cranelift. sljit's figure includes allocation from its own reused executable pool.

| Kernel | What it does |
| --- | --- |
| `tiny` | One addition and a return |
| `chain1000` | 4,000 straight-line integer operations (multiply, shift, xor, add) |
| `loop` | A counted loop of 10M iterations with one accumulator |
| `pressure` | A loop that updates 16 accumulators, 1M iterations |
| `collatz` | Nested loops with data-dependent branches |
| `fp` | A degree-8 float polynomial and a float compare per iteration, 1M iterations |

Compile time in µs:

| Kernel | NyanJIT baseline | NyanJIT optimized | sljit | TPDE | Cranelift (`speed`) | Cranelift (`none`, single-pass) |
| --- | --- | --- | --- | --- | --- | --- |
| `tiny` | 1.59 | 2.06 | 0.52 | 1.01 | 6.81 | 4.07 |
| `chain1000` | 224 | 355 | 46.0 | 331 | 3,179 | 1,293 |
| `loop` | 4.08 | 6.54 | 0.64 | 2.02 | 15.8 | 8.50 |
| `pressure` | 11.6 | 20.1 | 1.27 | 7.58 | 63.5 | 28.7 |
| `collatz` | 6.38 | 11.4 | 0.79 | 2.96 | 24.1 | 13.2 |
| `fp` | 9.35 | 13.5 | 1.01 | 4.14 | 34.3 | 17.6 |

Run time in ms:

| Kernel | NyanJIT baseline | NyanJIT optimized | sljit | TPDE | Cranelift (`speed`) | Cranelift (`none`, single-pass) |
| --- | --- | --- | --- | --- | --- | --- |
| `loop` | 2.59 | 2.61 | 3.41 | 17.6 | 3.20 | 31.8 |
| `pressure` | 1.29 | 1.29 | 1.29 | 3.78 | 1.27 | 6.04 |
| `collatz` | 9.01 | 9.01 | 9.28 | 24.2 | 9.28 | 38.9 |
| `fp` | 1.37 | 1.38 | 1.42 | 3.20 | 1.65 | 4.62 |

sljit is a macro assembler: the caller assigns registers, so it compiles 3 to 9 times faster than the NyanJIT baseline tier, and its code is comparable. The baseline tier compiles 1.5 to 2.3 times slower than TPDE on the small kernels and faster on `chain1000`. On these kernels, the baseline tier's code runs 2.3 to 6.8 times faster than TPDE's code. It is within 2% of Cranelift's `speed` configuration on `pressure` and faster on the others. The TPDE column uses LLVM IR in SSA form, which compiled as fast (within 1% on `tiny`) or faster and produced faster code than the `alloca` form in this test. The optimized tier lowers these kernels with the baseline engine: it compiles 2.1 to 9.0 times faster than Cranelift's `speed` configuration, with similar run time, and 1.3 to 1.8 times slower than the baseline tier, because a Builder bound to it also records the function, for the SSA pipeline it falls back to, and checks every IR rule.

### Cross-platform E2E tests

Run `./e2e/run.sh` to build the test container and run the Starlark matrix. Use `./e2e/run.sh e2e/smoke.star -os linux -arch riscv64` for one smoke target. The container needs Docker, privileged mode and a Linux 6.7+ kernel; `/dev/kvm` is optional and accelerates same-architecture VM guests. It stores runtime overlays, build caches and results in the `nyanjit-e2e-cache` volume. See [e2e/README.md](e2e/README.md) for runner details, expected skips, results and image licensing.

## License

nyanjit is licensed under the [Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE) for attribution.
