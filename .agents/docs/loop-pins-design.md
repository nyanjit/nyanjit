# Pins chosen per loop (baseline engine)

Status: implemented and landed 2026-12-02 on the user's decision ("per-loop
pinning would make sense anyway. Land it first"), although wao measured no
gain. Follows `.agents/docs/scalar-var-registers-design.md`, whose rule
covers call-free loops only.

## Problem

`pinVars` pins Var parts to callee-saved registers for the whole function.
When there are more parts than registers (span sharing, `share`), the pins
go to the heaviest parts over the function. A loop that calls and reads
other parts then loads them from their homes on every iteration, and a
loop-entry rule with free registers made calling loops worse in every
variant measured (caller-saved registers are lost at each call; the one
free callee-saved register is kept for values live across calls).

## Design

1. **Swaps per innermost loop** (`loopPins`, run after `pinVars` when
   `share` is set, on general registers only):
   - the innermost loops are the layout back edges `findLoops` sees, and
     each block names its innermost loop's swap set (`pinSet`), or none;
   - a part's weight in a loop counts the accesses that would reach memory
     unpinned: a block's reads before its first write, and its writes,
     once each, weighted 8^depth (depth capped at 5);
   - the pinned registers are ranked by the weight their owner (the
     function-wide part whose span covers the loop) has in it; a register
     with no owner is skipped, because blocks allocate it;
   - the unpinned parts the loop weighs most, excluding parts with FP
     votes, are paired with the lightest registers while a part's weight
     exceeds the owner's weight plus twice the weight of the edges that
     enter and leave the loop (a store and a load on each).
2. **Pins by block** (`pinAt(p, b)`): a part's register in b is the
   swapped-in register in b's loop, none for the swapped-out owner, and
   otherwise its function-wide pin. Every reader of `pinReg` that depends
   on the block (end parts, block entry, edge entry states, the def hint,
   `setVar`, `fpLoad`) uses it.
3. **Transfers on edges** (`pinTransfers`, from `edge()` when the two
   blocks' sets differ): for each swapped register, the source's part is
   stored to its home if the target keeps it unpinned and live, and the
   target's part is moved in from another pinned register, from the
   source's current content for it, or from its home.
4. **Entry states:** an `ePart` entry for a part pinned at the source is
   filled from that register.

No API, no FORMS row, no IR change. Vector parts and FP banks are out of
scope.

## Rejected

- **Static estimates as the keep rule:** the depth-weighted count of
  spills and reloads fell 2.5% over wao's 1,128 functions, but wao's
  executed instructions did not move. See the outcome.
- **Swapping registers with no owner:** they are not pinned, so a swap
  would take a register the blocks allocate.

## Outcome (2026-12-02)

- **wao's measurement** (8 runs each, identical checksums): sqlite
  1,782.8 -> 1,785.6 ms, calls 387.5 -> 387.1, memory 139.5 -> 139.2,
  vector 17.76 -> 17.72; sqlite's executed instructions 34.124G -> 34.118G
  (-0.02%). The object grows by 0.4% (+11.8 KB), and 103 functions change.
- **Why:** the swaps land mostly in loops that run little. The hot loops
  of wao's sampling profile (f412, f77, f340, f1034, f864) gain little or
  nothing: f412's Vars are pinned already, and its stack traffic is values
  saved around the comparator call, which pins do not touch.
- **Static, over wao's 1,128 functions:** listing lines 674,035 -> 675,959
  (+0.3%), stack references 90,690 -> 91,486, depth-weighted spills and
  reloads 510.9M -> 498.1M (-2.5%), unweighted 65,502 -> 66,308 (+1.2%).
- **Compile time** (wao's 1,128 functions, arm64): +1.0%, and +0.16%
  allocations.
- **Landed anyway,** on the user's decision: it is the mechanism calling
  loops need once a front end's hot loops read unpinned Vars.
