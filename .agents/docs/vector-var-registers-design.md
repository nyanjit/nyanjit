# Vector Vars in registers across blocks (design, 2026-12-01)

Status: approved by the user on 2026-12-02 as recommended (both rules
with the guard, all four targets with native vectors); implemented in
`.agents-workspace/tmp/vr-20261201/work`. Outcome at the end.

## Problem

A vector Var part (one per 128-bit piece of a vector Var) is never pinned,
because no register keeps a whole vector across a call. Across blocks it
lives in an entry-state register only when the first edge into a block
has it in a register (`fixState`, `ePart`). In a loop that calls, that
never happens at the loop header. `fixState`'s call-join rule keeps a
part out of caller-saved registers at a block that another, calling
predecessor enters, unless the block itself reads the part first. Every
vector register is caller-saved: arm64 V8-V15 keep only their low 64
bits, amd64 SysV has none, and the engine keeps ppc64le vectors out of
v20-v31. So at a header the rule sends every vector part to its home.

Every wao loop has that shape: the back edge goes through a preemption
poll and, when the scheduler asks, a yield call (`OpCallC`) that jumps
back to the header. A part that a block only reads is also not carried
into the next block: `varCur` is set by a Set or an entry state, not by a
load from the home. Together these send a loop-carried vector through
memory several times per iteration:

- **The local kernel** (`y = y*0.999 + x*0.5`, a yield call every 64th
  iteration): the back edge stores `y` and the body reloads it. The store
  and the reload sit on the loop-carried dependency chain, so the loop
  takes 3.09 ns per iteration against 1.29 ns without the call (2.4x).
- **wao's vector benchmark** (`main`, f1053, arm64): the hot loop keeps one
  of its three vector Vars in V1. That one is the Var the header reads
  itself. The other two take 5 reloads and 2 stores per iteration,
  because each bounds check ends a block and every block reloads them.

## Proposal: two entry-state rules for vector parts

Both rules apply only to 128-bit parts, so scalar listings stay
byte-identical. Neither pins anything: a vector part is still a cached
part in an entry-state register, which the existing code already stores
before a call (`evict` -> `writeBack`) and reloads on the edges that
expect it in a register (`edge`, `ePart` from the home).

1. **Call joins inside loops.** Today the call-join rule keeps a part in a
   caller-saved register at join `t` only when `t` reads the part before
   setting it (`partReadFirst`). For a vector part, it also keeps it when
   the innermost loop containing `t` reads the part.
   - **Loops** are the ones that block depth and `placeVectorReloads`
     already use. A reachable predecessor `p >= h` in layout makes `h` a
     header. The loop is the layout range from `h` to its last such
     predecessor, and the innermost loop of a block is the one with the
     latest header whose range contains it (one pass with a stack).
   - **Reads** are a per-block mask of the vector parts that the block's
     `OpGet` records read. pinVars's existing scan fills it, for the first
     64 vector parts. Parts beyond 64 keep today's rule.
   - **Outside loops** (depth 0), the rule is unchanged.

   In wao's loop and the kernel, the header keeps the vectors in
   registers. The yield block stores them before its call and reloads
   them on its edge back. The fast path does neither.

   **The guard:** without it, a vector carried by an outer loop would
   also stay in a register through an inner loop that calls on every
   iteration but never reads it. That would cost one store and one reload
   per call for each such vector, where today it costs nothing. With the
   guard, that inner loop's header keeps today's choice.

2. **Loop entry.** When the first edge into a loop header is fixing the
   header's entry state, a vector part that the loop reads but that the
   edge has only in its home gets a free FP register. The register must
   not be pinned or taken, must be outside the model's `vectorLock`, and
   must be among those `pickLocation` would pick. The rule fills at most
   all but `pinFree` of the free FP registers. The edge loads the part
   from its home, once per loop entry (the existing `ePart` path in
   `edge` with `varCur` empty). This covers a Var that was set before an
   earlier call or branch region, so the code before the loop has it only
   in its home. Without the rule the whole loop would read it from memory.
   wao's current loop does not need this rule: its Vars are set from
   literals just before the loop.

Calls and edges need no change. A cached vector part is dirty at block
entry, so a call stores it (one 16-byte store) and the edge after the call
reloads it (one load). This is the same work as the pinned-constant
reloads, and it happens only on paths that call.

Targets: every engine target with native vectors (arm64, amd64, loong64,
ppc64le). Both rules are target-independent. Both tiers benefit, because
TierOptimized keeps vector control programs on the engine.

No API, no FORMS row, no IR change.

## Measured on the prototype

The prototype is rule 1 without the guard. Measured on arm64, core 5,
GOMAXPROCS=1, ABBA over two rounds, ns per iteration, 1 << 20 iterations:

| Loop | main | prototype |
|---|---|---|
| wao's float loop, no call | 1.289 | 1.289 |
| Same, yield call every 64th iteration | 3.089 | 1.313 (-57%) |
| Same, call every iteration | 3.088 | 3.088 |
| Wider float loop (two more constants), no call | 2.574 | 2.574 |
| Same, yield call every 64th iteration | 4.373 | 2.603 (-40%) |
| Throughput-bound stream, no Vars | 0.459 | 0.468 |

- **Unchanged code:** the stream and the call-free loops have byte-identical
  listings, so the stream's +1.9% is a code-address effect.
