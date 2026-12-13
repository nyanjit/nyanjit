# Faster JIT compilation on the shared engine (proposal, 2026-12-12)

Start with a small experiment on cross-block uses, then spend the main
engineering effort on the optimized Stream's source recording. For users
compiling many short functions at either tier, shrink the result object
independently. Each change can ship or be dropped on its own.

## Scope and proposed targets

Measure time from the first Builder call (including creation) through
`Lower` on a reused Target. Also measure raw IR as used by nyanvm. Keep
Template, binding, execution and optional queries visible separately.
Preserve the public API, validation levels, tier choice and generated code.
The [November plan](optimized-compile-speed-plan.md) predates the switch
to the shared engine. Focus on the paths both tiers run today. Keep forced
SSA and actual fallback traffic as controls.

Proposed targets for the whole effort, relative to a fresh base on the
same host, are 10% less time for the full 166-function replay, 10% for
baseline tiny and 15% for the geometric mean of optimized jitbench compile
times. These are goals for three different populations. Do not average them
together or assume the first experiment will achieve them. Report each
kernel and replay group. Use total elapsed time for one replay of the corpus
so the large regions carry their actual weight.

## Evidence at ed83a42

Go 1.27.4, linux/arm64, Cortex-X925 core 5, GOMAXPROCS=1. QEMU and race
jobs were active. The short CPU and allocation profiles below identify
where to look. Remeasure on a quiet host before accepting any timing claim.
CPU shares are inclusive, overlap their callees and have sampling error.

| Path | Observation | Implication |
| --- | --- | --- |
| 10 nyanvm regions | Allocation about 46% of CPU samples, analysis 18% (15% in `analyzeUses`), finish 16%. `forEachEndPart` about 2% including its callbacks. | Check repeated use processing before changing edge transfers. |
| 148 non-vector block translations | Allocation about 34%, finish 24%, analysis 11%. No candidate Var parts in the end-part walks. | Edge filtering cannot help much here. |
| Baseline tiny | Finish about 34% and NewBuilderFor 23%. Finish itself and NewSegmentBuilder account for about 54% and 35% of allocated bytes, respectively. | Reduce fixed object sizes. |
| Optimized loop, pressure, chain1000 | Recorder `segment` plus `program` account for about 23%, 32% and 26% of CPU samples respectively. The instruction table copy accounts for 73% of allocated bytes on pressure. Recorder ingestion accounts for 91% on chain1000. | Avoid the full-width source table on the successful path. |

The replay uses `BenchmarkReplay` in
`.agents-workspace/tmp/smallfn-20261211/replay` with `CORPUS` set to
the sibling `corpus/raw`. Compile the replay test against the current
checkout, since the saved module replacements point to older scratch
trees. Replay includes Template and FaultTable, and clones and seals vector
inputs. Jitbench profiles used `BenchmarkPhase/.../setup+build+lower`, one
kernel per process. A scratch overlay selected TierOptimized and enabled
chains. The stock `/all` path includes Template and omits chains.

## 1. Remove repeated cross-block work

In [analyzeUses](../../compile/baseline_analysis.go), a cross-block operand
appends a (use block, cross ID) pair. The two consumers set a bit in
`gen` and check whether an access result can reach that block. Neither
needs multiplicity. Other passes still need every operand and its use order.

| Replay group | Recorded pairs | Distinct pairs | Functions with 0 / 1 / 2 liveness words |
| --- | ---: | ---: | ---: |
| Blocks | 4,971 | 1,864 | 60 / 88 / 0 |
| Regions | 6,617 | 1,460 | 0 / 6 / 4 |
| Vectors | 474 | 187 | 3 / 5 / 0 |

1. Reset two local uint64 masks for each block in reverse postorder. After
   existing range, reachability, dominance and first-ID checks, append only
   the first occurrence of IDs 0 through 127 in that block. Keep the old
   append for higher IDs. Preserve first-use order, validation errors,
   `a.cross` numbering and all next-use chains. A scratch overlay passed the
   replay hash and nine targeted tests. This establishes feasibility only.
2. Time it against unchanged code, including functions with no cross uses
   and high fan-out with no duplicates. Add boundary cases at IDs 63, 64,
   127 and 128. Compare live sets and fault-edge rejections to the original.
   If the extra per-use branch cancels the savings, discard it.
3. Independently trial a one-word liveness loop using a local uint64 for
   successor union, keeping the same transfer equation and iteration order.
   Every nonempty replay solve took two sweeps including convergence.
   A work queue has little room here. Keep the general path for wider sets.
   Reprofile before combining changes.

Defer a cached end-part list. Region allocation examined 16,058 touched
and entry-cached candidates across 3,557 walks, versus 3,226 on the first
walk per allocated block. Even eliminating half of a 2% cost only saves
about 1% of region time. If later profiles justify this, cache only the
ordered active, unpinned part IDs after `nextUses` populates `cached`.
Read dirty flags, locations and successor liveness at each use, particularly
on the two sides of a faulting access.

