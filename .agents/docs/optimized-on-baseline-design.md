# The optimized tier on the baseline engine

Status: approved 2026-11-25 as recommended (D1-D7 as in section 7); stages 0
and 1 in progress. Direction A, chosen by the user: rebuild
`compile.TierOptimized` on the baseline engine (compact records, liveness
once, one forward allocate-and-encode pass, no SSA) and add only the
optimizations that pay for themselves in run time. Direction B (restructuring
the SSA pipeline) was not chosen. SSA in the baseline is rejected; the Builder
front end keeps its ergonomics.

Evidence for this document: the listings and run times in
`.agents-workspace/tmp/par-20261125/` (JOURNAL 2026-11-25 "Target set" and
"Where the optimized tier's run-time advantage comes from"), and one
prototype measured for this document in
`.agents-workspace/tmp/fable-design-20261125/` (section 3, stage 1). Every
number below is measured unless marked as an estimate.

## 1. Goal and budget

The rebuilt optimized tier compiles each jitbench kernel at or below
Cranelift 0.137 `speed` (ratio 1.0, the user's target) and its code runs no
slower than today's optimized tier. Compile includes IR construction, one
process per kernel, Cortex-X925 core 5, `GOMAXPROCS=1`.

| kernel | baseline today | optimized today | Cranelift `speed` (ceiling) | headroom over baseline | proposed budget (0.5x ceiling) |
|---|---|---|---|---|---|
| loop | 3.9 us | 28.6 us | 15.8 us | 4.0x | 7.9 us |
| pressure | 11.0 us | 91.7 us | 63.5 us | 5.8x | 31.7 us |
| collatz | 6.4 us | 50.4 us | 24.1 us | 3.8x | 12.0 us |
| fp | 9.1 us | 59.2 us | 34.3 us | 3.8x | 17.1 us |

The headroom is roughly 4x today's baseline compile time. The proposed
working budget is half the ceiling, so that the per-kernel ratio stays below
1.0 with margin for host and toolchain variance (the README's own Cranelift
figures move between runs). Run-time targets per kernel: today's optimized
run time (loop 2.57 ms, pressure 1.29, collatz 8.99, fp 1.38) and the fbench
run kernels in section 2.3.

## 2. Insights from the engine (verified against the code)

### 2.1 How the baseline chooses Var homes and banks

- A Var part gets a weight per access, scaled by loop depth
  (`compile/baseline_alloc.go:277-316`, `pinVars`: `w = 1 << 3*min(depth, 5)`).
  Parts with weight >= 8 are sorted and pinned to registers: with calls, the
  callee-saved registers minus a reserve of 3; without calls, caller-saved
  registers first then callee-saved (`pinOrder`, `:360-382`), leaving
  `pinFree = 5` registers per bank. Go-call functions pin nothing (`:281`).
- The bank of a pinned part is a vote: each `OpSet` votes +1 when its source
  record has `rfDefFP`, otherwise -1 (`:308-314`); `fpVotes[p] > 0` chooses
  the FP bank (`:335`, and `defFP` for pseudo values at `:1113-1120`).
- Unpinned parts live in a home slot assigned lazily (`varHomeOf`, `:1032`),
  are cached in a register within a block (`varCur`, `varDirty`), and travel
  along edges as `ePart` entries of the successor's entry state
  (`fixState`, `:946-1018`; `edge`, `baseline_lower.go:546-610`). A block's
  entry state is fixed by its first arriving edge in layout order; a loop
  header is therefore fixed by its forward entry, and the latch reconciles
  with parallel moves (`resolveMoves`, `baseline_alloc.go:1465`).
- Within a block, `resolveVars` turns every `OpGet` into a copy of the
  reaching content (`:490-594`); copies take over the source's register when
  it dies (`copyValue`, `baseline_lower.go:156-190`).

### 2.2 Why FP Vars end in GP homes

`fp64loop` declares `x := b.Var(b.Float64(1))` and sets it once per
iteration from an `FAdd`. The declaration's `OpSet` sources an `OpConst`,
which carries no `rfDefFP` (`baseline_engine.go:515-521` sets it only for
`shape.defFP`), so it votes -1; the loop's `OpSet` votes +1; the total is 0
and `fpVotes[p] > 0` fails. The part is pinned to a GP register (X14 in
`fb-fp64loop-1.s`) and every iteration pays `fmov D0, X14 ... fmov X14, D0`.
The same happens to `acc` and `x` in `clamp` (X12, X15) and to `x` in
`nest1`. The Gets are never consulted: a part read only by FP operations
still votes GP when it is initialized from a constant or from a load.

### 2.3 What the engine already knows

- Reverse postorder, predecessors, reachability (`baseline_analysis.go:81-134`);
  dominators on demand (`:252-323`).
- Loop depth per block from back edges in layout order (`:491-510`), and
  `entryLoops` (`:145`). There is no loop tree (no header/latch pairing,
  no preheader notion), but a back edge `s <= b` identifies header `s` and
  latch `b`.
- Liveness of the values used outside their defining block, as bit sets per
  block (`:446-490`); everything else is block-local.
- Per block, a backward pass gives every operand its next use and records
  the bank of a value's first use (`vfFPUse`; `nextUses`, `baseline_alloc.go:624-745`).
  At the time a record is lowered, `a.vs[i].next` says where its first use
  is, including `blk.end` for "the terminator" and `farUse` for "another
  block".
- Flag fusion already exists for the last compare of a block:
  `OpCompare` -> branch or `OpSelect` through `baselineCompareFlags`
  (`baseline_compare.go:33-81`, arm64 `baseline_arm64target.go:890-920`) and
  `OpFCompare` -> branch through `baselineFloatBrancher`
  (`baseline_lower.go:686-704`, arm64 `:869-885`). Both require that the
  compare be the last one in the block and that the records since then keep
  the flags.

### 2.4 Fixing each observed weakness inside the forward pass

1. FP Vars in GP homes. Change the vote: a constant initial value is
   neutral, and each `OpGet` votes by the bank its consumer reads
   (`r.fpu` bit of the consumer, set by `baselineShapes` and adjusted by
   `e.m.banks`). `pinVars` already walks every record, so this is a few
   lines and no new pass. Measured as a prototype (section 3, stage 1): the
   loop bodies of `fp64loop` and `nest1` lose both `fmov`s of the
   loop-carried chain, and `clamp`'s accumulator becomes `fadd S29, S29, S30`
   with no bank crossing; `clamp`'s loaded `x` still crosses banks through
   `fmov` because `Load32` defines a GP value (stage 1b). Gating: the 386
   wide model rejects the Get votes (section 3, stage
   1, "386"), and ppc64le's binary32-in-double FPRs and riscv64's NaN-boxing
   need their own check before the rule is enabled there.
2. FP literals reloaded per use. Two causes. (a) Constants are never carried
   across blocks: `fixState` skips `OpConst` (`baseline_alloc.go:980`),
   `enterBlock` excludes them from homes (`:776`), and `load` rematerializes
   (`:1309`), so every block reloads each constant it uses. (b) Each
   `b.Float64(0.5)` call is a distinct `OpConst` record, so the same value
   appears as different IDs and is loaded twice in one block (`fp-base.s`
   loads 0x3fe0... at 0x48 and 0x80). Fix: pinned constants, by analogy with
   pinned Var parts: `pinVars` counts constant uses weighted by loop depth
   under a key (bits, imm, symbol), and the heaviest keys that are used at
   depth >= 1 get a register from the same pin pool (`pinOrder` already
   reserves `pinFree` registers per bank). The register is written once in
   the entry block after the prologue, so the `nest0` pathology of the
   optimized tier (homes rewritten per outer iteration when the inner loop
   runs 0 trips, 9.6 vs 4.3 us) cannot occur, and a pinned constant key
   serves every `OpConst` record with that key (`load` consults the pin table
   before `constant`). With calls, pinned constants take callee-saved
   registers and compete with Vars; the order is by weight. Cost: the counts
   ride on the existing `pinVars` loop plus a small table; estimate well
   under 0.5 us for the kernels, to be measured.
3. FP compare materialized. (a) The fused branch still emits the `cset`
   because arm64's `FloatCompare` writes `fcmp` and `cset` as one `pkOp`
   record (`fp-base.s` 0x84-0x8c). When `fusedFloatBranch` succeeds, the
   record at `a.main[a.fcmpAt-1]` is still in the buffer; rewrite it in
   place to a flags-only form (an `imm` bit the encoder honours, `sz` 4).
   (b) An `And`/`Or` of two FP compares fuses neither, because only the last
   compare's flags are live at the branch (`fb-clamp-1.s`). Fix: deferred
   compares. In the backward pass, when a compare record's first use is the
   terminator (`vs[i].next == blk.end` when the pass reaches `i`, so it has
   no other use) and the predicate leaf tests it against zero with Eq/Ne,
   mark the record deferred and link its operands with uses at `blk.end`
   instead of `i`, so they stay in registers. `lowerRecord` skips a
   deferred record; `branchCompare` emits the compare at the leaf and
   branches on its flags. This serves integer compares too and removes the
   "last compare in the block" restriction. `Harden` keeps today's
   unfused shapes (`baseline_harden.go:34-35`).
4. Missing integer peepholes. `and` + `cmp #0` -> `ands` is the deferral of
   item 3 applied to an `OpAnd` whose only use is a zero test: the arm64
   lowering emits `Binary` (flag-setting) instead of `BinaryNoFlags`
   (`baseline_arm64target.go:170-178`) and notes the flags as `noteCompare`
   does. Multiply by 2^k +- 1: `foldable` for `OpMul` on arm64 and
   `Scaled`/`Binary` with a shifted operand in `arm64EncodeOp`
   (`:620-627`); amd64 has LEA forms already (`baseline_amd64target.go:454-530`).

The deferral mechanism of item 3 is the baseline's substitute for the
optimized tier's selection folds in general: a single-use producer whose
consumer can absorb it (compare -> branch, `Add(base, const)` -> load or
store displacement, shift -> shifted operand) is skipped at its position and
emitted inside the consumer. It needs only the next-use information the
backward pass already computes.

### 2.5 Optimized-tier features: port, drop, or already present

| feature (optimized tier) | in the baseline engine | disposition |
|---|---|---|
| Var promotion (`var_promotion.go`) | Vars are native: pinned registers, cached parts, homes | drop; `loop` and `pressure` already produce identical code |
| threading of cross-block values (`cross_block.go`) | liveness bit sets + homes + entry states | drop |
| per-block allocator (`allocation_online*.go`) | forward allocator with next-use eviction | drop |
| narrow and address folds (`select.go`) | arm64 loads take a register address only (`baseline_arm64target.go:740-752`) | port as deferral (stage 4); wao's memory loop depends on it |
| FP data registers in loads and stores | `Load32` defines a GP value; FP uses `fmov` (`fb-clamp-1.s`) | port: choose the load's bank from `vfFPUse` at `def` time (stage 1b) |
| amd64 LEA fusion, dead-flag elision (`flag_predicate.go`) | arm64 uses `BinaryNoFlags`; amd64 baseline has LEA forms | drop the elider; keep LEA selection local to amd64 lowering |
| constant homes (`loop_constant_homes.go`) | none | port as pinned constants (stage 2) |
| arm64 peepholes (ubfx removal, branch over jump) | `jumpIf` inverts (`baseline_lower.go:671-681`); narrowing only for w < 32 | check on the wao corpus; port leftovers |
| loop alignment | `pkAlign`, `baselineReserveLoopPaddingScratch` (`baseline_emit.go:233-237`) | present |
| hardening | `baseline_harden.go` | present |
| Go-managed calls and frames | `baseline_managed.go` | present |
| allocation checker (`nyanjit_alloc_check`) | `allocationBaselineCheck`, `checkBaselineAllocationFrame` (`allocation_check_frame.go:107`) | present; extend to the new record kinds |
| selection verifier (`select_verify.go`) | none | drop; the differential and scenario suites are the oracle |
| sibling Var slot sharing (`variable_slots.go`) | one home slot per part for the function | gap; matters for `LimitSpillWords` on large wao functions |
| values live across calls in callee-saved registers | `def(..., preferSaved)` when `liveAcrossCall` (`baseline_alloc.go:1395-1419`) | present |
| native SIMD (`vector_*.go`, about 3,400 lines with the legalizer) | scalarized (`baseline_vectors.go`) | decision D2 |
| `Unit.RegisterScopes` (ppc64le CTR loop report) | `ErrUnsupported` (`unit.go:299-301`) | decision D3 |
| `PreferCompactLoops` (ppc64le `mtctr`/`bdnz`, arm64 CBNZ, loong64 BNEZ, amd64 LOOP) | `ctrLoops`, `compactZeroBranch` (2026-11-28) | ported, except amd64 LOOP (TODO) |

### 2.6 Capability gaps and limits of the baseline today

Callers fall back from the baseline to the optimized tier on a
`*compile.LimitError` (README "Tier"). After the rebuild there is no second
tier to fall back to, so each limit must be at least as generous as the
optimized tier's or documented:

- spill words: `maxSpillSlots` (4096) minus the platform frame words and Go
  homes (`baseline_arm64target.go:143-147`), one slot per Var part for the
  whole function (no sibling sharing; pinned registers are shared since
  2026-11-28);
- branch range: arm64 conditional branches relax to long forms
  (`baseline_emit.go:275-300`), unconditional jumps are limited at 2^27
  bytes (`:312-325`), ppc64le at 2^23 instructions (`baseline_ppc64target.go:946`);
  arm64 literal and table loads take long forms past 1 MB (`:829-833`);
- float arguments: at most 8 (`baseline_floats.go:59-64`);
- parameters beyond the register set: `ErrUnsupported` (`baseline_lower.go:80`);
- Go-managed functions with stack areas may not call (`baseline_stack.go:64`);
- `ErrUnsupported` for an operation a target does not expand
  (`baseline_arm64target.go:811` and the other targets);
- vectors and masks scalarized; raw vector label parameters rejected
  (`baseline_vectors.go:272,430`);
- `Unit.RegisterScopes` unsupported; `ListingSymbolic` is `Listing`
  (`unit.go:265-267`).

## 3. Staged plan

Each stage is one review round (`nyanjit-review-rounds`): implement in a
scratch copy, measure, gate, land. Stages 1-4 are also correct for the
baseline tier as it stands; whether they ship there is decision D7.

### Stage 0: baselines and gates (no code change)

- Listings of every jitbench kernel at both tiers (`TestZZListings`,
  `ZZDIR`) and of the fbench kernels (`fbench -mode listing`), kept as the
  reference corpus for byte-identity checks.
- wao across tiers: compile time and run time of `bench.wasm`
  (calls/memory/vector/SQLite) at `TierBaseline` and `TierOptimized`, with
  per-function listings of f412, f77 and f1053. This is the missing
  measurement; it sets the parity gate for decision D4.
- Instruction counts with `perf stat -e instructions` on the fbench run
  binaries (`perf_event_paranoid` is 2 on this host: per-process counting of
  our own processes works; system-wide does not).

### Stage 1: Var banks by use (prototype measured)

Change: `pinVars` votes as in section 2.4 item 1. Prototype in
`.agents-workspace/tmp/fable-design-20261125/tree/compile/baseline_alloc.go`
(binaries `bin/fbench-head`, `bin/fbench-votes`; raw numbers in `out/`).

Run time per call at `TierBaseline`, core 5, ABBA, 3 rounds, 300 ms budget:

| kernel | HEAD | prototype | optimized today |
|---|---|---|---|
| fp64loop | 56.9 us | 29.55 us | 30.6 us |
| nest1 | 56.9 us | 29.6 us | 30.7 us |
| clamp | 38.0 us | 14.1 us | 9.6 us |
| nest0 | 4.29 us | 4.29 us | 9.6 us |

Compile time at `TierBaseline`: fp64loop 3.58 -> 3.37 us (-5.7%, fewer move
records), clamp 5.06 -> 5.15 us (+1.8%). Allocations unchanged (18 and 22
per compile); bytes per compile fell 3% and 1%.

386: the first prototype pinned a binary32 Var to an XMM register on the
wide model and `TestBaseline386Listings` failed with "an operation does not
encode" (ErrBackendLimit); gating the Get votes off `e.m.wide` passed the
`Baseline|Scenario|Differential|CrossBlock|Parity|Float|Var` subset of
package compile's tests (9.4 s on CPUs 10-13). The landed version decides
the bank from the target's representation of the Var's width, not from
`wide` alone (ppc64le binary32, riscv64 NaN-boxing: section 5).

Stage 1b: loads and stores in the FP bank. A load whose first use reads the
FP bank (`a.vs[i].fl & vfFPUse` at `def`) is defined in an FP register with
an FP load form (arm64 `ldr S/D`); a store whose value is in an FP register
stores it from there. Expected: `clamp`'s remaining `fmov`s go (14.1 toward
the optimized 9.6 us); estimate, to be measured. Compile cost: one flag
test per load.

