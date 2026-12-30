# Compiler Architecture and Implementation Evidence

This is the internal guide for changing NyanJIT's compiler, targets and runtime integration. Consumer contracts live in [README.md](../../README.md), the [IR specification](../../docs/ir.md), [compilation tiers](../../docs/dual-tier-design.md), [sealed programs](../../docs/sealed-programs.md), [CPU profiles](../../docs/cpu-profiles.md), [backend operations](../../docs/backend-parity.md), [SIMD](../../docs/simd-design.md) and [hardening](../../docs/optional-hardening-design.md). Target encoder contracts remain in `backend/target/*/FORMS.md`.

Implementation decisions and historical acceptance evidence formerly spread across `docs/` are consolidated here. Current mechanisms are described first; dated measurements and archived checklists establish what was tested at the time, not a fresh acceptance claim. Pending statuses in archived records are historical: use [TODO.md](../../TODO.md) for current follow-ups and recheck code before acting on an old roadmap.

## Contents

- [Compilation tiers](#compilation-tiers)
- [Scopes and variable homes](#scopes-and-variable-homes)
- [Floating-point lowering](#floating-point-lowering)
- [SIMD lowering](#simd-lowering)
- [Layout, effects and execution](#layout-effects-and-execution)
- [Verification](#verification)
- [Historical measurements](#historical-measurements)
- [Backend parity validation](#backend-parity-validation)
- [Target validation records](#target-validation-records)
- [Compile-time baseline](#compile-time-baseline)
- [Register views and overlays (plan)](#register-views-and-overlays-plan)
- [Document provenance](#document-provenance)

## Compilation tiers

The root Builder uses one scope/dominance/Var dialect. Label arguments remain available to raw IR front ends; Builder merges use Vars. The tier belongs to the cached `compile.Target`, not to `compile.Func`. A bound Builder drives `compile.Stream` with reusable `ir.Segment` storage. Unbound Finish produces a reusable sealed program accepted by either tier.

`builder` depends on `ir`; `compile` depends on `ir` and the public backend module. A per-operation sink was rejected because pointers/slices escaped through it (14-39 ns plus an allocation per operation in the prototype), it froze a wide protocol, and importing compile from builder introduced cycles. Block-segment handoff measured about 0.2 ns per operation. The early proposal's 16-byte per-value record became 20 bytes because literals and Add/Sub operands also support Carry and address folding across segments.

The optimized path seals, promotes eligible Vars, threads cross-block uses, selects instructions, allocates registers/spills, lays out physical code and assembles. Threading a validated program gives a valid one, so its result gets `ir.Analyze` rather than a second validation; promotion's output is unvalidated, so threading it is sealed (validated), and the checker build (`nyanjit_alloc_check`) validates every threaded program. Threading writes its instructions in place over promotion's output when that has room, and otherwise into pooled storage, which `Lower` returns once the unit is built: a `Unit` keeps only its borrowed origin, arity, parameter bits and whether promotion ran, and lowers the origin again for `ListingSymbolic`; the poison build overwrites returned storage. The selection verifier (`compile/select_verify.go`) interprets both sides of each selected fragment; it runs in the checker build and in package compile's tests only, since it is 6-18% of a straight-line compile. Var promotion uses Braun-style construction: Set defines a value, Get reads the reaching definition, and merges become internal block parameters. It preserves homes for loop-carried state under the per-block allocator, FP state crossing blocks, and Get feeding a CallGo target; backend-limit failures retry with homes. Internal `NYANJIT_INTERNAL_VAR_PROMOTION=0` disables promotion and `strict` makes its errors fatal. On arm64, innermost loops with a call-free iteration keep their FP constants in constant homes, reserved FP registers written on loop entry and after calls (`compile/loop_constant_homes.go`, [design](loop-constant-hoisting-design.md)); `NYANJIT_INTERNAL_LOOP_HOMES=0` disables them. These switches are implementation diagnostics. Each block has one entry record (`compile/block_entry.go`: label parameter registers, slots and words, constant homes, the amd64 compact pin), shared by labels bound to the block; every edge establishes it through one begin/finish path, which the allocation checker follows. Register reservations come from `compile/register_claims.go`: `functionClaims` for label homes and edge temporaries, `blockClaims` (one mask of the region's Var homes and the block's constant homes) for every chooser inside a block ([design](block-entry-and-reservations-design.md)).

**SSA label slots.** A rotation can join several parameters of one label
into the same value class. Each class keeps an ordered list of its spill
slots. The first use at each label starts at the head, and later uses at
that label advance to distinct slots. The list grows only when simultaneous
demand increases. Validated edges join equal types, so the slot width is
constant within a class. Record indices are independent of frame offsets,
including any words reserved for Vars. The four scratch arrays share the
label-class buffer and each has at most `min(params, maxSpillSlots)` entries.

**386 SSA pair transfers.** A block parameter in two reserved words
already has a durable copy. The direct allocator exports its entry slot.
A jump consumes the exports and can discard its nominal result pair.
An identity transfer emits nothing. The wide-edge pass snapshots moving
sources below the end of label storage before writing destinations, so
swaps and repeated sources keep their parallel-copy semantics. Fresh
exports above that range are already disjoint. Sizing uses the same
classification as emission.

**Direct SSA call shuffles.** A register without an SSA owner can still
hold a live Var. To break an integer argument cycle, prefer a free non-home
register. If none is available, a Var register listed in `callHomeSaved`
has already been spilled by `beforeHomeCall` and will be reloaded by
`afterHomeCall`. Only that call's saved homes qualify. Loop constants,
fixed destinations, pending move sources and registers with SSA owners
stay unavailable. If neither choice is possible, use a temporary slot.

The baseline records compact operations with payload arenas, computes block/dominance/loop information and cross-block liveness, then allocates and encodes in layout order. Within blocks it uses next-use eviction with clean values first, rematerializes eligible constants, and chooses GP/FP banks from definitions and consumers. Vars receive slots; weighted hot Vars are pinned and others cached. First arrival fixes label state (blocks are allocated in layout order, except that a block no edge has reached waits for a predecessor an edge has reached, see *Late blocks* below), loop headers use their forward entry, and later edges reconcile through `baselineEngine.edge` and `resolveMoves`, with out-of-line taken-edge stubs when needed. The SSA emitter uses `regalloc.PlanEdgeTransfer`. Handwritten sizes must match the exact emitted operand-dependent forms.

**Late blocks (`allocate`, `readyBlock`, `allocateBlock`, `spliceBlocks`).** A block's entry state is fixed once, by the first edge that reaches it (`fixState`), or by `fixDefault` (parameters in registers, every value and part in memory, `blk.deflt`) when `allocBlock` gets to a block no edge has reached. In a translated region the guest back edge is `G -> budget block X -> target`, with X in the cold list after every guest block, so a target that nothing earlier in layout branches to (a late block: every reachable predecessor has a larger index) was always allocated from `fixDefault`. `allocate` now keeps, per block, `done` and the span of `a.main` and `a.declStores` its allocation appended (`bSpan`). When the next block in layout order is unfixed it calls `readyBlock(u, depth)`: for each reachable, not allocated predecessor q of u, an unfixed q is first readied (depth-1, while depth is above zero; `Func.LateBlockSearchDepth`, clamped to 255 in `compileOptions`), then a fixed q is allocated (`allocateBlock`), whose edge to u fixes u's state from the registers q really ends with, as a forward edge would; the search stops when u is fixed, and `fixDefault` runs as before if it never is. A search marks each block it tries with the depth it was reached with (`readyMark`, one generation per top-level call): a block is retried only with more depth left, so a lattice of unreached blocks costs depth times its edges (`TestLateBlockSearchLattice`).

Invariants. A processed block was reached from the entry through allocated blocks only, so every dominator of a block is allocated before it, which layout order does not give for default blocks. `a.next`, the next reachable block in layout order, is what jump elision and the fall into the epilogue use, and the final order of `a.main` is layout order, so both stay right: `spliceBlocks` rebuilds `a.main` after the reserved prologue records and `a.declStores` (declaration stores are matched to their parts by order of appearance, `resolveDeclarationStores`) from the spans in layout order, and returns `ErrBackendLimit` when the spans do not add up to the records (not reachable by construction; `SpliceMismatch` in the test export file shows the refusal). Stubs and labels have no position in the stream, so their order does not matter. Nothing is spliced when every block was allocated in layout order (`a.reordered` false), and the output is then byte-identical to before. Every use of a position in `a.main` across blocks was checked: `cmpAt`/`fcmpAt` are per block (`cmpBlock`), `reloadsStore` and the flag helpers read only the current block's tail, and `finish` runs after the splice.

The guard (`fixState`, `late := a.block > t`). A block first reached from a later block caches only the Var parts it reads before setting them (`partReadFirst`): the registers the budget edge holds are those of the guest block that is leaving, and a part the target does not read first costs a register through the target's hot first block and a spill inside it (qsort +3% without the guard, -0.8% with it). `partReadFirst` is the second half of `partIn`, which `partFirstReads` fills with each block's first reads when the function has a call or a late block (`lateEntry`: a reachable block other than the entry whose predecessors all have larger indices); before 2026-12-11 only with a call, and without one the half held the parts the block sets. Loop-entry loads are not made for such a late arrival. The measured effect is small after the 2026-12 register work: qsort's hot region had five back-edge-only blocks whose budget edges carried one store each, and the ceiling for any back-edge technique is about 5% of qsort, most of it the budget block's own work. Landing measurements (2026-12-11, nyanvm 5ca96bc, which counts the budget at loop headers): TestCodeQuality 5,620 to 5,605 host instructions; the six `/bench` kernels equal within their spread (qsort 59.8 to 59.8 ms); the 99 captured region programs 23,107 to 22,944 instructions at depth 0 (depths 1 and 4 the same, 255 saves 9 more); the six-target listing differential changes no existing row, and on arm64 in `NYANJIT_INTERNAL_OPTIMIZED=ssa` mode the same five scenario/7 arity-6 rows as the design round. Tests: `compile/baseline_late_block_test.go` and `_linux_test.go` (depths, guard, declaration store order, splice mismatch, Stream equals Lower, negative depth, the lattice cost, execution against irinterp at both tiers) over the `region-late` workload (`instrument/workload/region_late.go`), with the engine's view through `compile/export_late_block_test.go`.

Baseline emission calls target ByteAssembler methods directly, reusing target constraints, frame/literal finishing, reports and Templates. This avoids the optimized physical Stream/Visit/layout path. Vectors and masks are scalarized with the shared legalizer; scalar segments avoid that work until needed. Raw vector/mask label parameters are unsupported by a baseline Stream. Baseline managed frames and hardening use the optimized tier's acceptance and runtime contracts, with different code. On 386 baseline 64-bit values live in XMM registers; optimized integer lowering uses GP pairs.

The earlier proposal said indexed views would stop using private label parameters and that baseline managed calls were absent. Implemented behavior supersedes both claims: checked indexing retains the success-edge base/index parameters for hardened clamping, and baseline supports managed calls on all six targets. Scope-entry splits now happen when a block is emitted; dominated values cross without synthesized capture Vars. Do not restore removed JumpArgs/BindParams APIs or proposed dual-mapped arenas from old design discussions. Batched strict W^X `Arena.BindAll` was chosen first.

The backend's reusable Online/Batch allocator protocol is separate from compile's faster direct allocation path. The experimental compile port exceeded its +5% cost gate (+5..+14%) and was stopped. See [scopes/allocation memory](LTM/scopes-and-register-allocation.md) before revisiting that decision.

The original tier investigation measured a 1,270-program corpus: 88% of values had one use, 82% were consumed by the next instruction, and 0.7% crossed a block outside edge arguments. A naive cache without liveness generated 6.3 times the frame traffic; exact use counts cut that traffic by 74%, with true liveness/next-use eviction best. Those observations motivated compact recording plus analysis rather than a separate user-managed register API, Drop hints or a purely streaming register cache. They are historical design evidence, not universal workload statistics.

Key files: `builder/segment.go`, `compile/stream.go`, `compile/var_promotion.go`, `compile/cross_block.go`, `compile/baseline_analysis.go`, `compile/baseline_alloc.go`, `compile/baseline_emit.go` and `compile/baseline_*target.go`.

## Scopes and variable homes

A Get may lend a register home to its snapshot; destructive arithmetic must relocate or spill a still-live snapshot before Set overwrites that home. Adjacent Set can coalesce with a producer only when the old snapshot is dead. Add/subtract zero becomes an identity copy. Jumps without arguments must not materialize a bookkeeping zero.

Home planning accounts for ordinary temporaries separately in each bank, including constants, Get/Set producers and all three FMA operands. Inner homes take priority under pressure; unused outer homes can spill at Enter and reload at Leave. Clean homes need no redundant writeback. Straight-line return preferences must not displace an occupied parameter home; control-flow home planning keeps result resources available for its exit machinery.

Scope transitions reserve the destination region before relocating snapshots or restoring homes, including FP homes in scope-only fragments. Edge planning and emission use the same scratch pool, excluding homes and workspace bases. Cycle slots reload directly to destinations; FP bank copies must preserve scratch that already holds a completed destination. Entry saves, workspace-only returns, edge accesses and ABI resources all contribute to actual-access reporting. Merely reserving a home slot does not touch memory or imply a frame.

Historical compact HomePlan representations used sparse per-region `RegisterOverrides` and `HomePlan.Lookup(region, variable)` rather than copying dense Regions. Agreement tests caught an uncached-compact fallback reading only Regions. Public names and representations may evolve; consult current `backend/machine` and `backend/regalloc` before changing a representation. Scope/next-use/FP-home analyses are computed incrementally or once, with lazy capture eligibility and ownership lists avoiding whole-function rescans.

In the optimized tier, sibling scopes share Var storage through a two-class ancestor-first layout (`compile/variable_slots.go`). Memory-backed Vars of a scope follow the memory-backed Vars of their ancestors; register-only Vars of a scope follow their ancestors' register-only Vars and every memory-backed Var of the scope's subtree, so the slots that lowering actually accesses come first and siblings start at the same offsets. A home is memory-backed when no register holds it in its own region, when a nested scope changes or drops its register under pressure, or when a call clobbers its register (a managed C call counts the Go ABI bridge's clobbers). Within one scope and class, Vars follow their first Get or Set, so renumbering Vars does not move them; Vars without one follow, ordered by declaration and initial values. The layout is O(V + S), plus a sort of scopes not numbered in first-use order. It is allocation-free when warm, including programs with calls of up to 16 arguments. Builder programs never reach the sort, because a Var's declaration is its first use. Register overrides carry their Var's slot, so the planner rewrites the overrides of Vars whose slot moved; `HomePlan.Lookup` is unchanged.

Programs whose Var-owning regions form one ancestor chain keep the ID-order layout and the old output byte for byte, and the planner skips the backing bookkeeping for them. The baseline tier still reserves fixed storage for every declared Var word. The allocator budget is 4,096 logical words (4,095 for ARM64 control flow), shared with parameters and temporary spills, and a 64-bit Var needs two words on 386. The budget now counts simultaneous regions in the optimized tier, so 4,100 sibling one-word Vars compile and run on every target; a chain of that size is still rejected. Raising Stack.BytesAvailable does not raise this limit. Managed-frame and edge/ABI requirements impose separate limits. Hotness-ordered first fit was tried in earlier rounds and dropped: it bought no aggregate code size at about twice the planner cost. The ancestor-first order can push a hot child Var past a short displacement when many ancestor Vars are memory-backed; the 300-root fixture with reversed Var IDs grows RISC-V code by 660 bytes and LoongArch by 496 against the ID-order layout, while per-target totals fall.

The 2026-11-07 scope-relative experiment passed targeted execution but was not retained: 38 LoongArch configurations lost R19/R20 address-expansion clobbers when frames/spill offsets shrank. That exceeds the handoff's gate allowing report changes only to spill/frame sizes. The fixed-storage rule stayed current until the 2026-11-10 layout described above; the baseline experiment was not started. See the [experiment record](JOURNAL.md#2026-11-07--scope-relative-var-slots-stage-1-rejected-by-report-gate).

The 2026-11-08 retry allowed those clobber removals and passed its broad differential, native checks and confirmed compile-time gate. It was also rolled back: a valid program with sibling scopes and reversed Var IDs increased RISC-V code from 18,024 to 18,228 bytes and LoongArch code from 16,080 to 16,304, while frames shrank from 5,136 to 4,944/4,928 bytes. Scope-relative bases can move frequently accessed child homes to higher offsets when ancestor Vars have later IDs; a smaller maximum does not guarantee smaller code. The no-code-growth acceptance rule blocked that prototype, and stage 2 was not started. The acceptance rule later became aggregate per-target totals with every growing program listed. Evidence: `.agents-workspace/tmp/scope-slots-20261108/report.txt`.

Critical regressions include reserved homes overwritten by 386 multiply/select scratch, ARM AND facts taken at the wrong encoding width, missing amd64 Go-call R15 clobbers during GC, and loss of the workspace base under StackNoUse. Parameters seven/eight on amd64 must use fallible ABI lookup, not index a six-register array; the RISC-V Go argument bank has sixteen registers, not the earlier nine.

Key files: `compile/variable_codegen.go`, `compile/home_candidates.go`, `compile/scoped_home_test.go`, `compile/allocation_online_homes.go`, `backend/regalloc/` and `compile/varfuzz/`.

## Floating-point lowering

Scalar FP uses IEEE bit-pattern Values; native ABI FP passing is a separate boundary feature. The original improvement sequence was exact-product selection, shared literals, then FP residency. `ir.OpFProductError(A,B,C)` uses FMA(A,B,-C) when the profile permits, otherwise separately rounded Dekker steps. C must be the correctly rounded product of finite well-scaled inputs without split/intermediate overflow or underflow; validation checks structure, not those numeric preconditions. Hidden Builder provenance was rejected because Programs are public.

Use analysis assigns resident FP results to the bank shared with SIMD. Bit-preserving GPR copies are cached by value ID and consuming width; FConvert uses its source width. Integer operations, predicates, calls and returns introduce bank boundaries. Wrong-bank hints must be rejected even when the hinted register is free. Sign/absolute operations use native FP or mask forms for FP consumers; general bit manipulation stays integer.

Expansion temporaries remain reserved. The original volatile home sets were XMM3-14, ARM V0-7/V19-29, RISC-V F3-7/F10-17/F28-31 and POWER F3-13; Go's XMM15 zero register and partially preserved ARM V8-15 are excluded. On 386 homes use XMM3-7 and XMM0-2 scratch. FP32 storage is one four-byte 386 slot and FP64 two; XMM residency does not change that width. Label cycles use reserved XMM scratch rather than truncating GP copies. Calls conservatively spill FP/vector state.

### Literal pools and reach

Pools deduplicate read-only constants after the final return. Scalar four/eight-byte literals are naturally aligned; vector/mask operands retain their required alignment. Older measurements below used the original sixteen-byte pool scheme. Data/padding directives are excluded from instruction budgets, but grouped frame statements and spills are counted. Bytes become read-only with RX publication.

| Target | Scalar pool access |
|--------|--------------------|
| amd64 | RIP-relative MOVSS/MOVSD |
| 386 | Absolute MOVSS/MOVSD, rebased per binding |
| arm64 | Literal LDR S/D; LDR Q for SIMD |
| riscv64 | AUIPC X31 plus FLW/FLD |
| ppc64le | LR-preserving PC acquisition through R11/R12, then LFS/LFD |
| loong64 | PCADDU12I plus FLD.S/FLD.D |

POWER8 needs six instructions to acquire PC without a TOC assumption. Managed literal leaves reserve a frame so the unwinder finds saved LR while the sequence temporarily puts local PC in LR. One base per function is deferred until allocation, call survival and LR scheduling can be handled together.

ARM literal LDR has a signed nineteen-bit word offset. Far access is ADR/MOVZ/MOVK/ADD-SXTW/LDR using a signed 32-bit relative offset, independent of mapping/page base; larger reach fails with ErrBackendLimit. Compact once, then alternate literal-load growth and out-of-range short-branch growth until neither changes. Both promotions are monotone. RelaxBranches itself only shrinks branches. Resolve branches/pool offsets after convergence; finishLiterals must not resize existing instructions. The regression puts a pool sixteen bytes inside reach before TBZ growth pushes it outside; check backward edges, growth before the load, stable repeated PCs and byte/text sizes.

386 `Reloc386Literal` records identify code-local pool offsets. Each Bind links symbols, maps RW, patches a fresh copy to that mapping, then seals RX/registers the frame. Check load shape, complete literal footprint and 32-bit address range. External resolvers receive no code-local pseudo-symbols. Template.Bytes returns ErrCodeBaseRequired without a final base; Bind, LinkAt, machine.LinkRelocationsAt and execution.MapWithRelocations supply the appropriate binding paths.

### Representation-specific corrections

POWER8 XSCVDPSPN defines word zero, leaving the following words undefined, so `xxsldwi vs0,vs0,vs0,3` precedes MFVSRWZ. POWER9/10 can use the short form. Source references are [ISA 2.07B, printed page 412](https://ibm.ent.box.com/shared/static/jd5w15gz301s5b5dt375mshpq9c3lh4u.pdf) and [ISA 3.0C, printed page 541](https://files.openpowerfoundation.org/s/eRGYZi56BXmCSY7/download). RISC-V binary32 copies retain NaN boxing; POWER stores singles in double-format FPRs. RISC-V sign injection lists fmv/fneg/fabs when sources match, otherwise fsgnj/fsgnjn/fsgnjx with S/D suffixes.

386 P2 streams paired shifts/rotations, multiply and Select through durable homes with only three volatile GPRs; EBP remains workspace. SHLD/SHRD handle cross-word shifts, multiply retains low results in a reusable slot, and Select processes words through a full-width mask. Wide symbols retain both immediate halves; memory addresses use the low native pointer word. Baseline math digests compare 56 function/width combinations over 145 inputs with canonical NaNs and retained signed zero; do not confuse earlier helper-call IDCT counts with later inline cosine counts.

Key files: `compile/literals.go`, `compile/report_fp.go`, `compile/math_budget_test.go`, `backend/machine/`, `backend/target/*/` and the 386 FP/relocation execution tests.

## SIMD lowering

Consumer shapes, semantics, feature queries and examples remain in [SIMD documentation](../../docs/simd-design.md). Internally, chunks share the scalar FP residency bank, split logically rather than requiring consecutive physical registers, and spill with full-vector width/alignment. Allocators own preservation; emitters do not blanket-save clobbers. The conservative call/syscall policy spills native vectors. AAPCS64 preserves only low halves of V8-V15; LP64D preserves only low halves of f24-f31, so those aliases cannot preserve a live 128-bit vector.

Native constants use aligned pools and user memory uses unaligned-safe accesses. amd64 XMM15 is never an expansion temporary. 386 two-address plans preserve an aliased right input in XMM1; XMM0 supports rotate/extract/insert and XMM2 GP-pair edges. FP/vector pressure competes for the five XMM3-7 homes. ARM distinct-destination immediate rotations can use two instructions (USHR+SLI or SHL+SRI); aliased destinations use opposite shifts/OR through V30.

Current control-flow/Var legalization scalarizes vectors and masks; native label homes, vector ABI boundaries, scalable predicates, wider native ISAs and floating/reduction extensions remain separate roadmap subjects, not implemented promises. Planned preserved-bit call data and Windows/SVE/RVV state rules in the former design are requirements for future ports, not claims of support.

LoongArch LSX aliases vr0-31 low halves with f0-31. f8-23 are shared homes, f0-2 expansion scratch, f3-7 excluded and f24-31 cannot keep full vectors across calls. Each vector takes two 64-bit storage words. Native forms include unaligned loads/stores, PC-relative constants, lane transfers, arithmetic/bitwise/multiply, all integer immediate shifts/rotations and guarded variable shifts. Shift saturation checks the full unsigned count before hardware masking. Compares are one VSEQ, VSLT or VSLE (VNOR adds NotEqual) or one quiet VFCMP for every float condition, a mask select is VBITSEL.V, and mask packing is VMSKLTZ into vr0 and VPICKVE2GR.WU; the baseline engine uses them all, the SSA tier only byte equality. Carryless products scalarize. Reports use shared F-register names and actual temporary writes. Go assembler goldens and QEMU pin LSX words because x/arch loong64asm v0.32.0 has no LSX decoder; the Volume 2 manual was a TBD stub in the recorded review.

Tests need independent lane oracles, native/forced-scalar modes, all-ones/INT_MIN/zero lanes, in-place and partial overlap, high-bit counts, result feedback, reload pressure and call clobbering. Shift tests batch all counts 0-255 across widths and lane shapes. Carryless selectors must cover all four combinations at 128/256/512 bits, including low/high polynomial word order. Scoped-var fuzzing does not generate vectors; dedicated tests remain necessary. Planned floating operations require NaN-class comparisons, signed-zero distinctions, fused/separate-rounding contracts and fixed-tree reduction oracles.

### SIMD roadmap contracts

The former public design mixed implemented operations with the proposals below. These remain internal planning material, not callable API promises:

- Additional integer operations: AndNot, Neg, Abs, signed/unsigned Min/Max, saturating Add/Sub and signed/unsigned MulHigh.
- Floating lanes: FAdd/FSub/FMul/FDiv/FSqrt/FMA/FMulAdd, FMin/FMax, relaxed minimum/maximum and FAbs/FNeg; general mask And/Or/Not, AnyTrue/AllTrue and Blend; dynamic Swizzle; narrowing/saturating narrowing, integer/float conversions and Bitcast; integer and FP reductions; partial/gather/scatter memory; native vector entry/exit ABI.
- Wider AVX2/LASX, POWER VSX lane-number translation, RVV and armv7 integer NEON; later AVX-512/SVE predicate allocation, checked scalable vector length and masked memory. Recognition of a CPU extension does not establish these lowerings.

Proposed floating semantics are round-to-nearest ties-to-even with subnormals, NaNs compared by quiet class rather than payload/sign, strict minimum preferring -0 and maximum +0, and strict NaN propagation. Relaxed min/max may select either operand for NaNs or mixed-sign zero. Float-to-int rounds toward zero, saturates overflow and maps NaN to zero; relaxed conversion leaves out-of-range results unspecified. FMA requires single rounding and must reject unavailable fusion until exact software support exists; FMulAdd may fuse or round separately. Lowering must establish and restore the required FP environment, with calls invalidating assumptions; armv7 NEON flushing cannot satisfy the strict rule and needs scalar VFP/software fallback.

FReduceAdd's proposed order is a fixed pairwise tree: add adjacent lanes, repeat on partial sums, carry an unmatched final lane unchanged, and add no synthetic +0 leaf. It is not a left fold. Integer reductions wrap at lane width. Narrowing keeps lane count and halves lane width; Swizzle zeroes out-of-range lanes. Partial loads zero inactive lanes without accessing their addresses; partial stores touch active lanes only, with runtime count clamped to lane count.

Proposed SVE code records assumed vector length in bytes and may emit an rdvl/trap entry check; without a check the caller must ensure that length every invocation. NEON/SVE interchange is never inferred solely from feature flags. Preserved-bit call data must model AAPCS64 low halves, Windows x64's low 128 bits of XMM6-15 plus unwind records, destructive wider AVX calls/vzeroupper, SVE predicate/upper-Z clobbers and RVV configuration ownership. These are requirements for future ports, not present support.

The earlier illustrative future examples were SAXPY with FMulAdd/scalable tails; byte reduction through widening plus uaddlv/psadbw; saturating conversions (NEON fcvtzs maps NaN, 3e9, -3e9, 1.9 to 0, INT32_MAX, INT32_MIN, 1, with x86 overflow/NaN fixups); and strict/relaxed floating minima. Their PCs, register choices and performance were not established. Implemented integer examples remain in the consumer SIMD reference.

## Layout, effects and execution

Selection keeps semantic operations until the target can choose immediate/fixed-register forms. The physical emitter owns order, PC accounting and flag facts; byte/text visitors encode that same plan. Invalid used fields must fail before truncation, sizes must agree, and effects include hidden expansion writes. Calls/syscalls kill their actual flag facts; MOVZX masks do not create flags. 386 OF liveness protects ADD feeding JO.

Selection propagates fixed call-register preferences through eligible producers, reuses dead operands, folds addresses and leaves fixed CL/RAX/RDX or paired-386 constraints to allocation. Preserved GPRs follow volatile ones; a C entry first evicts a value already backed by a slot rather than immediately paying entry saves. A live-across-call value moves to a free preserved register before spilling. Exposed homes reload after callees may mutate them. Wide carry/high products stay semantic until selection: eligible POWER carry chains use addc/adde or subfc/subfe, consume scalar carry's low bit, and fuse single-use carry extraction only when provenance still matches. Shared carries remain explicit values.

Call-boundary Signatures (R3 stage 1, byte-identical to the float-mask tree). `abi.Signature` is the boundary description everywhere above the lowering: `ir.Program.Signature` (nil lists derived by `ir.entrySignature`; listed words validated against the OpParam and return widths in `validateEntrySignature`), `ir.Instruction.Signature` on OpCallC/OpCallGo (`validateCallSignature`, mirrored by the stream checker's `callSignature`), `CallSpec`/`CallEffect`/`EmissionReport`/`EntryLayout`, `CodeOptions.Signature` and `SelectedProgram.Signature` (result delivered in an FP register). Inside `compile` the lowering keeps its old bit mask as the unexported `floatPassing` (bit i = argument i, bits 62/63 = binary32/binary64 result): `callFloats` derives it from an IR call, `signatureFloats` from any signature, selected calls carry it in `Imm`, and `callSpec(arch, kind, flavor, count, words, floats)` rebuilds the normalized spec lowering preflights (64-bit WordUnsigned/WordFloat words, native-word widths on 386, one result word), so the call-plan cache key is unchanged. The entry's signature reaches lowering through `compileOptions.setEntry`: `lowerSSA` takes the sealed program's derived `Signature()`, `lowerBaselineSource` hands the engine `source.Signature` (`baselineEngine.entry`, derived in `checkFloats` from the engine's params and returns when nil), and `Emitter` takes the last fragment's result words. Entry layouts come from `abi.ClassifyEntry`'s own register tables; `backend/abi/testdata/classify_base.txt.gz` pins every placement against the pre-Signature callbacks. Stage 2 (extension by kind) lives in `compile/signed_words.go`: `signedCallArguments` marks the WordSigned C arguments a target's caller extends (amd64/386 8 and 16 bits, ppc64le 8-32, riscv64/loong64 8 and 16 with every 32-bit argument still extended by the older rule, arm64 none; nothing under a ZeroExtendedNarrow effect or for Go calls); the baseline engine records the mask per call record in `signedCalls` (sorted side table, so programs without WordSigned pay nothing) and sign-extends in the argument registers after the moves (`extendSignedArguments`; 386 through EAX into the stack word, gateway slot or area record, `i386SignedWord`), and SSA selection inserts `SelectedSignExtend` (plus `SelectedNarrow` to 32 on 386) before the call, ahead of `bridgeManagedCCalls`. A C entry's narrow WordSigned result, and a 32-bit WordUnsigned one on riscv64 and loong64 (their psABIs extend unsigned int from bit 31), is sign-extended to the register at every return (`entryResultExtension`; `signExtendResult` in the engine, `entryResultMoves` beside the float result moves in the SSA pipeline), except under Func.ZeroExtendedNarrow; `execution.Code.call` re-extends a narrow integer result by its Signature kind (`resultExtension`), so Code.Call results are the same on every target. Incoming narrow values (entry parameters, call results) are zero-extended as before. `WordPointer` lowers as an integer word until stage 3 (multi-results, 386 packed Go layouts, Bind encoding of kinds).

POWER tracks CR0 and XER independently. Logical operations preserve carry; immediate arithmetic right shifts kill carry but preserve CR0, while register-count shift guards overwrite CR0 and arithmetic forms also kill carry. Register-count rotations preserve both; comparisons preserve XER. Carry tests copy XER to volatile CR7 while preserving CR0 (POWER8 mfxer/srdi/mtcrf; POWER9/10 mcrxrx and CA32). Identity/widening aliases are width-proven; truncation must not invent them, and high-word sign/zero facts must not invent binary carry.

For a signed comparison against zero after a 32-bit multiply, OR or XOR on ppc64le, SSA predicate selection keeps the sign extension. The record form `extsw.` sets CR0 from the signed word. A zero-extended register image gives the wrong sign for words with bit 31 set. Folding the extension into `cmpwi` would compute the predicate correctly but lose the record-form branch. `TestPPC64CRResultPredicates` checks both the listing and execution on boundary values.

PPC PreferCompactLoops uses CTR only for natural countdown loops whose counter uses, dedicated-counter effects and individual CFG flag liveness permit it. Counters in R11 and R12 are excluded because body expansions may overwrite these temporaries implicitly. External entries initialize CTR, backedges bypass initialization and fallthrough restores the GPR counter to zero. Calls, overlapping CTR loops, side entries, early exits and observable counters retain the original form. Out-of-range bdnz relaxes through flag-preserving bdz/b. ARM can use SUB/CBNZ when outgoing flags are dead, and RISC targets use direct register branches; amd64 LOOP selection has its own register/flag constraints.

Preserved-register planning must account for FP-to-GPR and late edge writes; repeat lowering with required saves when an unsaved write appears. Check resolved writes before allocating owned output even when literals still need finishing, then recheck writes exposed by the finished pool. Branch/literal passes return scratch on success and error, avoiding aliasing that lets a later clear erase live instructions. New source fields must participate in packed storage, side tables, decode and tests; packed and located sizes are Go-host properties (56/136 bytes on a 64-bit host, 52/88 on a 32-bit host). Packed PCs and slots use signed 32-bit fields; outliers keep full-width values in the instruction's side-table entry.

Narrow-memory lowering may retry once with bytes when a native plan exceeds register/frame limits. Widen a 32-bit address before adding byte offsets on a 64-bit target. Discarded loads still perform the access. Go Data alignment promises and public unaligned-access semantics are independent of this retry policy.

Vector legalization reserves owned instruction storage from a bounded count of native pieces, scalar fallbacks, lazy extractions, lane packing, Vars and stack zeroing. The still-unused boundary table marks extractions counted once, then lowering overwrites it with actual instruction boundaries. Conservative unused capacity above max(64 instructions, one quarter of the result) is compacted. There is no separate global instruction-buffer pool outside the scratch accounting.

The optimized emitter can omit a narrowing only when the preceding physical instruction already guarantees the required zero extension. Complete variable-count expansions and boolean compares normalize their own results; raw RISC-V/LoongArch immediate word rotations may sign-extend and do not qualify. Native 32-bit x86/ARM writes and masked POWER rotates have target-specific proofs. A skipped word mask must alias word-width sign/carry/overflow facts; the 386 mask facts describe its 32-bit register image instead. A 386 paired flag-only branch trial may use StackNoUse workspace, with reserved slots and workspace size handled by the ordinary fragment path.

Callable Go-target provenance is proved on the validated, symbol-bound source before Var promotion or cross-block threading can replace snapshots with label parameters. Both tiers share a worklist proof over constants, native-width casts, Select alternatives and scalar Var initializers/all assignments. The proof is flow-insensitive and visits each nonconstant value/Var once across call sites. Assignment cycles are permitted only through earlier initialized Vars; every collected entry still passes execution's Bind-time validation. Allocation's existing home-pinning policy is unchanged.

Stack-address provenance (`compile/stack_addresses.go`, docs/ir.md §4.5) is proved once per tier on the function as its front end wrote it: the SSA pipeline checks the validated source in `preparedSource` before switch desugaring, Var promotion, threading and legalization, and the baseline engine checks its records in `checkCallable`, before analysis rewrites them. Both read the same `stackAddressSource` view. A three-state lattice (clean, stack, maybe) flows through arithmetic, `Select`s, label parameters and Vars (flow-insensitive joins) to a worklist fixed point; only stack - stack, and a stack value masked by a constant below `stackMoveAlignment` (16; Go stacks move by multiples of at least 2 KiB, see the constant's comment for the runtime sources), are clean again. No `ContextGoManaged` function returns a stack or maybe value, calls or not. In one that calls, such values may also not be stored, set, exported or passed to a call other than as a pointer-wide C argument, and a uses-to-definition walk over the CFG rejects any that is live across a call (a label parameter is defined at its block's start). **Invariant for every later pass:** in a Go-managed function, no pass may merge, hoist or keep an `OpStackAddress`/`OpSlotAddress` or a value computed from one across a call, in a register, a spill, a Var or label-parameter home, a pin or a constant home; it must compute the address again after the call. Today none does: rematerialization covers only constants, promotion rematerializes only `OpConst` and never sees a stack-derived Var (they are rejected), pins, constant homes and edge hoisting work on Vars, constants and edge moves, there is no CSE or LICM, and engine cast forwarding only lets a reader of a widening cast read its operand, which is clean whenever the cast is (a widening cast of a stack value is maybe), so it cannot carry a stack value further than a range the check already accepted. Allocation-check builds (`nyanjit_alloc_check`) back this up in the frame walk (`checkAllocationFrame`): a register defined by `OpSlotAddress` (or the engine's `pkSlotAddress`) and its copies mark the slots they are spilled to, a Go-managed call makes those marks stale, and reloading a stale slot fails. It tracks only the address itself, not arithmetic on it, because a clean offset may legitimately be spilled across a call. A future CSE, LICM or rematerialization of slot addresses must honour the invariant; only test builds enforce it.

The area bridge (`compile/stack_bridge.go`, `c_area_bridge_linux.go`; step 2 of R1) lowers a Go-managed C call with stack-derived arguments. Masks: the engine takes them from its own check (`bridgeMasks` over the records, by argument position, stored in `e.areaBridges`); the SSA pipeline proves the source in `preparedSource` and then runs the provenance alone again on the legalized program (`reserveStackBridge`, which appends the call record as one last stack area of its own bytes, and `planStackBridges` per lowering), because selection keeps the legalized value IDs: `bridgeManagedCCalls` reads a selected call's argument IDs, offset by the segment's start, and needs no call identity. Protocol: the record (8-byte words on every target) holds the region's address as the generated code computed it, the callee (the float adapter with float passing, whose first argument is the target), a header (count, stack mask, maybe mask, the 386 two-word mask) and the arguments; the Go call passes `region unsafe.Pointer` (the first area's slot) and the layout word (region bytes, record offset, hardened bit). The bridge translates against the stored address, not `region`: its own prologue may have moved the stack, which `copystack` reflects in the typed pointer but not in the stored words. It copies back through `region`, which the runtime adjusts during callbacks (the bridge keeps it live as a typed pointer across `CallForeign`). Buffers are offset so that the buffer is congruent to the stored address modulo 16, pooled in six classes from 128 to 4,096 bytes, cleared over the prefix used when returned, fresh for hardened functions and larger regions. Frame accounting: the engine reserves the record slots above the areas (`baselineStack.record`) and leaves them out of the prologue's zeroing; the SSA pipeline's frame is sized from the highest slot an instruction names, so the last record word is stored through its own slot address (a 386 pair through the address of its last 4-byte slot minus 4). 386 uses its own entry, `cdeclCallAreaBridge(region, pad, layout uint64) uint64`, with three uint64-slot arguments laid out as two (the pointer in the low word of the first), the result at offset 16, and a 24-byte call area.

Shared predicate lowering expands each use node by node in both tiers. Validation's 16,384 expanded-node budget bounds accepted input, including shared subtrees. Optional decision-graph rewriting belongs to `opt.SharedPredicates`, described below. Baseline predicate liveness uses its own traversal stack, separate from lazy dominance construction; paired 386 leaves clear compare facts before a following leaf can reuse them.

Every stream uses a target ModifiedFlags callback as its sole writer authority.
The four-bit mask tracks Sign, Zero, Carry and writer-only Other. FlagFacts
supplies provenance only for nonzero masks; its Modified field is ignored.
Nil masks mean no flag writes. All six targets supply the query, with POWER
reporting auxiliary CR writes through FlagOther. Workspace releases clear both
callbacks. Layout rewrites use only masks. Legacy inference switches are gone
because every real target that enabled them also supplied full facts. Measured
fragment packing reserves four mask bits and covers auxiliary POWER writers
without a separate exactness fallback. Requests and liveness readers never
produce FlagOther; POWER rejects it in request-consuming forms.

PPC foreign callback dependency checks must keep a C nonvolatile vector live while Go actually clobbers it. TestPPC64ForeignCallbackPreservesVector generates both a C-ABI preservation probe and a Go-ABI clobber leaf without a C compiler. The purego v0.11.3 candidate fails; the tagged prerelease v0.12.0-alpha.2 replaces the former development pin after Go 1.26/1.27, cgo/no-cgo and C-thread validation. QEMU checks do not establish real-hardware cache publication.

The 2026-11-06 scheduling investigation retains the current effect/scope-ordered dependency walk. A source tree-pressure priority changed 123 of 19,047 successful target/stack lowerings, adding 180 physical spills and growing 37 bodies; a closed-tree restriction changed none. Both were scratch-only prototypes. A replacement needs a model of shared live frontiers, selected register groups, fixed/tied constraints, folding and effect boundaries, with compile-cost/code-quality gates.

Managed frames reserve runtime-required top words and argument homes; ARM gap-free managed entry and RISC-V/LoongArch save-RA-before-SP ordering are unwinder requirements. C-thread signal-window and real POWER/LoongArch cache-publication questions remain in TODO.md. Execute stack-growth/trace/profiling regressions on fresh goroutines; ordinary call loops can hide runtime corruption.

Split prologues (R2, `compile/split_prologue.go`) replace the 640/240-byte managed-frame caps. Every ContextGoManaged function starts with `machine.OpStackCheck` (each target's split.go encodes Go's three stacksplit classes with fixed sizes that depend on the frame only: amd64 R11, 386 ECX/EAX through GS, arm64 X16/X17, riscv64 X6/X7, loong64 R12/R13, ppc64le R11/R12 and CR0, scratch in both the Go and the C ABI; riscv64 and loong64 take the large form above 2,176 bytes because their add immediates reach 2,048). It branches to an out-of-line slow path, last in the code before the literal pool: morestack's address (the symbol `nyanjit.runtime.morestack_noctxt`, linked by linkBridges, linkMorestack at Template and Emit, and `goregister.RuntimeEntry`), stores of the register arguments to the caller's spill area in Go's packed layout (8(SP), 32(R1) on ppc64le; derived from the entry layout and the entry Signature), `machine.OpMoreStack`, the loads, and a jump to the entry. Go inlines the slow path on riscv64 and ppc64le for branch reach; OpStackCheck branches to its slow path on failure, so there the check jumps over a long jump instead (the fast path executes the same instructions as Go's). The baseline engine reserves two prologue records (the entry's label and the check, a pkSequence whose Disp finish patches after layout) and appends pkLabel, pkSymbol, pkSequence and pkJump after the stubs; insertBarriers skips the entry label. The SSA pipeline adds the check before FrameEnter (finishRegisters and lowerPass) and, in the control emitter, the slow path after the layout passes, since CompactBranches drops code no branch it knows reaches; resolveSplit gives the check its target once PCs are final (the check is the first instruction, the slow path starts with the morestack load). goUnwindFromProgram ends the SP table with delta zero at the slow path and never repeats a delta (a zero change ends the runtime's pcvalue table; goregister also folds repeats). Go-managed C entries are split too: their callee-saved registers are clobbered by a morestack before the prologue, which is harmless because only the Go trampolines enter them. New managed trampolines reserve eight spill words on amd64, arm64 (the existing gap-free ones, widened), riscv64 and loong64; ppc64le's frames already hold 64 bytes above the fixed frame and 386 spills nothing; the unmanaged trampolines are unchanged so ContextNative's write-barrier budget holds. execution keeps an unexported registry of bound split Go-ABI entries: validateGoCallTarget accepts their exact entries (and a BindGroup's other members), and the caller's Code takes a share of the callee's Finalizers. BindGroup reserves one RW mapping, links every member against the members' entries at their 16-byte-aligned offsets, and registers one module of several functions (goregister builds nfunc+1 ftab entries and findfunctab subbuckets as cmd/link does). Removed with the caps: ManagedFrameLimit (compile keeps an unexported managedFrames for ppc64le's register lists), the managed narrow-memory retry, and the TierOptimized SSA fallback for managed frames over 640 bytes. splitReport adds to every Go-managed function's Report what a Go call may clobber (the check's scratch registers, the slow path's link moves and the link register among them, and for a C entry its C callee-saved registers, which morestack may change before the prologue saves them); arm64, riscv64, loong64 and ppc64le ImplicitWrites list the scratch and link registers of OpStackCheck and OpMoreStack. Security review fixes: a published split Code's references (itself, or each member of its BindGroup, plus every Code bound to call it) are counted in a splitShare, which releases the Codes' Finalizers shares and their callees' references only at zero, so retention is transitive and a registry entry holds no Finalizers after they ran; compile passes each call site's signature (arity, native words, result words, float words) to Bind as reserved bindings (`nyanjit.gocall.<k>.<n>`) returned by its symbol resolver, which Bind strips and compares with the callee's; goregister decodes a Splittable frame's first instruction as the host's stack check covering FrameBytes; the package-level raw Call helpers panic for split entries. Without split prologues (another Go release, or `-tags nyanjit_no_split_prologue`), compile, execution and goregister keep the pre-split behaviour (the managed caps, the narrow retry and SSA fallback for managed frames, the old trampolines), and listings are byte-identical to the pre-split tree. Gated to Go 1.26 and 1.27 by build constraints in compile, execution and goregister (split_on.go, split_off.go; `TestVerifiedGoReleaseGates` keeps every gated constraint on one range). Planted faults (wrong slow-path pcsp, skipped check, small form for a medium frame, a word per narrow spill, no link move, stackguard1, a stale g register, a trampoline without spill words, no Finalizers retention) each fail TestSplitUnwindTable or the TestSplitStack tests.

Stack probes (2026-12-08, proposal `.agents-workspace/tmp/sp-20261207/proposal.md`). Every frame-entry encoder probes frames above 4096 bytes, so both tiers and every context get the probes from one place: amd64 `FrameEnter`, 386 `FrameEnterArea`, arm64 `FrameEnter` (Go layout) and `FrameRecordEnter` (AAPCS64 record, which the baseline engine and the SSA pipeline use for C frames), riscv64 and loong64 `FrameEnter`, and ppc64's `OpFrameEnter` expansion in `Emitter.Expand`. Rule: with SP unchanged, store at the entry SP E minus S1, then at most every 4096 bytes lower, then at the frame's bottom E-F, then move SP once (scheme "B": a probe below SP may be overwritten by a signal frame, but SP never points more than 4096 bytes below the lowest touched address, so CFI and Go's SP tables keep one SP change per prologue). S1 and forms: amd64 4096, `mov qword ptr [RSP-d], RSP` at d = 4096k and d = F, then `sub RSP, F`; 386 4096 below its four pushes (4112 below E), `mov dword ptr [ESP-d], ESP`, frames up to 4112 unprobed; arm64 4080, `str xzr, [x17]` after every 4080-byte step of X17 but the last, the LR store (Go layout) being the bottom probe, and the record form above 4096 built as `sub x17, sp, #4080`, steps and probes, `mov sp, x17`, `stp x29, x30, [sp]` (the bottom is touched right after SP moves, within 4080 bytes of the last probe); riscv64 and loong64 2032, `sd x0, 0(x31)` / `st.d r0, 0(r20)` after each odd 2032-byte step (every 4064 bytes), the RA store at -2048(X31/R20) being the bottom probe; ppc64le 4096, `mr r11, r1` and `stdu r11, -4096(r11)` per 4 KiB before `mflr r11`, the `stdu`/`stdux r1` back-chain store (or, in the Go layout, the LR store below SP) being the bottom probe. Probes use only registers the sequences already clobbered (X17, X31, R20, r11); reports already list them. Frames of 4096 bytes or less are byte-identical to before (`TestFrameEntryProbes` pins their SHA-256 per form, captured at 8ee0cdc). Go-managed frames are probed too (one encoding per Imm), harmless after the split check; GoFrame's SP-change offsets follow the sizes (amd64 `frameEnterSize`, 386 `4+7·probes+frameAdjustSize`, riscv64 `FrameEnterSize`, loong64 `frameEnterSize`, arm64 unchanged at `FrameEnterSize-4`, ppc64 from the expansion). The loong64 baseline leaf path, which moved SP in 2032-byte steps without a store, uses the full `FrameEnter` above 4096 bytes (its R1 store fills the reserved link word). The ppc64 expansion rejects frames above 1 MiB, like the other targets. Probes are unrolled (Q4): a loop needs a counter register free at entry in both the C and the Go ABI, which amd64 lacks (R10/R11 are Go arguments, R12/R13 C callee-saved); 1 MiB costs about 2 KiB of probes on amd64 and 3 KiB on riscv64. `prepareCode`'s Foreign cap went from 4096 to 1 MiB; raw `NewCode` code above 4096 bytes must probe itself (documented, no API). `TestFrameEntryProbes` (backend/target) decodes every form with golang.org/x/arch for F = 16..1 MiB and simulates it; `TestStackProbeGuard` (compile, linux) runs 8 KiB and 32 KiB (16 KiB on 386) frames on a `CheckpointStart` stack above a 4 KiB `PROT_NONE` guard with a shared-file victim below it, in a child process; QEMU 10 reports the fault address everywhere but ppc64le, where Go sees 0. The 4,096 spill words bound compiled frames to about 32 KiB, so only raw code and the encoders reach 1 MiB.

Several result words (R3 stage 3; docs/ir.md §1.1, §4.6). A call's further results are `OpCallResult` projections at `call+k`, in the call's block; every IR pass that renumbers (`program_control.go`'s segment rebasing, promotion, threading, the vector legalizer) keeps them there because projections take `A` through `InputsInto` and nothing is inserted between a call and its projections. The baseline engine (`compile/baseline_results.go`) records calls with a Signature in `multiCalls` (by record), gives a projection record no operands, and binds every live result in `call()` right after the call instruction (`bindCallResults`: integer and binary64 words where they arrive, binary32 through `pkFloatABI`, words outside the allocatable set moved, narrow integers zero-extended) before pinned or vector reloads; the result registers of such calls and returns are excluded from pinning (`multiResultRegisters`). Returns of several words are one parallel move to the entry's result registers (`returnResults`, from `abi.ClassifyEntry`). 386 lays Go words out in ABI0 (`compile/go386_layout.go`, mirrored by `abi`'s `go386Layout` and `execution`'s Func check): narrow words packed at natural offsets, results from the next 4-byte boundary; packed parameters are copied out of their shared word at entry, packed arguments and results are assembled in EDX (`i386PackWord`), and one result keeps the 8-byte slot. The SSA pipeline (`compile/ssa_results.go`) goes through R one-word stack areas put first (slots 0..R-1): a call's further results are spilled from their registers right after the call instruction (`spillCallResults`, binary32 through the call target register, which holds no Go result) and loaded by the compile-private selected op `mCallResult`; every Go-ABI return of several words becomes a jump to one final block that stores words 1 and up and returns word 0, and the epilogue loads them (`multiResultLoads`). The SSA pipeline keeps one result word and one argument per stack word on 386 (`engineOnlyProgram` routes those programs to the engine at both tiers, as checkpoints are). Go pointer words are checked by `compile/pointer_words.go` on the stack-address reading of the source, at both tiers. Bind's call signature (`execution/go_target.go` `callSignature`, compile's `goCallSignature`) is a header word and four bits per word, bound as `nyanjit.gocall.<k>.<n>.<w>`; `nyanjit.gocall.live` marks an entry whose pointer parameter is live across a call, which BindGroup reads after linking every member.

For scratch/output ownership, buffer histories and packed store-forwarding pitfalls, start with [compile-time synthesis](LTM/compile-time-and-scratch-memory-synthesis.md). For program-wide pins, borrowed Data and registration/Code lifetime, use [managed-execution synthesis](LTM/data-and-managed-execution-synthesis.md).

### Call boundary

Go to C (`backend/execution/foreign_call_linux*.go|.s`): `callForeign` is one `runtime.cgocall` of `foreignThunk`, a C-ABI function per target that `asmcgocall` runs on the system stack with the address of a `foreignFrame{target, args [MaxArgumentWords]uintptr, lo, hi}` in the first argument register. The frame lives on the calling goroutine's stack (no pool, no allocation; the gateway slices `cCallBridgeN`, the area bridge and the 386 `cdeclForeignCall` no longer escape). The thunk saves the callee-saved registers it uses, calls `_cgo_topofstack` (`g.m.curg.stack.hi`), loads the argument words into the integer argument registers and mirrors them into the floating-point ones (as `purego.SyscallN` did), calls the target, calls `_cgo_topofstack` again and stores both result registers at `frame + (top after - top before)`: a Go callback during the C call (`callbackEntry`, `runtime.cgocallback`, `callbackDispatch`) runs on the same goroutine and may grow or shrink its stack, which moves the frame, and `cgocall` itself returns only 32 bits, so results cannot come back in registers. The frame holds no pointers, so the stack copy needs no map for it. Per target: arm64 X0-X7 (+ D0-D7), result X0:X1, X19 and X20 kept; amd64 DI, SI, DX, CX, R8, R9 and words 7 and 8 on the stack, AL = 0 for variadic callees, BX, R12 and R13 kept, SP 16-aligned at the call; 386 all sixteen cdecl words on a 16-aligned stack, result EDX:EAX, BX, SI and DI kept; riscv64 a0-a7 (+ fa0-fa7) and loong64 R4-R11 (+ F0-F7), both realigning SP to 16 (`asmcgocall` may enter with SP 8 mod 16) and keeping the incoming SP in the frame; ppc64le ELFv2 R3-R10 (+ F1-F8), R12 = CTR = target, a 128-byte frame with the back chain, LR in the caller's slot, the TOC saved at 24(R1), a 64-byte parameter save area for variadic callees, R14 and R15 kept and R0 zeroed after the call. `enterForeignFloat` makes the same `runtime.cgocall` of the float shims, whose pooled block does not move.

Runtime coupling includes `runtime.cgocall`, `_cgo_topofstack`, the system-stack entry conditions of `asmcgocall`, and `runtime.cgocallback`. The riscv64 and loong64 thunks realign the stack on entry. `TestForeignGatewayBothStackParities` checks both parities. A C callee must not read or write goroutine-stack memory. The area bridge copies stack areas.

On supported Linux targets, cgo builds use `runtime/cgo`. In a build without cgo, `backend/execution/fakecgo_linux*` supplies the runtime hooks before Go package initialization. These C ABI entry points use libc and pthreads and can run without a Go goroutine. The runtime lends a thread created by C an M for each callback. NyanJIT does not bind an M to a pthread key. On ppc64le the ELFv2 assembly preserves the TOC and nonvolatile registers across the boundary. On darwin/arm64, `fakecgo_darwin*` supplies the same hooks from libSystem: the runtime sets up g's TLS slot itself before `_cgo_init` (a pthread key read through TPIDRRO_EL0), so `_cgo_init` keeps only `setg_gcc`; threads get pthread's default 512 KiB stack, as the darwin runtime gives them without cgo; there are no credential hooks. A darwin build with `nyanjit_no_fakecgo` and without cgo calls C through the runtime's libSystem path (`syscall.syscall`, `foreign_darwin.go`) and has no callbacks: `cgocallback` after a libSystem call would leave `m.incgo` set, which only `cgocall`'s caller resets, and the scheduler would throw "schedule: in cgo".

A binary linking another hook provider must select `nyanjit_no_fakecgo` when cgo is disabled. The execution package checks `runtime.iscgo` before calling foreign code or registering callbacks. Keep rejecting purego trampoline targets because a downstream binary can still link purego. `TestCgoProviderCoexistence` covers conflicting, external and absent providers. `TestCgoHookEnvironment` and `TestCgoHookPthread` check the libc environment and callback entry from a new pthread.

Go to generated code: `Code.Call` takes `enterFixed` for every one-result integer entry (`fixedPlan`, computed with the Code: the argument word count, -1 for float-passing entries, two result words and 386 Go-ABI packing, which keep `callWords`). `enterFixed` builds the `ArgumentWords` on its own frame, with `beginCall`, the workspace `Scratch` and `defer endCall` as open-coded defers (`callWords` had too many returns for that, and a `sync.Pool` of argument blocks). That needs the integer trampolines' Go declarations (`memory_linux_*.go`) to be `//go:noescape`, an invariant: every integer trampoline loads the words into registers or its outgoing area before its CALL and never reads `args` afterwards, since a callback may have moved this stack under it (checked in all six `.s` files; the float trampolines re-read their pooled block and stay as they are). The variadic slice of `Call` still allocates (`//go:uintptrescapes`). `Call1` … `Call4` (`callFixed`) build the `ArgumentWords` from their parameters, so they allocate nothing; an entry whose plan is -1 reaches `Code.call` with the words in a 4-word array (that path allocates, as `Call` does). No `Call0`: `Call()` already allocates nothing (24 against 22 ns on the measured arm64 core). With the fixed call at 22 ns, about 16 ns is the two atomic read-modify-writes of `beginCall`/`endCall` (the admission count).
>
> Callees: `Code.Callee` is one `beginCall` kept until `Callee.Release`, so the admission word counts it like a call in progress and `takeOwner`/`releaseMapping` and the Finalizers share are unchanged; `Close` does not wait for it. It replaced `Code.Lease`/`Lease` (and the `Call1..Call4` copies on it) on 2026-12-11: the call surface is `Callee.Call(args ...uintptr)` and `CallResults`, neither `//go:uintptrescapes` (a pointer word is not a root and does not make its object escape; `Code.Call` and `Call1..4` keep the directive), both allocation-free (verified with `-gcflags=-m` at the call sites and by `TestCalleeCallAllocs`). `Code.Callee` copies the fixed plan's word count and the argument words into the Callee, so a call does no arity switch beyond `enterFixed`'s own check. `enterFixed(words, n, leased)` is one function with a conditional `defer endCall` (still open-coded): a separate admitted body cost 1-3 ns on every `Code` call as one more call level. A Callee call reads the closed bit with one atomic load and returns `ErrClosed`, which costs nothing measurable (memory safety rests on the Callee's admission, not on the check). `Release` is one compare-and-swap on `released`, and only the winner clears the Code pointer and calls `endCall`, so a double Release cannot end another call's or Callee's admission (that would clear the closed bit through the shared word); calls read the Code pointer unsynchronized, hence the documented rule that Release is ordered after the Callee's calls (the race detector reports a racing Release). The workspace of a StackNoUse entry stays per call. `runtime.AddCleanup` ends an unreachable Callee's admission; it is safe because every call keeps the Callee alive (`runtime.KeepAlive(e)`) and `Release` stops it, which is why a program may drop its Callees instead of releasing them. `callAdmitted` is `Code.Call`'s general path for a caller that already holds an admission (float entries, two result words, 386 Go ABI, 5-8 words), used by `callWords` and the Callee.
>
> Several results (`multi_call.go`, `results_linux_<arch>.s`): `Code.CallResults` and `Callee.CallResults` read a Go entry of several result words without reflection (the previous path built a `reflect.FuncOf` type and called a `funcval` through `reflect.Value.Call`). `multiPlanOf` (computed with the Code) assigns result word i the next integer result register or the next FP one, as `abi.resultLocations` does (on 386 the byte offset in ABI0's result area, from `go386Offsets`). One trampoline per target and entry kind (amd64, riscv64, loong64: unmanaged and with the split prologue's spill area; arm64: with the 16-byte gap, without, and with the spill area; ppc64le and 386: one) loads the argument registers of the float trampolines from a pooled `multiCall` (a `floatCall` plus every result register a Signature can use: X0-X8/V0-V7 style, up to 16 integer and 8 FP; on 386 eighteen words copied from after the arguments) and stores them back; `multiPlan.store` extends narrow integers by kind and narrows binary32 (ppc64le keeps it in double format). Workspace entries get a `Scratch` per call, so the former `ErrInvalidCodeOptions` refusal is gone. The 386 argument packing offsets are cached in the plan (`packGo386At`) to keep the call allocation-free.

### Verified Go releases

Split prologues, Go calls of several result words, the write barrier and async-safe ranges depend on Go runtime internals and are enabled only for the releases whose runtime was audited: Go 1.26 and 1.27 (audited at 1.26.11 and 1.27.4). The release appears in the go1.N build constraints of the gate files (`compile/split_gate_on.go`, `split_on.go`, `store_pointer_on.go`, `backend/execution/split_on.go`, `backend/goregister/split_on.go`, their `_off` pairs and the gated tests; `TestVerifiedGoReleaseGates` requires one range in all) and in the runtime checks of `runtime.Version()` (goregister `layoutForVersion` and `verifiedLayout`, compile `asyncPreemptionRelease`, `examples/preemption`, the root async tests). To add a release:

1. Diff its sources against the last audited release: `runtime/symtab.go` (moduledata, pcHeader), `runtime2.go` (`_func`, `g.stackguard0`), `internal/abi/symtab.go` and `stack.go`, `plugin.go`, `runtime/stack.go`, `stkframe.go`, the `morestack`, `morestack_noctxt`, `gcWriteBarrier*` and `systemstack` TEXT blocks of `asm_<arch>.s` for the six targets, `preempt.go`, `preempt_<arch>.s`, `signal_<arch>.go` pushCall, `signal_unix.go`, `traceback.go`, `mgcmark.go`, `mgc.go` (writeBarrier), `mwbbuf.go`, `mbarrier.go`, the ABIInternal register lists (`cmd/compile/internal/ssa/_gen/*Ops.go`) and the stacksplit code of `cmd/internal/obj/<arch>`. Disassemble `wbBufFlush` on arm64 and amd64 for `storePointerFrameCap`.
2. Mirror a changed moduledata as a new layout in goregister.
3. Widen `verifiedLayout`, `asyncPreemptionRelease`, the two root tests' and the example's check, every gated constraint (`verifiedGoReleaseConstraint`), the error texts and README/docs/ir.md.
4. Run vet, the host suites (default and `nyanjit_go_write_barrier`), QEMU on the five other targets and the listing comparison against the previous release (zero changed rows) with the new toolchain.

### Frame tables

`Unit.FrameTable` (`compile/frame_table.go`, `compile/frame_table_walk.go`; consumer reference [docs/frame-tables.md](../../docs/frame-tables.md)) is computed on demand from the unit's final physical code, never stored, and changes no code. The baseline engine's records (`baselineUnit.phys`, with the callee-saved mask and save base kept in `baselineFacts.saved`/`saveBase`) and the SSA pipeline's machine instructions (`physicalProgram.code`, after `finishLiterals`; `CodeBytes` stops at the trailing `OpLiteralData`) become `frameStep`s: FrameEnter, FrameLeave, tail call, return, a prologue callee-saved store (with its SP offset from the target's slot formula), a checkpoint sequence, or other. `frameWalk.run` turns them into rows with a per-target model of the frame operations, written against the encoders: where each SP move falls inside a FrameEnter (amd64/386 `SUB` last, after the probes; 386 one row per push; arm64 record forms: STP with writeback, SUB steps then STP, or the X17 build with the row at `MOV SP, X17`; arm64 Go layout; riscv64/loong64 `ADDI` last, loong64's SP-only leaf form; ppc64le `STDU`/`STDUX` before the TOC store, from `Emitter.Size(OpFrameEnter)`), the steps of each FrameLeave (dropping saves SP passes), the tail-call leave positions (386 copies first, ppc64le `MTCTR; BCTR` after), the 386 `OpLocalAddress` dip and Resume's Undefined range (from the SP move, or an earlier zeroing of an unsaved FP or LR, through `OpJumpRegister`). On ppc64le the sequences that take the PC with BCL (the engine's `pkTable`, ppc64TableAddress; the SSA pipeline's OpLiteralLoad, OpLiteralAddress and OpJumpTable) keep LR in R11, R12 or R0 until their MTLR; where LR is not saved (frameless functions) FrameSave cannot express that, so those boundaries are Undefined too (`fsLinkWindow`; about 4,400 such rows in the SSA-forced ppc64le corpus run, all in frameless leaves with FP literals). Prologue saves are declared together at the first record past them; after each return or tail jump the walk restores the body state. ppc64le's resource saves of checkpointing frames (CR at frame-200, V20-V31 in the top 192 bytes) come from the FrameEnter record's `sub`; VRSAVE is not described. Go-managed units return `ErrUnsupported`, and so does a workspace (`StackNoUse`) unit with callee-saved saves, which on 386 is every workspace unit: its shift-by-register and 64-bit division expansions borrow EBX, ESI and EDI into the workspace mid-body, outside `baselineFacts.saved` (the oracle's NoUse config found it).

The models duplicate encoder layouts, so they are checked independently:
- **L1 oracle** (`compile/scenariofuzz/frame_oracle_test.go`): decodes the linked bytes with golang.org/x/arch (all six decoders), runs the code to a fixed point along every edge (joins keep only caller values and SP-relative facts), tracking SP relative to the CFA, SP-relative temporaries, constants (for jump-table counts and ppc64le indexed stores), frame words and the caller values of callee-saved registers and the return address; calls clobber caller-saved registers, the link register and memory below SP. Every reached boundary is checked against its row; returns and tail jumps must restore the entry state; a boundary with SP lost must be Undefined, and every Undefined row must cover a boundary that no row can describe (SP lost, or a tracked caller value held only in another register). `TestFrameTableOracle` runs it over the edge programs, irconform, the workloads and the scenario shapes at both tiers on six targets (C and Go ABIs, a StackNoUse workspace, ContextForeign on the host; `FRAMEORACLE_FULL=1` adds Harden and LoopAlignment and six scenario seeds, about 3.5 minutes plus 1.7 for the SSA run, as the 2026-12-08 acceptance ran: 15-18k units and 2-7 million boundaries per target and tier, no failures); `TestFrameTableOracleSSA` repeats TierOptimized with `NYANJIT_INTERNAL_OPTIMIZED=ssa`; `TestFrameTableOracleFaults` plants nine faults and requires each caught.
- **L2** (`compile/frame_table_libgcc_linux_test.go`, `NYANJIT_FRAME_LIBGCC=1`): writes CIE/FDE bytes from the rows into a `.S` file beside the code as `.byte` data, links it with a C callback calling `_Unwind_Backtrace` and `backtrace()` (static glibc from `bao-ci-cross` for amd64, loong64 and ppc64le, host gcc for arm64; dynamic against sysroots with libc6-dev and libgcc-s1 added for 386 and riscv64), runs it natively or under QEMU, and compares the chains with probe-observed return addresses; planted row faults that are visible at call sites are caught. glibc's `backtrace()` walks the back chain on ppc64le and falls back to EBP on 386, so `_Unwind_Backtrace` is the one that reads the tables everywhere.

### Faulting accesses

`ir.TermAccess` and `ir.OpFaultAddress` (consumer reference [docs/fault-tables.md](../../docs/fault-tables.md), IR rules docs/ir.md §4.13) are lowered by the baseline engine only (`compile/fault_access.go`), at both tiers and on all six targets. Routing: `checkpointCode` treats a `TermAccess` step and an `OpFaultAddress` like a checkpoint, so `programHasCheckpoints`/`programInputCheckpoints` keep such programs off the SSA pipeline (`Lower`'s engine result and errors are final), and `makeLoweringInput` and `Emitter.AppendProgram` refuse them. `ContextGoManaged` is refused in `accessTerminator` and `faultAddress` (`ErrUnsupported`).

- *Recording.* `accessTerminator` records both edges (`to`/`args`, `other`/`argOther` as a branch's) and rejects an access value in `OtherArgs`; `segment` passes it the source segment's last opcode, so an access the scalarizer split (a vector access in a TierBaseline Stream) is `ErrUnsupported` rather than invalid. The whole-program legalizer (`vector_legalize.go`) and the Stream scalarizer (`baseline_vectors.go`) refuse an access step whose access does not stay one instruction of the same opcode at the segment's end (`splitAccessError`). Every walker treats `TermAccess` as a two-way branch (`resolve`, `threadJumps`, `successors`, `nextUses` touches both edges' arguments at the terminator, `resolveVars` forwards both lists, `baselineStackSource`); `terminate` treats it as a jump to `To`.
- *Checks.* `checkFaults` (in `analyze`, once predecessors exist) requires `To != Other` and each `OpFaultAddress` first after label parameters, outside the entry, in a block whose every predecessor is a `TermAccess` with that block as `other`. `analyzeUses` applies the value rule: a use in another block of the access's value (the last record of an access block) must be in `blocks[d].to`, which must have exactly one predecessor, or a block it dominates (`accessValueUse`); this also covers `threadJumps` retargeting `To` through an empty jump block.
- *Lowering* (`lowerAccess`, from `allocBlock` in place of the block's last `lowerRecord`). Dirty Var parts live out of the block are vacated before the access, as `terminate` does before a branch, so both edges leave from one set of homes. After the access record is lowered, the records of its opcode (`pkMemory`, `pkOp`, `pkOpImm` or `pkVector` with `sub` the access's opcode) are bracketed with two zero-size `pkLabel`s: the PC range. Operand reloads and evictions come before the first; what follows the last (a zero-extension) writes only the destination. The fault edge is then built with `edge` from the allocation state after the access, which equals the machine state at the faulting PC for every value live into the handler: such values are live out of the block (`farUse`), so `def` cannot give the destination their register without storing them first, before the access; the access's own value is not live into the handler. Its moves go to a stub after the epilogue (`a.stubs`), as a branch's taken edge's; without moves the fault target is the handler block's label. Label PCs live in `baselineUnit.labels`, which relaxation, loop padding, hardening barriers and `ctrLoops` keep exact, so `Unit.FaultTable` maps `bFault{start, end, target}` labels to offsets after every layout pass.
- *Fault address.* The carrier is the transit register (`faultCarrier`: X16, R11, X28, R12, R12; ECX on 386, whose transit is XMM0 and whose allocator never hands out ECX), which holds no value across records. A handler block that reads it (`readsFaultAddress`, skipping label parameters and their copies) is always entered through a stub whose first record spills the carrier to the function's fault slot (`faultSlot`, one `newSlot`), before any move that may use transit (slot-to-slot copies, constants to slots); `lowerFaultAddress` reloads it into a fresh register. `FaultTable.AddressRegister` gives the carrier as a DWARF number.
- *Restrictions.* Pinned vector constants (`pinVectors`) are off in a function with an access step, since their per-edge reloads (`vedge`) know only branches. The access is the block's last record, so no fusion takes it into a later block (`foldsIntoNext`, `loadExtendsIntoNext` and `shiftFoldsIntoNext` all stop at `blk.end`).
- *Streams and Builders.* The Stream checker mirrors ir's rules: `segmentEnd` checks the access, `step` records `checkAccess`, `scalar` checks `OpFaultAddress`'s position, and `finish` runs `faultEdges` (continuation entered once, not the entry, differs from the fault block; only fault edges into an `OpFaultAddress` block) before `dominance`, which defines an access's value at its continuation's block. The segment recorder of a TierOptimized Stream takes both edges for label types. The builder's continuation label is private (`privateLabels`) and bound right after the step; in segment mode `segmentState.accessValues` lists the access values, whose cross-segment uses `checkSegments` checks against the next block, and an entry segment ending with an access ends `entryEnd` before the access so that its value's uses are recorded.
- *Allocation check.* `checkFaultEdge` (`allocation_check_faults.go`, `nyanjit_alloc_check` only) checks that the pending fault-edge moves, and the handler entries left in place, read no register or slot that the access's records (and what follows them in its lowering) wrote. The frame check (`checkBaselineAllocationFrame`) adds each fault edge from the access's start label, carrying the state before the access, to its target; at a fault target the carrier holds a fault-address token, and every reload of the fault slot must find that token, so a stub move that clobbers the carrier before the spill fails the check.
- *Interpreter.* `irinterp` runs an access segment up to its access, asks `Options.Fault`, and either takes `Other` (recording the address `OpFaultAddress` returns) or runs the access and takes `To`.
- *Test handler.* The reference handler is one test-support package, `compile/testdata/faulthandler` (as `compile/testdata/dlprobe`), which integration, compile (`compile_test`), compile/scenariofuzz and compile/varfuzz import: `handler.go` (the generated handler, its table, `Pages`, and the signal record), `signal_linux.go` (each target's Linux frame offsets, and `rt_sigaction` by raw system call on a 64-byte kernel action) and `signal_darwin_arm64.go` (darwin/arm64: `uc_mcontext` read through the layout's `regs` pointer, as ppc64le's `uc_mcontext.regs`; libSystem's 16-byte `sigaction`, found with `dlsym` through `dlprobe` and called with `execution.CallForeign`). The table's header has six words: entries, last address, resumes, last signal, and resumes per signal (SIGSEGV, SIGBUS), each handler code (one per signal) counting into its own word; the triples follow. Tests call `Note` after each fault they cause with its kind (`Guard`, `ReadOnly`), which fails on Linux if the signal is not `SIGSEGV` and only records it on darwin, and `Report` logs the tally. `Pages` returns the last 4096 accessible bytes before a guard page of the host's page size, so the tests' 4096-byte windows hold with darwin's 16 KiB pages. Being under `testdata`, the package is outside `./...`: vet it by name.

## Verification

Use [e2e/README.md](../../e2e/README.md) for current cross-platform commands and [verification memory](LTM/verification-benchmarking-and-review-practice.md) for review/benchmark methods. Old commands naming removed tests, big-endian execution or cached container images are historical evidence, not the current gate. Heavy jobs use taskset/timeout and owned containers use --rm, a nyanjit- name and assigned CPU sets; leave host binfmt and other projects alone.

### Scoped-variable fuzzing

`compile/varfuzz` shares one byte-stream AST interpreter across corpus replay, fixed sweeps, coverage fuzzing and subprocess minimization. Each index checks leaf, native-C-call and mixed-Go/C-call programs in every applicable configuration; Go entries compare Func and Call. Count known stack/frame limits separately from successful execution. Unexpected backend errors are failures, not blanket skips.

```sh
taskset -c 5 timeout 12m go test ./compile/varfuzz -run '^$' -fuzz '^FuzzScopedVars$' -fuzztime=10m -fuzzminimizetime=2s -parallel=1 -timeout=12m
taskset -c 5 timeout 12m env NYANJIT_VAR_SWEEP=3000 go test ./compile/varfuzz -run '^TestScopedVarsSweep$' -count=1 -v -parallel=1
```

Legacy streams are compressed once under `compile/varfuzz/testdata/legacy/`; TestLegacyCorpus replays 32 programs at configurations 0-7 (256 pairs). The recorded corpus shrank from 5.9 MB to 176 KB on disk (31,828 bytes of file contents) without changing decompressed SHA-256 streams. Config 255 replays minimized workspace/narrow-sign/paired-multiply/POWER-select/managed-entry shapes across configurations. Preserve native Go fuzz files for future crashers and update decoder/corpus together when the format changes.

Use `NYANJIT_VAR_MINIMIZE` with raw decision bytes under `.agents-workspace/tmp/`, `NYANJIT_VAR_CONFIG` for the configuration, `NYANJIT_VAR_FP=1` for FP and `NYANJIT_VAR_LAUNCH` for an explicit emulator prefix. The minimizer runs bounded subprocesses and emits Builder code. Extract compressed cases under the same session scratch directory. Managed registration is permanent, so large sweeps use bounded batches and respect the registration budget.

### Scaling and adversarial coverage

The frame oracle constructs byte-array stack areas with native IR addresses
so a 386 host can exercise the arm64 stack probe. The scenario Builder
enforces the host C argument limit before cross-lowering. On amd64 it
builds the six-argument scenarios and supplements them with a raw IR
eight-argument call. Run the corpus on an eight-argument host for the
full set of eight-argument scenarios.

The recurring-demand allocation ratio is a non-race check. The Go race
runtime may discard a sync.Pool put even with GC disabled. Both builds
exercise the lowerings and test the engine's recycle decision directly
using a private target without a pool.

Two baseline allocator shortcuts avoid scanning long lists on every loop
or move. In `loopPins`, collect the unpinned candidates first. If there
are none, clear the touched weights before going to the next loop. Owners
can only affect the choice of register for a candidate. In `resolveMoves`,
a destination above the highest source cannot destroy a pending input.
Keep that upper bound even when a move retires and raise it when breaking
a cycle introduces a scratch register or spill slot. Moves within the bound
still use the original dependency check and emission order.

For nested loops, `findLoops` records the innermost layout header of
each block. Only `naturalLoops` computes the read, write and call sets.
It visits later headers first. A reverse walk can reuse an inner header's
summary and skip its back edges when every incoming edge from an earlier
block enters through that header. A separate entry invalidates this
shortcut. Predecessor lists contain only reachable sources.

Part liveness starts with a sparse walk per exposed read. At four visits
per block on average it switches to propagating whole words. All exposed
reads were seeded before the walk. The reverse layout pass preserves those
bits and filters incoming bits by the predecessor's kills. Changes to
already processed words go on a worklist until no more bits change.

Loop alignment appends padding sites while branch targets arrive in layout
order. If an outer loop closes after an inner loop, the first out-of-order
target triggers a scan of the completed label PCs. This avoids shifting
an increasingly long list of padding sites. Labels sharing a PC still
share a single pad.

Optimized Stream expansion decodes compact rows into fresh zeroed
instructions. Scalar rows write only the represented fields. Reusing a
nonzero destination would leave stale payloads. Escaped rows copy the
whole instruction, and `sealCopy` still clones their payloads for readers.

Enable TestPrepareScaling/TestBuilderScaling with `NYANJIT_PERF_SCALING=1`. Scope/nested-loop sizes are 200, 400, 800 and 1,600; fit log-log slopes over medians of five interleaved runs against a 2.3x-per-doubling threshold. Run alone on a pinned core. Per-held-result retention, poison leases, race checks and alternating big/small demand cover different failures from B/op or allocation counts.

Predicate validation/copying/rebasing and Builder value collection use worklists. Budget expanded DAG nodes, not only unique nodes, at `ir.MaxPredicateNodes` (16,384); no separate depth limit is needed. Distinguish structural invalidity from numeric LimitError reporting. Mutation tests must include every opcode and ignored field, plus vector programs and hardened/unhardened modes. Confirm -run selections actually executed tests.

A test that hands generated code or irinterp the address of a Go buffer as an integer allocates the buffer through its package's `onHeap` (slices), or passes the array's address to it: a buffer on the goroutine stack moves when the stack grows during the call, and the stores land in the old stack. `runtime.KeepAlive` does not move a value to the heap. Check new sites with `-gcflags=-m`.

Frame tests combine calls, GC, tracing, stack growth and independent callee-saved checks. Pure-Go control probes isolate QEMU runtime failures before blaming generated code. gccheckmark already implies asyncpreemptoff; adding that setting is not an independent control. The archived LoongArch investigation records the emulator-build comparison without identifying a particular patch.

## Historical measurements

The tables below preserve the moved documents' numerical evidence. They are instruction counts or historical timings, not current performance promises. Dates, CPU/tier/width definitions and counting rules matter; stage-specific observations must not be combined into a new ratio. The current README and jitbench procedure own consumer comparisons.

### Scoped-variable instruction counts

Whole-function counts at baseline profiles (x86-64-v1, armv8.0-a, rv64gc, POWER8, i686); the generator used 64 samples/eight IDCT coefficients and was built for 386 to obtain native 32-bit widths. Data directives are excluded and grouped frame statements counted individually. These predate full inline-cosine 386 counts.

| Program | amd64 | arm64 | riscv64 | ppc64le | 386 |
|---|---:|---:|---:|---:|---:|
| idctvar | 453 → 361 | 376 → 289 | 506 → 398 | 616 → 514 | GP-resident FP (P1); not remeasured |
| idctargs | 428 → 375 | 333 → 312 | 446 → 420 | 587 → 537 | GP-resident FP (P1); not remeasured |
| sum | 29 → 10 | 30 → 10 | 28 → 10 | 33 → 11 | 52 → 42 |
| sumargs | 11 → 11 | 12 → 12 | 12 → 12 | 13 → 13 | 39 → 39 |
| pressure4 | 64 → 35 | 54 → 27 | 53 → 28 | 70 → 29 | 134 → 116 |
| pressure24 | 244 → 225 | 266 → 206 | 255 → 208 | 250 → 223 | 654 → 616 |

### Floating-point improvement stages

Binary64 Pow/Sin/Exp/Log/Floor counts, with labels/data excluded and expansions/spills included. The FMA row enables only that extra extension; POWER is POWER8. Budgets were lowered after each stage, never raised.

| Backend | Before | After A | After B | After C |
| --- | --- | --- | --- | --- |
| amd64 | 1214 / 444 / 172 / 205 / 45 | 1217 / 444 / 172 / 205 / 45 | 1170 / 419 / 158 / 189 / 45 | 683 / 328 / 102 / 120 / 44 |
| amd64 + FMA | 1214 / 444 / 172 / 205 / 45 | 904 / 444 / 172 / 205 / 45 | 866 / 419 / 158 / 189 / 45 | 578 / 328 / 102 / 120 / 44 |
| arm64 | 1193 / 412 / 183 / 211 / 31 | 882 / 412 / 183 / 211 / 31 | 774 / 343 / 148 / 171 / 31 | 429 / 249 / 87 / 100 / 31 |
| riscv64 | 1549 / 585 / 262 / 309 / 64 | 1220 / 585 / 262 / 309 / 64 | 1019 / 458 / 195 / 230 / 64 | 650 / 357 / 134 / 159 / 64 |
| PPC64LE | 1518 / 540 / 238 / 291 / 65 | 1192 / 540 / 238 / 291 / 65 | 1192 / 550 / 236 / 289 / 65 | 821 / 445 / 171 / 214 / 65 |

POWER8 binary32 extraction adds one instruction per affected transfer: Pow/Sin/Exp/Log/Floor 833/452/179/221/72 -> 834/453/180/222/73; binary64 is unchanged.

### 386 FP phases

| 386 fixture | P2 | P3 | P4 | GP/XMM `movd`, P2 → P3 → P4 |
| --- | ---: | ---: | ---: | ---: |
| Ten-add FP64 chain | 114 | 31 | 31 | 60 → 4 → 4 |
| FP64 recurrence with Var homes | 115 | 69 | 61 | 24 → 8 → 4 |

The recurrence uses a 64-bit counter throughout. Native-width inline-cosine IDCT is 1,687/2,070 instructions (idctvar/idctargs) at P3 and 1,556/1,943 at P4, excluding data. The constant-free chain is bounded at 31 instructions; one shared-FP64 multiply/add is bounded at thirteen instructions and one pool load.

### 386 mixed-FP acceptance by configuration

P1 distinguishes existing paired-integer scratch limits from FP correctness. P2 removes those workspace limits; P3/P4 preserve its execution/limit counts. StackPlatform128 and Go-managed limits remain separate. The strict FP-only sweep executes 3,000 programs under four configurations, 12,000 checks with no limits.

P1:

| Configuration | Executed | Expected limits | Limit rate |
| --- | ---: | ---: | ---: |
| Compile/C/NoUse | 0 | 4,547 | 100.0% |
| Compile/C/Platform | 4,547 | 0 | 0.0% |
| Compile/C/Platform/Compact | 4,547 | 0 | 0.0% |
| Compile/C/Platform128 | 1,005 | 3,542 | 77.9% |
| Compile/Go/NoUse | 0 | 4,547 | 100.0% |
| Compile/Go/Platform+Func | 4,547 | 0 | 0.0% |
| Foreign/C/Platform | 3,039 | 0 | 0.0% |
| Go/C/Platform | 5,888 | 3,112 | 34.6% |
| Go/Go/Platform+Func | 5,888 | 3,112 | 34.6% |

P2-P4:

| Configuration | Executed | Expected limits | Limit rate |
| --- | ---: | ---: | ---: |
| Compile/C/NoUse | 4,547 | 0 | 0.0% |
| Compile/C/Platform | 4,547 | 0 | 0.0% |
| Compile/C/Platform/Compact | 4,547 | 0 | 0.0% |
| Compile/C/Platform128 | 1,005 | 3,542 | 77.9% |
| Compile/Go/NoUse | 4,547 | 0 | 0.0% |
| Compile/Go/Platform+Func | 4,547 | 0 | 0.0% |
| Foreign/C/Platform | 3,039 | 0 | 0.0% |
| Go/C/Platform | 5,888 | 3,112 | 34.6% |
| Go/Go/Platform+Func | 5,888 | 3,112 | 34.6% |

### Parity math instruction counts

Binary64 at explicit baseline CPU profiles, including moves, normalization, spills and return:

| Function | amd64 before → after | arm64 before → after | riscv64 before → after |
| --- | --- | --- | --- |
| FSin | 826 → 444 | 704 → 412 | 987 → 585 |
| FFloor | 85 → 45 | 63 → 31 | 108 → 64 |
| FPow | 1295 → 1214 | 1255 → 1193 | 1637 → 1549 |

### Initial SIMD acceptance

Go 1.26.9/1.27.2 package/build/smoke gates, not individual Go tests:

| Target | Pass | Skip | Fail |
| --- | ---: | ---: | ---: |
| linux/amd64 | 85 | 0 | 0 |
| linux/arm64 | 85 | 0 | 0 |
| linux/386 | 77 | 0 | 0 |
| linux/riscv64 | 83 | 0 | 0 |

386 SHA-256 was 48,001 scalar versus 6,777 native-SSE2 instructions, excluding pool bytes; this is not a runtime comparison.

### Tier implementation measurements

ARM64 Cortex-X925. The first table preserves the original pre-implementation baseline and proposed targets (the cells marked with inequalities). The second table records implemented results, with one kernel per process. Use current README measurements for consumer comparisons.

Original design targets:

| Kernel | Today | Baseline target | sljit |
|---|---|---|---|
| chain1000 compile | 2.52 ms (630 ns/op) | ≤ 240 µs (≤ 60 ns/op) | 46 µs |
| loop compile | 41 µs | ≤ 8 µs before batched binding, ≤ 2 µs after | 0.63 µs |
| loop run | 5.6 ms (Online 3.9 ms) | ≤ 1.5 × TierOptimized | 3.4 ms |
| pressure run | 7.7 ms (Online 1.6 ms) | ≤ 1.5 × TierOptimized | 1.3 ms |

Measured implementation:

| Kernel | Compile before (optimized, end to end) | Baseline compile | Baseline run vs optimized run | sljit compile |
|---|---|---|---|---|
| chain1000 (4000 ops) | 2.6 ms (648 ns/op) | 233 µs (58 ns/op) | 1.3 µs vs 1.3 µs | 47 µs |
| loop | 39 µs | 5.2 µs | 2.6 ms vs 2.6–2.9 ms | 0.68 µs |
| pressure (16 Vars) | 138 µs | 12.9 µs | 1.29 ms vs 1.29 ms | 1.28 µs |
| collatz | 73 µs | 8.0 µs | 10.1 ms vs 9.8 ms | 0.80 µs |
| fp (Horner + FCompare) | 88 µs | 11.2 µs | 1.75 ms vs 1.77 ms | 1.0 µs |

Original Bind cost was 5-8 us/function; batched Arena.BindAll cost 0.4-1.3 us/function at batch sizes 8-64. Earlier proposed 40-60 ns/operation and 1.5x runtime were design targets, not guarantees.


## Backend parity validation

The original parity acceptance ran Go 1.26.9 and 1.27.2 across baseline/enabled profiles: 462 package/build checks (120 amd64, 120 arm64, 116 riscv64, 106 386), with ARM native and foreign targets under QEMU. Later FP/parity review recorded 1,465 checks and sixteen expected unsupported-port skips; scoped-variable fuzz acceptance recorded 1,473 passes and sixteen skips in its own matrix. These are different historical harness sets, not counts of individual Go tests.

Review fixed narrow ARM subtract-immediate carry from a 32-bit ADDS used for a negative 8/16-bit literal, with 65,790 nonzero immediates scanned. Integer arithmetic/shift/rotate and Select width agreement was tightened. POWER10 minimum-level checks reject POWER9 even when selected optional extensions match. Binary32 budgets use measured counts plus rounded-up ten-percent headroom (Trunc32 25 -> 28, Floor32 36 -> 40), not a flat allowance. Selected-op assertions must inspect actual operations rather than search for the word select.

Historical reports include `e2e/.build/results/backend-parity-*.xml`, `parity-review-{linux,amd64,386,riscv64}.xml`, `fp-perf-linux.xml`, `fp-perf-amd64-profiles.xml`, `fp-review-{linux,amd64}.xml`, `var-review/` and `var-fuzz/`. Scratch/cache files may be absent. Big-endian PPC64/ELFv1 was removed on 2026-10-15; records mentioning both byte orders are not supported-target claims.

The first green scoped-variable matrix missed edge-copy, home/FP and workspace bugs. Independent sweeps checked 34,100 generated seeds, followed by 450,627 successful byte-stream executions plus 80,934 separately reported limits. Native ARM fuzz sessions executed 46,832 and 124,175 inputs. The 386 strict FP sweep executed 12,000 cases without limits; mixed P1 had 29,461 successes/18,860 limits, and P2-P4 38,555/9,766. Preserve the distinction between a checked limit and an execution pass.

## Target validation records

The archived JSON below preserves every field of the six former completion records, including evidence paths, CPU/version matrices, phase results, roadmap items and emulator controls. It is a historical data archive, not a machine-read completion gate. References inside snapshots intentionally retain their original paths; current documentation locations are listed under [document provenance](#document-provenance).

### amd64 validation record

<details>
<summary>Historical amd64-completion.json snapshot</summary>

```json
{
  "scope": "handoff-backend-parity.md Phases 0\u20135; not the broader PPC roadmap",
  "architecture": "amd64",
  "status": "complete",
  "cpu_profiles": true,
  "features": [
    "CL shifts/rotates with fixed-register scheduling",
    "MUL, ADC/SBB",
    "BMI2 SHLX/SHRX/SARX/MULX/RORX",
    "BSR/BSF and LZCNT/TZCNT",
    "independent S/Z/CF facts; INC/DEC and BMI2 flag preservation",
    "existing LOOP fusion"
  ],
  "evidence": [
    "compile/backend_parity_test.go",
    "compile/backend_budget_test.go",
    "compile/shift_by_linux_test.go",
    "compile/mul_high_linux_test.go",
    "compile/word_carry_linux_test.go",
    "compile/count_zeros_linux_test.go",
    "compile/profile_instructions_test.go",
    "e2e/amd64.star",
    "e2e/.build/results/backend-parity-amd64.xml"
  ],
  "acceptance": {
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "checks": 120,
    "failures": 0,
    "runner": "QEMU user-mode baseline/max"
  },
  "limitations": [
    "FP residency and large compare immediates are outside the parity handoff"
  ]
}
```

</details>

### arm64 validation record

<details>
<summary>Historical arm64-completion.json snapshot</summary>

```json
{
  "scope": "handoff-backend-parity.md Phases 0\u20135; not the broader PPC roadmap",
  "architecture": "arm64",
  "status": "complete",
  "cpu_profiles": true,
  "features": [
    "LSLV/LSRV/ASRV/RORV",
    "UMULH, ADCS/SBCS",
    "CLZ/RBIT",
    "S/Z/C facts and no-borrow polarity",
    "flag-liveness-safe SUB/CBNZ loops"
  ],
  "evidence": [
    "compile/backend_parity_test.go",
    "compile/backend_budget_test.go",
    "compile/shift_by_linux_test.go",
    "compile/mul_high_linux_test.go",
    "compile/word_carry_linux_test.go",
    "compile/count_zeros_linux_test.go",
    "compile/profile_instructions_test.go",
    "e2e/arm64.star",
    "e2e/.build/results/backend-parity-arm64.xml"
  ],
  "acceptance": {
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "checks": 120,
    "failures": 0,
    "runner": "native ARM64 (explicit compiler profiles)"
  },
  "limitations": [
    "FP residency and large compare immediates are outside the parity handoff"
  ]
}
```

</details>

### riscv64 validation record

<details>
<summary>Historical riscv64-completion.json snapshot</summary>

```json
{
  "scope": "handoff-backend-parity.md Phases 0\u20135; not the broader PPC roadmap",
  "architecture": "riscv64",
  "status": "complete",
  "cpu_profiles": true,
  "features": [
    "baseline variable shifts and rotates",
    "MULHU and flag-free carry chains",
    "Zbb ROL/ROR/CLZ/CTZ/ANDN",
    "Zba SH1ADD/SH2ADD/SH3ADD",
    "direct zero-branch countdowns"
  ],
  "evidence": [
    "compile/backend_parity_test.go",
    "compile/backend_budget_test.go",
    "compile/shift_by_linux_test.go",
    "compile/mul_high_linux_test.go",
    "compile/word_carry_linux_test.go",
    "compile/count_zeros_linux_test.go",
    "compile/profile_instructions_test.go",
    "e2e/riscv64.star",
    "e2e/.build/results/backend-parity-riscv64.xml"
  ],
  "acceptance": {
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "checks": 116,
    "failures": 0,
    "runner": "QEMU user-mode baseline/max"
  },
  "limitations": [
    "FP residency and large compare immediates are outside the parity handoff",
    "Native full RVA profile validation remains conservative when Linux does not expose every mandate"
  ]
}
```

</details>

### 386 validation record

<details>
<summary>Historical 386-completion.json snapshot</summary>

```json
{
  "scope": "handoff-backend-parity.md Phases 0\u20135; not the broader PPC roadmap",
  "architecture": "386",
  "status": "complete",
  "cpu_profiles": true,
  "features": [
    "CL scalar shifts, SHLD/SHRD paired shifts and rotates",
    "native 32-bit MUL/ADC/SBB",
    "legacy visitors canonicalized to shared carry/high-product operations",
    "portable bit-count fallbacks"
  ],
  "evidence": [
    "compile/backend_parity_test.go",
    "compile/backend_budget_test.go",
    "compile/shift_by_linux_test.go",
    "compile/mul_high_linux_test.go",
    "compile/word_carry_linux_test.go",
    "compile/count_zeros_linux_test.go",
    "compile/profile_instructions_test.go",
    "e2e/386.star",
    "e2e/.build/results/backend-parity-386.xml"
  ],
  "acceptance": {
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "checks": 106,
    "failures": 0,
    "runner": "QEMU user-mode baseline/max"
  },
  "limitations": [
    "FP residency and large compare immediates are outside the parity handoff"
  ],
  "floating_point": {
    "scope": "handoff-386-fp.md P0-P4; native integer SIMD tracked separately below",
    "status": "complete",
    "completed_phases": [
      "P0 SSE2 baseline and fail-closed native verification",
      "P1 GP-resident SSE2 scalar arithmetic",
      "P2 inline math, accuracy and dctlogo; workspace paired integer operations",
      "P3 XMM residency, typed FP variable homes and FP label parameters",
      "P4 shared absolute-address FP literal pool and per-mapping relocation"
    ],
    "pending_phases": [],
    "abi": "IEEE bit-pattern integer slots: one word for FP32, two low-first words for FP64; cdecl EAX:EDX or Go ABI0 stack result",
    "operations": [
      "FAdd",
      "FSub",
      "FMul",
      "FDiv",
      "FSqrt",
      "FConvert",
      "integer sign/absolute masks",
      "FProductError via Dekker",
      "all 28 inline math entry points, both FP widths"
    ],
    "fma": false,
    "evidence": [
      "target/i386/float_test.go",
      "machine/fp_writes_i386_test.go",
      "compile/float_i386_test.go",
      "compile/float_linux_386_test.go",
      "compile/exact_product_linux_test.go",
      "compile/scoped_vars_linux_test.go",
      "compile/varfuzz/legacy_corpus_test.go",
      "compile/varfuzz/scoped_fuzz_test.go",
      "abi/entry_386_test.go",
      "compile/sse2_linux_386_test.go",
      "cpuprofile/x86_baseline_test.go",
      "compile/varfuzz/float_386_test.go",
      "target/i386/paired_test.go",
      "compile/word_memory_linux_386_test.go",
      "compile/math_cross_test.go",
      "compile/math_linux_test.go",
      "compile/math_accuracy_linux_test.go",
      "examples/dctlogo/main_test.go",
      "target/i386/float_memory_test.go",
      "compile/fp_i386_residency_test.go",
      "compile/fp_residency_linux_386_test.go",
      "compile/fp_residency_linux_test.go",
      "compile/fp_hint_review_linux_test.go",
      "machine/vector_test.go",
      "target/i386/literal_test.go",
      "machine/literal_386_relocation_test.go",
      "execution/relocation_linux_test.go",
      "execution/literal_linux_386_test.go",
      "compile/literal_linux_386_test.go",
      "compile/literals_test.go"
    ],
    "limitations": [
      "Managed frames are limited to 240 bytes; larger cases remain explicit limits",
      "386 FMA and native packed SIMD remain outside P0-P4"
    ],
    "strict_fp_sweep": {
      "programs_per_config": 3000,
      "configs": [
        "C/StackPlatform",
        "C/StackNoUse",
        "Go/StackPlatform",
        "Go/StackNoUse"
      ],
      "executions": 12000,
      "limits": 0,
      "failures": 0,
      "go_version": "1.27.2",
      "runner": "QEMU qemu32,-sse3",
      "phase": "P4"
    },
    "e2e": {
      "go_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "checks_per_version": 64,
      "failures": 0,
      "cpu_profiles": [
        "qemu32,-sse3",
        "max"
      ],
      "negative_probe": "GO386=softfloat driver, qemu32,-sse2 rejects with ErrCPUUnsupported",
      "phase": "P4",
      "junit": "e2e/.build/results/386-fp-p4/e2e.xml"
    },
    "validation_architectures": [
      "arm64",
      "amd64",
      "386",
      "riscv64",
      "ppc64le"
    ],
    "mixed_fp_sweep": {
      "phase": "P4",
      "accepted_cases": 3000,
      "successful_checks": 38555,
      "known_stack_frame_limits": 9766,
      "fp_allocation_pressure_failures": 0,
      "unexpected_errors": 0,
      "mismatches": 0,
      "per_configuration": {
        "Compile/C/NoUse": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform/Compact": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform128": {
          "executed": 1005,
          "known_limits": 3542
        },
        "Compile/Go/NoUse": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/Go/Platform+Func": {
          "executed": 4547,
          "known_limits": 0
        },
        "Foreign/C/Platform": {
          "executed": 3039,
          "known_limits": 0
        },
        "Go/C/Platform": {
          "executed": 5888,
          "known_limits": 3112
        },
        "Go/Go/Platform+Func": {
          "executed": 5888,
          "known_limits": 3112
        }
      },
      "matches_P3_counts": true
    },
    "evidence_directory": "e2e/.build/results/386-fp-p4",
    "p1_mixed_fp_sweep": {
      "accepted_cases": 3000,
      "variants_per_case": [
        "leaf",
        "native C call",
        "mixed Go/C call"
      ],
      "successful_checks": 29461,
      "known_stack_frame_limits": 18860,
      "fp_allocation_pressure_failures": 0,
      "unexpected_errors": 0,
      "mismatches": 0,
      "per_configuration": {
        "Compile/C/NoUse": {
          "executed": 0,
          "known_limits": 4547
        },
        "Compile/C/Platform": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform/Compact": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform128": {
          "executed": 1005,
          "known_limits": 3542
        },
        "Compile/Go/NoUse": {
          "executed": 0,
          "known_limits": 4547
        },
        "Compile/Go/Platform+Func": {
          "executed": 4547,
          "known_limits": 0
        },
        "Foreign/C/Platform": {
          "executed": 3039,
          "known_limits": 0
        },
        "Go/C/Platform": {
          "executed": 5888,
          "known_limits": 3112
        },
        "Go/Go/Platform+Func": {
          "executed": 5888,
          "known_limits": 3112
        }
      },
      "discarded_candidates": {
        "fp range": 4
      }
    },
    "baseline_math_determinism": {
      "function_width_pairs": 56,
      "samples_per_pair": 145,
      "reference_target": "amd64 (SSE2 baseline, no FMA)",
      "result": "matching AMD64 and P3 SHA256 digests",
      "nan_payloads": "canonicalized",
      "signed_zero": "preserved",
      "phase": "P4"
    },
    "residency": {
      "registers": "XMM3-7",
      "temporaries": "XMM0-2",
      "GP_ABI_words": "FP32=1, FP64=2",
      "spill_slots_386": "FP32=1, FP64=2 (4 bytes per slot)",
      "call_preservation": "All XMM registers are caller-saved for cdecl and Go ABI0",
      "literals": "Deduplicated 16-byte-aligned read-only code-local pool; absolute disp32 loads patched before RX and runtime registration"
    },
    "instruction_counts": {
      "counting": "Concrete statements, including RET and each grouped frame statement; literal data excluded",
      "FP64_ten_add_chain": {
        "P2": 114,
        "P3": 31,
        "movd_P2": 60,
        "movd_P3": 4,
        "P4": 31,
        "movd_P4": 4
      },
      "FP64_var_recurrence_64bit_counter": {
        "P2": 115,
        "P3": 69,
        "movd_P2": 24,
        "movd_P3": 8,
        "P4": 61,
        "movd_P4": 4
      },
      "native_width_IDCT_64samples_8coefficients": {
        "idctvar": 1556,
        "idctargs": 1943,
        "P3": {
          "idctvar": 1687,
          "idctargs": 2070
        }
      },
      "FP64_shared_constant_multiply_add": {
        "P4": 13,
        "pool_loads": 1
      }
    },
    "p2_mixed_fp_sweep": {
      "phase": "P2",
      "accepted_cases": 3000,
      "successful_checks": 38555,
      "known_stack_frame_limits": 9766,
      "fp_allocation_pressure_failures": 0,
      "unexpected_errors": 0,
      "mismatches": 0,
      "per_configuration": {
        "Compile/C/NoUse": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform/Compact": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/C/Platform128": {
          "executed": 1005,
          "known_limits": 3542
        },
        "Compile/Go/NoUse": {
          "executed": 4547,
          "known_limits": 0
        },
        "Compile/Go/Platform+Func": {
          "executed": 4547,
          "known_limits": 0
        },
        "Foreign/C/Platform": {
          "executed": 3039,
          "known_limits": 0
        },
        "Go/C/Platform": {
          "executed": 5888,
          "known_limits": 3112
        },
        "Go/Go/Platform+Func": {
          "executed": 5888,
          "known_limits": 3112
        }
      }
    },
    "raw_emission": {
      "missing_base_error": "compile.ErrCodeBaseRequired",
      "automatic_mapping": "Prepare().Bind",
      "known_base": "EmissionTemplate.LinkAt / machine.LinkRelocationsAt",
      "low_level_mapping": "execution.MapWithRelocations"
    }
  },
  "native_simd": {
    "scope": "handoff-386-simd.md P5",
    "status": "complete",
    "baseline": "i686 + SSE2",
    "optional_extensions": [
      "pclmulqdq"
    ],
    "register_homes": "XMM3-XMM7 shared with scalar FP; XMM0-XMM2 reserved expansion temporaries",
    "spills": "four 32-bit words (16 bytes), MOVDQU; EBP workspace or ESP + outgoing call area",
    "gp_edges": "64-bit lanes use low/high GPR pairs via MOVD/PUNPCKLDQ and MOVD/PSHUFD",
    "lowering": "128-bit integer native/expanded; wider vectors split; labels/Vars and unsupported operations scalarize; empty non-nil Features forces scalar lanes",
    "operations": [
      "load/store",
      "zero and pooled constants",
      "splat/extract/halfword insert/insert-zero",
      "add/subtract/and/or/xor",
      "32-bit lane immediate shifts/rotates",
      "16-bit lane multiply",
      "byte equality and mask bits",
      "PCLMULQDQ with all four selectors"
    ],
    "evidence": [
      "target/i386/vector.go",
      "target/i386/vector_test.go",
      "target/i386/vector_linux_386_test.go",
      "compile/vector_report_test.go",
      "compile/vector_linux_386_test.go",
      "compile/vector_shift_linux_test.go",
      "compile/vector_clmul_linux_test.go",
      "abi/cpu_profile_test.go",
      "cpuprofile/x86_test.go",
      "examples/sha256/main_test.go",
      "e2e/.build/results/386-p5/summary.md"
    ],
    "acceptance": {
      "go_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "runner": "QEMU 10.2.3 qemu32,-sse3 and max, private container binfmt namespace",
      "profile_checks": 134,
      "missing_sse2_probe": "included in profile checks; GO386=softfloat driver",
      "final_assembler_checks": 4,
      "final_pressure_and_call_checks": 4,
      "sha256_digest_modes": [
        "SSE2",
        "forced scalar"
      ],
      "sha256_instructions": {
        "scalar": 48001,
        "SSE2": 6777,
        "pool_data_counted": false
      },
      "varfuzz": "No vector grammar; existing integer/FP scalar fuzz/legacy regressions run in both profiles and versions. Dedicated native/scalar SIMD differentials cover vector lowering.",
      "failures": 0,
      "smoke_checks": 4,
      "native_go_test": "pass",
      "cross_target_vet": "pass",
      "harness_unit_tests": "pass",
      "diff_check": "pass"
    },
    "limitations": [
      "No FMA, AVX/VEX or native vector width above 128 bits",
      "Managed Go calls retain the existing 240-byte frame limit"
    ]
  }
}
```

</details>

### POWER validation record

<details>
<summary>Historical ppc-completion.json snapshot</summary>

```json
{
  "objective": "all the PPC work is done.",
  "scope": "All PPC implementation, optimization, integration and validation items discussed in the thread; no item is waived by this checklist.",
  "big_endian": "Big-endian linux/ppc64 (and ELFv1) support was removed on 2026-10-15; it is now an unsupported, cross-build-only target. Validation records named ppc64-*.xml and byte-order variants below are historical.",
  "hardware": {
    "available": false,
    "evidence": "User answered that no POWER machine is available; hardware validation remains unverified."
  },
  "requirements": [
    {
      "id": "elfv2-userspace",
      "requirement": "Separate LE sysroot; verified ELFv2 loader; PIE and real-C/cgo/shared-library tests",
      "status": "complete",
      "evidence": [
        "Separate Debian LE sysroot in container image (the former musl BE loader was removed with big-endian ppc64)",
        "e2e/ppc64.star: ppc64le POWER8/9/10, Go 1.26.9 and 1.27.2; PIE and actual shared-library/cgo callbacks pass.",
        "e2e/.build/results contains the four JUnit reports; total 803 passes, six expected skips, zero failures.",
        "Native go test ./... and harness unit tests pass; Linux/amd64, /386 and /riscv64 full QEMU suites pass after upstream purego update."
      ]
    },
    {
      "id": "hardware-publication",
      "requirement": "Validate executable-memory publication and cache synchronization on real POWER hardware",
      "status": "needs-hardware",
      "evidence": []
    },
    {
      "id": "managed-stacks",
      "requirement": "Generated stack-growth checks, frames beyond 640 bytes, pointer maps and runtime compatibility",
      "status": "pending",
      "evidence": []
    },
    {
      "id": "abi-shapes",
      "requirement": "Native FP/aggregate/variadic/stack arguments and wider call results; twelve Go entry arguments",
      "status": "pending",
      "evidence": []
    },
    {
      "id": "foreign-callbacks",
      "requirement": "Native FP/aggregate callback signatures and callbacks on foreign-created threads",
      "status": "in-progress",
      "evidence": [
        "C-created threads work when real cgo supplies TLS and runtime attachment; the nil-g rejection was removed from the real-cgo callback path.",
        "e2e/ppc64cgo tests concurrent foreign threads, repeated callbacks, registered JIT reentry, Go stack growth, GC and recovered callback panics in exe and PIE."
      ]
    },
    {
      "id": "ctr-loops",
      "requirement": "Select CTR countdown loops and report CTR constraints/clobbers",
      "status": "complete",
      "evidence": [
        "PreferCompactLoops selects typed CTR countdown loops after allocation and before range relaxation. Each external entry initializes CTR; the backedge bypasses initialization; exit restores the GPR count to zero.",
        "Safety analysis checks every counter use, calls/CTR consumers, overlapping loops, side entries, early exits and per-flag liveness through partial writers. Scheduled work between DEC and compare is supported.",
        "PreflightRegisterScopes exposes optional CTR/BDNZ opportunities; emitted special-resource reports include actual CTR clobbers without inventing a GPR ordinal.",
        "BDNZ relaxes from BDZ/B while preserving flags; an executing 36 KB loop exercises the long form.",
        "Native tests cover zero entry, observable counter restoration and body-count fallback; unit tests cover nested contention and CFG/flag barriers. All twelve CPU/Go/byte-order variants pass."
      ]
    },
    {
      "id": "arithmetic-flags",
      "requirement": "Reuse CR/XER facts from arithmetic in predicates",
      "status": "complete",
      "evidence": [
        "machine.Stream accepts exact per-flag effects from the physical emitter and preserves independent facts; snapshots detach aliases.",
        "PPC CR0 sign/zero and XER carry/borrow are reused at matching value widths; POWER9/10 can use CA32. Composed predicates transfer XER through CR7 without clobbering CR0; POWER8 fallback and MCRXRX have independent GNU assembler encoding checks.",
        "Narrowing/sign-extension aliases are width-proven. Calls and arithmetic right shifts invalidate only applicable facts; unrelated comparisons and logical operations preserve XER. Immediate and truncating-extension edge cases are covered.",
        "Countdown predicates emit addic. and bne without a redundant compare. Branch compaction preserves independently reachable jumps.",
        "e2e/.build/results/ppc64-ctr-loops.xml and ppc64le-ctr-loops.xml contain passing flag tests in every POWER8/9/10 and Go 1.26.9/1.27.2 variant, both byte orders; native, amd64, 386 and riscv64 regressions pass."
      ]
    },
    {
      "id": "variable-shifts",
      "requirement": "Direct register-count shifts/rotations with portable width/count semantics",
      "status": "complete",
      "evidence": [
        "Scalar value-count shifts remain semantic IR until selection. PPC emits SLD/SRD/SRAD or SLW/SRW/SRAW with a full unsigned count clamp; rotations use RLDCL/RLWNM, NEG for right rotation and repeated narrow patterns for 8/16-bit values.",
        "Register reuse supports either dead input; arithmetic right shifts report CR0/XER effects and rotations preserve flag facts. Byte/text sizes, PCs, reserved temporaries and independent GNU POWER8 encoding goldens are tested.",
        "Execution tests cover every value/count width, oversized and high-bit counts, live source/count operands, forced spills, scope exports and label arguments. Targets without a native register-count operation receive a verified portable expansion, including narrow rotations and paired counts on 386.",
        "e2e/.build/results/ppc64-variable-shifts.xml and ppc64le-variable-shifts.xml: 500 passes, zero failures; each new execution test ran in all twelve POWER/Go/byte-order variants. Native go test ./..., go vet ./..., harness tests and full Linux/amd64,/386,/riscv64 QEMU suites pass."
      ]
    },
    {
      "id": "wide-arithmetic",
      "requirement": "Native carry chains and high-half multiply for 128-bit lowering",
      "status": "complete",
      "evidence": [
        "Builder wide add/sub/multiply retain scalar carry/borrow and high-product IR. Public IR includes OpCarryAdd/OpBorrowSub, OpAddWithCarry/OpSubWithBorrow and OpMulHigh; portable selection preserves width semantics on every existing target, including register pairs on 386.",
        "Single-use carry extraction fuses into selected high-word operations. Allocation reuses a low-word XER fact only when operation, width and operands match; otherwise emission recomputes it. Wide add/sub select ADDC/ADDE and SUBFC/SUBFE chains; observed carry values are materialized. Incoming scalar carry operands use their low bit.",
        "PPC MULHDU/MULHWU supply native unsigned high products. Wide multiplication uses MULHDU for its low-word high half and can contract cross-products to MADDLD on POWER9/10. The new instruction encodings were independently checked with GNU POWER8 assembler.",
        "Carry chains report CR0/XER effects without inventing binary carry predicates. Width-proven identity/widening aliases preserve result flags; CTR safety analysis recognizes carry consumers and all five fused operands.",
        "Execution tests cover carry/borrow boundaries, 200 deterministic random wide products and sums, operand aliasing, scope/label transfers, shared carries, overwritten XER, high-result predicate reuse, all scalar widths and full unsigned carry operands.",
        "e2e/.build/results/ppc64-wide-arithmetic.xml and ppc64le-wide-arithmetic.xml: 500 passes, zero failures. All seven new execution tests pass in every POWER8/9/10, Go 1.26.9/1.27.2 and byte-order variant; native go test ./..., go vet ./..., harness tests and full Linux/amd64,/386,/riscv64 QEMU regression suites pass."
      ]
    },
    {
      "id": "cpu-levels",
      "requirement": "Explicit POWER8/9/10 capabilities and POWER9 integer multiply-add",
      "status": "complete",
      "evidence": [
        "abi.PPC64CPU and CompileOptions.PPC64CPU select POWER8/9/10; default is POWER8. Emission reports preserve the resolved level in straight-line and control-flow functions.",
        "Native CPU gating uses Linux HWCAP2, verified under POWER8/9/10 QEMU for both byte orders and Go 1.26.9/1.27.2; text and scoped preflight support explicit cross-target levels.",
        "POWER9/10 select MADDLD for single-use arbitrary and scaled integer products; shared products stay materialized. Narrow results retain their modular width; destination/operand aliasing is covered.",
        "MADDLD encoding 0x106429b3 independently checked against Go tool asm; byte/text sizes, implicit writes and preservation of CR/XER/FPSCR covered.",
        "e2e/.build/results/ppc64-cpu-levels.xml and ppc64le-cpu-levels.xml: 440 pass, zero failures; native go test ./..., go vet ./..., harness tests and Linux/amd64,/386,/riscv64 QEMU regression suites pass."
      ]
    },
    {
      "id": "fp-residency",
      "requirement": "Allocate floating intermediates to FPRs across operations",
      "status": "complete",
      "evidence": [
        "Scalar FP register residency in F3-F13, eight-byte spill homes, bit-preserving GPR boundaries, call spills, scopes/labels, native FNEG/FABS and shared PIC literal pools.",
        "docs/fp-performance.md records all three optimization stages and before/after counts; FPow POWER8 drops from 1518 to 821 instructions."
      ]
    },
    {
      "id": "memory-and-allocation",
      "requirement": "Native narrow loads/stores, better addressing, C callee-saved allocation",
      "status": "pending",
      "evidence": [
        "Address-fold guards preserve pointer-width truncation on wider targets; scaled arithmetic now truncates every expansion path. Native narrow load/store opcodes and C callee-saved allocation remain pending."
      ]
    },
    {
      "id": "far-branches",
      "requirement": "Flag-preserving branches beyond direct branch range",
      "status": "pending",
      "evidence": []
    },
    {
      "id": "openbsd-port",
      "requirement": "OpenBSD/ppc64 implementation and VM acceptance",
      "status": "pending",
      "evidence": []
    },
    {
      "id": "aix-port",
      "requirement": "AIX/ppc64 implementation and execution acceptance",
      "status": "pending",
      "evidence": []
    }
  ],
  "latest_validation": {
    "date": "2026-10-13",
    "checks": {
      "ppc64-elfv2-integration.xml": {
        "pass": 123,
        "skip": 6,
        "fail": 0
      },
      "ppc64-standard-after-elfv2.xml": {
        "pass": 223,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-elfv2-integration.xml": {
        "pass": 240,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-standard-after-elfv2.xml": {
        "pass": 217,
        "skip": 0,
        "fail": 0
      }
    },
    "image_bytes": 16088538354
  },
  "cpu_validation": {
    "date": "2026-10-13",
    "checks": {
      "ppc64-cpu-levels.xml": {
        "pass": 223,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-cpu-levels.xml": {
        "pass": 217,
        "skip": 0,
        "fail": 0
      }
    }
  },
  "next_work": "Implement native narrow memory operations and C callee-saved allocation, then continue every remaining requirement; hardware cache validation still has no POWER runner.",
  "loop_and_flag_validation": {
    "date": "2026-10-13",
    "checks": {
      "ppc64-ctr-loops.xml": {
        "pass": 253,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-ctr-loops.xml": {
        "pass": 247,
        "skip": 0,
        "fail": 0
      }
    }
  },
  "variable_shift_validation": {
    "date": "2026-10-13",
    "checks": {
      "ppc64-variable-shifts.xml": {
        "pass": 253,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-variable-shifts.xml": {
        "pass": 247,
        "skip": 0,
        "fail": 0
      }
    }
  },
  "wide_arithmetic_validation": {
    "date": "2026-10-13",
    "checks": {
      "ppc64-wide-arithmetic.xml": {
        "pass": 253,
        "skip": 0,
        "fail": 0
      },
      "ppc64le-wide-arithmetic.xml": {
        "pass": 247,
        "skip": 0,
        "fail": 0
      }
    }
  }
}
```

</details>

### LoongArch validation record

<details>
<summary>Historical loong64-completion.json snapshot</summary>

```json
{
  "architecture": "loong64",
  "platform": "linux",
  "scope": "handoff-loong64.md L0 through L4",
  "status": "L0/L1/L2/L3/L4 complete; LASX lowering out of scope",
  "phases": {
    "L0": "complete",
    "L1": "complete",
    "L2": "complete",
    "L3": "complete: scalar FP32/FP64, baseline FMA, residency, Var/label FP homes, literals, inline math",
    "L4": "complete: 128-bit LSX integer lowering, shared FP/vector allocation, calls, spills, feature gates and reports"
  },
  "features": [
    "la64v1.0 baseline with process HWCAP LSX/LASX discovery",
    "shared byte/text plans and exact visitor sizing",
    "up to four instruction constants and validated symbol relocations",
    "16/21/26-bit scaled branches with long/far relaxation",
    "leaf C and Go entries, 128-bit C results",
    "stack and caller workspace spills, scoped mutable variables",
    "full-count shifts/rotates, carry/borrow, high multiply, CLZ/CTZ",
    "ALSL.D scaled arithmetic, BSTRPICK.D, branch-free selection",
    "indexed memory, explicit byte order, direct zero-branch countdowns",
    "C calls and runtime callbacks via purego plus a project-owned 16-byte-aligned C trampoline",
    "Go ABIInternal calls with sixteen integer register arguments and caller-owned homes",
    "pointer-free Go 1.26/1.27 runtime registration and PC/SP unwind metadata",
    "C-entry GPR/FPR preservation across managed Go calls",
    "LP64D sign extension for typed 32-bit outbound C arguments",
    "foreign pthread callback reentry into registered JIT code with GC and stack growth",
    "baseline FP32/FP64 arithmetic, square root and width conversion",
    "hardware FMA with direct binary32 rounding and deferred contraction",
    "f8-f23 allocation and scoped variable/label homes; f0-f2 expansion temporaries",
    "shared PCADDU12I + FLD literal pools and exact GP/FP clobber reporting",
    "all 28 inline math functions at both widths with measured budgets",
    "FCSR0 effects separated from integer flags and non-signaling bank copies",
    "128-bit LSX integer arithmetic, including VMUL.D, shifts/rotates and byte equality masks",
    "LSX unaligned/indexed vector memory and PCADDU12I + VLD literal constants",
    "shared sixteen-home f8-f23 FP/vector bank and full 128-bit call spills",
    "CPU-profile/HWCAP LSX gating, LASX implies LSX, forced scalar feature mode"
  ],
  "abi_sources": [
    "Go 1.26.9 and 1.27.2 internal/abi/abi_loong64.go",
    "Go cmd/internal/obj/loong64/{a.out,cpu}.go and runtime/asm_loong64.s",
    "https://github.com/loongson/la-abi-specs/blob/release/lapcs.adoc"
  ],
  "acceptance": {
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "runner": "QEMU 10.2.3 la464,lsx=off,lasx=off and max",
    "hardware_cache_publication": "not validated",
    "original_fp_call_legacy_paths": "all 32 original integer/FP call programs x 8 config indices, on both CPUs",
    "native_go_test": "pass",
    "cross_target_vet": "pass",
    "harness_unit_tests": "pass",
    "diff_check": "pass",
    "profile_checks": 130,
    "smoke_checks": 4,
    "failures": 0,
    "integer_sweep": {
      "programs_per_profile": 3000,
      "profiles": 2,
      "configurations_per_program": 4,
      "executions": 24000,
      "mismatches": 0,
      "waived_compile_limits": 0
    },
    "legacy_integer_replays": 128,
    "l1_evidence": "e2e/.build/results/loong64-l1/summary.md",
    "evidence": "e2e/.build/results/loong64-l3/summary.md",
    "mixed_integer_call_sweep": {
      "programs_per_profile": 500,
      "profiles": 2,
      "successful_executions_per_profile": 2364,
      "expected_limits_per_profile": 197,
      "limit_reasons": [
        "128-byte test stack budget",
        "512-byte managed frame limit"
      ],
      "unexpected_compile_errors": 0,
      "mismatches": 0
    },
    "original_integer_call_legacy": {
      "programs": 16,
      "profiles": 2,
      "successful_executions_per_profile": 64,
      "expected_limits_per_profile": 10
    },
    "sysroot": {
      "publisher": "https://github.com/loong64/cross-tools/releases/tag/20260912",
      "libc": "musl 1.2.5",
      "arm64_archive_sha256": "3f4c46cc5b7247f5498ce3b3d48e4f923cade5fe13859839d806504cfc82a8ce",
      "amd64_archive_sha256": "425cba4b4edb9555a7268a6bb78dcbb9dbde83905031b0d144ce1adc76be29aa",
      "both_target_libcs_baseline_tested": true,
      "image_built_for": "linux/arm64",
      "rejected_candidate": "Loongson glibc 2.42 loader uses LSX unconditionally"
    },
    "l2_evidence": "e2e/.build/results/loong64-l2/summary.md",
    "l3_profile_checks": 130,
    "l3_smoke_checks": 4,
    "l3_assembler_final_checks": 4,
    "l3_sweep_go_version": "1.27.2",
    "l3_sweep": {
      "baseline": {
        "integer_programs": 3000,
        "fp_programs": 3000,
        "successful_executions": 89281,
        "expected_limits": 7366,
        "results": {
          "limit:Compile/C/Platform128": 4318,
          "limit:Go/C/Platform": 2891,
          "limit:Go/Go/Platform+Func": 157,
          "pass:Compile/C/NoUse": 9095,
          "pass:Compile/C/Platform": 9095,
          "pass:Compile/C/Platform/Compact": 9095,
          "pass:Compile/C/Platform128": 4777,
          "pass:Compile/Go/NoUse": 9095,
          "pass:Compile/Go/Platform+Func": 9095,
          "pass:Foreign/C/Platform": 6077,
          "pass:Go/C/Platform": 15109,
          "pass:Go/Go/Platform+Func": 17843
        },
        "legacy_pairs": 256,
        "legacy_expected_limits": 36,
        "legacy_passes": 220,
        "mismatches": 0,
        "unexpected_compile_errors": 0
      },
      "max": {
        "integer_programs": 3000,
        "fp_programs": 3000,
        "successful_executions": 89281,
        "expected_limits": 7366,
        "results": {
          "limit:Compile/C/Platform128": 4318,
          "limit:Go/C/Platform": 2891,
          "limit:Go/Go/Platform+Func": 157,
          "pass:Compile/C/NoUse": 9095,
          "pass:Compile/C/Platform": 9095,
          "pass:Compile/C/Platform/Compact": 9095,
          "pass:Compile/C/Platform128": 4777,
          "pass:Compile/Go/NoUse": 9095,
          "pass:Compile/Go/Platform+Func": 9095,
          "pass:Foreign/C/Platform": 6077,
          "pass:Go/C/Platform": 15109,
          "pass:Go/Go/Platform+Func": 17843
        },
        "legacy_pairs": 256,
        "legacy_expected_limits": 36,
        "legacy_passes": 220,
        "mismatches": 0,
        "unexpected_compile_errors": 0
      }
    },
    "l3_math_counts": "e2e/.build/results/loong64-l3/math-counts.md",
    "l3_expected_limit_reasons": [
      "128-byte test stack budget",
      "512-byte managed frame limit"
    ]
  },
  "review_round_1": {
    "items": "1-6 implemented",
    "fixes": [
      "Realign LoongArch and RISC-V C callees after the runtime foreign-stack transition, preserving exact incoming SP and both integer results",
      "Include R21 in the LoongArch Go-call clobber report",
      "Report preservation according to C versus Go entry ABI on LoongArch and RISC-V",
      "Sign-extend 32-bit RISC-V C arguments consistently with LP64 psABI, retaining LoongArch behavior",
      "Require StackPlatform for outbound calls/syscalls in labeled and straight-line code on every backend",
      "Reject out-of-range LoongArch 12-bit immediates instead of silently truncating",
      "Preserve test flags when invoking the container's patched QEMU explicitly"
    ],
    "independent_C_fixtures": "SP mod 16 and eighth-argument leaf; volatile aligned __int128 local compiled by GCC",
    "regression_cpus": [
      "la464,lsx=off,lasx=off",
      "max",
      "rv64"
    ],
    "go_versions": [
      "1.26.9",
      "1.27.2"
    ],
    "final_acceptance": {
      "loong64": 130,
      "riscv64": 140,
      "smoke": 8,
      "failures": 0,
      "native_tests": "pass",
      "harness_tests": "pass",
      "cross_target_vet": "pass",
      "diff_check": "pass"
    },
    "initial_acceptance_failure": "LoongArch max / Go 1.27.2 varfuzz: runtime.Pinner leak panic. Three isolated full package repeats and a full profile-matrix rerun passed. Retained rather than omitted from evidence.",
    "additional_gc_stress": "GOGC=10 GODEBUG=gccheckmark=1 on LoongArch max / Go 1.27.2 found an unmarked object; cause unresolved. See evidence for controlled comparison against the previous gateway.",
    "evidence": "e2e/.build/results/loong64-review/summary.md",
    "previous_gateway_gc_comparison": "Temporary direct-purego overlay: four full package runs passed with GOGC=10 GODEBUG=gccheckmark=1; this does not establish the cause or age of the current-gateway GC failure."
  },
  "review_round_2": {
    "status": "required items 1-3 implemented; optional item 4 Builder API gap documented",
    "qemu_argv": "Round 1 fix retained; multi-architecture argv unit tests added; amd64/386/riscv64/loong64 suites rerun using explicit patched QEMU, including the 386 missing-SSE2 negative probe",
    "long_chains": {
      "selector": "iterative reachability and suspended-node scheduling; folding/order preserved",
      "builder": "iterative deferred-expression materialization, validation and invalid-value descent",
      "reproduction_before": "10000 operations with 1 MiB Go stack: fatal stack overflow in prior selector",
      "reproduction_after": "1200000 instruction operations and 300000 deferred-expression operations compile and execute with 1 MiB Go stack",
      "regressions": [
        "subprocess long-chain test for instruction and expression forms",
        "shared expression DAG validation/materialization",
        "narrow parameters with garbage upper bits",
        "320 live GP/FP chain prefixes with spill offsets above 2047"
      ]
    },
    "managed_frames": {
      "loong64_limit_bytes": 640,
      "riscv64_limit_bytes": 640,
      "runtime_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "reserve_justification": "800-byte Go NOSPLIT reserve minus 160 bytes: 40-byte invocation gateway plus at most 120-byte automatic LoongArch NOSPLIT leaf. morestack allocates no user-stack frame before switching to g0. Outgoing homes are included in the generated frame. Indirect calls retain Go linker assumptions about splittable callees; aggregate arbitrary NOSPLIT/generated call chains are not proven by a per-frame cap.",
      "leaf_saves": "drop unconditional full C save sets for managed leaf entries; keep actual allocated GPR saves. Allocation/expansion FPRs are C-volatile. Functions with Go calls keep all C-preserved GPR/FPR saves.",
      "boundary_tests": "execute exact 640-byte managed frames with three Go calls, live GP/FP values, GC and stack growth; compiler and registrar reject 656 bytes"
    },
    "limit_comparison": {
      "go_version": "1.27.2",
      "start_index": 100000,
      "accepted_cases_per_integer_or_fp_mode": 128,
      "variants": [
        "leaf",
        "native C calls",
        "mixed calls"
      ],
      "Go/C/Platform_attempts_per_cpu": 768,
      "before_limits_per_cpu": 125,
      "after_limits_per_cpu": 0,
      "before_limit_percent": 16.276041666666664,
      "after_limit_percent": 0,
      "cpus": [
        "la464,lsx=off,lasx=off",
        "max"
      ],
      "other_limits": "128-byte test stack limits still counted separately; not waived as passes",
      "mismatches": 0
    },
    "public_byte_order_memory": {
      "builder_big_endian_selector": false,
      "public_ir_and_machine_support": true,
      "machine_execution_coverage": "target/loong64 TestNativeMemoryAddressPlans exercises native and big-endian operations"
    },
    "evidence": "e2e/.build/results/loong64-review2/summary.md",
    "acceptance": {
      "native_go_test_all": "pass",
      "harness_go_test_all": "pass",
      "cross_target_vet": "pass",
      "diff_check": "pass",
      "go_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "qemu_dispatch": "explicit patched QEMU; private binfmt retained for reexec",
      "full_checks": {
        "loong64": 130,
        "riscv64": 140,
        "amd64": 144,
        "386": 134
      },
      "initial_386_failures": {
        "count": 4,
        "cause": "round 1 syscall fixture used ConstNative(39), 32 bits on 386; Syscall requires 64 bits",
        "fix": "use Const(39)",
        "replay": "all four compiler-package CPU/version executions pass; initial failures retained in 386.xml"
      },
      "final_refresh": {
        "checks": 30,
        "failures": 0,
        "coverage": "builder package on loong64/riscv64/amd64/386 and compiler package on 386, both CPU profiles and both Go versions"
      },
      "qemu_argv_probes": {
        "checks": 6,
        "failures": 0,
        "selected_test_runs_per_probe": 2,
        "excluded_test_runs": 0
      },
      "remaining_failures_in_required_round_2_gates": 0,
      "round_1_gc_stress_observation": "remains unresolved; not reproduced or claimed fixed by round 2"
    }
  },
  "gc_investigation": {
    "status": "GC-checker failure reproduced in standalone standard Go under QEMU; original Pinner panic still unresolved",
    "production_fix": false,
    "standalone_probe": "e2e/probes/gcmap/main.go",
    "probe_dependencies": "standard library only; no NyanJIT, purego, unsafe, C calls, metadata registration, or emitted code",
    "probe_workload": "20 goroutines, 400000 nested maps per process",
    "control_runs": [
      {
        "config": "go127-max",
        "cpu": "max",
        "overrides": {},
        "exit_codes": [
          0,
          0,
          2,
          0,
          0,
          0
        ],
        "passes": 5,
        "failures": 1
      },
      {
        "config": "go127-baseline",
        "cpu": "la464,lsx=off,lasx=off",
        "overrides": {},
        "exit_codes": [
          0,
          0,
          0,
          2,
          0,
          0
        ],
        "passes": 5,
        "failures": 1
      },
      {
        "config": "go127-nogreentea-max",
        "cpu": "max",
        "overrides": {},
        "exit_codes": [
          0,
          0,
          0,
          0,
          0,
          0
        ],
        "passes": 6,
        "failures": 0
      },
      {
        "config": "go127-noasync-max",
        "cpu": "max",
        "overrides": {
          "GODEBUG": "gccheckmark=1,asyncpreemptoff=1"
        },
        "exit_codes": [
          0,
          0,
          0,
          0,
          0,
          0
        ],
        "passes": 6,
        "failures": 0
      },
      {
        "config": "go127-oneproc-max",
        "cpu": "max",
        "overrides": {
          "GOMAXPROCS": "1"
        },
        "exit_codes": [
          0,
          0,
          0,
          0,
          0,
          0
        ],
        "passes": 6,
        "failures": 0
      },
      {
        "config": "go126-max",
        "cpu": "max",
        "overrides": {},
        "exit_codes": [
          0,
          0,
          0,
          2,
          0,
          0
        ],
        "passes": 5,
        "failures": 1
      },
      {
        "config": "go126-baseline",
        "cpu": "la464,lsx=off,lasx=off",
        "overrides": {},
        "exit_codes": [
          0,
          0,
          0,
          0,
          0,
          0
        ],
        "passes": 6,
        "failures": 0
      }
    ],
    "native_arm64_control": "one run passes",
    "current_full_package_gc_repeats": 5,
    "preserved_round_1_sweep_repeats": 10,
    "compiler_only_gc_repeats": 3,
    "optional_suite": "e2e/loong64_gc.star",
    "stress_matrix": {
      "initial": "three profile processes passed; Go 1.26.9 baseline exited 2; unwritable JUnit path lost full output; summary retained",
      "isolated_baseline_repeat": "Go 1.26.9 baseline: build and three-repeat execution pass",
      "recorded_matrix_repeat": {
        "checks": 6,
        "failures": 1,
        "failure_profile": "Go 1.27.2 / la464,lsx=off,lasx=off",
        "reason": "checkmark found unmarked object",
        "evidence": "e2e/.build/results/loong64-gc/profiles-repeat.xml"
      },
      "settings": "GOGC=10 GODEBUG=gccheckmark=1; three complete package repeats per process; no retries or skip reclassification"
    },
    "conclusion": "Standalone failures are reproduced with the published tonistiigi 10.2.3 build; Debian 10.0.13 and unpatched upstream 10.2.3 GCC/glibc controls each pass 40 runs. This narrows the issue to an emulator-build difference without identifying a particular patch, compiler or libc cause. The original Pinner panic is not independently reproduced.",
    "native_tests": "pass",
    "harness_tests": "pass",
    "cross_target_vet": "pass",
    "diff_check": "pass",
    "evidence": "e2e/.build/results/loong64-gc2/summary.md",
    "control_interpretation": "gccheckmark=1 already sets asyncpreemptoff=1 in both Go runtimes. The explicit noasync sample is redundant and supplies no preemption evidence.",
    "emulator_comparison": {
      "host": "native linux/arm64",
      "guest_executable": "identical standalone standard-library-only map-only-1.27.2 binary across user-mode emulators",
      "conditions": "GOGC=10 GODEBUG=gccheckmark=1; baseline la464,lsx=off,lasx=off and max; 20 fresh processes per CPU",
      "published_and_debian": [
        {
          "config": "tonistiigi-baseline",
          "cpu": "la464,lsx=off,lasx=off",
          "exit_codes": [
            0,
            2,
            0,
            0,
            0,
            2,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 18,
          "failures": 2
        },
        {
          "config": "debian-baseline",
          "cpu": "la464,lsx=off,lasx=off",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 20,
          "failures": 0
        },
        {
          "config": "tonistiigi-max",
          "cpu": "max",
          "exit_codes": [
            2,
            0,
            0,
            2,
            0,
            0,
            0,
            0,
            2,
            2,
            2,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 15,
          "failures": 5
        },
        {
          "config": "debian-max",
          "cpu": "max",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 20,
          "failures": 0
        }
      ],
      "unpatched_upstream": [
        {
          "config": "stock102-baseline",
          "cpu": "la464,lsx=off,lasx=off",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 20,
          "failures": 0
        },
        {
          "config": "stock102-max",
          "cpu": "max",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 20,
          "failures": 0
        }
      ],
      "upstream_source": "https://github.com/qemu/qemu/tree/v10.2.3",
      "source_archive_sha256": "d0ae37de1bb6df9dd6824078cb41903ecce8734f33696b5f717ceab66e99e4f0",
      "upstream_build": "GCC 14.2.0, GNU ld 2.44, glibc; loongarch64-linux-user only, no binfmt patches",
      "native_arm64": [
        {
          "go_version": "1.26.9",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 30,
          "failures": 0
        },
        {
          "go_version": "1.27.2",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 30,
          "failures": 0
        }
      ],
      "pinner_only_control": [
        {
          "config": "toni-pin-max",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 6,
          "failures": 0
        },
        {
          "config": "toni-pin-baseline",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 6,
          "failures": 0
        },
        {
          "config": "debian-pin-max",
          "exit_codes": [
            0,
            0,
            0,
            0,
            0,
            0
          ],
          "passes": 6,
          "failures": 0
        }
      ]
    },
    "selectable_runner": {
      "option": "NYANJIT_E2E_LOONG64_QEMU=debian",
      "default": "tonistiigi",
      "stock_binary": "/opt/nyanjit/qemu-debian/qemu-loongarch64",
      "private_binfmt_flags": "F; no P since stock QEMU constructs argv[0]",
      "direct_dispatch": "stock QEMU receives executable once; tonistiigi receives executable then explicit original argv[0]",
      "container_build": "repository e2e/container/Dockerfile with VM_OSES= OPENBSD_ARCHS= LINUX_ONLY=true, image nyanjit-e2e:loong64-gc-full",
      "tested_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "acceptance": {
        "debian-runner.xml": {
          "checks": 6,
          "failures": 0
        },
        "private-probes.xml": {
          "checks": 10,
          "failures": 0
        },
        "explicit-probes.xml": {
          "checks": 10,
          "failures": 0
        },
        "debian-matrix.xml": {
          "checks": 130,
          "failures": 0
        }
      },
      "regressions": "runner mode validation, explicit/private argv conventions, settings forwarded by run.sh, ELF registration match and flags, failed setup preserves previous handler",
      "disabled_gc_features": []
    }
  },
  "lsx_lowering": {
    "native_bits": 128,
    "integer_lanes_bits": [
      8,
      16,
      32,
      64
    ],
    "allocation": {
      "shared_FP_and_vector_homes": "f8-f23 (sixteen total)",
      "expansion_temporaries": "f0-f2",
      "excluded_partial_preserved_aliases": "vr24-vr31: LP64D preserves only their low 64-bit FPR values",
      "call_policy": "spill complete live vectors across C and Go calls",
      "spill_slot_bytes": 16,
      "managed_frame_limit_bytes": 640
    },
    "operations": [
      "unaligned VLD/VST, signed 12-bit offsets, VLDX/VSTX indexed forms",
      "PCADDU12I + VLD literal constants",
      "splat, extract, insert, zero, insert-zero",
      "add, subtract, multiply, bitwise AND/OR/XOR",
      "immediate and scalar/per-lane variable shifts and rotations with full unsigned-count semantics",
      "byte equality and VMSKLTZ.B/VPICKVE2GR.WU logical masks"
    ],
    "native_64_bit_multiply": "VMUL.D verified in Go opcode tables and QEMU; covered by differential and aliasing tests",
    "feature_policy": "nil follows resolved profile/HWCAP; empty non-nil forces scalar; explicit LSX/LASX requirements reject incompatible explicit CPU profiles with ErrCPUUnsupported; LASX implies LSX but emits no LASX instructions",
    "reports": "Native/Expanded/Split/Scalarized; exact temp writes from the common vector plan; per-lane right rotation reports Native",
    "fallbacks": [
      "carryless multiplication",
      "non-byte-equality comparisons",
      "short vector shapes",
      "scoped/label vector homes"
    ],
    "sources": [
      "Go 1.26.9/1.27.2 cmd/internal/obj/loong64/instOp.go, asm.go and assembler encoding tests",
      "Go cmd/compile/abi-internal.md: no callee-save registers",
      "https://cdn.kernel.org/doc/html/latest/arch/loongarch/introduction.html",
      "https://github.com/loongson/la-abi-specs/blob/release/lapcs.adoc",
      "https://github.com/qemu/qemu/blob/v10.2.3/target/loongarch/insns.decode"
    ],
    "reference_limitations": {
      "published_manual": "Volume 1 is base architecture; the published Volume 2 vector manual is a two-page TBD stub",
      "x_arch": "golang.org/x/arch v0.32.0 loong64asm has no LSX decoder. Scalar expansion words are decoded; LSX words are pinned to Go/QEMU references and executed against independent lane oracles."
    },
    "validation": {
      "native_go_test_all": "pass",
      "cross_target_vet": "pass",
      "diff_check": "pass",
      "container_image": "nyanjit-e2e:loong64-gc-full",
      "qemu": "tonistiigi 10.2.3, private binfmt namespace",
      "cpus": [
        "la464,lsx=off,lasx=off",
        "max"
      ],
      "go_versions": [
        "1.26.9",
        "1.27.2"
      ],
      "full_package_and_e2e_matrix": {
        "checks_per_Go_version": 66,
        "total_checks": 132,
        "failures": 0,
        "skips": 0,
        "junit": "/cache/results/lsx-loong64-final.xml"
      },
      "randomized_vectors": {
        "programs": 200,
        "configurations": [
          "baseline/default",
          "baseline/forced-scalar",
          "max/default-LSX",
          "max/forced-scalar"
        ],
        "matching_execution_records": 2816,
        "mismatches": 0,
        "final_native_replay_records": 704,
        "final_native_replay_mismatches": 0,
        "reference": "amd64 forced-scalar fingerprints"
      },
      "direct_aliasing": "all integer lane widths, both source aliases and a distinct destination, scalar and per-lane counts including overshifts and high 64-bit counts",
      "mixed_pressure": "24 vectors and 12 FP values for leaf stack/workspace; 6 vectors and 6 FP values around foreign C, managed C and Go calls with GC/stack growth, both FP widths",
      "managed_frame_boundary": "22 live vectors execute in an exact 640-byte frame across Go stack growth/GC on both Go versions; 656-byte frame rejected",
      "indexed_memory": "unaligned VLDX/VSTX execution and guards on both Go versions",
      "vector_fuzzer": "shared varfuzz remains scalar-only; separate randomized vector differential replay and lane-oracle tests cover vectors",
      "sha256": {
        "scalar_listing_instructions": 41770,
        "LSX_listing_instructions": 2586,
        "instruction_reduction_percent": 93.8,
        "digests": "all match crypto/sha256 in native LSX and scalar modes on both Go versions",
        "hardware_timing": "not measured"
      }
    }
  }
}
```

</details>


## Compile-time baseline

The former perf-baseline.json records post-round-6 measurements before allocation reductions: Go 1.27.2 linux/arm64 on CPU 5, GOMAXPROCS=1, denominator source IR instructions before vector legalization. The complete original samples are retained below; later improvement tables in LTM use different baselines. The recording command was:

```sh
taskset -c 5 env GOMAXPROCS=1 go test ./compile -run '^$' -bench '^BenchmarkPrepare$' -benchmem -benchtime=300ms -count=5 -cpu=1
```

| Workload | ns/op | B/op | allocs/op | Source instructions/op | ns/instruction | B/instruction | allocs/instruction |
|----------|-------|------|-----------|------------------------|----------------|---------------|--------------------|
| calls | 104611501.0 | 95703000.0 | 1164721.0 | 10004.0 | 10457.0 | 9566.0 | 116.4 |
| chain | 12306693.0 | 41592583.0 | 73597.0 | 8025.0 | 1534.0 | 5183.0 | 9.171 |
| fp | 76226702.0 | 93948180.0 | 793515.0 | 12025.0 | 6339.0 | 7813.0 | 65.99 |
| loops | 1981299055.0 | 557929400.0 | 345001.0 | 12005.0 | 165039.0 | 46475.0 | 28.74 |
| pressure | 20714686.0 | 68494821.0 | 136400.0 | 16001.0 | 1295.0 | 4281.0 | 8.524 |
| scopes | 9263542665.0 | 28484464.0 | 46878.0 | 8003.0 | 1157509.0 | 3559.0 | 5.858 |
| sha256-scalar | 191683190.0 | 266392808.0 | 387045.0 | 3187.0 | 60145.0 | 83587.0 | 121.4 |
| sha256-simd | 15534973.0 | 21178774.0 | 173301.0 | 3187.0 | 4874.0 | 6645.0 | 54.38 |
| small | 62990.0 | 168056.0 | 618.0 | 44.0 | 1432.0 | 3819.0 | 14.05 |
| tiny | 8504.0 | 13200.0 | 169.0 | 3.0 | 2835.0 | 4400.0 | 56.33 |
| vectors | 57798474.0 | 68966684.0 | 663528.0 | 9004.0 | 6419.0 | 7660.0 | 73.69 |

### Full baseline samples

<details>
<summary>Historical perf-baseline.json, including all samples and recording metadata</summary>

```json
{
  "schema": 1,
  "go": "go version go1.27.2 linux/arm64",
  "host": "aarch64",
  "gomaxprocs": 1,
  "affinity_cpu": 5,
  "command": "taskset -c 5 env GOMAXPROCS=1 go test ./compile -run '^$' -bench '^BenchmarkPrepare$' -benchmem -benchtime=300ms -count=5 -cpu=1",
  "denominator": "source IR instructions, before vector legalization",
  "workloads": {
    "chain": {
      "median": {
        "ns/op": 12306693.0,
        "B/insn": 5183.0,
        "allocs/insn": 9.171,
        "insns/op": 8025.0,
        "ns/insn": 1534.0,
        "B/op": 41592583.0,
        "allocs/op": 73597.0
      },
      "samples": [
        {
          "ns/op": 12066950.0,
          "B/insn": 5183.0,
          "allocs/insn": 9.171,
          "insns/op": 8025.0,
          "ns/insn": 1504.0,
          "B/op": 41592603.0,
          "allocs/op": 73597.0
        },
        {
          "ns/op": 12306693.0,
          "B/insn": 5183.0,
          "allocs/insn": 9.171,
          "insns/op": 8025.0,
          "ns/insn": 1534.0,
          "B/op": 41592582.0,
          "allocs/op": 73597.0
        },
        {
          "ns/op": 12415473.0,
          "B/insn": 5183.0,
          "allocs/insn": 9.171,
          "insns/op": 8025.0,
          "ns/insn": 1547.0,
          "B/op": 41592584.0,
          "allocs/op": 73597.0
        },
        {
          "ns/op": 12338020.0,
          "B/insn": 5183.0,
          "allocs/insn": 9.171,
          "insns/op": 8025.0,
          "ns/insn": 1537.0,
          "B/op": 41592583.0,
          "allocs/op": 73597.0
        },
        {
          "ns/op": 12134573.0,
          "B/insn": 5183.0,
          "allocs/insn": 9.171,
          "insns/op": 8025.0,
          "ns/insn": 1512.0,
          "B/op": 41592583.0,
          "allocs/op": 73597.0
        }
      ]
    },
    "pressure": {
      "median": {
        "ns/op": 20714686.0,
        "B/insn": 4281.0,
        "allocs/insn": 8.524,
        "insns/op": 16001.0,
        "ns/insn": 1295.0,
        "B/op": 68494821.0,
        "allocs/op": 136400.0
      },
      "samples": [
        {
          "ns/op": 21439181.0,
          "B/insn": 4281.0,
          "allocs/insn": 8.524,
          "insns/op": 16001.0,
          "ns/insn": 1340.0,
          "B/op": 68494832.0,
          "allocs/op": 136400.0
        },
        {
          "ns/op": 20967788.0,
          "B/insn": 4281.0,
          "allocs/insn": 8.524,
          "insns/op": 16001.0,
          "ns/insn": 1310.0,
          "B/op": 68494820.0,
          "allocs/op": 136400.0
        },
        {
          "ns/op": 20355742.0,
          "B/insn": 4281.0,
          "allocs/insn": 8.524,
          "insns/op": 16001.0,
          "ns/insn": 1272.0,
          "B/op": 68494816.0,
          "allocs/op": 136400.0
        },
        {
          "ns/op": 20714686.0,
          "B/insn": 4281.0,
          "allocs/insn": 8.524,
          "insns/op": 16001.0,
          "ns/insn": 1295.0,
          "B/op": 68494821.0,
          "allocs/op": 136400.0
        },
        {
          "ns/op": 20686509.0,
          "B/insn": 4281.0,
          "allocs/insn": 8.524,
          "insns/op": 16001.0,
          "ns/insn": 1293.0,
          "B/op": 68494822.0,
          "allocs/op": 136400.0
        }
      ]
    },
    "fp": {
      "median": {
        "ns/op": 76226702.0,
        "B/insn": 7813.0,
        "allocs/insn": 65.99,
        "insns/op": 12025.0,
        "ns/insn": 6339.0,
        "B/op": 93948180.0,
        "allocs/op": 793515.0
      },
      "samples": [
        {
          "ns/op": 76226702.0,
          "B/insn": 7812.0,
          "allocs/insn": 65.99,
          "insns/op": 12025.0,
          "ns/insn": 6339.0,
          "B/op": 93938886.0,
          "allocs/op": 793514.0
        },
        {
          "ns/op": 76884298.0,
          "B/insn": 7813.0,
          "allocs/insn": 65.99,
          "insns/op": 12025.0,
          "ns/insn": 6394.0,
          "B/op": 93948180.0,
          "allocs/op": 793515.0
        },
        {
          "ns/op": 75543357.0,
          "B/insn": 7813.0,
          "allocs/insn": 65.99,
          "insns/op": 12025.0,
          "ns/insn": 6282.0,
          "B/op": 93948226.0,
          "allocs/op": 793515.0
        },
        {
          "ns/op": 74376047.0,
          "B/insn": 7813.0,
          "allocs/insn": 65.99,
          "insns/op": 12025.0,
          "ns/insn": 6185.0,
          "B/op": 93946320.0,
          "allocs/op": 793515.0
        },
        {
          "ns/op": 77408810.0,
          "B/insn": 7813.0,
          "allocs/insn": 65.99,
          "insns/op": 12025.0,
          "ns/insn": 6437.0,
          "B/op": 93948230.0,
          "allocs/op": 793515.0
        }
      ]
    },
    "loops": {
      "median": {
        "ns/op": 1981299055.0,
        "B/insn": 46475.0,
        "allocs/insn": 28.74,
        "insns/op": 12005.0,
        "ns/insn": 165039.0,
        "B/op": 557929400.0,
        "allocs/op": 345001.0
      },
      "samples": [
        {
          "ns/op": 1991741133.0,
          "B/insn": 46475.0,
          "allocs/insn": 28.74,
          "insns/op": 12005.0,
          "ns/insn": 165909.0,
          "B/op": 557929592.0,
          "allocs/op": 345005.0
        },
        {
          "ns/op": 1975348462.0,
          "B/insn": 46475.0,
          "allocs/insn": 28.74,
          "insns/op": 12005.0,
          "ns/insn": 164544.0,
          "B/op": 557929400.0,
          "allocs/op": 345001.0
        },
        {
          "ns/op": 1987404431.0,
          "B/insn": 46475.0,
          "allocs/insn": 28.74,
          "insns/op": 12005.0,
          "ns/insn": 165548.0,
          "B/op": 557929384.0,
          "allocs/op": 345000.0
        },
        {
          "ns/op": 1977398035.0,
          "B/insn": 46475.0,
          "allocs/insn": 28.74,
          "insns/op": 12005.0,
          "ns/insn": 164715.0,
          "B/op": 557929416.0,
          "allocs/op": 345001.0
        },
        {
          "ns/op": 1981299055.0,
          "B/insn": 46475.0,
          "allocs/insn": 28.74,
          "insns/op": 12005.0,
          "ns/insn": 165039.0,
          "B/op": 557929368.0,
          "allocs/op": 345000.0
        }
      ]
    },
    "calls": {
      "median": {
        "ns/op": 104611501.0,
        "B/insn": 9566.0,
        "allocs/insn": 116.4,
        "insns/op": 10004.0,
        "ns/insn": 10457.0,
        "B/op": 95703000.0,
        "allocs/op": 1164721.0
      },
      "samples": [
        {
          "ns/op": 105422039.0,
          "B/insn": 9566.0,
          "allocs/insn": 116.4,
          "insns/op": 10004.0,
          "ns/insn": 10538.0,
          "B/op": 95703000.0,
          "allocs/op": 1164721.0
        },
        {
          "ns/op": 104843570.0,
          "B/insn": 9566.0,
          "allocs/insn": 116.4,
          "insns/op": 10004.0,
          "ns/insn": 10480.0,
          "B/op": 95703010.0,
          "allocs/op": 1164721.0
        },
        {
          "ns/op": 101768885.0,
          "B/insn": 9566.0,
          "allocs/insn": 116.4,
          "insns/op": 10004.0,
          "ns/insn": 10173.0,
          "B/op": 95703005.0,
          "allocs/op": 1164721.0
        },
        {
          "ns/op": 104611501.0,
          "B/insn": 9566.0,
          "allocs/insn": 116.4,
          "insns/op": 10004.0,
          "ns/insn": 10457.0,
          "B/op": 95702938.0,
          "allocs/op": 1164720.0
        },
        {
          "ns/op": 103504086.0,
          "B/insn": 9566.0,
          "allocs/insn": 116.4,
          "insns/op": 10004.0,
          "ns/insn": 10346.0,
          "B/op": 95702944.0,
          "allocs/op": 1164720.0
        }
      ]
    },
    "vectors": {
      "median": {
        "ns/op": 57798474.0,
        "B/insn": 7660.0,
        "allocs/insn": 73.69,
        "insns/op": 9004.0,
        "ns/insn": 6419.0,
        "B/op": 68966684.0,
        "allocs/op": 663528.0
      },
      "samples": [
        {
          "ns/op": 57160017.0,
          "B/insn": 7660.0,
          "allocs/insn": 73.69,
          "insns/op": 9004.0,
          "ns/insn": 6348.0,
          "B/op": 68966676.0,
          "allocs/op": 663528.0
        },
        {
          "ns/op": 58254178.0,
          "B/insn": 7660.0,
          "allocs/insn": 73.69,
          "insns/op": 9004.0,
          "ns/insn": 6470.0,
          "B/op": 68966688.0,
          "allocs/op": 663529.0
        },
        {
          "ns/op": 57753879.0,
          "B/insn": 7660.0,
          "allocs/insn": 73.69,
          "insns/op": 9004.0,
          "ns/insn": 6414.0,
          "B/op": 68966668.0,
          "allocs/op": 663528.0
        },
        {
          "ns/op": 57798474.0,
          "B/insn": 7660.0,
          "allocs/insn": 73.69,
          "insns/op": 9004.0,
          "ns/insn": 6419.0,
          "B/op": 68966693.0,
          "allocs/op": 663529.0
        },
        {
          "ns/op": 58238991.0,
          "B/insn": 7660.0,
          "allocs/insn": 73.69,
          "insns/op": 9004.0,
          "ns/insn": 6468.0,
          "B/op": 68966684.0,
          "allocs/op": 663528.0
        }
      ]
    },
    "scopes": {
      "median": {
        "ns/op": 9263542665.0,
        "B/insn": 3559.0,
        "allocs/insn": 5.858,
        "insns/op": 8003.0,
        "ns/insn": 1157509.0,
        "B/op": 28484464.0,
        "allocs/op": 46878.0
      },
      "samples": [
        {
          "ns/op": 9225027796.0,
          "B/insn": 3559.0,
          "allocs/insn": 5.858,
          "insns/op": 8003.0,
          "ns/insn": 1152696.0,
          "B/op": 28484528.0,
          "allocs/op": 46879.0
        },
        {
          "ns/op": 9327543749.0,
          "B/insn": 3559.0,
          "allocs/insn": 5.858,
          "insns/op": 8003.0,
          "ns/insn": 1165506.0,
          "B/op": 28484464.0,
          "allocs/op": 46878.0
        },
        {
          "ns/op": 9266198175.0,
          "B/insn": 3559.0,
          "allocs/insn": 5.858,
          "insns/op": 8003.0,
          "ns/insn": 1157841.0,
          "B/op": 28484464.0,
          "allocs/op": 46878.0
        },
        {
          "ns/op": 9263542665.0,
          "B/insn": 3559.0,
          "allocs/insn": 5.858,
          "insns/op": 8003.0,
          "ns/insn": 1157509.0,
          "B/op": 28484480.0,
          "allocs/op": 46878.0
        },
        {
          "ns/op": 9263148721.0,
          "B/insn": 3559.0,
          "allocs/insn": 5.858,
          "insns/op": 8003.0,
          "ns/insn": 1157460.0,
          "B/op": 28484464.0,
          "allocs/op": 46878.0
        }
      ]
    },
    "sha256-scalar": {
      "median": {
        "ns/op": 191683190.0,
        "B/insn": 83587.0,
        "allocs/insn": 121.4,
        "insns/op": 3187.0,
        "ns/insn": 60145.0,
        "B/op": 266392808.0,
        "allocs/op": 387045.0
      },
      "samples": [
        {
          "ns/op": 194186599.0,
          "B/insn": 83587.0,
          "allocs/insn": 121.4,
          "insns/op": 3187.0,
          "ns/insn": 60931.0,
          "B/op": 266392832.0,
          "allocs/op": 387045.0
        },
        {
          "ns/op": 192169918.0,
          "B/insn": 83587.0,
          "allocs/insn": 121.4,
          "insns/op": 3187.0,
          "ns/insn": 60298.0,
          "B/op": 266392800.0,
          "allocs/op": 387045.0
        },
        {
          "ns/op": 190541292.0,
          "B/insn": 83587.0,
          "allocs/insn": 121.4,
          "insns/op": 3187.0,
          "ns/insn": 59787.0,
          "B/op": 266392792.0,
          "allocs/op": 387045.0
        },
        {
          "ns/op": 191683190.0,
          "B/insn": 83587.0,
          "allocs/insn": 121.4,
          "insns/op": 3187.0,
          "ns/insn": 60145.0,
          "B/op": 266392808.0,
          "allocs/op": 387045.0
        },
        {
          "ns/op": 189748252.0,
          "B/insn": 83587.0,
          "allocs/insn": 121.4,
          "insns/op": 3187.0,
          "ns/insn": 59538.0,
          "B/op": 266392808.0,
          "allocs/op": 387045.0
        }
      ]
    },
    "sha256-simd": {
      "median": {
        "ns/op": 15534973.0,
        "B/insn": 6645.0,
        "allocs/insn": 54.38,
        "insns/op": 3187.0,
        "ns/insn": 4874.0,
        "B/op": 21178774.0,
        "allocs/op": 173301.0
      },
      "samples": [
        {
          "ns/op": 15726377.0,
          "B/insn": 6645.0,
          "allocs/insn": 54.38,
          "insns/op": 3187.0,
          "ns/insn": 4935.0,
          "B/op": 21178765.0,
          "allocs/op": 173301.0
        },
        {
          "ns/op": 15530459.0,
          "B/insn": 6645.0,
          "allocs/insn": 54.38,
          "insns/op": 3187.0,
          "ns/insn": 4873.0,
          "B/op": 21178756.0,
          "allocs/op": 173301.0
        },
        {
          "ns/op": 15534973.0,
          "B/insn": 6645.0,
          "allocs/insn": 54.38,
          "insns/op": 3187.0,
          "ns/insn": 4874.0,
          "B/op": 21178774.0,
          "allocs/op": 173301.0
        },
        {
          "ns/op": 15076069.0,
          "B/insn": 6645.0,
          "allocs/insn": 54.38,
          "insns/op": 3187.0,
          "ns/insn": 4730.0,
          "B/op": 21178790.0,
          "allocs/op": 173301.0
        },
        {
          "ns/op": 15613059.0,
          "B/insn": 6645.0,
          "allocs/insn": 54.38,
          "insns/op": 3187.0,
          "ns/insn": 4899.0,
          "B/op": 21178796.0,
          "allocs/op": 173301.0
        }
      ]
    },
    "tiny": {
      "median": {
        "ns/op": 8504.0,
        "B/insn": 4400.0,
        "allocs/insn": 56.33,
        "insns/op": 3.0,
        "ns/insn": 2835.0,
        "B/op": 13200.0,
        "allocs/op": 169.0
      },
      "samples": [
        {
          "ns/op": 8706.0,
          "B/insn": 4400.0,
          "allocs/insn": 56.33,
          "insns/op": 3.0,
          "ns/insn": 2902.0,
          "B/op": 13200.0,
          "allocs/op": 169.0
        },
        {
          "ns/op": 8533.0,
          "B/insn": 4400.0,
          "allocs/insn": 56.33,
          "insns/op": 3.0,
          "ns/insn": 2844.0,
          "B/op": 13200.0,
          "allocs/op": 169.0
        },
        {
          "ns/op": 8474.0,
          "B/insn": 4400.0,
          "allocs/insn": 56.33,
          "insns/op": 3.0,
          "ns/insn": 2825.0,
          "B/op": 13200.0,
          "allocs/op": 169.0
        },
        {
          "ns/op": 8504.0,
          "B/insn": 4400.0,
          "allocs/insn": 56.33,
          "insns/op": 3.0,
          "ns/insn": 2835.0,
          "B/op": 13200.0,
          "allocs/op": 169.0
        },
        {
          "ns/op": 8488.0,
          "B/insn": 4400.0,
          "allocs/insn": 56.33,
          "insns/op": 3.0,
          "ns/insn": 2829.0,
          "B/op": 13200.0,
          "allocs/op": 169.0
        }
      ],
      "baseline_stage": "post round 6, before allocation reductions"
    },
    "small": {
      "median": {
        "ns/op": 62990.0,
        "B/insn": 3819.0,
        "allocs/insn": 14.05,
        "insns/op": 44.0,
        "ns/insn": 1432.0,
        "B/op": 168056.0,
        "allocs/op": 618.0
      },
      "samples": [
        {
          "ns/op": 62990.0,
          "B/insn": 3819.0,
          "allocs/insn": 14.05,
          "insns/op": 44.0,
          "ns/insn": 1432.0,
          "B/op": 168056.0,
          "allocs/op": 618.0
        },
        {
          "ns/op": 62650.0,
          "B/insn": 3819.0,
          "allocs/insn": 14.05,
          "insns/op": 44.0,
          "ns/insn": 1424.0,
          "B/op": 168056.0,
          "allocs/op": 618.0
        },
        {
          "ns/op": 62559.0,
          "B/insn": 3819.0,
          "allocs/insn": 14.05,
          "insns/op": 44.0,
          "ns/insn": 1422.0,
          "B/op": 168056.0,
          "allocs/op": 618.0
        },
        {
          "ns/op": 64180.0,
          "B/insn": 3819.0,
          "allocs/insn": 14.05,
          "insns/op": 44.0,
          "ns/insn": 1459.0,
          "B/op": 168056.0,
          "allocs/op": 618.0
        },
        {
          "ns/op": 70274.0,
          "B/insn": 3819.0,
          "allocs/insn": 14.05,
          "insns/op": 44.0,
          "ns/insn": 1597.0,
          "B/op": 168056.0,
          "allocs/op": 618.0
        }
      ],
      "baseline_stage": "post round 6, before allocation reductions"
    }
  }
}
```

</details>


## Register views and overlays (plan)

Implemented 2026-11-07 from the user-approved plan. Each target has an
unexported operand-field enum and a static table that associates a field
and number (and width on arm64) with validity, storage identity and spelling.
The table is shared by validation and listing paths; the text assemblers
retain their existing byte validation. No exported identifier or signature
was added or changed. Correctness, allocation and timing acceptance is
complete; longer balanced rechecks resolve the short-run timing outliers.

### Storage, views and overlays

A storage identity is a (file, index) pair; x86 high-byte entries also carry
a bit offset. A view describes the part of storage an operand addresses.
Aliased register files have distinct views of the same storage:

- arm64 S/D/Q views address the low part of V n; W/X views share GP storage.
- POWER FPR n aliases VSR n, while VR n aliases VSR n+32.
- LoongArch f n is the low part of vr n and xr n.
- x86 byte/word/dword/qword views address parts of one GP register; scalar
  and vector XMM uses share storage.

Overlaid registers change meaning with an operand field or prefix. arm64
31 is SP/WSP in stack-pointer fields and XZR/WZR in zero/discard fields.
POWER r0 in an RA-zero field reads literal zero. x86 byte codes 4-7 select
AH/CH/DH/BH without REX and SPL/BPL/SIL/DIL with REX. RISC-V x0 and
LoongArch r0 have a fixed zero meaning and are not overlays.

### Target integration

1. arm64 uses `xn`, `xnOrSP`, `xnOrZR`, `sd` and `vq`, with width selecting
   W/X, S/D or V/Q spellings. Every variable-register listing site uses a
   view lookup. Memory bases, immediate arithmetic and comparisons select
   SP fields; shifted-register arithmetic, data operands and discard
   destinations select ZR fields. FCMP's A=31 discard remains a comparison
   without a result instruction. Strict GP fields reject 31 with an
   `overlaid register` error naming `xn`.
2. POWER validates requested machine operands before expansion. Memory
   bases, `isel` sources, shift counts passing through `isel`, slot-address
   destinations and jump-table operands cannot silently read r0 as zero.
   Expansion's intentional literal-zero operands remain valid: `li`/`lis`,
   a zero addend of indexed addressing and division's zero selection need
   those concrete ISA forms. Flag-preserving arithmetic with an r0 input
   still selects `addic`, whose source reads register storage. FPR/VSR/VR
   listing names come from their distinct storage views.
3. amd64 uses `gp8rex` for requested low-byte operands, forcing REX for
   either ModRM field when necessary. i386's `gp8` validation replaces the
   Store8 and preserved-MOVZX hand checks; codes 4-7 report an overlaid
   register error. Its reserved `x87st` view validates an index against a
   supplied stack depth; OpX87Result uses ST(0) at depth one. There is no
   new MMX or x87 allocator class.
4. LoongArch f/vr/xr and RISC-V x/f listing sites use their tables. Policy
   names continue to identify canonical storage. The one approved policy
   name change is arm64 RegisterName(31) = "SP/XZR"; number 31 is never a
   register-set member.

### Sizing and validation

Spellings are constant text with static offset/length spans. The view tables
are pointer-free, avoiding initialization allocations and additional GC roots;
query paths use array lookups. ARM shift/count plans and lane permutations,
and amd64 compare/conversion/reversal plans,
separate word/byte emission from guarded text formatting. This also prevents
string-to-interface boxing from adding allocations to size queries. ARM and
i386 FP transfer closures call text-only helpers to keep view lookups from
disabling byte-path inlining. Like amd64, i386 caches small spelling
projections from its table so legacy GP-name helpers retain their inlining
budget. LoongArch also retains listing operands during byte emission: compact numeric view
references preserve the original allocation counts. Its existing
plannedText.String resolves names into a temporary argument array when a
listing is requested. Keeping those expressions small preserves Go's
inlining and avoids indirectly boxing opcode names in the byte path.

The documented-form overlay matrix mutates every register field, including
unused fields. An independent ARM ISA decoder checks SP/WSP fields against
encoded words; an x86 decoder checks both byte ModRM fields with REX.
Per-target tests verify alias storage and the i386 x87 depth boundary.
Documented-form allocation comparisons and compiler byte/listing/report
differentials use an immutable snapshot taken before this implementation.
See the 2026-11-07 register-view implementation entry in JOURNAL.md for the
completed gates and measurements.

### Approval

The user approved this plan and its behavior changes on 2026-11-07:
arm64 Policy.RegisterName(31) returns "SP/XZR" (chosen over "", "?" and
"X31"), arm64 listings name register 31 by its field, and POWER rejects
requested r0 storage in RA-zero fields. Per-site spelling and ad hoc overlay
checks were replaced with the private tables; no shared exported helper or
new register class was introduced.

## Document provenance

| Former document | Consolidated location |
|-----------------|-----------------------|
| docs/fp-performance.md | [Floating-point lowering](#floating-point-lowering), historical stage tables and target records |
| docs/scoped-variable-codegen.md | [Scopes and variable homes](#scopes-and-variable-homes), fuzz/scaling guidance and historical tables |
| docs/dual-tier-design.md implementation proposal | [Compilation tiers](#compilation-tiers); the public file now describes current usage |
| docs/virtual-register-design.md allocation policies and target flag/loop details | [Scopes and variable homes](#scopes-and-variable-homes) and [layout/effects](#layout-effects-and-execution); public value/lifetime/call contracts remain |
| docs/backend-parity.md instruction evidence, acceptance and review history | [Backend parity validation](#backend-parity-validation) and historical tables |
| docs/simd-design.md allocation internals, proposed APIs, phased roadmap and acceptance/test history | [SIMD lowering](#simd-lowering), roadmap contracts, verification and historical tables; implemented consumer semantics/examples remain public |
| docs/{amd64,arm64,riscv64,386,ppc,loong64}-completion.json | [Target validation records](#target-validation-records), with full historical fields |
| docs/perf-baseline.json | [Compile-time baseline](#compile-time-baseline), with all samples |

Read [LTM/INDEX.md](LTM/INDEX.md) for broader implementation investigations and later compile-cost measurements. Architectural follow-ups belong to TODO.md; append new findings to JOURNAL.md and refine this guide when mechanisms change.


## Measured fragment reuse (2026-11-06)

The user-approved machine.Stream.AppendMeasured method accepts a known encoded
size and conservative Sign/Zero/Carry/Other mask. It skips target callbacks and
invalidates modified facts without creating cross-fragment value provenance.
Direct control lowering reuses fragment measurements only when multiple
fragments justify the metadata copy; single-fragment programs and the stopped
Online path keep ordinary append. Hardening and rewritten instruction forms
fall back; POWER auxiliary CR writers now use FlagOther in the measured mask.
A borrowed source Stream is consumed before rewind and never reaches a finished Unit.

Measurements use a one-word scratch arena with full history, poison, decay
and total-budget accounting. Packed/located instruction sizes are unchanged.
Branch compaction follows linear paths directly and queues alternatives.
See [the completion report](JOURNAL.md#measured-fragment-append-and-branch-traversal-2026-11-06) for the
six-target timings, held-result controls and 62,208-outcome equivalence gate.


## arm64 LSE profiles and liveness (2026-11-06)

The approved ByteAssembler.WithCPU, TextAssembler.WithCPU and
PhysicalSizeWithCPU APIs select the existing LSE forms from ResolvedCPU.
Both tiers bind one profile to sizing and emission; baseline reusable encoders
and their sizer are rebound on each lease. Optimized emitters use fixed LSE
size callbacks for ordinary stack/home counts. Their private facts account for
preserved NZCV and selected atomics retain earlier arithmetic provenance.
Public baseline flag queries remain conservative for LSE.

A conservative CAS invalidation mask is not a guaranteed kill under LSE.
ElideDeadFlags and FuseZeroLoops use measured CAS size to distinguish the
24-byte exclusive sequence from the 8-byte flag-preserving LSE sequence.
Their new unit/native regressions fail before the guards; applying each old
pass independently produces the wrong native result. Correct sizing must
match the selected profile. See [the report](JOURNAL.md#arm64-lse-cpu-profiles-and-flag-liveness-2026-11-06) for
native execution, Go-version/poison checks, frozen baseline identity and the
small compile-cost tradeoff. No instruction fields were repurposed for CPU
metadata, and no validation was removed.


## POWER10 byte reversal (2026-11-06)

The approved ppc64 Brd/Brw/Brh concrete opcodes occupy values 127/128/129.
Emitter.reverseBytes selects them only at POWER10; raw encoders accept them
without CPU gating, as with existing POWER9 instructions. Portable 16/32-bit
operations require a non-record Rldicl after Brh/Brw because those instructions
reverse every lane rather than zeroing the upper lanes. The 64-bit operation
shrinks from nine instructions to one and writes only its result register.
Both tiers already bind the CPU level to sizing and expansion emitters;
CPU-specific FORMS rows and native QEMU tests verify both tiers and stack
practices. All 62,208 baseline-profile outcomes remain unchanged. See
[the completion report](JOURNAL.md#power10-byte-reversal-completion-2026-11-06).


## Optional IR passes

`opt` is a caller-selected IR-to-IR layer above compilation. `opt.Pipeline` seals mutable input clones, reuses sealed inputs, and seals a detached clone of each changed pass output before the next pass. Nil output means unchanged and preserves the sealed input pointer. Indexed, typed error wrappers preserve validation errors. Pass outputs and per-call scratch remain independent of sealed inputs and returned results. Concurrent pipelines require concurrent-safe passes.

The shared-predicate planner moved from both compiler tiers to `opt.SharedPredicates` on 2026-11-07. Iterative reduced ordered decision construction keeps first-appearance leaf order, unique nodes and memoized apply. Work is bounded per predicate by `StepsPerNode` (default 4) times expanded nodes, with no fixed ceiling; exhaustion leaves the branch unchanged. Only sharing that reduces reachable comparisons is rewritten. Constants become jumps with the selected arguments. The root decision stays in its segment; later decisions become empty segments in `Analysis.ScopeAt(original.End)`, with comparison operands listed in `Values` and carried by dominance. Original edge arguments occur only on terminal edges. Anchors survive, but moving a comparison to another block may lose flag reuse or add transfers.

Compiler targets and `compile.Func` do not select these passes, and `compile` cannot import `opt` (the instrumentation layering test checks this). A `compile.Func.Passes` field was rejected because it would make the compiler depend on a higher layer. Tuning the old compiler's cap would keep rewriting policy inside compilation; deleting the planner would discard a useful explicit optimization. All compiler planner scratch, retention accounting and decay hooks were removed rather than kept as dormant compatibility code.

Constant folding can remove a parameterized block's only predecessor, which IR validation rejects even when that block is unreachable. The pass retains the discarded argument edge in an unreachable jump-only block after the folded jump, in the same end scope. This preserves arbitrary vector/mask parameter declarations and instruction IDs without IR-wide renumbering or scope repairs. A parameterized critical-edge regression exposed this; Builder DAG fuzzing alone did not, because ordinary Builder labels take no parameters. Negative work allowances return unchanged before multiplication; positive work multiplication saturates instead of overflowing.


## Native widths (2026-12-08, stages S1-S2; in-engine resolution and S3 2026-12-09)

The IR has a width-neutral native scalar (`ir.NativeWidth`, `abi.NativeWidth` = 255, `ir.Native()`), so one program built on any host lowers for any target ([docs/ir.md §3.1](../../docs/ir.md#31-native-values); the approved design is `.agents-workspace/tmp/nw-20261208/proposal.md`). Stages S1 and S2 add the marker, its validation and its resolution; the Builders still emit fixed widths until S3.

**Marker.** 255 rather than a new `Kind`: native values flow through all scalar machinery, the existing `> 64` checks fail closed, `integerMask(255)` is all ones, `validScalarBits(255)` is false in the Builders, and `ValueType.Bits()` returns 0 for it. `Bits == 0` keeps meaning 64 (or no width). Arithmetic on the marker (`NativeWidth/8`) is the remaining hazard; `ProgramBuilder.Var` had one (`t.Bits()/part.Bits()`), fixed.

**Validation (`ir/native.go`, `ir/program.go`).** `nativeOperations` lists the opcodes whose `Bits` may be native; `addressWidth` (native, 32, 64) replaces the 32-or-64 checks of addresses, `OpStackAddress`, frame values, checkpoints, tail-call targets and `WordPointer` words; `integerScalar` (at most 64 bits, or native) replaces the "at most 64 bits" checks of results, switch selectors, predicate operands, tail-call arguments and shift counts. Equality checks give "native only with native" for free. A native immediate shift count is below 32; a result word is native in every return or none (also when `Signature.Results` is derived). The stream checker (`compile/stream_check.go`) mirrors each rule (`checkNative`, `checkAddressWidth`, `checkIntegerScalar`, `returnNative`). Validation's walk records whether any instruction has `Bits == NativeWidth`, which every other native position implies (a native word, Var, label parameter or `SignExtend` from `NativeWidth` needs a native value), so `Resolve` of a fixed program is one test.

**Resolution by copy.** `SealedProgram.Resolve(bits)` clones the source, rewrites `Bits`, `Native()` types (to `Scalar(bits)`, as a fixed producer writes them, not to a zero `Type`), Vars, label `ParamBits`/`ParamTypes`, entry/call/`Effect` signature words, `SignExtend` from `NativeWidth` (Imm 32 on 386, `CastUnsigned` elsewhere) and, at 32 bits, constants and predicate immediates of native operands (zero or sign extension of the low 32 bits, else a `ValidationError`). The copy gets fresh facts over the source's scope regions and is not validated again; the checker build (`nyanjit_alloc_check`) validates it and scans it for a remaining native width (`compile/native.go`, `checkResolved`). Two cached slots per sealed program (`sync.Once`) keep repeated lowerings to one copy; they live as long as the sealed program.

**Where compile resolved in stages 1-2 (superseded by in-engine resolution below).** `Lower` sealed a raw input once and resolved before tier dispatch, so the engine, the SSA pipeline, `engineOnlyInput`, `programInputCheckpoints` and `bindSymbols` see fixed widths (bound values of native symbol constants are checked against 32 bits first, since binding masks at the resolved width). A Stream resolves per segment for its engine only (`segmentResolver`): segments without native values pass through untouched; from the first native segment on it tracks native value IDs so later predicates' immediates resolve. The checker and the TierOptimized recording read the source segments; for a resolved segment the checker takes its own value types (`own`, as for scalarized vectors) and checks the whole segment before the engine records it. `Unit.RegisterScopes` resolves the recording it keeps. The Emitter keeps each appended fragment's sealed program and resolves it in `emitterOptions` for the target it emits for. `irinterp.Options.PointerBits` resolves before interpreting; at a width other than the host's it refuses memory, stack areas, atomics and pointer stores, and compares branch operands of at most 32 bits at 32 bits, as 386 does.

**In-engine resolution (2026-12-09, replaces the copy for the engine).** The copy failed decision 8's 1% gate for native programs (Seal+Lower +16% collatz to +49% chain100: allocating and write-barrier-copying 152-byte instructions with pointers), and stage 2's Stream detection cost programs without native values about 1%. The baseline engine now reads native widths itself (`compile/native.go`); `Lower` no longer resolves before tier dispatch.
- *Read sites.* The engine reads the source only while decoding, and everything after it (allocation, lowering, reports, frame values, stack addresses, atomics, call results, the Go-target proof, pointer words) reads its records or its own copies of signatures. So five places resolve: `instruction` (`Bits`: the existing "not 8, 16, 32 or 64" branch, which fixed-width programs never enter, takes `ptrBits` and marks the record native; a native constant on 386 is checked there and truncated in the `OpConst` case; `OpSignExtend` from `NativeWidth` becomes `Imm` 32 or a `CastUnsigned` record), `variable` (a native Var), `segment` (the entry Signature clone), the call case (the `multiCalls` and `effects` clones it already made) and `predicateNode` (on 386, the immediate of a comparison whose operand record is native, zero- or sign-extended by condition). `stack.address` and `frameValue` read the record's width instead of `instructionBits(*ins)`. `checkPointerWidths` accepts a native `WordPointer` (only the engine sees one). `engineOnlyProgram` reads native as 32 bits (it runs before tier dispatch, on 386 only). With `Func.Constants`, `bindSymbols` checks a bound native constant against 32 bits (it no longer masks after resolution) and the engine checks a Stream's bindings.
- *Native records.* A native record keeps the pointer width in `bits` and `laneNative` (255) in `lane`, which scalar records do not otherwise use (vector records' lanes are 8 to 64 bits). Readers: 386 predicate immediates and the Stream checker (`val` and `own` report `NativeWidth` for a native record, so it keeps "native only with native" while reading the engine's records; its plain-arithmetic fast path now accepts native widths too, which the first version routed through `scalar`, +8% on checked chain100). A first version kept a `[]bool` grown per record: its slice-header writes (write barriers) cost native chain1000 +10%; a capacity-long array then left about 1% on checked Streams, which the lane removes.
- *What still copies.* `lowerSSA` resolves (`resolveInput`) at its top: every SSA pass reads widths. It is reached at `TierOptimized` by programs with vector operations (not on ppc64le with VSX) and by scalar operations the engine lacks (`OpMin*`/`OpMax*`, `OpFMin`/`OpFMax`): 1,117-1,137 of about 2,930 irconform cases and 3 of 18 workloads on five targets (all but 20 of them vector cases), 140 cases on ppc64le; none of the jitbench kernels. The baseline tier's whole-program vector paths, which also take the scalar `OpMin*`/`OpMax*`/`OpFMin`/`OpFMax` (batch A, expanded by the legalizer), resolve before the legalizer (`resolvedSource`), and a Stream's scalarizer takes resolved segments (`scalarSource`, `segmentResolver`, seeded with the engine's native records): the vector legalizer reads widths (address casts, 386 splits) and is shared with the SSA pipeline. `Unit.RegisterScopes` and Emitter fragments keep their copies (no downstream Emitter user).
- *ir.* `SealedProgram` allocates its Resolve cache on the first `Resolve` (`atomic.Pointer`), not at Seal: a native Seal no longer pays for a cache that compile does not use.
- *Checks.* `Lower` checks `HostPointerBits` first (`checkHostPointerBits`, Resolve's error). The checker build audits the engine (`checkBaselineResolved`: no record, Var, entry, call Signature or effect keeps `NativeWidth`) and still validates every resolved copy (`checkResolved`). At `TierBaseline` the engine reports the first native error in record order, which can differ from Resolve's order (all constants, then predicates) for a program with several; `TierOptimized` reports the SSA pipeline's, which is Resolve's.

**Host-tied programs.** `Program.HostPointerBits` (0, 32 or 64) is checked by `Resolve`, so `Lower`, the Emitter and the interpreter reject another width. Segments do not carry it, so a Stream cannot; nothing sets it until S3 (Data views, StackData, Cells), and the rule "required when `ParameterTypes` has an entry" waits for S3 with it, since today's Data-view programs would fail validation.
**Stage S3: the Builders emit native (2026-12-09).** `builder.NativeBits` is deleted; `ConstNative` takes `uint64`. Producers of native values: `ParamNative`/`ConstNative`/`CastNative` (shorthands for `ParamBits`/`ConstBits`/`CastUnsigned` with `ir.NativeWidth`, which those and `ParamWord`, `AtomicLoad`, `LiteralBits` and `SignExtend` accept), `Symbol` (an `OpConst` of `Bits` `NativeWidth`, no longer 0), `ReturnAddress`, `FrameAddress`, `OpStackAddress` of StackData, `Checkpoint`'s result, and every Data-view address, slice length and `int`/`uint`/`uintptr` field (loaded at the host width and cast with `CastNative`; a store casts back). The builder package's checks use three helpers (`builder/builder.go`): `integerBits` (8 to 64 bits or native: arithmetic fast paths, call arguments, switch selectors, returns, atomic operands), `addressBits` (native, 64 or 32 bits, the IR's own rule: every address operand; `normalizeAddress` casts a 32-bit `LoadBits`/`StoreBits` address to native, as it cast it to 64 bits before), and native-or-64-bit call and tail-call targets. Checkpoint operands must be native. A native immediate shift is refused at 32 or more (the IR's rule; the count cannot be reduced modulo an unknown width), and `Overflow` of a native product computes the sign as `0 - (p < 0)`. The inline math functions keep a 64-bit `OpConst` for the 4/pi table symbol (its indexing is 64-bit arithmetic, as before on every target). `Data.Index` compares at 64 bits for a 64-bit index (a 32-bit target must not truncate it) and at native width otherwise; on 64-bit targets the resolved sequence is the old one.

*Host-tied programs.* The Builders set `HostPointerBits` to `strconv.IntSize` for a Data view, StackData or a cell; `ir` validation requires it when `ParameterTypes` has an entry; `compile.Stream`'s TierOptimized recording sets it for typed parameters (segments do not carry it). `checkPointerWidths` lost its `ParameterTypes` exception: Data views produce native `WordPointer` words, and their host binding is `HostPointerBits` (a Data-view program built on a 64-bit host is `ErrInvalidFunction` for 386 instead of lowering its pointers as 64-bit integer words). For Streams the user chose (2026-12-08) a Builder-side check over a new `ir.Segment` field: `nyanjit.NewBuilderFor` records the target's pointer width and refuses `ValueParam`, `PointerParam`, `SliceParam`, `StackData`, `ValueCell` and `SliceCell` with `compile.ErrInvalidFunction` when it differs from the process's. A `builder.NewSegmentBuilder` feeding a Stream directly has no such check.

*execution.* `WordsOf` and `SignatureOf` give `NativeWidth` for `int`, `uint`, `uintptr` and pointer-shaped words; `NewCode` and `NewTemplate` read native words in `CodeOptions.Signature` as the host's pointer width (`hostSignature`), and the Go function type check compares words after that normalization.

*Byte identity.* On the 64-bit targets a Builder program now differs from its old form only in native widths, which resolve to what the old producers wrote, so listings are unchanged; on 386, programs built on a 64-bit host now lower at 32 bits (general registers instead of XMM pairs, no MOVD per address), and host-tied ones are refused.

**Two fixes found by the design.** Checkpoint operands had no target width check although ir/checkpoint.go said lowering checks it: the engine now returns `ErrBackendLimit` for `OpCheckpoint`, `OpCheckpointStart` and `TermResume` operands whose width is not the target's pointer width, as for frame values. Before, a 64-bit record on 386 was lowered by its low word. The CallGo target proof (`compile/go_targets.go`) compared a cast's width with `strconv.IntSize`, the host's; it now takes the target's pointer width, so a 64-bit host accepts a 386 function's 32-bit cast target and a 386 host refuses a truncating cast for a 64-bit target. Host-built checkpoint tests (`checkpoint_internal_test.go`) cannot build 386 checkpoints on a 64-bit host until the Builder emits native widths (S3).

**Stage S4: 386 code from programs built on 64-bit hosts (2026-12-10).** No API change.
- *Signed comparisons (`builder/predicate.go`).* `Compare` and `CompareImmediate` extend an 8-, 16- or 32-bit operand of a signed condition to a native result (`signExtendNative`: `OpSignExtend`, `Bits` `NativeWidth`, `Imm` the operand's width) instead of to 64 bits. A native value fills its register on every target, so the predicate holds as at the operand's width (docs/ir.md §5.3); on the 64-bit targets the record is the old 64-bit extension, so their code is unchanged, and on 386 a 32-bit operand is one register (the extension `Imm` 32 of a 32-bit value is an identity, below) where it was a pair compared with `SBB`, and an 8- or 16-bit one a 32-bit extension.
- *Identity casts (engine: `identityCast`/`alias`, `compile/baseline_engine.go`; SSA: `compile/identity_casts.go`).* An `OpCastUnsigned` whose operand has its width, or an `OpSignExtend` from at least its width of such a value, gives the operand's register image. Native resolution makes them common (`CastUnsigned(native, 64)`, the only way to widen a native value, on a 64-bit target; `CastUnsigned(x32, native)` and the comparison extension on 386), and the engine lowered each as a register copy, which survives whenever both values stay live (a store of the value to its own address, a later block, a Var, a call argument). The engine marks such a cast record (`x == castIdentity`, a field casts do not use) and records every later reader of it reading the operand: instruction operands, call and checkpoint arguments, terminator values (edge arguments, results, switch selectors, resume operands), predicate values and anchors, scope exports, and Var initial values (in `analyzeUses`, since a Var is declared before the records of its segment). The gate `e.aliases` keeps programs without one off the per-operand path. The cast dies unread. A cast of a constant stays (it keeps the register the cast gives it, as `castWidens` already assumed), and so do vector records. The SSA pipeline gets the same from `forwardIdentityCasts` on the resolved program in `lowerSSA`: a clone with every reader remapped (instruction inputs, Var initials, scope exports, step arguments, values, results including a branch step's `Result`, which selection schedules, and predicate nodes), the cast itself turned into a dead `CastUnsigned`, sealed again; a program that then fails validation (a scope that hides the operand but exports the cast) keeps its casts. All identity casts are forwarded, fixed-width ones too, so a native program still lowers byte for byte as its resolution (`TestNativeLowersAsFixed`) and as its twin built with 64-bit values (`TestNativeIdentityCasts`: eight reader shapes, five targets, both tiers, the SSA pipeline, hardened, bound). A first version forwarded only casts with a native side: fixed-width programs kept their copies, but a native program then lowered differently from its resolution.
- *386 branch operands (`narrowScratch`, `compile/baseline_lower.go`).* `branchCompare` loads a spilled predicate operand into the transit or cycle scratch, XMM0 and XMM1 on 386, and the comparison then moved it to EAX or ECX with `MOVD`: a 32-bit value (a checkpoint result, any spilled native or 32-bit value) cost an 8-byte `MOVSD` reload and a `MOVD`. A value of at most 32 bits now loads straight into the general register the comparison reads (`baselineModel.transitGP`/`cycleGP`, EAX and ECX), and so does an immediate beyond the compare's encoding (a constant reaches an XMM register through EAX, which then holds the operand: the first version miscompiled every such comparison of a spilled 32-bit operand on 386; only execution under QEMU caught it, and `TestNative386Compares` now checks the listing on any host).
- *Callee-saved pushes on 386 (left, needs a decision).* `ByteAssembler.FrameEnterArea` pushes EBX, ESI, EDI and EBP whenever a platform-stack frame exists, and the engine allocates general values only to those four (EAX, ECX and EDX are every expansion's scratch, `i386Temps`), so a function that keeps a 32-bit value in a register needs the frame and saves all four. Before S3, a program built on a 64-bit host kept its values in XMM pairs and often needed no frame; the same program written with 32-bit widths always had this cost. Saving only the registers used needs a frame entry with a register set (an exported identifier in `backend/target/i386`, FORMS rows, and the frame's consumers: frame tables, frame values, checkpoints, Go-managed frames, async-safe ranges).
- *Cross-build tests.* `compile/scenariofuzz` and `compile/varfuzz` have `TestCrossBuild`: a 64-bit host builds the package's tests for `GOARCH=386` and runs `TestCrossBuild` in the child (natively on amd64, under `qemu-i386` elsewhere, with `QEMU_LD_PREFIX` naming a 386 sysroot, since the test binary links libdl), which writes a digest of the irconform corpus and scenario programs (scenariofuzz) or the Var sweep's leaf programs (varfuzz): one hash of each program's JSON and, for a quarter of them, of its symbolic listing on six targets at both tiers. The parent compares it with its own. Programs that depend on their host by design are left out by content: `HostPointerBits` set, `OpSyscall` (system call numbers) or `OpCallGo` (a compiled-in Go function address); the Var sweep's programs with calls bind host addresses too, and hardened rows (host-seeded keys) are not listed. The test skips without a Go toolchain, a way to run the child or the 386 loader, under `-short`, on 32-bit hosts and with the tags that change generated code (`nyanjit_go_write_barrier`, `nyanjit_no_split_prologue`, `nyanjit_no_goregister`, and `nyanjit_alloc_check`, whose baseline vector code differs; the child is built without tags). About 30 seconds on the arm64 host.
- *Measurements.* Listings of the s3 differential (41,334 rows per target, both modes), attributed by switching each item off: amd64, arm64, riscv64, loong64 and ppc64le change only by identity casts (1,300 to 1,413 rows each, plus 36 to 48 rows whose listing is the same and whose report lists fewer clobbers): mostly fewer moves (moves -1,452 to -3,561 per target, instructions -0.0% to -0.7% over the changed rows), but 250 to 435 rows per target grow by 1 to 6 instructions, all in scenario programs (shapes 18 and 19, call arguments and two-word returns), where the source value now stays live where the copy did; these equal what the same program built with 64-bit values gives. 386: 7,599 rows change, none grows except 66 identity-cast rows (+2 SSE moves) and, through the SSA pipeline, 2 comparison rows (+1 move, two workspace stores fewer); comparisons 1,668 rows (every `ADC`/`SBB` pair of those rows gone, instructions -25% over them), the branch reload 3,782 (43,646 fewer `MOVSD` reloads). No row changes between compiling and failing. jitbench kernels lower byte for byte as before on six targets (their compares are 64-bit), so run times cannot change; compile time on core 5 (alternating, medians; the host was heavily loaded by other projects): 3x7 within -2.8%..+2.1% except optimized chain100 +5.0% and unbound loop, pressure and fp +4.3%, +7.4%, +2.5%, which 8x7 reruns put at +1.1%, +0.9%, +0.8% and +1.9% (unbound chain1000 +2.2%; a third run gave chain1000 -1.6% and fp -1.2%, so these are the load's noise); instructions per compile within -3.0%..+1.3% over two runs, all but baseline tiny (+1.1%, +1.3%) and optimized tiny (-1.4%, -3.0%) within 1%.

## Async-safe scopes (2026-12-09, stages S1-S2; 2026-12-10, S3a-S3b)

A `ContextGoManaged` function is registered with every PC unsafe for asynchronous preemption (`FuncFlagAsm`, `PCDATA_UnsafePoint` -2) unless its program marks scopes async-safe (`ir.ScopeExit.AsyncSafe`, `builder.Enter(builder.AsyncSafe)`). The approved design is `.agents-workspace/tmp/async-20261209/proposal.md` (runtime audit in its section 1); stage S1 covers the baseline engine on all six targets, stage S2 the SSA pipeline. S3a (ppc64le vectors and CTR loops, proposal `.agents-workspace/tmp/ppcv-20261209/proposal.md`) lands with S3b (the drift test and the QEMU procedure); S3 (a report bit for marks left unsafe) remains.

**Runtime contract (Go 1.27.4 and 1.26.11, audited; the same in both but for 1.27's xRegScan and loong64 FCSR0 save).** `doSigPreempt` injects `asyncPreempt` at a PC when `isAsyncSafePoint` holds: the PC's `PCDATA_UnsafePoint` is not -2, the function has locals pointer maps and no `FuncFlagAsm`, its name is not `runtime.`/`internal/runtime/`/`reflect.`, and the goroutine has `asyncPreemptStack` bytes of stack. At such a stop the runtime never moves or shrinks the stack (`isShrinkStackSafe` refuses `asyncSafePoint`), scans the interrupted frame and `asyncPreempt`'s saved registers conservatively (and on 1.27 the saved vector state), and unwinds through the injected call by the pcsp table: on LR targets the return address is the saved LR when the SP delta is 0, else `*SP`. `pushCall` stores below the interrupted SP (amd64/386/riscv64/loong64 one word, arm64 SP-16 and SP-24, ppc64le 32 bytes), so nothing may be live below SP. `asyncPreempt` restores every register except: arm64 R27 and riscv64 X31, loong64 R30 and ppc64le CTR (each returns through it), ppc64le R0 (which its Go code assumes zero), VSX registers beyond the 64-bit FPRs, and x87 state on 386. ppc64le: VSR0-31 doubleword 1, VSR32-63 (the VMX file), VSCR and VRSAVE are not restored; nyanjit never reads VSCR or VRSAVE. g is in its register at every PC (the engine never allocates it). The release gate is two functions: compile's `asyncPreemptionRelease(runtime.Version())` (go1.26, go1.27 and their patches) and goregister's `asyncPreemptible` (`verifiedLayout`: layout126 or layout127), which refuses ranges with `ErrUnsupported` on other layouts. To enable another release, re-audit `preempt.go` (`isAsyncSafePoint`), each `preempt_<arch>.s` (generated by `mkpreempt.go`; GOEXPERIMENT=simd already changes amd64's), each `signal_<arch>.go` `pushCall`, `traceback.go` (injected-call unwinding), `stack.go` (`isShrinkStackSafe`) and `mgcmark.go` (`scanframeworker`), then widen both functions together. `TestAsyncPreemptPPC64SavedState` (`compile/async_safe_vmx_test.go`) parses `$(go env GOROOT)/src/runtime/preempt_ppc64x.s` (`genPPC64`) and fails unless it saves and restores exactly R3-R29 but R12 and R13, CR, XER, F0-F31 and FPSCR, names no vector register and returns through CTR.

**Engine (`compile/async_safe.go`).**
- *Marking.* Recording copies each exit's mark into its `bScope`. `prepareAsyncSafe` (after `analyze`, before allocation) propagates it to nested scopes in one pass (parents precede children in `scopes`), then marks `bBlock.async` for each block wholly inside a marked scope: the innermost scope active at the block's first instruction (the previous block's `scopeEnd`) that the block does not leave. The blocks holding the `OpScopeEnter` and `OpScopeLeave` stay unsafe, as does block 0. `e.async` reports a reachable marked block; the gate or another context leaves everything unmarked, so such code is byte-identical to the unmarked program.
- *Withheld registers.* With `e.async`, arm64 X27 and loong64 R30 leave `allocatable` and the pin list (`calleeSavedGP`), and `finish` counts them as written (`asyncClobbers`): a C entry saves and restores them (the runtime may change them), and the report lists them.
- *Labels carry the state.* `enterBlock` gives a marked block's label `sub = bLabelAsyncSafe`; `finish` gives the shared epilogue's, the tail epilogues', every stub's and the split slow path's labels `bLabelOutOfLine` (a function whose stubs do not begin with a label gets no ranges). Labels encode nothing, so the code is unchanged; `facts.asyncSafe` tells `goUnwind` to derive ranges. No engine, Builder or Unit field grew (the engine flag sits in padding; `TestBuilderSizeClass` and `TestAllocationCheckerDisabledProgramLayout` hold).
- *Ranges (`asyncSafeRanges`, at Template time from the final records and code).* The walk's state is off until the first marked block label, follows each block label (labels below `facts.blocks`; internal labels keep it), and stops at the first `bLabelOutOfLine`. Unsafe in a safe block: `pkFrameEnter`/`pkFrameLeave`/`pkRet`/`pkTailCall` (inline epilogues), `pkSequence`, `pkTable`, and a write barrier's fast path from the flag's `pkSymbol` to the `OpStore64` `pkMemory`, inclusive (a stop there could let the barrier be enabled between the load and the store).
- *Per-target granularity.* amd64, arm64 and loong64: whole records. riscv64: each record's instructions are decoded for X31 (`riscv64UsesX31`, uncompressed RV64; unknown encodings count as both read and write); a backward pass over the straight-line records (`asyncLiveness`) makes a record unsafe when X31 is live into it (a call target from its load to the `jalr`, a compare immediate to its branch) and safe at its first PC only when it uses X31 inside; X31 live into a label drops all ranges. ppc64le: a record that may write R0, CTR or LR, or use VSX/VMX (a zero RT/RS/BO field, primary opcodes 4/56/57/60/61, linking branches, `bcctr`, op-31 SPR moves and vector loads, stores and moves: `ppc64AsyncStartOnly`) is safe at its first PC only, where R0 is zero and CTR dead by the engine's register model; and no PC where a VMX register or CTR is live (the data-flow below). 386: the `i386X87` records are unsafe, as are the records between a C call and the record that pops its float result, and everything after a C float return value's load up to the next label (x87 is otherwise unused: 64-bit atomics use SSE and CMPXCHG8B).
- *ppc64le vectors and CTR (`compile/async_safe_vmx.go`).* `asyncPreempt` restores no VMX register and returns through CTR, so a vector in a VMX register and a CTR loop's count are the state that can be live across records. The decoder (`ppc64AsyncWord`) reads each instruction's VMX reads and whole-register writes by form (VSR32-63 through the X/XX/DQ/DS forms' TX/AX/BX/CX bits, the VA/VX/VC forms by the encoder's extended opcodes, VMX loads and stores) and CTR by `mtspr`/`mfspr`/`bc`/`bclr`/`bcctr`; unknown VMX forms read every field and kill nothing, and a record with a branch inside kills nothing (after its first branch only the writes before it hide a read). `ppc64AsyncLiveness` is a backward data-flow over all records (the out-of-line stubs included: a stub that stores a vector home reads it), labels and branches as joins, iterated to a fixed point; a PC where anything is live is unsafe, so it is the soundness rule and runs in production. Coverage comes from the allocation: `vectorHomesAt` makes `fixState`/`fixDefault` of a marked ppc64le block give vector label parameters a vector slot and keep vector values and Var parts out of the entry state, so every marked block, every loop header in a marked scope included, begins without VMX state (a vector Var read and written in a marked loop costs a load and a store per iteration; power8 needs `li` for the X-form offset). Unmarked blocks and other targets are unchanged. `ctrLoops` refuses a loop whose span holds a `bLabelAsyncSafe` label (+2 instructions per iteration: `addi; cmpdi; bne` for `bdnz`). The invariant this relies on: the engine and the SSA pipeline keep no 128-bit value in VSR0-31 (vectors live in v2-v31 by `ppc64VMX`), so tracking VSR32-63 suffices.
- *Static checks, on in production.* `checkAsyncSafeFrame` verifies that each range lies at the full frame's SP delta (or 0 frameless) in the pcsp table goregister receives; `checkAsyncSafeLayout` independently recomputes the forbidden spans (before the first marked label, from the first out-of-line label on, the excluded record kinds, write-barrier fast paths) and checks that no range meets one. Either failure is `ErrInvalidFunction` from `Template`.

**SSA pipeline (`compile/async_safe_ssa.go`, stage S2).** The same rules, located without changing any code but the withheld register's.
- *Marking.* `lowerSSA` sets `compileOptions.asyncSafe` (`ssaAsyncProgram`) for a `ContextGoManaged` program on the gated release with a block wholly inside a marked scope: a marked `ScopeExit` (ID above 0) with `Enter < step.Start` and `Position-1 >= step.End` (nested scopes lie inside their parents, so the marked scopes decide; the engine's walk gives the same blocks). A marked ppc64le program skips `FuseLoops` (whole function: `machine.LoopFuser` takes no per-loop mask); the same data-flow runs as a safety net (`ssaAsyncPlan.ppc64Liveness`; the pipeline scalarizes ppc64le vectors). `lowerControlProgram` computes the per-block marks again on the lowered control (`ssaAsyncBlocks`; promotion, threading, legalization and switch desugaring keep `ScopeExit` by value or carry the field), into `Emitter.asyncBlocks`. A straight-line program has no block inside a scope.
- *Withheld registers.* The only way arm64 X27 reaches an SSA allocator (direct walk, Online, Var and label homes, promotion's capacity) is the preserved list; `buildPreservedAllocatable` drops the target's `asyncWithheld()` register and the list memo keys on it (`registerListKey.asyncWithheld`). loong64 R30 is in no SSA register list. `ssaAsyncClobbers` counts the register as written (the report lists it) and adds it to a C entry's `allocatedSaves`: arm64 managed C entries save X19-X27 anyway, loong64 ones without calls save only what they write.
- *Provenance.* The control emitter writes each block's code after its label in step order, and the layout passes (compaction, loop fusion, flag elision, padding, relaxation) move label positions with the code and never past an instruction, so after `ResolveBranches` the code from a block label's PC is the last such label's block's (labels of blocks whose code was removed share the next label's PC). `newSSAAsyncPlan` records the block labels' PCs and marks in step order, and the first label after the body: the first write-barrier stub, else the split slow path, else the end of the code. The plan travels in `emissionArtifact.async` and `optimizedUnit.async`; `physicalProgram` is unchanged.
- *Ranges (`ssaAsyncPlan.ranges`, at encoding, from the physical code and bytes).* Unsafe: `OpFrameEnter`, returns, tail calls, jump tables, literal data, link and callee-saved saves, the stack check and slow path, sequence operations; from `OpFrameLeave`, a link, FP, vector or condition restore, a 386 C return value's `OpX87Result` (Imm 0) or any instruction naming the withheld register (a C entry's restore) to the next block label; a write barrier's fast path, found from its branch to out-of-line code by walking back to the flag register's `OpConst`/`OpSymbol` (two or three instructions; otherwise no ranges) and on to the `OpStore64`. riscv64 X31 and 386 x87 liveness run backward over the instructions with block labels and branch targets as the join points; ppc64le uses `ppc64AsyncStartOnly` per instruction and the VMX/CTR data-flow over all instructions.
- *Static checks, on in production.* `checkAsyncSafeFrameOf("ssa", ...)` (the engine's frame check) and `ssaAsyncPlan.checkLayout`, which finds the forbidden spans independently: before the first marked label, from the out-of-line PC, the excluded opcodes, epilogues from their first restore or leave to the return, and write-barrier windows from the flag's address constant (or symbol) to the store. `goUnwindFor(architecture, ...)` lets the tests run both checks for every target on one host.

**Registration.** `goregister.Frame.AsyncSafe` ranges are validated (sorted, disjoint, non-empty, PC-quantum aligned, inside the code, a verified layout: Go 1.26 or 1.27) and written as -1 runs in the existing unsafe-point table; `FuncFlagAsm` is cleared only for a frame with ranges. A frame without ranges registers byte for byte as before. `execution.NewTemplate` copies the ranges; `BindGroup` keeps them relative to each member's Offset.

**Measurements (arm64, core 5, 2026-12-09).** Listings of the s3 differential (`zz_listing_test.go`, 41,334 rows per target): 0 changed on all six targets. Unmarked frames register byte-identical metadata. jitbench (three modes, seven kernels, base/work alternated, medians of 3x7): within -1.7%..+1.4% (noise; the host was loaded), instruction counts within -1.8%..+0.9%, +0.02%..+0.08% on chain100/chain1000. Unmarked managed Lower+Template: +0.5% instructions (sum, about 1,100 of 212,000 per compile, with GC off) and +0.1% (pressure); the Template grows 344 to 368 bytes with `Frame.AsyncSafe`. Marked: compile +0.7% (sum) and +3.2% (pressure, whose allocation differs), +6 and +8 allocations (ranges, the Template's copy); run time 0% (sum, same code) and +3.9% (pressure: 24 integer accumulators without X27). Range tables: one range per loop on amd64, arm64, 386, loong64 and riscv64 (riscv64 splits around call targets: 3 ranges for a loop with two calls); ppc64le 9 ranges for the pressure kernel (compare records are start-only by the conservative decoding).

**Tests.** `integration/async_preempt_linux_test.go` (child processes: nyancc's reproducer marked returns, from the engine and from the SSA pipeline (forced, and its natural route with Min, Max and vector kernels), and unmarked hangs; register, vector, stack-area and frame stress under constant preemption; on ppc64le `vregs` (vector Vars and temporaries against a competitor that loads junk vectors), `countdown` (a marked loop that `PreferCompactLoops` would make a CTR loop), `gc2count` (a 2^62 countdown that a collection must stop), `gmp1/vector-sealed` and `gmp1/vstress-sealed`, run under QEMU plainly and with `QEMU_ONE_INSN_PER_TB=1`; Stream, sealed, both tiers, C-ABI entry, Harden), `integration/async_wb_linux_test.go` (barrier loss under `gccheckmark`), `compile/async_safe_test.go` (six targets, the engine and the SSA pipeline, with `ForceSSA` and `UnitPipeline` from the export file: ranges, identical code but for the withheld register, riscv64 X31 dead at every safe PC by an independent listing check, ppc64le: no safe PC with a VMX register or CTR live by an independent listing data-flow, a safe PC in every loop, the decoder against x/arch's operands, marked countdown loops without `bdnz` (`compile/async_safe_vmx_test.go`, with the `preempt_ppc64x.s` drift test), other contexts unchanged, the version gate), `compile/async_safe_wb_test.go` (no range in a barrier's fast or slow path), `backend/goregister/async_safe_host_test.go` (tables, `FuncFlagAsm` iff no ranges, malformed ranges, the 1.26 refusal), and the IR and Builder tests. QEMU drives the child scenarios directly (`.agents-workspace/tmp/asi-20261209/qemu-async.sh`). The dynamic tests are probabilistic; with both static checks disabled, prologue, out-of-line and barrier-window faults were not caught dynamically, so the static checks are the deterministic guard (decision 11).

**Not covered in S1.** The SSA pipeline ignores marks (a marked TierOptimized vector program on most targets, and any engine fallback, stays unpreemptible; `NYANJIT_INTERNAL_OPTIMIZED=ssa` reproduces it). ProgramBuilder has no surface (decision 12).

## execution.Batch (2026-12-11)

`Batch` (`backend/execution/batch.go`) is the appendable form of `Arena.BindAll`, approved after the x1 design round (`.agents-workspace/tmp/x1-20261210/proposal.md`): nyanvm binds 4,500 C-ABI templates of about 290 bytes one at a time, and `mprotect` RX is two thirds of a `BindIn` (3.9 to 4.4 us of about 6 per bind on a touched anonymous page, Cortex-X925 host). Batching K templates divides that by K: 28.8 ms for 4,500 `BindIn`s against 4.5 to 7 ms at K of 16 to 4,500.

- *Mechanism.* `Add` is `Template.prepare` (link, validate, private heap image, one `Finalizers` share) with the bindings narrowed to the names the template uses (`symbolsFrom` with a nil `used`: unused names are ignored, unlike `BindAll`). `Flush` is `bindList`, the body of `BindAll`'s `bindMappings`: one run of pages (`take`), `commitPages` (RW, not executable), copy and relocate every image at 64-byte slots, `makeExecutable` (icache flush of the published range, one `mprotect` RX), Go-managed registration, then the `Code`s with the existing `sharedRun` page refcounts. There is no per-target code.
- *Prepared mappings are chunked.* A `mapping` is 296 bytes (its `CodeOptions` copy is 192). Appending them to one growing slice measured 15 to 25% slower than `BindAll` at equal size in the prototype (copying, growth garbage and its page faults); `Batch` keeps them in a first chunk of 16 and later chunks of 512 (`mappingList`), so growth copies nothing and `Flush` hands the chunks to `bindList` without concatenating. `BindAll` and the tests view a slice as one chunk (`listOf`). Two measured traps: later chunks of 128 (38 KB) made a GC cycle that starts while 4,500 templates are queued run 5 ms instead of 1.3 ms under GOMAXPROCS=1, with its write barrier on (about 8M more instructions, 1.2 MB more heap), so single-shot time was bimodal (3.5 or 4.1 ms against BindAll's 3.45; a large allocation makes the mutator assist and ends the cycle quickly, as BindAll's one 1.3 MB slice does); and `reset` clearing all 4,500 slots cost 0.15 ms, so it clears only the two chunks it keeps and drops the rest uncleared. `reset` keeps two chunks so that flushes of 17 to 528 templates do not reallocate one (that case was 37% slower than `BindAll` before).
- *Codes are created at `Flush`.* No `Code` exists until its page is executable, so no pending-state bit sits on the call path and no unsealed entry address escapes; Go-managed registration needs no ordering rule. The pending window is a private heap image, the object `Template.code` already is.
- *Errors.* `ErrArenaFull` leaves the batch intact (`bindList` fails in `take` before anything else changes); every other failure cancels the queued shares and empties it. A nil or closed arena is `ErrClosed` even for an empty batch, as `BindAll`.
- *Rejected.* A memfd or dual-mapped arena that appends into pages other cores may already execute: on arm64 (Cortex-X925/A725) the callee takes SIGILL inside correctly written bytes under every user-space cache-maintenance variant tried, so the invariant that a page is written only while not executable and never after stays. Re-protecting a partly filled page RW, copy-forward page replacement, a time-based auto-flush and `/proc/self/mem` writes are rejected in the proposal (section 2c).
- *Measurement.* 4,500 x 290 B, core 5, GOMAXPROCS=1, medians of 7 (bind ms; BindAll / Batch): K=1 28.0 / 27.3, 4 9.2 / 8.5, 16 4.9 / 4.3, 64 3.6 / 3.1, 4,500 3.46 / 3.49 (15-run medians 3.46 / 3.46). Steady state (benchmark loop, 4,500) Batch is 4% faster than BindAll.
