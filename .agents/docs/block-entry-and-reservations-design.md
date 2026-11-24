# Block-entry records and a reservation ledger: design (proposal, 2026-11-24)

Status: approved by the user on 2026-11-24 "as recommended" (stages 1-4 as
one round, the Online path out of scope); stages 1-4 landed the same day,
implemented as described except where "As implemented" below says
otherwise. Stage 5 is open (TODO). The IR, the Builder, `ir.Validate`, the
baseline tier and every exported identifier are unchanged; no SSA
conversion was added (the baseline tier keeps Vars as slots and pinned
registers, `compile/unit.go:92`). Generated code is byte-identical.

## Problem

A census of the recorded correctness bugs (JOURNAL, TODO, the review-round
lessons and LTM; about 45 since 2026-10-14) puts about 18 in two classes
that keep recurring at each new feature:

- **Block-entry state.** A block assumes where each value, Var and label
  parameter is at its entry, and in which format. Every edge writer
  recreates that state on its own, and nothing states it in one place.
  Instances: scoped-Var edge copies (10-14), F14 aliased labels with
  separate parameter homes (10-25), the baseline entry-label crash (10-30),
  binary32 FP-to-integer edge transfers and the edge scratch clobber in
  their first fix (11-16), the constant-home write that clobbered a move
  source and the jump-table edges that lost their checker (11-24), and the
  edge into an entry block with parameters (11-24, open).
- **Register reservations.** Registers are reserved by the Var home
  planner, selection-time expansions and blinding, the call-argument cycle
  breaker, the edge scratch, label homes and constant homes. Each chooser
  combines the claims it knows about. Instances: 386 wide scratch and amd64
  R15 (10-14), F15 callee-saved clobbers (10-25), atomic expansions over
  pinned homes (11-06), selection fallbacks and blinding over Var homes
  (r14), f818's cycle temporary in a preserved Var home (11-13), the edge
  scratch R10 (11-16), and the constant-home move source (11-24).

The defences added so far are checks: varfuzz, scenariofuzz,
`TestHomeExpansionCoversSelection`, the allocation checker. Each caught
some bugs, and new instances followed each one. Where facts were instead
gathered in one place (flag facts, 10-31 and 11-06), the class stopped.
This proposal does the same for the two classes above.

## How it works today

Anchors at 6bf010c.

### Block entry

Decided in several places, with no record of the result:

- label→block maps, built four times: `program_control.go:153`,
  `cross_block.go:99`, `allocation_online_control.go:303`,
  `emitter_control.go:1143`;
- label homes: `newLabelClasses` and `assignLabelHomes`
  (`label_homes.go:155`, `:275`), written into `Emitter.labelRegisters`,
  `labelSlots`, `labelWords`; aliases copy them (`program_control.go:313`);
  the amd64 compact-loop pin rewrites them afterwards (`:264-312`);
- Var homes: one `machine.HomePlan` per function
  (`scoped_variables.go:32`); a block's region comes from
  `ScopeAt(segment start)` (`:403`);
- threaded values: `OpLabelParam`s added by `threadCrossBlockValues`
  (`cross_block.go:75`);
- constant homes: `loopLabelHomes`, `entryLoopHomes`,
  `segment.loopHomes` (`program_control.go:224-235`, `:363`);
- function entry: `entryLayout` (`abi_location.go:27`), recomputed per
  block by `memoEntryLayout` (`compiler.go:637`); `floatEntryMoves` is
  applied at `emitter_control.go:1102` and again at `compiler.go:272`;
- the format of a home (FP register, or integer bits of a float) is set
  at `emitter_control.go:670`, `compiler.go:557` and
  `variable_float.go:29`, with the binary32 rule in
  `edge_transfer.go:38`.

The block's starting `Residency` is assembled from these at
`compiler.go:607-975`: `OpParam` values claimed in ABI registers,
`EntryReg`/`EntrySlot` values, the Var region mask and constant homes.

Edges re-establish it through `edgeMoves` → `checkedEdge` → `emitEdgeArgs`
(`emitter_control.go:1802`, `:1773`, `:1173`), then the constant-home
writes; jump tables through `emitJumpTable` (`switch_lower.go:274`);
entry through the prologue and `entryLoopHomes.write` (`:1090-1124`,
`:1815`). Edge sizing runs twice: `planEdgeTransfer` at `:962-1019` and
again at `:1181`; `scratchHeld` at `:1017` and `:1238`.

The allocation checker rebuilds the entry state again
(`allocation_check_enabled.go:88-220`), compares label entries by slot
only, so register parameters are not compared (`allocation_check_state.go:161`),
and checks an edge only when it has arguments (`emitter_control.go:1779`):
edges without arguments, Var homes on edges and edges into the entry
block are unchecked.

### Reservations

- Var homes: GP homes exclude a `blocked` list that includes the
  `ImplicitWrites` of sampled expansions (`scoped_variables.go:63-96`,
  `:457`, `:475`); FP homes use `floatRegisters` with no filter, safe only
  because the FP pools leave out expansion registers (no test ties them).
  Output: `HomePlan.Reserved` (union) and `ReservedRegions` (per scope).