As implemented (2026-11-25, not landed): the votes run on arm64, amd64 and
loong64 only when the function has FP operations; 1b is arm64 only
(`baselineModel.fpMemory`). Measured: fp64loop and nest1 -48%, clamp -74%
(9.9 µs), pressureloop -12.6% at the baseline tier; FP programs compile
2-4% fewer instructions, others within ±0.3%. Stage 0 on wao (JOURNAL
2026-11-25 "Stage 0") showed the baseline 26-44% slower than the optimized
tier on calls, memory and SQLite, mostly from spills in large functions,
which stages 1-4 do not address.

Allocation-quality stage (2026-11-25, inserted before stage 2): a wao
profile (JOURNAL 2026-11-25 "Allocation-quality stage") showed the stage 0
"spills" were mostly cold trap-path stubs. Var-part liveness (edges skip
parts no path from the target reads) cut wao's baseline text 21% and its
run time 1.5-3.2%; pinning function-wide values was measured and
rejected. Address folds (stage 4) are the largest remaining hot-path gap.

### Stage 2: pinned constants

Section 2.4 item 2. Gate: `fp` run time within 2% of the optimized tier's
1.38 ms (today 1.75); `fp64loop`, `nest1`, `pressureloop` not slower than
optimized; `nest0` unchanged; compile cost measured on `fp` and `pressure`
and under the stage's budget share (estimate: below 0.5 us). Targets: on
amd64 a literal is a memory operand (`addsd xmm, [rip+disp]`), so pinning
may not pay; measure before enabling it there.