- **Call every iteration:** this loop does one store and one reload per
  iteration both ways; they only move from the body to the call block.
- **amd64 listing:** the same shape, with `y` in XMM1 across the back edge.
- **wao's f1053 on arm64:** all three vectors stay in V0-V2 through the hot
  loop. The poll's fast path branches straight back to the header, without
  a stub. Only the yield path stores and reloads them: Q-register
  accesses to the stack drop from 21 in the whole function to 13.

I expect wao's vector benchmark to improve, but I won't predict by how
much: the local kernels are latency-bound, and wao's loops are not only
that (see the pinned-constant outcome). wao measures it.

## Alternatives rejected

- **Pin vector parts like the vector constants** (V16-V29, XMM8-XMM14),
  with a store before each call and reloads placed by
  `placeVectorReloads`.
  - **What it does better:** its code doesn't depend on layout or on the
    first edge's state, and it has an admission rule.
  - **What it costs:**
    - It takes registers away from the block allocator for the whole
      function. amd64 has seven such registers, and wao's loop already
      pins eight constants into that set.
    - The placement must learn Sets as sources of valid registers, and
      dirty registers that need a store where a valid register meets an
      edge that expects it invalid.
    - It is roughly ten times the code.
  - **Why not now:** the prototype already reaches the call-free speed on
    both kernels and on wao's real loop. Pinning stays in reserve in case
    a front end's layout defeats the entry-state rules.
- **Rule 1 without the guard.** Its cost is bounded (one store and one
  reload per vector per call that runs), but an outer loop carrying many
  vectors across an inner loop of calls would pay it on every call.
- **The same rules for scalar parts.** Scalar parts have callee-saved
  registers and pins, which the call-join rule trades against. Changing
  that is its own question, with its own measurements: the call-join entry
  states gave sqlite 1.06x.
- **Carrying any part loaded from its home into the next block** (`varCur`
  on reads). This would change scalar listings. With rule 2, a loop's
  vector parts are already cached from the header on.

## Known costs

- A loop that calls on every iteration and reads a vector part only on a
  rarely taken path pays one store and one reload per call. Today it pays
  a reload only on that path. The cost is small next to a call.
- Under register pressure inside the loop, the block allocator may evict
  a cached part. Because entry-state parts count as dirty, the eviction
  stores it, and the next edge reloads it. Today the part would already
  be in memory.

## Not in this round

- Masks across blocks and in Vars (still lane by lane).
- Streams (the per-segment legalizer scalarizes vectors).
- Hoisting splats of non-constant loop-invariant values.
- Pinning vector parts (see above).

## Verification and keep rule

- **Listing test:** count stack accesses of vector registers inside and
  outside loops, as `TestBaselineVectorPinListing` does, on these shapes:
  - a yield join at the header;
  - a join at a latch block inside the loop (rule 1 must not require a
    header);
  - an outer loop carrying a vector across an inner loop that calls on
    every iteration and does not read it (the guard: no vector stack
    access inside the inner loop);
  - a Var set before a call ahead of the loop (rule 2: one load at entry,
    none in the loop);
  - more vector parts read in the loop than free registers.
- **Run test:** the same shapes against the program with `VectorsOff`, on
  arm64 and amd64 natively and on loong64 and ppc64le under QEMU. The
  random vector generator gains a yield-in-loop shape and an inner call
  loop.
- **Planted faults:**
  - no store of a cached vector part before a call;
  - an edge after a call that skips the reload;
  - rule 2 loading from the wrong home;
  - the guard inverted;
  - the loop range off by one;
  - a cached part not marked dirty at entry.
- **Listing differential (6 targets):** scalar rows byte-identical; each
  changed vector row must follow from one of the two rules.
- **Gates:** the full landing gate, with QEMU for loong64 and ppc64le,
  whose listings change.
- **Keep** if wao's vector benchmark is faster beyond noise and nothing
  measured is slower, local kernels included.

## Open questions

1. **Scope:** rules 1 and 2 with the guard (recommended), rule 1 alone
   (the prototype), or pinning instead?
2. **Targets:** all four engine targets with native vectors
   (recommended), or arm64 and amd64 first?

## Outcome (2026-12-02)

- **Run time:** the same as the prototype. The yield loop went from 3.092
  to 1.317 ns per iteration (-57%), and the wider yield loop from 4.378
  to 2.606 ns (-40%). Loops without calls and the loop that calls on
  every iteration are unchanged.
- **wao's f1053:** the same code as with the prototype. All three vectors
  stay in V0-V2 through the hot loop.
- **Compile time:** within the noise. Kernels moved between -1.5% and
  +1.4%; f1053 +1.8% at the median, +0.5% at the minimum.
- **Listing differential:** no row changes on any of the six targets.
- **Listing test:** main fails the yield, latch and call-before shapes on
  all four targets; the new code has no vector stack access on loop paths
  without calls.
- **Planted faults:** 7, all caught.
- **wao's measurement:** no change. Vector stayed at 27.4 ms, and calls,
  memory and sqlite were noise; compile time 0.29 -> 0.28 s, the object
  +0.05%. f1053's Q stack accesses fell from 20 to 13, but the removed
  loads and stores were off the critical path of wao's loops. The keep
  rule was not met; the user kept the change (JOURNAL 2026-12-02 "wao's
  vector benchmark: vector Vars measured, then profiled").
