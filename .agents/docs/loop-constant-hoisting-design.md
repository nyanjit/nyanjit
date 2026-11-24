# Loop-invariant constants in registers: design (revision 2, 2026-11-20)

Status: approved by the user on 2026-11-20 "as recommended" (the three
questions at the end: calls allowed off the hot path, zero-trip cost
accepted with rotation deferred, arm64 only). Landed 2026-11-24; results,
the gate as implemented and the review history are in JOURNAL 2026-11-24
"arm64: loop-invariant float constants in constant homes". Revision 1 (move the constant
to the preheader before cross-block threading) was approved and implemented
in two rounds; the second round failed its runtime gate and the user asked
for a different mechanism. This revision replaces revision 1's proposal.

## Problem

The optimized tier rebuilds a constant at every use, inside loops too. Each
`b.Float64(c)` call emits an `OpConst` in the current block; selection keeps
it virtual (`compile/compiler.go:1192`, "Constants are rematerializable"),
and the per-block `regalloc.Residency` rematerializes it at its first use in
the block and drops it after the last one (`Value.Constant`: never spilled).
A loop body therefore pays for every constant on every iteration, whatever
the form (`MOVI`, `FMOV #imm`, pool load). Two arm64 rounds on cheaper forms
(JOURNAL 2026-11-19, 2026-11-20) found the pool load already the best; the
remaining cost is the rebuild itself.

Evidence (`.agents-workspace/tmp/hoist-probe/`, CPU 19): the `fp64loop`
kernel (`x = (x + c0) * c1 + c2`) with its constants hand-hoisted before the
loop runs in 30.5 µs instead of 43.0 µs, and the loop body goes from 10 to 6
instructions. wao f1053's hot loop (0x6328-0x644c) builds 0.5, 0.0 and
255.0 twice each per iteration while using S0-S4 of 19 allocatable FP
registers.

## What revision 1 showed

Revision 1 moved the `OpConst` into the preheader so that cross-block
threading carried it as a label parameter in one label home. Round 2
(`.agents-workspace/tmp/loop-const-20261120/report.txt`, "Follow-ups 1";
`rejected.patch`) is the measured end state:

| Measurement | Result |
|---|---|
| fp64/fp32/wide/nested loops | -29% (body 10 -> 6) |
| clamp | -5% |
| Compile time when the pass fires | +44% to +75%, 2.4-3.3x allocations |
| Zero-trip inner loop in an outer loop (nest0) | +70.7% |
| Short-trip leaf calls (1-3 iterations, frameless) | +1.7% to +12% |
| wao f1053 | unchanged: every loop has a call |

The causes, from the code (research notes in this session; anchors at
7cf79e1):

- **Compile cost is the mechanism itself.** Under the default policy FP and
  loop-carried Vars stay in Var homes, not label parameters
  (`var_promotion.go:85-104`), so `fp64loop` has no cross-block value and
  never runs threading. Hoisting turned on threading, `SealOwned` of the
  transformed program and a second home planning just for the constants
  (round 2 profile: threading 3.74 µs and SealOwned 1.75 µs where base has
  none).
- **The call gate excludes every wao loop.** wao polls on every back edge
  through a conditional yield block that calls the exit stub
  (`wao/lower/function.go:783-808`, `exitCall` `OpCallC`). A loop with any
  call was skipped, so f1053 could not benefit.
- **Zero-trip cost** comes from top-tested loops: the preheader constants
  run even when the header exits at once. wao's loops are already bottom
  tested (the loop head is a join block where the body starts), so this
  cost is specific to Builder-style `head: test; br exit; body; jmp head`
  loops.
- **Short-trip slowdown** has no established cause. The leaf got frameless
  and shorter, and its loop moved from offset 0x8 to 0x14; each call takes
  about 1.2 ns, far less than the FP dependency chain, so consecutive calls
  overlap and the kernel is likely bound by fetch and taken branches.
  Unmeasured.

## Proposal: constant homes

A loop-invariant FP constant gets a **constant home**: an FP register that
the per-block allocator treats like a register Var home in the loop's
blocks. It is written on the edges that enter the loop, read in place by
every use in the loop, and never moved, spilled or carried as a value.
There is no IR rewrite, no threading, no new label parameter and no second
seal.

The plumbing is the Var-home path. FP Var homes are registers blocked per
block (`homeReserved`, `compiler.go:615-620`, fed into `regionBlocked` /
`alloc.Block`, `694-723`); a blocked register is never chosen or evicted
(`regalloc/allocator.go:446`); a `HomeGet` claims the home register as its
result without a move (`compiler.go:1264-1266`); a constant written into a
home uses `emitTypedHomeConstant` (`variable_codegen.go:117-125`). Every FP
expansion temporary is outside the allocatable pool (arm64 V16-V18, V31),
so none can hit a home.

