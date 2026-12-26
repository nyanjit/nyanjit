# Lazy frames on all targets (shrink-wrapping): design, 2026-12-26

Status: proposal for the user's review. Stage 0 (arm64 `ContextExternal` frameless tail exits) landed with this document; nothing else here is implemented or approved. Every exported identifier or signature below is a proposal that needs the user's approval before any code is written (CLAUDE.md, "API"). Code references are to HEAD 04521ab.

The user's direction (2026-12-26), for nyancc's request that functions with a tail call stop building their frame on every entry:

- do the arm64 `ContextExternal` change now (stage 0);
- write one design for all six targets;
- under the Go ABI, the frame is rebuilt whenever the Go runtime can observe the function: a Go callee panics, the collector scans the stack, the stack moves or grows, or the function is preempted.

## 1. Goal

A function opens its frame only on the paths that need one, and leaves it before every exit those paths reach. Paths without calls, spills, saves or stack areas run frameless and return or tail-call without any frame code. That covers C's early-out functions (`if (!p) { log_(21); return 1; } return check(p);`) and the SQLite chains nyancc measured.

nyancc's numbers (SQLite speedtest1, size 20, cycles, diagnostic, `/home/moriyoshi/src/nyancc/docs/PERF-GAPS.md` last two sections):
- frameless tail exits beside a cold call: 0.44% fewer instructions, about 0.3% fewer cycles;
- void tail calls (a separate contract change), 1.0% to 1.9%;
- dropping area zeroing (`Func.SkipStackAreaZeroing`, approved separately), 0.9% to 1.0%.

The original cold-call wrap (7c14c0b, journal 2026-12-18) saved about 10 and 18 ms across two SQLite layouts, with mixed PMU results and +1.01% warm compile time.

## 2. What exists

### 2.1 The baseline engine's cold-call wrap (arm64 only)

`finish` (`compile/baseline_emit.go:217`) builds the frame eagerly: `FrameEnter`, callee saves, area zeroing, then the body (`baseline_emit.go:291-300`). After allocation, two rewrites remove frame code:

- **`arm64LeafTails`** (`baseline_emit.go:1402`). A call-free function whose exits are tail calls drops its frame altogether (`used = 0`, `baseline_emit.go:242-245`), and the tail-call jumps become direct branches. It is all or nothing: one real call keeps the frame everywhere.
- **`wrapFrame`/`wrapColdCalls`** (`baseline_emit.go:1276`, `1283-1398`, called at `387`). They take a function whose whole frame is the 32-byte AAPCS64 record (`frame == 32`, no callee saves, no slots beyond the reserved one), drop the entry `FrameEnter` and each `FrameLeave`+`ret`, and wrap each `pkCall` as `FrameEnter, call, FrameLeave`. This is per-call regions, not one save point.

Every guard in `wrapColdCalls` (`baseline_emit.go:1288-1296`) and `coldCalls` (`compile/baseline_alloc.go:2023-2044`), and why it is there:

| guard | reason |
|---|---|
| `optimizeARM64()` (`baseline_alloc.go:4995`): arm64, `TierOptimized`, not `Harden` | scope and compile cost; `Harden` keeps fixed layouts |
| `Context == ContextExternal`, `frameRecord` | Go-managed and gateway entries keep their frame contracts (Go unwinder, gateway trampolines); only the AAPCS64 record form is modelled |
| `PCRelativeSymbols` | the physical allowlist covers only the PC-relative symbol forms; why absolute forms were left out is not recorded |
| `frameValues` | `OpReturnAddress`/`OpFrameAddress` read X29 and X30, so they need one frame state |
| `async` | async-safe ranges need an exact SP delta and the return address where the runtime looks |
| `fault.any` | a fault landing must have one frame state, whichever PC faulted |
| `checkpoints` | a landing sets X29 to SP, as the frame record keeps it (`baseline_emit.go:265-268`) |
| `hasTailCall` | the shared tail-call epilogues (`compile/baseline_tailcall.go:9-13`) assume the frame is open. **Stage 0 removes this guard.** |
| `hasTable` | a jump or embedded table; kept out of the allowlist |
| `len(params) > 8` | stack arguments are read at frame-relative offsets |
| `len(scopes) != 1` | scope exits (write-backs, async-safe marks) are not modelled |
| `backEdge`, `len(blocks) > 64`, depth 0, at most one call per path, `rfEffect` calls | cost: no frame traffic in loops; the analysis uses 64-bit block sets; a second call on a path would open the frame twice |
| record allowlist (`baseline_emit.go:1352-1371`) | no SP-relative access, save or frame observer between the rewritten points |

