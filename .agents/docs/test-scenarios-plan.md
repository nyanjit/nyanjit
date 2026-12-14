# Broader test scenarios: plan (2026-11-12)

Status: proposed by the main session, agreed by the user on 2026-11-12 as the
step before any redesign of the register home and allocation layer. Step 1
(the baseline) is done, see "Baseline results"; the f818 fix landed in
9e941d8 with its regression test. Step 2 landed on 2026-11-14 within the
limits in "Step 2 results". Shapes 17-21 landed on 2026-11-16, see "Step 3
results". The reducer, metamorphic transforms and a new held-out review remain.

## Why

wao's SQLite function 818 miscompiled on amd64 after `4145d92`: a call's
argument shuffle used R12, the home of a live Var, as its temporary. No
shipped test caught it.

The execution generator (kept in
`.agents-workspace/tmp/codegen-fix-review-20261110/correctness/`, not in the
repository) makes small programs: at most 16 slots (34 with `big`) and 70
blocks. f818 has 20 Vars and 4,252 lowered instructions, and makes calls whose
arguments form a cycle while every preserved register holds a Var. The
generator never builds that combination.

The present suites mostly compare return values against `irinterp`, so a
wrong value that never reaches a result goes unseen.

The aim is suites that would catch this class and its neighbours, and a
measured bar for "broad enough" before the allocation layer is redesigned.

## Oracles

1. **Call-trace equality.** Every callee is replaced by a recorder that logs
   its arguments and returns a hash of them. The sequence of calls (target,
   arguments) must match between `irinterp` and native code. This runs
   programs without their real callees or memory semantics, so wao's corpus
   can execute.
2. **Allocation checker.** A static pass over lowered code checks that no
   instruction overwrites a register or stack slot holding a live value. It
   catches corruption that never reaches an output.
3. **Metamorphic transforms.** Semantics-preserving IR rewrites must not change
   results or call traces:
   - reorder independent instructions;
   - add dead values and blocks;
   - split blocks;
   - flip branch polarity;
   - renumber Vars.
4. **Cross-tier and cross-target equality.** Baseline and optimized tiers, and
   all six targets, give the same results and call traces.
5. **Existing oracles kept:** `irinterp` results, the preserved-register
   clobber check, abicheckx and listing determinism.

## Generator shapes

6. **Pressure at calls.** More live values across a call than preserved
   registers. Vars initialized from parameters and read after calls in loops.
7. **Argument permutations.** Call arguments that are a permutation of values
   already in argument registers (cycles of length 2 to n), a value passed
   twice, Vars in preserved registers as arguments, integer and float
   arguments mixed, and stack-passed arguments.
8. **Scale.** A size knob reaching wao's sizes: thousands of instructions,
   20+ Vars, nested loops, many exits.
9. **Edges and labels.** Critical edges whose moves form cycles across
   classes, wide switches and labels with many parameters.
10. **Matrix.**
    - Every ABI (C, Go, syscall, 386 pairs).
    - Both tiers.
    - Plain and hardened.
    - Every context.
    - Small `BytesAvailable`.
    - The Online allocator switch (`NYANJIT_INTERNAL_ONLINE_ALLOCATION=1`),
      if Online is to become the default.
15. **Nested-scope Vars.** Vars declared in inner scopes, given a different
    home there, modified, then read in the parent after the scope exits. The
    generator declares every Var in the entry block (`gen.go:735-738`).
16. **Live values at call cycles.** Call-argument cycles where every free
    register outside the call's fixed set holds an SSA value live past the
    call, not only a Var home.