- `homeReserved` (`compiler.go:616`): constant homes OR the region mask.
  Nine uses in `compiler.go`, among them the result hint (`:3144`), the
  dying-input reuse (`:3166`), its fallback (`:3198`), the 386 byte pick
  (`:916`) and the call cycle temporary (`:1674`).
- `regionBlocked` feeds `regalloc` `Config.Blocked` per instruction
  (`:707`, `:1201`). `Residency.Claim` and `Prefer` do not consult
  Blocked (`backend/regalloc/allocator.go:298`, `:276`), so callers must.
- Label homes filter the pools by `HomePlan.Reserved` and constant homes
  (`program_control.go:208-223`, `label_homes.go:303`, `:377`).
- Edge temporaries: `edgeRegisters` = pool minus `HomePlan.Reserved`
  (`emitter_control.go:933`); the cycle temporary avoids those, the
  label's registers and the move registers, but not constant homes
  (`:1314`). That is safe today only because FP cycles go through a stack
  slot; the TODO to break FP cycles through a free FP register would have
  to learn constant homes too.
- `edgeCanUseHomes` plans with the unfiltered `target.Registers()` and
  `ScratchRegister` (`:751`, `:773`, `:775`), while emission uses the
  filtered `edgeRegisters` (`:1009`, `:1181`), against the comment at
  `:931`.
- `FixedClobbers` relocation (`compiler.go:3014`) and 386 `pairedMul`
  (`:2008`) rely on the planner's separate `ImplicitWrites` table; the
  predicate compare scratch (`emitter_control.go:1666`) and blinding
  (`hardening.go:246`) rely on save and restore.

Representations in use: `[4]uint64` by register number, `map[Register]bool`,
`[256]bool`, `uint64` over pool indices, `backend.RegisterSet`.

## Proposal

Two compiler-private structures in `compile`, built from decisions the
compiler already makes, and consumed instead of re-derived. Nothing is
exported; `machine.HomePlan` and `regalloc` keep their contracts.

### 1. One entry record per block

```go
// blockEntry is what every edge into a block must establish and what the
// block's allocation starts from.
type blockEntry struct {
	values   []entryValue        // label parameters and threaded values
	region   int                 // Var home region (HomePlan.ReservedRegions)
	loop     *loopConstantHomes  // constant homes live at entry, or nil
	reserved ledgerMask          // registers no edge code may write
}

type entryValue struct {
	register physReg // or -1
	slot     int     // or -1
	words    uint8
	format   homeFormat // fpRegister, integerBits, binary32Bits ...
}
```

- Built once in `lowerControlProgram`, after label homes, the compact pin
  and constant homes are assigned. Aliased labels point at one record, so
  F14 holds by construction. The label→block map is built once and
  shared.
- The block's starting `Residency` is seeded from the record, and from
  `entryLayout` for the entry block, replacing the field-by-field
  assembly at `compiler.go:607-975`.
