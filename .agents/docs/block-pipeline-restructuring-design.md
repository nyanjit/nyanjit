# Optimized tier: per-block pipeline restructuring (design proposal, 2026-11-24)

Status: approved 2026-11-25 as recommended (S1-S5 in one round, S6 after;
D1 decided later that day: always on only if it costs nothing; it cost
6-18% of straight-line compiles, so it moved to the checker build and the
package's tests). S1-S3 and an in-place threading step (in place of S6)
landed 2026-11-25 (8ee93f4); S4 and S5 dropped. D2 approved and landed
2026-11-25 without a new API: the existing `ir.Analyze` serves (see the
JOURNAL entry of that day). See "As implemented" and "S6 as implemented" at the end. Scope: the optimized tier's control-flow
path (programs with labels, `lowerControlProgram`). Generated code stays
byte-identical at every stage; the IR, the Builder, the baseline tier and
every exported identifier are unchanged unless a decision below says
otherwise. This replaces the levers of
[optimized-compile-speed-plan.md](optimized-compile-speed-plan.md), whose
first measurements showed allocation-only changes do not move time.

## Measurements

Core 5 (Cortex-X925), one kernel per process, IR construction included,
µs (jitbench; Cranelift 0.137 `speed`):

| Kernel | Blocks | Optimized | Cranelift | Ratio |
|---|---|---|---|---|
| tiny | 1 | 5.12 | 6.81 | 0.75 |
| chain1000 | 1 | 1,993 | 3,161 | 0.63 |
| loop | 4 | 31.1 | 15.8 | 1.97 |
| pressure | 4 | 100 | 63.4 | 1.58 |
| collatz | 9 | 55.1 | 24.0 | 2.30 |
| fp | 6 | 65.0 | 34.3 | 1.89 |

Single-block programs never enter the block pipeline (the probe counted 0
`lowerPass` runs for tiny and chain), which is why they compile faster than
Cranelift. Every multi-block kernel ran `lowerPass` once, with no
allocation retries and no fast-flags trials (`LoweringStats`: Allocations
equal to Blocks). The gap is therefore the control-flow path itself, not
repeated work.

Cost model (synthetic chains of n blocks, each doing k add/xor steps on a
Var and branching to the exit; slope over n = 1..32):

| | Optimized | Baseline |
|---|---|---|
| per block, k = 0 (Get, compare, branch) | 5.4 µs | 0.56 µs |
| per block, k = 2 | 9.0 µs | 0.86 µs |
| per k step (about 3 IR ops) | 1.8 µs | 0.13 µs |
| smallest control program (n = 1, k = 0: the block and the exit) | 15.5 µs | 2.6 µs |

So the control path pays about 10 µs per function before any block (15.5
against 5.1 on the straight-line path), about 4 µs per block before its
instructions, and about 0.5 µs per IR op (the straight-line path's per-op
cost is similar, about 0.5 µs, and beats Cranelift's 0.8).

Where the 32-block, k = 0 compile goes (CPU profile, shares overlap):

| Part | Share |
|---|---|
| preparation: Var promotion 9%, threading 7%, resealing 7.5% | 20% |
| control setup outside the block pass (labels, homes, segments) | 9% |
| block pass (`lowerPass`) | 56% |
| of which: allocation (`allocateAndEmitMode`) | 14% (allocator reset 2.7%) |
| of which: edges (moves, transfer plans, `edgeCanUseHomes`) | 9.7% |
| of which: selection | 9.2% (verifier 3.3%) |
| of which: compaction, flag elision, relaxation, resolution | 7.9% |
| of which: stream appends | 4.2% |
| malloc / GC | 12% / 17% (433 allocations, 155 KB per compile) |

## What each block costs today

From the code (anchors at 1e8ed7a; the full map is in the session notes,
`.agents-workspace/tmp/ctspeed-20261124/`):

1. **Function-invariant setup redone per block.** `allocateAndEmitMode`
   rebuilds the register list (memo key rebuilt each call), merges the
   preserved registers, builds a `regalloc.Config` (`Registers().Derive`,
   `NewRegisterSet`, `savedOnFirstUse`), and `Residency.Reset` reindexes the
   registers (`regs.reindex`) for every block; each fragment emitter lease
   reruns `initARM64MachineEmitter` (closures, entry-save slices) and clears
   a workspace stream (`compile/compiler.go:589-729`,
   `emitter_control.go:457`, `backend/regalloc/allocator.go:154`).
2. **Instruction lists copied four to six times.** Allocator stream, then
   `bodyBuffer` (`[]locatedInsn`, `emitter.go:426`), then the `fragments`
   arena (`emitter_control.go:912`), then the function stream (`:1944`), then
   `ResolveBranches`' located list, then `packedInsn`. `machine.Instruction`
   is about 128 bytes with three pointer fields, so the first five copies pay
   write barriers while GC marks.
3. **Spill-slot and write scans repeated.** Four spill-slot scans per block
   (`compiler.go:3272`, `:3422`, `emitter_control.go:912`, `:927`); after
   resolution, implicit writes, FP clobbers, FP status and special writes are
   separate decode walks (`:2209`, `:2272-2274`), plus pool counting
   (`:2198`).
4. **Edge plans computed up to three times.** `edgeCanUseHomes` (with a map),
   the sizing pass (`:1025`) and emission (`:1198`) each run
   `planEdgeTransfer` for the same edge and inputs.
5. **Selection walks the block about seven times** (validation of operands
   the IR validator already checked, `paramRaw`, `useBits`, fused compares,
   reachability, scheduling) plus the verifier, which interprets both sides.
6. **Preparation rewrites the program twice and seals it twice.** Var
   promotion builds a new program; threading derives liveness again and
   builds another; `ir.SealOwned` validates it in full and recomputes facts.
7. **Per-compile scratch that is not pooled:** the segment arena
   (`program_control.go:318`) and a `seen` map per segment.

## Proposal

Stages, each byte-identical and timed alone; a stage that does not pay
(within control on every cell) is dropped, as the pooled threading lists
were (`optimized-compile-speed-plan.md`, "Measured so far").

**S1. A function-scoped lowering context.** Build once per function what
does not depend on the block: the allocator's register list and preserved
order, the `regalloc.Config` and its register index, the machine emitter's
target closures and entry-save layout, the entry layout. Per block, reset
only per-value state. `Residency.Reset` keeps its signature; it skips the
reindex when the configuration is the one it already holds (an internal
check in `regalloc`). Expected 5-7% (allocator reset 2.7%, emitter init
1.5%, part of the 14% allocation setup).

**S2. One copy per block.** The allocator emits each block straight into a
function-level fragment arena of pointer-free records with their measures,
which the function stream is built from once. Drop the `bodyBuffer` and
`fragments` copies, and compute the block's spill-slot maximum once while
emitting. Expected 4-8% (appends 4.2%, the copies' share of GC).

**S3. One transfer plan per edge.** Compute each direct edge's
`planEdgeTransfer` once, keep it for sizing and emission, and let
`edgeCanUseHomes` read it instead of rebuilding a map. Only identical
inputs are shared, so emitted code cannot change. Expected 3-5% (edges
9.7%).

**S4. One walk after resolution.** A single decode walk fills implicit
writes, FP clobbers, FP status, special writes, unsaved preserved writes and
pool counts. Compaction, elision and relaxation keep their own passes,
since they change the stream. Expected 1-2%.

**S5. Fewer selection walks.** Merge `paramRaw`, `useBits`, fused-compare
and reachability into one forward walk; skip operand checks the sealed IR
already guarantees. Expected 1-3%.

**S6. One preparation rewrite.** Var promotion already knows which of its
values cross blocks; let it emit their label parameters and edge arguments,
so threading runs only for the cross-block uses promotion did not create (in
most functions, none) and the program is rewritten and sealed once.
Expected 8-12% (promotion, threading and resealing are 20% together), but
this is the riskiest stage: promotion's output decides homes and therefore
code, and must stay identical.

**Decisions for the user:**
- **D1, the selection verifier.** It interprets both sides of every block
  in production (3.3% on the 32-block program, 7.6% with k = 8, nearly 0 on
  the jitbench kernels) and has caught real selection bugs in tests
  (JOURNAL 3617, 3992, 4073). Options: keep it always on; or run it in tagged
  and test builds and in the differential and fuzz suites only.
- **D2, seal once.** Sealing the threaded program without revalidation
  needs an exported `ir` entry point (signature to be presented); measured
  2.2-3.2% on the loop kernels. S6 makes most of it moot by sealing once.

## Expected result

Summing the ranges gives 22-37% on multi-block programs, before D1 and D2;
on the loop kernels that would be about 20-24 µs for loop (1.25-1.5 times
Cranelift) and similar ratios for the others. These are profile shares,
not measurements: the threading experiment showed that saved allocations do
not always become saved time, so each stage is measured and kept only if
it pays. Parity with Cranelift is not expected; it would need the
per-function overhead of preparation to go too, which S6 only reduces.

## Rules and gates

Per stage: listings of the corpus (gen 0:300, six targets, both tiers,
six configurations) identical; root, backend, tagged and poison suites;
the checker sweep; retention and poison tests for every new or changed
scratch buffer; compile time by the ABBA benchmark on CPU 19 for
`workload.All()` (both tiers) and the jitbench kernels on core 5; the
baseline tier must not slow down.

## Alternatives rejected

- **A whole-function allocator** (the Online port): +5-14% compile, stopped.
- **SSA in the IR or the front ends:** the baseline tier relies on Vars, and
  the user rejected it.
- **Allocation-only levers:** measured, no time saved on the kernels.
- **Changing public types** (`machine.Instruction` without pointers,
  `regalloc` interfaces): S2 gets the pointer-free copies inside `compile`
  instead.

## Risks

- S1: state that looks invariant but is not (a block-specific stack
  practice, harden, preserved withholding); the context is rebuilt whenever
  any of its inputs changes, and the listings decide.
- S2 touches fragment measures and the multi-fragment layout; S6 touches
  promotion. Both are kept for the end and can be dropped alone.
- Retained scratch grows by the function-level arenas; the retention tests
  bound it.

## Open questions

1. Approve S1-S5 as one round, measured stage by stage, with S6 as its own
   round after? (Recommended.)
2. D1: keep the selection verifier always on, or move it to tagged and test
   builds?
3. D2: drop it in favour of S6, or present the `ir` signature now?

## As implemented (2026-11-25)

Final tree `.agents-workspace/tmp/blockpipe-20261125/final`, patch
`candidate.patch` there; not landed. Byte-identical: listings (gen 0:300,
six targets, both tiers, six configurations) differ in 0 of 389,052 rows on
every tree measured. Gates pass (root, backend, tagged, poison, vets with
386). The tagged checker sweep (310,488 compiles) has the same outcomes as
base.

**S1, per-pass lookups and one template emitter.** A control pass begins
`tableMemo.pass` (`passMemo`, `compile/register_tables.go`), which answers
the register lists and the entry layout of blocks without parameters from
the pass's first lookup, without building their keys; outside a pass it is
inactive. Fragment emitters are copies of one emitter set up per pass
(`controlBuffers.template`, its save lists clipped so that an append in a
copy reallocates), not a fresh target initialisation each. Each block still
derives `Config.Registers` and `Config.Preserved` (about 0.7% of `loops`).

**S2, one copy fewer per block.** Fragment emitters build their located
bodies in place in the pass's fragment arena (`physicalEmitter.bodyArena`),
so a fragment is a view of its body; the body buffer and the arena copy are
gone, and so is one of the two spill-slot scans per block.

**S3, one plan per edge.** Sizing keeps each direct edge's
`planEdgeTransfer` result (`controlBuffers.edgePlans`, at 2*step+side) and
emission reuses it; jump-table edges still plan at emission. The register
lists the planner reads are converted once per pass, not on every call.

**Dropped:**
- Any change inside `allocateAndEmitMode` or `selectProgramBuffers`. Both
  are thousands of lines long, and Go compiled them worse after small
  edits: removing their frame-based defers made the 100-op straight-line
  chain +3.3% slower (a hot selection closure +40% flat time, a helper no
  longer inlined); a branch that took the register setup from a per-pass
  record made large straight-line programs +0.6% to +1.8% slower (vectors,
  scopes, many-vars, fp, sha256-simd, all outside control). The per-pass
  state therefore lives in the functions they call.
- S4: of the walks after resolution only the FP clobber report shows in
  the profile (1%); a merged walk could save well under 1%.
- S5: selection's pre-walks total about 2% and feed each other; merging
  them saves only loop overhead, and selection's code generation proved
  sensitive.

**Results.** Compile time, fresh process per sample, CPU 19, ABBA, 8 cycles
(`bench/`): optimized loops -4.2%, nested-loops -3.7%, deep-scope-loops
-4.9%, many-vars-loop -2.9%, outer-values -3.7%, small -1.8%, nest0 -2.5%,
clamp -1.3%, fp64loop -0.9%; scopes, many-vars, vectors, fp, chain,
pressure, deep-scopes, sha256-simd and tiny within control; the baseline
tier within control. Allocations equal base. jitbench on core 5, against
Cranelift: loop 1.96x to 1.91x, pressure 1.57x to 1.55x, collatz 2.29x to
2.20x, fp 1.88x to 1.84x (-1.8% to -4.0%); tiny +0.2%, chain100 +0.2%.

The design expected 12-20% from S1-S5; the round gave 1-5%. Profile shares
of setup and copies did not turn into saved time one for one, and the
biggest per-block costs are elsewhere. On the 32-block chain profile
(k = 2): preparation 18% (S6), write barriers 11% (`bulkBarrierPreWrite`:
pointer-bearing instruction copies and clears along the pipeline), the
selection verifier 5% (D1), `CompactBranches` 4%.

## S6 as implemented (2026-11-25)

**The premise did not hold.** S6 assumed that most cross-block values come
from promotion. Probes of the preparation path disagreed:
- **jitbench kernels** (loop, pressure, collatz, fp): promotion runs but
  promotes nothing. The production policy (`blockCapacity: 1`, no
  loop-carried Vars) rejects every Var that is live into a loop header.
  The values that threading carries come from the front end (the
  parameter `n` used inside the loop), in the Builder's sealed program,
  which compile must not change.
- **`workload.All()`**: where promotion fires (scopes, many-vars,
  deep-scopes), it leaves no cross-block uses. Where cross-block uses
  exist (outer-values), it promotes nothing.
- **The 32-block chain benchmark** is the one shape where promotion
  creates the cross-block values; it is where the 18% preparation share
  was measured.

So emitting the label parameters during promotion would save nothing on
the measured programs and carry the stage's risk: promotion's output decides
homes. It was not built.

**What was built instead: threading in place.** On the profiled kernels,
two thirds of threading's time was `makeslice` for a fresh copy of the
program. When the program is promotion's own output, nothing else refers to
it. Promotion clones every instruction and builds new steps, exits, Vars and
control, and its instruction slice keeps the source's capacity, which removed
Gets and Sets leave spare. `threadCrossBlockValues(p, owned)` then rewrites it
in place:
- instructions move up from the last block back, so none is overwritten
  before it is read;
- exits, Vars and steps are replaced one by one after each is read;
- labels, label scopes and parameter counts are reused;
- clones are skipped.

A block's inserted instructions may name values defined later in the
layout (an unreachable block's zeros for its successor's parameters), so in
place their types are read before any instruction moves. Without spare
capacity, or for any other program, the output goes to new storage as
before. `threadedSource` passes `owned` only on the promoted path.

**Tests:**
- `checkThreadOwned` (in `checkPromotion`): threading an owned copy, in
  place and into new storage, equals the copying rewrite.
- `TestThreadOwnedLaterDefinition`: a dead block whose successor takes a
  vector defined later.
- Planted faults caught:
  - reading the types during the walk: the new test;
  - walking a block forward: six promotion tests.

**Results:**
- **Listings:** 0 of 389,052 rows differ.
- **Gates:** all pass.
- **Checker sweep:** 310,488 compiles, outcomes identical to base.
- **Allocations:** equal to S1-S3.
- **Compile time against S1-S3:**
  - optimized 32-block chain -1.4..-2.2%, 8-block chain -0.8..-3.0% (core 5,
    ABBA, 3 rounds);
  - single-block cells and the baseline tier within ±1.2%;
  - jitbench kernels within ±0.7% (core 19, ABBA, neighbours idle). A core
    5 run during the gates read pressure +3.7%, with base itself 4-8%
    slower; that was load from cores 6-9.

**What remains in preparation** (32-block chain, k = 2, after the change):
- threading 5%;
- resealing the threaded program 3.3% (D2);
- promotion 6.7%.

On the loop kernels, a promotion pass that promotes nothing costs 3-4%.
The Builder's own seal costs 5.7%: it validates the program before compile
threads and validates it again.
