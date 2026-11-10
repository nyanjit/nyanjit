# Flag Models and Code Size Selection

## Summary

Flag reuse and dead-flag rewrites are correct only when every writer, reader and selected encoding is modeled. Encoding-size changes must also update baseline sizing and be assessed per case, not just by aggregate savings.

## Key Facts

- Calls and syscalls kill flag facts even when the source IR has no explicit flag result.
- A MOVZX mask writes no flags; facts must describe the unmasked arithmetic result.
- 386 overflow liveness tracks OF separately from S/Z/C to preserve ADD feeding JO.
- Baseline handwritten sizes must match encoded operand-dependent sizes.
- Size-only public streams cannot be assumed to contain exact flag metadata.

## Details

386's old boolean writer query omitted CallC, CallGo and Syscall. An INC zero fact survived a callee that overwrote flags, so compare elimination reused stale flags after the call. Neither the conformance corpus nor snapshots arranged a reader across that missing writer. `i386.FlagFacts` brings the precise model into the stream.

amd64/386 dead-flag LEA replaces add/sub/inc/dec into a different destination when flags are dead. Initial amd64 corpus savings were 3.32%, with nothing larger. Golden replay accepts intended differences by re-lowering with test-only KeepFlagWrites and requiring exact old output. The initial +2.7% compile-cost claim was invalid because only the baseline rebuilt uncached targets per case. Shared targets and alternating runs gave +6.7%; copying/re-measuring was three quarters of it. Approved Stream.ReplaceAt and ModifiedFlagsAt reduced elision overhead to about +5% and improved ppc64le lowering 21.5%.

F20 showed amd64 ElideDeadFlags incorrectly trusting size-only/legacy stream flags: add; jb became LEA for stackvm while compile's exact-fact streams were unaffected. Kills now intersect stream flags with amd64's every-CPU writes (FlagFactsWithCPU including BMI2), and candidate facts include the target's own model. Streams without a writer callback now report zero; raw target passes retain their conservative target-model checks. FuseLoops uses per-flag liveness and every-CPU kills; ChangesFlags is a direct mask query. Worklist liveness and a 64-instruction straight-line lookahead avoid quadratic raw-stream passes.

386 encoding work produced these historical corpus changes:

| Change | Optimized | Baseline |
|---|---|---|
| Dead-flag LEA | 138 entries, -5.2 KB; sha256-scalar -4.2% | unused |
| Short immediates | -1.2% bytes | -5.3% bytes |
| MOVZX masks / live-flag EAX `25 id` | -107.5 KB (-1.68%) | -120 KB (-1.70%) |
| Redundant double masks | -53.7 KB, 1,140 entries | not recorded |
| Byte-register preference | direct -28.7 KB; online -6.4 KB | -13.9 KB |

Short immediates include `83 /n ib`, EAX forms and frame adjustments. `i386ImmediateSize` replaced fixed sizes in roughly a dozen baseline sites. OF uses a private bit so ADD feeding JO cannot become LEA. Decode-plus-execution regressions ensure masked forms do not invent zero/sign facts from MOVZX. Eight exported NoFlags visitor methods were approved after their addition; this historical exception does not waive prior-signature approval rules.

BenchmarkZZW8 pre/post-w8 used six alternating rounds, core 5, GOMAXPROCS=1: optimized 386 +4.7%, baseline +3.2% compile geomean, amd64/arm64 within +/-1.3%; code -1.1%/-0.6% on performance workloads. Subsequent profiling recovered much larger preexisting costs; see [compile investigations](compile-cost-investigations.md).

Eligible x*(1+2^k) uses scaled forms on amd64/arm64/386. Across the reviewed amend series, 848 optimized entries changed and total code fell 61 KB. Three amd64 float-abi/control-64 entries grew four bytes (2-byte jrcxz -> 6-byte jbe). There is no isolated multiply benchmark, so do not attribute the series' timing gains to this rewrite.

ARM narrow subtract-immediate selection also matters: sign-extended 16-bit negative literals could turn SUB into 32-bit ADDS with carry unrelated to the narrow subtraction. Selection uses register SUB for negative narrow literals, and flag reporting drops the invalid carry. ARM AND facts must likewise match the actual width used to encode a 32-bit mask.

### 386 mask queries