- **One edge establisher.** `establishEdge(source snapshot, *blockEntry,
  args)` does the parallel copy, format conversions, home writes and
  temporaries, in one place, with its sizing computed once and kept for
  emission. Branch edges, fallthrough, jump-table stubs and the function
  entry (an edge from the ABI state to block 0's record) all call it.
- **The checker checks against the record, independently.** It verifies
  every edge, including edges without arguments, against the record's
  locations and formats, Var homes and constant homes, and that each
  block's start matches its record. It also checks the record itself:
  no two entries share a register, no entry is in a register reserved for
  that block, and formats agree with the label's types. The writers and
  the checker read the same spec, but the checker re-observes what the
  code actually wrote, as it does today.
- **The entry block** gets a record like any other. Whether it may have
  incoming edges when the function has parameters is decided separately:
  the proposed `ir.Validate` rule (TODO, "Loop constant homes:
  follow-ups") forbids it, and the record then asserts it. If it were
  allowed instead, the parameters would be record entries and every back
  edge would restore them.

### 2. One reservation ledger per block

```go
type claimKind uint8 // varHome, loopHome, labelHome, edgeScratch,
                     // expansion, workspace, hardening

type reservationLedger struct {
	claims [claimKinds]ledgerMask // ledgerMask is [4]uint64 by register number
}
```

- Claimants register at the point they decide today: the Var planner
  (per region), constant homes (per block), label homes (per label),
  the edge scratch (per function), and fixed expansion registers (per
  instruction, from the target's `ImplicitWrites`/`FixedClobbers`).
- Choosers ask by purpose: `free(r, forTemporary)` vs `free(r,
  forResult)`. The nine `homeReserved` uses, `regionBlocked`, the call
  and edge cycle temporaries, `edgeRegisters`, `edgeCanUseHomes`, the
  predicate scratch and the 386 byte pick all become ledger queries.
  `Config.Blocked` is still fed from it, so `regalloc` is unchanged.
- A tagged build (`nyanjit_alloc_check`) asserts at registration time
  that no home overlaps an expansion's write set, which replaces the
  sampled `TestHomeExpansionCoversSelection` check with one that covers
  every selected instruction and FP registers too.
- Cost: a few `[4]uint64` per block, combined with OR; today's
  `homeReserved` already caches a `[4]uint64` per region.

## Stages

Each stage is byte-identical on all six targets and both tiers, and
lands only after the gates below.

1. **Ledger, mechanical.** Replace `homeReserved`, `edgeRegisters` and the
   ad hoc pool filters with ledger queries. Behaviour fixes found on the
   way (the `edgeCanUseHomes` plan/emission mismatch) are recorded, not
   made.
2. **Entry records.** Build them; seed block starts from them; the
   checker compares block starts and records.
3. **One edge establisher.** Merge the edge paths and the entry writes;
   compute edge sizing once.
4. **Checker completion.** Edges without arguments, Var homes on edges,
   record consistency, registration-time expansion overlap.
5. **Behaviour fixes, each measured on its own:** the `edgeCanUseHomes`
   mismatch, and FP cycles through a free FP register (TODO, swaps through
   the stack), now a ledger query.

## Gates

- **Listings:** `scenariofuzz` `TestZZListing` on all six targets, both
  tiers, identical except the 5 known-unstable Go-managed rows.
- **Semantics:** the generator differential against `irinterp` (native
  arm64, the others under QEMU), the tagged allocation checker, the root
  and backend suites, vet including 386.
- **Historical faults replayed:** re-plant f818, R10, F14, the binary32
  edge transfer, the 11-24 move-source clobber, jump-table edges without
  the checker and the entry-block parameter edge. After stage 4 each must
  be caught by the tagged checker, not only by a differential that happens
  to hit it.
- **Compile time:** same-binary and default comparisons per
  `nyanjit-jit-bench` on every `workload.All()` cell, both tiers; the
  rule is no measurable cost. The baseline tier runs none of this code
  and must stay within its controls.

## Alternatives rejected

- **SSA at the IR or in the front ends:** both tiers would pay for it,
  and the baseline tier relies on Vars being Vars. wao measured
  front-end SSA against Vars on 2026-11-10: Vars compiled 25-30% faster
  with 6-17% smaller code. It would also not remove these bugs: block
  parameters still become edge moves and reservations.
- **A whole-function allocator** (`regalloc.Online` port): stopped at
  +5-14% compile time (ARCHITECTURE "Compilation tiers").
- **More tests only:** the history shows each check catching some
  instances while the next feature adds more.
- **Putting the ledger or records in `regalloc` or `machine`:** public,
  stable API; nothing here needs to be public.

## Risks

- **Compile time** in the hottest code (`compiler.go` block allocation,
  edge emission). Stage 1 is mechanical so that its cost is measured
  alone.
- **Diff size:** `emitter_control.go` is 2,402 lines and `compiler.go`
  3,687. Stages keep each round reviewable.
- **Checker independence:** the checker must observe written code, not
  trust the record; the record's own consistency is checked separately.
- **The Online path** (`NYANJIT_INTERNAL_ONLINE_ALLOCATION=1`) makes its
  own label homes and is left out; it keeps working as it does today.

## As implemented (2026-11-24)

- `compile/register_claims.go`: `functionClaims` (every Var home, the
  workspace base under StackNoUse; label-home pools and edge temporaries)
  and `blockClaims` (the region's Var homes and the block's constant homes
  as one mask, so `home` is a single inlined test). Claims are kept as
  masks; the per-kind ledger of the proposal was not needed, since every
  chooser asks one of two questions.
- `compile/block_entry.go`: `blockEntry` per block, `Emitter.blockOf`;
  aliases share the record. Block starts are still seeded through
  `EntryReg`/`EntrySlot`, which `lowerControlProgram` now writes from the
  record.
- Edges: `beginEdge`, the edge code and `finishEdge` for jumps, both branch
  sides (with or without edge code) and jump-table stubs; the checker now
  models a branch's predicate, checks edges without arguments, Var homes
  across every edge, the entry records (`checkBlockEntries`) and reports an
  edge into the entry block of a function with parameters.
- Not done: edge sizing still runs `planEdgeTransfer` twice (same function,
  same inputs, so not a divergent fact); no registration-time expansion
  check (the checker compares every Var home after each instruction); the
  prologue's entry moves stay in the prologue.
- Results: JOURNAL 2026-11-24 "Block-entry records and a reservation
  ledger".

## Questions decided on 2026-11-24

All three were answered as recommended (stages 1-4 as one round, Online
path out of scope, implemented by Claude).


1. Approve stages 1-4 as one round, with stage 5 as separate rounds?
   (Recommended.)
2. Leave the Online path out of scope? (Recommended: it is an internal
   diagnostic and has its own homes.)
3. Who implements: me now, or Codex after 26 Nov with me reviewing?