Pinned constants, as implemented (2026-11-26, arm64): `pinVars` counts FP
reads of constants inside loops by (value, bits), at most 32 keys, and
orders them with the Var parts by weight; the entry block loads the pinned
ones ahead of its label, and `use` returns the register. Keys skip FP
parameter registers; with calls they take callee-saved ones. jitbench `fp`
1.744 -> 1.375 ms (optimized 1.377), wao memory -3.6% (instructions
-7.4%), sqlite +0.7% from placement; compile flat where nothing pins,
pressureloop +7.7% with 24 pinned constants. Not yet: amd64 and loong64,
depth-0 uses, GP constants.

### Stage 3: deferred compares and flags-only FP compare

Section 2.4 item 3 (a) and (b). Gates: `fp-base.s` loses the dead `cset`;
`clamp` loses the `cset; cmp #0; b.ne` chains; `collatz` unchanged until
stage 4; the predicate fuzz (`compile/predicate_fuzz_test.go`) and the
scenario suites pass; `Harden` listings byte-identical.

Deferred compares, as implemented (2026-11-26, arm64): `nextUses` marks an
`OpFCompare` that one Eq/Ne leaf of its block's branch tests, that no edge
passes and no later block reads (`deferCompares`), and gives its operands
uses at the terminator; the mark stays only where the leaf is the sole use.
`terminate` loads the operands under one lock before planning the edges,
and the leaf emits the flags-only `fcmp` right before its `b.cond`. At most
4 compares and `pinFree` register operands per branch; not under `Harden`.
fbench `clamp` 9.54 -> 8.53 us (optimized 9.67), jitbench `fp` unchanged
(the dead `cset` is gone), wao memory -13.1% (instructions -10.7%); compile
within 0.4% except loops +2.0% (noise band 1.5%). Not yet: integer
compares, amd64 and loong64.