### 2.2 The optimized tier's SSA pipeline

`TierOptimized` vector programs, and programs the engine refuses, open the frame once at the entry (`compile/emitter_control.go:1221`, `compile/emitter.go:513`) and have no lazy frames. Tail calls replace the final `OpCallC` with an exit that restores the saves and ends with `machine.OpTailCall` (`compile/tailcall.go:9-14`, `emitTailCallExit` at `tailcall.go:46`). This design leaves that pipeline alone (open question Q6).

### 2.3 Tail calls

`checkTailCall` (`compile/tailcall.go:79`) admits `abi.C` in `ContextForeign` or `ContextExternal` only, with register arguments, and on 386 no more words than the entry's own. In the baseline engine (`baseline_tailcall.go`), a tail-call block places the target and arguments, then jumps to a tail-call epilogue after the function's epilogue: one epilogue per 386 word count. That epilogue restores the saves and ends with `pkTailCall`, which encodes `OpTailCall` with the frame size (`Imm`). Go-ABI and Go-managed functions never make tail calls, and this design keeps it that way.

## 3. Targets

What a frame is on each target, and what opening one lazily costs. The sizes are the FORMS.md rows.

| target | frame (C, `StackPlatform`) | lazy open / close | return address when frameless | red zone | notes |
|---|---|---|---|---|---|
| arm64 | AAPCS64 record `STP X29, X30, [SP, #-F]!` / `LDP` (`baseline_emit.go:255-262`); Go layout: LR at 0(SP), FP at -8(SP) (`backend/target/arm64/FORMS.md:254-264`, `:293`) | record frame: 4+4 bytes (+ `MOV X29, SP`); above 240 bytes the frame is built in X17 (FORMS 256) | X30 | none on Linux | today's only implementation |
| amd64 | `SUB RSP, imm32` / `ADD` (`backend/target/amd64/FORMS.md:283-289`); 16-byte call alignment | 7+7 bytes | at 0(RSP) from the entry | SysV has 128 bytes, unused by nyanjit; Go has none | cheapest; calls need the frame for alignment anyway |
| 386 | pushes of the saved EBX, ESI, EDI, EBP and then `SUB ESP` (`backend/target/i386/FORMS.md:316-362`, `i386SavedForm`) | 1 byte per push and pop, plus 3-6 for the SUB/ADD | at 0(ESP) | none | tail calls reuse the incoming argument words; Go-managed code keeps all four pushes |
| riscv64 | `ADDI SP, -F`; `SD RA` (and FP), above 2032 bytes in steps; probes above 4096 | 8+8 bytes | RA | none | X31 is the call temporary (async-safe rules) |
| loong64 | `ST.D R1, -F(R3)`; `ADDI.D R3, -F` (`backend/target/loong64/FORMS.md:253-256`); the leaf form keeps RA in R1 | 8+8 bytes | R1 | none | R30 is reserved in async-safe functions |
| ppc64le | ELFv2: `MFLR R0; STD R0, 16(R1); STDU R1, -F(R1)` / `ADDI; LD; MTLR` (LR goes in the caller's frame); Go layout differs | 12+12 bytes | LR | 288-byte protected zone (unused) | `BCL` for tables and literal addresses clobbers LR (`docs/frame-tables.md`, ppc64le); the TOC save slot is in our frame, so a call needs the frame |

Common to all targets:
- A frame above 4096 bytes probes the stack as it opens, so a lazy open of a large frame probes too. That is one more reason to keep opens out of loops.
- `FrameEnter` and `FrameLeave` already carry the whole sequence, so the rewrite moves records and never encodes anything new. Stage 0 needs no FORMS.md row.

## 4. The unwinding consumers

Every consumer reads the frame state per PC, and all but one assume one state for the body.

1. **`Unit.FrameTable`** (`docs/frame-tables.md`, `compile/frame_table_walk.go`).
   - The walk is linear. After a return or a tail call's jump it restores the "body state" (`frame_table_walk.go:28-29`, `:246-252`), meaning code after the exit runs with the frame open.
   - The cold-call wrap works only because its body state is frameless: the entry has no `FrameEnter`, so `endPrologue` takes the entry state.
   - Mixed bodies need a frame state per label: the state an edge carries into the label. Stubs and slow paths reached from both states need one state, or a copy per state.
   - Needed: the engine records `open` per label (it knows the regions), and the walk restores that state at each label instead of after each exit. The rows are already full states (frame-tables.md, "Full states"), so the table format does not change.
2. **Go's unwinder: `goregister.Frame.SP`** (`backend/goregister/register.go:22-71`).
   - The runtime already gets per-PC SP deltas (pcsp). `FrameBytes` is the largest delta, so a PC-varying frame needs no new runtime data.
   - The producers are the exported `GoFrame` functions in `backend/target/*/go_frame.go`, for example arm64 at `go_frame.go:16`. They walk linearly too, and after `OpReturn` they assume the frame is open (`arm64 go_frame.go:66-74`, the same in amd64, riscv64, ppc64, i386 and loong64). A `FrameEnter` at delta != 0 is `ErrInvalidFrame`.
   - Lazy frames need the label state here too. See §6 for the API.
   - `goUnwindFor` (`compile/go_unwind.go:52-58`) rejects an `OpCallGo` at delta 0 (`ErrStackRequired`). That is exactly the invariant the user asked for: a Go callee that panics, or grows or scans the stack, always finds the frame. Keep it, and extend it to Go-managed C calls through the gateway.
3. **Async preemption** (`compile/async_safe.go`, `goregister.Frame.AsyncSafe`, `register.go:52-70`).
   - The protocol already allows frameless PCs: "the return address must be where the Go unwinder looks (0(SP) with a frame open on link-register targets, the link register without one)".
   - Lazy frames must additionally:
     - exclude each `FrameEnter` in the body from the safe ranges, as leaves, returns and tail calls are excluded today (`async_safe.go:14-22`). Between arm64's `STR X30, [SP, #-F]!` and the FP store, the frame is half built.
     - keep LR intact at frameless safe PCs. On ppc64le no `BCL` may be in progress. arm64 X30 is written only by calls, which are framed anyway.
4. **The split prologue** (`compile/split_prologue.go:170`, `splitManaged` at `:393`, README "Calling Go code from within").
   - The check runs at SP delta zero and compares the whole frame with `g.stackguard0`. Its slow path clobbers every register except SP, FP, LR and g, then restarts at the entry.
   - So the check stays at the entry, and it checks the largest frame (the lazy frame's size), even on frameless paths. It cannot move to the lazy open: the arguments would no longer be in their registers, and the slow path would clobber the live state.
   - The slow path runs at delta 0, after the code (`go_unwind.go:61-72`); unchanged.
5. **Stack moves and the collector.**
   - The frame is `PointerFree` and has no maps. `copystack` adjusts frames by pcsp, and the saved FP on amd64 and arm64 by layout.
   - Frameless PCs have delta 0 and no saved FP, the same as Go's own frameless leaves.
   - Stack areas in Go-managed functions are recomputed after calls (`docs/ir.md`, "Go-managed functions that call"), so any use of an area makes its block framed.
6. **Checkpoints and `TermResume`** (`docs/ir.md` §4.9, `frame-tables.md` "Resume"). A landing restores SP as it was at the checkpoint, and on arm64 sets X29 to SP. A checkpointing function keeps eager frames: the guard stays.
7. **Fault handling** (`docs/fault-tables.md`). A landing is one PC with one frame state. Either every PC that can fault to a landing has the landing's state, or faults keep eager frames: the guard stays until a stage proves the states agree.

## 5. Design

### 5.1 One analysis for every target

The engine decides lazy frames once, after allocation and before layout. It reads the allocated physical records per block (`a.main`), as `wrapColdCalls` does today, but the analysis does not depend on the target:

1. **Frame-needing blocks.** A block needs the frame if it has:
   - a `pkCall`, or a Go or system call;
   - a spill, reload or slot address;
   - a stack area access, or the area zeroing;
   - a write to a callee-saved register;
   - an incoming stack-argument access (386, more than 8 parameters elsewhere);
   - a frame observer.

   Each target supplies one predicate over its record kinds: "uses SP-relative storage or clobbers the return address".
2. **One open point**, as LLVM's ShrinkWrap does: the nearest common dominator of the frame-needing blocks, hoisted out of any loop (to the loop's preheader), and to the entry if any block is unreachable from it. The frame is open from the open point to every exit it dominates. Exits it does not dominate run frameless.
   - This handles the nyancc example: the cold block is the open point, its `return 1` is framed, and the tail call to `check` is frameless.
   - It replaces today's per-call regions. One open point means one `FrameEnter` (with the callee saves and the area zeroing after it), so it composes with saves, slots and areas, and it never opens twice on a path.
   - Per-call regions (today's rule) can stay as a refinement for record-only frames. Keep them only if the measurements say so (Q2).
3. **Exits.** Every return and tail call dominated by the open point gets the full epilogue. The others get a frameless epilogue: `ret`, or `pkTailCall` with frame 0, the arm64 `arm64DirectTail` form included. Tail-call epilogues are then shared per (386 words, open) pair instead of per word count.
4. **Labels.** Every label records whether the frame is open on entry. All edges into a label must agree. The open point dominates the framed region, so only a join of framed and frameless paths can disagree. Such a join takes the frame on its frameless edges (the open moves earlier) or falls back to eager frames. Stubs reached from both states are duplicated or keep eager frames, and the first implementation falls back.
5. **Consumers.** Both walks take the label states: the frame table walk (internal) and `GoFrame` (exported, §6). The allocation checker (`checkBaselineAllocationFrame`) asserts that no SP-relative record runs frameless.

### 5.2 Per context

- **`ContextExternal` and `ContextForeign` C:** the full design, on every target.
  - Foreign entries run on thread stacks and are entered through `Code.Call`. Nothing observes them but `FrameTable` and native unwinders. A frameless entry is a normal C leaf.
- **Go ABI (`abi.Go`, `ContextNative`) and `ContextGoManaged`**, the user's "frame rebuilt on panic":
  - The frame is open at every PC where the runtime can see the function as a caller, that is every `OpCallGo`, every Go-managed C call through the gateway, `morestack` and every write-barrier slow path. Everywhere else the pcsp delta is 0. That makes the frame "rebuilt" for every panic, traceback, scan or stack move that passes through a callee.
  - The function can also be observed at its own PCs, and two cases are already sound when frameless:
    - **async preemption** at an async-safe PC: allowed by the goregister protocol (return address in the link register), once the frame-enter exclusion of §4.3 is in;
    - **a fault converted to `sigpanic`**: Go's `preparePanic` pushes the link register on link-register targets, as it does for Go's own frameless leaves.
  - So no extra "rebuild on panic" code is needed: the regions put the frame wherever a panic can come from a callee, and the runtime already handles frameless frames.
  - Blockers to clear first:
    1. the `GoFrame` "open after return" rule (§4.2);
    2. the split check, which stays at the entry with the largest frame (§4.4);
    3. ppc64le's Go-managed fixed saves (`ppc64ManagedSaves`, plus checkpoint words), which become part of the open sequence;
    4. 386 Go-managed code, which keeps all four pushes (FORMS 359), so the whole push sequence is the open sequence;
    5. the arm64 Go layout's half-built frame inside `FrameEnter`, which must not be async-safe.
- **`Harden`:** eager frames, as today. The hardening layouts and the randomized entry assume one frame shape.

### 5.3 Cost bounds

- Opens never go in loops (point 2).
- The analysis is O(blocks + records) with 64-bit block sets. Above 64 blocks it uses a bitset per block or falls back to eager frames (Q5).
- Measure compile time on jitbench and on the worst case: a constant-dense loop kernel like the one in the 04521ab journal entry, plus a 64-block diamond.

## 6. API

The internal pieces need no new exported identifier: the frame table rows are already full states, and `goregister.Frame.SP` is already per PC. One exported signature must change. The six `backend/target/<arch>.GoFrame` functions infer the frame state at labels and cannot know it. Two options (Q1):

**A. A parameter (recommended).** Same change in arm64, amd64, i386, riscv64, loong64 and ppc64:

```go
// GoFrame describes a laid-out function to the Go runtime unwinder. code
// holds the final instructions with their PCs, codeBytes is the encoded
// size and frameBytes the size given to OpFrameEnter and OpFrameLeave.
// open reports whether the frame is open at the start of the instruction at
// pc when that instruction follows a return, a tail call or an
// unconditional jump in layout; nil means always open there, as for a frame
// built once at the entry.
func GoFrame(code []machine.LocatedInstruction, codeBytes, frameBytes int, open func(pc int) bool) (goregister.Frame, error)
```

**B. State in the stream.** `OpLabel` with a documented `Imm` bit, "frame closed here". No signature change, but it changes a machine operation's documented operands, and every target's FORMS.md and validation.

## 7. Stages

Each stage lands on its own, with the gates of the stages before it.

- **Stage 0 (in progress separately).** arm64 `ContextExternal`: `wrapColdCalls` counts a tail call as a frameless exit (`hasTailCall` guard, `baseline_tailcall.go` frameless tail epilogue). Gates:
  - the listing differential (review harness `TestZZDiff`, all six targets, both tiers): only arm64 optimized listings change;
  - `TestWrapColdCalls` and `TestWrapColdCallsGuards` with a tail case;
  - frame-table rows checked around the tail exit;
  - the nyancc SQLite speedtest1 measurement, and codec objects.
- **Stage 1: the label-state walk.**
  - Frame table walk and `GoFrame` take label states (§6, needs approval).
  - The allocation checker asserts the SP-relative rule.
  - No code changes yet: the listing differential must come out byte-identical, and the frame tables identical.
- **Stage 2: the one-open-point analysis for C** (`ContextExternal`, `ContextForeign`), every target, optimized tier first. It covers record-only frames and frames with slots, callee saves and areas. Gates:
  - the listing differential;
  - `FrameTable` checked against every listing on six targets, plus a native unwind test (`_Unwind_Backtrace` or gdb) through a lazily framed function on arm64 and amd64;
  - QEMU suites;
  - the alloc-check sweep;
  - jitbench compile cost;
  - nyancc SQLite speedtest1 on arm64 and amd64 (WSL host).
- **Stage 3: `TierBaseline`**, if stage 2's compile cost is flat (Q3).
- **Stage 4: Go ABI and `ContextGoManaged`** (§5.2), every target. Gates:
  - goregister tests: a Go callee that panics through the function, then recovers;
  - `runtime.Callers` through it;
  - deep recursion through `OpCallGo` to force `morestack` and stack copies;
  - async preemption stress at frameless safe PCs (`async_preempt_linux_test.go`, `GODEBUG=asyncpreemptoff=0`);
  - a fault converted to a panic at a frameless PC;
  - on Go 1.26 and 1.27, natively and under QEMU.
- **Stage 5 (optional): per-call regions** inside the framed region, for record-only frames, if stage 2 loses measurable time against today's rule on SQLite.

## 8. Open questions

- **Q1.** `GoFrame`: option A (a new `open func(pc int) bool` parameter on the six exported functions) or B (an `OpLabel` operand)?
- **Q2.** One open point (LLVM style) as the general rule, keeping today's per-call regions only where measured better? Or keep per-call regions as the model?
- **Q3.** Should `TierBaseline` get lazy frames, or only `TierOptimized` as today?
- **Q4.** Stage 4 order: Go-managed functions before or after the C stages reach every target? And should async-safe ranges be allowed at frameless PCs from the start, or only framed ones first?
- **Q5.** Above 64 blocks: per-block bitsets, or eager frames?
- **Q6.** Should the SSA pipeline (vector programs and refused programs) stay eager?
- **Q7.** Faults and checkpoints: keep eager frames, or design matching landing states later?
