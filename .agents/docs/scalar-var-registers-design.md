# Scalar Vars in registers through call-free loops (design, 2026-12-02)

Status: approved by the user on 2026-12-02 as recommended (the rule for
call-free loops, with clean entry). The sqlite work (extensions and moves)
comes before per-loop pinning. A prototype in
`.agents-workspace/tmp/sv-20261202/proto` gave the numbers below.

## Problem

wao's vector loops reload loop-invariant scalar Vars from their stack homes
on every iteration, though nothing in the loop writes them. In f1053
(wao's `main`, built without polls in counted loops):

| Loop | Reloads per iteration | Example |
|---|---|---|
| L1 (float multiply-add) | 1 | `ldr x2, [sp, #64]` |
| L2 (byte blend) | 1 | `ldr x2, [sp, #88]` |
| L3 (xor-shift-max) | 2 | `ldr x0, [sp, #72]`, `ldr x3, [sp, #88]` |

The engine lowers each loop as one block, which jumps back to itself.

**Why the Vars stay in memory:**
- **No pin.** f1053 has 24 scalar Vars, all spanning the whole function:
  they are Wasm locals that clang reuses for many values, and the entry
  block sets them all. The 8 pinned registers (x19-x26) go to the heaviest,
  and span sharing never applies. The loops' base pointers lose.
- **No entry register.** A Var part enters a block in a register only when
  the first edge into the block has it in one (`fixState`, `ePart`). The
  preheader never reads these Vars, so the loop header takes them from
  their homes, and every read in the loop loads.
- **No scalar loop-entry rule.** Vector parts already have one (rule 2 of
  `vector-var-registers-design.md`): on the first edge into a loop header,
  a part the loop reads that the edge has in no register is loaded into a
  free register once. Scalar parts have no such rule.

## Proposal: the loop-entry rule for scalar parts, in loops without calls

On the first edge into a loop header, if no block of the loop calls:
1. **Which parts:** each unpinned, non-immutable scalar part that the loop
   reads, and that the edge has in no register.
2. **Where:** a free register of the part's bank (the bank its FP votes
   choose), leaving `pinFree` free per bank. The edge loads the part from
   its home there, once per loop entry. This is the existing `ePart` path
   in `edge`.
3. **Clean when the loop never writes it.** The entry state records that
   the home also holds the content (`stored`, as value entries already
   have). Then an eviction inside the loop, and the edges that leave the
   loop, need no store.
   - Every later edge into the header that has the part dirty in a register
     stores it first, as edges already do for values.
   - The prototype shows why the condition matters. Marking a part clean in
     a loop that sets it made the back edge store it every iteration.

**Mechanics:**
- **Loops and reads:** the same as the vector rules. Loops are layout back
  edges (`vectorLoops`). The per-block read masks (`vread`) widen to every
  non-immutable part, vectors first, up to 64.
- **Calls:** `vectorLoops` also records, per loop, whether any block in it
  calls.
- **Sets:** a per-loop write mask, so that rule 3 knows which parts the
  loop sets.
- **Vector parts:** their rules don't change.

No API, no FORMS row, no IR change. The rule is target-independent.

## Measured on the prototype (rules 1 and 2, without rule 3)

**wao's f1053:**
- L1, L2 and L3 load their invariant Vars once before the loop: 4 fewer
  loads per iteration across the three loops.
- L3 goes from 27 to 25 instructions.
- The function grows by 8 instructions (the loads before each loop, and
  stores at the loop exits, which rule 3 removes).

**All 1,128 of wao's functions** (the sqlite build's dump, arm64): only 2
change, f1053 and f202. About 99% of the loop entries in wao's functions
are into loops that call. A block calls if it polls or calls a helper, the
comparator or the function table.

I don't expect a large run-time change. The removed loads are off the
critical path, and the vector-Var change showed that such loads can cost
nothing on this core. wao measures.

## Alternatives measured and rejected (all 1,128 functions)

Two measures, each against main's totals: listing lines (674,116), and stack
accesses on loop paths without calls (29,052).

| Variant | Lines | Loop-path stack accesses |
|---|---|---|
| The rule also in calling loops, caller-saved registers, entry parts dirty, plus the call-join rule for scalars | +6.4% | +52% |
| The same, but entry parts clean | +6.7% | +57% |
| Clean, and at most 1 part per loop | +4.5% | +34% |
| Clean, at most 1 part per loop, no scalar call-join rule | +1.5% | +11% |
| Clean, and only free callee-saved registers in calling loops | +0.4% | +3% |
| **Proposed: call-free loops only** | +3 lines | -5 accesses |

Why calling loops lose:
- **A caller-saved register** loses the part at every call. Every edge into
  a loop block after a call then reloads it, including paths that don't
  read it. In sqlite's loops, calls sit on the main paths.
- **A free callee-saved register** is the one the engine keeps for values
  live across calls (arm64 reserves 1). Taking it spills those values.

**What sqlite's loops would need instead** is pin assignment per loop: today
pins are chosen for the whole function, and wao's Vars span the whole
function. That is a larger, separate design. wao's sqlite profile also
ranks redundant extensions and register moves above Var reloads.

## Verification and keep rule

- **Listing test:** call-free loops reading 1, 3 and 20 unpinned Vars (with
  pins exhausted by heavier Vars outside the loop) have no stack access of
  those Vars inside the loop, and no store at the loop exits. Controls:
  - a loop with a call keeps today's code;
  - a loop that sets the Var stores it only where today's code does.
- **Run test:** the same shapes against TierOptimized and VectorsOff
  references, with exits taken mid-loop.
- **Planted faults:**
  - clean entry for a part the loop sets;
  - no store on a later edge that has the part dirty;
  - the rule in calling loops;
  - the wrong bank;
  - room taken past `pinFree`.
- **Listing differential (six targets):** each changed row must come from
  the rule, checked with a copy that switches it off.
- **Gates:** the full landing gate.
- **Keep** if wao's vector benchmark is faster beyond noise and nothing
  measured is slower.

## Open questions

1. **Scope:** the rule for call-free loops only, with rule 3 (recommended),
   or not at all? Its reach is small (2 of wao's 1,128 functions), but it
   is cheap, and it removes the reloads the vector profile named.
2. **Per-loop pinning for calling loops:** should I design it next, after
   the sqlite work (extensions and moves), or before?

## Outcome (2026-12-02)

The user chose the rule as recommended, and the sqlite work before per-loop
pinning.

- **Carried clean parts:** the implementation also lets any clean carried
  part enter its next block clean. That covers the loop-entry content and a
  part written back before a call. It is the mechanism of rule 3, beyond
  its description, and was reported to the user.
- **wao's f1053:** the three loops load their invariant Vars once, before
  the loop. L3 goes from 27 to 25 instructions.
- **wao's 1,128 functions:** 19 change, 674,116 -> 674,035 listing lines
  and 90,770 -> 90,690 stack references.
- **Listing differential:** 3 rows change (vector programs under Harden,
  whose lanes are scalar Vars). With the rule switched off, every target
  matches main.
- **Planted faults:** 6, all caught.
- **wao's measurement:** vector 18.47 -> 17.50 ms (-5.3%, no overlap);
  sqlite, memory and calls flat. The keep rule is met.