386 ModifiedFlags began as a private encoder query used by the elider and former boolean writer API, then became public after explicit approval. Full FlagFacts stays independent and unchanged; a form/width/count/conversion/carry/atomic/preserve matrix compares exact masks. The refactor preserves 2,156,544 before/after full-state/boolean combinations and all 62,208 frozen outcomes. Do not assume an extra helper layer is free: microbenchmarks caught a rotation-query regression; the shipped path avoids that layer and preserves the full-fact fast path. The user also approved StreamOptions.ModifiedFlags; i386 now supplies it to skip full facts on zero effects and answer mask/layout queries cheaply. Full facts and aliases survive unchanged where required, and mask-only streams create no provenance. Reset/rewind rebind the callback including nil, and auxiliary writers are represented by FlagOther. See [the integration report](../JOURNAL.md#stream-masks-and-the-386-callback-2026-11-06).

## One writer authority (2026-11-06)

All six targets now supply ModifiedFlags. Stream uses it for append, cached
marks, queries and rewrites; optional FlagFacts supplies provenance only and
its Modified field is ignored. Nil masks mean no writes. The redundant boolean,
exactness and legacy inference options were removed. The legacy inference
switches had no real target user without full facts. FlagOther is writer-only
and preserves S/Z/C facts; no request or liveness reader generates it. POWER
rejects it in request-consuming forms while ignoring unused fields.

Old boolean queries were not universally equivalent to precise effects: they
missed some arithmetic/count writers and overclaimed flag-free shifts or
preserved forms. Independent legacy oracles bound those differences, while
new masks match precise facts. POWER auxiliary writes carry FlagOther, so
measured fragments no longer need a separate auxiliary-writer fallback.

## Measured append contract (2026-11-06)

The user approved machine.Stream.AppendMeasured(ins Instruction, size int,
modified FlagMask). It skips all callbacks and invalidates only changed S/Z/C
facts, retaining other facts/aliases but adding no BindFlagValue provenance.
Do not copy full fragment facts across contexts: value IDs differ. FlagOther now represents POWER auxiliary CR writers in the authoritative
mask. It counts as a writer without changing S/Z/C facts, and measured append
retains it. The former auxiliary-writer fallback is removed.
Rewrites/hardening/branch-form changes must also remeasure. See
[the completion report](../JOURNAL.md#measured-fragment-append-and-branch-traversal-2026-11-06).

## CPU-dependent CAS kills (2026-11-06)

The approved arm64 WithCPU/PhysicalSizeWithCPU APIs make LSE selectable in
both tiers. Baseline CAS flag facts conservatively invalidate NZCV, but LSE
CAS preserves it. A conservative invalidation is not a definite liveness kill:
the old dead-flag elider and generic ARM loop fuser could erase a needed flag
producer. Both passes distinguish the 24-byte exclusive CAS from the 8-byte
LSE sequence using cached size; unknown sizes do not establish a kill. Native
controls with each old pass return the wrong value, whereas the earlier raw
LSE execution suite did not apply either pass. The optimized compiler uses
exact private LSE facts and preserves provenance through selected atomics.
Public baseline queries remain conservative. See
[the report](../JOURNAL.md#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06) for tests and compile-cost controls.

## Files

- `backend/target/i386/`, `backend/target/amd64/dead_flags.go`, `backend/target/amd64/loops.go`: facts, readers and rewrites.
- `backend/machine/zero_loops.go`: zero-loop worklist liveness.
- `compile/baseline_*target.go`, `compile/*target.go`: sizes and selected forms.

## Test Coverage

`TestI386FlagsAcrossCalls` arranges the missing writer/reader relationship. `TestElideDeadFlagsIgnoresInexactStreams`, `TestFuseLoopsKeepsFlagsReadPastPartialWriters`, `TestFlagLivenessIsLinear`, `TestFuseZeroLoopsLivenessIsLinear` and `BenchmarkElideDeadFlagsStaircase` cover public streams and scaling. Baseline sizing encodes each form at -129, -128, 127, 128, zero and large values. Narrow ARM subtraction scans 65,790 nonzero 8/16-bit immediates. Require a positive JO dependency check for OF-sensitive LEA changes.

## Pitfalls

A snapshot can prove no output changed without establishing the old output was correct. Tests must force a consumer after the suspected writer. Aggregate code shrinkage hides growing functions; inspect individual entries with growth.py. The 386 byte-register occupancy work remains in TODO.md.

The 2026-11-06 continuation removed redundant masks after complete variable-count expansions, boolean compare expansions, native 32-bit x86/ARM writes and masked POWER rotates. SETcc still needs its first MOVZX to define the full result. Raw RISC-V/LoongArch immediate word rotations may sign-extend and must retain normalization. Skipping a word mask requires aliasing word-width sign/carry/overflow provenance; using the 64-bit register width lost overflow reuse and signed-widening facts, caught by the existing overflow and arithmetic-predicate listing tests. The 386 masks keep their register-image-width convention. Its paired StackNoUse overflow trial now accepts workspace while retaining reserved-slot and ordinary workspace accounting. New mask-count tests fail before the fix; native arm64 and QEMU amd64/386 arithmetic/conformance tests pass. The 62,208-outcome comparison found no growing function or changed acceptance, and all baseline-tier outputs match. Full details are in [the continuation](../JOURNAL.md#todo-continuation-2026-11-06).

## Sources

Consolidated from these headings in `.agents/docs/JOURNAL.md`:

- 2026-10-14 — Backend parity with PPC64, and CPU profiles
- 2026-10-14 — Scoped Vars, and a green matrix that proved nothing
- 2026-10-25 — Second audit: the Medium and Low findings, and how the audit ran
- 2026-10-25 — Dead-flag LEA on amd64, and a benchmark that inflated its own baseline
- 2026-10-31 — 386 flag facts, and a miscompile the old flag model allowed
- 2026-11-01 — 386 code size, one encoding at a time
- 2026-11-01 — Scaled multiplication and a shared stack VM
- 2026-11-04 — Reviewing Codex's amends