### Stage 4: deferred single-use producers and integer peepholes

`ands` fusion, multiply by small constants, and address-displacement folding
for loads and stores (the wao memory loop). Gates: `collatz` run time within
2% of optimized (8.99 ms); wao's f1053 instruction count per iteration not
above the optimized tier's; listings of kernels without such patterns
byte-identical.

Address folds, as implemented (2026-11-26, arm64): the front end marks an
`OpAdd` followed by a load or store at it; lowering skips the add when the
access is its only use and encodes `[base, #disp]` or `[base, index]`. wao:
calls -9.2%, memory -9.7%, sqlite -5.9%; compile within +0.3%. amd64 and
loong64 followed the same day through the shared `baselineEncodeMemory`
(amd64 any signed 32-bit displacement, loong64 a signed 12-bit one, both
with an unscaled index); sha256-scalar compiles 2.0% and 4.6% faster with
9.5% fewer instructions. Not yet: riscv64, ppc64le and 386. `ands` and
multiplies by constants: see "ANDS and shifted-add multiplies" below.

Call-join entry states (2026-11-26, all targets; outside the staged plan,
found by measuring f77's stack traffic): where another predecessor of a
block contains a call, `fixState` keeps a Var part in a caller-saved
register only if the block reads it before setting it (`callJoin`,
`partReadFirst`), so the call path no longer reloads every cached part
after its call. wao sqlite -8.6% (1.16x -> 1.06x the optimized tier), text
-5.5%; compile within 0.5%. Cross-block values keep their registers: a
call moves them into free callee-saved registers, and the same rule made
wao slower.

Inline epilogues (2026-11-27, all targets; outside the staged plan): a
return before the last block carries its own epilogue, as the optimized
tier's do, when the epilogue is at most 36 bytes; `finish` makes the one
copy of the stream. wao calls -12.0% (1.15x -> 1.015x the optimized tier),
sqlite -1.0%, text +0.8%; compile flat.

Cold-call pins (2026-11-27, arm64; outside the staged plan): a function
whose calls are at most four C calls outside loops pins its general Vars
to caller-saved registers first, as a function without calls does, and
each call stores and reloads the pinned registers it writes
(`coldCalls`, `pinnedAround`). wao sqlite -0.6 to -1.2%, cycles -0.4 to
-0.7%; compile flat. Jump tables at the baseline tier were measured
time-neutral and not taken.

Callee-saved reserve (2026-11-27, arm64; outside the staged plan): a
function whose calls are not cold keeps one callee-saved register free for
values live across a call instead of three, and pins Vars to the rest.
wao sqlite -2.2%, cycles -1.5% (1.040 -> 1.022 the optimized tier), text
+0.25%; compile flat. Caller-saved overflow pins, stored and reloaded at
every call, were measured and not taken.

Scaled address folds (2026-11-27, arm64, amd64, loong64; outside the
staged plan): an OpAddScaled by 1 just before its only access folds into it
as an OpAdd does, as base and index or displacement. wao builds every
address this way. wao memory -9.7%, vector -1.6%, sqlite -1.3% (calls
1.019, memory 0.909, vector 0.950, sqlite 1.009 the optimized tier), text
-2.0%; compile flat.

ANDS and shifted-add multiplies (2026-11-27, arm64): a 32- or 64-bit
OpAnd is the block's flag source as an OpCompare is, and becomes ANDS when
a branch or select takes its flags; a 64-bit multiply by 2^k+1 is
`add x, y, y, lsl #k`, the optimized tier's rule. collatz 10.05 -> 9.04 ms
(optimized 9.02): the stage 4 gate holds. wao sqlite -1.2%, cycles -0.9%
(calls 1.019, memory 0.905, vector 0.950, sqlite 0.994 the optimized
tier), text -0.4%; compile flat. amd64 is a follow-up (TODO).

Shared pinned registers (2026-11-28, all targets): where the Var parts
pinVars would pin outnumber the registers, parts whose live blocks do not
overlap share one. fbench loops (800 scoped loops) 5.68 -> 1.69 us
(optimized 3.21); wao unchanged. The fbench sweep leaves pressure and
many-vars above the optimized tier, which need scheduling and
rematerialization.

Flag branches on arithmetic (2026-11-28, arm64 and amd64): an OpAdd or
OpSub (and OpAnd on amd64) is the flag source as an OpCompare is, and a
branch leaf its flags decide reads them: zero and sign tests of the
result or an alias, comparisons of a SUB's operands, carries, and
Builder.Overflow of add, sub and (amd64) 64-bit mul, whose XOR chain then
emits nothing. These port the SSA pipeline's overflow, alias and
decrement-branch peepholes for the switch. wao: 119 functions change,
text -0.03%; run time equal to HEAD once placement is held fixed (sqlite
+0.5% from f77 moving the functions after it); compile flat.

Unit contracts (2026-11-28, from the switch triage): the baseline
Template checks a managed frame before the host (C3), its engine pool
sheds engines sized for past demand (C4), and the documents scope the
concrete-gateway Listing to the optimized tier, the baseline Listing
being symbolic for every target (C1). C2 (RegisterScopes of TierBaseline
units) belongs to the switch.

PreferCompactLoops (2026-11-28): the baseline engine honours it as the
optimized tier does, with CBZ/CBNZ (arm64) and BEQZ/BNEZ (loong64) for
countdowns and CTR loops on ppc64le (`ctrLoops`, a pass over the
physical records with targetppc64's FuseLoops conditions). amd64 LOOP is
not ported. The option's group 2 tests pass on the switch prototype.

### Stage 5: the tier switch

Done 2026-11-28 (JOURNAL "TierOptimized lowers with the baseline engine"),
on all six targets: `compile.Lower` at TierOptimized lowers with the engine
and falls back to the SSA pipeline for programs with vector operations and
on any engine error (and, from the follow-up "TierOptimized keeps frames
Bind accepts", for a goroutine-stack entry whose engine frame Bind refuses
when the SSA pipeline's fits); Streams at TierOptimized stay on the SSA
pipeline (from 2026-11-29, "TierOptimized Streams lower with the engine as
segments arrive", the engine lowers each segment as it arrives while the
recording is sealed for validation and the fallback). The
engine's stage 2-4 work was already on at both tiers, so the tiers differ
only in the fallback, vector scalarization and RegisterScopes. jitbench:
compile 2.0x (tiny) to 4.2x faster than the SSA tier (0.35-0.53x Cranelift `speed`),
run time within noise; wao 1.5% fewer cycles (memory -9.5%, vector -5.1%,
sqlite -0.9%, calls +1.8%). Tests split as agreed: guarantee tests run at
both tiers, tests of SSA mechanisms and of peepholes the engine lacks opt
into the SSA pipeline (`compile.WithSSAPipeline`, TODO "TierOptimized on the
baseline engine").

The plan as written before the switch:

`TierOptimized` builds a baseline engine with the stage 2-4 work enabled
(`compileOptions` carries the level; no exported change). `TierBaseline` keeps
today's work set plus whatever D7 decides. The jitbench gate: every kernel's
optimized compile time at or below the budget in section 1, run time at or
below today's optimized, `tiny` and `chain1000` at or below today's baseline
compile time plus 5%.

### Stage 6: parity, then deletion

Close the gaps of section 2.6 that D2/D3 keep (sibling slot sharing,
`RegisterScopes` from the sealed origin, ppc64le compact loops if wanted,
native SIMD if D2 says so). Run the wao gate (D4). Then delete the SSA
pipeline outright: `compiler.go`, `select*.go`, `emitter*.go`,
`allocation_online*.go`, `var_promotion.go`, `cross_block.go`,
`loop_constant_homes.go`, `label_homes.go`, `physical_code.go`,
`fp_residency.go`, `literals.go`, `flag_*.go`, `float_branch.go`,
`select_compare.go`, `switch_lower.go`, `program_*.go`, their tests (79 of
384 test files in `compile/` mention the optimized pipeline or
`TierOptimized`; they are rewritten against the engine or removed), the
`optimizedUnit` half of `Unit`, and the README, `docs/dual-tier-design.md`,
`.agents/docs/ARCHITECTURE.md` and `docs/backend-parity.md` text about SSA,
promotion and threading. No shims: a `Unit` has one implementation.

### How each stage is measured

- Compile and run time: fresh process per kernel, core 5, `GOMAXPROCS=1`,
  ABBA alternation of the two binaries, at least 3 rounds, both the fbench
  harness (`-mode compile|run`) and `instrument/jitbench/run.sh -c 5 nyanjit`.
- Instruction counts: `perf stat -e instructions,cycles` on the fbench run
  binaries, which separates code-placement noise from real change (JOURNAL
  2026-11-25 on pooled threading output).
- Code: listings diffed against the stage 0 corpus; a stage that intends no
  change for a kernel must be byte-identical there.

## 4. Verification gates (every stage)

- `go test ./compile/...` on CPUs 10-13, plus the differential suite
  (`TestDifferentialNativeArithmetic`, `TestCrossBlockRandomPrograms`), the
  scenario fuzz (`compile/scenariofuzz`, both plain and Go-managed), the Var
  fuzz (`compile/varfuzz`) and `instrument/irconform` at both tiers.
- The checker build: `go test -tags nyanjit_alloc_check ./compile/...`; new
  record shapes (flags-only compare, deferred producers, pinned constants)
  get their contracts in `allocationBaselineCheck`.
- The poison build: `go test -tags nyanjit_scratch_poison ./compile/...`.
- QEMU for amd64, 386, riscv64, ppc64le and loong64 through
  `.agents/skills/nyanjit-qemu/run.sh ARCH BINARY` on the compile, varfuzz
  and scenariofuzz test binaries; the two fault classes known to be caught
  only under QEMU (TODO 2026-11-24, call-argument cycle temporaries in Var
  homes and unconverted binary32 edge transfers) make this mandatory for
  stages 1, 1b and 2.
- Byte-identical listings where no codegen change is intended; a listing
  diff with every changed function listed where one is.
- `e2e/run.sh` before deletion (stage 6).

## 5. The six targets

The weaknesses were observed on arm64 only. What to check elsewhere before
each stage is enabled on a target:

- amd64: FP Vars in GP homes cost `movq` pairs as on arm64 (stage 1 applies);
  literals are RIP-relative memory operands and fold into arithmetic, so
  stage 2 may not pay (measure under QEMU for correctness, on an amd64 host
  or not at all for time); multiply by 3 is `lea`; flags: every ALU op sets
  flags, so deferral must check the records between (as `flagsKept` does).
- 386 (`wide` model): 64-bit values live in XMM, binary32 in GP; the vote
  rule must not pin a binary32 Var to XMM (the observed failure). Check the
  x87 result path for pinned FP Vars.
- riscv64: binary32 is NaN-boxed in FPRs (`baseline_floats.go` comments); FP
  compares produce integer results (`feq`, `flt`), so stage 3 is a different
  fusion (compare feeding `bne`/`beq` on the result register without `cmp`);
  no flags at all, so `ands` does not exist; multiply by constants is
  shift-add.
- ppc64le: FPRs hold binary32 in double format (`baselineModel.singleABI`),
  so a binary32 Var pinned to an FPR needs `mvConv` on every boundary move;
  compares set CR fields; stage 2 interacts with `PreferCompactLoops` CTR
  usage if that is ported.
- loong64: FP compares write condition-flag registers; `movgr2fr` moves cost
  as `fmov` does, so stage 1 applies; fixed atomic temporaries already
  restrict pinning (`pinVars`, `baseline_alloc.go:293-298`).

Correctness on the five non-host targets runs under QEMU; run time is only
measured on arm64 and, where a host exists, amd64.

## 6. Risks

- wao regression: the real consumer was never compared across tiers. The
  baseline's one-slot-per-part homes and missing address folding could cost
  SQLite run time or hit `LimitSpillWords` on large functions. Stage 0
  measures it; D4 ties deletion to the result.
- Register pressure from pinning: pinned Vars, pinned constants and
  `pinFree = 5` share each bank; a function with many hot Vars and constants
  must degrade gracefully (constants lose first, since they rematerialize).
- Deferral correctness: a deferred producer's operands are kept live to the
  consumer; the allocation checker must model that the producer runs at the
  consumer's position (its flags, its scratch registers).
- Per-target divergence: each stage is a per-target lowering change on six
  targets; the plan enables stages per target behind measurement, not all at
  once.
- Test debt: 79 test files reference the optimized pipeline; rewriting them
  is the largest single cost of stage 6 and must not drop coverage of
  behaviours the engine shares (ABI, hardening, managed frames).

## 7. Decisions for the user

- D1. Tier identity after the rebuild. Options: (a) one engine, two levels,
  both identifiers kept (`TierOptimized` enables the budgeted work:
  pinned constants, deferral; `TierBaseline` as today); (b) collapse to one
  tier and delete `TierBaseline` (an exported-identifier deletion). Recommend
  (a): the user wants the fast path to stay minimal, and (a) changes no API.
- D2. Native SIMD. The baseline scalarizes vectors; the SSA pipeline's native
  NEON/SSE2/LSX lowering goes with it. Options: (a) port native vector
  lowering into the engine (typed records; a large stage after stage 6's
  gate); (b) accept scalarization. Recommend (a) as a separate design,
  gated on wao's vector bench, and keep the SSA pipeline until it lands
  (D4).
- D3. `Unit.RegisterScopes`. Options: (a) implement from the sealed origin
  for `compile.Lower` callers (a Stream has no program; it returns
  `ErrUnsupported` as today); (b) delete the method. Recommend (a).
- D4. Deletion timing. Options: (a) after the jitbench gate (stage 5); (b)
  after the wao gate (stage 6: SQLite run time within 3% of today's
  optimized tier, no new `LimitError`). Recommend (b).
- D5. Target enablement of stage 1. Recommend arm64, amd64 and loong64
  first; riscv64, ppc64le and 386 after their representation checks.
- D6. Compile budget. Recommend 0.5x Cranelift `speed` per kernel (section
  1) as the working budget, 1.0x as the hard gate.
- D7. Stage 1 in `TierBaseline` too. It is a bank-choice fix with no compile
  cost and halves the run time of FP loops; recommend yes, and stage 1b with
  it. Stages 2-4 stay optimized-only until measured there.
- No new exported identifier is needed for stages 1-5. Stage 6's D2 and D3
  may need one; the exact signature will be presented then.
