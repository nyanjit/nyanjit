# Planted faults: showing a check can fail

A check that never failed proves nothing. Planted faults (source mutants)
show which suites can catch which class of bug. This is the method of the
2026-11-12 test baseline (`.agents-workspace/tmp/test-baseline-20261112/`:
`patches/`, `runmut.sh`, `logs/results.txt`). Use it when a round claims a new
test covers a bug class, when judging whether a suite is broad enough, and
for `.agents/docs/test-scenarios-plan.md`.

This is different from the IR mutation in `verification.md` §4, which
mutates programs to test validation. Here the compiler's source is mutated.

## Making faults
- **One patch per fault** (`Mxx.patch`, with a `# Mxx: <fault>` first line),
  applied to a fresh `git archive` copy. Keep them small and realistic: a
  dropped condition, a reversed order, an off-by-one, a missing register in a
  set.
- **Spread them across the classes the round touches**, and include one
  baseline-tier fault as a control. For allocation work:
  - a dropped reservation;
  - an ignored blocked set;
  - a temporary that may hold a live value;
  - move or edge misordering;
  - a value kept in a clobbered register across a call;
  - a spill slot freed early;
  - a register missing from a clobber set;
  - a skipped home store on scope exit;
  - a label-home off-by-one.
- **Mutate the code that actually runs.** Production uses the direct walk in
  `compile/compiler.go`. A fault in `regalloc.Online` (off by default) tests
  only that package's unit tests.
- **Include a no-op patch (M00)** as the control for the equivalence check.

## Discarding equivalent faults
A fault that changes no generated code cannot be caught, and only inflates
the survivor count. Before running suites:
- **Hash every listing:** `compile.Lower` plus `Listing()` over
  `workload.All()`, the irconform corpus and generator seeds. Use the
  targets and tiers that the fault's code serves.
- **Exclude rows that vary between runs on their own.** Hardened rows
  blind constants randomly; `cryptotest.SetGlobalRandom` makes them
  deterministic. Normalise absolute Go function addresses (`movz`/`movk` into
  X16 in arm64 GoManaged listings).
- **Confirm M00 changes 0 rows.** Any fault that changes 0 rows is
  equivalent: replace it. One of the baseline's first faults was.

## Running
- Run every suite on every fault, with one bound per job (see
  `nyanjit-qemu`). Record the first failing test or seed.
- A hang counts as a kill only if an explicit failure accompanies it.
- **Faults often make JIT code loop.** Watch for orphaned processes after
  every bound. A nested `timeout` and watchdog with equal limits once left
  two jobs running for 95 minutes.

## Reading the score
- **Report a matrix:** fault, file:line, rows changed (optimized/baseline),
  and the killing suite with its first failing test.
- **The score flatters the suites.** Most planted faults break every call or
  edge of their kind and die on the first seed. Real bugs fire under one
  combination: the f818 bug needed a call-argument cycle while every free
  register was a reserved home. In the 2026-11-12 baseline the suites killed
  12 of 13 faults, yet passed the f818 bug itself. Weight the survivors, not
  the score.
- **For each survivor, name the program shape and the oracle that would
  kill it.** The baseline's examples:
  - live value as a call-cycle temporary: every free register outside the
    fixed set must hold a value that lives past the call;
  - skipped home store on scope exit: Vars declared in nested scopes.
- **Prove a new test against its bug and a neighbour.** Revert the fix and
  count failing seeds with `Errorf`. Also plant the neighbouring fault at the
  same site. The f818 regression test catches Var homes, but not a live SSA
  value used as the temporary.
- **Use a natural fault too.** The commit that introduced the bug, against
  its parent, is a realistic fault. Check whether any suite fails on it.
