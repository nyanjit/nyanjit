# NyanJIT Development Journal

Append-only working log. New entries go at the **end** of the file, under a `## YYYY-MM-DD — <short title>` heading. Do not edit or delete existing sections; the `reconcile-journal-ltm` skill is the only sanctioned remover, and only for entries already consolidated into `.agents/docs/LTM/`.

What belongs here:

- design decisions and the alternatives you rejected, with the reason
- bug classes found, and which test layer did or did not catch them
- benchmark results, before and after
- peer code review findings and their resolution
- anything a future agent would otherwise have to rediscover

What does not belong here: routine "ran the gate, it passed" notes, and open follow-ups (those go to `TODO.md`).

Entries accumulate until `good-sleep` distills them into topic documents under `.agents/docs/LTM/`, at which point a `## LTM Consolidation Record` section records the mapping.

---

## LTM Consolidation Record

Audited against the bodies of all 16 LTM topic documents and `TODO.md` on 2026-11-05. All 47 substantive entries are covered; six small detail gaps were filled in existing documents before the consolidated entries were removed. Open follow-ups remain in `TODO.md`.

See [the entry-by-entry coverage audit](reconcile-journal-ltm-audit-2026-11-05.md) for the evidence and corrections. The original journal headings are retained below as provenance; their durable content now lives in LTM.

| Section | LTM Document |
|---------|-------------|
| 2026-10-08 — Deferred values, scopes and call effects | [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md) |
| 2026-10-08 — First spike and the execution boundary | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md) |
| 2026-10-09 — Registering generated Go frames | [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md) |
| 2026-10-10 — Widths, register groups and package boundaries | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md) |
| 2026-10-13 — What the tree held at the first snapshot, and the same-day PPC64 work | [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md) |
| 2026-10-14 — Backend parity with PPC64, and CPU profiles | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md), [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md) |
| 2026-10-14 — FP lowering: exact products, literal pools, FP residency | [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md) |
| 2026-10-14 — Portable SIMD, phase 1 | [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md) |
| 2026-10-14 — Scoped Vars, and a green matrix that proved nothing | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-15 to 2026-10-16 — 386 floating point (P0-P4) and native SSE2 SIMD (P5) | [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md), [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md), [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md) |
| 2026-10-15 — CI, and big-endian PPC64 dropped | [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md) |
| 2026-10-16 — Compile allocations, round 6 and steps 1-3, and the baseline they were measured from | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-16 — LoongArch port (L0-L4), and a GC failure traced to the emulator build | [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md), [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-16 — Standing API rules: everything public, nothing kept for compatibility | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md) |
| 2026-10-17 to 2026-10-18 — Review rounds 6-10: scratch retention, poison builds, and validation that lowering trusts | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-17 — Two API policies in one night, and where internal/ went | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-18 — An either/or question hid the option the user wanted | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-18 — Data views for Go values, and native 16/32-bit memory | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md) |
| 2026-10-18 — First security audit: frames, encodings and the call boundary | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-19 — Optional hardening (Harden), and what the audit cost when it was off | [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [optional-hardening-and-barrier-contracts.md](LTM/optional-hardening-and-barrier-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-19 — Rounds 11-13: retries, report ownership, and measurement noise | [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md), [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-20 — API consolidation, and where the user overrode the written plan | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md) |
| 2026-10-23 to 2026-10-24 — Writing FORMS.md found encoder bugs compile never hits; a QEMU hang that was not ours | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-24 — A whole-function allocator beside the online one, not instead of it | [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-25 — Dead-flag LEA on amd64, and a benchmark that inflated its own baseline | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [optional-hardening-and-barrier-contracts.md](LTM/optional-hardening-and-barrier-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-25 — Pre-release security audit: four high-severity bugs and their root causes | [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-25 — Second audit: the Medium and Low findings, and how the audit ran | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [optional-hardening-and-barrier-contracts.md](LTM/optional-hardening-and-barrier-contracts.md), [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-26 — Allocations down 42–99%, and a frozen corpus that had stopped meaning anything | [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-27 — A register allocator protocol, and porting compile onto it | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-28 — sljit gap analysis, and the first semantic gaps filled | [operation-semantics-and-reference-oracles.md](LTM/operation-semantics-and-reference-oracles.md) |
| 2026-10-29 — Two tiers: one Builder dialect, a baseline engine on six targets | [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-30 — Baseline parity items, and an entry-block loop that crashed | [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md), [optional-hardening-and-barrier-contracts.md](LTM/optional-hardening-and-barrier-contracts.md) |
| 2026-10-30 — Eleven sljit-gap items in one wave, and what seven parallel merges taught | [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [operation-semantics-and-reference-oracles.md](LTM/operation-semantics-and-reference-oracles.md), [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-10-31 — 386 flag facts, and a miscompile the old flag model allowed | [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md) |
| 2026-11-01 — 386 code size, one encoding at a time | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-11-01 — Optimized-tier compile time against Cranelift, and two corrections from the user | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-11-01 — Optimized-tier takeover: FP branches and literal packing | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md) |
| 2026-11-01 — Scaled multiplication and a shared stack VM | [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [operation-semantics-and-reference-oracles.md](LTM/operation-semantics-and-reference-oracles.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md) |
| 2026-11-02 — Cell's changing lifetime contract | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md) |
| 2026-11-04 — 386 compile-cost recovery: most of the cost was older than w8 | [compile-cost-investigations.md](LTM/compile-cost-investigations.md) |
| 2026-11-04 — Cells take the shape of Data, and finalizers are refcounted by program | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md) |
| 2026-11-04 — Reviewing Codex's amends | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md), [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-11-04 — Stream regrowth: the history was lost, not just the buffer | [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md) |
| 2026-11-05 — Store forwarding, not field count, made the compact form slow | [packed-physical-program-and-store-forwarding.md](LTM/packed-physical-program-and-store-forwarding.md) |
| 2026-11-05 — The located copy is the Unit's output, and what could be removed instead | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [packed-physical-program-and-store-forwarding.md](LTM/packed-physical-program-and-store-forwarding.md) |
| 2026-11-05 — Unverified fixes, and the benchmark that caught two regressions | [packed-physical-program-and-store-forwarding.md](LTM/packed-physical-program-and-store-forwarding.md), [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |
| 2026-11-05 — Work summary: 386 parity and compile cost, 2026-10-30 to 2026-11-05 | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [packed-physical-program-and-store-forwarding.md](LTM/packed-physical-program-and-store-forwarding.md), [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md) |

See [the full LTM index](LTM/INDEX.md).

---

## 2026-11-05 — Deep Sleep Consolidation Record

Created four compact orientation documents over twelve related source topics. All sixteen source LTM documents are preserved. The synthesis table in [LTM/INDEX.md](LTM/INDEX.md) now identifies each cluster; the original source table and prior journal record are unchanged.

| Synthesis | Source LTM documents |
|-----------|----------------------|
| [targets-and-encoders-synthesis.md](LTM/targets-and-encoders-synthesis.md) | [target-profiles-and-port-contracts.md](LTM/target-profiles-and-port-contracts.md), [validation-and-encoder-contracts.md](LTM/validation-and-encoder-contracts.md), [flag-models-and-code-size-selection.md](LTM/flag-models-and-code-size-selection.md) |
| [compilation-tiers-and-allocation-synthesis.md](LTM/compilation-tiers-and-allocation-synthesis.md) | [dual-tier-design-and-baseline-correctness.md](LTM/dual-tier-design-and-baseline-correctness.md), [scopes-and-register-allocation.md](LTM/scopes-and-register-allocation.md), [floating-point-and-literal-layout.md](LTM/floating-point-and-literal-layout.md), [simd-lowering-and-expansion-budgets.md](LTM/simd-lowering-and-expansion-budgets.md) |
| [data-and-managed-execution-synthesis.md](LTM/data-and-managed-execution-synthesis.md) | [data-views-cells-and-finalizers.md](LTM/data-views-cells-and-finalizers.md), [managed-execution-and-stack-safety.md](LTM/managed-execution-and-stack-safety.md) |
| [compile-time-and-scratch-memory-synthesis.md](LTM/compile-time-and-scratch-memory-synthesis.md) | [compile-cost-investigations.md](LTM/compile-cost-investigations.md), [compile-scratch-retention-and-growth.md](LTM/compile-scratch-retention-and-growth.md), [packed-physical-program-and-store-forwarding.md](LTM/packed-physical-program-and-store-forwarding.md) |

Intentionally standalone: [architecture-and-api-decisions.md](LTM/architecture-and-api-decisions.md), [optional-hardening-and-barrier-contracts.md](LTM/optional-hardening-and-barrier-contracts.md), [operation-semantics-and-reference-oracles.md](LTM/operation-semantics-and-reference-oracles.md) and [verification-benchmarking-and-review-practice.md](LTM/verification-benchmarking-and-review-practice.md). Each already provides a cohesive overview.

Historical fixed Var homes versus later SSA promotion and benchmark results from different baselines are explicitly distinguished. Packed physical instruction sizes are qualified by Go host width: 64/136 bytes packed/located on a 64-bit host and 52/88 on a 32-bit host, as checked in `compile/physical_code_test.go`; cross-compiling 386 does not change host struct layout.

Candidates for a future `distill-memories` pass (flagged only):

- `.agents/docs/QUALITY_GATE.md` does not currently exist. The verification overview supplies candidate conventions: confirm test selection executed, snapshot listings and reports, test a flag reader across clobbers, exercise raw encoder fields, test cold/recurring/above-cap scratch demands, and isolate matched performance/scaling runs.
- `docs/sealed-programs.md` already assigns output caches to Units. Consider extending its ownership rationale with the durable physical program's lazy consumers, packed decode strategy and host-width layout qualification.
- `docs/backend-parity.md` and target `FORMS.md` can be checked for complete flag/implicit-write contracts and the rule that form changes update sizes and effects together. This pass adds no encoding forms; promote only gaps found against the existing canonical text.

README already describes the current cell release, indexed-borrow, stack-budget and recurring-scratch contracts; no duplicate user-facing promotion was proposed. Canonical docs and source LTM documents were not edited by this pass.

---

## 2026-11-05 — Consumer references and internal architecture

At the user's request, consolidated internal implementation and historical evidence from `docs/` into [ARCHITECTURE.md](ARCHITECTURE.md). Removed the old scoped-variable/FP implementation reports and six completion JSON files plus the allocation baseline JSON from `docs/` after preserving their content: implementation invariants and review mechanisms are synthesized by subsystem, numerical tables retain their measurement context, and all seven JSON payloads are embedded as collapsed historical snapshots with every original field/sample. Keeping those as separate consumer pages or dropping their measurement evidence was rejected.

Replaced the long tier implementation proposal with a current consumer guide at its existing public path, covering tier selection, bound/unbound Builders, segment ownership, results/errors and tier-up. Its internal design and alternatives now live in ARCHITECTURE. Moved backend parity and SIMD acceptance/review/roadmap history into the internal guide while preserving public operation/ABI contracts, feature queries and examples. SIMD carryless documentation now consistently identifies ARM PMULL/PMULL2 as implemented; its earlier closing sentence still called them future work despite the preceding implemented description.

Also separated proposed SIMD operators/floating/scalable-memory contracts from implemented consumer operations and moved register-allocation policies plus target flag/loop internals out of the public value/call reference. Public references keep value lifetimes, calls, limits, feature behavior and current examples; the internal guide retains design rationale and explicitly labeled roadmap contracts.

Updated AGENTS, README, E2E links, open TODO references, LTM navigation and the distill-memories destination guidance. Checked TODO descriptions and existing journal sections were preserved. Architecture separates historical design targets from measured tier results and marks archived pending roadmap statuses as historical; TODO.md remains the active work list.

Validation compares all embedded JSON objects with the originals, checks local links/anchors and moved-file references, confirms untouched consumer specifications and Go files, and checks Markdown whitespace/punctuation. This is a documentation reorganization; no code or exported API changed, and no benchmarks or Go test suites were run.

## 2026-11-06 — TODO sweep: address widths, encoder allocation and compact output

Reviewed all 31 unchecked TODO entries and closed nine: seven implementation
items, the already-documented raw register-31/R0 contract and the stale compiler
Stream-handle investigation. The remaining 22 stay in TODO.md; the complete
disposition and evidence are in [the sweep record](#todo-sweep-2026-11-06).

A 64-bit emitting process reproduced the optimized 386 CallC failure:
ParamNative/ConstNative produce a two-word value, while validateProgram requires
a one-word callee. Selection now explicitly narrows the call address to the
target's low word. Changing NativeBits to target width was rejected: it is
documented as the emitting process's width and ordinary 64-bit arguments must
keep their two-word ABI layout. TestCross386CallNativeTarget fails before the
fix and passes after it for constant/parameter and control/straight-line cases
at both tiers. The previous broad StackNoUse test explicitly excluded the
positive cross-386 C-call case, so the existing suite had not caught it; the
exclusion is removed. Callable Go-target provenance checks remain intact.

amd64's uncommon arithmetic plans now share byte appenders with ByteAssembler
and only construct text for listings. i386 expansions/SSE helpers and shift
plans, and LoongArch word emitters, guard listing-argument construction at the
call sites. Guarding formatting inside a variadic callee still boxes its
arguments; splitting byte/word emission from description avoids that cost.
Pooling amd64's assemblers was rejected because returned plans retain their
byte buffers. Baseline register reports use constant names on all four
remaining targets. Representative size-query allocations fell from 36 to 14
(amd64 shift), 13 to six (unsigned high multiply), 22 to nine (signed), 20 to
seven (carry), 61 to 28 (i386 shift), 25 to 14 (i386 divide) and ten to zero
(LoongArch large constant). Encoded sizes stayed identical. The existing
LoongArch allocation test now requires zero allocations.

Packed PCs and slots now use signed 32-bit fields with full-width outliers in
the instruction's side-table entry. This makes packedInsn 56 bytes on a
64-bit host (previously 64), still 52 on a 32-bit host. Silent truncation was
rejected; existing field/round-trip/random mutation tests plus explicit
wide/compact transition tests preserve all int values, empty borrowed slices
and shared side-table storage. Resolved preserved-register writes are checked
before allocating owned physical output even when a literal pool is pending;
the finished pool still receives its final write check.

The Workspace lease contract already expires handles at Reset/Rewind/Release.
Emitter initialization obtains a current stream on every lease; fragment
instructions and flag snapshots detach before reuse. Ownership, retry,
recurring-demand and concurrent-lowering checks pass normally and under
scratch poison. No live compiler Stream handle crossing a lease boundary was
found; regrowth/history improvements alone were not considered a correctness
argument. No generational API or weaker validation was introduced.

Five alternating before/after rounds on core 5, GOMAXPROCS=1, Go 1.27.2,
200 ms per benchmark: baseline chain1000 median 178331 -> 177551 ns/op,
tiny 1025 -> 1020; Prepare small 31570 -> 31394, chain 3220970 -> 3175325,
pressure 4503850 -> 4493417, fp 7592110 -> 7638140. Prepare median B/op:
small 9337 -> 9081, chain 891314 -> 822713, pressure 1329450 -> 1239330,
fp 2611120 -> 2561970. Timing changes are small and do not establish a broad
speed gain; these local tests do not refresh the comparison with other JITs.

Validation: native root and nested backend suites, root/backend vet, focused
compile scratch-poison checks and backend machine/target poison suites pass.
Frozen workload/irconform inputs (2592 programs, both tiers, six targets)
produce 31104 outcomes: all 31077 previously successful listings/reports match;
26 errors remain unchanged and the optimized 386 calls workload now succeeds.
The 386 compiler and amd64 encoder test binaries cross-build. QEMU execution
could not start because the x86 ELF loaders are absent; no x86 runtime or
hardware-cache acceptance is claimed. Scratch scripts, overlays, inputs,
hashes, logs and binaries are under
`.agents-workspace/tmp/todo-sweep-20261105/`. No production exported API,
dependency version or prologue order changed.

## 2026-11-06 — Legalizer bounds, width-correct mask elision and paired overflow

Continued the TODO sweep and closed three more entries: vector-legalizer
capacity, duplicate narrowings and 386 paired StackNoUse overflow flag reuse.
The original 31 unchecked entries now have 12 resolutions and 19 remain in
TODO.md. Full evidence is in
[the continuation record](#todo-continuation-2026-11-06). Existing work and
journal sections are preserved; no production exported API changed and no
validation pass was removed.

The legalizer now reserves owned output from an operation-count bound covering
native pieces, lazy extraction, packing, scalar vector/memory expansion,
variable operations and stack zeroing. It borrows the still-unused boundary
table to mark each input's lazy extraction once; normal lowering overwrites
the marks. Capacity is capped at the existing legalization budget. Conservative
unused tails above max(64 instructions, one quarter of the result) are
compacted. Removed the independent global buffer pool: its 4 MiB retention
cap meant large scalar outputs regrew on every compile, even for recurring
workloads. Raising that unaccounted global cap was rejected; a second dry
lowering was rejected because it would repeat the legalization work. Tests
watch the backing array during emission, before compaction, for native and
scalar shapes, shuffles, widening, masks, lane access, Vars, fallback memory
and stack zeroing on all six targets.

The optimized emitter now recognizes complete zero-extending expansions,
native 32-bit x86/ARM writes and masked POWER rotates. It removes only an
additional mask: SETcc keeps the first MOVZX that defines the full boolean.
Raw RISC-V/LoongArch immediate word rotates may sign-extend and do not qualify.
Initially aliasing a skipped word mask at the 64-bit register width lost
word-width carry/overflow and sign facts. Existing
TestOverflowBranchReadsFlag, TestNativeArithmeticPredicateFlags and
TestSignedArithmeticFlagsAcrossWidening caught the lost flag reuse through
their listing assertions. Fixed by aliasing at the semantic word width on
64-bit targets, while keeping 386's register-image-width convention. The new
mask-count regression fails on the before build (SETcc followed by two
MOVZX instructions) and passes after; native arithmetic checks include dirty
high bits and oversized unsigned counts.

The 386 paired-overflow fast trial had required zero workspace. Accept a
workspace-using pair under StackNoUse only after the same flag-only predicate
proof, propagate reserved slots into the trial, and use ordinary workspace
accounting. The platform-only exclusion in TestI386FlagListings is removed;
the test fails before the change and now finds JO/JNO after ADC/SBB. Extended
TestOverflowNative to 64-bit ADD/SUB at both tiers, as branches and predicate
values, against exact signed arithmetic; these execute under QEMU 386.
Hardened pairs retain their checked fallback. The stopped Online allocation
port was not resumed.

Capacity-only benchmarks (the intermediate binary contains no new
zero-extension hooks), Go 1.27.2, core 5, GOMAXPROCS=1, five alternating
rounds at 200 ms each: Prepare vectors median 4599196 -> 4574100 ns/op and
3875777 -> 3846850 B/op; sha256-scalar 23045459 -> 17599975 ns/op and
62600812 -> 15136684 B/op; sha256-simd 1664804 -> 1687636 ns/op and
1370760 -> 1367505 B/op. The scalar case improves about 24% in median time
and 76% in allocation; native timing differences are small. These local
measurements do not refresh comparisons against other JIT engines.

Held-result checks compare the before tree with all continuation changes,
16 Units sharing one source/Target, two GCs per reading and three alternating
fresh-process rounds. Median retained bytes/Unit: vectors 2034834 -> 2034835;
sha256-scalar 8017315 -> 7443872; sha256-simd 752099 -> 752102. Native rows
are unchanged within noise; scalar SHA-256 retains about 7% less. Fewer
transient allocations were not used as a substitute for this check.

A frozen 2592-program set across six targets, both tiers and both stack
practices produced 62208 outcomes: 529 changed, no acceptance changes and no
growing successful function. Every baseline-tier output matches. Aggregate
reported code bytes saved: 386 444, amd64 9828, arm64 832, riscv64 216,
loong64 72, ppc64le 20304 (31696 total across configurations).

Validation passes: full native root suite and vet; root/compiler/irconform
scratch-poison suites; focused 386/amd64 QEMU root/compiler regressions;
complete QEMU i386/amd64 encoder packages; and QEMU conformance at native,
vectors-off, baseline CPU and baseline tier configurations. The earlier
missing-loader limitation is resolved with Debian libc 2.41-12+deb13u4
i386/amd64 packages unpacked only under the new scratch directory. No host
packages or other projects' containers changed. This is emulation evidence,
not POWER/LoongArch hardware-cache acceptance. Sources, overlays, outputs,
measurements, sysroots and logs are under
`.agents-workspace/tmp/todo-continue-20261106/`; the prior frozen input corpus
and private Go cache were reused.


## 2026-11-06 — Finite Go entry sets and bounded predicate decisions

Closed the Select/mutable-Var CallGo target and predicate-DAG TODOs without
production exported API changes. Both tiers share a linear provenance walk
through constants/symbols, native casts, Select alternatives and scalar Var
initializers/all assignments. The optimized proof reads the validated,
symbol-bound source: proving the rewritten graph was rejected after the new
loop regression showed threading replaces a snapshot with a label parameter.
Every candidate still passes Bind-time validation; dynamic and generated
sources remain forbidden. The proof deliberately includes later/unreachable
assignments. New before-overlay tests fail on the previous implementation;
stack-growth/GC and malformed initializer-cycle tests also pass.

Shared predicates can lower to a reduced ordered decision graph. Bounded,
iterative apply falls back after 65,536 visits; the existing 16,384 expanded
IR-node acceptance limit stays. Only sharing with fewer comparisons uses the
graph. Clear flag facts at shared blocks; retain flag-only optimized fragments
on the original path unless the graph has just one decision. Reusing linear
flag state at multi-predecessor blocks was rejected as unsound. Native and
QEMU tests exercise integer/float/overflow/hardening cases, and 500 random DAG
truth tables check an independent expression interpreter.

Five alternating core-5/GOMAXPROCS=1 benchmark runs: a comparison shared 1,024
times compiles in 547,865 -> 16,541 ns/op optimized (189,445 -> 11,912 B/op),
and 68,330 -> 17,147 ns/op baseline (73,710 -> 4,032 B/op). Single-comparison
medians stay essentially unchanged. All six targets/both tiers emit roughly
one comparison's code instead of 8-60 KB. The frozen 62,208-outcome corpus has
identical acceptance, listings and reports; JSON loses graph identity, so
new dedicated tests establish DAG coverage. Full native tests, scratch-poison
compiler/conformance tests and vet pass. Details and cross-target validation
are in [todo-targets-and-predicates-2026-11-06.md](#go-target-sets-and-shared-predicates-2026-11-06).


## 2026-11-06 — Width-matched JIT comparison kernels

Closed the jitbench 32-bit-kernel follow-up: BITS=32 selects 32-bit integer
parameters/results, constants and state in NyanJIT, sljit, Cranelift and
TPDE. Rows/dumps use .i32 names, summaries keep widths separate, and TPDE
forwards BITS into its container. Default NyanJIT 64-bit IR and all 84 target/
tier listing-report pairs are identical. Typed Words/CallPair also repair the
harness's native-386 64-bit argument/result handling.

Keep the FP polynomial binary64 while narrowing its integer loop state.
Reject simply truncating the 100,000-input Collatz trajectory: its larger
intermediates can change or prevent termination. Every 32-bit engine uses
10,000 instead; a reference scan bounds its intermediate at 27,114,424 and
counts 849,666 steps. All seven kernels agree across 49 engine/form rows.
Native and QEMU 386 Go tests compare both widths/tiers against independent
references (including wrapping and high-bit inputs). Full native tests/vet
pass. Smoke timings ran during builds and are not comparative results; the
README comparison tables were not refreshed. Details:
[todo-benchmarks-2026-11-06.md](#32-bit-jit-comparison-kernels-2026-11-06).


## 2026-11-06 — Closing settled scope and roadmap reviews

Final status audit closed sibling-slot reuse under the already rejected
round-6 proposal: fixed homes and their documented limits stay the current
design. It also closed the POWER roadmap's staleness review because the
archive deliberately retains historical statuses. Neither closure claims a
new allocator or completion of all archived POWER requirements. TODO.md now
records 17 of the original 31 entries closed and 14 genuine outstanding
requirements retained. [todo-status-audit-2026-11-06.md](#final-todo-status-audit-2026-11-06) identifies the action
or evidence each remaining entry needs. The stopped public Online port is
separate from the current direct allocator's byte-register borrowing issue.


## 2026-11-06 — Tagged callbacks, private 386 masks and scheduling evidence

Replaced the alpha.1 purego development pseudo-version with tagged prerelease
v0.12.0-alpha.2 in all four modules/checksums. Reject v0.11.3: both the fresh
historical fixture and new repository TestPPC64ForeignCallbackPreservesVector
lose C V20 across its Go callback. The new test holds all 128 bits live while
a Go-ABI machine-code leaf clears V20; ordinary arithmetic callbacks do not
exercise that clobber. alpha.2 passes Go 1.26/1.27 with/without cgo and real
C-thread E2E. Native root/backend suites and five-target callback/FFI checks
pass. Host QEMU 8.2.2 internally crashes on the existing amd64 batch test with
both dependency versions; the identical candidate binary passes under Debian
QEMU 10.0.13. This is an emulator/environment control, not a named patch cause.

Added private 386 modifiedFlags for the elider/FlagEffect queries. Keep the
full FlagFacts path intact: centralizing its dispatch through another helper
added cost; microbenchmarks also caught an extra-call rotation regression
that ordinary functional tests cannot see. Final query medians (core 5,
GOMAXPROCS=1, five alternating 150 ms rounds): move 5.509 -> 4.176 ns, add
19.690 -> 7.093 ns, preserved add 40.270 -> 40.670 ns, rotate 6.522 -> 6.764 ns.
Local optimized 386 chain1000 cross-compile: 6,257,444 -> 6,034,108 ns; other
kernel movements are small. No broad speed claim or comparison-table refresh.
Full-state/boolean snapshots agree over 2,156,544 combinations and the frozen
62,208 outcomes are unchanged. Exact-mask tests retain the independent full
facts as oracle; inexact-stream and carry/OF protections remain. The remaining
cross-package mask proposal still needs API approval.

Completed the scheduling investigation without changing production selection.
Current selection mixes folding with an effect/scope-ordered dependency walk.
Across 31,176 outcomes (19,047 successful), a tree-pressure priority grew 37
bodies, added 180 physical spills and 24 reloads, net +552 bytes; closed-tree
gating changed none. Reject both tested policies. A future policy must model
shared live frontiers, selected register groups, fixed/tied constraints,
folding and effect boundaries. This does not rule out every DAG scheduler.

Closed the byte-register follow-up with the already stopped experimental
Online port. The earlier status-audit row claiming active-path work was wrong;
the default direct path already uses free byte registers, with native/QEMU386
tests passing. The port remains stopped. TODO.md now records 20 of the 31
original entries closed and 11 genuine requirements open. Details and logs:
[todo-flags-and-probes-2026-11-06.md](#386-flags-callback-release-and-scheduling-2026-11-06).


## 2026-11-06 — Approved measured append and direct branch traversal

The user approved exactly `func (s *Stream) AppendMeasured(ins Instruction,
size int, modified FlagMask)` in package machine, plus compiler integration,
before the method was exported. It records cached size/mask/writer data with
no target callbacks, invalidates changed facts, preserves the others/aliases,
and establishes no arithmetic provenance for BindFlagValue. Full-state copying
was rejected because fragment value IDs and aliases belong to separate contexts.

Direct control lowering captures measurements before its source Stream expires,
using one scratch uint per instruction with budget/history/poison/decay coverage.
Finished Units retain no source Stream and packed/located instruction sizes stay
56/136 B on 64-bit hosts and 52/88 B on 32-bit hosts. An all-fragment prototype
regressed a short 386 chain1000 sample 6.9% against branch-only, so single-fragment
functions keep ordinary append. Online records after stream rewind and also
keeps ordinary append; its stopped port was not resumed. Rewrites and comparison
blinding remeasure. POWER can report auxiliary CR writers through FlagEffect
with zero ModifiedFlagsAt: a dedicated regression requires fallback so the
union-of-effects FlagsClobbered summary is preserved. Aggregate corpus identity
alone would not establish that isolated-writer contract.

Branch compaction follows linear/unconditional paths directly and queues only
alternatives, keeping all checks and failure behavior. New graph/fallthrough
tests and 20,000 deterministic generated machine streams preserve outputs,
labels, caches and errors. All 62,208 frozen compiler outcomes remain identical.
Full root/backend suites pass on Go 1.26.9/1.27.2, full compile/irconform/machine
scratch-poison checks pass, and actual 386 QEMU machine/compiler tests pass with
the loader prefix inherited by subprocesses. Vet and whitespace checks pass.

Core-5/GOMAXPROCS=1 Go-1.27.2 alternating initial/branch-only/final measurements
show combined loop-kernel reductions of 1.8-2.3% arm64, 2.1-6.5% amd64,
5.6-10.3% 386, 1.4-3.6% RISC-V, 2.7-4.7% LoongArch and 4.7-15.4% POWER.
Tiny/large-straight-line controls are near neutral within variation. The longer
386 chain control is 5.641 ms initial, 5.639 ms branch-only and 5.571 ms final.
Held-Unit deltas across six targets are -17.4 to +8.0 B/unit, consistent with
noise. The report records raw-trial protocols and limits; no other-engine
comparison table was refreshed. TODO now has 21 original closures and ten open
entries. See [todo-measured-append-2026-11-06.md](#measured-fragment-append-and-branch-traversal-2026-11-06) for implementation and evidence.


## 2026-11-06 — Approved arm64 LSE selection and CAS liveness

The user approved the three arm64 declarations and both-tier integration:
ByteAssembler.WithCPU(abi.ResolvedCPU) *ByteAssembler,
TextAssembler.WithCPU(abi.ResolvedCPU) *TextAssembler and
PhysicalSizeWithCPU(machine.Instruction, abi.StackPractice, abi.ResolvedCPU,
int) int. Approval preceded export. The zero token retains baseline forms;
foreign profiles panic before mutation, text validation follows profile changes
and Reset keeps the selection. Both tiers now emit and size under one profile,
including rebinding reused baseline encoders/sizers. Optimized fixed sizing
callbacks avoid a closure per fragment; private facts preserve NZCV across
selected LSE atomics and implicit-register reports follow the chosen expansion.

The baseline CAS invalidation mask is conservative for LSE and cannot be used
as a definite overwrite. The old elider and loop fuser could remove a needed
flag producer before LSE CAS. Both regressions fail before the guards; native
controls with just the old elider or just the old fuser return 9 instead of 7.
The existing raw LSE execution layer never ran those passes and missed the bug
class. Correctly measured CAS size distinguishes exclusive (24 B) from LSE
(8 B); unknown forms are conservative. This preserves baseline optimizations
without a fourth public CPU-aware flag API or hidden instruction fields.
Compiler/private facts retain the exact selected-profile behavior; public
baseline flag queries retain their conservative contract.

Public-profile tests cover all operations, widths and both stack practices at
both tiers; native execution covers both profiles/tiers, neighbouring bytes,
old results and CAS success/failure. Native arithmetic/branch flags across CAS
are checked through the selected compiler path. An atomic/literal/branch test
passes on Go 1.26.9 and 1.27.2. Full root/backend suites on both versions,
compile/irconform/machine/arm64 scratch poison, all documented/mutated LSE forms,
actual 386 machine/portable CPU tests, vet and whitespace checks pass. All
62,208 frozen baseline-profile compiler outcomes match the prior tree.

Matched core-5/GOMAXPROCS=1 Go-1.27.2 non-atomic compile controls are roughly
neutral on explicit baseline profiles (-1.1% to +0.8%) and +0.1% to +2.8% with
LSE-aware callbacks. This small cost was retained for correct per-profile flag
accounting; no other-engine table or runtime-speed claim was refreshed. A
scratch-only pointer-based first selection pass had mostly sub-1% mixed effects
and was not retained from limited short-run evidence. The broad compile-time
comparison remains open. TODO now has 22 closures and nine open original items.
See [todo-arm64-lse-2026-11-06.md](#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06) for implementation and the raw-trial protocol.


## 2026-11-06 — Approved stream masks and 386 fact-query avoidance

The user approved exactly `func ModifiedFlags(ins machine.Instruction)
machine.FlagMask` in package i386 and an additional StreamOptions field
`ModifiedFlags func(Instruction) FlagMask`, plus compiler integration, before
production export. The prior private helper was renamed outright, with no
compatibility wrapper. Full FlagFacts remains independent. Both ordinary and
workspace compiler streams receive the optional callback; only i386 enables it.

With full facts, the callback must match their Modified mask; zero skips the
full callback without losing prior facts or aliases. Nonzero effects still
produce bindable provenance. Mask and layout queries use the callback directly.
Without full facts, it tracks masks without legacy arithmetic inference. Nil
keeps prior behavior. Exact/legacy/union behavior, callback rebind-to-nil and
AppendMeasured bypass are covered. The fragment cache's auxiliary-writer check
also handles mask-only configurations, so a zero tracked mask does not erase a
legacy union-only clobber. No validation was removed and no metadata arena added.

Full root/backend suites pass on Go 1.26.9/1.27.2, full compile/irconform and
machine/i386 poison suites pass, all 62,208 frozen outcomes match, and actual
386 QEMU machine/encoder/compiler flag/overflow checks pass. The independent
mask/facts matrix remains intact; 4,096 seeded stream snapshots match including
provenance, aliases, sizes, masks and writer summaries. Vet/whitespace checks pass.

Core-5/GOMAXPROCS=1 Go-1.27.2 alternating five-by-180-ms controls improve 386 loop
kernels about 0.6-1.5%. The short paired chain1000 sample regressed 3.8%; eight
alternating 700-ms trials instead give 5.593 ms before and
5.526 ms after. Keep that sample-length sensitivity explicit rather
than claim a universal large-chain win. Other targets show small mixed effects.
The test-only AppendMeasured shortcut was replaced by tests of the actual option;
its microbenchmark was not treated as compiler evidence. The broader compile-time
comparison stays open. TODO now has 23 closures and eight open original items.
See [todo-stream-masks-2026-11-06.md](#stream-masks-and-the-386-callback-2026-11-06) for contracts, measurements and test logs.


## 2026-11-06 — Approved POWER10 byte-reversal opcodes

The user approved exact package ppc64 declarations Brd Opcode=127,
Brw Opcode=128 and Brh Opcode=129 and both-tier integration before export.
The private prototype names were replaced outright. Existing emitter CPU
plumbing already covers both tiers' sizing and expansion, so additional
assembler/profile APIs were unnecessary. POWER8/9 keep their old sequences;
POWER10 uses one instruction for 64 bits and two for 16/32 bits, writing only
the result register and preserving CR/XER. Operand acceptance is unchanged.

A single Brw/Brh was rejected for portable narrow reversal: those instructions
reverse every register lane, so nonzero upper input bits survive. A following
non-record Rldicl enforces zero extension. Raw lane tests and portable tests
with dirty upper bits cover different contracts; normal narrowed compiler
inputs alone would not establish the raw operation's semantics. LLVM 19
independently confirms all three encodings.

Full Go 1.26.9/1.27.2 root/backend suites, final exported-API checks, documented
forms, focused poison and vet pass. POWER10 QEMU passes the full ppc64 target
suite and 37,632 reversal calls across raw lane, portable and both-tier paths;
POWER8/9 fallback probes pass. All 62,208 frozen baseline outcomes match.
Exact 64-bit expansion size drops from 36 to 4 bytes; no real-hardware runtime
performance claim is made. TODO now has 24 closures and seven remaining
original entries. See [todo-power10-reverse-2026-11-06.md](#power10-byte-reversal-completion-2026-11-06) for evidence.


## 2026-11-06 — TODO sweep completion reports

At the user's request, folded the ten standalone completion/status reports
into this entry and redirected their references here. Earlier journal entries
are retained; only their report references were redirected. API proposals stay
separate. Each report below retains its original evidence, measurement context
and interim counts. The final status audit records 24 of the original 31 items
closed and seven remaining; TODO.md is the active work list. Earlier reports'
remaining-item tables are historical snapshots, not additional follow-ups.

- [TODO sweep (2026-11-06)](#todo-sweep-2026-11-06)
- [TODO continuation (2026-11-06)](#todo-continuation-2026-11-06)
- [Go target sets and shared predicates (2026-11-06)](#go-target-sets-and-shared-predicates-2026-11-06)
- [32-bit JIT comparison kernels (2026-11-06)](#32-bit-jit-comparison-kernels-2026-11-06)
- [386 flags, callback release and scheduling (2026-11-06)](#386-flags-callback-release-and-scheduling-2026-11-06)
- [Measured fragment append and branch traversal (2026-11-06)](#measured-fragment-append-and-branch-traversal-2026-11-06)
- [arm64 LSE CPU profiles and flag liveness (2026-11-06)](#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06)
- [Stream masks and the 386 callback (2026-11-06)](#stream-masks-and-the-386-callback-2026-11-06)
- [POWER10 byte reversal completion (2026-11-06)](#power10-byte-reversal-completion-2026-11-06)
- [Final TODO status audit (2026-11-06)](#final-todo-status-audit-2026-11-06)

### TODO sweep (2026-11-06)

The sweep began with 31 unchecked entries. Nine are now checked: seven
implementation fixes and two contract/ownership investigations. Twenty-two
remain open. No production exported identifier or signature changed, and no
validation pass was removed. Work started on November 5 and finished after
midnight in Asia/Tokyo.

#### Resolved entries

| Entry | Resolution and evidence |
| --- | --- |
| amd64 size-plan construction | Shift, BMI2 shift, signed/unsigned high multiply and carry plans use shared byte appenders; listing text and its arguments are constructed only for text assembly. |
| i386 listing argument boxing | Split expansion emission from description at the call sites, including SSE helpers; shift plans also omit instruction text on byte/size paths. Private labels remain available for branch resolution. |
| LoongArch listing argument boxing | Split word emission from description. Size-only visitors skip argument construction; the existing size-query test now requires zero allocations. ByteAssembler still retains descriptions for its Text method. |
| Baseline register names | arm64, riscv64, loong64 and ppc64 use constant name tables. |
| Preserved-register retries with literals | Inspect resolved writes before creating owned physical output even with pending literals. Retain the finished-pool check for any additional writes. |
| Packed PC/slot widths | Signed 32-bit inline fields reduce packedInsn from 64 to 56 bytes on 64-bit hosts. Full-width outliers share the instruction's existing side-table entry; 32-bit-host layout stays 52 bytes. Existing exhaustive round-trip and mutation tests plus explicit wide/compact transition tests cover the change. |
| 386 cross-compilation call targets | Reproduced the rejected two-word callee on arm64. Selection now narrows the address to 32 bits while preserving native values' process-width semantics and 64-bit argument layout. Constant/parameter and straight-line/control cases pass at both tiers. |
| Raw register 31/R0 contract | Already documented in arm64 and ppc64 FORMS.md: register 31 means SP/XZR by field and is excluded from allocation; POWER RA=R0 means literal zero. Existing form/encoding checks pass. |
| Stale Stream handles | Workspace Reset/Rewind/Release explicitly expire leases. Every emitter lease gets a current stream; fragment instructions and flag snapshots are detached before reuse. Normal and poison ownership/retry/reuse tests pass. No live compiler handle crossing a lease boundary was found; history/regrowth fixes alone were not used to close the finding. |

#### Allocation and timing measurements

Go 1.27.2, linux/arm64 on the Cortex-X925 host. Size-query measurements used
1,000 AllocsPerRun repetitions with GOMAXPROCS=1 on core 5. The before build
used a Go overlay of the original production files from HEAD; the after
build used the working tree. Each row retained its original encoded size.

| Size query | Bytes | Allocations before | After |
| --- | ---: | ---: | ---: |
| amd64 arithmetic-right variable shift, 16 bits | 32 | 36 | 14 |
| amd64 unsigned high multiply, 16 bits | 11 | 13 | 6 |
| amd64 signed high multiply, 16 bits | 20 | 22 | 9 |
| amd64 carry from operands | 12 | 20 | 7 |
| i386 arithmetic-right variable shift, 64 bits | 53 | 61 | 28 |
| i386 unsigned divide, 32 bits | 12 | 25 | 14 |
| loong64 large constant | 16 | 10 | 0 |

Five alternating before/after rounds, GOMAXPROCS=1 on core 5, 200 ms per
benchmark. These are local compiler benchmarks, not a refresh of the JIT
comparison table. Timing differences are small; they do not establish a
broad speed improvement or close the Cranelift comparison TODO.

| Benchmark | Before ns/op (median) | After | Before B/op (median) | After |
| --- | ---: | ---: | ---: | ---: |
| Baseline Lower chain1000 | 178,331 | 177,551 | 105,006 | 105,001 |
| Baseline Lower tiny | 1,025 | 1,020 | 2,072 | 2,072 |
| Prepare small | 31,570 | 31,394 | 9,337 | 9,081 |
| Prepare chain | 3,220,970 | 3,175,325 | 891,314 | 822,713 |
| Prepare pressure | 4,503,850 | 4,493,417 | 1,329,450 | 1,239,330 |
| Prepare fp | 7,592,110 | 7,638,140 | 2,611,120 | 2,561,970 |

#### Remaining entries

These remain unchecked in TODO.md. Ordinary compiler work is still queued;
it is not all blocked on approval or unavailable hardware.

| Entry | Current disposition |
| --- | --- |
| F22 module publication | Root still requires unpublished backend v0.0.0 with a local replace. Publish/tag backend and choose the release version before changing root go.mod; no release was published. |
| L11 purego release | Upstream v0.11.3 is available, with a 386 alignment release note. Existing evidence says v0.11.2 fails the POWER V20 callback probe while the pin passes. Keep the pin until the candidate passes a fresh PPC64LE probe. [Release](https://github.com/ebitengine/purego/releases/tag/v0.11.3). |
| Optimized compile-time gap | Historical comparison remains a performance objective; the small local results above do not replace a matched comparison run. |
| AppendMeasured | Needs public API approval and a precise flag-fact invalidation contract, not just a cached size. |
| Threaded-program validation | Keep the correctness check; removing it is an explicit user decision. |
| i386 mask-only flag query | Still needs an approved public query so compile can avoid the full FlagState result. |
| Vector legalizer output capacity/pool budget | Global legalizedCode remains outside compileScratch accounting and loses reuse above 4 MiB. A preallocation estimate must cover native splitting, unpacking, scalar fallback and stack zeroing without excessive reservation. |
| Online 386 byte-store spill | Remains in the separately stopped Online allocation port. This sweep does not resume that port or add its proposed occupancy API. |
| StackNoUse paired overflow flags | Remains open. The fast branch trial currently requires zero workspace; changing that acceptance condition needs coverage of paired exports and workspace saves. |
| Duplicate narrowings | Still an optimization follow-up across amd64/ppc64/loong64/riscv64. The SETcc expansion's MOVZX itself remains necessary to define the full result. |
| 32-bit jitbench kernels | Remains benchmark design work: all engines must use matching 32-bit semantics before comparing 386 to 64-bit hosts. |
| arm64 LSE selection | CPU-aware assemblers and sizing still require API approval. |
| POWER10 byte reversal | Exported concrete POWER opcodes and CPU gating still require API approval. |
| Select/Var Go call targets | Fixed-target provenance restrictions remain. Relaxing them needs proof that every possible target is an allowed ordinary Go entry. |
| Predicate DAG sharing | Expanded-node budget remains the protection; shared-node lowering is still unimplemented. |
| Sibling-scope spill reuse | Previously rejected because it changes homes, lifetimes and listings. Kept open without reversing that decision. |
| One POWER literal base | Still needs an allocated base surviving calls while preserving managed LR/frame rules. |
| Real POWER/LoongArch cache publication | Still needs hardware evidence. QEMU cannot establish cache coherence. |
| LoongArch Pinner panic | Still a single unreproduced QEMU observation; no fix or emulator attribution is claimed. |
| Archived POWER roadmap | Archive already declares its statuses historical. Current native narrow memory and scalar FP do not complete the broader requirements. C allocation still names r3-r10; managed growth/maps, wider ABI shapes, callback acceptance, branch reach and OS ports need individual checks. |
| Pressure-aware DAG scheduling | Selector still uses an iterative dependency walk with folding decisions. A scheduling experiment must preserve effects/scopes and measure spills for both chain and pressure; no replacement or Online-port restart was attempted. |
| RISC-V/LoongArch prologue signal window | Keep the tested RA-before-SP order. A signal on a foreign C thread between those instructions can overwrite memory below its old SP. Choosing that tradeoff or a context-aware C-frame order remains a user decision; no prologue order changed. |

The existing API proposals can be reviewed separately before implementation:

```go
// package machine (proposal already recorded in TODO.md)
func (s *Stream) AppendMeasured(ins Instruction, size int, modified FlagMask)

// package i386 (proposed mask-only query)
func ModifiedFlags(ins machine.Instruction) machine.FlagMask

// package arm64 (CPU-aware encoding and sizing)
func (e *ByteAssembler) WithCPU(profile abi.ResolvedCPU) *ByteAssembler
func (e *TextAssembler) WithCPU(profile abi.ResolvedCPU) *TextAssembler
func PhysicalSizeWithCPU(ins machine.Instruction, stack abi.StackPractice, profile abi.ResolvedCPU, goHomes int) int
```

POWER10 concrete opcode names/values need a separate API proposal. None of
these proposed identifiers was added by this sweep.

#### Verification and limits

- Root and nested backend go test ./... suites pass on linux/arm64.
- Root and backend go vet ./... pass.
- Focused compile scratch-poison tests cover ownership, recurring demand,
  retries, packed output and the cross-386 call regression. Backend machine
  and target tests also pass with scratch poison.
- A frozen set of 2,592 workload/irconform programs was replayed at both tiers
  across six targets: 31,104 outcomes. All 31,077 previously successful
  listings and reports match exactly. Of 27 previous errors, 26 remain
  unchanged; the optimized 386 calls workload now succeeds.
- The new cross-386 regression fails before the fix on the 64-bit host and
  passes after it. Both amd64 encoder and 386 compiler test binaries
  cross-build. Local QEMU execution could not start because the x86 ELF
  loaders are absent; no x86 execution result is claimed.
- No hardware-cache acceptance, new POWER roadmap acceptance, dependency
  upgrade or refreshed comparison against other JITs is claimed.

Reproducible scripts, original-file overlay, frozen input corpus, per-outcome
hashes and logs are under
`.agents-workspace/tmp/todo-sweep-20261105/`. The workspace used a private Go
build cache there after a shared-cache entry proved read-only.

The [same-day continuation](#todo-continuation-2026-11-06) closed three
further entries and resolved the x86 execution limitation above by obtaining
isolated QEMU sysroots. It records the completed x86 conformance/encoder
execution checks and the updated count of 19 remaining entries.

### TODO continuation (2026-11-06)

Closed three more entries after the [first sweep](#todo-sweep-2026-11-06):
vector-legalizer output capacity, duplicate narrowings, and 386 paired
StackNoUse overflow flags. Of the original 31 entries, 12 are now closed and
19 remain in TODO.md. No production exported API changed, no validation was
removed and the stopped Online allocation port was not resumed.

#### Owned vector-legalizer output

The legalizer reserves instruction storage from a bounded operation count:
native 128-bit pieces, scalar fallbacks, lazy extraction counted once per
input, repacking, variable operations, byte memory expansion and stack
zeroing. The unused boundary table supplies the temporary extraction marks;
normal lowering overwrites every mark with the actual boundary. The estimate
is capped at the existing legalization budget and does not change validation
or the budget's error behavior.

The independent global instruction-buffer pool is removed. Its buffers over
4 MiB were never reused, and even recurring scalar SHA-256 kept regrowing
them. Output is owned from the start; conservative excess capacity above
max(64 instructions, one quarter of the result) is compacted. Capacity tests
watch the backing array during emission, so final compaction cannot hide
growth. Cases cover native/scalar vectors, shuffles, widening, masks, lane
access, variables, fallback memory and stack zeroing across six targets.

#### Normalization and flag provenance

The optimized emitter skips an additional mask after a proven complete
zero-extending expansion: variable-count operations and boolean compares on
64-bit targets, native 32-bit x86/ARM writes, masked POWER immediate rotates
and an existing narrowing. A comparison's SETcc retains the first MOVZX that
defines the complete result. Raw RISC-V/LoongArch immediate word rotations
may sign-extend and remain outside the proof.

Skipping a word mask must retain word-width sign/carry/overflow provenance.
Initially using the register's 64-bit width lost those facts. Existing
TestOverflowBranchReadsFlag, TestNativeArithmeticPredicateFlags and
TestSignedArithmeticFlagsAcrossWidening caught the resulting extra compares
and lost overflow branches. Alias facts at the word width on 64-bit targets;
keep the 386 register-image-width convention. The new
TestNarrowedExpansionsDoNotRepeatMasks fails on the before build and verifies
both mask counts and native arithmetic against Go, including dirty incoming
high bits and saturating shift counts.

#### Paired 386 overflow without a platform frame

The fast branch trial previously required zero workspace. A 386 pair can need
workspace even when the branch consumes only its arithmetic flags. Accept
that case under StackNoUse, carry reserved slots into the trial, and use the
ordinary fragment workspace accounting. The predicate must still be fully
decided by flags; hardened paired cases keep their checked fallback.

The old platform-only test exclusion is removed. TestI386FlagListings fails
before the fix and now finds JO/JNO after the high-word ADC/SBB. The native
overflow differential also covers 64-bit ADD/SUB with exact signed arithmetic
at both tiers, as a branch and as a predicate value. These cases execute under
QEMU 386, not merely as cross-target listings.

#### Measurements

Go 1.27.2, Cortex-X925 core 5, GOMAXPROCS=1. The capacity change was measured
separately from mask removal, using five alternating before/after rounds and
200 ms per benchmark. This is a local compiler measurement; the comparison
tables against other JIT engines were not refreshed.

| Prepare workload | Before ns/op (median) | Capacity change | Before B/op (median) | Capacity change |
| --- | ---: | ---: | ---: | ---: |
| vectors | 4,599,196 | 4,574,100 | 3,875,777 | 3,846,850 |
| sha256-scalar | 23,045,459 | 17,599,975 | 62,600,812 | 15,136,684 |
| sha256-simd | 1,664,804 | 1,687,636 | 1,370,760 | 1,367,505 |

Scalar SHA-256 allocates about 76% less and its median compile time falls
about 24%. The native vector/SIMD timing changes are small and do not
establish a speed change.

Held-result measurements compare the before tree with all continuation
changes, with 16 Units sharing one source/Target, two GCs before each reading,
three alternating rounds and fresh processes per workload:

| Workload | Before retained bytes/Unit (median) | After |
| --- | ---: | ---: |
| vectors | 2,034,834 | 2,034,835 |
| sha256-scalar | 8,017,315 | 7,443,872 |
| sha256-simd | 752,099 | 752,102 |

The few-byte differences in the native rows are noise. The tested held
results do not regress; scalar SHA-256 retains about 7% less.

The frozen set of 2,592 programs was replayed on six targets, both tiers and
both stack practices: 62,208 outcomes, of which 529 changed. Acceptance and
all baseline-tier outputs are unchanged. No previously successful program
grows. Aggregate reported code size falls by 31,696 bytes across the changed
outcomes (the same source appears in multiple configurations):

| Target | Changed outcomes | Code bytes saved |
| --- | ---: | ---: |
| 386 | 2 | 444 |
| amd64 | 266 | 9,828 |
| arm64 | 135 | 832 |
| riscv64 | 21 | 216 |
| loong64 | 21 | 72 |
| ppc64le | 84 | 20,304 |

#### Verification

- Full native root suite and go vet ./... pass.
- Root/compiler/irconform suites pass with nyanjit_scratch_poison.
- 386 and amd64 QEMU conformance suites pass, including the native, vectors-off,
  baseline CPU and baseline tier configurations.
- Complete i386 and amd64 encoder package suites pass under QEMU.
- Focused QEMU root/compiler suites pass for overflow, arithmetic flag reuse,
  narrowing, packed physical output and the earlier 386 call-width fix.
- The narrowing and paired-overflow listing regressions fail on their before
  builds; the existing arithmetic-flag tests retain their assertions.

The first sweep's missing-loader limitation is resolved. Debian libc
2.41-12+deb13u4 packages for i386/amd64 were downloaded from the public Debian
mirror and unpacked only into the scratch directory. The host installation
and other projects' containers were not changed. This remains emulation
evidence; the POWER/LoongArch hardware-cache TODO is unchanged.

Sources, the before overlay, benchmark binaries, frozen comparison outputs,
QEMU sysroots and logs are under
`.agents-workspace/tmp/todo-continue-20261106/`. The first sweep's frozen
input corpus and private Go build cache were reused. Existing journal
sections were preserved; findings were appended in a new entry.

### Go target sets and shared predicates (2026-11-06)

Closed two more entries after the previous continuation: fixed Go-call target
sets through Select and mutable Vars, and shared predicate lowering. Of the
original 31 entries, 14 are closed and 17 remain. No production exported
identifier or signature changed.

#### Finite Go-call target sets

Both tiers use one iterative provenance proof. It follows constants/symbols,
native-width casts, both Select alternatives, and every initializer/assignment
of scalar Vars. Mutable captures and loop assignments are included. The
optimized proof reads the validated, symbol-bound source before promotion and
threading: a valid loop snapshot can become a label parameter during those
rewrites, whose incidental shape cannot establish source provenance. Keeping
proof on the rewritten graph was rejected after the loop test exposed that
boundary. Home-pinning/allocation policy is unchanged.

The proof is deliberately flow-insensitive: an unreachable bad alternative or
a dynamic assignment after the last call still rejects the template. Native
parameter, memory, arithmetic, narrowing and label-parameter sources remain
invalid. Every candidate is retained for Bind-time exact-entry validation;
zero, an interior address, a generated entry and execution bridges remain
invalid even if never selected. Assignment cycles cannot establish an empty
proof: a Var initializer must precede its declaration. Shared provenance nodes
are visited once across all call sites (8,192-node/8,192-call regression).

#### Shared predicate decisions

Both tiers can turn a shared predicate into a reduced ordered binary decision
diagram. Unique comparison identities define variables in first-appearance
order. Each reachable decision emits one block; constant results emit no
comparison. Comparisons operate on already evaluated immutable snapshots.
The planner is iterative and budgets all apply visits (65,536), including
memo hits, then falls back without changing acceptance. It is used only for
actual sharing and fewer reachable comparisons than the expanded expression.
The existing 16,384 expanded-node IR limit remains in force.

Multi-block optimized graphs keep flag-only fragments on the old lowering
path, since those fragments can omit materialized operands. Shared blocks
clear their incoming flag facts; a one-decision reduction can consume the
original arithmetic/float flags. Baseline clears compare-fusion facts for
its shared graph. Internal labels use the usual hardening barriers. Expanded
trees and exhausted plans retain their original lowering.

#### Measurements

Go 1.27.2, Cortex-X925 core 5, GOMAXPROCS=1; five alternating before/after
runs, 150 ms per benchmark. Medians for one comparison used 1,024 times:

| Tier | Before ns/op | After ns/op | Before B/op | After B/op |
| --- | ---: | ---: | ---: | ---: |
| Optimized | 547,865 | 16,541 | 189,445 | 11,912 |
| Baseline | 68,330 | 17,147 | 73,710 | 4,032 |

Single-comparison medians stayed essentially unchanged: optimized 9,890 to
9,781 ns/op (4,314 B/op), baseline 1,566 to 1,574 ns/op (2,152 B/op).
The repeated graph's code previously occupied 8-60 KB depending on target
and tier; it now has the same size as the single comparison on all six
targets. Tests allow a small layout difference rather than matching exact
instruction bytes.

#### Validation

- Full native root-module tests and go vet pass; compiler/conformance tests
  also pass with scratch poisoning.
- Fixed Go-target choice tests fail on the before implementation. Shared
  predicate code-size tests fail before the graph lowering on all six targets
  and both tiers.
- 500 deterministic random predicate DAGs compare reduced-plan truth tables
  against a separate expression interpreter for all 64 input assignments.
  Dedicated tests cover the apply work budget, 13-level repeated sharing,
  constants, hardening, wide integer, float and arithmetic-overflow cases.
- The frozen 2,592-program corpus spans six targets, both tiers and two stack
  practices (62,208 outcomes): acceptance, listings and reports are identical.
  The JSON corpus cannot preserve pointer sharing; dedicated DAG tests supply
  that coverage.
- Native arm64 and QEMU amd64, 386, RISC-V, LoongArch and POWER10 execute
  the new managed-call/provenance and predicate regressions.

Scratch sources, overlays, benchmark binaries and logs are under
`.agents-workspace/tmp/todo-third-20261106/`. QEMU uses Debian libc sysroots
extracted there; no host libraries were installed. Engine comparison tables
were not refreshed by these local Go benchmarks.

### 32-bit JIT comparison kernels (2026-11-06)

Closed the 32-bit jitbench-kernel TODO. Of the original 31 sweep entries,
15 are now closed and 16 remain. Those remaining entries require actual
engineering, API/contract decisions, release/dependency validation or hardware
access; they were not checked off as completed work.

All four harnesses accept BITS=32 for integer parameters, results, constants
and mutable state. Rows have an .i32 suffix, including cross-compile output
and Cranelift dumps; summarize.awk keeps the widths separate. TPDE's runner
passes BITS into its container. The foreign-engine runners rebuild changed
sources rather than silently invoking an older cached binary. No production
exported identifier or signature changed.

The FP polynomial remains binary64; its counter/count are 32-bit. Arithmetic
wraps at the chosen integer width. Collatz32 uses 10,000 as its argument on
every engine, because the 100,000-input trajectory can exceed 32 bits. A Go
reference scan verifies its maximum intermediate is 27,114,424. Other kernel
arguments stay unchanged. Default mode remains 64-bit; sljit requires a
64-bit host for that mode. NyanJIT uses typed execution.Words and CallPair
so a native 386 harness can pass and collect 64-bit values correctly too.

#### Validation

Short-budget, one-kernel-per-process runs on core 5 check correctness, not
comparative speed. All variants agree:

| Kernel | Result |
| --- | ---: |
| tiny.i32 | 7 |
| chain100.i32 | 1,961,941,501 |
| chain1000.i32 | 1,698,178,177 |
| loop.i32 | 1,598,284,224 |
| pressure.i32 | 1,385,708,159 |
| collatz.i32 | 849,666 |
| fp.i32 | 999,999 |

There are 49 matching rows: NyanJIT baseline/optimized (14), sljit (7),
Cranelift speed/fast with verifier enabled (14), TPDE alloca/SSA (14).
Cranelift/TPDE engine versions are unchanged. TPDE ran in a new named,
CPU-pinned, --rm container, with a scratch copy of its build and a new
nyanjit-bench-tpde-i32:20261106 image because the earlier local image was absent.
Pre-existing build directories and other projects' containers were untouched.

New Go differential tests run every kernel at 32/64 bits and both tiers
against independent arithmetic/control-flow references. They cover wrapping,
high-bit inputs and logical shifts, and pass natively and under QEMU 386.
All 32-bit kernels cross-compile for 386. Comparing the before/after default
NyanJIT kernels gives seven identical sealed-IR snapshots and 84 identical
listing/report pairs across six targets and both tiers. Full root tests,
go vet, C compilation and shell syntax checks pass.

The smoke timings were taken during build activity and are not performance
results. README's comparison tables are unchanged. See
instrument/jitbench/README.md for BITS=32 use. Scratch binaries, source copies,
logs and smoke tables are under
.agents-workspace/tmp/todo-bench32-20261106/.

### 386 flags, callback release and scheduling (2026-11-06)

Closed three more original sweep entries: the purego pseudo-version upgrade,
the inactive Online-port byte-register follow-up, and the pressure-aware
scheduling investigation. Of the original 31 entries, 20 are closed and 11
remain. A private 386 flag-mask optimization also reduces unnecessary work
within the encoder; the public stream mask-query proposal remains open.
No production exported identifier or signature changed. No commit or release
of NyanJIT was made.

#### Tagged dependency and callback regression

All four module requirements and checksum files now select the tagged
prerelease v0.12.0-alpha.2, replacing the alpha.1 development pseudo-version.
The candidate's go.mod requires Go 1.25, so NyanJIT's Go 1.26 minimum stays.
The [stable v0.11.3 release](https://github.com/ebitengine/purego/releases/tag/v0.11.3)
failed the fresh POWER V20 probe, despite its 386 alignment fix. Checking
current upstream tags also found
[v0.12.0-alpha.2](https://github.com/ebitengine/purego/tree/v0.12.0-alpha.2),
which passed. The verified module sum is
h1:Ud79qNQcoEo9eML7wGvKlng7ttq5L3nQsYmL/lJWsAY=.

TestPPC64ForeignCallbackPreservesVector is now a repository regression. A
small C-ABI machine-code function holds a 128-bit pattern in V20 across a
registered Go callback. That callback invokes a Go-ABI leaf which deliberately
clears V20. The test checks all 128 bits after the callback and preserves
its own caller's vector register and LR. It needs no C compiler and exposes
what an ordinary Go arithmetic callback does not: actual nonvolatile-vector
clobbering. The test fails on v0.11.3 and passes on the previous pin and alpha.2.

Validation includes native root/backend suites on Go 1.26.9 and 1.27.2;
focused compiler callback, stack-growth, reentry and execution/float/foreign
checks on QEMU 386, amd64, RISC-V, LoongArch and POWER; POWER no-cgo checks on
both Go versions; and POWER cgo tests plus the entire e2e/ppc64cgo module on
both versions. The latter uses a real cross-compiled C shared library and
C-thread callbacks, in a new named CPU-pinned --rm container. Existing host
libraries and other projects' containers were untouched.

The host's amd64 QEMU 8.2.2 crashes internally on TestBindAllCallsEachCode with
both the old pin and alpha.2. An identical alpha.2 test binary passes this
case and all selected foreign/float checks under Debian QEMU 10.0.13 in a
container. This is an emulator/environment control, not evidence of a new
dependency regression or a specific QEMU patch. The ordinary compiler
callback regressions also pass on the host emulator. Hardware cache-publication
validation remains a separate open requirement.

#### Private 386 flag masks

The encoder's dead-flag pass and existing FlagEffect API now call private
modifiedFlags instead of constructing a full FlagState only to read Modified.
The detailed FlagFacts path stays unchanged. The private helper shares the
form table and preserved/shift/atomic/conversion rules; an exhaustive matrix
compares its exact mask with the independently maintained full facts.
Legacy/inexact stream checks remain in the elider, including carry and OF
liveness. A public mask callback for cross-package stream queries still
requires API design/approval; this change does not claim to eliminate full
state returns when a stream needs provenance.

Two attempted helper layouts centralized the full-fact dispatch as well.
Microbenchmarks exposed an extra-call regression for rotations, and compiler
measurements favored leaving the full-fact path intact. Only the private
query helper and its call sites were kept. Functional tests alone cannot
catch this cost regression.

Go 1.27.2, Cortex-X925 core 5, GOMAXPROCS=1; five alternating before/after
runs, 150 ms per case. Median FlagEffect query times:

| Form | Before ns/op | After ns/op |
| --- | ---: | ---: |
| Move | 5.509 | 4.176 |
| Add | 19.690 | 7.093 |
| Preserved add | 40.270 | 40.670 |
| Rotate | 6.522 | 6.764 |

The add query improves substantially; preserved/rotate differences are small.
Local optimized 386 cross-compilation medians, using the same default 64-bit
kernels before/after (paired on 386), are:

| Kernel | Before ns/op | After ns/op |
| --- | ---: | ---: |
| tiny | 6,112 | 6,097 |
| chain1000 | 6,257,444 | 6,034,108 |
| loop | 51,744 | 51,658 |
| pressure | 268,730 | 270,418 |
| collatz | 93,457 | 93,273 |
| fp | 90,196 | 89,873 |

Most end-to-end differences are small. These local measurements do not close
the broader optimized-tier comparison goal or refresh README's engine tables.

For the flag change, before/after full facts and FlagEffect match over
2,156,544 instruction combinations. The frozen 62,208-outcome corpus has
identical acceptance, listings and reports. Native tests, full QEMU 386
encoder/machine suites, scratch-poison compiler/conformance tests and vet
pass. The dependency upgrade received the additional runtime checks above.

#### Scheduling investigation

The current selector schedules effect/scope roots in source order, then
walks dependencies with an explicit stack. Folding and temporary numbering
are intertwined with that walk. Two scratch overlays tested preferring the
higher tree-pressure operand at the generic integer-binary fallback, after
folding: a plain tree estimate and a variant limited to closed trees whose
computed dependencies have no external users. Neither changed operand roles.
No production scheduling code was changed.

The frozen 2,592-program corpus plus six chain/pressure programs at sizes
1,000, 4,000 and 8,000 spans six targets and two stack practices: 31,176
outcomes, including 19,047 successful lowerings and unchanged acceptance.
Instruction value IDs preserve shared DAG dependencies in this JSON corpus.
The tree-priority variant changed 123 successful outcomes: 76 smaller and
37 larger bodies, net +552 bytes, +180 spill instructions and +24 reloads.
It increased storage in 26 outcomes. Closed-tree gating changed none of the
measured outputs. These are code-quality screening results for the tested
heuristics; they do not establish a useful replacement policy.

Retain the current schedule. Any future replacement must model shared live
frontiers, selected register groups/banks and fixed/tied constraints, preserve
folding and effect/scope boundaries, and pass compile-cost and code-quality
gates. The original investigation is complete; the broader compile-performance
objective remains open. The stopped Online allocator port was not resumed.

#### Inactive Online item and artifacts

The byte-register spill item is specific to
NYANJIT_INTERNAL_ONLINE_ALLOCATION=1, the port stopped after exceeding its
compile-cost gate. The default direct Residency walk already uses a free
byte register before borrowing through a spill. Existing byte preference and
store tests pass natively and under QEMU 386. Close the inactive-port follow-up
under that earlier stop decision. The previous status-audit row describing
it as active-path work was incorrect and is corrected.

Sources, candidate module caches, overlays, before/after snapshots,
benchmark/test binaries and logs are under
.agents-workspace/tmp/todo-fourth-20261106/. Tests use its private module cache
and the previous todo-sweep-20261105 Go cache/temp directory. Explicit Go 1.26
commands also set GOROOT and PATH to the 1.26.9 toolchain, since the host's
GOROOT otherwise selects 1.27.2. Only temporary, named containers were used;
no host package installation or unrelated cleanup occurred.

### Measured fragment append and branch traversal (2026-11-06)

The user approved the exact package-machine signature and compiler integration:

```go
func (s *Stream) AppendMeasured(ins Instruction, size int, modified FlagMask)
```

This closes the twenty-first of the original 31 TODOs; ten remain. The broader
optimized-vs-Cranelift comparison remains open. No validation was removed,
and no commit or release was made.

#### Contract and implementation

AppendMeasured records the supplied nonnegative encoded size and conservative
Sign/Zero/Carry mask, updates the PC and cached marks/writer count, and calls
none of Size, FlagEffect or FlagFacts. It invalidates only modified facts,
preserves the others and their aliases, and creates no arithmetic provenance
for BindFlagValue. Negative sizes panic before mutation. Instructions retains
its ordinary borrowing rules. The public method is documented in its GoDoc,
README.md and backend/README.md.

Control lowering copies cached sizes/masks before the source fragment stream
expires. Metadata uses one uint per instruction in a separate scratch arena,
with existing history, poison, decay, per-buffer and 32 MiB total budgets.
Oversized sizes or unknown mask bits fall back without truncation. Final packed
instructions remain 56 bytes on 64-bit hosts and 52 on 32-bit hosts; located
instructions remain 136 and 88 bytes. Finished Units retain no fragment Stream.

Cache reuse is enabled for direct lowering with multiple fragments. A first
all-fragment prototype regressed the short 386 chain1000 sample by 6.9%
against branch-only, while offering little on other large single-fragment
kernels. Single-fragment programs therefore keep ordinary append. The stopped
experimental Online path also keeps ordinary append: it records bodies after
its source stream leases have expired. This does not resume its port.

Rewritten terminal FP comparisons, hardening comparisons and changed branch
forms are remeasured. Layout/relocation still remeasure changed forms. POWER
FlagEffect includes auxiliary CR writes that can have a zero Sign/Zero/Carry
mask; those writers fall back so FlagsClobbered remains correct. An explicit
regression covers this union-of-effects case. Copying full FlagState snapshots
was rejected because fragment value IDs/aliases belong to separate contexts.

Branch compaction now follows straight-line and unconditional paths directly,
queuing alternate successors. It preserves validation, branch threading,
reachability, failure atomicity and layout behavior. New tests cover a graph
with alternate paths, a jump table, backedges and dead code, plus invalid
conditional fallthrough past the stream end.

#### Measurements

Go 1.27.2, Cortex-X925 core 5, GOMAXPROCS=1, optimized 64-bit-integer kernels,
including paired 64-bit operations for the 386 target. Initial, branch-only
and final binaries alternated in forward/reverse order, one process per
kernel; four 180 ms trials per variant/target/kernel (432 process runs).
All test/build jobs completed before timing. These are compiler comparisons
within NyanJIT, not refreshed comparisons with the other engines.

The range covers loop, pressure, collatz and fp. Positive figures mean less
compile time. Small differences should be read within timing variation.

| Target | Combined reduction vs initial | Measured append reduction vs branch-only |
| --- | --- | --- |
| arm64 | 1.8-2.3% | 0.7-1.4% |
| amd64 | 2.1-6.5% | 0.9-4.6% |
| 386 | 5.6-10.2% | 4.3-8.7% |
| riscv64 | 1.4-3.6% | 0.2-2.4% |
| loong64 | 2.7-4.7% | 1.1-3.4% |
| ppc64le | 4.7-15.4% | 4.7-15.1% |

Tiny ranged from 4.8% faster (amd64) to 1.4% slower (arm64) in the short run;
large straight-line samples varied more with GC/pool warmup. A longer control
for 386 chain1000 used eight alternating 600 ms trials per variant: initial
5.641 ms, branch-only 5.639 ms and final
5.571 ms. The single-fragment path has no measurement arena.

Separate held-Unit controls retained 128 tiny/pressure Units or 12 chain1000
Units, with two GCs before and after collection, for all six targets and both
branch-only/final variants. Differences were -17.4 to +8.0 B per Unit,
consistent with measurement noise; no fragment Stream or metadata arena is
retained by a Unit. Short B/op samples for large chains were sensitive to
scratch warmup, so they are not used as evidence of retained memory.

#### Validation

- Complete root and backend tests on Go 1.26.9 and 1.27.2 passed.
- Full scratch-poison compile, irconform and machine package tests passed.
- All 62,208 frozen listing/report/acceptance outcomes match initial, across
  six targets, both tiers and both stack practices.
- All 20,000 deterministic generated valid/invalid machine-stream outcomes
  match before/after the branch traversal change, including cached sizes,
  masks, labels and errors.
- Full machine tests and the selected compiler predicate/flag/packing tests
  passed as actual 386 binaries under QEMU. QEMU_LD_PREFIX was required for
  subprocess tests to find their loader; the first run without it failed
  for that environmental reason.
- Go vet for compile, the benchmark harness and machine, plus git diff
  whitespace checks, passed.

The new regression cases cover all masks, zero-byte instructions, callback
avoidance, fact/alias preservation, BindFlagValue behavior, negative sizes,
rewrites, workspace reuse, metadata overflow, auxiliary flag writers,
finished-unit ownership, scratch accounting/poisoning and total-budget trim.

Scratch sources, overlays, binaries and logs are under
.agents-workspace/tmp/todo-fifth-20261106/. final-bench.json preserves raw
trials; long-chain-bench.json and held-*-{branch,current}.log preserve the
longer and held-result controls.

### arm64 LSE CPU profiles and flag liveness (2026-11-06)

The user approved these three additions in package arm64 and their integration
into both tiers before they were exported:

```go
func (e *ByteAssembler) WithCPU(profile abi.ResolvedCPU) *ByteAssembler
func (e *TextAssembler) WithCPU(profile abi.ResolvedCPU) *TextAssembler
func PhysicalSizeWithCPU(ins machine.Instruction, stack abi.StackPractice, profile abi.ResolvedCPU, goHomes int) int
```

This closes the twenty-second of the original 31 TODOs; nine remain. No
validation was removed, and no commit or release was made.

#### Behavior

A resolved arm64 profile with lse selects the existing LSE atomic encodings.
The zero profile restores ARMv8.0 exclusive forms. Foreign architecture
profiles panic before assembler mutation. WithCPU returns its receiver and
changes subsequent instructions; it also updates an initialized text validator.
Reset retains the selected profile. PhysicalSize keeps its baseline contract;
the new size helper applies the same operand validation to the selected form.

Both tiers now use the resolved profile for byte/text emission and sizing.
The baseline rebinds its reusable encoder and sizer on every lease. Optimized
emitters use fixed sizing callbacks for the common stack/home combinations,
so fragments gain no profile-capturing sizing closure. LSE preserves NZCV,
and optimized selected atomics keep earlier arithmetic provenance. Private
implicit-register accounting reports X16 for LSE AND and no scratch writes
for the other LSE operations. Public baseline flag and implicit-write queries
remain conservative when used with LSE. Baseline-tier generic effect reports
retain their existing conservative convention.

LDAR/STLR remain four bytes. Add/or/xor/swap become one four-byte instruction;
AND and CAS take eight bytes. All widths, register restrictions, aligned-address
requirements, zero-extended results and sequential consistency stay intact.
An explicit arm64 baseline target remains ARMv8.0; an implicit host target can
now select LSE from verified discovery. Documentation was updated in CPU
profiles, backend parity, backend README and arm64 FORMS.md. The forms harness
assembles all 35 new LSE rows; mutation testing now includes all four LSE
stack/home combinations.

#### Flag-liveness regressions

The baseline CAS callback reports NZCV modified, conservatively covering both
profiles. That is safe for invalidation, but is not a definite overwrite under
LSE. Both ElideDeadFlags and FuseZeroLoops could treat it as a kill and remove
a needed producer's flag-setting form. Existing LSE execution tests did not
apply these passes and did not catch this relationship.

Both passes now distinguish the six-word exclusive CAS from the two-word LSE
CAS using the stream's measured size. Unknown sizes are conservative. The
exclusive form retains its earlier optimizations, so baseline-profile output
stays unchanged. This requires sizing for the selected CPU, as layout already
does. No CPU information is hidden in unused instruction fields.

Two regression tests fail before their guards. Independent native controls,
with only the old elider or only the old fuser overlaid, each return 9 instead
of 7; fixed passes return 7 for both CAS success and failure. The optimized
compiler also executes a branch on an earlier sum across CAS, and its listing
keeps ADDS without inserting another CMP. The public-profile native matrix
checks all operations and widths in both tiers under both profiles, including
neighbouring bytes, old results and CAS outcomes. Another test combines atomics,
an FP literal pool and branches under both profiles/tiers on both Go versions.

#### Validation

- Complete root and backend tests passed on Go 1.26.9 and 1.27.2, including
  native atomic contention, spinlock and memory-order tests.
- Full compile/irconform scratch-poison tests and machine/arm64 poison tests
  passed. Native guard tests and public-profile execution tests passed.
- All 62,208 frozen listing/report/acceptance outcomes match the prior tree:
  six target baseline profiles, both tiers and both stack practices. This is
  baseline-profile identity, not an assertion that enabling LSE leaves code
  unchanged.
- All documented forms and mutated size/encoding cases passed, with new LSE
  configurations. Complete machine tests and portable CPU/LSE guard tests also
  passed as actual 386 binaries under QEMU.
- Go vet and whitespace checks passed. No public API beyond the three approved
  declarations was added this turn.

#### Compile-cost control

Cortex-X925 core 5, GOMAXPROCS=1, Go 1.27.2; four alternating before/current
trials for each profile. Each test-binary invocation measured Builder through
Lower on the same six non-atomic kernels, 180 ms per kernel. No build/test job
ran during timing. Positive figures mean more compile time. These are small
within-NyanJIT controls, not a refresh of the other-engine comparison tables.

| Kernel | Explicit baseline profile | Explicit LSE profile |
| --- | --- | --- |
| tiny | -0.44% | +0.72% |
| loop | -0.61% | +0.14% |
| pressure | +0.30% | +1.11% |
| collatz | -0.42% | +0.68% |
| fp | -1.06% | +0.96% |
| chain1000 | +0.76% | +2.84% |

The baseline path is approximately neutral. The LSE-aware fact callback adds
about 0-3% on these non-atomic kernels; its exact CAS accounting avoids claiming
that preserved flags were overwritten. The broad optimized compile-time TODO
remains open. No runtime speedup is inferred from shorter instruction sequences.

An independent scratch-only selection experiment replaced first-pass instruction
copies with pointers. Most short-kernel effects were within about 1%, mixed in
sign; the short 386 large-chain sample improved more. It was not retained on
that limited evidence. The production selector is unchanged from the prior turn.

Sources, overlays, binaries, raw measurements and test logs are under
.agents-workspace/tmp/todo-sixth-20261106/. In particular, old-elider-native.log
and old-fuser-native.log record the native failures; lse-bench.json records all
96 timing rows.

### Stream masks and the 386 callback (2026-11-06)

The user approved this new package-i386 function and its compiler integration:

```go
func ModifiedFlags(ins machine.Instruction) machine.FlagMask
```

The user also approved this additional field in machine.StreamOptions:

```go
ModifiedFlags func(Instruction) FlagMask
```

Approval preceded production export. This closes the twenty-third of the
original 31 TODOs; eight remain. No validation was removed, and no commit or
release was made.

#### Behavior and integration

The public i386 query replaces the former private helper outright. It keeps
the independently checked mask rules for widths, shifts/rotations, preserved
forms, conversions, paired atomics and partial carry writes. Full FlagFacts
remains independent and unchanged; no compatibility wrapper was added.

The optional stream callback supplies the modified S/Z/C mask. With FlagFacts,
it must agree with FlagFacts(ins).Modified. Append skips full facts for a zero
mask, preserving earlier provenance/aliases; nonzero masks still obtain their
full facts for BindFlagValue. Direct mask queries and layout rewrites avoid
full state construction. Legacy/union FlagEffect handling and ExactFlagFacts
keep their existing role. With no full callback, the new option tracks exact
masks without inferring arithmetic facts, even if BinarySetsFlags or
DecSetsCarry is set. Nil keeps the old behavior. ChangesFlags reports the
new mask or the legacy boolean effect; AppendMeasured bypasses all callbacks.

Both owned and workspace-backed compiler streams receive the optional query.
Only i386 enables it in this change. Workspace reset/rewind leases overwrite
it, including nil, to prevent stale configuration. Fragment measurement also
retains union-only writers in mask-only configurations: a zero tracked mask
must not erase a legacy auxiliary clobber. No instruction fields or packed
instruction representations changed.

#### Verification

- Complete root and backend tests pass on Go 1.26.9 and 1.27.2.
- Full compile/irconform and machine/i386 scratch-poison suites pass.
- All 62,208 frozen listing/report/acceptance outcomes match the preceding
  tree across six targets, both tiers and both stack practices.
- The mask helper still matches independent full facts across the existing
  form/width/count/carry/preserve/register matrix. A 4,096-instruction seeded
  stream compares every snapshot, alias, PC, cached size/mask and writer count
  with and without the new option.
- New stream tests cover callback counts, partial facts and aliases,
  mask-only semantics, exact/legacy unions, rewrites, AppendMeasured and
  workspace reset/rewind. The compiler's auxiliary-writer fragment test covers
  mask-only streams too.
- Actual 386 QEMU binaries pass complete machine and i386 encoder tests plus
  focused compiler arithmetic/flag/overflow/fragment tests.
- Go vet and whitespace checks pass. No new public API beyond the approved
  function and struct field was added this turn.

#### Compile-time controls

Go 1.27.2, Cortex-X925 core 5, GOMAXPROCS=1. Before/after binaries alternated
in forward/reverse order, one process per target/kernel, five 180 ms trials
per variant (360 runs). The kernels use default 64-bit integers, paired on
386. No build or test job overlapped timing. Numbers include Builder through
Lower; positive percentages mean more compile time.

| 386 kernel | Before us | After us | Change |
| --- | ---: | ---: | ---: |
| tiny | 6.457 | 6.421 | -0.56% |
| loop | 49.158 | 48.791 | -0.75% |
| pressure | 244.499 | 241.926 | -1.05% |
| collatz | 89.325 | 88.789 | -0.60% |
| fp | 86.938 | 85.594 | -1.55% |
| chain1000 | 6103.923 | 6337.967 | +3.83% |

The loop kernels improve by about 0.6-1.5% in this sample. The short chain1000
sample was slower, so a longer control used eight alternating 700 ms trials:
5.593 ms before and 5.526 ms after
(-1.21%). The change in result with
timing budget limits the strength of a large-chain claim. Other-target short
controls have small mixed changes, approximately -1.3% to +1.4%.

The earlier test-only shortcut used AppendMeasured to model zero-mask appends
and showed only a small stream microbenchmark gain. It was replaced by tests
of the actual approved option; the compiler measurements above are the relevant
integration control. The broader optimized-vs-Cranelift TODO stays open and
no cross-engine README table was refreshed.

Scratch sources, overlays, binaries and logs are under
.agents-workspace/tmp/todo-seventh-20261106/. bench.json and bench-long.json
retain raw timing samples. The callback adds one function value to reusable
stream/emitter configuration; it creates no per-instruction metadata arena.

### POWER10 byte reversal completion (2026-11-06)

The user approved these exact package ppc64 declarations and both-tier
integration before export:

```go
const Brd Opcode = 127
const Brw Opcode = 128
const Brh Opcode = 129
```

The three names are appended to the existing enumeration without renumbering
older opcodes. No compatibility aliases or new assembler/profile methods are
needed. This closes the POWER10 reversal TODO: 24 of the original 31 open
entries are closed and seven remain.

#### Behavior

Encode, ByteAssembler and TextAssembler support the three concrete POWER10
instructions. A is the destination GPR and B is the source, with aliasing and
ordinary register-zero semantics. Brd reverses a doubleword; Brw reverses
each word independently; Brh reverses each halfword independently. They
preserve CR/XER and reject Record. As with existing POWER9 concrete opcodes,
raw callers are responsible for CPU support.

NewEmitterForCPU selects the instructions only for POWER10. Portable
OpReverseBytes uses Brd at 64 bits and Brw/Brh plus a non-record Rldicl mask
at 32/16 bits. A single narrow reverse instruction was rejected because it
retains reversed upper lanes when upper source bits are nonzero. The mask
ensures the portable operation's zero-extension contract. Reserved r11/r12
operands retain their existing rejection contract on every CPU.

Both compiler tiers already pass the chosen POWER level to their sizing and
expansion emitters. Reusing that path keeps listing, byte counts and native
emission consistent without additional compiler configuration or public API.
Effect queries derive from the selected sequence: POWER10 writes only the
result register, preserving all flags and avoiding expansion temporaries.

| Width | POWER8/9 bytes, distinct / aliased source | POWER10 bytes |
| --- | --- | --- |
| 16 | 8 / 12 | 8 |
| 32 | 12 / 16 | 8 |
| 64 | 36 / 36 | 4 |

These are exact expansion sizes, not runtime benchmark results. Real POWER
hardware performance and instruction-cache publication remain unverified.

#### Verification

- LLVM 19 llvm-mc (powerpc64le, pwr10) independently confirms all three
  encodings: 0x7c830176, 0x7cc50136 and 0x7d0701b6 for the documented operands.
- Full root/backend suites pass on Go 1.26.9 and 1.27.2. After export, the
  full Go 1.27 compiler/irconform/backend suites and focused Go 1.26 compiler,
  target and documented-form suites also pass.
- POWER10 QEMU passes the full ppc64 encoder suite and the 72-unit compiler
  profile/execution matrix (two tiers, two stack practices, three widths,
  three CPU levels and source dead/live).
- The POWER10 execution checks total 37,632 calls: 18,432 direct portable
  reversals, 768 raw lane reversals and 18,432 compiled calls. They compare
  against independent Go math/bits or byte-lane references, including
  aliasing and nonzero upper source bits. Additional POWER8/POWER9 QEMU
  checks verify fallback execution and skip POWER10-only raw instructions.
- CPU-specific documented rows validate encoding and exact sizes. Tests also
  cover invalid operands, unsupported Record, PCs and flag/register effects.
- Focused compiler scratch-poison checks, vet and gofmt/whitespace checks pass.
- All 62,208 frozen baseline-profile outcomes match the previous turn's
  listings, reports, code sizes and acceptance errors across six targets,
  both tiers and both stack practices.

Source changes are in backend/target/ppc64, backend/target/forms_test.go and
compile/ppc64_reverse*_test.go. Consumer contracts are in docs/cpu-profiles.md,
backend/README.md and the ppc64 FORMS table. Scratch logs, frozen outcomes and
binaries are in .agents-workspace/tmp/todo-eighth-20261106/.

### Final TODO status audit (2026-11-06)

Of the 31 entries open when the sweep began, 24 are now closed and 7 remain.
Implementation/validation details are in [todo-sweep-2026-11-06.md](#todo-sweep-2026-11-06),
[todo-continuation-2026-11-06.md](#todo-continuation-2026-11-06), [todo-targets-and-predicates-2026-11-06.md](#go-target-sets-and-shared-predicates-2026-11-06) and
[todo-benchmarks-2026-11-06.md](#32-bit-jit-comparison-kernels-2026-11-06). The user approved Stream.AppendMeasured, the three arm64 CPU-profile
declarations, i386.ModifiedFlags and StreamOptions.ModifiedFlags, with their
integrations, and ppc64.Brd/Brw/Brh with both-tier integration, before
they were exported.
No validation check was removed and no commit/release was made.

The settled status reviews retain existing decisions:

- Sibling spill-slot reuse was explicitly rejected in round 6. Fixed homes
  and their limits remain the documented design. That settled proposal does
  not need implementation under the present policy.
- The POWER roadmap explicitly archives historical statuses. Its requested
  staleness audit is done. Scalar memory/FP improvements do not establish
  completion of every historical managed-stack, ABI, callback or OS-port goal.
- The byte-register follow-up belongs to the stopped experimental Online
  port. The earlier table incorrectly described it as active-path work; the
  default direct path already handles a free byte register.

The tagged purego upgrade and scheduling investigation are also complete;
see [the follow-up](#386-flags-callback-release-and-scheduling-2026-11-06). The initial private 386
mask-query improvement was followed by the approved public query and stream option.

The approved measured append and branch traversal follow-up is complete; see
[the completion report](#measured-fragment-append-and-branch-traversal-2026-11-06).

The approved arm64 LSE profile APIs and both-tier integration are complete;
see [the LSE report](#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06).

The approved stream-mask callback and 386 integration are complete; see
[the stream-mask report](#stream-masks-and-the-386-callback-2026-11-06).

The approved POWER10 byte-reversal opcodes and both-tier selection are complete;
see [the POWER10 report](#power10-byte-reversal-completion-2026-11-06).

Every unchecked entry still names unresolved work:

| Entry | Why it remains open |
| --- | --- |
| F22 backend/root publication | Needs release/version choice and remote backend tag; no publication authorized by this sweep. |
| Optimized compile-time gap | Broad performance work remains; smoke timings and rare-operation gains do not prove the comparison goal. |
| Threaded validation | Removing the check requires the user's explicit correctness/performance decision. |
| One POWER literal base | Requires allocation, call-survival and managed-LR design/validation. |
| POWER/LoongArch cache publication | Real hardware validation is still unavailable. QEMU results do not close it. |
| LoongArch Pinner panic | A once-seen failure remains unexplained; ordinary passing runs do not prove it fixed. |
| RISC-V/LoongArch C-thread prologue | Existing ordering remains pending the explicit signal-window contract decision. |

These are real remaining requirements, not completed or obsolete items left
unchecked. The sweep closes the settled items and preserves that distinction.


## 2026-11-06 — Approved API proposals

At the user's request, folded the four API proposal records into the journal
following consolidation of the completion reports. These historical proposals
preserve the exact approved declarations, contracts, alternatives, integration
plans and evidence available before approval. Their linked completion records
above describe the delivered implementations and final validation.

- [Measured stream append proposal (2026-11-06)](#measured-stream-append-proposal-2026-11-06)
- [arm64 LSE CPU-profile proposal (2026-11-06)](#arm64-lse-cpu-profile-proposal-2026-11-06)
- [Stream flag-mask callback proposal (2026-11-06)](#stream-flag-mask-callback-proposal-2026-11-06)
- [POWER10 byte-reversal opcode proposal (2026-11-06)](#power10-byte-reversal-opcode-proposal-2026-11-06)

### Measured stream append proposal (2026-11-06)

The user approved this method in package machine and its compiler integration on
2026-11-06. It is now implemented; see [the completion report](#measured-fragment-append-and-branch-traversal-2026-11-06).

Approved signature:

```go
func (s *Stream) AppendMeasured(ins Instruction, size int, modified FlagMask)
```

The caller supplies a nonnegative encoded size and a conservative mask of
Sign, Zero and Carry flags changed by this exact instruction. The method
appends the instruction, updates the PC and cached size/mask/writer data,
and calls none of Size, FlagEffect or FlagFacts. It clears the modified
facts and preserves the others, including aliases. It does not infer new
arithmetic facts: BindFlagValue after this append has nothing to bind.
A negative size panics before changing the stream. The instruction slice
has the same borrowing/lifetime rules as Append.

The implementation and regression tests are in backend/machine/stream_measured.go
and stream_measured_test.go. The complete machine package passes on Go 1.26.9
and 1.27.2, including scratch-poison and actual 386 QEMU runs.

#### Compiler integration

lowerControlProgram already emits each fragment into a Stream before
copying it into the shared body and fragment arenas. Capture SizeAt and
ModifiedFlagsAt there; reuse them while appending the unchanged fragment
into the final Stream. Keep normal Append for instruction rewrites,
comparison blinding, or branch-form changes that make cached metadata
inapplicable. Final relocation/layout remains responsible for remeasuring
changed displacements and instruction forms.

The final packed physical program must remain 56 bytes per instruction
on 64-bit hosts and 52 on 32-bit hosts. Temporary metadata must have an
explicit scratch-retention budget and poison/reset coverage. Compare the
extra scratch cost with the actual compiler benefit before retaining an
integration. The source profile estimated 3.5% amd64 and 2% arm64; these
are historical estimates, not measurements of this prototype.

Facts cannot simply be copied from fragment streams: their value IDs and
aliases belong to separate lowering contexts. Conservative invalidation
is the intentionally limited contract; control lowering already keeps
separate per-fragment facts for its predicate decisions. Adding a public
full-facts append API was rejected as unnecessary for this use.

#### Approval requirement

AGENTS.md requires: "No new exported identifier, and no changed exported
signature, without the user's approval. Present the exact Go signature
first." The user approved the signature and compiler integration before the method
was exported or used across the machine/compile boundary.

### arm64 LSE CPU-profile proposal (2026-11-06)

The user approved these additions and compiler integration on 2026-11-06
before export. They are implemented; see [the completion report](#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06).

Approved declarations in package arm64:

```go
func (e *ByteAssembler) WithCPU(profile abi.ResolvedCPU) *ByteAssembler
func (e *TextAssembler) WithCPU(profile abi.ResolvedCPU) *TextAssembler
func PhysicalSizeWithCPU(ins machine.Instruction, stack abi.StackPractice, profile abi.ResolvedCPU, goHomes int) int
```

The implementation is in backend/target/arm64/cpu.go and the public API
regressions are in cpu_test.go. Native execution, profile switching, Reset,
foreign-profile rejection and operand rejection all pass. The compiler
integration also fixes the CPU-dependent CAS liveness relationships described
in the completion report.

#### Contract

The zero ResolvedCPU keeps the ARMv8.0 exclusive sequences. A resolved arm64
profile containing lse selects the existing acquire/release LSE expansions.
A profile resolved for another architecture panics before changing assembler
state. WithCPU returns its receiver, changes subsequent operations only and
keeps a text assembler's private validating byte encoder in sync. Reset
retains the selected profile. PhysicalSize retains its baseline behavior;
PhysicalSizeWithCPU applies the same operand validation and measures the
selected sequence. Existing constructors and signatures stay unchanged.

Load/store sizes stay four bytes. Add/or/xor/swap shrink to four bytes;
and/CAS use eight bytes. All widths (8, 16, 32, 64) keep their existing
alignment, memory-order, register-alias and zero-extension contracts.

#### Compiler integration and validation

Both tiers must use one resolved profile for sizing, text and bytes. The
baseline's reusable assembler and sizing encoder must be rebound on every
lease, including after Reset. The optimized tier keeps fixed sizing callbacks
for ordinary stack/home combinations rather than allocating a closure for
each fragment. Its private flag and implicit-register accounting will follow
the selected expansion. Existing public baseline FlagFacts/ImplicitWrites
queries remain conservative when used with LSE; no extra public query is
proposed in this change.

Document LSE forms and test the public profile route. Verify sizes, listings,
reports and encoded bytes under both profiles, literal/branch layout, source
profile immutability, mixed-profile reuse and both stack practices. Execute
both tiers' atomics at every width on this LSE-capable arm64 host, including
contention and CAS success/failure. Run full root/backend tests on Go 1.26 and
1.27, scratch poison and the frozen six-target outcome comparison; baseline
profiles must remain unchanged. Native default profiles may select LSE now.

#### Approval requirement

AGENTS.md says: "No new exported identifier, and no changed exported
signature, without the user's approval. Present the exact Go signature
first." The user approved the three signatures and compiler integration before
export or use across the package boundary.

### Stream flag-mask callback proposal (2026-11-06)

The user approved both additions and compiler integration on 2026-11-06 before
production export. See [the completion report](#stream-masks-and-the-386-callback-2026-11-06).

Approved function in package i386:

```go
func ModifiedFlags(ins machine.Instruction) machine.FlagMask
```

Approved additional field in the existing machine.StreamOptions struct:

```go
ModifiedFlags func(Instruction) FlagMask
```

The public query is in backend/target/i386/flag_mask.go. Its full-fact
comparison matrix remains independent. The stream option and callback-path
regressions are in backend/machine/stream.go and stream_mask_test.go; actual
386 stream comparisons and benchmarks are in i386/flag_mask_stream_test.go.
The private prototype was replaced after approval by these production-path tests.

#### Contract and implementation

The new function exposes the existing exact modified-mask query without
constructing a full FlagState. It has the same input convention as FlagFacts;
operand acceptance remains the assembler/size helper's responsibility.

The optional stream callback supplies the modified Sign/Zero/Carry mask. If
FlagFacts is also supplied, the mask must equal FlagFacts(ins).Modified. A
zero mask allows Append to skip FlagFacts entirely while preserving all earlier
facts and aliases; nonzero masks still obtain the full facts needed to bind
arithmetic provenance. Mask-only queries and layout rewrites use the callback
without requesting full facts. The existing ExactFlagFacts and FlagEffect
union/legacy behavior stays intact.

Without FlagFacts, an explicitly supplied ModifiedFlags callback tracks its
exact mask, invalidates those facts and creates no arithmetic provenance.
BinarySetsFlags/DecSetsCarry do not invent facts in that mask-only mode.
A nil ModifiedFlags callback keeps the existing behavior. ChangesFlags uses
its nonzero mask or the legacy FlagEffect result; it retains its old behavior
when the new callback is nil. AppendMeasured continues to bypass all callbacks.

This is an optimization contract: callback results must be consistent, just as
size callbacks must describe the emitted instruction. No existing instruction
validation, threading validation or flags-liveness check is removed.

#### Compiler integration and validation

The physical emitter passes the optional callback into both owned and
workspace streams. i386 supplies ModifiedFlags alongside its existing full
FlagFacts callback; other targets keep their present configuration. Workspace
leases must overwrite the callback, including clearing it when omitted.

Test zero-mask callback avoidance, nonzero fact production/binding, partial
writers/aliases, mask-only streams, exact/union/legacy options, layout rewrites,
AppendMeasured and workspace reset/rewind. Preserve listings/reports, frozen
six-target outcomes and i386 overflow/carry/flags semantics. Run Go 1.26/1.27,
scratch poison, actual 386 execution and matched compile-time controls before
retaining the integration. A microbenchmark prototype is not evidence of a
whole-compiler speedup.

#### Approval requirement

AGENTS.md says: "No new exported identifier, and no changed exported
signature, without the user's approval. Present the exact Go signature
first." The user approved the function, added exported field and compiler integration
before production export or use across the package boundary.

### POWER10 byte-reversal opcode proposal (2026-11-06)

The user approved these exact declarations and both-tier integration before
export on 2026-11-06. They are implemented; see
[the completion report](#power10-byte-reversal-completion-2026-11-06).

Approved declarations in package ppc64:

```go
const Brd Opcode = 127
const Brw Opcode = 128
const Brh Opcode = 129
```

The implementation appends these names to the existing opcode enumeration;
all existing values remain unchanged. The prototype used private
names brd, brw and brh until approval; they were replaced outright. No public signature changes are needed.

#### Contract and compiler integration

These are concrete POWER10 (ISA 3.1) instructions. Instruction.A is the
GPR destination and Instruction.B is the GPR source, including register 0
as an ordinary register. They accept overlapping operands. Brd reverses
all eight bytes; Brw reverses each 32-bit lane independently; Brh reverses
each 16-bit lane independently. None supports Record or changes CR/XER.
Encode, ByteAssembler and TextAssembler accept these concrete instructions
without CPU gating, consistent with existing POWER9 opcodes. Raw callers
must ensure that the execution CPU supports the instruction.

NewEmitterForCPU selects them only at PPC64Power10. Portable OpReverseBytes
uses Brd alone at 64 bits and Brw/Brh followed by a non-record Rldicl at
32/16 bits. The mask preserves the portable zero-extension contract even
when the source's upper bits are nonzero. POWER8 and POWER9 retain their
existing expansions and operand acceptance, including reserved r11/r12.

Both compiler tiers already propagate the selected POWER level to the
emitter used for sizing and expansion. They therefore receive the selected
sequence without additional public APIs. The existing effect queries derive
writes and flags from the concrete sequence: POWER10 writes only the result
register and preserves CR/XER.

#### Evidence before approval

LLVM 19 llvm-mc with powerpc64le/pwr10 independently confirms all three
encodings: brd r3,r4 = 0x7c830176, brw r5,r6 = 0x7cc50136 and brh r7,r8 =
0x7d0701b6. The full portable ppc64 target suite passes on the arm64 host.
POWER10 QEMU execution passes 18,432 calls comparing all three widths,
aliased/distinct operands and POWER8/9/10 expansions with Go math/bits.
Inputs include nonzero upper bits. This provides instruction/ABI coverage;
it does not establish real POWER hardware performance or cache publication.

Prototype files are backend/target/ppc64/{instruction,encoding,text,reverse_bytes}.go
and reverse_bytes{,_linux_ppc64le}_test.go. Logs and binaries are under
.agents-workspace/tmp/todo-eighth-20261106/.


## 2026-11-06 — One authoritative stream flag mask

Implemented the user-approved stream-flagmask handoff: ModifiedFlags is the
only writer authority, FlagFacts supplies optional provenance for nonzero
masks and its Modified field is ignored. Nil masks mean no writes. Removed
StreamOptions.FlagEffect/ExactFlagFacts and the BinarySetsFlags/DecSetsCarry
inference switches; every real target enabling inference already supplied
full facts. Replaced each target's exported boolean writer query with the
approved mask query, retaining i386's existing query and adding FlagOther=8.
No other production export was added and no compatibility shim remains.

FlagOther represents auxiliary POWER condition writes without invalidating
Sign/Zero/Carry facts. It counts in writer summaries and measured append;
fragment measurements now pack four mask bits and no longer need
fragmentFlagsExact or the POWER fallback. Requests and liveness readers never
produce Other; POWER rejects it in request-consuming forms while preserving
unused-field behavior. All stream users, including stackvm, are migrated.
Workspace release explicitly clears the mask callback to avoid retaining
caller storage in pooled streams.

The old boolean queries were not equivalent to precise effects on every form.
AMD omitted leading/trailing-zero writers and overclaimed zero-count shifts
or carry-flag passthrough; ARM missed flag-setting arithmetic/counts and
overclaimed preserved/rotate/carry-passthrough forms. POWER's
boolean returned false for some unencodable call placeholders while its facts
still clobbered S/Z/C by contract. Retaining those boolean inaccuracies was
rejected: new masks match precise facts and preserve compiler outputs.
Independent legacy oracles bound each correction; the report names all cases.
The old legacy-inference pair test was replaced with a real-i386-facts test:
the high word gives the whole pair's sign and carry, but not its zero.

A fresh snapshot of 1,538 current files preceded edits. Newly generated 2,592
fixtures produced 93,312 matching before/after outcomes: six baseline targets
plus POWER10, arm64 LSE and amd64 BMI2, both tiers and stack practices. Successful
outcomes compare listing, bytes, relocations and report hashes; failures also
match. The historical frozen corpus was not used as the oracle.

Native root/backend, module-only, scratch-poison, race, vet-all and E2E gates
pass on Go 1.26.9/1.27.2. QEMU full machine/target packages and focused compiler
flag/control tests pass on 386, amd64, RISC-V, LoongArch and POWER10 with both
Go versions; POWER8/9 fallbacks pass too. Go 1.26 RISC-V requests /lib/ld.so.1,
so a private scratch sysroot copy adds that loader alias. The existing sysroot
and host state are unchanged. A cold Go 1.26 vet matrix timed out at its final
cross-platform stage, then passed with a larger bound and warmed cache.

After all heavy checks finished, core-5/GOMAXPROCS=1 Go-1.27.2 comparisons
alternated binaries and reversed order over six 350-ms trials per variant,
48 architecture/tier/kernel combinations and 576 timed processes. No median
regressed by more than 1% (maximum +0.96%). Optimized POWER improves 2.8-8.0%;
other optimized targets range from -2.53% to +0.71%. Baseline controls range
from -1.79% to +0.96%. These are local controls, not refreshed other-engine
comparisons. Raw samples and commands are retained with the handoff.

The complete API inventory, legacy-equivalence exceptions, gate commands,
measurement table and artifact paths are in
.agents-workspace/tmp/stream-flagmask-20261106/report.txt. The staged review
batch is unchanged; no commit, package installation, binfmt/system change,
privileged container or persistent Go environment change was made.


## 2026-11-06 — Final stream-mask timing confirmation

After the final acceptance checks and test-data expansion, repeated the full
four-target/two-tier comparison as the final heavy job. Preserved the earlier
576-process control separately. The repeat used six alternating 350-ms trials
per variant, then eight 900-ms confirmation trials per variant for each sample
initially above +1%. A waiting controller shell first caused a false busy-core
reading and no samples; pinning the entire controller to CPU 6 fixed it while
keeping the requested CPU-5 process check before every timed child.

amd64 optimized chain1000: initial +1.45%, longer confirmation +0.71%.
ppc64le baseline fp: initial +1.11%, longer confirmation +0.47%.

No final/confirmed median exceeds +1%. Optimized POWER improves 2.77-7.53%;
ARM improves 0.50-1.95%; amd64 ranges -0.75% to +0.71% and 386 -1.64% to +0.32%.
Baseline controls range -1.65% to +0.85%. The final pass records 608 timed
processes (1,184 across both complete runs). report.txt contains all 48 final
rows, both initial outliers, commands, API inventory and the explicit legacy
boolean-equivalence caveat. The final fresh differential remains 93,312 equal
outcomes, including 93,072 listing/byte/relocation/report comparisons and 240
matching lowering errors. No production code changed during timing.

## 2026-11-06 — Independent review of the staged TODO sweep

Three parallel verifications of the staged sweep against HEAD a1fb01f
(scratch: `.agents-workspace/tmp/review-staged-20261106/`; follow-ups in its
`handoff-followups.md`).

Clean: about 8.49M pre/post listing lines (six targets, 19 configurations,
both tiers) with 0 OK->ERR flips; with the narrowing removal and the
fast-fragment reserved-slot line reverted, every change claimed
byte-identical is. Narrowing removal never grows code and executes correctly
on five targets (arm64 is also affected, which the sweep's note omitted).
The finite Go call-target proof rejected every dynamic-source probe. About
664k mutation records: 0 panics, 0 accepted-then-invalid. 17.8k -race
comparisons with no race. The API matches the approved declarations exactly.
Legalizer B/op on sha256-scalar fell from 29-48 MB to 7-13 MB, held heap per
optimized Unit fell 3-15%, and held legalizer slack is 0%.

Found by the review, not by the sweep's tests:
- Per-predicate decision-graph budget (65,536 steps each): 120 adversarial
  predicates inside the 16,384-node program budget took compiles from tens of
  ms to about 2 s on both tiers. Execution tests cannot catch this class; only
  an adversarial compile-time probe did.
- arm64 baseline +15% on chain: CPU profile resolved on every size query.
  arm64 optimized +3%, with one extra allocation per Template from the Go
  target proof.
- The fast-fragment ReservedSlots assignment, added for 386 StackNoUse,
  changes frames on every target (+16 bytes in a few programs); cross-386
  call-address narrowing grows 386 managed listings 10-57%. Only a pre/post
  ablation differential attributed these; the frozen-outcome comparison the
  sweep used did not.
- The claimed 2-3.5% AppendMeasured gain did not reproduce against HEAD
  (0.994-1.033).

Pre-existing defects found by new feature generators executed against
irinterp: a 386 optimized miscompile (a 64-bit Overflow leaf combined by
And/Or leaves the second leaf without its own compare), baseline loong64 and
riscv64 atomic expansions clobbering pinned Var homes, and a baseline
"value N has no location" panic on predicate DAGs with calls. Existing
generators lacked narrow ops, overflow-in-And shapes and atomics with live
Vars, which is why these survived earlier rounds.

## 2026-11-07 — Review follow-ups: predicate lifetimes, atomic homes and bounded planning

The independent 2026-11-06 review's three correctness repros were reproduced
before their fixes. The 386 optimized tier retained pre-comparison flag facts
after a paired overflow comparison; clearing the predicate emitter's facts on
both paired paths fixes the next And/Or/Not/Carry leaf. The regression covers
Add/Sub/Mul, both tiers and Harden on/off. The scalar IR stops at 64 bits, so
amd64/arm64 have no analogous single-value 128-bit pair predicate.

Baseline narrow atomics on loong64 and riscv64 used fixed expansion registers
that could also hold pinned Vars. Home assignment now excludes the fixed sets
of reachable atomic operations on those two targets. This was chosen over
saving/restoring pinned homes around every expansion: the existing allocator
already models forbidden home registers. Other targets' home assignment is
unchanged. The reviewer seeds reproduce a loong64 crash and a riscv64 hang;
the new loop regression and initial 50-seed execution sweeps pass on both.

The baseline "value N has no location" panic was a scratch reentrancy bug:
predicateUses walked alloc.stack, then its dominance callback lazily built
dominators using the same stack. Pending predicate nodes were overwritten,
liveness missed operands, and later comparisons had no location. A separate
alloc.predStack fixes tree and DAG predicates. It is poisoned on return and
bounded when recycling engines. The regression fails before the fix and
passes through Lower and Stream on six targets in external and managed
contexts. Ordinary instruction and earlier mutation tests missed this shape;
the review's feature generator exposed it.

Predicate decision planning now permits four apply steps per expanded input
node, capped by the existing program bound. A separate 65,536-step allowance
for every predicate was rejected because it multiplies adversarial work.
predicatePlanScratch (controlBuffers.predicate and baselineEngine.predicatePlan)
reuses the seen/ID/unique/apply maps and BDD nodes; maps clear caller pointers
at each return, poison mode clears nodes, and BufferHistory decay plus scratch
budget accounting bound retained storage. The initial 120-predicate probe fell
from 1.30 s to 35 ms optimized and 1.10 s to 7.3 ms baseline; these were
correctness smoke measurements under load, not final pinned performance data.
The linear-budget and large-to-small reuse regressions pass. A full gate caught
and corrected accounting that initially charged nil maps as allocated storage.

Fast-fragment reserved slots are restricted to 386 StackNoUse pair trials.
Reported example frames return to 328 bytes on amd64, 416 on arm64 and 144 on
386. Applying the reservation generally was rejected because it grows frames
and can reject previously accepted stack budgets. Managed 386 callees retain
their original value until bridge rewriting; a representative managed program
returns from 13,760 to 8,832 code bytes. Direct calls retain address narrowing.
The documented rule that 386 calls use the low 32 address bits, including host
constants above 4 GiB, remains intentional. Target-specific constant rejection
was rejected here because it would contradict that existing IR contract.

Correction to the earlier AppendMeasured performance claim: the independent
review did not reproduce the estimated 2-3.5% optimized amd64/arm64 improvement
against HEAD. Its measured post/HEAD ratios were 0.994-1.033. Treat the earlier
source-profile percentages as estimates, not demonstrated end-to-end gains.

## 2026-11-07 — Register views and overlays: design decision

The 2026-11-06 sweep closed the register 31/R0 entry by keeping the status
quo. Review found arm64 listings print `X31` where the bytes encode SP or
XZR, and ppc64 enforces "r0 reads as zero" in some RA fields but only
documents it in others. The user asked for these to be named and handled in
the assembler, and for aliased register files (386 MM0-MM7 over x87 R0-R7 was
the prompting example) to be covered by the same design.

Decision: separate storage from view. "Aliased register files" are views of
shared storage, mapped to (file, index); "overlaid registers" are numbers
whose storage depends on the field (arm64 31, ppc64 r0 in RA fields, x86 byte
codes 4-7). One unexported field table per target drives both validation and
listing names. Plan and stages: [ARCHITECTURE.md](ARCHITECTURE.md#register-views-and-overlays-plan).

Rejected:
- Keep the status quo: bytes are right, but listings disagree with
  `objdump` and the r0 rule is only partly enforced.
- Reject overlaid numbers everywhere: removes legitimate SP-based addressing
  and zero-register discard destinations, which documented forms use.
- A public aliasing model (classes for x87/MMX, a storage query on Policy)
  now: no target allocates from those files, so it would be API with no user.
  The x87st field only reserves room for ST(i) rendering.

Follow-up decision (2026-11-07): `arm64.Policy.RegisterName(31)` will return
`"SP/XZR"`. Rejected `""` (the cross-target "no register at this ordinal"
marker, but uninformative) and `"?"` (reads as "unknown" although the number
is known; an arm64-only magic string that looks like a name in reports).

## 2026-11-07 — Independent review of the stream flag-mask consolidation

Verified Codex's consolidation of `machine.StreamOptions` onto one
`ModifiedFlags` authority (scratch: `.agents-workspace/tmp/review-flagmask-20261106/`).

- Exported API diff is exactly the approved set: `machine.FlagOther`,
  `ModifiedFlags` on amd64/arm64/loong64/riscv64 and `(*ppc64.Emitter)`;
  `FlagEffect`, `ExactFlagFacts`, `BinarySetsFlags` and `DecSetsCarry`
  deleted. No stream ever reached the deleted legacy inference.
- Generated code unchanged: 8.35M listing lines per side (including a new
  POWER CTR-loop generator), 797k cross-target byte keys, 1.64M random stream
  appends compared step by step, 570k mutation records, and execution on
  native arm64 and QEMU POWER8/9/10, amd64, 386, riscv64 and loong64. The only
  differences are intended ppc64 FlagOther marks and a `ChangesFlags` answer
  no compiler path reads.
- amd64 optimized `chain`/`pressure` +1.5-2.2%: two flag queries per writer.
  Filed in the review follow-up handoff.
- Test-layer gap: no existing generator produced POWER `bdnz` loops or
  auxiliary CR writers, so the POWER flag-writer path the change touched had
  no differential coverage before the review added one.
- Harness false positive (not a defect): stored NaN bit patterns differ
  between irinterp and hardware (for example `7ff8000000000040` against
  `7fffffffffffffbf`), which `docs/ir.md` allows. Execution harnesses must
  compare memory modulo NaN payload and sign, not only skip NaN results.

## 2026-11-07 — Review follow-ups: final performance and acceptance

The final predicate planner retains the four-steps-per-expanded-node bound and
adds a 64-step ceiling per trial. CPU 5 measurements showed that the original
input-proportional allowance alone still cost 3.75x HEAD on the baseline
120-predicate adversarial probe. A one-step-per-node allowance was rejected:
it lost existing small-DAG reductions, including a constant predicate. The
64-step ceiling preserves the existing truth-table, execution and code-size
tests; its final 120-predicate ratios are 1.077 optimized and 1.808 baseline
against HEAD. The earlier standalone confirmation measured 1.056/1.845.

The arm64 baseline resolves and binds its CPU profile when leasing an engine.
Sizing no longer checks profile readiness per query. Byte/text encoder leases
still bind the cached contract, and reused sizing encoders retain it across
Reset. A final six-sample alternating/reversed CPU 5 confirmation measured
313,875.5 ns versus HEAD's 311,574 ns on chain (1.0074). The broader focus
matrix measured 1.0102; the starting tree was about 12.5% slower than the final
implementation. These small differences should be read with their measurement
variation, rather than as exact guarantees for every run.

Call-target proof construction is lazy for programs without CallGo. Arm64
optimized tiny drops from 23 to 22 allocations and 4,192 to 4,160 B/op.
Optimized arm64 chain/pressure are about 0.979/0.972 of HEAD; chain alternation
is 0.982-0.994. Tiny remains about 4% above HEAD despite the allocation fix.
Sampled tiny profiles spread across selection, allocation and GC, with no
single confirmed explanation for that remaining difference. CPU-profile/LSE
selection and binding remain required by the ISA contract; further isolation
of small-kernel overhead is tracked in TODO.md.

The amd64 modified-mask closure caches BMI2 and no longer builds full flag
facts for shifts or MulHigh. A 491,520-case mask/facts differential passes.
Final optimized chain is 0.9876 of the starting tree and 1.0086 of HEAD;
pressure is 1.0022 of the starting tree and 1.0172 of HEAD. Thus the cheaper
path improves chain but does not demonstrate a pressure gain. Its final
pressure profile has Stream.Append at 17.27% cumulative, versus the review's
21.8% after the first mask consolidation. The separate mask and provenance
callbacks remain part of the approved contract. No stronger performance claim
is made for this change.

Final acceptance: native root/backend/workspace-off/poison/race/vet/e2e gates
pass on Go 1.26.9 and 1.27.2; all cross-target compiler shards pass on both.
System QEMU 8.2 internally crashes in unchanged arena/binding tests, including
before binaries. Official static QEMU 10.0.13 was checksum-verified and
unpacked only under the review workspace; its matrix passes, including
POWER8/9/10. No host packages, binfmt or service configuration were changed.
The final feature sweeps execute 342,504 inputs without result/memory
mismatches. The 41,751 mutation records have no panics or unexpected
validation failures; 155 callable-Go proof rejections are expected policy.
Retention passes on both Go versions. New scratch consists of alloc.predStack
and predicatePlanScratch's seen/ID/unique/apply maps and BDD nodes, with
poisoning, clearing, decay and budget accounting.

The fresh differential has 209,492 before rows and 209,673 after rows. Its
8,482 changed records are explained by fixes 1-6 and Pressure(1)'s generator
repair; a 75,348-row functional-only replay has zero unexplained changes.
There is one intentional OK-to-limit transition: riscv64 baseline seed
2611060054 needs a 160-byte frame after excluding atomic scratch registers
from pinned homes, rather than the unsafe 128-byte frame. Reverting only that
home exclusion restores the old size. The 128-byte budget must therefore be
rejected. Direct Go callees on managed 386 still require narrowing; a fresh
differential caught an initially too-broad exemption, and the final exemption
applies only to managed C callees. The regression uses ConstNative so its
fixture is valid on emitting hosts of either pointer width.

Production exported identifiers added, removed or changed in this round: zero.
The initial staged diff and HEAD remain unchanged; all work is uncommitted.

Percentage clarification for the preceding entry: final arm64 baseline chain
compile time is about 12.5% lower than the starting tree (ratio 0.8749);
equivalently, the starting tree is about 14.3% above the final result.

## 2026-11-07 — Register views and overlays implementation

Implemented the approved register-view plan with private operand-field tables
on all six targets. Each entry records spelling and storage identity; x86
high-byte views include a bit offset. POWER FPR n aliases VSR n and VR n
aliases VSR n+32. ARM S/D/Q/V and LoongArch f/vr/xr views share storage.
i386 reserves a depth-checked x87st view without an allocation class.
No production exported identifier or signature was added or changed.

The observable changes are the approved ARM RegisterName(31) descriptor
"SP/XZR", ARM field-specific SP/WSP or XZR/WZR listings, and rejection of
requested r0 storage in POWER RA-zero fields. Validation precedes expansion:
intentional literal-zero li/lis, indexed zero addends and division selection
remain encodable; the r0-source addi-to-addic fallback remains. Fourteen new
rejected FORMS rows enforce the remaining documented RA restrictions. The
FlagState.Modified comment now includes FlagOther.

Raw integer formatting was replaced with static spelling views. Eager string
lookups were rejected for retained LoongArch listing operands: boxing them
added an allocation per name even during byte emission. Compact numeric view
references, resolved only by the existing plannedText.String, retain the
original allocation counts. Calling even a small packing helper pushed rrr
past Go's inlining budget, so its direct numeric expressions are deliberate.
Spelling spans into constant blobs keep the view tables pointer-free. ARM
and i386 FP transfer closures delegate formatting to text-only helpers;
otherwise view lookup costs disabled inlining in byte-only plans. The i386
GP/XMM domains share an eight-entry extent; their combined validation keeps
forbidden bits while avoiding repeated operand range loops.

The compiler differential alone exercised only CSEL register-31 listing
changes. The documented-form mutation matrix and independent ISA decoder
also caught ARM immediate SP fields (including narrow-count arithmetic and
MulAdd's distinct ZR source). This is why raw operand-field tests complement
compiler-only differential tests. The x86 decoder checks both byte ModRM
fields and REX; alias tests check storage separately from spelling.

The final-source differential has 209,854 configurations on each side, no
acceptance/report changes and no unexplained changes. Only 708 ARM listings
change, containing 1,009 CSEL lines now naming XZR. Their line changes were
replayed; the raw overlay dump covers 37,845 cases and has only 27 new POWER
rejections plus ARM field-name changes. The final dump exactly matches the
validated post-refactor dump. Canonical cross-target emission covers 50,232
configurations and 38,821 successful byte encodings, all identical, across
both tiers, both stack practices, ARM LSE and POWER10. The scratch bridge
uses symbolic gateways so host function addresses do not contaminate hashes.

The documented-form matrix covers 33,640 register mutations, including unused
fields. Size-query comparisons cover 1,585 common forms: no allocation
increases, 34 amd64 and 32 arm64 improvements. The simple move query stays at
zero on all six targets, and LoongArch's reused-assembler query stays at zero.

All 18 native suite invocations pass on Go 1.26.9 and Go 1.27.2: root/backend,
workspace-off, scratch-poison, race, vet-all and e2e. All 84 QEMU package/shard
runs pass on those toolchains, including 386, amd64, riscv64, loong64 and
ppc64le POWER8/POWER10; all 40 cross-test binaries build. QEMU and sysroots
are the existing workspace-local copies, with no host installation. The
production API inventory is unchanged; gofmt and git diff --check pass.
The 1,553-file before-source manifest is intact and the initial staged diff
is byte-for-byte unchanged.


The timing gate passes after controlled longer rechecks. The exact final
binary's full CPU5/GOMAXPROCS=1 sweep covers 210 target/tier/workload cases,
two samples per side at 150ms in alternating and reversed order. Its 31
outliers and five controls were measured independently with four balanced
pairs at 600ms. Five short medians remained above 1.01 (maximum 1.0444 on
RISC-V calls). Those five and two controls were then measured with six
balanced two-second pairs per case after all other test/build jobs exited.
All seven longer medians pass (after/before):
- 386/base/chain: 0.9983.
- 386/base/loops: 1.0044.
- arm64/base/fp: 0.9985.
- arm64/base/sha256-scalar: 0.9930.
- loong64/base/loops: 1.0079.
- loong64/opt/deep-scope-loops: 0.9977.
- riscv64/opt/calls: 0.9909.

The 210-case acceptance table retains every case and substitutes its
higher-precision recheck where available. Its maximum is 1.0087,
loong64/base/scopes (0.87% slower).
The shorter outliers are retained as measurement history. RISC-V calls has
multiple allocation-size/time clusters across processes; a five-second
profiled i386 loop comparison measured 1,535,355 -> 1,533,128 ns/op despite
its slower short unprofiled median. These results justify longer balanced
samples before treating small full-suite deltas as regressions. The benchmark
lowers prebuilt IR and emits a Template on host ARM; IR construction is
outside the timer. Raw commands, binary hashes, quiet-host observations,
profiles and per-case provenance remain in the task workspace. Both register
view implementation and timing TODO entries are closed.

All work remains uncommitted. The pre-existing staged diff is preserved. No
host package, binfmt, service, container or persistent Go setting was changed.

## 2026-11-07 — Scope-relative Var slots: feasibility and API impact

Question (user): sibling-scope spill-slot sharing was closed as won't-do in
the 2026-11-06 sweep; can it be achieved by laying slots out along the outer
nesting scope? Analysis only; no code changed and the TODO item stays closed
until the user decides to reopen it.

Scheme: a scope's base slot is its parent's base plus the words of the
parent's own Vars; a Var's slot is its region's base plus its offset within
the region. Siblings share a base, so `ReservedSlots` becomes the maximum over
root-to-leaf scope chains instead of the sum of all Var words. Entry slots,
label-parameter slots and edge temporaries stay above that maximum.

Soundness rests on existing IR rules, not on new analysis:
- a Var is storage for its region's lifetime, and Get/Set are valid only
  while that region is entered (docs/ir.md §7, :456, :471);
- an edge cannot cross a scope boundary (docs/ir.md :381), so two siblings
  are never entered at once;
- re-entering a region re-runs its declarations (entry-sequence rule, :464),
  so no value survives from an earlier instance or a sibling;
- captures have `Declaration == Region.Enter`, so they belong to the child's
  range; outer Vars live in ancestor ranges, so Enter spills and Leave reloads
  of outer homes never touch a sibling range.

This differs from the reuse rejected in round 6, which was liveness-based and
changed allocation, lifetimes and listing offsets. The scope-relative layout
changes offsets and frame size only; register homes, lifetimes and scheduling
are untouched. In the optimized tier, programs whose Var IDs already follow
region preorder and that have no Vars in sibling scopes get the same layout as
today, so their listings stay byte-identical. It removes the documented case
where 4,100 sibling one-word Vars exceed the ~4,096-word spill budget.

Home plan finding (API impact): none. Every reader maps Var to slot
(`compile/scoped_variables.go:255`, `compile/allocation_online_homes.go:45`,
`compile/compiler.go:1204`, `backend/machine/home_plan.go:30`); nothing maps a
slot back to a Var or assumes slot numbers are unique. `machine.HomePlan`
already carries `Slots`, `Words`, `Parents` and `VariableRegions`, and only
the values of `Slots` and `ReservedSlots` would change. `machine.Home`'s
"Slot is always reserved" stays true. `compile.LimitSpillWords` already means
"the spill storage a function needs"; it just reports less. `abi.EmissionReport`
keeps its fields, with smaller frame and spill sizes where siblings had Vars.
A hand-built `HomePlan` could already give two Vars one slot, so this is an
implementation detail, not a contract change. Needed text changes, not API:
the `HomePlan.Lookup` comment ("globally assigned spill slot") and the
fixed-storage statements in ARCHITECTURE "Scopes and variable homes", the
closed TODO entry and the scopes LTM. No consumer document under `README.md`
or `docs/` promises one slot per Var.

Cost: the optimized tier is the loop at `compile/scoped_variables.go:46-50`
plus a preorder base computation, but most Vars there are promoted to SSA, so
the gain is mainly for unpromoted Vars and the limit case. The baseline tier,
where every Var has a home, hands out Var homes and cross-block value homes
lazily from one monotonic counter (`compile/baseline_alloc.go:931`, `:1023`);
rewinding it at Leave is unsound because a value exported across Leave may
hold a slot above the mark. It needs a separate scope-laid-out Var area, which
changes baseline listings more widely. Rejected alternative: leave it to front
ends to declare one Var in the common outer scope; that works today but keeps
the Var live across the whole parent.

## 2026-11-07 — Scope-relative Var slots: stage 1 rejected by report gate

Implemented the optimized-tier scope-relative layout as a two-stage experiment,
then restored its source and tests to the handoff's before snapshot. No stage
landed; the baseline stage was not attempted. The handoff explicitly requires
stopping a stage that fails acceptance and keeping the last passing stage.

The prototype assigned each region a base after all ancestor Var words,
including captures, and reused sibling storage. It used one existing
homeBuffers table and temporarily reused/restored the plan's parent map;
there was no new exported identifier, signature or scratch field. Sorted scope
IDs have lower-ID parents, so the work is O(Vars + scopes). A chain/preorder
fast path retained the old layout. The reused layout routine allocated zero
in AllocsPerRun. Stack areas stayed first, and entry/label/export/edge storage
stayed above the Var maximum. Scalarized vector Vars, FP widths, 386 pairs and
the allocator's existing VectorSlotParity rules were retained.

Targeted native and QEMU tests passed on 386, amd64, arm64, riscv64, loong64,
and ppc64le POWER8/POWER10 with Go 1.27.2. Each execution profile ran 16 mixed
scope programs in both tiers and stack practices against irinterp over four
inputs, including captures, repeated scope entry, nested siblings, FP/vector
Vars and exports used after another sibling. The optimized tier also compiled
4,100 one-word sibling Vars for every target and executed them on each native
or emulated target. These tests did not reject the layout's semantics.

The full differential produced 221,502 records on each side across all nine
corpus modes, six targets, both tiers/stack practices and the ISA profiles.
All 21,870 changed listings were eligible: 21,529 sibling-only cases, 208
with siblings and out-of-order Var IDs, and 133 out-of-order-only cases.
Baseline output was unchanged. There were 21,685 changed reports, 937 changed
host-native byte rows, 116 newly successful rows after frame constraints
relaxed, and 151 changed errors as earlier frame failures stopped masking
later checks (112 location/prefix changes, 38 call-boundary rejections and
one unavailable 386 FMA). No common successful row increased code, frame or
workspace bytes. Another 6,334 records changed only private slot diagnostics.

The stopping condition was the report gate: 38 LoongArch rows lost R19/R20
clobbers when smaller frames or spill offsets stopped needing their address
expansions (17 lose both, 16 R20 only, five R19 only). The rule permits report
changes only in smaller spill/frame sizes. In pscope seed 2611070005,
loong64 C/Plat, reserved homes/entry words fall 267 -> 79, referenced spill
words 279 -> 91, frame bytes 2,240 -> 736, and code bytes 16,160 -> 14,768.
R20 disappears from ClobberedRegisters: the old large-frame prologue writes
it, while the small-frame prologue does not. Report comparison caught this
extra effect change even though execution tests passed. Keeping that tighter
clobber report would widen the stated acceptance; retaining artificial writes
or inaccurate resource reporting solely for equality was not pursued.

Compile benchmarks and the full Go 1.26/1.27 poison/race/vet/e2e/package matrix
were not reached: the report-field gate had already rejected the stage. The
legacy spill-budget and home-planning tests pass after rollback. All Go files
and tests match the initial snapshot again; only the experiment's documentation
and TODO record remain. The scratch workspace scope-slots-20261107 keeps the
prototype patch/tree, full records, classifications, counterexample replay,
slot-identity audit and scope-workload slot/frame table. No commit, staging
operation or host configuration change was made.

## 2026-11-07 — Optional IR pass layer; the predicate planner leaves compile

Review of the follow-up round found that its per-predicate planning bound,
`min(4 x expanded nodes, 64)` (`compile/predicate_plan.go`), gives back much
of the sweep's shared-predicate code-size gain: over feat seeds
2611370000-2611371499 total code is 6.5-17% larger than with `4 x expanded
nodes` alone (amd64 +16-17%), single programs up to 30x, while still below
HEAD. The 64 ceiling bought about 3.5 ms on the baseline tier of a hostile
120-predicate program, to meet a 2x-of-HEAD acceptance the reviewer had set.

Decision (user): rewriting predicate expression structure is not the
compiler's job. The IR contract already charges front ends for shared
subtrees (the 16,384 expanded-node budget) and tells them to split
conditions or compute values. The planner moves into a new pluggable
IR-to-IR layer on top of the compiler, off by default:

```go
package opt
type Pass interface { Run(p *ir.SealedProgram) (*ir.Program, error) }
type Pipeline []Pass
func (pl Pipeline) Run(in ir.Input) (*ir.SealedProgram, error)
type SharedPredicates struct{ StepsPerNode int }
func (SharedPredicates) Run(p *ir.SealedProgram) (*ir.Program, error)
```

The user approved these signatures. Passes take a validated, borrowed
SealedProgram (analyses available) and return a new Program or nil for
"unchanged"; the pipeline validates each pass's output. `compile` does not
import `opt`, so "off by default" holds by construction.

Rejected alternatives: tuning the in-compile cap (the bound would stay a
compiler-owned policy over front-end structure); deleting the planner
outright (the transform is still useful to front ends that want it); a
`compile.Func.Passes` field (it would make compile depend on the pass
layer). Known migration risks: an IR rewrite must create labels in the
destination scope and keep `Values` complete, and anchored (Carry/Overflow)
comparisons that move into later blocks may lose flag reuse, so the pass is
measured against the uncapped in-lowering planner rather than required to be
listing-identical.


## 2026-11-07 — Optional IR passes and shared-predicate planner move

The user approved `opt.Pass`, `opt.Pipeline`, `opt.Pipeline.Run`, `opt.SharedPredicates` with `StepsPerNode`, and its value-receiver `Run`. Compilation runs no IR passes by default. Both predicate traversal bodies now match HEAD a1fb01f exactly; planner scratch/accounting/decay hooks are gone, while paired-386 flag invalidation, predStack liveness, dominance scratch separation and expanded-input validation remain.

The optional pass reuses iterative reduced ordered decisions and first-appearance leaf order, with 4 times expanded nodes as the default apply allowance and no fixed ceiling. Per-call scratch retains no inputs. Mutable pipeline inputs and changed pass outputs are detached and validated; unchanged sealed identity and wrapped validation errors are preserved. Keeping the first decision in its original segment preserves available local flag reuse; later decisions use dominance and labels in the segment's end scope. Tuning the in-compiler cap was rejected because rewriting policy would remain in compilation; deleting the planner would discard a useful explicit transformation; `compile.Func.Passes` was rejected because compilation would depend on a higher pass layer.

A critical-edge/argument test found that folding a branch could orphan a parameterized block, invalid even if unreachable. An unreachable jump-only predecessor preserves its argument declarations and arbitrary scalar/vector/mask types without renumbering instructions or scope metadata. Pure Builder DAG fuzzing missed this class because ordinary Builder labels have no parameters. Tests also cover non-root end scopes, exits, anchors, switches, irreducible control and wide return parts. Negative work bounds are checked before multiplying to avoid wrapped positive budgets.

Five variants each produced 218,030 differential records over all requested generators, six targets, both tiers/stacks, LSE and POWER10. Default compilation changes 12,207 listings and 12,192 reports, all in shared-predicate programs, with no changed success/error statuses. Other HEAD differences retain earlier sweep fixes. Optional output rewrites 131 programs; 192 anchored decisions move to new blocks in 75 programs and lose cross-block flag eligibility. Aggregate code size versus uncapped in-lowering planning peaks at +1.174% (optimized 386); the transformed 386 subset grows 26.3%, including a 4,964 -> 41,056 byte example with 5,136 extra moves and a 400 -> 2,464 byte frame. All 22 new compilation rejections use an explicit 128-byte frame budget; 110 previous rejections become successful. The transfer-overhead follow-up is in TODO, and the consumer reference explains possible frame growth.

Native Go 1.26.9/1.27.2 gates, standalone and poison modes, race/vet/e2e, and all QEMU target/profile checks pass. Two cumulative 386 compiler shard timeouts pass on identical big-core reruns; raw failures remain recorded. Final DAG/interpreter fuzzing completes 142,871 cases in 60 seconds; concurrent pipeline use passes under race with four Ps. Static containing objects shrink by 160 bytes; a repeated-predicate optimized scratch fixture loses an estimated 2,162 retained planner bytes (planner-specific accounting, not whole-heap claims).

CPU5/GOMAXPROCS=1 balanced benchmark measurements: 210 workload/target/tier cases, maximum paired median change +4.629% (BenchmarkZZX/loong64/opt/outer-values-threaded); adversarial public Compile ratios versus HEAD: optimized 0.9933, baseline 1.0006. The default compile-time +1% gate is NOT MET: 38/210 cases exceed it, maximum +4.629%. Other host cores remain heavily active; accepted runs have no detected CPU5 external runtime interference. Padding/sizing trials were not reliably beneficial and remain scratch only. TODO records the acceptance gap. Complete code-size tables, allocations, pass time, scheduler checks, API inventory and raw evidence are in `.agents-workspace/tmp/opt-pipeline-20261107/report.txt`. The before snapshot, HEAD and pre-existing index are preserved. No commits or host configuration changes.

## 2026-11-07 — Independent review of the follow-up and register-views rounds

Snapshots: follow-ups pre `review-staged-20261106/before`, post (= register
views pre) `register-views-20261107/before`, register views post
`scope-slots-20261107/before`. Three parallel reviewers (differential, fixes,
performance).

Register views: accepted. 10,400,893 listing configurations over nine
generators, six targets, both tiers and 23-27 configs: the only differences
are 231,230 arm64 listings changing register-31 spelling (`csel ... X31` ->
`XZR`), with identical bytes, normalized listing hashes and reports.
2,585,932 compiled register-31 lines agree with GNU objdump (153,112 did not
in the pre tree). 688,584 cross-target byte keys identical. Raw form
mutation: 28 (differential) / 351 (fixes reviewer, wider mutation) new ppc64
rejections, all r0 in RA-zero fields, several of which the pre tree encoded
as wrong code (ShiftBy C=r0 through `isel` read literal zero). Exported API
inventory (3,078 identifiers) unchanged. No size-query allocation increase
over 2,397 documented forms. Compile time: two rows at +1.0-1.3%
(amd64/base/outer-values, loong64/base/tiny) in both orders, attributed to
binary layout (the changed target code got faster; extra time is in
unchanged compile functions); accepted. Pre-existing gap the new spellings
exposed: arm64 CountZeros/Select/ShiftBy/Divide/Dec accept register 31 in
operands one expansion instruction encodes as SP and another as XZR (machine
API only; compiler never allocates 31).

Follow-ups: items 1-10 fixed. Ablation by reverting items singly and in
combinations attributes every changed key (feat 349,914; featflat 45,951;
rand 4,014; ...) to items 1-6; items 7-10 change nothing over 2,520,000 feat
keys. The five panic seeds (354 panics in pre) and the 386 Overflow-And
miscompile are gone. 27.2M executions against irinterp natively and under
QEMU 10 (amd64, 386, riscv64, loong64, POWER8/9/10): 0 mismatches outside
764 NaN-derived memory words in rand, identical on every tree. Poison build
identical; 424,000 concurrent comparisons (87,200 under -race) clean.
Unintended: item 4's absolute 64-step cap made 281,462 feat listings grow
(+16.2% over changed seeds, worst 200x); removing only the cap brings output
back to the uncapped planner on 987 of 1,000 seeds. Superseded by the
user's decision to move the planner into `opt` (entry above). Item 1's
conservative flag-fact clearing costs +45% on one 386 program, +0.09%
overall. Performance: arm64 baseline back to HEAD (0.997x), amd64 opt
about +1% vs HEAD (was +2.5%); the sweep is 3-21% faster than HEAD per
target/tier geomean. arm64 tiny is +2.5% vs HEAD because the sweep
resolves the CPU profile three more times per lowering
(`compile/backend_arm64_target.go:154`, `:174`, `:177`). Retention
deltas about 1 KB; predicate scratch decays. QEMU: all ten CPU configs pass
except 386 `qemu32,-sse3` TestBaselineFloatLibm, which fails identically at
HEAD (emulator fma). Test layer notes: only the differential's wide feat
sweep and the fixes reviewer's code-size ablation caught the cap's size
loss; the implementer's existing DAG size tests did not. Follow-ups:
`.agents-workspace/tmp/review-rounds-20261107/handoff-followups2.md`.


## 2026-11-07 — Register-view review follow-ups 2

The register-view and follow-up rounds were accepted by independent review. This handoff keeps their behavior and the completed optional-pass round. ARM lowering now binds the validated Target CPU contract before detaching its feature list and retains it when reports copy the CPU. A private marker fits beside the existing option bool; baseline leases bind directly from the immutable target. A second profile value in every options copy was rejected as unnecessary storage/copying; repeated resolution after harmless slice detachment was rejected because ownership changes do not change the CPU contract. Detached-profile and alternating baseline-lease tests cover LSE selection, sizes and both encoders.

Raw ARM forms could mix register 31's SP and ZR meanings: narrow CountZeros A, Select B, saturating ShiftBy C, all-ones quotient Divide C, and flag-preserving Dec A. They now require the strict xn view in byte/text/size paths, including the overlaid-register diagnostic. Consistent SP/ZR forms remain valid. The regression covers 26 rejected forms under both stack practices, ordinary-register neighbors and nine legal overlay forms; six rejected documentation rows pass TestDocumentedForms. Reviewing every immediate/SP-addressing expansion found no additional mixed operand. Compiler execution missed this raw-machine bug because allocation excludes 31; encoding/size agreement alone also missed it because both paths agreed on the wrong SP field.

The optional paired-predicate change was not taken: every emitted CMP overwrites all Sign/Zero/Carry facts currently represented by FlagState, so invalidating the actual modified mask retains no additional fact. Retaining old arithmetic provenance across high/low-word short-circuit paths needs a stronger path-specific proof or replacement comparison facts. The conservative fix and exact Overflow-And repro pass on QEMU 386, both tiers. The full output differential caught an implementation mistake in the naming cleanup: the shared ARM/RISC-V table also renamed ordinary RISC-V X31 in 14,848 baseline reports (no listing or byte changes). Restoring the shared X31 entry and documenting ARM's exclusion, with a cross-architecture naming/allocation test, removes the regression. ARM-only register-view tests had not caught it. Cleanup moves the backend README paragraph, removes redundant raw ARM bounds in favor of the field table, names the overlaid register constant, types LoongArch field constants with explicit packing conversions, documents ST(0)'s sole depth-one x87 form instead of testing a constant true condition, and documents why ARM cannot reach the shared X31 entry.

Final CPU5/GOMAXPROCS=1 timing against HEAD a1fb01f uses ten independent processes per side, two seconds per workload, alternating and reversed. Optimized tiny's paired median is 0.982527x (forward 0.982244, reversed 0.986746); baseline is 1.002408x (forward 1.000000, reversed 1.006436). Both tiers/orders pass the +1% gate. CPU5 preflight and external-runtime/child-CPU checks reject detected interference; other cores remain active, so this is not evidence of a globally idle host. The unchanged-harness measurements time Lower plus host Template with prebuilt sealed IR and Target. The separate optional-pass 210-case default timing gap was not remeasured or closed.

Both pre/post corpora contain 218,030 records across the requested generators, six targets, both tiers/stacks, ABI/context/frame variants, LSE and POWER10: zero changed listings, encoded-byte hashes, reports or success/error results. Native Go 1.26.9/1.27.2 normal, standalone, poison, race, vet and e2e gates pass, as do 40 final QEMU binary artifacts and 84 final package/shard checks, including POWER8/POWER10 and GOMAXPROCS=1 on RISC-V. Any compiler shards listed before the final name-fix rebuild were rerun in full with the new regression; raw preliminary statuses remain separate. The API inventory is empty; no production source was added/deleted; the before snapshot, HEAD and original staging index remain intact. Commands, raw evidence and the report are in `.agents-workspace/tmp/review-rounds-20261107/followups2/`. No commits or host configuration changes.

Prior review acceptance (not new measurements): amd64 baseline outer-values was +1.0-1.1% and loong64 baseline tiny +1.0-1.3% (about 12 ns of 1.1 us), in both orders. Changed target code became faster; extra time was in unchanged compile functions, attributed to binary layout and accepted. The review's 764 random memory differences were NaN-derived payload/sign differences, pre-existing and identical across trees. Remaining HEAD costs, the approval-dependent POWER RA-zero spelling, and QEMU 10 qemu32,-sse3 FMA behavior are recorded in TODO.

## 2026-11-08 — Independent review of the opt pass-layer and follow-ups 2 rounds

Three reviewers (differential/semantics, fixes/design, perf/QEMU) checked the
`opt` round (planner moved from compile to `opt.SharedPredicates`) and the
follow-ups 2 round. Both are accepted; follow-ups are in
`.agents-workspace/tmp/review-opt-20261107/handoff-followups3.md`.

- **Default output.** Over 5.56M keys (implementer corpus plus new seeds,
  six targets, both tiers, CPU profiles), the opt round's differences are
  exactly the planner removal: a T0 copy with only the two
  `sharedPredicatePlan` call sites stubbed equals T1 on every key. HEAD lowers
  every DAG program byte-identically to its tree-expanded form, and so does
  T1. Follow-ups 2 changed 0 keys.
- **Pass semantics.** 211,511 fuzzed programs (145,676 rewritten) across
  StepsPerNode settings including negative and huge values: no error, panic,
  invalid output, aliasing, input mutation or nondeterminism; irinterp
  agreement except NaN-unspecified originals refined by the rewrite.
  1.84M executions (arm64 native, QEMU 386/amd64/riscv64/loong64/ppc64le) with
  0 pass-caused mismatches. Contracts, idempotence, -race and poison clean.
- **Bug class: rewrite exceeds limits the original met.** The pass grows
  optimized-tier frames and register pressure: `nyanjit.Compile`'s call-frame
  limit (640 / 240 bytes, `backend/execution/code.go`) rejects programs whose
  original compiled (386 302, ppc64le 21, amd64 13 on a 3,000-seed feat set),
  and one 386 program hits `ErrBackendLimit` in allocation. The implementer's
  corpus measured only `Lower`, so the claim "no new rejections" missed the
  execution-layer limit. Lesson: acceptance for an IR rewrite must compile
  through `nyanjit.Compile`, not only `Lower`.
- **Code size.** Totals shrink on every target and tier (386 opt -5.2%,
  others -5.9% to -13.7%; baseline -5% to -10%), but 386 opt grows on 13,683
  configs (2,348 over 2x); worst feat 2611070144, 6,031 -> 41,056 bytes.
  Mechanism: the optimized tier threads every cross-block-live value through
  each new block's parameters, so each new edge copies all live values (on
  386 about 160 movs per edge through memory). The baseline tier keeps fixed
  homes and shrinks. This is a general weakness of value threading under many
  small blocks, not of the pass; sent as investigate-only.
- **Compile time.** The opt round's failed gate (38/210 rows over +1%, max
  +4.6%) is data layout: removing the planner's 160-byte scratch field shifts
  later baseline engine fields; padding it back drops 31 rows over 1% to 8.
  Optimized tier slightly faster. Follow-ups 2 arm64 tiny: opt 0.979x, base
  1.003x of HEAD. Allocations and retention unchanged; default compile of the
  120-predicate probes now matches HEAD memory (bdd120 base 1.62 MB -> 543 KB).
  The pass itself gives up on bdd120 after 9.35 ms and 21.5 MB.
- **Pre-existing, found incidentally.** arm64 ORR/EOR immediate with
  destination 31 encodes SP (the follow-ups 2 sweep covered only
  flag-setting forms). The ppc64 encoder builds a map literal for every
  instruction (`atomicReservationWord`), 51-59% of ppc64le baseline compile
  time on fp and calls workloads.
- **Coverage gap.** `workload.All()` contains no shared predicate, so the
  compile benchmarks never exercise the pass or the old planner.
- QEMU 10: 109/110 jobs pass; the failure is the known 386 `qemu32,-sse3`
  libm fma result. Go 1.26 gates were not run by either round.

## 2026-11-08 — Opt review follow-ups 3 and pass-through home investigation

- Expanded optional-pass contracts: fewer comparisons do not imply smaller
  optimized code or a smaller frame/register requirement. Keep the original
  for fallback on code growth or stack-budget, callable-frame or allocation
  rejection. `Lower` acceptance is insufficient. Actual `nyanjit.Compile` on
  ARM feat 2617275706 accepts the original and rejects the rewrite's 960-byte
  frame against 640. Native-width QEMU 386 feat 2611070791 returns documented
  `ErrBackendLimit` in fragment 16 under NoUse and Platform; no error-kind fix
  was necessary. Generating that seed on the 64-bit host misses the limit.
- Fixed ARM logical-immediate ORR/EOR destination 31: it writes SP with either
  flag setting, so byte/text/size paths now require strict `xn`. AND without S
  is strict too; ANDS retains ZR. Named the overlaid register independently of
  the register count. Added the operation/width/flags rejection matrix and six
  documented forms. The earlier expansion-focused sweep missed opcode/S-bit
  dependent single instructions; the new tests catch that class. Re-sweep
  includes existing signed-narrow CompareSet strictness and every form family
  (details in the work directory's arm64-register-sweep.txt).
- Replaced PPC `atomicReservationWord`'s per-instruction eight-entry map with
  a switch. Canonical baseline register names take digit arithmetic; Atoi
  remains for accepted noncanonical spellings. Listings, bytes and reports
  remain identical for POWER8/9/10 and both tiers. Six balanced CPU-5 pairs
  (GOMAXPROCS=1): base/fp 2.835 ms -> 1.126 ms (paired ratio 0.3993),
  base/calls 4.174 -> 1.629 ms (0.3905), opt/loops 13.931 -> 12.687 ms
  (0.9115). The report retains all 34 rows, bytes/allocations and raw pairs.
- Reuse planner maps/stacks within one Run, clearing each predicate's state
  and preserving work accounting and immediate exhaustion. Rejected a global
  pool: Run-local storage keeps concurrent ownership simple and needs no poison
  protocol. A bounded map-free sharing probe avoids planner maps for trees.
  Built-in owned output is sealed directly; custom pass output still clones.
  Rewritten terminal edge argument arrays are detached per step before sealing.
  The ownership test now checks direct Run output; the former seal clone hid
  that aliasing. Also fixed independent error assertions, transitive/nonempty
  import-graph checks, the obsolete i386 helper and README/TODO placement.
- Six balanced CPU-5 pairs: direct bdd120 Run 9.252 ms, 21,485,760 B,
  17,400 allocations -> 3.585 ms, 120,280 B, 87 allocations (0.3878);
  Pipeline bdd120 9.204 -> 3.621 ms (0.3936), diamond120 Pipeline
  3.524 -> 1.833 ms (0.5200). bdd1 Pipeline 76.660 -> 68.962 us
  (0.8989). Canonical pass outputs/unchanged identity match before on
  15,925 review-generator rows, including 7,609
  changed outputs; generation/injection errors remain explicit.
- Item 2 remains scratch-only, with no production threading/home/copy change.
  The prototype merges only scalar label parameters whose every incoming value
  resolves to one non-parameter origin, assigns one reserved memory home, and
  exports an existing canonical EntrySlot without re-spilling. Cyclic/nontrivial
  phis, vector/mask values and register-home coalescing remain separate. This
  improves pass-through memory homes without assuming expression equivalence
  or ignoring loop edges. A bounded worklist and stronger interference/lifetime
  analysis are preferable to landing its repeated scans and per-parameter
  allocations as-is.
- On feat 2611070144, optimized 386 pass code 41,056 -> 32,688 bytes;
  reported frame 2,464 -> 640 (explicit local reservation 2,448 -> 624,
  plus 16 saved bytes), exact mov instructions 5,768 -> 4,569. Original code
  stays 6,031 bytes. AMD64 pass code 9,138 -> 6,200, frame 1,760 -> 496.
  Baseline is unchanged. This removes only part of the copies and does not
  establish default callability (386's default limit is 240). The default
  mixed-corpus estimate changes 403
  programs' listings; pass-output prototype differences and size/frame/workspace
  totals are retained per target/tier. Seed compile paired ratios: 386 0.8301,
  PPC 0.9004, ARM 1.0354, Loong64 1.0670. Ordinary 42-row compile geomean
  is 1.0031, with additional analysis allocations. Native ARM and QEMU 386
  bounded interpreter/execution checks found no mismatches; adoption remains
  a user decision in TODO.md, with production-grade work still needed.
  Seven tight-budget configs grow code (six 386, one RISC-V), with three
  allocation/retry report changes; coalescing is not monotonically smaller.
- Recorded the independent review's layout acceptance: the opt round's 38/210
  rows above +1% (max +4.6%) arise from removing the planner's 160-byte field
  and shifting later baseline fields. Its T1 padding experiment reduces 31
  above-1% rows to 8, geomeans 0.996-1.004; hot functions differ only in field
  offsets. PPC base/calls +1.1% is placement, Loong opt/outer-values-threaded
  +1.0% is noise, and optimized generally improves. Follow-ups 2 ARM tiny is
  accepted (opt 0.979x, base 1.003x). No padding added. `workload.All()` has
  no shared predicates; docs say ordinary compile benchmarks do not measure
  pass planning, and TODO tracks a representative workload for another round.
- Validation: Go 1.26.9 and 1.27.2 root/backend, GOWORK=off, scratch poison,
  race, vet-all and e2e all pass. Both toolchains' QEMU matrix passes 54 runs
  each on 386/amd64/riscv64/loong64/PPC8/PPC10, including opt and PPC encoder.
  Production default and pass-enabled differentials each compare
  253,114 rows across six targets/two tiers
  with zero listing, byte, report, error or canonical-IR differences. Initial
  hardened comparisons drew fresh blinding randomness (16,722 default rows);
  deterministic per-key random readers in scratch were required to compare
  exact bytes/reports rather than normalize their differences away. All inputs,
  raw outputs, commands, benchmark contention guards and prototype evidence
  are under `.agents-workspace/tmp/review-opt-20261107/followups3/`.
  No API change, commits, staging or host configuration changes. The snapshot,
  existing index/HEAD and pre-existing journal prefix are preserved.

## 2026-11-08 — Scope-relative retry: out-of-preorder code growth counterexample

- Retried the scope-relative Var layout with the user-approved relaxed rule:
  smaller frames may remove address-expansion clobbers. Reapplied the complete
  first prototype, including HomePlan.Lookup's comment and the sibling-limit
  test changes. No new exported identifier or signature was needed.
- The broad differential passes the relaxed rule: 211,766 rows, 21,882 changed
  common-success listings (21,541 sibling-only, 208 sibling plus out-of-order
  Var IDs, 133 out-of-order-only), 116 new Lower successes, no new rejection.
  All six targets/two tiers, both stack practices, ARM LSE, POWER8/9/10 and
  all nine generators are covered. Actual host nyanjit.Compile acceptance was
  checked on 31,642 rows: 564 newly fit and none newly reject. Rejected-program
  error changes are classified in the report rather than discarded.
- Clobber changes are exactly the original 38 LoongArch cases: 33 frame and
  five workspace cases; R19 drops in 22 and R20 in 33 (17 both, five R19-only,
  16 R20-only). No register is added. Replayed every case: removed writes are
  ORI/ADD.D for memoryBase's out-of-signed-12-bit offsets and ADDI.D for the
  large-frame prologue. These registers also serve other expansions, but their
  dropped writes in these cases are specifically frame/address construction.
  The relaxed rule fixes the earlier stopping condition without artificial
  writes or inaccurate reports.
- New acceptance failure: a valid program with 300 ancestor Vars, two sibling
  scopes with 24 hot Vars each and loop re-entry. Reversing Var descriptors and
  consistently renaming Get/Set IDs preserves valid IR and semantics. With
  promotion disabled, the prototype changes RISC-V code 18,024 -> 18,228 bytes
  and frame 5,136 -> 4,944; LoongArch code 16,080 -> 16,304 and frame
  5,136 -> 4,928. Clobber sets remain equal. Other tested targets do not grow
  code. This is code-size growth despite less storage, not a wrong-result
  finding.
- Mechanism is visible in the hot loop: an access at 408(SP) moves to 2,608(SP)
  when later-ID ancestor Vars are placed before the child. RISC-V replaces a
  direct load/store with LUI/ADDIW/ADD plus the memory operation; LoongArch uses
  ORI/ADD.D plus load/store. Fewer total slots do not imply smaller offsets
  for every Var, especially under arbitrary valid Var numbering and weighted
  accesses. The broad corpus did not expose growth; the added Var-ID-permutation
  resource audit did. Future slot-layout validation needs such threshold and
  access-frequency cases, not only total frame/spill measurements.
- Stopped stage 1 and restored every Go source/test byte-for-byte to the fresh
  snapshot, as the handoff requires when a stage fails. Stage 2 was not started.
  Keeping the prototype would violate the explicit no-CodeBytes-growth rule;
  a conservative legacy-layout fallback would be a separate design choice and
  is tracked in TODO. The retained implementation still has fixed sibling
  storage and its previous 4,100-sibling limit. No API, commit, staging or host
  configuration change was made.
- Validation of the unretained prototype: Go 1.26.9 and 1.27.2 native root and
  backend (workspace/off, poison), race, vet-all and e2e all pass; both QEMU
  matrices pass (108 package/shard runs total, 386/amd64/riscv64/loong64 and
  POWER8/POWER10, GOMAXPROCS=1). Scope tests exercise captures, mixed integer
  widths, FP32/64, vectors, 386 pairs, nested siblings, re-entry and Leave
  exports against irinterp. Optimized 4,100 one-word siblings compile on all
  targets/both stacks and execute on each execution profile; baseline mixed
  execution is an unchanged control, not a landed baseline stage.
- Compile-time gate also passed after controlled confirmation: six balanced
  full sweeps on quiet CPU 5, GOMAXPROCS=1, initially had 27/210 rows above
  +1%. One-case-at-a-time 1s checks confirmed every flagged row (four balanced
  pairs; four early probes used six). All final paired medians are below 1.01,
  maximum 1.009923. All initial/focused samples and contention checks remain
  available. No samples were removed except predeclared contention rejection.
  The initial long-batch differences were not used as evidence of a code cost.
- Scope storage examples in the prototype: default loops on 386 Platform
  reserves 1,608 -> 10 words, references 1,612 -> 14 spill words, and frame
  6,480 -> 80 bytes; NoUse workspace 6,464 -> 72. The other five targets
  reserve 804 -> five words with no emitted frame before or after. These are
  prototype findings only. Full 192-row scope storage table, all listing/report
  classes, errors, benchmarks, commands, preserved source and counterexample
  listings are in `.agents-workspace/tmp/scope-slots-20261108/report.txt` and
  its sibling artifacts. The post-rollback legacy budget tests pass.

## 2026-11-08 — Var slot layout follows hotness, optimized tier only

The second scope-relative slot attempt was rolled back on a valid Var-ID
permutation: a parent-first layout put 300 root Vars ahead of a hot child
Var, moving it from 408(SP) to 2608(SP), past the 12-bit displacement on
riscv64 and loong64 (+204 / +224 code bytes). Any fixed order (ID order,
parent-first, child-first) has such a counterexample, because Var IDs and
scope position say nothing about which Var is hot.

Decision (user): in the optimized tier, place Vars in decreasing static
hotness (uses weighted by loop depth, ties by Var ID) at the lowest offset
not used by a conflicting Var (ancestor or descendant region); siblings
still share. The baseline tier gets no hotness ordering, and its sibling
sharing (stage 2) is deferred, to keep baseline compile cost flat.

Rejected: a legacy-layout fallback chosen per program (extra compile work,
still not monotone); keeping a strict per-program no-growth rule (no
heuristic layout can satisfy it). Acceptance becomes: per-target totals do
not grow, every growing program is listed and explained, listings are
invariant under Var-ID permutation, and no new rejections through `Lower`
or `nyanjit.Compile`. Handoff:
`.agents-workspace/tmp/scope-slots-hot-20261108/handoff.md`.

## 2026-11-08 — Hotness slot prototype stopped on Var-ID permutation

- Implemented the third attempt only in the fresh snapshot's scratch copy,
  `.agents-workspace/tmp/scope-slots-hot-20261108/prototype/`: optimized-tier
  Get/Set hotness weighted by layout back-edge depth, decreasing score with
  literal Var-ID ties, lowest nonconflicting contiguous words, sibling overlays.
  Per-word AVL trees hold disjoint region intervals; overlap finds exactly
  ancestor/equal/descendant conflicts. Existing homeBuffers scratch is reused;
  the warm layout test measures zero allocations. With V Vars, W declared words,
  P instructions, E control edges and L labels, worst-case work is
  O(P+E+L+V log V+V*W log V), scratch O(P+L+V+W). No baseline layout change.
- The early order-independence gate fails. A valid 32-root-Var loop with two
  sibling child regions gives all root Vars equal score 50. Consistently swapping
  Var descriptors and Get/Set IDs 30/31 changes listings and actual machine bytes
  on all six targets under both stack practices. Both Vars are memory homed on
  every target (Register=-1), so this counterexample needs no register-home
  reassignment: the tie-break itself changes their offsets. ARM64 accesses swap
  SP+256 and SP+264. This is an address-layout finding, not a wrong-result claim.
- Literal Var-ID ordering is deterministic for one input; it does not preserve
  semantic Vars' order under renaming. The private equal-use placement test and
  compiler listing/byte permutation tests expose that distinction. Changing the
  tie to declaration order or canonicalizing IDs would change the interpretation
  of the handoff and needs a policy decision; it was not silently substituted.
  Parent-first/ID-order layouts already failed the earlier hot-child resource
  check; a legacy fallback was rejected in the user's hotness decision.
- Also replayed the previous 300-root/two-24-child fixture and a hot-root mirror
  with two 300-Var siblings. Each fails listing and byte invariance on all six
  targets/both stacks. Across the three focused fixtures: 144 rows per side,
  all 72 baseline records identical, all 72 optimized listings changed versus
  before, and 36/36 optimized permutation comparisons fail. No Lower error or
  resource growth occurs in this small sample. Hotness reduces RISC-V/LoongArch
  code in the old counterexample and mirror, but that does not pass the separate
  order rule. Full records, report-field classes and resource tables are kept in
  the work dir; this is not a full-corpus totals result.
- Honored the explicit stop rule. Main Go sources/tests were never edited and
  remain byte-for-byte equal to before; the prototype/patch are preserved for
  review. No sharing lands and baseline remains unchanged. The broad differential,
  actual Compile acceptance, semantic/capacity/QEMU, poison/race/full native
  gates and CPU-5 timings were not reached. Focused work used only CPU 9,
  GOMAXPROCS=1 and timeout, avoiding the reviewer's CPU-5 benchmarks. No API,
  index, commit or host configuration change. TODO tracks the tie-policy issue.

## 2026-11-08 — Independent review of the follow-ups 3 round

Three reviewers (differential, fixes/design, perf/QEMU) checked the round
(opt docs caveats, arm64 ORR/EOR destination 31, ppc64 encoder map literal,
SharedPredicates scratch reuse and edge-argument cloning, small items).
Accepted; follow-ups in
`.agents-workspace/tmp/review-fu3-20261108/handoff-followups4.md`.

- **Output identity.** 10.89M compiler keys (10.90M with the pass applied
  first) identical; pass output IR identical over about 2.95M decisions
  (422,088 program variants x 7 StepsPerNode values) except the intended
  removal of Args/OtherArgs sharing between decision steps (755,531 aliased
  outputs before, 0 after). Concurrency with a shared pass value, poison
  and -race clean. The item 2 prototype is not in the tree.
- **arm64 register 31.** An independent sweep of 3.56M instruction forms,
  decoded with objdump, finds no form that encodes 31 as SP in one
  instruction and ZR in another; the only change is the 72 rejected OR/XOR
  immediate forms. Byte, text and size queries agree on every 31 case. A
  pre-existing size-query mismatch for misaligned arm64 branch targets
  surfaced (size 4 where the assembler rejects).
- **ppc64 encoder.** The map literal in `atomicReservationWord` was 57% of
  ppc64le base/fp. Replaced by a switch (equal on all 256 opcodes) and the
  baseline register parser (equal on 10.2M strings): ppc64le baseline
  compile geomean 0.55x (base/calls 0.40x), optimized 0.88x, identical
  output on POWER8/9/10. Next costs: a non-open-coded Record defer in
  `ppc64.Encode` (4-5%), a likely store-forwarding stall in the baseline FP
  emit path (11% of base/fp).
- **Pass cost.** bdd120 gives up in 3.6 ms / 120 KB (was 9.5 ms / 21.5 MB),
  diamond120 0.53x. Two regressions introduced by scratch reuse: cleared
  maps keep the largest predicate's capacity (big-then-small adversarial
  case +24%), and the no-op path is 4 ns plus 4.5% on loop workloads
  slower; most of the no-op time is a by-value range over 224-byte control
  steps. Lesson: a scratch-reuse change needs an adversarial
  size-sequence benchmark and a no-op benchmark, not only the large probes.
- **Pre-existing:** a typed nil `*SharedPredicates` in a Pipeline panics.
- **Layout.** riscv64 base fp/calls/sha256-scalar +1.6-2.2% with no riscv64
  code change and byte-identical hot functions: placement.
- Gates pass on Go 1.26.9 and 1.27.2; QEMU 110/110 jobs pass apart from
  the known 386 `qemu32,-sse3` fma failure.

## 2026-11-08 — Follow-ups 4: predicate scratch, nil passes and POWER Record encoding

- Applied the independent follow-ups 3 review's required fixes without an API
  change. Oversized predicate-planner maps are replaced across large-to-small
  trials (4x size threshold and 128-entry floor); the traversal map sheds its
  capacity after the next input's actual size is known. Other trials reuse maps.
  Cached root/child facts avoid repeated map lookups in ordinary planning. Always
  clearing preserves the adversarial slowdown; always reallocating loses the
  earlier allocation improvement. Output order still follows explicit traversal,
  never map iteration. A reused-vs-fresh scratch test covers large/small sequences
  at work factors 4 and 64, including budget exhaustion.
- No-op control scans now borrow steps by pointer and enter a separate planner
  only at the first compound branch candidate. Pipeline rejects typed nil pointers,
  maps, slices, funcs and channels with the indexed nil-pass error. Built-in direct
  dispatch keeps reflection off its common path. The first reflection-only
  prototype slowed tiny no-op cases; the all-workload benchmark caught that and
  prompted direct dispatch. The reviewer's typed-nil repro panics on before and
  returns the expected error after; new tests also cover all nil kinds and non-nil
  counterparts. Public comments and docs/opt.md describe the contract.
- Final CPU-5 timings (Go 1.27.2, GOMAXPROCS=1, balanced/reversed orders): all
  18 no-op workloads beat U0 (worst ratio 0.93464); loop cases are 3.9-7.3x faster
  than this round's before. bdd1 69.12 -> 66.45 us, bdd120 3.616 -> 3.520 ms,
  diamond120 1.822 -> 1.800 ms; B/op and alloc counts are unchanged (87/87/3183).
  Big-then-1,000-small at default steps: before 16.146 -> 10.399 ms, below the
  same-session U0 equivalent 10.928 ms. At 64 steps: 107.840 -> 91.852 ms,
  below U0's 105.034 ms. The mixed case deliberately pays for new small maps;
  ordinary BDD allocations remain unchanged. Quietness/CPU contention checks and
  every sample, including earlier candidates, are retained in the work dir.
- POWER Encode sets Rc in successful X/MD/rotate/shift word construction instead
  of a conditional defer; Addic retains its primary-opcode handling. All 280,800
  raw encoder forms (including Record errors) match before. PPC baseline compile
  geomean is 0.91574x, optimized 0.97858x; baseline calls/fp ratios 0.88364/0.87823.
  All 17 baseline rows improve; three optimized rows are slightly slower, maximum
  +0.94%, with all samples reported. The defer runtime nodes disappear from the
  profile top. New FP top: ppc64EncodeOp 17.23%, Encode 13.87%, ppcOut.emit 10.08%.
  Calls top: baselineEngine.call 13.63%, Encode 13.21%, register 7.13%.
- FP construction and parser cold-path candidates were measured separately and
  removed: four balanced-pair ablations show ratios 0.99957 and 0.99792, within
  the sample spread. The baseline PPC compiler source equals before exactly.
  Kept those prototypes and recorded later numeric-call-register work in TODO.
- Completed comment/wrapper, import, wrapping and allocation-limit wording fixes,
  the missing TODO checkbox, and ARM overlaid-register constant uses. Recorded the
  pre-existing BranchZero/BranchBit size/assembly alignment discrepancy in TODO.
  An unconditional alignment check passed the direct target test but rejected
  valid symbolic label IDs during early size queries: opt native execution tests
  caught that cross-layer mistake. Reverted it entirely and kept the probe only
  in the work dir; no size-query rejection change is retained.
- Recorded the independent review's older riscv64 baseline fp/calls/sha256-scalar
  +1.6-2.2% as placement, alongside the earlier layout cases: no riscv64 source
  change, and the review found the top 30 hot functions byte-identical apart from
  placement. This is review evidence, not a new timing claim from this round.
- Final validation: 506,228 differential records are identical across before/after
  (253,114 without the pass, 253,114 with it), including listings, bytes, full
  reports and errors. Standalone pass checks match on 1,584 valid original/DAG
  injection variants plus eight generation-error records. Default traces retain
  full listings; pass traces use exact SHA-256 listing identities to reduce trace
  cost. No report or encoded-byte value is normalized.
- Go 1.26.9 and 1.27.2: all 18 native workspace/off/poison/race/vet/e2e commands
  pass; 60 cross-builds and 108 QEMU package/compiler-shard runs pass (386, amd64,
  riscv64 with GOMAXPROCS=1, loong64, POWER8/POWER10; includes opt/PPC encoder).
  The selected source is frozen; main and differential copies match across 600
  production Go files. API inventory, gofmt, diff checks and preservation audits
  pass. No commit, staging, stash or host configuration change. Full tables,
  commands, profiles, candidates and report are in
  `.agents-workspace/tmp/review-fu3-20261108/followups4/report.txt`.

## 2026-11-08 — Hotness slot retry with position ties stops on timing

Retried the preserved optimized-tier sibling-Var layout after follow-ups 4, with
user-approved position ties and the before-relative renaming rule. The private
prototype orders by saturated static loop-weighted Get/Set hotness, first use
(captures count Enter), second use and immutable source-value positions. Mutable
initialization Sets and captures' first explicit Gets separate observable ties;
identical unread captures remain interchangeable. ID-sorted Enter.Args is never
a tie key. Placement uses bounded per-word AVL scope-interval occupancy, existing
homeBuffers scratch and contiguous widths. The authorized no-sibling choice keeps
all ancestor-chain layouts unchanged, including loops. Reordering those chains in
the initial candidate had added address scratch clobbers in seven configurations;
the no-sibling choice removes those additions. No ID-based fallback was added.

The second candidate's complete resource comparison has 211,766 rows across nine
generators/six targets/profile and stack variants, including 105,879 whole-record
identical baseline rows. Of 80,073 common optimized successes, 21,861 listings
change, all with sibling Vars; 972 have offsets-only changes. Changed report fields
are StackBytes (14,673), WorkspaceBytes (6,208), CodeBytes (588), and 38 permitted
LoongArch address-scratch clobber removals, with no additions or other field changes.
Code/stack/workspace/spill-word totals do not grow on any target. Code deltas by
amd64/arm64/386/riscv64/ppc64le/loong64 are -8,736/-1,312/-290/-97,488/0/-68,296 bytes.
There are 171 per-configuration growth entries: 106 amd64 code, 51 stack and 14
workspace. All 106 replayed code-growth listings retain mnemonic counts; byte
growth is in SP memory encodings plus literal alignment. Frames/workspaces can
grow when the highest referenced home moves upward despite fewer reserved words.
There are no new Lower or host Compile rejections; 116 and 564 respectively become
accepted. Still-rejected error changes are counted and classified in the report.

The third candidate preserves candidate 2's layout but speeds the no-sibling
check. Its focused renaming tests cover 216 optimized permutation pairs: before
already differs on 214, prototype on 156, and zero pairs newly differ. Both the
old resource-order program and hot-root mirror have no code growth. Pre-existing
ID-ordered fixed slots, local register-home banks and capture initialization
remain; semantic register-home reversals affect 58/94/88/84/92 homes on the five
64-bit targets. These policies are recorded in TODO, without changing them here.
Warm layout/capture tests allocate zero; native ARM64 mixed-type execution against
irinterp, 4,100 sibling Vars (six-target Lower plus native execution), interval
occupancy tests and ancestor spill-budget regressions pass. The full resource
corpus belongs to candidate 2; candidate 3 has focused tests, not a repeated full
corpus or full release-gate claim.

CPU 5 quiet-core GOMAXPROCS=1 screening covered 210 compile rows. Longer balanced
confirmation cleared several initial flags, then baseline 386 sha256-simd exceeded
the per-row 1% gate: before 4,585,312.5 ns/op versus candidate 3 4,673,974.5 ns/op,
+1.9336%, four pairs alternating A/B and B/A. All samples have 837 allocs/op.
Baseline source and generated corpus records are unchanged; possible linked-code
placement or measurement effects are not established causes. The timing layer,
not resource/semantic checks, catches this acceptance failure. The handoff says
stop on any unmet rule, so no further implementation or full Go 1.26/1.27,
workspace-off/poison/race/vet/e2e/QEMU gates were run. No padding, report weakening,
legacy fallback or waived timing limit was introduced. Parent-first and ID-order
schemes remain rejected as in the earlier trials.

Main Go sources/tests were never changed and equal the fresh before snapshot;
only TODO and this journal entry are retained. No API changes, commit, staging,
stash or host configuration changes. The prototype, final patch, full growth CSV,
resource/renaming/timing artifacts and commands are preserved under
`.agents-workspace/tmp/scope-slots-hot2-20261108/`; see its `report.txt`.

## 2026-11-08 — Independent review of the follow-ups 4 round

Three reviewers checked the round (BDD scratch map reallocation, no-op pass
path by pointer, typed-nil pass rejection, ppc64 `Encode` without the
Record defer, small items). Accepted; one gap is in
`.agents-workspace/tmp/review-fu4-20261108/handoff-followups5.md`.

- **Output identity.** 12.03M compiler keys (12.08M with the pass first),
  cross-target bytes (1.17M rows) and pass output IR (319,642 variants x 7
  budgets, including a new adversarial size-sequence generator that reaches
  both reallocation branches) identical. ppc64 `Encode` identical on 601.8M
  raw forms (reviewer grid) and 14.9M (second reviewer); Record accepted on
  exactly the 33 listed opcodes.
- **Typed nil.** Every nil kind in a Pass interface now returns the indexed
  nil-pass error; non-nil zero values are accepted; the built-in fast path
  and the reflect check agree.
- **Pass cost.** No-op path below the reference tree on every workload, loop
  workloads 3.8-7.3x faster than the previous round; bdd/diamond unchanged.
  Residual gap: `resetPredicateMap` sizes from the expanded node count and
  the last map length, so a self-conjunction DAG (8,191 expanded nodes, one
  memo entry) keeps large maps after a big BDD, 13-15% slower than before
  scratch reuse on that sequence. Lesson: capacity heuristics need a
  distinct-vs-expanded-size adversary, not only big/small sequences.
- **ppc64le.** Removing the non-open-coded defer: baseline 0.92x, optimized
  0.98x on POWER8 and POWER10, all 68 rows faster.
- **Layout.** Only `ppc64.Encode` changed in the test binary (880 bytes
  smaller), yet baseline scopes/outer-values on amd64, arm64 and riscv64
  measured +1.1-1.3% with byte-identical hot functions: code placement
  after the shrunk function. This is further evidence that single-row
  compile-time gates of 1% are within this host's placement noise.
- Gates pass on Go 1.26.9 and 1.27.2; QEMU 110/110 jobs pass apart from the
  known 386 `qemu32,-sse3` fma failure.

## 2026-11-08 — Hotness slot timing attribution and optimization stop

Took a fresh 1,580-file/symlink before snapshot and retried the measured hot2
prototype3 without changing the main Go tree. All 35 previously flagged rows got
coverage, before/prototype CPU profiles, top-30 compiled-function comparisons and
12 balanced CPU 5 pairs (500 ms/sample, GOMAXPROCS=1), with median and IQR. The
normalizer preserves non-relocation instruction bits, constants, field offsets,
function sizes and symbolic call destinations; it removes address relocation
operands. Function addresses/mod64/mod4096 are recorded separately. All 14
flagged baseline paths exclude the changed functions and have identical normalized
hot functions. The old 386 baseline sha256-simd stop does not reproduce: ratio
0.999432 in the first candidate and 1.001215 in the revised candidate. Baseline
placement cases satisfy the user's explicit exception; no baseline gating fix
was needed.

The complete first confirmation pass has 32 timing passes, one placement pass
(386 baseline vectors, +4.82%) and two optimized arm64 failures: loops +2.13%,
many-vars +4.10%. Coverage distinguishes shared planner entry from actual slot
logic: 21 optimized rows enter the modified planner, nine reach its post-guard
body and only four run scoring/placement. All 21 were required to meet the timing
limit rather than treating an early return from a changed function as absence.

A private revised candidate makes four related optimizations: combine score and
occurrence-position scans, visit control steps by pointer (avoiding 216-byte
record copies), extract slot setup from the large register-home planner, and skip
home planning when there are no Vars or stack areas. No placement rule or scratch
field changes; no padding, file reordering, ID fallback, report weakening or new
API. ARM64 disassembly shows score-helper stack storage 544 -> 160 bytes and the
register-home planner 2,656 -> 2,624 bytes (before-layout planner: 2,640). Focused
native correctness, 4,100-sibling capacity, ancestor limits and warm zero-allocation
checks pass. Valid Builder programs benchmark the isolated slot stage with facts
and storage preallocated: 4,100 siblings plus one root Var, 46,437 -> 505,484.5 ns;
1,000 nested scopes plus one root Var, 10,012 -> 20,289.5 ns. Each has 12 balanced
pairs and zero warm B/op/allocs/op. These are slot-stage costs, not complete Lower
or whole home-planner costs.

The revised candidate clears both original optimized failures in 12 pairs:
arm64 loops ratio 1.0093496 and many-vars 0.9942914 (95 -> 94 allocs/op). It then
stops at amd64 optimized deep-scopes, ratio 1.0122325: medians 3,452,039.5 ->
3,494,266.5 ns/op; IQR 56,379.5 -> 26,997 ns. All 41 compared hot functions (the
union of each profile's top 30) match after relocation normalization, and every
sample saves one allocation (6,049 -> 6,048). The slot helpers do not execute,
but the newly changed lowerUnitInputOnce caller guard does. Thus the placement
exception's no-changed-code condition is not met. This is an observed gate
failure on a changed path, not established evidence that the slot algorithm or
guard itself causes the slowdown. Its remaining cause is unresolved; the limit
was not waived. Revised confirmation stops after 15 rows: 13 timed passes, one
placement pass and this failure; 20 are unremeasured after the required stop.

Timing artifacts preserve 1,248 accepted invocations and 84 rejected only by the
predeclared contention rule (external CPU/wall <0.5%, child CPU/wall >99%, quiet
CPU 5 before each run); no sample is discarded for its result. All 35 original
attributions and all 35 revised path/profile identities are preserved. The full
landed-tree resource, growth, renaming, Go 1.26/1.27 native/off/poison/race/vet/e2e,
QEMU and retained-memory gates were not entered, and earlier hot2 evidence is not
borrowed as their validation. No optimized-tier sharing lands; baseline remains
unchanged. Main Go sources/tests equal before, with unchanged HEAD/index and no
API, commit, staging, stash or host configuration change. Only TODO and this
append-only record are retained. Counterexamples, both private candidates, the
optimized patch, all medians/IQRs, profiles, placement tables, commands and
report are in `.agents-workspace/tmp/scope-slots-hot3-20261108/`. The prior
parent-first, ID-order, ID tie-break and per-program fallback alternatives remain
rejected; the compile-time stop is caught by repeated timing plus path coverage,
not by the selected semantic tests. Open work remains in TODO.md.

## 2026-11-08 — Review follow-ups 5: predicate map allocation peaks

The optional shared-predicate planner now retains each scratch map's allocation
high-water length across smaller trials and resets it when replacing the map.
The next memo/unique need uses distinct nodes (`len(seen)`), while the expanded
node count still bounds BDD work. A zero marker represents peaks within the
existing 128-entry reuse floor; larger peaks are exact. A deterministic reference
model verifies the same allocation decisions as exact peak tracking. This avoids
small-map marker writes; the earlier exact-small-peak trial slowed the standalone
DAG12 control about 1.2%. No public API or transformation semantics changed.

The new large-BDD/self-conjunction and gradual-shrink tests fail before the fix:
memo/unique retained large allocations for an 8,191-expanded/13-distinct-node DAG,
and seen forgot its peak across 512 -> 128 -> 32 nodes. Existing semantic tests
did not catch this retention/performance bug. Both Go versions pass native root/
backend/workspace-off/poison, race and vet gates (18 commands), plus 12 opt QEMU
runs across 386, amd64, riscv64, loong64 and POWER8/10. Pass serialization matches
on 3,363 variants x seven budgets; 432 compiler spot records match (290 listings/
reports, 142 rejections). API comparison is empty. Optional-pass prose is rewrapped.

CPU5/GOMAXPROCS=1 balanced/reversed measurements make the two required large-BDD
DAG cases 23.2%/25.3% faster than current and 2.1%/10.3% faster than U0 in the
standard internal test harness. An external consumer harness, with identical
fixtures and no linked opt internal tests, confirms U0 improvements of 7.0%/11.4%.
Decay cases improve, with deliberate extra map allocations. Full strict timing
acceptance is not claimed: diamond120 is +0.36% in 12 one-second pairs and +0.72%
externally. Other small positives vary across protocols. Internal no-op pressure
is +0.049 ns despite identical pass instruction words/addresses and becomes
faster externally; that control does not establish a cause for all differences.
The fix remains uncommitted for review; TODO tracks the unfulfilled timing gate.
No padding, positive tolerance or layout exception is assumed. Raw results and
commands: `.agents-workspace/tmp/review-fu4-20261108/followups5/report.txt`.

Supplied follow-ups 4 review evidence (not a new measurement here): baseline
scopes/outer-values on amd64, arm64 and riscv64 were 1.1-1.3% slower V0 -> V1
when only `ppc64.Encode` shrank by 880 bytes. Later hot functions shifted while
their code remained byte-identical apart from relocation, including targets that
never execute the PPC encoder. This is a concrete binary-layout sensitivity case.
The review's later PPC profile percentages are added to the existing TODO item
for both-tier investigation. No commit, staging or host configuration changes.

## 2026-11-09 — Independent review of follow-ups 5 and the stopped slot-layout round

Three parallel reviewers (correctness for each round, one shared perf reviewer on
CPU 5). Material: `.agents-workspace/tmp/review-fu5-20261108/` and
`.agents-workspace/tmp/review-hot3-20261108/`.

Follow-ups 5 (BDD scratch map high-water marks):
- Pass output identical W0 vs W1 on 283,038 program variants (1.97M direct
  trials, budgets 0, 1, 4, 64, -1, 1<<40, MaxInt) and 105,747 reuse-sequence
  plan calls; no races in 16-worker shared-Pipeline runs; API unchanged; gates
  and QEMU `opt` (386, riscv64, POWER8) pass.
- Regression found: sizing the next memo/unique need from `len(seen)` (the
  reviewer's own prescription in the handoff) makes every repeated
  budget-exhausting predicate replace and regrow both maps, because memo use
  scales with BDD work (up to steps x expanded nodes), not with distinct nodes.
  W1/W0 1.38-1.86x and up to 10x allocations on CSE and self-conjoined shapes at
  steps 4. Caught by a reviewer allocation probe; the implementer's benchmarks
  kept memo under the 128-entry floor or did not repeat. Using the map's own
  last length as the need (shed one call later) removes the churn, keeps both
  DAG gains vs U0 and is 0.58-0.71x on steps-64 exhaustion cases.
- Lesson: a sizing predictor for a reused map must be the quantity the map
  actually holds, and acceptance needs a repeated steady-state case, not only
  shrink transitions.
- Test gap: deleting the seen map's mark resets survives `go test ./opt/`.
- diamond120 +0.36% is not a code cost: quiet reruns 0.9991-1.0040 over 16-20
  pairs, 32 of 34 hot functions identical at the same addresses, the mark code
  bounded at about 0.05%. bdd1 shows a small real +0.94% (CI 1.006-1.014).

Slot layout round 4 (stopped on amd64/opt/deep-scopes +1.22%):
- The stop does not reproduce: P4/B 1.0005-1.0039 over 20-40 quiet pairs, the
  empty-home guard alone 0.9965-1.0015, all 54 hot functions byte-identical
  apart from placement (the guard's 16 bytes shift 16 hot functions' mod 64).
  All 35 flagged rows clear; amd64/opt/loops carries a real +0.75% layout cost
  (CI upper 1.2%). A single 12-pair run is not enough to stop on a 1% gate.
- P4 equals P3 on 1.71M records; baseline identical; renaming adds no new
  differences; about 70K irinterp executions match natively and under QEMU.
- Defect 1, new rejections: 9 programs B lowers are rejected under a 128-byte
  budget (one also by `nyanjit.Compile`); in the sib612 repro the callee-saved
  area moves three words past the highest Var slot although ReservedSlots
  falls. Caught by a new sibling-heavy generator; hot2's corpus missed it.
- Defect 2, quadratic placement: the first-fit search advances one word per
  conflict, about V^2/2 probes when many Vars conflict and any sibling pair
  disables the chain fast path (rootwide 65,600 Vars: planner 23 ms -> 1.83 s,
  Lower 0.14 s -> 1.95 s with promotion off). The implementer's isolated layout
  benchmark covered only the benign sibling and chain shapes.
- With default promotion the layout never runs on large programs; with Vars
  kept in homes it costs about +3% on 4,000 siblings and accepts the
  4,100-sibling program B rejects.

Process: a correctness reviewer's job reached 107 GB RSS and pushed the host
into swap for ten minutes; the perf reviewer discarded that window and added
swap/PSI/neighbour gates. Bound reviewer job memory from now on.

## 2026-11-09 — Review follow-ups 6: predicate scratch reuse and scanning

The follow-ups 5 distinct-node predictor for memo/unique storage caused repeated
budget-exhausting predicates to discard and regrow useful maps. Memo use follows
BDD work (steps times expanded input), rather than distinct predicate nodes.
The earlier handoff prescribed that predictor; this was not an implementation
slip. A reviewer allocation probe caught the regression. Prior benchmarks kept
maps under the 128-entry reuse floor or did not repeat the same hard predicate;
semantic tests did not expose the allocation regression.

Memo/unique now reuse their own last lengths, capped by proven next-trial work
bounds (unique also includes initial leaves). Saturated budgets remain safe.
Allocation peaks still survive smaller trials. Large storage is released by
the second small BDD trial; same-predicate steady state preserves map identity.
Plain last-use W2 was rejected after big500-small500 measured +1.904% versus W1
in 20 quiet pairs (95% interval 1.01526-1.02716). The work cap avoids that first
unnecessary clear. A regression distinguishes bounded transitions from plain W2.
Another test fails W1's repeated exhaustion (44 allocations per trial) and passes
with zero allocations after warm-up. Both seen-copy mark-reset mutants now fail;
they had survived the previous opt suite. The reset helper and pipeline comments
now explain their purpose without the orphan line.

The capped byte-key candidate still cost +1.3508% on big-only/steps0 over 40
pairs. A word-sized private memo tag removes key padding without enlarging the
three-word key; Go replaces the generated two-call hasher with regular memory
hashing. That candidate improved BDD work, but its unchanged loop scan measured
1.94136x W1 in 20 pairs. Source/fixture identity ruled out workload changes; the
physical cause was not established. Predicate-first candidate guards reduce
ordinary-step scanning work. A private scan method keeps the no-control path
small. Term-first, conditional-select and direct public-loop alternatives were
rejected because nested scanning or tiny regressed. Transformation rules and
exported API are unchanged. No padding or workload-specific exceptions were added.

The supplied independent review settles diamond120 as placement/noise: W1/W0
0.9991-1.0040 over 16-20 quiet pairs, code identity and a 0.05% changed-instruction
bound. This is review evidence, not a new claimed measurement. Original reports
and raw samples remain intact.

Final-source gates pass on Go 1.26.9 and 1.27.2: 18 native root/backend,
workspace-off, poison, race, vet and e2e jobs plus 12 QEMU opt runs (386, amd64,
riscv64, loong64 and POWER8/10). The exported API is unchanged. Serialized pass
records match on 4,642 variants and 30,448 direct trials; 500 reuse sequences
match on 4,377 plan calls, with no fresh/reused mismatch. All 432 compiler spot
records match (290 listings/reports and 142 rejections). The ownership/alias
checks pass. The pre-existing dirty tree and index are preserved.

Final timing uses CPU5/GOMAXPROCS=1, balanced alternating/reversed pairs, strict
per-sample quiet/no-swap/low-pressure gates and CPU6-9 load records. Each of 58
comparisons starts with eight 500ms pairs. Initial slowdowns above 0.5% receive
20 new 1s pairs; uncertain strict limits receive one additional 20-pair block,
pooled with all previous confirmation samples. All raw attempts remain available.
Heavy jobs have wall-time, GOMEMLIMIT=2GiB and 8GiB process-group RSS bounds;
all builds and gates finish before timing starts.

Large DAG versus U0: BenchmarkZZAdv2/big500-dag11-small700: 0.835496x (8 pairs).
Large DAG versus U0: BenchmarkZZAdv2/big500-dag12-small500: 0.877407x (8 pairs).

Default CSE ratios versus W0: k16 0.781316x (8 pairs), k40 0.779484x (8 pairs), k100 0.837523x (8 pairs).
Default CSE allocations are restored to W0 (77/89/103); high-budget
reductions are detailed in the report. No churn allocation count increases.
bdd1/W0 is 0.893852x (8 pairs); the earlier measured +0.94% does not remain in this candidate.
The strict timing gate is not fully met; remaining rows are recorded in TODO
and the report, without silently granting a layout exception:

- BenchmarkZZOptPass/wl-sha256-scalar: 1.010531x W1 in 40 pairs (95% interval
  1.009144-1.011509).

No permitted bigself/bigdag timing residue remains.

The implementation is uncommitted. Full commands, intervals, intermediate
alternatives, source snapshots and review artifacts:
`.agents-workspace/tmp/review-fu5-20261108/followups6/report.txt`.

## 2026-11-09 — Hotness slot layout round 5 stops on compile-time and scaling gates

The implementer session ran out of usage after the v6 compile-time confirmations;
the reviewing session closed the round out (end-to-end rerun, report, docs).
Report: `.agents-workspace/tmp/scope-slots-hot4-20261109/report.txt`; selected
private source `candidate-v6/`. Main Go sources are unchanged.

Both reviewed defects are fixed in v6:
- Frame growth: P4 gave the lowest offsets to the hottest Vars even when their
  homes stay in registers (disabling IR Var promotion does not disable register
  homes), so unused register-home words sat below Vars that really spill, and
  the callee-save area follows the highest referenced spill word. v6 places
  memory-backed homes before register-only homes, keeping hotness/position ties
  within each class. The first full audit then exposed six managed-context
  frame growths: C calls in a managed context go through a Go ABI bridge with
  broader clobbers, so v4+ classifies backing homes with the bridge's effects.
- Quadratic search: replaced by merged occupied ranges over descendant-leaf
  intervals of Var-owning scope groups, with prefix counters when hot order
  already places ancestors first (same lowest-free result; not a parent-first
  fallback). wide 1024 -> 16384 Vars: 18x time for 16x Vars (P4 about 245x).
- Private audit: 1,119,532 records, no new rejection, no StackBytes growth, no
  baseline change, clobbers only lose LoongArch R19/R20; renaming adds no new
  difference (216 pairs); API unchanged.

Gates that fail:
- Compile time, 40 pairs in two independent blocks: loop rows that execute the
  layout stay above 1% (amd64 opt loops 1.0098, arm64 1.0211, loong64 1.0128,
  riscv64 1.0103, amd64 opt nested-loops 1.0111, loong64 opt calls 1.0107, 386
  opt outer-values-threaded 1.0144). v5 was worse (arm64 loops 1.025). The home
  planner rises from 7.2-7.5% to about 9.1% of samples; slot finishing is about
  1.3% and placement 0.6%, so it is executed cost, not placement.
- Scaling, promotion off: siblings4000 Lower +5.3% (arm64) and +10.4%
  (riscv64) in 12 pairs; end-to-end rerun (20 pairs) Lower +4.8% (amd64) and
  +4.9% (arm64), above P4's +1.1-2.7%. Several promotion-on scaling rows over
  +5% come from 4-pair screens at about 1 ms where the layout does not run and
  look like noise; they were not re-gated.
- The prepared end-to-end harness's native arm64 `nyanjit.Compile` case fails
  on both sides ("outbound calls require an external execution boundary").

Process: the implementer asked the user mid-round and recorded the answer that
the +5% scaling gate applies to matching acceptance outcomes only, with newly
accepted programs reported separately.

Rejected alternatives remain as before (parent-first fixed layout, ID-order
layout, ID tie-break, per-program legacy fallback). Which layer caught each
earlier stop: the reviewer's `sib` generator caught frame growth, the reviewer's
scaling shapes caught the quadratic search, the private full audit caught the
managed-call growths, and 40-pair confirmations caught the executed loop cost.

## 2026-11-09 — Independent review of follow-ups 6 and a cheaper slot-layout scheme

Follow-ups 6 (predicate scratch reuse and scanning) reviewed with fresh seeds.
Correctness: pass output byte-identical pre vs post over 282,961 variants and
1,964,735 direct trials (11 generators, budgets 0, 1, 4, 64, -1, 1<<40,
MaxInt), 12,000 reuse sequences with no reused-vs-fresh mismatch, and 8,599
calls under qemu-i386. The cap never falls below what the next trial inserts
(20,973 trials checked, 3,881 reaching the bound exactly). The kind-as-int
memo key is lossless (`ir.PredicateKind` is uint8); the padded-key hasher is
gone from the binary. The scan reordering is equivalent on validated IR.
Same-predicate mixes are at 0 allocations and 0 map replacements after
warm-up; alternating big/small mixes still replace maps (equal to or better
than pre), recorded in TODO.md. All native, poison, race, vet and QEMU gates
pass; exported API unchanged. Eight mutants each fail an opt test; the unique
cap's `len(leaves)` term is untested.

Timing (CPU 5, ABBA, gated): bdd1 0.882, bdd120 0.776, diamond120 0.884,
wl-loops 0.900, big-then-small steps64 0.846; churn cases 0.41-0.82 against
both FU5-before and FU6-before, allocations as the implementer reported.
wl-sha256-scalar is 1.0079 over 60 pairs, not 1.053 over 40. The executed
path is the same 19 instructions on both sides; `SharedPredicates.Run` moved
16 bytes and the benchmark closure 144 bytes. Padding either back gives
0.9997 and 1.0003 (40 pairs each); both entries at the old addresses give
1.0032, so the effect is whole-layout aliasing rather than one alignment
rule. Other nil-control rows move 0.06-0.14%. Production compile does not
import `opt`.

Slot layout (round 5 candidate v6) feasibility, measurement only. On the
64-bit `loops` rows the layout runs on 802 register-only Vars and changes
neither frame nor code; on siblings4000 with promotion off it changes no
frame either, and half its 4.8% is the rewrite of every scope's override
map. nested-loops pays about 0.4% from planner bookkeeping that runs
without siblings; loong64 calls never runs the new code; 386
outer-values-threaded is under 0.01%. A skip precheck (memory-backed Vars in
siblings, a gap in the old layout, or over the spill limit) keeps skipped
output identical but is lossy, because lowering ReservedSlots shrinks frames
through entry and allocator spill slots even with no memory-backed Var: it
loses 22% of the shrinking functions in the non-sib corpora and 120 of 718
new Plat128 acceptances. A two-class ancestor-first layout (memory-backed
first, each scope after its ancestor chain, O(V+S), no scoring) keeps 99.3%
of v6's frame reduction over 298,758 rows, identical total code bytes (so
hotness ordering buys nothing in aggregate), no frame growth vs before, the
same acceptances, and 27,392 native arm64 runs matching irinterp. Evidence:
`.agents-workspace/tmp/review-fu6-20261109/` and
`.agents-workspace/tmp/scope-slots-hot4-20261109/feasibility/`.

## 2026-11-09 — wl-sha256-scalar accepted as placement; slot-layout round 6 started

The user accepted the follow-ups 6 wl-sha256-scalar row (1.0079x) as code
placement on the review's padding evidence, closing that gate. The user
approved one slot-layout round on the two-class ancestor-first scheme, run by
a Claude subagent while Codex is unavailable. `machine.HomePlan.Lookup`
behaviour stays unchanged (no approval was given to change it), so the
override-map rewrite stays, optimized only privately.

## 2026-11-09 — Function groups design note

wao (a Wasm AOT compiler on nyanjit) asked for direct calls between generated
functions. Discussion with the user widened this to a generic interface: a
compiler-owned group whose members refer to each other through `OpConst Symbol`,
with bodies placed by their dependencies (tail calls, direct calls and
address-taken functions). Design, API proposal and open questions:
`.agents/docs/function-groups-design.md`. Nothing is implemented, and the API is
not approved.

Rejected: a direct-call opcode or `Symbol` on `OpCallC` (calls only); rewriting
`OpCallC` on a constant symbol under `ContextExternal` (changes existing output);
`Func.NearSymbols` (solves reach but leaves calls on the C ABI and placement with
the consumer, which still pushes front ends to large function bodies); conventions
defined by consumers (register assignment becomes API); a whole-program allocator
(compilation stays online). A constant-truth predicate node was considered and is
unnecessary: `TermJump` already expresses an unconditional branch at no budget
cost.

Also decided: cross-architecture emission for external units goes ahead after the
slot-layout round, and the predicate budget stays as it is for now.

## 2026-11-09 — Function groups: scope confirmed

The user confirmed a compiler-owned group, `ContextExternal` first, tail-call
adjacency and reach before clustering, and amd64 and arm64 first, and put the
baseline tier in step 1. The exported API in
`.agents/docs/function-groups-design.md` is still unapproved. Writing this up
exposed a limit on tail-call fallthrough: the final jump can be dropped only when
it ends the member, with no literal pool after it.

## 2026-11-09 — Function groups: wao's requirements

wao's measurements (ffmpeg-core: 22,209 functions, 32 MB of Wasm) changed the
pipeline in `.agents/docs/function-groups-design.md`: members are now lowered and
encoded concurrently, recorded as relocations, then placed and patched. The
rejected alternative was lazy encoding after placement, which would retain every
member's physical program. Added a proposed `GroupError` and raised arm64 veneers
as an open question, because a late `LimitBranchRange` costs a full re-lowering.

## 2026-11-09 — Apartments: name and veneers

The user named the proposed function-group interface `Apartment`, rejecting
`Group` as too generic (`Image` and `Module` were the other candidates), and put
arm64 veneers in step 2. The design note moved from
`.agents/docs/function-groups-design.md` to `.agents/docs/apartments-design.md`;
earlier entries still use the old path and name.

## 2026-11-09 — Apartments: API approved

The user approved the API in section 3 of `.agents/docs/apartments-design.md`:
`compile.LowerApartment`, `ApartmentFunction`, `Apartment` with `Template`,
`Offset`, `Report` and `Listing`, `ApartmentError`, and the listed `machine` and
assembler additions. Names outside that list, or changes to it, need approval
again. Nothing is implemented yet.

## 2026-11-09 — OnesCount approved

The user approved `OpOnesCount` and `Builder.OnesCount` for wao's Wasm `popcnt`
(signatures in TODO.md). `OnesCount` was chosen over `PopCount` to match
`LeadingZeros` and `TrailingZeros`, which follow Go's `math/bits`. Not implemented
yet.

## 2026-11-09 — Compare-fused select with FP operands fails after Lower

wao found a valid program that `Lower` accepts in the optimized tier and `Listing`
and `Template` then reject with `machine: invalid instruction operand`. Six IR
instructions reproduce it: `Select(Compare(p0, p1), FAdd(p0, p1), FMul(p0, p1))`.
`compile/select.go` fuses a select on a single-use compare into `SelectedSelect`
with `Args` holding its inputs, and `assignFloatResidency` rewrites only `A`, `B`
and `C` for `mSelect`, so the select keeps FP-class IDs. arm64, amd64, ppc64le and
386 (32-bit selects) fail; riscv64 and loong64 do not fuse; baseline is unaffected.
Latent since fusion was added (HEAD and every snapshot with fusion fail).

No test layer caught it because no fused select reached that rewrite: irconform's
fusion cases have integer arms, varfuzz has no compare-as-value expression, the
differential generator builds `Select` from `And`, and `select_compare_test.go` is
integer only. Real Wasm libm code caught it.

## 2026-11-10 — Two-class ancestor-first Var slot layout lands, optimized tier

Round 6 replaced the hotness-ordered first fit with the ancestor-first layout
the feasibility study proposed and landed it uncommitted. Report:
`.agents-workspace/tmp/scope-slots-anc-20261109/report.txt`.

Decisions:
- Two classes per scope (memory-backed, register-only), each scope after its
  ancestor chain, O(V + S), allocation-free when warm. Chain-only programs
  keep the ID-order layout and identical output.
- Within one scope and class the order is first Get or Set. The prototype used
  Var IDs; earlier rounds rejected ID-order layouts because renumbering pushed
  a hot child Var past the 12-bit displacements. The renaming corpus has no
  new difference.
- The sibling check runs once before the scope walk and gates the backing
  bookkeeping; overrides are rewritten only for Vars whose slot moved, through
  the per-scope sorted ID lists rather than map iteration.

Rejected: hotness-ordered first fit (no aggregate code-size gain at about
twice the planner cost); a skip precheck (lossy, because lowering
ReservedSlots shrinks frames through entry and allocator spill slots even with
no memory-backed Var); changing `HomePlan.Lookup` to drop the override rewrite
(not approved).

Results against `before/` and v6 over 1,119,532 audit rows: no new rejection
through `Lower` or `nyanjit.Compile`, no StackBytes growth, baseline rows
identical, 718 new `Lower` and 8,198 new `Compile` acceptances. Frames
592,879,476 -> 173,098,356 bytes (v6 170,166,612: 99.31% of its reduction);
code 8,899,784,113 -> 8,483,237,487 (v6 8,483,266,323). 56,040 rows have a
larger frame than v6, at most 208 bytes, because ancestor-first reserves more
words than first fit; 871 `Compile` acceptances of v6 are lost (before also
rejects them). One row grows code against before (+8 bytes, equal to v6).
Short-form limits crossed relative to v6 are spill-area-relative estimates: 12-bit
on 30 rows of one pscope program, where code shrinks; disp8 on 131,149 amd64 and
386 rows, of which 554 amd64 rows grow code (+19,888 bytes, amd64 total still
below v6). A fixture outside the audit corpus (300 memory-backed roots, hot
children) grows RISC-V by 660 and LoongArch by 496 bytes against before; TODO
tracks whether that needs a mitigation.

Timing, 40 pairs on CPU 5: no row running the new code exceeds 1%; the v6
failures are gone (amd64 opt loops 0.9986). 386 base vectors 1.0143 and POWER
base tiny 1.0113 exceed it, but run none of the new code, have byte-identical
hot functions and fall to 0.9997 and 1.0022 when `before/` is padded to the
candidate's addresses. siblings4000 with promotion off costs 1.0142 (arm64
Lower), 1.0253 (amd64 Lower), 1.0188 (arm64 Compile); round 5 was about 1.05.

Scaling needed a better measurement: the reused harness takes the best of three
cold single shots and is bimodal, flagging 16 rows over +5%, chain shapes that
do not run the layout among them. Warm 500 ms loops over two 20-pair blocks put
all 16 at or below 1.0285. Slot-stage doubling exceeds the 2.3x target on 19 of
80 pairs (maximum 2.67), all at V >= 8,200, where the plain linear loop in
`before/` reaches 2.77; this was judged near-linear.

Test-layer findings:
- `TestZZRVExec`, the reviewer harness used for execution against irinterp,
  never compared anything: builder programs have no ParameterTypes, so it
  passed no arguments and irinterp rejected every input. The feasibility
  study's "27,392 native arm64 runs matching irinterp" were all such
  rejections. Counting `interr` lines exposed it. With parameters derived from
  the IR the landed tree has 52,874 compiled configurations and 317,244 runs on
  all targets, including POWER8 and POWER10, with no mismatch.
- A mutant that skips moving the entry slots survived until
  `TestVariableSlotsPlannedHomes` asserted that they stay inside the reserved
  words.
- The renaming analyzer flags 30 pairs of two sib seeds because `before/`
  rejects them at the 8,192-byte budget. With a 1 MiB budget all 72 pairs of
  those seeds already differ on `before/`, so none is new.

## 2026-11-10 — Compare-fused FP select fixed

Applied the fix for the failure recorded on 2026-11-09: `mSelect` now shares
`mVector`'s rewrite in `assignFloatResidency`, including `Args`. Added
`TestFPResidencySelectOnCompare` and irconform `float/select-compare-arms-*` and
`-operands-*` cases at 32 and 64 bits, which fail with the original error when the
fix is removed through an overlay. Root and backend tests, the scratch-poison build,
race on `./compile` and irconform, and vet pass on arm64. QEMU execution was not run
for this change.

## 2026-11-10 — Independent review of slot-layout round 6

Reviewed the landed two-class ancestor-first layout against `before/`. Correctness:
no defect. 356,286 inputs compared with `instrument/irinterp` (arm64 native, amd64,
riscv64 and 386 under QEMU), 0 mismatches, on programs with 660,445 sibling pairs;
dropping the ancestor constraint gives 1,602 mismatches, so the check can fail.
450,340 fresh rows: no new rejections, no frame growth, baseline and chain-only
output identical; 31,176 renaming pairs with no new differences. Outbound calls were
checked at the plan level only, and loong64 and ppc64le were not executed.

Timing (CPU 5, ABBA, two 20-pair blocks): all 23 confirmed `BenchmarkZZX` rows are
within 1% on the pooled median, including every round-5 failure; nine have a CI upper
bound above 1.01. siblings4000 with promotion off is +1.0 to +1.1%, below the
implementer's +1.4 to +2.5%. Scaling stays under +5% (worst +3.82%, chainsib:1000).
Slot-stage doubling exceeds 2.3x on 21 of 80 size pairs, but statement counts double
exactly (1.9996x to 2.0000x), so it is linear work with memory-hierarchy growth.

One defect the implementer's shapes could not catch, because none has calls:
`variableSlotMemory` allocates per call op. Caught by a reviewer shape with one C call
per scope. The earlier "27,392 native runs" in the 2026-11-09 feasibility entry were
vacuous: that harness passed no arguments, so nothing was compared.

## 2026-11-10 — Per-call allocation in the slot layout, and a test for its sort

Round 6's review found `variableSlotMemory` allocating a 128-byte buffer per call op. The buffer escapes through `abi.CallSpec`, so a local array does not help. The fix is a fixed `callWords [16]int` field in `homeBuffers`. A tracked slice was rejected: the words live for one loop iteration, and a fixed array needs no history, decay or retention accounting. Calls with more than 16 arguments still allocate through `append`, as before. Neither `cachedCallEffect` nor `stack386Arguments` keeps the slice, so reuse between calls is safe.

Results against the code before round 6, two blocks of 20 ABBA pairs on CPU 5:

| Shape, promotion off | Before the fix | After the fix |
|---|---|---|
| 1000 calls, arm64 | 1.0345, 1.0339 | 1.0217, 1.0216 |
| 200 calls, riscv64 | 1.0290, 1.0274 | 1.0238, 1.0239 |
| 50 calls, arm64 | 1.0300, 1.0290 | 1.0277, 1.0276 |

With promotion on, 1000 calls on arm64 measures 0.9991 and 1.0020 (1.0022 and 1.0030 before the fix). Allocations drop from 9051 to 8051, equal to the code before round 6. The allocation explains only part of the cost. In a 4.8 s profile of the 1000-call row, `variableSlotMemory` is 1.25% and `planVariableSlots` 0.63%, which is about the remaining +2.2%, and `layoutVariableSlots` draws no samples. That profile has only 9 samples in those two functions, so the split is coarse. The remainder is the classification work: one call-effect lookup per call, and a `Lookup` per register Var in the call's scope.

Output is unchanged: 756 call programs per promotion mode (six targets, 2 to 40 scopes, 0 to 20 arguments) have identical listings hashes and identical rejections against the pre-fix code; 312 of the 756 are accepted. The first run of that comparison was vacuous, because `go test` without `-v` hides stdout on a pass and the empty outputs compared equal. It was caught from the line counts and rerun.

`TestVariableSlotsSortScaling` first failed its own vacuity guard: a builder's `Var` sets its initial value at the declaration, so builder programs always have first uses in ID order and never reach the sort. The test renumbers Var IDs directly, as `TestVariableSlotsRenaming` does, and fails if the Vars are already in first-use order. A mutant without the sort fails it. 16x the Vars takes 27.8x (2 wide scopes) and 20.5x (many 8-Var scopes). The new allocation test failed before the fix with 64 allocations for 64 calls.

Native gates pass (root, compile, varfuzz, irconform, poison, race on compile, vet including GOARCH=386, retained at GOMAXPROCS 1 and 6). Not run: Go 1.26 and QEMU execution. The change is target-independent.

## 2026-11-10 — Slot layout round 6 accepted and committed

The user accepted three remaining costs of round 6: `Lower` at +2.2 to +2.8% on sibling programs with one C call per scope and promotion off; the slot stage exceeding 2.3x per doubling on 21 of 80 pairs (statement counts double exactly, so the work is linear); and the code growth on the 300-root reversed-ID fixture (+660 bytes riscv64, +496 loong64).

Committed as two commits on top of `Initial`: 414772b (round 6 with the allocation fix) and 5613279 (FP select fix). Only those code and test files went in. `compile/unit.go` carries only round 6's hunk, because the file's other changes belong to earlier uncommitted rounds. Each commit was built and tested as its own tree (root, `compile`, `varfuzz`, `irconform`; `backend/machine` for the first). About 290 files of earlier work stay uncommitted, as do the docs recording these rounds, which are mixed with them. A host reboot at 09:04 on 2026-11-10 lost nothing.

## 2026-11-10 — Baseline commit of the remaining work

On the user's request, everything left uncommitted after 5613279 went into one baseline commit: the earlier rounds since `Initial` (the `opt` package, register views and flag masks on every target, the baseline-tier and allocator work, and the rest) and all docs, including the JOURNAL, LTM, TODO.md and the Apartments design note. Before committing, the files were scanned for binaries, large files, secrets and absolute home paths, and none were found. The working tree had passed the root, `compile`, `varfuzz` and `irconform` tests after the 09:04 reboot, with only doc edits since.

## 2026-11-10 — Cross-emission: host checks, pi4 and ProgramBuilder.TailCall

The cross-emission round stopped before changing any source: the handoff asked mapping to return `ErrCPUUnsupported` for a profile beyond the host, but that error lives in `compile`, which imports `execution`, and `cpuprofile` imports `execution` for its CPUID probe. The handoff's premise was also wrong: `Template.link` already returns `ErrExternalCallOnly` for every external template, so nyanjit never maps one in-process. The user chose option C: external units encode for any architecture and profile, `Bind` keeps returning `ErrExternalCallOnly`, and no exported identifier is added. Rejected: a new `execution.ErrCPUUnsupported` with the CPUID probe moved into assembly (A), only to choose `Bind`'s error; an architecture-only check at mapping (B).

The round found two host dependencies. `pinCallGoTargets` compares against `strconv.IntSize`, so a 386 listing differs between 32- and 64-bit hosts (confirmed under `qemu-i386`; a pre-existing bug in `Listing`). It will compare against the target's word width. `Bytes` and `LinkAt` bind `ir.MathPi4Symbol` for external templates to this process's `pi4` table, an address that is wrong in any other process. The user approved embedding the table in an external unit's literal data. The rejected alternative was leaving the symbol unbound for external templates and requiring callers to bind it.

The user also approved `func (pb *ProgramBuilder) TailCall(from Block, target int, args ...int)` in `ir`, requested by wao for Wasm `return_call`. Until it lands, wao patches the step into a clone and reseals it with `SealOwned`, which validates it fully.

## 2026-11-10 — ProgramBuilder.TailCall landed

Committed as 4284df3. `TailCall` reuses `terminate` with the target and the arguments as one argument list, and `Seal` places them in the step's `Args`, so validation is the existing `validateTailCall`. Tests: sealing and operand order, a non-value operand, a 16-bit target rejected at `Seal`, and the mutual-recursion pair of `TestTailCallMutualRecursion` rebuilt with `ProgramBuilder` and run 10^6 deep in both tiers. A mutant that drops the arguments fails the `ir` test and hangs the execution test until the timeout kills it. Gates: root, `ir`, `builder`, `irconform`, `irinterp`, `opt`, `-race` on `ir`, and vet including 386. QEMU was not run; the change is in `ir` only, and tail-call lowering is unchanged.

The cross-emission round stopped a second time: embedding the `pi4` table needs the address of literal-pool data, and no exported machine form produces one. Its proposal is `machine.OpLiteralAddress` (3A), or an address mode on `OpLiteralLoad` (3B). Both are pending the user's decision; the round lands option C and the `pinCallGoTargets` fix meanwhile.

## 2026-11-10 — machine.OpLiteralAddress approved

The user approved 3A: `machine.OpLiteralAddress` writes the address of literal bytes placed in the literal pool to a GP register: PC-relative on the 64-bit targets, `MOV r32, imm32` with a relocation on 386, which then needs a code base. Only `ContextExternal` units use it, to carry the `pi4` table in their own literal data, so external images no longer contain this process's address. Rejected: an address mode on `OpLiteralLoad` (3B), which changes an existing exported opcode in all six assemblers; deferring, which leaves a host address in external code; copying the table into a stack area per call; rewriting the table loads into select chains.

## 2026-11-10 — wao Phase 7 results

Reported by wao (arm64, one Emscripten C guest, ms, best of 5, startup subtracted, host load 10-13, approximate):

| Engine | calls | memory-heavy | SQLite |
|---|---|---|---|
| wao at the phase start | 621 | 572 | 3684 |
| wao now | 648 | 401 | 3116 |
| wazero 1.11 | 501 | 239 | 2140 |
| wasmtime 34 | 502 | 176 | 1376 |

wao's own fixes were block parameters only for locals live at the join, dominance-scoped bounds-check elimination, a cached memory size, immediate shifts, and loop polls whose slow path jumps back to the loop head. The four code-quality findings in TODO.md are now the bulk of the remaining gap. Under `qemu-x86_64`, nyanjit's amd64 output passed every Wasm spec suite wao runs (v2 25,220 assertions, v1 17,176, tail-call 84), in both tiers, on `irinterp`, and with locals in memory or guarded accesses, plus wao's Emscripten C/C++ suite, with no workarounds. On SQLite's largest functions, all locals in memory beat SSA by 8%; elsewhere SSA wins by 13-60%. One lifted Python function still exceeds the predicate budget (about 18,800 branches). Importing nyanjit makes binaries dynamically linked through `purego`, even with `CGO_ENABLED=0` (confirmed here).

## 2026-11-10 — wao: the gap to wazero is code generation

wao's latest numbers (arm64, ms, best of 3, interleaved): wao 559 / 384 / 2962 (calls, memory-heavy, SQLite); wao with no bounds checks 559 / 361 / 2688; wazero 1.11 504 / 240 / 2137. With every check removed, wao still trails wazero 1.5x on memory-heavy and 1.26x on SQLite, so the remaining gap is nyanjit's code generation, not the checks wao emits. Rematerializing wao's context loads at each use instead of keeping them live gained 4-10%. In fib's loop, loop-carried values move between caller- and callee-saved homes around every call. wao's priority order is in TODO.md.

## 2026-11-10 — wao: Vars beat front-end SSA

wao switched from building SSA itself (block parameters for live locals) to lowering Wasm locals to nyanjit Vars, patched in after `Seal` because `ProgramBuilder` rejects `OpGet`/`OpSet`. arm64, ms: calls 559 -> 426, memory-heavy 384 -> 337, SQLite 2962 -> 2367 (wazero 502/238/2139, wasmtime 501/176/1367). Calls now beat both. The 13 SQLite functions that hit `LimitArguments` or `LimitSpillWords` compile without falling back to memory locals, code is 6-17% smaller (PGlite 55.3 MB -> 51.8 MB), and compiles are 25-30% faster. All of wao's suites pass in both tiers, on `irinterp`, and on amd64 under QEMU. Var promotion handles merges better than front-end block parameters, which is consistent with the cross-block threading costs in TODO.md. wao asked for a `ProgramBuilder` API to declare Vars.

## 2026-11-10 — ProgramBuilder.Var approved; diagnosis round started

The user approved `func (pb *ProgramBuilder) Var(entry Block, t Type, initial ...int) int`, with `Append` accepting `OpGet` and `OpSet` on Vars declared this way (root scope only), for wao. `initial` holds value IDs, one per part, as `ir.Variable.Initial` does; a constant initial is an `OpConst` appended first. Rejected: wao's `Var(t Type, initial int) int`, which cannot express a 128-bit Var; explicit `Get` and `Set` methods, which add two identifiers for what `Append` and the Instruction fields already say.

The user also started a diagnosis round on wao's priorities 1 and 2 (edge moves and moves around calls; FP loads and stores through GPRs), with large-function spills and the threading budget, in `.agents-workspace/tmp/codegen-diag-20261110/`. It proposes fixes and lands none.

## 2026-11-10 — Cross-architecture emission for external units

**Rule.** A `ContextExternal` unit runs outside this process. It therefore encodes for any supported architecture and any CPU profile valid for it, in both tiers, and reads nothing about the host. `Unit.encoded` and `baselineUnit.templateFor` skip the host checks only for external units. `Bind`, `BindIn` and `BindAll` still return `ErrExternalCallOnly` for every external template (option C). Go-managed, native and foreign units keep their host checks at encoding, because they embed host runtime state (gateways, float adapters, Go unwind data).

**Rejected alternatives:**
- keeping the host checks at encoding for same-architecture external units;
- a mapping-time check needing a new `execution.ErrCPUUnsupported` and a CPUID probe moved to assembly (option A);
- an architecture-only mapping check (option B);
- for the table: an address mode on `OpLiteralLoad` (3B), a per-call stack copy, and select chains.

**Host-dependent inputs an external unit could reach:**
- `pinCallGoTargets` compared casts against `strconv.IntSize`. It now uses the target's address width (`promotionPolicy.addressBits`). This was reachable through ABI Go external units with `OpCallGo`.
- `Bytes`/`LinkAt` bound `ir.MathPi4Symbol` to this process's table. An external unit now embeds the table, via `machine.OpLiteralAddress` in the optimized tier and `pkTable` in the baseline tier.

**`OpLiteralAddress` forms:**
- amd64: `LEA` with RIP, 7 bytes.
- arm64: `ADR` (4 bytes), or `ADR` plus `ADD`/`SUB` with `LSL #12` (8 bytes, about ±16 MiB). Relaxation returns a `LimitError` beyond that.
- riscv64: `AUIPC`+`ADDI`.
- loong64: `PCADDU12I`+`ADDI.D`.
- ppc64le: a 24-byte BCL/MFLR sequence that keeps LR in R12, on every level. POWER10 `PADDI` waits for 64-byte placement (TODO).
- 386: `MOV r32, imm32` with `Reloc386Literal`, so `Bytes` returns `ErrCodeBaseRequired` and `LinkAt` works.

The ppc64le baseline tier forms its own 28-byte sequence and never writes R12:
- With a frame, LR is free to overwrite.
- Without one, LR is kept in R11, or in R0 when the destination is R11. R0 is zeroed afterwards.

**Bugs the round's own checks caught:**
- The first ppc64le baseline form expanded through R12 after the call target was already in R12. `TestExternalPi4AsCallArgument` crashed under `qemu-ppc64le`; native and encoder tests passed.
- The arm64 long form originally used X16/X17, and X16 is the call target register. This was found by reading, and the form is now temp-free.
- Routing arm64 `Literal` through a wrapper copied its plan (about 340 bytes) once more per load. That gave arm64 baseline `fp` +4.8% and `calls` +1.7% (20-pair confirm). Restoring the load path's shape gave 0.987 and 0.984.

**Byte comparison:** 2,600 programs (18 workloads and 2,582 irconform cases, serialized once on arm64 as IR JSON), × 6 targets × 2 tiers × 19 profiles = 98,800 rows per host.
- All six hosts (arm64 native; amd64, 386, riscv64, ppc64le and loong64 under QEMU) emitting for all targets: 592,800 rows compared, 0 differences. 386 as host included.
- Flipping one bit of one arm64 reference row produced exactly one difference per other host (4).
- After the ppc64le/arm64 fixes, a re-dump on arm64 changed exactly 12 rows: ppc64le baseline sin/cos. A ppc64le-target re-dump on six hosts gave 93,600 rows, 0 differences.

**Execution:** arm64-emitted templates ran on every target, against `irinterp`.
- Sample: 199 programs × 2 tiers × 2 profiles, plus every sin/cos row.
- Per host: 392 rows and 51,988 inputs (386: 384 and 51,668). 0 mismatches.
- sin/cos: 24 rows per host, each with 1,027 inputs including Payne-Hanek arguments.
- Flipping a high bit of one table word gave 3,444 mismatches (arm64 and 386).

**Host differential:** `before/` (4284df3) against the candidate, every context, both tiers. 52,000 rows per host on six hosts. Exactly 16 rows changed on each, all external sin/cos units.

**Exported API diff:** exactly `machine.OpLiteralAddress`.

**Which layer would catch a host dependency:**
- Only the QEMU cross-host matrix compares a host's output with the target's own, and the corpus is ABI C only.
- The `pinCallGoTargets` case needs ABI Go, so the 32-bit-host probe found it. `TestCallGoTargetPinUsesTargetWidth` now pins it on any single host: a structural check plus a 386 listing taken from a 386 host.
- Register clobbers in table sequences only show when code runs under the target's emulator.

## 2026-11-10 — Diagnosis of wao's code-generation gap

A diagnosis round (no fix landed; static arm64 counts only) found code-level causes for wao's priorities, with prototypes behind environment switches in `.agents-workspace/tmp/codegen-diag-20261110/tree`. Edge permutations come from positional label-parameter homes: parameter i gets the i-th volatile register whatever value it carries, and cross-block threading orders each label's parameters differently. Moves around calls come from Var homes that use preserved registers only under register pressure; the preserved-first ordering when a function calls depends on `PreservesRegister`, which the arm64 and amd64 policies do not implement, so it never runs on wao's targets. Large-function code size comes from threading every SSA local into nearly every block, with unshared slots past the volatile registers; that is also why all-memory locals were smaller and why switching to Vars helped. Wao's back edge leaves the register path because a two-part condition's constant exceeds the +-4095 immediate check. Prototype effects on wao's Var-form code: preserved Var homes -20 to -25%, value-based label homes -10 to -13%, both with the constant fix -24 to -28%. Unverified beyond arm64 native tests; one riscv64 frame test fails with the preserved-homes prototype. The round also exposed the optimized tier misreporting an amd64 C-call argument limit as `ErrInvalidFunction` (reproduced here).

## 2026-11-10 — 386 panic in a new slot test

The OnesCount round found `TestVariableSlotsWarmSortAndCalls` panicking on 386 at `ba510e5`. The defect was in my test from the slot follow-up (committed in 414772b): `slotCallProgram` passed a 64-bit constant as the C call target, and the builder checks call targets against the host's native width, so the program is invalid on a 32-bit host. Fixed by building the target with `builder.NativeBits`; the slot tests pass on arm64 and on 386 under QEMU. Native arm64 gates could not catch it; the 386 QEMU package run would have, and the follow-up skipped QEMU.

## 2026-11-10 — OnesCount phase 1 verified; phase 2 approved

An independent review of OnesCount phase 1 found nothing required: 3.4 million native results from 5,200 random programs plus 12.3 million single-operation results, natively and under QEMU on all six targets and the relevant CPU profiles, all match `math/bits`; six mutants and a corrupted reference were caught. Listings of programs without OnesCount are identical (203,892 rows per side), but 31,480 abi reports differ because `abi.VectorOperation.Operation` holds raw opcode numbers that the mid-enum insertion shifted; the implementer's differential never compared reports. The 13 baseline rows at +1.0-2.1% are layout: the implementer blamed the hot function leaving 64-byte alignment, but re-aligning it does not recover the cost, while shifting the unchanged pre code by 16-48 bytes costs up to 2.7% by itself; averaged over four layouts the cost is +0.1-0.4%. The user accepted it and kept the approved placement; moving the opcode to the end was rejected.

The user approved phase 2 option B: `machine.OpOnesCount` and dedicated `OnesCount(w, d, s)` assembler methods (amd64, arm64, ppc64 and i386 byte and text assemblers; riscv64 and loong64 byte assemblers), plus `WithCPU` on the i386 assemblers, 13 identifiers. Rejected: option A, widening `OpCountZeros`/`CountZeros`/`CanCountZeros`, which changes existing exported behaviour and documented FORMS rows; option C, native forms in the baseline tier only; a loong64 `WithCPU` (compile gates LSX); arm64 CSSC (needs a new extension name).

## 2026-11-10 — Independent review of cross-emission

An independent review found the round clean except one required fix. Cross-emission bytes: 3,859 programs of its own (irconform with other Func variants, workloads at a non-default size, 1,250 generated programs, 17 table probes), 5 Func variants, 3 profiles per target, both tiers: 1,422,360 comparisons, 1,185,300 across hosts, 0 differences, including 386 as host; one flipped bit gives exactly one difference. It left `ir.MathPi4Symbol` unbound on purpose, which the implementer's harness had masked by binding every symbol. Boundary tests of every `OpLiteralAddress` form, decoded with the x/arch disassemblers: 0 wrong addresses, 0 valid offsets rejected on a 64-bit host. Execution against irinterp: 1,124-1,686 rows and 162,424-487,272 inputs per host, 0 mismatches; a corrupted table fails every table row. Mapping: 1,440 Bind attempts on external templates return `ErrExternalCallOnly` with no leaked mappings. Timing spot checks all within 1%.

Required fix (R1): the amd64 literal forms (`OpLiteralAddress`, and the older `OpLiteralLoad`) checked their range with `int(ins.Disp)`, so on a 32-bit host a Disp of 2^32 or more encoded a wrong rel32, and valid Disps of 2^31 or more were rejected. The compiler never produces such a Disp; only direct callers of the amd64 assembler on a 386 host could. Fixed with an int64 check (`literalDisplacement`), and the regression cases in `TestLiteralAddress` fail on 386 without it. The existing test also had a case whose pc is beyond `SetPC`'s range on a 32-bit host, so `TestLiteralAddress` had never passed on 386; its guard now skips those pcs. No QEMU gate ran the amd64 encoder tests on 386 before.

Advisories applied: the `Unit.Template` comment now says an empty Architecture still means the host's, and `OpLiteralAddress`'s comment points to FORMS.md for the registers each form writes. Open: a caller's link-time binding for `ir.MathPi4Symbol` on an external template is now refused with `ErrInvalidFunction`, where 4284df3 used it (decision pending).

## 2026-11-10 — External units refuse a link-time pi4 binding

The user decided that an external template keeps refusing a caller's link-time binding for `ir.MathPi4Symbol` (`ErrInvalidFunction`, the general rule for a binding the code does not reference), now that the table is embedded. A compile-time binding through `compile.Func.Constants` is still used. Documented in `ir/math.go` and `docs/ir.md`, and pinned in `TestExternalUnitsEmbedPi4` on all six targets and both tiers. Rejected: ignoring the binding silently, which hides a caller's mistake; honouring it, which brings back a relocation and gives up the self-contained image.

## 2026-11-10 — OnesCount phase 2 verified; decisions on the next rounds

An independent verification of OnesCount phase 2 (native forms, option B) ran in three parts. Correctness: 17,600 encodings decoded by `x/arch` (and binutils on arm64), 12.6M inputs against `irinterp` on six targets and every gating profile, 16 mutants all caught, 249,648 rows without OnesCount byte-identical to phase 1. Review: API diff exactly 4 + 13; one required fix, the optimized tier's `ClobberedFPRegisters` misses V31 (arm64) and F0 (loong64) because `machine.FloatWrites` has no `OpOnesCount` case (the baseline lists them; no test layer caught it, as no test compares the two tiers' reports); smaller items: a per-compile closure for 386 popcnt profiles, doc wording, the ppc64 doc paragraph. Timing: amd64/base/scopes +1.1% and amd64/base/small +1.0% with identical instruction counts; arm64/base/calls is layout.

User decisions: the timing is accepted for now and must be revisited (TODO); the fix round for phase 2 goes ahead; cross-emission is committed; the diagnosis prototype worktree is not handed to wao for now; the no-API codegen fix round (P3, P2 gated on hot calls, P1 generalized, the amd64 7-argument error kind) goes ahead; `compile.LimitCrossBlockValues` ("cross-block values", after `LimitArguments`) is approved for the threading budget.

## 2026-11-10 — wao confirms cross-architecture emission end to end

wao, on c166eda, builds amd64 `.syso` files from an arm64 wao. All 1,193 v2 spec and tail-call modules encode for amd64 in both tiers without error (`TestCrossCompile`), and the full Emscripten suite (SQLite, C++ EH, setjmp, dylink/PIC, faults) passes with only the test binaries under qemu-x86_64. wao now passes `TargetSpec.CPU` explicitly (GOAMD64 vN -> x86-64-vN; GOARM64 -> armv8.0-a plus lse/pmull). Before, host builds took the detected host CPU, so a `.syso` could carry host-only features; pinning armv8.0-a on arm64 left its benchmark unchanged. Answered wao: in-process contexts still validate the profile against the host at encoding; ContextExternal units never do, even for the host architecture, so whoever runs their bytes checks the CPU.

## 2026-11-10 — OnesCount (population count): IR operation and inline lowering (phase 1)
- OpOnesCount follows OpTrailingZeros, as approved, and renumbers OpFProductError..OpFence by +1.
  - 17 JSON fixtures under compile/testdata store ir.Instruction.Op numerically. The implementer rewrote 1,136 values and
    checked them by decoding with both trees: 2,348 instructions, 0 name differences. Without the rewrite,
    1,136 differ.
  - Reports change numerically too: abi VectorOperation.Operation carries the raw opcode, so vector entries
    >= 54 shift by one (OpVCarrylessMul 59->60, OpVShuffle 74->75, OpVExtend* 75/76->76/77). The operations
    are the same by name.
  - The out-of-tree frozen listing corpus needs an Op >= 54 remap before any replay.
- Inline lowering in both tiers: the SWAR count of 2-, 4- and 8-bit fields, then a shift-and-add byte sum and
  AND 0x7f.
  - No multiply, so 386 needs no 64-bit multiply expansion and riscv64 needs no 0x0101... constant.
  - Ops run at register width without narrows: the input is zero-extended and no field exceeds its width.
  - Each mask is an AND immediate when the target takes either the w-bit or the register-wide form.
  - Baseline: an engine-level record expansion (lowerOnesCount) with allocator temporaries. 386 counts
    EDX:EAX word by word.
  - Rejected:
    - Routing through OpCountZeros/CanCountZeros: amd64, arm64 and loong64 Policy.CanCountZeros ignore the
      opcode, and the route is an exported behaviour change.
    - Per-encoder expansions: six copies tied to each target's scratch conventions.
    - A multiply-based byte sum.
- Test layers:
  - A mask wrong only at count 64 is caught only by the all-ones edge input; the 5-sample selection verifier
    misses it.
  - A wrong 386 pair split is caught mainly at run time. The verifier rejects only some of the functions
    (96 of them vs 5,148 runtime mismatches, reviewer).
  - Execution tests with edge inputs are the guard.
- IR scalar widths are 8/16/32/64 (§3). A request for widths 1 and 33 means validation tests.
- Compile time (phase 1 vs ba510e5): 13 baseline Var/scope rows measured +1.0-2.1% in two blocks. The
  reviewer's layout matrix showed a whole-layout effect:
  - Shifting the unchanged ba510e5 code by 16-48 bytes costs up to +2.7%.
  - Over four layouts, phase 1 costs +0.1-0.4%.
  - Re-aligning baselineEngine.instruction alone does not recover it.
  Not attributable to OnesCount; accepted.

## 2026-11-10 — OnesCount native forms (phase 2, option B)
- API: machine.OpOnesCount; OnesCount on the amd64/arm64/ppc64/i386 Byte and Text assemblers and the
  riscv64/loong64 ByteAssembler; i386 WithCPU on both assemblers.
  - Rejected: widening OpCountZeros/CanCountZeros (option A). It is an exported behaviour change of
    documented rejections, and the policies ignore the opcode.
  - ppc64 has no exported opcode constants: unexported popcntd/popcntw follow the lbarx precedent.
- Forms:
  - amd64/386 POPCNT behind popcnt. It writes all six arithmetic flags, and no fact is claimed.
  - arm64 FMOV/CNT.8B/ADDV/FMOV in V31, which is never allocated and is reported by ImplicitWrites and, in
    both tiers, by Report().ClobberedFPRegisters (loong64 likewise reports F0). The optimized tier first
    missed both: machine.FloatWrites had no OpOnesCount case. TestOnesCountFPClobbersAgreeAcrossTiers now
    checks the tiers agree.
  - riscv64 CPOP/CPOPW, behind zbb in the assembler itself.
  - ppc64 POPCNTD/POPCNTW (POWER8 floor).
  - loong64 LSX vpcnt.d through f0/vr0, gated as LSX vector code is (VectorsOff disables it).
  - The selection carrier is SelectedCountZeros with Arithmetic OpOnesCount; capability comes from an
    unexported onesCountNative on each compile target.
- Bug classes:
  - A count that hides its x86 flag write was missed by compare->count->select/branch tests, because compile
    re-compares before those consumers. It is caught only by `sub; popcnt; branch on the sub result` with
    inputs where both arms differ: equal pairs and zero second values (m7: 4,074 mismatches).
  - The selection verifier caught the 386 native-pair mutant at compile time.
- Per-compile cost: the baseline finish builds a machine target per compile (newMachineTarget in
  baseline_emit), so fields added to compile targets cost in tiny programs.
  - i386Target resolvedFeatures + 48-byte profile: 386/base/tiny +1.2-1.6%.
  - loong64Target full compileOptions copy: loong64/base/tiny +3.0%.
  - Both were confirmed in two blocks, then fixed by keeping only options.target (when cpuBound) and reading
    the capability lazily.
- Phase 1 -> phase 2 differential: 197,600 rows (both tiers, all targets, popcnt/zbb/lsx profiles included).
  0 listing, 0 report and 0 error differences. Template bytes differ in 32 math-sin/cos rows, by the pi4
  address word only.
- Execution: 1,949,184 inputs against irinterp, 0 mismatches. Every target, native and inline profiles, flag,
  FP-live and vector-live neighbours.
- Timing (phase 2 vs phase 1, independent review): 210 rows, median 1.0001.
  - Confirmed in two blocks: amd64/base/scopes +1.1% and amd64/base/small +1.0%.
    - Callgrind instruction counts are identical (+2.7 of 5,091,263 Ir/op).
    - The changed amd64 functions run zero instructions on these rows.
    - Reverting the amd64 baseline file to phase 1 still gives about +1% at some layouts.
    - So this is code placement, not added work, though 16 padded layouts did not average it away
      (geomean +1.1%).
  - arm64/base/calls is layout: it flips sign with layout.
  - The user accepted this for now, to be revisited.
- Port onto c166eda (after cross-emission): `machine.OpOnesCount` follows `OpLiteralAddress`. Independent
  verification of the port: 520,750 rows per side vs c166eda with listings identical (6 arm64 Go-managed rows
  differ only in a Go function address), reports identical after the Operation +1 renumbering, external
  template bytes identical; 7,024,600 inputs against irinterp on six targets; 39,580 cross-emitted rows equal
  each target's own output and 8,063,280 inputs of arm64-emitted code ran correctly under QEMU; full compile
  suites under QEMU for amd64, riscv64 and loong64 pass.

## 2026-11-12 — Codegen fixes for wao: label homes, Var homes around calls, large-constant branches, ordered edges

Three rounds, approved 2026-11-10 and 2026-11-11 (implementer: subagents, then Codex for round 3), from the diagnosis of
wao's priorities. Work dirs: `.agents-workspace/tmp/codegen-fix-20261110/` (reports `report.txt`,
`report-followup.txt`, `report-followup2.txt`) and the reviews `codegen-fix-review-20261110/`,
`codegen-fix-review3-20261112/`.

- **P3, large constants in two-part branches.** A compound predicate with a constant outside the immediate range now
  stays on the register path when the target compares directly or a free register that is no Var home can hold the
  constant; hardening keeps blinding. Particle loop 122 -> 107 instructions, stack accesses 15 -> 2. Test gap found by
  review (F3): removing the Var-home exclusion passed every test; irconform `control/var-two-part-bound-*` now catches it.
- **P2, preserved Var homes around calls.** Var homes prefer preserved registers when a preserving call (a syscall or a
  C call not bridged) sits in a layout loop span; Go and bridged calls do not qualify. Rejected: preserved homes around
  calls outside loops (per-entry saves without a loop benefit; the diagnosis prototype grew a riscv64 managed frame past
  its test's limit) and adding `PreservesRegister` to the arm64 and amd64 policies (new API). Effect relative to the
  post-P3 stage: start -25% code.
- **Bug class F1 (found by review, not by tests):** with P2, the `withholdPreserved` frame retry replanned the same
  homes, so programs that fit a tight `StackPolicy.BytesAvailable` on 785a6e4 failed with `ErrStackRequired` (arm64,
  12 Vars, 128 bytes). No test used a tight budget with calls in loops. Fix: an internal `plainHomes` retry with
  785a6e4's home rule before withholding preserved registers; an 840-row minimum-budget sweep has 690 equal, 150 smaller
  and 0 larger budgets than 785a6e4, and `TestVarHomesAroundCallsFitSmallFrames` fails on the first round.
- **P1, value-based label-parameter homes.** Each parameter joins a union-find class with its incoming values
  (constants excluded); labels are assigned in layout order, a class keeps one register or slot where it can, preserved
  registers for overflow in loops and for classes crossing preserving calls. Rejected: largest-label-first order and
  claimed preserved crossing homes (larger code). rotation-ssa 1,504 -> 904 bytes, hot loop 92 -> 37 instructions
  without stack accesses; fib loop 20 -> 16; balance-ssa compiles (183,672 bytes arm64) where 785a6e4 hit
  `LimitSpillWords`. The pass skips programs without label parameters; its cost on the `loops` rows dropped 1.57M ->
  26K instructions per lowering in round 2.
- **Crowded labels** (one class holds more parameters than the general registers; every value rotating through every
  position merges all values into one class, +12-15% compile instructions in round 1) take positional registers.
  Their slots: fresh slots (round 2) left 2,572 386 generated programs over `LimitSpillWords` (4,000 on 785a6e4) and
  made synthetic shapes fail again, which sends wao to its all-locals-in-memory retry, a second full compile with much
  slower code. The user chose class slots on 2026-11-11 (128 programs over the limit). Slots shared by position were
  rejected (+31% compile instructions on the shape).
- **Ordered edge transfers** (round 3, user-approved change in what `regalloc.PlanEdgeTransfer` returns; signature,
  `EdgePlan` and `Home` unchanged): slot destinations are written after their readers, and only a real cycle (or a source
  a later register destination needs) gets a temporary; slot stores stay before register moves. A chain needs no
  temporary, a swap one. On the all-rotating shape the maximum edge temporaries drop 7 -> 1 (amd64 16x64) and 16 -> 1
  (arm64 32x64); edge loads/stores vs 785a6e4 are 905/973 -> 963/1,031 and 2,070/2,143 -> 2,119/2,192 (class slots
  alone: 1,032/1,100 and 2,197/2,270). Per-edge maps were replaced by slices and stack buffers: Go map work on that shape
  28% -> 19% (amd64) and 31% -> 19% (arm64) of compile instructions, loong64/opt/outer-values 9.4% -> 4.7%.
  Forward-only conformance cases missed an ordering mutant; backward rotations now catch it.
- **The optimized-tier call-arity error** (amd64 C call with 7 arguments) is now a `LimitArguments` `*LimitError` in both
  tiers, for every target and call kind, matching the baseline.
- **`compile.LimitCrossBlockValues`** (approved API) reports the cross-block threading budget, previously reported as
  `LimitArguments`. The doc comment was amended to what the code counts (one unit per block a value is live into, plus
  one per edge into it; a value a switch passes to a successor only because another needs it counts one unit; limit 8
  per lowered instruction plus 65,536), and the user approved the amended text on 2026-11-11. sqlite3_step-ssa still
  exceeds the budget (398,113 > 398,112).
- **Results vs 785a6e4.** Compile time: no optimized row over 2% averaged over four padded layouts (largest
  loong64/opt/pressure +1.75%); against round 2, no optimized row over 1%; the baseline engine is unchanged and no
  baseline row shows a reproducible instruction increase. No `BenchmarkZZX` row has a crowded label. The all-rotating
  shape costs +3.0% compile instructions (amd64 16x64; round 1 had +12%). amd64 16 x 1,024 and 32 x 256 still refuse with
  `LimitSpillWords` (4,097 > 4,096), as on 785a6e4; arm64 32 x 256 compiles again.
- **Verification.** Round 1 (independent): 1,401,260 differential rows, 7,819,200 execution runs, 122,480 callee-saved
  runs. Round 3 (Codex): baseline tier byte-identical over 711,020 rows; 52,511 changed optimized listings, all with a
  slot destination on an edge or a crowded label; 1,518 more optimized programs compile; 5,141,800 comparisons against
  irinterp on six targets, 0 mismatches, run with `GODEBUG=asyncpreemptoff=1` (see the next entry); 139,880
  callee-saved runs, 0 clobbers. Independent round-3 review: no required fix; 200,000 random and 93,312 exhaustive edges
  replayed on a simulated machine, three ordering mutants caught; 47,756,400 comparisons with async preemption on
  (arm64 native, riscv64 and 386 under QEMU), 0 mismatches; Codex's compile-instruction, timing, spill-limit and wao
  static counts reproduced.

## 2026-11-12 — Go calls from unregistered generated code crash the runtime (harness misuse, not a compiler bug)

The execution checks of the codegen rounds crashed twice on riscv64 under QEMU ("unknown caller pc" in a GC stack scan;
"unexpected return pc" in a Go callee) in the harness configuration `Go/Plat/Ext`: a Go-ABI function lowered in
`ContextExternal`, mapped in this process through `execution.NewCode` with no registrar, calling Go. Codex investigated
(`.agents-workspace/tmp/rvcrash-20261112/report.txt`). All 104 failures it collected have an unregistered generated
return address as the caller of the Go callee: when the callee is preempted, or runs a GC or grows the stack, the
runtime cannot unwind through the generated frame. It reproduces on riscv64, arm64 (natively too), amd64 and loong64,
equally on 785a6e4 and the codegen-fix tree (registration, execution and frame encoders are byte-identical between
them). With async preemption off, forced-GC and stack-growth controls still crash, so `asyncpreemptoff=1` only hides it.
The supported form (`ContextGoManaged`, `AssumePointerFree`, `Bind`) passed all 212 stressed process runs, half with
async preemption on, 2,026,800 comparisons against irinterp. `Lower` accepting Go calls in external units is
intentional (external Go-ABI encoding; `compile/call_go_target_pin_test.go` uses it). Decisions (user, 2026-11-12):
document the limit in README.md ("Calling Go code from within") and drop the in-process `Go/Plat/Ext` configuration from
the review execution harness. Not taken: making `Lower` refuse Go calls in external units (an exported behaviour change
that would remove the encoding without fixing anything supported; recommended against, not requested). Test layer: none of the shipped tests runs external Go calls in process;
only the review harness did, and wrongly.

## 2026-11-13 — Call-argument cycles must not use a preserved Var home as the temporary

Bug: wao's TestSQLite failed on amd64 after 4145d92 with SQLITE_TOOBIG from a GROUP BY query. In function 818 (3,197 IR
instructions, 21 Vars) the first C call's argument moves form a cycle, broken with `mov R12, R8; mov R8, RCX; mov RCX, R12`.
R12 was Var 1's home (parameter 2, 0x22fa0); after the move it held 0x10, and later reads of Var 1 corrupted SQLite's state.

Cause: the optimized tier's call and syscall parallel-move code (`compile/compiler.go`, the cycle scratch scan about line 1644)
took any register without an SSA owner as the temporary. A Var home has no SSA owner while it holds the Var, so the scan
ignored the home reservation (`homeReserved`) that the other scans in that path check. The omission is older than 4145d92:
P2 (preserved homes first when a preserving call sits in a loop) put Vars 0-3 in RBX, R12, R13 and R15 and so made the case
common. Only homes in registers the call preserves are at risk: homes in clobbered registers are saved before the argument
moves and reloaded after the call (`beforeHomeCall`/`afterHomeCall`), so riscv64 and loong64, which also chose such
temporaries in f818, were correct. Affected: amd64 and ppc64le (r15 in an eight-argument reduction); arm64 and 386 had no
such choice. The baseline tier keeps Vars on the stack and is not affected.

Fix: the scan also skips reserved homes; when no register is left, the existing temporary-slot fallback breaks the cycle
(f818 now uses `[RSP + 240]`). Rejected: changing home order or P2 (hides the omission, loses the optimization), and changing
the Online scope planning (not the executing path; the reservation already existed). Localization: switch-off copies of P1,
P2 and P3, P2 limited to one function, a listing scan of all 4,114 wao functions for callee-saved restores (clean), and QEMU
instruction traces of the two builds compared store by store.

Tests: `compile/call_cycle_homes_linux_test.go` (Codex's reduction: 10-21 loop-carried Vars, a dynamic target, Select and
mixed-width arguments, six and eight arguments, both tiers, plain and hardened, compared with irinterp). On unfixed code it
fails on amd64 and ppc64le and passes elsewhere. Seeds were raised to 32 and 24 (Var counts 10-21 for both), because the
original 4 and 8 caught the bug with one program per target; unfixed amd64 now fails 21 of 32 seeds (63 rows), ppc64le still
one (seed 7). Test layers that missed it: irconform has no calls; the execution generator's C callees take at
most four arguments and its programs are small (at most 34 slots); the callee-saved check sees only entry and exit, not a
Var inside the function after its own argument moves.

Verification: Codex's paired differential (4145d92 vs fix, six targets, both tiers): 1,270,340 rows, 6,856 changed, all
optimized and each with a logged reserved-home temporary in the unfixed compiler; baseline bytes identical. An independent
verifier reproduced this on 400,608 rows (462 changed: amd64 122, riscv64 232, loong64 104, ppc64le 4; three corrupted rows
caught), wao's amd64 TestSQLite (unfixed 2/2 fail, fixed 2/2 pass), the gates and an empty API diff. BenchmarkZZX never
reaches the changed scan, so compile time was not timed. Cost: on riscv64 and loong64 the fix replaces some correct register
cycles with a slot store and load (TODO).

## 2026-11-14 — Allocation checker and test-only scenario package

Step 2 of `.agents/docs/test-scenarios-plan.md`, done by Codex in three rounds
(work dirs `.agents-workspace/tmp/test-scenarios-20261113/`, `-r2-20261113/` and
`-r3-20261114/`), each verified by an independent reviewer.

What landed:
- **Allocation checker** (`compile/allocation_check_*.go`, build tag
  `nyanjit_alloc_check`, off by default). It interprets the allocated machine
  stream of the optimized direct walk before encoding, with one token per value
  part, and reports the position, the register or slot and the value lost. It
  requires that a definition physically writes its result, keeps widths through
  moves, spills and reloads, checks physical operand reads for integer, load,
  store, select and atomic forms, and starts each edge from the predecessor's
  state. Call and syscall clobbers come from hand-written tables that cite the
  psABI, Go's internal ABI and the kernel's vDSO syscall wrappers, not from
  `backend/abi`. The baseline tier gets frame and storage checks only.
- **`compile/scenariofuzz`**, all `_test.go`: generator shapes 6, 7, 8, 15 and
  16, a call recorder compared against `irinterp` (call trace and results), the
  managed context with `Bind`, an arm64 known-callee fixture, the tagged checker
  sweep and the external corpus runner. The default `go test` takes 0.3 s on
  arm64 and under 10 s per target under QEMU; larger ranges are opt-in.
- With the tag off, every compile-package text symbol keeps its name and size on
  arm64, amd64 and 386, and 207,751 deterministic listing rows match `9e941d8`.
  No exported API changed.

Decisions (the user's, 2026-11-13):
- **The wao SQLite corpus stays out of git.** Rejected: a reduced subset under
  2 MB in `compile/testdata`, which would need NOTICE entries for its MIT and
  NCSA parts; the full 12.5 MB file would have doubled the repository. Tests
  read `NYANJIT_CORPUS` (and `NYANJIT_CORPUS_WORLD` to execute) and skip
  without it. The regeneration steps are in the round 2 report; the wao tree
  it was captured from had local changes, saved there as a patch.
- **The corpus memory guard lives in the test.** Rejected: an `Options` hook in
  `instrument/irinterp` (new API) and Codex's first version, a build tag with a
  process-global lock in `irinterp` that deadlocked when `Options.Call`
  re-entered `Run`. The test now inserts checks into a copy of the IR, and
  `irinterp` is unchanged.
- **The harness is a test-only package under `compile/`,** like
  `compile/varfuzz`, rather than an `instrument/` package with exported API.
  The listing and equivalence driver went to the review-rounds skill assets.

Bug classes and which layer caught them:
- Round 1's checker caught 15 of its 16 development faults but only 1 of 6
  faults the reviewer held out. It adopted whatever value sat in the result
  register, ignored move widths and read clobbers from `backend/abi`, so a
  missing move, a 32-bit copy of a 64-bit value and a missing R11 clobber all
  passed.
- After round 2, 11 fresh held-out faults: the checker caught 8 with the wao
  corpus and 6 without it, the default `scenariofuzz` run 5, a 33-fold seed range
  still 5, and the old native suites 8 (6 by wrong results). The checker's three
  misses are real miscompile classes that only `instrument/irconform` caught:
  two-word result moves in `finishPair` after the walk, x86 two-address
  expansion destroying an operand on 386, and binary32 values in 64-bit FP
  registers (TODO).
- The default `scenariofuzz` run on arm64 fails on M03 (a call-cycle temporary
  holding a live SSA value), M09 (a Var home not stored on scope exit) and the
  f818 revert, which no suite caught at the 2026-11-13 baseline. M03 and the
  f818 revert show up as wrong results through the known-callee fixture; the
  call trace alone misses them.
- The checker flags f818 on a literal `4145d92` archive ("R12 lost Var 1"), and
  the review's loong64 finding (the syscall witness listed only R4) is fixed: the
  sweep now catches R13 dropped from the compiler's loong64 syscall clobbers.

Measurements: the opt-in six-configuration sweep compiled 293,208 rows on all
six targets and both tiers with 0 findings. The checker's cost when enabled is
2.4x median and 311x worst (amd64 `many-vars-loop`, 8.9 ms to 2.8 s); off, it
costs nothing.

## 2026-11-16 — binary32 edge transfers to integer homes; scenario shapes 17-21

Round and review files: `.agents-workspace/tmp/scenario-shapes-20261114/`
(shapes) and `.agents-workspace/tmp/ppc-edge-fix-20261115/` (fix, two
follow-ups, `verify/verify.md` and `verify/verify2.md`). Codex wrote the shapes
and the first fix. A Claude agent finished the shapes after Codex ran out of
usage and its content filter blocked it, and wrote follow-up 1. Codex wrote
follow-up 2.

**Bug class.** At a label edge, a binary32 value in an FP register or FP spill
slot moved to an integer home with no conversion. The IR keeps narrow values
zero-extended in registers (`docs/ir.md` line 98).
- **ppc64le:** wrong in every bit, because FPRs and `stfd` hold the double format.
- **riscv64:** wrong in the upper word (NaN-boxed registers, `fsd` spills).
- **loong64:** wrong in the upper word (unspecified upper word, `fst.d` spills).

There were two sites in `emitEdgeArgs`:
- the deferred reload of an FP slot into a GPR label home;
- the store of an FP register or FP slot into an overflow label slot.

On ppc64le the reload was present since a1fb01f.

**Which layer caught what:**
- **The ppc64le reload:** shape 21, in hardened rows: 6 call-trace and 6
  result mismatches per POWER model. Hardening turns constants into integer
  XORs, which gives a value both an FP spill slot and a GPR label home. The old
  shapes and the tagged checker missed it; the checker does not model FP
  formats.
- **The ppc64le overflow-slot path:** the implementer, while checking the
  neighbouring paths as the handoff asked. No suite had it.
- **The first fix's own bug:** the overflow-slot conversion wrote the edge
  scratch register (R10) while it held another source of the same edge. The
  review's random multi-label programs caught it (14 of 78 units wrong), and
  so did the tagged checker on those programs (46 findings). Shape 21, the
  regressions and the listing corpus did not reach it.
- **riscv64 and loong64:** the same random programs with a 64-bit fold (196 and
  121 of 400 wrong). Every in-tree check missed them: the regressions read the
  values only through FP operations, and the corpus does not reach those sites.
- **Narrow C call results** were found while extending shape 19. Both tiers
  return the callee's whole register for an 8-, 16- or 32-bit result. That is
  filed in TODO.md for the user's decision, not fixed.

**Decisions:**
- **Which targets convert:** one unexported per-target property,
  `binary32FloatHomeNotBits`, true on ppc64le, riscv64 and loong64, found by
  interface assertion as `onesCountNative` is. Rejected:
  - `Architecture() == "ppc64le"`;
  - the first round's `binary32SpillIsFloat64`, which described ppc64le's
    format rather than what the edge needs;
  - a riscv64- and loong64-specific zero-extending 32-bit reload. The slot's
    low word is the bits there but not on ppc64le, and one conversion through
    F0 serves all three.
- **The scratch register:** a conversion into an overflow slot saves the edge
  scratch register in the edge scratch slot when it holds a source, and the
  frame reserves that slot. Rejected:
  - teaching `PlanEdgeTransfer`, which needs a new exported field or a change
    to its documented behaviour;
  - converting without a GPR, which needs new machine operations per target;
  - borrowing another free register, which still needs the save when every
    register is a source.
- **Shape 17:** it does not reach the optimized tier's FP callee-saved
  handling. The optimized FP pools hold no callee-saved FPR, so the class
  does not arise there. Widening the pools for a test was rejected, because
  it is a production allocator change.
- **Shape 19:** the dropped 16-bit zero-extension after `imul` (S19ZE) is
  invisible at run time for valid programs: 0 differences over 39 producers
  and 4,992 inputs. Only the checker sees it. Shape 19 now feeds narrow
  operations wide values, which kills the visible neighbour S19ZW on amd64.
- **The listing harness** now seeds each row with `cryptotest.SetGlobalRandom`,
  so hardened rows repeat and are compared. The first round's comparison
  excluded them, and so missed the 48 hardened shape 21 rows that reach the
  fix.

**Results:**
- **Held-out G01-G13** (11 change code), scored by the review:
  - old shapes alone: 5;
  - the default `scenariofuzz` run with shapes 17-21: 11 (G11 only by a 386
    crash);
  - the checker: 8, with or without the external corpus;
  - the rest of `go test ./compile`: 9.
  G01-G13 are development faults now.
- **Regressions:**
  - on 8b530db: 42/56 cases wrong for the label-home reload, 48/48 inputs for
    the overflow slots, and 36/36 for the scratch source;
  - on the first fix: 18/36 for the scratch source;
  - on the final tree: 0 for all three.
  - With the save removed, the scratch-source test fails on power8, power10,
    riscv64 and loong64.
- **Random programs on the final tree:** 0 wrong in 48,000 runs on the three
  targets, and the checker found 0 problems in 4,800 units.
- **Listings:** only shape 19 rows change on every target, plus 48 hardened
  shape 21 rows on ppc64le, each the `ld` replaced by `lfd f0; xscvdpspn;
  xxsldwi; mfvsrwz`. Frames are unchanged.
- **Default `scenariofuzz` time:** under 15 s per target; 386 under QEMU on a
  little core takes 14.1-14.4 s.

## 2026-11-17 — arm64: redundant zero-extensions and branches over jumps

Requested by wao on 2026-11-14 (TODO.md "Requests from wao: arm64
peepholes"); its memory loop, function 1053, is the reference. Codex
implemented it and a follow-up; a Claude verifier reviewed it. Round files:
`.agents-workspace/tmp/arm64-peephole-20261116/` (`report.txt`,
`report2.txt`, `verify/verify.md`).

**What changed (optimized tier, arm64 only):**
- `arm64ZeroExtended` (`compile/zero_extended.go`) now trusts 32-bit
  immediate shifts and FP-compare booleans. A following narrow is dropped
  only when the instruction just before it writes the narrowed register with
  a wide enough zero-extension. Each control block gets a fresh emitter, so
  nothing is trusted across a label, a branch target or a call.
- An i32 multiply-add and 8/16-to-32 sign extensions use compiler-private W
  encodings, so their results need no mask. 64-bit results keep the X forms.
- A conditional branch over an unlabelled unconditional jump becomes one
  inverted branch when the target is in range. Later relaxation turns it
  back into the pair if it no longer fits.
- `registerImageFlags` no longer treats a 32-bit sign extension as
  sign-extended to 64 bits, since the W form zero-extends it.

**Decisions:**
- **W forms:** compiler-private encodings. Rejected: changing what
  `machine.OpMulAdd` and `OpSignExtend` mean, which is documented API.
- **amd64:** a `pMulAdd` fact added to `amd64ZeroExtended` was removed in
  review. amd64 never forms a multiply-add, and the round was arm64-only.
- **The fold** runs inside arm64's control-flow layout (`relaxControlLayout`),
  before relaxation, so relaxation can undo it.

**Results:**
- **Patterns, optimized tier, listing corpus:** these all go to 0:
  - masks after `lsl` 18,568, `lsr` 8,203, `ror` 15,190, `asr` 349, `cset`
    277, `madd` 33,867, `sxtb` 644 and `sxth` 775;
  - branches over jumps: `cbnz` 4,590, `cbz` 2,868, `tbz` 386, `tbnz` 3.

  146 `b.cond` over `b` sites stay, because another edge also jumps to the
  `b`. Optimized arm64 instructions go from 9,443,570 to 9,361,155. The
  baseline tier is unchanged.
- **f1053:** 7,416 to 7,353 instructions. Its loop paths go from
  107/104/99/96 to 105/101/96/92 per iteration.
- **Listings:** the other five targets are identical, encoded bytes and
  hardened rows included. All 4,614 changed arm64 rows are one of the
  rewrites.
- **Correctness:**
  - the default `scenariofuzz` run, the checker sweep (51,748 rows),
    `irconform` (2,652 cases in 7 configurations) and the wao corpus
    against `irinterp` (5,506 runs) all give 0 mismatches and 0 findings;
  - QEMU passes on the other five targets.
- **Performance** (CPU 5, ABBA):
  - `sha256-scalar` is the only benchmark workload whose code changes. It
    runs 6.1% faster and compiles 6.1% faster.
  - `tiny` compiles 0.55% slower (24 pairs). That is the compiler binary's
    code layout: `tiny` never reaches the new pass, and removing the
    never-executed call restores it.
  - `sign-aliases` compile time was inconclusive (TODO.md).

**Planted faults** (the review's; rows are changed arm64 listing rows):

| Fault | Rows | Caught by |
|---|---|---|
| 8/16-bit shift trusted at its own width | 1,168 | scenariofuzz, checker, compile tests, irconform |
| W-form MADD for address arithmetic | 30 | compile tests, irconform |
| MADD W operands swapped | 1,038 | scenariofuzz, compile tests, irconform, corpus |
| SBFM W imms off by one | 308 | the round's unit test, irconform, corpus |
| W-form SBFM for 8/16-bit results | 36 | checker (selection verifier), irconform |
| 64-bit shift trusted as zero-extended from 32 | 15 | checker, the round's unit test |
| Fold target check weakened | 669 | irconform, corpus; the follow-up's unit test now too |

Dropping the fold's label check or its range check changes no row: after
compaction no `b` that follows a conditional branch is a label target, and
relaxation regrows a folded branch that no longer fits. Only unit tests
see them. In-tree end-to-end suites missed the weakened target check, and
only `irconform` and the out-of-tree corpus caught it. That shows branch
layout has thin coverage in `scenariofuzz` (shape 9, "Edges and labels",
is still open).

## 2026-11-17 — Address folding for 8-, 16- and 32-bit loads and stores

The folded memory forms (`OpLoadOffset`, `OpStoreOffset`, `OpLoadAddress`,
`OpStoreAddress` and their `Selected*` forms) were 64-bit only, so every
narrow access computed its address with separate adds. wao's memory loop
paid about 8 instructions per iteration for it, most of SQLite's ALU excess
against Cranelift (TODO "Requests from wao: arm64 gap to Cranelift").

**Decision** (the user, 2026-11-17): `Instruction.Bits` 8, 16 and 32 on the
four forms is the access width. Loads zero-extend and stores truncate, as
`OpLoad8/16/32` and `OpStore8/16/32` do. `Bits` 0 or 64 is the old 64-bit
access. Narrow address scales are 1 or the access size; each target's
FORMS.md lists offsets, 64-bit scales and byte orders, and the scratch
register of its scaled forms (ppc64 r11, loong64 r19, riscv64 x30). A scaled
form whose value, base or index is that scratch is rejected. No new
identifiers. Rejected: new opcodes per width.

**What changed:**
- Encoders on all six targets, with FORMS.md rows for every range edge and
  scratch alias.
- The optimized tier folds base+offset and base+index into narrow accesses,
  including wao's zero-extended 32-bit index; an offset that does not fit is
  added first, then the indexed form. The baseline tier is unchanged.
- `zero_extended.go` treats a folded narrow load as zero-extended, so arm64's
  `ubfx` elision still applies.
- ppc64 `Instruction.writesGeneral` lists `stbx`, `sthx` and `stwx` as
  non-writing stores (found in review, below).

**Counts** (arm64, ContextForeign, C ABI):
- f1053 7,318 -> 6,940 instructions; its loop paths 105/101/96/92 ->
  94/91/86/83 per iteration.
- f77 56,614 -> 52,419 (adds 11,853 -> 7,645); f412 854 -> 813; f1034
  1,383 -> 1,239; f163 1,136 -> 1,034; f418 731 -> 659. Every hot function
  wao named shrinks.

**Listings:** programs without narrow accesses are byte-identical on all six
targets, as is the baseline tier. A structural classifier proved only 3,451
of 28,047 changed rows to be pure folds, because allocation shifts after a
fold; those rows were checked by semantics and by disassembling 205 narrow
rows by hand instead.

**Review** (two independent verifiers):
- 1,058,400 differential executions over widths, range edges, scales and
  top-bit-set indexes, natively and under QEMU, gave 0 mismatches, as did the
  wao corpus.
- Required: the tagged allocation checker rejected valid ppc64le programs (147
  findings in 51,748 corpus rows, 916 of 63,312 random cross-lowerings),
  because `ImplicitWrites` reported a narrow indexed store's value register
  as written. The default test suites and scenariofuzz passed it; only the
  checker sweep run on ppc64le saw it, and the round's own sweep had run on
  arm64 only. After the fix: 0 findings on all six targets (310,488 rows).
  A backend test (`TestFoldedNarrowStoreImplicitWrites`) fails on 5 of its 8
  cases without the fix.
- Hardened x86 code grows: the folded displacement is blinded where `inc`
  was (amd64 +2,168 XORs, 386 +2,138; `sha256-scalar` hardened amd64 +3.3%
  instructions). No constant leaks. Filed as a user decision in TODO.

**Planted faults** (the semantic verifier's, before the follow-up):

| Fault | Caught by |
|---|---|
| arm64 scaled offset not divided | TestDocumentedForms, size agreement, arm64 and compile tests |
| arm64 offset not divided, masked to 12 bits | arm64 and compile tests, corpus (168 mismatches) |
| loong64 indexed access ignores scale | TestDocumentedForms, QEMU compile tests |
| ppc64 r11 scratch may equal the stored value | nothing; now TestDocumentedForms (rejected rows) |
| ppc64 scale shift in place on the live index | QEMU ppc64le compile tests only |
| amd64 16-bit store written as 32-bit | TestDocumentedForms, amd64 and QEMU compile tests |
| riscv64 32-bit load sign-extends while facts say zero | QEMU riscv64 compile tests only |
| zero-extension fact claims half the width | nothing; now TestFoldedNarrowLoadCast |
| displacement dropped when the indexed form cannot hold it | selection verifier, corpus |
| 386 byte-store spill skips the reload | QEMU 386 compile tests (an unrelated SIMD test crashes) |
| folded load writes the wrong destination | compile tests, checker on wao, corpus |

The default scenariofuzz run caught none of the 11. The implementer's own four
faults (unscaled arm64 offset, 64-bit narrow store, signed index, amd64 load
without zero-extension) were each caught by the round's new tests.

**Performance** (CPU 5, `GOMAXPROCS=1`, ABBA, candidate/base medians):
`sha256-scalar` runs 3.2% faster (0.968, range 0.962-0.976) and compiles 6.8%
faster (0.932, 0.925-0.943); every other `workload.All()` row is within
0.983-1.024 for compile and 0.998-1.014 for runtime, inside the ~6%
placement band.

Found in review and older than this change (TODO "Narrow address folding:
follow-ups"): ppc64 CTR fusion ignores implicit R11 writes; a
`FuzzSecurityRawIR` input that amd64 accepts and then rejects. Files:
`.agents-workspace/tmp/narrow-fold-20261117/`.

## 2026-11-17 — Hardening: no key for unit address steps

The narrow folding round made hardened x86 code larger. Hardening
(`blindSelected`) unfolds a folded access and blinds its displacement and
scale. Before folding, a narrow access at `p+1` was selected as `inc` (or
`lea r, [p+1]`), which carries no immediate and so was never blinded. After
folding, the +1 became a displacement and was blinded as `mov k1 ; mov k2 ;
xor ; add`. A scale of 1 was also multiplied by a blinded constant.

**Fix** (the user: "+2150 XOR instruction looks absurd. Fix it."): in
hardening's `address()`, a register-width displacement of +1 becomes `inc`
on amd64 and 386, and one of -1 becomes `dec` on every target. Selection
already uses these for `OpAdd`/`OpSub` of 1. A scale of 1 is a plain add. No
immediate reaches the code in any of the three. Other displacements and
scales are blinded as before. Rejected: skipping narrow folds when hardened,
which would keep the old `inc` but give up the folding.

**Results** (hardened `workload.All()`, instructions, before folding ->
after folding -> fixed): amd64 381,380 -> 384,680 -> 381,207 (XOR 71,772 ->
72,892 -> 71,770); 386 984,130 -> 986,370 -> 983,010. On arm64, riscv64,
loong64 and ppc64le the XOR counts are unchanged at every step. Their totals
move by a few hundred instructions between two runs of the same tree,
because constant materialization length depends on the random key. Plain
listings cannot change: blinding runs only for `Func.Harden`.

**Tests:** `TestFoldedNarrowOffsets` and `TestFoldedNarrowIndexed` now run
hardened too, with displacements +-1 in the indexed one: 1,248 and 600 cases
pass natively and under QEMU (amd64, 386, riscv64, loong64, ppc64le POWER8
and POWER10). Planted faults:
- `inc` in place of `dec`: 8 failing subtests on arm64;
- `dec` in place of `inc`: 10 failing subtests on amd64 and on 386.

`TestBlindAddressNeedsNoKeyForUnitSteps` pins the rule on all six targets;
it reports 20 errors against the old `address()`.

## 2026-11-17 — Narrow call and system call results

Raw IR accepts an `OpCallC`, `OpCallGo` or `OpSyscall` whose integer result
has `Bits` 8, 16 or 32. Both tiers took the whole result register as the
value, so a widening cast, a narrow op or a return saw the bits above `Bits`
(27 of 54 cases wrong on arm64 and amd64), while `irinterp` truncates and
`docs/ir.md` §3 says narrow values are kept zero-extended.

**Decision** (the user): such a result is the low `Bits` bits, zero-extended,
in both tiers on all six targets; for system calls too. Rejected: rejecting
narrow widths in validation. The IR does not know the callee's type, and
riscv64 and loong64 sign-extend 32-bit C results, so the compiler cannot
rely on the ABI either.

**What changed:**
- The optimized tier writes the call to a register-width temporary and
  narrows it with `SelectedNarrow`.
- The baseline casts after the call, on its shared path and on the 386
  direct, managed bridge and `INT 0x80` paths.
- 64-bit, two-word and float results are unchanged, and a 386 64-bit
  system call result is still EAX sign-extended.

**Test layers:**
- The Builder never emits narrow integer results, so the scenario
  generators, listings and the corpus could not see the bug. Only raw-IR
  comparisons with `irinterp` did.
- The round's first test missed the 386 managed C bridge (planted fault c2,
  0 of 216 wrong); the follow-up's managed-context cases catch it (30 of 378).
- A fault that zero-extended the 386 64-bit system call result was missed by
  the round's tests and caught only by the existing `TestI386SyscallErrno`
  and the verifier's probe. That probe became `TestNarrowSyscallShapes`,
  which now catches it (5 of 48).

**Counts:**
- With the fix: 0 of 378 call cases, 0 of 24 system call cases and 0 of 48
  shapes wrong, natively and under QEMU on every target.
- Without the fix: 297 of 378 and 21 of 24 wrong on the 64-bit targets.

**Planted faults:**

| Fault | Wrong |
|---|---|
| optimized narrowing as a move (a2) | 162/378 |
| baseline cast limited to the old cases (b) | 135/378 |
| 386 direct cast dropped (c) | 60/378 |
| optimized narrowing to width+8 (d) | 162/378 |
| baseline cast always 32 bits (d2) | 90/378 |
| optimized system call narrowing dropped | 12/24 |
| baseline system call narrowing dropped | 9/24 |

Dropping the optimized narrowing entirely (a) fails lowering. Listings over
41,336 rows per target are unchanged. Open items are in TODO "Narrow call
results: follow-ups".

## 2026-11-17 — FP data registers in loads and stores

Machine loads and stores took general data registers only, so a float
loaded from memory went `ldr w ; fmov s,w` and a float stored went
`fmov w,s ; str w`: about 6 instructions per iteration of wao's memory loop
against Cranelift (TODO "Requests from wao: arm64 gap to Cranelift").

**Decision** (the user): `OpLoad32`, `OpLoad64`, `OpStore32`, `OpStore64`
and the four folded memory forms at `Bits` 32 and 64, with their `Selected*`
forms, accept an FP-class data register. Addresses, bases and indexes stay
general. A 64-bit access moves the binary64 bit pattern; a 32-bit load gives
the target's FP representation (ppc64le double, riscv64 NaN-boxed, loong64
unspecified upper word), and a 32-bit store stores the binary32 bits. Native
byte order only; 8- and 16-bit accesses stay general. A documented-behaviour
change with no new identifier. Rejected: new opcodes (`OpFloatLoad`/
`OpFloatStore` and their selected forms), since the existing operations
already express the effects.

**What changed:**
- Encoders on all six targets: arm64 `ldr/str s,d` (scaled, `ldur`,
  register index), x86 `movss/movsd`, riscv64 `flw/fld/fsw/fsd`, loong64
  `fld/fst` and their indexed forms, ppc64 `lfs/lfd/stfs/stfd` and the `x`
  forms, with FORMS.md rows for each range edge, scratch register and
  rejection.
- Optimized tier only (`compile/fp_residency.go`): a load goes to the FP
  bank when its FP uses outnumber its general uses, counted once per
  consuming instruction; a tie stays general. A store whose value is in an FP
  register stores from it. The baseline tier is unchanged.
- Float-home sets and FP call arguments now count as FP uses, which also
  triggers the existing sign-flip rewrite: wao corpus function 194's
  integer sign-flip XOR became `fneg` (`xorpd` on amd64).
- On riscv64 a misaligned 64-bit FP access is now `fld`/`fsd`, which real
  kernels may not emulate where they emulate `ld`/`sd`. `docs/ir.md` §4.5
  already leaves misaligned 64-bit access target-dependent.

**Bug class found by review:** `Report().ClobberedFPRegisters()` omitted FP
registers written only by the new FP loads, because `machine.FloatWrites`
had no load cases. The reviewer's probe found it (base 12/12 reported, the
candidate 0/12). Execution, the allocation checker and the corpus cannot
see it: the allocator's own written set, which C entry saves use, was
correct. Fixed with the load cases, their `cachesFloatWrites` entries and a
six-target regression with a register-pressure case.

**A test that stopped testing:** counting uses per instruction turned
`TestFPDataMemoryExactBits`'s `x = load ; FAdd x, x ; store x` into a tie, so
`x` loaded into a general register and the test, with its new signalling-NaN
payloads, ran the integer path only. It then missed the amd64 wide-store
fault (0/28 wrong, against 6/24 before). The second review's listing probe
found it (an FP load in 12/12 cases before, 0/12 after). Fixed with a second
FP consumer and an assertion that the optimized listing has an FP load; the
fault is caught again (7/28), and the old program fails the assertion. A
residency change can silently move a test's values to the other bank, so
such tests assert the bank.

**Counts (arm64, optimized):** f1053/f77/f891 6,940/52,419/1,020 ->
6,931/52,401/991 instructions; GPR<->FP moves 60/31/35 -> 52/14/6; each
f1053 loop path 4 shorter (94/86/91/83 -> 90/82/87/79). The 2 loop `fmov`s left are ties (an FP use against an
integer sign-flip XOR). Programs with no FP values are byte-identical.

**Semantics:** the review's differential test ran 3,164,400 executions on
all six targets (ppc64le on POWER8 and POWER10), 0 wrong, on both rounds of
the candidate; the tagged checker sweep had 0 findings in 51,748 rows per
target; the wao corpus against `irinterp` had 0 mismatches.

**Planted faults** (the review's; layers: its differential test, the
round's tests, the earlier edge tests, default `scenariofuzz`, the checker,
the wao corpus):

| Fault | Caught by | Missed by |
|---|---|---|
| F1 ppc64le binary32 home moved to an integer home as its raw double | differential 7684/244160, round, edge tests, scenariofuzz | checker, corpus |
| F2 riscv64 integer moved into an FP home without NaN-boxing | differential 1284/170520, round, edge tests | scenariofuzz, checker, corpus |
| F3 loong64 upper word assumed zero | round 3/56, edge tests | differential, scenariofuzz, checker, corpus |
| F4 386 FP64 access with a wide address through the integer pair path | differential, round, checker (14 findings), corpus | scenariofuzz |
| F5 amd64 32-bit FP store as `movsd` | differential, round | scenariofuzz, checker, corpus |
| F6 residency rule inverted | residency tests (60/96) | everything else (semantics preserved) |
| F7 ppc64 implicit write dropped | target encoding test | all execution layers |
| F8 ppc64le binary32 load as raw bits | differential, round | edge tests, scenariofuzz, checker, corpus |
| F9 riscv64 32-bit FP load as `fld` | differential, round | edge tests, scenariofuzz, checker, corpus |

The round's own faults: ppc64le `lfs` replaced by a bit move 32/160; riscv64
`flw` result taken as bits at an edge 6/56 (a simpler edge test missed it);
an arm64 64-bit store for a 32-bit access 20/160; a signed index and a
missing implicit write by targeted assertions. Default `scenariofuzz` and
the corpus compare results and traces, not memory, so they miss the
store-width and binary32 representation faults (TODO).

**Performance:** arm64 CPU 5, ABBA: work/base means 0.991-1.008 runtime and
0.976-1.043 compile, inside the ~6% placement band (short samples).

## 2026-11-17 — wao on FP data registers

wao's measurement of f20be28 against eaef26e (arm64, identical bench code,
three interleaved rounds, best of 5, CPUs 7-9 because CPU 5 was busy):

| ms | eaef26e | f20be28 |
|---|---|---|
| calls | 384.1 | 384.0 |
| memory | 257.5 | 248.6 |
| vector | 305.1 | 306.1 |
| sqlite | 1,907 | 1,906 |

Memory -3.5%; SQLite within noise; vector +1 ms in every round with no
function grown (probably placement, not examined). bench.wasm code
3,641,900 -> 3,639,680 bytes; GPR<->FP `fmov`s 889 -> 378. wazero's memory
figure is 239 ms and wasmtime's 168 ms (earlier runs). All wao suites pass,
including e2e, `TestLinkMatrix` and PGlite, and `lower` on amd64 under QEMU.

## 2026-11-17 — Narrow call result uses

Since 70e4746 an 8-, 16- or 32-bit integer call or system call result is
zero-extended right after the call. wao's `Bits 32` calls came out 0.1%
larger than its 64-bit call plus `OpCastUnsigned`, because a cast with no
use is dropped and the call's own extension was not.

**Rules** (optimized tier, `compile/select.go`): the extension is left out
when the result is dead or when every use reads only its low `Bits` bits.
These uses count as narrow:
- native-order stores no wider than the result;
- casts down;
- same-width add, sub and mul, which truncate their own result. Add or sub
  of zero is excluded, because selection can turn it into a full-register
  move;
- signed narrow compares, on all six targets (each target sign-extends or
  compares the low bits only);
- 32-bit unsigned and equality compares on arm64, amd64 and ppc64le, which
  have word compares. riscv64 and loong64 compare those, and 8/16-bit
  unsigned and equality compares everywhere, in full registers.

A compare whose only use is a select it fuses with keeps the extension: the
fused flag compare reads whole registers. Every other use is treated as wide,
including returns, exports, label and Var homes, call arguments and bitwise
ops. Hardened code follows the same rules. On arm64 a post-allocation step in
`compile/emitter_control.go` drops the mask before `cbz/cbnz W` when the
branch is the result's only use, it is in a register home, no edge takes it,
and hardening is off. The baseline tier is unchanged.

**Alternatives rejected:**
- Dropping the extension for every narrow-looking branch. Later wide
  readers, exports and fallback paths need a proof.
- Letting a fused compare drop the extension and lose its fusion. That made
  the compare-select shape 1, 2 and 3 instructions longer on arm64, amd64
  and ppc64le. A 32-bit fused flag compare was not tried.

**Counts** (arm64, `Bits 32` form; the castU form is unchanged):

| Function | Instructions |
|---|---|
| f83 | 45 -> 44 |
| f1055 | 74 -> 72 (call masks 3 -> 1) |
| f595 | 102 -> 101 |
| f767 | 201 -> 200 |

f595's and f767's `Bits 32` listings now equal the castU ones. wao's
"cause 2" (extra extensions before live 32-bit uses) was a script artifact:
its extra extensions were results with no IR use. Listings of the corpus,
which has no narrow call results, are unchanged; the review's generated
narrow-call rows only shrink.

**Semantics:**
- The review's differential test, with callees that leave dirty upper bits,
  ran 387,886 executions on the first candidate and 0 wrong. Its rerun on
  the final source with a compare-select generator was also 0 wrong
  (arm64 72,000 + 72,000 executions).
- Both ran natively and under QEMU on the other five targets, ppc64le on
  both POWER8 and POWER10.
- The round's tests: 0 wrong of 1,656 on every target.

**Planted faults:**

| Fault | Review's test | Round's tests | scenariofuzz, checker |
|---|---|---|---|
| wide use, extension dropped | | 318/1,224 | missed |
| label edge, extension dropped | | 78/1,224 | missed |
| dead check ignores a later use | | 282/1,224 | missed |
| F1 riscv64 unsigned 32-bit compare on raw result | 179/14,400 | caught | |
| F2 arm64 branch step ignores edge arguments | 108/28,800 | caught | |
| F3 a fact marks the call result zero-extended | 9,370/28,800 | caught | |
| F4 8/16-bit unsigned compare on raw result | 750/28,800 | caught | |
| F5 add/sub of zero allowed | 218/28,800 | caught | |
| F6 exports not treated as wide | 4,570/28,800 | missed, then 36/1,656 | |
| F7 `OpAnd` counted as narrow | 126/28,800 | missed, then 18/1,656 | |
| F9 fused compare reads unextended operands | 1,134/28,800 | 3/1,656 | |

Default `scenariofuzz` and the allocation checker missed every semantic
fault tried: the Builder never emits narrow call results, so only raw-IR
tests with dirty callees see them. The review found F6 and F7; the
follow-up added tests that catch them.

## 2026-11-17 — wao on narrow call result uses

wao's measurement of a5d0935 on bench.wasm (arm64, 1,128 functions), its
64-bit call plus `OpCastUnsigned` form against `Bits 32` calls:

| | castU | Bits 32 |
|---|---|---|
| code bytes | 3,639,680 | 3,634,124 |
| `ubfx #0,#32` | 8,468 | 7,572 |

On eaef26e the `Bits 32` form had been 1,469 extensions and 3.7 KB larger.
403 functions changed and none grew; the castU form is byte-identical to
f20be28. wao switched to `Bits 32`.

Timing (CPUs 7-9, three interleaved rounds, best of 5, host heavily loaded):

| ms | castU | Bits 32 |
|---|---|---|
| calls | 385.1 | 380.3 |
| memory | 249.0 | 256.3 |
| vector | 306.5 | 307.0 |
| sqlite | 1,946-2,008 | 1,948-1,961 |

SQLite varied by ±2% under the load, so it shows nothing. The memory +3% is
placement: f1053's particle loop is the same instructions, moved 0x38 bytes
earlier by 15 fewer extensions before it (loop head 0x4f58 -> 0x4f20, offset
within 64 bytes 24 -> 32). The calls -1.3% is not attributed.

## 2026-11-18 — Opt-in loop header alignment

Nothing aligned loop headers, so code placement swung benchmarks: wao saw an
unchanged arm64 loop run 3% slower after it moved 0x38 bytes (2026-11-17
"wao on narrow call result uses").

**Decision** (the user): one new field, `compile.TargetSpec.LoopAlignment`
(0, 16, 32 or 64; other values are `ErrInvalidFunction` wrapping
`abi.ErrInvalidSpec`). Zero, the default, changes nothing. Both tiers, all
six targets. A header is a label that a later branch or jump-table entry in
layout order targets. Alignment is relative to the body start. `Bind`,
`BindIn` and `BindAll` place bodies at least 64-byte aligned; hardened
entries stay 16-byte aligned. Rejected:
- a per-function field on `compile.Func`: this is a target layout policy;
- a new `machine.OpNop` with assembler methods: pads use the existing
  `OpLiteralData`, so listings show them as `.byte`;
- changing `CodeOptions` to align hardened entries.

**How it works:**
- Optimized tier (`compile/loop_alignment.go`, called from `lowerPass`):
  - after flag elision, each header gets a pad of its maximum size
    (alignment minus 4 on fixed-width targets, minus 1 on x86);
  - branches and arm64 literal forms are relaxed with the pads at that size;
  - the pads are then trimmed in place, front to back, and every final
    displacement is checked again.
- Baseline tier: `pkAlign` records before header labels in `finish`, the
  same trim after its grow-only relaxation, and each target's encoder emits
  the pads as nops.
- Pads go before the label, so hardened barriers stay after it.
- x86 uses the multi-byte `0F 1F` nops, which are valid on the P6
  baseline 386 assumes.
- Trimming only shortens distances between code. It does not shorten
  distances to the literal pool after the code: the pool starts on a
  16-byte boundary, so it can move up to 12 bytes less than a load before
  it. Two consequences:
  - The arm64 short-or-long literal choice keeps 12 bytes of slack while
    pads exist. No other target makes a form choice from a distance to the
    end of the code.
  - A function near a target's absolute reach limit can go over it with
    alignment on and fit with 0. That is accepted as an ordinary limit
    error: `trimLoopPadding` checks the final arm64 literal reach, so the
    error comes from `Lower` (`ErrBackendLimit`, also for
    `ContextExternal`), as it does for an over-limit program at alignment
    0. README says padding can push a function past a reach limit.
- Rejected for that case: dead nops after the code to make the trimmed
  total a multiple of 16. The remainder rounds the shift down, so a
  reference trimmed by 4 bytes still moves farther than the pool (Codex's
  counterexample; both arm64 witnesses fail with it).

**Counts:**
- Option off: listings identical to a5d0935 on six targets, both tiers,
  hardened rows included: 0 differences in 248,011 stable rows (two
  independent runs; five arm64 managed-Go rows already differ between two
  runs of a5d0935 and are excluded). A flipped row and a dropped row are
  detected on every target. Allocations and bytes per compile equal a5d0935
  on all 36 workload/tier pairs.
- Option on, listing corpus: 0 misaligned headers. Every pad decodes as
  nops. All other changes are branch forms and offsets the pads move, plus
  120 arm64 wao rows per alignment where a pad stops the branch-over-jump
  fold.
- Headers per target over the corpus rows: arm64 60,640, amd64 62,035,
  386 50,301, riscv64 52,079, loong64 51,881, ppc64le 59,333. Mean pad at
  64: 31.5, 33.7, 28.4, 32.9, 35.0 and 30.0 bytes.
- Semantics with the option on, natively and under QEMU (ppc64le power8 and
  power10), all with 0 wrong:
  - the review's execution tests: 19,708 calls;
  - default `scenariofuzz` forced on: 15,180 inputs in 21 cells;
  - the wao corpus against `irinterp`: 84,870 runs;
  - the tagged checker sweep: 931,464 rows, 0 findings.

**Faults** (F1-F4 planted by the first review, R1 and FAR found by it and
the implementer):

| Fault | Missed by | Caught by |
|---|---|---|
| F1 labels keep maximum-pad PCs | | layout, target and execution tests |
| F2 baseline pad after the hardened barrier | the round's tests | review inspection; the follow-up's hardened placement test |
| F3 baseline misses backward conditional branches | | target alignment tests |
| F4 x86 nop `66 90` -> `48 90` (`dec eax` on 386) | the round's tests, natively and under QEMU 386 (a hang, not a failure) | review decoder; the follow-up's exact-length nop test |
| R1 pool rounding after trimming breaks a short arm64 literal load | the round's tests, all corpus layers | review synthetic and public-IR tests (9 of 1,782 lowerings at ~1 MiB) |
| FAR the same at the 16 MiB long-form limit | | implementer's synthetic witness |
| FAR2 `Lower` calls a trim without the reach check | the follow-up's 13 tests | final review; fixed by putting the check inside the only trim function |

The round's x86 baseline branch-limit cases tested nothing (x86 baseline
branches are always rel32) and were removed.

**Performance** (arm64, `GOMAXPROCS=1`, ABBA; core 19 or 5 by host load):
- Runtime with alignment on (20 samples per side): nested-loops optimized
  1.25x at 64 and 1.08x at 32, because every pad is on its loop's entry
  path (about 1,200 nops per call at 64). deep-scope-loops optimized 0.75x,
  because each small loop gets its own 64-byte line.
- Placement: the 52% `loops` swing in the first measurement was an
  intermittent slow mode at alignment 0 (10 of 188 samples, none of 168
  aligned), not placement. Shifting the body 0-60 bytes: alignment 64 cuts
  baseline nested-loops' spread from 1.099x to 1.021x, at its slower speed.
  Other workloads' spreads are 1.5-3% either way.
- Compile time with alignment 64 vs 0, final code: chain/1 1.011, loops/0
  1.075, many-vars-loop/0 1.229 (5x bytes, mostly a regrown buffer). Sizing
  that buffer exactly helped many-vars-loop but cost loops and
  nested-loops, so it went to TODO. The first candidate was 18-40% slower and allocated up to
  6.6x the bytes, mostly from stream copies.
- Option off vs a5d0935: compile ratios 0.98-1.01 and runtime identical, but
  baseline chain/1 is +0.9% in two independent runs (identical
  allocations; TODO).

## 2026-11-18 — Float compares in And/Or predicates branch on their own flags

wao's memory loop (f1053, arm64) tests `x < 0 || x >= 255` twice per
iteration as `fcmp ; cset ; ldr ; fcmp ; cset ; cbnz ; cbz`: only a single
float compare that ends the block fused into its branch
(`terminalFloatBranch`). Now it is `fcmp ; b.mi ; ldr ; fcmp ; b.lt`. No API
change. Optimized tier, arm64 and amd64, not hardened, offline edges only.

**How it works** (`compile/float_branch.go`, used from `lowerPass`):
- `selectFloatPair`: a predicate with exactly two leaves, both float compares
  tested against immediate 0 with `BranchEqual`/`BranchNotEqual`, in the same
  order as their compares in the fragment, the second compare last. The
  fragment is cut at the first compare. The instructions between the two
  compares move to just before the second leaf's compare, so they run only
  on the path that reaches it. They may only be `OpConst`, `OpLiteralLoad`,
  `OpMove` or `OpFloatMove`, each feeding the second compare; a destination
  may not be a successor argument's home or a reserved Var home. Neither
  boolean may be an edge argument, and the first may not be read later.
- `trailingTreeFloatBranch`: otherwise, only the fragment's last compare
  moves to its leaf (any tree shape, mixed with integer leaves).
- arm64 discards the boolean through WZR. amd64 keeps `setcc` between
  `ucomis` and the branch, as the single-compare fusion does: `setcc` writes
  no flags, and removing it needs a new machine opcode (not done).
- `Not` flips to the complementary flag condition of the same compare, so
  unordered (NaN) results stay as before.

**Rejected:**
- Re-issuing the first compare at its leaf: later setup overwrites its
  operands (in f1053 the literal load reuses `s3`).
- Moving arbitrary instructions past the first branch: an effect or a value
  read on the skipped path could be lost. The whitelist above is what the
  pair needs.
- The first step alone (trailing compare only): f1053 6,932 -> 6,930.

**Counts:**
- f1053, arm64 `ContextExternal`: 6,932 -> 6,928 instructions, `cset`
  11 -> 7; both trees have no `cset` (two independent replays, identical).
- Listings: 0 differences in 248,011 stable rows, six targets, both tiers,
  hardened rows included (Codex and the review independently). The five
  arm64 managed-Go rows that vary between two base runs differ only in a
  heap address immediate. The listing and wao corpora contain no fused site,
  so f1053 and the round's tests are the only positive evidence.
- Semantics, 0 mismatches: Codex's 448 condition/width/shape subtests and a
  128-tree randomized differential (24,576 executions per target), native
  arm64 and QEMU amd64; the review's own about 250,000 generated programs
  (pressure up to 40 live values, Vars, edge parameters, later uses, about
  90M executions native, 13M under QEMU amd64), with and without the
  allocation checker; default `scenariofuzz`, 51,748 checker rows per target,
  the wao corpus.
- Gates: native, tagged, vet native and 386, QEMU on the five other targets
  (ppc64le power8 and power10).

**Faults:**

| Fault | Caught by |
|---|---|
| inverse relation under `Not` (wrong only for NaN) | differential, signaling NaN |
| setup emitted before the first compare | codegen test; review fuzz (490 mismatches); not the allocation checker |
| store or ordinary load allowed to move; reversed leaf order | `TestFloatPairMotionGuards` |
| moved destination that is an edge argument home (`args`) | `TestFloatPairMotionGuards` |
| the same check ignoring `otherArgs` | nothing in the round; `TestFloatPairMotionGuards/other edge`, added before landing |
| reserved Var home check removed | `TestFloatPairMotionGuards` only |
| first boolean's later-use check removed | nothing (redundant with the physical checks) |
| fused compare replaced by a nop after flag elision | differential, NaN |

- The review found the motion guards never fire on generated programs
  (over 330,000): the allocator places Var writes and constants before the
  first compare, so moved destinations are temporaries. The allocation
  checker's edge model starts from the snapshot of the uncut fragment and
  cannot see the moved instructions or the short-circuit paths.
- The review also found `trailingTreeFloatBranch` allocating on predicate
  trees deeper than its 32-entry stack (2 allocations at depth 64); fixed
  before landing with the same bail-out `selectFloatPair` has
  (`TestTrailingTreeFloatBranchDeepPredicateNoAllocation`, which fails
  without it).

**Performance** (arm64, CPU 5, `GOMAXPROCS=1`, ABBA): compile median ratios
0.96-1.02 over 36 workload/tier cells (Codex) and 0.99-1.02, reruns of the
outliers 0.98-1.00 (review); allocations identical in all cells. A
synthetic float-`||` loop runs 0.999x (one fused site in 60 bytes).

## 2026-11-19 — arm64: +0.0 by MOVI, compares with LSL #12 immediates

Two of wao's small arm64 selections (TODO "Requests from wao: arm64 gap to
Cranelift"): its memory loop loaded 0.0 from the literal pool, and compared
against 0x1000 multiples through a materialized constant.

**Decisions** (the user):
- +0.0 (all bits zero, binary32 or binary64; not -0.0) is `MOVI Vd.16B, #0`
  (the documented `OpVector` `OpVZero` form) in `literalValue`, optimized
  tier, not hardened. The one helper covers folded operands, float-class
  constants, rematerialization, edge moves and Var homes. The allocation
  checker models the untyped zero as constant 0, and the And/Or float
  fusion may move it like a literal load (arm64 only). A function whose
  literals all become register forms has no pool.
- `OpCompareImmediate` on arm64 also accepts an immediate with its low 12
  bits zero and a magnitude up to `4095<<12`: `CMP`/`CMN A, #(|Imm|>>12),
  LSL #12`. This changes four FORMS.md rows (approved 2026-11-19). Both
  tiers select it on arm64 only (`arm64ShiftedCompare`); hardened code is
  unchanged. The target-independent `Emitter.Branch` range stays
  -4095..4095.
- Dropped for now: nonzero constants that one `MOVZ`/`MOVN` builds, as
  `MOVZ/MOVN X17 ; FMOV` (X17 is outside both allocation pools; X16 can
  hold a call target). Its condition was runtime neutrality, and no quiet
  core was free to time it. The prototype is kept (TODO). `FMOV Sd, #imm8`
  was not used: it needs a new FORMS row.

**Counts:**
- Listings, 41,336 rows per target, both tiers, hardened rows included (the
  implementer and two reviews independently): five other targets
  identical; no hardened row changes. arm64:
  - +0.0: 238 stable rows, optimized only; 483 pool loads became `MOVI`
    (89 in 36 wao rows); pools shrink in 156 rows (7 disappear), none grow.
  - compares: 616 stable rows. 563 (308 baseline, 255 optimized) only swap
    `MOV ; CMP reg` for the shifted compare. 53 optimized generator rows
    also change allocation: a register-home predicate no longer needs a
    free register for the constant, so it stops falling back to the slot
    path that spills every home around the branch. Together they lose
    9,260 instructions, 3,631 spill stores and 5,729 reloads; all 14
    programs behind them execute identically to `irinterp`.
  - Five arm64 managed-Go rows vary between two base runs (a heap address).
- f1053 (arm64 `ContextExternal`): 6,927 -> 6,919 instructions; four 0.0
  loads are `MOVI`, eight compares are shifted; the pool keeps its rounded
  size (0.5 and 255.0 remain).
- Semantics, 0 mismatches:
  - implementer: 3,200 interpreter comparisons, call/loop and pool cases,
    480 compare boundary executions, scenariofuzz, 51,748 checker rows, the
    wao corpus; QEMU on five targets;
  - +0.0 review: 6,000 random zero-heavy programs, 13 configurations each,
    990,000 executions, also under the allocation checker (0 refusals) and
    the online allocator; 226,308 checker sweep rows;
  - compare review: 2,486 boundary programs in 16 configurations, 1,057,024
    native calls per allocator mode; generator seeds 0-110, 2.7M runs.

**Faults:**

| Fault | Caught by |
|---|---|
| -0.0 treated as zero (shared helper) | `TestARM64ScalarLiteralForms`, review differential |
| -0.0 treated as zero in the Var-home path only | review differential and the allocation checker; `TestARM64NegativeZeroVarHome`, added before landing |
| zero check with 32 bits for both widths | 4 tests, review differential |
| pool marker missing | `TestARM64ScalarLiteralForms` |
| moved `MOVI` setup not needed by the second compare | `TestFloatPairMotionGuards/unused zero`, added before landing |
| shifted form with nonzero low bits | `TestCompareImmediateShift/4097` |
| `CMP` instead of `CMN` for a negative immediate | encoder and execution tests |
| shifted range for another target | `TestARM64ShiftedCompareTargetAndRange` |
| compile guard mask 2047 instead of 4095 | review tests only (compile errors, not wrong code); the guard test now lists 6144, -6144, 0x800800 |
| size query 8 for the shifted form | `TestDocumentedForms`, `TestSizeAgreesWithEncoding` |
| online allocator's scratch decision left at -4095..4095 | nothing (online is off by default); listing in online mode, 248 rows |

**Performance** (arm64, CPU 19, `GOMAXPROCS=1`, ABBA, 16 samples per side,
samples with CPUs 15-18 over 15% busy retaken): compile median ratios
0.968-1.021 over 36 cells, geometric mean 0.9955; cells with identical code
spread as widely, and a focused rerun of the 1.021 cell gave 1.009 with its
identical-code controls at 1.003-1.015. Allocations never grow (fp
optimized 215 -> 213). Runtime: a 0x1000-bound compare loop 0.986
(optimized) and 0.983 (baseline), 3 instructions fewer each; a float clamp
loop with three 0.0 constants 0.999; `workload.All()` fp 0.997.

## 2026-11-19 — arm64: MOVZ/MOVN float constants measured, dropped

The float-constant round's dropped part (TODO "Nonzero float constants that
one `MOVZ`/`MOVN` builds"), timed on `b1d75fb` once the host was quiet:
`literalValue` turned a binary32/binary64 constant that one `MOVZ` or `MOVN`
builds into `MOVZ/MOVN X17 ; FMOV` instead of a pool load
(`.agents-workspace/tmp/float-movz-20261119/rejected.patch`).

**Runtime** (optimized arm64, `GOMAXPROCS=1`, ABBA, 16 samples per side,
samples with busy neighbours retaken), proposed/base:

| Kernel | CPU 5 (Codex) | CPU 19 (rerun) | Identical-code control |
|---|---|---|---|
| binary64 loop with 1.0/0.5/2.0 | 1.0262 (cycles 1.0247-1.0270) | 1.0275 (1.0266-1.0288) | 0.9986-1.0013 |
| binary32 clamp, 0.0 and 255.0, 16,384 elements | 0.9515 | 0.9497 | 0.9998-1.0050 |
| `workload.All()` fp | 0.9949 | - | 0.927-1.016 |

**Decision:** dropped, by the round's rule that no runtime case may be
slower. The two loops move in opposite directions by more than the noise.
The slower loop rematerializes all three loop-invariant constants every
iteration (10 -> 13 instructions, a GP-to-FP transfer each); the pool loads
it replaces were off the loop-carried chain. 1.0, 0.5 and 2.0 are all
`FMOV Dd, #imm8` constants (one FP instruction, no transfer), which would
need a new FORMS row; 255.0 is not. Compile time, listings, semantics and
the gates were not run.

## 2026-11-20 — arm64: float constants by FMOV #imm8

Follow-up to "arm64: MOVZ/MOVN float constants measured, dropped": the
constants that slowed down there (1.0, 0.5, 2.0) are all `FMOV #imm8`
constants, one FP instruction with no GP-to-FP transfer.

**Decisions** (the user):
- arm64 `OpConst` with an FP destination and Bits 32/64 is `FMOV Sd/Dd,
  #imm8` when the bit pattern is ±(16+m)/16 × 2^e (m 0..15, e -3..4), and is
  rejected otherwise (six FORMS.md rows replacing the "A must be a GP
  register" row, approved 2026-11-20). Rejecting instead of expanding keeps
  the form at 4 bytes; selection picks between `MOVI` (+0.0), `FMOV #imm`
  and the pool by value. The other five targets still reject it.
- `literalValue` selects it after the +0.0 case, optimized tier, not
  hardened (hardening blinds constants before `literalValue` anyway). -0.0,
  255.0 and other patterns stay pool loads.
- `machine.Visit` sends an FP-destination `OpConst` to the target's
  `Float(Instruction)` hook; `machine.FloatWrites` reports its destination,
  so `compile.Report`'s FP clobbers include it (the implementer found the
  gap: without it a constant's register was missing from
  `ClobberedFPRegisters`; nothing inside compile reads it across calls,
  since FP values are spilled around calls). The `FloatWrites` doc comment
  still says "expansion plans and loads"; rewording it needs approval
  (TODO).

**Counts:**
- Listings, 41,336 rows per target, both tiers, hardened rows: the five
  other targets and all hardened and baseline rows identical. 426 stable
  arm64 optimized rows change, all by equal-value pool load -> `FMOV #imm`
  (38,468 replacements, 26 in 12 wao rows); pools shrink in 415 rows (99
  disappear), never grow. f1053 stays 6,919 instructions: two of its four
  remaining pool loads become `FMOV`, 255.0 stays.
- Encoder: all 256 immediates at both widths encode and decode back; an
  exhaustive binary32 sweep accepts exactly 256 patterns; GNU `as` agrees on
  all 512 words.
- Semantics, 0 mismatches: implementer 13,824 native interpreter cases (with
  the allocation checker), 51,748 checker rows, 5,502 wao corpus runs,
  scenariofuzz 4,042 calls; review differential 35,000 programs, 5,691,000
  executions (constants in loops, across calls, under 24 extra live floats,
  in And/Or float predicates; plain, tagged, online allocator, Var promotion
  off and strict), every `FMOV #imm` destination checked against
  `ClobberedFPRegisters`. The tagged runs' "V<k> lost Var" refusals occur
  identically on base (the existing TODO item).

**Faults:**

| Fault | Caught by |
|---|---|
| `FloatWrites` drops the FP `OpConst` | `TestARM64FPImmediateWrites`, `TestARM64FMOVImmediateReportedClobber` |
| exponent range off by one (binary64) | `TestFMOVImmediatePatterns` |
| exponent range off by one (binary32, 32.0f accepted) | only by chance and the opt-in exhaustive sweep; rejection list per width added before landing |
| low-fraction mask one bit short (either width) | nothing in the encoder tests (review differential: 22,086 mismatches); per-bit rejection check added before landing |
| binary32 sign dropped | `TestFMOVImmediatePatterns`, `TestARM64FMOVImmediateDifferential` |
| Bits=32 encoded as D | `TestARM64ScalarLiteralForms` and 11 others |
| And/Or setup motion skips the `OpConst` guards | `TestFloatPairMotionGuards` (no input found that changes behaviour) |
| `report_fp` skips FP `OpConst` | `TestARM64FMOVImmediateReportedClobber` |
| selection enabled in hardened code / on amd64 | `TestARM64ScalarLiteralForms` / `TestFPImmediateSelectionTargetGuard` |
| checker models the FP `OpConst` as a fresh value | tagged `TestARM64FMOVImmediate*` |

**Performance** (arm64, `GOMAXPROCS=1`, ABBA, 16 samples per side, busy
neighbours retaken): runtime neutral, implementer on CPU 5 and review on
CPU 19: the binary64 and binary32 1.0/0.5/2.0 loops 1.0000/0.9998, clamp
0.9990, `workload.All()` fp 0.997, all inside identical-code controls (the
`MOVZ` attempt was 1.026 on the binary64 loop). Compile, 36 cells on CPU 19:
geometric mean 0.9905 (controls 0.9991); optimized fp 0.872 and calls 0.914
(fewer pool literals). Baseline calls is 1.0215 outside its control
(0.996-1.002), but a base build laid out at the candidate's addresses gives
+1.6-1.8% by itself and the candidate against it is 1.003; profiles put the
time in unchanged functions. Allocations: optimized fp 213 -> 179, calls
4,112 -> 4,094; the other cells' 1-2 differences are run-to-run (base varies
as much), equal with `GOGC=off`.

## 2026-11-20 — arm64: MOVZ/MOVN float constants retimed, dropped again

The one-wide-move form (`MOVZ/MOVN X17 ; FMOV`) retimed for the constants
`FMOV #imm8` cannot encode, on `1e4e8ab`
(`.agents-workspace/tmp/movz-retime-20261120/rejected.patch`). The
implementer's smoke probe found the 2026-11-19 prototype wrote X17 without
reporting it in `compile.Report`'s GP clobbers; the retimed patch fixes
that, but is dropped with it.

Runtime, proposed/base (optimized arm64, `GOMAXPROCS=1`, ABBA, 16 samples
per side, busy neighbours retaken):

| Kernel | CPU 5 (Codex) | CPU 19 (rerun) | Identical-code control |
|---|---|---|---|
| binary64 loop, in-loop 64.0/100.0/0.03125 | 1.0283 (1.0277-1.0293) | 1.0278 (1.0269-1.0298) | 0.9994-1.0006 |
| binary32 loop, in-loop 255.0/1000.0/100.0 | 1.0278 (1.0271-1.0288) | 1.0270 (1.0259-1.0279) | 0.9996-1.0011 |
| binary32 clamp, 255.0 | 1.0018 (0.9995-1.0040) | 1.0009 (0.9933-1.0077) | 0.9986-1.0018 |
| 1.0/0.5/2.0 loops (now `FMOV #imm`, identical code) | 0.9998, 1.0003 | - | within |

**Decision:** dropped. Rebuilding a constant in a loop as a GP move plus a
GP-to-FP `FMOV` instead of one pool load made both 10-instruction loops
with three in-loop constants about 2.8% slower, at either width; the clamp loop's 5% gain of 2026-11-19 did not recur
(that fixture also set a Var to 1.0, which is now `FMOV #imm`). The pool
load stays the form for these constants. What would help is not
rematerializing loop-invariant constants every iteration (TODO).

## 2026-11-24 — arm64: loop-invariant float constants in constant homes

The optimized tier rebuilt every FP constant at each use, so a loop paid for
its constants on every iteration whatever the form (TODO "Float constants
are rematerialized inside loops"). Design:
`.agents/docs/loop-constant-hoisting-design.md` (revision 2). Rounds:
`.agents-workspace/tmp/loop-const-20261120/` (revision 1, Codex),
`loop-homes-20261120/` (revision 2, Codex, rounds 3-5) and
`loop-homes-claude-20261124/` (final round and its review).

**Mechanism.** On arm64 (optimized, not hardened, Online allocation off), a
constant in an innermost loop whose every use is an FP operand gets a
constant home: an FP register OR-ed into `homeReserved` for the loop's
blocks, written on each edge into the loop and after each call in it, and
read in place by every use. There is no IR rewrite and no new label
parameter. Admission gate: some latch is reachable from the header through
no call or syscall block, so rebuilds land on cold paths such as wao's
yield block. Budget: pool - live homes - 4 (the most FP registers one
instruction pins), and for quality also - FP max-live - 2.

**Rejected:**
- Revision 1, moving the `OpConst` into a preheader and threading it as a
  label parameter: same loop code, but +44-75% compile time where it fired
  (it turned on threading, a second seal and a second home plan in
  functions that had none), and its short-trip leaves were slower.
- "No call block dominates a latch" as the gate (round 3): wao's yield
  block is a latch and dominates itself, so it admitted none of f1053's 28
  loops. The reachability gate admits 24.
- Reusing Var promotion's graph, and `facts.HasLoop()` as a screen (round 5):
  the reused graph skipped the FP screen, so every arm64 function with Vars
  and a loop paid the scans; reuse needed a topology check with a hidden
  second build (6.6% of the corpus); and the loop metadata `HasLoop` forces
  cost about 3% of compile on a loop that calls.

The analysis instead runs cheapest first and allocates nothing until a
call-free cycle exists: an inline opcode filter and FP-operand constant
scan, no jump table (table edges write no homes), a cycle test over
call-free blocks in stack bit sets (64 blocks, 256 labels; larger programs
go on), then a fresh promotion graph.

**Runtime** (CPU 19, `GOMAXPROCS=1`, ABBA, fresh process per sample,
identical-code controls): fp64loop -29.15%, nest1 -29.21%, clamp -5.02%;
pressureloop, hotcall and bothcall within; coldcall +0.89% and nest0
+73.09% (the outer loop rebuilds 3 constants on each zero-trip inner loop),
both accepted by the user in round 4. Short-trip leaves met the layout-
matched rule: their default-layout slowdown was the loop moving from offset
0x8 to 0x14 (a padded base alone cost +10-16%). wao f1053: loop 532 is the
only one with constants in a call-free iteration; its hot path goes from 74
to 68 instructions, with the rebuild after the yield call.

**Compile** (same binary, homes off vs on, so no layout): where homes
install +1.1% to +3.8% (coldcall highest); FP loops rejected by the call
gate about +0.4% (hotcall +0.49%), accepted by the user; FP-free loop
workloads within control after the screen fix below, nested-loops +0.27%
just outside. Baseline-tier differences against the base binary (calls
+2.18%) were layout: a layout-matched base reproduces them, and baseline
compile runs none of the changed code. Retained memory: none across
compiles, +100-130 B per held Unit with homes.

**Bug classes and which layer caught them:**
- Jump-table edges lost the allocation edge checker when the edge code was
  split into argument moves and home writes (`emitJumpTable` called the
  bare move emitter). No test failed; both review verifiers found it by
  reading. Fixed by one `checkedEdge` that wraps an edge's moves and home
  writes, used by `edgeMoves` and `emitJumpTable`; a fault that clobbers a
  label register on a switch edge now fails `TestSwitchJumpTableListings`
  in the tagged build on all six targets, as on base.
- A checker blind spot, pre-existing: `markWrites` recorded a write into a
  reserved home in `c.err`, but `advance()` returned nil, so edge checks
  dropped it. Found because a mutant of the checker's snapshot clearing
  survived; `advance()` now returns `c.err`.
- An edge's home write that clobbers a move source: 1,216 wrong results, 0
  checker findings while the moves and the writes had separate checkers;
  one checker per edge catches it.
- Hardened-listing comparison was flaky (3/300): blinding keys with a zero
  half drop a MOVK. The test now seeds `testing/cryptotest.SetGlobalRandom`.
- A loop headed at the entry block re-reads a reused `OpParam` register on
  base too: wrong code, found while writing `TestLoopConstantHomesEntryHeader`
  (TODO).

**Verification** of the final round (patch sha256 8b276544): 687,233
generated programs and 18.95M native runs against `irinterp`, 0 mismatches
and 0 checker findings; 110,720 concurrent compiles, 0 differences and 0
races; 917,448 more runs by the second verifier; API unchanged; amd64 and
riscv64 under QEMU pass. Listings: 1,547 arm64 optimized rows change, none
on other targets or the baseline tier. Fault mutants: 50 of 54 suite runs
catch theirs (default and tagged); the 4 escapes are a check removal (both
suites) and two checker-only faults in the default suite. New tests:
`loop_constant_homes_test.go` (installed homes, scope across targets and
tiers, early rejection, budget, loop to loop, cycle-test limits),
`loop_constant_homes_linux_arm64_test.go` (1000 generated programs against
`irinterp` with a callee that clobbers V0-V7 and V16-V31, entry header) and
`report_fp_external_test.go` (the direct FP clobber report against the
general one on every workload). `NYANJIT_INTERNAL_LOOP_HOMES=0` disables
the feature.

## 2026-11-24 — Block-entry records and a reservation ledger

A census of the recorded correctness bugs (about 45 since 2026-10-14) put
about 18 in two recurring classes: block-entry state that every edge writer
recreated on its own (scoped-Var edges, F14, the baseline entry-label crash,
binary32 edge transfers, the edge scratch clobber, the 11-24 constant-home
clobber and unchecked jump-table edges, the entry-block OpParam edge), and
register reservations that each chooser combined from the masks it knew
(386 scratch, F15, atomic expansions, selection and blinding over homes,
f818, R10). The user asked whether the bugs were architectural and approved
the design (`.agents/docs/block-entry-and-reservations-design.md`) as
recommended: stages 1-4 in one round, the Online path out of scope.

**Rejected:**
- SSA conversion at the IR or in front ends: both tiers would pay, the
  baseline tier relies on Vars, wao measured Vars 25-30% faster to compile
  than its own SSA (2026-11-10), and block parameters still become edge
  moves and reservations. The user also rejected any SSA transformation in
  the baseline tier, which has none.
- A whole-function allocator: the Online port was stopped at +5-14%.
- More tests only, and the structures in `regalloc` or `machine` (public).

**Implemented** (optimized tier, compile-private, byte-identical): a
reservation ledger (`register_claims.go`: `functionClaims`, `blockClaims`),
one entry record per block shared by aliased labels (`block_entry.go`,
replacing five per-label slices and their copies), and one begin/finish
path for every edge, which the checker follows. The checker now models a
branch's predicate, checks edges without arguments, checks every Var home
across every edge, checks the records, and reports an edge into the entry
block of a function with parameters (the open OpParam bug; validation rule
still awaiting approval).

**Verification:** listings (gen 0:300, six targets, both tiers, six
configurations) differ in 0 of 389,052 rows at every stage (5 rows vary
between base runs). Gates pass, including the poison build. The checker
sweep (310,488 compiles with the corpus) has the same outcomes as base and
no findings. Replanted fault classes, base against new, compile package,
default and tagged:

| Fault | Base | New |
|---|---|---|
| edge code clobbers a Var home | native crash, no finding | reported at lowering |
| predicate code clobbers a Var home | 2 listing tests, checker silent | checker findings in many tests |
| label home in a Var home | 1 test | about 40 tagged tests (record check) |
| edge temporary in a Var home | 4 tests | 6 tagged tests |
| homes before moves, no entry write, no other-side homes | caught | caught |
| call-cycle temporary in a home (f818), binary32 unconverted | not caught on arm64 | not caught on arm64 (QEMU only) |

**Compile time** (CPU 19, ABBA): the first candidate cost optimized calls
+2.1%, chain +1.0%, many-vars +0.85% and one 32-byte allocation per
function with labels. Causes: the label-to-block map escaped once the
Emitter held it (Go had kept the small `make` on the stack), and
`blockClaims.home` did not inline (cost 111). Fixed by a control buffer and
one combined mask (cost 19). After the fix every measured cell is within
control or faster; chain +0.35% just outside a negative-leaning control and
+0.38% within control in a replicate. Allocations equal base or one fewer.

**Cranelift** (core 5, jitbench, IR construction included): optimized
compile is 1.97x Cranelift speed on loop, 1.58x pressure, 2.30x collatz,
1.89x fp, and 0.63-0.75x on tiny and chain; run time equal or better. The
gap predates this round. Plan: `.agents/docs/optimized-compile-speed-plan.md`.

## 2026-11-25 — Per-block pipeline restructuring: S1-S3 kept, S4-S5 dropped

The user approved `.agents/docs/block-pipeline-restructuring-design.md` as
recommended (S1-S5 in one round, S6 after; D1 and D2 undecided). Workspace
`.agents-workspace/tmp/blockpipe-20261125/`, base 1e8ed7a; not landed.

**Kept** (compile-private, byte-identical): per-pass answers for the
register-list and empty entry-layout lookups (`passMemo` in `tableMemo`),
one template fragment emitter per pass, fragment bodies built in place in
the pass's fragment arena (one copy and one spill-slot scan fewer per
block), and each direct edge planned once with its register list converted
once per pass.

**Rejected or dropped:**
- Removing the frame-based defers of `allocateAndEmitMode` and
  `selectProgramBuffers` (about 1.4% on 32-block chains): the 100-op
  straight-line chain became 3.3% slower. Go compiled selection's closures
  worse without them (one hot closure +40% flat time, a helper no longer
  inlined). Escape analysis did not change; only code generation did.
- A branch in `allocateAndEmitMode` taking the register setup from a
  per-pass record: -5% on `loops`, but large straight-line programs +0.6%
  to +1.8% (vectors, scopes, many-vars, fp, sha256-simd outside control),
  again from code generation of the function. Moving the per-pass state
  into the lookups it calls kept the gain and removed the cost.
- A first version of that lookup cache never filled: the existing
  per-scratch memo answered first, so the pass cache was set only on its
  slow path. The ABBA measured "no cache" (loops +1.7%) until a profile
  showed the memo lookups still costing 0.38 s.
- Zeroing the template emitter on every scratch release cost tiny +0.8%
  (about 40 ns, pointer-bearing clear); it is now cleared only when a pass
  set it up.
- S4 (one walk after resolution) and S5 (fewer selection walks): profile
  ceilings below 1%.

**Verification:** listings (gen 0:300, six targets, both tiers, six
configurations) 0 of 389,052 rows differ on every tree; gates pass (root,
backend, tagged, poison, vets with 386); checker sweep 310,488 compiles,
outcomes identical to base. Compile package tests pass in all three
configurations on the final tree.

**Compile time** (CPU 19, fresh process, ABBA, 8 cycles): optimized loops
-4.2%, nested-loops -3.7%, deep-scope-loops -4.9%, many-vars-loop -2.9%,
outer-values -3.7%, small -1.8%, nest0 -2.5%, clamp -1.3%, fp64loop -0.9%;
the straight-line cells and the baseline tier within control; allocations
equal base. Against Cranelift (jitbench, core 5): loop 1.96x to 1.91x,
pressure 1.57x to 1.55x, collatz 2.29x to 2.20x, fp 1.88x to 1.84x. The
design expected 12-20% from S1-S5; profile shares did not convert into
saved time.

**Lesson:** in `allocateAndEmitMode` and `selectProgramBuffers`, edits that
look free change code generation by 1-3%; time every edit there on large
straight-line programs, and prefer changes in the functions they call.

## 2026-11-25 — S6 replaced by in-place threading; promotion rarely creates cross-block values

**Decision:** S6 (promotion emits the label parameters it creates, so
threading has nothing left to do) was not built. Promotion creates no
cross-block uses on any `workload.All()` program or jitbench kernel:
- on the kernels, the per-block policy keeps every loop-carried Var in its
  home, and the cross-block values come from the front end;
- where promotion fires (scopes, many-vars, deep-scopes), its output stays
  within blocks.

Only straight chains of non-loop blocks (the BenchmarkBlocks chain, where
the 18% preparation share was measured) take that path.

**Alternatives:**
- Full fusion was rejected: at most 5% on that one shape, with the risk
  that promotion's output decides homes.
- A pre-filter for "promotion will reject every Var" was rejected: the
  rejection comes from the liveness walk reaching a loop header, which has
  no exact cheap test.

**Kept (candidate, not landed): threading rewrites promotion's output in
place.** Threading's time was two thirds `makeslice` for the output copy.
Promotion's output is owned, and its instruction slice usually has spare
capacity, so `threadCrossBlockValues(p, owned)` moves instructions up from
the last block back, replaces exits, Vars and steps one by one, and skips
clones. The inserted instructions' types are read first, because an
unreachable block's zeros may name values defined later in the layout.

**Tests and bug class:** an in-place rewrite reading moved data. The first
test of the later-definition case passed with the fault planted, three
times:
- the Builder folded the Concat;
- it sank and rematerialised the Splat;
- `ProgramBuilder` dropped the unreachable block.

The fault shows only when an instruction moves onto the value's old slot
before the dead block reads its type, so the test needs a kept instruction
ahead of the value (a load feeding a `VLoad`).

**Verification:**
- **Listings:** 0 of 389,052 rows differ.
- **Gates:** all pass.
- **Checker sweep:** identical to base (310,488).
- **Allocations:** equal.

**Results against S1-S3:**
- optimized BenchmarkBlocks: n32 -1.4..-2.2%, n8 -0.8..-3.0%;
- single-block cells and the baseline tier within ±1.2%;
- jitbench kernels within ±0.7% on core 19.

**Benchmark note:** with gates running on cores 6-9, core 5 (same big
cluster) read base 4-8% slower and pressure +3.7%. Time on core 19 with
15-18 idle while other jobs use 6-9.

## 2026-11-25 — D2 without a new API; the write-barrier share is a one-P effect

**D2.** The threaded program of a validated source is no longer validated
again: compile needs only the program and its `Analysis`, and the existing
`ir.Analyze` computes the analysis without validating.

`threadedSource` uses `ir.Analyze` when the input is validated (the Builder's
sealed program, any sealed input). It still seals promotion's output,
because nothing has validated it: a promotion bug keeps its fallback to
unpromoted lowering. The checker build validates every threaded program, so
the checker sweep covers the corpus.

**Alternatives rejected:**
- An exported "seal trusted" entry: anyone could seal invalid IR that
  compilers then trust.
- Moving threading into `ir`: it would make threading public API.

**Trade-off:** in normal builds, a threading bug now shows up as wrong code
rather than as a validation error.

**Verification:**
- **Listings:** 0 of 389,052 rows differ.
- **Gates:** all pass.
- **Checker sweep:** identical to base (310,488).

**Results.** CPU 19, fresh process, ABBA, 8 cycles:
- optimized outer-values -3.5%, nest0 -3.9%;
- every other cell, including the baseline tier, within control;
- jitbench on core 5: loop -3.2%, pressure -3.1%, collatz -4.2%, fp -0.8%.

BenchmarkBlocks read +1-2% on cells the change cannot reach. A control
build with the branch compiled out moved -0.5..+1.8% on its own, so this is
noise; another project's builds were running on cores 15-19.

**Write barriers.** `bulkBarrierPreWrite` (11-12% of the 32-block profile)
works only while the GC marks.
- With `GOMAXPROCS=1` and a 1 MB live heap (4 MB goal), the GC runs every
  3.4 ms. Each mark phase takes 1.4 ms of wall time but 0.1 ms of CPU,
  because the background worker gets a fraction of the only P. So barriers
  are on for about a third of the time.
- With two Ps the mark phase takes 0.21 ms.

GC time against `GOGC=off`:

| | chain100 | loop | pressure | collatz | fp |
|---|---|---|---|---|---|
| one P | 10% | 14% | 15% | 18% | 17% |
| two Ps | 6% | 5% | 9% | 5% | 5% |

`GOGC=off` itself costs something (fresh memory; tiny reads -8%).

So the lever is bytes per compile, which lowers GC frequency at any P
count, not pointer-free instruction copies, which would help mostly the
one-P benchmark and would change public `machine` types. A probe that
reused one buffer for threading's output instructions (single goroutine,
timing only) cut bytes by 14-29% and time by 1.2-2.7% at one P. The
Cranelift comparison runs nyanjit at one P, so it charges the full GC cost.

## 2026-11-25 — Pooling threading's output: faster where it applies, not landed

**Change** (scratch tree `.agents-workspace/tmp/wb-20261125/work`):
- Threading writes its output instructions into a pooled buffer
  (`threadedStorage`).
- `Lower` releases each input it lowered, on success, on error and on the
  promotion retry.
- A `Unit` keeps only `origin`, `promoted`, `arity` and `paramBits`. Its
  two `source.ParameterTypes` reads moved to `origin`, which every rewrite
  shares.
- The scratch-poison build overwrites released instructions.

**Bug the gates caught:** the poison constant `-1 << 40` overflows `int`
on 386. The default 64-bit builds and every 64-bit gate passed; only
`GOARCH=386 go vet` caught it, because the dead poison branch still
type-checks. Fixed with `-1 << 30`.

**Verification:**
- **Listings:** 0 of 389,052 rows differ. The run renders each listing
  after later compiles may reuse the buffer.
- **Gates:** all pass after the fix.
- **Checker sweep:** identical (310,488).
- **Poison suite:** passes.

**Results:**
- **Where it applies** (programs with cross-block values):
  - jitbench loop -2.1%, pressure -1.8%, collatz -1.3%, fp -1.8% (core 5),
    with bytes per compile down 14-29%;
  - CPU 19: outer-values -1.5% (bytes -26%).
- **Elsewhere** (CPU 19, fresh process, ABBA, 8 cycles):
  - Optimized cells that never thread and allocate the same bytes were
    slower in 8 of 8 quartets: loops +2.4%, deep-scope-loops +3.0%, chain
    +1.4%, fp +1.4%, pressure +1.3%, clamp +1.5%, fp64loop +1.2%,
    nested-loops +1.1%, scopes +0.9%.
  - Baseline tier within control.

**Looking for the cause** (core 19, ABBA, fbench):
- **Controls:**
  - `release` emptied: just as slow (+0.8..+1.9%).
  - Base padded late in the package: ±0.4%.
  - Base padded early so `lowerPass` sits at post's address: ±0.9%.
  - The same change with the pool code in a late file (another layout):
    still +0.2..+2.3%.
- **Profiles** (20 s each): every phase keeps its share of the time, and the
  new code does not appear.

The slowdown is therefore uniform, not added work. It looks
micro-architectural, but that is unproven: `perf` is locked on the host
(`perf_event_paranoid` 4), so instruction counts are unavailable. Not
landed, because large programs must not slow down.

## 2026-11-25 — Pooled threading output: equal instructions, lost cycles (perf counts)

`perf` became available (`perf_event_paranoid` 2). Counts are taken on core
19's PMU (`armv8_pmuv3_1`), per compile, on the "loops" workload, which
never threads.

**Same work.** Setup removed by differencing a 3 s and a 1 s run:
- loops: instructions -0.4% (post) and 0.0% (post2, the same change with
  the pool code in a late file);
- cycles +0.7% and +1.2%.

`-gcflags=-m` shows identical inlining outside the changed files; only
`init` closures are renumbered.

**Where the cycles go** (base -> post, per compile):

| event | change |
|---|---|
| instructions | +0.7% |
| cycles | +1.8% |
| front-end stalls | +3.8% |
| back-end stalls | +2.1% |
| branch mispredicts | +0.8% |
| L1 i-cache refills | -0.9% |
| L1 i-TLB refills | 2.1k -> 50.7k |

The host uses 4 KB pages, and program text gets no huge pages. The refills
land in `selectProgramBuffers`, `allocateAndEmitMode`, `bodyMode` and
`lowerPass`.

**The i-TLB is only part of it:**

| build | i-TLB refills | cycles |
|---|---|---|
| base | 2.1k | 0 |
| pad24 | 1.5k | -0.1% |
| pad200 | 16.8k | -0.4% |
| early17 | 0.8k | -0.6% |
| release-off control | 17.1k | +1.2% |
| post | 51.9k | +1.1% |
| post2 | 39.9k | +3.3% |

At a few cycles a refill, the i-TLB explains about 0.6% at most. The rest
is other front-end effects of code placement.

**Conclusion:** the slowdown is micro-architectural layout sensitivity of
this binary on this host, not work the change adds. The same mechanism
plausibly produced some of the earlier "small edits in the giant functions
cost 1-3%" results (JOURNAL 2026-11-25, S1-S3), which were attributed to
code generation without instruction counts.

**Method:** when a change slows code it does not execute, compare
`inst_retired` before concluding. Equal instructions with more cycles is
layout.


## 2026-11-25 — Pooled threading output landed

The user chose to land the pooled threading output after the instruction
counts above. Accepted with it: the +1-3% on large programs that never
thread, which retire the same instructions and lose the cycles to code
placement. Rejected: dropping it to keep those cells at their old time,
since the next unrelated edit can move that placement either way.

What landed (22c184c) is the verified `wb-20261125/work` change, unchanged: listings
0 of 389,052 differ, the gates and the poison build pass (with the 386
poison constant fix), and the checker sweep is identical.

## 2026-11-25 — D1: the selection verifier costs 6-18% of straight-line compiles

The user's rule for D1: keep the verifier always on if it does not harm
performance. It does. Measured against the same tree with the call
removed (`d1-20261125/`):
- **Instructions** (perf, per compile): chain -17.0%, pressure -13.9%,
  fp -11.0%, tiny -7.7%, the 32-block chains -6.3%; programs with Vars,
  calls or vectors, which the verifier skips, within ±1%.
- **Time** (CPU 19 ABBA, 8/8 quartets): pressure -17.6%, chain -16.2%, fp
  -12.1%, tiny -5.8%; loop kernels within ±0.8% at equal instructions
  (layout); baseline tier unchanged. BenchmarkBlocks optimized k0-k8:
  -3.5..-8.0% (core 5).

The design's profile shares (3.3% at k = 2, nearly 0 on the jitbench
kernels) understated it: the jitbench kernels are loops with Vars, which
the verifier skips.

**Landed (f3ae626, user: "Land it with the docs"):** `selectionVerifyEnabled` follows the checker build
(`nyanjit_alloc_check`), and an `init` in a `_test.go` file turns it on for
package compile's tests (both test packages). Gates pass in normal,
checker and poison builds; vet on amd64 and 386.

**Coverage check:** a planted selection fault (a scaled add selected as a
subtract) fails 4 compile tests, all through the verifier. With the test
hook removed as well, nothing in `./compile` catches it; only the test
that asserts the verifier ran fails. Without the verifier, faults of this
class reach production unless a test or checker build runs them; other
packages' tests (scenariofuzz, varfuzz, irconform) get it only under the
checker tag.

## 2026-11-25 — Entry-block edges with parameters: a validation rule

The user chose option A for the entry-block `OpParam` miscompile (TODO
"Loop constant homes: follow-ups", diagnosed 2026-11-24): `ir.Validate`
rejects an edge into the entry block when `Arity > 0`. Landed ff25334.

**Rejected:** option C, the Builder moving its parameters into a new entry
block when the entry label is a jump target, which would keep that
pattern compiling. Not built; the rule alone turns wrong code into an
error, and no consumer (wao included) jumps to its entry block.

**Deleted as unreachable:** the baseline tier's `baselineUnsupported`
check and the checker build's entry-edge finding with its test.

**Tests:** an `ir` ValidationError case (the false edge of a two-way
branch retargeted to the entry label; `Lower` must also reject it) and
`TestEntryHeaderWithParamRejected` in builder (`Bind(head)`, `Param`,
jump back). Both fail with the rule disabled. Gates pass in normal,
checker and poison builds; vet on amd64 and 386.

## 2026-11-25 — No-op Var promotion: fixed costs cut

On the jitbench loop kernels every Var is loop-carried, so the per-block
policy keeps all of them in homes, yet promotion cost 3.5-3.7% of the
compile (against `NYANJIT_INTERNAL_VAR_PROMOTION=0`; perf: +2.2% and +3.2%
instructions on loop and pressure). Landed ce72d99 (user: "Land it with the
docs").

**Rejected:** a cheap pre-check that skips promotion when no Var can be
promoted. Rejection needs liveness into loop headers, which needs the
block graph and the walk the pass already does.

**What changed** (decisions unchanged):
- the pooled promoter is reset field by field; assigning the whole struct
  copied every list header with a write barrier while GC marked (17% of
  promotion in the microbenchmark);
- control steps are scanned by pointer;
- when every Var keeps its home, `build` returns before phi cleanup and
  `checkOrder`;
- FP state is looked up after the liveness walk, only for parts nothing
  else rejected: the floating analysis is no longer built for these
  programs (fp: 188 -> 170 allocations);
- the promoter collects its own Var access lists in pooled scratch instead
  of the analysis' `VarUses`, which allocates and which nothing else on the
  optimized tier reads for these programs (scoped programs' slot layout
  still builds it);
- the CallGo scan joins that pass.

**Results:**
- promotion alone (microbenchmark, core 5): loop 492 -> 356 ns, pressure
  1666 -> 1402, collatz 768 -> 593, fp 672 -> 500;
- kernels (core 5): fp -2.1%, loop -1.2%, pressure -1.0%, collatz -0.5%,
  tiny +0.1%; gap to promotion off 0.8-2.3%;
- CPU 19 ABBA: small loop kernels -0.4..-1.4% (fp64loop, clamp,
  nestedloop, nest0, pressureloop at 8/8), large workloads within control;
  baseline tiny +0.48% at equal instructions (+0.14%, it never runs
  promotion): layout.

**Verification:** listings on six targets show no code difference. Five
arm64 `gm/Go/Plat` rows of scenario 7 differ between two runs of the
same binary: they load a per-process address into X0 with movz/movk,
which the harness's address mask does not cover. A new check in
`checkPromotion` compares the promoter's lists with `VarUses`; dropping
Sets from them fails 8 promotion tests. Gates pass in normal, checker,
poison and race builds; vet on amd64 and 386.

## 2026-11-25 — Target set: optimized tier at Cranelift `speed` compile time

The user set the target ratio to 1.0 ("It's nyanjit that is too slow"). The
optimized tier is 1.4-2.1 times Cranelift `speed` on the loop kernels.

Measured on HEAD (core 5, one process per kernel, compile including IR
construction; Cranelift from the README's last full run):

| kernel | baseline | optimized | Cranelift speed | baseline run | optimized run |
|---|---|---|---|---|---|
| loop | 3.9 µs | 28.6 µs | 15.8 µs | 2.57 ms | 2.57 ms |
| pressure | 11.0 µs | 91.7 µs | 63.5 µs | 1.29 ms | 1.29 ms |
| collatz | 6.4 µs | 50.4 µs | 24.1 µs | 10.09 ms | 8.99 ms |
| fp | 9.1 µs | 59.2 µs | 34.3 µs | 1.75 ms | 1.38 ms |

The optimized tier compiles 6.7-8.4 times slower than the baseline tier.
Its code is no faster on loop and pressure, and 11% (collatz) and 21% (fp)
faster on the others. The baseline tier compiles 2.6-5.8 times faster than
Cranelift `speed`.

The loop kernel's optimized profile is flat: the per-block pass 52%
(allocation 16%, selection 7%, compaction, flag elision, relaxation, edge
plans), preparation about 15%, validation 6%, Var homes 6%, malloc and GC
about 17% across them. This round's levers gave 1-5% each; a factor of 2
needs a different structure, not more of them.

## 2026-11-25 — Where the optimized tier's run-time advantage comes from

First step of direction A (user: "Start A with that first step"): rebuild the
optimized tier on the baseline engine, keeping only optimizations that pay
for themselves. Listings and run times on arm64, HEAD
(`.agents-workspace/tmp/par-20261125/`).

**jitbench kernels:**
- loop and pressure: identical code apart from register names; equal run time.
- collatz (optimized 11% faster): two local peepholes, `and` + `cmp #0` as
  `ands`, and `mul` by 3 as `add x, y, y, lsl #1` (no `movz #3`).
- fp (optimized 21% faster): loop-invariant FP constants in registers
  (constant homes). With `NYANJIT_INTERNAL_LOOP_HOMES=0` the optimized run
  is 1.67 ms (1.376 with homes, baseline 1.75); the rest is a dead `cset`
  and small encodings. Homes cost about 0.4 µs of optimized compile.

**fbench run kernels** (optimized vs baseline, per call): clamp 9.6 vs 38.0
µs, fp64loop/fp32loop/fp64wide 30.6 vs 56.8, nest1 30.7 vs 56.9,
pressureloop 215 vs 232, nestedloop 30.8 vs 29.7, nest0 9.6 vs 4.3; calls,
short1 and wshort1 equal.

**Baseline weaknesses seen:**
1. FP-valued Vars live in GP homes: each iteration moves the loop-carried
   value with `fmov D0, X14` ... `fmov X14, D0` (fp64loop, nest1, clamp).
2. FP literals reloaded from the pool on every use in a loop.
3. FP compares materialized (`fcmp; cset; cmp #0; b.ne`) instead of
   branching on the flags, with a dead `cset`.
4. Integer peepholes missing (`ands` fusion, small-constant multiply).

**Cost on the optimized side:** nest0, whose inner loop runs 0 trips, is
2.2 times slower optimized, because constant homes are written on every
outer iteration.

Open: pressureloop's 7%, and the real consumer (wao) across tiers. The
design work was handed to a subagent (Fable) at the user's request.

## 2026-11-25 — Optimized tier on the baseline engine: design approved

The design written by the Fable subagent
(`.agents/docs/optimized-on-baseline-design.md`) was approved as
recommended: D1 one engine with two levels, both tier identifiers kept; D2
native SIMD ported later as its own design, SSA pipeline kept until then;
D3 `Unit.RegisterScopes` implemented from the sealed origin; D4 delete the
SSA pipeline after a wao gate; D5 stage 1 on arm64, amd64 and loong64
first; D6 working budget 0.5x Cranelift `speed`, 1.0x hard gate; D7 stage 1
and 1b in `TierBaseline` too. Rejected alternatives are in the design's
section 7. Stages 0 and 1 started.

Verified before forwarding: `pinVars` votes a pinned part's bank from
`OpSet` sources only (`compile/baseline_alloc.go`), and the prototype's raw
run times (`fable-design-20261125/out/votes-run.txt`) match its table.

## 2026-11-25 — Correction: the "poison build" runs of four rounds used a wrong tag

The scratch-poison build's tag is `nyanjit_scratch_poison`
(`compile/scratch_poison.go`). The gate scripts written this session for
D1 (`d1-20261125`), the entry-edge rule (`entryrule-20261125`), the no-op
promotion round (`np-20261125`) and the land check of the pooled threading
output used `-tags nyanjit_poison`, which matches no file: those runs were
ordinary builds. The entries above that say "the poison build passes" for
f3ae626, ff25334 and ce72d99 rest on them.

Rerun with the right tag on HEAD (e12a4f6, which contains all of them) plus
the stage 1 change of the optimized-on-baseline design: `go test
-tags nyanjit_scratch_poison ./...` passes. The earlier gate scripts of
ledger-20261124, ctspeed-20261124 and blockpipe-20261125 use the right tag.
How it went unnoticed: a build tag that matches nothing is not an error, and
the run passes exactly like the normal one.

## 2026-11-25 — Stage 0: wao bench.wasm at both tiers

Measured by a subagent on copies (wao tree untouched; WAO_TIER patch in the
copy), NyanJIT e12a4f6, arm64 core 5, GOMAXPROCS=1, ABBA 3 rounds, best of
5 (`.agents-workspace/tmp/wao-tiers-20261125/report.md`):

| | optimized | baseline | baseline/optimized |
|---|---:|---:|---:|
| calls ms | 379.2 | 481.5 | 1.27 |
| memory ms | 211.0 | 303.4 | 1.44 |
| vector ms | 305.0 | 304.6 | 1.00 |
| sqlite ms | 1891.8 | 2378.5 | 1.26 |
| lower.Compile s | 3.007 | 0.879 | 0.29 |
| text bytes | 3,649,116 | 5,129,412 | 1.41 |

All 1,128 functions lower at the baseline tier (no LimitError, no fallback).
f77, SQLite's large function, is 2.19 times the code and 7.3 times the
stack stores at the baseline tier (39,217 against 5,355).

What this changes: the jitbench kernels had shown the baseline's code close
to the optimized tier's; on a real consumer it is 26-44% slower, and the
gap is register pressure in large functions (spills), calls, and memory
addressing, not only the FP weaknesses. The design's stages 1-4 do not
address spill volume; the wao gate (D4) needs an allocation-quality stage.
wao's vector bench does not use NyanJIT vectors (wao lowers v128 itself), so
it cannot gate D2.

## 2026-11-25 — Stage 1 and 1b: Var banks by use, FP loads and stores (baseline engine)

Built in `.agents-workspace/tmp/oob-20261125/work` (`clean/` = HEAD + the
change), not landed.

**Stage 1** (`pinVars`, arm64, amd64 and loong64 per D5; riscv64, ppc64le
and 386 keep the old rule): each Get votes for the bank its consumer reads,
and a constant initial value votes neither way. Without FP operations
(`fpArith`) the old rule runs, since nothing could vote FP.
**Stage 1b** (arm64, `baselineModel.fpMemory`): a 32- or 64-bit native-order
load whose first use reads the FP bank, or sets a part pinned to an FP
register, loads into an FP register; a value held in an FP register is
stored from there. A load feeding a Set and a Get feeding a store vote
neither way.

**Run time at the baseline tier** (fbench, CPU 19, ABBA 3 rounds; core 5
was taken by the wao measurement): fp64loop 56.8 -> 29.6 µs (-48%), nest1
-48%, coldcall and hotcall -48%, clamp 38.0 -> 9.9 µs (-74%; optimized tier
9.6), pressureloop -12.6%, short1 and wshort1 -7%, nestedloop 0. nest0
+4.6% on CPU 19 at equal instructions and cycles (perf, core 12): layout.
jitbench kernels (core 5, quiet cluster): run times unchanged (their Vars
are integers).

**Compile:** FP programs -2.3..-3.8% instructions (fewer moves); integer
programs within ±0.3% after gating on `fpArith` (a first version cost the
`scopes` compile +5.4% instructions in the vote loop); jitbench fp +1.1%.

**Listings** (scenario corpus, six targets, both tiers): 386, riscv64 and
ppc64le identical; optimized tier identical (three arm64 gm/Go/Plat rows
vary with process history, identical when run alone); baseline tier
changed 44 arm64, 5 amd64 and 23 loong64 rows, all wao SQLite corpus
functions. Witness `wao/sql/38` on arm64: the FP Var moves to D8
(callee-saved), stored directly, 68 fewer instructions, smaller frame.

**Tests:** `TestBaselineFPVarBanks` (no FP-to-general move in the loop on
arm64, amd64, loong64, with a constant and a loaded addend) and
`TestBaselineFPLoads` fail on HEAD (7 failures) and pass with the change.
Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64 all pass.

## 2026-11-25 — Allocation-quality stage: where wao's baseline gap is, and Var-part liveness

**Correction to "Stage 0".** The claim that spills in large functions
dominate wao's baseline gap came from static counts, and the static counts
were dominated by cold code. In f77, 28,763 of its 31,952 stack stores before
unconditional jumps sit in stubs that jump to the trap blocks (bounds and
stack checks that call the trap handler and return). They cost code size,
not loop time.

**Method.** `perf record -e cycles:u` on bench-<tier>.bin (one workload per
run, core 5), with samples attributed to wao functions through
`Desc.FuncOffsets` (a copy-only `WAO_OFFSETS` patch to the wao copy;
`wao_<id>_text` symbol + offset). calls is f24 alone (99.9%), memory is
f1053 alone, sqlite is f412 24%, f77 23%, f340 9%, then f1034, f864, f131.
Instructions were grouped by kind and weighted by samples per basic block.

**Where the baseline loses** (samples, baseline minus optimized, sqlite
run): missing address folds (`add x, base, #imm` then `ldr [x]`) f412
+1340, f77 +1131, f1034 +411, f131 +316, f864 +294, f340 +247; stack
traffic f77 +1736, f340 +764, elsewhere small. In memory's f1053 loop:
address folds, FP literals reloaded per use, `fcmp; cset; cmp; b`, and
`mov #20; mul` against `madd`. In calls' f24: address folds, `mov x17,
#-1314; cmp` against `cmn #0x522`, and the context moving between x0 and
x21 around each call. So stages 2-4 cover most of the hot-path gap; the
allocation share is f77 and f340.

**Rejected: pinning function-wide cross-block values.** f77 has 61 Var
parts and 4,991 cross-block values; the context parameter, the memory base
and the memory size are live into about 6,700 of its 6,716 blocks and are
reloaded from their homes (3,471 and 2,115 static loads of two slots).
Ranking such values with Var parts by blocks that read them and pinning
the winners to the same registers cut f77's other stack loads 8,192 ->
5,385, but sqlite ran 2,413 -> 2,490 ms (+3.3%, ABBA, 8 runs): pinned
values displace Vars, and in f340 the entry states already kept the base
and size in registers, so pinning only cost two Vars their registers. A
first version also showed `growUint32` dropping the Var weights when it
reallocated (caught by TestLoopConstantHomesScope). Diff kept in
`.agents-workspace/tmp/alq-20261125/a1-*.diff`.

**Landed candidate: Var-part liveness.** An edge stored every dirty
unpinned part the target did not keep in a register, and an entry state
kept every cached part, whether or not any path from the target reads it.
A backward liveness of Var parts per block now lets edges skip dead parts,
entry states leave them out, and a block keep a part's end content only
when a successor reads it. pinVars marks, in its existing pass over
records, the blocks that set each part and those that read it before
setting it; from each of the latter a walk marks predecessors until one
sets the part. Pinned parts, single-block functions and functions with Go
calls are left out.

- Compile cost: a dense fixed point over all parts cost `loops` (802
  scoped Var parts, 3,201 blocks) +17% instructions; the sparse walk
  +6.6%; folding the scan into pinVars and skipping pinned parts (its two
  function-wide Vars) +0.7%; moving the marking out of pinVars' loop (the
  extra locals cost single-block `scopes` +0.8%) gives tiny +0.1%, loops
  +1.1%, scopes +0.3%, many-vars +0.2%, chain, fp and pressure within
  ±0.1% (perf instruction counts, core 19).
- wao (arm64, bench.wasm): text 5,124,292 -> 4,036,996 bytes (-21%); f77
  114,530 -> 75,342 instructions, its edge stores 31,952 -> 1,050. Run time
  (core 5, ABBA, 8 runs): sqlite 2,413 -> 2,341 ms (-3.0%), memory 291.0 ->
  281.7 (-3.2%), vector 305.3 -> 300.6 (-1.5%), calls 481.8 -> 482.4
  (unchanged). Against the optimized tier: sqlite 1.24, memory 1.33, calls
  1.27.
- Listings (scenario corpus, six targets, both tiers): optimized tier
  identical (the three arm64 gm/Go/Plat rows that vary with process
  history, identical when run alone); baseline rows changed: arm64 2,240,
  amd64 2,484, 386 1,618, riscv64 2,170, ppc64le 1,988, loong64 2,167, all
  shorter in eleven sampled rows, by dead Var-home stores and their edge
  stubs. jitbench kernels' baseline listings unchanged.
- Test: `TestBaselineDeadPartsOnEdges` (a trap block whose state an edge
  before a call fixes) fails at HEAD for 12 and 20 Vars and passes.
- Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
  shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le
  (power10, plus the compile suite on power8) and loong64 all pass.

## 2026-11-26 — Stage 4 first part: address folds at the baseline tier (arm64)

An `OpAdd` (64-bit) whose only use is the address of the next record, a
native-order load or store of the same block, is no longer lowered where it
stands: the access encodes `[base, #disp]` for a constant second operand
(LDR/STR unsigned scaled, or LDUR/STUR within -256..255) or `[base, index]`
for a register one, as one `pkMemory` record. The forms are the existing
public encoders (`LoadOffset`, `StoreOffset`, `LoadAddress`,
`StoreAddress`, and `NarrowMemory` with `OpLoadOffset`/`OpLoadAddress` for 8,
16 and 32 bits, FP data included); no API change. Arm64 only so far
(`baselineAddressFolder`, implemented by arm64BaselineArch); Harden skips it.
The frame checker maps `pkMemory` as it maps loads and stores.

**Compile cost.** The first version cost chain +2.2% and pressure +1.8%
instructions with unchanged listings: an interface assertion per `OpAdd`,
then checks that pass on every add of an add chain (the next record reads
it first), then a `memory` flag that grew `opShape` from 8 to 9 bytes and
slowed every shape lookup (+0.9% on fp). The front end now marks an add
`rfAddress` when the next record is a load or store at it, so lowering tests
one flag bit: tiny +0.27%, chain +0.2%, pressure +0.15%, fp +0.05..0.24%,
scopes and many-vars +0.03% (perf instruction counts, core 19, two runs;
loops varies ±1.5% run to run from GC in both builds). jitbench kernels'
baseline listings are unchanged.

**wao bench.wasm, baseline tier, arm64** (core 5, ABBA, 8 runs; HEAD
093ef31): calls 482.5 -> 438.0 ms (-9.2%), memory 281.7 -> 254.5 (-9.7%),
vector 300.7 -> 295.1 (-1.9%), sqlite 2,340 -> 2,201 (-5.9%); text
4,036,996 -> 3,621,120 bytes (-10%). Against the optimized tier: calls 1.16,
memory 1.21, sqlite 1.16, vector 0.97.

**Listings** (scenario corpus, six targets, both tiers): only arm64 baseline
rows changed (6,786: conf 5,375, wao 1,391, wl 20), no new errors; the
optimized tier and the other five targets identical. Six sampled rows lose
only `add`s, and in wao/sql/684 also the `movz`s that built displacements
above 4095 (13) with two spills changing form.

**Tests.** `TestBaselineAddressFoldListing` (20 folded accesses of every
width, scaled, unscaled and indexed, and the 40000 displacement kept as an
add) fails at HEAD with 0. `TestBaselineAddressFolds` runs the program at
both tiers on equal memory and compares results and memory; it catches
three planted encoder faults (index scale 8, narrow displacements with
the low bit cleared, 64-bit displacements off by 8). `TestAllocationCheckerDisabledProgramLayout`
needed the engine's new `folder` field in its mirror.

Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64 all pass.

## 2026-11-26 — Address folds on amd64 and loong64 at the baseline tier

Stage 4's address folds (arm64, same day) now cover amd64 and loong64, the
D5 order. The front end, `foldsIntoNext` and `lowerFoldedMemory` are
unchanged; each target implements `memoryFold` and encodes `pkMemory`
through one shared `baselineEncodeMemory`. It was arm64's encoder: the three
assemblers already share `LoadOffset`, `StoreOffset`, `LoadAddress`,
`StoreAddress` and `NarrowMemory` with `OpLoadOffset`/`OpLoadAddress`, so
neither target needed encoder work and no API changed.

- amd64: any displacement in a signed 32-bit field, or an unscaled index
  (`[base + index*1]`). The folded form is `mov`/`movzx`/narrow store with
  the memory operand.
- loong64: a signed 12-bit displacement (`ld.d r, disp(base)`), or `ldx`/`stx`
  with an index. A larger displacement keeps its add, as on arm64 above
  4095*size. `pkMemory` is always 4 bytes.
- Both refuse big-endian accesses wider than a byte, as arm64 does. Neither
  sets `fpMemory`, so folded accesses carry general-register data only.

**Compile cost.** amd64 first sized `pkMemory` by encoding it once into the
scratch assembler: sha256-scalar +1.8% instructions. `amd64FoldedMemorySize`
now computes it (REX, the MOVZX escape or the 0x66 prefix, ModRM, SIB,
displacement); `TestAMD64FoldedMemorySize` compares it with the encoder for
every op, data/base/index register and displacement class, and catches a
planted fault (no REX for a byte store from SPL..DIL: 480 mismatches).
Baseline-tier compile instructions per compile (perf, core 19, two runs,
`fbench -arch`; foreign targets compile as `ContextExternal`):

| target | sha256-scalar | loops | calls | chain |
|---|---|---|---|---|
| amd64 | -2.02% | +1.06% | -0.34% | +0.03% |
| loong64 | -4.61% | -0.18% | -0.99% | -0.29% |
| arm64 (encoder moved) | +0.10..0.43% | -1.58..+2.06% | -0.06% | -0.01% |

`loops` varies ±1.5% run to run from GC in both builds. Static baseline
instructions for sha256-scalar: amd64 35,470 -> 32,110, loong64 36,755 ->
33,395 (-9.5%); loops, calls and many-vars-loop unchanged, vectors -24.

Run time on amd64 and loong64 was not measured: the host is arm64, and QEMU
timings say nothing.

**Listings** (scenario corpus, 64,842 rows per target, both tiers): amd64
and loong64 change 6,786 baseline rows each and no optimized row; their
error rows are identical. 386, ppc64le and riscv64 are byte-identical; arm64
too, apart from two optimized-tier `gm/Go/Plat` rows that match when run
alone (row history, as before). Sampled rows lose only the add: `lea RAX,
[RDI + 3]; mov EAX, dword ptr [RAX]` becomes `mov EAX, dword ptr [RDI + 3]`,
`addi.d r4, r4, 3; ld.wu r4, 0(r4)` becomes `ld.wu r4, 3(r4)`.

**Tests.** `TestBaselineAddressFoldListing` now checks three targets: arm64
20, amd64 21, loong64 19 folded accesses (loong64 keeps 4096 and 40000 as
adds). HEAD gives 0 on amd64 and loong64. `TestBaselineAddressFolds` adds a
raw-IR program with big-endian 64-, 32- and 16-bit loads and stores at
single-use addresses. Dropping the big-endian check from `memoryFold` fails
it on all three targets (arm64 natively, amd64 and loong64 under QEMU); the
arm64 check had no test before.

**Consumer.** wao's `lower` tests, built for amd64 against the change and
run under QEMU: `TestSpecSuiteBaselineTier` 50,028 passed, 0 failed, and
`TestTailCallSuite` 84 passed, the same as HEAD. Both need
`NYANJIT_VMEM_KB=unlimited`: the Wasm memory reservation fails under the
24 GB default. wao does not run compiled Wasm on loong64.

Found on the way: loong64's byte assembler formats each instruction's
listing text during native emission (`describe`), 99% of the baseline's
allocations (sha256-scalar: about 95,000 per compile, against about 900 on
amd64 and arm64). Pre-existing; in TODO.

Gates: tests, checker, scratch-poison (one wall-clock flake in
`TestVariableSlotsSortScaling/wide` under load; it passes alone three times
on both trees, and the compile packages pass on a rerun), vet amd64/386;
QEMU compile (4 shards), scenariofuzz and varfuzz on amd64, 386, riscv64,
ppc64le (power10, plus the compile suite on power8) and loong64 all pass.

## 2026-11-26 — Stage 2: pinned FP constants at the baseline tier (arm64)

Section 2.4 item 2 of the optimized-on-baseline design. Constants that FP
operations read inside loops now compete with the Vars for pinned
registers; the entry block loads each pinned constant once, ahead of its
label, and `use` returns the pinned register for an FP read of that value.

- `pinVars` counts, at loop depth >= 1, each non-symbol `OpConst` that an
  operation reads in the FP bank, under its (value, bits) key, with the
  block's weight 8^depth. Keys live in `alloc.consts` (at most 32, through a
  64-slot open-addressed table); the counted record's `x` holds 1 + its key.
- Parts and keys are ordered together by weight (ties in ID order, as the
  stable sort ordered the parts) and take the FP pin registers in turn. A
  key never takes an FP parameter register (`Func.Floats`); with calls only
  callee-saved registers pin, as for Vars. Pinned registers are reserved
  like a pinned Var's.
- Only arm64, not under `Harden`, not the 386 wide model. Uses at depth 0
  keep their literal loads, so straight-line code pays nothing.

Rejected on the way: a map from key to entry (the `fp` workload compiled
4.5-12% slower with an unchanged listing: every FP constant use went
through the map, and `pinVars` walked functions without Vars); a linear
search (quadratic in distinct keys: pressureloop +11%); a `SortStableFunc`
over closures (+2.4% on pressureloop). The candidates now sort as packed
`uint64` keys (inverted weight above the ID), which gives the stable
sort's order. Pinning constants only in call-free functions was measured
and dropped: every wao function that pins a constant has calls, so that
variant's bench binary is byte-identical to HEAD's.

**Run time, arm64** (core 5, `GOMAXPROCS=1`, ABBA):

| kernel | HEAD | pinned | optimized tier |
|---|---:|---:|---:|
| jitbench `fp` | 1.744 ms | 1.375 ms (-21%) | 1.377 ms |
| fbench `clamp` | 9.99 us | 9.53 us (-4.5%) | 9.67 us |
| fp64loop, fp32loop, nest1, pressureloop | | unchanged | |
| `nest0` | 4.29 us | 6.40 us | 9.59 us |

The `fp` gate of stage 2 (within 2% of the optimized tier) is met; its loop
is now the optimized tier's except for the `cset` that stage 3 removes.
`nest0` is code placement: its zero-trip outer loop runs the same
instructions, and HEAD padded at entry by 4-16 bytes runs 6.39-6.40 us (20
or 24 bytes: 4.29 us). `pressureloop` is latency-bound on its 24-add chain;
its loads leave the loop and three callee-saved saves enter the prologue.

**wao bench.wasm, baseline tier, arm64** (core 19, ABBA, 8 runs, equal
checksums): calls 438.5 -> 438.4 ms, memory 254.7 -> 245.5 (-3.6%), vector
295.4 -> 295.4, sqlite 2,189 -> 2,205 (+0.7%). Six functions change (text
+96 bytes). Instruction counts: memory 6,642M -> 6,151M (-7.4%, cycles
-3.7%); sqlite 46,361M -> 46,392M (+0.07%) with cycles +0.5..0.8% and 1%
run-to-run spread, so the sqlite change is placement after f77 shrank by
64 bytes.

**Compile cost** (perf instruction counts per compile, core 19, two runs):
tiny -0.05%, chain +0.00%, pressure +0.08%, fp (straight-line, 4,009 FP
constants) +0.06%, loops +0.17%, sha256-scalar -0.10%, clamp -0.13%, fpk
+1.2%, pressureloop +7.7% (24 pinned constants, about 470 instructions
each, mostly the code it changes).

**Listings** (scenario corpus, six targets, both tiers): 3,451 arm64
baseline rows change (gen 3,279, scenario 144, wao 18, conf 10); no
`Harden` row, no optimized row, no other target, and the error rows are
identical.

**Tests.** `TestBaselinePinnedConstListing` (arm64): no literal load inside
a loop, for a loop with Vars and a loop headed by the entry block; HEAD has
13 and 3. `TestBaselinePinnedConsts` runs, at both tiers, 10 and 40
constants, 30 constants with six FP parameters, and 12 constants across a
call to a baseline-tier callee that keeps 28 FP values live. Planted faults,
each caught: pins on FP parameter registers (fp-args), caller-saved pins
with calls (call), pinned registers left allocatable (many, fp-args), the
loads after the entry label (listing, entry). The first callee was libc's
`labs` and then an optimized-tier one; neither writes the caller-saved FP
registers, and the call fault passed both.

Found on the way: `TestVariableSlotsSortScaling/wide` (optimized tier)
failed twice in full instrumented package runs at about 66x, once on a tree
without this change; it passes alone and on reruns. In TODO.

Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64. The first QEMU run failed
`TestBaselinePinnedConsts` on 386 only through the test's own setup: the
optimized tier needs more than `bfStack`'s 240 bytes for the loop, and the
generated caller's frame holds two stack-passed doubles, not six. The test
now gives the loops 4 KiB and passes two FP parameters on 386; it passes on
all six targets, and the two parameter and call faults are still caught.

## 2026-11-26 — Stage 3: deferred FP compares at the baseline tier (arm64)

Section 2.4 item 3 of the optimized-on-baseline design, (a) and (b) in one
mechanism. An `OpFCompare` that a single leaf of its block's branch tests
against zero (Eq/Ne), that no edge passes and no later block reads, is
deferred: lowering skips it at its position, and the leaf emits `fcmp`
alone (the WZR form of `FloatCompare`) right before its `b.cond`. An
`And`/`Or` of FP compares now branches on each compare's flags, and a fused
branch no longer leaves a dead `cset`.

- `nextUses`, while linking the terminator's uses, marks such compares
  `rfDeferred` (`deferCompares`) and gives their operands uses at the
  terminator; the backward pass keeps the mark only where the leaf is the
  compare's sole use, and otherwise the compare lowers as before with its
  operands live a little longer.
- `terminate` puts the deferred compares' operands in FP registers under
  one lock (`loadDeferred`) before it plans the edges, which emit nothing
  on the main path, so the registers hold them at the branch.
- At most 4 compares per branch, and at most `pinFree` operands that need a
  register (pinned constants do not): pinning leaves that many unpinned, so
  the loads always find registers. A compare beyond either bound is
  materialized as before.
- Only arm64 (`baselineDeferredCompare`), only conditions one `b.cond`
  decides (`arm64FloatBranch`), not under `Harden`.

Rejected on the way: rewriting the fused compare's record in place to the
flags-only form (part (a) alone). Deferral covers every case it did. The
first deferral had no operand budget: eight operands locked at once found
no register to evict (a panic the shape-6 test reached).

**Run time, arm64** (core 5, `GOMAXPROCS=1`, ABBA): fbench `clamp` 9.54 ->
8.53 us (-10.6%; optimized tier 9.67 us), its code 144 -> 128 bytes; its
loop is now the optimized tier's `fcmp; b.mi; fcmp; b.lt`. jitbench `fp`
1.376 -> 1.376 ms (the `cset` was off the critical path; the loop is now
the optimized tier's instruction for instruction). fp64loop, nest1 and
cmp4k unchanged.

**wao bench.wasm, baseline tier, arm64**: core 19, ABBA, 4+4
runs, equal checksums: calls 438.2 -> 438.2 ms, memory 245.4 -> 213.3
(-13.1%), vector 295.4 -> 295.3, sqlite 2,203 -> 2,195 (-0.4%); text -96
bytes. Memory runs 10.7% fewer instructions (6,151M -> 5,495M) and 13%
fewer cycles: its particle loop branches on FP compares. Before the run the
96-byte change suggested no effect; the instruction count shows the bytes
removed sit in the loop.

**Compile cost** (perf instruction counts per compile, core 19, two runs):
tiny +0.23..0.36%, chain +0.19..0.22%, pressure +0.05..0.18%, fp -0.12%,
loops +2.0% (±1.5% run to run), clamp -1.5%, fpk +0.55%, cmp4k -0.32%,
sha256-scalar -0.27%, calls +0.02%. Moving the flag test in `lowerRecord`
after the simple-record path took pressure from +0.18% to +0.05%; chain's
remaining +0.2% spreads over functions the change does not touch.

**Listings** (scenario corpus, six targets, both tiers): 129 arm64 rows change: 126
baseline (conf 126) and 3 optimized-tier `gm/Go/Plat` rows that match when
run alone (row history). No other target, no `Harden` row, and the error
rows are identical.

**Tests.** `TestBaselineDeferredCompareListing` (arm64): no `cset` for `Or`,
`And`/`Not` and `IsZero` leaves, one for a compare also used as a value;
HEAD has 2 in each. `TestBaselineDeferredCompares` runs seven predicate
shapes for all 14 FP conditions on ordered, equal, signed-zero, infinite
and NaN inputs at both tiers. Planted faults: the Eq leaf's negation
dropped (wrong results), the sole-use check skipped and the operands' uses
at the terminator dropped (both "value has no location"), and the operand
budget removed ("no register to evict"), each caught. Not caught: one lock
per leaf instead of one per branch. That needs a reload at the branch to
evict another leaf's operand, and the allocator evicts values with later
uses, or clean ones, first; four constructed shapes never reloaded an
operand over another.

Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64. The first QEMU run failed
only `TestBaselineDeferredCompares`, on amd64, 386 and ppc64le: the
optimized tier's frames for the pressure shapes (5 and 6) exceed the stack
`Code.Call` provides there (640 bytes, 240 on 386). Off arm64 those shapes
now keep 4 FP values live, and 386 skips them; the test passes on all six
targets, and arm64's shapes, which the faults above ran, are unchanged.

## 2026-11-26 — Integer compare peepholes at the baseline tier: no run-time gain on arm64

After stage 3, the next candidate was deferring integer compares (design
section 2.4 item 3). A profile of wao at the baseline tier (`cycles:u` on
core 5, samples mapped through `Desc.FuncOffsets`) showed it would pay
little: integer compares already fuse with their branch, and the dumped
hot functions keep few `cset`s (f77 141, optimized tier 103). Tier gaps,
core 19, ABBA: calls 438.4 / 380.0 ms (1.15x), memory 213.4 / 211.5
(1.01x), vector 295.4 / 305.5 (0.97x), sqlite 2,201 / 1,898 (1.16x).

Tried instead, in `.agents-workspace/tmp/icmp-20261126/work`:
- a predicate's 64-bit constant operand in -4095..-1 compares as an
  immediate (`cmn`), as `CompareImmediate` already did; `branchCompare`
  tested the constant's `uint64` against 4095;
- arm64 tests a value against zero for Eq/Ne with `cbz`/`cbnz` (a
  `pkJumpIf` with `w` 64 and the register in `b`; same reach and long form
  as `b.cond`). Not under `Harden`.

Both are correct: a run test over the 10 integer conditions, 11 constants
around the immediate bounds and 39 inputs against a Go reference and the
optimized tier, and a listing test HEAD fails. wao text -2.4% (3,620,704 ->
3,533,916 bytes), calls 3.1% fewer instructions. Compile cost flat
(-0.3..+0.2%; loops -1.3% within noise).

Run time did not follow: calls 438.4 -> 451.8 ms (+3.0%, cycles +3.0%,
branch misses equal), sqlite +1..4% (noisy), memory -1.1%. A probe that
emits a `nop` in place of each removed instruction (text and every
function offset equal to HEAD) runs at HEAD's speed: calls 438.7, sqlite
2,200, memory 215.6. So the slowdown is placement (f24 moves from offset
3104 to 3072), and with placement fixed the removed `mov #imm` and `cmp #0`
cost nothing measurable on the X925. Entry padding was not a usable probe
here: f24 recurses, so the padding runs on every call (both builds ~500 ms),
and shifting all functions equally kept f24's phase.

Where the gap is instead: calls is f24 alone (99.9% of samples), whose
baseline code moves the context between x0 and x21 around the call and
returns through an edge stub (`mov x0, x21; b`) on the hot path. sqlite's
f77 (24% of samples, 1.40x the optimized tier's samples) loses mostly to
stack traffic: `ldr [sp]` 3,099 vs 1,723 samples, `str [sp]` 1,134 vs 895,
and `cmp` 2,274 vs 998 behind the reloads. Its opcode dispatch is a binary
compare tree at the baseline tier and a jump table at the optimized tier
(about 700 samples in the trees; branch misses +10.5% overall, about 5% of
the cycle gap). f340 and f412 have `sxtb x; ubfx x, #0, #32` where the
optimized tier has `sxtb w` (one instruction; the 32-bit form needs an
encoder method the arm64 assemblers do not export).

Not landed.

## 2026-11-26 — f77 stack traffic at the baseline tier, by cause

Measurement only (user: "Start with f77's stack traffic measurement"). A
probe copy of HEAD (`.agents-workspace/tmp/f77-20261126/probe`) tags every
`pkSpill`/`pkReload` with its context (operand reload, register-pressure
eviction, call-site eviction, call arguments, Var write-back, vacate, edge
moves, branch-compare operand, frame save) and, for reloads, the context
that stored the value, and each slot with its kind (cross-block value home,
Var part home, block-local pool). A harness lowers wao's dumped f77 IR
(`WAO_DUMP_DIR`) as wao does (`ABI C, ContextExternal, StackPlatform
60000`), requires the code to equal the dump byte for byte, and writes the
accesses with their offsets; samples come from the sqlite profile (core 5,
`cycles:u`, `Desc.FuncOffsets`).

f77, baseline tier: 21,549 static stack accesses (optimized tier 13,063),
4,233 of its 10,490 samples on them (40%; optimized 2,618 of 7,495). The
1,615-sample difference is 54% of f77's gap, and f77 is 48% of sqlite's.
By cause, samples on the access itself:

- Var parts at edges and write-backs: 1,881 (loads at edges 1,062, stores
  at edges 342, write-backs 477). About 780 sit around calls: f77 has 814
  calls, and join blocks after a conditional call keep up to 12 Var parts
  in caller-saved registers (x4-x15), so the call path writes them back
  before `blr` and reloads them after it (part of the post-call samples is
  return latency). About 1,100 are elsewhere, mostly the back edges of the
  interpreter loop: about 190 opcode paths each reload about 9 parts that
  the loop head's entry state keeps in registers.
- Two function-wide cross-block values, the memory base (slot 54, sp+440)
  and the context (slot 52, sp+424), evicted under pressure and reloaded at
  each use: 1,973 and 3,276 static loads, 726 and 369 samples. The
  optimized tier keeps its hot values in callee-saved registers.
- Var reads from home 278, other pressure spills 270, branch-compare
  operands 373 (mostly the same two values), call arguments and frame
  saves under 20 each.

## 2026-11-26 — Baseline entry states at joins: loop heads are not wao's problem, joins after calls are

Follow-up to "f77 stack traffic at the baseline tier, by cause" (user: look
into loop heads first). The probe now also logs every edge's moves against
its target's entry state (`.agents-workspace/tmp/f77-20261126`).

Loop heads in layout order carry little of it: f77 has 256 back edges into
123 headers with 1,303 loads, against 6,101 loads on forward edges. The
interpreter's continue block (b7250, 251 incoming edges, 17 parts in its
state, 1,855 loads) is a forward join, and joins with 2-7 predecessors carry
3,800 loads; f412, f1034 and f1053 have 2-67 back-edge loads in all.

`fixState` fixes a block's entry state from the first arriving edge's
registers: every live-in cached Var part in a register stays in one. At a
join whose other predecessor calls, those caller-saved registers are dead on
that path, so it reloads every part after the call (and stored the dirty ones
before it), whether the join reads them or not.

Experiment (`.agents-workspace/tmp/lh-20261126/work`, env-gated): an entry
state keeps a cached part only if the block reads it before setting it
(`partReadFirst`, from the exposure pinVars already records), either at
blocks with at least k predecessors (`ZZJOIN=k`) or, in caller-saved
registers, at blocks another predecessor of which contains a call (`ZZCJ`).
Dropping a part from a state is always valid: edges store dirty parts the
target keeps in their homes. wao, baseline tier, core 19, ABBA, equal
checksums (HEAD / k=2 / k=3 / k=8 / call rule):

- sqlite 2,208 / 1,987 / 2,006 / 2,218 / 2,012 ms (optimized tier 1,898);
  instructions 46,392M / 43,281M / 43,369M / 46,732M / 43,491M, cycles
  -10% / -9.2% / +0.5% / -8.5%;
- memory 213.4 / 216.9 / 212.3 / 213.5 / 212.4 (k=2 +4.5% instructions;
  k=3 and the call rule +1.5% instructions, -0.5% cycles);
- calls and vector unchanged; text 3,620,704 -> 3,423,296 / 3,439,328 /
  3,618,272 / 3,420,672 bytes. f77 275,456 -> 215,264 bytes with the call
  rule (optimized tier 209,440).

k=8, which covers only the 251-way interpreter join, gains nothing: the win
is the small joins after conditional calls. The fbench kernels' listings
are identical under every rule (their Vars are pinned).

## 2026-11-26 — Baseline entry states at call joins keep only the parts the join reads

Follows "Baseline entry states at joins: loop heads are not wao's problem,
joins after calls are" (user: "make them happen").

`fixState` fixes a block's entry state from the first arriving edge. Now,
when another predecessor of the block contains a call (`callJoin`), a cached
Var part in a caller-saved register stays in the state only if the block
itself reads it before setting it (`partReadFirst`); the others stay in
their homes. The front end marks blocks that contain a call
(`bBlock.calls`, where it records the call), and `partLiveness` refills the
second half of `partIn`, which pinVars used for the parts each block sets,
with the parts each block reads first (from `partExposed`), only in
functions with calls. Leaving a part out of a state is always valid: an
edge stores the dirty parts its target keeps in their homes.

Rejected:
- the same rule for cross-block values (a live-in value in a caller-saved
  register kept only if the block uses it, from the liveness `gen` bits):
  wao text +1.4%, calls 438 -> 463 ms (+5.5%), sqlite about +3.5%. A call
  moves live values into free callee-saved registers rather than storing
  them, so the call path often needed only a move, which the rule turned
  into a store and a reload on the next edge;
- a rule by predecessor count (k >= 2, 3 or 8): k=3 matched the call rule
  on sqlite but also changes call-free joins, k=2 slowed memory by 1.6%,
  and k=8 (the 251-way interpreter join alone) gained nothing.

**Run time, wao bench.wasm, baseline tier, arm64** (core 19, ABBA, 4+4
runs, equal checksums): calls 438.3 -> 438.3 ms, memory 213.3 -> 212.4
(-0.4%), vector 295.2 -> 294.4 (-0.3%), sqlite 2,202 -> 2,012 (-8.6%;
optimized tier 1,898, so 1.16x -> 1.06x). sqlite runs 6.3% fewer
instructions and 8.5% fewer cycles. Text 3,620,704 -> 3,420,672 bytes
(-5.5%); f77 275,456 -> 215,264 (optimized tier 209,440). The fbench
kernels' listings are unchanged (their Vars are pinned). wao's lower suite
(spec suite at both tiers) passes against the change.

**Compile cost** (instructions per compile, core 19, two runs): tiny
-0.17/+0.17%, chain -0.02%, pressure 0.00%, fp +0.06%, loops +0.32/-0.96%,
clamp +0.19/+0.02%, sha256-scalar -0.18%, calls 0.00%, coldcall
+0.34/+0.30%, hotcall +0.26/+0.46%, bothcall -0.58/+0.02%. A first
version rebuilt the read-first bits in every function with parts: cmp4k
+1.28%, now -0.26% with the rebuild only where the function calls.

**Listings** (scenario corpus, six targets, both tiers): only baseline
rows change (arm64 1,207, amd64 1,596, 386 122, riscv64 1,081, ppc64le
982, loong64 1,081, including Harden rows; the Go-managed rows, where
every part stays live, do not), plus the 3 arm64 optimized-tier `gm/Go`
rows that differ by row history; no status changes.

**Tests.** `TestBaselineCallJoinListing` (arm64): in a loop with 20 Vars
and a conditional call, the call path reloads at most one register from
the stack (HEAD 15); in straight-line code whose join reads Var 5, the
call path reloads at most one (HEAD 12) and the join reads Var 5 from a
register. `TestBaselineCallJoins` runs both shapes at both tiers with a
baseline-tier callee that writes the caller-saved registers. Planted
faults: the rule off and the read-first test dropped (the listing test),
and an edge that skips storing the dirty parts a call join keeps in their
homes (17 wrong results in the run test), each caught. Not caught:
dropping callee-saved parts too, which costs stores on the other path but
no reloads these shapes count.

Gates: tests, checker, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64.

## 2026-11-27 — Baseline returns carry small epilogues

wao's calls benchmark was 1.15x the optimized tier at the baseline tier
after the call-join entry states, and it is f24 alone: a recursive loop
whose invocations are mostly leaves. Per invocation the baseline ran 30
instructions on the leaf path (optimized 29) and 19 per loop iteration
(optimized 15). On calls it ran 7.6% more instructions, 15% more cycles and
22% more branches than the optimized tier. The extra branches were one per
leaf invocation, the jump from the return to the shared epilogue, and one
per iteration, the back edge's stub that moves the context from x21 to x0.

Now a return before the last block carries its own epilogue in place of
the jump, when the epilogue is at most 36 bytes (six restores on arm64,
`baselineInlineEpilogue`). The return counts itself (`returns`); `finish`
copies the stream once into a reused buffer (`inlineEpilogue`), and drops
the shared epilogue when no block falls into it (`fallRet`). The optimized
tier writes the epilogue at every return.

**Run time, wao bench.wasm, baseline tier, arm64** (core 19, ABBA, 4+4
runs, equal checksums): calls 438.4 -> 385.6 ms (-12.0%; optimized tier
380, so 1.15x -> 1.015x), sqlite 2,008 -> 1,988 (-1.0%), memory 212.5 and
vector 294.3 unchanged. calls runs 2.2% fewer instructions, 11.5% fewer
cycles and 12.9% fewer branches. Text 3,420,672 -> 3,446,752 bytes
(+0.8%). wao's lower suite (spec suite at both tiers) passes.

The cap, by epilogue length in records (text; calls, vector, sqlite in
ms): none 3,420,672, 438.4, 294.5, ~2,007; at most 6 records +0.27%,
386.2, 294.5, ~2,007; 8 records (the 36 bytes) +0.8%, 385.9, 294.5,
~1,983; no cap +3.6%, 385.8, 295.9, ~1,971. Every cap keeps calls' gain;
the cap of 8 keeps most of sqlite's for a fifth of the text.

Rejected, for f24's context moves:
- at a call join, a live-in value the first edge holds in a caller-saved
  register gets a callee-saved one in the entry state: text -7.3%, but
  calls 438 -> 476 ms (+8.7%). f24's join after its first call is reached
  mostly around the call (an interrupt check), and that path now went
  through an out-of-line stub (`mov x21, x0; b`, 717 samples);
- a parameter live out of a block that calls moves into a callee-saved
  register at entry (as the optimized tier does): no stub, the loop
  iteration down to 17 instructions, but calls +1.3% (instructions +0.5%,
  cycles +1.3%): the move runs in every leaf invocation, which never
  needed it. Together with inline epilogues it was slower than inline
  epilogues alone (calls 391 against 387 ms).

**Compile cost** (instructions per compile, core 19, two runs): tiny
-0.08%, chain -0.01%, pressure +0.01%, fp -0.08%, loops +0.80% (reruns
-1.75%, -0.39%; listing unchanged), clamp +0.07%, cmp4k -0.60%,
sha256-scalar -0.11%, calls +0.03%, coldcall -0.09%, hotcall +0.05%,
bothcall +0.05%.

**Listings** (scenario corpus, six targets, both tiers): only baseline
rows change (arm64 4,568, amd64 4,630, 386 8,117, riscv64 3,685, ppc64le
4,423, loong64 4,026, of 64,842 each; Go-managed and Harden rows included;
riscv64 and loong64 Harden rows reject functions with labels and stay
unchanged); no status changes; the optimized tier is byte-identical.

**Tests.** `TestBaselineInlineEpilogueListing` (arm64): an early return
with one value across a call carries its own `ret` (HEAD 1 return), eight
values across the call keep the shared epilogue, and a loop whose exit
returns mid-layout ends with its back edge (HEAD: a shared epilogue
follows). `TestBaselineInlineEpilogues` runs the shapes at both tiers
through a baseline-tier caller that keeps ten values across its call, in
callee-saved registers and in its frame. Planted faults: the inline copy
without the restores (12 wrong results), without the frame leave (the
test hangs until its timeout), and the shared epilogue dropped although
the last block falls into it (SIGILL), each caught. Called directly from Go,
the first two pass: the entry trampoline saves and restores the
callee-saved registers itself, so only a JIT caller sees them.

`TestVariableSlotsSortScaling/wide` (optimized tier) failed in 3 of 4 full
`./compile` runs with the change and 0 of 3 without: the large case takes
1.75 ms in both, and the small case went from 61.6 to 27 µs, which crosses
the 64x bound. It passes alone.

Gates: tests, alloc-check, scratch-poison, vet amd64/386; QEMU compile (4
shards), scenariofuzz and varfuzz on amd64, 386, riscv64, ppc64le (power10,
plus the compile suite on power8) and loong64. The first QEMU run failed
the new run test on 386 only, in the test: a 64-bit argument takes two
words there (now `execution.Words` and `CallPair`, as in
`TestBaselineCallJoins`); the new tests then passed on all five targets.

## 2026-11-27 — Baseline Vars take caller-saved registers when the calls are cold; jump tables do not pay

wao's sqlite was the largest gap left at the baseline tier on arm64 (1.05x
the optimized tier). TODO named f77's opcode dispatch, a compare tree where
the optimized tier has a jump table, as the source of most extra branch
misses.

**Jump tables, measured and dropped.** A dense switch lowered to
`machine.OpJumpTable` at the baseline tier (arm64, the optimized tier's
thresholds, compare trees when hardened; the index and temporary are
registers free at the terminator; a table longer than a record's 8-bit size
continues in data records). sqlite: instructions -0.8%, branches -4.1%,
mispredictions -0.3%, cycles flat; ABBA against HEAD sqlite +0.15%. In f77
the table sits on a dependent chain (`ldrb; csel; ldrsw; add; br`) that
costs what the compares cost, and the misses stay. Not landed
(`.agents-workspace/tmp/jt-20261127/jt-and-cold.diff`, with the gates of
the experiment).

**Where sqlite's gap is.** Counters on sqlite (core 19): optimized 41.21G
instructions, 7.42G cycles, 41.8M mispredictions; baseline 43.27G, 7.83G,
43.6M. The mispredictions differ by 4%, about 0.5% of the cycles. Per
function (instructions in millions, cycle samples at 100,003): f340 5,139
against 4,214 and 8,115 against 6,930 (+17%); f412 11,938 against 10,885
and 20,333 against 19,252 (+5.6%); f864 cycles +10%. f77 is faster at the
baseline tier: 7,324 against 7,829 million instructions, 13,923 against
15,072 samples. Placement moves f412 and f77 by 2-3% when only the code
before them changes: their code is byte-identical across such builds.

**f340** is a varint decoder with one call, a host call on its error path.
`pinVars` pinned its six Vars to x19-x24 because the function calls, so
every invocation (about 60 million) saved and restored six registers, 12 of
its extra instructions. The optimized tier keeps them in caller-saved
registers and saves them around the call.

Now, on arm64, a function whose calls are at most `baselineColdCalls` (4) C
calls, all outside loops, none with its own effect and no system or Go
call, pins its general Vars in `pinOrder`'s order (caller-saved first) minus
the argument registers (`coldCalls`). Each call stores the pinned registers
it writes to their Vars' homes before its argument moves and reloads them
after it (`pinnedAround`): at most a store and a reload per register for
each call that runs, where callee-saved registers cost a save and a restore
in every invocation. FP Vars keep callee-saved registers.

**Run time, wao bench.wasm, baseline tier, arm64** (core 19, ABBA, equal
checksums): sqlite -0.74%, -0.61% and -1.16% in three rounds (the last on a
loaded host, 2,070 -> 2,046 ms), cycles -0.42%, -0.53%, -0.72%,
instructions -1.61%; calls, memory and vector unchanged. In f340 cycles
-7% (8,170 -> 7,610 samples), and its entry path now matches the optimized
tier's but for `sxtb x; ubfx` against `sxtb w` and an unfolded `add; ldrb`.
Text 3,446,752 -> 3,448,384 bytes (+0.05%). By the limit (sqlite, cycles):
1 call -0.25%, -0.45%; 4 -0.61%, -0.53%; 8 -0.76%, -0.56% (text +0.4%);
counting call blocks instead of calls, at most 4, -0.32%, -0.39%. Without a
limit text grows 2.1% for no further gain. wao's lower suite passes.

Jump tables and cold-call pins together: sqlite -0.70%, cycles -0.47%: the
tables add nothing.

A measurement slip: the first comparisons used the f24 round's
`bench-epi.bin` as HEAD, which was built before the 36-byte epilogue cap
(text 3,545,280); the uncapped epilogues run sqlite 0.6-0.9% faster, which
made the jump tables look 0.9% slower. All numbers above are against a
build of HEAD.

**Compile cost** (instructions per compile, core 19): tiny, chain,
pressure, fp, clamp, cmp4k, sha256-scalar, coldcall, hotcall and bothcall
within 0.2%; calls +0.11% (+0.61% before `coldCalls` stopped counting at
the limit); loops, which makes no call, -0.47%, +1.57%, +1.12% and -1.73%
in four runs.

**Listings** (scenario corpus, six targets, both tiers): 302 arm64 baseline
rows change; every other target and the optimized tier are byte-identical;
no status changes.

**Tests.** `TestBaselineColdCallListing` (arm64): four pinned Vars and one
call outside the loop save no callee-saved register and reload after the
call; with five calls the Vars stay in callee-saved registers.
`TestBaselineColdCalls` runs 1, 2, 4 and 5 calls at both tiers, with a
callee that writes the caller-saved registers, through a baseline caller
that keeps ten values across its call. Planted faults: no reload (18 wrong
results), no store (18). Storing only the registers the call clobbers by
its effect compiled to the same code: the overwritten set already holds
them.

Gates: tests, alloc-check, scratch-poison, vet amd64/386, wao's lower
suite; the new tests and the call-join and epilogue tests under QEMU on
amd64, 386, riscv64, ppc64le and loong64.

## 2026-11-27 — Baseline Vars take all but one callee-saved register in functions that call, on arm64

After the cold-call pins, sqlite stayed the largest gap at the baseline tier
on arm64 (1.04x the optimized tier). Cycle samples against the optimized
tier: f412 +1,507, f340 +979, f1034 +718, f864 +387, f77 -930.

**f412.** Its hot loop calls a host function in every iteration. It has 17
Var parts; `pinVars` pinned 6 (x19-x24: nine callee-saved registers less
`reserve = 3`, which keeps three free for values live across a call), so
heavy parts (weights 24,705, 12,292, 8,321 ...) live in their homes: `ldr
x16, [sp, #96]; cmp; b.eq` where the optimized tier has `cbz w11`, and four
stores on the loop path. The optimized tier keeps about 16 Vars in
registers and stores and reloads about 10 caller-saved ones around each of
f412's 12 calls. A scratch test that lowers wao's dumped f412 JSON as wao
does reproduces its bytes, and printed the weights and pins.

**Measured (wao bench.wasm, baseline tier, arm64, core 19, ABBA, equal
checksums; env-gated variants of one tree):**

| variant | sqlite | cycles | text |
|---|---:|---:|---:|
| reserve 2 | -0.65% | -0.50% | +0.11% |
| reserve 1 | -2.15%, -1.66% | -1.34%, -1.12% | +0.25% |
| reserve 0 | -1.87% | -1.28% | +1.00% |
| reserve 3, 4 caller-saved overflow pins | -1.31% | -0.76% | +9.5% |
| reserve 3, 8 overflow pins | +1.58% | +1.13% | +18.0% |
| reserve 1, 8 overflow pins | -0.97% | -0.61% | +16.9% |

Overflow pins: past the callee-saved registers, the heaviest remaining
parts took caller-saved registers other than the argument registers, and
each call stored and reloaded them (`pinnedAround`). That is the optimized
tier's shape in f412 (3,424 against its 3,264 bytes), but every call in the
program pays the stores and reloads, live or not; the baseline has no
per-call liveness of pinned parts to skip them. Rejected.

Now, on arm64, a function whose calls are not cold (`coldCalls`) keeps one
callee-saved register free instead of three, in both banks; cold functions
and the other targets are unchanged. Values live across a call take the
free callee-saved register, then memory.

Confirmation, base against the change, three rounds: sqlite -2.23%,
cycles -1.47%, instructions -0.32%; calls 0.00%, memory +0.26%, vector
+0.20%. Against the optimized tier in one run: sqlite 1.040 -> 1.022,
calls 1.018, memory 1.007, vector 0.965. Text 3,448,384 -> 3,457,056
(+0.25%). memory and vector both run f1053 alone, whose hot loop is the
same code in other registers with fewer stack accesses (113 against 54
samples on `[sp]` instructions with at least 20 samples); the extra samples sit on the same stall
`cmp` after `add #0x14`, split differently: placement, as with f412 and
f77 before. In sqlite the samples moved most in f77 (-6.6%) and f340
(-5.7%) (one profile on a loaded host); f412 moved -1.1% and is still 6% above the optimized tier.

**Compile cost** (instructions per compile, arm64 baseline tier): tiny,
chain, pressure, cmp4k, sha256-scalar, calls, coldcall, hotcall and
bothcall within 0.22%; fp +3.54% in the first run, then +0.06% and +0.15%
(a low base sample); clamp +0.50%, -0.04%, -0.22%; loops, which makes no
call, -1.32%, +0.62%, +1.34%.

**Listings** (scenario corpus, six targets, both tiers): 2,045 arm64
baseline rows change; every other target and the optimized tier are
byte-identical; no status changes.

**Tests.** `TestBaselineCallReserveListing` (arm64): a loop over eight Vars
and a counter that calls in every iteration saves eight callee-saved
registers, the pinned Vars; with three reserved it saves seven, six Vars
and the counter's register across the call.
`TestBaselineCallReserve` runs 4, 7, 8, 9 and 12 Vars with 0, 1, 2 and 4
values kept across the call at both tiers, through a baseline caller that
keeps ten values across its own call, with a callee that writes the
caller-saved registers. Planted faults: reserve 3 fails the listing test;
skipping the eviction of a general value live across the call, or moving
it to a register the call writes, panics in the engine ("value has no
location") on the run test's shapes.

The listing tests' count of callee-saved stores compared register names as
strings, so `X2,` fell between `X19,` and `X28,`: with reserve 3 the new
test counted a Var home's `str X2` and passed. `calleeSavedStores` parses
the number; `TestBaselineColdCallListing` uses it too and still fails with
the cold-call pins off.

Gates: tests, alloc-check, scratch-poison, vet (amd64, 386); the new tests
and the cold-call and call-join tests under QEMU on amd64, 386,
riscv64, ppc64le (power10, power8) and loong64.

## 2026-11-27 — Baseline accesses fold OpAddScaled-by-1 addresses

The address folds (JOURNAL 2026-11-26) take an OpAdd just before a load or
store into the access. wao forms every memory address as
`OpAddScaled(base, index, 1)`, so none of its indexed accesses folded:
`add x3, x2, x3, lsl #0; ldr w21, [x3]` where the optimized tier has `ldr
w20, [x25, x0]`. Found in f864 (sqlite, +11.6% cycles against the
optimized tier) from wao's dumped IR, which a scratch test lowers as wao
does, byte for byte.

Now `markAddress` also marks an OpAddScaled whose scale is 1, and lowering
tests the mark before the simple-operation path, since OpAddScaled is not
one (OpAdd always is, so its folds are unchanged). `foldsIntoNext` and
`lowerFoldedMemory` read the base from A and the index or displacement
from B for both. It applies wherever an address folder exists: arm64,
amd64 and loong64.

**Run time, wao bench.wasm, baseline tier, arm64** (core 19, ABBA, equal
checksums): three rounds memory -9.72%, vector -1.63%, sqlite -1.44%,
cycles -1.83%, calls +0.08%; again with the final tree, two rounds: memory
-9.70%, vector -1.59%, sqlite -1.28%, cycles -1.64%, calls +0.01%. Against
the optimized tier in that run: calls 1.019, memory 0.909, vector 0.950,
sqlite 1.009; over the four the baseline runs 0.23% fewer cycles. Text
3,457,056 -> 3,387,444 bytes (-2.0%); 970 of 1,128 functions change. amd64
and loong64 run time is unmeasured (arm64 host).

**Rejected: a widening OpCastUnsigned as a copy.** wao reads an i32 local
as `CastUnsigned(Get v)` and uses the result twice (bounds check and
address); the baseline holds 32-bit values zero-extended on arm64, so the
cast is a `mov` into a new register. Turning it into the engine's copy, so
uses in the block read the source, removed the moves only within the
block: the address use sits past the bounds check's branch, in the next
block, where the copy is materialized anyway. And when the source was a
fresh value used again later, the allocator moved the source away before
overwriting its register: f864 grew 16 bytes.

**Compile cost** (instructions per compile, arm64 baseline tier): all
twelve kernels within 0.21% but loops +0.60% (which swings ±1.3% between
runs).

**Listings** (scenario corpus, six targets, both tiers): 1,212 baseline
rows change on each of arm64, amd64 and loong64; riscv64, ppc64le, 386 and
the optimized tier are byte-identical; no status changes.

**Tests.** `scaledFoldProgram` has eight accesses at OpAddScaled
addresses. Five fold: by 1 with an index (a 64- and a 32-bit load, a
32-bit store) or a constant (a 16-bit load at 24, a 64-bit store at 4000).
Three do not: by 8, an address read twice (an 8-bit load), and its second
use (an 8-bit store) not just after it. `TestBaselineAddressFoldListing`
counts five folds on arm64 and amd64 and four on loong64 (its 12-bit field
refuses 4000); `TestBaselineAddressFolds` runs it at both tiers on equal
memory. In f340 `add; ldrb [x]` became `ldrb [x, x]` (TODO item).
Planted faults: marking only OpAdd fails the listing test on all three;
folding any scale fails both (six folds; three of four indexes wrong, the
index 0 cannot tell scales apart).

Gates: tests, alloc-check, scratch-poison, vet (amd64, 386); the fold,
reserve, cold-call and call-join tests under QEMU on amd64, 386 (listing
only), riscv64, ppc64le (power10, power8) and loong64.

## 2026-11-27 — Baseline ANDS and shifted-add multiplies on arm64

The jitbench run kernels at the baseline tier against the optimized tier
(arm64, core 19): loop, pressure and fp equal, collatz 10.05 against 9.02
ms (+11%), where stage 4's gate is 2%. Its inner loop has the two
peepholes JOURNAL 2026-11-25 named and nothing else: `and x1, x15, #1;
cmp x1, #0; b.ne` where the optimized tier has `ands; b.ne`, and `movz x1,
#3; mul` where it has `add x4, x2, x2, lsl #1`.

Now, on arm64:
- a 32- or 64-bit OpAnd lowered by `lowerSimple` becomes the block's flag
  source as an OpCompare does (`a.cmp`, condition Ne). When
  `fusedCompare` hands its flags to a branch on the value against zero, or
  to an OpSelect on it, the AND's record is marked (`arm64SetFlags` in its
  `d`) and encodes as ANDS. The existing rule that nothing after it may
  change the flags (`flagsKept`) still decides; an AND that no branch
  takes stays AND. Not under Harden, whose compares set their own flags;
- a 64-bit OpMul by a constant 2^k+1 (in B) folds as an immediate and
  encodes as `add x, y, y, lsl #k` (`Scaled`), as the optimized tier's
  `scaledMultiply` does. 32-bit multiplies stay MUL: the 64-bit ADD would
  leave the upper half set, against the baseline's zero-extended 32-bit
  values.

collatz's listing is now the optimized tier's instruction for instruction.

**Run time** (core 19, ABBA, equal checksums). jitbench at the baseline
tier, two rounds: collatz 10.05 -> 9.04 ms (optimized 9.02); loop,
pressure and fp unchanged. wao bench.wasm, baseline tier, three rounds:
sqlite -1.22% (every pair), cycles -0.88%, instructions -0.16%, memory
-0.49%, vector -0.09%, calls 0.00%. Against the optimized tier, two
rounds: calls 1.019, memory 0.905, vector 0.950, sqlite 0.994. Text
3,387,444 -> 3,374,484 bytes (-0.38%); 526 of 1,128 functions change.
calls is f24 alone (1.9% more cycles); what remains there, `cmn` and the
context's moves, was measured before (JOURNAL 2026-11-26 and 2026-11-27).

**Compile cost** (instructions per compile, arm64 baseline tier): -0.34
to +0.35%; chain (which multiplies by 3), pressure and sha256-scalar are
the +0.34-0.35%.

**Listings** (scenario corpus, six targets, both tiers): 1,518 arm64
baseline rows change, none hardened; the other five targets and the
optimized tier are byte-identical; no status changes.

**Tests.** `TestBaselineAndMulListing` (arm64): an AND by a register or by
1, 0xff00 or 0x80000000, at 32 and 64 bits, tested for zero and nonzero,
also used past the branch, or selected on, emits ANDS and no `cmp #0`;
with an ADD of the AND between it and the branch, it does not; under
Harden none does. Multiplies by 2, 3, 5, 9, 2^32+1 and 2^63+1 are one
shifted ADD with no constant; by 6 and 7, and at 32 bits by 3 and 5, MUL.
`TestBaselineAndMul` runs the same shapes and 14 factors at both widths
and both tiers against Go. Planted faults: ANDS left unmarked (the branch
reads stale flags) fails both tests, as do passing the factor instead of
factor-1 to `Scaled` and folding 32-bit multiplies; Eq for the AND's
condition fails the run test. Removing the Harden check fails neither:
the hardened branch never fuses (`fusedCompareBranch`), and in the select
shapes the blinded constants' code sits between the AND and the select.
The check stays as a guard.

Gates: tests, alloc-check, scratch-poison, vet (amd64, 386); the new tests
and the address-fold, reserve, cold-call and call-join tests under QEMU
on amd64, 386 (listing only), riscv64, ppc64le (power10, power8) and
loong64.

## 2026-11-28 — Baseline Vars live in different blocks share pinned registers

A sweep of the fbench run kernels at the baseline tier against the
optimized tier (arm64, core 19, four alternating rounds, equal results)
after the stage 4 peepholes. The baseline was at or below the optimized
tier (ratio 1.01 or less) on 31 of 34 kernels, among them callloop
(0.24), coldcall, hotcall and bothcall (0.53), the workload fp (0.12),
chain (0.62) and small (0.79); calls is compile-only, and vectors and the
two sha256 workloads do not run in the harness. Three were well above it:
- loops 1.75, a sequence of 800 scoped loops: each scope's counter took
  its own pinned register until they ran out, and the rest waited in their
  homes (3,144 stack loads and stores);
- pressure 3.55: 4,000 values all computed before an XOR chain reads them.
  The optimized tier's scheduling places each XOR after its value, which a
  forward pass in program order cannot do;
- many-vars 1.73: 1,000 Vars set from `x + i` and all live together. The
  optimized tier rematerializes their initial values instead of spilling.
pressure and many-vars need scheduling and rematerialization, which the
baseline engine does not do; this entry fixes loops. That the optimized
tier runs callloop 4 times and fp 8 times slower was not looked into.

Now, when the Var parts that `pinVars` would pin outnumber a bank's
registers (`pinShortage`), part liveness runs for every part before
pinning, and each part spans the lowest to the highest block index it is
live into or set in (`partSpans`). A part takes the first register already
pinned whose parts span no block it spans, before a new one (`pinPart`).
Per register, a bitset over blocks records the spans taken; once all of a
bank's registers are taken, a second bitset of the blocks where every
register is taken rejects a part at once. Constants, and registers skipped
because they receive FP arguments, hold every block. A call that stores
the pinned registers it clobbers (`pinAround`) stores and reloads each
register once, at its first part's home (`pinnedAround`).

Within a block, a Set to a pinned register already moves the register's
other occupant to a temporary if it has a later use there (`setVar`); the
block spans keep a shared register from holding two parts at any block
boundary.

Rejected: sharing by Var scope (`partActive`'s regions) instead of
liveness. It is exact for the Builder's scoped Vars but misses wao, whose
locals are function-wide; liveness covers both.

**Run time** (arm64 baseline tier, core 19, ABBA, four rounds, equal
results): loops 5,684 -> 1,685 ns (optimized 3,207), deep-scope-loops
5,251 -> 1,818 ns (optimized 5,742; it has the same scoped loops and was
already below the optimized tier). nested-loops (800 nested loops, all
counters live together) and many-vars-loop keep byte-identical code;
small and chain within ±0.2%. jitbench at the baseline tier: compile and
run time of tiny, chain1000, loop, pressure, collatz and fp within noise.
wao bench.wasm: 0 of 1,128 functions change, text identical.

**Compile cost** (instructions per compile, arm64 baseline tier): loops
-6.1%, deep-scope-loops -9.7%, many-vars-loop +1.5%, nested-loops +5.6%
(the liveness walk of the outer counters that are pinned, which span nearly
every block; pinned parts were not walked before); pressure, chain, tiny
and sha256-scalar within ±0.1%; wao's whole compile 888 against 891 ms
(medians of six, GOMAXPROCS=1). A first version that
visited every live bit for the spans and tried every register for each
part cost nested-loops +31% and many-vars-loop +10.6%.

**Listings** (scenario corpus, six targets, both tiers): only wl/loops and
wl/deep-scope-loops change, at the baseline tier on every target (12 to 24
rows per target, hardened ones included); no status changes.

**Tests.** `TestBaselinePinShareListing` (arm64): an outer loop around 40
scoped inner loops, GP and FP, keeps no Var in memory (HEAD: 107 and 115
stack accesses). `TestBaselinePinShare` runs it with 12 and 40 inner
loops, GP and FP, with and without two cold calls, at both tiers against
each other. Its Vars v, read at the outer loop's start and kept live only
by the back edge, and c, live out of the block that sets the next inner
loop's counter on a path that skips that loop, are what the span faults
break. `TestPinSpanBits` checks the span bitsets at word boundaries.
Planted faults: spans from set blocks only, and from live-in blocks only,
fail the run test (48 mismatches each); a constant's register left
shareable fails it (24); storing one register in `pinnedAround` hangs it
(the outer counter is clobbered); a span's last or first block left out
fails `TestPinSpanBits`. Caught by none: the full-row bitset computed with
OR instead of AND, which only rejects more parts (compile cost and code,
not correctness); the tests never fill a bank.

Gates: tests, alloc-check, scratch-poison, vet (amd64, 386); the new tests
and the cold-call, reserve, call-join, address-fold, part-liveness and
AND/multiply tests under QEMU on amd64, 386, riscv64, ppc64le (power10,
power8) and loong64.

## 2026-11-28 — Baseline branches on the flags of arithmetic (arm64, amd64)

The baseline tier's flag source (`a.cmp`), an OpCompare or, on arm64, an
OpAnd, now also covers a 32- or 64-bit OpAdd and OpSub on arm64 and amd64,
an OpAnd on amd64, and on amd64 a 64-bit OpMul for overflow tests only
(`noteFlagSource`, `baseline_flags.go`). A branch leaf reads the flags,
and the source's code is marked to set them (`markFlagSource`: ADDS,
SUBS, ANDS on arm64; on amd64 the ALU forms rather than LEA, and DEC or
INC for a 64-bit ±1 when only ZF and SF are read), where the leaf is
(`arithmeticFlagBranch`):
- a zero test of the source or of an alias (a same-width OpCastUnsigned,
  one OpSignExtend from the source's width): ZF; a signed Less or
  GreaterEqual against zero: SF (BranchSign and BranchNotSign);
- a comparison of an OpSub's operands at its width, by register or by the
  immediate the SUB folded: the SUB's flags are CMP's;
- the carry test s < a of s = a + b: CF on amd64, C on arm64;
- Builder.Overflow of an OpAdd or OpSub (32 or 64 bits), and on amd64
  of a 64-bit OpMul (`overflowLeaf`, the shape of overflowShape): OF or V.
  The test's XOR, AND and sign-extension records, when the test is their
  only use, are flag-only (`rfFlagOnly`): nextUses links no uses for them
  and lowering emits nothing. The branch reads the anchor's flags when it
  is still the flag source and they are kept, and otherwise recomputes the
  operation into the transit register (`overflowBranch`).
Values the branches between leaves do not touch keep the flags:
`flagsKept` now also accepts labels, jumps, conditional jumps and
same-width casts. Hardened code compares as before.

These are the SSA pipeline's overflow branch, compound predicates over
aliases and decrement-branch peepholes, ported for the tier switch (the
user's "Port the peepholes"); their tests TestOverflowBranchReadsFlag,
TestCompoundPredicateOverAliasesKeepsFlagBranches,
TestDecrementBranchUsesResult, TestARM64DeadFlagArithmeticDropsSBit and
TestSignedArithmeticFlagsAcrossWidening pass on a prototype of the switch
(arm64).

Restrictions found by the differential and the tests:
- arm64 encodes a 32-bit AND with 0xffffffff (and other masks) in the
  64-bit form, whose N is bit 63, so a 32-bit AND by an immediate is no
  sign source (varfuzz's legacy corpus caught it, 8 failures, bisected
  with environment toggles);
- the listing encoder (`amd64EncodeOp`) chose LEA independently of the
  fast path and had to honour the mark too;
- the 32-bit signed comparison of a SUB's operands never fuses: the
  Builder sign-extends its operands first, so the leaf's values are not
  the SUB's;
- a 64-bit +1 that feeds a carry test stays ADD (INC leaves CF).
arm64 encodes ADD #-k as SUB #k and the reverse; the flags are the same,
so the immediate check needs no arm64 exception (a planted fault that
drops it changes nothing).
Every amd64 AND form the baseline picks is the ALU AND (`83 /4`, `81 /4`,
`21`), which sets ZF and SF, so amd64 OpAnd needed no form check.

Not reused: the optimized tier's flag machinery (`flag_*.go`), which runs
on SSA values; the baseline tier keeps one record walk.

**Run time** (arm64, core 19, ABBA, three rounds): wao bench.wasm, 119 of
1,128 functions change, text 3,374,484 -> 3,373,460 bytes; calls, memory
and vector within ±0.1%, sqlite +0.71% (cycles +0.56%) with 0.0008% fewer
instructions. The hot sqlite functions are byte-identical except f77,
which shrinks by 64 bytes and moves every later function. A probe that
puts a move where each removed compare was (every function before f1121
at HEAD's offset) runs at HEAD's speed (second run of three variants:
sqlite HEAD 1,889.4, probe 1,889.5, final 1,899.3 ms; cycles -0.09% and
+0.30%), so the sqlite cost is placement, and the removed compares and
XOR chains cost nothing measurable on wao. jitbench at the baseline tier: run time of
tiny, chain1000, loop, pressure, collatz and fp within noise; collatz was
already fused on arm64 (ANDS).

**Compile cost** (instructions per compile, arm64 baseline tier): tiny
-0.33%, chain +0.35%, pressure -0.12%, loops +0.13%, nested-loops -0.08%,
deep-scope-loops -5.0%, many-vars-loop -1.7%, sha256-scalar -2.6% (fewer
instructions emitted). jitbench compile time: chain1000 +1.3%, collatz +3%
(noisy pairs), the others within ±1%.

**Listings** (scenario corpus, six targets, both tiers): only the
baseline tier on arm64 (1,058 rows, 332 programs) and amd64 (1,796 rows,
854 programs) changes; no hardened row and no status changes; 386,
riscv64, ppc64le and loong64 byte-identical.

**Tests.** `TestBaselineFlagBranchListing` (arm64 and amd64 listings,
plain and hardened) and `TestBaselineFlagBranch` (run at the baseline
tier, plain and hardened where the target hardens control flow, against
irinterp, 17 inputs per parameter) cover 20 shapes, 15 of them at 32 and
64 bits: zero, sign, alias, SUB compare by register and immediate, carry,
overflow of add, sub and mul, each also with values between the
arithmetic and the branch that become the flag source (an integer
compare) or clobber the flags (an XOR on amd64, a float compare on
arm64). Planted faults, all caught: no mark (2,590 to 3,211
mismatches), flags not checked as kept (7 arm64, 241 amd64), overflow
conditions swapped (3,825), a zero extension taken as an alias (100), a
flag-only record lowered (panic), INC/DEC for a carry (272 amd64; listing
on arm64), the arm64 32-bit AND sign rule dropped (168 arm64), the
overflow anchor's flags reused without the kept check (29 each), the SUB
immediate not compared (34 each). Three were missed by the first version
of the tests, whose clobbering values were themselves flag sources or
whose sums were dead and so recomputed; the cases were changed until each
fault failed.

Gates: tests, alloc-check, scratch-poison, vet (arm64, amd64, 386); the
new tests and the AND/multiply, call-join, cold-call, pin-share,
address-fold, decrement, compare and select tests under QEMU on amd64,
386, riscv64, ppc64le (power10, power8) and loong64 (the run test is
excluded on 386, whose 64-bit parameters take two words).

## 2026-11-28 — PreferCompactLoops at the baseline tier

The baseline engine ignored `Func.PreferCompactLoops`; it now selects the
optimized tier's compact countdown branches (the user's "Port it", for the
tier switch):
- arm64 and loong64: a zero test of a 32- or 64-bit decrement by one
  branches on the register, CBZ/CBNZ or BEQZ/BNEZ, as
  machine.FuseZeroLoops does (`compactZeroBranch`, `zeroJumpIf`). It is
  checked before round 1's flag branches, so the decrement stays SUB and
  sets no flags. The branch is a pkJumpIf with d = 1 and the register in
  b, so the layout's long forms apply unchanged (CBZ over a B on arm64;
  loong64's BEQZ/BNEZ reach ±4 MiB before they go long).
- ppc64le: CTR loops (`ctrLoops`, `baseline_ctr.go`), a pass over the
  function's physical records before loop padding and layout, with
  targetppc64's FuseLoops conditions: the latch is `addi c, c, -1 ;
  cmpdi c, 0 ; bne header` (records that leave c alone may sit between
  the decrement and the compare); the body neither touches c nor
  calls, tail-calls, returns or holds another CTR loop; no branch enters
  the body from outside, leaves it early, or goes back to the header
  other than the latch. The loop becomes `header: mtctr c ; body: ... ;
  bdnz body ; li c, 0` (a new pkSetCount record; BDNZ is a pkJumpIf with
  d = 2, whose long form is BDZ over a B). c is never R0, R1, R11 or
  R12 (forms that read R0 as zero, the stack pointer, the expansions'
  scratch registers). The report lists CTR as clobbered when a loop
  uses it. CR0 is dead across records at the baseline tier, so the
  dropped compare strands no reader.
- riscv64 already branches on the register (`bne x, x0`); amd64 and 386
  are unchanged.

Not ported: amd64 LOOP. The optimized tier emits it only for `dec rcx ;
jnz` with the counter a label parameter it moves to RCX; it does not
reach the plain countdown shape either (`dec rax ; cmp ; jnz`), no test
checks it, and at the baseline tier it would need counters steered into
RCX, which the amd64 pins avoid (`pinAvoid`) for shift counts. LOOP is
also slower than DEC/JNZ on current Intel cores.

With the tier switch prototype on top, TestCompactZeroCountdownExecution
(arm64), TestLoong64Countdown and the three ppc64le CTR tests
(execution and counter restoration, counter used by the body, long
branch; under QEMU) pass on TierOptimized lowered by the engine, whose
listings equal the baseline tier's.

**Tests.** `TestBaselineCompactLoopsListing` (arm64, loong64, ppc64le,
amd64, riscv64 listings with and without the option) and
`TestBaselineCompactLoops` (run at the baseline tier with and without
the option, plain and hardened where control flow hardens, against
irinterp: the sum and the counter after the loop, nine counts) cover
ten loops: 64- and 32-bit counts, a body that reads the counter, an
early exit, a nested loop (only the inner one takes CTR), a side entry
into the latch, a second back edge that skips the decrement, a count by
two (from even counts only), and a body of 9,000 additions (BDZ over a
B). `TestBaselineCompactLoopsKeepCallsAndCounters`
checks that a Var countdown whose body calls, or reads the counter,
keeps its compare on ppc64le. Planted faults, all caught (arm64
natively, ppc64le and loong64 under QEMU): the body's counter check
dropped (listings; 7 wrong results on ppc64le), calls allowed (the call
test), early exits allowed (listings; 4 wrong), side entries allowed
(listings; the ppc64le run hangs), a second back edge allowed (listings;
6 wrong), no `li c, 0` after the loop (16 wrong), BDNZ's long form as
BDNZ over a B (listings; 8 wrong), CBZ/CBNZ inverted on arm64 (65 wrong)
and BEQZ/BNEZ on loong64 (65), any decrement step taken for CTR
(listings; 4 wrong). The first versions of the side-entry and step
shapes did not form the latch the pass matches (the layout put the latch
first, or moved the sum on the back edge), and missed their faults until
the shapes changed.

Gates: tests, alloc-check, scratch-poison, vet (arm64, amd64, 386); the
new tests, the CTR, countdown and compact-counter tests and the round 1
and earlier baseline tests under QEMU on amd64, 386, riscv64, loong64
and ppc64le (power10, power8).

**Listings** (scenario corpus, six targets, both tiers, with a
`nat/C/Plat/Compact` variant added to the harness, against round 1):
only Compact rows at the baseline tier change, on arm64 (8 programs:
wl/outer-values, wl/outer-values-threaded at two sizes and the four
64- and 32-bit conf/flags dec-zero eq/ne cases), loong64 (the same 8)
and ppc64le (the 4 outer-values rows); no status changes; amd64, 386 and
riscv64 byte-identical; without the option every row is identical.
Those programs run correctly with the option on arm64, ppc64le and
loong64 (the dec cases' inputs, 15 inputs per outer-values size).

**Compile cost** (instructions per compile, arm64 baseline tier, round 1
against round 2, the option off, core 19 quiet): tiny +0.02%, pressure
-0.31%, nested-loops -0.08%, chain -0.90%, sha256-scalar +0.59%, loops
-2.27%. The round adds one check per branch leaf; a first run, which
overlapped a QEMU job on core 19, moved the same kernels by up to ±2.7%
(loops -2.65%), so these are within the method's noise. wao and
jitbench do not set the option, so their code and run time do not
change.

## 2026-11-28 — Baseline unit contracts: managed-frame errors, engine pool decay, symbolic listings

Three of the contract differences the tier-switch triage found (C1, C3,
C4; `sw-20261128/triage/triage.md`) are fixed or documented at the
baseline tier, which has them at HEAD too:
- C3: `baselineUnit.templateFor` checked the host before the managed
  frame, so a cross-target Go-managed unit whose frame is over the
  target's managed limit returned the host's ErrUnsupported instead of
  `LimitError{Kind: LimitFrameBytes}`. The frame rules
  (`managedFrameError`) now run first, as in `Unit.Template`.
  TestLimitErrorFrameBytes checks both tiers (the old order fails it with
  "native emission requires the host Linux architecture").
- C4: `baselineEngine.recycle` returned every engine below 2^20 records to
  the Target's pool with all its buffers, so a steady trickle of tiny
  compiles kept reusing, and so retaining, one giant compile's engine
  (9.58 MB in TestGiantCompileScratchDecays). An engine now keeps a
  high-water mark of records per compile (`demand`) that decays by a
  sixteenth per compile, as the Target scratch pool's does, and recycle
  drops an engine whose record capacity exceeds 8,192 (256 KiB of
  records) and four times that mark. Retained: 9,576,568 -> 48 bytes. A
  large lowering that recurs within 15 smaller ones still reuses its
  engine (723 KB allocated against 14.2 MB once the engine is dropped,
  after 40). TestGiantCompileScratchDecays checks both tiers;
  TestBaselineEngineKeepsRecurringDemand the reuse, on a Target spec no
  other test uses and with the collector off: Targets are cached by
  spec, so their engine pools are shared with earlier tests, and a
  collection empties a pool; its first version failed in the full suite
  and under QEMU for both reasons. The allocation checker adds about 6.3
  MB to each large lowering, so the test asks for less than half of the
  rebuilt engine's bytes, not a quarter. Planted faults: no decay fails
  both tests; keeping only engines within one times the mark fails the
  reuse test. The new field also needed the layout test's mirror of the
  engine (`originalBaselineEngine`).
- C1: the baseline tier's `Listing` renders Go-managed C-call gateways
  symbolically on every host and for every target, and equals
  `ListingSymbolic`; its gateway address loads have a fixed length, so
  the offsets still match the template (arm64: the last `ret` at 0xb4 of
  184 code bytes). The user chose "Docs follow the code": the Unit.Listing
  and ListingSymbolic comments, README (`compile.Lower`, cross-target
  units, `Unit.ListingSymbolic`), docs/sealed-programs.md and
  docs/dual-tier-design.md now scope the concrete-gateway and
  cross-target ErrUnsupported statements to the optimized tier.
  TestBaselineManagedGatewayListing checks the baseline behaviour on six
  targets.

C2 (RegisterScopes of TierBaseline units) is a property of the switch
prototype, which sets the program for every baseline unit; it is handled
with the switch.

Rejected for C4: dropping the engine's buffers one by one, as the Target
pool does; the engine's buffers grow together with its records, so the
record capacity stands for all of them, and a new engine costs one
allocation of each.

Gates: tests, alloc-check, scratch-poison, vet (arm64, amd64, 386); the
changed tests, the managed and gateway tests and the round 1 and 2
baseline tests under QEMU on amd64, 386, riscv64, loong64 and ppc64le.

**Compile cost** (wao's whole compile at the baseline tier, GOMAXPROCS=1,
core 19, ABBA, medians of six): 872.0 ms before, 876.3 ms after, within
the runs' 850-886 ms spread; the output binary is byte-identical.

## 2026-11-28 — Baseline flag branches misread narrow signed tests

Bug class: round 1's flag branches (eaee652) let a 32-bit operation's flags
decide predicates that read the 64-bit register image, at the baseline tier
on arm64 and amd64. A predicate compares a narrow value through its
zero-extended register image (docs/ir.md; the baseline compares the full
register, `CompareRegister`/`CompareImmediate`), so on 64-bit targets:
- a signed test of a 32-bit result against zero is never negative, but the
  branch read SF/N of the 32-bit operation;
- a signed comparison of a 32-bit SUB's operands orders the images as
  unsigned, but the branch read the SUB's signed flags;
- the overflow shape without its sign extension (`(a^s)&(b^s) < 0` at 32
  bits) is never true, but it was matched as Builder.Overflow.
Raw-IR programs only: the Builder sign-extends narrow values before a signed
compare and before its overflow test, so its programs take the flags through
the sign extension, which is correct.

Fix (`arithmeticFlagBranch`, `overflowLeaf`): a sign test of a narrow source
needs a sign extension to 64 bits as the alias; a narrow SUB decides only
equality and the unsigned conditions; a narrow overflow shape needs its
sign extension. Builder programs keep every fusion (the round 1 listing
test is unchanged).

Which layer caught it: TestNarrowSignedZeroComparisons (root package), a
raw-IR test of exactly this rule, once the tier switch ran it on the engine;
it only ran at the default tier, so it never saw the baseline tier. It now
runs at both tiers: 48 wrong results at the baseline tier on HEAD, none on
the commit before round 1 (b60f78c) or with the fix. Round 1's own tests
missed it because they build with the Builder, and its planted faults never
removed the sign-extension requirement, which the code did not have. New:
`TestBaselineFlagBranchNarrowImage` runs raw-IR 32-bit SUB comparisons
under all ten conditions, sign tests of sums and both overflow shapes
against irinterp; without the fix it fails all three paths (sub-compare
under the four signed conditions, add-zero under Less and GreaterEqual,
both overflow shapes).

Effect: the scenario corpus listings are byte-identical on all six targets
at both tiers (no corpus program has the shape), and wao's 1,128 functions
are byte-identical (wasm's signed compares sign-extend first). Gates:
tests, alloc-check, scratch-poison, vet; the flag-branch and narrow tests
under QEMU on amd64, 386, riscv64, loong64 and ppc64le.

## 2026-11-28 — Baseline C entries save callee-saved registers their calls clobber

Bug class: the baseline engine saved only the callee-saved registers its
body writes (`a.used`), not those a call clobbers (`a.callers`). A call
whose `ir.CallEffect` says the callee clobbers a callee-saved register
(arm64 X19 in the review fixture) therefore returned to the entry's caller
with that register changed. Standard C and Go call effects never list a
callee-saved register the engine allocates, so only custom effects are
affected: the scenario corpus listings are byte-identical on all six
targets with the fix.

Fix (`finish`): the frame saves `(used | callers)` within the callee-saved
registers the engine allocates. A custom effect that clobbers a callee-saved
register the engine never allocates (riscv64 X8, X9) is still not saved:
the baseline reports X9 as clobbered; the SSA pipeline, whose check covers
allocatable registers only, neither saves it nor reports it (TODO).

Which layer caught it: the allocation checker, in
TestReviewPreflightScopesAppendIntoCachedEffect ("X19 lost entry
callee-saved register contents"), once the tier switch lowered that
TierOptimized test with the engine; the test never ran at TierBaseline, and
without the checker's build tag nothing looks at the saved set. New:
`TestBaselineCallEffectSavesCalleeSaved` checks the report and, on arm64,
the save and restore in the listing, on five targets; without the fix the
arm64 listing check fails.

## 2026-11-28 — TierOptimized lowers with the baseline engine

Stage 5 of the optimized-on-baseline design, with the user's decisions (all
six targets; fall back to the SSA pipeline on any engine error and for
programs with vector operations; the four-group test split):
- `compile.Lower` at TierOptimized runs `lowerBaseline` without
  scalarization first. A program with vector operations is refused
  (`errBaselineVectors`) and, like any engine error, falls through to the
  SSA pipeline, whose result and errors are the tier's. Under the
  allocation checker an engine check failure is returned, not hidden by the
  fallback.
- The engine's stage 2-4 work already runs at both tiers, so an
  engine-lowered TierOptimized unit has the TierBaseline unit's code; the
  tiers differ in the fallback, vector scalarization and RegisterScopes.
- RegisterScopes of an engine-lowered TierOptimized unit runs the
  preflight on the program it keeps (`baselineUnit.program`, set only at
  TierOptimized: C2 of the triage); TierBaseline units return
  ErrUnsupported as documented.
- A call with its own effect (`ir.CallEffect`) marks the engine's report
  as reading or writing memory only as the effect says, as the SSA
  pipeline's report does (TestCallCWithEffectCopiesAndUsesSummary).
- Streams (and the Emitter) at TierOptimized still record for the SSA
  pipeline: a Stream consumes segments once, so it could not fall back.
- `optimizedSSA` (`NYANJIT_INTERNAL_OPTIMIZED=ssa` for a run) and the test
  helper `compile.WithSSAPipeline(t)` lower TierOptimized through the SSA
  pipeline; `KeepFlagWrites` targets take it too, since dead-flag elision
  is the SSA pipeline's.

Rejected: switching Streams as well (no fallback for vector or refused
functions, which a Stream cannot replay); a per-Target test opt-in (an
uncached Target with the flag) beside the package switch, which no test
needed once every opt-in was a non-parallel test.

**Tests** (native arm64 isolated runs, then the full compile package
under QEMU on the other five targets):
- group 1, guarantees rewritten to hold at both tiers: the four hardening
  tests (barriers and a CMOVAE/CSEL/ISEL clamp matched by any register,
  the clamped register in the clobbers), TestOnesCountFPClobbersAgreeAcrossTiers
  (386 XMM0-XMM3 scratch filtered at both tiers),
  TestUnreachableFlagsAreRemovedFromReport (FlagsClobbered exactly when
  the listing writes flags), TestFPLoadPressureClobbers (a load into
  D8-D15 that the function saves is not a clobber),
  TestNativeArithmeticPredicateFlags (never both the arithmetic and a
  compare), TestManagedLeafPreservesAllocatedRegisters (pressure reaches
  at least half the listed callee-saved registers) and the root
  package's TestNarrowSignedZeroComparisons;
- group 2, the ported peepholes, pass unchanged: the flag-branch family
  and PreferCompactLoops (TestCompactZeroCountdownExecution, the ppc64le
  CTR tests);
- group 3, SSA mechanisms and limits, opt in (40 tests): the SSA unit's
  internals, its spill, threading and narrow-retry limits, loop constant
  homes, dead-flag elision, jump tables, Var promotion, label homes, its
  concrete gateways and frozen SSA listings;
- group 4, SSA peepholes the engine lacks, opt in with a TODO entry each
  (59 tests, TODO "TierOptimized on the baseline engine").
Two group 4 tests are a contract change, not a peephole: on 386,
TestNarrowMemoryDataPressure and TestVarEdgeAcrossForeignCall build
336-byte frames, over `Code.Call`'s 240-byte limit, where the SSA
pipeline's fit; Lower succeeds and the call fails (TODO).

The switch also exposed the narrow-image miscompile of the baseline flag
branches (JOURNAL "Baseline flag branches misread narrow signed tests").

**Performance.** jitbench (core 19, ABBA, -r 5), TierOptimized before ->
after (TierBaseline): compile tiny 5.16 -> 2.58 us (1.71), chain1000
1,682 -> 462 (225), loop 30.8 -> 8.1 (4.3), pressure 94.3 -> 22.2 (12.1),
collatz 52.4 -> 12.8 (6.9), fp 61.8 -> 15.4 (9.9): 0.35-0.53x Cranelift
`speed`, against the design's budget of 0.5x (loop and collatz slightly
over). Run time within the host's noise (loop 2.63 -> 2.71 ms, its runs
spanning 2.66-2.88 under load; pressure, collatz and fp within 0.1%). The
optimized tier compiles 1.5 to 2 times slower than TierBaseline because a
bound Builder seals a program for Lower instead of streaming (TODO). wao
bench.wasm at TierOptimized (ABBA, three rounds): calls +1.8%, memory
-9.5%, vector -5.1%, sqlite -0.9%, cycles -1.5%, instructions +0.5%; the
binary is byte-identical to the TierBaseline build (no wao function falls
back). README's Performance tables were measured again for both NyanJIT
columns (`instrument/jitbench/run.sh`-style, core 19, minimum of two
runs): optimized compile tiny 2.33, chain1000 450, loop 7.49, pressure
21.9, collatz 12.3, fp 14.9 us, 2.0 to 7.1 times faster than Cranelift
`speed`; run loop 2.61, pressure 1.29, collatz 9.01, fp 1.38 ms.

The switch's gates exposed a second baseline-tier bug, fixed with the
first (JOURNAL "Baseline C entries save callee-saved registers their calls
clobber"). A planted fault that drops the bounds clamp fails the rewritten
hardening tests at both tiers on amd64, arm64 and ppc64le.

Gates: tests (default, and the whole suite again with
`NYANJIT_INTERNAL_OPTIMIZED=ssa`), alloc-check, scratch-poison (one
timing-ratio failure of TestVariableSlotsSortScaling, an SSA pipeline test,
under load from parallel gates; it fails 5 of 120 runs alone on the
commit before the switch and 2 of 120 after),
vet (arm64, amd64, 386); the root, builder, compile, varfuzz and
scenariofuzz packages in full under QEMU on amd64, 386, riscv64, loong64
and ppc64le (compile also on power8).

## 2026-11-28 — TierOptimized keeps frames Bind accepts

Follow-up to the tier switch (TODO "386 frames and `Code.Call`"). Two 386
tests that ran through `Code.Call` at TierOptimized before the switch failed
there after it: the engine's frame was 336 bytes, over the 240 bytes Bind
accepts for a goroutine-stack entry on 386, where the SSA pipeline's was 128
and at most 240. Lower succeeded, so the switch's fallback (engine errors)
never ran.

Why the engine's frames are larger, counted per allocation site:
- TestVarEdgeAcrossForeignCall: 24 slots are entry-state slots of label
  parameters (four blocks of 15 parameters), 16 block-local spills. Entry
  slots are never shared between blocks.
- TestNarrowMemoryDataPressure: 39 block-local spill slots, 40 values live
  at once. 386 engine slots are 8 bytes for every value, so 34 or more
  spilled 32-bit values cannot fit in 240 bytes whatever the sharing.

Decision: at TierOptimized, an entry for a goroutine stack (any context but
ContextForeign and ContextExternal) whose engine frame and call space exceed
Bind's limit (640 bytes, 240 on 386; the README's stack paragraph) is
lowered again by the SSA pipeline, and the SSA unit is taken when its frame
fits; otherwise the engine's unit stays. Under the allocation checker a
check failure of the retry is returned.

Rejected:
- 4-byte 386 slots for narrow values. That alone fits both tests (40 slots
  of 4 bytes), but "engine slots are 8 bytes on every target" is an engine
  invariant that stack areas, Templates, the allocation checker, x87
  scratch and the XMM spill widths rely on (TODO).
- Sharing entry-state slots of block-local parameters between blocks: it
  does not fit the second test.
- Taking the SSA unit whenever the engine's frame is over the limit (the
  first version): 4,536 corpus rows changed, mostly to SSA units whose
  frames do not fit either, for no gain and the SSA pipeline's compile
  time.

Effect: the scenario corpus listings change in 176 rows of the six targets
(arm64 51, amd64 14, 386 13, riscv64 33, ppc64le 43, loong64 22): the
scaling workloads (pressure/2000, many-vars/500 and 2000, 386 loops/2000
and 8000) and Go-managed `calls+vars+big` programs. Every changed row equals
the same tree's listing with `NYANJIT_INTERNAL_OPTIMIZED=ssa`, except that
the hardened ones differ in blinding constants only: the harness seeds
crypto/rand per row, and the engine draws its keys first. wao is unchanged
by construction (ContextExternal only). jitbench compile time at
TierOptimized is unchanged (core 19, ABBA: tiny 2.27-2.42 against
2.30-2.44 us, loop and collatz overlapping).

Tests: `TestOptimizedGoroutineStackFrameFallsBack` (raw-IR 32-bit loads, all
live, cross-lowered for 386): a 40-load function at TierOptimized fits 240
bytes where the engine's frame does not, stays on the engine in
ContextForeign, and 8- and 200-load functions keep the engine's listing (200
fits neither). Planted faults: no fallback fails the 40-load case; taking
the SSA unit without its frame check fails the 200-load case. The two
tests' SSA opt-ins are removed and both pass on 386 under QEMU.

Gates: tests, alloc-check, scratch-poison, vet (arm64, amd64, 386); the
root and compile packages in full under QEMU on amd64, 386, riscv64,
loong64 and ppc64le.

## 2026-11-29 — TierOptimized Streams lower with the engine as segments arrive

Follow-up to the tier switch (TODO "Streams at TierOptimized still record
for the SSA pipeline"). A TierOptimized Stream recorded its segments,
sealed the program at Unit and called Lower, which split the program into
segments again for the engine. Profile of jitbench chain1000 at that tier:
building the program from the recording 16%, ir validation 15%,
re-splitting and re-lowering in Lower 7%, recording 10%.

Decision: at TierOptimized a Stream feeds each segment to the engine (with
`wholeProgram` set, so vector operations refuse instead of scalarizing) and
to the recorder. An engine error drops the engine and recording goes on.
Unit seals the recording first, whose errors are the ones Lower's callers
saw, then takes the engine's unit when Lower would keep it (no engine
error, frame within Bind's limit), with the sealed program bound to the
Func's constants for RegisterScopes; otherwise it calls Lower on the sealed
program, as before. The recorder hands tables of 64 KiB or more to the
program and copies smaller ones, which stay pooled.

Rejected:
- Skipping the whole-program validation (the first version, 0.70x chain1000
  and 0.83x tiny). A mutation differential (workloads and irconform, 40
  mutations each, arm64, amd64 and 386; 328,410 streams) found 81,095 that
  the old path rejected and the engine lowered. Sealing stays until the
  engine checks what sealing does (TODO).
- Keeping the recording in the unit and sealing it on the first
  RegisterScopes: it costs the pool, so every Stream regrows its tables.
- Handing every table to the program: pressure, collatz and fp 3-5% slower
  than before, the pool losing small tables. Copying every table: chain1000
  unchanged. The 64 KiB threshold keeps both gains. A taken table keeps its
  unused growth capacity, which the unit then retains where the old copy
  was exact: none for a function of one segment, up to about two thirds of
  the table at 64 KiB for one of many segments, less for larger tables.

Effect: jitbench compile at TierOptimized, core 19, ABBA against HEAD:
tiny 0.88x, chain100 0.89x, chain1000 0.86x, loop 0.94x, pressure 0.97x,
collatz 0.95x, fp 0.97x; TierBaseline unchanged. Final run: tiny 2.07,
chain1000 391, loop 6.93, pressure 21.2, collatz 11.6, fp 14.2 us (2.1 to
8.1 times faster than Cranelift `speed`; 1.3 to 1.9 times TierBaseline).
What is left over TierBaseline is validation (21% of chain1000, 11% of
collatz) and recording (20%, 5%).

Equivalence: the mutation differential gives byte-identical outcomes
against HEAD (errors, listing hashes, frame sizes, RegisterScopes) for all
328,410 streams; every workload built through a bound Builder at both sizes
on all six targets equals Finish+Lower in listing, report, RegisterScopes
and errors (192 of 192, including the vector and frame fallbacks).

Findings outside this change, in TODO:
- TierBaseline Streams lower 114,511 of the 213,619 mutated streams that
  sealing rejects (99,523 with a value in an unused field, 14,988 breaking
  a rule), though the Stream documentation says they are checked.
- The arm64 and amd64 engines panic on valid programs at both tiers: a
  value of an overflow test the engine fuses into its branch (a 64-bit
  multiply's high product or sign word, an add's or sub's XOR or AND) that
  a successor also uses ("value 3 has no location"). HEAD's Lower panics
  on them too.

Tests: `TestStreamOptimizedValidatesAsLower` (an operand on OpParam and an
undefined result are validation errors at Unit on arm64, amd64 and 386);
`TestStreamOptimizedMatchesLower` also on 386 (2,670 programs). Planted
faults: returning the engine's unit before sealing fails the first;
dropping the frame check fails the second (amd64 label-chain-40); not
falling back after an engine error fails the second (vector programs).

Gates: tests, scratch-poison and vet (arm64, amd64, 386); alloc-check
except TestVariableSlotsSortScaling, the known timing flake, which passes
3 of 3 alone; the root and compile packages in full under QEMU on amd64,
386, riscv64, loong64 and ppc64le.

## 2026-11-29 — A fused overflow test's values used elsewhere keep their code

Found by the Builder-streaming round's mutation differential (TODO). On
arm64 and amd64 the baseline engine fuses Builder.Overflow's shape into the
branch: markOverflowLeaves makes the test's values rfFlagOnly, and nextUses
emits no code for one whose only use is at the terminator. But edge
arguments are used at the terminator too, and so are the other leaves of
the predicate: a value the test reads that a successor also uses (as a
block argument, or by dominance, which threading turns into one) or that
another leaf compares lost its code, and the edge or the leaf panicked
("baseline: value 3 has no location"). Both tiers, HEAD's `compile.Lower`
included; the values are an OpMul's high product and sign word (amd64), and
an OpAdd's or OpSub's XORs, AND and 32-bit sign extension (both). Raw IR
only: the Builder does not share the values of its Overflow expansion, and
no `opt` pass merges equal values. No test layer caught it: the flag-branch
tests and irconform build through the Builder, and the scenario and
listing corpora never use these values elsewhere.

Fix: markOverflowLeaves, which runs after the edge arguments' uses and
live-out marks, marks a value only when it has no use yet and no other leaf
of the predicate reads it. Such a value is computed as before; the branch
still reads the flags. Rejected: deciding in nextUses from the next use
alone, which cannot tell the test's own use at the terminator from an
edge's; counting uses at the terminator, which costs every block for a
shape only overflow tests have.

Effect: listings byte-identical against HEAD on all six targets, both
tiers (scenario listing harness, 37,886 rows each); compile time unchanged
by construction (the check runs only for a fused overflow leaf).

Tests: `TestBaselineOverflowValueUses` (96 raw-IR programs: each value of
each shape, passed as a block argument, by dominance or to a second leaf,
under Not or not; lowered on arm64 and amd64 at both tiers) and
`TestBaselineOverflowValueUsesRun` (the same against the IR interpreter).
Planted faults: the fix reverted (280 of 384 lowerings panic), the
other-leaf check dropped (120), the use check dropped (160); the run test
fails on each.

## 2026-11-30 — TierBaseline Streams check every IR rule with Func.CheckSegments

Follow-up to TODO "The baseline engine does not check what ir.Seal
checks". The user chose engine checks over an exported ir checker, a
narrower contract or sealing at TierBaseline; when their cost came in at
1.1 to 1.5 times the compile time, not the few percent estimated, they
chose to put the checks behind a switch, `Func.CheckSegments bool`
(approved signature).

Design: `streamChecker` (compile/stream_check.go) ports ir's rules
(validateProgram, validateVariables, the control and predicate rules,
vectors, atomics, calls) to segments as they arrive. The engine calls it
for each instruction after recording it: until the engine scalarizes
vectors, the checker reads operand widths and opcodes from the engine's
records, and skips what the engine checks (operands precede their use and
are values; dominance at Unit). From the first vector on, it keeps its own
value table and checks the source code before the engine scalarizes it.
Segment, step and scope-exit rules run before the engine's terminator, so
its limits do not hide a violation; label types (as the recorder derives
them), edges, entry edges, captures and step-operand dominance are checked
at Unit. Where ir has no segments, it follows the Segment contract: a
mutable Var arrives no later than its declaring segment (ProgramSegments
lists every Var on the first segment), a scope's exit in the segment that
leaves it.

Rejected:
- A separate pass over each segment before the engine: chain 1.35x, and a
  quadratic capture check made deep-scopes 7x. Fused and linear, the
  checks cost what the table below shows.
- Always on: the cost below.
- An exported per-segment checker in ir, or recording and sealing at
  TierBaseline (1.3 to 1.9 times): see the TODO item.

Effect: TierBaseline stream compile time against HEAD (core 19, ABBA,
three rounds): without CheckSegments 0.94 to 1.02 (noise); with it calls
1.06, fp 1.08, chain 1.14, pressure 1.11, nested-loops 1.06, loops 1.30,
many-vars 1.31, scopes 1.35, deep-scopes 1.52, sha256 and vectors 1.02 to
1.05. The Var, scope and label tracking alone is 1.28 to 1.46 on the
Var-heavy workloads. Lower's listings are byte-identical on all six
targets (scenario listing harness, 37,886 rows each).

Equivalence: a mutation differential (stream corpus, two mutators, one
held out while tuning; arm64, amd64 and 386; about 110,000 streams each)
finds no stream that sealing rejects and the checked Stream accepts
(before: 43,000 per run), and none that sealing accepts and it rejects
as invalid. 190 to 360 per run are rejected with ErrUnsupported or a
backend limit first: the engine meets a gap before the checker reaches
the violation, which the Stream documentation now says.

Findings:
- ir.Instruction.IsVector omitted OpVShuffle, OpVExtendUnsigned and
  OpVExtendSigned, so ir.Validate checked a scalar-typed one as a scalar
  operation and accepted it, and both tiers then rejected it as invalid.
  Fixed; the ir tests built these operations from vector inputs only,
  whose scalar use another rule rejects, so none saw it. The mutation
  differential did.
- The baseline vector path rejected valid programs whose vector Vars ride
  on the first segment (ProgramSegments) with ErrInvalidFunction; it now
  returns ErrUnsupported, as for its other gaps.
- The unbound labels a TierBaseline Stream accepted were unreferenced
  gaps in the label numbering: a jump to an unbound label is rejected
  already.

Tests: `TestStreamCheckSegmentsMatchesSeal` (the differential, four
mutations of each kind per program, arm64 and 386, 2.2 s; one in -short),
`TestStreamCheckSegmentsCaptures` (every earlier value as a capture's
initial value, with its scope entry's Args), `TestStreamVectorVarListedEarly`,
and scalar-typed shuffles and extends in the ir validation tests (they
fail with the IsVector fix reverted). Three hand-written stream test
segments gained the `Step.Arity` sealing requires. Planted faults: an
unused-Args rule, the edge-type rule and the Var access-shape rule
dropped each fail the differential test; the capture-type rule dropped
fails only the captures test, which needed a narrow earlier value to
reach it.

## 2026-11-30 — TierOptimized Streams check with the engine's checker instead of sealing

Follow-up to the CheckSegments round (TODO "`Func.CheckSegments` costs
..."). A TierOptimized Stream lowered with the engine as segments arrived
but sealed its recording at Unit, which validates it as a whole: 21% of
chain1000's compile time.

Decision: while the engine lowers a TierOptimized Stream's segments, the
stream checker runs with it, as for a TierBaseline Stream with
CheckSegments. If the engine refuses the function (vectors, a limit, a
gap), the checker goes with it and the recording is sealed as before. A
checker error is the Stream's (streamChecker.err tells it from the
engine's). At Unit, when the checker and the engine finish, the engine's
unit keeps the recording unsealed, for RegisterScopes, which seals and
validates it when called, binding Func.Constants first (unit.baseline
constants) as Lower binds before lowering. A unit Lower would not keep on
the engine lowers from the sealed recording.

Rejected: binding the constants at Unit, as before (bindSymbols validates
an unsealed program, which would put the cost back for functions with
constants).

Effect: TierOptimized compile time, core 19, ABBA against HEAD: jitbench
tiny 0.99, chain100 0.91, chain1000 0.91, loop 0.94, pressure 0.95,
collatz 0.98, fp 0.95; TierBaseline unchanged (0.99 to 1.01). Streams of
the workloads (arm64): 0.81 to 0.98 for scalar code (scopes 0.81,
deep-scopes 0.82, pressure 0.84, chain 0.89, many-vars 0.93, loops 0.96),
1.00 to 1.02 for vector code, which still seals. The README's optimized
compile column is scaled by these ratios (tiny 2.06, chain1000 355, loop
6.54, pressure 20.1, collatz 11.4, fp 13.5 us).

Equivalence: the 2026-11-29 mutation differential (stream corpus, both
mutators, 40 per program, arm64, amd64 and 386; 328,410 TierOptimized
streams) gives HEAD's outcome for every stream: identical listing hashes,
frame sizes and RegisterScopes for those lowered, and the same error class
(the checker's messages differ from ir's) for those rejected.

Tests: `TestStreamCheckSegmentsMatchesSeal` now also runs at TierOptimized
(arm64), `TestStreamOptimizedRegisterScopesBindConstants`, and
`TestStreamOptimizedValidatesAsLower` accepts the rejection at Segment.
Planted fault: skipping the checker's Unit checks fails the differential
test at TierOptimized. Skipping the constant binding fails no test:
these programs' register scopes do not depend on the bound values (tried
0, 3, 2^47-1 and 2^64-9); the binding stays for equivalence with Lower.

## 2026-11-30 — Baseline compares take negative 64-bit constants, and narrow call results skip unobserved extensions

wao measured main (8c53247) against a5d0935: memory -25%, vector -5.6%,
compile 3x faster (1.34 s to 0.44 s for bench.wasm), calls +2% from fib
(f24). Two of its four f24 causes are fixed here, both gaps the baseline
engine had against the SSA pipeline since TierOptimized moved to it:
- wao's poll compares the stack pointer with a 64-bit constant of -1314.
  branchCompare took a constant operand as an immediate only up to 4095,
  so arm64 built it in X17 (`movn; cmp`) at all 3,398 poll sites of
  bench.wasm, where the SSA pipeline used `cmn #1314`. A 64-bit constant of
  -4095 to -1 is now an immediate (CMN on arm64, a sign-extended imm32 on
  amd64; the other targets already compare predicate immediates in that
  range), outside Harden. A 32-bit constant with the same low bits is a
  large positive register image and still is not.
- A 32-bit C or Go call or syscall result was zero-extended in place
  after every call (`ubfx #0,#32`, `mov eax, eax`): bench.wasm has 7,572
  with the SSA pipeline's rule (5232ca5) and 9,915 without. On arm64 and
  amd64 the engine now skips it when every use, all in the call's block,
  reads only the low 32 bits: 32-bit add, sub, mul, and, or and xor with
  register operands, whose W forms (amd64: 32-bit forms and LEA) write
  zero-extended results, and native-order stores of at most 32 bits.
  Constant operands (immediate and scaled forms), address folds,
  flags-only and deferred uses, terminator uses and live-out values keep
  it: everything else reads narrow values as zero-extended registers.

Rejected: porting 5232ca5's whole list (signed narrow compares, 32-bit
unsigned and equality compares, casts down, cbz/cbnz): the engine compares
64-bit register images (pkCmp is an X-form CMP), so compares would need
W-form compare records first.

Effect: the scenario listing harness changes 6 of 37,886 rows on arm64,
amd64, 386, riscv64 and loong64 (none on ppc64le), all
`conf/syscall/errno` (`movn X17, #0xffe; cmp X0, X17` becomes
`cmn X0, #4095`); no row changes between compiling and failing. The
corpus has no 32-bit call result with only such uses. Not measured on wao
here; wao will remeasure calls.

Tests: `TestBaselineCompareNegativeConstant` (arm64 and amd64 listings at
both tiers; the baseline tier, since a refusal falls back to the SSA
pipeline at TierOptimized) and `TestBaselineCompareNegativeConstantRun`
(the same constants, 64- and 32-bit, six conditions, against the IR
interpreter at the baseline tier), `TestBaselineNarrowCallResultUses`
(extension dropped before add, and, or and a store, kept before a widening
cast and a constant operand; fails 16 times at HEAD). Planted faults:
dropping every 32-bit extension fails TestNarrowCallResult and three more
narrow-result tests, whose callees leave the upper bits set; taking 32-bit
constants just below 2^32 as immediates passed every test at TierOptimized
(the engine refuses the encoding and the SSA pipeline lowers it) until the
new tests ran at the baseline tier.


## 2026-11-30 — Baseline engine: native 128-bit vector pieces on arm64, amd64 and loong64

Phase 1 step 1 of native vectors for Wasm SIMD (TODO "Native vectors for
Wasm SIMD"; the user asked to start it). The baseline engine had no value
wider than 64 bits and scalarized every vector lane by lane; the SSA
pipeline lowered vectors natively only in straight-line programs without
Vars, so no vector in a Wasm function was native at either tier.

Design: the legalizer gains an engine mode (legalizeVectorsFor, engine
set) in which a 128-bit piece is native only for what the engine encodes
(baselineNativeVector): VLoad, VStore, VZero, VSplat, VExtract, VInsert
and VInsertZero, Add, Sub, And, Or, Xor, Mul where the encoders have it,
and immediate shifts and rotations of 32-bit lanes; the rest goes lane by
lane, joined to the pieces by extracts and inserts. The engine records a
piece as a vector record, one of its own opcodes (bOpVLoad ... bOpVShift),
so each has its shape in baselineShapes: 128 bits wide, in the FP bank,
lane width in bRec.lane. Records spill to 16-byte slot pairs (vectorSlot;
on arm64 at an offset that is a multiple of 16, as STR Q scales it) from
their own pool, move, spill and reload through the target's vector encoder
(machine.OpVectorMove, OpVectorSpill, OpVectorReload), and encode through
it (pkVector, machine.OpVector). A vector live after a call waits in
memory: no register keeps all 128 bits across a call (arm64's V8-V15 keep
the low 64). On amd64, whose encoder is two-address, a destination that
holds the second operand swaps commutative operands or copies the operand
to XMM0; on arm64, an in-place rotation rotates a copy in V31, since the
encoder's in-place form takes V30, which the engine allocates.

loong64 (with LSX, an optional extension of LA64 v1.0) followed in the
same round, as the user asked before ppc64le: its encoder is three-address
and keeps vr0-vr2 for its expansions, which the engine never allocates
(f3-f31; F2 is its scratch), and C preserves only the low 64 bits of
f24-f31, which the call rule above covers. Its native set is wider: shifts
and rotations by a constant of every lane width, arithmetic right shifts,
multiplies and inserts of every width.

Scope of this step: Lower at TierBaseline, arm64, amd64 and loong64,
programs without control flow or Vars, outside Harden and the allocation
checker (TODO). TierOptimized keeps such programs on the SSA pipeline, whose
native set is wider; Streams keep scalarizing.

Rejected:
- Engine-native vectors for control programs in the same step: a native
  piece crossing a block cannot be scalarized after the fact in a Stream,
  and label parameters, Vars and edges all need 128-bit support first
  (step 2).
- Recording vector pieces with their IR opcodes: baselineShapes, use
  linking and lowering index shapes by opcode, so a vector Add would take
  the scalar Add's shape (and lowerSimple).
- The engine subset without shifts: the vectors workload, 3,000 rotations
  among 6,000 native adds and xors, grew from 144,336 to 180,016 code
  bytes, since every rotation unpacked and repacked its vector.

Effect (arm64, TierBaseline, core 19): sha256-simd 100,972 to 16,520 code
bytes and 3.27 to 1.22 ms to lower; the vectors workload 144,336 to 48,016
bytes and 3.61 to 2.34 ms. 719 of irconform's 856 vector programs use
native pieces at TierBaseline on both targets (2,139 native operations on
arm64, 2,291 on loong64 with LSX), none before. The scenario listing harness changes only
TierBaseline rows of vector programs on arm64 and amd64 (3,610 of 37,886
each: 3,595 irconform vector cases, the vectors and sha256-simd workloads),
none between compiling and failing; 386, riscv64, ppc64le and loong64 are
byte-identical (the harness's loong64 profile has no LSX; QEMU's does, and
runs the native code).

Bug found on the way: e.instruction writes a pooled record field by field
and did not clear the new lane field, so a scalar record at a position an
earlier function used for a vector was lowered as a vector (float-entry
and folded-narrow tests failed in some runs, depending on what the pooled
engine had lowered before). Fixed by clearing it and by telling vector
records apart by opcode, not by lane.

Tests: irconform's TestConformance at tier-baseline (2,652 cases, host and
amd64 and loong64 under QEMU), TestBaselineNativeVectorsReportNative
(native on arm64, amd64 and loong64 with LSX, scalar elsewhere and under
the allocation checker),
TestBaselineEngineReuseAfterVectors (fails with the lane leak and lane
dispatch), TestBaselineNativeVectorPressure (8 to 40 live vectors while
one is rotated, shifted or subtracted in place, against the IR
interpreter, also on loong64; without arm64's V31 copy, 24 results are
wrong).


## 2026-11-30 — The vector register file is 64 ordinals; ppc64 names V0-V31

The first step of ppc64le vectors (TODO "Native vectors for Wasm SIMD"):
VMX integer lane operations take only v0-v31, which are VSR32-63, but the
backend's vector file was 32 ordinals, which ppc64 names F0-F31 (the FPRs,
VSR0-31). The user approved widening the file (2026-11-30):
backend.IsVectorRegister covers 64 to 127 and backend.VectorRegister takes
numbers below 64, with unchanged signatures; a target rejects the numbers
past its own file. On ppc64, VectorRegister(32+n) is vn, named Vn. No form
takes one yet; the float forms reject them.

Rejected (presented with the proposal):
- reusing VectorRegister(0..31) for both F and V on ppc64: one ordinal
  would name two physical registers, so reports and allocation go wrong;
- a ppc64-only range outside the vector file: every generic classifier
  (machine.FloatWrites, regalloc banks, FP clobber reports) would read V
  registers as general ones, and it adds exported identifiers;
- moving ppc64 floats onto VSX scalar instructions in VSR32-63: it rewrites
  working float code, and the ABI passes floats in the FPRs.

Audit: every target's register validators already bound vector numbers by
their own tables, so all 984 vector operands of the documented forms that
assemble are still rejected when renumbered into VectorRegister(32..63)
(new TestDocumentedFormsRejectUpperVectors: amd64 228, arm64 186, i386 211,
loong64 201, riscv64 87, ppc64 71). TestSizeAgreesWithEncoding found the
one path that did not: arm64's PhysicalSize sized an FP OpConst (FMOV
#imm8) before validation and returned 4 bytes for VectorRegister(32..46),
which the encoder rejects; it now checks the register first. Planted
faults: arm64's vector validator without its bound fails both tests; the
size path without its check fails the size agreement test.

Gates: backend, compile and root packages.


## 2026-11-30 — ppc64le VSX/VMX forms and native vectors in the baseline engine

The second step of ppc64le vectors, after the register model ("The vector
register file is 64 ordinals"). The user approved the first VSX/VMX forms
batch on 2026-11-30 (after the reinterpret discussion): loads and stores,
moves, spills and reloads, zero, splat, lane extract and insert, add, sub,
and, or, xor at every width, multiplies of 16- and 32-bit lanes (64-bit on
POWER10), every shift and rotation by a constant, and every compare.

Encoder (backend/target/ppc64/vector.go): seven unexported concrete
opcodes (VX, VA, VC, VSX X, XX3, XX2, DQ forms) with the extended opcode in
Imm, plus rldimi; no exported identifier, since the baseline target reaches
them through Emitter.Expand and ByteAssembler.Visit. v0/v1 are expansion
temporaries and are rejected as operands, as are r0, r11 and r12. Lane
order: a register holds a vector in memory order, so doubleword 1 holds
bytes 0-7; POWER8 little-endian lxvd2x/stxvd2x swap doublewords and add an
xxswapd, POWER9 uses lxvx/stxvx and lxv/stxv for aligned slots, mfvsrld for
doubleword 1. Shift counts are splatted with vspltis* (counts 16..31 as
SIM-32, since VMX reads the low bits) or mtvsrd+xxpermdi for 64-bit lanes.
Every word the expansions produce (125 distinct, POWER8-10) matches GNU as
2.44 for -mpower10 -mlittle-endian. FORMS.md documents 63 rows;
TestDocumentedForms' row prefix now accepts CPU=power9 as well as
CPU=power10 (formRow.ppcLevel replaces power10). Writing the rows found
that the expansions used v0 as a temporary without rejecting it as an
operand (a 16-bit multiply or a shift whose source was v0 would read the
zeroed or splatted temporary); vmxNumber now rejects v0 and v1.

Engine: ppc64le joins arm64, amd64 and loong64 at TierBaseline under the
default vector policy (engineVSX). Decisions:
- VectorInfo, VectorsRequire and the optimized tier are unchanged: the SSA
  pipeline has no ppc64 vector homes, so reporting VSX there would hand it
  native pieces it cannot allocate. The legalizer is native for ppc64le in
  engine mode only and classifies its pieces itself (ppc64VectorLowering).
- A vector of bank register n lives in vn, not fn (ppc64VMX renames the
  operands at encoding). Rejected: mapping vectors onto VSR0-31 (the FPRs),
  which VMX integer instructions cannot address. Since C callees preserve
  v20-v31 in full while the bank saves only the FPR views, vectors take
  bank registers 3-19 only (baselineModel.vectorLock, added to def and use).
- The report adds the VMX names (V0, V1 and Vn) to ClobberedFPRegisters;
  the FPR names of the same bank registers stay, conservatively.
- Vector slots start at even slots, so POWER9 spills use stxv/lxv.

Tests: TestBaselinePPC64VectorsAvoidSavedVMX (4 to 40 live vectors at
POWER8/9/10: no v20-v31 in the listing, VMX names in the report);
TestBaselineNativeVectorsReportNative and TestBaselineNativeVectorPressure
now cover ppc64le. Planted faults: without the lock, 120 failure lines;
without the report names, 36; irconform's tier-baseline corpus under QEMU
catches the doubleword swapped in extract and insert (409 of 2,652 cases
fail at POWER9) and a POWER8 store without its xxswapd (493 fail).

Results (ppc64le TierBaseline, cross-compiled on the host, core 19,
GOMAXPROCS=1, ABBA twice): sha256-simd code 125,716 -> 22,152 bytes and
Lower 4.14 -> 1.52 ms; the vectors workload 192,504 -> 48,024 bytes and
4.55 -> 4.12 ms. The first measurement had the vectors workload at 5.8 ms:
vectorLaneXO built a map literal per call, the encoder's name tables were
maps, and ppc64EmitterFor resolved the CPU profile for every vector
instruction (ppcLevel). Switches and an emitter cached per function
(baselineEmitState.ppc) removed it, with byte-identical listings. 719 of
856 irconform vector programs now have native pieces on ppc64le (0
before), as on the other three targets. The listing harness changes only
ppc64le TierBaseline vector rows (3,610, no status changes); the five other
targets are byte-identical.

Gates: host suites (root, compile, builder, ir, instrument, backend), the
allocation-checker and poison builds, vet for six targets; under QEMU, the
root, compile and irconform packages for ppc64le with guest POWER8, POWER9
and POWER10.


## 2026-11-30 — ppc64le vector follow-ups: vmulld, and TierOptimized on the engine

Follow-ups of "ppc64le VSX/VMX forms and native vectors in the baseline
engine", at the user's request.

- POWER10 64-bit lane multiplies: baselineNativeVector takes a power10 flag
  (the legalizer's, set in engine mode from ppcLevel), so the engine emits
  vmulld on POWER10 and scalarizes it before; the report classifies it
  Native. TestBaselinePPC64VectorMultiply; planted fault (the flag
  ignored) caught.
- TierOptimized on ppc64le: its SSA pipeline has no ppc64 vector homes.
  Giving it some was rejected for now: the SSA allocators treat Float and
  Vector values as one register list at dozens of sites (online allocator,
  control edges, the allocation checker), and ppc64 needs disjoint FPR and
  VMX subsets. Instead lowerBaseline keeps a ppc64le vector program on the
  engine at TierOptimized when the legalizer gives it at least one native
  piece; other vector programs, and any the engine refuses, still take the
  SSA pipeline. Without that condition 120 programs with no native piece
  (broadcasts and other lane moves) moved from SSA's scalar code to the
  engine's for no gain. Results (cross-compiled, core 19, ABBA twice):
  sha256-simd 140,504 -> 22,152 bytes and 24.2 -> 1.52 ms; the vectors
  workload 192,520 -> 48,024 bytes and 201 -> 4.1 ms. 719 of 856 irconform
  vector programs have native pieces at TierOptimized (0 before). The
  listing harness changes exactly the 3,610 ppc64le TierOptimized rows
  whose TierBaseline rows the previous round changed, each now with the
  same code at both tiers; the other targets are byte-identical.
  TestBaselineNativeVectorsReportNative covers both tiers; planted fault
  (the routing removed) caught.
- Engine compares deferred to API batch A: nothing consumes a native mask
  on ppc64le (no MaskBits form; batch A's MaskVector and SelectLanes are
  the first consumers), the engine has no mask records on any target, and
  arm64's MaskBits clobbers V30, which the engine allocates. Checked on the
  way: the legalizer makes a compare native only as one 16-lane piece,
  whose only consumer is a native MaskBits, so native all-ones mask lanes
  never meet the scalarizer's 0/1 lanes.

- VectorInfo and VectorsRequire on ppc64le (approved by the user,
  2026-11-30; behavior only, no signature changes): VectorInfo reports
  Features ["vsx"] and PreferredBits 128, and Lowering answers with the
  engine's pieces (ppc64InfoLowering: Native, Expanded or Split, compares
  and lane moves Scalarized). VectorsRequire("vsx") is accepted on ppc64le
  and enables the engine's VSX like VectorsAuto; VectorsOff still
  scalarizes. The legalizer's native rule is shared with the capacity test
  (legalizerNative): VSX is native in engine mode only.
  TestSIMDShiftQueriesAndReports pinned ppc64le queries to Scalarized and
  compared them with the SSA pipeline's own report; on ppc64le it now
  expects Expanded from VectorInfo and Scalarized from that report, and
  TestPPC64VectorInfo compares VectorInfo with Lower's report at both tiers
  and three policies. Planted faults (no VSX feature, VectorsRequire
  rejecting it, VSX native in SSA mode) are each caught.

Gates: host suites (all packages, backend), the allocation-checker and
poison builds, vet for six targets; under QEMU, root, compile and irconform
for ppc64le at POWER8, POWER9 and POWER10.


## 2026-11-30 — Baseline engine: native vectors across blocks, in label parameters and in Vars

Step 2 of the native-vector plan (TODO "Native vectors for Wasm SIMD", wao's
item (a)), first milestone: compile.Lower. No API.

Design: in engine mode the legalizer keeps a vector of whole 128-bit pieces
as pieces everywhere (vectorLegalizer.pieceType): a vector label parameter
becomes one 128-bit parameter per piece (Control.ParamTypes typed, kept
nil when no piece exists so other programs are unchanged), a vector Var one
Var per piece, and label arguments, Var initial values and scope captures
use the pieces (vectorLegalizer.parts). In native mode every vector value
already has pieces: scalarized results are repacked with OpVZero and lane
inserts. The engine records vector label parameters, Gets and Sets as the
ordinary operations at 128 bits in the FP bank (vectorPlain), and a vector
Var as one 128-bit part. Rejected: passing vector label parameters and
Vars always through memory, which is simpler but loses the loop-carried
register (the accumulator of a loop stays in V4 across the back edge).

Engine changes for 128-bit values outside a block: isVector covers Var-part
pseudo values; vector parts are never pinned (no register keeps a vector
across calls; the entry states still carry them in registers); entry
locations and Var homes take 16-byte slot pairs (pickLocation,
varHomeOf); slot-to-slot copies move two words (copySlot); move cycles
with a vector break through a 16-byte slot, not the FP scratch (ppc64le's
is an FPR); Get copies and Set occupant moves carry the width; ppc64le
entry states keep vectors out of v20-v31.

Routing: TierOptimized keeps a vector program on the engine when it has
control flow or Vars (the SSA pipeline scalarizes vectors there on every
target) or is on ppc64le, and the engine has a native piece for it.

Bug found by the new random test before landing: vacate moved a Var home's
occupant to an 8-byte pool slot with a one-word copy, which for a vector
gave a misaligned slot (an arm64 encoding error) and a torn copy.

Tests: TestBaselineVectorLoops (loop-carried Var and pre-loop vectors,
1-20 live, five types, both tiers, against irinterp);
TestBaselineVectorControlRandom (240 seeds: loops, diamonds, swaps, Gets
read after their Var changes, 30+ live vectors, calls to a nyanjit-compiled
C function that keeps 30 vectors live, against the same program with
VectorsOff). Planted faults on arm64: one-word slot copies, raw-width cycle
moves, pinned vector parts, 8-byte Var homes and the vacate bug are caught;
a raw-width Get copy changes no code for these programs (vectors never take
that copy path) and stays defensive. The first generator caught only three
of five faults (no clobbering callee, too few live vectors for slot
parameters), so the callee and the shapes were added.

Results: irconform's 17 control-program vector cases are now native on
arm64, amd64 and ppc64le (736 of 856 vector programs in all). The listing
harness changes exactly those 17 programs (170 rows per target, both
tiers, no status changes) on amd64, arm64 and ppc64le; 386, riscv64 and
loong64 (no LSX in its default profile) are byte-identical. A loop of four
vector operations and a rotate (arm64, 1,000 iterations): 4x32 3.68 us
native against 4.71 us by lanes at TierBaseline (5.84 us at TierOptimized
by lanes); 16x8 17.3 us against 29.8 us, still dominated by the byte
rotate, which has no native form yet.

Gates (milestone): host suites, allocation-checker and poison builds, vet;
under QEMU the compile package's vector tests and irconform on amd64,
ppc64le (POWER8 and POWER10) and loong64 (guest LSX).


## 2026-11-30 — Vector API batch A: reinterpret, float lanes, masks, narrowing, min and max

Implements the batch the user approved on 2026-11-30 (TODO "Native vectors
for Wasm SIMD", wao's items (b) to (e) in part). New opcodes after OpFence:
OpVReinterpret, OpFMin, OpFMax, OpVFCompare, OpVMaskVector,
OpVNarrowSigned, OpVNarrowUnsigned, OpMinSigned, OpMinUnsigned,
OpMaxSigned, OpMaxUnsigned. OpFAdd/FSub/FMul/FDiv/FSqrt and the four
integer conversions take vectors (lane-wise, conversions at their own lane
width), and OpSelect takes a mask with two vectors. Builder (both
packages): Reinterpret, FMin, FMax, VFCompare, MaskVector, SelectLanes,
NarrowLanesSigned, NarrowLanesUnsigned, WidenHalfLanes,
WidenHalfLanesSigned (the existing extend with a half selector, no new
opcode), MinSigned, MinUnsigned, MaxSigned, MaxUnsigned; FAdd..FSqrt and
the conversions accept vectors.

Design: every new operation is correct on every target before any is
native. The legalizer expands each one lane by lane into existing scalar
operations (compile/vector_batch_a.go), and scalar FMin, FMax and the
minimum and maximum take the same expansion: they count as vector
operations for routing (batchAScalar in programHasVectors, the engine's
divert and the legalizer's entry), so a whole program, a Stream segment
and the SSA pipeline all expand them, and no backend implements them.
Rejected: lowering scalar FMin/FMax and min/max in each backend (twelve
encoders and two allocators for operations wao uses on vectors). FMin and
FMax: the ordered smaller or larger operand; of equal ones their bits ORed
or ANDed, which orders -0 below +0; and a + b, a quiet NaN, when
unordered. Saturating narrow clamps with two signed compares. Reinterpret
regroups lanes through 64-bit words. In the baseline engine Reinterpret is
native: an engine copy whose uses read through, so it costs no
instruction (a loop of f32x4 add and u8x16 xor through two reinterprets is
an add and an eor on the same registers).

Bug class found while testing: a native mask (the SSA pipeline's 16x8
equality compare) has no lanes to extract, and before this batch only
OpVMaskBits consumed masks. With MaskVector and mask Select, a native
compare feeding a scalarized consumer produced an invalid legalized
program; the compare is now native only when every use is OpVMaskBits
(onlyMaskBits). irconform caught it at TierOptimized (16x8 eq cases).
The Stream checker's own field table (checkFieldRules) also needed the
new operands; TestStreamCheckSegmentsMatchesSeal caught it.

Tests: irinterp semantics; irconform batch A cases (scalar FMin/FMax over
the float value set, min/max at every width, and per vector type: min,
max, reinterpret to each same-width type, mask vector and mask select by
three conditions, both narrows on full-range and small lanes, float
arithmetic, square root, every float condition on plain and NaN lanes,
which lanes of a NaN minimum are NaNs, and the conversions with
saturation); TestBatchALoop (wao's hot shapes in a loop through the Builder
at both tiers, native and VectorsOff, against irinterp);
TestBatchABuilderRejects. Planted faults: FMin's equal case ANDed (30
failing conformance cases), unsigned min compared signed (100), the
unsigned narrow clamped to the signed range (40), a reinterpret shift off
by one (30), compares native regardless of consumers (4), VFCompare's
condition negated (560).

Listing harness: every existing row is byte-identical on all six targets;
the new cases add 3,336 rows per target, all lowered.

Gates (milestone): host suites, allocation-checker and poison builds, vet
on six targets; under QEMU the conformance corpus and the compile
package's vector tests on amd64, 386, riscv64, ppc64le (POWER8, POWER10)
and loong64.


## 2026-11-30 — Baseline engine: vector constants, shuffles and widening extends

Roadmap item after batch A (TODO "Native vectors for Wasm SIMD": wao's
static counts put constants at 592 and shuffles at 128 of 2,951 SIMD
instructions). No API and no new FORMS rows.

- Constants: a bOpVConst record keeps its 16 bytes in the engine's
  vconsts table and lowers to the existing 128-bit OpLiteralLoad;
  collectLiterals gives it two pool entries at an even index (the pool is
  16-byte aligned) and shares equal constants. arm64 and amd64 only, the
  engines with a literal pool; loong64 and ppc64le still build constants
  lane by lane (ppc64 has no 128-bit literal form).
- Shuffles: a bOpVShuffle record keeps its lane indices, as the encoders
  take them (shuffleImmediates), in vshuffles. NEON's general shuffles
  build their index table in V30 and V31; V31 is the engine's scratch, and
  a function with a native arm64 shuffle drops V30 from allocation
  (rejected: evicting V30 around each shuffle, which the engine has no
  per-record clobber mechanism for). amd64's XMM0 temporary is the engine
  scratch and loong64's vr0-vr2 are reserved already.
- Widening extends reuse the one-vector-and-immediate record (bOpVShift)
  with the half in imm. The legalizer makes lane moves native in engine
  mode except on ppc64le, whose encoder has no lane-move forms (the native
  extend path returns ErrBackendLimit where the encoder refuses one).

Bug class found by the listing harness, not by the tests: a unit's
listing re-renders its records on a fresh engine, which had no shuffle
indices, so Listing panicked (index out of range) on every program with a
native shuffle (1,005 rows on arm64, 760 on amd64). The unit now keeps
them (baselineUnit.vshuffles); TestBaselineShufflePressure lists its unit
and fails without that. The engine's size mirror
(TestAllocationCheckerDisabledProgramLayout) gains the two tables.

Tests: the random control-program generator gains constants, shuffles
(arbitrary, rotations, interleaves) and widening extends;
TestBaselineShufflePressure runs a general two-source byte shuffle with 8,
29 and 31 live vectors. Planted faults: V30 left allocatable (the
pressure test; the generator alone missed it), shuffle indices past lane 8
dropped (10 random and 46 conformance failures), the extend half ignored
(10 and 34).

Results (arm64, TierBaseline, core 19, ABBA twice): sha256-simd 16,520 ->
14,480 bytes and Lower 1.06 -> 0.87 ms; the vectors workload unchanged
(48,016 bytes). The listing harness changes TierBaseline vector programs
and the four control-program shuffle cases at both tiers on arm64 (2,145
rows) and amd64 (1,900), no status changes; 386, riscv64, ppc64le and
loong64 (no LSX in its default profile) are byte-identical.

Gates (milestone): host suites, allocation-checker and poison builds, vet
on six targets; under QEMU the conformance corpus and the compile
package's vector tests on amd64 and loong64 (guest LSX), the targets whose
code changed besides the arm64 host.


## 2026-12-01 — FORMS batch B, milestone 1: native masks in the engine on arm64

The user approved FORMS batch B on 2026-12-01
(`.agents/docs/forms-batch-b.md`): native forms for
batch A's operations and integer lanes, with native masks as vectors of
all-ones or zero lanes in the engine. First milestone, as planned: masks
and mask select, on arm64.

Encoder (backend/target/arm64/vector_masks.go): OpVCompare at every width
and BranchCondition (CMEQ, CMGT, CMGE, CMHI, CMHS with swaps; NotEqual adds
MVN); OpVFCompare for all 14 FloatConditions on 32- and 64-bit lanes
(FCMEQ, FCMGT, FCMGE with swaps; each odd condition is its even partner
and MVN; Ordered and OrderedNotEqual OR two compares through V31);
OpVMaskBits of 16-, 32- and 64-bit lanes (XTN to bytes in V31, then the
byte path); OpSelect with a mask (BSL when A is the mask, BIT when A is
the false operand, BIF when A is the true one, else MOV and BSL).
OpVector's operands gain D (the select's false operand). All 161 words the
forms produce match GNU as 2.42.

Decision: OpVMaskBits takes the mask's lane width in Imm, not Bits. The SSA
pipeline already sends Bits as the result width; reading Bits as the lane
width broke its byte masks (TestSIMDByteMask9249AndRandomMasks and three
others caught it at once). Imm 0 keeps the byte path.

Engine: compares record as the binary vector record with the condition in
imm and the input lane width; mask bits as the extract record (x =
OpVMaskBits, Imm the lane width); OpVMaskVector as a copy; a mask select
as a new three-vector record bOpVSelect (249, below bOpCopy: the engine's
opcode space for vector records is full up to the hardening records). A
function with native mask packing on arm64 drops V30 from allocation, as
for shuffles. The legalizer makes a compare native in engine mode only
when every use is a native mask consumer at its lane width (mask bits, a
mask select, mask to vector) in straight-line code, since a native mask
has no lanes to extract (nativeMaskUses); masks crossing blocks or in Vars
stay lanes. Multi-piece masks pack per piece and join.

Tests: the random control-program generator gains compares feeding mask
selects and mask vectors, float compares on reinterpreted lanes, and mask
bits; TestBaselineShufflePressure gains mask packing with 31 live vectors.
Planted faults: Less without its swap (36 conformance failures), float
negations dropped (112), BIT/BIF swapped (36), native compares regardless
of their uses (1 each: an invalid legalized program), a wrong join shift
for multi-piece mask bits (148), V30 left allocatable with mask packing
(the pressure test, after its mask case stopped building a shuffle too).

Listing harness: only arm64 changes (1,390 rows: TierBaseline compare,
float compare, mask vector and select programs, and one control program
at both tiers), no status changes; the five other targets are
byte-identical.

Gates: host suites (all packages, backend), allocation-checker and poison
builds, vet on six targets. TestVariableSlotsSortScaling failed once in the
allocation-checker build under the parallel suite and passes alone here
and on clean main (a timing ratio under load).

## 2026-12-01 — FORMS batch B, milestone 2: native masks in the engine on amd64

Second milestone of the approved FORMS batch B (forms-batch-b.md section
2), on amd64 with SSE2 only (decision 2). Builds on milestone 1 (arm64);
the engine records, the legalizer's nativeMaskUses gate and the OpVMaskBits
Imm convention are shared, so the engine change is one predicate
(baselineNativeMasks) and one lowering exception.

Encoder (backend/target/amd64/vector_masks.go): every plan reads B, C and D
and writes A and XMM0 by actual register numbers, so every aliasing of A
with the sources is correct, and an operand may be XMM0 only when the plan
does not write it. The forms:
- integer compares of 8, 16 and 32-bit lanes: PCMPEQ/PCMPGT with swaps,
  inversion through PCMPEQD XMM0, XMM0 and PXOR; unsigned conditions flip
  both sign bits with a bias built in XMM0 (PCMPEQD, PSLLW/PSLLD, and
  PACKSSWB for bytes);
- 64-bit lanes without SSE4.1/4.2: equality is PCMPEQD, PSHUFD 0xb1 and
  PAND; ordering computes d = v - u in XMM0 and takes, bitwise,
  ((v^d) & (u^d)) ^ keep or ((v^d) | (u^d)) ^ keep, keep being the operand
  A does not overwrite (AND when keep is v and the compare signed, or keep
  is u and it unsigned), then PSRAD 31 and PSHUFD 0xf5. This is "v < u has
  d's sign unless the signs differ, when it has v's (signed) or u's
  (unsigned)", rewritten so one temporary suffices; derived and checked by
  truth table, then by execution;
- equal operands make ordering conditions constant (PCMPEQD A, A or PXOR
  A, A); equality keeps its old encoding, so the SSA path's byte-equality
  listings are unchanged (a first version made equality constant too and
  changed six TierOptimized rows, one hardened, for nothing);
- float compares: CMPPS/CMPPD with predicates EQ, NEQ, LT, NLT, LE, NLE,
  ORD, UNORD, swapping for Greater and GreaterEqual; OrderedNotEqual is ORD
  in XMM0, NEQ in A and PAND, UnorderedEqual UNORD, EQ and POR;
- mask select: D ^ (B & (C ^ D)) built in XMM0, 16 to 22 bytes, any
  aliasing;
- mask bits by lane width (Imm): PMOVMSKB, MOVMSKPS, MOVMSKPD, and for
  16-bit lanes PACKSSWB in XMM0, PMOVMSKB and MOVZX.

Rejected: PAND/PANDN/POR select (same size, and its aliasing cases need
more moves); the bias for 64-bit lanes (three live values with one
temporary); a second reserved XMM (a FORMS decision change for a few
bytes). SSE4.1/4.2 rows (PCMPEQQ, PCMPGTQ, PBLENDVB) under a CPU profile
are a TODO.

Engine: the amd64 two-address rewrite in lowerVector (C moved into XMM0
when A holds C) skips compares, whose plans handle aliasing and use XMM0
themselves; with the rewrite, the plan rejects its XMM0 operand (planted
fault 3).

Checks: TestMaskForms (new, linux/amd64) executes every compare (4 widths
x 10 conditions), float compare (2 x 14), select and mask-bits form with
eight register aliasings against Go, including NaN, infinities, signed
zeros and lane boundaries. All 1,980 instructions those forms produce
decode with x/arch's x86asm to the listing text (120 differ only in
writing shift counts in decimal). FORMS rows assembled by
TestDocumentedForms.

Planted faults, each caught by the encoder test (except 3) and by the
engine-level tests under QEMU (TestBaselineVectorControlRandom, and
TestBatchALoop for 4): the 16-bit bias shifted by 14; float Greater without
its swap; the lowering exception removed (an encoding error); select
masking with C instead of B; a non-commutative compare swapped like a
commutative one; PSRLD for PSRAD in the 64-bit sign spread.

Listing harness: only amd64 changes, 1,390 rows (the same programs as
arm64's milestone: TierBaseline compare, float compare, mask vector,
select and FMin/FMax programs, and the control program with a vector Var
and label at both tiers), no status changes, no hardened rows; the five
other targets are byte-identical.

Gates: host suites (all packages), vet on six targets, allocation-checker
and poison builds; amd64 under QEMU: vector, batch A, shuffle and mask
tests of compile, irconform.

## 2026-12-01 — FORMS batch B, milestone 3: native masks in the engine on loong64

Third milestone of the approved FORMS batch B (forms-batch-b.md section
2), on loong64 with LSX. LSX is three-operand and has every condition, so
each form is one instruction (NotEqual two):
- integer compares: VSEQ, VSLT, VSLE and their .bu to .du forms, with B
  and C swapped for Greater, GreaterEqual, Above and AboveEqual; NotEqual
  adds VNOR.V;
- float compares: one quiet VFCMP.cond.S/D (ceq, cune, clt, cle, cult,
  cule, cor, cun, cne, cueq), swapped for the conditions only the
  reversed form has;
- mask select: VBITSEL.V A, D, C, B (VK's bits where VA is set);
- mask bits: VMSKLTZ.B/H/W/D into vr0 by the lane width in Imm, then
  VPICKVE2GR.WU.

Encoding check: GNU as for LoongArch could not be run here (running the
downloaded cross binutils was refused), and the Go assembler has VSEQ,
VSLT and VNOR but not VSLE, VFCMP, VBITSEL or VMSKLTZ. Instead, the match
words and operand formats were read as data from the opcode table in
binutils 2.42's libopcodes (each entry's relocated name pointer leads to
its match word): all 25 words checked agree with the encoder, and
vbitsel.v's operand order is vd, vj, vk, va. QEMU then executes every form
(TestMaskForms, new, linux/loong64: 4 widths x 10 conditions, 2 x 14 float
conditions, select, mask bits by width, seven register aliasings, against
Go), which also pins the semantics.

Bug found on the way, in the unlanded shuffle and arm64 mask rounds: the
engine's clobber report missed the temporaries outside its FP scratch
register. On arm64 a native shuffle or mask packing writes V30, which the
engine drops from allocation but did not report; on loong64 a native
shuffle writes vr0 (F0) for its index table, and mask packing does now.
lowerVector marks them used. TestBaselineVectorTemporariesReported (new)
lowers a shuffle and a mask packing on both targets and checks the
reports; with the fix removed it fails (arm64: both programs). No earlier
test compared the engine's report with the writes of its expansions;
amd64 (XMM0 is the scratch register) and ppc64le (v0 and v1 reported)
were right.

Planted faults, each caught by TestMaskForms and by the engine-level
tests under QEMU (TestBaselineVectorControlRandom, and TestBatchALoop for
the first) unless noted: VBITSEL's VJ and VK swapped; UnorderedGreater
without its swap; Below as VSLE.BU; 16-bit masks packed as bytes; VOR.V for
VNOR.V; the loong64 report fix removed (the report test, on the host and
under QEMU).

Listing harness: the harness lowers loong64 without LSX, so its plain run
is byte-identical on all six targets; a run with LSX enabled (a scratch
switch in the harness copy, pre and post) changes 1,390 loong64 rows, the
same programs as on arm64 and amd64 (TierBaseline compare, float compare,
mask vector, select and FMin/FMax programs, and the control program with a
vector Var and label at both tiers), with no status changes and no
hardened rows.

Gates: host suites (all packages), vet on six targets, allocation-checker
and poison builds; loong64 under QEMU: vector, batch A, shuffle and mask
tests of compile, irconform.

## 2026-12-01 — FORMS batch B, milestone 4: native float lanes in the engine on arm64 and amd64

Float lanes moved ahead of the ppc64le masks (user's decision, 2026-12-01),
because wao's trial of the unlanded vector rounds showed them as its
largest gap: wao's vector benchmark went 290 -> 197 ms with shuffles, lane
loads and stores and masks native, but native float ops made it worse (323
ms), each lane going through GPRs.

arm64 (FORMS batch B section 1): one instruction each, .4S or .2D by Bits:
FADD, FSUB, FMUL, FDIV, FMIN, FMAX (already IEEE 754-2019 minimum and
maximum), FSQRT, SCVTF, UCVTF, FCVTZS, FCVTZU. FCVTZS/FCVTZU saturate and
give 0 for NaN, which is ConversionSaturate, so both conversion semantics
take them. All 66 words checked against GNU as.

amd64 (SSE2, decision 3 of the batch): ADDPS/PD, SUBPS/PD, MULPS/PD,
DIVPS/PD, SQRTPS/PD through the two-address plan of the mask forms (every
aliasing; XMM0 the only temporary). MINPS/MAXPS return their second
operand for a NaN or two zeros, so the minimum and maximum take both
operand orders: the minimum ORs them (keeps -0 and the NaN), the maximum
XORs, ORs and subtracts (+0 from -0 and +0, NaN kept), then NaN lanes
become the default quiet NaN (CMPPS UNORD, OR, PSRLD 10 or PSRLQ 13,
ANDN), 32 to 42 bytes; the scheme is V8's. Conversions: CVTDQ2PS; unsigned
32-bit lanes convert the low halfwords and the halved high part exactly
and join them with one rounding ADDPS (39 bytes); ConversionSaturate
CVTTPS2DQ clears NaN lanes first and turns positive overflow into
0x7fffffff (36 bytes), ConversionNative is CVTTPS2DQ alone. 64-bit lane
conversions and conversions to unsigned integers are not encoded (SSE2 has
none) and stay lane by lane. All 966 instructions of the forms decode with
x86asm to their listing text.

Rejected: decision 3's fixup in its literal form (min, then a == b lanes
take a | b, then unordered lanes take a + b) needs a second temporary for
the compare masks; the both-orders scheme needs only XMM0.

Engine: binary float ops record as the binary vector record, unary ones
(square root, conversions, with the semantics in imm) as the one-vector
record. The legalizer makes a float lane operation native in engine mode
when its operands have native pieces and the target encodes it; the SSA
tier still lowers float lanes lane by lane. The amd64 two-address rewrite
skips float lanes, whose plans handle aliasing and use XMM0.

Tests: TestNEONFloatLaneExecution (host) and TestFloatLaneForms (amd64
under QEMU) run every form and aliasing against a Go reference; the random
control-program generator gains a float lane kind, with edge-value
constant operands and NaN lanes zeroed through a native mask (NaN bits are
unspecified); TestBatchAFloatLaneEdges runs every float lane operation on
every pair of 13 edge values at both tiers inside a loop.

Planted faults: FCVTZU for FCVTZS; the .2D bit dropped from unary forms;
the maximum without SUBPS; saturation without the final PXOR; unsigned
conversion without the doubling ADDPS; the amd64 rewrite exemption removed
(an encoding error); a wrong NaN mask shift (a negative infinity for NaN).
All are caught by an engine-level test (the random generator, or the edge
test) and all but the exemption by the encoder tests. The random generator
alone missed three of them until it mixed in edge constants, and still
misses the -0/+0 maximum (opposite zeros rarely meet in one lane), which
is why the edge test exists.

Listing harness: arm64 changes 260 rows, amd64 210 (the TierBaseline float
lane programs; amd64 without 64-bit conversions and FToUnsigned), no status
changes, no hardened rows; the four other targets are byte-identical.

wao's float loop (`y = y*0.999f + x*0.5f` in a Var) is now FMUL, FMUL and
FADD on arm64 and MULPS, MULPS and ADDPS on amd64; the two constant splats
are rebuilt on every iteration (TODO).

Gates: host suites, vet on six targets, allocation-checker and poison
builds; amd64 under QEMU: vector, batch A, shuffle and mask tests of
compile, irconform.

## 2026-12-01 — FORMS batch B, milestone 5: shifts of every width, integer min/max and saturating narrow on arm64 and amd64; per-block unpacking

wao's next item after float lanes (its byte-blend loop: `>> 8`, a u8
narrow, i32x4 max). With float lanes, wao's vector benchmark is 290 ->
108.2 ms (wazero 39, wasmtime 20).

arm64: immediate shifts and rotations of every lane width (SHL, USHR,
SSHR, SLI, SRI with immh:immb = esize + count or 2*esize - count; SSHR by
the width for arithmetic counts of the width or more); SMIN, SMAX, UMIN,
UMAX for 8 to 32 bits and, for 64-bit lanes, CMGT or CMHI into V31 and a
bit select (BIT, BIF, or MOV and BIT); SQXTN/SQXTN2 and SQXTUN/SQXTUN2,
through V31 when A holds C (the low half's instruction clears A's high
half). All 694 words checked against GNU as.

amd64 (SSE2): PSLL/PSRL W, D, Q and PSRA W, D, rotations as two shifts and
POR; PACKSSWB, PACKSSDW, PACKUSWB; PMINSW/PMAXSW, PMINUB/PMAXUB; the signed
minimum and maximum of bytes and doublewords as PCMPGT into XMM0 and
keep ^ ((x ^ y) & mask), where keep is whichever operand A does not
overwrite (the other is recovered by XOR with it; PANDN for the
complementary mask). Not encoded, so scalarized: byte shifts, 64-bit
arithmetic right shifts, unsigned 16/32/64-bit and signed 64-bit minimum
and maximum, and unsigned narrowing to halfwords (SSE4.1's PACKUSDW): each
is SSE4.1 or a longer sequence than the approved plan's, and is a TODO.
All 1,233 instructions decode with x86asm to their listing text.

Also: the vector encoders built small map literals on every call for
mnemonics and lane names (arm64 masks and min/max, loong64 float
compares and mask packing; earlier unlanded rounds), which allocates on
the engine's encoding path; they are switches and arrays now.

Bug, in the unlanded step 2 round, found by the random generator on amd64
once it mixed native vectors with lane-by-lane min/max across branches:
the legalizer cached the lanes it extracted from a native piece (unpack)
on the value, so a use in a later block reused lanes extracted in a block
that does not dominate it, and the legalized program failed validation
("defined in a block that does not dominate"). The lanes extracted from
pieces are now dropped at every block start. Rejected: keeping them where
the extracting block dominates the use, which needs the dominator tree in
the legalizer; re-extraction costs only where an operation is already lane
by lane, and the listing differential shows no row changed by it. No
earlier test caught it: arm64 makes everything native, and conformance
programs with branches use only native operations.
TestBaselineUnpackPerBlock (new; lowers for amd64 on any host) fails
without the fix.

Tests: TestNEONIntegerLaneExecution (host) and TestIntegerLaneForms
(amd64 under QEMU) run every count 0 to Bits+2, every aliasing, and the
min/max and narrowing forms against Go, and pin which amd64 forms are not
encoded; the random generator gains arithmetic shifts, min/max and
narrowing (viewed back through a reinterpretation).

Planted faults: SSHR as USHR; narrowing without its V31 detour; the 64-bit
minimum's compare reversed; the amd64 select mask inverted; PACKSSWB for
PACKUSWB; a 64-bit rotation's second shift by 32 - count; narrowing pieces
wired as piece n of each input; the unpack fix removed. All are caught by
engine-level tests, and the encoder faults also by the encoder tests.

Listing harness: arm64 changes 850 rows and amd64 535 (TierBaseline shift,
rotation, min/max and narrowing programs, and the vector Var conformance
programs of 8-, 16- and 64-bit lanes at both tiers, whose rotations and
shifts are now native; no 32-bit-lane program changed), no status changes,
no hardened rows; the four other targets are byte-identical.

Gates: host suites, vet on six targets, allocation-checker and poison
builds; amd64 under QEMU: vector, batch A, shuffle, mask and unpack tests
of compile, irconform.

## 2026-12-01 — Pinned vector constants in the baseline engine (arm64, amd64)

wao's next item after typed v128 locals (vector benchmark 36.6 ms; wazero
39.1, wasmtime 20.3): inside a loop the engine reloaded every 16-byte
`VConst` from the literal pool and rebuilt every splat of a constant on
each iteration. Design `.agents/docs/vector-constant-pinning-design.md`,
approved by the user as recommended (arm64 and amd64 only; vector Var
parts and splats of non-constant values left to a separate design), then
revised with the user's approval after wao's measurement (below).

The engine extends stage 2's pinned FP constants to 128-bit constants
(`countVector`, `pinVectors`, `placeVectorReloads`). Candidates are
`VConst` records and splats of non-symbol constants inside loops, keyed by
their 128 bits (at most 16 values). No register keeps a vector across a
call on either target, and every wao loop calls (its yield block), so
pinned vector constants take caller-saved registers that no C argument or
result uses (arm64 V16-V29, amd64 XMM8-XMM14). The entry block loads them,
a pinned record emits nothing, and uses read the register; moves,
write-backs and edge stores treat it like a constant (`fixedValue`).

First rule, rejected by measurement: reload after every call, and pin a
constant only when its records weigh at least as much as all the calls.
wao measured tree d: vector 37.40 -> 37.42 ms, everything else flat,
because nothing was pinned in wao's `main` (all three vector loops
inlined, 689 blocks). Its calls inside deep loops elsewhere weighed
2,523,999 against at most 40,960 for a constant. Admitting them anyway
would have made each of those calls reload up to 8 constants.

Revised rule (approved): reload where the constant is next needed.
- **After a call:** only constants that the rest of the block reads.
- **On edges:** per block, the constants it reads before any call, or
  passes on to a successor that needs them (backward). This need does not
  pass back through an edge that enters a loop from outside. Availability
  runs forward, from the top. An edge into a block that needs a constant
  it may lack gets a reload:
  - at the end of a one-successor predecessor;
  - at the start of a one-predecessor block;
  - otherwise on the branch's own edge code (the taken edge's stub, or
    after the branch on the fall-through);
  - for switches, where the weight is lower.
- **Rounds:** cheapest first.
  - Edges from calling blocks no dearer than every other miss go in
    together. Otherwise one edge goes in per round: into a loop from
    outside first, then forward, then back edges.
  - Need and availability are recomputed after each round.
  - Placing every miss at once put reloads in loop bodies whose
    availability failed only around their own cycle.
- **Weights:**
  - depth is not capped at 5;
  - a call block reached only through a two-way branch whose other side
    stays in the loop weighs one level less (static branch prediction's
    call heuristic, after its loop-exit heuristic); this covers wao's
    yield blocks;
  - an edge into a loop from outside weighs one level less than the loop.
- **Admission:** a constant is pinned when its records weigh at least as
  much as its reloads.
- **Safety net:** a use that finds its register not valid reloads it.
  Inside straight-line code that marks it valid; in move and store
  sources at edges it does not.
- **Loops:** found as block depth does, by backward layout edges, not by a
  dominator tree (cheaper, and consistent with depth).

In wao's `main` the revised rule pins 11 of 15 constants, including the
float loop's 0.999 and 0.5, whose loop no longer loads any constant: they
are reloaded once per entry of that loop and after its yield call. Each of
the four left unpinned would cost more reloads than it saves, because its
loop calls on the hot path.

Rejected along the way:
- **An IR-level hoist into a preheader:** across blocks the engine keeps
  vectors in memory.
- **The SSA tier's constant homes:** SSA path, scalar only.
- **Callee-saved registers:** none keep 128 bits across a call.
- **A lazy-only reload:** staleness at block entry needs the availability
  analysis anyway.
- **Depth-only weights:** wao's yield blocks have their body's depth,
  because depth counts layout spans and is capped.
- **8 tracked values:** wao's `main` has 15, and the float loop's came
  after the first 8.

Run time (arm64, core 5, GOMAXPROCS=1, ABBA, ns per iteration, 1 << 20
iterations; unchanged by the revision):

| Loop | Before | After |
|---|---|---|
| Throughput-bound, four vector constants, independent iterations | 0.566 | 0.466 (-18%) |
| Same, with splats of constants | 1.029 | 0.466 (-55%) |
| wao's float loop, no call | 1.288 | 1.288 |
| wao's float loop, call every 64th iteration | 3.092 | 3.091 |
| Two-constant variant with the call | 4.409 | 4.377 |

wao's float loop is bound by its carried `y` dependency, so the hidden
constant loads cost nothing there. Nothing measured was slower. The yield
variant costs 2.4x the call-free loop: the vector Var `y` goes through
its home at every block boundary, the follow-up the design left out.

wao's measurement of tree e (its ABBA, core 5, typed v128 locals):
- vector benchmark 36.60 -> 34.00 ms (-7.1%, all six runs of each tree
  identical); wazero 39, wasmtime 20;
- calls, memory and SQLite unchanged;
- compile time of the whole bench module +2.5% (1.075 -> 1.102 s);
- object +896 bytes; 51 of 1,128 functions changed;
- all suites pass, including amd64 under QEMU.

That meets the keep rule. The gain exceeds the latency-bound local kernel's
(none), so wao's real loops are not bound by the carried dependency alone.

Compile time (lowering, ABBA, noisy shared host): unchanged within 1.5%
for loops without calls (the analysis is skipped). Loops with calls:
+2% to +6%. wao's `main`: +8% (2.79 -> 3.01 ms). Profiles put the
analysis at 2-3% of lowering; the first revision's 6-9% was cut by
skipping call-free functions, compact successor and predecessor lists,
layout loops instead of dominators, and batching reloads after calls.

Listing differential: no row changes on any of the six targets. The
harness has 815 functions per target with vector constants, none inside a
loop, so the new code is covered by the tests below instead.

Tests:
- `TestBaselineVectorPinListing` (arm64 and amd64): no literal load
  inside a loop except right after a call, with these shapes:
  - no call;
  - a yield call;
  - two calls per iteration;
  - a call before the arithmetic;
  - a calling loop before the vector loop (reload on the edge between);
  - a calling loop that forks into two loops (reloads on both edges of
    one branch);
  - a call followed by a branch where one side reads the constants
    (reloads at that side's start);
  - a constant read after two calls per iteration, which stays unpinned.
- `TestBaselineVectorPinRun`: the same shapes, with a callee that
  overwrites every caller-saved vector register, at even and odd counts,
  against VectorsOff.
- The random vector control-program generator gains:
  - splats of constants;
  - repeated constants;
  - a Var set to a constant;
  - a loop constant read again after the loop, after a call.

Planted faults (13), all caught on arm64 and amd64 (amd64 under QEMU):
1. no reload after calls;
2. a reload into the wrong register;
3. the pinned register left allocatable;
4. a splat keyed by its scalar;
5. callee-saved registers chosen (arm64);
6. availability ignoring calls;
7. end reloads missing;
8. start reloads missing;
9. edge reloads missing;
10. an edge reload marking its constant valid for the other edge;
11. reloads not marked valid;
12. needs passing back through loop entries;
13. admission ignoring reload cost.

Faults 9, 10 and 13 escaped until the fork and split shapes existed. The
first fork shape had a preheader before each loop, so no edge reload was
ever placed. Fault 8 escaped after the placement changes, until the
call-then-branch shape: no other shape gets a reload at a block's start.

Bugs found while building this, all before any tree left this round:
- `reloadVectors` consumed its mask before marking it valid, so every
  later use reloaded again. Correct but wasteful; caught by fault 11's
  shape.
- The batched rounds never ended when no edge missed anything. A test
  timeout caught it.

Gates: host suites, vet on six targets, allocation-checker and poison
builds; amd64 under QEMU: the vector, batch A, shuffle, mask, lane and
float tests of compile, irconform.

## 2026-12-01 — wao's memory benchmark vs wasmtime: the gap is wao's bounds checks and poll

wao's memory benchmark runs 193.7 ms against wasmtime's 168.1 (wazero
237.8). It is bench.c `memory()`: 20,000 steps over 4,096 particles of 20
bytes (x, y, vx, vy as floats, alive), each updating x and y, flipping vx
or vy at the edges, and adding to a 256x256 grid cell. That is 81.9M
iterations: 2.36 ns each for wao, 2.05 for wasmtime, about 9 and 8 cycles.

The inner loop, wao tree e (f1053) against wasmtime 34's function[1053]
(`bench.cwasm` from 2026-11-17, same guest module):

| | wao | wasmtime |
|---|---|---|
| instructions per iteration, no flip | 62 | 56 |
| bounds checks | 5 (`add; cmp; b.hi`, 15 instructions) | 0 (guard pages) |
| preemption poll on the back edge | 4 instructions, two dependent loads | none |
| branches | 11 | 4 |

Both run at about 7 instructions per cycle, so the loop is bound by
throughput. Without the checks and the poll, wao's body (about 43
instructions) is shorter than Cranelift's, whose edge tests materialize
flags (`cset; orr; uxtb; mov; cbz`).

To measure rather than count (the PMU is not available on this host), the
loop was rebuilt with the Builder in wao's shape (about 64 instructions)
and timed in variants (TierOptimized, arm64 core 5, GOMAXPROCS=1, three
runs, spread under 0.1%, ns per iteration). Harness:
`.agents-workspace/tmp/mem-20261201/bench`.

| variant | ns/iter | vs wao shape |
|---|---|---|
| wao shape: 5 checks, poll | 2.478 | |
| one check per particle (2 per iteration) | 2.330 | -6% |
| limits less the offsets, computed once (`cmp; b.hi`) | 2.281 | -8% |
| both | 2.199 | -11% |
| no bounds checks | 2.055 | -17% |
| no poll | 2.379 | -4% |
| neither | 1.952 | -21% |

So the gap to wasmtime is wao's software bounds checks (17%) and its
preemption poll (4%). With the checks removed, NyanJIT's code matches
wasmtime (2.055 against 2.05 ns), and with the poll removed too it is
faster. Both costs are wao design choices, and the fixes are wao's:
- guard pages for 32-bit memories, as wasmtime does;
- or fewer and cheaper checks: one check per group of accesses from a
  base, and limits less each constant offset computed outside the loop;
- polling less often.

NyanJIT cannot fold `add; cmp; b.hi` into a compare against `limit - k`
by itself: that needs `limit >= k` and no wrap of `x + k`, which only the
producer knows.

Smaller NyanJIT items seen in wao's loop, each worth an instruction or
two:
- the grid base reloads from its Var home every iteration
  (`ldr x3, [sp, #72]`), the existing TODO on Vars in large functions;
- vx and vy load into general registers and move to FP registers
  (`ldr w; fmov d0, x`), because wao negates them with an integer `eor`.
  The rebuilt loop, whose first use is the FMul, loads them into FP
  registers.

Side finding: the harness first closed each variant's `Code` before
compiling the next. Every variant after the first then ran its loop at
about 23 ns per iteration instead of 2-2.5, the open TODO "Reused code
addresses run some loops 7-10x slower on arm64" (2026-11-20), reproduced
again.

## 2026-12-02 — wao's memory benchmark after guard pages for loads

Follow-up to "Why wao's memory benchmark trails wasmtime" (2026-12-01).
wao's user chose guard pages, and wao measured them on NyanJIT main
(27fa0a1), arm64, ABBA on core 5:

| ms | before | after | wasmtime |
|---|---|---|---|
| memory | 193.65 | 157.50 (-19%) | 168 |
| sqlite | 1,948 | 1,827 (-6%) | 1,394 (November) |
| calls | 387.5 | 388.8 (noise) | 501 |

wao's change:
- A SIGSEGV handler runs before Go's. It takes a fault only when the
  thread runs guest code and the address lies in a memory's 8 GiB
  reservation.
- Loads are unchecked. A load that completes also proves its range, so
  later stores to the same range skip their checks.
- Other stores keep their checks. A 16-byte store that straddles the end
  of memory writes its in-bounds half before it faults, and the
  architecture allows the same for smaller stores.

The binary is 590 KB smaller, and all of wao's suites pass, including
amd64 under QEMU. Nothing changed in NyanJIT. wao's loop is now ahead of
wasmtime's because wao's preemption poll is its only remaining cost.

## 2026-12-02 — Baseline engine: vector Vars stay in registers through loops that call

Design: `.agents/docs/vector-var-registers-design.md`, approved by the user
on 2026-12-02 as recommended (both rules with the guard, all four targets
with native vectors). No API, no FORMS row, no IR change.

**Problem:** a vector Var part lived in a register across blocks only when
the first edge into a block had it in one. At a loop header that a
calling block also enters (wao's yield block), the call-join rule of
`fixState` keeps every part the header does not read itself out of
caller-saved registers. Every vector register is caller-saved, so the
part went to its home. A part that a block only reads was not carried
into the next block either. Effects:
- the local float loop with a yield call every 64th iteration took 2.4x
  the call-free loop;
- wao's hot vector loop (f1053) reloaded two of its three vector Vars
  five times and stored them twice per iteration.

**Change:** two rules in `fixState`, for 128-bit parts only:
1. **Call joins in loops:** at a join with a calling predecessor, a vector
   part also keeps its register when the innermost loop containing the
   join reads it.
   - Loops are layout back edges, as block depth sees them. The loop runs
     from the header to the latest back-edge source (`vectorLoops`, one
     pass with a stack).
   - Reads are per-block masks that pinVars's scan fills, for the first
     64 vector parts.
   - The guard (the loop reads the part) keeps today's choice for a
     vector carried across an inner loop of calls that does not read it.
2. **Loop entry:** on the first edge into a loop header, a vector part the
   loop reads that the edge has in no register gets a free FP register,
   leaving `pinFree`. The edge loads it there once.

Calls and edges were unchanged: a cached part counts as dirty, so a call
stores it, and the edge after the call reloads it.

**Rejected:**
- **Pinning vector parts like the vector constants**
  (V16-V29, XMM8-XMM14, with stores before calls and placed reloads). It
  takes registers from the whole function and is roughly ten times the
  code, and the rules already reach the call-free loop's speed. It stays
  in reserve in case a front end's layout defeats the rules.
- **Rule 1 without the guard:** an outer loop carrying many vectors across
  an inner loop of calls would pay a store and a reload on every call.
- **The same rules for scalar parts:** their join rule trades against
  callee-saved registers and pins; that is a separate question.
- **Carrying any part loaded from its home:** it would change scalar
  listings.

Run time (arm64, core 5, GOMAXPROCS=1, ABBA over three rounds, median ns
per iteration, 1 << 20 iterations):

| Loop | main | new |
|---|---|---|
| Float loop, no call | 1.290 | 1.294 |
| Same, yield call every 64th iteration | 3.092 | 1.317 (-57%) |
| Same, call every iteration | 3.091 | 3.094 |
| Wider float loop, no call | 2.577 | 2.577 |
| Same, yield call every 64th iteration | 4.378 | 2.606 (-40%) |
| Throughput-bound stream, no Vars | 0.468 | 0.468 |

The yield loops now run at the call-free speed. The call-every-iteration
loop does one store and one reload per iteration either way; they only
move from the body to the call block.

wao's f1053 on arm64: all three vectors stay in V0-V2 through the hot
loop. The poll's fast path branches straight back to the header, and
only the yield path stores and reloads them. Q-register stack accesses
in the whole function drop from 21 to 13.

Compile time (lowering, same harness, quiet rounds): within -1.5% to
+1.4% on the kernels, wao's f1053 +1.8% (median), +0.5% (minimum). The
first rounds overlapped a load average of 11 on the host and were
discarded.

**Listing differential (six targets):** no row changes. The harness has
no vector Var in a loop that calls.

**Tests:**
- `TestBaselineVectorVarListing` (arm64, amd64, loong64 with LSX,
  ppc64le) counts vector stack accesses in innermost loops outside the
  runs that contain a call. Shapes:
  - a yield block that jumps to the header;
  - a yield block that falls into a latch;
  - an inner loop of calls that reads no vector;
  - a Var set before a call ahead of the loop;
  - 20 carried Vars.

  Main fails the yield, latch and call-before shapes on all four targets,
  and the 20 Vars on arm64 and loong64; the new code has no such
  accesses. amd64 and ppc64le have too few vector registers for 20
  Vars. There the shape isn't asserted, but its accesses on paths
  without calls fall from 27 to 17 (amd64) and from 18 to 11 (ppc64le).
- `TestBaselineVectorVarRun` runs every shape at both tiers against
  VectorsOff, with a callee that clobbers every vector register.
- The random vector generator gained three shapes (a call before the loop,
  an inner loop of calls, a yield block), drawn from their own source.

**Planted faults (arm64), all caught:**

| Fault | Caught by |
|---|---|
| A cached vector part evicted at a call without its home store | the random test, the pin run test |
| No reload on an edge out of a calling block | the random test |
| Reload from the wrong home | the new run test, the random test, the pin run test |
| Guard inverted | the new listing test |
| Guard dropped | the new listing test |
| Outermost loop taken instead of the innermost | the new listing test |
| Entry-cached parts not dirty | the random test, the pin run test |

The new run test does not catch three of the faults on its own: a missing
home store, a missing reload, and a part not marked dirty. In its shapes
the content survives the call in the slot that eviction chose, and the
edge reloads it from there. Applying rule 2 at every edge into a loop
block, not just the header's first edge, produced equivalent code in
every shape and was dropped from the list.

**Gates:**
- vet for arm64, amd64, loong64 and ppc64le;
- the host compile suites;
- QEMU: root, compile and irconform on amd64, loong64 and ppc64le.

## 2026-12-02 — wao's vector benchmark: vector Vars measured, then profiled

Follow-up to "Baseline engine: vector Vars stay in registers through loops
that call" (2026-12-02). wao measured that change on its real tree, with
its vector code ported and guard pages for loads: main 27fa0a1 against a
frozen copy with the change, arm64, ABBA on core 5, 6 runs each.

| ms | main | with the change |
|---|---|---|
| vector | 27.4 | 27.4 |
| calls | 385.5 | 385.7 |
| memory | 157.5 | 157.5 |
| sqlite | 1,761.6 | 1,763.3 (noise) |

- Compile time went from 0.29 to 0.28 s. The object grew by 1,536 bytes
  (+0.05%), and 38 of 1,128 functions changed. All of wao's suites pass,
  including amd64 under QEMU and its end-to-end tests.
- The change fires: Q-register stack accesses in f1053 (wao's `main`)
  fall from 20 to 13. On the Cortex-X925, though, the removed loads and
  stores were off the critical path of wao's loops, so they cost nothing.
- **Decision:** the design's keep rule (wao's vector benchmark faster
  beyond noise) was not met, and the change had already landed. The user
  kept it: nothing measured is slower, and the yield loop is 2.3x faster
  locally.
- After the port, wao's vector benchmark takes 27.4 ms, down from 285 ms
  when v128 values were pairs of words. wasmtime takes about 20 ms and
  wazero about 39.

**The profile (by wao, on main bf59978).** perf at 20 kHz on core 5,
400,000 steps. Both runtimes spend all their guest time in f1053, wao 99.6%
of its samples. Per loop, in ms at the benchmark's 20,000 steps:

| Loop | wao | wasmtime | Instructions per unrolled iteration |
|---|---|---|---|
| L1 `y = y*0.999 + x*0.5` | 8.6 | 6.6 | 32 vs 23 |
| L2 byte blend `(src*a + dst*(255-a)) >> 8` | 5.4 | 5.3 | 30 vs 26 |
| L3 `v = max(v ^ (v >> 3), src)` | 13.4 | 8.1 | 41 vs 28 |

These loops are throughput-bound, so the instruction count is the better
guide. The extra instructions in L3, by cause:
1. **About 4: vector loads and stores use no register offset.** wao has
   `add x3, x0, x1; ldr q0, [x3]`, where wasmtime has
   `ldr q25, [x23, w9, uxtw]`. The arm64 FORMS row for an indexed vector
   load is "rejected".
2. **About 3: no shift folded into an add.** wao has `lsl` + `add`, where
   wasmtime has `add w9, w28, w5, lsl #2`. `OpScaled` (ADD with a shifted
   register) is 64-bit only. A 32-bit add needs a W form, which is a FORMS
   row.
3. **About 2: loop-invariant scalar Vars are reloaded from their homes
   every iteration** (`ldr x2, [sp, #72]`).
   - f1053 has 24 scalar Vars. Each spans the whole function, because they
     are Wasm locals that clang reuses for many values, and the entry block
     sets them all. pinVars's span sharing therefore never applies.
   - The 8 pinned registers (x19-x26) go to the heaviest Vars, and the
     loops' base pointers lose.
   - Scalar parts have no counterpart of the vector loop-entry rule.
4. **About 4: `v128.load32_zero` is `ldr w` + `movi` + `ins`.** wasmtime
   has `ldr w` + `fmov s, w`. Both stall on the move from the general
   register (wao 10.6% of samples, wasmtime 16%).
5. **wao's preemption poll**, about 3.5% of samples per loop. wasmtime runs
   without an epoch check here.
6. **Minor:** L2 narrows into V31 and then MOVs.

The engine-only items (4 and 6) are the next entry. Items 1 and 2 need
FORMS rows, and item 3 needs a design. All three wait for the user.

## 2026-12-02 — Baseline engine: lane-0 loads and narrow destinations

From wao's profile (previous entry). No API, no FORMS row, no IR change.

**Lane-0 loads (arm64, amd64).** A vector insert into lane 0 of a zero
vector (OpVZero, or an all-zero OpVConst), of a 32- or 64-bit load of the
lane's width, becomes a new record, `bOpVScalar` (251). It reads the load
in the FP bank and is the load's register itself, or a MOV of it. The load
is then `ldr s`/`ldr d` into the vector register, through the existing FP
load path with its address folds.
- **Why the rest of the register is zero:**
  - arm64's LDR S/D and amd64's MOVSS/MOVSD from memory zero it;
  - so do the GP-to-FP moves (FMOV, MOVD, MOVQ), when the load's first use
    is an integer one;
  - so do the 8-byte reloads.
- **The condition:** only pure records may lie between the load and the
  insert. A call in between could leave the load in V8-V15, whose upper
  halves C does not preserve.
- **Not on loong64 or ppc64le:** their FP loads leave the rest of the
  vector register undefined.
- **amd64 coverage:** under SSE2 the legalizer builds the Builder's
  InsertLane lane by lane before the engine sees it. Only raw
  OpVZero/OpVInsertZero, which wao emits, reaches the new record.

**Narrow destinations (arm64).** SQXTUN/SQXTN writes the low half and
clears the high half, so a destination holding the second operand went
through V31 and a MOV. The engine now keeps the destination away from that
register while another FP register is free (`narrowAvoid`).

**wao's f1053:**
- L3: `ldr w4, [x0, x4]` + `movi` + `ins` becomes `ldr s1, [x0, x4]`, twice
  per iteration, so 41 instructions become 37.
- L2: the MOV after `sqxtun2` is gone, so 30 become 29.
- Nothing else in the function changes.

**Run time** (local kernels shaped like L3 and L2, arm64, core 5,
GOMAXPROCS=1, ABBA over three rounds, median ns per 16-byte vector, equal
checksums):

| Kernel | main | new |
|---|---|---|
| L3 `v = max(v ^ (v >> 3), widen(load32_zero))` | 0.516 | 0.387 (-25%) |
| L2 byte blend with a narrow | 1.042 | 1.024 (-1.7%) |

**wao's measurement** (main bf59978 against this tree, arm64, core 5,
GOMAXPROCS=1, ABBA, 6 runs each, identical checksums in all 24 runs):

| ms | main | new |
|---|---|---|
| vector | 27.32 | 23.87 (-12.6%) |
| calls | 385.2 | 386.7 (noise) |
| memory | 157.4 | 157.3 |
| sqlite | 1,762.4 | 1,762.9 |

- The per-run vector times don't overlap: 27.3-27.4 against 23.8-23.9.
- Compile time went from 0.295 to 0.303 s (mean of 8, +2.7%, close to
  noise). The object shrank by 96 bytes, and 12 of 1,128 functions
  changed.
- wao confirmed `ldr s1, [x0, x4]` in L3 and no MOV after L2's narrow. All
  of wao's suites pass, including its lower suite for amd64 under QEMU
  and its end-to-end tests.
- wasmtime takes about 20.0 ms.

**Harness note:** the first L2 timing was 11 ns, because L2's code reused
the address that L3's freed code had just left (TODO 2026-11-20, the
reused-code-address slowdown). The harness now keeps every kernel mapped.

**Listing differential (six targets):** no row changes (41,222 rows per
target). The harness has no load into lane 0 of a zero vector, and no
narrow whose destination took its second operand's register.

**Tests:**
- `TestBaselineVectorLaneLoadListing` checks every shape on arm64, and the
  raw IR shape on amd64.
  - Shapes: 32- and 64-bit lanes, raw IR, an integer use first, a call
    after the insert, a widening loop, and an arm64 narrow whose second
    operand has the lowest register.
  - Control shapes that must keep the insert: a store or a call between the
    load and the insert, lane 1, a loaded vector, a nonzero constant.
  - Main fails every direct shape and the narrow.
- `TestBaselineVectorLaneLoadRun` runs every shape at both tiers against
  VectorsOff. On arm64 its callee also dirties the upper halves of V8-V15,
  which C allows. `vectorClobberer` does not touch them, so without this
  callee the call-between fault went unseen at run time.

**Planted faults (arm64), all caught:**

| Fault | Caught by |
|---|---|
| No purity check (a call between) | the run test (the upper-half callee), the listing test |
| Any vector, not only zero | the run test, the listing test |
| Any lane | the run test, the listing test |
| No MOV when the registers differ | the run test |
| The narrow avoids its first operand | the listing test |
| A nonzero constant accepted as zero | the run test, the listing test |

The straight-line shapes fail at TierBaseline only: TierOptimized lowers
straight-line programs through SSA.

**Gates:**
- vet on all six targets;
- the host suites, root and backend;
- the allocation-checker and poison builds;
- QEMU: root, compile and irconform on amd64, 386, riscv64, loong64 and
  ppc64le.

All pass.

## 2026-12-02 — arm64 vector loads and stores with an index register

From wao's vector profile (item 1 of "wao's vector benchmark: vector Vars
measured, then profiled"). The user approved three arm64 FORMS rows:
- `OpVector` `OpVLoad` `Indexed`: LDR Q(A), [B, C]. This row was
  "rejected" before.
- `OpVector` `OpVStore` `Indexed`: STR Q(B), [A, C].
- `OpScaled` `Bits=32`: ADD W with a shifted register.

**Encoder:** the arm64 vector encoder takes an unscaled GP index for
OpVLoad and OpVStore when `Indexed` is set. The words were checked against
GNU as (`TestNEONVectorGNUAssemblerWords`). A displacement is still
rejected.

**Engine:** arm64 vector loads and stores mark their address like scalar
accesses do (`markAddress`). The address is an OpAdd, or an OpAddScaled by
1, right before the access, of two non-constant values, that nothing else
reads. Such an address folds into the access (`lowerFoldedMemory`, which
emits a pkVector with an index). `memoryFold` folds no displacement for
vectors.

**wao's f1053:** every vector access in its three hot loops folds.
- L1 loses 6 address adds per iteration.
- L2 loses 3.
- L3 loses 4, going from 37 to 33 instructions.

**Run time** (local kernels, arm64, core 5, GOMAXPROCS=1, ABBA over three
rounds, median ns per 16-byte vector, equal checksums):

| Kernel | main | new |
|---|---|---|
| L1 `y[i] = y[i]*0.999 + x[i]*0.5` | 0.489 | 0.387 (-21%) |
| L2 byte blend | 1.024 | 1.013 (-1.1%) |
| L3 (load and store share one address) | 0.386 | 0.386 |

The local L3 kernel does not change: its load and store read one address,
which does not fold. wao's IR gives each access its own add, so wao's L3
folds.

**The 32-bit shifted ADD is not done.** `machine.Assembler.Scaled` takes
no width, and arm64's assemblers have no other method that could carry
one. The row needs a new exported method, like i386's
`ShiftInstruction(machine.Instruction)`. That method waits for the user's
approval of its signature.

**Listing differential (six targets):** no row changes (41,222 rows per
target). A scan of the harness shows why: none of its vector accesses
follows an add of two non-constant values. Its adds all take a constant
offset, which does not fold.

**Tests:**
- `TestBaselineVectorIndexedListing` (arm64): a load and a store at a base
  plus a computed offset take the index form. Accesses at constant offsets,
  and an address shared by a load and a store, keep their address
  register. Main fails it.
- `TestBaselineVectorIndexedRun` runs the program at both tiers against
  VectorsOff.
- The encoder table gains three words checked against GNU as.

**Planted faults, all caught:**

| Fault | Caught by |
|---|---|
| Constant offsets folded too (as a zero displacement) | the indexed and lane-load run tests, the random vector test |
| A folded store's base and data swapped | the indexed listing and run tests |
| `Indexed` not set, so the index is dropped | the indexed listing and run tests, the vector-Var run test |
| The index field at the wrong bit position | the GNU as words test |
| The fold on amd64 as well | the vector-Var listing test |

**Wao's polls:** wao now omits the preemption poll in counted inner loops
without calls. Its vector benchmark went from 23.90 to 21.75 ms on main
9ccbf05 (wasmtime about 20.2), and memory from 157.4 to 147.2 ms. The
profile's items 5 and 6 (the poll and its out-of-line block) are gone.
wao's measurement of this round (main 06cc078 against this tree, both
with wao's current tree, arm64, core 5, GOMAXPROCS=1, ABBA, 6 runs each,
identical checksums in all 24 runs):

| ms | main | new |
|---|---|---|
| vector | 21.72 | 18.93 (-12.8%) |
| calls | 385.3 | 385.4 |
| memory | 147.1 | 146.4 |
| sqlite | 1,753.7 | 1,756.4 (noise) |

- The per-run vector times don't overlap: 21.7-21.8 against 18.9-19.0.
  wasmtime takes 20.0-20.5 ms in the same process, so wao is now ahead.
- Compile time was 0.300 s both ways (mean of 8). The object shrank by
  1,312 bytes; 115 of 1,128 functions changed, and none grew.
- f1053 has 19 indexed Q accesses, against none on main. With polls gone,
  wao's L3 is 29 instructions per iteration. It still reloads two
  loop-invariant scalars from the stack (`ldr x2, [sp, #72]`), although
  the loop no longer calls.
- All of wao's suites pass, including its lower suite for amd64 under
  QEMU and its end-to-end tests.

**Gates:**
- vet on all six targets;
- the host suites, root and backend;
- the allocation-checker and poison builds;
- QEMU: root, compile and irconform on amd64, 386, riscv64, loong64 and
  ppc64le.

All pass. Two failures along the way:
- The first host run failed TestVariableSlotsSortScaling, the
  load-sensitive timing test in TODO. It passed when rerun, and so did the
  compile package.
- Under QEMU, 386 failed the new listing test. Its program took
  pointer-width parameters, so on a 32-bit host the address adds were
  32-bit, and only 64-bit adds fold. The test now uses 64-bit parameters.

## 2026-12-02 — arm64 ADD with a shifted register in the baseline engine

From wao's vector profile (item 2). The user approved the `OpScaled Bits=32`
row earlier, and now one new exported method on both arm64 assemblers:

```go
func (e *ByteAssembler) ScaledInstruction(i machine.Instruction)
func (e *TextAssembler) ScaledInstruction(i machine.Instruction)
```

`machine.Assembler.Scaled` takes no width. Following i386's
`ShiftInstruction`, `machine.Visit` calls the method through an anonymous
interface when a target has it, so `machine` gains no identifier.
- `Bits` 32 is `ADD W` with `LSL #log2(Imm)`, whose result is
  zero-extended. `Imm` is at most 1<<31.
- `Bits` 0 or 64 is `Scaled`.
- Other widths are rejected.

The words were checked against GNU as (`TestScaledInstructionGNUAssemblerWords`).

**Engine (arm64), three rules:**
1. **Shift folds.** A constant `OpShiftLeft` of 32 or 64 bits can fold into
   the next record, an `OpAdd` of its width (`shiftFoldsIntoNext`,
   `lowerShiftedAdd`). The add becomes one ADD with a shifted register.
   Conditions:
   - the add is the shift's only reader, reads it once, and also reads a
     non-constant;
   - the add is live;
   - the add does not fold into the access after it.

   The fold is decided at lowering time. The record flags are full, and
   the use chains already hold the answer.
2. **32-bit OpAddScaled.** By a power of two, it is one `ADD W`, instead of
   a 64-bit ADD and a UBFX.
3. **32-bit multiplies by 2^k+1.** They are one `ADD W, W, W, LSL #k`. The
   2026-11-27 round left them as MUL only because the 64-bit ADD set the
   upper half. `TestBaselineAndMulListing` now expects the W form.

**wao's f1053** (the dump without polls): L3 goes from 29 to 27
instructions per iteration (`add w19, w0, w21, lsl #2`, twice). L1's shift
has several readers and stays.

**Run time:** the local kernels don't change (L1 0.387, L2 1.014, L3
0.386 ns per vector). The removed LSLs were off the critical path.
wao's measurement was still pending when this landed.

**Listing differential:**
- arm64: 1,596 of 41,222 rows change, none between a listing and an error.
  A copy with the three rules switched off matches main on every arm64
  row, so all changes come from the rules.
- The other five targets: no row changes.

**Rejected:**
- **Folding a shift into an address add that then folds into its load.**
  It was the planted fault pf3, and it gave equivalent code:
  `add x, base, idx, lsl #k; ldr [x]` instead of
  `lsl; ldr [base, idx]`, the same count. The rule keeps the address fold.
- **Folding 8- and 16-bit shifts.** The add would still need its narrow, so
  nothing is saved.

**Tests:**
- `TestBaselineShiftedAddListing`: one program with 64-, 32- and 16-bit
  shifted adds, a shift with two readers, and two multiplies, plus a raw
  32-bit OpAddScaled. Main fails it.
- `TestBaselineShiftedAddRun`: inputs whose shifted sums carry out of 32
  bits, at both tiers. Every 32-bit result is widened, so a set upper half
  shows.
- `mulFactors` gains 2^31+1, the largest W shift.

**Planted faults (arm64):**

| Fault | Caught by |
|---|---|
| The X form for 32-bit OpAddScaled (upper half set) | the shifted-add run test |
| A shift folded despite a later reader | the atomic litmus tests |
| The add's operands swapped (the other operand shifted) | the shifted-add run test, the atomic repeat test |
| Multiply by 2^k+1 shifting by log2(2^k+1) | the multiply, cold-call, pin-share, shifted-add and far-table tests |
| 8- and 16-bit shifts folded | the shifted-add listing test (the code stays correct: `Scaled` plus its narrow) |
| (dropped) Fold into an address add that folds into its load | equivalent code, see Rejected |

**wao's sqlite profile** (received during this round, on main 06cc078).
sqlite is now wao's only workload behind wasmtime: 1.75 s against 1.37 s.
- **Where the gap is:** guest time is 1,718 ms against 1,372 ms. f412, a
  search loop that calls a comparator each iteration, accounts for
  +133 ms. f77, f340, f864 and f418 add 30-52 ms each.
- **Code size:** wao's code is 1.57x wasmtime's overall, and 1.2-2.25x in
  every hot function.
- **Instruction classes** in the top 10 functions, ms per run, wao against
  wasmtime:

  | Class | wao | wasmtime |
  |---|---|---|
  | Integer extensions | 167 | 14 |
  | Register moves | 144 | 48 |
  | Stack accesses | 306 | 240 |
  | Everything else | 817 | 873 |
- **In f412:**
  - extension chains: SXTB, then UBFX #0,#32, then SXTW, then a 64-bit CMP;
  - SXTW of both operands before 64-bit compares;
  - four values stored around every comparator call;
  - MOVs before addresses and at block edges.
- **Who fixes what:** wao will lower i32 compares as 32-bit compares first.
  The redundant extensions after it, the moves and the call saves are
  nyanjit's, to design after re-profiling.

**Gates:**
- vet on all six targets;
- the host suites, root and backend;
- the allocation-checker and poison builds;
- QEMU: root, compile and irconform on amd64, 386, riscv64, loong64 and
  ppc64le.

All pass. The first gate run overlapped an edit to the shift fold's
address condition, so the whole gate was run again on the final code.

## 2026-12-02 — wao's measurement of the arm64 shifted ADD

Follow-up to "arm64 ADD with a shifted register in the baseline engine"
(2026-12-02), which landed before wao measured it. Setup: main 9e41fd3
against the round's frozen tree, both built from wao's current tree. arm64,
core 5, GOMAXPROCS=1, ABBA, 6 runs each, after the machine had been quiet
for 15 s. Checksums are identical in all 24 runs.

| ms | main | shifted ADD |
|---|---|---|
| memory | 147.2 | 139.2 (-5.4%) |
| sqlite | 1,779.4 | 1,741.8 (-2.1%) |
| vector | 18.95 | 18.47 (-2.5%) |
| calls | 385.8 | 385.8 |

- sqlite's per-run ranges don't overlap: 1,773-1,789 against 1,737-1,752.
- Compile time went from 0.433 to 0.419 s (mean of 8). Both are higher than
  earlier measurements because of other load on the host; the ratio holds.
- The object shrank by 14,208 bytes (-0.5%), and 569 of 1,128 functions
  changed.
- f1053 has 29 shifted ADDs, against none on main. L3 is 27 instructions
  per iteration.
- All of wao's suites pass, including its lower suite for amd64 under
  QEMU and its end-to-end tests.

The local kernels had not moved, because their removed shifts were off the
critical path. wao's scalar code gains more, because there the shifts feed
address arithmetic.

## 2026-12-02 — Baseline engine: scalar Vars enter call-free loops in registers

Design: `.agents/docs/scalar-var-registers-design.md`. The user approved it
on 2026-12-02 as recommended: the rule for call-free loops, with clean
entry; the sqlite work comes before per-loop pinning. No API, no FORMS row,
no IR change.

**Problem:** wao's vector loops reloaded loop-invariant scalar Vars from
their homes on every iteration: L1, L2 and L3 of f1053 had 1, 1 and 2
reloads.
- f1053's 24 scalar Vars all span the function (Wasm locals that the entry
  block sets), so the 8 pins go to the heaviest Vars.
- An unpinned part enters a block in a register only when the first edge
  has it in one, and scalar parts had no loop-entry rule.

**Change:**
1. **Loop entry.** On the first edge into a loop header, if no block of the
   loop calls, each unpinned scalar part the loop reads that the edge has
   in no register gets a free register of its bank, leaving `pinFree`. The
   edge loads it once. This is the vector loop-entry rule widened:
   `lparts`, `lbit` and `lread` (renamed from `vparts`, `vbit` and
   `vread`) now hold every non-immutable part, vectors first, and
   `findLoops` (renamed from `vectorLoops`) also records, per loop, the
   parts it writes and whether it calls.
2. **Clean entry.** A part the loop never writes enters clean: the entry
   records that the home holds the content too (`stored`, as value entries
   have). An edge that has the part dirty stores it first.
   - A carried part that is clean also enters its next block clean. That
     is the loop-entry content, or a part written back before a call. A
     store that main's code repeats in a loop header can then move to the
     edges entering the loop: wao's f409 loses a per-iteration
     `str x0, [sp, #24]` this way, and gains three stores on entry edges.
   - The design described clean entry only for the loop-entry loads. This
     carried case is the same mechanism, and it is reported to the user.
3. **Vector parts:** the call-join rule stays theirs alone, and their
   listings do not change.

**wao's f1053:** L1, L2 and L3 load their invariant Vars once, before the
loop. L3 goes from 27 to 25 instructions. The function shrinks by 4 lines,
with 7 fewer stack references.

**wao's 1,128 functions** (the sqlite build's dump, arm64): 19 change.
Listing lines go from 674,116 to 674,035, and stack references from 90,770
to 90,690. Three functions grow by one or two instructions.

**Rejected, measured on the prototype** (every variant that also applies the
rule in loops that call made code bigger and added stack accesses on
call-free loop paths; see the design):
- **Caller-saved registers in calling loops:** +6.4% lines, +52% such
  accesses.
- **Free callee-saved registers only:** +0.4% lines, +3%.

The causes: a caller-saved register is lost at every call and reloaded on
every edge after it, and the one free callee-saved register is the one kept
for values live across calls. Pins chosen per loop are the alternative,
after the sqlite work.

**Listing differential (six targets):** 3 rows change, amd64's
`vector-var-scopes-16x8` and 386's `vector-var-scopes-2x64` and `-4x64`,
all under Harden. Harden lowers vectors as scalar lanes, which become
scalar Vars in a call-free loop. A copy with the rule and clean carrying
switched off matches main on every row of every target.

**Tests:**
- `TestBaselineScalarVarListing` (arm64): call-free loops reading 1, 3 and
  20 unpinned Vars, a loop that writes one, a loop with a second exit
  block, and a merge after the loop that writes them on one path. None has
  a stack access in the loop, apart from those of "many" beyond the free
  registers and the loop counter, which main spills too. A loop with a
  call keeps its loads. Main fails every call-free shape.
- `TestBaselineScalarVarRun` runs every shape at both tiers against a Go
  model, with a callee that writes the caller-saved registers, a call
  after the loop, and `buf` kept live across that call. A stale home
  therefore shows.

**Planted faults, all caught:**

| Fault | Caught by |
|---|---|
| Clean entry for a part the loop writes | the listing test (a store per iteration) |
| No store on an edge that has a clean-entry part dirty | the run test ("merge") |
| Both of these | the run test, `TestScopedVarsSweep` |
| The rule in loops that call | the call-join and call-reserve listing tests |
| A clean entry without its home claim | the listing test |
| The call-join rule applied to scalar parts | the call-join and call-reserve listing tests |

Dropped: marking a carried part clean while it is dirty. The edge stores it
anyway, so the code stays correct and only gains a store.

The "merge" shape first passed with the edge store removed: the merged Var
survived the call in a free callee-saved register. Keeping `buf` live across
the call took that register and exposed the fault.

**Gates:**
- vet on all six targets;
- the host suites;
- the allocation-checker and poison builds;
- QEMU: root, compile and irconform on amd64, 386, riscv64, loong64 and
  ppc64le.

All pass, with two failures along the way:
- **The flaky timing test.** TestVariableSlotsSortScaling, the
  load-sensitive timing test in TODO, failed in the parallel host run and
  in two poison runs. It measures slot layout, which this change does not
  touch, and its timings match on main and on this tree. It passed alone,
  and the full poison compile package then passed on both trees.
- **386 under QEMU** failed the new listing test: the Builder checks its
  64-bit call target against a 32-bit host. The test lowers for arm64
  only, and now skips on 32-bit hosts.

**wao's measurement** (main 2e475ec against this tree, both built from
wao's current tree; arm64, core 5, GOMAXPROCS=1, ABBA, 6 runs each, after
the host had been quiet for 15 s; checksums identical in all 24 runs):

| ms | main | new |
|---|---|---|
| vector | 18.47 | 17.50 (-5.3%) |
| sqlite | 1,737.1 | 1,741.0 (flat) |
| memory | 139.3 | 139.1 |
| calls | 385.6 | 385.8 |

- The vector runs don't overlap: 18.4-18.5 against 17.5-17.6. sqlite's
  ranges overlap: 1,732-1,741 against 1,735-1,747.
- The object shrank by 256 bytes, and 20 of 1,128 functions changed.
- All of wao's suites pass, including its lower suite for amd64 under
  QEMU and its end-to-end tests.
- wao saw compile time go from 0.304 to 0.316 s (+4%, near noise).
  Lowering all 1,128 functions here, on core 5 with ABBA over two rounds,
  took the same time on both trees: medians 333-343 ms on main and
  334-340 ms with the change.
- With this change, wao's vector benchmark (17.5 ms) is ahead of
  wasmtime's (about 20 ms).
- **Keep rule:** wao faster beyond noise, nothing slower. Met.

wao has reverted its 32-bit compare change, which made no measurable
difference. The extension chains in sqlite (SXTB, then UBFX #0,#32, then
SXTW) are nyanjit's to address.

## 2026-12-02 — wao's sqlite instruction mix from Arm SPE

Follow-up to wao's sqlite profile (in "arm64 ADD with a shifted register in
the baseline engine", 2026-12-02). wao sampled both JITs with Arm SPE
(precise PC, every 4,096 operations) on nyanjit main 06cc078; the report is
under `.agents-workspace/tmp/sqlite-prof-20261202/REPORT.md`. wao reverted
its 32-bit compare change, which made no measurable difference.

Guest samples: wao about 6.18 M, wasmtime about 4.58 M (1.35x); wao later
reported its corrected count of executed instructions as 1.59x wasmtime's.
Extra samples by class, in thousands:

| Class | wao | wasmtime | Extra |
|---|---|---|---|
| extensions (sxt*/uxt*/ubfx) | 419 | 37 | +382 |
| loads, not from the stack | 1,026 | 761 | +265 |
| other ALU | 1,550 | 1,304 | +246 |
| conditional branches | 690 | 445 | +245 |
| stores to the stack | 682 | 451 | +231 |
| register-to-register mov | 415 | 267 | +148 |
| compares | 163 | 103 | +59 |
| loads from the stack | 690 | 638 | +52 |
| loads from ctx (x27) | 49 | 7 | +41 |

The extensions, as shares of all wao guest samples:
- `ldrb w`, `sxtb`, `ubfx #0,#32` (i32.load8_s): about 3.3%. A
  sign-extending load (`ldrsb w`) would remove both extensions; the IR has
  no signed narrow load today.
- `ubfx #0,#32` after an instruction that already zeroed the upper half:
  about 1.8%.
- `ubfx #0,#16` before `strh`: about 0.6%. wao narrows to 16 bits because
  OpStore16 accepts only 16- or 64-bit values.
- `ubfx #0,#32` after `blr` (call results): 0.27%.

Things wao controls, as ceilings (6 runs each, current build 1,742.0 ms):
no store bounds checks 1,712.0 ms (-1.7%); no preemption polls 1,806.0 ms
(+3.7%, slower, so not a lever).

## 2026-12-02 — Baseline engine: pins chosen per loop

Design: `.agents/docs/loop-pins-design.md`. Follows "Baseline engine: scalar
Vars enter call-free loops in registers" (2026-12-02), whose rule leaves
loops that call. No API, no FORMS row, no IR change.

**Decision:** landed on the user's word ("per-loop pinning would make sense
anyway. Land it first"), although wao measured no gain. I recommended
keeping it in scratch, because it adds allocator machinery and 0.4% of code
for nothing measurable today.

**Change:**
1. `loopPins` (with span sharing only, general registers only) picks, per
   innermost loop, pinned registers whose function-wide parts the loop
   hardly touches, and gives them to the unpinned parts it touches most.
   Weights count the accesses that reach memory unpinned (a block's reads
   before its first write, and its writes), by block depth. A swap must
   beat the owner's weight plus a store and a load on every edge into and
   out of the loop. Registers with no owner are skipped: blocks allocate
   them.
2. `pinAt(p, b)` gives a part's pinned register in a block. Every reader of
   `pinReg` that depends on the block uses it.
3. `pinTransfers` queues the moves on an edge between blocks of different
   swap sets: the outgoing part to its home, the incoming part from another
   pinned register, from the source's content for it, or from its home.
4. An `ePart` entry for a part pinned at the source is filled from that
   register.
5. Its scratch lives in the allocator state across functions. A first
   version allocated it per function: +2.2% allocations over wao's 1,128
   functions (about 9 per function), and the same listings.

**Bugs found while building it:**
- **Stale homes:** an edge filled the incoming register from the part's
  home while the source still held it dirty in a register, before the
  edge's dirty store. Fixed by moving the source's content (`addMove`).
- **Unowned registers:** swapping a register with no function-wide owner
  took one the blocks allocate. Now skipped.

**Tests:**
- `TestBaselineLoopPinListing` (arm64): nine heavy Vars in a hot nested
  loop take the pins; a following loop that calls reads six light Vars.
  Shapes: basic, a light write, a heavy write every 8th iteration, a second
  exit, a nested light loop, two light loops in sequence, a call only every
  8th iteration from a block jumping back to the header, and a light write
  before a loop that a branch can skip. At most 2 stack accesses in the
  light loop (count and callee, which the call clobbers). With the feature
  switched off, 6 of the 8 shapes fail with 4 to 11 accesses. "nested"
  passes because its innermost loop does not call, and the call-free rule
  covers it.
- `TestBaselineLoopPinRun` runs every shape at both tiers against a Go
  model.
- `TestBaselineScalarVarListing`: its "call" shape no longer expects the
  loop's loads, since that loop now takes pins.

**Planted faults** (one at a time, `./compile`, `varfuzz` and
`scenariofuzz`), all caught:

| Fault | Caught by |
|---|---|
| No store of the outgoing part at a loop edge | TestBaselineCallReserve, TestLegacyCorpus |
| The incoming part from its home, not the source's content | TestBaselineCallReserve, TestBaselineLoopPinRun |
| End parts by the function-wide pin | TestBaselineVectorControlRandom, TestScenarioTrace |
| An `ePart` entry from the home for a part pinned at the source | TestBaselineLoopPinRun ("skip") |
| Block entry by the function-wide pin | a panic in the compile tests |
| `setVar` by the function-wide pin | TestScopedVarsSweep, TestScenarioTrace |

The `ePart` fault passed every test until the "skip" shape existed. Three
other planted faults were dropped as dead or defensive code.

**Listing differential (six targets, 41,222 rows each):** amd64 1,035
rows change, arm64 1,176, riscv64 889, loong64 885, ppc64le 1,104, 386
none. A copy with
the feature switched off matches main on every row of every target. The
scratch-reuse edit changes no listing on any target, nor any of wao's
1,128 arm64 functions.

**wao's 1,128 functions** (arm64, static): 102 change. Listing lines
674,035 -> 675,959 (+0.3%), stack references 90,690 -> 91,486, spills and
reloads weighted by block depth 510.9M -> 498.1M (-2.5%), unweighted
65,502 -> 66,308 (+1.2%).

**wao's measurement** (main against the round's frozen tree, 8 runs each,
identical checksums; another job ran on the host during the timings):

| ms | main | per-loop pins |
|---|---|---|
| sqlite | 1,782.8 | 1,785.6 (flat) |
| calls | 387.5 | 387.1 |
| memory | 139.5 | 139.2 |
| vector | 17.76 | 17.72 |

- The hardware counters settle it: sqlite executes 34.124G instructions on
  main and 34.118G with the change (-0.02%).
- The object grows by 0.4% (+11.8 KB), and 103 functions change.
- **Why no gain:** the swaps land mostly in loops that run little. The hot
  loops of wao's sampling profile (f412, f77, f340, f1034, f864) gain
  little or nothing: f412's Vars are pinned already, and its stack traffic
  is values saved around the comparator call, which pins do not touch.
- **Lesson:** the static depth-weighted estimate (-2.5%) did not predict
  run time. Listing-based loop depth is also meaningless for wao functions
  that jump backward out of line; the engine's own block depth, with stubs
  counted as cold, was the better static metric, and it still missed.

**Compile time** (wao's 1,128 functions on arm64, core 5, GOMAXPROCS=1,
ABBA, 8 runs each, on a quiet host): medians 340.4 -> 343.9 ms (+1.0%;
ranges 338.2-342.2 against 342.5-345.0, no overlap). Allocations 478,238
-> 478,991 per pass (+0.16%); the first version, with per-function
scratch, made 488,950 (+2.2%).

**Gates:**
- vet on all six targets;
- the host suites, root and backend;
- the allocation-checker and poison builds;
- QEMU: root, compile and irconform on amd64, 386, riscv64, loong64 and
  ppc64le.

All pass. The QEMU runs and the first host gate ran on the version with
per-function scratch; the host gate was run again on the final code, whose
listings match it on all six targets. In that second run,
TestVariableSlotsSortScaling (the load-sensitive timing test in TODO)
failed in the parallel host suite and in the poison build, at 66x and 68x
against its bound. The compile package then passed alone in both builds.

## 2026-12-03 — Baseline engine: merged sign extensions and compare casts

From wao's sqlite instruction mix (2026-12-02, "wao's sqlite instruction
mix from Arm SPE"), the engine-only part. No API, no FORMS row, no IR
change.

**Change:**
1. **Merged sign extensions.** A 64-bit OpSignExtend from 32 bits whose
   operand is a 32-bit OpSignExtend in the same block reads that one's
   operand and extends from its width instead (`instruction`, at record
   building, before use analysis). wao's i32.load8_s compared with 0, f412's
   hottest site, goes from `ldrb; sxtb x; ubfx #0,#32; sxtw` to `ldrb;
   sxtb x`. The inner extension stays when something else reads it.
   - The same-block condition is conservative: a planted fault that drops
     it merged across blocks and still ran correctly (the listing test
     catches it). Kept, because cross-block values are threaded before the
     engine and a new cross-block read is not part of that contract.
   - Narrow sources (8 and 16 bits) are never flag sources (those are 32-
     and 64-bit only), so flagAlias's new aliases cannot read narrow flags.
2. **Compare casts.** An OpCastUnsigned of an OpCompare or OpFCompare
   result (0 or 1) narrows nothing, so its source width counts as 8 bits
   (`sourceBits`) and it lowers as a move, on the five 64-bit targets. On
   386 a 64-bit compare result is held in an XMM register; the guard keeps
   386's code unchanged.

**wao's 1,128 sqlite functions** (arm64, static): listing lines 675,959 ->
675,181; `ubfx #0,#32` 9,369 -> 8,819. wao counts 233 changed functions,
sxtw 5,268 -> 4,760, sxtb 415 -> 494, and a 3 KB smaller object.

**What is left** (static sites after this change; the forms are a FORMS
proposal to the user, `.agents-workspace/tmp/sq-20261203/forms-proposal.md`):
- `ldr w` then `sxtw`: 943 (LDRSW);
- `ldrh`/`ldrb` then a 64-bit extension: 174 (LDRSH/LDRSB X);
- 32-bit extensions, each followed by `ubfx #0,#32`: 607 after a narrow
  load, 167 elsewhere (SXTB/SXTH W);
- saturating 32-bit shifts by a masked count (`cmp; lslv; csel; ubfx`):
  204.

**Tests:**
- `TestBaselineExtendListing`: 12 shapes lower on all six targets; on
  arm64 the merged and cast shapes have no SXTW and no 32-bit UBFX, and the
  controls (the inner extension also returned, the two in different blocks,
  a 64-bit Sub cast, an outer extension narrower than 32 bits, a 32-bit
  inner extension of a narrowed parameter) keep theirs. main fails it on
  load8, load16, cast8, branch, cmp and fcmp.
- `TestBaselineExtendRun` runs every shape at both tiers against a Go
  model, with bytes and operands on both sides of each sign bit.

**Planted faults** (one at a time, `./compile`, `varfuzz`, `scenariofuzz`):

| Fault | Caught by |
|---|---|
| Merge across blocks | the listing test (it runs correctly) |
| Merge whatever the outer width | the run test ("narrower") |
| The compare-cast width on 386 | not caught: 360 386 rows change, and 386's full compile suite passes under QEMU |
| Every cast source counts as 8 bits | the run test ("wide") |
| The merge keeps the outer width | the run test ("load8") |

**Listing differential (six targets, 41,222 rows each):** amd64 and arm64
372 rows change, riscv64 and loong64 972, ppc64le 1,572, 386 none: the
value-compare shapes and OpVFCompare lowered as scalar lanes. A copy with
both changes switched off matches main on every row of every target.

**QEMU:** root, compile and irconform on amd64, riscv64, loong64 and
ppc64le pass, except TestBatchALoop on loong64. That test fails on main
042761a too, depending on the environment's size (an empty extra variable
flips it), and also with every compiled function kept mapped. It is filed
in TODO.

**Compile time** (wao's 1,128 functions, arm64, core 5, ABBA, 8 runs each):
medians 344.0 -> 343.0 ms; allocations unchanged.

**wao's measurement:**
- At wao's default 32-byte function and loop alignment, sqlite was 0.32%
  slower (1,740.1 -> 1,745.6 ms, 8 of 8 pairs) with 0.18% fewer
  instructions. Split, each change alone was within noise.
- Per-function profiles showed placement moving the top functions by 1-5%:
  f340 byte-identical but moved from 64-aligned to 32 mod 64, +2.5%; f425
  byte-identical, moved to 64-aligned, -3% to -5%.
- With every function and loop aligned to 64 on both sides (wao's scratch
  overlay), sqlite went 1,735.3 -> 1,728.8 ms (-0.37%), faster in 8 of 8
  pairs; cycles 6.757 G -> 6.751 G, instructions 34.40 G -> 34.34 G.
  calls, memory and vector flat; checksums identical; all of wao's suites
  pass.
- **Lesson:** at 32-byte alignment, any change that resizes functions
  carries about ±0.3% of placement noise on sqlite, enough to flip the keep
  rule. wao now measures try trees at 64-byte alignment on both sides, and
  reports the default-alignment numbers too.

**Gates:** vet on all six targets; the host suites, root and backend; the
allocation-checker and poison builds; QEMU: root, compile and irconform on
amd64, 386, riscv64, loong64 and ppc64le. All pass, except loong64's
TestBatchALoop as above.

## 2026-12-03 — Sign-extending narrow loads on six targets, arm64 W-form sign extension

The FORMS proposal from the merged-extensions round, approved by the user
on 2026-12-03: A (sign-extending loads) on all six targets and B (arm64
32-bit sign extension). C (a SignExtend field for 32-bit sign-extending
loads) was not proposed for approval; D (shifts by a masked count) is next.

**API and forms:**
- `Arithmetic: op.OpSignExtend` on the folded narrow general loads
  (`OpLoadOffset`, `OpLoadAddress`) sign-extends the loaded Bits to the
  register (64 bits; 32 on 386, which takes 8 and 16 bits only). No new
  exported identifier: ppc64 gained the unexported `lha`, `lwa`, `lhax`,
  `lwax`, and a word Disp that is not a multiple of 4 (`lwa` is DS form)
  is `lwz` + `extsw`, so the offset range stays that of `lwz`. POWER has
  no sign-extending byte load: `lbz` + `extsb`.
- `machine.Visit`, each target's `validVisitFields` or emitter, and the
  size functions reject other Arithmetic values, stores, 64-bit loads and
  FP destinations; `TestSizeAgreesWithEncoding` needed the store-address
  rejection documented, since it mutates every declared field.
- The load and store operand tables now declare Arithmetic, and arm64's
  `OpSignExtend` declares Bits: `clearUnused` zeroed undeclared fields
  before encoding and sizing, so without that the encoders never saw the
  new field.
- B: `arm64.ByteAssembler.SignExtendInstruction` and the TextAssembler's
  (approved signature), dispatched by `machine.Visit` through an anonymous
  interface. Bits 32 is SBFM of the W registers (SXTB/SXTH W, upper half
  zero). It replaces compile's private literal-data word form for
  OpSignExtend (`arm64WordForm` keeps only MADD).
- Every new row was assembled and disassembled with golang.org/x/arch for
  its target before the rows were written; all matched.
- riscv64's listing decoder learned `lb`, `lh` and `lw`: its jump-table
  `lw` used to print as `.word` (bytes unchanged).

**Engine:** a narrow load whose only reader is the next live record, an
OpSignExtend from the load's width, is deferred (`loadExtendsIntoNext`,
like the shift fold) and lowered at the extension as a sign-extending
load into the extension's register, folded address included
(`lowerExtendedLoad`, `lowerFoldedMemory` with a def value). An extension
narrower than the register adds the zero-extension above its width (a
CastUnsigned from 64, or 32 on 386). Only dead pure records may lie between
the two: the merged-extensions rule leaves the inner 32-bit extension dead
between the load and the 64-bit one. riscv64 (`strictAlign`) folds a 16- or
32-bit load only when marked aligned, since it otherwise loads byte by byte.
The record flag byte is full, so the mark travels as allocator state
(`signLoad`) into each target's `lower`, which sets `d = bSignedLoad` on
the load's physical record. On arm64 a 32-bit OpSignExtend uses B.

**wao's 1,128 sqlite functions** (arm64, static): listing lines 675,181 ->
673,831; 971 LDRS* and 1 LDURS*, 378 SBFM W; SXTW 4,760 -> 4,360; UBFX #0,#32
8,819 -> 8,441; 344 functions change. The proposal estimated about 1,891
from adjacent pairs; 540 `ldr w` + `sxtw` pairs stay because the loaded
word has other readers that need it zero-extended (f540: the same W19 feeds
`sub W20, W19, #1` and an address).

**Tests:**
- `TestBaselineSignedLoadListing`: 16 shapes on six targets; the fold
  appears exactly where expected (ten folding shapes, six controls: a
  second reader, a narrower extension, big-endian, a live record between, the
  next block, a store between). ppc64le byte shapes are not checked (the
  text is `lbz` + `extsb` either way).
- `TestBaselineSignedLoadRun` runs them at both tiers against a Go model,
  bytes on both sides of each sign bit, memory reset before each call.
- `TestAMD64FoldedMemorySize` covers the signed loads.
- `TestBaselineExtendListing`: "shared" and "narrower" now have no UBFX
  (B).
- A text bug found by `TestBaselineAddressFoldListing`: the arm64 unscaled
  32-bit load printed as `ldurr`; fixed.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64), all 11 caught:

| Fault | Caught by |
|---|---|
| The load has other readers | the extend run test, and the signed-load run test ("twice": the engine panics, value 3 has no location) |
| An extension from another width | the run test ("narrower") |
| Big-endian loads fold | the run test ("big") |
| Effectful records may lie between (a store) | the run test ("stored") |
| No narrowing of an extension below 64 bits | the run test ("b32") |
| 386 folds a 64-bit extension | the listing test |
| riscv64 folds an unaligned load | only the run test under QEMU riscv64 ("h64u" = 0x8080): the byte-by-byte path zero-extends, and the listing shows no `lh` |
| amd64 pkMemory size without REX.W | `TestAMD64FoldedMemorySize` |
| arm64 W-form SBFM with the wrong imms | the extend run test |
| arm64 loads in the W form (LDRSB W) | the run test |
| Adjacent records only (no dead record between) | the listing test ("merged") |

**Listing differential (six targets, 41,222 rows each):** arm64 changes 49
rows (the 8- and 16-to-32-bit sign-extension programs at both tiers, and
widen-signed vector programs, whose lanes are scalar at tier 1: B); the
other five targets change none, because the corpus has no narrow load read
only by a sign extension, so the fold's coverage there is the new listing
and run tests (run under QEMU). A copy with both changes switched off
matches main on every row of every target.

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le all pass (loong64's TestBatchALoop passed this time).

**Compile time** (wao's 1,128 functions, arm64, core 5, ABBA): 16 runs each,
medians 346.0 -> 349.5 ms, on a host where another user's unpinned build
also ran on core 5; instructions retired 113.00 G -> 112.96 G (-0.03%);
allocations unchanged. The fold's check is guarded by the opcode in
lowerRecord, so other records pay no call.

**wao's measurement:** not reported when this landed (on the user's word);
wao measures the frozen tree `.agents-workspace/tmp/wao-try-20261203d`, at
64-byte function and loop alignment on both sides and at its default.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the poison build; the allocation-checker build,
where only TestVariableSlotsSortScaling failed under load (it passes alone
under the checker, with the new tests); QEMU as above.

## 2026-12-03 — wao's measurement of the sign-extending loads

wao measured the frozen tree `wao-try-20261203d` (6028880's code) against
main 94b3823, after the round had landed ("Sign-extending narrow loads on
six targets, arm64 W-form sign extension"). wao's default is now 64-byte
function and 32-byte loop alignment; "64/64" overlays 64-byte loops. Core 5,
GOMAXPROCS=1, ABBA, 8 runs per side; another user's build and other jobs
came back during several runs, which wao marked.

| sqlite | main | this round | change | pairs faster |
|---|---:|---:|---:|---:|
| 64/64, clean runs only (n=4 and 3) | 1,738.4 ms | 1,725.9 ms | -0.7% | 7 of 8 |
| 64/64, all runs | 1,759.5 ms | 1,730.2 ms | -1.7% | 7 of 8 |
| default alignment | 1,748.7 ms | 1,728.0 ms | -1.2% | 8 of 8, ranges disjoint |

- Counters (sqlite only): instructions -1.46% at 64/64 (34.34 G -> 33.84 G)
  and -1.38% at default (34.06 G -> 33.59 G); cycles 6.864 G -> 6.806 G and
  6.925 G -> 6.841 G; backend stalls 1.626 G -> 1.524 G and 1.605 G ->
  1.563 G.
- calls, memory and vector flat; checksums identical (16 each).
- Static, as the round measured: 344 functions change, LDRS[BHW] 2 -> 973,
  SXTW 4,760 -> 4,360, UBFX #0,#32 8,819 -> 8,441, SXT[BH] W 0 -> 378; the
  object shrinks 5.4 KB (default) and 5.2 KB (64/64). f412's hottest site is
  now `ldrsb x0, [x2, x0]; cmp x0, #0; b.ge`.
- wao's suites pass: lower, cmd, link, wasm, rt, amd64 lower under QEMU,
  and e2e.
- The keep rule holds at both alignments. Unlike the merged-extensions
  round (+0.32% at 32-byte alignment, placement), this one is faster at the
  default too, removing about eight times the instructions (1.4% against
  0.18%).

## 2026-12-03 — Baseline engine: readers of a widening cast read its operand

**Finding.** 17% of the listing lines in wao's 1,128 sqlite functions
(arm64) were general register moves (114,270 of 673,831). The largest group
came from wasm's address shape: a 32-bit `Get`, `CastUnsigned` to 64, then
`AddScaled` or `Add`. The engine lowered a cast that widens as a move into
a fresh register (`w >= p.d` is a Move), although narrow values are kept
zero-extended, so the register already holds the result: `mov X2, X19; add
X2, X1, X2, lsl #0`. When the source dies at the cast, copyValue's rename
avoids the move, but a Var's pinned register or a value with later readers
keeps it.

**Change** (engine only, no API, no FORMS row):
- `castWidens`: an OpCastUnsigned to at least its operand's width, of a
  general scalar, on a target that is not wide (386 keeps 64-bit values as
  pairs).
- `forwardCasts`, after `resolveVars` and before `nextUses`, for blocks
  marked at record building: readers whose result depends only on their
  operands' register images read the cast's operand, through chains of
  widening casts. These are Add, Sub, And, Or, Xor, Mul, AddScaled,
  Compare, the immediate shifts, CastUnsigned and SignExtend, the address
  of loads and stores, and branch comparison leaves. The cast then usually
  dies and emits nothing.
- Kept on the cast: Sets, call arguments, edge arguments, results and
  stored values, whose homes and spills follow the value's width.
- Not done for hardened functions. `clampsIndex` finds a bounds check by
  the identity of the compared value and the edge argument; forwarding the
  predicate but not the edge argument dropped the speculation clamp
  (`TestStackAreaHardenClamp` caught it).
- Not done for constant sources. A widened constant index far beyond any
  displacement (0xca38) used to fold as a register index (`ldr w, [x, x]`);
  forwarded, `foldsIntoNext` saw a constant displacement that does not fit
  and emitted `movz; add; ldr` (found in f225, +151 adds).
- Not done for comparison results: defensive, since sourceBits and
  flagAlias give comparisons their own rules; no test distinguishes it (the
  planted fault that drops it is missed).

Rejected: rewriting the cast into the engine's internal copy (bOpCopy) and
forwarding every reader, as Gets are. A Set, call or edge argument would
then carry a 32-bit value where its type is 64 bits, and spill and home
widths follow the value. A backward register-preference pass (Go's desired
registers) was the planned round; this finding came first and is cheaper.

**wao's 1,128 sqlite functions** (arm64, static): listing lines 673,831 ->
662,539 (-1.7%); GP register moves 105,665 -> 95,420; extensions -323; 1,027
functions change, 738 shorter and 163 longer. The longer ones come from
allocator choices that shift with the changed live ranges (stack reloads
53,069 -> 53,364, for example f490's `mov X27` now holds another value and
X0 is spilled across a call).

**Tests:**
- `TestBaselineCastForwardListing`: nine shapes lower on six targets; on
  arm64 the widened Var as an index, as a store address, in a 64-bit signed
  compare, in a branch, a narrow Sub's zero and sign tests, and a chain of
  widenings have no register MOV; a 64-bit Var Set from the widened value
  keeps it, and a far widened constant stays a register-indexed load.
- `TestBaselineCastForwardRun` runs them at both tiers against a Go model
  (the Var overwritten after the read, negative words, stores checked).

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64), 7 of 8 caught:

| Fault | Caught by |
|---|---|
| Forwarding in hardened functions | `TestStackAreaHardenClamp` |
| Constant sources | the listing test ("far") |
| Narrowing casts forwarded | the run test ("compare") |
| 386 forwards | the cast-forward and extend listing tests |
| Sets read the operand | `TestBaselineVectorControlRandom` and the legacy corpus: wrong results, so this exclusion is needed for correctness |
| Branch comparisons not forwarded | the listing test ("branch") |
| Comparison results as sources | missed (defensive, see above) |
| Sources outside the block | `TestNarrowSyscallShapes` |

**Listing differential (six targets, 41,222 rows each):** rows change on
amd64 (1,135), arm64 (1,357), riscv64 (2,497), loong64 (2,402) and ppc64le
(3,267); 386 none. A copy with forwarding switched off matches main on every
row of every target.

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le all pass.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds; QEMU as
above.

**Windows (new host).** The user added a native Windows/amd64 host
(vienne.local). nyanjit executes only on Linux, so it cannot run generated
code there; the cross-built root and compile tests ran natively and 13
tests that need execution fail with "native execution is unsupported on
this platform" instead of skipping, on main too (filed in TODO).

**Compile time** (wao's 1,128 functions, arm64, core 5, ABBA, 8 runs each,
quiet host): medians 345.3 -> 349.3 ms (+1.2%), instructions retired
113.02 G -> 113.32 G (+0.27%), allocations slightly lower. In the profile
the new pass takes about 1% of the benchmark (forwardCasts, 0.17 s of
16.7 s). Its source walk checks the opcode before calling castWidens
(listings identical; the tree wao measured lacks that check). Accepted:
the run-time gain is twice the compile-time cost.

**wao's measurement** (frozen tree `wao-try-20261203e` against main
cffd22f; wao's tree now without its per-call stack check; core 5, ABBA,
8 runs per side, every run started on an idle machine):

| sqlite | main | this round | change | pairs |
|---|---:|---:|---:|---:|
| 64/64 | 1,711.1 ms | 1,667.1 ms | -2.6% | 8 of 8, ranges disjoint |
| default (64/32) | 1,710.1 ms | 1,670.9 ms | -2.3% | 8 of 8, ranges disjoint |

- memory -4.5% (138.9 -> 132.7 ms), vector -1.4%, calls flat.
- Counters at 64/64: cycles 6.659 G -> 6.488 G (-2.6%), instructions
  32.87 G -> 32.00 G (-2.6%); at default -2.4% and -2.5%. Cycles fall with
  instructions: the removed moves sat on dependency chains.
- Object -1.6%; `mov xN, xM` 112,969 -> 101,671 in wao's whole module;
  stack reloads +300; f412 grows 32 bytes.
- Checksums identical; wao's suites pass (lower, cmd, link, wasm, rt,
  amd64 lower under QEMU, e2e).

## 2026-12-03 — Baseline engine: zero and sign tests branch on the register

wao's Arm SPE breakdown of sqlite (2026-12-03) counted `cmp xN, #0`
directly before `b.eq`/`b.ne` at 0.53% of guest operations and before
`b.lt`/`b.ge` at 0.20%. The engine used CBZ/CBNZ only for countdown loops
under PreferCompactLoops (`compactZeroBranch`, 2026-11-28).

**Change** (engine only; the machine operations OpBranchZero and
OpBranchBit already had FORMS rows):
- `zeroTestBranch`: a predicate leaf testing a value against zero (an
  immediate 0, or a constant operand 0) branches on the register itself,
  after flag reuse (`fusedCompareBranch`) has had its chance, since reusing
  an earlier operation's flags needs no instruction at all. Equality is
  CBZ/CBNZ on arm64 and BEQZ/BNEZ on loong64 (bZeroBranch); a signed
  Less or GreaterEqual is TBNZ/TBZ on bit 63 on arm64 (bSignBranch), which
  matches the predicate's reading of the register image, so a zero-extended
  narrow value is never negative there.
- TBZ and TBNZ reach ±32 KiB: `longBranch` relaxes bSignBranch records to
  the long form (an inverted TBZ over a B) beyond that.
- Not in hardened functions: hardened comparisons set their own flags.
- The report's FlagsClobbered was set by every branch terminator; on arm64
  it is now set only when the terminator emits something other than labels,
  jumps, register branches, moves, constants, spills and reloads
  (`writesFlags`), so a function whose only branch is CBNZ reports no flags
  (TestUnreachableFlagsAreRemovedFromReport needs that exactness).
- On loong64, which has no flags, every zero test now branches with BEQZ or
  BNEZ, so PreferCompactLoops no longer changes its code.

**wao's 1,128 sqlite functions** (arm64, static, on top of the cast
forwarding): listing lines 662,539 -> 647,022 (-2.3%); `cmp xN, #0`
17,318 -> 1,787; 14,940 CBZ/CBNZ and 591 TBZ/TBNZ; 950 functions change, all
shorter.

**Tests:**
- `TestBaselineZeroBranchListing`: nine shapes on six targets; on arm64 the
  zero tests are CBZ/CBNZ, the sign tests TBZ/TBNZ #63 (including a 32-bit
  value and a constant operand 0), a SUBS's result keeps its flags, x < 5
  compares, hardened code compares; loong64 zero tests are BEQZ/BNEZ; and
  the report says flags are clobbered whenever the listing writes them,
  exactly so for shapes with no other operation.
- `TestBaselineZeroBranchRun` runs them at both tiers against a Go model,
  including a sign test whose targets lie beyond 32 KiB on both edges (the
  long form). On 386 a 32-bit value fills the register, so its sign test
  can be true (docs/ir.md, comparison width); the model first assumed the
  64-bit reading and failed under QEMU 386 at both tiers, which agreed.
- Updated for the new code: the compact-loop test (arm64 keeps SUBS for
  the countdown without the option; loong64 branches on zero either way),
  the AND test (a zero test that reads no flags may be CBZ), the call-join
  test (its jump pattern now includes CBZ and TBZ).

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64), 8 of 8 caught:

| Fault | Caught by |
|---|---|
| Register branches in hardened code | the zero-branch and flag-branch listing tests |
| Register branch before flag reuse | the AND listing test |
| Sign test on bit 31 | the run tests |
| Inverted sign test | the run tests |
| TBZ given CBZ's range | the zero-branch run test ("far") |
| FlagsClobbered false after any branch | the zero-branch listing test ("cmp5"); first planted so that it did not build, then replanted, after the report check was added |
| A nonzero immediate taken as zero | `TestARM64CompareImmediateShiftExecution` and the run tests |
| A nonzero constant operand taken as zero | `TestBaselineCompactLoops` |

**Listing differential (six targets, 41,222 rows each):** arm64 4,570 and
loong64 4,482 rows change; amd64, 386, riscv64 and ppc64le none. A copy
with `zeroTestBranch` switched off matches main on every row of every
target.

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le pass, after the 386 model fix above.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds; QEMU as
above.

**Compile time and wao's measurement:** not yet; the round landed on the
user's word before core 5 was free. wao measures the frozen tree
(`wao-try-20261203f`) against main; both results go in a later entry.

## 2026-12-03 — ZeroExtendedNarrow: a zero-extension promise for narrow arguments and results

wao's Arm SPE breakdown of sqlite (2026-12-03): i32 arguments zero-extended
on entry (`ubfx` on x1..x7, 1.93% of guest operations) and after call
results (0.31%). wao's callers always pass zero-extended values: nyanjit's
own code keeps narrow values zero-extended, and wao's host entry masks
them. The user approved the exact fields in this session on 2026-12-03,
after wao relayed the request.

**API** (as approved):
- `compile.Func.ZeroExtendedNarrow bool`: a calling convention between
  functions compiled with it. Narrow (8-, 16- and 32-bit) integer
  parameters arrive zero-extended to the register (64 bits; 32 on 386), so
  the function does not extend them again, and narrow integer results
  leave zero-extended. Callers must pass such arguments; other upper bits
  make the function's behavior undefined.
- `abi.CallEffect.ZeroExtendedNarrow bool`: the callee was compiled with
  it. Narrow integer arguments are passed zero-extended, overriding the
  riscv64 and loong64 rule that sign-extends them, and the narrow result is
  read without extending it.

**Implementation:**
- Entry (`entryExtended`): the generic, float-entry and 386 entry paths skip
  their narrowing of parameters. riscv64 and loong64 keep it: a tail call
  carries no CallEffect and passes 32-bit arguments sign-extended by the C
  rule, so a promised function reached by one would see other upper bits.
  The approved contract permits extending anyway. On 386 only 8- and
  16-bit parameters were ever extended.
- Calls (`zeroExtendedCall`): an OpCallC whose Effect promises reads its
  narrow result as it is, except through a Go-managed bridge, whose result
  returns through Go code. The riscv64 and loong64 baseline argument fixers
  and the optimized tier's bridge (`bridgeManagedCCalls`) skip their 32-bit
  sign extension for such a call.
- Results: the engines already keep narrow values zero-extended in
  registers. The run test checks it at both tiers by comparing the whole
  returned register.
- The optimized tier's own SSA lowering is unchanged at entry and after
  calls (extending is always allowed).

**Tests:**
- `TestZeroExtendedNarrowListing`: a promised callee is shorter on arm64,
  amd64 and ppc64le and unchanged on riscv64, loong64 and 386; a promised
  call is shorter at both tiers on every 64-bit target, and on riscv64 and
  loong64 it has fewer 32-bit sign extensions (ADDIW/SLLI.W by 0).
- `TestZeroExtendedNarrowRun` (both tiers): promised and unpromised callees
  are right for zero-extended arguments and leave their 32-bit result
  zero-extended. With garbage above the low words, the unpromised callee
  stays right, while on arm64 and amd64 some promised result changes:
  breaking the promise is the only way to change it. A caller whose effect
  promises gets the right results from both callees.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64), 5 of 5 caught after one test was strengthened:

| Fault | Caught by |
|---|---|
| Entry skips the extension on riscv64 and loong64 too | the listing test |
| Entry skips it without the promise | the run test (garbage arguments) |
| Any call's result read as it is | the run tests |
| The optimized tier skips sign extension for any effect | the listing test |
| The riscv64 fixer ignores the promise | at first missed: the promised caller was shorter anyway (no result extension). The listing test now counts 32-bit sign extensions on riscv64 and loong64 |

**Listing differential:** no corpus program sets the fields, so every row
on all six targets matches the zero-branch tree it is built on (41,222 rows
each).

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le pass, except loong64's TestBatchALoop in the full compile run
(memory differs, result matches: the environment-dependent failure filed in
TODO on 2026-12-03); it passes alone, with and without an extra environment
variable, and this round's loong64 listings equal the zero-branch tree's,
whose loong64 compile run passed.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds; QEMU as
above.

**wao's measurement:** not yet; the round landed on the user's word. wao
measures the frozen tree (`wao-try-20261203g`) against the zero-branch
tree, after adding the effect to its guest-to-guest direct and table
calls and compiling its functions with the field; the result goes in a
later entry.

## 2026-12-03 — Baseline engine: callee-saved registers in STP/LDP pairs

wao's Arm SPE breakdown of sqlite (2026-12-03): callee-saved registers
saved and restored one at a time, `str/ldr x19..x28`, 7.16% of guest
operations, and the frame record's separate X29 parts 2.54%.

**API** (approved by the user on 2026-12-03, as proposed): on the arm64
`ByteAssembler` and `TextAssembler`,
`SpillPair(first, second backend.Register, slot int)` and
`ReloadPair(first, second backend.Register, slot int)`: one STP or LDP of
two general registers to or from slots slot and slot+1, addressed as
Spill addresses them, while slot's offset is within 63 words (504 bytes);
LDP rejects one register twice. No machine operation selects them, so the
other targets, the optimized tier and every FORMS row are unchanged.
Rejected: OpSpill/OpReload with Bits=128 and B as the second register,
which would need rows on all six targets and teach every pass that reads
machine operations that B is written. The other targets have no 64-bit
store pair in their base instruction sets (the user asked what they would
emit: nothing; amd64/386 PUSH and POP move the stack pointer, riscv64's
Zcmp is for embedded cores and excludes Zcd, ppc64le's stmw/lmw are 32-bit
and not for little-endian mode, loong64 has none).

**Engine:**
- `calleeSaves` emits the prologue's saves and every epilogue's and
  tail-call epilogue's restores, pairing consecutive general registers in
  consecutive slots (new record kinds pkSpillPair and pkReloadPair) while
  `arm64PairFits`; D8-D15 stay single, as do saves beyond 504 bytes. With a
  nil add it counts the records, which sizes the prologue's place in front
  of the body.
- `finish` returns an error when the prologue does not fill its reserve:
  a gap would hold empty records, which are labels of block 0 (see the
  planted faults).
- The allocation checker checks a pair as its two single accesses.
- The frame record is unchanged: Go's layout puts X29 below LR's slot, so
  a pair would save no instruction, and the frame bottom is still stored
  before SP moves and before any call (wao's guard region).

**Inline epilogues.** The 36-byte limit for an epilogue copied into each
return was tuned with one restore per register. With LDP counted as 4
bytes, every general-register epilogue fits, and on wao's sqlite returns
went 2,084 -> 4,149 and listing lines +0.98% (555 functions longer). The
round counts an LDP as the two restores it replaces, so inlining is
unchanged: listing lines 647,022 -> 639,105 (-1.22%), callee-saved
`str/ldr` lines 21,449 -> 7,428, no function longer. Both were sent to wao
(trees wao-try-20261203h, this round, and wao-try-20261203i, the 4-byte
count). wao's guest code with its own side: g 2,682,456 bytes, h 2,653,264
(-1.09%), i 2,690,464 (+0.30%).

**Tests:**
- `TestSpillPair` (arm64 target): STP and LDP against the x/arch decoder
  and the text form, the same slots as two singles, both stack practices
  and Go homes, the reach (63 words accepted, 64 rejected), one register
  twice, the zero register and vector registers.
- `TestBaselineSavePairsListing`: the prologue's X19-X28 saves pair within
  504 bytes and are single beyond, no two singles within reach, and every
  epilogue restores the same registers from the same offsets, for 1 to 80
  values crossing a call.
- `TestBaselineInlineEpilogues` runs 9, 10, 64, 66 and 70 values (the reach
  boundary) and 8 values with 4 floats (D8-D11 single) at both tiers.
- Updated: `calleeSavedStores` counts both registers of an STP; the
  inline-epilogue listing test keeps "eight values share an epilogue" and
  adds the float case.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
and the arm64 target on arm64), 9 of 9 caught after one check was added:

| Fault | Caught by |
|---|---|
| A pair restored with its registers swapped | `TestScopedVarsSweep`, the scenario trace's X19 canary |
| STP one word too high | `TestScopedVarsSweep`, the X19 canary |
| Reach allowed to 64 words | the save-pair listing test, the inline-epilogue run test and the vector sweeps (the encoder rejects the pair, so compiles fail) |
| A pair counted as two records when reserving the prologue | at first missed: the gap held block 0's labels, which change only hardened code (a barrier after each label; 1,077 hardened rows). `finish` now rejects the gap, and the fault fails compiles |
| The checker's second access at the first slot | the allocation-checker build (many compile tests) |
| FP registers paired | the inline-epilogue, call and managed-gateway tests (the encoder rejects the pair, so compiles fail) |
| LDP encoded as STP | `TestScopedVarsSweep`, the X19 canary |
| The text form of LDP printed as stp | `TestSpillPair`, the call-reserve and save-pair listing tests, `TestARM64EntriesRestoreEveryPreservedRegister` |
| An LDP counted as 4 bytes for inlining | `TestBaselineInlineEpilogueListing` (in the same run `TestVariableSlotsSortScaling`, a timing test, failed under the host's load) |

**Listing differential (six targets, 41,222 rows each):** arm64 changes
3,767 rows (Harden 1,077, nat/C 908, ext/C 908, ext/Go 812, NoUse 62), no
row changes its status; amd64, 386, riscv64, loong64 and ppc64le none. A
copy with pairing switched off matches main on every row of every target.
The reserve check left the arm64 and amd64 listings byte-identical.

**QEMU:** not run: no other target's listing changed.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds; after
the reserve check, the compile suites in all three builds and vet of
`compile` on six targets again.

**wao's measurement:** not yet; queued behind the zero-branch and promise
trees. The landed code is tree h plus the reserve check.

## 2026-12-04 — Baseline engine: 32-bit sign-extending loads into W registers

wao's Arm SPE histogram of sqlite on main 6dbc783 (2026-12-03): 0.70% of
guest operations are a 32-bit zero-extension right after a sign-extending
byte or halfword load into X, `ldrsb x19, [x1, #1]; ubfx x19, x19, #0, #32`
(0.51% with an immediate offset, 0.19% with a register offset), from an
i32 `load8_s` (OpLoad8, then OpSignExtend 8 -> 32); f864's byte-scan loop
runs it on every iteration. This was form C of the sign-extension FORMS
proposal, left unproposed then.

**API** (approved by the user on 2026-12-04 as option A, as written): on
the arm64 `ByteAssembler` and `TextAssembler`,
`SignedLoad32(i machine.Instruction) error`: NarrowMemory for a folded
sign-extending byte or halfword load (OpLoadOffset or OpLoadAddress with
Arithmetic op.OpSignExtend, Bits 8 or 16) into the W register, LDRSB or
LDRSH W (LDURSB/LDURSH W for an unscaled offset), which leaves the upper 32
bits zero; anything else is rejected. No machine operation selects it.
Rejected, option B: a machine.Instruction field (such as ExtendBits) on the
folded loads, with rows on all six targets; it would also give amd64
`movsx r32`, but wao measures arm64 and did not ask for it.

**Encoder:** `foldedNarrowMemory` takes a W flag (opc 11 in place of 10);
the text form moved into a TextAssembler helper with the same flag.

**Engine:** `lowerExtendedLoad` asks `signedLoad32` before adding the
zero-extension above an extension narrower than the register: on arm64, for
an 8- or 16-bit load extended to 32 bits whose physical record is the last
one emitted (pkOp or pkMemory with d bSignedLoad), it sets d to
bSignedLoad32 and the zero-extension is not added. The shared encoding
(`baselineEncodeMemory`, `baselineSignedLoad`) sends such a record to
SignedLoad32 through an interface; other targets never set it.

**wao's 1,128 sqlite functions** (arm64, static, on top of the STP/LDP
round): the 401 `ldrsb/ldrsh x` + `ubfx #0,#32` pairs become 401 W-form
loads; listing lines 639,105 -> 638,704; 104 functions change, none longer.

**Tests:**
- `TestSignedLoad32` (arm64 target): scaled, unscaled (+1, -256) and
  indexed (scale 1 and 2) forms against the x/arch decoder and the text
  form, against NarrowMemory's X form at the same address, and the
  rejections (32- and 64-bit loads, zero-extending loads, stores, unfolded
  loads, vector registers, big-endian halfwords, a misaligned scale).
- `TestBaselineSignedLoadListing` gains b32i (register index) and h32u
  (unaligned, unscaled) shapes; on arm64 the four 32-bit shapes load a W
  register with no UBFX #0, #32 after them, and the others (b16, the 64-bit
  extensions) do not. `TestBaselineSignedLoadRun` runs the new shapes at
  both tiers.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
and the arm64 target on arm64), 7 of 7 caught:

| Fault | Caught by |
|---|---|
| SignedLoad32 encodes the X form | `TestBaselineSignedLoadRun` (b32 negative bytes) |
| W form for extensions of any width | `TestBaselineSignedLoadRun` (b16) |
| Zero-extension dropped, load left X | `TestBaselineSignedLoadRun` |
| The text form prints X | `TestBaselineSignedLoadListing` |
| 32-bit loads accepted | `TestSignedLoad32` |
| The shared helper ignores the W mark | `TestBaselineSignedLoadRun` |
| The arm64 pkOp path ignores the W mark | `TestBaselineSignedLoadRun` |

`TestVariableSlotsSortScaling` (wall-clock, filed in TODO as flaky under
load) failed once in a fault run.

**Listing differential (six targets, 41,222 rows each):** no row changes
on any target against the STP/LDP round, nor for a copy with
`signedLoad32` switched off: the corpus has no byte or halfword load
sign-extended to exactly 32 bits, so the dedicated tests and wao's listing
carry this round's coverage.

**QEMU:** not run: no other target's code changes.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds.

**wao's measurement:** not yet (tree wao-try-20261204j, the STP/LDP round
with the reserve check, plus this round).

## 2026-12-04 — Baseline engine: dead initial zeros

wao asked (2026-12-04) for an API to declare a Var without an initial value:
ProgramBuilder.Var requires one, so every Wasm local starts from a zero,
and in wao's sqlite (main 6dbc783 with wao's inlining, dumps da.RH) the
prologues held 5,280 `mov xN, #0` and 2,010 stores of those zeros before
the first branch, the stores 0.67-0.95% of guest operations by SPE. Only
789 of the module's 6,477 declared local words are read before written on
some path. Done without new API, with wao's agreement: an "unspecified
until set" contract would let a hardened program observe stale register
contents, and nyanjit's own Var liveness already knows which zeros are read.

**Where the zeros came from.** Edge liveness (`partLiveness`) already kept
an edge from storing a part that every successor sets first; only 13 of
f77's zeros were stored for that reason (a witness search over its
blocks). The rest had two causes:
- One IR zero initializes every local, and a value names one Var part
  (`vpart`) whose content evicting the value's register writes back. Each
  declaration therefore wrote the previous Var's zero to its home
  (`writeBack` in `setVar`), a chain of `movz X16, #0; str X16`. `vpart` is
  an optimization (without it an evicted value goes to a pool slot and the
  edge copies it), and a constant needs no register to be stored (`moveTo`
  rematerializes it), so a Set of a constant (`fixedValue`) no longer names
  the part: the Vars one constant initializes stay dirty side by side.
- A pinned part's Set always moved the value into its register. Now
  `deadPinnedSets` marks, in the entry block, each Set of a pinned scalar
  part whose register content nothing reads: every Get of the block reads
  the value a Set before it left as a copy (`resolveVars`), so the register
  is read only through the part's content at the block's end; a Set is dead
  when a later Set of the part follows in the block, or when it is the last
  and the part is not live out. `setVar` then moves nothing. Part liveness
  now covers pinned parts too (they were skipped, except where parts share
  registers): every other reader either skips pinned parts or already
  handled them on the sharing path.

**wao's 1,128 functions** (arm64, static): before the first branch, `movz
#0` 5,280 -> 528 and zero stores 1,922 -> 3 (f77: 45 and 36 -> 1 and 0);
listing lines 600,058 -> 593,962 (-1.02%). 11 functions grow by 1-3 lines:
a zero that one successor reads is stored in that edge's stub, after a
jump, instead of in the prologue for every path.

**Tests:**
- `TestBaselineDeadInitialListing` (arm64): 14 Vars from one zero, twelve
  set on both arms of a branch before any read, one set on one arm only,
  one read before set in a loop: at most 3 zeros before the first branch
  (main has 13).
- `TestBaselineDeadInitialRun` runs it at both tiers on every target:
  the one-arm Var and the loop accumulator read their zeros.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64):

| Fault | Result |
|---|---|
| The last Set ignores live-out | caught: `TestLegacyCorpus` (wrong results) |
| A Get counts as no read | equivalent: every Get is a copy by then; the scan's Get branch was dead and is removed |
| deadSet consulted in any block | equivalent: deadSets is empty outside the entry block; the check is removed |
| No Go-call guard | equivalent: pinVars pins nothing with a Go call; the guard is removed |
| No value names its part | results equivalent (vpart is an optimization, above); 1,747 arm64 listing rows change, which the differential shows |
| Pinned parts left out of liveness | caught: `TestAggregateSliceFieldLoop`, `TestARM64FloatConstantAcrossCallAndLoop` and others |

**Listing differential (six targets, 41,222 rows each):** 20 rows change
on every target (conf/control/irreducible and multiway, every
configuration), none changes its status. A copy with both changes
switched off, keeping pinned parts in liveness, matches main on every row
of every target: the liveness change alone changes nothing. The three
equivalent removals left every target's rows and wao's 1,128 listings
byte-identical.

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le pass, except loong64's compile run, where TestBaselineScalarVarRun
failed once ("set", baseline, count 30: buf[40] still held its initial
value while the result was right); it passes alone on the round and on main.
The test hands the generated code `uintptr(&buf[0])` of a buffer that does
not escape, so the buffer may live on the goroutine stack, which moves when
the stack grows; the same likely explains TestBatchALoop's loong64 failure
(TODO). The round's listings are deterministic and equal on every run.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the poison build; the allocation-checker build,
where `TestVariableSlotsSortScaling` (wall-clock) failed as in every full
`./compile` run that day (also on main, and in the jump-table tree) and the
rest passed with it skipped.

**wao's measurement:** not yet.

## 2026-12-04 — Jump tables re-measured, dropped again

The user asked to let wao re-measure the baseline engine's jump tables for
dense TermSwitch (the 2026-11-27 experiment, "Baseline Vars take
caller-saved registers when the calls are cold; jump tables do not pay"),
ported to main 5383f2d without its cold-call parts (tree
wao-try-20261204k). On wao's da.RH dumps 22 functions used a table, f77
(the VDBE interpreter) two, its dispatch included; code -0.14%.

wao's measurement against tree j (ABBA on core 5, GOMAXPROCS=1, 4 rounds
x -n 5; counters at sqlite=100000 minus sqlite=1; checksums identical):
- wao's frozen source: 64/64 flat (k 1614.5 against j 1619.4 ms, j's mean
  holding one 1653 ms outlier; without it 1614.7), default -0.15%;
  cycles -0.3% and -0.25%, instructions -1.4%, frontend stalls +15% and
  +13%.
- wao's current tree (its inlining): 64/64 flat; default about +0.6% in
  the unloaded rounds, cycles +1.1%, instructions -1.7%, backend stalls
  +3.9%.
- calls, memory and vector unchanged; code -0.12%.

Fewer instructions again buy no cycles: the table's load and indirect
branch cost what the compares cost, and the frontend stalls grow. Dropped
by the keep rule (faster beyond noise, nothing slower); not landed.

## 2026-12-04 — Tests: Go buffers handed to generated code live on the heap

The loong64 failures of TestBatchALoop (filed 2026-12-03: memory differs
from irinterp's, the result matches, an empty extra environment variable
flips it) and of TestBaselineScalarVarRun (2026-12-04, a full run of the
dead-initial-zeros round: buf[40] still held its initial value) were test
bugs, not codegen. Both tests hand generated code (TestBatchALoop also
irinterp) a Go buffer's address as an integer. Escape analysis
(`-gcflags=-m`) kept the buffers on the goroutine stack: TestBatchALoop's
`buffer()` closure is inlined, and its `make([]byte, 128)` "does not
escape". A goroutine stack moves when it grows, and an address held as a
uintptr is not updated, so stores made after a growth during the call land
in the freed old stack. `runtime.KeepAlive(&x)` does not prevent this: the
compiler treats it as an intrinsic, and x still does not escape.

**Evidence:**
- A host demonstration (scratch only): a stack buffer's uintptr, the stack
  grown by about 1 MiB before the call, generated code storing 0x1234
  through it: without growth the buffer holds 0x1234, with it 0.
- loong64 under QEMU, TestBatchALoop and TestBaselineScalarVarRun with 30
  random environment paddings each: main failed 4 of 30 (TestBatchALoop),
  the fixed tests 0 of 30.

**Fix:** a helper per test package that needs it (`compile_test`,
`scenariofuzz`, and beside its only user in the amd64 and loong64 target
mask tests), `onHeap[T any](p T) T`, which passes its argument to a
function called through a variable, so it escapes; unlike a global sink it
races with nothing under t.Parallel. Slices are allocated through it and
arrays pass their address to it. The sites: every `unsafe.Pointer(&x...)`
in test files (137 in 74 files) classified by escape analysis per GOARCH
(each package's tests built with `-m` for all six targets, the target
packages for their own), with the 48 the classifier could not decide read
by hand: mmap and Scratch memory, globals, helper results that escape, and
`runtime.Pinner` users are safe; 16 files changed. Re-running the analysis
leaves six "stack" verdicts, all false (`bytes.Repeat` allocates in its
callee, `zzMemory` returns a global's slice, `f32input` is a global), and
`moved to heap` or `escapes to heap` at every fixed site.

**Gates:** vet of the edited packages on their targets; the host suites,
root and backend; QEMU: the amd64 and loong64 target packages and 386
`./compile` (sys386) pass, and the loong64 sweep above. No codegen
changes, so no listing differential.

## 2026-12-04 — Baseline engine: sign tests and masks of narrow sign extensions

wao's Arm SPE histogram of sqlite on main 6dbc783 (2026-12-03): a sign
test of a sign extension, `sxtb x1, w1; tbz x1, #63` for `sext(x, 8->64) <
0`, 1.08% of guest operations (f340, the varint decoder, which Wasm writes
as i32.lt_s(load8_s(...), 0)); and an AND of a sign extension with its
width's mask, `sxtb w13, w1; and w14, w13, #0xff`, 0.65%. No API.

**Sign tests (arm64):** `signTests` runs per block after cast forwarding:
a leaf of the block's branch that compares a 64-bit sign extension (from n
bits, in the block) with zero by BranchLess or BranchGreaterEqual reads
the extension's operand instead and records n (bPred.signBits);
`branchCompare` emits it first, as TBNZ/TBZ on bit n-1 of the operand's
register (bNarrowSignBranch, w = n; the long form beyond ±32 KiB like
bSignBranch's). The extension dies when nothing else reads it. Kept as
they were: hardened code, leaves that mirror an operation's flags
(hasAnchor, overflow tests), a 32-bit extension compared with zero (its
64-bit register image is never negative; the test stays a compare), and a
32-bit test of an ADD, SUB or AND in the block, whose ADDS/SUBS/ANDS sets N
from bit 31 for flag reuse (`adds w; b.mi` against `add w; tbnz w, #31`,
the same count; TestBaselineFlagBranchListing caught the first version,
which took them over).

**Masks (all targets):** at record creation (`maskedExtension`), an AND of
a sign extension in the block from n bits with the mask of the low n bits
is the operand's low n bits zero-extended: when the operand is exactly n
bits wide (zero-extended in its register) the AND becomes a widening
OpCastUnsigned of it, which cast forwarding makes its readers read
through; when it is wider, but no wider than the AND, the AND reads it
directly. Not in hardened code.

**wao's 1,128 functions** (arm64, static, against main with the dead
zeros): sign extensions before TBZ/TBNZ #63 440 -> 3, now 566 TBZ/TBNZ on
bit 7, 15 or 31; adjacent `sxtb/sxth w` + `and #mask` 15 -> 0; listing lines
593,962 -> 593,498 (-0.08%). f340: 227 -> 219 lines, its `ldrsb w; and
#0xff` a plain `ldrb`.

**Tests:** `TestBaselineNarrowSignListing` (arm64, plain and hardened)
and `TestBaselineNarrowSignRun` (both tiers, hardened or not, every
target): sign tests from 8, 16 and 32 bits, of a wider operand's low byte,
with a constant operand 0, with the extension also read, over bodies past
TBZ's reach, of a 32-bit extension (negative only on 386), and of a 32-bit
sum (ADDS kept); masks at 32 and 64 bits, of a wider operand, and a
mismatched mask (control). The listing test fails 20 ways on main.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
on arm64), 8 of 8 caught after two shapes were added:

| Fault | Caught by |
|---|---|
| The bit tested is w, not w-1 | the run and listing tests |
| The bit test inverted | the run tests |
| A 32-bit extension rewritten too | at first missed; caught by the lt8to32 shape added for it (a 32-bit image is never negative on 64-bit targets) |
| No flag-reuse guard for 32-bit sums | `TestBaselineFlagBranchListing` |
| Any mask taken as the width's | the run tests |
| A wider operand taken as exactly n bits | the run tests |
| A nonzero constant operand taken as zero | the run tests |
| The narrow sign branch given the conditional branch's reach | at first missed; caught by the lt8far shape added for it |

**Listing differential (six targets, 41,222 rows each):** arm64 460 rows
change, none in status; the other five none (the corpus has no masked
extension). A copy with both rewrites switched off matches main on every
row of every target.

**QEMU:** root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le pass. The run test first failed on riscv64: hardened control flow
is unsupported there (no speculation barrier), and the test now skips a
hardened compile that reports ErrUnsupported, as the switch tests do.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds (with
TestVariableSlotsSortScaling skipped, as filed).

**wao's measurement** (tree wao-try-20261204m against l, ABBA on core 5,
GOMAXPROCS=1, 8 pairs; counters sqlite=100000 minus sqlite=1; checksums
equal; calls, memory and vector unchanged):
- wao's frozen source (as for h..l): 64/64 -0.69% (M faster in all 8
  pairs), instructions -0.9%, cycles -0.9%; default -0.45% (all 8 pairs),
  instructions -0.85%, cycles -0.4%.
- wao's current tree, which now rewrites sign tests of 8- and 16-bit loads
  into unsigned compares itself, so little is left: 64/64 -0.38% (7 of 8),
  default +0.8%, over 5 shuffled function layouts +0.37% (4 of 5 slower),
  with instructions -0.16%. wao traced it: almost all of it is f77 (the
  VDBE interpreter, +4.6% samples), which starts at the same address and
  only gained 11 TBZ/TBNZ #31 for SXTW+TBZ #63 (24 fewer instructions);
  one unchanged block moved 96 bytes and now crosses a 64-byte line, and
  its samples went 160 -> 941 (its B.EQ 3 -> 137), an address effect, as
  identical functions elsewhere moved by -1.4% to +2.8%.
- code: frozen 2,627,016 -> 2,625,856 bytes, current 2,854,208 ->
  2,852,416.

## 2026-12-04 — wao's measurement of the dead initial zeros

wao timed tree wao-try-20261204l (the dead initial zeros, landed as
7db41f6) against j (ABBA on core 5, GOMAXPROCS=1, 8 pairs; counters
sqlite=100000 minus sqlite=1, 2 runs; checksums equal; calls, memory and
vector unchanged):
- wao's frozen source: 64/64 +0.86% (L slower in all 8 pairs),
  instructions -4.3%, cycles +0.5%, backend stalls +7%; default -0.84% (L
  faster in all 8), instructions -4.1%, cycles -0.8%, backend stalls +7%.
- wao's current tree: 64/64 +0.28%, instructions -1.9%, cycles +0.3%;
  default -0.3% to -0.4%, instructions -2.4%, cycles +0.1%.
- code -0.9% (2,651,728 -> 2,627,016 and 2,879,056 -> 2,854,208 bytes).
The sign follows the alignment: layout noise around zero. As with the jump
tables, fewer instructions do not become fewer cycles; the zeros removed
were cheap (a move of zero is likely eliminated at rename). Keeping it
for the instructions and code it saves, or reverting it by the keep rule,
is the user's decision.

## 2026-12-04 — wao's measurements of the 2026-12-03/04 rounds

wao timed the frozen trees on its frozen source (quiet ABBA on core 5,
GOMAXPROCS=1, 4 rounds x -n 5; checksums identical; counters perf stat at
sqlite=100000 minus sqlite=1; Q = ad9eb85). sqlite in ms, 64/64 and
default alignment:

| Tree (round) | 64/64 | default | Counters and other benches |
|---|---|---|---|
| f against Q (zero and sign register branches, 213a4a0) | 1665.7 vs 1670.3 (-0.3%) | 1670.4 vs 1674.4 (-0.2%) | instructions -2.5% / -3.0%, cycles +0.5% / -0.5%; lightly loaded host, within noise |
| g against f (ZeroExtendedNarrow, 6dbc783, with wao's promise) | 1649.7 vs 1663.6 (-0.8%, every pair) | 1670.5 vs 1667.8 (+0.16%) | default: frontend stalls +28% with instructions -1.5% (alignment); calls -7% / -5% |
| h against g (STP/LDP pairs, b498c1e) | 1632.8 vs 1650.1 (-1.0%) | 1627.3 vs 1671.0 (-2.6%) | instructions -2.5%, cycles -1.1% / -2.6%, backend stalls +7%; calls at 64/64 375.6 vs 359.2 (+4.6%), at default -0.8%: back to f's 64/64 level, likely alignment, but a slowdown by the keep rule |
| i against h (LDP counted as 4 bytes for inlining) | 1627.2 vs 1633.7 (-0.4%, every pair) | 1624.4 vs 1626.4 (-0.1%) | frontend stalls -14% at 64/64; nothing slower |
| j against h (W-form sign-extending loads, 7d0f47a) | 1611.9 vs 1634.0 (-1.35%, every pair) | 1619.1 vs 1624.5 (-0.33%, 7 of 8) | 64/64 cycles -1.4%, instructions -0.8%, frontend stalls -12%; default cycles -0.5%, instructions -0.7%; calls +1.0% at default |

wao's suites (lower, cmd, link, wasm, rt, amd64 under QEMU, e2e) pass on
h, i and j. Per-run times: wao's scratchpad abba-*.txt. i passes the keep
rule against h, so the inline limit takes its rule (next entry).

## 2026-12-04 — Baseline engine: an LDP counts its own bytes for inline epilogues

The STP/LDP round (b498c1e) counted an LDP as the two restores it
replaces when deciding whether a return carries its own epilogue (the
36-byte limit), so inlining stayed as it was; tree i counted an LDP as its
4 bytes, so every general-register epilogue fits. wao measured i against h
(previous entry): -0.4% at 64/64 (every pair), -0.1% at default, frontend
stalls -14%, nothing slower, so the limit takes i's rule. The limit stays
36 bytes: six restoring instructions, whose LDP pairs restore all ten
X19-X28; epilogues with D8-D15 still exceed it more often.

**wao's 1,128 functions** (arm64, static, against main eaca8a0): returns
1,703 -> 3,176, listing lines 593,498 -> 603,646 (+1.71%), 590 functions
change, 576 longer.

**Tests:** TestBaselineInlineEpilogueListing again expects eight values
across a call to inline their epilogue (four LDP), and eight values with
four floats (D8-D11 single) to share one.

**Planted faults** (`./compile`, `varfuzz`, `scenariofuzz` on arm64), 2 of
2 caught by TestBaselineInlineEpilogueListing: an LDP counted as 0 bytes
(the float case inlines its epilogue), and as 8 again (eight values share
one).

**Listing differential (six targets, 41,222 rows each):** no row changes
on any target: the corpus has no function that saves seven or more
general registers and returns from more than one place, the only case the
rule changes. wao's listings and the epilogue test cover it.

**QEMU:** not run: only arm64 code changes.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds.

## 2026-12-04 — Compile cost of the 2026-12-03/04 rounds

The rounds from the zero and sign register branches through the inline
epilogue rule (ad9eb85 -> dc7551b: register branches, ZeroExtendedNarrow,
STP/LDP pairs, W-form sign-extending loads, dead initial zeros, sign tests
and masks of narrow sign extensions, the LDP inline rule) were landed
without a compile-time measurement. Measured together: BenchmarkZZCompile
lowering wao's 1,128 sqlite functions (da.RH dumps, arm64 baseline) per
iteration, user-mode instructions (perf stat) of 11 iterations minus 1, so
the dumps' loading cancels, alternating the binaries, two rounds on core
17 (core 5 was busy with another project's build; instruction counts do
not depend on the load): 8.730 -> 8.750 billion instructions per pass
(+0.23%, within the runs' own spread of about 0.3%). Allocations 563,138 ->
563,216 per pass (+0.014%). Wall time on the loaded host, 6 runs each:
374.5 -> 377.4 ms (+0.8%, noise of the same size).

## 2026-12-04 — Baseline engine: the AAPCS64 frame record for arm64 C frames

wao's Arm SPE breakdown of sqlite on main dc7551b (2026-12-04): the frame
record is still 2.9% of guest operations (`str x30, [sp, #-N]!` 0.95%,
`stur/ldur x29, [sp, #-8]` 0.98%, `sub x29, sp, #8` 0.50%, `ldr x30, [sp],
#N` 0.47%). Pairing FP and LR inside Go's layout (LR at 0(SP), FP at -8(SP))
takes as many instructions as today; the AAPCS64 record at the frame's
bottom takes two to open and one to leave. For C frames it is also the
platform's own layout, and Go's keeps the saved X29 below SP for the whole
body, where, with no red zone on Linux arm64, a signal handled on the same
stack could overwrite it (Go handles signals on a separate stack; a C thread
calling a nyanjit C function need not). The other targets keep no frame
pointer, or move SP as they store (ppc64le `stdu`, 386 pushes), or have a
red zone (amd64, ppc64le); riscv64 and loong64 store RA one instruction
before SP moves (TODO).

**API** (approved by the user on 2026-12-04 as proposed, the doc comments'
range corrected from 16..512 to 16..496: a post-indexed LDP reaches only
+504): on the arm64 `ByteAssembler` and `TextAssembler`,
`FrameRecordEnter(frameBytes int)` (`STP X29, X30, [SP, #-N]!; MOV X29,
SP`), `FrameRecordLeave(frameBytes int)` (`LDP X29, X30, [SP], #N`) and
`TailCallRecord(frameBytes int)` (that LDP and `BR X16`). No machine
operation selects them; OpFrameEnter keeps Go's layout.

**Engine:** an arm64 function with the C ABI, the platform stack and no
Go-managed context (`frameRecord`) reserves stack slot 0, LR's address in
the record: the areas start at slot 1, their zeroing skips slot 0, and the
reserved slot alone does not make a frame. `finish` marks the frame enter,
leave and tail-call records (sub 1) when the frame is 16 to 496 bytes;
larger frames keep Go's form and leave slot 0 unused. Such a function makes
no Go calls (rejected for a C function that is not Go-managed) and has no Go
call homes (Go ABI only). X29 points at the record, which a frame-pointer
unwinder reads as it reads Go's ([x29] the caller's FP, [x29+8] LR).

**wao's 1,128 functions** (arm64, static, against main dc7551b): 1,075
frames open with the record; Go-layout small frames 1,019 -> 0 (the larger
ones keep the X17 form); listing lines 603,646 -> 599,077 (-0.76%). f131,
the most-called function: `stp x29, x30, [sp, #-144]!; mov x29, sp`.

**Tests:**
- `TestFrameRecord` (arm64 target): the three forms against the x/arch
  decoder and the text form for 16..496-byte frames, and the rejected
  sizes (0, 8, 24, 512, 1024).
- `TestBaselineFrameRecordListing`: earlyReturnBuild with 1 to 80 values
  across a call: every frame up to 496 bytes opens with the record and
  leaves with an LDP of its size, larger ones keep Go's form; a Go-ABI
  frame keeps Go's layout; a leaf with nothing in its frame takes none. It
  fails 29 ways on main.
- Updated: the save-pair listing test finds an epilogue by either leave;
  the allocation-check layout mirror gains `frameRecord`.
- The run tests (tail calls, hardened code, entries and calls at both
  tiers) execute the record frames on the arm64 host.

**Planted faults** (one at a time; `./compile`, `varfuzz`, `scenariofuzz`
and the arm64 target on arm64), 5 of 6 caught, the sixth equivalent:

| Fault | Result |
|---|---|
| LDP restores X29 and X30 swapped | caught: crashes in the compile suites (sigpanic), TestFrameRecord |
| The area zeroing overwrites LR's slot | caught: the stack-area run tests (TestStackAreaPlacement and others) |
| No slot reserved: spills overwrite LR | caught: crashes in the compile suites (sigpanic) |
| The record form with Go calls or Go homes | equivalent: such a frame can have neither; the guard is removed |
| The reserved slot alone makes a frame | caught: TestBaselineLeafSyscallNeedsNoFrame, TestBackendInstructionBudgets, the new listing test |
| The record form up to 512 bytes | caught: the encoder rejects 512 |

**Listing differential (six targets, 41,222 rows each):** arm64 3,767
rows change, none in status; the other five none. A copy with the frame
record switched off matches main on every row of every target, and the
guard's removal left arm64's rows byte-identical.

**QEMU:** not run: only arm64 code changes.

**Gates:** vet on all six targets (root and backend modules); the host
suites, root and backend; the allocation-checker and poison builds.

**wao's measurement** (tree wao-try-20261204n against dc7551b, both with
wao's current tree and its memory.copy/fill stubs; core 5, GOMAXPROCS=1,
quiet ABBA, 8 runs a side; counters sqlite=100000 minus sqlite=1):
- 64/64: sqlite 1360.6 -> 1362.1 ms (+0.1%, within the runs' spread);
  calls 376.1 -> 354.8 ms (-5.7%); memory and vector flat.
- default: sqlite 1351.3 -> 1341.7 ms (-0.7%, every n run faster but one
  pair); over 5 function orders 1351.1 -> 1342.0 ms (-0.67%), the spread
  narrower (1345.8-1354.4 against 1340.9-1342.9); calls 355.0 -> 352.8.
- instructions -0.8% at both; cycles -1.1% at default, +0.1% at 64/64;
  frontend stalls -21% and -7%; backend stalls +0.7% and +1.6%.
- code 2,892,568 -> 2,871,888 bytes (-0.7%). Nothing on wao's side reads
  the saved FP at [sp-8].

## 2026-12-05 — Miscompile: loop pins swapped out one of two owners sharing a register

**Found** while verifying another round: the scoped-variable sweep at 2,000
seeds (`NYANJIT_VAR_SWEEP=2000`, above the default size) fails at index 1260
in configuration Compile/C/Platform (the optimized tier, which is the
baseline engine), leaf variant, no FP: got 0xe35428c35976442c, want
0xbaf28d766f8887b0. Main fails the same way; the default sweep never reaches
that index.

**Bisect** (index 1260 at each commit): 6bce094 passes, b8bc664 "compile:
pins chosen per loop for loops that call" (2026-12-02) fails, and so does
every commit since. With `loopPins` switched off on main, index 1260
passes, and so do all 2,000 seeds.

**Reduction** (varfuzz's minimizer, made to generate leaf programs, with the
failing arguments): a loop of one iteration with nested scopes, about two
dozen Vars, Var rotations and a constant branch, returning 0 instead of
0xe60ea26b28a81c67. On arm64 `movz X13, #1` (Var v23) is followed at once by
`movz X13, #0` (another Var), and v23 is later read from X13.

**Cause:** with more Vars than pin registers, parts whose blocks do not
overlap share one register (several owners, `pinShortage`/`pinPart`), and
`loopPins` then runs even without calls. For a loop it offers each owned
register for a swap, taking as the part to swap out the last owner whose
span overlaps the loop. With two owners inside the loop, only one was
swapped out: the other kept the register in the loop while the loop's part
was given it too.

**Fix:** a register with more than one owner active in the loop is not
offered for a swap (owners that share it take turns inside the loop, and no
single part can leave it for the loop's part).

**Regression test:** `TestReproLoopPinSharedOwners` (compile/varfuzz), the
reduced program: main returns 0x0, the fix 0xe60ea26b28a81c67.

**Verification:** on main the 2,000-seed sweep fails two batches: 1216..1279
(index 1260's wrong result, then generated code that never returned) and
1856..1919 (generated code that never returned: a clobbered loop counter).
With the fix, and with loopPins switched off, all 2,000 seeds pass.
The listing differential (six targets, 41,222 rows each) and wao's 1,128
sqlite functions are unchanged: no corpus program and no wao function has
two owners of one register inside a swapping loop. Gates: vet on six
targets, the host suites, root and backend, the allocation-checker and
poison builds.

**Test layers:** the default sweep (small) and the corpus never reached
the shape; the 2,000-seed sweep did, three days after the change landed.

## 2026-12-05 — Baseline engine: a taken edge's moves before its branch

wao's Arm SPE breakdown of sqlite on dc7551b (2026-12-04): unconditional
jumps 1.78% of guest operations against wasmtime's 0.47%. Classified by
wao's per-instruction samples on the profiled build's listings: 55% of the
jump samples end a block whose successor is not next (joins, the bottoms of
switch compare trees, wao's out-of-line poll blocks), 30% are the jump back
from an edge stub, 14% follow a conditional branch. A block-placement rule
that lays a jump's target after it when the target has one predecessor
would remove none: no sampled jump goes to such a block. 89% of the stub
jumps' samples are stubs of one instruction (a register move, a store of a
Var part to its home, a constant), 89% of them on forward edges.

**Change** (arm64, not hardened): when a branch's taken edge needs moves
(a.moves) that both paths may run, `hoistableMoves` lets them go before the
branch instead of into a stub after the body: at most two, each into a
register that holds no value, is not pinned and is allocatable, or a store
of a dirty Var part's current content to the part's home (terminate has
vacated the home, so the other path sees the content it already holds).
Branch lowering allocates no register (predicate operands not in registers
are loaded into the transit and cycle registers), and arm64 moves, constants,
loads and stores leave the flags, so flag reuse by the branch is unchanged.
The taken path then runs the move and one branch instead of a taken branch
to the stub and a jump. Not taken: edges that clamp (hardened) or reload
pinned vector constants. Rejected: stores to any slot (a parameter slot of
the target may hold a value the other path still needs) and other targets
for now (amd64 and 386 may zero a register with XOR, which writes the flags
a fused branch reads).

**wao's 1,128 functions** (prof15 dumps, arm64, static, against main
c7dd968; the loop-pin fix since changes none of them): unconditional jumps 31,464 -> 27,396 (-12.9%), listing lines
670,876 -> 666,808 (-0.61%).

**wao's timings** (2026-12-05, trees o = main 3a12f50 and p = o plus this
round, built with wao's current tree, core 5, GOMAXPROCS=1, two
interleaved runs of 8 samples per tree, agreeing within 0.2 ms): sqlite
1245.5 -> 1222.1 ms (-1.9%; all 16 p samples beat every o sample), calls
279.9 -> 277.5 ms (-0.9%), memory and vector unchanged. Counters (sqlite
100000 minus 1): cycles -1.7%, instructions -0.6%, branch mispredicts
-9.9%, frontend stall cycles -12%. Guest code 2,469,496 -> 2,430,816 bytes
(-1.6%). wao's lower and link suites pass. Kept.

**Tests:** `TestBaselineEdgeHoistListing` (arm64): a join whose entry
state an earlier edge fixed is reached by a taken edge that needs a move:
the move runs before the branch and no stub follows the body; with the
destination register read on the branch's other path, the stub stays. It
fails on main. `TestBaselineEdgeHoistRun` runs both shapes on every path at
both tiers.
`TestBaselineEdgeHoistLoopRun` is a counted loop whose back edge is a
branch's taken edge, with more header parameters than registers (both
banks), so the counter lives in a slot and its store is the edge's only
move while the exit still reads the old counter. It runs 0..72 extra
parameters at both tiers; from 53 on arm64 the counter is in a slot.

**Planted faults** (rebased on 3a12f50):
- moves run before every branch, register guard dropped: caught by the
  listing and run tests;
- pinned register destinations allowed: caught only by the 2,000-seed
  scoped-variable sweep (5 batches, wrong results), not by the default
  sweep or the targeted tests;
- any slot destination allowed (homeStore dropped): changed 288 corpus rows
  and 84 wao functions, yet passed all 2,000 sweep seeds. Slots are never
  reused and entry states keep values and parts only in registers, so the
  only slot an edge move can write that the other path still reads is a
  label parameter's: varfuzz loops jump back unconditionally and never
  reach it. `TestBaselineEdgeHoistLoopRun` now catches it (160 wrong
  results at 53..72 parameters, both tiers);
- hoisting in hardened code: not caught, and not wrong code: the edges
  that clamp an index stay out through the clamp check, and other moves
  are as correct in hardened code as elsewhere. The guard is a
  conservative choice that keeps hardened listings as they were.

## 2026-12-05 — Baseline engine: edge-move hoisting on every target

Edge-move hoisting (JOURNAL 2026-12-05 "Baseline engine: a taken edge's
moves before its branch", arm64 only) now runs on all six targets.

**Why the arm64 restriction was not needed for correctness:** the hoisted
moves are emitted before the branch's own compare, so they only matter to
a branch that reuses an earlier record's flags. Both such paths
(fusedCompare and arithmeticFlagBranch) take the block's flag source and
check every record since with the target's `flagsKept`, which accepts
moves, loads and stores on all targets, constants on arm64 and ppc64le,
and no constant on amd64 and 386 (a zero may be XOR). riscv64 and loong64
have no flags. A flag-writing hoisted move therefore never corrupts a
branch: it cancels the fusion, and the branch emits its own compare.
Branch operands are read in their registers or loaded into the transit
and cycle registers, never into a free one, and a deferred FP compare's
operands are loaded with `use` (loadDeferred) before the edge's moves are
built, so their registers hold values the guard sees.

**Change:** `hoistableMoves` drops the arm64 condition. On amd64 and 386,
while the block has a flag source (`a.cmp` in this block), a constant
move keeps its stub: hoisting it would cost the branch its fusion (a
compare on both paths in place of a jump on one). arm64 listings are
byte-identical.

**Listing differential** (scenariofuzz corpus, 41,222 rows per target):
amd64 1,460, 386 1,497, riscv64 1,486, loong64 1,476, ppc64le 1,476 rows
changed; arm64 0. wao's functions on amd64 (161 of the 1,128 prof15 dumps
lower through the listing harness on amd64): unconditional jumps 852 ->
713 (-16.3%), listing lines -0.66%.

**Tests:** `TestBaselineEdgeHoistListing` now checks the stub on all six
targets (each ends in its return when the move is hoisted, in the stub's
jump back when the other path reads the register).
`TestBaselineEdgeHoistFlags` (amd64, 386): a branch on the flags of
`s = y-7` whose taken edge passes a constant keeps its stub and its single
compare. `TestBaselineEdgeHoistFlagsRun` runs that shape. The run tests
pass natively and under QEMU on the other five targets.

**Planted faults** (the hoisting tests natively and under QEMU on six
targets):
- register guard dropped: caught on all six (49 to 441 failures each);
- home-store check dropped: caught on arm64, amd64, riscv64, loong64 and
  ppc64le by `TestBaselineEdgeHoistLoopRun`; on 386, dropping it changes
  no corpus row and the loop test passes (not investigated further);
- the flag-source constant rule dropped: correct code either way (see
  above), caught by `TestBaselineEdgeHoistFlags` on amd64: `sub` becomes
  `lea` and a `cmp` is added.

## 2026-12-06 — Two miscompiles from jao's fuzzer: deferred FP compares and pinned registers across calls

jao's C expression fuzzer (jao builds against the main tree) found two
arm64 miscompiles; a jao agent fixed both in the main tree, uncommitted.
The landing of c2f4843 copied the round's compile/baseline_lower.go over
that edit and lost both fixes (the landing script did not check the tree;
it now refuses to write files with uncommitted changes). This round
restores them, with a nyanjit-level reproducer for each.

**Deferred FP compare vs edge-move hoisting** (since ce66cab, arm64; the
deferral is arm64-only). jao: `(-(6.375f / v1)) ? 10 : e1` took the wrong
arm. Cause: a deferred compare's operands are loaded at the terminator by
`loadDeferred` (`use` under one lock) before the edges are planned. An
operand in a general register (jao's negation is an integer XOR of the
sign) is copied into an FP register that is locked but not bound, so the
hoisting guard (`regVal[r] == noValue`) saw it as free, and the taken
edge's move (a literal load of 10.0) overwrote it before `fcmp`. The
journal entry of 2026-12-05 "edge-move hoisting on every target" reasoned
that `use` binds the operands; it does not for a cross-bank copy. Fix (the
jao agent's original): `loadDeferred` returns its lock, and
`hoistableMoves` refuses a move into any of those registers.
`TestBaselineEdgeHoistDeferredFloat` (a join's FP parameter fixed in the
register the copy takes) returns 7 instead of 10.0's bits on main at both
tiers. The varfuzz FP sweeps and the corpus never compare a float that
lives in a general register; jao's fuzzer did.

**Pinned register freed by a call** (older than the edge work). When a
call moved a live value out of a clobbered register to a callee-saved one,
`call` returned the register to the free set even if it was pinned to a
Var, and a later constant was materialized into it (jao: a never-written
`char` local came back as 20). Fix (the jao agent's): `a.free |=
regBit(reg) &^ a.pinned`. `TestBaselinePinnedRegisterAcrossCall` (the jao
agent's: 2,000 seeded programs against the SSA pipeline) fails on main
with 1,218 mismatches. `TestBaselineFloatCompareEdgeMoves` (also theirs)
is a differential guard that passes on main too.

**Verification:** the listing differential (six targets, 41,222 rows
each) and wao's 1,128 arm64 functions are unchanged: neither shape occurs
there. The 2,000-seed scoped-variable sweep passes; so do vet on six
targets, the host and backend suites, and the allocation-checker and
poison builds. QEMU (root, compile and irconform on the five other
targets) was still running at landing; it is reported in a later entry
only if it fails.

## 2026-12-06 — arm64: the frame record for C frames above 496 bytes

The AAPCS64 frame record (JOURNAL 2026-12-04) covered C frames of 16 to
496 bytes, the pre-indexed STP's reach; larger C frames kept Go's layout,
which saves the caller's FP at -8(SP), below SP. A native callee that
opens its frame with `stp x29, x30, [sp, #-16]!` (glibc does) writes that
slot, and the function returns with a garbage X29. jao found it: a C
thread start routine with `char b[600]` calling snprintf crashed in
glibc's start_thread (jao's TestAuditR4ThreadBigFrameCallsNative).

**Change** (from a jao agent's uncommitted fix, redone): record frames
reach the 1 MiB frame bound. Above 496 bytes `FrameRecordEnter` moves SP
first, one `SUB SP, SP, #step` per 4080 bytes, then `STP X29, X30, [SP];
MOV X29, SP`; `FrameRecordLeave` is `LDP X29, X30, [SP]` then the ADDs. The
user approved `FrameRecordEnterSize(frame int) int` and
`FrameRecordLeaveSize(frame int) int` (2026-12-06). Rejected: the jao
agent's form built the frame in X17 and stored the record at [X17] before
`MOV SP, X17`, so for one instruction the record sat below SP, where a
signal frame could overwrite it (the window TODO records for riscv64 and
loong64); moving SP first has no window and is two instructions shorter.

**Tests:** `TestFrameRecordLarge` (backend/target/arm64) checks the large
forms' text order and that the size functions match the encodings.
`TestBaselineFrameRecordListing` now requires a large C frame to open with
the SUB steps and the record and never in Go's layout; it fails on main
(79 and 80 live values). A scratch R29 probe (an assembly caller and a
callee opening a 16-byte record) showed R29 changed across 672- and
992-byte C frames on main and preserved with the change; it is not
landed, because its two helpers would be new exported identifiers in
compile/testdata/fpprobe.

**Effect:** arm64 listings change only for C frames above 496 bytes; 18
of wao's 1,128 functions.

**Also:** `TestBaselinePinnedRegisterAcrossCall` (landed in c293d8b) failed
under QEMU on ppc64le: it passed the callee's integer argument after a
float one, and under the ppc64le C ABI a float argument takes its
position's integer register too, so the callee read an undefined r3. The
integer argument now comes first; the test still fails on arm64 without
the call() fix (1,218 mismatches) and passes on amd64, ppc64le, riscv64,
loong64 and 386.

QEMU for c293d8b found one more test bug: `TestBaselineEdgeHoistDeferredFloat`
passed its second argument as an untyped `5`, which `execution.Words`
(taking `...any`) made a one-word `int` on 386, so the call had too few
words; it is now `uint64(5)`. Apart from that test and the pinned-call one,
the root, compile and irconform suites pass under QEMU on amd64, 386,
loong64 and ppc64le. All of this round's tests pass under QEMU on 386,
riscv64, loong64 and ppc64le.

**Verification:** vet on six targets, the host and backend suites, the
allocation-checker and poison builds; the listing differential changes 606
arm64 rows (C frames above 496 bytes) and none elsewhere.

## 2026-12-06 — Baseline engine: compares of sign-extended 32-bit values at 32 bits

wao's ask (2026-12-05): a signed i32 compare is two 64-bit sign extensions
and a 64-bit compare (`sxtw; sxtw; cmp x, x`), because predicates compare
the 64-bit register image (docs/ir.md §5.3). sxtw feeding a cmp was about
0.37% of sqlite's guest operations; wao's prof15 functions had 4,854 sxtw,
1,604 of them pairs feeding one compare and 1,010 one compared with an
immediate.

**Approved FORMS rows** (user, 2026-12-06): `OpCompareRegister` and
`OpCompareImmediate` with `Bits=32` on arm64 (CMP W, CMN W, with the
64-bit immediate forms) and amd64 (CMP r32, r32; CMP r32, imm8 or imm32).
No new identifier: `Compare` on both assemblers accepts `Bits=32`.
Widths 8 and 16 stay rejected. ppc64le already had cmpw, cmplw and cmpwi.

**Rule** (`wordCompares`, before use analysis, after signTests; not
hardened): a branch leaf comparing a 64-bit sign extension of a 32-bit
value in the block with another one, or with a constant that is itself a
sign-extended 32-bit value, compares the 32-bit values: sign extension
keeps equality and both orders. On arm64, amd64 and ppc64le the leaf is a
word compare (`branchWord`, a pkCmp or pkCmpImm with `d = bWordCompare`),
which reads the registers' low words and so does not depend on the narrow
register image; an arm64 equality test against zero instead becomes CBZ or
CBNZ on the W register. 386's 32-bit values are its registers. riscv64 and
loong64 have no word compare: equality and unsigned leaves compare the
zero-extended images, signed leaves keep the extensions. An extension
something else reads stays for it. A test against zero of a 32-bit add,
sub or and in the block is left alone, as signTests leaves it: its
arithmetic sets the flags the branch reuses (`adds w; b.mi`). The first
version took those leaves too and lost the flag reuse (`add w; cmp w, #0`);
`TestBaselineFlagBranchListing` and `TestBaselineNarrowSignListing` caught
it in the gate.

Rejected: requiring the extension's only use to be the compare (the engine
has no use counts before nextUses, and signTests does not either); a word
form for one extension against a 64-bit register (`cmp x, w, sxtw`, 141
sites, another FORMS row).

**Effect:** the listing differential (41,222 rows per target) changes
180 rows on amd64, 386 and ppc64le, 110 on arm64 and none on riscv64 and
loong64. wao's prof15 functions: arm64 sxtw 4,854 -> 692, 32-bit compares
1,382 -> 4,247, listing lines 666,727 -> 662,525 (-0.63%), 460 of 1,128
functions changed; amd64 (161 functions list on amd64) movsxd 155 -> 25.

**Tests:** `TestBaselineWordCompareListing` (pair, immediate, constant,
used, cross-block and wide shapes, ten conditions, twelve constants, on
arm64, amd64, ppc64le, riscv64 and loong64) and
`TestBaselineWordCompareRun` (both tiers, 14 values per operand across
the sign boundaries) against a Go model.

**Planted faults** (natively, and under QEMU on riscv64 and loong64):
- word marker dropped (64-bit compare of the images): run and listing;
- the 32-bit source check dropped: listing natively (a word compare of a
  wider value's low word is still right); under QEMU on riscv64 and
  loong64 the run test (840 wrong results each);
- the signed 32-bit range check on constants dropped: run and listing;
- signed leaves allowed on riscv64 and loong64: listing natively, run
  under QEMU (14,360 wrong results each);
- word leaves through the zero-test and flag-reuse shortcuts: run and
  listing.

## 2026-12-06 — Baseline engine: compare values with an immediate

wao's profile (2026-12-05): `mov x7, #42; cmp w6, w7; cset`. A compare
value (OpCompare, a 0 or 1 result) lowers to the backend's CompareSet,
which takes registers only, so a constant operand was loaded first: 1,149
`movz; cmp; cset` in wao's prof15 functions (arm64), 1,071 of them with a
constant CMP or CMN can encode (378 against zero).

**Decision:** the user asked whether a state machine in the assembler could
consolidate such sequences. Rejected for the assembler itself: it does not
know whether the constant's register is read later (in wao's code it is an
allocatable register, not a scratch one), and the engine sizes every record
before encoding, so a rewrite inside the encoder breaks the size and label
agreement. The engine already folds constants through `foldable`; it only
lacked an encodable form. The user approved (2026-12-06):

    func (e *ByteAssembler) SetCondition(c op.BranchCondition, d backend.Register)
    func (e *TextAssembler) SetCondition(c op.BranchCondition, d backend.Register)

on arm64 (CSET Wd, c; 4 bytes) and amd64 (SETcc d8; MOVZX d32, d8; 6
bytes, 8 for RSP to R15). No machine operation selects it; FORMS.md
describes it in prose. Rejected: a `CompareSetImmediate` per target, which
duplicates the compare and serves only this case.

**Rule:** `foldable` accepts the constant operand of a 32- or 64-bit
OpCompare when the target's immediate compare encodes it (arm64 CMP or CMN
with a 12-bit immediate, shifted or not, of the value at the compare's
width; amd64 any 32-bit constant and 64-bit ones in the signed 32-bit
range). `compareImmediate` then emits a pkCmpImm (a word compare at 32
bits) and pkSetCond. The flags are those of the register compare, so the
compare stays a flag source for fused branches and selects; pkSetCond keeps
the flags (flagsKept). 8 and 16-bit compares keep CompareSet, which
sign-extends them. Hardened code has no constant records to fold.

**Effect:** wao's prof15 functions: arm64 `movz; cmp; cset` 1,149 -> 72,
listing lines 662,525 -> 661,396, 310 of 1,128 functions changed; amd64
(161 functions) 20,583 -> 20,528 lines. The listing differential (41,222 rows per target) changes 930 rows on
amd64 and 830 on arm64, none elsewhere.

**Tests:** `TestBaselineSetConditionListing` (ten conditions, 32 and 64
bits, 15 constants including ones neither target encodes: an immediate
compare and the set exactly when the target encodes the constant) and
`TestBaselineSetConditionRun` against a Go model at both tiers;
`TestBaselineSetConditionMany` keeps 15 compare values live together so
their results take high registers (amd64 REX).

**Planted faults:**
- the word marker dropped at 32 bits: run test (416 wrong natively, 512
  under QEMU amd64);
- arm64 judging a 32-bit constant unsigned: listing test;
- amd64 folding 64-bit constants outside imm32: compile error
  (invalid instruction operand);
- the amd64 pkSetCond size without REX: `TestBaselineSetConditionMany`
  under QEMU (encoded 358 bytes, laid out 334); the single-compare shapes
  write RAX and missed it until that test was added;
- CSET's condition inverted: run test (4,840 wrong).

**Verification:** vet on six targets, the host and backend suites, the
allocation-checker and poison builds; QEMU (root, compile, irconform) on
amd64, 386, riscv64, loong64 and ppc64le; the 2,000-seed scoped-variable
sweep, and 500 seeds under QEMU on amd64.

## 2026-12-06 — Dead initial zeros become opt-in

The user kept the dead initial zeros (JOURNAL 2026-12-04, 7db41f6; wao's
timing was layout noise around zero with up to 4% fewer instructions),
but opt-in: writing every Var's initial value is the default, because a
frame then holds no stale data from earlier code in a Var's register or
home, which the user values for robustness. Approved API (2026-12-06):

    // In compile.Func:
    SkipDeadVarInitializers bool

**Rule:** `skipInit` is the option without `Harden`. With it the engine
behaves as 7db41f6 made it (deadPinnedSets, no move for a pinned Set
nothing reads). Without it a pinned Set always moves its value, and the
declaration's Set of an unpinned part with a constant initial value stores
it to the part's home at once (`writeBack` in `setVar`); a non-constant
initial value is already the content of the register that holds it. That
is stronger than the behavior before 7db41f6, which left the last Var of
each initialization chain dirty and let edge liveness drop a store every
successor overwrote. The first version stored every initial value at its
declaration; the gate showed it forcing a home and a store on a Var that
lives in a register (`TestARM64MutableParameterUsesResultRegister`), so
the store is for constants, which exist in no register.
The constant rule of 7db41f6 (a constant names no part) stays in both
modes: with the declaration store it no longer decides whether a zero is
written. The SSA pipeline writes the zeros too (14 of 14 in the test
shape, NYANJIT_INTERNAL_OPTIMIZED=ssa).

Rejected: restoring the pre-7db41f6 code as the default (it did not write
every initial value, so the option's contract would not hold); an option
in the opposite sense, opting in to zeroing (the safe behavior should not
need a setting); zeroing every Var home in the prologue once the frame is
known (exact, but it inserts records after layout).

**Effect:** wao's 1,128 functions (arm64, listed with the option set) are
byte-identical to main; by default they grow from 661,396 to 669,102
listing lines (+1.17%), `movz #0` 30,620 -> 35,754. wao sets the option.

**Tests:** `TestBaselineDeadInitialListing` checks both modes on the 14-Var
shape and that `Harden` ignores the option (listing lengths, since blinding
keys are random); `TestBaselineDeadInitialDefault` declares 40 Vars, more
than arm64 pins, whose zeros nothing reads: by default all 40 are written
before the first branch (pinned registers and home stores), with the
option none; `TestBaselineDeadInitialRun` runs both modes at both tiers.
The scoped-variable fuzzer gains `Compile/C/Platform/SkipInit` and
`Foreign/C/Platform/SkipInit`, so sweeps keep covering the opt-in path.
Two older tests change: `TestBaselinePinShareListing`, which counts the
stack accesses pinning removes, sets the option; and
`TestVarSymbolInitializationKeepsRelocation` accepts the symbol's second
relocation, from the declaration's store, while still rejecting a numeric
zero.

**Planted faults:**
- no declaration store in the default: `TestBaselineDeadInitialDefault`
  (0 zeros written of 40); the 14-Var shape alone missed it, since its
  Vars are pinned or read;
- the option honored under `Harden`: the Harden check (317 against 309
  lines);
- dead pinned Sets skipped in the default: the 14-Var check (2 zeros);
- the constant rule gated by the option: equivalent with the declaration
  store, so the rule is unconditional.

**Verification:** vet on six targets, the host and backend suites, the
allocation-checker and poison builds; the 2,000-seed scoped-variable sweep
with the two new configurations; QEMU (root, compile, irconform) on amd64,
386, riscv64, loong64 and ppc64le. The listing differential (default mode)
changes 296 to 589 rows per target, the declaration stores.

## 2026-12-06 — arm64: shifted-register ORR, EOR and AND

wao's request (2026-12-06), with Cortex-X925 measurements (core 7):
`orr`/`eor w, w, w, lsl #k` take 1 cycle for any k; `add w, w, w, lsl
#k` takes 1 for k <= 4 and 2 for k > 4, and in a load-to-use chain (two
`ldrb`, combine, `and`, next address) costs about a cycle more per step
than `lsl` plus `orr`. wao had rewritten disjoint `(x << k) | y` into an add
so that the engine's shift-into-add fold fired: instructions -2.5%, but
sqlite 2.4% slower (1197.1 -> 1225.8 ms, every pair; f412's get2byte and
varint decoding, `add w0, w0, w3, lsl #8` after `ldrb`), and the memory
benchmark 4.1% faster. A shifted ORR or EOR keeps the saved instruction
without the add's latency.

**Approved FORMS rows** (user, 2026-12-06): `OpScaled` takes its operation
from `Arithmetic`: ADD (OpAdd, or unset as before), AND, ORR or EOR, each
with C shifted left by log2(Imm), in the W and X forms; other operations are
rejected. No new identifier. `validScaled` is shared by the encoders and
the size function.

**Rule:** `shiftFoldsIntoNext` accepts an OpOr, OpXor or OpAnd as the next
record, as it accepts an OpAdd: a left shift by a constant, read only by
that record, becomes its shifted operand; the record is an OpAddScaled
whose `d` names the operation (0 for add). A folded AND sets no flags and
is not a flag source (a branch on it compares). The cap on the add fold for
k > 4 that wao suggested is a separate decision, timed in its own tree.

**Effect:** wao's prof15 functions (arm64, with SkipDeadVarInitializers as
wao sets it): 562 shifted ORR/EOR/AND, listing lines 661,396 -> 660,834,
62 of 1,128 functions changed. The listing differential (41,222 rows per target) changes 645 arm64 rows
and none elsewhere.

**Tests:** `TestBaselineShiftedLogicalListing` (or, xor, and, add; 32 and
64 bits; shifts 1 to 63; the shift on either side: one instruction, no
LSL), `TestBaselineShiftedLogicalRun` (both tiers, against a Go model) and
`TestBaselineShiftedByteGather` (`load8(p) << 8 | load8(p+1)`: two loads and
`orr w, w, w, lsl #8`). main fails the logical shapes and the gather.

**Planted faults:** EOR encoded as ORR (2,024 failures), the operation
dropped from the record so every fold is an ADD (8,646), the W and X forms
swapped (19); all caught.

**Verification:** vet on six targets, the host and backend suites, the
allocation-checker and poison builds, and the 2,000-seed scoped-variable
sweep. Only arm64 listings change, so no QEMU run was needed.

## 2026-12-06 — Checkpoints: resume records, the sequence layer and the control primitives

jao (a C compiler on nyanjit) makes setjmp/longjmp and the ucontext
functions compiler built-ins: under the Go ABI and freestanding it cannot
use libc's, and libc's context functions cannot cooperate with jao's unwind
records (jao/docs/DESIGN-unwind.md 3.2, 3.3). It asked for checkpoint
operations, a way to run a function on another stack, return and frame
addresses, the thread pointer and frame descriptions. This entry is phase 1.

**Design decisions** (the user's, 2026-12-06):
- One *resume record* for both setjmp buffers and contexts, three native
  words: the resume PC, the SP and a check word, scrambled with a key. A
  record made by CheckpointStart (a function that has not started) is the
  same object, so no CallOnStack: Resume delivers its value in the result
  and the first argument register.
- Compressed with the scrambling: the state a resume needs stays in the
  checkpointing frame, which must be live anyway. Such a function saves
  every callee-saved register in its prologue, pins nothing, and keeps
  everything live across the Checkpoint in slots never reused; Resume
  restores only PC and SP and the epilogue gives the caller its values.
  Rejected: a record holding the registers (168 bytes on arm64, 64 on
  amd64, which fills glibc's `__jmp_buf` with no room).
- Hardened by default: PC and SP XORed with the key and rotated, a check
  word over both; Resume traps on a mismatch (SIGTRAP on arm64, riscv64,
  loong64, ppc64le; SIGILL on amd64, 386). The key is an operand the program
  supplies, never a compile-time constant (nyanjit also serves AOT, so it
  must not own the key); rejected: a key nyanjit generates or reads through
  a fixed symbol.
- Not on goroutine stacks: only C-ABI functions in ContextForeign or
  ContextExternal with a stack. GC scanning would cope (pointer-free frames),
  but the runtime copies goroutine stacks on growth and GC shrinking and
  cannot fix stack addresses in the record or our frames, and goroutines
  migrate between threads. Rejected: rebasing against `g.stack.hi`.
- A sequence layer between the emitters and the assemblers (the user: the
  whole-sequence assembler methods proposed first did not fit the
  assembler): five machine primitives (OpStackPointer, OpSetStackPointer,
  OpLocalAddress, OpJumpRegister, OpTrap) encoded by every target through
  `Control(machine.Instruction) error`, and package `backend/sequence`
  (RecordWords, Target, Checkpoint, CheckpointStart, Resume) composing them
  once for all targets; each target publishes `Sequences()`.
  `backend.NoRegister` names an absent register. Target-specific sequences
  (Arm extensions) belong in that layer too.
- All six backends support it equally (the user).

**Approved identifiers:** `ir.OpCheckpoint` (A record, B key),
`ir.OpCheckpointStart` (Args record, stack top, entry, key), `ir.TermResume`
(Args record, value, key), `ir.ProgramBuilder.Resume`,
`Builder.Checkpoint/CheckpointStart/Resume` (root and builder), the five
machine opcodes, `Control` on all twelve assemblers, `backend.NoRegister`,
the `sequence` package and six `Sequences()`. (`op.OpCheckpoint` and
`op.OpCheckpointStart` exist because ir opcodes alias backend/op.)

**Lowering:** the baseline engine on all six targets, both tiers; a program
with checkpoints never goes to the SSA pipeline. A checkpoint is a call that
clobbers every register; values live across it are spilled to slots never
reused (no slot reuse at all in such functions); dirty Var parts are written
back. The sequence is one physical record whose size is the sum of the
machine sizes; jump immediates are relative to the sequence start. On
ppc64le a checkpointing function also saves CR2-CR4, v20-v31 and VRSAVE
(as glibc's setjmp does; the engine never saves them otherwise), also on its
tail-call path. Hardened functions get a speculation barrier at the landing.

**Tests:** the primitives (FORMS rows on all six targets, size agreement,
objdump/x/arch decoding), the sequences (encoding and size on every target,
an interpreter model that flips every record bit, host execution on arm64
and amd64), the IR and builders (validation, 33 rejections), and the engine:
setjmp/longjmp with values 7, 0 and all-ones, hardened; 40 integer and 24
FP values across a resume through a chain that clobbers callee-saved
registers; Vars in a loop; a Var home overwritten after the checkpoint; a
caller's callee-saved values through a 3-deep chain; three checkpoints in
one function; CheckpointStart ping-pong and an entry resuming the original
record; traps in a child process with the expected signal; ErrUnsupported
for Go ABI, ContextNative, ContextGoManaged and StackNoUse; listings that
every callee-saved register is saved and nothing pinned; ppc64le CR2, v20 and
VRSAVE through a native frame. Native and under QEMU on amd64, 386, riscv64,
loong64 and ppc64le (POWER8 and POWER10).

**Planted faults:** partial callee-saved saves, pinning left on, values
keeping registers across the checkpoint, the trap branch removed, slot
reuse, a value lent a Var's home (first missed; TestCheckpointVarHome added),
no ppc64le extra saves, VRSAVE dropped: all caught.

**Byte identity:** programs without checkpoints produce identical code
(listing harness, six targets, both tiers, six configurations, 247,332 rows).
Verification: vet on six targets (root and backend), host and backend
suites, alloc-check and poison builds, the 2,000-seed Var sweep, the
six-target listing differential (41,222 rows each, unchanged), and QEMU
root, compile and irconform on amd64, 386, riscv64, loong64 and ppc64le:
all pass.

## 2026-12-06 — wao's timings of the compare and shifted-logical rounds, and the add-fold cap dropped

wao timed the frozen trees on core 5 (GOMAXPROCS=1, ABBA x4 with 5 runs
each; checksums correct in every run). a/b and c/d ran under load from two
orphaned fuzz processes of another project, with wao's or/xor->add
rewrite at every count; e/f and f/g ran with that rewrite off.

| Pair | sqlite | Other benchmarks | Counters | Verdict |
|---|---|---|---|---|
| a -> b, compares of sign extensions at 32 bits (955bca9) | 1236.0 -> 1244.0 ms (+0.65%; b lost 3 rounds, tied 1) | flat | instructions -1.17%, cycles flat | kept by the user: within the noise of a loaded host (spread within one build about 3%); re-time when quiet |
| c -> d, compare values with an immediate (47e57c8) | 1224.3 -> 1216.1 ms (-0.67%; won 3, tied 1) | flat | instructions -0.14% | kept |
| e -> f, shifted ORR/EOR/AND (1cfbc8e) | 1188.8 -> 1179.1 ms (-0.82%; won 4 of 4) | flat | instructions -1.06%, cycles -0.56% | kept |
| f -> g, add fold capped at shifts of 4 | 1181.4 -> 1170.3 ms (-0.94%; won 4 of 4) | memory 127.4 -> 132.7 ms (+4.2%, all 16 runs) | instructions +0.19%, cycles -0.64%, L1i refills 40.6M -> 13.9M | dropped |

**The cap (not landed).** wao measured on Cortex-X925 that `add w, w, w,
lsl #k` with k > 4 costs a cycle more than `lsl` plus a one-cycle operation
when a load feeds the shifted operand. Tree g turned every shift-into-add
fold with k > 4 back into LSL plus ADD: 2,343 sites in wao's prof15
functions, 417 functions, 2,344 more instructions. The memory benchmark,
throughput-bound, lost 4.2%. A variant g2 capped only load-fed shifts
(a load, or its zero or sign extension, in the block): in wao's functions
that is 4 sites in 2 functions, so g2 is essentially f, and sqlite's gain in
g cannot come from the load latency the cap targets. It is most likely
layout: g changed 417 functions and the L1i refills fell threefold.
Decision (user, 2026-12-06): drop the cap; the fold stays for every shift
count.

**Non-adjacent shift fold, measured negative.** sqlite's hottest get2byte
loads its second byte between the shift and the OR, so the fold (next
record only) does not apply there. wao re-emitted the shift right before
its reader on main 0bf01db, which made it fold: 1.49% fewer instructions,
but sqlite about 0.9% slower in both ABBA orders (1205.1 -> 1214.5 and
1190.5 -> 1202.0 ms), other benchmarks flat. wao's load-chain
microbenchmark agreed (ORR LSL #8 8.1 cycles per step against 8.0 for LSL
plus ORR). nyanjit therefore does not fold a shift into a later reader;
wao dropped the re-emission.

## 2026-12-06 — Baseline engine: a compare read only by a select sets no register

wao's sqlite profile on main 50b79fb showed `cset w6, cc` right before
`csel x6, x7, x8, cc` on the same flags (226 adjacent pairs in wao's prof15
functions): an OpCompare value whose only reader is an OpSelect's
condition. The select already reads the compare's flags (fusedCompare,
bFlagSelect), so the value the CSET (amd64 and 386 SETcc and MOVZX) writes
is never read.

**Rule.** When noteCompare records an OpCompare as the flag source, it
also notes whether the compare's first reader is an OpSelect of the block
that reads it as its condition only, with no reader after it
(`selectOnly`), at 32 bits, or at 64 where 64-bit values take one register
(not 386's pairs). When that select then reads the flags (fusedCompare),
`dropCompareSet` removes the value half: a CompareSet record becomes a
plain compare record (pkCmp; a word compare at 32 bits except on 386), and
the pkSetCond after compareImmediate's pkCmpImm is removed. The compare's
register holds no value, and nothing reads it. When anything between the
compare and the select ends the flags' reuse, the select reads the value
and the set stays. Targets: arm64, amd64 and 386, whose compare sets every
flag whatever the condition. Not ppc64le: its plain compare record (pkCmp)
compares CR0 signed or unsigned as the branch after it needs, so before a
select it compared signed (`cmplw` became `cmpw` for an unsigned below); a
first version made that mistake, and the six-target listing differential's
classification caught it (every other changed listing only lost its set),
before QEMU ran; planted again, `TestBaselineSelectCompareRun` fails 512
cases under QEMU on ppc64le. riscv64 and loong64 have no flags. No API.

**Effect.** wao's prof15 functions on arm64: CSET 1,711 -> 1,021 (690
removed, including non-adjacent ones), 210 functions changed, 690
instructions fewer. The 32 adjacent CSET-CSEL pairs left are compares whose
value is also read elsewhere (a join or a second select).

**Tests.** `TestBaselineSelectCompareListing` (arm64, amd64, 386: no set
when only the select reads the compare; a set when the value is read again
or an add runs in between; register and immediate operands at 32 and 64
bits) fails 100 shapes on main; `TestBaselineSelectCompareRun` runs every
shape at both tiers against a Go model. Planted faults: ignoring later
readers (3,360 run and 100 listing failures), dropping the set before the
select has read the flags (1,920 and 100), a 32-bit compare as a 64-bit one
(192), swapped operands (1,344): all caught.

**Verification.** vet on six targets, host and backend suites, alloc-check
and poison builds, the 2,000-seed Var sweep, the six-target listing
differential (456 rows on arm64 and amd64, 168 on 386, each removing only a
set; riscv64, loong64 and ppc64le unchanged), and QEMU root, compile and
irconform on amd64, 386 and ppc64le: all pass.

**Timing** (wao 7db7e8d, core 5, ABBA x4 with 5 runs each in both orders,
host under load; checksums correct): trees wao-try-20261206h (main e1ea0f4)
against i (this change): sqlite 1218.7 -> 1214.8 ms (-0.32%) h first and
1199.9 -> 1195.9 ms (-0.33%) i first, i won 6 of 8 rounds; calls, memory
and vector flat or slightly better; instructions -0.19%, cycles -1.7% (one
counted run). Kept: nothing slower, the gain agrees in both orders though it
sits inside the host's spread (about 1.5% per run).

## 2026-12-06 — Baseline engine: flags reused across a fall-through edge, measured and dropped

wao's sqlite profile on main 50b79fb: in f412's b-tree search, the key
(spilled: every callee-saved register is taken) is reloaded from `[sp, #16]`
twice per iteration. The two reloads belong to two compares of the same
registers in a row: `ldr x16, [sp, #16]; cmp x16, x26; b.gt` ends one block
and `ldr x16, [sp, #16]; cmp x16, x26; b.ge` begins the next, reached only
by falling through. The second compare and its reload are redundant: the
flags still hold.

**Rule.** A TermBranch whose predicate is one comparison leaf that emitted
one compare records it as carried (`noteCarry`) when its fall-through block
is the next in layout, the taken block is another, and the fall-through
block has no other predecessor; arm64 and amd64 only (their compares set
every flag; 386's flagsKept keeps no labels or jumps, ppc64le compares
signed or unsigned per branch), not hardened. That block's branch compare
(`branchCompare`'s general path) skips its compare when it would put the
same record (kind, width, word flag, registers, immediate) and
`carriedCompare` finds: everything since keeps the flags (flagsKept), no
unconditional jump and no label but the fall-through and the block's own,
and each operand register holds what it held at the carried compare
(`sameContent`: unwritten, or rewritten only by the same reload of a slot
nothing stored to since, or the same constant). It then drops the operand
loads when they only wrote the scratch registers. The carry is reset for
every function. No API.

**Effect.** wao's prof15 functions on arm64, against the dead-CSET round:
19 instructions fewer in 9 functions; f412's search loop becomes `ldr x16,
[sp, #16]; cmp x16, x26; b.gt; b.ge`.

**Bug found while testing.** The first version kept the carry across
functions; the engine is reused, so a later function's block with the same
number matched a stale record index (an index-out-of-range panic in
TestBaselineVectorVars, which would otherwise have been a silent miscompile
whenever the index fell in range). The carry now resets with the record list.

**Tests.** `TestBaselineCarriedCompareListing` (arm64 and amd64: one compare
for the plain shape, a spilled operand reloaded into the scratch register
and the same large constant on arm64; two or three for a different constant
in the same scratch register, a second predecessor that arrives with other
flags, a compare value set in between and an And predicate);
`TestBaselineCarriedCompareRun` runs all seven shapes at both tiers against
a Go model. Planted faults: no single-predecessor rule (102 run failures,
after the shape was reworked so that the fall-through predecessor compares
the same registers; the first shape missed it), register contents assumed
unchanged (200), no flag check (660), And predicates and several compares
accepted (750): caught. Accepting any label in between is not caught: with
one predecessor and no jump in between, no other label can be on the path,
so that check only backs up the others.

**Verification.** vet on six targets, host and backend suites, alloc-check
and poison builds, the 2,000-seed Var sweep, the six-target listing
differential against the dead-CSET round (no row changes: the corpus has no
fall-through block repeating its predecessor's compare), and QEMU root,
compile and irconform on amd64, 386 and ppc64le: all pass.

**Timing and decision.** wao (7db7e8d, core 5, ABBA x4 with 5 runs each in
both orders; checksums correct), wao-try-20261206i against j: sqlite 1190.9
-> 1193.6 ms (+0.23%) i first, 1202.0 -> 1201.9 ms (-0.01%) j first; calls,
memory and vector identical; instructions -0.03%. A tie, as 19 static
instructions predicted: not landed, by the keep rule (faster beyond noise).
The rule adds cross-block flag state, whose first version already carried
stale state into the next function. The code stays in
`.agents-workspace/tmp/cc-20261206/work` (`noteCarry`, `carriedCompare`,
`sameContent`) should a consumer with many such sites appear.

## 2026-12-06 — Frame values: return and frame addresses (checkpoints phase 2)

jao asked for phase 2 of its unwind request (jao/docs/DESIGN-unwind.md):
telling a native caller from a jao caller of the same function, so that it
pushes an unwind boundary record only for native callers. Until now jao
treats every address-taken entry as a boundary.

**Approved identifiers** (the user, 2026-12-06): `op.OpReturnAddress` and
`op.OpFrameAddress` (ir aliases), values at the native width with no
operands; root `Builder.ReturnAddress()` and `FrameAddress() Value`;
`builder.Builder.ReturnAddress()` and `FrameAddress() (Value, error)`. No
ProgramBuilder method and no machine opcode.

**Semantics.** ReturnAddress is the address the function returns to, in
every ABI and context (through the `Code.Call` gateway it points into the
gateway; in Go-ABI code it is a Go return PC). FrameAddress is DWARF's
canonical frame address, the SP at the call site before the call: entry SP
on arm64, riscv64, loong64 and ppc64le, entry SP plus one word on amd64 and
386. It is allowed only where checkpoints are (C ABI, ContextForeign or
ContextExternal, platform stack), since goroutine stacks move; elsewhere
ErrUnsupported. Rejected: FrameAddress everywhere with a stale-address
caveat.

**Lowering.** The baseline engine on all six targets at both tiers; a
program with them never goes to the SSA pipeline (as with checkpoints). Each
lowers to a physical record whose operand `finish` fixes once the frame size
and form are known (`fixFrameValues`). A function that calls has a frame
that saves the link register, and the engine never allocates the link
register, so a frameless function reads it directly.

| Target | ReturnAddress | FrameAddress |
|---|---|---|
| arm64 | no frame `mov Xd, X30`; C frame record (both forms) `ldr Xd, [SP, #8]`; Go layout `ldr Xd, [SP]` | `mov Xd, SP`, or `add Xd, SP, #frame` |
| amd64 | `mov Rd, [RSP+frame]` | `mov Rd, RSP; lea Rd, [Rd+frame+8]` |
| 386 | `mov Rd, [ESP+frame]` (frame includes the pushes) | `mov Rd, ESP; lea Rd, [Rd+frame+4]` |
| riscv64 | no frame `addi xd, x1, 0`; else `ld xd, 0(x2)` | `addi xd, x2, 0`, or the frame added |
| loong64 | no frame or a leaf keeping R1 `or rd, r1, r0`; else `ld.d rd, 0(r3)` | as riscv64 with r3 |
| ppc64le | no frame `mflr rd`; ELFv2 frame `ld rd, frame+16(r1)`; Go layout `ld rd, 0(r1)` | `mr rd, r1`, or `addi`/`addis` of the frame |

**Tests.** Return addresses equal the call sites in a JIT caller (offsets
from its bound code), for a leaf, a function calling before the read and a
large frame (above 496 bytes on arm64), at both tiers; frame addresses differ
from the caller's by its stack bytes (plus a word on x86), and the saved
return address sits where each target saves it; ErrUnsupported for Go ABI,
ContextNative, ContextGoManaged and StackNoUse; listings per frame shape;
stream checker, validation, builders and irinterp rejection. Natively and
under QEMU on amd64, 386, riscv64, loong64 and ppc64le (POWER8 and POWER10).
Planted faults: the link register read after a call, the amd64 frame
address a word off, the frame size ignored, FrameAddress allowed in
ContextNative: all caught.

**Byte identity:** programs without them produce identical code on all six
targets (41,222 listing rows each).
Verification: vet on six targets (root and backend), host and backend
suites, alloc-check and poison builds, the 2,000-seed Var sweep, the
six-target listing differential against main (41,222 rows each, unchanged),
and QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass.

## 2026-12-06 — Go pointer stores with Go's write barrier (for Ekuma)

Ekuma's JavaScript JIT compiles to NyanJIT Go-ABI leaf functions that store
Go pointers into Go heap memory. Without a barrier it refused to run compiled
code while the GC marked: 66% of entries on DeltaBlue, 67% Earley, 18%
Splay, 15% RayTrace, 12% Boyer.

**Preemption contract** (verified in go1.27.4 sources; published in the
README on the user's word): a signal landing in code without funcinfo is no
async safe point (`doSigPreempt`, `isAsyncSafePoint`); generated code has no
stack-check prologue; registered managed frames are FuncFlagAsm with
UnsafePoint -2; `setGCPhase` runs only with the world stopped. So code
entered through LeafFunc or Func that makes no CallGo is not preempted,
scanned or moved, and `runtime.writeBarrier` does not change during a run;
any CallGo ends this. It rests on runtime behaviour, not a specification.
Checkpoints are irrelevant there (C ABI, ContextForeign/External only).

**Design decisions** (the user, 2026-12-06):
- Inline barrier, as compiled Go does: test `runtime.writeBarrier`; if set,
  call `runtime.gcWriteBarrier2`, write the new value to slot 0 and the old
  `*A` (loaded after the call) to slot 1, then the plain store. Rejected:
  calling a user Go function from leaf code (a callee can grow the stack or
  be preempted through the unregistered frame, and has safe points, so the
  GC phase could change and register-held pointers would be invisible).
- Opt-in build tag `nyanjit_go_write_barrier`, linux/arm64 and amd64, Go
  versions with a verified barrier protocol only (go1.27; the constraint is
  `go1.27 && !go1.28`); elsewhere ErrUnsupported. The register convention
  is not covered by Go's linkname promise (it changed in 1.21), hence the
  gate; `writeBarrier` and `gcWriteBarrier2` themselves are push-linknamed.
- Go-ABI functions in ContextNative (LeafFunc, Func) and ContextGoManaged;
  both tiers, with the SSA pipeline lowering it natively.
- Single-word stores; an interface is two (the type word too: types built
  by reflect live in the GC heap); strings and slices barrier the data word.

**Approved identifiers:** `op.OpStorePointer` (ir alias), root
`Builder.StorePointer(address, value Value)`, `builder.Builder.StorePointer(
address, value Value) error`, `machine.SelectedStorePointer`.

**Lowering.** Fast path: the flag's address (a Template-linked symbol, or
the address in SSA native emission), a 32-bit load, a branch (arm64 CBNZ;
amd64 CMP and JNZ), the store. Slow path after the epilogue: save the
registers the call may clobber that hold values (arm64 X25, X27, X16/X17 and
all FP/SIMD at 128 bits when vectors live; amd64 R11 and all XMM), call
`gcWriteBarrier2`, fill the slots (arm64 buffer in X25, amd64 in R11),
restore, jump back. The baseline engine emits the call as a one-instruction
sequence record; the SSA pipeline selects `SelectedStorePointer` and its
control emitter places the stubs after the last return. Frame caps from the
runtime's measured frames against Go's 800-byte nosplit allowance: 464 bytes
on arm64 (chain 280 + gateway 32, 24 margin), 576 on amd64 (chain 176 + 8 +
16, 32 margin).

**Tests.** `TestStorePointerGC`: six scenarios (Ekuma's move pattern; over
256 stores per call so the buffer flushes; 26 integers and 20 floats live;
interfaces of a reflect type; vectors live; a pointer held only on the Go
stack) in 11 configurations (LeafFunc and managed Func, engine and SSA,
Lower and Stream, hardened), each child under `gccheckmark=1,clobberfree=1`
with GOGC 1 and continuous `runtime.GC`; listings of both paths on both
targets and tiers; FP saves; refusals untagged and tagged; frame caps; the
Emitter. Ekuma's standalone reproducer (`wbrepro`): plain stores fail in 1
to 4 rounds, with the barrier 200 rounds ok natively and 30 to 50 under QEMU
amd64, both tiers.

**Planted faults** (both tiers): a plain store (caught everywhere); slot 1
left unwritten (caught everywhere); slot 1 given the new value (only the
Go-stack scenario and the listing catch it: Ekuma's move pattern records the
same object, which is why that scenario was added); X25 not saved (the live
scenario); FP registers not saved (the GC runs catch it 1 to 4 times in 75,
since flushes rarely touch FP registers: `TestStorePointerSavesFP` is the
deterministic witness); the flag branch inverted (caught everywhere).

**Merge.** The round was built on 2b9671b and merged onto 6c6cfc5 (frame
values): OpStorePointer follows OpFrameAddress; its IR section is §4.11.
Verification on the merged tree: vet on six targets (root and backend),
host and backend suites with and without the tag, alloc-check and poison
builds, the 2,000-seed Var sweep, the six-target listing differential
against main (41,222 rows each, unchanged), QEMU root, compile and irconform
on amd64, 386, riscv64, loong64 and ppc64le, and the tagged StorePointer
tests (GC scenarios included) under QEMU amd64: all pass.

## 2026-12-06 — Stack areas in Go-managed functions that call (R1 step 1)

jao asked (STUDY-go-abi.md section 2) for stack areas (arrays, records,
address-taken locals, by-value records, outbound blocks) in ContextGoManaged
functions that make calls, which were rejected outright: a call can move the
goroutine stack, the frame is registered pointer-free, and any absolute
stack address held in a register, a spill or an argument goes stale, while
the area's contents move with the frame.

**Design** (approved by the user, 2026-12-06; no new API): a liveness rule
instead of the blanket rejection. In a managed function every register is
lost at a call, so an address outlives one only in memory (a spill, a Var
home, a store); the rule keeps stack-derived values out of all of them.
- A three-state lattice per value: clean; stack (this frame's stack position
  plus an offset a move does not change); maybe. OpStackAddress is stack;
  stack plus or minus clean is stack; stack minus stack is clean (the only
  way taint is removed: the user asked for differences, which C needs);
  clean minus stack and stack plus stack are maybe; Select joins; widening
  casts of non-clean values are maybe; loads, atomics, calls and compares
  are clean; label parameters join their edge arguments and Gets join every
  value set, both as worklist nodes.
- In managed functions that call: stack and maybe values may be load and
  store addresses, arithmetic, compare, predicate and switch operands, and
  label arguments; never stored values, Var initial values or sets, scope
  exports, Go, C (until the bridge), system or tail call arguments; never
  live across any call (a CFG walk from each use back to the definition,
  through loops). Label parameters are tracked rather than rejected, since
  `StackData.Index` passes the base to its in-bounds block as one.
- No Go-managed function, with or without calls, returns a stack-derived
  value (the user: it can never be handled correctly); native, foreign and
  external contexts may, as before.
- An And of a definitely-stack value with a constant mask below 16 (not a
  symbol) is clean: a stack move shifts every frame address by new.hi -
  old.hi, and Go 1.27's stacks are power-of-two sized and at least 2,048
  bytes aligned (stackalloc, stackpoolalloc, allocManual), so the low bits
  survive; 16 is the largest alignment a stack area takes. The first
  version tainted it: the gate's listing differential found two irconform
  programs (`conf/stack/aligned-raw`, `two-areas`) returning an address's
  misaligned low bits rejected in the Go-managed configuration, a false
  positive the round's own identity run (made before the return rule
  widened to leaf functions) had not seen.
- OpStorePointer with a stack-derived address or value is ErrInvalidFunction
  in every context (stack areas hold no Go pointers).
- The check runs on the program before any rewrite: in the SSA tier's
  preparedSource, before switch desugaring, Var promotion and threading, and
  in the baseline engine on its recorded function. No later pass stretches a
  stack value across a call (rematerialization is constants only; there is
  no CSE or loop hoisting; pins, constant homes and edge hoisting act on
  Vars, constants and moves); ARCHITECTURE.md records the invariant, and the
  allocation-check build flags a slot address spilled before a managed call
  and reloaded after it.
- Rejected alternatives: keeping the blanket rule (no structs in jao's
  Go-ABI bodies); rejecting label parameters (breaks `Index`); a same-block
  rule (`Index` crosses blocks).

**Step 2, not in this round:** C calls with stack-address arguments (by-value
records, blocks over 8 words) through a bridge that copies the area region to
a pooled buffer (cleared on return, size-capped, fresh in hardened code),
translates the arguments and copies back; the address a C callee receives is
valid only for that call (the user approved this contract).

**Tests.** `TestStackAddressRule` on six targets and three paths (engine at
both tiers, the SSA pipeline): live across a call in one block, a later
block, a loop, through Select and a label parameter; stored; Var initial
value and set; Go and C call arguments; returned; maybe minus stack; stack
minus heap and heap minus stack; StorePointer; and the accepted shapes
(recomputed after the call, compare, stack-stack differences indexing after
calls, label parameters used before a call, pointer-bump loops).
`TestStackAddressRuleWithoutManagedCalls`: managed leaves reject returns,
native and foreign contexts still return. `TestStackAddressManagedCalls`
runs arrays, records, address-taken locals and a live difference across Go
calls that recurse 100,000 frames and run `runtime.GC` under GOGC 1 with
allocating goroutines, C and Go managed functions, both tiers and the SSA
pipeline; results match Go and the callee's frame is seen to move.
Skipped: the ppc64le C-context run (a ppc64le C entry saves every
nonvolatile register, a frame above the 640-byte managed limit) and 386's
SSA run (ErrStackRequired).

**Planted faults:** the liveness check off (every live-across row, and the
allocation-check backstop at both tiers on every target); maybe minus stack
treated as clean; returns allowed (with-calls and leaf rows); the SSA check
off; the engine check off; every And treated as clean (54 failures over the
mask rows): all caught. Byte identity: 247,332 listing rows,
identical; no previously rejected corpus program lowers now (the corpus has
no managed program with areas and calls).
Verification on the tree merged onto 6358ff8: vet on six targets (root and
backend), host and backend suites, alloc-check and poison builds, the
2,000-seed Var sweep, the six-target listing differential against main
(41,222 rows each, unchanged after the mask rule), and QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-07 — The area bridge: C calls with stack addresses from Go-managed functions (R1 step 2)

R1 step 1 (a50194c) let Go-managed functions that call keep stack areas but
rejected stack-derived C-call arguments: a C callee holds the address while
a Go callback, or the gateway's own prologue, may move the goroutine stack.
jao needs them for by-value records and outbound blocks over 8 words.

**Design** (approved 2026-12-06; no new API). A C call with a stack or
maybe argument goes through the unexported `cCallAreaBridge(region
unsafe.Pointer, layout uintptr) uintptr` (386: `cdeclCallAreaBridge`)
instead of the 0-8-word gateway:
- Generated code fills a call record after the areas (8-byte words: the
  region address as computed, the callee, a header with the count and the
  stack, maybe and 386 two-word masks, the arguments; at most 88 bytes) and
  makes a Go call with `region` and a layout word (region bytes, record
  offset, the hardened bit).
- The bridge copies the area region into a buffer congruent to it mod 16,
  translates stack arguments (`a - raw + B`) and maybe arguments only within
  `[raw, raw+size]` (a heap pointer from a mixed Select passes untouched),
  calls C through `execution.CallForeign`, and copies back through `region`:
  a typed pointer live across the call, which `copystack` adjusts in any
  callback and the argument pointer map in the bridge's own `morestack`.
  Translation uses the recorded `raw`, not `region`, since the stored
  arguments are not adjusted.
- Buffers: six pooled classes from 128 to 4,096 bytes, the used prefix
  cleared before return; larger regions and every hardened call get a fresh
  buffer. Contract (the user's): the address a C callee receives is valid
  only for that call; objects a callee keeps across calls belong in heap or
  C memory.
- The check now accepts pointer-width stack and maybe C-call arguments,
  still rejecting a stack-derived callee, a narrower stack-derived argument
  and an argument also live after the call; Go, system and tail calls stay
  rejected. Calls with clean arguments only keep the old gateway.

**Lowering.** Engine: the existing gateway argument moves, stores into the
record (slots excluded from the prologue's zeroing), then the Go call; on
386 each record word is stored as 8 bytes. SSA: the record is one last stack
area, the masks come from the selected call's argument IDs, and the last
record word is stored through its own slot address because the SSA frame is
sized from the highest slot an instruction names: without that the header
overwrote the caller's return address, which the stack-move test caught as a
crash. The allocation-check build treats the bridge as a managed call.

**Tests** (both tiers and the SSA pipeline, C and Go ABI): a 9-word block
filled by C and a record read by C with an out-parameter; C calling a Go
callback that recurses 100,000 frames and runs GC under GOGC 1 from two
goroutines, then writing through its pointer; prologue growth at depths 0 to
600 (it cannot show that `morestack` fired); a maybe argument both ways;
16-byte alignment at 8 depths (not on 386, whose areas align to 4); nested
managed to C to Go to managed to C; pool hygiene and the hardened path
through a test hook; the rule table (C calls lower; callee, narrow and
live-after rows rejected). Natively, with `-race`, in the alloc-check build,
and under QEMU on amd64, 386, riscv64, loong64 and ppc64le (POWER8 and 10);
skipped: ppc64le's C-ABI managed variant (frame above 640 bytes) and 386's
SSA run of the block test (ErrStackRequired).

**Planted faults:** no copy-back; copy-back through the stale address (only
the stack-move test); alignment ignored (only amd64 under QEMU: on arm64 the
region always sits at a multiple of 16); stack arguments not translated; the
pool buffer not cleared; maybe arguments always translated: all caught.
Byte identity: 247,332 listing rows identical.
Verification: vet on six targets (root and backend), host and backend
suites, alloc-check and poison builds, the 2,000-seed Var sweep, the
six-target listing differential against main (41,222 rows each,
unchanged), and QEMU root, compile and irconform on amd64, 386, riscv64,
loong64 and ppc64le: all pass.

## 2026-12-07 — Split prologues and generated-to-generated Go calls (R2; V1 reversed)

jao's R2: a generated Go-ABI function calling another generated one, with
Go's stack-growth check, so deep recursion grows the goroutine stack instead
of hitting the 640-byte managed cap. The user approved reversing audit
finding V1 (generated entries rejected as CallGo targets after nested
frames on a fresh goroutine wrote below its 2 KiB stack) once the write
barrier landed.

**Design** (r2-20261207/proposal.md; verified in go1.27.4 sources and by
probes on all six targets). Every ContextGoManaged function, Go or C ABI,
begins with Go's split prologue: a compare of SP (minus the frame beyond
128 bytes) with g.stackguard0, and an out-of-line slow path that spills the
register arguments in Go's packed layout (ParamBits and Floats; 386 spills
nothing), calls runtime.morestack_noctxt with the target's link convention
and restarts at the entry. V1 cannot recur: every generated CallGo target
checks its frame, so every frame is checked or within the 800 bytes Go
guarantees below a checked one; Bind still rejects non-split, interior-PC,
C-ABI and unbound targets.

| Target | g; scratch | check sizes (small/medium/large) | morestack link |
|---|---|---|---|
| amd64 | R14; R11 | 10/18/26 | CALL |
| 386 | GS:0, -4(ECX); ECX, EAX | 19/26/32 | CALL |
| arm64 | X28; X16, X17 | 12/16/28 | X3 = X30, BLR |
| riscv64 | X27; X6, X7 | 12/16/28 | JALR X5 |
| loong64 | R22; R12, R13 | 12/16/32 | R31 = R1, JIRL |
| ppc64le | R30; R11, R12, CR0 | 16/20/36 | R5 = LR, BCTRL |

**Approved API** (the user, 2026-12-07): machine.OpStackCheck and
OpMoreStack with FORMS rows on six targets; goregister.Frame.Offset and
Splittable; goregister.Register(code []byte, frames []Frame) (a slice: a
variadic form was discussed and rejected, since the frames are one ordered
layout); execution.Member and BindGroup; ManagedFrameLimit deleted.
Decisions taken as the proposal recommended: all six targets, split by
default for ContextGoManaged, managed C-ABI entries split too, no leaf
exemption, FuncFlagAsm kept, BindGroup now, gated to Go 1.27.

**Further decisions** (the user, 2026-12-07, after the build and the
security review): managed C entries report their C callee-saved registers
as clobbered (morestack runs Go code before the entry saves them);
deviations accepted: the slow path out of line on riscv64 and ppc64le too
(the stack check's semantics cannot express Go's inline layout; the fast
path runs Go's instructions), OpStackCheck's branch target in Disp, and a
slow path beyond the 1 MiB branch reach failing to encode; the build tag
nyanjit_no_split_prologue forcing the pre-R2 behaviour; the reserved
binding prefix `nyanjit.gocall.` for call-site signatures.

**Implementation.** New managed trampolines with spill space (amd64,
riscv64, loong64; arm64's widened; ppc64le's already large enough; the
unmanaged ones byte-identical); multi-function modules in goregister (ftab,
findfunctab buckets, per-function _func and pcsp, a group counts as one
registration); BindGroup in one mapping; split frames bounded by
StackPolicy, 4,096 spill words and 1 MiB; the write-barrier caps stay only
for ContextNative. Reports list what the prologue and morestack can
clobber, so a managed C entry now reports its C callee-saved registers
(morestack runs Go code before the entry saves them; only nyanjit's
trampolines enter these entries).

**Bugs found while building:** CompactBranches deleted the slow path (no
known branch reached it; a hanging test); a repeated SP delta ends the
runtime's pcvalue table ("invalid pc-encoded table"); hardened riscv64 and
loong64 put a speculation barrier at the slow-path label, which they cannot
encode; the ppc64le C-entry tests R1 skipped had stack-allocated "heap"
slices that moved with the stack.

**Security re-review** (r2sec-20261207/report.md with its addendum). No path
reaches a generated frame without a check (verified on 6,205 arm64 and 970
amd64 templates). Fixed: H1 (High) Finalizers retention was one level
deep, a closed intermediate function freed a callee an outer caller still
reached: now a per-Code reference count, transitive, groups sharing one; M1
(Medium) no call-signature check, on 386 a short call let the callee's
result store land in the caller's areas: compile passes call-site
signatures as reserved `nyanjit.gocall.` bindings and Bind compares arity,
words and float marks; L1/L1b raw execution.Call on a split entry let the
arguments pick the return address: now panics, both ABIs; L2 a Splittable
claim on raw bytes was trusted: goregister decodes the stack check, its
coverage and its branch targets on all six targets; L3 the registry pinned
Finalizers; I2 other Go releases lost ContextGoManaged entirely: they now
keep the pre-R2 behaviour (also forced by the nyanjit_no_split_prologue
tag); I7 386 SSA signatures undercounted 64-bit arguments. Open: I8, the
registry keeps one small entry per bound split Code (managed mappings are
never unmapped).

**Tests.** 20,000-deep self-recursion with 1 KiB frames on fresh goroutines
(the V1 scenario) in all three pipelines; mutual recursion in a group and
across Binds; GC with GOGC 1 and stack shrinking; panics and
runtime.Callers through generated frames; the spill layout at every depth;
the area bridge and OpStorePointer in split functions; frames up to 8 KB;
Bind and BindGroup rejections; Finalizers retention in every close order;
signatures; raw-call refusal; forged Splittable bytes. Planted faults: a
wrong slow-path pcsp, the check skipped, the small form for a medium frame,
one word per narrow parameter, no link move, stackguard1, a stale g, a
trampoline without spill space, no or one-level retention, no signature
check, C-ABI entries unregistered, the x86 large form or branch targets
unchecked, Bits-0 undercount: all caught.

**Byte identity.** Non-managed rows identical on six targets (206,328);
managed rows changed only by the prologue, the slow path and literal-pool
offsets that follow it (33 large TierOptimized workloads now keep the
baseline frame instead of the SSA fallback, each equal to its TierBaseline
row); with nyanjit_no_split_prologue every row equals main.
Verification on the final tree: vet on six targets (root and backend),
host and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (every changed row
Go-managed: 6,479 to 6,723 per target; none newly failing; no non-managed
row changed), and QEMU root, compile and irconform on amd64, 386, riscv64,
loong64 and ppc64le: all pass.

## 2026-12-07 — Call-boundary Signatures (R3 stage 1: the byte-identical refactor)

jao's R3 asked for multiple results from Go-ABI boundaries (a value plus an
unwind status, or a Go caller receiving `(T, error)`). The user first chose
general multi-results, then (reviewing the float-specific first design)
asked for one generic description of arguments and results, and to revisit
the argument side too. R3 rev 2 (r3-20261207/proposal.md) replaces every
float-specific and count-based description with one `abi.Signature` per
call boundary.

**Decisions** (the user, 2026-12-07): `abi.WordKind` (WordUnsigned,
WordSigned, WordFloat, WordPointer), `abi.Word{Kind, Bits}`,
`abi.Signature{Params, Results []Word}` for both arguments and results;
two integer kinds, since C ABIs extend narrow arguments by type (rejected:
one WordInteger, which leaves sign extension to front ends); the entry
Signature in `ir.Program` (rejected: compile.Func), nil lists derived from
the IR widths so integer-only programs need nothing, listed words validated
against them; Func strict about signedness; WordPointer allowed in C entry
parameters; MaxArguments caps kept; OpCallResult also on C calls for the
128-bit pair; derivable *Registers lists removed later; multi-result Go
boundaries gated to Go 1.27. C by-value aggregates are not modelled (their
classification depends on field layout, not words). Rejected: the first
design's per-result float bits, Func.PointerResults and
CodeOptions.ResultBits beside FloatPassing (three descriptions of one
thing). Two further identifiers approved during the work:
`ir.Segment.Signature` (Streams learn the entry from the first segment) and
`irinterp.Call.Signature`.

**Stage 1** (this round) introduces the model with no change in generated
code: Signature, Word and WordKind with Equal and Clone; ir.Program.Signature
replacing Arity, Instruction.Signature on calls, SealedProgram.Signature,
ProgramBuilder.Param(entry, abi.Word) and Results; Builder ParamWord,
Results, Call, CallWithEffect and a variadic Return (one value, or the
128-bit pair, until stage 3); execution.CodeOptions.Signature, WordsOf and
SignatureOf; foreign.New, CallSpec, CallEffect, EmissionReport, Report,
EntryLayout and ClassifyEntry on Signatures; deleted: FloatPassing and its
family, Classify386CEntry/GoEntry, PPC64Profile.ClassifyResult, Arity, the
CodeOptions argument and result fields, Func.Floats,
SelectedProgram.ResultAsFloat, CallCWithFloats, CallGoWithFloats,
CallCWithEffect, CallGoWithEffect. WordSigned is carried everywhere but
lowered as unsigned until stage 2. Inside compile the old float bit layout
survives as an unexported per-call value.

**Where the design did not fit:** a WordPointer of other than the target's
pointer width lowers as an integer word (rejecting it would stop programs
built with PointerParam on a 64-bit host from being cross-lowered to 386);
stage 3 decides. A nil Results is derived from the widest return, and
compile's internal re-sealed views re-derive it, so a derived width is
never treated as listed (an SSA promotion regression the work found).
Bugs found and fixed: the Builder's compact instruction storage dropped
Instruction.Signature; the call spec allocated per call (a warm-allocation
test caught it).

**Tests.** Signature Equal and Clone; a replay of 4,476 base-tree
classifications (every target, flavor and kind, mixed 386 words and float
masks) against the new ClassifyEntry and PreflightCall, all equal; IR
validation of listed words against widths; WordsOf and SignatureOf for
scalars, pointers, strings, slices, interfaces and structs; Func rejecting
a signedness mismatch; Builder Call, CallWithEffect, Results, Return; a
float entry streamed at both tiers byte-identical to Lower on six targets
(48 failures without the segment Signature), a Signature on a later segment
rejected.

**Byte identity:** listings and a report digest (argument and result
locations, clobbers, effects, sizes) identical to main on six targets in the
round's own harness run (257,004 rows); my gate's differential against main:
41,222 rows per target, unchanged.
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential, and QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-07 — jao renamed nyancc

The C compiler built on nyanjit, called jao in earlier entries, TODO items
and test comments, is now nyancc (its user's decision, 2026-12-07). TODO.md
and the test comments use the new name; earlier journal entries keep the
old one, since the journal is append-only. Its session and repository may
still appear as jao (/home/moriyoshi/src/jao) until they are renamed.

## 2026-12-07 — Call-boundary Signatures, stage 2: extension by kind at C boundaries

Stage 1 (ee3db03) carried WordSigned through the API but lowered it like
WordUnsigned. Stage 2 makes lowering extend narrow integers by kind at C
boundaries, so front ends no longer sign-extend `signed char` and `short`
by hand (nyancc's cCallArgument), and nyanjit's C entries return what C
callers expect.

**How the rules were chosen.** No cross compilers are installed on the host;
Clang 19.1.7 (image bao-ci-cpp-clang, all six targets) and GCC 14
(bao-ci-cross: x86_64 with -m32, aarch64, loongarch64, powerpc64le) ran in
`--rm` containers named `nyanjit-*`, pinned to CPUs 6-11, compiling probes
of caller and callee handling of signed and unsigned char, short and int
as arguments and results (r3s2-20261207/cprobe/). Findings: amd64 callers
of both extend char and short to 32 bits and Clang's callees rely on it;
386 callers extend to the stack word, callees do not rely on it; arm64
callers do not extend and callees extend themselves (AAPCS64 leaves the
upper bits unspecified); riscv64 and loong64 extend by type with every
32-bit value, unsigned too, sign-extended from bit 31, and callees and
callers rely on it both ways; ppc64le extends by type both ways and relies
on it.

| Target | WordSigned C call arguments | C entry results |
|---|---|---|
| amd64 | 8/16 sign-extended to 64 | WordSigned sign-extended (not required) |
| 386 | 8/16 sign-extended to 32 | WordSigned sign-extended in EAX (not required) |
| arm64 | none | WordSigned sign-extended (not required) |
| riscv64, loong64 | 8/16 sign-extended; 32-bit as before for both kinds | WordSigned sign-extended; 32-bit WordUnsigned sign-extended from bit 31 (required) |
| ppc64le | 8/16/32 sign-extended | WordSigned sign-extended (required) |

C entry parameters are unchanged (zero-extended at their width, upper bits
never trusted), and so are C call results (re-zero-extended to the IR
contract whatever the callee left). Go boundaries are unchanged.
ZeroExtendedNarrow still overrides: its entries return zero-extended
results and calls whose effect promises it pass zero-extended arguments.

**A pre-existing psABI violation fixed** (the user, 2026-12-07): riscv64 and
loong64 C entries returned a 32-bit unsigned result zero-extended, but both
psABIs require sign extension from bit 31 and Clang's callers rely on it
(`use_ui(f, 0x80000000)` read 0x80000000 instead of 0xffffffff80000000).
They now extend it, which changes existing code on those two targets only;
`Code.Call` and `CallPair` extend a narrow integer result by its kind on
every target, so Go callers keep seeing a zero-extended unsigned value (on
386, CallPair's high word follows the low word's kind). Rejected: keeping
byte identity with a documented WordSigned workaround.

**Lowering.** A new compile/signed_words.go holds the rule; the baseline
engine extends arguments in their registers after the argument moves
(covering the managed gateway, float adapters and the area bridge; 386
through EAX on the direct, gateway and area-record paths) and results at
every return; the SSA pipeline inserts the extension before the call at
selection and applies the result moves at every exit.

**Tests.** Clang-compiled stubs on six targets: raw argument reporters at
three positions and four kind/width patterns; callees relying on the
caller's extension; callers relying on the callee's (use_*); entries with
garbage upper bits; the managed gateway, Go-managed C and Go entries and
the area bridge; listings counting the extension instructions per target
and tier and asserting identical code for Go calls and entries,
ZeroExtendedNarrow and arm64 C calls; streams equal to Lower. Planted
faults: no 8-bit extension on ppc64le, zero- instead of sign-extension,
narrow C call results not re-zero-extended, extension applied to Go calls
(only the listing test's Go-call identity check catches it: the corpus has
no WordSigned programs), C entry results not extended, the uint32 rule off,
Code.Call's extension removed: all caught.

**Listings.** Programs without WordSigned are identical on amd64, 386,
arm64 and ppc64le; on riscv64 and loong64 exactly the C entries returning a
32-bit unsigned result change (4,006 rows each in the round's 44,444-row
run): one extension before each return, and in 8 rows a literal pool
shifted by it; with the rule toggled off both targets reproduce main.

**Open:** the baseline engine rejects every CallWithEffect on 386 ("call
effect does not match the 386 calling convention"), as it did before stage
1; a separate round fixes it.
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (amd64, arm64, 386
and ppc64le unchanged; riscv64 and loong64 4,006 changed rows each, all C
entries), and QEMU root, compile and irconform on amd64, 386, riscv64,
loong64 and ppc64le: all pass.

## 2026-12-07 — Small fixes: 386 call effects, custom clobbers, error wording, rounded stack addresses, over-aligned areas

A round of fixes from stage 2's findings and nyancc's 2026-12-07 requests.
No exported identifier changed.

**386 CallWithEffect.** The baseline engine refused every CallWithEffect on
386 ("call effect does not match the 386 calling convention"), since before
the Signature refactor: a PreflightCall effect lists its result only in
ResultLocations (EAX:EDX), with an empty ResultRegisters entry, so the
"result register is clobbered" check never matched; a cdecl float result
in x87 ST0 was also refused by IR validation and the stream checker. Now one
helper decides the result word's register for the engine, the SSA pipeline
and the online allocator, and ST0 is accepted for float results.

**Two older bugs found by the new run test.** At the baseline tier on every
target, a custom effect's extra clobbers were ignored for values live across
the call (only the entry's saves honoured them): a value in X19 on arm64
came back corrupted. The SSA pipeline's 386 call path ignored the custom
effect altogether. Both now honour the effect's clobbers.

**Error wording** (nyancc): errors that wrap ErrUnsupported used to end with
its text, "native execution is unsupported on this platform", also for the
stack-address rule and about twenty other compile refusals that have
nothing to do with the platform; they now end ": nyanjit: unsupported" and
still match errors.Is(err, ErrUnsupported). ErrBackendLimit errors name the
limit (128-bit Go and 386 results, gateway argument counts, the missing area
bridge, 386 syscall operands, FMA). BindGroup names the member and the
reason (no code, not ContextGoManaged, no split prologue with the build tag
or Go version). About 40 internal SSA register-shape checks that user input
should not reach still return the bare sentinel.

**Rounded stack addresses** (nyancc): an OpAnd of a stack address with a
constant that clears only bits below 2,048 and keeps every bit from 2,048 up
now stays "stack": a goroutine stack moves by multiples of 2,048, so the
rounded address moves with the frame, and its low bits (& 15) are clean.

**Over-aligned stack areas** (nyancc): the area bridge copied the region
congruent mod 16 only, so nyancc refused alignas above 16 for objects passed
to C. ir.StackArea.Align now accepts any power of two up to 65,536 (it
accepted 1 to 16), lowering caps it at 2,048 (an area aligned at run time
keeps its alignment across stack moves only up to the move granularity),
over-aligned areas take slack and are rounded at run time at both tiers
(lifting 386's old limit of 4), and the bridge's layout word carries the
largest alignment so its copy is congruent to the region modulo it; pool
classes count the alignment slack, so 16-aligned regions keep their class.
The user accepted this IR contract change (2026-12-07); objects aligned to
4,096 or more must live in heap or C memory.

**Docs.** README Safety (the rounding rule, the bridge's alignment,
Go-managed registrations being permanent: 4,096 per process, the runtime
cannot unregister a module and Close does not return them) and Errors;
docs/ir.md (provenance, the Align range and rounding, the bridge, BindGroup).

**Tests** (each fails without its fix, by a planted fault or on base): the
effect result check on six targets and three pipelines; hand-assembled
callees on six targets that clobber a callee-saved register (386 also with
an x87 result); the old 386 skip in the signed-argument test removed; the
error wording at three pipelines; BindGroup's reasons in the default and
no-split builds; stack-address rows for rounded addresses (accepted:
recomputed after the call, & 15 across a call; rejected: the rounded address
across a call or returned, & 15 of a 4,096-rounded address); over-aligned
addresses from 8 to 2,048 bytes at both tiers on platform stacks and
workspaces; 32-, 64- and 256-byte areas passed to C at six depths and across
a callback that moves the stack.

**Listings:** no accepted program's code or report changed on six targets;
the differing rows are refusal messages only (and 30 386 zero-on-entry rows
now fail on the next check, a 64-bit address on 386, instead of alignment).
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (only refusal messages differ;
the 4,006 accepted riscv64 and loong64 rows that differ from the older
reference are stage 2's 32-bit unsigned results, already on main), and QEMU
root, compile and irconform on amd64, 386, riscv64, loong64 and ppc64le: all
pass.

## 2026-12-07 — Miscompile: SSA-pipeline arm64 C frames kept X29 below SP

The CFI design round (cfi-20261207) found that the SSA pipeline still opened
arm64 C-ABI frames in Go's layout, the bug the baseline engine fixed on
2026-12-04 and 2026-12-06: `str X30, [SP, #-48]!; stur X29, [SP, #-8]; sub
X29, SP, #8`, so the saved X29 sat below SP across the function's calls,
where a native callee's frame or a signal could overwrite it. Seen with a
vector load and a C call in ContextExternal C code at the default
TierOptimized (its SSA fallback); nyancc's vector code calling C was
exposed.

**Cause.** The SSA pipeline sends frames as machine.OpFrameEnter,
OpFrameLeave and OpTailCall (compile/emitter_control.go, emitter.go,
tailcall.go), which machine.Visit hands to the arm64 assembler's Go-layout
FrameEnter/FrameLeave/TailCall; its arm64 adapters had no frame-record path,
unlike the baseline engine (frameRecord, FrameRecordEnter). Every
SSA-lowered arm64 frame with the C ABI, a platform stack and no managed
calls was affected, in ContextNative, ContextForeign and ContextExternal:
the TierOptimized fallback, the forced SSA pipeline, SSA-lowered Streams and
the public Emitter. Go-ABI and Go-managed frames keep Go's layout, rightly.

**Fix** (compile/backend_arm64_target.go, backend_arm64_text.go; no API, no
FORMS row): for those frames the byte and text adapters encode the frame
with the approved FrameRecordEnter, FrameRecordLeave and TailCallRecord
(small frames, the SP-first form above 496 bytes, every epilogue, tail
calls) and size them with FrameRecordEnterSize/LeaveSize; spill slots move
one word up (LR sits at 8(SP) in the record), as the baseline's reserved
slot 0 does, so the spill limit for these frames is 4,094 words instead of
4,095 and some frames grow by 16 bytes, while the code shrinks by 8 bytes
per frame. X29 equals SP after the prologue, so frame-pointer unwinding
works.

**Which test layer caught it:** none before; the baseline's frame-record
tests ran the baseline engine only, and the corpus listing harness compares
code, not frame invariants. Now: TestSSAFrameRecordSurvivesCallee (a
baseline caller calls the SSA-lowered C function, whose frameless callee
writes 16 words below its SP and whose walker reads its record: X29 equals
SP, the record holds the caller's X29 and an LR inside the caller, the
caller's X29 survives; small and large frames, return and tail call, the
vector fallback and the forced pipeline) fails 28 ways without the fix
("the caller's X29 is 0x5c5c5c5c5c5c5c50 after f returned"), and
TestSSAFrameRecordListing (the exact prologue and every epilogue, no X29
access below SP, leaves frameless, Go frames unchanged) fails 366 ways. A
neighbouring fault (record encoding kept, slot shift removed) crashes the
runtime test with SIGBUS.

**Listings:** default corpus run, 48 arm64 TierOptimized C rows changed (46
that took the SSA fallback, 2 hardened ones whose random draws differ),
each 8 bytes shorter per frame; with NYANJIT_INTERNAL_OPTIMIZED=ssa, 2,248
arm64 TierOptimized C rows (plus 5 Go-managed rows differing only in Go
function addresses, binary layout); no other target, tier or ABI changed.
Verification on main 308eced: vet on six targets (root and backend), host
and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (the 48 arm64 TierOptimized C
rows only), and QEMU root, compile and irconform on five targets. The 386
compile run failed once, in the new listing test itself: it built its
programs at the host's native width, so on 386 a 32-bit constant met 64-bit
loads; a 64-bit constant fixes it (re-run on 386 under QEMU: passes).

## 2026-12-08 — Call-boundary Signatures, stage 3: multiple results and by-value Go aggregates

nyancc's R3 asked for several results from Go-ABI boundaries: a value and
an unwind status without a memory cell, and Go callers receiving `(T,
error)`. Its reproducers failed: `Results(u, u); Return(x, y)` in a
Go-managed function lowered to "function exceeds backend limits", and a
two-result `Call` failed at Finish ("this version returns at most one").

**Model** (approved in R3 rev 2 §6): `OpCallResult` (A the call, Imm the
result index from 1, Bits the width) projects a call's further results; it
directly follows its call in index order, and every result needs its
projection. `ResultParts` holds 2 to 32 values, every return returns as
many, and a derived Results takes the widest value per position. Go results
follow ABIInternal: integer words from the first integer argument register,
float words from the first FP register (at most 7 integer words on amd64,
9 on arm64 and riscv64, 12 on ppc64le, 16 on loong64, 8 float words); on 386
everything is in ABI0 stack slots with narrow words packed at their natural
offsets and results after the arguments (9 words each way). C calls keep
one result word or the 128-bit pair (OpCallResult projects its high word).
Gated to Go 1.27 like split prologues.

**Approved during the round** (the user, 2026-12-07): `func (c *Code)
CallResults(results []uintptr, args ...uintptr) error` (host words, two per
64-bit word on 386), and in instrument/irinterp `Options.CallResults
func(Call) ([]uint64, error)` and `Result.Values []uint64`. The user asked
why irinterp uses uint64 rather than uintptr: the interpreter evaluates IR
for any target on any host, so a 64-bit result must fit on a 32-bit host;
uintptr fits the host-word APIs (Code.Call, CallResults). A first name,
Words, was rejected as suggesting machine words. Also approved: a
WordPointer must have the target's pointer width at lowering
(ErrInvalidFunction), except an entry parameter with a ParameterTypes
entry, which on a 32-bit target lowers as a 64-bit integer word as before
(strict rejection broke cross-lowering ValueParam programs built on a
64-bit host for 386); Bind compares widths and kinds exactly (a call
passing a 64-bit value to a narrower generated parameter, once accepted,
is refused); 386 Go entries pack adjacent narrow parameters as ABI0 does
(the old word-per-parameter layout misread them from Go callers).

**Lowering.** Baseline engine, six targets: results bound to their
registers right after the call, one parallel move at each return; result
registers never hold pinned Vars or vector constants; 386 packs narrow
arguments and results through EDX and stores several results at their ABI0
offsets. SSA pipeline, five 64-bit targets: further results spill right
after the call and reload through a compile-private selected op; every
multi-word return jumps to one exit that loads the result registers (correct,
not yet fast); 386 programs with packed words or several results take the
engine at both tiers, as checkpoints do. The Bind signature encodes a
header (parameter and result counts, pointer-live bit) and 4 bits per word,
bound as `nyanjit.gocall.<k>.<n>.<w>`; an entry whose pointer parameter is
live across a call is refused as a CallGo target. The pointer-liveness
check (R1's machinery) rejects a Go pointer word live across a call, stored
without StorePointer, set into a Var or exported from a scope in a calling
function, or passed to C. Code.Func and LeafFunc accept several results and
by-value strings, slices, interfaces, structs and one-element arrays, kinds
strict, bools rejected, 386 field offsets checked.

**Bugs found on the way:** the SSA pipeline accepted a C-ABI return of
several words other than the 128-bit pair and failed late (the Stream
checker disagreed with sealing; now a backend limit); CallResults
round-tripped float32 results through float64, which canonicalized NaNs on
riscv64 (QEMU caught it) and quieted signalling NaNs on arm64.

**Tests.** nyancc's reproducers in all three pipelines on six targets;
(int64, error) with nil, fresh and global errors under concurrent GC; mixed
float and integer results reordered; strings, slices, interfaces and
structs by value; group recursion with several results and refused
mismatches; the pointer rules and the Bind refusal; a GOGC=1 gccheckmark
child returning objects with finalizers; 386 packing; register limits per
target; the C pair; the width rule both ways; CallResults kinds, widths, 386
splitting and NaNs; irinterp's OpCallResult; new irconform cases
(multi/returns, returns-branch, go-call) checked against generated code in
every conformance configuration and the SSA pipeline; TestMultiResultFuzz,
200 seeds of random result shapes at both tiers against irinterp. Planted
faults (all caught): amd64 result registers swapped, a 386 packed argument
at its own word, Bind ignoring kinds, the liveness check removed, a ppc64le
signed C argument zero-extended, a narrow projection not extended, an
unprojected result accepted, WordsOf accepting [2]int64, derived parameters
reordered, the width rule or its exemption removed, CallResults' signed
narrow result zero-extended or its Go path disabled or its float32 round
trip, irinterp reading the wrong word, irconform's multi path disabled, the
SSA C multi-word limit removed.

**Listings** against main: no change in any non-Go-ABI variant; on every
target 200 Go-ABI variants go from a limit error to OK (two-word returns now
accepted); on 386, 1,536 Go-variant listings change between OK hashes (the
ABI0 packing); new keys come from the multi/ cases.
Verification on main 4b9b4df: vet on six targets (root and backend), host
and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against a fresh copy of main
(200 rows per target from a limit error to OK, 1,536 386 rows between OK
hashes, 28 new rows; nothing went from OK to an error), and QEMU root,
compile and irconform on amd64, 386, riscv64, loong64 and ppc64le: all
pass.

## 2026-12-08 — Stack probes for frames over 4 KiB

Foreign entries were capped at 4,096 bytes per frame at Bind (security audit
F1's stand-in for probing, backend/execution/code.go), so nyancc's programs
with 520 to 660 values live across calls (frames of 4,112 to 5,280 bytes)
failed, and raising BytesAvailable only moved the failure from compile to
Bind. The design round (sp-20261207/proposal.md) found a worse hole:
ContextExternal code is never bound, so it had no cap, and a frame over the
guard size came out as one unprobed SP adjustment (sub RSP, 4152); a deep
enough frame in nyancc's executables could skip the guard page. nyancc
rejected External frames over 4 KiB as a stopgap meanwhile.

**Design** (the user, 2026-12-07; FORMS changes and eight decisions as
recommended). Compilers' -fstack-clash-protection (GCC 14, Clang 19,
probed per target) probe every 4 KiB, move SP step by step and switch the
CFA to another register; GCC aarch64 assumes a 64 KiB guard, and Clang
ignores the flag on riscv64 and loong64. nyanjit's form: for frames over
4,096 bytes the frame entry stores downward from the entry SP, first within
S1 of it and then every 4 KiB or less, touches the frame's bottom, all with
SP unchanged, then moves SP once (a signal arriving mid-prologue finds SP
above the guard, and SP-relative CFI rows stay valid). Rejected: moving SP
first and probing upward (a signal frame could land past the guard), a
probe loop (no free register at amd64 entry in both ABIs), and probing
frames of 4 KiB or less (they stay byte-identical). Go-managed frames over
4 KiB are probed too (harmless, simpler than a flag); the Foreign cap rises
to 1 MiB, like split and checkpoint frames; ppc64 rejects frames above 1
MiB; raw NewCode Foreign code declaring over 4 KiB must probe itself;
CheckpointStart stacks need a PROT_NONE guard of at least 4 KiB.

| Target | S1 | Probe |
|---|---|---|
| amd64 | 4096 | `mov qword [rsp-d], rsp` at d = 4096k and the frame, then `sub rsp, F` |
| 386 | 4096 below the pushes | `mov dword [esp-d], esp` after the pushes, then `sub esp, F-16` |
| arm64 (Go layout and frame record) | 4080 | the frame built in X17 with `str xzr, [x17]` after each step but the last, the LR/record store as the bottom probe, SP moved once |
| riscv64, loong64 | 2032 | `sd x0, 0(x31)` / `st.d r0, 0(r20)` after each odd step, the RA store as the bottom probe |
| ppc64le | 4096 | `mr r11, r1; stdu r11, -4096(r11)` per 4 KiB, the back-chain store as the bottom probe |

The probes live in the shared frame-entry encoders (FrameEnter,
FrameRecordEnter, 386 FrameEnterArea, the ppc64 OpFrameEnter expansion), so
both tiers, the SSA pipeline, ContextExternal and Go-managed frames get
them; the loong64 baseline leaf path now uses FrameEnter above 4 KiB. The
probes clobber only registers these sequences already used (X17, X31, R20,
r11), and reports list them. GoFrame SP-change offsets follow the longer
entries. FORMS rows changed or added on six targets (the sizes the proposal
computed; TestDocumentedForms and TestSizeAgreesWithEncoding pass).

**Also in this round:** the SSA path's bare ErrStackRequired (emitter.go,
emitter_control.go) and the six baseline frame() checks now say "call frame
N exceeds the M bytes StackPolicy.BytesAvailable allows" (nyancc's request),
still matching errors.Is.

**Tests.** TestFrameEntryProbes decodes eight entry forms (golang.org/x/arch)
for every frame from 16 bytes to 1 MiB in steps of 16 and simulates them:
no store or SP more than 4,096 below the lowest touched address, the first
store within S1, one SP move, the bottom touched, only documented registers
clobbered, GoFrame's SP-change PC right, frames up to 4,096 (4,112 on 386)
identical to the encodings at 8ee0cdc. nyancc's 520- and 660-value
reproducers lower (External and Foreign, three pipelines, six targets) with
the probes before the SP move, and run correctly as ContextForeign.
TestStackProbeGuard runs entries on a CheckpointStart stack above a 4 KiB
PROT_NONE guard with a shared-memory victim below it: SIGSEGV inside the
guard (on ppc64le QEMU reports address 0, so only the signal and the victim
are checked) with the victim intact. Go-managed frames over 4 KiB pass deep
recursion with stack growth, Callers and a panic. The error detail at both
tiers on six targets. Planted faults: an arm64 probe replaced by a NOP and
an 8 KiB interval (the encoder check and the guard test catch both); amd64
probes after the SP move and the bottom unprobed (only the encoder check:
an earlier probe still faults in the guard, so the guard test cannot see
ordering).

**Listings** against main: 382 accepted rows changed, all frames over 4,096
bytes (4,112 on 386), identical apart from the probe lines, the prologue
lines they replace and the code-size shifts (45 loong64 leaf frames now use
FrameEnter); 30 refused rows changed only their error text.

**Notes.** Compiled frames stay below about 32 KiB (the 4,096 spill words),
so only the encoder check covers frames up to 1 MiB. arm64's S1 of 4,080
assumes the caller touched its stack near SP; an AArch64 caller may leave up
to 1 KiB untouched, safe because arm64 thread guards are 64 KiB.
Verification on main 8ee0cdc: vet on six targets (root and backend), host
and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against a fresh copy of main
(382 accepted rows changed, the frames over 4 KiB, and 30 refusal texts;
nothing else), and QEMU root, compile and irconform on amd64, 386, riscv64,
loong64 and ppc64le: all pass.

## 2026-12-08 — Frame tables for unwinding through generated code (Unit.FrameTable)

nyancc asked for per-function frame (CFI) information so its objects and
executables carry .eh_frame and backtrace() and libgcc unwinding walk
through nyancc frames (they stopped at the first). This was phase 4 of its
2026-12-06 unwind request. The design round (cfi-20261207/proposal.md)
also found the SSA-pipeline arm64 frame miscompile fixed in f7a4238.

**Approved API** (the user, 2026-12-07; doc-comment amendment 2026-12-08):
in compile, `FrameTable{CodeBytes int; ReturnColumn uint16; Rows
[]FrameRow}`, `FrameRow{Offset int; Undefined bool; CFARegister uint16;
CFAOffset int; Saved []FrameSave}`, `FrameSave{Register uint16; Offset
int}`, `func (u *Unit) FrameTable() (FrameTable, error)`: each row is the
full frame state (DWARF register numbers, CFA-relative saves, the return
address among the saves once saved) from its offset on, accurate at every
instruction boundary; one FDE per unit, built by the front end. Rejected:
raw DW_CFA opcode bytes (front ends must interpret them to check them), an
.eh_frame byte helper (nyancc builds its own sections), describing Go-managed
units (the Go runtime unwinds them from the table Bind registers:
ErrUnsupported). Also decided: 386 now, golang.org/x/arch as a test
dependency, VRSAVE omitted and CR2-CR4 described at nyanjit's CR word (as
GCC and Clang do), libgcc-s1 and libc6-dev added to the riscv64 and 386
QEMU sysroots (Debian 13 packages; recorded beside each sysroot), and the
goUnwind rebuild on the rows left for later.

**Implementation.** Nothing is cached or changes code: each call walks the
unit's final physical code (baseline records, or the SSA pipeline's code
after its literal pool is placed) through a per-target model of SP moves,
frame entry and exit, tail calls, returns, prologue saves and checkpoint
sequences. Covered: baseline units at both tiers, SSA units, Streams, on all
six targets. Refused with ErrUnsupported: Go-managed units, and workspace
(StackNoUse) units that keep callee-saved registers in the workspace (on
386 every workspace unit: shift-by-register and 64-bit division borrow EBX,
ESI and EDI mid-body, which the oracle found; this widened the approved doc
comment, approved). Rows at the tricky spots: probes leave SP unchanged, so
the CFA changes only at the single SP move; the arm64 frame record gets one
row after the write-back STP for small frames, one per SUB step, or a row
after `mov sp, x17` for frames built in X17; 386 gets a row per push and a
+4 dip for OpLocalAddress's CALL/POP; saves stay listed through their
reload; after every return or tail jump the next row restores the body's
state for the stubs that follow; Resume is Undefined from its SP move
through the jump; ppc64le's BCL sequences in frameless functions put LR in
another register briefly, which a FrameSave cannot express, so those rows
are Undefined (a register-in-register rule would be a separate API).

**Tests.** L1: a per-instruction oracle decoding with golang.org/x/arch on
six targets, a fixed point along every edge including jump tables, checking
each boundary's CFA, every listed save, every unlisted tracked register,
entry-state restoration at returns and tail jumps, and Undefined exactly
where the state cannot be described: 2.35M to 7.36M boundaries per target
and tier over edge programs, irconform, workloads and scenario shapes, zero
failures. Nine planted faults (a row one instruction late, a wrong CFA
after the SP move, a save off by 8, a missing return-address save, no body
row after an inline epilogue, the arm64 X17 move taken early, ppc64le LR at
CFA+0, a missing 386 dip, a missing Undefined at Resume) each caught on
every applicable target at both tiers. L2: test-written CIE/FDE bytes
assembled beside the code and linked with real glibc and libgcc (static on
amd64, loong64, ppc64le and arm64; dynamic against the sysroots on 386 and
riscv64), _Unwind_Backtrace and backtrace() from a C callback through five
frame shapes at both tiers, natively on arm64 and under QEMU on the others:
all pass, and 140 fault executables are caught. glibc's backtrace() walks
the back chain on ppc64le and the EBP chain on 386, so _Unwind_Backtrace is
the real test there.

**Byte identity:** generated code unchanged on six targets (247,500 rows).
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (unchanged), and
QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass. Found on the way, pre-existing: with
`-tags nyanjit_no_goregister` the compile tests no longer build (from the
split-prologue and multi-result rounds), which the landing gate does not
run.

## 2026-12-08 — Width-neutral native IR type, stages 1-2 (ir.Native, SealedProgram.Resolve)

nyancc (N1) builds 386 code on a 64-bit host: today the Builder bakes the
host's pointer width into ParamBits, ConstNative and addresses, so a 386
TargetSpec got 64-bit pointer code (register pairs, SSE moves). The user
rejected a second constructor for target-width Builders ("adding a new
constructor for this doesn't look sound") and accepted an API change: a
width-neutral IR type resolved at lowering (nw-20261208/proposal.md).

**Approved API** (the user, 2026-12-08, with all ten recommendations):
abi.NativeWidth and ir.NativeWidth (255), ir.Native() Type,
(*ir.SealedProgram).Resolve(pointerBits uint8) (*ir.SealedProgram, error),
ir.Program.HostPointerBits and (*ir.SealedProgram).HostPointerBits(),
irinterp.Options.PointerBits; for stage 3, ConstNative(value uint64) and
builder.NativeBits deleted. Decisions: a marker width rather than a new Kind;
a native constant that does not fit 32 bits is rejected for 32-bit targets,
never truncated; addresses also accept 32-bit values; fixed-width raw forms
stay; Data-view fields are native; no native load/store opcodes; resolution by
copy, gated at 1% compile time, with in-engine resolution as the fallback;
WordsOf returns NativeWidth; Resolve exported. Later the same day the user
chose a Builder-side check for host-tied Streams (a target-bound Builder
refuses Data views and Cells for a target whose pointer width differs from the
host's, in stage 3) over a new ir.Segment.HostPointerBits field.

**Stage 1 (ir, abi, irinterp).** Native is accepted wherever a 32-or-64-bit
address or an at-most-64-bit integer was; native mixes only with native; an
immediate shift of a native value must be below 32; SignExtend from
NativeWidth needs a native input and a 64-bit result; a result word is native
in every return or none. Resolve rewrites Bits, types, Vars, label
parameters and entry, call and Effect signature words, checks 32-bit
constants and predicate immediates (zero- or sign-extended by condition), and
returns the program itself when it has no native value. abi resolves native
words to the architecture's pointer width; the interpreter resolves first and
refuses memory at a non-host width.

**Stage 2 (compile).** Lower resolves before tier dispatch; Emitter fragments
and RegisterScopes recordings are resolved; a Stream resolves lazily: the
baseline engine finds a native width where it already rejects odd widths,
then resolves that segment from that instruction on and hands the checker
the source, as for scalarized vectors. Two existing bugs fixed, each with a
test that fails without the fix: compile/checkpoint.go had no target
pointer-width check (ir/checkpoint.go said lowering had one: 386 silently
cut a 64-bit record to its low word; now ErrBackendLimit), and
compile/go_targets.go compared a cast against strconv.IntSize, the host's
width, instead of the target's.

**Compile time (decision 8).** Native programs fail the 1% gate with the
copy: +16% (collatz) to +49% (chain100) in Seal+Lower against their 64-bit
originals, mostly write barriers and GC from copying 152-byte instructions
with pointers (a shallow copy halved an earlier deep copy). Only tests build
native programs today, so in-engine resolution replaces the copy before
stage 3 makes the Builders emit native. Programs without native values: the
first version cost +3.2% to +4.5% in baseline mode (+8.8% tiny) on a quiet
core 5, from a per-segment pre-scan in Stream (4.7% of baseline chain1000),
error-sentinel checks on the fast path and a larger Stream and
SealedProgram. Fixed by the lazy detection above, a lazily allocated
Resolve cache and inlinable abi checks: instruction counts +0.4% to +0.9%
per compile. Final timing (core 5, alternating, medians of 3x7): 19 of 21 mode/kernel
rows within 1% of main; baseline loop +1.2% and +1.4% in a 8x7 rerun,
baseline tiny +2.3% then +0.9% in the rerun (about 40 ns).

**Tests.** Golden Resolve to exactly the 32- and 64-bit programs; validation
tables; native programs lowering byte-identically to their fixed-width
twins on six targets at both tiers and the SSA pipeline, via Lower, raw
input and Stream with and without CheckSegments, including a native value
late in a segment; nyancc's 386 reproducer (native Param; Load32: plain
movs, no SSE) and FrameAddress; execution against irinterp; 19 planted
faults, all caught (Resolve leaving native or writing its source, a 64-bit
constant truncated on 386 in Resolve and in Stream, native mixed with 64 in
ir and in the stream checker, the host-tied check removed, native resolved
to 64 on 386, unresolved predicate immediates, the engine missing a native
width, the checker skipping a lazily found native segment, both bug fixes
reverted, abi reading native as 64 on 386, the interpreter ignoring
PointerBits). Until stage 3, the checkpoint width fix stops a host Builder
from building checkpoints for a target of the other width, so three tests
are narrowed to matching widths (TestCheckpointTailCallRestores skips on
32-bit hosts; found under QEMU 386).

**Byte identity:** generated code unchanged on six targets (247,500 rows).
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (unchanged), and
QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass. nyanjit_no_goregister's test build fails as on main, no
worse.

## 2026-12-09 — Native widths resolved in the baseline engine, not by copy

Stages 1-2 of the native IR type (previous entry) resolved a native program
by copying it (SealedProgram.Resolve) before lowering, which cost native
programs +19% to +55% in Lower, +14% to +76% in Stream and +14% to +85% in
a checked Stream against their 64-bit twins (decision 8's 1% gate), and
left baseline loop +1.2% to +1.4% for programs without native values. The
approved fallback, in-engine resolution, replaces the copy on the engine's
paths. No exported identifier changed.

**Design** (ier-20261209/design.md). The baseline engine reads the source
in five places, and resolves there against the target's pointer width
(e.ptrBits): instruction() takes a native width in its existing branch for
widths other than 8/16/32/64, so fixed-width programs never enter it, and
there checks (the same ValidationError as Resolve) and truncates a native
constant on 386; OpSignExtend from NativeWidth becomes Imm 32 on 386 and a
CastUnsigned record on 64-bit targets; variable() gives a native Var the
pointer width; the entry Signature and the call and Effect clones the
engine already made get their native words resolved; predicateNode checks
native comparison immediates on 386 and extends them by condition. A native
record is marked in its lane field (unused by scalar records: laneNative,
255), so the Stream checker still sees NativeWidth and keeps its
native-only-with-native rule. stack.address and frameValue read the
record's width (dropping a 152-byte instruction copy). Removed: the lazy
Stream restart (errBaselineNative, resolveFrom, engineSegment). ir
allocates the Resolve cache on first use instead of at Seal (20 ns per
native Seal). The checker build audits that no record, Var, entry, call
Signature or effect keeps a native width.

Still copied, on paths the jitbench kernels do not reach: the SSA pipeline
(TierOptimized's fallback; at TierOptimized, 1,117 to 1,134 irconform cases
per target reach it, 20 of them without vectors: the integer and float
Min/Max operations the engine does not lower; 3 of 18 workloads: vectors and
both sha256), the baseline tier's whole-program vector legalizer, a
Stream's scalarizer from its first vector on (only for segments with native
values of their own), RegisterScopes recordings and Emitter fragments.

**Bugs on the way** (found by profiling, not tests): native marks first kept
in a []bool grown per record cost +10% on chain (write barriers on the
slice header); a capacity-long array still left 1% on checked Streams; the
checker's arithmetic fast path excluded native widths (+8% on checked
chain100).

**Compile time.** Native programs vs their 64-bit twins (core 5,
alternating, medians of 15): Seal+Lower -1.7% to +0.5% at both tiers;
Stream -2.7% to +0.8% except one baseline chain1000 row at +3.3% that
flips sign between runs and paths. Programs without native values vs main
before the native type (8ed0509): within 1% in every mode and kernel except
baseline collatz, +1.0% to +2.1% in four runs, which main at 8d41858 shows
too; instructions +0.4%, cycles 1.5% lower on core 6 than 8ed0509 (code
layout). In the agent's 8x7 rerun baseline tiny was +0.3% and loop +0.5% against
8ed0509; a second 8x7 run (core 5, the three trees alternating) gave
collatz +1.3%, loop +1.8%, tiny +1.4% against 8ed0509 and -0.2%, +0.8%,
+0.2% against 8d41858, with per-compile instructions against 8ed0509 of
-0.4%, +0.6% and +1.6% (tiny's count moves about 1% between runs). So
the round costs nothing against main and the stage 1-2 residue against
8ed0509 is at the 1% noise floor, not clearly recovered.

**Tests.** A twin differential: every listing-corpus program that still
validates once its 64-bit integers are native (2,460 of 3,445) against
Resolve of it, six targets, both tiers, every configuration: 176,952 rows,
168,144 identical, 8,808 erroring on both sides, 0 different. New twin
cases (pointer calls, vector loads at native addresses, a vector loop,
narrow Go parameters, call effects, two-result Go calls, engine reuse).
Planted faults: 44, all caught; four only by the checker-build audit (a 386
sign extension from 64, an unresolved sign-extension width, an untruncated
native constant on 386, an unresolved effect clone), three of which emit the
same code, so no listing test sees them. Deviation: at TierBaseline the
first of several native errors is reported in record order, which can differ
from Resolve's (constants, then predicates); TierOptimized's is Resolve's.

**Byte identity:** generated code unchanged on six targets (247,500 rows).
Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (unchanged), and
QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass.

## 2026-12-09 — Native IR type, stage 3: the Builders emit native values

Stage 3 of the approved design (nw-20261208/proposal.md; stages 1-2 and
in-engine resolution in the two previous entries): the Builders build
native values, so a program built on any host lowers for every target, and
386 code built on a 64-bit host is 32-bit code.

**API, as approved:** ConstNative(value uint64) in both packages (was
uintptr), builder.NativeBits deleted; doc changes, including
execution.WordsOf and SignatureOf returning NativeWidth for int, uint,
uintptr and pointer-shaped words (NewCode, NewTemplate and Code.Func read
native words as the host's width). No other exported change.

**What changed.** Native producers: ParamNative, ConstNative, CastNative,
Symbol (Bits NativeWidth, was 0), ReturnAddress, FrameAddress, Checkpoint's
result, StackData addresses, and Data views' Addr, Base, Index, Len and
int/uint/uintptr fields. ParamBits, ConstBits, LiteralBits, CastUnsigned,
ParamWord, AtomicLoad and SignExtend accept ir.NativeWidth; address
operands accept native, 64 or 32 bits; call and tail-call targets native or
64; checkpoint operands must be native. Data views, StackData and cells set
HostPointerBits, validation requires it with a ParameterTypes entry, and the
pointer-width check's ParameterTypes exception is deleted. The user's choice
for host-tied Streams (2026-12-08): a Builder bound to a target of another
pointer width refuses ValueParam, PointerParam, SliceParam, StackData,
ValueCell and SliceCell with ErrInvalidFunction, Lower's error for the same
mismatch. The cross-width checkpoint tests narrowed in stages 1-2 are back
(all six targets from any host; TestFrameTableOracle now fails on any
checkpoint program that does not lower). About 60 test files, irconform
(host-independent now), workload, the examples and varfuzz were migrated,
each native-versus-64 choice made per site; jitbench uses ParamBits(64) and
is unchanged.

**Bugs on the way.** Several compile paths that rebuild a program dropped
HostPointerBits (the Stream recorder, the vector legalizer, Var promotion,
cross-block threading, sealedView), so a Data-view program with vectors
failed in the SSA pipeline; found by the agent's tests, fixed, and covered
by TestBoundOptimizedDataViewRecording (the Var promotion and cross-block
drops are not observable today). Under QEMU, eight 386 tests and one amd64
test mixed widths in host-specific code; migrated. And a compile-time bug
class no test caught: the new hostBound field grew builder.Builder from 760
to 768 bytes; with the 8-byte header Go gives pointer-carrying objects over
512 bytes, NewSegmentBuilder moved from the 768- to the 896-byte size class,
128 more bytes per streamed function, tiny +2.9% to +3.8% in all three
modes while instructions moved only +0.3% to +0.6%. Found by diffing
allocations per compile (same count, +128 bytes) and an allocation profile;
fixed by moving the field into padding, with TestBuilderSizeClass guarding
the class (fails with an 8-byte field added). Main was already 8 bytes
below the line. Tiny after the fix (core 5, 8x7, alternating main, stage 3
as delivered and the fix): baseline +0.3% (was +1.7%), optimized +0.2%
(+2.0%), unbound +0.7% (+2.1%); the other kernels were within -1.0% to
+0.9% before the fix, which only removes an allocation's bytes.

**Listings.** amd64, arm64, riscv64, loong64, ppc64le: 0 of 41,250 rows
changed (84 new rows from native AddScaled cases). 386, built on arm64:
23,915 rows changed: 23,838 still compile, with SSE references down 22.6%,
adc/sbb down 43% and instructions down 3.4% over the changed rows (192
scenario rows grow: a native parameter zero-extended into XMM); 12 now
compile (raw stack-address programs that are native now); 65 errors change
message (StackData programs are host-tied now; scenario/7 register words);
none goes from compiling to failing. Small 386 functions now push and pop
the four callee-saved registers (stage 4).

**Cross-build.** Programs built on arm64 and under QEMU 386 marshal to equal
JSON except host-dependent ones (host-tied StackData, syscall numbers, a Go
function address, workload sizes), and give equal ListingSymbolic on six
targets except those and hardened rows, whose random keys are seeded per
host. nyancc's reproducers on 386 at both tiers and the SSA pipeline:
ParamNative; Load32 is one 32-bit load with no SSE, int f(int *p) a 32-bit
add, and FrameAddress, ReturnAddress and checkpoints lower on all six
targets from either host. Planted faults: all six required (ParamNative
emitting 64, ConstNative truncating, a Data view not setting
HostPointerBits, the bound-Builder refusal removed, WordsOf returning 64,
the ParameterTypes rule removed) and eight more caught; the Var promotion
and cross-block HostPointerBits drops are not, being unobservable.

**Byte identity:** generated code unchanged on the five 64-bit targets
(41,250 rows each). Verification: vet on six targets (root and backend),
host and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (386 classified
above), QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass; the root suites again after the Builder size fix.

## 2026-12-09 — Async-safe scopes: asynchronous preemption of marked managed code (stage 1)

nyancc found that a ContextGoManaged function whose loop makes no call never
yields: with GOMAXPROCS(1) a goroutine that would end the loop never runs,
and with GOMAXPROCS(2) a runtime.GC() waits forever to stop the world.
Managed frames are registered as assembly (FuncFlagAsm) with every PC
unsafe, so the runtime refuses the preemption signal at every PC, and a loop
without calls never reaches a stack check, the only synchronous safe point.
README documented it ("Do not run unbounded loops in-process").

**Rejected first: back-edge polls** (poll-20261209/proposal.md): a check of
g.stackguard0 at every loop header and a call to morestack_noctxt when
preemption is requested. The prototype fixed the reproducer on arm64 and
amd64, at 3 instructions per iteration and a forced frame (loop: 0 to 112
bytes), but a poll can let the runtime move the stack, and a stack-area
address held across the loop then pointed into the old stack (wrong in 20 of
20 runs): such loops would have stayed unpolled. The case for polls rested on
my claim that Go's asyncPreempt saves only the low 64 bits of vector
registers on arm64 and only X registers on amd64. The user questioned it, and
the Go 1.27.4 source says otherwise: arm64 saves all 32 V registers in full,
amd64 X0-X15 (Y, Z and K with GOEXPERIMENT=simd), 386 XMM, loong64 LSX and
LASX; only ppc64le saves just the 64-bit FPRs. nyanjit emits 128-bit SSE2,
NEON and LSX only. Hand-written Go assembly is never preempted
asynchronously; compiled Go, SIMD included, is, and the runtime never copies
or shrinks a stack at an asynchronous stop (runtime/stack.go) and scans the
interrupted frame conservatively, so stack-area addresses stay valid and
pointer-free frames need no maps.

**Design** (async-20261209/proposal.md). The user chose opt-in: "We should
be able to mark arbitrary scopes async-safe, default unsafe." Approved
(2026-12-09): ir.ScopeExit.AsyncSafe bool (nested scopes inherit; a
permission, ignored outside ContextGoManaged and, until stage 2, by the SSA
pipeline); the Builder form the user shaped, builder.ScopeOption
func(*scopeOptions), func builder.AsyncSafe(o *scopeOptions) as the option
itself, Enter(options ...ScopeOption) in both Builders, the root package
aliasing ScopeOption and its callers writing Enter(builder.AsyncSafe) (an
EnterAsyncSafe method, a constructor returning an option, an exported
package variable and an exported options struct were the alternatives);
goregister.PCRange{Start, End int} and Frame.AsyncSafe []PCRange; the
README contract text; Go 1.27 only (the agent suggested 1.26 too; managed
frames themselves are gated to 1.27). Accepted deviations: the
Frame.AsyncSafe doc says ranges are ErrUnsupported on other releases; a
marked scope must be bracketed by its enter and leave markers; Enter(nil)
is ErrInvalidFunction; marked C-ABI managed entries on arm64 and loong64
save X27/R30; marks keep working under nyanjit_no_split_prologue.

**Rules.** At a safe PC the SP delta must be exact with the return address
where the unwinder looks, nothing may be live below SP, no write barrier may
be in progress, and no register that asyncPreempt does not restore may hold
a value (arm64 X27 and loong64 R30, which it returns through; riscv64 X31;
ppc64le R0, CTR and VSX; 386 x87). So: whole blocks inside a marked scope
are safe, minus the prologue, frame leaves, returns, tail calls,
out-of-line code and the write-barrier window; X27 and R30 are withheld in
marked functions; riscv64 runs an X31 liveness pass (the prototype's
record-start rule missed X31 live from a call-target load to the jalr and
from a compare to its branch); ppc64le safe-at-first-PC for groups using
R0, CTR, LR or VSX, and no ranges in functions with vectors or CTR loops;
386 excludes the x87 records. goregister drops FuncFlagAsm only for frames
with ranges and writes them into the unsafe-point table; frames without
ranges register byte for byte as before. Two static checks stay on in
production (ranges at the full-frame SP delta; a layout check of the
excluded sequences): the planted prologue, out-of-line and write-barrier
faults are caught deterministically only by them.

**Results.** On all six targets a marked loop returns 21-58 ms after the flag
is set (the 20 ms sleep plus a 10 ms slice, as for compiled Go) and a GC
under GOMAXPROCS(2) completes (0.5 ms on arm64, 18-166 ms emulated);
unmarked loops and marked loops lowered by the SSA pipeline still hang.
Register, vector and stack-address stress under constant GC: correct
everywhere it ran; the write-barrier loss test passes on arm64 and amd64.
19 planted faults caught. Unmarked programs: generated code and goregister
metadata unchanged, compile time within noise (instructions -1.8% to
+0.9%); marked programs: +0.7% to +3.2% compile time, run time unchanged
except under register pressure (pressure kernel +3.9%, X27 withheld).
Under QEMU with all five targets running at once (host load about 25), the
first version of TestAsyncPreempt hit its one-minute hang limit on amd64 and
386 (compile, bind and emulated child start take most of a subtest) while
the computation took 0.9 s: hangs are now judged from a line the child
prints just before entering generated code (controls must not return within
2 s of it; marked runs return 25-60 ms after it).

**Byte identity:** generated code unchanged on six targets (41,334 rows
each). Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (unchanged), and
QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass.

## 2026-12-09 — Async-safe scopes, stage 2: the SSA pipeline honours the mark

Stage 1 (previous entry) left code the SSA pipeline lowers unpreemptible
even inside a marked scope: TierOptimized vector programs on most targets,
the Min/Max operations the engine does not lower, engine refusals and
frame-fit fallbacks. Stage 2 gives that code stage 1's ranges and
guarantees. No exported identifier changed.

**Design.** lowerSSA marks a program async-safe only for ContextGoManaged on
the Go 1.27 gate with a block wholly inside a marked scope; ppc64le vector
programs (scalar Min and Max included) and compact loops stay unmarked, as
in the engine. Provenance is by label rather than a tag on each physical
instruction: the layout passes keep labels in order and never move one past
code, so the plan records each block label's final PC and mark, and the
first out-of-line label (write-barrier stubs, then the split slow path).
Ranges are cut at encoding by machine opcode: frame entry, returns, tail
calls, jump tables, literal data, saves, the stack check and sequences are
unsafe; frame leave, restores, an x87 return load and any instruction
naming the withheld register are unsafe up to the next block label; the
write-barrier window is found by walking back from the branch to
out-of-line code to the flag load; nothing after the body is safe. riscv64
X31 and 386 x87 use backward liveness with labels and branch targets as
joins; ppc64le uses stage 1's start-only decoding. arm64 X27 leaves the SSA
allocators through the preserved list (its memo key gained the case);
loong64 R30 is in no SSA list but is reported written and saved by a marked
C entry. The frame check is shared with stage 1, and a second, independent
layout check finds the forbidden spans and the out-of-line start from the
stack-check slow path and the write-barrier branches. README drops the SSA
exception; ppc64le's now reads "vector operations (scalar Min and Max
included) or CTR loops".

**Bug found on the way** (by the agent's own tests): the range walk decoded
in batches of 16 and could run past the body into out-of-line code, an
index out of range, a panic in production whenever the last block before
the stubs is marked. The decode window is clamped.

**Results.** On all six targets the marked reproducer forced through the
SSA pipeline returns in 22-60 ms (33 ms on arm64), and marked Min/Max and
vector loops at TierOptimized, which take the pipeline naturally, return
too, except on ppc64le, where they stay unpreemptible as documented;
unmarked controls still hang. Register, vector and stack-address stress
through the SSA path correct on all six targets; the write-barrier loss
test passes on all three paths on arm64 and amd64. 18 planted faults caught
(static checks: prologue, epilogue, frame records, the withheld-register
restore, a stub given its block's provenance, the write-barrier window,
riscv64 X31; listing checks: X27 and R30 allocatable, R30 unsaved in a C
entry, ppc64le vector and CTR functions given ranges; root runs: the mark
ignored, unmarked frames given ranges). As in stage 1, the prologue, stub
and write-barrier plants with the static checks off are not caught
dynamically. Compile time of unmarked programs within noise (instructions
-1.9% to +0.9% in every mode and forced SSA); marked SSA functions +2.6% to
+3.9% compile time, run time +1.6% (pressure, X27 withheld) and +0.3%.
With the SSA pipeline forced, five arm64 gm/Go scenario rows differed
between base and work; the agent showed they also differ between two runs
of one tree (a host mmap address in X0) and match once addresses are
masked.

**Byte identity:** generated code unchanged on six targets (41,334 rows
each); unmarked goregister metadata unchanged. Verification: vet on six
targets (root and backend), host and backend suites by default, with
nyanjit_no_split_prologue and with nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, the six-target listing
differential against main (unchanged), and QEMU root, compile and irconform
on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-10 — Examples for vectors, write barriers, preemption, checkpoints and unwinding

The user asked for examples of the recently added features. Five runnable
examples, each with a test in the normal suite and a README row: vectors
(AXPY over int16 in Vec(8, 16) lanes with a scalar tail, VectorsAuto vs
VectorsOff, printing each operation's lowering class and the host's vector
instructions), writebarrier (StorePointer reversing a Go linked list while
the collector runs at GOGC=1; -plain with Store64 loses nodes within one or
two rounds, or the runtime aborts on a marked free object), preemption (a
call-free spin loop in Enter(builder.AsyncSafe) under GOMAXPROCS(1);
-control re-runs it unmarked in a child killed after 2 s), checkpoints
(Checkpoint and Resume as setjmp/longjmp out of deep recursion of generated
C functions, with a per-process key) and unwind (FrameTable rows interleaved
with the listing and the CIE/FDE instructions they encode to, for any of the
six targets). barriers, which predates them, got its missing README row.
Each degrades with a message where the feature is unavailable (build tag,
target, Go 1.27).

Found while writing them: float32 lanes scalarize their multiply and add on
loong64 and ppc64le, and int32 lanes scalarize the multiply on amd64 (SSE2
has no 32-bit lane multiply), so the vectors example uses int16, native or
expanded on all four SIMD engines; on 386 the baseline engine keeps vectors
native only in straight-line programs, so a vector loop is scalarized there;
docs/simd-design.md still says floating vector lanes are unsupported, which
the README contradicts; Report.VectorOperations lists an OpLabelParam entry
under VectorsOff.

Verification: go test ./examples/... natively (and the write-barrier example
with its tag), and under QEMU on amd64, 386, riscv64, loong64 and ppc64le
(power10; vectors also power8); vet for six GOARCH with and without the tag;
gofmt. No library code changed.

## 2026-12-10 — Module path is github.com/nyanjit/nyanjit

The user changed the root module path from github.com/moriyoshi/nyanjit to
github.com/nyanjit/nyanjit. The rename was carried through every tracked
file: Go imports (1,500 files), the backend, e2e, e2e/ppc64cgo and
examples/snake_termbox modules' paths, requirements and replace
directives, README, docs, NOTICE's project URL, scripts and skills. Earlier
JOURNAL entries keep the old path, as written. gofmt reordered the imports
of examples/snake_termbox (nyanjit now sorts after nsf). Downstream
modules (nyancc, wao) must rename their imports and replace directives.
Verification: vet on six targets (root and backend) and for the e2e and
snake_termbox modules, host and backend suites by default, with
nyanjit_no_split_prologue and with nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, the six-target listing
differential against main (unchanged), and QEMU root, compile and irconform on
amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-10 — Native IR type, stage 4: 386 code from native programs

Stage 3 (JOURNAL 2026-12-09) made 386 code built on a 64-bit host real
32-bit code but left three costs, plus nyancc's finding that a same-width
cast became a register copy. No exported identifier changed.

**Signed compares at native width.** Builder.Compare and CompareImmediate
extended an 8-, 16- or 32-bit operand of a signed condition to 64 bits, so
on 386 every such compare was a register pair (nyancc). They now extend to
native, which fills its register on every target (docs/ir.md §5.3, wording
updated), and the engine treats SignExtend(x32, 32) as an identity, so on
386 a 32-bit compare is one cmp, with no SSE pair and no adc/sbb. Generated
code on the 64-bit targets is unchanged by this item.

**Same-width casts emit nothing.** The reproducer only showed the copy when
both values stayed live (a store to the value's own address, a later block,
a Var, a call argument, a hardened function). The engine marks a cast or
sign extension whose operand already has its width and forwards every
reader to the operand (instruction operands, call and checkpoint arguments,
edge arguments, results, switch selectors, predicate values and anchors,
scope exports, Var initial values); the SSA pipeline does the same on a
resealed clone (compile/identity_casts.go). The user chose (2026-12-10) to
forward fixed-width identity casts too, so a native program still lowers
byte for byte like its resolved 64-bit form (TestNativeLowersAsFixed);
native-only forwarding would have broken that. A planted fault showed why
forwarding must be consistent: missing one reader (terminator values)
silently dropped a hardened bounds-check clamp (TestStackAreaHardenClamp).

**386 compare reloads.** A spilled compare operand of 32 bits or less now
reloads into EAX/ECX with one mov instead of movsd plus movd. The first
version miscompiled every 386 compare of a spilled 32-bit operand against an
immediate outside +-4095: loading that constant into XMM1 goes through EAX,
which now held the operand. Only the QEMU 386 suite caught it; the constant
now goes to ECX and TestNative386Compares checks the listing on any host
(shown to fail without the fix).

**Cross-build tests.** TestCrossBuild (compile/scenariofuzz and
compile/varfuzz) builds its package for GOARCH=386, runs it natively on
amd64 or under qemu-i386, and compares per-program JSON hashes and
symbolic-listing hashes on six targets with the parent's. Host-dependent
programs are excluded by content (HostPointerBits, syscalls, Go calls,
hardened rows); it skips without a 386 sysroot, under -short and under the
build tags that change listings.

**Left for later** (the user, 2026-12-10): small 386 functions push and pop
all four callee-saved registers whenever they have a frame; saving only the
used ones needs new i386 frame API.

**Listings** (against main 9ff2661): 386 7,599 rows changed (3,782 shorter
from the reloads with 43,646 fewer movsd; 1,668 from the compares, about 25%
fewer instructions, every adc/sbb pair gone; 1,629 from the casts, 66 of
them two SSE moves longer); amd64 1,383, arm64 1,413, riscv64 1,300, loong64
1,296, ppc64le 1,413, all from the casts: about 60% shorter (moves -1,452
to -3,561 per target), 250 to 435 rows per target 1 to 6 instructions longer
(scenario shapes 18 and 19, where the source now stays live where the copy
was; the code the same program gets when written with 64-bit values), and
30 to 48 rows with identical code reporting fewer clobbers. Every changed
row still compiles; none gained or lost an error. Compile time
(core 5, alternating main and work, medians of 3x7): -2.9% to +3.1% in
wall time, both signs per mode; per-compile instructions for the kernels
that moved: -0.2% to +0.4% (unbound chain1000 +0.4%, optimized chain1000
-0.1%). jitbench kernels' generated code is unchanged (their compares are
64-bit), so run time was not measured.

**Verification:** a compare differential over widths 8/16/32/64/native,
every condition, branches, predicate values and immediates on 22 boundary
operands at both tiers and the SSA pipeline against irinterp and Go, on all
six targets; planted faults all caught; vet on six targets (root and
backend), host and backend suites by default, with nyanjit_no_split_prologue
and with nyanjit_go_write_barrier, alloc-check and poison builds, the
2,000-seed Var sweep (192 seeds under QEMU 386), the six-target listing
differential against main (classified above), and QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-10 — Async-safe scopes on ppc64le vector and CTR-loop code

Stages 1-2 of async-safe scopes gave ppc64le functions with vector
operations (scalar Min and Max included) or CTR loops no safe ranges,
because Go's asyncPreempt on ppc64le (runtime/preempt_ppc64x.s, Go 1.27.4)
saves R3-R29 except R12/R13, CR, XER, F0-F31 and FPSCR only: doubleword 1
of VSR0-31, the VMX file (VSR32-63), VSCR, VRSAVE, R0 and CTR (it returns
through CTR) are lost. The design round (ppcv-20261209/proposal.md) found
that scalar Min/Max is compare plus isel with no VSX: the stages refused it
by looking at the IR rather than the code. Only native vectors (v2-v31,
baseline engine, sealed programs) and CTR loop counts are live there.

**Approved (the user, 2026-12-10, all eight decisions):** (a) a data-flow
over the final code makes any PC where a VMX register or CTR is live unsafe
(unknown VMX forms conservatively), kept in production; (b) a marked block
starts with every vector in its memory home (Var parts, cross-block values,
label parameters), so every marked loop has a safe PC each iteration; (a)
alone gave the loops no safe instruction at all; (c1) no CTR loops in marked
code (the engine skips loops spanning a marked label, the SSA pipeline skips
FuseLoops for the whole marked function: a per-loop mask would have changed
machine.LoopFuser); a test parsing preempt_ppc64x.s that fails if the saved
set changes; the README, Go runtime contract and PreferCompactLoops wording;
the power8 X-form home cost accepted for now; QEMU_ONE_INSN_PER_TB=1 in the
QEMU skill. Rejected: splitting vectors across FPRs (2-3 instructions per
use), signal-context or trampoline tricks (runtime internals), loop polls.

**Soundness fixes in the landing round:** a record's writes after its first
internal branch no longer hide later reads (the branch may skip them), and
a label the engine's liveness cannot find counts as everything live instead
of falling back to PC 0.

**Results** (QEMU power10 and power8, plain and with one instruction per
translation block, which lets a signal land at any instruction): marked
vector, Min/Max and compact loops return (16-43 ms plain), GC under
GOMAXPROCS(2) completes, unmarked controls still hang; vector stress with a
competitor scribbling 16 vector registers and a GC every millisecond is
correct. 11 planted faults caught (the dropped-liveness fault dynamically
only with one instruction per block). Cost, marked ppc64le vector loops
only: +2 instructions per vector Var per iteration on power10, +4 on power8
(TestAsyncSafePPC64Cost); compact loops +2. Unmarked code is unchanged.
Hardware preemption latency in vector-heavy loops is estimated, not
measured: few PCs are safe (4 of 48 in the heaviest kernel), so a time-slice
stop may take several scheduler ticks.

**Byte identity:** generated code unchanged on six targets (41,334 rows
each). Verification: vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main (unchanged), and
QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le (power10 and power8): all pass.

## 2026-12-10 — Spin hints (Builder.Hint, OpHint)

nyancc compiles PostgreSQL, whose spinlocks' spin_delay (s_lock.h) is inline
assembly: arm64 `isb`, x86 `rep; nop`; 847 files failed with "inline
assembly is not supported". nyancc maps a closed list of no-operand
templates to one IR operation; nyanjit had only Fence, a full memory fence
far heavier than a spin hint. A design round (hint-20261210/proposal.md)
measured and chose the encodings; the user approved its API and
recommendations.

**API:** op.HintKind (HintSpinPause, HintNop; zero invalid) with Valid, op.OpHint
(no value; Imm is the kind) and ir aliases; builder.(*Builder).Hint(kind
ir.HintKind) error and the root Builder's Hint(kind ir.HintKind);
machine.OpHint and SelectedHint; Hint(machine.Instruction) error on the
amd64, arm64 and i386 assemblers and the riscv64 and loong64 byte
assemblers (ppc64 uses unexported opcodes). FORMS rows in a "Hints" section
on six targets. Rejected: Yield (on arm64 `yield` measured the same as a
nop; cheap to add later), wfe/sev and x86 wait instructions (event
semantics, not hints), new Barrier kinds (a hint guarantees nothing),
Policy capabilities or CPU-profile gates.

**Encodings:** SpinPause is `pause` on amd64 and 386, `isb` on arm64 (as
PostgreSQL, which found it better than yield, and Rust use; about 25 cycles
here, yield about 0), riscv64 `pause` (Zihintpause, a nop on older cores),
loong64 `ibar 0` (as Rust and Go), ppc64le `or 27,27,27` (glibc's yield
hint: the Linux pair leaves a different priority, POWER10's wait faults on
older cores); Nop is each target's canonical nop.

**Semantics:** ordered like Prefetch: never removed, in order with memory
operations, atomics, fences and calls, while pure values may move across it;
not a call (no clobbers, flags or frame); an ordinary safe PC in async-safe
scopes; an irinterp no-op; both tiers and the SSA pipeline.

**Found on the way:** riscv64 `pause` is a FENCE encoding, and the
async-safe X31 decoder treated every MISC-MEM instruction as reading and
writing X31, so a marked spin loop lost all its safe ranges and never
yielded (QEMU gmp1/hint hung). The same rule left every riscv64 async-safe
loop containing an atomic (whose fences are MISC-MEM) with no safe range,
since stage 1 of async-safe scopes: exactly a spin-wait's shape. MISC-MEM
(FENCE, FENCE.I, CBO) now reads rs1 and writes rd only, as encoded;
TestAtomicLoopAsyncSafe fails on riscv64 at three tiers without it.

**Tests:** encodings against FORMS and x/arch disassemblers, runs on six
targets (ppc64le power10, power9, power8; riscv64 with and without
Zihintpause); a hint stays between two stores and once per spin-loop
iteration at both tiers and the SSA pipeline (a spin loop polls about 40
times less often with isb than with nop on this host), contexts, validation,
the stream checker, async-safe ranges; planted faults (dropped or moved by
either pipeline, a wrong loong64 encoding, Imm 0 accepted) all caught.

**Byte identity:** generated code unchanged on six targets (41,334 rows
each; 72 new rows are the new irconform hint cases). Verification: vet on six
targets (root and backend), host and backend suites by default, with
nyanjit_no_split_prologue and with nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, the six-target listing
differential against main (unchanged), and QEMU root, compile and irconform
on amd64, 386, riscv64, loong64 and ppc64le: all pass, except the loong64
compile suite's TestBaselineDeadInitialListing, a known flake (its hardened
listings depend on random blinding keys; about 1% of runs on main too).
Compile time within noise; instruction counts within 1%.

## 2026-12-10 — 386 frames push only the callee-saved registers they use

Stage 4 of the native IR type left 386's FrameEnterArea pushing EBX, ESI,
EDI and EBP whenever a platform-stack frame exists; the baseline engine
keeps general values only in those four, so every function holding a value
in a register paid four pushes and pops (wl/tiny: 10 frame instructions,
14 bytes). A design round (f386-20261210/proposal.md) chose the form; the
user approved it and its recommendations.

**API:** seven new identifiers in backend/target/i386, nothing changed:
FrameBytesSaved, and FrameEnterSaved, FrameLeaveSaved and TailCallSaved on
ByteAssembler and TextAssembler, taking a backend.RegisterSet of EBX, ESI,
EDI and EBP, pushed in that fixed order. They sit beside OpFrameEnter, as
arm64's frame-record forms do; FORMS documents them with 14 example rows
and a dedicated test, since TestDocumentedForms assembles only opcode rows.
Rejected: a RegisterSet in machine.Instruction (80 bytes on every
instruction of every target), the amd64 spill pattern (each save grows from
1 to 4 bytes, +156 KB over the corpus), saved sets as assembler state (every
measuring encoder would carry it). Go-managed code, Go-ABI code and code with
Go calls keep the four pushes (GoFrame, pcsp, async-safe ranges untouched);
the SSA pipeline (2,108 corpus rows still push four registers, leaves
included) is stage 2; the generic OpFrameEnter keeps its sub ESP, 0.

**Bug the four pushes hid:** 386's 64-bit shift-by and division expansions
borrow EBX, ESI and EDI and restore them from a slot around the use; with
saved-set frames the frame-table oracle failed 26 units, because nothing
saved them for the caller. Those expansions now mark the registers used.

**Listings:** the five other targets unchanged; 386 changed 9,686 rows of
41,406 against main 85a9b98 (9,662 against the base without hints, plus 24
hint programs): every one a frame-only difference after normalising ESP
displacements and labels, none grows, 3 stack-budget messages name a
smaller frame; -200,566 instructions and -229,994 code bytes over the
corpus, median -10 bytes per row; wl/tiny's frame is push EBX; push EBP;
... pop EBP; pop EBX (4 bytes). Only plain C platform-stack configurations
change.

**Tests:** the frame-table oracle for 386 at both tiers (FRAMEORACLE_FULL=1,
12,224 units per tier) and the SSA run; libgcc unwinding through all five
frame shapes at both tiers (Docker bao-ci-cross); TestCrossBuild; QEMU 386
compile, root (managed code, checkpoints, async preemption with one
instruction per block), irconform, varfuzz and a 512-seed Var sweep. A new
host test (TestBaseline386FramePushes) decodes every frame record and
checks pops mirror pushes, ESP adds match subs, and pushes equal the saved
set: the design round's pops-disagree fault was caught only by the oracle
and QEMU crashes before. Planted faults (an unsaved ESI, pops disagreeing,
a frame-table offset one word off) all caught.

**Compile time:** instruction counts within 0.5% on the host modes and the
386 modes (the prototype's +1.1% on the 386 baseline loop was cut to
+0.3-0.4% by table-driven encoding and arithmetic sizing); timings within
1.3% except the host optimized tier, +1-2% on tiny, chain and loop with
equal instruction counts, where two builds running identical arm64 code
already differ by up to 0.9%: attributed to code layout, not confirmed.

**Verification:** vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (386 classified above), QEMU
root, compile and irconform on amd64, 386, riscv64, loong64 and ppc64le: all
pass; after rebasing onto the spin hints, the host suites and the QEMU 386
root and compile suites again.

## 2026-12-10 — Jump tables for dense switches in the baseline engine

nyancc's SQLite speedtest1 was 1.55x gcc's cycles; the largest single gap
(its H2, docs/PERF-GAPS.md in nyancc) was the baseline engine lowering every
Switch as a compare tree: sqlite3VdbeExec (about 170 dense cases, 14% of
cycles) was 1.5x gcc and switch_dense.c 1.72x. The user scheduled it.

**Rule:** the SSA pipeline's thresholds: at least 8 runs, starting at least
40% of the cases the selector's width reaches; one entry per reachable case,
holes and the default to the default. Hardened functions keep compare trees,
as in the SSA pipeline, so hardened code has no indirect jump; 386 keeps
trees for 64-bit selectors; on arm64 and ppc64le a switch stays a tree if no
allocatable register is free for the table's temporary. Measured why 8: below
it a table helps periodic dispatch but costs on random dispatch (6 random
cases 1.12x); at 8 it wins both ways (periodic 0.65x, random 0.86x). Earlier
jump-table work in the optimized tier measured neutral for wao and was
dropped; this one is measured on dense dispatch.

**Built from the shared machinery:** each target's machine.OpJumpTable
sequence encodes the table (the SSA pipeline's); a pkJumpTable record holds
the code before it and pkData records of up to 252 bytes hold the words;
async-safe ranges never cover the table code or data; ppc64le gets the SSA
pipeline's link-register FrameTable rows around its BCL/MTLR; ppc64le CTR
loops are refused around tables; loop alignment counts table entries as back
edges. Also fixed in the SSA pipeline: on ppc64le, the BCL inside a jump table
hid its MTCTR, so CTR looked live and any ppc64le function with a jump table
lost all its async-safe ranges; the new async test caught it.

**Results** (core 5, alternating): a dense 64-case switch 2.82 to 1.15
ns/iteration (0.41x), random over 64 0.50x, dense 8 0.65x; nyancc's
switch_dense.c 2.84 to 1.14 ns/iteration, against gcc -O2's 1.65; SQLite
speedtest1 (size 300, identical verification hash): sqlite3VdbeExec -4.15%
cycles (a 186-entry table), total -0.82%, text 1,640,450 to 1,636,898 bytes.
Compile time: retired instructions within 0.4%, allocations identical;
wall time within noise on a loaded host.

**Tests:** a switch differential (8- to 64-bit selectors, dense, with holes,
coalesced runs, 1,000 cases across several data records, full 8-bit width,
selectors below, in and above the range, holes, negative values, garbage
upper bits) at both tiers, hardened where supported, against irinterp on six
targets (ppc64le power10 and power8); a switch kernel in the async-safe test;
three switch programs in the frame-table oracle. Planted faults (off-by-one
bound, holes not to the default, a hardened function given a table, an entry
to the wrong label, arm64 clamp removed, tables missing from async-safe
exclusions) all caught.

**Listings** (against main d1e6b06): 260 rows on each 64-bit target and 190 on
386, all dense switches (26 programs: dense and sparse switches of 8, 64 and
1,000 cases at all widths, switch loops, params tables), none gaining or
losing an error; switches of 7 cases or fewer, hardened rows and every other
program unchanged. 1,000 cases shrink to 0.48-0.93x and 64 to 0.49-0.91x; 8
cases shrink on amd64, arm64 and 386 and grow 5-15% on riscv64 and ppc64le,
where the table's fixed code outweighs a 3-level tree.

**Verification:** vet on six targets (root and backend), host and backend
suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (classified above), QEMU root,
compile and irconform on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-10 — Go 1.26 for Go-managed code

Go-managed code (goregister registration, split prologues, Go calls,
BindGroup, the write barrier, async-safe scopes) was gated to Go 1.27 since
R2, because only 1.27 was installed then. The user asked for Go 1.26 too. A
design round (go126-20261210/proposal.md) compared Go 1.26.11 with 1.27.4,
using the 1.26.11 toolchain already in the module cache, on everything
nyanjit relies on: only moduledata differs, and goregister already mirrors
both layouts; pcHeader, _func, FuncFlag, PCDATA, findfunctab, the
linknames, stackguard0 and the stack constants, morestack on six targets,
ABIInternal registers, writeBarrier, gcWriteBarrier2 and wbBufFlush's frame,
and asyncPreempt's saved state are the same (1.27 also saves loong64 FCSR0,
which nyanjit never writes, and scans saved vector registers, which hold no
pointers here). So 1.26 was shut out only by the gates.

**Change** (no exported API; approved with the recommendations): the
version build constraints widen from go1.27 && !go1.28 to go1.26 &&
!go1.28 in 26 files, the five *_go127.go gate files become *_on.go, goregister
gains an unexported verifiedLayout used for splittable frames and async
preemption, the async-preemption release check accepts 1.26.x and 1.27.x, and
error texts say "need Go 1.26 or 1.27". TestVerifiedGoReleaseGates checks
that every build line naming a Go release names the same range, so a future
widening cannot miss a file. Two compile test files lacked
!nyanjit_no_goregister, so the compile tests did not build with that tag
(a TODO item since 2026-12-08); fixed here. Every 1.26.x patch release is
accepted, as every 1.27.x is: 1.26.0 to 1.26.5 lack two runtime fixes (an
arm64 frame-pointer adjustment on stack copy above an injected call, and
issue 80188, the GC scanning the pushCall slot), neither on a path nyanjit's
pointer-free frames use.

**Verification:** the usual gate under 1.27.4 (vet on six targets, host and
backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential against main: unchanged, QEMU
root, compile and irconform on five targets); and a 1.26.11 lane: root and
backend suites, with nyanjit_go_write_barrier, vet on six targets, and
listings on arm64, amd64 and 386 byte-identical to 1.27.4's. The design
round also ran the managed-code tests under QEMU with 1.26.11 on all five
other targets: test outcomes identical to 1.27.4's.

## 2026-12-10 — Fault maps: loads and stores that resume at a handler (stage 1)

nyanvm (an arm64 binary translator on nyanjit) must hand its guest kernel
precise guest state on every guest memory fault, so it guarded every guest
load and store with a software permission-table lookup: about 5 host
instructions per page, 10 around each 32-byte ldp/stp q. It asked for
LLVM-style implicit checks: an access that names a handler, and a table
from the access's PC to the handler, so its own SIGSEGV/SIGBUS handler can
resume there. A design round (fmap-20261210/proposal.md) prototyped it on
arm64; the user approved its API and recommendations. ekumakuma's JIT does
not benefit: it is Go-managed code, whose faults belong to Go's runtime, and
its checks are JavaScript semantics, not memory guards.

**API:** ir.TermAccess, a terminator whose segment ends with a plain or
native vector load or store: To when it completes, Other when it faults and
the program's handler resumes there (the fault edge leaves before the
access, so its value exists only on the normal edge, whose block no other
edge enters); ProgramBuilder.Access; op/ir.OpFaultAddress, read first in a
handler block; builder and root Builder OnFault(handler Label) called right
after the access and FaultAddress(); compile.FaultTable{AddressRegister,
Entries []FaultEntry{Start, End, Target}} from Unit.FaultTable(), code
offsets like FrameTable's; irinterp.Options.Fault. The signal handler passes
si_addr in AddressRegister (arm64 X16, amd64 R11, 386 ECX, riscv64 T3,
loong64 and ppc64le R12). Rejected: a handler field on memory instructions
(every CFG walker assumes edges leave at a block's end), per-method
variants, a registry or signal helper in nyanjit (the consumer installs a
raw rt_sigaction handler after Go starts and chains to Go's). A faulting
single-page store wrote nothing; a page-crossing, pair or vector store may
have written its accessible part, as the hardware does.

**Stage 1:** baseline engine at both tiers, Streams included, six targets;
the SSA pipeline, Emitter, ContextGoManaged, accesses lowering would split
and atomics are refused. Values live into the handler stay in place across
the access, so the usual code is the plain instruction with the handler as
the direct target. A test (fault_access_forms_test.go) disassembles every
access range with the x/arch disassemblers over every access form on six
targets: only the destination and scratch registers are written.

**Compile-time bug, which the user did not accept as GC pacing:** the first
build made sealed chain1000 compile 13-14% slower at the harness's default
200 ms rounds (854 vs 1,323 GCs per run). The cause: a new faults slice grew
baselineUnitStorage, allocated on every engine lowering, from 1,272 to
1,296 bytes; with the 8-byte header pointer-carrying objects over 512 bytes
get, it crossed from the 1,280- into the 1,408-byte class, 128 more bytes
per compile (the same failure as builder.Builder's in stage 3). A pointer
field instead of a slice still crossed it; moving fields into padding
brought it to 1,264 bytes, guarded by TestBaselineUnitSizeClass. ir.Validate
was also 5-10% slower on control-flow programs (a ControlStep stack copy
per step), now matched by moving the access rules into a pass that runs
only for programs with accesses. Every jitbench row is now within 1% at
defaults; bytes and allocations per compile equal main's; instructions
within 0.25% on large kernels and 0.1-0.8% on small ones (about a dozen
per-block compares).

**Results:** a reference handler (generated C code installed for SIGSEGV and
SIGBUS, chaining to Go's) resumes correctly natively and under QEMU on all
six targets, with si_addr the first inaccessible byte; 8 goroutines x 2,000
concurrent faults; an unrelated Go fault still reaches Go. Fault injection
in both fuzzers against irinterp: 22,400 arm64 programs (85,332 faulting
runs) and 1,520 per other target, no mismatch. Planted faults (handler
values not kept, the access taking a handler-live register, a range one
instruction short, a stub moving before saving the fault address,
StorePointer or Go-managed accepted) all caught. nyanvm, integrated against
the round's tree: memcpy 16.6 to 8.7 ms, qsort -15%; fnv +8% with 23% fewer
instructions (latency-bound, layout).

**Byte identity:** generated code unchanged on six targets (41,406 rows
each). Verification after rebasing onto the spin hints (OpFaultAddress now
follows OpHint; the ir.md section is §4.13): vet on six targets (root and
backend), host and backend suites by default, with
nyanjit_no_split_prologue and with nyanjit_go_write_barrier, alloc-check and
poison builds, the 2,000-seed Var sweep, the six-target listing
differential (unchanged), QEMU root, compile and irconform on five targets:
all pass.

## 2026-12-10 — Call effects: callee-saved registers restored, reserved ones rejected, foreign.Wrap

The fast-call round's C-gateway thunk keeps state in loong64 R23, as any C
caller may, and crashed TestCallEffectClobbersRun/ssa: a C-ABI entry the
SSA pipeline lowers did not restore R23 when a CallWithEffect callee
declared it clobbered. A probe confirmed it on main before any change.

**The bug was wider** (found with an assembly C caller, compile/testdata/
savedprobe, that seeds every C-preserved register and checks it after the
call): the SSA path saved only written registers of its allocation banks, so
general registers outside them (loong64 R23, R29, R30; amd64 R14) were never
saved, and it ignored custom effects' FP clobbers entirely. Lost to a C
caller, SSA pipeline only: loong64 R23, R29, R30, F24-F31; amd64 R14; arm64
V8-V15; riscv64 F8, F9, F18-F27; ppc64le F14-F31; 386 nothing. Fixed for the
FP registers (TestCallEffectSavedRegisters fails on five targets without it;
three planted neighbouring faults caught).

**Reserved registers rejected by default, in every context.** For the
registers a function relies on (stack, thread and global pointers, g, the
frame pointer, the workspace register, ppc64le R31: amd64 RSP, RBP, R14;
386 ESP, EBP; arm64 SP, X28, X29; riscv64 X2-X4, X8, X9, X27; loong64 R2,
R3, R22, R23, R29, R30; ppc64le R1, R13, R29-R31), a call whose effect
clobbers one is ErrInvalidFunction at every tier, Streams, the SSA pipeline
and the Emitter. The user's decision ("reject it by default, and come up
with a wrapper"). My first brief let the agent decide per context, and it
saved instead of rejecting in plain C functions, where nothing relies on
those registers; I presented that as a choice and the user had to repeat
the decision. I then kept a compiled-wrapper design that needed a compiler
exemption, which made Wrap look as if it needed new API: the user's model was
a wrapper outside the compiler, and then saving only what the effect
declares. Recorded so the rule (reject, no bypass in Lower) is not reopened.

**foreign.Wrap(fn ForeignFunc) (ForeignFunc, *execution.Code, error)**
(approved): a wrapper generated per fn from public machine instructions and
the target assemblers, saving exactly the declared registers the C
convention preserves (frame pointer, g and workspace register included),
calling fn with arguments untouched (386: the cdecl words copied to the
outgoing area), restoring, returning fn's results; 386 uses the new
saved-register frames to push only the declared ones; an fn that needs no
saves gets a two-instruction jump. Stack, thread and global pointers, and
ppc64le VRSAVE (no machine operation saves it), are refused. Rejected: a
fixed full-save trampoline (saves registers fn promises to keep), a
compile.Func field or a linkname exemption (a bypass of Lower's rule).
Tests: every wrappable register on six targets from the assembly caller,
from Go-managed and C generated code at three tiers and from Go; maximum
integer, float and stack arguments; refusals; Close; planted faults (a
missing save, a disturbed argument register).

**Also:** TestSignedCEntries handed StackNoUse entries to C stubs through
CallForeign; on 386 such an entry keeps EBX at [EBP], its workspace, and EBP
is arbitrary when C calls it: it passed by luck. The test now uses a platform
stack, and README, abi.StackNoUse and Code.EntryAddress say such an entry is
not a C function (approved text).

**Byte identity:** generated code unchanged on six targets (no corpus program
declares such effects). Verification: vet on six targets (root and backend),
host and backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), QEMU root, compile
and irconform on amd64, 386, riscv64, loong64 and ppc64le, and the foreign
suite under QEMU 386 and amd64: all pass.

## 2026-12-11 — Faster calls into and out of generated code; Code.Call1..Call4 and Lease

nyancc measured Code.Call of a trivial Go-ABI entry at 52 ns and asked for a
fixed-arity call; the user pointed at pythago (py/ccall.go), which halved its
Go-to-C cost with fixed-arity runtime.cgocall thunks, and scheduled a design
round for both directions (fc-20261210/proposal.md), then a Lease design
(lease-20261210/proposal.md). Both approved as recommended.

**Where the time went:** Go to generated code: the variadic uintptrescapes
slice allocated on every call, callWords' defers took the slow path (too
many returns for open-coded defers, ~12%), a sync.Pool of argument blocks
(~8%) existed only because the trampolines lacked //go:noescape. Managed code
to C: purego.SyscallN and its pooled 32-word block (26%) and the pool (13%),
and the gateway's slice escaping. What remains in a fixed call is the two
atomic read-modify-writes of the per-Code count Close waits on (~16 of 22 ns).

**Stage A, no API:** execution.callForeign is one runtime.cgocall of a
per-target assembly thunk on six targets (ppc64le ELFv2 frame with TOC save
and parameter save area; riscv64 and loong64 realign SP to 16; 386 passes 16
cdecl words and returns EDX:EAX); the argument frame lives on the calling
goroutine's stack and the thunk stores the results at the frame's address
shifted by the change in _cgo_topofstack, because a Go callback during the
call can move the stack (as cgo's wrappers and pythago do); fixedPlan and
enterFixed with open-coded defers; //go:noescape trampolines; Code.Call
routed through enterFixed. Runtime coupling: runtime.cgocall (a linkname the
runtime commits to keeping) and _cgo_topofstack (verified on Go 1.27.4);
purego's fakecgo still sets iscgo, so execution keeps importing purego.
Stage B: Code.Call1..Call4 (uintptrescapes, no allocation; no Call0, since
Call() allocates nothing). Stage C: Lease (Code.Lease, Lease.Call,
Call1..Call4, Release): one admission held across calls; calls after Close
return ErrClosed (one atomic load); Release is idempotent and safe
concurrently (a CAS picks the one release that ends the admission); a
runtime.AddCleanup ends a lost lease's admission; Release must follow every
call through the lease (a race the detector reports; without it a call may
run in a reclaimed mapping, the price of skipping per-call admission).

**Results** (arm64 core 5, medians of 7 alternating rounds, host shared with
QEMU): Code.Call 0/1/4 args (Go ABI) 35.7/41.2/71.3 to 24.2/32.2/40.0 ns;
foreign entries 94/102/133 to 52/60/70; a managed C call 64.5 (0 args) and
93.4 (8 args) to 35.9 and 40.0 with no allocation; CallForeign 61.7 to 33.2;
a Go-to-C-to-Go round trip 278.7 to 235.5 (purego's reflect-based callback
dispatch is most of the rest); Code.Call1..Call4 about 22 ns; Lease calls
about 6 ns; nyancc's shape (read lock, one-word call, unlock) 31.2 to 17.6
ns with a lease.

**Tests:** callbacks during managed C calls that grow the stack 100,000
frames and run GC on fresh goroutines, every argument position and both
result words from Go and from managed code, panics through fixed calls,
stack addresses across stack moves, fixed calls and leases racing Close,
per-call StackNoUse workspaces, lease release ordering, -race on execution
and the call tests, CGO_ENABLED=0 and 1; 15 planted faults caught (a thunk
without the stack relocation, swapped argument registers, missing
uintptrescapes, workspace or endCall, the closed bit unchecked, Release
without its guard or cleanup, use after Release, missing KeepAlive, a shared
workspace; a nil-check-only Release guard only under -race).

**Byte identity:** generated code unchanged on six targets (the gateway is
runtime code). Verification: vet on six targets (root and backend), host and
backend suites by default, with nyanjit_no_split_prologue and with
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), and QEMU root,
compile and irconform on amd64, 386, riscv64, loong64 and ppc64le, plus the
execution package under QEMU on all five (ppc64le power10 and power8): all
pass.

## 2026-12-11 — Builder: lazy expressions reused across OnFault continuations

nyanvm (F2) saw cheap address expressions recomputed after every guarded
access: an LDP Q pair built h = mem + (addr & mask), and the second guarded
VLoad(h+16) recomputed addr+80 and the mask. Cause: Builder.reusable reused a
lazy expression's materialization only from the entry block or the current
block; every bind starts a new block key, and OnFault (and IndexedAddress)
bind their continuation, so the continuation counted as a different block
although its only predecessor is the access block, which dominates it.

Fix: the Builder records chainStart, the block key of the first block of the
run of single-predecessor continuations that ends with the open block. An
ordinary Bind starts a new run; the two continuation binds (OnFault's, and
IndexedAddress's in-bounds block, both on private labels with one incoming
edge) keep it. A materialization from a key at or after chainStart is
reused. Handlers and branch arms still re-materialize. The field sits in
padding (TestBuilderSizeClass).

Rejected: a dominator query per reuse (the Builder has no CFG while it
builds; the run is exact for the only constructs that create such edges).

Tests: TestOnFaultContinuationReusesExpression (sealed and streaming: 4 to 2
OpMul, one in the access block, one in the handler). A planted fault (reuse
from any block) fails it and TestDeferredExpressionSharedAcrossDiamondArms,
whose program ir.Validate rejects ("defined in a block that does not
dominate"). The raw-IR listing corpus does not go through the Builder:
unchanged on six targets.

Compile time (jitbench, core 5, 9 alternating rounds x 3 modes x 7 kernels):
no cell outside 1% beyond its spread; allocations identical; instructions
retired equal within 0.2%; tiny +0.8-1.2% in two modes with equal
instruction counts (layout). Verification: vet on six targets, host and
backend suites by default and with nyanjit_no_split_prologue and
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), QEMU root, compile
and irconform on amd64, 386, riscv64, loong64 and ppc64le: all pass.

## 2026-12-11 — Dead Var homes, frame-slot and address-chain folding, vector offsets (H4, B6, F3)

nyancc (H4) found a leaf get_varint building a 48-byte frame to store zero
initial values of Vars never read from it, and address-taken locals reached
through `add x2, sp, #16; ldr x2, [x2]`. nyanvm (B6) found base+constant
folded into an access only when the add immediately preceded it, and (F3)
vector loads at Add(base, Literal(off)) materializing the add.

**Changes (baseline engine and the TierOptimized fallback that uses it):**
(1) The declaration store of a Var's initial value goes through a
placeholder slot pointed at the home a later write or read gives the Var,
or is removed with its constant when the Var never gets a home; a leaf whose
Vars live in registers builds no frame. SkipDeadVarInitializers semantics
unchanged (doc comments clarified). (2) An OpStackAddress of an area that
needs no run-time alignment folds into SP-relative (or workspace-relative)
accesses on all six targets; the address is built only for its other
readers; off under Harden and on 386. (3) displaceAddresses follows chains of
up to four OpAdd/OpAddScaled(1) with constant offsets wherever the adds are
(same block or dominating) and takes the deepest root the access can encode;
a dead pure record's operands get no use (most of the shrinkage). riscv64,
ppc64le and loong64 gained memoryFold/slotBase. (4) arm64 LDR/STR Q take the
scaled unsigned imm12 offset (multiple of 16 up to 65520); FORMS rows
approved by the user 2026-12-11; amd64 MOVDQU and the other targets do not
fold vector offsets.

**The h4 regression and its fix:** the fold made nyancc's h4 kernel (a local
passed by address to a C call, then read back) 4-8% slower at both tiers
despite 9% fewer instructions. The user required it eliminated. Cause,
measured with hand-written assembly and the PMU on the Cortex-X925: the fold
left `str x0,[sp,#16]` immediately followed by `ldr x0,[sp,#16]`, a reload
into the same register, which adds layout-phase-dependent back-end stalls
(a 16-phase NOP sweep: base flat 2.06-2.10 ns, folded 2.08-2.28; without the
reload 2.01-2.06). Rejected hypotheses: [sp,#imm] versus [reg] forwarding
(minimal loops: no penalty by form, with or without a call between), loop
alignment (the phase is inside a loop-free function), and refusing the fold
after the slot escapes to a call (h4 2.33 ns, varint lost its gain). Fix: a
64-bit displaced load is dropped when the last emitted instruction is a
64-bit store of the same register to the same base and displacement, the
records between are only address arithmetic in the same block, and the load
is not a fault-map access. Labels, barriers, fences, write-barrier
sequences, stack checks and spills all leave another element last; 32-bit
loads are left alone (extension state). Six planted faults (across a label,
the OnFault load, displacement, width, register, base) each caught.

**Results** (core 5, medians of 12 alternating rounds): varint 1.36-1.49 to
0.909 ns at both tiers; h4 baseline tier 2.122 (main) / 2.207 (before the
fix) / 2.055 (after), optimized tier 2.141 / 2.206 / 2.158 (the two tiers
emit identical code for h4; each splits between ~2.05 and ~2.16 by code
placement, as main does); jitbench run times: no kernel slower than main,
loop/tiny/chain100 faster; nyanvm TestCodeQuality 6285 to 6003 host
instructions (-4.5%); compile time within 1% (two cells 3% faster).

**Listing differential** (six targets, 41,406 rows each): 3,871 (amd64) to
10,075 (riscv64) rows changed, no OK/ERR transition; per target fewer
instructions in most rows (instruction totals -195k to -816k), a hundred or
two rows longer by 2-9 instructions from shifted register choices.

**Tests:** TestDisplacedAccessDifferential (eight address shapes at each
target's immediate limits, vectors, unaligned scaled offsets, both tiers vs
irinterp on six targets), the reload listing and differential tests, ten
planted faults for the folds (scaled range +1, unaligned offsets, a dropped
read home, a folded add with another use, slotBase off by a word, the
alignment check dropped, riscv64 range, ppc64le width) caught; a ppc64le
DS-form offset not divisible by 4 cannot miscompile (the emitter expands
it). Verification on the tree rebased onto main 1149d49: vet on six targets,
host and backend suites by default and with nyanjit_no_split_prologue and
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le: all pass.

## 2026-12-11 — execution.Batch: incremental binding with one write-to-execute transition

nyanvm (X1) binds ~4,500 small Codes per run, each costing ~6 us, ~4 us of it
the mprotect to RX (9,010 mprotects). The design round (x1-20261210) measured
the options on arm64: Arena.BindAll in batches of 16 cuts the binding of
4,500 x 290-byte Codes from 29 ms to 6.2 ms (574 mprotects) and RSS from ~20
to ~6 MB. Rejected: a dual-mapped or write-through-fd arena (appending code
into a page another core executes from gave SIGILL on correct code on this
host, ~30/30 runs, with cache maintenance on writer and executor and
membarrier SYNC_CORE; only non-architectural delays or madvise cured it;
F_SEAL_FUTURE_WRITE also blocks pwrite), re-protecting a partly filled RX page
(neighbours fault on fetch), copy-forward via mremap (10.4 us per append),
a memfd whole-page arena (1.3x), /proc/self/mem writes. The user approved
execution.Batch (NewBatch, Add, Len, Size, Flush, Discard) with the
recommended decisions: Flush takes the arena; Codes exist only after Flush;
Add ignores unused bindings; Go-managed templates register at Flush; no
memfd arena. Queued code is a private heap image, never a writable
executable page.

**Implementation:** Add links and prepares the template; Flush runs
BindAll's machinery (Arena.bindList, one write-to-execute transition); after
ErrArenaFull the queue is intact, after any other failure it is empty and
the Finalizers shares are returned. Prepared mappings (296 bytes each) are
kept in chunks: the first of 16, then 512.

**Matching BindAll's cost:** the first version was 7-15% slower at a single
4,500 batch. Two causes, found with gctrace and perf stat: many 38 KB chunk
allocations did not trigger the mutator assist that BindAll's one 1.3 MB
slice does, so a long GC cycle overlapped the window (bimodal 3.5/4.1 ms,
+1.2 MB RSS); and reset cleared all 4,500 slots (1.3 MB memclr, ~0.15 ms).
Also found: batches of 17-528 reallocated a 150 KB chunk on every flush.
Fixed by the 16/512 chunking and a reset that keeps and clears two chunks.
Rejected: one growing slice (the prototype, 15-25% slower), slice doubling
(+30% at 4,500).

**Results** (core 5, medians of 7, bind ms for 4,500 x 290 B): BindAll and
Bind unchanged versus main; Batch 27.3 (batch of 1, BindIn 26.8), 8.50 (4),
4.28 (16), 3.12 (64), 3.49 (4,500; 15-run medians 3.46 for both BindAll and
Batch); mprotects at 16/64/4,500: 574/152/12.

**Tests:** never W+X, 40 Codes on at most 3 pages, Add touches no arena page,
Codes closed in a shared page, Len/Size with padding, Add errors, bindings
per slot, ErrArenaFull intact then flushed into a larger arena, Discard and
failed flushes returning Finalizers shares, Go-managed templates, reuse
after Flush and Discard, many chunks, concurrent callers against
fill/flush/close (-race, -count=30); planted faults (a page left RWX, a
batch reset on ErrArenaFull, Size without padding, a mapping created at Add)
caught. Verification: vet on six targets, host and backend suites by
default and with nyanjit_no_split_prologue and nyanjit_go_write_barrier,
alloc-check and poison builds, the 2,000-seed Var sweep, the six-target
listing differential (unchanged), QEMU root, compile and irconform on
amd64, 386, riscv64, loong64 and ppc64le, and the batch tests under QEMU on
all five (ppc64le power10 and power8): all pass.

## 2026-12-11 — Small-function fixed compile cost (nyanvm translations)

nyanvm compiles ~150 functions per five-command busybox script (mostly single
guest blocks of ~10 instructions, raw IR through compile.NewStream at
TierBaseline; vector code through SealOwned and Lower), ~24 us each in
nyanjit and ~25% of the run. A replay corpus of 166 captured translations
(148 blocks, 10 regions, 8 vector) replays byte-identically before and after.

**Changes (no API change, generated code unchanged):** (1) the baseline
report's entry layout no longer builds a machine target per function: a
small cache keyed by (arch, flavor, words) holds sealed layouts (the
per-function ClassifyEntry plus newMachineTarget was ~12% of a tiny
function); backend/abi skips an unused register-name slice per classify.
(2) The template-time CPU check is skipped when the options carry the
target's own CPU, already validated as native in NewTarget. (3) Loop padding
is one pass with direct loop-header detection and a memmove insertion
(zero-size jumps and jump tables keep the old per-record logic); a test
compares it with the old implementation on 20,000 random record streams.
Rejected: passing compileOptions by pointer to model() (~1.5%, broke test
call sites). Already in main: loop-free functions skip loop padding, and
dominators are built lazily.

**Results** (core 5, medians of 7, alternating): corpus replay tiny (<25 IR)
-13.5% ns/op and -38% allocs, mid -6.5%, big -2.3%, all 148 blocks -5.0%
(allocs -35%), regions -5.4%, vector Lower -1.3%; jitbench compile, all 21
cells faster (tiny -11 to -13%, the rest -0.6 to -4.7%), allocs -7 to -32%,
bytes never up; nyanvm busybox script end to end 25.58 to 24.53 ms (-4.1%),
compileUnit share 27.2% to 25.9%. Fixed cost of a tiny function is ~13k
instructions on top of ~1,300 per IR instruction; regions (10 of 166
translations) are about half of nyanvm's compile time, mostly edge state
transfer (forEachEndPart), untouched here.

**Verification** on the combined tree (main 1149d49 plus F2, H4 and Batch):
vet on six targets, host and backend suites by default and with
nyanjit_no_split_prologue and nyanjit_go_write_barrier, alloc-check and
poison builds, the 2,000-seed Var sweep, QEMU root, compile and irconform on
amd64, 386, riscv64, loong64 and ppc64le: all pass; the six-target listings
are identical to H4's alone. Under NYANJIT_INTERNAL_OPTIMIZED=ssa five arm64
rows (gm/Go/Plat scenario/7/*/arity6) differ between two runs of unchanged
main: a runtime address in a movz/movk pair (see TODO).

## 2026-12-11 — B3: tail calls and natural loops in the baseline allocator

nyanvm (B3) found loop-invariant values re-stored by back-edge stubs every
iteration and reloaded on the loop's critical path; qsort ran 3.1x native,
80% of it in one region (0x401de0). Its regions are Streams at TierBaseline
with ~24 Vars and 2 OpParam values (cpu, mem); every guest back edge goes
through a budget block, and every exit block reads all Vars.

**Rules found:** (1) regions end in TermTailCall, and recording a tail call
set e.hasCall, so pinVars treated the function as calling: it reserved
callee-saved registers and pinned 6 of 24 Vars, all callee-saved, although
no value lives across a tail call; (2) findLoops measured a loop's reads,
writes and calls over its layout span (header to the last back-edge
source), which in a region includes every exit block, so every part looked
read and written in the loop; (3) blocks entered only by back edges in
layout order get fixDefault's all-homes entry state, so every edge into
them stores each dirty part and the loop reloads them (qsort's hot path:
a 10-store stub and ~13 reloads per iteration); (4) OpParam values are
cross-block values with only a home and are never pinned.

**Kept:** T: a tail call sets hasTailCall; the emission side (leaf
boundary, the StackPlatform requirement, the facts behind
FPStatusModified) reads hasCall||hasTailCall, the allocator (pinVars,
callJoin, liveAcrossCall, partFirstReads, vector reloads) reads hasCall
only, so pins may use caller-saved registers; a function with an ordinary
call keeps hasCall. N: loopReads, loopSets and loopCalls are computed over
the natural loop (header plus the blocks that reach its back edges without
passing it); cost decisions only, the edge stores' correctness unchanged.
qsort's region 1,314 to 1,142 instructions (N alone 1,214).

**Measured and dropped:** parameter homes at entry, a clean entry for
vector parts, pinning the budget Var (60.3 vs 60.8 ms), pinning cpu/mem as
Vars nyanvm-side (+1%), a default register state for back-edge-only blocks.
**Open:** rule (3), worth up to 10% of qsort (deleting the budget block in
nyanvm removes the stubs), needs a new mechanism (predicted entry states for
blocks no forward edge reaches, or emitting a loop header before its back
edges); see TODO.

**Results** (nyanvm 0f71501, core 5 quiet, 17 alternating rounds, REPEAT=5):
fib 4.70 to 4.40 ms (-6%), qsort 61.8 to 61.1 (-1.1%; instructions -8.8%),
memcpy, sieve, strlen and fnv within noise (fnv median +1.3% inside both
IQRs with cycles -0.4% and equal instructions); TestCodeQuality 5,785 to
5,677 host instructions (memcpy's region +10 and strlen's +3 from
callee-saved saves, no time effect). jitbench compile and run within noise.

**Tests:** TestTailCallPinnedVars (12-30 Vars, with and without an ordinary
call in the loop, permuted, repeated and windowed tail-call arguments up to
8 words, both tiers, against a Go oracle and irinterp); a region-shaped
workload (region-tail: 24 Vars, a budget back edge, an exit that stores all
Vars and tail-calls) so listing differentials cover T and N. Planted
faults caught: FPStatusModified facts without the tail call, CallC not
setting hasCall, sequential tail-call argument moves (amd64, riscv64),
loopSets forced empty with the dirty edge store skipped. Listing
differential: unchanged on six targets except the new region-tail rows.
Verification: vet on six targets, host and backend suites by default and
with nyanjit_no_split_prologue and nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le.

## 2026-12-11 — Peepholes: Add(x, 0), single-bit branches, zero vectors

nyanvm reported B4 (flag reuse after an arithmetic op), B8 (shift then
low-bit mask as one ubfx), B9 (a branch on one bit as tbz/tbnz), Add(x, 0)
emitting `add X, X, #0`, S2 (comparing against a zero vector loads a
literal) and S3 (clearing a vector's upper 64 bits takes movz + ins).

**Landed (baseline engine, both tiers for scalar code):** Add, Sub, Or and
Xor with constant 0 emit nothing when the destination is the source register
(arm64, riscv64, loong64, ppc64le; an identity alias instead was rejected:
one value naming two Var parts added write-backs, nyanvm's sieve 158 to 165
instructions; Sub(0, x) is not elided). arm64: a leaf testing And(x, 1<<k)
against zero for == or != in the same block becomes tbz/tbnz (the And dies
when nothing else reads it; beyond +-32 KiB the long-branch form), inside
signTests. An all-zero ConstVector lowers as OpVZero (movi, no pool entry)
on every baseline-engine vector target. arm64 `movz X1,#0; ins V0.D[1],X1`
becomes `ins V0.D[1], XZR` (FORMS' general rule that register 31 is XZR in
that field; no new row).

**Not landed:** B4 is not exact: after `subs x, #1`, V differs from
`cmp v, #0` at x = MIN, so b.le would be taken wrongly; only eq/ne/mi/pl are
exact, and the baseline engine already uses them across intervening stores
(the SSA pipeline already emits subs; str; b.mi; b.eq). B8 (UBFX through
OpNarrow with Disp) and S2's CMEQ/CMGT/.. #0 need new arm64 FORMS rows
(proposed, awaiting the user); B9 in the SSA pipeline (its And is emitted
earlier as a flag writer and the stream cannot remove it afterwards) and on
targets without a single-bit branch form (OpBranchBit unsupported in their
FORMS) are open. See TODO.

**Results:** listing differential (six targets): only fewer or equal
instructions, none more, no OK/ERR change (arm64 2,071 rows changed, amd64
1,023, loong64 1,231, ppc64le 1,221, riscv64 61, 386 0); nyanvm
TestCodeQuality 5,785 to 5,769 with no function larger; /bench qsort
35.2 to 34.7, strlen 9.1 to 8.8, fib 3.8 to 3.7 ms, the rest unchanged;
jitbench collatz run time -3% (64-bit) and -8 to -10% (32-bit), other cells
within noise, compile time within noise.

**Tests:** an execution differential against irinterp at both tiers on six
targets (QEMU) and under NYANJIT_INTERNAL_OPTIMIZED=ssa: every bit 0..63 and
0..31 with both polarities, the And kept or dead, far targets beyond tbz
range, multi-bit masks; Add/Sub/Or/Xor with 0 at every width and use;
inserts of 0 and 1 into every lane; compares against a zero vector with all
conditions. Planted faults caught: tbz on the wrong bit, without the long
form, inverted polarity, Sub(0, x) elided, a two-bit mask taken as one, a
constant 1 folded into the XZR insert. Verification on the tree rebased
onto main 8db0cb9: vet on six targets, host and backend suites by default
and with nyanjit_no_split_prologue and nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le.

## 2026-12-11 — Loop alignment by default; cold rejoins unpadded

nyancc measured a layout-only effect (signed_compare.c x1.91 to x2.12 with
the same instruction count after its hot loop moved 12 bytes) and that
TargetSpec.LoopAlignment=16 recovers it. The user decided (2026-12-11) that
loop alignment becomes the default on both tiers with an opt-out, and
approved the doc text: 0, the default, aligns loop headers to 16 bytes; 1
adds no padding; valid values 0, 1, 16, 32, 64. 0 and 16 are one Target
(Spec reports 16 for a default spec, as CPU profiles are normalized), so a
cached Target's Spec does not depend on which caller built it first.

**Cold rejoins:** with padding on by default, any out-of-line stub ending
in a jump to a block laid out earlier counted as a loop header, so hot paths
were padded: the write-barrier slow path's rejoin (every barriered pointer
store on amd64 and arm64, both pipelines; TestStorePointerFastPath caught
it under nyanjit_go_write_barrier), OnFault edge stubs (baseline engine, six
targets) and branch/switch edge stubs to a later block (seen on 386). The
baseline engine marks such jumps (bColdRejoin on pkJump: the barrier's
rejoin and edge-stub jumps to a block of higher index; a stub jump to a block
at or before its source stays a back edge and still pads); the SSA control
emitter passes the barrier join labels to reserveLoopPadding as a cold set.
Audited and unaffected: split-prologue slow paths (appended after layout),
async-safe scopes, division and narrow stubs, long-branch relaxation.

**Measurements** (16 vs no padding; core 5, alternating): nyancc
signed_compare -12.2% cycles, SQLite speedtest1 -0.35% cycles (+0.9% text),
switch_dense -0.4%, varint_parse 0.0%; jitbench run: 64-bit loop -1.3 to
-4.8%, 32-bit collatz -5 to -7%, fp 0%, pressure (64-bit) +1.0 to +1.3%
with equal instructions (its header moves from 12 to 0 mod 16); nested
loops are neutral at 16 (32 and 64 are up to +35% on the one-instruction
loop kernel: placement); nyanvm /bench with its own setting removed:
memcpy +2% (equal instructions), the rest within noise (nyanvm ships 64,
unchanged); compile time: jitbench loop kernels +2 to +5.4%, the nyanvm
small-function corpus +1.7% (blocks +4.5%); code size +0.9% (SQLite) to
+3% (nyanvm). The user accepted these costs and asked for them to be worked
on (round laperf-20261211, see TODO). Listing differential (six targets,
default and ssa): no OK/ERR change; the rest identical or padding-only
except address shifts (jump-table words, literal placement) and branch
relaxation in wl/nested-loops/800 on ppc64le and riscv64.

**Tests:** TestLoopAlignmentColdRejoinConstructs (each construct, six
targets, three pipelines, header offsets 0-5: a loop-free function has no
padding and equals LoopAlignment 1; a real loop pads exactly once),
TestLoopAlignmentEdgeStubs, a tagged write-barrier test,
TestLoopAlignmentDefaultIdentity; tests about other things that padding
would obscure set LoopAlignment 1 (arm64 float literal pools, the ppc64le
async-safe cost count). Planted faults caught: forward stubs not marked,
every stub marked (a loop through a stub then never pads), the barrier
marker removed in either pipeline. nyancc maps -fno-align-loops to 0, which
now means 16: it must map it to 1.

## 2026-12-11 — Late blocks: allocation order in the baseline engine

B3 left blocks entered only by back edges in layout order (nyanvm's loop
blocks whose budget block is laid out after them) with fixDefault's
all-homes entry state. The design round (backedge-20261211) found that after
T and N the cost was small (one store per budget edge); predicting entry
states made code worse and was dropped. The user approved landing candidate
(b) with its guard, and a configurable search depth defaulting to 0, as a
new field (doc text approved):

    LateBlockSearchDepth int  // in compile.Func

**Mechanism:** when the next block in layout order has not been reached by
an edge, the engine first allocates one of its predecessors an edge has
reached (searching further back through unreached predecessors up to the
depth), so that predecessor's edge fixes the block's entry state from the
registers it really ends with; only otherwise does fixDefault run. The
generated code and declaration stores are spliced back into layout order
(a record-count mismatch returns ErrBackendLimit). Guard: a block first
entered from a later block caches only the parts it reads first (without
it qsort lost 3%: one more live register spilled in the hot block).
Output is byte-identical when no block is late. Landing fixes to the
prototype: the guard read partReadFirst, which in a function without calls
held the parts a block sets (now filled when the function has a call or a
late block); readyBlock was exponential on a lattice of unreached blocks
(a per-search memo; a 60-layer lattice test timed out at 60 s without it).
The depth travels as a uint8 clamped at 255 (an int pushed
baselineUnitStorage past its 1,280-byte size class).

**Results:** nyanvm 5ca96bc (budget counted at loop headers since its own
change): /bench unchanged (qsort 59.8 ms both), TestCodeQuality 5,620 to
5,605; the captured region corpus 23,107 to 22,944 instructions at depths 0,
1 and 4 (255 saves 9 more); jitbench within 3% in every cell, compile total
0.982. Tests: region-late workload (six guest blocks entered through chains
of budget blocks laid out after them), depths 0-5 on six targets, the
guard, declaration-store order, Stream equals Lower, the lattice, execution
vs irinterp at both tiers; planted faults caught (no guard, a splice off by
one, a late block allocated before its dominator, depth ignored,
declaration stores in allocation order, the memo removed).

## 2026-12-11 — 32-bit compares and truncations (H3, B2, B7)

nyancc (H3): 32-bit signed compares sign-extended both operands, constants
included. nyanvm (B2): CastUnsigned(x, 32) on both operands of a 32-bit
Compare gave `and; ubfm; movz; ubfm; cmp X` for `cmp w9, #1`; (B7) a
narrowing cast feeding a 32-bit Mul/Add emitted ubfm although the W form
reads only the low bits.

**Rules found (baseline engine, which also lowers TierOptimized programs):**
wordCompares missed a SignExtend(64<-32) of an operand forwardCasts had
narrowed to a zero-extended value, a SignExtend of a constant (movz; sxtw),
and one merged with an inner SignExtend(32<-8) (ldrsb X; sxtw; cmp X); a
narrowing CastUnsigned(x64, 32) was never forwarded (forwardCasts handled
widening casts only); casts of constants were not folded.

**Fix:** constants are folded through narrowing casts and sign extensions
at record time (foldConstExtension; the Go-target proof still treats a
folded record as dynamic); a sign extension of a narrower zero-extended
value becomes a widening cast; markLowCasts/lowReader forward a narrowing
cast only when every reader reads the low word and the cast dies (32-bit
add, sub, mul, shl, narrowing casts, sign extensions up to 32 bits, stores
of at most 32 bits; and/or/xor without an immediate on arm64 and amd64;
32-bit Compare where the target compares by word, signed conditions on
riscv64 and loong64); entry extension of 32-bit parameters is skipped on
arm64 and amd64 when all they feed reads the low bits. Excluded: dropping a
narrowing before a 64-bit consumer, logic ops with an immediate (arm64 `eor
X, #0xffffffff`, caught by the fuzz). The SSA pipeline folds constants and
covers narrowing casts in its lowCall mechanism; its branch-predicate
leaves are not rewritten (see TODO).

**Results:** arm64 `hi` (`int c=p[0]; c>=0x80`) `ldrb; sxtw; movz; sxtw;
cmp X` to `ldrb; cmp X0,#128`; `cmp W0,#1`, `mul W; add W` without ubfm;
amd64 `cmp EDI, 1`, ppc64le cmpw without rldicl. Listing differential: on
the tree rebased onto main 1664a70, 1,924 (ppc64le) to 3,918 (arm64) rows
changed, 386 none, no OK/ERR change; the round's classification showed only
fewer instructions except 6 amd64 rows in one generated program (an
allocator reshuffle). nyanvm 0f71501: fnv 18.2 to 14.7 ms (-19%), fib
-2.6%, qsort -1.1%, the rest flat; TestCodeQuality 5,785 to 5,752. jitbench
compile -1.1% total; three run cells that looked slower have byte-identical
code and equal minima (placement).

**Tests:** TestNarrowFuzz (random programs with Vars across blocks, narrow
parameters, selects and 8/16/32-bit stores against irinterp with garbage
upper bits, both tiers: 100,000 seeds on arm64, 6,000 per target under QEMU,
15,000 in SSA mode), TestBaselineLowWordRun and TestBaselineLowWordListing
(fails 27 times on the previous main). Planted faults caught: a 64-bit
widening cast forwarded, a signed word leaf on zero-extended values, a sign
extension folded with a zero extension.

## 2026-12-11 — Loop alignment: compile cost and the placement effects

The 16-byte default (same day) cost compile time and two run cells; the user
asked for them to be worked on (round laperf-20261211).

**Compile time (no change to output: listings byte-identical on six targets
in both modes; the replay corpus hashes equal at alignments 0, 1 and 64):**
baselineReserveLoopPaddingScratch allocated a []bool per function with a
back edge (now the existing int32 scratch, and the scan records insertion
points in the same pass); the header scan is skipped when analyzeUses saw
no back edge, no jump table and no split prologue (the split prologue's slow
path jumps back to the entry label, whose pad trims to 0 bytes but affects
branch relaxation until trimmed; a nyanjit_alloc_check build runs the scan
anyway and fails if it finds a header after a skip); loopNops is a switch on
arm64 and amd64. Result (core 5): the nyanvm small-function corpus is within
noise of LoopAlignment 1 (it was +0.8 to +2.9%); jitbench loop kernels are
+1 to 2% over no padding at the baseline tier and +0.4 to 1% at the
optimized one, and never slower than before the change. What remains is
inherent: finding the headers (~0.8% of cycles), emitting (0.3%) and
trimming (0.3%) the pads.

**Run time:** both slower cells are header placement, not padding cost.
jitbench pressure (64-bit) is strictly periodic in 8 bytes of header phase
on the Cortex-X925: 4 mod 8 runs 1.286 ms, 0 mod 8 1.303 ms (+1.3%), with
equal instructions (stall_frontend +1.5%, l1i refills +2%); the unpadded
header sat at 12 mod 16, and every multiple of 16 is 0 mod 8. collatz also
prefers 4 mod 8; the one-instruction loop kernel is bad at 0, 32 and 52. A
"16 plus 4" policy would favour this core but changes the approved
semantics, is unvalidated elsewhere and hurts the loop kernel at one phase;
not done (recommendation: keep the rule). nyanvm memcpy's +1 to 2% is
placement luck (a phase sweep at 64 is non-periodic, 0 to +10%).
Verification: vet on six targets, host and backend suites by default and
with nyanjit_no_split_prologue and nyanjit_go_write_barrier, alloc-check
and poison builds, the 2,000-seed Var sweep, QEMU root, compile and
irconform on amd64, 386, riscv64, loong64 and ppc64le.

## 2026-12-11 — Compare against MinInt64; encoder errors are not limits

nyanvm (from glibc malloc: `mov x1, #1<<63; cmp x0, x1; b.hi`) found a
64-bit Compare against Const(0x8000000000000000) failing at the baseline
tier with "function exceeds backend limits: machine: invalid instruction
operand". Cause: arm64BaselineArch.foldable (OpCompare) negated a negative
immediate to test whether CMN could take it; -MinInt64 is MinInt64, so the
test passed and the engine emitted CompareImmediate(reg, MinInt64), which
the encoder rejects. Only the value form (compareImmediate, pkSetCond)
trusted foldable; the branch paths have their own range checks (nyanvm's
"branch" failure was a CompareValue feeding a branch). Fix: an immediate
whose negation is still negative stays in a register. Audited and correct:
arm64 addSubImmediate and shifted compares, amd64 LEA displacements, 386
immediates, the asymmetric Sub ranges of loong64, riscv64 and ppc64le, and
the SSA pipeline's immediate checks.

Classification: baselineEncodeError wrapped every encoder error in
ErrBackendLimit, so a compiler-produced invalid operand read as a limit. An
error matching machine.ErrInvalidInstruction now returns "baseline
encoding: internal error: ...", matching none of ErrBackendLimit,
ErrInvalidFunction or ErrUnsupported and keeping its cause (the SSA path
already returned it raw). Real range limits return LimitError before
encoding, unchanged; the size pass and checkpoint-sequence errors still
wrap ErrBackendLimit because they can fire for genuine limits.

Tests: TestImmediateEdgeDifferential (six targets, 19,760 cases per target
and tier: widths 64 and 32, 38 edge immediates, ten conditions, branch,
value, constant on either side, and/or predicates, CompareValue,
value-then-branch, select, shared predicates, Add/Sub/And/Or/Xor; 60
failures on the previous main, all arm64 baseline value-form 64-bit
MinInt64; 0 after) and TestBaselineEncodeErrorClassification (fails with
the classification reverted). Verification: vet on six targets, host and
backend suites by default and with nyanjit_no_split_prologue and
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), QEMU root, compile
and irconform on amd64, 386, riscv64, loong64 and ppc64le.

## 2026-12-11 — Own foreign callbacks (purego removal, stage A)

The purego plan (nopg-20261210/proposal.md, approved as recommended
2026-12-10) replaces purego in two stages; this is stage A, callbacks. The
prototype of that round was lost (deleted with its round directory during a
scratch cleanup) and the stage was reimplemented from the proposal.

**Design:** RegisterForeignCallback checks fn by reflection once and computes
where each parameter arrives under the target's C convention (AAPCS64, SysV
AMD64, LP64D with float overflow into integer registers, cdecl with 64-bit
values in two slots, ELFv2 with the parameter save area and float32 in
double format). Each callback gets a 32-byte stub, pageSize/32 per
read-execute page, that loads its index into a scratch register and jumps to
a per-target callbackEntry: it saves the C callee-saved registers (ppc64le
R14-R31, F14-F31, V20-V31, CR; TOC at 24(R1)), spills the argument
registers into a frame on the C stack, records the stack-argument address
and calls runtime.cgocallback(callbackDispatch, frame, 0); results are
loaded by kind (386 FMOVF/FMOVD to ST0, riscv64 NaN-boxed float32,
riscv64/loong64 sign-extended 32-bit results). callbackDispatch calls
func(uintptr x0..x4) uintptr shapes directly and decodes others by reflect.
Cap 65,536 callbacks (D4); kinds bool, integers, uintptr, pointers,
unsafe.Pointer, float32, float64, at most one result, not variadic (D6:
purego's struct arguments and CDecl marker are now ErrInvalidCallback);
needm/dropm per callback, so C-created threads work with and without cgo
(D8). The riscv64 and ppc64le frames are opened without an SP-tracked
instruction so the nosplit checker does not charge them to a goroutine
stack. execution keeps `import _ "github.com/ebitengine/purego"` for its
fakecgo hooks until stage B. Tests no longer use purego: a dl helper finds
dlopen/dlsym through debug/elf and calls them with CallForeign.

**Results** (arm64 core 5, 7 alternating rounds, CGO_ENABLED=0): Go to C to
Go round trip 235.4 ns with 2 allocations to 75.3 ns with none (3.1x);
registration ~53 to ~189 ns (4 allocations; not a hot path).

**Tests:** every parameter and result kind at every position, 1,500 random
shapes with 0-16 parameters, register and stack overflow on six ABIs
(assembled C-ABI callers, sources in backend/execution/testdata/stackcaller),
ErrInvalidCallback cases, the cap, concurrent registration (-race), panics
unwinding through C, stack growth and GC during callbacks, re-entrancy, C-
created threads, callee-saved preservation. 21 planted faults caught
(callee-saved registers not restored on every target incl. ppc64le V20 and
CR, float32 result formats on riscv64, 386 and ppc64le, stack-argument
offsets off by a slot on six targets); two equivalent mutants (a missing
load_g: cgocallback reloads g when iscgo is set; ppc64le F28-F31: Go
preserves them). Not run: the e2e ppc64.star and ppc64cgo C-fixture suites
(Docker image builds and a ppc64le cross gcc are not available on the host;
see TODO). Verification: callbacks on arm64 natively (CGO 0 and 1, -race)
and under QEMU on amd64, 386, riscv64, loong64 and ppc64le power8, power9,
power10, PIE builds on power8 and power10; vet on six targets, host and
backend suites by default and with nyanjit_no_split_prologue and
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), QEMU root, compile
and irconform on five targets.

## 2026-12-11 — Bit-field extract, vector compare with zero, mov v.8b, movsx r32

The user approved four encoding forms with their uses (2026-12-11) and the
assembler methods they need: NarrowInstruction on the arm64 ByteAssembler
and TextAssembler and on the loong64 ByteAssembler (its TextAssembler
embeds it), SignExtendInstruction on both amd64 assemblers; machine.Visit
reaches NarrowInstruction through an unexported interface, as
SignExtendInstruction and ScaledInstruction. ppc64 needs no method: its
emitter expands OpNarrow itself. A Disp an assembler cannot encode returns
ErrUnsupportedOperation; amd64, 386 and riscv64 FORMS document a nonzero
OpNarrow Disp as rejected so it is never silently ignored.

**Forms and uses:** (1) OpNarrow with Disp is a bit-field extract: arm64
UBFX, loong64 bstrpick.d (not .w, which would sign-extend bit 31), ppc64
rldicl; the baseline engine (both tiers) folds And(ShiftRight(x, s),
low-bit-run mask) into one extract when the shift is read only by the And
(guarded so the common shift pays one opcode compare); nyanvm's
`(x >> 12) & 0x7ffffff` becomes `ubfx X0,X0,#12,#27`, 28 TLB-index sites
in its quality corpus `lsr; and` to one ubfx. (2) arm64 CMEQ/CMGT/CMGE/
CMLT/CMLE #0 for a vector compare against a zero vector (the condition
swapped when the zero is on the left; unsigned BelowEqual/Above map to
Equal/NotEqual; Below/AboveEqual keep the register form, exact and no
longer); the zero vector's movi then disappears. (3) arm64 `mov A.8B,
B.8B` clears the upper half when A differs from B (4 bytes instead of 8).
(4) amd64 `movsx r32` from 8/16-bit registers: a 32-bit SignExtend is one
instruction, and a SignExtend(64<-32) merged with an inner 8/16-bit one
feeds a 32-bit compare (`movsx ECX,DIL; cmp ECX,ESI`); the load shape
would need a movsx r32 load form, not approved. Vector items 2 and 3 apply
where the baseline engine lowers vectors natively (TierBaseline); at
TierOptimized vector programs still take the SSA pipeline.

**Results:** listing differential (six targets): arm64 110 rows changed
(3,860 instruction lines fewer), loong64 110 (3,860), ppc64le 150 (7,640),
amd64 49 (128), riscv64 and 386 none; no row longer, no OK/ERR change.
nyanvm TestCodeQuality 5,459 to 5,422, /bench qsort 32.7 to 31.7 ms (-3%),
strlen 8.9 to 8.7, the rest unchanged. Compile time: an extract check on
every shift cost +0.5% instructions on loop kernels; guarded to run only
when the shift's next use is an And, after which instructions retired are
within +-0.3% of main in every cell. Tests: extract execution over every
shift and width, both operand orders, fields past the register, non-run
masks and other-use shapes; merged sign extensions with boundary values and
all conditions; upper-half clears; hand-computed encodings of UBFX,
bstrpick, rldicl and movsx r32; 19 planted faults caught.

**Counter pinning (negative, no change):** nyanvm's request to keep its
loop budget Var in a register: it already is in every hot region (`subs
X8,X8,#1; b.eq` per loop header); the remaining gap to running without a
budget (qsort -2.5%, fib -7%) is that check. The budget spills only in four
lukewarm qsort regions (~3% of samples): pinVars weights static accesses by
8^depth, so three fault Vars written in ~86 cold stubs outweigh it, and
recursion-entry regions put it at depth 0 below the pin threshold (w >= 8).
A weight change moved nothing measurable (qsort 59.8 vs 59.8 ms) and would
alter pin sets in every function with a loop; not kept.

## 2026-12-11 — One call contract: Callee; reflection-free CallResults

nyancc's user asked NyanJIT to own one contract for calling compiled code
repeatedly from Go, with no parallel API. A design round (callapi-20261211)
inventoried every call API (Code.Call, CallPair, CallResults, Call1..Call4,
Lease, LeafFunc, Func, CallWithArity, CallPairWithArity, CallForeign) and
measured them; a first proposal with a Holder over a set of Codes was
dropped for a per-Code type (Close never blocks, so a set-wide admission
only saves a Release loop); a pooled constructor was rejected (a released
handle reused by the pool would come back to life for a stale holder).

**The user's decisions:** type Callee with Code.Callee() (*Callee, error);
Callee.Call(args ...uintptr) (uintptr, error) as its single word-result
call, the fixed-arity path chosen once at creation and cached, variadic but
not uintptrescapes and allocation-free (a pointer word is not a root and
does not make its object escape: keep pointees reachable until the call
returns); Callee.CallResults(results []uintptr, args ...uintptr) error for
every result width (two-word C results, 64-bit results on 386, Go entries
with several results); Arity(); Release() with the landed Lease's lifetime
contract (one admission until Release or collection; Close never blocks;
ErrClosed after Close or Release; Release idempotent and concurrency-safe,
never waiting, and required to follow every call through the Callee).
Callee() accepts every entry. Code.Call1..Call4 are kept; Code.Lease and
Lease are deleted (replaced), and so are CallWithArity and
CallPairWithArity (their only caller was a refusal test); execution.Call
stays as the raw-address path. A program's Close calls Code.Close on each
Code and drops its Callees; a Release loop that lock-free callers can race
is unsafe.

**Reflection-free multi-result path:** Code.CallResults called a Go entry
with several results through reflection. A per-target trampoline (eleven:
amd64, riscv64 and loong64 unmanaged and split-prologue, three on arm64,
one each on ppc64le and 386) stores every Go result register (386: its ABI0
result area) into a pooled block, and a plan computed once per Code reads
each word (narrow results extended, binary32 narrowed; ppc64le keeps
double format). Code.CallResults and Callee.CallResults share it; workspace
entries now work (a Scratch per call), lifting the old restriction.

**Results** (arm64 core 5, medians of 7 alternating): Callee.Call 1 arg
5.56 ns (Lease.Call1 5.94), 4 args 6.67 (Lease.Call4 6.00: the caller's
variadic array adds one store-to-load hop over register parameters; bulk
reads and copies did not close it; the user accepted it); Code.CallResults
for a 3-result Go entry 490.7 ns with 12 allocations to 59.1 with one (its
uintptrescapes slice), Callee.CallResults 23.8 ns with none; 8 goroutines
on one entry: Callee.Call 2.2-2.6 ns aggregate against Code.Call1 81. A
4-argument Code.Call reading 39.6 against 51.3 ns between builds was binary
layout: instructions, allocations and GC counts equal, cycles 38% apart,
flipping with unrelated rebuilds.

**Tests:** the Lease tests ported (equality with Code.Call over four entry
kinds and arities 0-4, ErrArity, Close races, Release once, panics, GC
keep-alive, workspaces, a race-detector demonstration); Callee lifetime
(Close never blocks, Finalizers wait for Release and run once, 8
concurrent Releases, dropping Callees while calls are in flight with forced
GC, allocation counts); CallResults over mixed int/float/narrow/pointer
shapes with 2 to 16 results on managed and unmanaged entries in three
pipelines against a Go oracle, workspaces, panics through the trampoline,
two-word C results, 386 64-bit results. Planted faults caught: Call
without KeepAlive, a cached plan of the wrong arity, Release without its
CAS, and one missing integer and one floating-point result store in the
trampoline of every target. Verification: vet on six targets (both
modules), host, backend, e2e and examples suites by default and with
nyanjit_no_split_prologue and nyanjit_go_write_barrier, alloc-check and
poison builds, -race on execution and the call tests, the 2,000-seed Var
sweep, the six-target listing differential (unchanged), QEMU root, compile,
irconform and backend/execution on amd64, 386, riscv64, loong64 and
ppc64le (power8 and power10).

## 2026-12-12 — Signed 32-bit values: value compares, entry and return extensions

nyancc's round 3 (quiet host) found H3 half closed: `hi` compared against a
constant without extension, but its `sgn` shape still sign-extended both
compare operands, extended the parameter on entry (`ubfx`) and the result on
return (`sxtw`). Reproduced with nyancc's actual IR: nyancc compiles at the
baseline engine (its functions have Vars), Sets every parameter into a Var
at entry, and `sgn` is a value-form OpCompare (cset) of SignExtend32 of a
narrowed SignExtend8 load and SignExtend32 of a Get; H3 had rewritten only
branch-leaf compares and constants.

**Rules:** (1) a 64-bit OpCompare of two SignExtend(64<-32) values, or of
one against an int32 constant, becomes a 32-bit compare of the words at
record time (wordValueCompare; riscv64 and loong64 keep signed compares);
(2) a 32-bit parameter needs no entry extension when everything that reads
it, through a Var Set included, reads only the low word: a Var qualifies
when every Get feeds only low-word readers (wide readers, calls, edge
arguments, results, branch leaves, exports and Set-of-Get disqualify it),
on arm64 and amd64, gated to functions whose block 0 Sets a 32-bit
parameter early (without the gate 32-bit chain kernels cost up to +5%
compile); (3) a 32-bit WordSigned C entry result is no longer sign-extended
on arm64 and amd64, where AAPCS64 and the SysV psABI leave the upper half
unspecified. Rule 3 changes the documented contract (docs/ir.md §1.1,
README): the table previously extended it on every target to keep the
result rule uniform; the user accepted the change (2026-12-12). 8- and
16-bit results are still extended; riscv64, loong64 and ppc64le unchanged;
ZeroExtendedNarrow unaffected. Every caller inside nyanjit extends a C
call's narrow result itself (both tiers) and Code.Call extends by kind.

**Results:** arm64 `sgn` from `ubfx; ldrsb; sxtw; sxtw; cmp x,x; cset;
sxtw; ret` to `ldrsb x0,[x0]; cmp w0,w1; cset w0,lt; ret`; `hi` loses its
return sxtw; a sgn/hi micro-loop built by nyancc -7.4% time (instructions
-9.3%, cycles -9.6%; gcc -O2 is still 2x faster). signed_compare.c is
unchanged: its compares were already 32-bit branch leaves, its gap is the
GOT slot per access (H1), the index sign extension and branch mispredicts
where gcc uses csel. Listing differential: 60 rows shorter each on arm64,
amd64 and ppc64le (the conformance value-compare and value-overflow 32-bit
programs), none elsewhere, no OK/ERR change. jitbench compile +0.2% over all
cells with instruction counts equal to main after the gate.

**Tests:** TestSignedResultCaller (a JIT caller uses an int32 result with
garbage above bit 31 as an address addend, a 64-bit compare, store and
argument, at both tiers), TestSignedParameterUpperBits (Var-routed
parameters reaching wide and narrow readers, directly and through a JIT
caller forwarding garbage upper bits), TestSignedResultRegister (riscv64,
loong64 and ppc64le must see the sign-extended register),
TestBaselineSignedValueCompareListing, and TestNarrowFuzz with
Var-routed parameters and value compares (100,000 seeds). Planted faults
caught: caller-side extension removed, every Var taken as low-only, a cast
counted as a low reader, the result extension dropped on riscv64, loong64
and ppc64le. Left open (TODO): the SSA pipeline's value compares and
parameter extension; amd64 `sgn` keeps `movsx RAX,byte; mov EAX,EAX` (the
movsx r32 load form is not approved); the array-index sign extension could
fold into the addressing mode. Verification: vet on six targets, host and
backend suites by default and with nyanjit_no_split_prologue and
nyanjit_go_write_barrier, alloc-check and poison builds, the 2,000-seed Var
sweep, QEMU root, compile and irconform on amd64, 386, riscv64, loong64 and
ppc64le.

## 2026-12-12 — Compile speed planning on the shared engine

Exploratory profiles at ed83a42 (arm64, Go 1.27.4, core 5, one P, concurrent
QEMU and race jobs) shifted the priority from caching end-part walks to
cross-block analysis. The ten nyanvm regions visited 16,058 end-part
candidates, but forEachEndPart accounted for about 2% of sampled CPU time
and analyzeUses about 15%. The 148 non-vector block translations had no
end-part candidates. The optimized Stream's separate source recording was
the larger opportunity on jitbench. The [proposal](shared-engine-compile-speed-plan.md)
records the profiles, alternatives and test gates.

The two consumers of crossUses need only distinct (block, cross ID) pairs.
The regions had 6,617 entries and 1,460 distinct pairs. An uncommitted Go
overlay suppressed repeats for the first 128 IDs after the dominance check
with two masks reset per use block. All 166 translations produced the same
concatenated 68,160-byte SHA-256 as the unchanged build
(5d92160aedb6383991dba71854378b8da63e0fff3ef437cc9dbc89713f3a7c7c).
Nine tests passed under the overlay, covering lazy dominators, displaced
addresses, cross-block uses, fault edges and Stream checks against sealing.
No timing comparison or production change. Scratch overlays and profiles
are in `.agents-workspace/tmp/speed-plan.1YMugbQQ`.

## 2026-12-12 — Shared-engine compilation measurements

Kept one-word liveness (1d52bbe), immutable Unit option sharing (8adc4c5)
and compact optimized Stream recording (c31ccc4). The one-word solve saved
0.73–1.05% on regions. Sharing options saved 128 B per tiny baseline compile.
Compact recording alone cut optimized kernel time by 10.47%. Rejected the
two-mask deduplication despite a 22.45% gain with four uses per ID because
single-use analysis slowed 7.82%. Lazy Builder buffers saved 64 B but showed
no repeatable tiny-function time gain.

Compared the three changes together against ed83a42 on linux/arm64 with Go
1.27.4, core 5, GOMAXPROCS=1 and four ABBA rounds. Optimized jitbench time
fell 11.50% geometrically across 14 cells. Baseline tiny fell 2.84% at 64
bits and 4.13% at 32 bits. Optimized scalar replay took 26.26% less time
and 13.28 to 4.06 MB per pass. The full replay stayed at 2.842 ms. All
three original time goals were missed. Late SSA fallback cost 1.88% more
time, 3.53% including first RegisterScopes. Forced SSA pressure and checked
64-bit chain1000 slowed 1.03% and 1.11%. Isolated baseline 64-bit chain1000
Template cost 5.12% more on repeat, with no established cause.

Six-target output comparisons matched in default and forced SSA modes
(71,184 rows each after fixing the relocated math table address). The full
replay produced identical 68,160 bytes. Builder scaling passed and Prepare
exceeded the growth limit in the same three cases on both builds.

## 2026-12-12 — Direct Stream decoding and allocator scans

Against 19d3e1a on linux/arm64, expandRows accounted for 4.95% of sampled
CPU time on a 607-instruction late refusal. Decoding compact fields into
fresh zeroed storage saved 1.56% on compilation and 2.80% through the
first RegisterScopes call (eight paired wins each, four ABBA rounds on
core 5, 120 ms per cell). Repeated SSA queries used the sealed program
(+0.18%). Repeated scalar queries at 1125 instructions saved 23.82%.

The allocator trial moved candidate selection ahead of owner lookup and
tracked a conservative source bound through move cycles. At size 1600,
deep-scope-loops owner comparisons fell from 2,561,600 to zero and
outer-values-threaded dependency checks from 2,496,401 to one. These
instrumented counts establish work avoided. The timing gate needs a quiet
host. Nested loop visits remained quadratic across sizes 200 to 1600 in
the layout, natural-loop and part-liveness walks.

## 2026-12-12 — Nested loop compilation and scaling retest

At 1510633 deep-scope-loops passed at 2.148x and 2.131x per doubling,
and outer-values-threaded at 1.970x and 1.974x. Both had failed at
19d3e1a. The nested-loops trial reused natural-loop summaries when no
earlier edge bypassed the header and switched long sparse liveness walks
to whole words. This alone still measured 2.306x. Profiling at depth
1600 exposed insertion and copying of reverse-ordered alignment sites.
Using the existing label scan for out-of-order targets brought the fitted
ratio below the unchanged 2.3x limit.

On linux/arm64 core 5 with GOMAXPROCS=1, candidate/base/base/candidate
runs gave 2.213x, 3.670x, 3.669x and 2.197x. At depth 1600, 1510633
took 49.688 and 49.479 ms and the candidate took 3.663 and 3.668 ms.
This does not establish linear growth beyond these sizes. The default
and forced SSA comparisons matched 71,184 rows each across six targets.
Independent checks covered 12,000 generated graphs and 10,000 alignment
sequences. The root and compile suites and focused allocation-check and
scratch-poison tests passed.

## 2026-12-12 — Cross-host frame fixtures and engine retention

The arm64 probe fault failed during lowering on a 386 host because
StackData bound a byte array to the host pointer width. With native IR
addresses both tiers caught the planted SP fault under QEMU. The amd64
Builder refused eight C arguments before the oracle could run. The
six-argument scenarios and a raw eight-word call passed the focused
amd64 QEMU default and SSA runs. The unfiltered arm64 frame oracle,
SSA and planted faults passed across six targets.

At e08fd4b the race build failed the allocation ratio three times.
Check the engine decision before pool eviction in all builds and keep the
allocation bound outside race builds. In five non-race runs the second
large compile allocated 722,672 B after 15 small compiles and 14,759,776 B
after 40. Changing the decay divisor to 8 or 128 in scratch copies caused
the new test to detect premature eviction and excessive retention.

## 2026-12-12 — H1 direct symbol calls in external code

The shared engine can emit direct calls to unresolved C symbols on
arm64, amd64 and 386 with Func.PCRelativeSymbols. Arm64 also restores
the frame before a direct tail branch. Slot loads stay indirect. Keep
the option off for JIT binding because the mapping address and branch
reach are unknown. Bytes leaves zero displacements for object writers.
LinkAt validates the instruction, displacement, alignment and address
range. SSA refuses the option. Data-address relaxation remains separate.

The encoding-size test caught a default four-byte size on riscv64 for
the unsupported call. The i386 flag oracle now accounts for the callee's
clobbers. Direct linking and execution passed on arm64 and under QEMU
on amd64 and 386. The original comparison with the option off matched
248,724 listing and report rows at 98e71c1.

## 2026-12-12 — Second compile speed experiments on the nyanvm replay

Exploratory Go overlays against c39c66b, linux/arm64, Go 1.27.4, core 5,
GOMAXPROCS=1. The 166-function replay includes Template and FaultTable,
and clones and seals the eight vector inputs. Figures are median paired
time reductions over eight alternating observations (mirrored order,
125-180 ms per cell). Each group has a fresh comparison with base.

- Vector legalization accounted for 35% of sampled allocated bytes across
  the replay. Reusing the shared engine's temporary instruction rows
  (sync.Pool, clear on release, 4,096-row cap), skipping capacity estimation
  when capacity covers source length and omitting final compaction together
  saved 11.82% on vectors and 1.73% overall. Only the shared engine consumes
  these rows immediately. SSA output keeps its existing ownership.
- Unrolling three operand checks and directly appending uses of entry values
  already assigned a cross ID saved 2.45% on scalar blocks, 2.14% on regions
  and 1.78% overall. This keeps multiplicity, order and fault checks.
- Skipping arm64 branch relaxation when the whole untrimmed body is under
  32 KiB (the shortest branch reach) saved 0.55% overall, a tentative gain.
- Together, eight of eight full replays faster, 4.70% paired improvement
  (separate medians 2.807 to 2.677 ms), allocated bytes 1,587,328 to
  1,185,481 per pass. Blocks 2.26%, regions 2.84%, vectors 13.29%.
  The 68,160-byte replay hash matched and 44 focused compile tests passed.
- Independently, building with Go PGO trained on all.cpu saved 1.45% on
  that replay. On held-out baseline Builder through Lower (six alternating
  observations, 130 ms per cell), tiny saved 2.11%, pressure 1.63% and
  loop 1.54%. No combined PGO and overlay measurement.

Scratch only in .agents-workspace/tmp/levers.Un6f166m (vec.diff, use.diff,
jump.diff, three.diff, overlays, profiles, pairs.py and test.log).

## 2026-12-12 — Second compile-speed round against c39c66b

Rebuilt the isolated changes on linux/arm64 with Go 1.27.4. See
[the measurements](second-compile-speed.md) for methodology, regressions,
six-target parity and scaling. Core 5, one P, alternating binaries.
Full nyanvm replay saved 4.27% in eight of eight pairs (separate medians
2.801 and 2.685 ms), with 25.32% fewer bytes and 3.69% fewer retired
instructions. Scalar blocks saved 2.11%, regions 2.82% and vectors 9.86%.
Go PGO alone on HEAD saved 1.42% on the training workload and 1.39% to
1.73% on three held-out kernels. Kept it an optional experiment.

Reuse bounded shared-engine instruction storage and skip temporary
compaction together. Alone, reuse lost 0.40% on vectors because compacting
the output can discard useful capacity. Keep the expansion estimate.
Skipping it cost 7.77 vs 1.52 MB per alternating expansion pair. SSA keeps
owned compacted output. Unroll the three record operands, with a shortcut
only after entry values receive a cross ID. Entry alone lost 2.46% on
single-use fan-out. Both saved 2.99% there. Skip arm64 relaxation below
32 KiB including padding. The longer counter run retired 0.62% fewer
instructions across six pairs. Full output parity included forced SSA.

## 2026-12-12 — Third compile speed experiments on 9e155ad

Exploratory overlays in .agents-workspace/tmp/levers3.zoKzAYFc. Go 1.27.4
linux/arm64 core 5, GOMAXPROCS=1. Eight paired observations per replay
cell, mirrored order, 96-105 ms. Full replay includes Template, FaultTable
and the harness's clone and seal for vectors. Four pairs of perf stat runs
counted userspace instructions including startup and 64 passes. Two clear
leads reduced both elapsed time and instruction count.

- alloc.diff skips lowerRecord calls for constants and dead pure records
  after the allocation checker. Full replay -1.25%, instructions -0.62%.
- mem.diff routes arm64 offset Load64 and Store64 directly to ByteAssembler
  in arm64EncodeFast. Full -0.59%, regions -1.09%, instructions -0.72%.
- outer.diff pools up to 2048 outerUse records in IR validation. Full
  -1.23%, vector -2.26%, retired instructions flat. Tiny replay +1.79%
  despite those scalar Streams bypassing validation. Sensitive to placement.
- label.diff skips scanning blocks without Vars or label parameters for
  invalid label parameter indices. Full -0.56%, instructions -0.11%.
- frame.diff removes unused parameter widths and builds only needed frame
  metadata in stack checks and ordinary Templates. pool.diff moves the
  engine pool onto its target. Tiny replay -1.81% and -1.25% respectively,
  little full replay change.
- Rejected the separate scalar recorder (+2.17% full), splitting cold cases
  with vector classification by table (+0.88%) and special-casing simple
  displacements (inconclusive, -0.17%).

mix.diff combines the six candidates. Full replay -2.86% (7/8 pairs,
separate medians 2.724 to 2.642 ms), instructions -1.73%, allocations
3474 to 3096, 1,185,492 to 1,136,158 B. Scalar blocks -3.14%, regions
-1.43%, vectors -3.18%. Builder through Lower on seven 64-bit jitbench
kernels, six pairs of 72 ms per cell, geometric mean of paired median
ratios -1.98% baseline and -1.04% optimized. Baseline tiny -5.10% in six
wins, optimized fp +0.23%. Another Go test was active around the later
checks. The 68,160-byte replay hash matched and 318 focused ir and compile
tests passed (six skips). These are screening results only.

## 2026-12-12 — Inline crypto functions and arithmetic IR review

Used one tagged OpIntrinsic with a full-width ID and ordered Args in place of separate public opcodes and methods. A single type check table covers both builders, sealed input and Streams. Hardware lowering keeps fixed register shapes and no call boundary. The scalar path expands before selection. The first allocator test exposed a non-value result when private vector records inherited public ProducesValue. Explicit private value shapes fixed the issue. The form tests alone could not catch it.

The per-operation and intrinsic implementations emitted identical bytes in 24 cross-target comparisons. Execution covered arm64 and QEMU amd64, including baseline profiles, both tiers, bound and sealed input. See [intrinsic candidates](intrinsic-candidates.md) for the SIMD and scalar floating-point review. Preserve explicit single rounding separately from optional contraction.

## 2026-12-12 — Broader intrinsic candidate review

Ranked explicit FMA last. Integer min/max, bit counts and byte reversal have inferable result types and existing expansion paths. FConvert also has an inferable result because the widths must be opposite. Vector widening needs separate whole and half choices. Signed high multiplication and carry chains must remain recognizable for flag selection. The review separates VInsertZero as a possible private packing operation. See [the revised assessment](intrinsic-candidates.md).

## 2026-12-12 — Arithmetic intrinsic proposal self-review

Revision 2 would add 61 arithmetic constants and constructors while removing 37 IR re-exports. The mixed operand convention conflicts with opcode-only input walking. Mask results require input-width metadata and generic argument lists cannot carry shuffle indices. Recommended retaining core SIMD and evaluating carryless multiplication independently. See [the design review](arithmetic-intrinsic-review.md).

## 2026-12-12 — Carryless multiplication and composed intrinsics

The [carryless pilot](carryless-pilot.md) moved only the polynomial product to the common intrinsic API. Keep explicit FMA in IR. The backend selector preserves the capability and reporting contract. All 960 comparisons matched. Four alternating pairs on arm64 showed +0.90% and +1.21% optimized compile time for sealed and bound construction after reducing operand storage costs. Compact Stream recording retains noncanonical fields for validation.

The [math review](composed-intrinsics.md) measured 225 and 209 sealed rows including the binary64 parameter for sine and cosine, versus two for square root. A nested expansion needs a shared budget, cycle detection on recipe dependencies and independent feature selection at each child.

## 2026-12-12 — Portable math recipes before SSA

In the scratch copy FSin, FCos, FLog and FLog10 expand into ordinary caller IR. FLog10 invokes FLog before narrowing. A bounded immutable recipe graph preserves the Builder algorithms without a new exported accessor or a compile-to-builder test cycle. The standard tier path matched 288 output comparisons. A separate SSA fallback check found an Args remapping bug across blocks missed by straight-line output comparisons. Threading and promotion now handle OpIntrinsic. Explicit table bindings expand before checking symbol usage.

The arm64 FSin benchmark improved sealed compile time by 31.3% baseline and 31.6% optimized. Bound baseline improved 7.1% and optimized regressed 0.7%. Bound memory rose from 12,596 to 68,987 and 21,239 to 56,839 bytes respectively. See [composed intrinsics](composed-intrinsics.md) for data and coverage.

## 2026-12-12 — FExp and hyperbolic callers

The scratch copy expands the four approved IDs with ordinary IR. FSinh, FCosh and FTanh each apply FExp to a computed binary64 argument. Interpreter conformance and the recipe graph tests cover child precision. The first trial slowed bound baseline FExp by 17.4%. Sizing source separately and recycling bounded instruction storage for synchronous consumption made baseline bound FExp 9.1% faster than the old Builder. Sealed FExp and FTanh improved 29-32%. Optimized bound FExp regressed 6.6% and FTanh 1.1%. Allocation counts increased in every measured case. Kept the existing optimized replay and validation rules. See [measurements](composed-intrinsics.md#exponential-family-and-expansion-storage).

## 2026-12-12 — Incremental optimized math expansion

The checked optimized Stream now expands portable scalar math as segments arrive. It retains compact lossless unary rows and replays when mixed vector or CPU-dependent selection requires the whole source. Replaying every math function added avoidable work. Allowing all vector operations down the incremental route could change lowering policy. Race, mixed fallback, RegisterScopes, conformance and cross-target output checks passed in the review copy.

Optimized bound FExp and FTanh improved by 20.0% and 17.8% over replay on arm64. Both used 424 more bytes and 23 fewer allocations. A direct rerun against the original inline Builder measured 13.6% and 16.6% gains with seven additional allocations each. See [incremental math](composed-intrinsics.md#incremental-optimized-math).

## 2026-12-12 — Scalar math and primitive IDs

The review copy adds binary math recipes with ordered arguments, a 512-row budget for power and 28 approved new IDs including FAtan and FAtan2. Typed arithmetic retains contraction-aware primitive IR. Explicit FMA stays in IR. A generic-versus-typed output matrix caught 40 optimized scalar min/max routing differences that the typed math tests missed. Applying the existing whole-program selection rule restored parity. Binary64 FAtan2 compile time fell 8-28% and FPow 15-39% on arm64, with 4-9 more allocations and about 3.5 KB more bound baseline memory per compile. See [scalar batch](composed-intrinsics.md#scalar-batch).

## 2026-12-12 — Prepare portable math on demand

The scratch implementation replaces eager flattening of every recipe with per-function initialization and shares immutable generated leaves. Recursive visits stay inside one budget without reentering sync.Once. Across 21 fresh process pairs, first optimized bound compilation of FSin, FAtan2, FPow or FCeil fell from 376-450 µs to 72-142 µs on arm64. Warm counts were unchanged. See [first-use measurements](composed-intrinsics.md#first-use-cost).

## 2026-12-12 — Compact generated scalar recipes

The review copy uses pointer-free 16-byte recipe rows with local operands and full-width immediates. Returning reconstructed IR by value slowed warm compilation about 5-6%. Decoding into reserved output recovered that regression. The arm64 benchmark executable shrank by 327,920 bytes. All 1,680 normal and 840 additional optimized SSA matrix cases matched. See [compact recipes](composed-intrinsics.md#compact-generated-recipes) for timings and allocation tradeoffs.

## 2026-12-12 — Scalar arithmetic and selector migration

Strict scalar Builder calls use intrinsic IDs with widths and conversion rules fixed at construction. Keeping contraction in deferred core operations avoids losing the single-use multiply pattern. A direct validated baseline path handles single-row calls. Signs expand into ordinary bit operations. The six-target comparison passed but Test386FPVarLoopStaysInXMM and TestFPVarAndLabelHomes exposed lost source FP facts. Source analysis now recognizes floating intrinsic results before expansion. Both tests passed after correction.

The compact recipe reference compiled the strict multiply-add microbenchmark 0.2 to 0.3 microseconds faster and the sign chain 1.4 to 1.8 microseconds faster. See [measurements](composed-intrinsics.md#compile-cost). TestBaselineManagedCorpus reproduced its wide-pair result width failure on the compact reference.

## 2026-12-12 — Packed estimates and AVX register clears

RCPPS and RSQRTPS use the pure inline function API. The amd64 engine encodes one SSE instruction per XMM piece. Other architectures and scalar paths use Q14 integer Newton iterations. Division and square root would introduce rounding-mode and FP status dependencies. The portable implementation handles exceptional lanes explicitly and guarantees the estimate tolerance without promising identical hardware low bits. The interpreter bucket test checks both extremes of each truncated significand for each exponent parity. An exact power of two exposed a one-unit Q14 shortfall after four reciprocal steps. A fifth step keeps the reciprocal of 2^126 normal. Tests exercise the boundary and the next larger input.

Register clears are effectful source opcodes with no result. They require amd64 AVX. Foreign targets reject them since they have no corresponding architectural register file. Both tiers route them through the shared engine. Upper clearing preserves all XMM values. Full clearing evicts ordinary values, saves pinned registers in paired slots, and records all sixteen XMM clobbers. The Windows x64 caller preservation contract belongs to the external wrapper. A tagged listing test exposed crypto dispatch intercepting the new estimates before formatting. Byte and text visitors now handle the estimates first.

Checked both tiers and sealed and bound input. Portable estimate execution passed natively on arm64 and under QEMU on amd64, 386, loong64, riscv64 and ppc64le. QEMU amd64 also executed the native estimates and clears with live vectors and a loop-carried floating accumulator. Focused race, allocation checker, tagged crypto, conformance and documented form tests passed.

## 2026-12-12 — Fourth compile speed experiments on 5b80bc7

Scratch overlays in `.agents-workspace/tmp/levers4.65yW8oWX/` measured Builder creation through Lower and first Template on arm64 (Go 1.27.4, core 19, GOMAXPROCS=1). QEMU ran on another core. Treat six alternating timing pairs as screening only. Four fixed-work perf comparisons for mix.diff gave the following reductions in user instructions for baseline compilation, including process startup and checksum work.

| Workload | Fewer instructions | Allocations before and after |
| --- | ---: | ---: |
| FCopySign(FAbs(y), FNeg(x)) | 21.56% | 31 to 19 |
| 64 strict multiply/add pairs | 12.53% | 146 to 17 |
| One strict multiply/add pair | 6.30% | 20 to 17 |
| jitbench fp | 5.13% | 41 to 21 |

Short math recipes borrow instruction rows but miss the return condition tied to the budget charge above 64 rows. Returning rows alone (rows.diff) accounted for roughly 15% less sign-chain time. Including bounded reuse of expansion metadata and lanes (work.diff) brought this to roughly 24%. On long chains the segment integer slab (slab.diff) alone reduced allocations to 18. The typed strict path (typed.diff) also uses that slab, so their gains overlap. Validating plain leaves via b.valid (leaf.diff) separately avoids expression traversal setup while keeping lifetime checks. The combined prototype kept the same intrinsic IDs. Integer tiny, pressure and loop timings were 0.08% to 0.69% slower in this screen.

All variants matched the original arm64 Template byte hashes across eight workloads and four modes (baseline, optimized, sealed and checked). Focused root, builder and compile tests and focused builder and compile race tests passed for mix.diff. Production sources unchanged.

## 2026-12-12 — Third compile-speed round against 5b80bc7

Reapplied the six individual experiments to current sources. The separate
allocator and arm64 memory paths saved 0.71% and 0.15% of full replay
time, 1.07% together (8/8 wins). The memory path saved 0.47% on regions
in 8/8 pairs. Label scanning improved under all three layouts. Removing
unused widths and avoiding result-location construction each removed 166
allocations. Both timing effects varied by placement. Target-owned pooling
helped tiny functions and fixed the global map retaining uncached targets,
confirmed by a weak-reference regression test.

Rejected eager outer-use pooling because a two-block validation without
outer uses gained an allocation and slowed 42.81%. Delaying acquisition
until the first use still cost 15.26% with deferred cleanup. Borrowing on
the fifth use and returning after successful validation cut this to 2.42%
(about 3 ns) with no allocation. At 512 uses validation saved 21.15%,
at 4,096 it cost 1.37% more. Retained buffers are capped at 2,048 records.

On core 5, Go 1.27.4 linux/arm64, final full replay saved 2.55% in ten
alternating pairs (10/10 wins, separate medians 2.693 and 2.630 ms),
2.16% retired instructions, 3474 to 3110 allocations and 1,185,485 to
1,138,003 bytes. Two randomized layouts saved 1.75% and 2.00%. Baseline
64-bit tiny saved 2.99%. All 32 scaling slopes passed, maximum 2.233x.
All 71,496 six-target rows matched, including 358 matching errors. Race,
poison, allocation-check and full root, builder, compile and ir runs used
the separate managed-width test overlay. The unmodified managed corpus
test and the sealed chain retention budget failed on HEAD as well.
Longer samples found baseline Collatz costs of 0.30% (32 bits) and 0.35%
(64 bits). Optimized 32-bit pressure was flat on the rerun.
See [third-round results](third-compile-speed.md) for the per-cell data,
longer reruns, methodology and limitations.

## 2026-12-13 — Fourth compile speed round for scalar intrinsics

Measured on 5b80bc7 plus the uncommitted third-round work. Kept the short math row return, bounded math-first workspace reuse, segment operand allocation after materialization, direct leaf validity check and guarded strict scalar construction. The latter saved another 4.90% on 64 pairs versus the other changes combined. Preserved vector-first charged returns. Staged flushes and non-owning builders require independent operand storage. Kept the original fresh sizing after a growth-based variant increased pressure time by 1.71%.

Eight paired rounds on core 5 showed baseline sign time down 27.93% and user instructions down 23.00%. The 64-pair chain took 16.43% less time and allocations fell from 144 to 15. Integer loop time rose 0.65% with 1.86% more instructions and the slowdown persisted across layouts. Sealed loop and Exp rose 1.24% and 0.85%. See [fourth-compile-speed.md](fourth-compile-speed.md) for separate trials, mixed recipes, controls and placement checks.

All 528 linked outputs per variant matched across six targets. Focused ordinary and race tests passed, including staged, copied, scope and retention cases. The unmodified managed corpus failed on params/wide-pair on both trees with the same result-width error. The test-only CallResults overlay passed the corpus. Allocation checks, scratch poisoning, crypto tests, vet and the remaining root, builder, ir and compile suites passed.

## 2026-12-13 — Managed corpus result widths and sealed chain retention

The managed corpus incorrectly used CallPair for separate Go results. Checking ResultParts missed control-flow returns whose parts live on the terminator. Size both result buffers from the entry signature, including two native words per 64-bit word on 386, and compare every word through CallResults. This also exercises the Go cases previously skipped. Only the test changed.

The managed corpus passed natively on arm64 (338 entries) and under QEMU on amd64 (336), 386 (328), ppc64le, riscv64 and loong64 (338 each). The focused CallResults run passed with 15 subtests skipped on 386. Both POWER8 and POWER10 passed.

The opt-in retention test measured 1,221,296 bytes per chain against 1,163,984 allowed. Reflection showed 8025 rows of 152 bytes on arm64, or 1,219,800 bytes before allocator rounding and metadata. The instruction array alone exceeds the limit. There are two free bytes after Type and six after Bits. The test budget is unchanged.

## 2026-12-13 — Restore the sealed instruction size

With owner approval, moved Op and Bits before Data in ir.Instruction. Field order and offsets changed for positional literals and layout-sensitive consumers. On arm64 the row shrank from 152 to 144 bytes. Three opt-in retention runs passed all workloads, including the 8025-row chain at 1,163,952 to 1,163,957 bytes per program (previously 1,221,296). The unchanged limit leaves 27 to 32 bytes of headroom. All 528 linked outputs matched the preceding scalar round. The native root, builder, ir and compile suites passed.

A scratch reflect.StructOf comparison replacing Data with [64]byte measured 184 bytes per row and 1,476,600 bytes of raw rows in the chain. A [16]byte replacement measured 136 bytes but cannot represent all constants and shuffle masks. Both would change the field type and require handling payload length. Kept the slice. These sizes do not measure compile time.

TestMathIntrinsicStorage selected arm64 even on other hosts and requested a native template. Reproduced the failure with the previous 386 binary. Requesting an external arm64 template with a platform stack preserves the delayed emission check. Focused race tests passed for compile, ir and builder.

The managed corpus, CallResults and focused intrinsic checks passed natively on arm64 and under QEMU on 386, amd64, riscv64, loong64 and ppc64le (POWER8 and POWER10), with the usual unsupported 386 SSA subtests skipped.

## 2026-12-13 — Inline vector payload experiment

Kept the existing builder after [eight paired rounds](vector-payload-experiment.md). For 2048 16-byte constants, co-allocating a 16-byte array with optional metadata cut allocations from 3754 to 2086 and time by 1.46%, but sealed slices kept the enclosing objects alive. Retention rose from 336544 to 469664 bytes. A 64-byte inline buffer retained 549536 bytes. Shared 256-byte chunks reduced 16-byte constant and shuffle build times by 6.73% and 7.03% at nearly unchanged retention. Scalar construction slowed by 2.45% in all eight pairs. All variants passed builder tests and focused race and ownership checks. Scratch only.

## 2026-12-13 — Vector payload combinations with Astra

[Combined screening and confirmation](vector-payload-combinations.md) favored 256-byte vector chunks with temporary metadata batched separately in groups of 32. Private flag packing retained the builder allocation class. Skipping the compaction index for owned, exact-sized payloads required clipping cloned data when detaching a copied builder. The 512-byte variant won for wide vectors at higher small-program retention. The 256-byte candidate cut dense vector construction time 4.44% to 16.34% and short constant allocations from 3754 to 210. Scalar time was flat across three layouts. Sparse constants cost 0.44% on the default layout and improved slightly on two randomized layouts. Builder, focused race and sealed retention tests passed. Experiment only.

## 2026-12-13 — Batch vector constants and shuffle masks

Adopted the 256-byte and 32-record combination above. TestVectorPayloadOwnership checks immutable snapshots across compact blocks, source mutation and detached builders. The root, builder, ir and compile suites, builder and ir race suites and opt-in sealed retention test passed on the combined tree. Builder and ir also passed on 5b80bc7 with only the vector patch.

## 2026-12-13 — Preserve signed POWER word predicates and fix PIE validation

The SSA compare fold discarded the record-form sign extension after multiply, OR and XOR. Keeping it for signed zero tests on ppc64le replaced cmpwi with extsw. at equal instruction count. This resolved 12 listing failures without changing the execution assertions. Both fault injectors now remap intrinsic arguments. The i386 planner rejects unsupported vector opcodes before an unrelated Arithmetic value can select an SSE2 instruction.

TestBaselineManagedCorpus now compares all signature-sized result words with CallResults, including split words on 386 and Go results returned through control flow. TestMathIntrinsicStorage requests an external arm64 template so the delayed generation test also runs on other hosts.

All 24 focused PIE runs passed with the Stage B review runtime on Go 1.26.9 and 1.27.2 across POWER8, POWER9 and POWER10. With the current runtime, the isolated patch passed all 192 result predicates per model under QEMU with a POWER8 PIE binary, plus SSA word, decrement-loop, managed corpus and math storage checks. Native arm64 target suites, size agreement and focused compiler and fault-injection tests passed.

## 2026-12-13 — Linux runtime hooks and provider selection

Integrated the Stage B hook implementation on top of 8070eb2. The execution package supplies cgo hooks in Linux builds without cgo on all six supported architectures. The opt-out tag nyanjit_no_fakecgo allows a host with its own provider to supply them. Retained the trampoline checks for hosts that link purego. Consumers linking both providers with cgo disabled, including nyancc, need the tag.

On linux/arm64 with Go 1.27.4 the full root and backend suites passed with cgo disabled. With cgo enabled, backend/execution and focused compile checks passed. Race checks passed for backend/execution and selected compile, builder and ir cases. Explicit coexistence, pthread and environment probes passed. Focused checks of the combined tree passed under QEMU for amd64, 386, riscv64 and loong64 and for ppc64le PIE on POWER8, POWER9 and POWER10. Earlier Stage B checks ran twelve ppc64le C fixtures across two toolchains, three CPUs and two link modes. The full cross-target matrix and C fixtures were not repeated on the final tree.

## 2026-12-13 — Arm64 signed array indices

The shared engine defers an adjacent single-use 32-to-64 sign extension to a scaled add. It can defer the add too when a naturally scaled integer load is its only reader. Both default tiers benefit. The forced SSA selector is unchanged. The approved machine.Instruction.SignedIndex field keeps index extension separate from Arithmetic (loaded-value extension) and Indexed (vector addressing). The packed instruction round-trip tests caught a missing flag during development. The flag now occupies a spare bit. All five other targets reject these forms.

Against ac23c3b on linux/arm64, nyancc signed_compare.c took 0.786 to 0.566 ns/element (three alternating pairs, count 500660000). Eleven codec objects had 168 signed indexed adds and 57 loads, with 263 fewer disassembled instructions. Replacing only huf_decompress.o changed Zstd decompression time by +0.49% or -0.40% depending on link order. All 28 jitbench bodies matched byte for byte. Mean compilation time changed by -0.43%. Fixed-count and placement checks brought the slower runtime cells within 0.9%. The host denied retired-instruction counters.

The root and backend suites passed, as did 249,660 six-target listing comparisons. The new native test caught both planted faults (unsigned ADD index and unscaled LDR W). TestVariableSlotsSortScaling/wide intermittently exceeded 64x on mixed CPU classes. In 100 instrumented trials on base and work, every failure measured the smaller input on a faster core and the larger input on a slower one. All 83 other trials passed. The uncached root suite passed with GOMAXPROCS=3, taskset -c 6-9 and go test -p 1 -count=1 ./... on this host.

## 2026-12-14 — Branch alignment, rounding and regression tests

On arm64, PhysicalSize accepted unaligned final PCs for CBZ/CBNZ and TBZ/TBNZ. All twelve unaligned examples (two opcodes, short and long, three residues) failed the new test before the fix. The compiler now substitutes an aligned PC only in the size query for unresolved labels. Checking the numeric label itself would reject valid control flow. Tests include label 3 and invalid conditions through normal, LSE and frame-record sizing.

Native execution showed that binary64 FTrunc, FRound and FRoundToEven returned signaling NaNs unchanged in both tiers. The previous tolerance check accepted any NaN. Pass raw signaling inputs and inspect the quiet bit directly. Subtracting positive zero after integer rounding quiets NaNs and preserves signed zeros. A separate integer quiet-bit test exceeded instruction budgets. Reusing the magnitude for the exponent and clearing fractional bits with a mask in FTrunc kept all original budgets. Regenerated the compiler and interpreter tables. Focused native and QEMU checks passed on all six targets, including POWER8 and POWER10.

TestBaselineDeadInitialListing failed 13 of 1,500 attempts with unrelated blinding keys. Replaying the same seed and checking the entire listing passed all 1,500 and caught a planted hardened skip. TestVariableSlotsSortScaling now compares five adjacent small/large pairs after constructing both inputs. It passed 60 mixed-core repetitions. Insertion sort instead of the production sort failed at 254x, with the limit unchanged at 64x.

The vector example checks scalarization under nyanjit_alloc_check and retains the normal native-load check. A forced same-slot collision failed the new two-overflow label test. Both unique-map cap mutants that omit the initial leaf failed the new boundary test. SharedPredicates.Run already checks negative work budgets. Removed the unreachable second check. The 386 preflight effect issue no longer reproduces for single-argument C calls with either 32- or 64-bit arguments and results.

## 2026-12-14 — Allocation checker and FP load coverage

On arm64 with forced SSA the tagged Var reproducer reported V29 lost Var0. The untagged run agreed with the interpreter. The checker seeded a slot-only 32-bit home as a 64-bit value, so its first 32-bit reload generated a new token. Seeding from the declared width fixes all 56 cases. Unknown and full-word homes still reject a narrowing reload.

The x86 OpBinary check now accounts for the initial move before the arithmetic instruction, including inside paired 386 lowering. Equal tokens and flag-preserving LEA are safe. The old checker failed the new overlap and home-width tests. A separate tagged check replays only the moves, spill and reload in finishPair, using distinct low and high tokens. It accepts all 12 placements of two source words in four registers and rejects a destructive swap, a wrong reload slot and an omitted reload. This check starts at the supplied source registers and cannot verify the producer's choice of those registers.

The mixed GP/FP call test detected a planted bank-insensitive deduplication. Removing OpLoadAddress from FloatWrites failed both indexed arm64 load cases. Forced SSA exercises FP loads under pressure in all six target listings. Shared lowering can use GP loads, so the ordinary tier listing requirement remains specific to arm64.

## 2026-12-14 — RISC-V call reloads, POWER counters and FP store observations

On riscv64 the hardened baseline listing copied the Go target to X31 at 0x60, reloaded an argument into X31 at 0x64, moved it to F10 and called through X31. Without hardening the target constant came last. Using X30 for binary32 reloads preserves X31 independently of the parallel move order. A large slot address can use X30 too, since the load consumes the address before writing its destination. Spills still use X31 because a store needs both the data and the address. The regression executes the identity call with the original value live on both tiers with and without hardening.

PowerPC loop fusion now excludes the two reserved expansion registers as counters. Maintaining a second list of each expansion's implicit writes in the loop matcher would depend on the encoding and CPU profile. Before the change all six combinations of R11/R12 with scaled add, division and narrow arithmetic shift fused. R10 remains a positive control for each body.

Shape 21 uses an aligned stack slot with a high-word canary. The address is created and consumed between calls so managed code need not keep a stack pointer across a call. Integer reads of both halves affect the second call and return hash. A separate aligned binary32 reload feeds arithmetic. All six targets passed ordinary and forced SSA trace tests. With forced SSA, the trace detected the amd64 widened store (F5), POWER raw-bits single load (F8) and RISC-V unboxed single load (F9). Ordinary lowering passed all three mutations, so the trace alone does not establish FP instruction coverage.

## 2026-12-14 — PowerPC TOC reporting and validation regressions

On ppc64le both shared tiers listed R2 as clobbered by C and Go calls even though the listing showed a save and reload at 24(r1). Forced SSA already excluded it. Keep the conservative ABI effects and allocation masks because the callee can overwrite R2. Compute the shared report after the existing physical instruction scan. A returning call restores R2, but any tail exit leaves the original caller responsible for restoration. The tests cover ordinary calls, a tail call alone, and a returning call followed by a tail call.

The scoped scalar shuffle from c8a204124ce8e72e was fixed by a9217df. Recreating the opcode change on a scoped scalar add avoids relying on old numeric opcodes or the order of the fuzz seeds. Removing OpVShuffle from IsVector made both Validate and Seal accept the invalid program. The old float call-effect mismatch is now rejected by IR signature validation. Both tiers already returned ErrExternalCallOnly for an external C entry calling Go on all six targets, including forced SSA.

## 2026-12-14 — LoongArch assembler output parity

The LoongArch byte assembler deferred formatting but retained the format and boxed operands for every word. Moved Text() to TextAssembler with owner approval. The existing NewTextAssembler enables recording across resets. A third constructor would have left a LoongArch-only byte API. Listing selection stays independent of sizeOnly because sizing accepts unresolved branch labels and final emission must check displacements. Vector plans propagate the listing choice.

TestAssemblerParity runs in the backend CI suite and failed on the original LoongArch byte API. It checks both assembler roles, return size and byte reset across all six targets. A warmed LoongArch add now records zero listing allocations. Byte and listing hashes matched 9610dee for 21 workloads at both tiers (sizes capped at 200). LoongArch guest target and focused compiler tests passed.

Compared with 9610dee on arm64 core 5, GOMAXPROCS=1, six pairs with alternating first binary. Timings are median paired reductions. External LoongArch Lower through Template, excluding IR construction, used workloads capped at 500 and 110 ms samples. Baseline tiny, small, chain, FP, loops, calls and scalar SHA-256 improved 5.1%, 29.1%, 49.3%, 48.8%, 24.3%, 42.9% and 44.9%. Optimized improved 5.0%, 28.3%, 49.5%, 48.8%, 24.4%, 42.2% and 13.9%. Scalar SHA-256 median allocations fell from 81,478 to 852 baseline and 101,866 to 926 optimized. Cross-target jitbench (Builder through Lower, two 45 ms rounds per sample) improved 4.6-54.6% baseline and 3.9-50.0% optimized with unchanged code sizes. Every measured pair improved. These are cross-compilation measurements only.

## 2026-12-14 — Build tag selection and review harness

Go accepts an unknown tag and can run the ordinary tests silently. CI now checks go list's production GoFiles with and without the requested tag, including each of the three poison packages. The no-fakecgo check disables cgo because cgo alone selects the same file. Reusing the tag variable for checking and testing ties the registration-disabled job to the checked spelling. The review setup checks scratch_poison.go directly for use on older trees. Substituting the historical nyanjit_poison typo stopped setup before it produced any binaries.

The review setup needed GOWORK=off for its existing -mod=mod builds. Two harnesses still referenced the removed ir.Program.Arity. They now mutate the parameter list from the sealed signature, including inferred parameters. The five arm64 review binaries produced identical output on a smoke sample of 84 listing and 115 mutation records each. Both extra and missing parameter words were rejected. Verified all nine file checks on linux/amd64 and linux/arm64, with and without the workspace, using Go 1.27.4.

## 2026-12-14 — Binary32 transfers across register banks

On ppc64le, riscv64 and loong64 a native FP image can differ from the
binary32 bits required in a GPR or overflow label slot. Breaking a blocked
cycle by saving the FP image lost the conversion. Save the GPR source at
the other end of that move so the normal cross-bank instruction converts
the value. For same-slot transfers, address equality alone let the generic
planner discard a necessary conversion. Snapshot the original image before
any writes so deferred FP readers still get it. Keep snapshot indices dense
ahead of scratch and cycle slots. A combined cycle test caught an index
gap in the initial implementation.

TestBinary32DirectEdge drives the production planner, reservation check and
emitter with constructed homes. A token model distinguishes FP images from
integer bits. Twelve cases failed before the fix across the three targets.
Removing scratch reservation separately failed on all three. Existing
execution tests did not generate these layouts. No public IR reproducer is
known.

## 2026-12-14 — Per-call link preservation coverage

The historical riscv64 listing observation no longer describes the current
call policy. arm64, loong64, ppc64le and riscv64 all save the link in the
platform frame. The allocator rejects outbound calls under StackNoUse
before emission. Keep that contract intact and exercise the per-call branch
with a test emitter whose frame leaves the link unsaved.

TestCallLinkPreservation selects two dependent C calls with the same callee.
It checks physical instructions before target encoding. Each call must have
its own matching save and restore under the constructed policy, and neither
call should need those instructions under the real platform policy. A
temporary mutation restoring from the next slot failed on all four targets.
The test makes no claim about executing a synthetic frame on hardware.

## 2026-12-14 — Checking binary32 images on direct edges

Width and SSA identity alone accepted all twelve malformed transfers in
TestAllocationCheckerBinary32Edge. A single token can exist simultaneously
as integer bits and a native FP image. Track the image per location while
replaying the physical moves, spills, reloads and constants on the selected
edge. Apply this under nyanjit_alloc_check to direct edges with explicit
32-bit homes. Use an independent architecture list so a mistaken conversion
predicate in the emitter cannot turn off the checker. A raw 64-bit copy
retains the image, including through temporary registers and cycle slots.
The literal test checks that equal low bits loaded at the wrong width fail
and that the skipped branch cannot affect the verdict.

All seven focused tests passed under forced SSA with the checker on QEMU
ppc64le, riscv64 and loong64. An overlay disabling the production conversion
predicate triggered binary32 diagnostics during lowering in the existing
guest tests (240 POWER, 56 RISC-V, 56 LoongArch diagnostic lines, excluding
constructed edges). The full tagged host compiler suite passed. This layer
checks the transfer contract given the declared homes. Hardware execution
remains the oracle for the encoding itself.

## 2026-12-14 — Binary32 uses in the finalized SSA stream

Online inserts bank changes at the end of the predecessor before its edge
moves. Check the finalized stream shared by both SSA allocation paths so
the check includes those definitions and their consumers. The frame walk
tracks locations that may carry integer bits or a binary64 image. A join
keeps evidence from either predecessor, including a loop backedge. A raw
copy preserves the mark across registers and slots. Report a conflict at a
binary32 FP use, since moving a native FP image through a GPR and back can
be valid. An unknown incoming FP image is not evidence of a conflict.

The first five malformed frame cases per target all passed undetected
before this change. A separate overlay forced the online allocator's
parameter conversions to use a 64-bit copy. The branch reproducer then
failed in the finalized checker on ppc64le, riscv64 and loong64. The
permanent test corrupts a decoded copy of the physical program after
lowering and checks it again. The host tagged compiler suite passed, as
did focused race runs with online allocation off and on. The new code
is confined to nyanjit_alloc_check. It does not validate instruction
encodings or infer type contracts for untyped ABI inputs.

## 2026-12-14 — Binary32 extractions with integer-only consumers

The finalized frame walk cannot distinguish a temporary raw copy from a
typed integer result when no FP operation reads it again. For a selected
FloatMove defining a 32-bit general value on ppc64le, riscv64 or loong64,
check the actual instruction against the destination type and allocated
registers. Both SSA allocators emit one physical FloatMove here. Keep the
check at this boundary so raw temporaries and binary64 moves stay valid.
Online records the first finding per block and reports it only after the
entire allocation succeeds.

A branch passing FAdd results to integer block parameters already had
general copies from FP residency selection. Mutating only the edge planner
left its listings unchanged. Widening the online emission instead changed
all three listings to raw copies, accepted before this change and rejected
afterward. The original listings were unchanged. A straight-line FAdd/Xor
mutation failed under both allocators. Forcing a fallback after a faulty
online block let the clean retry succeed on every target.

TestAllocationCheckerBinary32Extract checks width, missing moves and wrong
registers in both allocators. Focused race tests and untagged smoke tests
passed with online allocation off and on. Eighteen focused tests per guest
and mode passed under forced SSA and nyanjit_alloc_check in QEMU.

## 2026-12-14 — Reducing the cost of Var home checks

The amd64 many-vars-loop profile attributed essentially all sampled
allocations to checkVarHomes and fmt.Sprintf. Defer slot and register
names until a mismatch. The remaining hot path repeatedly looked up every
home on each selected instruction. After 16 stable steps with at least 64
Vars, index slot owners and check the owners of changed slots and changed
Var tokens. Check register homes every time because the allowed register can
change. Rebuild after a region or width change, fall back to scans on
overlap and drop the mutable index from snapshots. Every modeled physical
slot write after initialization must go through writeSlot.

Core 5 on the arm64 host, GOMAXPROCS=1, forced optimized SSA, amd64 output,
C external platform stack, sealed input. Six alternating process runs in
forward and reverse order. Median Lower times in ms, excluding construction
and listing. The base includes the binary32 checks. All listing hashes
matched for each workload across the four builds.

| Workload | Tagged base | Lazy diagnostics | Plus index | Untagged |
| --- | ---: | ---: | ---: | ---: |
| many-vars-loop 2000 | 2655.00 | 984.53 | 159.51 | 19.92 |
| many-vars-loop 500 | 166.42 | 61.24 | 14.90 | 4.73 |
| many-vars 500 | 2.489 | 2.457 | 2.486 | 1.365 |
| deep-scopes 300 | 1.338 | 1.325 | 1.322 | 0.751 |
| chain 500 | 0.5765 | 0.5752 | 0.5841 | 0.2051 |
| small | 0.0780 | 0.0727 | 0.0726 | 0.0361 |

For 2,000 Vars the index adds 48 allocations and 222,720 bytes over lazy
diagnostics. Combined, allocations fell from 60,026,331 to 41,602 and
allocated bytes from 657.4 MB to 54.7 MB. Chain regressed 1.3% with unchanged
allocations. Indexing still leaves the live SSA scan in place. A scratch
overlay compared the indexed and full verdict at every check on both loop
sizes, many-vars, deep-scopes and focused tests. They agreed. Disabling slot
invalidation made TestAllocationCheckerIndexedHomes/spill fail.

## 2026-12-14 — Live SSA checks after indexing Var homes

A ten-iteration profile of the tagged checker after indexing Var homes
attributed 650 ms of 1.50 s to splitting the expected spill token and
220 ms to live map iteration. Use a dense list with a membership bitmap
(one bool per value) and remove a dead entry by moving the last live
entry into its place. Check the replacement immediately. Memoize only
the expected low word of single-token values, which is stable once split.
Clear it on redefinition and drop the list and membership slice from
snapshots. Every step still reads the current residency group and spill
location, checks each resident register and compares every stored word.

Core 5 on arm64, amd64 output, GOMAXPROCS=1, sealed C external platform
stack inputs and forced SSA with nyanjit_alloc_check. Six alternating runs,
reversing order. Median Lower time in ms. The base includes the Var home
index. Each loop 2000 process averaged two lowers, so compare within this
table. The shortcut bypassed part for unsplit scalars fitting a 64-bit
word. The retained variant combines the dense list with the low-word cache
and leaves part unchanged.

| Workload | Base | Shortcut | Dense | Dense + shortcut | Dense + cache |
| --- | ---: | ---: | ---: | ---: | ---: |
| many-vars-loop 2000 | 154.94 | 148.08 | 120.08 | 112.55 | 77.98 |
| many-vars-loop 500 | 14.83 | 14.97 | 12.16 | 11.70 | 9.79 |
| many-vars 500 | 2.263 | 2.286 | 1.955 | 1.924 | 1.880 |
| deep-scopes 300 | 1.081 | 1.081 | 1.032 | 1.023 | 1.030 |
| chain 500 | 0.562 | 0.562 | 0.442 | 0.441 | 0.438 |
| small | 0.0716 | 0.0722 | 0.0680 | 0.0680 | 0.0683 |

Small rose from 343 to 345 allocations but used 448 fewer bytes. Many-vars
and deep-scopes used about 1.9 kB more per lower. Listing hashes agreed
across all five builds and a verification overlay that recomputed each
cached word. TestAllocationCheckerLiveSpillAfterRemoval caught a mutation
that skipped the swapped-in entry on its first step after relocation.

## 2026-12-14 — Scenario setup copies and the 386 time budget

Scenario metadata only needs instruction and Var counts. Read both from
the sealed program. Clone once per fault variant inside injectFaults, use
slices.Insert for the splice and give SealOwned the resulting private
program. This avoids copying the source before cloning again, allocating a
temporary suffix and copying the entire variant again at sealing. No
production changes or reductions in seeds, tiers or fault coverage.

Compared with batch 13, four alternating pairs under QEMU 386 on little
core 11 (GOMAXPROCS=1, verbose with SCENARIO_JSON) reduced median elapsed
time for ^TestScenario from 15.917 to 15.217 s (-4.4%). Trace and Go-managed
trace together went from 6.35 to 6.21 s and faults from 9.185 to 8.635 s.
Both JSON summaries matched in every run. All runs had 144 programs, 360
faults and 216 completions. The baseline full package timed out at 180 s
in TestFrameTableOracle after logging the first arm64 tier. The November
timing predates the expanded package. Trading trace seeds for time cannot
compensate for the frame oracle.

A scratch arm64 overlay generated the 144 variants with fixed addresses.
The digest of serialized programs and fault sites matched, and source
digests stayed unchanged after each injection. Two runs per version in
ABBA order on core 15 (GOMAXPROCS=1, five iterations each) reduced setup
per corpus from 97.41 to 56.45 MB and about 41,228 to 25,044 allocations.

## 2026-12-14 — Managed C entry floating-point canary

Shape 17 exercises foreign C and managed Go entries. TestManagedCEntrySavedFP
adds the missing managed C entry with a Go call. The existing savedprobe
caller seeds and checks the C register file. Its test-only Go assembly
callee ClobberFP loads the argument into every C-preserved FPR and returns
the argument plus one. CallGo requires a valid Go target, so a raw mapped
C stub cannot stand in for the callee.

An early default-build probe passed once on every target. Over 20 repeats,
one ppc64le SSA run changed R20-R23, R31 and R2. The split slow path can
run before the saves even after stack pre-growth, and the report permits
clobbers there. The test uses nyanjit_no_split_prologue to check the
unconditional preservation contract. The arm64 CI step requires a named
pass so a missing test cannot silently succeed.

Native arm64 and QEMU riscv64, loong64 and ppc64le passed 30 repetitions
each at baseline, optimized and forced SSA. Assembly vet and existing
call-effect saved-register tests passed. Scratch overlays removed FP
preservation from the shared engine and omitted SSA restores. Each of
the 12 combinations still returned 6 but reported the full changed FPR
set (8, 12, 8 and 18 registers respectively).

## 2026-12-14 — First-pass predicate register preservation (N4)

TestPredicateFirstPassPreservation calls Emitter.lowerPass with a synthetic
home plan. The first argument is exported and the other volatile candidates
are reserved. Comparing against 1 stays frameless. Comparing against
0x123456789abcdef needs RBX on amd64 and X19 on arm64 and a frame to save
the temporary. The same immediate is handled by the target compare sequence
on loong64, ppc64le and riscv64.

Removing the predicateImmediates.reserve call in an overlay made the first
pass report unsaved registers 3 and 19 respectively. Calling Emitter.lower
with the same omission passed on both targets because the retry adds the
missing save. A final listing alone would miss the extra work. Focused
tests passed with and without nyanjit_alloc_check. No production change.

## 2026-12-14 — Saved Var homes as call-cycle temporaries

The direct SSA argument shuffle keeps its first choice of an ordinary
free integer register. Only when that search fails does it borrow a
register from the current call's saved Var homes. A call clobber list
alone gives no proof that a Var was spilled. Reusing an unsaved home
would reintroduce the wao function 818 bug. The tagged candidate counts
use the same eligibility test.

Against 16c886f, compared 256 seeds per supported arity and architecture
from callCycleProgram, forced SSA, C foreign entries, six or eight arguments
(six only on amd64). All 2,816 listings lowered. Exactly 173 riscv64 and
184 loong64 cases changed. Each replaced one store and reload of the
same slot with two moves through one register. Other changes were frame
sizes and save offsets. Instruction counts stayed equal. Frames shrank
by 16 bytes in 85 riscv64 and 93 loong64 cases and never grew. This
measures generated code, not elapsed execution time.

TestCallCycleSavedHomeFrame failed against the base at 240 vs 224 bytes
on loong64 and 272 vs 256 on riscv64. The tagged forced-SSA call-cycle
execution tests passed on all six architectures against the interpreter,
expanding riscv64 and loong64 to 256 seeds per arity. Also ran ppc64le
with POWER8 and POWER10. The amd64 eight-argument case skips by design.

## 2026-12-14 — Reuse simultaneous label-class spill slots

The old SSA plan remembered only the first slot of a class. On a second
simultaneous use, the label stamp correctly prevented aliasing, but the
new slot was forgotten before the next label. Tracking a linked sequence
in the existing scratch allocation keeps selection constant-time and
retains the positional register policy. Both assignment paths use it.

A synthetic pure rotation with one input repeated across all positions
failed on 68f599b at 4,097 words on amd64 for 16 values x 1,024 blocks and
32 x 256. New frames were 80 and 208 bytes. Arm64 stayed at 32 bytes on
the first shape and fell from 30,768 to 176 bytes on the second. The
permanent finite variant adds a counter and distinct 64-bit values. Its
long and two-block frames must match. The execution test reads every
value over a full rotation and one wrap. Restoring the old allocator
failed both the finite frame test and the two-overflow slot test.

A limit test starts four words below the spill cap and reuses both
two-word slots across labels. Requesting a third simultaneous pair still
requires 4,098 words and returns LimitSpillWords.

## 2026-12-14 — 386 pair forwarding and older TODO checks

An equality check in edge emission alone could not help. The direct
allocator copied every incoming pair to fresh export slots first. Returning
the reserved source slot and eliding identity transfers reduced the
40-value labelChain at 300 blocks from 1,015,641 to 11,001 bytes.
Skipping the unused jump result and reading fresh exports directly
reduced it to 5,681 bytes for 2, 10, 100 and 300 blocks. The frame fell
from 1,296 to 976 bytes. This is a forced-SSA code-size measurement.

The first discard-result trial lost the Online allocator's export slots
on its early return. TestI386SyscallErrno under QEMU exposed the panic.
Both allocators now retain the export list. The final 386 runs passed
the new frame-independent code-size and fan-out tests and irconform
slot permutations, rotations and chains in both modes. The broad
direct 386 selection passed plain and tagged. Online's broad failures
matched the base in each configuration. The native compile suite passed.

The old double-validation item was addressed by 1235393. Inspection
confirmed threadedSource uses Analyze for validated inputs and SealOwned
for promoted inputs and checker builds. POWER8 and POWER10 QEMU passed
the split-stack probes, including the 20,000-deep recursion, GC and
caller-pointer cases. These checks cover pointer-free generated frames.

## 2026-12-14 — Online call-summary witnesses

Online has no Residency checker snapshot. Requiring its calls to have
summaries from that snapshot rejected valid fragments in the allocation
checker build. Keep the fragment check record through final layout.
For Online, validate physical call kinds against selected calls in order
before attaching the witnesses. Use independent ABI clobbers unless the
selected call has a custom contract. A custom contract cannot erase an
architectural link write. Perform this only for accepted Online walks.

The six failing 386 call tests on a47f65a now pass with forced SSA, Online
and nyanjit_alloc_check. Focused call, syscall and preservation checks
passed under the same settings on all six targets. The model test rejects
missing, extra and reordered calls. Native compile passed both with and
without the tag. This covers frame witnesses, not the whole Online walk.

## 2026-12-14 — Reserve Online edge inputs before assigning free registers

Assigning parameters in order let an early spilled or duplicated input
take a later input's register pair. On 386 the resulting copy could run
out of scratch registers, sending a rotated loop to the direct allocator.
Online.establish now reserves compatible incoming groups before filling
the gaps. Fixed homes and entry reservations still take precedence.

The fan-out regression records two moves before and one after. With
forced SSA and Online, the rotated six-value loop fell from 1,132 to
635 code bytes and from 176 to 96 frame bytes. The fourteen-value loop
fell from 2,364 to 1,422 code bytes and from 368 to 224 frame bytes.
Both match their unrotated controls. The backend suite, regalloc race
checks and focused tagged Online tests on all six targets passed.

## 2026-12-14 — FP memory and edge faults in ordinary scenario runs

Shape 21 uses a scalar minimum on one seed to take the optimized SSA
route without a process switch. The other seeds retain shared-engine
coverage. The ordinary trace now catches an over-wide amd64 FP store,
a POWER raw-bits single load and a RISC-V single load without NaN boxing.

Shape 22 passes a binary32 value through a join and observes both FP
arithmetic and the widened integer bits. The low-pressure case detects
an integer-to-FP edge move at double width on RISC-V. Mixed pressure
keeps integer masks and FP results live across the branch. Replacing
the final minimum with a maximum missed the LoongArch FP spill fault.
The minimum using a live operand detected that fault in three runs each
of shape 22 alone, shapes 21 and 22 together, and the default trace set.
This depends on register placement and the contents of the upper word.

The clean trace pair for shapes 21 and 22 passed on all six targets.
The native scenariofuzz package passed in 66.505 s.

## 2026-12-14 — Static Linux builds without a foreign-call provider

The old linkage TODO attributed the loader dependency to purego. The
in-tree fakecgo provider now supplies the runtime hooks. Retain it by
default so foreign calls continue to work. The existing opt-out suffices
for executables that only need native calls.

With CGO_ENABLED=0 on all six Linux targets, readelf showed an interpreter,
libpthread.so.0 and libc.so.6 for examples/add by default. With
nyanjit_no_fakecgo there was no interpreter or dynamic section. All twelve
binaries printed 42 (arm64 native, five guests under QEMU). The native
provider test now checks the provider-free executable's program headers
as well as callback refusal and the CallForeign panic. It passes offline
with the alternate provider dependency in the module cache.

## 2026-12-14 — i386 software fma and x87 precision

A standalone Go assembly control with a direct libm import and no
NyanJIT dependency reproduced the cancellation mismatch for
fma(0.1, 0.1, -0.01). On qemu32 with and without SSE3 the result was
0x3c30a3d70a3d7000. With extended x87 precision the same call gave
0x3c30a3d70a3d70a4, matching math.FMA. The max model matched in both
environments. Go 1.27.4 runtime/vlrt.go defines controlWord64 with
precision field 2, loaded in runtime/asm_386.s.

TestBaselineFloatLibm now runs its 386 comparisons on a locked thread
with the precision field set to 3 and restores the saved environment
before unlocking. Changing the actual call boundary would change other
callees' semantics. Keep the exact comparison and all cancellation
inputs. Two repeats passed on all six targets including the three
386 models and POWER8 and POWER10.

## 2026-12-14 — Shared-predicate compile benchmark

Added a protocol dispatcher to workload.All. Each pair of opcode rules
shares its version check. At 128 pairs, counting expanded comparison leaves
before and after the default SharedPredicates pipeline gave 512 and 384.
The workload test rejects unchanged pipeline output and compiles both
forms. BenchmarkPrepare measures the pipeline and each compile separately
so pipeline cost can be distinguished from the cost of lowering the extra
decision blocks. Keeping opt in the external test package preserves the
production import boundary.

## 2026-12-14 — Alternating predicate planner scratch

Keep BDD unique and memo maps across an isolated low-use trial when the
next budget still permits reuse. Drop them after two small uses, including
budget exhaustion. The unique bound still includes initial leaves. The
pointer-free node slice can wait two trials regardless of work allowance.
An immediate trim raised allocations on the alternating chain from 53 to
62. A 128-node floor raised mix5 from 61 to 72. A 2,048-node floor
(48 KiB on arm64) avoids both and releases the 9,216-node test buffer.

Core 5, GOMAXPROCS=1, six alternating pairs of 100 ms samples using the
fu6 planner inputs, medians per mix. An earlier series with bimodal
chain controls (83 and 170 us) was discarded.

| Mix | Before us | After us | Allocations before / after |
| --- | ---: | ---: | ---: |
| selfdag12 | 1.049 | 1.050 | 1 / 1 |
| chain300 | 83.11 | 83.08 | 1 / 1 |
| selfdag12 and chain300 | 159.29 | 100.04 | 53 / 16 |
| big40 and small | 113.44 | 115.44 | 50 / 50 |
| bigself20 and selfdag12 | 170.32 | 86.33 | 45 / 1 |
| bigself40 and chain300 | 345.50 | 252.61 | 32 / 1 |
| mix5 | 341.28 | 346.72 | 61 / 61 |

The big40/small and mix5 medians rose 1.8% and 1.6%. The three alternating
wins were 27-49%. These are isolated planner costs. All 847 calls over 96
seeds matched fresh scratch and the base plan hashes. The retention and
alternation tests failed on the original planner. Native opt passed with
the race detector.

## 2026-12-14 — Mixed register groups, inferred return widths and FP observation

Online reserved an incoming scalar before an earlier stack pair could
claim both general registers. Verify failed with a one-slot budget and
also with sixteen slots, since the memory copy could borrow only a single
register. Defer later scalar reservations in that bank when a pair still
needs placement. Keep the first pass for resident pairs and other banks.
The original fan-out test, mixed-bank probe and both budgets passed.
A 386 QEMU sweep passed 120 seeds with both allocator settings and both
hardening settings under the allocation checker. The sweep checks results
and allows compiler fallback. The direct Online tests exclude fallback.

Adding a workload changed the mutation seed of multi/returns-branch.
The same seed on the parent exposed the same failure. Keep that seed
independent of corpus ordering with fixed two-arm fixtures. For omitted
result lists the engine derives each maximum and widens narrow values
after parallel moves. The 386 result frame uses the inferred layout on
every path, including packed words and a zero high half for a widened
64-bit word. The SSA pipeline widens on edges to the common return block
so existing instruction IDs remain valid. Listed signatures still require
equal widths. The C three-result fixture reaches the ABI limit for valid
inferred widths and rejects mismatched listed widths as invalid IR.

Mutation of the last addition to subtraction after computing interpreter
expectations went undetected for both mixed shape 22 seeds. Keep the
minimum in seed 1 for the LoongArch upper-word case. Seed 2 uses a maximum
below the sum, retaining the operands and exposing the arithmetic. Both
native trace tests detected the mutation on every input (32 mismatches
over both tiers, both hardening settings and both contexts). The RISC-V
boxing and LoongArch spill mutations still fail. Clean shape 21 and 22
traces and focused multi-result tests passed on six Linux targets. The
386 Go multi-result path remains engine-only.

## 2026-12-14 — Incoming register pressure and inferred C halves

Reversing the incoming scalar and pair exposed the same copy failure
after the first fix. Count unplaced pairs in each bank and release only
the single registers needed for pairs that fit. Verify both orders with
one and sixteen slots, a separate FP bank and two or three GPRs. Keep
the scalar in place when three GPRs suffice.

Forced SSA rejected a C pair that both engine tiers executed when each
arm supplied a different narrow half. Widen at the common result block
and keep the two-register return. A genuinely short inferred half still
fails. Native and four emulated 64-bit targets executed both arms. The
386 checks cover allocator pressure and Go ABI0 results separately.

## 2026-12-14 — ARM64 optimized dispatch and stack-area initialization

A clean build of nyancc against the review tree reproduced the supplied
SQLite 3.54.1 object byte for byte. The baseline-first engine gives the
VDBE dispatch depth 1 and many of its cases depth 7. Multiplying the
dispatch's own weight by fan-out still lost the counter to those cases.
Weight Var accesses at a wide loop switch by the sum of the distinct
successor weights, capped at 128 maximum-depth blocks. Keep an unpinned
scalar in its home when a calling loop's dispatch header would accept it
only to store it again. Retain the existing dirty-state contract across
joins. The test of a literal against zero selects its edge directly.

The second 130-slot clear was a sequence of ordinary stores in the
entry IR. SkipDeadVarInitializers governs Vars. The engine still clears
the entire stack area region and skips only already-zero 64-bit stores
in a straight entry prefix. Bound displacements by the region actually
cleared, excluding the call record. A single area bound missed the run
because the producer uses offsets from the first area across contiguous
slots. Stop at other memory effects and refuse an entry with a backedge.

For a byte load after a pointer increment assigned to a Var, keep the
updated address instead of folding the displacement and extending the
old pointer's lifetime. Fold a single-use left shift across a bounded
sequence of independent operations. Refuse an intervening source read,
call or competing deferred shift. Keep Harden and other targets unchanged.

Use the narrow header rule on a wide switch or an immediate conditional
guard. Applying it to all calling loops grew 80 of 2,696 SQLite text
symbols. With the narrow guard, 115 shrank and none grew. Object text
(size) fell from 1,553,270 to 1,546,990 bytes. VdbeExec lost 4,384 bytes,
its static SP references fell from 2,467 to 1,485, the counter increments
in x20, and the backedge is an increment of x19 and a direct jump.
GetVarint went from 89 instructions to 71.

On core 7, identical nyancc speedtest1.o, THREADSAFE=1, size 20 all seven
sets produced identical verification hashes and 12,130,025 output bytes
with matching SHA256. Three rotated size 100 --memdb runs had medians
5.873 s base, 5.746 s broad and 5.744 s narrow. Narrow CTE 1.078 to
1.065 s, FP 2.177 to 2.118 s, ORM 0.332 to 0.331 s, JSON 0.259 to
0.264 s. perf_event_paranoid=4 blocked counters. These in-memory runs
and local ext4 runs use different storage from the earlier tmpfs study.

Six alternating single-core sqlite3.c compilations had median wall times
1.7306 s base and 1.7327 s narrow (+0.12%). Each variant reproduced its
own object byte for byte. On local ext4 the size 100 seven-set medians
were 8.660 and 8.554 s (-1.22%), with one slower pair (8.624 to 8.944).
CTE fell from 1.099 to 1.073 s, FP from 2.030 to 1.987 s, and star rose
from 0.477 to 0.491 s. The larger SQLite gap remains.

## 2026-12-14 — ARM64 division by positive one

Trial against 2b0da45, independent of the byte threshold experiment.
The SQLite GetVarint tail divides the pointer difference by the element
size, one. For a same-width, local, literal positive one, the optimized
ARM64 engine reuses identity-cast forwarding. This removes the materialized
one and the divide before register allocation. Keep cross-block divisors
for dominance checking. Leave Harden, other tiers and targets unchanged.
The result holds even at signed MIN in all three division policies.
Tests exercise 8 through 64 bits and zero, two and variable divisors.

Core 7, six alternating runs of 16,777,216 calls per distribution, SQLite
3.54.1 GetVarint, independent decode checks on 65,536 inputs per run.
Median CPU times in ms were 24.78 to 12.97 for one byte, 25.65 to 15.12
for two, 51.39 to 48.45 for nine and 95.67 to 92.54 for mixed lengths.
GetVarint shrank from 71 to 69 instructions. Object text fell from
1,546,990 to 1,546,302 bytes. The size 20 seven-set verification hash
and output SHA256 matched. Three alternating size 100 --memdb pairs
improved by 28, 15 and 12 ms, medians 5.759 to 5.738 s. The app median
rose from 56 to 57 ms. Six single-core builds had medians 1.714 to
1.672 s but split evenly by pair, so no reliable build speedup.

## 2026-12-14 — ARM64 narrow stack clears and FP branches

Extended the optimized, unhardened entry proof to narrow zero stores and
let it cross integer extensions. Use the store opcode for the access
width because the source value can occupy a larger register. Require
the entire write to fit before the bridge record and stop at the first
unproven operation. For FP branches, bypass a same-block comparison
against zero and optional unsigned cast of its Boolean result. The
original FP condition preserves unordered behavior. Recompute uses so
additional readers still get the materialized values.

SQLite 3.54.1 against 3f5694c, unchanged nyancc speedtest1.o, seven
in-memory sets, core 7. Size 20 verification and output SHA-256 matched.
Three rotated size 100 medians fell from 5.737 to 5.662 s (-1.31%),
including CTE 1.065 to 1.043 and FP 2.127 to 2.092 s. No set median
increased. Object text fell from 1,546,302 to 1,540,166 bytes. Six
alternating single-core builds per variant reproduced their respective
objects byte for byte. Median 1.713 vs 1.708 s is too close to claim a
compile-speed change. Measure the pair together because layout changes
can affect the isolated timings.

The focused compile tests with nyanjit_alloc_check and the full compile
package passed on Linux arm64.

## 2026-12-15 — ARM64 word reloads after narrowing

A 32-bit store leaves the upper register bits untouched. A matching
load clears them. Require a physical unsigned 64-to-32 narrowing into
that register immediately before the store. The existing adjacency and
address checks still apply. Pure casts and copies between the IR accesses
are harmless only when they emit nothing. The alternative lowBitsOnly
trial missed the direct zero-test case and saved just 192 bytes.

Against 8bc1d36 the SQLite 3.54.1 object lost 480 text bytes. Adjacent
same-register SP word pairs in the linked binary fell from 192 to 90.
Six alternating size 100 runs per build across seven in-memory sets
gave medians of 5.6615 and 5.6505 s (-0.19%, five paired wins). FP fell
from 2.0895 to 2.0785 s, CTE rose from 1.040 to 1.044 s and JSON rose
from 0.258 to 0.2585 s. Keep for code size. The overall timing change
is small. Six compile medians were 1.716 and 1.684 s with byte-stable
objects per variant. Size 20 verification and output digests matched.
Focused nyanjit_alloc_check tests and the full compile package passed
on Linux arm64.

## 2026-12-15 — Review of compiler costs and regression coverage

Alternating runs against ca4e266 on core 5 found that emitting primitive
rows for typed arithmetic and reusing vector scratch reduced baseline
and optimized FP jitbench compile time by 11.4% and 10.5% respectively.
FP Prepare time fell about 22% at both tiers. These are review-stage
measurements before removing the duplicate IDs.

The amd64 QEMU listing test had mistaken a displaced LEA for a missing
immediate. Check the operand and original bit pattern. The 386 ABI0 home
test exposed a high half read from the next argument that an arithmetic
producer had masked. Differential execution and listing tests detected
all 15 planted faults across division, FP predicates, entry stores,
reloads, symbolic branches and live shifts. Provider-free builds exposed
tests that assumed a foreign call provider. Tagged crypto now has a
separate interpreter oracle for the lane and state transitions.

## 2026-12-15 — Signaling NaNs in scalar math

The review found binary64 recipes including FSin and FLog can pass a
signaling NaN through. Comparing two consumers of one recipe cannot
settle its contract. A final subtraction of positive zero adds work to
every path and can interact with flush-to-zero. Quieting on a NaN path
or allowing pass-through remains an open choice. Preserve behavior
until decided. Randomized error checks do not establish a universal
ulp bound.

## 2026-12-15 — One representation for primitive floating-point operations

Retire the 14 duplicate intrinsic declarations. The primitive IR already
represents these operations and supports deferred contraction. Keeping
both encodings duplicated decoding, validation and source analysis.
Keep portable recipes and sign operations as intrinsics. Declare crypto
IDs in both builds so tools can validate and inspect the same program.
Gate code generation on the build tag and CPU policy. Range tests reject
unused and retired IDs, and untagged lowering tests check the error.

## 2026-12-15 — Stack-area initialization on entry loops

The vector legalizer mapped the first segment back to instruction zero.
An incoming edge to its label therefore ran the stack clears again,
including for scalar programs using FMin or forced SSA. Splitting off
the clears only when an edge targets a leading label keeps entry loops
legal and leaves other listings unchanged. Entry parameters already
exclude incoming edges. A two-iteration test uses an external toggle
so the old compiler returns zero instead of hanging on the area counter.

The supplied entry matrix passed all 64 native arm64 and emulated amd64
cases. Forced SSA and Online scenariofuzz completed. Across six targets
the targeted listing probe changed 78 of 192 rows, all parameterless
entry loops taking the legalizer. The 578,856 scenario rows and 81,000
generated rows retained their listings.

Fixed dispatch fragments missed truncated division and store immediates
and a non-constant operand in a nested FP test. Varying the upper half
and using the input sign bit caught all three independent mutations
against irinterp. Crypto ID validation now runs without the build tag.
Use the existing unsupportedError for unavailable lowering so the error
still matches ErrUnsupported without blaming the execution platform.

Rejecting incoming edges in validation would reject legal parameterless
loops. The compiler owns the initialization and therefore separates it
from the original labels. The first execution test missed switch, alias,
Other and raw jump faults. The extended differential matrix kills all
four mutations. The fault-edge check inspects the graph without a signal.
The neighbouring division, high-half store and nested comparison faults
are covered by execution tests. Short allocation profiles did not isolate
the cause of the remaining optimized SHA-256 Prepare difference.

## 2026-12-15 — Stack-area entry regression coverage

The branch-only scenario missed reinitialization when a different edge
returned to the first label. Builder.Jump can populate a branch's Other
edge, so replace a dedicated switch in a cloned program to exercise a
true TermJump. A separate pinned lap counter bounds wrong-code runs.
Omitting jump, switch, Other or alias handling now fails execution.
A TermAccess can target entry only via its fault edge. Validate the
fault table and test the split directly without generating a signal.

## 2026-12-15 — ARM64 optimized indexed loads for comparison loops

The optimized tier marks naturally scaled register addresses for the
existing adjacent-use folder. Use its single-use check and ordinary
load encoder so that LDR W, LDRSW, LDR X, LDR S and LDR D share the
same register lifetime and extension rules. Keep the separate signed
index path. A constant multiplied by four or eight cannot be used as
a byte displacement directly. Leave such indices, rewritten accesses,
TermAccess blocks and Harden to their current lowering.

The new listing tests fail on ca4e266. Execution tests use a nonzero
index and 40 live FP inputs under a 1 KiB stack budget. Removing the
single-use guard reproduced a compiler panic in the reuse case. Encoding
scale one instead of four gave wrong integer and FP results. Dropping
LDRSW zero-extended the negative word. The focused tests passed under
-race and combined nyanjit_alloc_check and nyanjit_scratch_poison.
The root, compile, compile/scenariofuzz and builder suites passed.

SQLite 3.54.1 lost 196 ADDs, gained 12 alignment NOPs and used 64
additional bytes between 16-byte-aligned functions. Net .text savings
were 672 bytes. sqlite3VdbeExec lost 57 ADDs and three NOPs (240 bytes).
The prototype and final compiler produced identical SQLite and scalar
count objects. On CPU 5 the prototype reduced SQLite size-80 CPU time
by 0.36% (nine rotated pairs, output identical to GCC). Indexed loads
alone reduced scalar count time from 0.4977 to 0.4736 ns/element.
The 0.2776 ns/element result also required the experimental FCMP+CINC
sequence. That sequence is outside this change. It retains quiet FCMP
for all six C predicates, so qNaN exception behavior for relational
tests differs from GCC's FCMPE.

On core 5 with GOMAXPROCS=1, 14 alternating pairs of optimized Lower
took 7.02% less time on two word loads, 14.76% less on 64 doubleword
loads and 10.08% / 10.34% less on 40 binary32 / binary64 inputs.
Allocations stayed at ten. Jitbench compile median paired changes
ranged from -0.34% (baseline tiny) to +0.49% (optimized chain1000).
End-to-end nyancc compilation of SQLite cost 0.58% more CPU time in
14 pairs and 0.40% more in 16 reverse-order pairs with a freshly
rebuilt control (paired interquartile range -0.67% to +1.41%).
Treat this as a possible small cost. It does not establish a general
compile speedup. Only the four optimized arm64 indexed programs changed
among 96 byte and listing comparisons across six architectures and two
tiers. The final version passed 24,000 randomized executions with
address reuse against the interpreter, plus both FP pressure cases.

## 2026-12-15 — Constant indices in ARM64 scaled loads

The listing fallback test ruled out a scaled register load but allowed
an unscaled byte displacement. The Builder also folds the constant
before this lowering rule sees it. TestARM64IndexedLoadRun/constant
uses raw OpAddScaled with indices 3 and 5 for 64- and 32-bit loads,
respectively. Compare both tiers with irinterp. Removing only the
constant-index guard in foldsIntoNext changed the optimized result
from 0x101010103031303 to 0x11010000000000. Baseline stayed correct.

## 2026-12-15 — Optimized ARM64 checked word arithmetic

The materialized Builder.Overflow predicate has ordinary integer
operations. Recognize the adjacent XOR, XOR, AND, zero comparison with
overflowLeaf and require dead intermediates and an uninterrupted
physical sequence. Mark the actual Add/Sub for NZCV and use CSET VS
(or VC for the inverse). A single-use 64-bit arithmetic right shift
can feed CMP directly. A plain STR can precede the returned CSET when
it reads neither a displaced boolean nor its cast. The returned bit
survives unsigned casts. Shared intermediates, other flag writers,
Harden and the baseline tier retain their ordinary paths.

For a three-block decision with a single comparison and only two
register return moves, use CSEL. Keep both moves' input registers live
at the decision. Exclude effects, compound predicates, stubs, async
scopes and checkpoints. This is a size and unpredictable-branch win
with a real latency cost on a predictable recurrence.

checked_word.c with nyancc -std=gnu23 -fgnuc-version=1.0.0 -c against
ca4e266, excluding alignment. The current frontend branches directly
for use_product. Its older materialized form used ten instructions.

| Function | Control | Trial | GCC -O2 | Clang 18 -O2 |
| --- | ---: | ---: | ---: | ---: |
| add | 10 | 5 | 5 | 6 |
| sub | 10 | 5 | 5 | 6 |
| mul | 9 | 7 | 7 | 8 |
| use_product | 9 | 5 | 8 | 5 |

Core 5, process CPU ns/call, shared heavy.lock. The original driver
ran 50 million calls per process, 20 rotated samples. Both integers
matched for all builds. The remaining probes used 30 million calls
and ten rotated and reversed samples. Paired changes use median ratios.

| Workload | Control | Trial | GCC | Clang | Change |
| --- | ---: | ---: | ---: | ---: | ---: |
| Dependent mul | 1.9437 | 1.9458 | 1.9425 | 1.9294 | +0.07% |
| Same address add | 1.6686 | 1.7240 | 1.7243 | 1.7060 | +3.3% |
| Same address sub | 1.6173 | 1.7227 | 1.7219 | 1.5808 | +6.5% |
| 256 addresses add | 0.6024 | 0.5147 | 0.5147 | 0.5148 | -14.6% |
| 256 addresses sub | 0.6426 | 0.5142 | 0.6428 | 0.6427 | -20.0% |
| Predictable use_product recurrence | 0.9321 | 1.8098 | 0.8892 | 1.8075 | +93.8% |
| Mixed overflow use_product | 3.0041 | 1.6698 | 3.5990 | 1.6753 | -44.4% |

Independent probes include driver loop costs. The recurrence and
mixed probes differ in dependency and predictability. A hand-coded
shifted CMP with a branch took 0.8401 and 3.6039 ns respectively.
Materializing CSET before STR and copying to X0 took 1.7208 / 1.7174
ns on same-address add/sub, leaving most of the slowdown.

The int128 C oracle checked overflow, stores and fallback values on
100,169 inputs. Native differential tests cover edge values against
irinterp, including shared XOR/ASR, clobbered flags, compound tests
and a store on only one arm. Root, compile, compile/scenariofuzz,
builder, backend/target, backend/target/arm64 and backend/machine
passed. The focused race and combined allocation-check/scratch-poison
runs passed. The approved CMP row is the only FORMS change.

Standard SQLite 3.54.1 disables these builtins. sqlite3VdbeExec was
byte-identical (37,808 bytes, 1,409 SP-based accesses). One ASR in
sqlite3VdbeMemSetStr disappeared and object text including alignment
fell by 16 bytes. The verified seven-set size-80 output matched GCC.
The reload at object offset 0x6760c is a join for helper returns and
arithmetic paths. The helper calls receive the address of [sp,#32].
The preceding STR alone cannot justify removal. Another slot at
[sp,#1072] had 115 static loads and five stores, often feeding a
stride-56 MADD. An isolated trial giving loop dispatch Vars the last
callee-saved GP register increased SP-based accesses to 1,602 and
slowed size-80 CPU time from 3.5962 to 3.6399 s (eight alternating
pairs, +1.20% paired). Reject this change.

## 2026-12-15 — ARM64 checked returns under review

The section above describes the original trial. Automatic CSEL on
return diamonds is now disabled in production. Only an unexported
test hook can enable it. The branch and explicit Select forms can
produce the same bytes as the earlier latency and throughput controls.
A single static decision cannot distinguish these callers. Keep the
flag and store changes independent of return selection.

The previous tests missed three faulty rewrites. Both positions of a
live shifted arm now need the ASR result. Short-circuit AND and OR can
leave an earlier jump into a removed arm, so inspect the listing before
execution. XOR of a materialized overflow bit after STR must survive
the return move optimization. Each corresponding single-guard deletion
failed in the new tests. Untouched code passed all three cases.

## 2026-12-15 — Independent return selection and switch thresholds

The approved PreferSelectReturns hint replaces the private test hook.
Checking a three-block return after allocation keeps the two inputs in
registers and leaves side effects, short-circuit predicates and live
shifts intact. Limit it to the optimized arm64 engine without Harden.
A case count cannot predict whether an individual branch is predictable.
The same checked product produces 36 bytes by default and 20 with the
hint. On 4,000 generated programs at both tiers the two settings matched
their separate controls, with 192,000 correct native calls per setting.

Jump tables count reachable runs. A result table counts addressable
indices, including holes and repeated labels. Keep these thresholds
independent. Both pipelines share the jump density check. The engine
can convert a whole entry switch to a clamped scalar load before
liveness. Check all arms before replacing anything. The existing literal
address and data encoders handle the private table on all six targets.
The SSA fallback retains the normal jump or tree decision.

For arm64 external functions returning word constants from three cases,
tree, jump and value versions were 60, 76 and 64 bytes. At seven cases
they were 132, 124 and 96 bytes. A lookup introduces a memory read and
requires readable code. Keep it opt-in. Both default and crypto builds
matched all 48,238 arm64 scenario listings with the options unset.

At 16,384 alternating indices with two 64-bit values, each result table
occupied about 131 KB including code, against 66 KB for a jump table.
Repeated destinations can make a result lookup expensive in space.
A race-enabled shared-target stress run matched both expected outputs
on all six targets. The checked-product variants with an inverted
condition reproduced the earlier timed bytes. In that experiment
selection cost 93.8% on a predictable recurrence and saved 44.4% on
mixed input. This is why the default still branches.

Reject MaxSelectCases. Counting arms does not tell whether a two-way
return is predictable. PreferSelectReturns expresses the caller's choice
without coupling it to either switch strategy.

## 2026-12-15 — Private value-table symbol index

A zero index worked only while the rewrite rejected every symbol.
Removing that guard alone made an entry store to cell redirect the
lookup to cell too. Both tiers returned 5 for index zero instead of
100. The runtime test now clears the interpreter's write before each
native call so a dropped store also fails.

Use the next free symbol slot. The empty private name still distinguishes
the table from relocations. External references to the embedded math
table must keep ordinary lowering because both tables would use the
same base. Keep the conservative call exclusion and test that opting
in leaves the call and dispatch listing unchanged. This does not prove
the exclusion is necessary for every call.

## 2026-12-15 — Private value-table indexed loads

The synthesized final address has one user, the clamped return load.
Limit the exception to that pair instead of allowing arbitrary constant
bases. Both arm64 tiers removed one ADD for each of 7,353 changed rows
in the generated comparison. All 289,428 default listing rows matched.

The amd64 size estimate initially charged an extra displacement byte
for the index scale. The baseline tests caught the encoding mismatch.
The 386 encoder can load a 64-bit table value directly into XMM.
Loong64 saves an instruction only at byte width and ppc64le supports
the shorter indexed sequence through 32 bits. Keep riscv64 unchanged.
The listing tests failed with the scale forced to one or the clamped
index bypassed. Alignment can absorb the code saving.

The symbol reproducer caught the incorrect base through both execution
tiers when the old guard was removed. Listing controls pin call and math
fallbacks. The indexed-load listing tests catch wrong scales and missing
clamps, and the execution matrix checks the loaded values.

## 2026-12-15 — SQLite arm64 loop state and area initialization

Used a private snapshot of the concurrently changing frontend and
matched it to NyanJIT 92c2f26. The original native artifact is a
separate control. On core 8 with seven size-80 sets, six rotations
and full GCC output parity, pairing area clears cut median CPU from
3.5012 to 3.4579 seconds, wall from 3.4950 to 3.4525. A second round
gave 3.5036 to 3.4590 CPU. One user-mode counter pass showed 61.325B
to 60.971B instructions and 13.279B to 13.129B cycles. Object text
fell by 10,792 bytes. Six C compile samples per build overlapped
(1.5920 vs 1.5955 seconds median wall). Layout can affect timing.

Use the existing pair-offset check and count exactly the same pairs
in the prologue reservation, final offset and emission. The frame
record and area bridge are outside the cleared region. Keep scalar
stores for the tail and hardening. VdbeExec used 31 pairs and 62
singles in place of 124 singles. The listing test covers the offset
limit and odd tails, while execution checks entry and back edges.

BtreeIndexMoveto has no StackAreas in the sealed input. The callback
and key are Vars 4 and 1. Column's index is Var 27, loaded from the
opcode, unlike the serial type in area 3. Smaller callback and
cold-call loops kept the state in registers. Giving the final call
reserve to Vars saved four static SP references in the search but
added 205 to VdbeExec and increased CPU time 1.9%. Doubling loop read
weights was also slower. Relaxing two-way call joins missed the hot
reloads. Hoisting the reciprocal removed eight loop instructions but
grew the frame and had overlapping timings. Hoisting the table address
separately grew text and also failed to improve runtime. Retain none
of these allocation changes.

GNU as confirmed 0x7862c820 for LDRH W0, [X1, W2, SXTW].
The optimized tier folds the signed byte offset into this load at
two B-tree sites and in FpDecode. Keep ordinary lowering for other
halfword scales, big endian, address reuse and hardening. Listings
cover those guards. Native tests include negative offsets with
nonzero upper bits. In the combined rotation, CPU medians were
3.4980 s control, 3.4810 halfword, 3.4612 pairs, 3.4375 both and
2.5741 GCC. Wall fell from 3.4920 to 3.4315. Halfword alone overlapped
control. The combined range was below pairs alone. Both retired
60.887B instructions in one counter pass. All seven sets matched
the complete 51,265,660-byte GCC output before timing.

Claude reviewed both changes and found no required fixes. The review
checked clear coverage across stack layouts and fault addresses at
guard pages. Following the review, the native halfword test also
reads odd byte offsets and computes the expected value from bytes.

## 2026-12-16 — SQLite arm64 register sharing across switch cases

Both vdbeSorterCompareReal and sqlite3VdbeExec requested direct
PC-relative C calls. Lower used the shared engine at d9f69da because
lowerSSA rejects that option. The SSA promotion thresholds therefore
played no role. resolveVars forwarded the sorter's temporary already.
When a second Var took the same value, setVar wrote the old home
before both decoded words moved to FP argument registers.

Suppressing every such dead write cut 60M retired instructions but
increased median cycles from 12.051B to 12.130B. Limit suppression to
a next use by CallC in a return block without Go calls or checkpoints.
This removes the two sorter stores without extending a live range.
Treating hoisted home stores as clean on fallthrough also lost time.

Under pressure with SkipDeadVarInitializers, ignore dead entry
definitions when computing pin spans after part liveness. Suppress
register hints for those Sets too. Removing the guard made the native
counter test return 162 instead of 151. For wide switches inside loops
compare the actual blocks each general register owner needs. Keep
contiguous spans for loop swaps and as fallback above a 2 MiB temporary
bitmap. Without the precise masks the disjoint-case test saved nine
registers. No change to the call reserve.

The private frontend snapshot included decoder output and append
forwarding. All variants matched the 51,265,660-byte GCC verification
output for seven size-80 sets. Six core 8 rotations gave CPU medians
of 3.1843 s control, 3.1819 s sharing, 3.1682 s combined and 2.5749 s
GCC. Combined user cycles fell from 12.0584B to 11.9957B and retired
instructions from 57.5422B to 57.4614B. The simpler span change plus
sorter fold retired fewer instructions at 57.3671B but used 12.0069B
cycles. Individual effects are small and ranges overlap. VdbeExec
static SP references fell from 1,084 to 980, including 70 fewer stores.
Samples on SP loads and stores fell from 5,097 of 63,636 to 3,853 of
62,742 in that function. This includes locals and frame traffic.

Only 35 of 938 SQLite areas screened as direct disjoint reads and
writes. These include three volatile locals in Kahan summation.
Ordinary and volatile field probes serialized to identical sealed IR.
Confinement alone cannot justify eliminating these accesses.

An independent six-run confirmation measured 12.0463B to 11.9774B
cycles, 57.5426B to 57.4622B instructions and median CPU 3.1833 s
to 3.1707 s versus GCC 2.5738 s. Median compile wall time was 1.5965 s
to 1.5915 s with overlapping ranges. The combined copy passed compile,
scenariofuzz, focused race and allocation checks, scratch poisoning
and compile vet.

## 2026-12-16 — ARM64 checked product branches and loop pin costs

The optimized, unhardened engine can use the shifted CMP form for a
single EQ or NE branch, including negation. Check physical adjacency,
the final IR definition, both edge argument lists and live-out bits.
Mark flag writes explicitly when moving CMP before the terminator scan.
Reversing the operands is safe for equality. Ordered and compound
predicates keep the separate shift. With the hook removed both positive
listing cases failed. The runtime cases compare results and stores with
the interpreter. The SQLite helper lost one instruction (14 to 13).
Its zero bypass skips the first product, so the later MUL remains.

For loop pins, count the incoming and outgoing parts separately on
boundary edges where each is live. Charge excess edges conservatively
after 32. Reverse traversal within each innermost interval marks blocks
that can return to its header. Discount exit-only blocks by one depth,
and omit dead writes except on wide switches where scanning successors
for every part would be expensive. Reuse the edge weight buffer for
the traversal. Other targets, baseline and Harden retain the original
pricing. X28 stays reserved.

The scratch replay in codex-20261212/pair16 checked all three sealed
inputs against nyancc's captures. The original object matched bc89d8780a03
and the linked .text matched bench-liveaudit. On core 5 with the shared
lock, Linux ARM64 size 80, seven sets, eight rotated and reversed rounds
using driver.o, median CPU seconds and user PMU counts in billions were

| Build | CPU s | Cycles | Instructions | Memory accesses |
| --- | ---: | ---: | ---: | ---: |
| Original | 3.14837 | 11.8523 | 57.3709 | 20.8067 |
| Branch fold | 3.14879 | 11.8486 | 57.3565 | 20.8155 |
| Fold and forced X23 | 3.14546 | 11.8428 | 57.3274 | 20.7454 |
| Fold and general loop costs | 3.13596 | 11.8003 | 57.2790 | 20.8276 |

Swapping the global pin order alone gave X23 back to rc inside the
loop. Keeping Var 5 there instead saved about 70M memory accesses but
won only 5/8 against the fold, and 3/10 with the nyancc-built driver.
The general policy chose Var 15 in that loop and left Var 5 in memory.
It won 8/8 against the fold across SQLite, despite more memory accesses.
The gated implementation reproduced the prototype object byte for byte.
A second eight rounds gave original to combined CPU 3.14374 to 3.13836 s
(7/8, paired median saving 8.95 ms), cycles 11.8429B to 11.8189B,
instructions 57.3713B to 57.2782B and memory accesses 20.8081B to
20.8223B. Fold alone took 3.15801 s and won 3/8 in that run. Its
instruction saving did not translate into a reliable timing gain.
All variants matched GCC output and passed 4096 hits, 4096 misses and
10169 signed products including 5070 overflows. Focused race tests and
the full compile package passed on the combined implementation.

Claude's review found no required code fixes and identified a gap in
coverage of the last-record guard. A Set can assign the shift to a Var
without emitting a move. The branch-set case reads that Var on both
paths. Removing v+1 != blk.end folded the ASR into CMP and returned 1
instead of 0 for inputs (1, 1). Both listing and execution tests caught
the fault. Keep the fold for code size and instruction count.

## 2026-12-16 — ARM64 cold call pin liveness

On optimized, unhardened ARM64, walk each cold call block backwards
before resolveVars converts Gets to copies. Seed with the union of
successor live-ins. Gets generate and Sets kill individual Var parts.
Map every live owner to its pin, including parts that share a register.
CallC has no third operand, so its record can hold the GP mask without
growing the engine. Intersect once with the clobbered pins and use the
same set for saves and restores. Leave argument moves and snapshots
to the ordinary value allocator. Retain the full mask for missing or
multiword liveness and fault handling. This bounds the cost without
adding multiword scratch or changing which functions use coldCalls.

The cold16/replay baseline at 9e1d9e1 matched nyancc's choicebase.o
SHA256 305988942ed2 and the sealed sqlite3FpDecode input. The first
conversion call keeps X9 and the other two keep X9, X14 and X15.
Removing 17 of 24 save pairs reduced the frame from 176 to 128 bytes
and the function from 1560 to 1400 bytes. SQLite .text fell from
1024112 to 1017008 bytes. All 25600 formatting lines matched the
baseline and both size-80 outputs matched GCC.

Two eight-pair runs alternated the binaries on core 5 under heavy.lock
with driver.o and the seven SQLite sets, reversing the initial order
for confirmation. CPU medians went from 3.12615 to 3.11793 s and
3.13113 to 3.12417 s. The trial won all 16 pairs, with paired median
savings of 8.35 and 8.19 ms. Confirmation user PMU medians went from
11.7813B to 11.7517B cycles, 57.2033B to 56.9546B instructions and
20.7596B to 20.5259B memory accesses. These are whole-object effects,
including other cold callers and layout changes.

Eight alternating build pairs took 1.6604 to 1.6552 s median wall
time for SQLite object generation. Lower and Template for the sealed
function took 160.78 to 159.98 microseconds per iteration (4000 per
sample), with 501 allocations unchanged and 110002 to 109234 bytes.
Treat compile time as flat. Focused allocator-check and race runs passed.
The compile, scenariofuzz and varfuzz suites passed. The sealed function
kept eight ordered frame rows and return column 30. Its CFA offset
followed the smaller frame and its last row moved from 1548 to 1388.

## 2026-12-17 — ARM64 guarded countdown layout trial

Scratch patch layout17/countdown.patch targets the optimized shared
engine after allocation, before alignment. Preserve the signed entry
guard. A positive 64-bit counter decremented by one is nonnegative,
so SUBS and B.NE can return to the body. Place the decrement after the
straight arm and move the other arm after the loop exit branch. Reject
outside entries, unknown writes, calls and changes to the counter.
Keep the trial separate from the pending cold-call work.

The replay reproduced the cold-call baseline object 48dfe1f2d259.
Core 5, size 80, seven SQLite sets, twelve balanced rounds with user PMU
counters. Median CPU seconds were 3.12837 original, 3.12278 rotation
alone and 3.11839 combined. The combined layout won 10/12 against
each, with median paired savings of 8.49 and 2.81 ms respectively.
Original to combined retired instructions fell from 56.955B to 56.628B,
branches from 9.979B to 9.762B and mispredictions from 53.93M to 52.70M.
These are whole-run counts. substrFunc grew from 864 to 876 bytes,
with the same 96-byte frame and 31 static SP references. Alignment
and placement can affect other functions.

The compact version rewrites from the end using label scratch and
produced the identical combined object. Six alternating compile pairs
gave 43.12 to 43.84 microseconds per sealed substrFunc Lower and
Template, both 37 allocations and 10592 bytes, and 1.63535 to 1.63826 s
for the full SQLite build. The allocating prototype took 40 allocations.
All three layouts matched GCC size-80 output and 13824 text and blob
cases. Signed zero-trip, malformed and multibyte inputs, side entries,
counter writes and table edges were covered. Focused race and allocation
checks plus compile, scenariofuzz and varfuzz passed.

## 2026-12-17 — ARM64 countdown tails and shared cold-call owners

The new liveFirst case in TestColdCallPartMasks catches a dead later
owner clearing a live X12 mask (M3). Cold-call emission is unchanged.

In scratch layout18, pin the compare register with a sentinel scan and
a selection test, check two and three loops in sequence and reject hot
latch padding. F10 fails two tests, F4 both sequence subtests and F5
the padding assertion. Both layouts passed 27,000 executions each.
All 3,000 listing pairs were explained by 3,507 duplicated latches,
branch offsets, alignment and randomized constant blinding.

Replacing the long arm's rejoin with SUBS and B.NE reversed the shared
latch regressions. Over 36 rotated core-5 rounds the 50% random split
went from +21.8% to -5.4% versus the original scan, random bytes from
+8.5% to -7.7%, and mixed UTF-8 from +31.3% to -3.7%. One six-round
text sample was +3.0%. All eight pooled medians improved.

SQLite size 80 paired CPU fell 0.25% versus base and 0.26% versus
rotation alone (11/12 wins each). Instructions fell 0.58% versus base.
The two loops added 16 bytes to substrFunc. Isolated compile time rose
2.16% and 512 B with 37 allocations unchanged. Full object build time
rose 0.20%. GCC output and 13,824 UTF-8 cases matched. Both trees passed
compile/... with and without nyanjit_alloc_check and go vet ./compile/.
The countdown changes remain in scratch for review.

## 2026-12-17 — ARM64 early branches to duplicated countdown latches

The layout18 rewrite moved the latch label ahead of the slow arm. An
early conditional branch to that label then looked like a back edge and
aligned the hot decrement. Keep the label on the slow decrement instead.
The straight path falls through, so no new label or special handling in
loop alignment is needed. The new default-alignment test fails on layout18
with three NOPs. F4, F10 and N1-N3 remain caught.

The layout19 scratch trial removed hot padding in 460 of 2,347 default
and 264 of 1,160 32-byte loops. No padded hot latches remain. Across
3,000 listings, 838 branches in 745 programs changed targets and 470
programs shrank by 6,840 bytes total. Hardened comparisons decoded
randomized constants. All 27,000 executions agreed. SQLite object bytes
and the text scan listing were unchanged, so timings were not repeated.

The optimized arm64 shared engine now uses the layout19 rewrite after
allocation. This supersedes the scratch-only status of the earlier trials.

## 2026-12-18 — SQLite sets17b arm64 byte branches and halfword loads

The optimized shared engine now tests bit 7 with TBZ or TBNZ for signed
comparisons of a zero-extended byte against 128. The proof follows local
32-bit casts and extensions that preserve the byte. An extension from
8 bits can make the value negative and must stop the search.

We measured SQLite speedtest1 size 80 across seven sets on core 5 using
the same GCC driver within each rotated comparison. The byte trial used
a fresh matched pair after a frontend change. The sealed TableMoveto
input stayed identical. GCC output and 13,824 UTF cases matched. Median
paired CPU time fell 0.33% in eight rounds. In the independent repeat,
CPU fell 0.37% (9/12 wins) and retired instructions fell 0.071% (12/12).
Memory accesses rose 0.26% in all 12 pairs. The 32 compare/branch
replacements in 12 functions added no loads, stores or stack traffic.
The cause remains unexplained. The totals cover the whole workload.

The existing suite missed all three planted byte faults. Both the new
listing checks and native execution tests caught acceptance of an 8-bit
sign extension (B1), reversed branch polarity (B2) and acceptance of
a halfword (B3). Execution checks both tiers against Go, including a
signed side store before the branch and the original value on both exits.

The optimized arm64 engine also folds a single-use scale-2 address into
LDRH or LDRSH with an X index shifted left by one. This removes one ADD
at each of 12 SQLite sites. We landed it as an instruction cleanup.
CPU fell 0.24% in the first eight pairs and 0.12% in replication (7/12
wins), too small to establish a speedup. Retired instructions fell
0.023%. The initial full compile slowdown did not recur in eight
rotated pairs. Parser allocations stayed at 615. GCC output matched
on the seven sets, UTF cases and 1,211 lines of parser probes.

The listing tests fail without the fold for unsigned, signed W and
signed X results. They require separate ADDs for shared addresses,
stores, big-endian loads, signed W indices and scale 4. Native execution
covers negative and large indices. The public optimized listing missed
the scale-4 mutation (I1) because Lower could retry with SSA. Calling
lowerBaseline directly exposed the unsupported encoding.

We rejected reduce. Its backward scan of up to 64 records changed only
yy_reduce and CPU rose 0.041% (2/8 wins). The combined experiment (both)
added only that change to idx, with no convincing incremental benefit.
We also rejected clamp. It widened a shared compare in place, missed
readers outside the three operand fields and changed 177 functions.
Despite 0.71% fewer retired instructions and 393,252 passing reference
checks per binary, CPU was flat and the direct probe slowed 2.99%.

## 2026-12-18 — Shifted arithmetic for arm64 strides

The optimized engine factors suitable 64-bit strides into two X-register operations using reserved X16. A negative partial product handles 24 and 56 without materializing a multiplier. Keep the existing paths for narrow inputs, hardening, baseline, signed indexing and X16 source conflicts. The encoder rejects shifted W SUB.

The stride18b SQLite size-80 replay matched the linked diagnostic. Ordinary and padded layouts saved 19.012 and 14.040 ms paired CPU (11/12 and 10/12 wins). Separate cycles fell 0.452% and 0.500% with essentially unchanged instruction counts. Factor, encoding, listing and native tests cover overflow, shared operands and fallback.

## 2026-12-18 — Open record-only arm64 frames around cold C calls

Use the reviewed shrink18d version. Keep gateway and managed entries unchanged. Restrict placement to small acyclic external bodies with a call-free return, no other stack users and at most one call per path. The frame table tracks both sides of the call. Pass the spare buffer explicitly through epilogue inlining and countdown growth. A fixture forces reallocation and catches input corruption otherwise hidden by the loop cost guard.

SQLite saved about 10 and 18 ms across two layouts with mixed PMU results. Reusing existing storage avoided the extra allocation. Warm compile time in the reuse trial increased 1.01%. These observations are workload-specific.

## 2026-12-18 — Direct arm64 tail symbols in frame metadata

A direct tail immediate is a symbol index plus one. Treating it as a frame size produced out-of-order unwind rows for large indices. Both variants of the 600-symbol regression failed on the old walker. With leaf elision the checked build also detected a spurious lost LR when the checker correction alone was removed. This fix changes no instructions.

## 2026-12-18 — Frameless arm64 scalar leaf tails

Redirect unconditional exits after the allocator completes argument moves. Keep ordinary returns and reject other frame users, including saved registers, fault handling and stack arguments. The native Linux test links the direct branch and generated sink together and binds a foreign C caller. A wrong move during argument swapping passed the listing tests and failed all three native cases. The strict scalar SQLite trial saved 6.772 and 28.472 ms paired CPU across layouts with substantial layout sensitivity. No void result convention was introduced.

Profile-driven placement stays experimental. The chains18d trial saved 78.637 and 96.526 ms across layouts but increased object replay time by 4.289%. It used workload counts and skipped wrapped bodies. A reusable design needs a versioned match to the pre-layout graph and a default path for missing or stale data. Pin and join changes, clamp widening, cache rewrites and two-word symbol slots remain excluded. Experimental combined frontend timings do not describe the shipped backend.

## 2026-12-20 — Allocator ABI validation

Online now rejects a fixed register that conflicts with a call argument, first call result or first return use. Matching constraints remain valid. Both allocators require a use at a position marked Returns, including when the layout has no result. An ordinary exit without a result can use an unmarked position. Online still omits dominance analysis.

Before the fix, TestAllocatorsRejectInvalidFunctions accepted six malformed cases with Online and rejected all six with Batch. TestVerifyCatchesFaults now replays an ordinary exit as a required return to check the verifier independently of allocator validation.

## 2026-12-20 — Share instruction operand remapping

Identity forwarding, variable promotion and cross-block threading now remap owned instruction operands through one helper. Validated instructions with nonempty Args store all inputs there. For other instructions InputsInto supplies the number of fixed operands. Scope entry during promotion still filters captures first. Compact math rows keep their decoded arity and vector legalization retains its lane mapping.

A direct pass test exposed two gaps that ordinary lowering tests missed because checkpoint programs use the shared engine. Promotion kept the old Get ID in CheckpointStart after removing that Get. Threading indexed label -1 for Resume. Resume consumes Args and has no outgoing edge. Only returns and branches read the Result field. TestCheckpointContexts/remap checks repeated operands, promotion, borrowed and owned threading, and source preservation.

Review found that vector legalization still read a tail call's ignored Result as an instruction ID. After promotion removed a final Get, TestPromoteSnapshot/tail_argument reproduced an index 4 panic with three instructions left. Legalization now remaps Result only for branches and returns. The test forces both passes and checks the actual tail arguments.

## 2026-12-20 — Separate Var-part liveness from pinning scratch

Keep partIn limited to live-in words. Pass the definition masks explicitly through pin selection and reuse their storage for local first reads only after pin selection finishes. resetPartLiveness reserves both halves together so the allocator needs no extra retained slice or allocation. The first-read view relies on that reserved capacity.

TestBaselineDeadPartsOnEdges checks the transition for calls and late entries, including read-before-write order and reuse from three words per block down to one. Against 24080c2, the loop fixture with 4, 63, 64, 65, 127, 128, 129 and 5 Vars produced identical bytes across all six targets at both tiers (96 comparisons). ARM64 Lower stayed at 13 allocations per run in all 16 cases.

Review exposed an existing late-entry panic on 24080c2 and in the refactor. A later predecessor can query first reads when checkpoint operations or Go calls have disabled part liveness. TestBaselineDeadPartsOnEdges/skipped_liveness caught a nil mask on a fresh allocator and a stale false bit after reuse. partReadFirst now conservatively returns true when pwords is zero, matching partLiveIn. TestCheckpointPinsNothing/late_entry exercises checkpoint lowering for all six targets. The mask tests also check both slice lengths before and after reuse.

## 2026-12-20 — Generate Stream field permissions from IR

Stream validation now uses a dense table generated from ir.instructionFieldRules by go generate ./ir. This keeps the existing lookup and avoids exporting validator internals across packages. The two block flags became one because Stream already dispatched both through the same opcode check. Stream retains its control-flow checks and fast path for simple arithmetic.

A scratch comparison matched every entry of the previous table after mapping both block flags to cfBlock. TestInstructionRuleInputsMatchPublicInputs detected a deliberately stale file and regeneration reproduced the original bytes.

Review caught a failure when the e2e harness ran the IR test binary outside the package directory. Skip only the source freshness comparison when the test source is absent. The operand parity check still runs. The standalone test passed from the repository root, the IR directory and an empty directory.

The generated file owns the table and checks its opcode count against checkOpcodeEnd at compile time. A generator-only build tag lets external IR tests import compile during regeneration. Normal builds failed as expected with the table removed or its count changed to 112. Regeneration recovered both cases.

## 2026-12-21 — Control-step result operands during legalization

The compiler uses termUsesResult to distinguish branches and returns from terminators whose Result field is ignored. Native mask selection previously counted an ignored jump or tail-call Result as a mask consumer. Check Selector only on switches. Keep the separate IR validator as a reference for the compiler rule.

TestBaselineNativeVectorsReportNative/ignored_result reproduced the difference on 7627379 at both ARM64 tiers. Naming the compare mask in an ignored field grew the jump case from 60 to 164 bytes and the tail-call case from 92 to 196 bytes. The test compares the emitted bytes for both spellings.

## 2026-12-21 — Control segment operand relocation

Reused remapInputs after copying Args into the segment arena. Maintaining
another opcode switch here had left 26 opcode slots with unrelocated inputs
in a direct helper test, including OpCheckpointStart and OpIntrinsic with
borrowed Args. The test uses the generated field rules as an independent
check. It includes operations normally expanded earlier and reserved slots.
No end-to-end miscompile was established.

Against fd11694, compile and ir passed both normally and with
nyanjit_alloc_check plus nyanjit_crypto. Focused forced-SSA and race tests
passed. StackVM listings matched for online, batch and IR on all six targets.

Astra found no correctness or ownership issues. Moved the regression
subtest to the platform-independent cross-block remapping tests so it
also runs outside Linux amd64 and arm64.

## 2026-12-21 — Selector operand validation and reference counts

Shared the IR InputsInto walk between scalar and vector selection. Kept
the explicit scalar opcode allowlist and operation-specific checks because
input shape alone cannot determine target support. Scalar scope exits
still validate their handoff IDs before reachability without increasing
folding reference counts. The new subtest checks entry and exit counts,
repeated operands and the third select input.

Against 245542d, compile and ir passed normally and with nyanjit_alloc_check
and nyanjit_crypto. Focused forced-SSA and race tests passed. StackVM
listings matched in online, batch and IR modes across all six targets.

Astra found no correctness or ownership issues. The arm64 build inlined
the selection closure without copying the full instruction. The compile-time
cost of calling the operand walker for ordinary scalar operations was
not measured.

## 2026-12-21 — Scalar selector operand cost

Measured ten alternating pairs per comparison on arm64 core 5 with
GOMAXPROCS=1. A scratch benchmark reused selection buffers for mixed
Add/Xor/Sub/And chains. Against 245542d, 1be1c7a increased median paired
selection time by 0.98%, 0.25% and 0.22% for 8, 128 and 1024 operations.
All ten pairs slowed at each size. Forced-SSA BenchmarkPrepare/chain
slowed 1.00% (9/10).

Reused the generated field rules after scalar opcode validation and kept
InputsInto for the earlier vector path. Against 1be1c7a selection fell
1.15%, 0.47% and 0.71% respectively (10/10 each, zero steady-state
allocations). Forced-SSA Prepare changed by +0.27% tiny, -0.08% small,
-0.43% chain and -0.79% loops. Only 6/10 loop pairs improved. These are
small effects on this host and do not establish a default-tier speedup.

The generator reproduced the table exactly. Default and tagged compile
and ir suites, focused SSA and race checks and 18 StackVM listing
comparisons passed. The generation-only bootstrap tag omits the table
and is intended solely for the IR generator, which skips selection.

Astra confirmed the paired medians and found no correctness blockers.
Added a direct check of checkInputs against InputsInto for every opcode
and documented the bootstrap restriction beside the table declaration.
Focused default, tagged, race and bootstrap checks passed on main.

## 2026-12-21 — Stream scalar input bounds

Removed the duplicate fixed-operand opcode list at the end of scalar
validation. The recorder checks preceding IDs before calling next. When
the checker owns its values, instruction checks IDs using the generated
rules. Kept operation-specific guards and diagnostics in place.

Compared recorder operand counts with IR inputs for ordinary source
opcodes. Call projections and rewritten intrinsics have distinct recording
rules. A scratch change making OpSelect record two inputs failed this test.
Stream checks against Seal, focused forced-SSA and race runs, default and
tagged compile and ir suites passed. All 18 StackVM listings matched 979e261.

## 2026-12-21 — Reject unspecified call results in checked Streams

Astra identified a pre-existing Stream versus Seal discrepancy while
reviewing the bounds refactor. Checked Streams accepted use of a call
with an explicit zero-result signature through simple arithmetic, recorded
fixed operands and single-segment returns. The last path validates the
result separately from the deferred control step. Direct and second-word
returns, Add, Select and mutable initialization all reproduced on both
arm64 tiers before the fix. The mutation corpus had missed these cases.

Check the sorted no-result IDs on those paths, leaving nil signatures
and unused calls alone. Use the actual call opcode for diagnostics.
Claude reviewed the initial fix in pane %7 and suggested stronger tests.
The final tests include an immutable capture and an engine-independent
Go call on the simple arithmetic path. Mutable initializers and captures
already pass through Set and scope arguments, so no duplicate declaration
check is needed.

Default and tagged compile and ir tests, focused forced-SSA and race
checks passed. The 18 StackVM listings matched the bounds refactor.

## 2026-12-21 — Scope exports consume call results

Claude flagged a difference between Seal and checked Streams. With
OpScopeLeave.Args empty, Seal accepted a no-result call named only in
ScopeExit.Exports. Both Stream tiers rejected it. Selection materializes
exports at the boundary, so check them in validateUnspecifiedCallUses
before the straight-line return. Hidden remains descriptive metadata.

The reproducer failed before the fix with and without an entry label.
Both tiers now agree with Seal, including controls for a hidden no-result
call and an exported ordinary word. Default and tagged compile and ir,
focused forced-SSA and race tests passed. All 18 StackVM listings matched.

## 2026-12-21 — Branch uses and single-segment signatures

Astra found two discrepancies. Seal missed a branch Result naming an
unspecified call when the predicate used another value. Checked Streams
could drop a signature mismatch on an unlabeled single return. Both
reproduced on both arm64 tiers. Check branch and return Results in Seal,
leaving jump and tail call Results ignored. Share the result count and
width checks between control flow and the single return. Replaying the
entire deferred error would also enforce step fields discarded by Seal.

Claude reviewed the changes and found no blockers. Tests check the
offending call index and opcode, nil and explicit empty signatures,
native widths, pairs, labeled and unlabeled returns and ignored Results.
Removing the single-return signature check broke both tiers. Default and
tagged compile and ir tests, focused forced-SSA and race tests passed.
All 18 StackVM listings matched the preceding scope patch.

## 2026-12-21 — Preserve Stream comparison result widths

Review found that folding a 64-bit comparison of sign-extended words to a
32-bit comparison also narrowed the result seen by Stream signature checks.
This affected labeled returns and the new single-segment check. The arm64
probe reproduced rejection of valid 64-bit results and acceptance of an
incorrect 32-bit signature. Keep the original width in the integer compare
record's unused x field. Result consumers and checker copies use that width,
while instruction selection keeps the word comparison without growing bRec.

Covered explicit and inferred results, true word comparisons, labels, pairs
on arm64 and checker ownership. Default and allocation-check plus crypto
compile and IR suites passed, as did focused forced-SSA and race tests.
All 18 StackVM listings matched the preceding patch across six targets.

## 2026-12-21 — Negative literals in materialized word comparisons

Review of the Stream width patch exposed an existing miscompile on riscv64
and loong64. The equality and unsigned forms compare full registers. Dropping
a word's sign extension left a zero-extended operand opposite a negative
64-bit literal. Keep the extension for those literals on targets without a
word compare. Rewriting the literal itself could change another use.

The branch tests and comparison against zero missed this value-producing
case. TestAtomicOperations/word_compare checks both operand orders, equality
and unsigned ordering, returning and atomically storing the 64-bit result.
Before the fix both tiers failed on both affected targets under QEMU. After
the fix the execution test passed on all six targets.

## 2026-12-21 — Validate return fields before dropping control

Segment applies the Program rules to the submitted step. Both recording
and checked streaming used to discard unused fields on a single unlabeled
return during conversion to straight-line code. Apply the existing field
rule before that conversion. This leaves the straight-line result and
parameter conventions unchanged.

A control-flow return could also report a call with no result before the
entry signature mismatch that sealing reported first. Check availability
and record cross-block uses as before, then check the signature and call
results in the same order for both return paths. The focused regression
failed on both issues before these changes and passed with both tiers.

## 2026-12-21 — Expose rejected machine instructions before SSA retry

Replaying the arm64 scale-4 halfword mutation made lowerBaseline fail
while TestARM64HalfwordIndexListing/scale4 passed through Lower. The
encoder reported machine.ErrUnsupportedOperation wrapped in ErrBackendLimit.
Checking only machine.ErrInvalidInstruction would miss this case.

Mark both rejection causes at baselineEncodeError in nyanjit_alloc_check
builds. Lower and both optimized Stream completion paths preserve checked
failures before retry. Earlier lowering refusals and explicit LimitError
values remain eligible for fallback. A global retry count would lose the
cause and make concurrent failures harder to attribute.

The planted fault now fails the public listing test in a checked build
and still retries normally in the default build. An injected arm64
encoder tests both rejections, branch range limits and ErrUnsupported
through Stream.Unit. The full allocation-check plus crypto compiler
suite passed without the mutation.

## 2026-12-22 — Trial encoding and oversized register-clear frames

Review found two gaps. An invalid arm64 sign extension measured by the
trial assembler reached finish as an unclassified backend limit. The
checked build now retains the machine rejection from either the direct
return or the assembler's sticky error across all six sizers. A later
limit cannot overwrite it. Frame-value sizing and late layout also check
for failures, and engine reset clears stale errors. Ordinary refusals
and the default build keep their existing limit classification.

An amd64 AVX register clear with a 1024-byte stack area reproduced a nil
dereference in Lower. The stack-budget retry can re-enter the shared
engine for VZeroUpper and VZeroAll. Only inspect an SSA report if the
retry returned an SSA unit. Keep the original unit otherwise, except
that a checked failure must propagate. TestBaselineEncodeErrorClassification
covers both clears, a real sticky sizing error, a direct error, limits
and reset. Both regressions failed before the changes.

With a planted arm64 SignExtend sizing rejection, public Lower silently
retried before the fix. It now reports machine.ErrInvalidInstruction in
the checked build while the default still succeeds. The scale-4 mutation
also remained visible only in checked builds. Default and tagged compiler
suites and focused allocation-check race tests passed.

Claude's review identified intervening returns that could hide a late
sizing rejection. Check after relaxation before the range scan and at
the allocation and layout boundary for early exits. Keep the first
machine rejection even when later sizing attempts also fail. The concern
that the stack test could pass on the previous code was disproved by
the captured Lower panic at unit.go:134.

## 2026-12-22 — Preserve skipped loop-padding failures on retry

Clearing backEdge in analyzeUses let the checked optimized tier pass
TestLoopAlignmentEmittedTargets on arm64 through SSA. The first failure
was at TierBaseline. The same mutation now fails at TierOptimized with
alignment 16. Report the physical loop that contradicts analysis through
the allocation checker. Invalid input is a different failure class and
can trigger a retry.

The permanent Stream regression clears the flag during frame selection,
after allocation. Before the fix Unit returned success. The checker now
rejects the missing back edge while the ordinary six-target alignment
cases still pass. The check remains disabled in normal builds.

Astra and Claude found no blocking issues. The diagnostic now identifies
the architecture. The mutation failed at arm64/0/16 as expected and the
focused default, checked, checked plus crypto and checked race runs passed.
The direct Lower mutation remains a scratch check.

## 2026-12-22 — Reject late placeholder sizes before encoding

The first size check in finish precedes frame construction. A trial
encoder can still reject a record during layout. In ordinary builds a
synthetic arm64 RET sizing failure with a four-byte placeholder passed
the final byte count and produced a baseline Unit. This demonstrates
an unchecked failure path. No naturally occurring miscompile was found.

Check pending errors before sizing frame values and after relaxation,
before trimming alignment or accepting final PCs. Frame additions,
hardening barriers and CTR rewrites size records for the output. The
literal and table passes choose long forms before measuring them. The
long conditional branch sizes on arm64, loong64, ppc64le and riscv64
are fixed for each form. RISC-V relaxation updates sizes directly.
Neither x86 target requests a long conditional through this loop.
No deliberate trial rejection was found in these late paths.

The regression substitutes an invalid sign extension only for sizing
the epilogue. It checks that the rejected layout never reaches encoding,
that ordinary optimized Streams retry and that checked builds expose the
machine cause. Baseline retains the existing early sizing limit class.

Default and allocation-check plus crypto compiler suites passed, as did
focused branch, alignment and race tests. All 18 StackVM listings matched
53b2657 across six targets and online, batch and IR inputs.

## 2026-12-22 — Preserve invalid instruction errors during sizing

Review superseded the initial choice to classify all ordinary sizing
failures as limits. Both early and late sizing now retain the first
machine rejection and use final encoding's classification. An invalid
instruction remains an internal error, while an unsupported machine
operation retains its cause and ErrBackendLimit. Only checked builds
mark these errors to stop optimized retries. The new assertions failed
against the first patch on both early and late invalid instructions.

The late sizing inventory also includes resolveDeclarationStores, which
sizes memory records after the initial check. The check before
fixFrameValues prevents a pending epilogue error from being attributed
to a frame value. That path already rejected pending errors at the end
of fixFrameValues. Reverting the precheck in a scratch overlay made both
ordinary tiers reach frame-value sizing with an earlier failure, caught
by the new OpReturnAddress test.

## 2026-12-22 — Sizing precedence and baseline IR conformance

The first recorded machine rejection takes precedence over a pending bare
limit. Within one sizing call the direct machine error wins over a sticky
machine error. This is recording order, which can differ from final PC
order. Non-machine sizing refusals retain the generic limit classification.

The Stream regression injects a failure into one engine. The optimized
retry succeeds by calling Lower with a fresh engine. It does not demonstrate
an SSA fallback. Frame-value programs require the shared engine and a
persistent failure there would also fail optimized compilation.

TestConformance ran tier-baseline and tier-baseline-cpu natively on arm64
and under QEMU on amd64, 386, loong64, riscv64 and ppc64le (POWER8 and
POWER10). Across 14 runs there were 41,416 passes, 10 expected baseline
gaps and no failures. The amd64 baseline CPU lacks FMA (two cases).
Both 386 profiles lack FMA and skip two 128-bit result cases each.

The precedence tests caught both mutations, retaining the first bare
limit and reversing the direct and sticky checks. Focused default,
allocation-check plus crypto and allocation-check race tests passed.

## 2026-12-22 — Encoded-size mismatches across optimized retries

A successful trial size can still disagree with final emission. Five
checks reported ErrInvalidFunction alone, so a checked optimized Stream
could retry and hide the disagreement. Mark these errors at the point
where expected and actual lengths differ. Keep ErrInvalidFunction in
both builds and leave unrelated input errors eligible for normal retry.

The regression changes the epilogue size or the jump-table record in
the Stream's engine only. On 6c0eeb8 all six optimized cases returned
success on retry. Baseline reported the disagreement without the checked
marker. The test covers the whole body on arm64, individual records on
riscv64 and ppc64le, and the shared and ppc64le jump-table checks.
Ordinary optimized Streams still recover through a fresh engine. No
naturally occurring mismatch was observed.

Default and allocation-check plus crypto compiler suites passed. Focused
default, checked and checked race runs passed.

## 2026-12-22 — Include sequences in encoded-size diagnostics

Review found a sixth check in encodeSequence. It handles checkpoints,
split prologues and write-barrier calls. The shared diagnostic now says
sequence, since the mismatch need not involve a checkpoint. The invalid
sequence index check remains an ordinary validation error.

Retain ErrInvalidFunction on mismatches so existing callers that classify
errors with errors.Is see the same result. Reclassifying them as internal
errors alone would change ordinary caller behavior beyond the checked-build
diagnostic change. A disagreement on validated input indicates a compiler
bug. The additional checked marker prevents retry from concealing it.

The test wrappers embed concrete targets to retain optional methods,
including RISC-V branch relaxation. They deliberately corrupt only the
Stream's engine. An ordinary optimized retry can therefore succeed in a
fresh engine even for a checkpoint, which cannot lower through SSA.

Before the sequence change, the arm64 test measured 56 bytes against
60 and got an unmarked baseline error and an optimized success. Forcing
the marker on in ordinary builds failed all seven baseline cases.
The corrected patch passed the full default and allocation-check plus
crypto compiler suites and focused checked race tests.

## 2026-12-22 — Share SSA edge register selection

Direct export retries used every register and the target scratch even when
edge sizing and emission excluded Var homes or replaced a workspace scratch.
Filter the private buffer once in target order before all three retry checks.
Take workspace policy from lowering options for standalone Emitters. This
keeps planning consistent. For valid transfers each snapshot uses a distinct
slot source, a scratch save uses a register source, and a register cycle uses
other register sources. These slots fit the export budget, so no change to
the retry decision is expected. Scratch exhaustion is checked earlier, before
block lowering. The tests cover candidate order, exhaustion, dedicated scratch,
saving a borrowed register under pressure and a standalone amd64 branch.
Astra and Claude identified the gap between testing candidate selection and
testing the transfer plan. No miscompile was demonstrated.

Against db7b9d7, all 216 listing hashes matched with SSA requested across six
targets, both stack policies and 18 nonforeign non-SIMD workloads capped at
size 128. Normal and alloc-check plus crypto compile and regalloc tests passed,
as did focused SSA edge race tests. Eight alternating arm64 core 5 pairs of
BenchmarkPrepare (250 ms, one Go processor, SSA requested) gave paired median
time changes of tiny -0.71%, small -0.15%, loops +0.55%, scopes +0.46%,
deep-scopes -1.53%, deep-scope-loops +1.04% and nested-loops -0.06%.
Deep-scope-loops median allocations rose from 17146 to 17151.5 per operation,
but matched at equal iteration counts. Treat this as a consistency change.

## 2026-12-22 — Check entry metadata before Stream fallback

On 54c09a3 the baseline engine rejected late ParameterTypes, but optimized
Streams could discard that error and lower a recording that had already
dropped the field. The recording-only path also accepted it. Extending
TestStreamRejectsLateSignature reproduced both cases with CheckSegments
on and off. Checking only the assembled program cannot recover the field.

Share the later-segment label and entry metadata checks across all three
consumers. Share the checker and recorder coordinate checks separately
to preserve the checker's deferred error order and the baseline engine's
own coordinate diagnostics. The new test checks the Segment error, rule
and index. Normal and alloc-check plus crypto compile and ir suites,
forced-SSA Stream tests and focused race tests passed.

Astra and Claude found no blocker. The revised test requires the second
callback and checks error precedence at Segment for missing labels, late
types and late signatures. All gates passed again after review.

## 2026-12-22 — Check Stream label IDs before allocation and narrowing

Claude found that the recorder and checker grew dense binding tables
before the engine checked the label limit. On b18ff46, Segment at the
optimized tier accepted a binding one past 2^24, with and without
CheckSegments and with SSA requested. Checking only in Unit is too late
to bound that allocation. Both consumers now check before appending.
Keep the existing inclusive bound and negative-label diagnostics. Sparse
IDs within the bound can still require large tables.

The destination audit also found integer truncation. On a 64-bit host,
both tiers using the engine accepted 2^32 as label zero for jumps,
conditional branches and switch cases. Validate before the checker or
engine converts the ID to int32. Recording alone preserves the full ID
for sealing. The tests check valid zero controls, the inclusive upper
bound without allocating a full table, rejection before table growth
and sticky errors. Normal and alloc-check plus crypto compile and ir
suites, forced-SSA Stream tests and focused race tests passed.

## 2026-12-22 — Fault access edge validation

The separate fault access recorder still narrowed destinations to int32.
TestFaultAccessStreams reproduced acceptance of both a continuation and
a handler offset by 2^32 in unchecked baseline on a 64-bit host. Route
both through the ordinary edge recorder so range and argument checks
stay aligned. Normal and checked allocation plus crypto compile and ir
tests passed, as did forced SSA fault stream tests.

## 2026-12-22 — Mutable declarations in recorded Streams

When a mutable Var listing moved from the entry to the return block,
the engine rejected the Set in the first segment. Optimized fallback
released the checker before the second segment and the recorder lost
the declaration boundary. Forced SSA used that recorder directly.
Both accepted the concatenated program. Share the declaration timing
check with the recorder while the segment base is available. The
regression tests check the error at the first segment on baseline and
at the second on optimized, plus early Vars and late immutable captures.

## 2026-12-22 — Explicit Stream destinations

Review exposed an unbound destination that acquired the synthetic
entry label during reconstruction. With only label 0 bound after an
unlabeled entry, jumps, branches and switches to 1 passed optimized
validation on main and in the initial patch. Check the original binding
count during edge processing in the recorder and checker. An explicitly
bound entry remains targetable. The small reproducer also covers the
off-by-one case without allocating the maximum label tables.

Keep the existing inclusive label limit for compatibility. Sparse IDs
can still demand hundreds of megabytes, so document the cost and
recommend dense numbering.

Normal and alloc-check plus crypto compile and ir suites passed, as
did focused forced-SSA and race tests. nyancc TestLocalELFCalls passed
on both tiers for arm64 and amd64. wao still imports the former module
path. With that path restored in scratch, its lower package reported
identical Param and CallSpec build errors on main and the patch.

## 2026-12-22 — Stream edge diagnostic review

The recorder overwrote the first invalid branch destination when both
were invalid. Four regression cases failed before the fix. Return the
first error with the reconstructed step number and the edge role used
by Seal. Require ErrInvalidFunction in the integration tests. The
positive control now targets an explicit entry with the same ID that
fails when the entry is implicit. Normal and tagged compile and ir
suites and focused forced-SSA and race tests passed.

## 2026-12-22 — Stream declarations at first use

The optimized engine could decline an undeclared Get or StackAddress
and let a later segment supply the missing immutable capture or area
when sealing the recording. Forced SSA accepted both directly. Check
the available indices in the recorder's existing instruction loop,
including declarations from the current segment. A capture may still
arrive after scope entry. Mutable Set timing is covered by the listing
check and Seal's verification of the initializing Sets.

The checker also requires each ScopeExit in the segment containing its
Leave, but a recorder-only stream accepted an exit shifted one segment
later with adjusted control coordinates. Check Position against the
segment's instruction interval when copying exits. Keep unchecked
baseline and raw Program validation unchanged. TestStreamCheckSegmentsMatchesSeal
moves each listing independently while retaining valid controls.

## 2026-12-22 — Stream declaration review and failed recording cleanup

The fallback audit covered entry metadata, label bindings and edge
destinations, mutable Var listings, capture reads, stack area listings
and scope exit placement. Unchecked baseline still accepts delayed
exits. Its validation covers engine requirements only. Forced SSA and
checked Streams still differ on markerless exits, as they did before
these changes.

In eager recording, a shallow copy of the segment precedes ownership
of each instruction's payload. A validation error within that loop
left the unvisited suffix pointing into caller storage. Release the
recorder on terminal Segment errors, including nil input. Preserve
the original error for later Segment and Unit calls and keep the
recorder alive on recoverable optimized fallback. Forced SSA tests
reproduced retention for both Get and StackAddress before the fix.

Checking only the final error missed a removed ScopeExit upper bound
because Seal rejected the moved exports later. Checking the first
Segment call caught the mutation under forced SSA with both values of
CheckSegments. Normal and tagged compile and ir suites, focused SSA,
race and Builder checks passed.

## 2026-12-22 — Sparse Stream label storage

Against 9fab19f, a fresh arm64 optimized Stream bound label 2^24,
then failed on an undeclared Get in the next segment. With one Go
processor, cumulative allocation through the first segment was
2,655,057 KiB, peak process RSS 987,280 KiB and the heap delta after
one GC with the target live 531,769 KiB. Guarding label table capacities
at pool return reduced the last figure to 6 KiB but still allocated
the same amount up front. GC may evict pool entries independently.

Keep small gaps dense through 4095. A higher ID beyond the dense
prefix goes into a map when the current segment has too few labels
to fill the gap. Keep subsequent high bindings there until completion.
Checked and optimized paths rebuild contiguous tables in ID order,
reject holes before adding the synthetic entry and preserve scope and
block ownership. Unchecked baseline still resolves sparse edges without
requiring intervening labels. Drop maps on recycling and cap pooled
label buffers at the existing per-buffer limit. The optimized probe
used 9 KiB cumulatively, about 8 MiB peak process RSS and 9 KiB after GC.
These are single-process diagnostic samples, not a general memory bound.

Ten alternating pairs per case on core 5, GOMAXPROCS=1, arm64 Stream
creation through Unit. Median paired time changes on sequential chains
of 2, 64 and 512 blocks were -0.66/-1.07/-2.13% baseline,
+0.78/-0.71/-1.81% checked baseline and +2.43/-0.16/-0.41% optimized.
A second two-block run gave +1.44% optimized. Allocation counts stayed
flat. A first version that mapped a whole reverse-order batch of 8192
aliases nearly doubled optimized time and cost baseline over 17x.
Counting the current batch and keeping dense binding in the caller
reduced the paired changes for that case to +0.12% optimized, -0.46%
baseline and -1.74% checked baseline. This batch test does not model
a large reverse-order layout spread across individual segments.

Normal and allocation-check plus crypto compile and ir suites passed,
along with focused forced-SSA, race, root and Builder tests. Coverage
includes the inclusive maximum, duplicate high labels, completion across
segments, stack analysis and the vector scalarization retry.

## 2026-12-22 — Sparse Stream labels across segments

The map-based overflow cost every later binding a hash insertion once
one far label had started it, in each of the checker, recorder and
engine. Chains of one-label segments bound in reverse ID order measured
+31%, +37% and +17% at 8192 blocks and +63%, +93% and +54% at 65536
blocks (baseline, checked baseline, optimized; six alternating pairs on
core 5, GOMAXPROCS=1). A zigzag of far and near labels matched the
reverse chain.

Replace the map with an overflow list in binding order. A strictly
monotone list cannot repeat a label, so it needs no index until its
direction turns; then a set detects repeats at the Segment that binds
them, as before. Each consumer counts the labels it has bound and drains
the list into its dense table once the highest listed label is below the
dense prefix plus twice that count, which keeps table storage linear in
the labels bound. A valid checked stream therefore always drains at its
last segment, and completion only has to report the lowest hole. The
unchecked engine sorts what remains and binary searches it.

Rejected: draining only at completion, which leaves a reordered large
function in the list; deferring repeat detection to completion, which
would move "bound twice" errors from Segment to Unit; and a bitmap
beyond the dense prefix, which still allocates 2 MiB for the maximum ID.

Instruction counts showed the remaining two-block optimized cost was
executed work, not layout: about 375 more instructions per Stream.
Restoring the base's inline append for the next consecutive label,
calling the overflow helpers only when the list is nonempty, keeping the
unbound scan inline and splitting the engine's label lookup into an
inlinable dense path halved it. Ten alternating pairs then measured
-0.8% to +0.6% on 2-, 64- and 512-block chains in every mode.
Reverse and zigzag chains of 8192 to 65536 blocks ranged from -8.2% to
+3.8% of 9fab19f with no consistent sign. Twelve more pairs of the
65536-block reverse chain gave -2.1%, -1.5% and -0.1%. Allocation counts matched 9fab19f, and the maximum-ID probe
kept about 8 MiB peak RSS and 9 KiB after GC.

Tests now drive reverse, zigzag and block-reversed chains through every
tier and check combination and forced SSA, bounding each table after
every segment. They cover repeats after the list turns, repeats that a
later batch would otherwise cover, undrained lists that the engine
searches, and holes that draining moves into the table. Mutants that
never drain, always drain, skip the turn index, skip the reverse or sort,
drop the sticky overflow rule or skip the vector retry's unbind all fail.
Normal and allocation-check plus crypto compile and ir suites, focused
forced-SSA, race, root and Builder tests passed.

## 2026-12-23 — Sparse Stream labels on real small functions

The jitbench NyanJIT kernels compiled through NewBuilderFor and Lower at
9fab19f and 820b2b2, ten alternating process pairs per kernel and tier
twice on core 5 with GOMAXPROCS=1. Pooled median compile time changes
were +0.95% tiny, +0.51% chain100, +0.55% loop, +0.63% pressure, +0.81%
collatz and +0.25% fp on the baseline tier, and -0.06%, -1.16%, +0.06%,
+1.26%, +0.84% and +0.67% optimized. Single pairs ranged from -5.4% to
+8.2%. Results matched.

Instruction counts per compile, from perf stat at two fixed iteration
counts with GC off, changed by -0.63% to +0.39%, and by +0.90% for the
baseline tiny kernel, which binds no label and whose own repeats differ by
1.5%. The consistent timing shifts of chain100 and optimized pressure
come with +0.03% and +0.13% more instructions, so they are code layout,
not label work. The synthetic two-block cost does not show on these
functions.
