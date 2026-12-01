# Pinned vector constants in the baseline engine (design, 2026-12-01)

Status: approved by the user as recommended (2026-12-01: arm64 and amd64;
vector Var parts and non-constant splats in a separate design);
implemented in `.agents-workspace/tmp/vh-20261201`, after the unlanded
vector rounds (chain vec ... fn-20261201). Outcome at the end.

## Problem

Inside a loop, the engine reloads each 16-byte `OpVConst` from the literal
pool on every iteration (arm64 `LDR Q, literal`, amd64 `MOVDQU xmm,
[rip+...]`). It also rebuilds each splat of a constant (the constant into a
register, then `DUP` or `PSHUFD`). wao turns constant splats into `VConst`,
so its float loop (`y = y*0.999f + x*0.5f`) runs two literal loads per
iteration. wao lists this as its next gap (vector benchmark 36.6 ms; wazero
39.1, wasmtime 20.3).

Today no register holds a vector across blocks. A vector is a block-local
value, and a vector Var lives in its home (`baseline_alloc.go` pinVars: "No
register keeps a vector across calls"). The reason is calls: arm64's
callee-saved V8-V15 keep only their low 64 bits, and amd64 SysV has no
callee-saved XMM register. wao's loops all contain a call: the back edge
branches to a yield block (`OpCallC` to the exit stub) when the scheduler
asks. So a rule like "call-free loops only" would never fire for wao.

## Proposal: pinned vector constants, reloaded after calls

This extends stage 2's pinned FP constants (`countConsts`, `pinConsts`,
`pinnedConst`, arm64 scalar only) to 128-bit constants:

1. **Candidates.** A candidate is a `bOpVConst` record, or a `bOpVSplat`
   whose operand is a non-symbol `OpConst`, in a block at loop depth 1 or
   more. Candidates are keyed by their 128 bits, so a `VConst` and a splat
   with equal bits share one entry. There are at most 8 distinct values,
   found by linear search. A candidate's weight is the sum over its
   records of the block weight pinVars already uses (8^min(depth, 5)): each
   record runs once per iteration, whatever its number of uses. `VZero` is
   never a candidate, because it is one register-only instruction.

2. **Admission.** Let W_calls be the summed block weight of the calls and
   system calls that clobber vector registers and are in a block with a
   successor. Blocks that end in a return or a trap need no reload. A
   candidate is admitted when its weight is at least max(8, W_calls).
   - With no call, every candidate inside a loop qualifies.
   - In wao's loop, the yield call has the same depth as the constants, so
     they are admitted.
   - A loop with a hot call to another function has a higher W_calls. Its
     constants are admitted only if each one runs at least as often as the
     calls do, so pinning never adds loads.

3. **Registers.** Admitted constants join pinVars's candidate keys by
   weight, next to the Var parts and the scalar constants. They take
   caller-saved FP registers that are not C argument or result registers:
   arm64 V16-V29 and amd64 XMM8-XMM14.
   - Scalar pins keep their callee-saved registers, so the two kinds don't
     compete for the same registers in a function that calls.
   - Registers already in `a.pinned` are skipped.
   - The total stays within the existing `pinFree` margin: at least five FP
     registers remain for operands and temporaries.

4. **Loading.** `pinConsts` loads each pinned vector constant in the entry
   block, ahead of its label, with the existing 128-bit literal load. A
   splat value gets its own `vconsts` entry.

5. **Uses.** An admitted record emits nothing where it is defined, and
   `use` returns the pinned register (`pinnedConst` extended to vector
   records). The scalar constant under a pinned splat is not counted in
   `countConsts`, so it does not take a register of its own.

6. **Calls.** After each call or system call in a block with a successor,
   `call` reloads every pinned vector constant whose register is in the
   call's clobber set (`over`). There is one load per constant per call.
   For wao, that happens only when its loop yields. This is a reload, not a
   store and a reload as in `pinnedAround`, because a constant has no home
   to keep up to date.

**Targets:** arm64 and amd64, which are the engines with a native `VConst`.
Go calls (`hasGoCall`) switch pinning off as they already do. Harden, the
allocation checker and 386 have no native vectors.

**Invariants:**
- A pinned register is never in `a.free`.
- It is never an encoder temporary: V30 and V31 on arm64, XMM0 on amd64.
- It is never the destination of the amd64 two-address rewrite or of a
  mask, float or narrow plan.
- Edge moves and jump tables never use it as a swap temporary.
- The FP clobber report lists it.
- Every instruction that clobbers vector registers inside the function body
  is a call site that reloads. The implementation will audit the
  out-of-line stubs for this.

## Alternatives rejected

- **An IR-level hoist into a preheader:** across blocks the engine keeps
  vectors in memory, so a hoisted `VConst` becomes a stack reload on every
  iteration instead of a literal reload, which gains nothing. It would
  also need preheaders and dominance in the engine, which is SSA-like
  machinery the baseline tier avoids.
- **The SSA tier's constant homes (`loop_constant_homes.go`):** that is the
  SSA path, and TierOptimized now runs the engine first. They are also
  scalar FP only.
- **Callee-saved registers, as for scalar pins:** no register keeps 128
  bits across a call on either target.
- **A lazy reload (a register marked stale after a call and reloaded at the
  next use):** staleness would have to enter block entry states and edge
  moves. An eager reload costs one load per call, and wao's calls are on
  the yield path.

## Not in this round

- **Splats of non-constant loop-invariant values** (a parameter, or a Var
  that the loop does not set). Keeping one in a register means pinning a
  non-constant vector, which needs a store and a reload around calls and a
  definition that dominates the loop. That is the same mechanism as pinning
  vector Var parts. See open question 2.