### Steps

1. **Analysis** (lowering of the optimized tier, arm64, not hardened,
   Online allocation off), cheapest test first:
   - one pass over the instructions asks whether any FP operand reads a
     constant; a program where none does stops here, without a graph or
     loop metadata;
   - then no jump table: the promotion CFG models jump and branch edges
     only, and table edges go through `emitJumpTable`, which writes no
     homes, so a function whose switch survives desugaring gets no homes
     at all;
   - then a cycle test on the program's blocks: the blocks without a call
     must form a cycle, because every admitted loop iterates through one
     (step 6). It uses bit sets on the stack, so a program with more than
     64 blocks or 256 labels passes on to the graph. It stops loops whose
     every iteration calls without a graph. `facts.HasLoop()` is not used:
     the loop metadata it forces cost about 3% of compile time on a loop
     that calls;
   - then one CFG of the program being lowered, built with the shared
     finder (`findLoops`, `var_promotion.go:390`). It is not reused from
     Var promotion: promotion sees the program before threading and
     legalization, and reusing its graph needed a topology check with a
     second build when it failed;
   - per innermost loop: an opcode scan for constants and calls, then the
     call gate (step 6); only an admitted loop reaches the use
     classification below.

   The classification finds `OpConst` without a `Symbol` whose every use is
   an FP operand (the same classification as `assignFloatResidency`), and
   groups them by (Bits, Imm). It reads instructions in place, with no
   per-instruction copies.
2. **Registers:** pick k FP registers from the pool that no Var home in the
   loop's regions reserves, and record a compiler-private per-block mask
   for the loop's blocks (not in `machine.HomePlan`, which is exported and
   gives every home a frame slot).
3. **Reservation:** OR the mask into `homeReserved` for those blocks, not
   only into `regionBlocked`, so every reader honours it: choice and
   eviction, the result-into-dying-input reuse (`compiler.go:3152`, which
   would otherwise let the last use's FAdd overwrite the home), the
   preference hints (`3130`) and the other readers (`912`, `1660`, `1678`).
   Label homes of labels in the loop skip the reserved registers
   (`assignLabelHomes`, `program_control.go:207-216`).
4. **Uses:** an in-loop `OpConst` with a constant home claims its register
   and emits nothing, as `HomeGet` does. Equal constants in one block share
   it.
5. **Writes:** on every edge from outside the loop into it, after that
   edge's moves, write each home with `emitTypedHomeConstant`. Loops with
   several outside predecessors need no preheader: each entry edge writes
   the homes.
6. **Calls in the loop:** FP registers are caller-saved for values on
   arm64. After a call in a loop block, rewrite the homes (rematerialize,
   no spill), like `afterHomeCall` (`compiler.go:1142`) but without a
   store. Gate: hoist only when some iteration can run without a call,
   that is, some latch is reachable from the header through no call or
   syscall block, so the rebuild lands on cold paths such as wao's yield
   block. A loop with a call on every iteration is left as today. (The
   first round's wording, "no call block dominates a latch", excluded
   every wao loop: the yield block is itself a latch and dominates itself.)
7. **Budget:** k <= pool - (Var homes and FP label homes live in the loop)
   - 4, where 4 is the most FP registers one instruction pins (FMA: three
   inputs and a result). This guarantees the allocator can never run out
   because of the reservation, so an out-of-registers error stays a hard
   error with no fallback. For code quality also subtract the loop's FP
   max-live (computed per loop, not the per-scope
   `scopeFloatTemporaryDemandInto` heuristic) and a reserve of 2; when
   over budget, keep the most-used constants.
8. **Checker** (tagged builds): the home holds the constant's token at
   every loop block entry; the entry edges and the after-call rebuilds
   write it; nothing in the loop writes the register otherwise. One edge
   checker covers an edge's argument moves and home writes together, so a
   home write that clobbers a move's source is caught whatever the order.

### Expected code

`fp64loop` gets the same six-instruction loop as revision 1, with the three
constants written on the entry edge. f1053's hot loop should lose its six
rebuilds per iteration if its only calls are the yield block's (to be
checked first; see Verification).

### Expected compile cost

A loop finder already used by promotion, one scan of loop blocks and
per-block masks. Round 2's hoist planning, which did similar analysis, took
1.56 µs on `fp64loop` (about 6% of its compile); the target is a few percent
where it fires and no measurable cost elsewhere.

## Scope of the first round (recommended)

