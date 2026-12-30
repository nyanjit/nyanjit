# Fault tables

A *faulting access* is a load, store or atomic operation whose fault the program handles itself, the way a binary translator or a runtime with guard pages does: instead of checking an address before each access, it emits the plain instruction, and when the access faults its own signal handler resumes the function at a handler block, with every value live at the access intact. The IR spells it `TermAccess` with `OpFaultAddress` ([the IR reference](ir.md#412-faulting-accesses)); the Builders spell it `OnFault(handler)` right after the access and `FaultAddress()` in the handler.

```go
h := b.NewLabel()
v := b.Load64(addr)
b.OnFault(h)        // the block ends at the load; the code below runs when it completes
b.Return(b.Add(v, x))
b.Bind(h)           // entered when the load faults
fault := b.FaultAddress()
b.Return(b.Add(b.CastUnsigned(fault, 64), x))
```

Lowering records, for each access, the code range where it may fault and where its handler starts. nyanjit installs no signal handler, keeps no registry and does nothing at fault time: the program's handler finds the faulting PC in the table and resumes there.

## The table

```go
type FaultTable struct {
	AddressRegister uint16       // DWARF number of the fault-address register
	Entries         []FaultEntry // sorted by Start, not overlapping
}

type FaultEntry struct {
	Start, End, Target int
}

func (u *Unit) FaultTable() (FaultTable, error)
```

- **Entries.** A fault at an offset in `[Start, End)` resumes at `Target`, with every register as at the fault except the PC and `AddressRegister`. A range rather than one PC covers forms that are several instructions (an address materialized first, x86's variable lengths, a 386 pair, a riscv64 byte split); inside a range the code writes only the access's destination and the target's scratch registers. Several accesses may share a `Target`'s handler block, each through its own target when their edges move different values.
- **Offsets** are bytes from the start of the unit's code, the bytes `Template.Bytes` and `LinkAt` return, final once `Lower` returns, as for [frame tables](frame-tables.md). Add `Code.EntryAddress()` (the code's first byte) for absolute addresses; hardening's randomized entry moves the whole body.
- **No entries** without faulting accesses. A nil `Unit` returns `ErrInvalidFunction`.
- **AddressRegister** names the register in which the resuming handler passes the fault address, which `OpFaultAddress` reads:

| target | AddressRegister | register |
|---|---|---|
| arm64 | 16 | X16 |
| amd64 | 11 | R11 |
| 386 | 1 | ECX |
| riscv64 | 28 | X28 (T3) |
| loong64 | 12 | R12 |
| ppc64le | 12 | R12 |

The table lives on the `Unit` only; `Template` and `Code` do not carry it, so keep it beside the `Code` the unit's template binds.

## The program's signal handler

The protocol below is Linux's. On darwin/arm64 (experimental) the tables are the same, but no handler protocol is documented or tested yet: darwin's `siginfo_t` and `ucontext_t` differ (`si_addr` at offset 24; `uc_mcontext` is a pointer, with X16 at +144 and the PC at +272), `sigaction` must go through libSystem, and both `SIGBUS` and `SIGSEGV` must be hooked. Until that is done, use faulting accesses on Linux only.

The handler is the program's own; nyanjit cannot check it, and a wrong `ucontext` offset, a lookup that is not async-signal-safe or a stale range gives silent corruption or a jump into unrelated code. It must:

1. **Install ahead of Go's**, after the runtime has initialized: `rt_sigaction` for `SIGSEGV` and `SIGBUS` by raw system call, saving Go's actions, and installing the handler with Go's flags (`SA_SIGINFO | SA_ONSTACK | SA_RESTART`, and on amd64 Go's `SA_RESTORER` with its restorer) and mask. `SA_ONSTACK` makes it run on the thread's signal stack, which Go installs on every thread it creates.
2. **Be non-Go machine code.** It runs with arbitrary register state: no `g`, no stack growth, no allocation, no locks. Go assembly (`TEXT ·h(SB),NOSPLIT|NOFRAME,$0`, its ABI0 address taken through a `DATA` word), nyanjit-generated C code, or raw bytes all work.
3. **Look the PC up** in an immutable sorted array of absolute ranges published through an atomic pointer. A replaced array is freed only once no handler can still read it.
4. **On a hit**, when `si_code > 0` (so a `kill` or `tgkill` naming that PC is not taken for a fault): set the `ucontext` PC to `entry+Target`, write `si_addr` into `AddressRegister`'s `ucontext` slot, and return; `sigreturn` restores everything else. **On a miss**, tail-jump to Go's saved handler with the original arguments, so Go's own faults (nil checks, `debug.SetPanicOnFault`) still work.
5. **Unregister a Code's ranges before `Code.Close`**: arena pages are reused, and a stale range would send a fault in new code to an unrelated target.

**Why Go's handler cannot be used.** In non-Go code on a goroutine stack, Go's `sighandler` injects `sigpanic`, which throws "unexpected fault address ... fatal error: fault" unless `SetPanicOnFault` is set, and even then a panic loses the generated frame's state; on the system or signal stack it throws at once (Go 1.27.4, `runtime/signal_unix.go`). Go never reinstalls `SIGSEGV` or `SIGBUS` after initialization (they are `_SigPanic`, not `_SigNotify`, so `os/signal` does not touch them), which keeps the program's handler in place. On arm64, Go's `sigtramp` finds `g` in X28 in programs without cgo, and generated code never allocates X28, so unrelated signals (`SIGURG`, `SIGPROF`) that arrive in generated code still work.

**Signal frame slots.** The PC and `AddressRegister` slots in Linux's `ucontext_t`, and `si_addr` in `siginfo_t` (offset 16, 12 on 386), as the tests use them:

| target | PC | AddressRegister |
|---|---|---|
| arm64 | 440 (`uc_mcontext.pc`) | 312 (`regs[16]`) |
| amd64 | 168 (`REG_RIP`) | 64 (`REG_R11`) |
| 386 | 76 (`EIP`) | 60 (`ECX`) |
| riscv64 | 176 (`sc_regs.pc`) | 400 (`x28`) |
| loong64 | 176 (`sc_pc`) | 280 (`sc_regs[12]`) |
| ppc64le | `nip`, 256 bytes into `*uc_mcontext.regs` (the pointer at 224) | `gpr[12]`, 96 bytes into it |

**The reference handler.** The tests' handler (`integration/fault_handler_linux_test.go`) is itself generated by nyanjit: a C-ABI `ContextForeign` function with a platform stack, which the kernel enters as `(signal, siginfo, ucontext)`. It reads the PC, scans its table, and on a hit stores the target and `si_addr`; on a miss it tail-calls the handler it replaced (`TailCallC`). It runs on all six targets, natively and under QEMU user mode, and omits the `si_code` check and the lock-free publication a production handler needs.

## What the handler block is guaranteed

- **Registers and Vars.** Every value live into the handler (used there or passed on the fault edge) and every Var has its value at the access. Values that do not fit in registers are in their frame slots, as the edge expects.
- **Loads.** A faulting load wrote nothing the program can see; its value does not exist on the fault edge.
- **Stores.** A faulting store wrote nothing when it lies in one page. A store that crosses into an inaccessible page, a vector store, and a store a target splits (an unaligned 16- or 32-bit store on riscv64 without `Aligned`, a 64-bit store on 386) may have written any of its bytes in accessible memory; all other memory is unchanged, as the architectures permit for such stores in hardware.
- **The fault address** is what the handler wrote into `AddressRegister`, at the kernel's precision, which may be coarser than the access for some forms (arm64 may report an address within the faulting granule). The tests see the first inaccessible byte on all six targets, natively and under QEMU user mode.
- **Ordering.** Nothing after the access in program order executes before it faults.

## Where faulting accesses are supported

- **Contexts.** Every context but `ContextGoManaged`: `ContextNative`, `ContextForeign` and `ContextExternal`. A Go-managed function returns an error wrapping `ErrUnsupported`: the Go runtime treats its frames as Go code, and resuming at a fault target is outside what it models. Async-safe scopes, which only `ContextGoManaged` functions have, are therefore not involved: no access PC lies in an async-safe range. If Go-managed functions gain faulting accesses, their fault stubs are out-of-line code, which `AsyncSafe` already leaves unsafe.
- **Tiers.** The baseline engine lowers them on all six targets, at both tiers, sealed programs and Streams alike, hardened or not; a program with one never takes the SSA pipeline, and `compile.Emitter` refuses one.
- **Operations.** Plain loads and stores of every width and byte order, native 128-bit `VLoad` and `VStore` on arm64, amd64, loong64 and ppc64le, and every atomic operation but `Fence` at every width and order, on all six targets. The entry of an atomic covers its whole expansion: its barriers, and every access of a load-reserved/store-conditional or compare-exchange loop, any of which may fault. Where a misaligned atomic, which is invalid IR, raises SIGBUS (arm64, riscv64, loong64, ppc64le), it does so inside the entry too. An access that lowering would split into several returns `ErrUnsupported`: a vector access without native vectors (386, riscv64), in a `TierBaseline` Stream (which scalarizes vectors lane by lane), or in the allocation-check build. `StorePointer` cannot be guarded.
- **Frame tables.** `Unit.FrameTable` is defined at every access and every fault target, the stubs after the epilogue included, so a backtrace from the handler block finds the callers.
- **Hardening.** Hardened code keeps the table exact. The consumer's range table is a jump table into generated code: publish it in memory that is read-only afterwards. Fault targets are reached only by a return from the signal handler, never speculatively.

## Cost

Each guarded access ends its block, which costs no more than the branch of an explicit check. Values live into the handler stay live through the access, which may cost registers or moves; fusions across the access (a sign-extending load with its extension, flag reuse) are lost. A fault edge that moves values, or whose handler reads the fault address, goes through a stub after the epilogue whose first instruction saves `AddressRegister` in a frame slot, so the hot path carries no moves. A 64-bit atomic on 386 always takes a stub, which first restores the two registers its expansion overwrites. In a function with faulting accesses, vector constants are not pinned in registers.

## Testing with the interpreter

`instrument/irinterp`'s `Options.Fault(address, bytes, write)` is asked before each access that ends a `TermAccess` segment; when it reports a fault, the access does not happen, control takes the fault edge, and `OpFaultAddress` returns the address it gave. Without it no access faults. A test can so inject faults at chosen accesses and compare the interpreter with native runs that fault on guard pages.