- **loong64 and ppc64le:** their `VConst` is still built lane by lane;
  they follow once a native `VConst` exists there.

## Expected effect, honestly

The two loads per iteration are off the loop-carried dependency chain, so
an out-of-order core hides much of their cost. wao itself called this
item "minor" when it first reported it. The gain may therefore be small.
The keep rule below decides, and the change is dropped if it is neutral,
as baseline jump tables were.

## Verification and keep rule

- **Listings:**
  - scalar programs, and vector programs without constants in loops, are
    byte-identical on all six targets;
  - every changed arm64 or amd64 row has a constant in a loop as its
    witness.
- **Tests:**
  - The random vector control-program generator gains `VConst` and
    constant splats inside loops, and calls to a raw leaf that overwrites
    every caller-saved vector register. The calls sit on loop paths, on
    exit paths and in blocks that return. Results are checked against
    `irinterp`.
  - A listing test checks one load before the loop and one reload after
    the call.
  - amd64 runs under QEMU.
- **Planted faults:**
  - no reload after a call;
  - a reload into the wrong register;
  - the pinned register left in `a.free`;
  - keying by the scalar immediate instead of the 128 bits;
  - a C argument register chosen;
  - the two-address rewrite allowed to write a pinned register;
  - the terminal-block skip applied to a block with a successor.
- **Runtime:**
  - a local kernel shaped like wao's float loop, with and without a cold
    call;
  - wao's vector benchmark, run by wao on a frozen copy;
  - jitbench vector rows;
  - all on core 5, GOMAXPROCS=1, in ABBA order.
- **Compile time:** within noise for vector programs, and no new
  allocations for programs without vectors. The candidate scan runs only
  when the function records a `VConst` or a constant splat.
- **Keep** if wao's vector benchmark and the local kernel are faster beyond
  noise and nothing measured is slower.

No new API, no FORMS row (the literal load exists), no IR change.

## Open questions

1. **Targets:** arm64 and amd64 only in this round? (Recommended; they are
   the targets with a native `VConst`.)
2. **Vector Var parts and non-constant splats:** leave them to a separate
   design after this round is measured? (Recommended.) It may be the
   bigger lever. wao's typed v128 locals are `Vec(2,64)` Vars that today
   are stored and reloaded at every block boundary. On a loop-carried Var
   such as `y` above, that store-to-load round trip is on the critical
   path, which the constant loads are not. It needs a store before a call
   as well as a reload after it, so it is a larger change.

## Revision: reloads where needed (2026-12-01, approved)

The rule in step 6 failed on wao's real code. All three vector loops of
wao's bench module are inlined into one function (`main`, 689 blocks),
which also calls inside deep loops elsewhere. Its call weight was
2,524,000, against at most 40,960 for any constant, so nothing was
pinned, and wao measured no change (vector 37.40 -> 37.42 ms). Admitting
the constants anyway would have made each of those calls reload them.
The user approved reloading only where a constant is next needed:

1. **After a call**, only constants that the rest of the block reads
   (operands after the call, the terminator's arguments, Vars it sets).
2. **Elsewhere, on edges.** Per block, `need` holds the constants read
   before any call, or passed on to a successor that needs them
   (backward). Need does not pass back through an edge that enters a loop
   from outside. Availability holds the constants that every path keeps
   or reloaded (forward, from the top). An edge into a block that needs a
   constant it may lack gets a reload:
   - at the end of the predecessor when it has one successor;
   - at the start of the block when it has one predecessor;
   - otherwise on the branch's own edge code (the taken edge's stub, or
     the code after the branch on the fall-through edge);
   - on a switch, where the weight is lower.
3. **Rounds.** Reloads are placed in rounds, cheapest first. At equal
   weight the order is: edges from calling blocks (all at once), one edge
   into a loop from outside, one other forward edge, one back edge. After
   each round need and availability are recomputed, so a reload removes
   the misses that followed from it. Placing every miss at once put
   reloads inside loops whose availability only failed around the cycle.
4. **Weights:**
   - block depth is not capped at 5 as in pinVars;
   - a call block reached only through a two-way branch whose other side
     stays in the loop weighs one level less (static branch prediction's
     call heuristic, after its loop-exit heuristic): wao's yield blocks;
   - an edge entering a loop from outside weighs one level less than the
     loop.
5. **Admission:** a constant is pinned when its records weigh at least as
   much as its reloads (after calls and on edges).
6. **Safety net:** a use that finds its register not valid reloads it.
   Inside straight-line code that marks it valid; in move and store
   sources at edges it does not, since that code may run on one edge's
   path only.
7. **Capacity:** 16 tracked constants (wao's `main` has 15 in loops).

## Outcome (2026-12-01)

Implemented with the revised reload rule (`countVector`, `pinVectors`,
`placeVectorReloads`, `fixedValue`, `validVector` in
`compile/baseline_alloc.go`).

- **wao** (tree e, its ABBA):
  - vector benchmark 36.60 -> 34.00 ms (-7.1%), other benchmarks
    unchanged;
  - compile time of the bench module +2.5%;
  - 51 of 1,128 functions changed;
  - all suites pass.

  The first rule had pinned nothing in wao's `main` (37.40 -> 37.42 ms).
- **Local kernels (arm64):** throughput-bound loops -18% (vector
  constants) and -55% (splats of constants); latency-bound loops
  unchanged; nothing slower. Lowering is unchanged without calls, +2% to
  +6% for small loops with calls, and +8% for wao's `main`.
- **Listing differential:** no row changes (no harness program has a
  vector constant in a loop).
- **Planted faults:** 13, all caught on arm64 and amd64.

The next lever is open question 2. In the local benchmark, wao's loop with
a yield call runs 2.4x as long as without one, because the vector Var
goes through its home at every block boundary.