- arm64, optimized, not hardened, Online allocation off; FP-consumed
  constants only; innermost loops; calls allowed only off the hot path.
- **Zero-trip cost accepted** for top-tested loops in this round: the
  writes stay on the entry edge. Loop rotation is a separate later round
  (below), measured on its own, since it changes every top-tested loop and
  may help more than constants.
- The short-trip kernels and nest0 are timed again; the keep rule stays
  "no runtime kernel slower beyond its identical-code control", with nest0
  reported separately.

## Alternatives rejected or deferred

- **Threading the constant as a label parameter (revision 1):** measured;
  +44-75% compile time where it fires, and it gives nothing a home does not.
- **Allocator-side reservation inside `regalloc`:** needs loop structure in
  a public package. Constant homes use the existing `Config.Blocked` /
  `Block` contract from compile instead.
- **A synthetic Var per constant:** Var homes are planned per lexical scope
  region (`scoped_variables.go:409`); in a function without scopes the
  register would be reserved everywhere, and every Var home takes a frame
  slot.
- **Loop rotation now** (IR-level `G: test; br exit; consts; B: body; test;
  br B`): fixes the zero-trip cost and removes one taken branch per
  iteration, but compile has no block duplication today, segments must stay
  contiguous (`ir/program.go:544-546`), so a guard needs a renumbering
  rewrite and a re-seal (about 1.7 µs on `fp64loop`) unless folded into
  promotion's rewrite. The latch must be emitted as `cbnz B` falling
  through to the exit (`emitter_control.go:1911-1916`). Deferred to its own
  round.
- **A machine-level guard** (test the header predicate in the entry edge
  code before the writes): no IR change, but it duplicates predicate
  evaluation in edge code and keeps the taken branch; considered only if
  the zero-trip cost matters before rotation.
- **An `opt` pass, Builder interning, cheaper forms:** as in revision 1.

## Risks

- **A path that writes a reserved register:** every allocator reader of the
  home mask must see it (step 3), including the direct-export and fast-flag
  retries in `emitter_control.go:700-780`; label homes and edge code must
  avoid it. The checker extension (step 8) is the guard.
- **Pressure:** k registers leave the loop's pool; the budget bounds it, and
  a wrong budget shows up as spills in the loop, so the over-budget kernel
  stays in the timing set.
- **Call rebuilds:** a call block on the hot path is gated out; a wrong
  dominance test would rebuild per iteration (slower, still correct).
- **Short-trip kernels:** unexplained in revision 1; if they stay slower,
  the round reports their listings and a layout control (the base loop
  padded to the candidate's offset) before any decision.

## Verification and measurement

- **First, f1053:** list its innermost loops and whether each call block is
  on the hot path; report how many loops the gate admits before building
  anything else.
- **Timing:** the round-2 kernel set (fp64loop, fp32loop, wide loops,
  clamp, pressure, call loop, nested, short1-3 and zero with and without
  stack, wshort/wzero, nest0-2, gshort1, workload fp), plus a loop with a
  conditional call block. Fresh process per sample, ABBA, identical-code
  controls, quiet neighbours. Then compile time and allocations for every
  `workload.All()` cell, both tiers, and for the kernels where the pass
  fires.
- **Listings:** only arm64 optimized non-hardened rows with FP constants in
  loops change; f1053 before and after.
- **Semantics:** native arm64 against `irinterp` (the verifier generator from
  round 1 in `verify/a/harness` covers loop shapes), allocation checker,
  `scenariofuzz`, the tagged sweep, the wao corpus.
- **Faults:** a reserved register chosen by the allocator, used by the
  dying-input reuse, or given to a label home; a missing write on one entry
  edge; a missing rebuild after a call; a call on the hot path admitted; the
  budget ignored; enabled in hardened code or on amd64.

## Side finding: reused code addresses run some loops 7-10x slower

While timing the probe in one process, the unhoisted loop ran at 287-308 µs
instead of 43 µs whenever its code was placed at an address freed by an
earlier `Code.Close` that had held different code; with every `Code` kept
open all runs were 43 µs. `flushICache` (`backend/execution/
memory_linux_arm64.go`) looks complete. Filed in TODO; benchmarks use a
fresh process per sample.

## Questions decided on 2026-11-20

All three were answered as recommended.


1. Allow loops whose calls are only on non-hot paths, rebuilding the homes
   after the call (recommended: needed for wao), or keep the no-call gate?
2. Accept the zero-trip cost of top-tested loops in this round and do loop
   rotation as its own round later (recommended), or include a guard now?
3. Keep the first round to arm64 (recommended)?
