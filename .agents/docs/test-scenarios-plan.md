# Broader test scenarios: plan (2026-11-12)

Status: proposed by the main session, agreed by the user on 2026-11-12 as the
step before any redesign of the register home and allocation layer. Step 1
(the baseline) is running; nothing below has landed.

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

## Corpus

11. wao's lowered IR for `sql.wasm` (4,114 functions; SQLite is public
    domain), frozen in-tree and run through oracles 1 and 2 on every target.
    It is refreshed only by a deliberate step, because the opcode numbering
    moves.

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

Moving the generator, the recorder or the reducer into the repository means
new packages under `instrument/`, so new exported identifiers. Exact
signatures go to the user before anything lands. Coverage and mutants need no
API.

## Order

1. **Baseline** (running): coverage of the existing suites, the mutant matrix,
   and whether any existing suite fails on `4145d92`. Work dir:
   `.agents-workspace/tmp/test-baseline-20261112/`.
2. Oracles 1 and 2 with the wao corpus, then shapes 6 to 8.
3. The reducer, metamorphic transforms, then the rest.
4. Re-run the mutant matrix after each step; the redesign decision uses its
   result.