17. **Entry canary.** Callee-saved GPRs and FPRs hold distinct values on entry
    and must hold them on return, across calls and spills. FPRs are reached in
    the baseline tier only: the optimized tier keeps no value in a
    callee-saved FPR. The complementary test for the managed C entry
    uses a Go callee that overwrites every C-preserved FPR. Run
    `go test -tags=nyanjit_no_split_prologue ./compile -run '^TestManagedCEntrySavedFP$' -v`
    on Linux arm64, riscv64, loong64 or ppc64le. The no-split build
    isolates entry saves from clobbers allowed before the saves on the
    stack growth path. Linux x86 has no C-preserved FPRs.
18. **Two-word results.** Results from SSA values and Vars, with the words in
    each other's ABI registers before the return.
19. **Narrow arithmetic.** 8- and 16-bit add, sub, mul, shifts and compares,
    fed by wide values narrowed just before the operation, then extended and
    used at 32 and 64 bits.
20. **Constant Var sets.** A Var gets a constant in a branch, a loop or a
    nested scope while a value read from its old contents is still live.
21. **binary32 under pressure.** float32 constants and values held across
    calls and spills, rematerialized and merged at labels.

## Corpus

11. wao's lowered IR for `sql.wasm` (1,403 functions; 4,114 is all 17 of
    wao's test modules), run through oracles 1 and 2 on every target. It stays
    out of git (the user's decision, 2026-11-13): `NYANJIT_CORPUS` names the
    file and `NYANJIT_CORPUS_WORLD` the synthetic memory and imports, and the
    tests skip without them. Records name opcodes symbolically, so renumbering
    does not break them. Regeneration steps and provenance are in
    `.agents-workspace/tmp/test-scenarios-r2-20261113/report.txt`.

## Tooling

12. **IR reducer.** Delta reduction of a failing program to a small test case.
13. **Coverage of `compile/` and `backend/regalloc`** per suite, to show
    branches nothing reaches. Go's coverage-guided fuzzing then steers the
    generator at them.
14. **Mutation score.** Planted allocator faults; a suite is broad enough when
    it kills them. Examples:
    - drop a scope reservation;
    - ignore a blocked register;
    - reverse a move order;
    - keep a value in a caller-saved register across a call;
    - free a spill slot early.
    `4145d92` itself, against `785a6e4`, is a natural mutant.

## API

The generator, recorder, corpus loader, memory guard and checker sweep live in
`compile/scenariofuzz`, which has only `_test.go` files, so they export
nothing. The checker is unexported code behind a build tag. A reducer or other
tooling with exported API needs the user's approval of its exact signatures.

## Baseline results (2026-11-13)

Measured on `4145d92`, work dir `.agents-workspace/tmp/test-baseline-20261112/`
(`state-notes.txt`, `logs/results.txt`, `logs/covtable.md`, `patches/`).

Suites:
- S1, native `go test` over the module;
- S2, the compile and irconform test binaries for amd64 under QEMU;
- S3, the execution generator (seeds 0:40, every preset), on arm64 and on
  amd64 under QEMU;
- S4, the preserved-register check.

- **The default path is the direct walk.** Default compiles use the walk
  in `compile/compiler.go` with `regalloc.Residency`. `regalloc.Online` and
  `compile/allocation_online*.go` run only with
  `NYANJIT_INTERNAL_ONLINE_ALLOCATION=1`. Their files are at 0% in every
  suite, and `online.go` is reached only by `backend/regalloc`'s own tests.
- **Coverage of the default path:**
  - S1 reaches `compiler.go` 79.9% (S3 36.3%). Label homes, edge transfers
    and scoped Vars are at 95-98%.
  - The register-pressure (`needed`) branch and P2's `hotCalls` are
    reached, but only with at most 9 Vars; f818 has 20.
  - Never reached:
    - the call-cycle slot fallback (`compiler.go:1667-1682`), which the f818
      fix relies on;
    - the link-register save around a call (`compiler.go:1709-1731`);
    - the edge move from an integer slot into an FP register
      (`emitter_control.go:1230`).
  - S3 never reaches 386 paths, multi-word slot reuse, `LoadIncoming` or
    the Var slot layout.
- **The f818 bug passes every suite.** `4145d92` passes:
  - S1: 1,419 tests and 30,302 subtests;
  - S2: 7 binaries;
  - S3: 2,036,400 runs;
  - S4.
  `785a6e4` passes them too, although 3,083 listing rows differ.
- **Planted faults:** 13 on the default path. Caught by S1 12, S2 12, S3 11,
  any suite 12. Survivors:
  - M03: the call-cycle temporary may hold a live value. It survives every
    suite and also the new f818 test on HEAD (arm64, amd64, ppc64le);
    shape 16.
  - M09: a modified Var home is not stored on scope exit. It survives S3;
    shape 15.
  - M14, in Online's `scratch()`, is caught only by `regalloc`'s unit
    tests.
- **The score flatters the suites:** most planted faults break every call
  or edge of their kind and die on the first seed. Method:
  `.agents/skills/nyanjit-review-rounds/references/planted-faults.md`.

## Step 2 results (2026-11-14)

See JOURNAL "Allocation checker and test-only scenario package".
- **Delivered:** oracle 1 (call traces and `irinterp` results), oracle 2 (the
  allocation checker, tag `nyanjit_alloc_check`), the external wao corpus, and
  shapes 6, 7, 8, 15 and 16 in `compile/scenariofuzz`.
- **Held-out score after round 2** (11 fresh faults): checker 8 with the corpus
  and 6 without, default `scenariofuzz` 5, a 33-fold seed range 5, old native
  suites 8. More seeds added nothing; new shapes are listed in TODO.md.
- **Not covered by the checker:** two-word result moves after the walk, x86
  two-address expansion, binary32 in 64-bit FP registers, flags, stores, slot
  aliasing after encoding, the encoder, the Online allocator and baseline
  identity. It still takes live values from `regalloc.Residency`.
- **Open:** oracle 3 (metamorphic), oracle 4 across targets (needs logical
  pointer identity for the corpus), shapes 9 and 10, the reducer and coverage
  tooling.

## Step 3 results (2026-11-16)

See JOURNAL "binary32 edge transfers to integer homes; scenario shapes 17-21".
- **Delivered:** shapes 17-21 in `compile/scenariofuzz`, in the default run.
  At the time, the default run stayed under 15 s per target (386 under
  QEMU was the slowest at about 14.4 s). The package now also runs fault
  injection and the frame oracle. For timing comparisons on a compiled
  guest test binary, separate the trace suites with
  `-test.run '^TestScenarioTrace(GoManaged)?$'`, fault injection with
  `-test.run '^TestScenarioFaults$'`, and the frame tests with
  `-test.run '^TestFrameTableOracle'`. Keep the unfiltered package run
  for coverage.
- **Held-out score** (G01-G13, 11 that change code):
  - old shapes alone: 5;
  - the default run with shapes 17-21: 11 (G11 only by a crash);
  - the checker: 8, with or without the corpus;
  - the rest of `go test ./compile`: 9.
  Shapes 18, 19 and 21 kill the faults they were written for, and the checker
  still misses those three classes. G01-G13 are development faults now.
- **Bugs found:**
  - Shape 21 found a ppc64le edge miscompile.
  - The review's random multi-label programs found a register clobber in its
    first fix, and the same class on riscv64 and loong64. Those programs are a
    candidate for shape 9.
- **Not covered by the checker:** binary32 FP formats at edges on ppc64le,
  riscv64 and loong64.
- **Tooling:** the listing harness now seeds each row, so hardened rows are
  compared too.

## Order

1. **Baseline:** done (above).
2. **Oracles 1 and 2 with the wao corpus, shapes 6 to 8, 15 and 16:** done
   (above).
3. The new shapes from TODO.md: done (above). Then the reducer, metamorphic
   transforms and the rest.
4. Re-run the fault matrix after each step against a new held-out set; the
   redesign decision uses that result, not development-set scores.