## 2. Reduce the fixed cost of a Unit

[finish](../../compile/baseline_emit.go) allocates `baselineUnitStorage`
once. It stores the same 176-byte `compileOptions` in both `Unit` and
`baselineUnit`. On this host storage is 1,264 bytes before the allocation
header. Make the outer Unit the sole owner and let its baseline part refer
to that immutable copy. Audit standalone baselineUnit constructions, copies,
frame tables, managed calls and concurrent report, listing and Template
queries. Keep the SSA path unchanged. Verify the actual allocator size
class, bytes per compile and time to first Template. Keep
`TestBaselineUnitSizeClass` and tighten its bound only after measuring.

If tiny remains dominated by Builder allocation, inventory the fields of
`builder.Builder` used for a single scalar segment. Move a measured group of
rarely used fields behind one lazy allocation and check scopes and calls
for regressions. A caller can retain a Builder or Value after Lower, so
never recycle caller-visible objects. Leave lazy outputs owned by the Unit.

## 3. Replace the optimized Stream's full-width recording

This is the largest architectural change. [Stream.Segment](../../compile/stream.go)
currently records the source, lowers it to compact records and checks it.
On success `checkedUnit` still assembles a program for
[RegisterScopes](../../compile/unit.go). On refusal, even in the last
segment or at the stack check, the entire original program must be available.

1. **Establish the cost ceiling.** Measure baseline, baseline with
   CheckSegments and optimized on identical scalar streams. Split recorder
   ingestion, program assembly, checker and engine samples. Count fallbacks
   and time the first and repeated RegisterScopes queries. Separate the
   copy below the recorder's 64 KiB capacity threshold from large table
   transfer. Changing the threshold alone cannot address both cases.
2. **Record losslessly.** Prototype an owned pointer-free row for common
   scalar source instructions (currently 152 bytes each on arm64). Write
   rows in place. Put unusual fields, out-of-range integers and payloads in
   owned side storage or escape to a full instruction. Keep the original
   type, native widths, symbols, operands, flags and IDs. Copy nested slices,
   effects and signatures before Segment returns. Keep segment boundaries,
   declarations, late captures, predicates, label bindings and finalizers.
   Start with the existing control and variable tables. Never reconstruct
   source from rewritten `bRec` records.
3. **Separate checks from materialization.** First decode eagerly and
   compare field by field against the old recorder in tests. Then keep the
   compact source on a successful Unit. Leave every rejecting check in
   Segment or Unit, including checks now in `program()`. Expand for the
   existing seal and Lower on fallback, or privately on RegisterScopes
   with the same constant binding and width resolution. Avoid retaining
   both forms. Preserve concurrent reads and the unit size budget. Keep
   direct SSA recording when the target selects SSA from the start.
4. **Try sharing metadata last.** If still material, share checked label
   bindings and scope facts between recorder and checker. Verify how the
   recorder continues when the engine releases its checker midway. Keep the
   validation contract and the unchecked baseline path intact.

Test malformed streams, mutation of inputs immediately after Segment,
late vector fallback, stack retries, forced SSA, constants, sparse scopes,
multiple labels, call signatures and finalizer lifetime. Include the
existing stream-versus-seal mutation test and register scope comparisons.
Measure peak live memory and first-query cost on fallback-heavy workloads.
Drop or narrow the compact representation if deferred work consumes the win.

## Acceptance for each experiment

- Build base and candidate with the same Go and build flags. Pin to core 5
  with GOMAXPROCS=1, bound jobs with timeout, alternate binaries in ABBA
  order and use at least seven paired observations per cell. Repeat noisy
  cells and compare retired instructions. Keep profile runs separate.
- Run all seven jitbench kernels for baseline, optimized and unbound in
  both integer widths. Include checked raw streams, the replay groups and
  full corpus, and `BenchmarkPrepare` for prebuilt workloads including
  many Vars, scopes, calls, vector and large alternating inputs. Track
  ns/function, ns/IR instruction, B/op, allocs/op and retained memory.
- Require repeatable end-to-end improvement on the intended population.
  Investigate any repeatable slowdown above 1% elsewhere before landing.
  Check cold and warmed compiles and run the scaling gates with
  `NYANJIT_PERF_SCALING=1`. Report any transfer of cost to later calls.
- Compare bytes, relocations, listings, reports, frames, fault tables,
  RegisterScopes and error outcomes on six targets. Establish same-build
  reproducibility first for address-sensitive forced-SSA rows. Run allocation
  checks, poison, race and target execution tests for affected paths.
  No change in selected code is expected. Keep runtime tuning separate.
