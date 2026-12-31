# TODO

Unchecked entries track remaining work. Checked findings retain their original
pre-fix descriptions and historical API names; the accompanying resolution
describes what changed. Use the [README](README.md) and [IR specification](docs/ir.md)
for current contracts. Audit scratch paths, line numbers and local reports below
refer to the original review workspace and may be absent from a clean checkout.

Sweep (2026-11-06): reviewed 31 open entries, closed 24 and retained 7.
See [the completion reports](.agents/docs/JOURNAL.md#2026-11-06--todo-sweep-completion-reports)
for decisions, measurements and validation, and
[the final status audit](.agents/docs/JOURNAL.md#final-todo-status-audit-2026-11-06)
for the disposition of the seven remaining entries.

## Security audit (2026-10-25)

Findings from the pre-release review. Details, evidence, the threat-model pass
and the areas found sound are in
`.agents-workspace/tmp/security-audit-20261025/journal.md` (IDs match);
reproducer sources are under `.agents-workspace/tmp/security-audit-20261025/poc/`.
IDs continue the 2026-10-18 numbering. Each fix needs a regression test that
fails before it.

### Blockers for publication

- [x] **F14 (High) arm64 control flow reads label-parameter slots nothing wrote.**
  Fixed: labels bound before one segment alias one block and now share its parameter homes (every target; slot homes were per label); `ir.Validate` requires aliased labels to declare the same parameters and counts incoming edges per block; TestAliasedLabelsShareParameterHomes, TestValidateAliasedLabelParameters.
  With scoped Vars and two Var-counted loops in sequence, the edge into the
  second loop writes one slot while the loop reads another, so stale stack or
  workspace contents reach results (C ABI, any stack mode, ContextForeign,
  with or without Harden; 68 of 500 random control programs). Make the edge
  write the slot the target fragment reads (`compile/emitter_control.go`).
  PoC: `poc/s5` (`BIND=1 IT=22 ./preserve control 1 1 20`, `red22.txt`).
- [x] **F15 (High) arm64 C-ABI entries clobber callee-saved x19–x27.**
  Fixed: FP→GPR float moves count as writes; control lowering checks every written callee-preserved register after emission and repeats the pass with it saved (all C-ABI targets). A ppc64le fixture that fitted 128 bytes only by writing r14 unsaved now needs its frame. TestCEntriesReportOnlyCallerSavedClobbers, TestARM64EntriesRestoreEveryPreservedRegister, TestNarrowMemorySmallFrameRegression.
  `compile/compiler.go:2951` drops FP→GPR `SelectedFloatMove` destinations
  from `written`; `compile/emitter_control.go:769` plans preservation before
  edge and predicate emission marks registers written. Record those writes,
  plan preservation after them, and assert every written non-volatile register
  is saved. PoC: `poc/s5` (`red-s128.txt`, `red22b.txt`).
- [x] **F16 (High) arm64 `Code.Call` leaves a stale frame pointer after a Go
  callee grows the stack**, crashing the runtime under `runtime/trace` or
  block/mutex profiling. The 16-byte gap in
  `backend/execution/call_linux_arm64.s` moves the trampoline's frame record
  off the callee's top word, so `copystack` does not adjust it. Enter managed
  code with Go's standard layout. PoC: `poc/s2/goreg/fpstale`, `fpwalk`;
  root cause `poc/s2/fixcheck-trampoline.patch`.
  Fixed: Go-managed code is entered through gap-free `callManaged`/`callPairManaged` trampolines on arm64, so the assembler's frame record is the managed frame's reserved top word; unmanaged code keeps the AAPCS64 gap. TestSecurityFramePointerChainAfterStackGrowth (stale in 64/64 calls before), TestSecurityFramePointerProfiling now grows fresh goroutine stacks.
- [x] **F17 (High, 386) `Code.Func` lets Go-ABI code overwrite the caller's
  frame.** The epilogue always stores 8 bytes but `checkFuncType`
  (`backend/execution/func.go:117`) accepts narrower or no results. Require
  one 8-byte result on 386 Go-ABI entries. PoC: `poc/s1/func386`.
  Fixed: `checkFuncType` requires one 8-byte integer result on 386; Func documents it. TestFuncResultWidthOn386.
- [ ] **F22 The root module cannot be fetched.** `go.mod` requires
  `backend v0.0.0` through `replace => ./backend`, which consumers ignore. Tag
  `backend/vX.Y.Z`, require it and drop the replace before tagging the root
  module. PoC: `poc/s6/s7`.

### Should fix before publication

- [x] **F18 `ResultParts` operands are checked for width, not kind**
  (`ir/program.go:158-166`, `:541-543`): a vector operand passes `Validate`
  and `Lower` panics at `compile/vector_legalize.go:80` (amd64/386/arm64) or
  returns invalid. Require a 64-bit scalar. PoC: `poc/s6/m`
  `TestResultPartsVectorPanics`.
  Fixed: both checks require a 64-bit scalar; TestValidateResultPartsRequireScalars, FuzzSecurityRawIR seed.
- [x] **F19 `CarrylessMul` expansion escapes IR size caps**
  (`compile/vector_legalize.go:530-554`): ~1.2 MB of compile work per op,
  16k ops reach 8.7 GB RSS. Budget legalized expansion (LimitError), add arm64
  PMULL, document the cost. PoC: `poc/s6/m/cmd/scale -shape clmul`.
  Fixed: vector legalization returns ErrBackendLimit past 64 instructions per IR instruction plus 131,072; the README trust model documents compile cost. TestCarrylessMulExpansionIsBudgeted. Native arm64 PMULL is L25.
- [x] **F20 amd64 `ElideDeadFlags` trusts the stream's flag options**
  (`backend/target/amd64/dead_flags.go`): size-only or legacy streams make it
  select LEA where flags are read. Use amd64's own flag facts or reject
  inexact streams; align `Stream.mark`'s legacy masks with Append. PoC:
  `poc/s3/elideopts`.
  Fixed: kills are the stream's flags intersected with what amd64 writes on every CPU (`FlagFactsWithCPU` with BMI2), and a candidate's flags include amd64's own facts; `ModifiedFlags`/`ModifiedFlagsAt` keep their conservative legacy meaning. TestElideDeadFlagsIgnoresInexactStreams; corpus output unchanged.
- [x] **F21 `regalloc.FunctionAllocator` places multi-word values out of the
  frame** (`backend/regalloc/function_alloc.go` `assignSlots`, `takeChunk`):
  single-slot reuse for `StorageWords ≥ 3`, two-slot edge temporaries, no
  validation. PoC: `poc/s5/poc/cmd/fnslots`.
  Fixed: values are validated (at most two register words, storage covering them, more than two storage words only for vectors), single-slot reuse is limited to one-word values, and edge temporaries are as wide as the widest stored value. TestFunctionAllocatorSlotsFitWideValues.
- [x] **L13 amd64 `FuseLoops` flag liveness is all-or-nothing**
  (`backend/target/amd64/loops.go:62-63`) and `ChangesFlags` panics on
  size-only streams. Use per-flag liveness with the elider's readers; make
  `ChangesFlags`/`ModifiedFlags` nil-safe. PoC: `poc/s3/fuseloop`, `fusepanic`.
  Fixed: per-flag liveness with the elider's readers and every-CPU kills; `Stream.ChangesFlags` reports no effect without flag metadata. TestFuseLoopsKeepsFlagsReadPastPartialWriters.
- [x] **L14 Sealed accessors return borrowed storage compile trusts**
  (`ir/sealed.go`, `compile/program_compile.go`), and `ProgramBuilder.Seal`
  aliases `Data`/`Effect`. Copy or document. PoC: `poc/s6/m`
  `TestSealedAccessorEntryRegNative`, `TestProgramBuilderAliasesData`.
  Fixed: `ProgramBuilder.Seal` clones each instruction, so it owns Args, Data and Effect (TestProgramBuilderSealCopiesData); the README trust model names borrowed sealed storage as a trusted escape hatch. Accessors keep lending storage without copying: the owner decided against a deep clone per call (2026-10-26).
- [x] **L15 amd64 managed frames do not reserve the top word**
  (`compile/backend_amd64_target.go:34-41`), which Go's `adjustframe` treats as
  a saved BP. Reserve it as on arm64 and port the top-word test.
  Fixed: managed amd64 frames count one more word, so `frame-8` lies above every home and spill. TestAMD64ManagedFramesLeaveTopWord.
- [x] **L17 386 `CompareImmediate` truncates out-of-range raw-IR immediates**
  (`backend/target/i386/byte.go:307-312`; `ir.Validate` does not range-check).
  PoC: `poc/s4/poc/narrowimm`.
  Fixed: `ir.Validate` rejects equality and unsigned comparisons of narrow operands against immediates outside `[0, 2^w−1]` (docs/ir.md §5.3). TestValidateNarrowCompareImmediates.
- [x] **L18 ppc64 Emitter panics on `OpSignExtend` Imm=64 with a FlagRequest**
  (`backend/target/ppc64/emitter.go`; OpNarrow has the guard). PoC:
  `poc/s4/poc/sxpanic`.
  Fixed: an in-place 64-bit extension with a flag request returns ErrUnsupportedOperation. TestSignExtendInPlaceFlagRequestFailsClosed.

### Hardening (after publication is fine)

- [x] **L16 Size and encoding validation disagree on unused operand fields**
  (`backend/target/amd64/validation.go:82`, arm64 similar). Validate before
  encoding or ignore unused fields when sizing. PoC: `poc/s3/size0`.
  Deferred to hardening: a fix needs a per-op table of the fields each machine
  opcode uses on all six targets (sizing must ignore unused fields while invalid
  used fields keep size 0, per L1). Compile never sets stray fields and its
  per-instruction size check catches a mismatch.
  Fixed: each target's `operandFields` lists the fields every opcode reads; sizes and encoder checks clear the rest, sizes repeat machine.Visit's checks and reject whatever the encoder rejects except branch/literal reach, and ppc64 `Size` checks its native words. TestSizeAgreesWithEncoding (FORMS.md rows, field mutations, stack/home/CPU variants); FuzzEncoderVisit checks sizes.
- [x] **L19** Normalize `CPU.Extensions` in the target cache key or cap the
  cache (`compile/target.go`). PoC: `poc/s5/poc/cmd/tcache`.
  Fixed: NewTarget lower-cases the CPU level and extensions and sorts and deduplicates the extensions (Spec reports the normalized form), and caches at most 256 targets; later specs get a Target of their own. TestTargetCacheNormalizesCPUNames, TestTargetCacheIsBounded.
- [x] **L20** Valid programs rejected (fail closed): ~~aliased labels with a
  cross-block use~~ (fixed with F14); 386 `VCompare` of a
  value with itself (`backend/regalloc/allocator.go:385`); `select_verify`
  narrow casts across blocks (`poc/s4/poc/cfg -seed 217`); 386 Harden pressure.
  Fixed: the 386 failure was any native `OpVMaskBits` wider than 32 bits, now PMOVMSKB at 32 bits zero-extended (TestVectorMaskBitsWideResult); 386 Harden blinded one-word constants with legacy 64-bit Bits as register pairs, now at the width their registers hold (TestHardenNarrowCarryConstants). The `select_verify` rejection no longer reproduces: cfg sweeps of several thousand programs per architecture, seed 217 included, find none at HEAD or at the merge base.
- [x] **L21** Report the predicate budget as a `LimitError`
  (`ir/program.go:106`, `builder/builder_finish.go:86`).
  Fixed: Builder.Finish and a bound Builder's Lower (segment End) report the program-wide budget as a LimitError of kind LimitPredicateNodes, without ErrInvalidFunction. TestBuilderLimitErrors "program predicate budget".
- [x] **L22** Use worklist liveness in `amd64/dead_flags.go`,
  `machine/zero_loops.go` and amd64 `fuseLoops` (quadratic on raw streams).
  Fixed: one worklist flag liveness serves ElideDeadFlags and fuseLoops, another FuseZeroLoops, and ElideDeadFlags' straight-line look-ahead stops after 64 instructions; snapshot unchanged. TestFlagLivenessIsLinear, TestFuseZeroLoopsLivenessIsLinear, BenchmarkElideDeadFlagsStaircase.
- [x] **L23** Remove the session path from
  `.agents/skills/nyanjit-review-rounds/assets/scripts/memwatch.sh`, extend the
  hygiene regex, and exclude `.agents-workspace/` and `*.test` in `.dockerignore`.
  Fixed: memwatch.sh takes `SCRATCH`; hygiene.sh also matches `-home-<user>-`; `.dockerignore` excludes both.
- [x] **L25** Lower `CarrylessMul` with arm64 PMULL/PMULL2 when NEON has the
  crypto extension, instead of the ~500-instruction scalar fallback (F19).
  Fixed: the arm64 CPU extension `pmull` (HWCAP-detected; `VectorsRequire("pmull")` implies neon) lowers each product to PMULL/PMULL2, or EXT into V31 plus PMULL for mixed selectors. TestPMULLCarrylessMulWords; TestCarrylessMulDifferential runs natively on arm64.
- [x] **L24** Smaller items: CallGo denylist misses exported `execution.Call*`
  helpers; riscv64/loong64 managed prologues store RA after adjusting SP;
  per-architecture `hardenRegisters`; ppc64le icache coherence comment; arm64
  `FuseZeroLoops` with register 31; stronger `FuzzEncoderVisit`;
  `FuzzScopedVars` exhausting the registration budget; update the review
  skill's `new-poc-module.sh` for the backend module (done, and SKILL.md now
  forbids `-mod=mod` in the repository).
  Fixed: CallGo rejects every function of package execution (TestGoCallTargetRejectsExecutionHelpers); riscv64/loong64 FrameEnter stores RA below SP and moves SP once, last, through X31/R20 past 2048 bytes, at the same size (TestFrameEnterStoresRABeforeMovingSP); hardening borrows a0-a2 on riscv64/loong64 (TestHardenRegistersAreAllocatable); ppc64le flushICache documents its coherence assumptions; arm64 FuseZeroLoops skips register 31 (TestARMZeroLoopSkipsRegister31); FuzzEncoderVisit varies every operand field, both stack practices and the size, write and flag queries, ppc64 Emitter's included; FuzzScopedVars skips Go-managed configurations once the registration budget is spent (TestScopedVarsSurviveRegistrationBudget).

## Security audit (2026-10-18)

Findings from the pre-publication security audit. Details, evidence and the
list of areas found sound are in
`.agents-workspace/tmp/security-audit-20261018/journal.md` (finding IDs below
match it); reproducers are under `.agents-workspace/tmp/security-audit-20261018/poc/`.
Each fix should land with a regression test that fails before it.

### Blockers for publication

- [x] **F1 (Critical) Large JIT frames overflow the goroutine stack.**
  Fixed: Bind caps goroutine frames at 640/240 bytes and foreign frames at 4096; examples adjusted; TestSecurityGoroutineStackBudget.
  `Code.Call` and `execution.Func` run unmanaged `StackPlatform` code on the
  caller's goroutine stack through NOSPLIT trampolines, limited only by the
  caller-supplied `StackBytesAvailable` (`compile/emitter_control.go:747`).
  Frames over ~800 bytes corrupt neighbouring goroutine stacks or heap.
  - Cap unmanaged frames at the NOSPLIT-safe limit, or run them on a guarded
    stack / system stack, or grow the goroutine stack before entry.
  - Apply the same rule to `execution.Func` (`backend/execution/func.go:57`).
  - Review the 8 KiB / 64 KiB budgets in `examples/{aggregates,dctlogo,snake}`.
  - Thread-stack guard probing for frames over 4 KiB: done (JOURNAL
    2026-12-08 "Stack probes for frames over 4 KiB"); the foreign cap is 1 MiB.
  - PoC: `poc/exec-audit/stack`, `poc/compile-audit/stack`, `poc/enc2-audit` (`FRESHG=1`).
- [x] **F2 (High) arm64 spill offsets overflow imm12; `STR` becomes `LDR`.**
  Fixed: shared compiler capacity subtracts LR/homes and entry saves; encoder errors at invalid offsets; TestSecuritySpillOffsetBoundaries / TestSecurityARM64SpillCapacity.
  - `compile/compiler.go:848`: subtract `1 + goHomes`, not just 1, from `slotLimit`.
  - Check export slots (`compiler.go:3096`) and entry-save `endSlots`
    (`emitter_control.go:723-747`, `emitter.go:331`) against that limit.
  - `backend/target/arm64/byte.go:222-249` (`Spill`, `Reload`, `SaveCFloat`,
    `RestoreCFloat`): reject slots outside 0..4095 or fall back to an X16
    sequence like `floatMemoryPlan`.
  - PoC: `poc/enc-audit/spill`, `poc/compile-audit/slotovf`.
- [x] **F3 (High) Aggregate parameter types are not checked at call time.**
  Corrected by A1: Func checks exact process-local entry types; raw Call/CallPair use the caller type/layout contract and Words retains roots; TestSecurityAggregateTypeMismatch / TestSecurityTypedAggregateCall.
  Record each entry parameter's `reflect.Type` in `CodeOptions`
  for `checkFuncType` (`backend/execution/func.go`). `Words` validates transferable
  shapes and nil aggregate roots; raw `Call`/`CallPair` do not check entry types.
  PoC: `poc/exec-audit/typepoc`.
- [x] **F4 (High) arm64 managed frames overwrite the caller's saved FP.**
  Fixed: reserve caller FP extrasize word; TestSecuritySavedFramePointer / TestSecurityFramePointerProfiling.
  Reserve the top frame word (`fp-8`) in `compile/backend_arm64_target.go:34-41`
  / `backend/target/arm64/layout.go`; add a test that the caller's `-8(RSP)` is
  unchanged across a managed call, and a stress test under `runtime/trace`
  and block/mutex profiling. PoC: `poc/goreg-audit/fpclobber`, `fptrace`.
- [x] **F5 (High, DoS) Predicate DAGs expand exponentially in lowering.**
  Fixed bounded-work mitigation: program-wide 16384 expanded nodes; TestSecurityProgramPredicateBudget. Shared-node lowering remains a future optimization.
  Lower shared predicate nodes once; until then, enforce a program-wide
  expanded-node budget far below `1<<20` (`ir/predicate_limits.go:11`).
  PoC: `poc/ir-audit/cmd/predb`, `cmd/pred` (run with memory limits).
- [x] **Hygiene: add `.gitignore`** covering `.agents-workspace/`,
  Fixed: artifact ignores and ignore regression script; compile.test absent.
  `e2e/.build/`, `*.test`, and delete the stray `compile.test` at the repo root.

### Should fix before publication

- [x] **F6 Tighten `ir.Validate` for raw programs.** Every opcode and
  Fixed named audit gaps and added native mutation fuzz seeds; FuzzSecurityRawIR.
  terminator must reject fields it does not use; check structural ranges before
  semantic passes. Specific gaps:
  - [x] F6a: Var `Declaration` out of range panics inside `Validate` (`ir/variable.go:71`).
  Fixed: structural bounds precede Var indexing; FuzzSecurityRawIR/seed#5.
  - [x] F6b: `OpScopeLeave.Args` unvalidated, panics in `backend/machine/select.go:1137`.
  Fixed: ScopeLeave.Args participate in input and lexical validation; FuzzSecurityRawIR/seed#6.
  - [x] F6c: `Other`/`OtherArgs`/`Predicate` accepted on Jump/Return steps
  Fixed: reject unused predicate/other-edge fields on non-branches; FuzzSecurityRawIR/seed#7.
    (`ir/program.go` ~445); panics in `compile/emitter_control.go:584`.
  - [x] F6d: `OpLabelParam`/`EntryReg` unvalidated outside label context
  Fixed: LabelParam requires valid block context, index/type and unassigned EntryReg; FuzzSecurityRawIR/seed#8.
    (`ir/program.go:377`); leaks register contents. Make it compiler-internal.
  - [x] F6e: `OpConst.Imm` not checked against `Bits`; `Bits` not checked on
  Fixed: constant/load/sign-extension widths validated, symbol constants masked; FuzzSecurityRawIR/seed#9.
    `OpLoad64`/`OpLoad8`; `bindSymbols` (`compile/compile.go:203`) writes an
    unmasked `Imm`. Causes miscompiles.
  - [x] F6f: ScopeEnter/ScopeLeave `Type` unvalidated (`ir/program.go:130`);
  Fixed: scope markers require their canonical type/field shape; FuzzSecurityRawIR/seed#10.
    panics on loong64 at `compile/compiler.go:1316`.
  - [x] Port the raw-IR mutation fuzzer (`poc/ir-audit/cmd/fuzz`) into the repo
  Fixed: FuzzSecurityRawIR ports bounded mutators and all six audit seed categories.
    as a native Go fuzz target.
- [x] **F7 Mark `Code.Call`/`CallPair` `//go:uintptrescapes`** so pointer
  Corrected by A1: Call(Words(&local)...) moves targets to the heap and retains roots across callbacks, including interface calls; raw methods accept every entry kind; TestSecurityCallPointerEscapes / TestSecurityManagedCallsAcceptWords.
  arguments escape and stay alive across Go callees; document that stack
  addresses must never reach managed code (`backend/execution/code.go:140`,
  `backend/goregister/register.go:33`). PoC: `poc/goreg-audit/stackptr`.
- [x] **F8 Bound managed registration cost.** Pool moduledata/code arenas or
  Fixed: 4096 permanent-registration budget, count/error API and lifetime docs; TestSecurityRegistrationBudget.
  batch functions per module; expose or enforce a registration budget; document
  that managed `Bind` never frees (`backend/goregister/register_abi64.go:344,415`).
  PoC: `poc/goreg-audit/maps`.
- [x] **F9 Write a "Safety / trust model" section in README.md.** State that
  Fixed: README Safety / trust model describes checked boundaries and unsafe contracts.
  building or calling a program is equivalent to `unsafe`; list the unchecked
  APIs (`Load*`/`Store*`, `Data.Addr`, `NewCode`/`Map`, relocation bindings,
  `EntryAddress`, `Func`, `RuntimeEntry`, `CallEffect` clobbers) and the ones
  that carry checks.
- [x] **F10 `machine.RelaxBranches` called twice zeroes a Workspace stream**
  Fixed: swap layout scratch storage away from the live stream; TestSecurityRepeatedLayoutPasses.
  (`backend/machine/branches.go:222-266`, `backend/machine/work.go:170`). Stop aliasing
  `work.relax` with the stream's storage; audit other `ReplaceKeepingFacts`
  hand-offs. PoC: `poc/enc-audit/relax`.
- [x] **F11 `Data.Index` bounds checks are advisory.** `Data.Index` and
  `Builder.IndexedAddress` return the element address together with a bounds
  predicate. The element is usable in the current block, before any branch
  on that predicate (`builder/data.go:330` sets `blockStart` to the current
  block). A front end that drops the predicate (`elem, _ := s.Index(i)`)
  gets an unchecked out-of-bounds access, and `Finish` accepts it with no
  error. This is the same failure class as JIT bounds-check-elimination
  bugs, here caused by API misuse. Downstream compilers of end-user input
  rely on exactly this "safe-looking" API.
  Fixed: required out-of-bounds label emits the branch; indexed Data expires at calls/syscalls; TestCheckedIndexRequiresFailureEdge / TestIndexedDataExpiresAtCall / TestIndexedAddressBranchesBeforeLoad.
  - Make an unchecked element unusable until it has been passed through
    the in-bounds edge of a branch on its own predicate, or replace the pair
    with a checked form, e.g. `Index(i, outOfBounds Label)` that emits the
    branch itself. Unpublished, so change the API outright.
  - Reject at `Finish` (or at use) any access through an index-derived
    element that is not dominated by its bounds branch. Apply the same rule
    to `IndexedAddress`.
  - Consider Spectre-v1 hardening on the in-bounds edge (clamp or mask the
    index with a conditional select), at least behind an option, for hosts
    that rely on Data views to isolate tenants.
  - Related, documented (README.md:334, `backend/execution/func.go:42`): a callback
    that replaces a slice (any reallocating `append`) leaves element
    addresses held by generated code pointing at a backing array the GC may
    free. Consider making index-derived elements expire at any call or
    callback, forcing a fresh `Index`, as browser engines re-check lengths
    after side-effecting operations.
  - Check: `poc/data-index` (`Finish error ...: <nil>` today; must fail).
- [x] **F12 Backend regression tests shaped after real JIT CVEs.** See
  `threat-model.md` (class 4). Run on every target that can execute here
  (native arm64, qemu for the others), comparing against a Go reference:
  Fixed tests: TestCheckedIndexCompareImmediateEdges / TestCheckedIndexDirtyUpper32Bits / TestCheckedIndexNarrowSpillReload / TestCheckedDataIndexMemoryBoundaries; Go-reference execution on all six targets.
  - Bounds checks (`Data.Index`, `IndexedAddress`, compare-immediate
    branches) against constant counts at immediate-range edges: 4095/4096,
    2^31−1/2^31, 2^32−1/2^32, for every unsigned and signed condition. This
    is the CVE-2026-53036 shape: an off-by-one in an immediate range check
    flips a comparison or branch.
  - 32-bit indexes whose register upper bits are dirty, for example the
    result of a wrapping 32-bit add. Assert that the bounds compare and the
    element address both use the same zero-extended value. This is the
    CVE-2023-26489 / CVE-2026-34971 shape: address and check computed at
    different widths, or an addressing-mode fold that skips the
    extension.
  - Narrow (8/16/32-bit) values spilled and reloaded under register
    pressure, then widened or used as indexes. Assert that the extension
    survives the spill. This is the CVE-2021-32629 shape: a reload that
    sign-extends a value the selector assumed was zero-extended.
- [x] **F13 Extend the trust-model section (README.md, from F9) with embedder
  guidance** for hosts that compile end-user input:
  Fixed documentation: README covers NaN canonicalization, callback slice lifetimes, host-controlled options/contracts and emitted execution limits.
  - NaN payload bits are not canonical across targets
    (`docs/simd-design.md:144`). NaN-boxing engines must canonicalize NaNs
    themselves before treating float bits as tagged values.
  - Callbacks must not reallocate or replace slices whose elements generated
    code is using (any growing `append` counts). Cross-reference F11.
  - `compile.TargetSpec`/`compile.Func`, symbol bindings and `CallEffect` descriptions must never
    be derived from end-user input. Only IR built through the Builder (and
    Data views, once F11 lands) carries checks.
  - JIT loops cannot be preempted (L7). Hosts need their own execution
    limits, for example an iteration counter emitted into loops by the front
    end, since a Go context or timeout cannot interrupt generated code.

### Follow-ups from fix verification (2026-10-18)

Adversarial verification of the F1–F13 fixes found the gaps below. Details are
in the "Fix verification" section of the journal; reproducers are under
`poc/verify-call/` and `poc/verify-compile/` (separate modules, `replace` to
the repo). V1 and V2 are blockers for publication.

- [x] **V1 (Blocker, High) F1 bypass: chained generated calls exceed the stack
  cap.** The 640-byte cap is per entry (`backend/execution/code.go` entry check,
  `backend/goregister/register_abi64.go` frame check). Generated code can call
  generated code through `Code.EntryAddress` + `CallGo` (as
  `examples/snake_termbox` does), and nothing bounds the chain.
  Fixed: callable CallGo checks fixed ordinary Go entries and rejects known trampolines; splittable host-target contract documented; TestGeneratedGoCallNestingRejected / TestGeneratedGoCallRecursionRejected / TestGoCallTrampolinesRejected; full six-target Go matrices green.
  - Two nested frames that each pass (640 + 576 bytes) both bind:
    `poc/verify-call` `TestF1NestedChainAccepted`.
  - A self-recursive managed function (464-byte frame) on a fresh goroutine:
    depth 300 → `fatal error: unexpected signal during runtime execution`;
    depth 1000 → `fatal error: limiterEvent.stop: found wrong event in p's
    limiter event slot` (runtime P state corrupted): `poc/verify-call/cmd/chain`.
  - A foreign entry (4096 cap) reached by `CallGo` would also run on the
    goroutine stack.
  - `execution.Call`, `CallWithArity`, `CallPairWithArity`
    (`backend/execution/execution.go`) on an `EntryAddress` skip every frame, managed
    and aggregate-type check, and their Godoc does not say they are trusted.
  - Fix options: emit a stack-guard compare (against `g.stackguard0`, failing
    or growing) in every generated prologue that can run on a goroutine stack;
    or forbid `CallGo` targets that are generated entries; at minimum, mark the
    raw entry-address call paths as trusted in Godoc and README. The
    regression test must cover nesting and recursion from a fresh goroutine.
- [x] **V2 (Blocker, High) F11 bypass: view expiry is checked in program order,
  not along control flow.** `dataEpoch` is bumped when a call/syscall is
  appended (`builder/builder.go`, `append`), and `Data.valid`/`Rebase`
  (`builder/data.go`) compare epochs, which is linear program order.
  Fixed: indexed views/addresses and arithmetic aliases are block-local borrows; control edges and Vars reject them; TestIndexedViewLoopBackEdgeRejected / TestIndexedViewLoopReindexesAfterCallback.
  - Pattern: `Index` → `JumpArgs(loop, elem.Base())` → loop head
    `elem.Rebase(p).Load()` → `CallGo(cb)` → back-edge carrying `p`. Passes
    `Finish` and `CompileGo`.
  - Run: the callback replaced `Holder.Items`; the result was 14 (old backing
    read twice), not 1006. Once the old array is unreachable this is a GC
    use-after-free. `poc/verify-call` `TestF11ExpiryLoopBackEdge`,
    `TestF11ExpiryLoopBackEdgeRun`.
  - Fix: make expiry a control-flow property, e.g. a `Finish`-time data-flow
    pass over the CFG rejecting any use of an index-derived base reachable from
    a call or syscall without an intervening `Index`; or forbid carrying
    indexed views across block boundaries (BranchArgs/JumpArgs) and require a
    fresh `Index` in the target block. Cover `IndexedAddress` too.
- [x] **V3 (Should fix, Medium) Typed nil roots pass the aggregate checks.**
  `CallValues((*Big)(nil), i)` matches the exact type, `Words` turns nil into 0,
  and `PointerParam` adds no nil check, so a checked in-bounds `Index` on a
  large array (or `Field` beyond 64 KiB) reads absolute low addresses.
  Corrected by A1: Words rejects nil aggregate roots and Func pointer signatures validate in a Go wrapper; raw Call/CallPair deliberately bypass type/nil checks; TestNilAggregatePointerRejected / TestWordsRejectsNilAggregatePointers.
  Original reproducer: `poc/verify-call` `TestF11NilPointerParam` (read a Go
  global in a non-PIE binary). A1 resolution: reject nil aggregate roots in
  `Words`/`Func`; raw `Call`/`CallPair` do not validate pointers.
- [x] **V4 (Should fix, Medium) F10 bypass: a failed `RelaxBranches` re-aliases
  the scratch buffer.** In `backend/machine/branches.go`, `defer func(){ work.kept =
  kept }()` in `CompactBranches` undoes the later `work.kept = previous[:0]`, so
  scratch stays aliased with the stream; an early error return in
  `RelaxBranches` leaves the full-length `work.relax = insns` in place, and the
  next `workAppend` `clear()`s the live stream (`backend/machine/work.go`). Sequence
  Fixed: scratch ownership is returned on every exit and swapped only after commit; TestSecurityRepeatedLayoutPasses now interleaves failing Relax/Compact calls.
  Compact, Relax, Compact, Relax, failing Relax (labels `[]int{12345}`), Relax:
  the last call returns nil with every instruction zeroed (expected ops
  `0 37 0 33`, got `0 0 0 0`). Reproducer: `poc/verify-compile/relax`, argument
  `CRCRXR`. Fix: un-alias on every exit path, including errors; remove the
  conflicting defer; extend `TestSecurityRepeatedLayoutPasses` with failing
  calls interleaved.
- [x] **V5 (Should fix, Low–Medium) L2 incomplete: public encoders still panic,
  and one hangs.** Reachable through `ByteAssembler` / `machine.Visit`, not
  from IR. Reproducers: `poc/verify-compile/visitfuzz`, `rot`.
  Fixed: width guards, bounded FP plans and sticky operand errors, including i386 register/condition checks; TestI386InvalidOperands / TestEncoderInvalidOperandTable; FuzzEncoderVisit now covers all six backends; full six-target Go matrices green.
  - Infinite loop: rotate with `Bits=0` in `backend/target/arm64/shift_by.go` and
    `backend/target/riscv64/shift_by.go` (`for s := width; s < 32; s *= 2`), also hit
    by `PhysicalSize`; ends in a fatal out-of-memory error. Reject width 0.
  - Panics: arm64 `SelectFlags` with condition > 11 (index out of range);
    arm64/riscv64/loong64 `FloatBinary` `panic("invalid floating operation")`;
    arm64 `FloatSpill` with a huge slot overflowing `parts[12]`; amd64
    registers > 15 indexing 16-entry name tables (BinaryCarry, MulWide, Float*,
    ShiftBy, MulHigh, CarryBit, WordCarry, CountZeros, FloatBits).
  - Turn them into sticky errors, and keep a bounded `machine.Visit` fuzz test
    in the repo that must never panic or hang.
- [x] **V6 (Should fix) Close the F12 coverage gaps.**
  Fixed tests: TestCompareImmediateRegisterDifferential covers 18144 immediate/register/Go-reference cases; TestArithmetic32SpillReloadIndex confirms the indexed arithmetic result spills/reloads and executes both bounds edges.
  - Negative immediates (arm64 CMN path, imm32 at −2^31−1) and narrow-width
    (8/16/32) compares against immediates.
  - `TestCheckedIndexNarrowSpillReload`: the dirty high bits live in memory and
    are never loaded. Add a case where a 32-bit arithmetic result (e.g. riscv
    `addw`, which sign-extends) is spilled, reloaded and used as an index;
    assert that the value is actually spilled; take the failure edge too.
  - A native differential of immediate versus register compares (widths
    64/32/16/8, 29 immediates including negatives, 18,144 cases) found no
    mismatches (`poc/verify-compile/cmpdiff`); port a bounded version into the
    repo as a regression test.

### API correction to the F3/F7 fixes (2026-10-18)

- [x] **A1 (Blocker) One raw call boundary on `Code`; remove `CallValues`,
  `CallPairValues` and `CallInto`.** The F3/F7 fixes added a second family of
  call methods and made `Call`/`CallPair` reject managed and aggregate-typed
  entries (`backend/execution/code.go:213-221`). A caller then has to pick a method
  based on how the code was compiled, and a wrong pick only fails at run
  time. The intended boundary was the existing `execution.Words`.
  Fixed: removed the three methods; raw Call/CallPair accept all entry kinds; Words retains roots, Func checks signatures; escape/mutation checks and full six-target Go matrices pass.
  - `Code.Call` and `Code.CallPair` are always raw escape hatches. They accept
    every entry kind and never reject by entry kind or parameter type.
  - Delete `CallValues`/`CallPairValues` (`backend/execution/call_values.go`) and
    `CallInto` outright, and move their callers to
    `c.Call(execution.Words(...)...)`. `CallInto` is redundant: Go heap
    objects do not move, `Words` moves stack values to the heap and keeps its
    roots alive, and `Call` keeps the `Words` frame alive. Call sites include
    `backend/cpuprofile/x86.go:29` (`Words(&data, leaf, 0)`),
    `examples/dctlogo/main.go:225-231` (drop the `Pinner`),
    `examples/snake_termbox`, the README, `docs/virtual-register-design.md`,
    `.agents/skills/nyanjit-security-review/references/checklists.md`, and the
    tests.
  - F7 stays fixed through `Words`: `-gcflags=-m` shows `Words(&local)` moves
    `local` to the heap. Keep `Words`' scalar-pointer and nil-aggregate-root
    checks (V3). Hand-built `uintptr` addresses remain the caller's
    responsibility.
  - F3: `Code.Func` keeps its signature check (A2 replaces the generic shape). For `Call`, matching aggregate
    types becomes a documented caller contract. Ask the user before adding any
    checked dynamic path.
  - Update the README trust model, the Godoc, and `report.txt` (F3/F7
    entries). Rewrite the regression tests `TestSecurityCallPointerEscapes`,
    `TestSecurityManagedCallsRequireValues` and
    `TestSecurityTypedAggregateCall` so they use `Call(Words(...)...)`. The
    stack-move test must fail if `Words` stops moving stack values to the
    heap.
  - Add no new public methods or functions without asking the user.
- [x] **A2 Move `execution.Func[F]` onto `Code` as `Code.Func(fptr any) error`.**
  Fixed: Code.Func validates the destination and signature before assignment; generic Func is deleted, all 24 callers/docs are migrated, native/race/vet and both-version six-target matrices pass, and all 15,605 listings are identical.
  Go methods cannot have type parameters, so the caller passes a pointer to
  its own function variable, as `purego.RegisterFunc` does:
  `var sum func(a, b uint64) uint64; err := code.Func(&sum)`. The user
  approved this method and its name (2026-10-18).
  - `fptr` must be a non-nil pointer to a func-typed variable; anything else
    returns `ErrSignature` (or `ErrArgumentType`, whichever fits the existing
    errors better). On error, leave `*fptr` unchanged.
  - Everything else stays as in `Func[F]` (`backend/execution/func.go:43`): the
    same `checkFuncType` signature check, Go ABI / no workspace / one result
    word restrictions, the checked wrapper for pointer signatures with nil
    aggregate rejection, and permanent quarantine of the mapping once a
    function value exists.
  - Delete `execution.Func[F]` outright (no wrapper) and move its call sites
    (about 22), the README, Godoc and docs to `code.Func(&f)`.
  - Tests: the existing `Func` signature, lifetime and nil-root tests move to
    the method. Add cases for a nil pointer, a non-pointer, a pointer to a
    non-func, and a mismatched signature leaving `*fptr` unchanged.
  - No other new public API.

### Hardening (after publication is fine)

- [x] L1: make encoders reject out-of-range fields instead of masking (arm64,
  amd64, riscv64, loong64), following ppc64 `Encode`.
  Fixed: byte-encoder register banks, opcode/width/condition fields, vector lanes, slots, PCs and immediate narrowing are checked; invalid plans report zero size. Native-width x86 extension copies now agree with their size plans. Tests: TestEncoderFieldsRejectBeforeEncoding, TestEncoderDirectFieldsAndState, TestInvalidEncoderPlansHaveZeroSize, TestCPUSizePlansRejectInvalidFields, TestExtensionWidthsAndNativeCopy.
- [x] L2: return errors instead of panicking in arm64 `BinaryImmediate` and
  Fixed: sticky encoding errors returned by machine.Visit; TestSecurityEncodingRanges / TestImmediateOutOfRangeRejected.
  loong64 `ri`.
- [x] L3: replace the RWMutex in `Code.Call`/`Close` with an in-flight counter
  Fixed: in-flight counter and deferred unmap; TestSecurityCloseAndReenterFromCallback.
  and closed flag, so `Close` from a callback cannot deadlock.
- [x] L4: keep `Code` alive from `Func` values, or quarantine freed ranges.
  Fixed: Func retains Code and permanently quarantines its mapping; TestSecurityFuncSurvivesClose.
- [x] L5: validate public `NewCode` arity against `abi.MaxArgumentsFor`
  Fixed: public constructor uses target entry arity limit; TestSecurityNewCodeArity.
  (amd64 trampolines pass only 6 arguments).
- [x] L6: reject zero-address symbol bindings in `backend/machine/link.go:60` and
  Fixed: zero symbol/foreign addresses reject before native entry; TestSecurityForeignZeroAddress (symbol coverage also in paired/relocation tests).
  `foreign_words_linux.go`.
- [x] L7: document that JIT loops without calls cannot be preempted; consider
  Fixed documentation: unbounded JIT loops are not preemptible; polling remains optional future work.
  a back-edge stackguard poll.
- [x] L8: document or guard the race between registration and `plugin.Open`.
  Fixed documentation: applications must serialize registration and plugin.Open.
- [x] L9: decouple `compile` from `goregister` (build tag or optional package)
  Fixed: nyanjit_no_goregister build tag excludes private runtime linknames; TestRegistrationDisabled. Existing anchor-layout checks retained.
  so a future Go linkname lockdown does not break non-managed users; consider
  validating moduledata layout beyond the version string.
- [x] L10: comment the icache-coherence assumptions on loong64 and arm64.
  Fixed: ARM64 and LoongArch publication/cache coherence assumptions documented beside mapping code.
- [x] L11: replace the pinned purego pseudo-version with a tagged release
  after verifying PPC64LE callback and nonvolatile-vector preservation.
  The `termbox-go` module split is complete: snake_termbox has a separate
  module with CI, vet and cross/E2E discovery. The original audit found that
  v0.11.2 failed the V20 callback probe while the pinned revision passed.
  Evidence: remaining-work/purego-vector-{stable,current}.log.
  Rechecked 2026-11-06: [v0.11.3](https://github.com/ebitengine/purego/releases/tag/v0.11.3)
  is available; its release note concerns 386 stack alignment. The fresh
  POWER10 QEMU probe fails with v0.11.3 (V20 becomes zero) and passes with the
  pin. TestPPC64ForeignCallbackPreservesVector now checks the boundary without
  a C compiler. Fixed: v0.12.0-alpha.2 passes the probe and replaces the pseudo-
  version in all four modules. It is a tagged prerelease, retaining the Go
  1.26 minimum. Native Go 1.26/1.27 suites and five-target QEMU callback/FFI
  checks pass; POWER cgo callbacks and C-thread E2E pass on both Go versions.
  The user accepted the prerelease in place of a stable tag (2026-11-07).
- [x] Consider digest-pinning the Docker base images in `e2e/container/Dockerfile`.
  Fixed: every external FROM image uses a verified multi-platform manifest digest; the workflow binfmt image matches. TestExternalBaseImagesUseDigests rejects mutable bases. Tests still use cached images; the complete multi-OS image was not rebuilt.
- [x] L12: complete control-flow hardening support on riscv64, loong64 and
  ppc64le after verifying each target's speculation-protection contract.
  Fixed: `machine.OpBarrier` names a guarantee (speculation, memory, instruction)
  and each target `Policy.Barrier` reports an architectural, platform or
  unavailable contract. ppc64le hardens control flow with `ori 31,31,0` (Linux's
  `barrier_nospec`, platform: needs updated firmware) and an ISEL clamp, borrowing
  r3-r5. riscv64 and loong64 keep `ErrUnsupported`: RISC-V has no ratified
  speculation barrier (the kernel's FENCE.I use is empirical) and LoongArch has
  none (Loongson claims built-in mitigation). TestBarrierContractsAndEncodings,
  TestHardenControlBarrierPerTarget; hardening tests pass under QEMU on POWER8/9/10,
  amd64, 386, riscv64 and loong64. See [optional hardening](docs/optional-hardening-design.md).

## Encoder findings from the target forms audit (2026-10-23)

Writing `backend/target/*/FORMS.md` checked every documented form against the
byte assemblers and size functions. The documented rows all agree. These
forms were left out of the tables because the encoder or size function is
wrong for them. Except where noted, compile does not produce them; they
matter for other front ends using the encoder API.

- [x] ppc64 `OpMulHigh` with `Bits=32` emits `mulhwu`, whose upper 32 result
  Fixed: compile keeps narrow values zero-extended, so `mulhwu` is followed by `clrldi`; TestUnsignedHighMultiplyEncodingsAndEffects.
  bits are undefined in 64-bit mode; 8- and 16-bit forms zero-extend.
  `Policy.CanMulHigh(32)` is true, so compile can select it. Check whether a
  32-bit high product can reach a 64-bit use, and zero-extend if so.
- [x] `OpMulWide` (a 386 opcode) is accepted elsewhere because `machine.Visit`
  Fixed: Visit dispatches to the 386 `MulWide` method and returns ErrUnsupportedOperation elsewhere; arm64/riscv64 sizes are 0; TestMulWideIsI386Only.
  rewrites it to a 32-bit `OpMulHigh` with A=2, B=0: the size functions
  disagree on amd64 (0 vs 11 bytes), arm64 and riscv64 (4 vs 8), and on
  loong64 it overwrites r2, the thread pointer. Reject it outside 386.
- [x] Size function disagrees with the encoder: amd64 `OpBinaryImmediate`
  Fixed: amd64 sizes follow `CanBinaryImmediate`, riscv64 ignores Far without Long (size 4, no x30 write), ppc64 sizes only whole words; TestSizeOfRejectedForms.
  with `Bits=0` (size 4, rejected); riscv64 `OpJumpIf`/`OpBranchZero` with
  `Far` but not `Long` (size 12, emits 4); ppc64 `OpLiteralData` whose
  length is not a multiple of 4 (size reports it, `Data` rejects it).
- [x] Missing operand validation:
  Fixed: each item below is rejected by the encoder (loong64 zero scale is computed as B); new FORMS.md rejection rows, TestZeroScaleIndexedMemory.
  - amd64 and 386 `OpScaled` accept any scale (encoded as 1), an SP index
    (encoded as no index) and, on amd64, a displacement above 32 bits
    (truncated).
  - 386 truncates 64-bit `OpConst` immediates and `OpLoadOffset`
    displacements, accepts `OpFrameEnter` below 16 bytes, encodes
    unsupported `Arithmetic` values as `add`, ignores `Bits=64`, and accepts
    GP numbers as XMM registers in float operations.
  - loong64 `OpLoadAddress`/`OpStoreAddress` with `Imm=0, Disp=0` access
    B+C instead of B.
  - arm64 accepts frame sizes that are not 16-byte aligned.
  - ppc64 `OpFloatUnary` emits `fsqrt` for any `Arithmetic` except
    `OpFConvert`, and `OpFloatBits` emits `fneg` for any except `OpAnd`.
  - riscv64 accepts `OpWordCarry` with `CarryFlags` (treated as a value) and
    `OpLiteralLoad` with `Bits=128` (loads 64 bits).
- [x] Wrong results with a GP destination: amd64 and 386 `OpFloatBits`
  Fixed: the destination must be an XMM register other than XMM0; Visit rejects `OpInc` with PreserveFlags unless the target has `IncrementNoFlags`.
  compute in XMM0 and overwrite the mask (compile always uses an XMM
  destination). amd64 `OpInc` ignores `PreserveFlags`.
- [x] `execution.TestCallRacesClose` occasionally hangs under QEMU riscv64.
  Explained, not a defect in `Code`: a reproducer with no nyanjit code (the
  same atomic count with a closed bit and the same mutex handoff) hangs the
  same way. Under qemu-riscv64 10.2.3 on this aarch64 host it hung in 71 of
  100 runs pinned to CPUs 13–16 and 1 of 100 on CPUs 10–12, and 0 of 60
  with `GOMAXPROCS=1`; the test itself hung 23 of 211 and 1 of 300 on the
  same CPU sets. Every dump shows a goroutine parked in `sync.Mutex.Lock`
  with no holder, so the wakeup is lost in emulation. Never seen natively.
  Reproducer, loop script and a dump:
  `.agents-workspace/tmp/qemu-riscv64-mutex-hang-20261024/`.
  Also seen once on QEMU loong64 (la464 without LSX) on 2026-10-23 with
  the same dump (its scratchpad evidence was lost in a host reboot).

## Compile-time scaling found in review (2026-10-24)

- [x] `machine.Stream.AliasFlagValue` and `AliasSignExtendedValue` prepend
  each alias to a copy of the list, so a chain of n identity copies or sign
  extensions costs O(n²) time and allocation. Fixed: the stream keeps alias
  lists oldest first and appends (also in `AliasCarryValue` and the
  sign-extension zero alias in `BindFlagValue`); `Stream.Flags()`, which
  already copied, reverses into the unchanged newest-first order. A chain of
  8,192 went from 24,600 to 73 allocations (`TestFlagAliasChainsAppend`);
  the `sign-aliases` workload from 0.065 to 0.0034 allocations per
  instruction.
- [x] Lowering one long block grows faster than linearly: a block of 8,000
  to 64,000 sign extensions goes from about 775 to 855 ns and from 1,700 to
  2,750 bytes per instruction (about 2.1x per doubling).
  Explained, not an algorithmic defect: at 64,000 instructions the stream's
  instruction buffer exceeds the workspace retention budget, so each compile
  regrows it (amortized linear; `Stream.Append` allocates 4.7 MB per 10
  compiles at 8,000 and 335 MB at 64,000), and the rest is cache effects.
  The benchmark-only `sign-aliases` workload in
  `compile/perf_sign_alias_test.go` shows it and stays out of the scaling
  gate because of it.

## Compile-time and code-size follow-ups (2026-11-05)

Left open by the 386 parity and compile-cost work of 2026-10-30 to
2026-11-05; background and measurements are in
[.agents/docs/JOURNAL.md](.agents/docs/JOURNAL.md). Figures are from
`BenchmarkZZW8` or jitbench on one Cortex-X925 core. Items marked *needs
API* add or change exported identifiers and need approval first.

### Compile time

- [ ] The optimized tier compiles 1.6 to 2.3 times slower than Cranelift's
  `speed` configuration on the loop kernels (`loop`, `pressure`, `collatz`,
  `fp`; README comparison table). It is 1.4 to 1.7 times faster on `tiny`
  and `chain1000`. The remaining profile is flat: allocation and emission,
  the IR hand-off, machine passes and selection.
- [x] *API approved (2026-11-06).* `func (s *Stream) AppendMeasured(ins Instruction,
  size int, modified FlagMask)` would let `lowerControlProgram` skip
  re-measuring fragment instructions whose size and flag effect it already
  knows: about 3.5% on amd64 and 2% on arm64, optimized tier (ct-machine,
  2026-11-01).
  Fixed: the approved method records known sizes/masks without callbacks and
  invalidates changed facts without importing fragment value provenance.
  Direct multi-fragment lowering uses budgeted scratch metadata; rewrites,
  single-fragment programs and the stopped Online path retain ordinary append.
  POWER auxiliary writers now use measured masks through FlagOther. Six-target listings/reports are unchanged.
- [x] Avoid validating the threaded program twice (1235393).
  `threadedSource` analyzes the rewrite of a validated source directly.
  Promotion output and checker builds still run validation.
- [x] *API approved (2026-11-06).* `i386.FlagFacts` is still about 3% of 386 optimized time,
  most of it zeroing the 200-byte `machine.FlagState` it returns for every
  instruction the stream appends. A mask-only flag query would avoid it.
  Fixed: approved target ModifiedFlags queries and the authoritative
  machine.StreamOptions.ModifiedFlags callback skip full facts on zero effects
  and serve mask/layout queries directly. Nonzero effects retain full provenance;
  nil callbacks mean no flag writes, and FlagFacts.Modified is ignored.
  The redundant boolean/exactness and legacy inference options are removed.
  Workspace, partial/auxiliary writer,
  mask-only and real-386 tests pass; all frozen outputs are unchanged.
- [x] amd64 plan builders call `NewByteAssembler(0, 0)` and `fmt.Sprintf`
  on every size query: `shiftByCPUPlan` and `bmiShiftPlan`
  (`backend/target/amd64/shift_by.go`), and `mulHighSignedPlan`,
  `mulHighCPUPlan` and `wordCarryPlan` (`word_arithmetic.go`). Only
  uncommon ops reach them.
  The returned plan keeps the assembler's code, so the fix is building the
  plan's bytes and text separately, as the i386 plans now do, not pooling.
  Fixed: plans use byte appenders shared with the assembler, and build text only
  for listings. Representative size-query allocations fell from 36 to 14
  (shift), 13 to six (unsigned high multiply), 22 to nine (signed) and 20 to
  seven (carry), with identical encoded sizes.
- [x] i386 `shiftByPlan` and the `expansion.emit` call sites (about 70, in
  atomic, divide, convert and compare-set) still box their text arguments
  when only bytes or sizes are needed. Not hot in the measured workloads.
  Fixed: emit bytes independently and guard listing argument construction at
  call sites, including SSE helpers. Shift and divide size queries fell from
  61 to 28 and 25 to 14 allocations; listing/report snapshots are unchanged.
- [x] loong64 `emit(w, format, ...any)` boxes listing arguments for size
  queries too, so a size query on a large constant still allocates
  (`backend/target/loong64/assembler.go`; `TestSizeQueriesReuseAssemblers`
  bounds it against a fresh assembler rather than at zero).
  Fixed: word emission and optional listing arguments are separate. The large
  constant size query fell from ten allocations to zero;
  TestSizeQueriesReuseAssemblers now requires zero allocations.
- [x] The arm64, riscv64, loong64 and ppc64 baseline targets build register
  names by string concatenation in every report; the 386 target now uses
  constant names for XMM0–7 (`compile/baseline_*target.go`, `registerName`).
  Fixed: all four targets use shared constant register-name tables; both tiers'
  reports and listings match the pre-change snapshots.
- [x] The vector legalizer's pooled output buffer is capped at
  `scratchBufferLimit` (4 MiB), so `sha256` and `vectors` programs, which
  are larger, still grow their output from `len(source)` on every
  compile. The pool is also outside the scratch budget's accounting
  (`compile/vector_legalize.go`). A cheap upper bound on the output size
  would remove the growth for every size.
  Fixed: reserve owned output from a bounded operation count, including lazy
  extraction, packing, scalar memory expansion, Vars and stack zeroing. Removed
  the separate global buffer pool. Tests check no buffer growth across all six
  targets; scalar SHA-256 allocations fell from 62.6 to 15.1 MB/compile in the
  isolated capacity benchmark. Conservative excess capacity is compacted.
- [x] When a control lowering is repeated because preserved registers were
  written but not saved, native and text kinds with a literal pool still
  build and throw away the first pass's physical program
  (`compile/emitter_control.go`, `unsavedPreservedWrites`). The early
  check covers every other case. Rare.
  Fixed: check resolved writes before allocating owned output even with a
  pending pool, retaining the final check for writes exposed by pool finishing.
- [x] The packed physical program keeps PC and Slot at full width (64 bytes
  per instruction). Inline 32-bit fields with wide values in the side table
  would give 56 bytes (`compile/physical_code.go`). Control-fragment bodies
  still use the located form.
  Fixed: signed 32-bit inline PCs/slots with full-width side-table outliers;
  56 bytes on 64-bit hosts and 52 on 32-bit hosts. Round-trip, mutation,
  layout-transition and scratch-poison tests cover preservation of wide values.

### 386 code and cross-compilation

- [x] Cross-compiling for 386 from a 64-bit host: `ParamNative` and
  `ConstNative` used the host's width, so a cross-compiled 386 `CallC`
  failed with "unsupported register words" (`compile/validate_386_target.go`;
  reported by flag386, 2026-10-31). Check whether it still reproduces, and
  fix it if so.
  Fixed: selection narrows a two-word call address to the target's low word;
  native values retain their declared process width. TestCross386CallNativeTarget
  covers constant/parameter addresses, control flow and both tiers. Removed the
  positive-case exclusion in TestStackNoUseCallsIndependentOfControlFlow.
- [x] 386 online allocation still spills a borrowed byte register around an
  8-bit store when no byte register is free: the allocator has no
  occupancy query for byte registers (bytereg386, 2026-11-01).
  Reviewed: this limitation is confined to the stopped experimental
  NYANJIT_INTERNAL_ONLINE_ALLOCATION=1 port. The default direct path already
  uses free byte registers; its preference/store tests pass natively and under
  QEMU 386. Close this inactive-port follow-up under the existing stop decision;
  no allocator or public API change was made.
- [x] 386 64-bit overflow checks with `StackNoUse` keep the computed form
  instead of reusing the pair's flags (flag386, 2026-10-31).
  Fixed: a proven flag-only paired trial may use workspace under StackNoUse;
  propagate reserved slots and retain ordinary workspace accounting. Removed
  the platform-only test exclusion; 64-bit ADD/SUB overflow now executes
  against exact signed arithmetic under QEMU 386, with both tiers and both
  predicate representations covered.
- [x] Duplicate narrowings on other targets, found while removing 386's
  double masks: amd64 SETcc followed by MOVZX of the same value (26 of 36
  sampled lines), ppc64le 588 redundant rotations, loong64 18, riscv64 6
  (flagcost386, 2026-11-01).
  Fixed: the optimized emitter recognizes complete zero-extending expansions,
  native 32-bit writes and masked POWER rotates. SETcc keeps its required
  MOVZX; an additional mask is removed. Alias word-width sign/carry/overflow
  facts when skipping word masks. In 62,208 frozen target/tier/stack outcomes,
  529 changed and none grew; all baseline outputs and acceptance are unchanged.
- [x] jitbench's kernels are 64-bit, so 386 compiles them as register pairs
  and its cross-compile numbers are not comparable with amd64's. 32-bit
  variants of the kernels would give a fair 386 comparison.
  Fixed: BITS=32 selects 32-bit integer parameters, results and state in all
  four engines; .i32 rows stay separate in summaries. The FP polynomial keeps
  binary64 arithmetic. All seven kernels agree across both NyanJIT tiers,
  sljit, Cranelift speed/fast and TPDE alloca/SSA. Native and QEMU 386
  differential tests pass; default 64-bit NyanJIT IR/listings/reports match.

### Encoder API gaps

- [x] *API approved (2026-11-06).* arm64 LSE atomics are encoded and tested but cannot be
  selected without a CPU-aware assembler. Proposed: arm64
  `ByteAssembler`/`TextAssembler.WithCPU(abi.ResolvedCPU)` and
  `PhysicalSizeWithCPU(ins, stack, profile, goHomes)`, mirroring amd64 and
  riscv64 (atomic agent, 2026-10-30).
  Fixed: approved profile methods and sizing helper drive both tiers, including
  reused baseline encoders and text validators. Elision and loop fusion now
  distinguish a flag-preserving LSE CAS from the exclusive CAS overwrite;
  unit/native regressions fail before these guards. All baseline-profile
  frozen outcomes remain unchanged; public-profile and native atomic matrices pass.
- [x] *API approved (2026-11-06).* ppc64le `OpReverseBytes` uses the POWER8
  sequence on every CPU. POWER10's `brd`/`brw`/`brh` would need exported ppc64
  opcodes (cmp agent, 2026-10-30).
  Fixed: approved Brd/Brw/Brh opcodes and CPU-aware selection serve both tiers.
  Narrow reversals mask the upper lanes for zero extension; flags are preserved.
  LLVM goldens, both-tier POWER10 QEMU execution and Go 1.26/1.27 checks pass.
  All 62,208 frozen baseline outcomes remain unchanged.

## Older follow-ups recovered from session records (2026-11-05)

Found while backfilling [.agents/docs/JOURNAL.md](.agents/docs/JOURNAL.md)
from `docs/`, the dated directories under `.agents-workspace/tmp/` and the
Codex session records. Each was left open at the time and has no entry
elsewhere in this file. Re-check each against the current tree before
acting on it.

- [x] **Raw-assembler contract for register 31 and R0** (2026-10-18 wrap-up,
  B1/B2): arm64 raw register 31 renders as X31/W31 in text listings but
  encodes SP or WZR, and a ppc64 base of R0 means a literal zero. Decide
  whether the encoders reject these or the forms document them.
  Reviewed: arm64/FORMS.md already specifies SP/XZR by instruction field and
  excludes 31 from allocation; ppc64/FORMS.md specifies literal-zero RA=R0.
  Existing documented-form and encoder size/encoding checks pass.
- [x] Constant Go call targets through `Select`, or through a mutable Var,
  are still rejected (2026-10-18 audit report). Only fixed ordinary Go
  functions are callable.
  Fixed: both tiers prove finite sets through Select, native casts, and scalar
  Var initializers/all assignments, including captures and loops. Every candidate
  still passes Bind-time entry validation; dynamic/generated targets remain
  rejected. Tests execute choices, bad bindings and stack growth on all six
  targets (five under QEMU).
- [x] Predicate DAGs still lower node by node. F5 only added the 16,384
  expanded-node budget, and shared-node lowering was deferred as a future
  optimization.
  The bounded in-lowering planner added on 2026-11-06 moved to optional
  `opt.SharedPredicates` on 2026-11-07. Compilation expands shared subtrees
  node by node by default; callers explicitly apply the pass before compiling.
  The pass has an input-proportional work bound without the compiler's old
  64-step ceiling. The expanded-node acceptance budget is unchanged.
- [x] Sibling scopes do not share spill slots: every declared Var word keeps
  a fixed slot ([scope architecture](.agents/docs/ARCHITECTURE.md#scopes-and-variable-homes)). Reuse was rejected in
  round 6 because it changes allocation, lifetimes and listing offsets.
  Reopened and investigated on 2026-11-07 with the user-requested two-stage
  scope-relative layout experiment. The optimized prototype passed targeted
  execution, but 38 LoongArch configurations removed R19/R20 clobbers from
  reports, beyond the permitted spill/frame-size-only changes. Stage 1 was
  restored to the starting tree; stage 2 was not attempted. No slot sharing
  landed. See the [experiment record](.agents/docs/JOURNAL.md#2026-11-07--scope-relative-var-slots-stage-1-rejected-by-report-gate)
  and `.agents-workspace/tmp/scope-slots-20261107/report.txt`.
  Retried on 2026-11-08 with address-expansion clobber removal allowed. The
  broad differential and timing confirmations passed, but a valid reversed-Var-ID
  sibling program grew code on RISC-V (18,024 -> 18,228 bytes) and LoongArch
  (16,080 -> 16,304), despite smaller frames. Stage 1 was rolled back under the
  no-code-growth gate; stage 2 was not started. No slot sharing is retained.
  See `.agents-workspace/tmp/scope-slots-20261108/report.txt`.
  The third trial used optimized-tier hotness ordering. It stopped on the
  permutation gate: swapping two equally hot, memory-homed root Vars changes
  actual instruction offsets and encoded bytes on all six targets/both stack
  practices. The required Var-ID tie-break changes those Vars' relative order.
  Main Go sources remain identical to the starting snapshot; the prototype and
  counterexamples are in `.agents-workspace/tmp/scope-slots-hot-20261108/`.
  Landed for the optimized tier on 2026-11-10: a two-class ancestor-first layout
  shares sibling storage and 4,100 sibling Vars compile and run on every target
  (`.agents-workspace/tmp/scope-slots-anc-20261109/report.txt`).
- [ ] Share sibling Var storage in the baseline tier. It still reserves every
  declared Var word; stage 2 of the scope-slot plan was never started.
- [x] Decide whether the ancestor-first slot layout needs a mitigation for hot
  child Vars behind many memory-backed ancestors. Accepted without one by the user
  on 2026-11-10. The 300-root reversed fixture
  grows RISC-V code 17,968 -> 18,628 bytes and LoongArch 16,024 -> 16,520 against
  the ID-order layout (the hotness-ordered candidate reached 17,368 and 15,424).
  Per-target totals fall and the 1,119,532-row audit has one growing row (+8).
- [x] Consider a legacy-layout fallback for out-of-region-preorder Var IDs.
  Rejected by the user on 2026-11-08 in favor of optimized-tier hotness ordering
  and aggregate resource gates; baseline sharing remains deferred.
- [x] Resolve the hotness-layout tie policy against Var-ID permutation
  invariance. On 2026-11-08 the user approved program-position ties and counting
  only ID sensitivity added beyond before. The retry adds no renaming failures
  in 216 focused permutation pairs and passes its full resource comparison, but
  stops on the 1% compile-time gate: baseline 386 sha256-simd is 1.93% slower in
  four balanced confirmation pairs. No Go change lands. Prototype and evidence:
  `.agents-workspace/tmp/scope-slots-hot2-20261108/report.txt`.
- [ ] Investigate pre-existing Var-ID sensitivity separately: fixed ID-ordered
  slots, register-home assignment from ID-ordered local banks, and capture/home
  initialization order. The hot2 corpus has 214 already-differing pairs out of
  216; the prototype leaves 156 differing, adding none. Home-plan evidence shows
  58-94 semantic register-home changes on the five 64-bit targets under reversal.
- [x] Resolve the compile-time gate before another sibling-slot trial. The hot2
  resource/renaming checks pass, but the confirmed baseline 386 sha256-simd timing
  was 4.585 -> 4.674 ms. The hot3 round clears that row with 12 balanced pairs;
  coverage excludes the changed functions from every flagged baseline path and
  relocated hot-function encodings match. Its complete first pass leaves two
  optimized arm64 failures (loops +2.13%, many-vars +4.10%). Fusing score/position
  scans, avoiding control-step copies, extracting slot setup and skipping empty
  home planning clear those two (+0.93%, -0.57%), but amd64 optimized deep-scopes
  then measures 3.452 -> 3.494 ms (+1.22%) in 12 pairs. The slot routines do not
  run there; the modified caller guard does, so the stated placement exception
  does not apply even though all 41 compared hot functions match and allocations
  fall from 6,049 to 6,048. The cause of that remaining timing difference is not
  established. The round stops with main Go sources unchanged and the full gates
  unreached. Do not silently waive the per-row 1% gate. Evidence and prototypes:
  `.agents-workspace/tmp/scope-slots-hot3-20261108/report.txt`.
  The 2026-11-09 review found that +1.22% non-reproducing (all 35 rows clear on
  P4) but found new rejections from frame growth and a quadratic first-fit
  search. Round 5 (v6) fixes both: memory-backed homes are placed before
  register-only homes, managed C calls are classified by their Go bridge
  effects, and the search uses merged ranges and descendant-leaf intervals.
  Its private audit has no new rejection and no StackBytes growth on 1,119,532
  records. It still fails two gates: loop rows that execute the layout are
  1.0-2.1% slower over 40 pairs (amd64/arm64/loong64/riscv64 opt loops, amd64
  opt nested-loops, loong64 opt calls, 386 opt outer-values-threaded), and
  promotion-off sibling programs exceed +5% Lower time. Main Go sources are
  unchanged; candidate and evidence:
  `.agents-workspace/tmp/scope-slots-hot4-20261109/report.txt`. Needs a user
  decision on the gate or the scheme before another trial.
  Feasibility (2026-11-09, `scope-slots-hot4-20261109/feasibility/`): a skip
  precheck is lossy (22% of shrinking non-sib functions, 120 of 718 new
  Plat128 acceptances); a two-class ancestor-first O(V+S) layout keeps 99.3%
  of v6's frame reduction with identical code bytes, plus gating the planner
  bookkeeping on an up-front sibling check. The override-map rewrite is the
  largest remaining cost; removing it means changing `machine.HomePlan.Lookup`
  behaviour (user approval). loong64 calls does not run the new code.
  Closed on 2026-11-10 by the two-class ancestor-first layout: no row where the
  new code runs exceeds 1% over 40 pairs. Two baseline rows do (386 vectors
  1.0143, POWER tiny 1.0113); the new code does not run there, their hot
  functions match byte for byte and padding brings them to 0.9997 and 1.0022.
- [ ] One POWER literal base per function would replace the repeated
  six-instruction PC acquisition before each literal load. It is deferred
  because the base would have to take part in allocation, survive calls and
  keep the managed frame's LR guarantees ([literal architecture](.agents/docs/ARCHITECTURE.md#literal-pools-and-reach)).
- [ ] Instruction-cache publication is unverified on real POWER and
  LoongArch hardware: every run so far was under QEMU, and no hardware is
  available ([target validation archive](.agents/docs/ARCHITECTURE.md#target-validation-records)).
- [ ] A LoongArch `runtime.Pinner` leak panic was seen once in a varfuzz run
  under QEMU and never reproduced ([LoongArch record](.agents/docs/ARCHITECTURE.md#loongarch-validation-record)).
- [x] The [archived POWER roadmap](.agents/docs/ARCHITECTURE.md#power-validation-record) lists requirements as pending or in
  progress (managed-stacks, abi-shapes, foreign-callbacks,
  memory-and-allocation, far-branches, openbsd-port, aix-port). Later work
  (narrow memory, float passing) may have completed some, so the file may be
  stale.
  Rechecked: the archive explicitly preserves historical statuses. Native
  narrow memory and scalar FP passing exist, while C allocation still uses
  r3-r10. The broader managed-stack, aggregate/variadic ABI, callback, branch
  and OS-port requirements need individual acceptance; do not mark the whole
  roadmap complete from the later scalar/encoding work. The requested status
  audit is complete; this closure records that review, without claiming that
  every archived target requirement has been implemented. The open
  requirements are tracked again under "POWER target requirements" below.
- [x] Rounds 11-13 ended with stale `Stream`-handle reuse open. The
  2026-11-04 stream regrowth and history fixes may have settled it; check
  before closing.
  Reviewed: Workspace Reset/Rewind/Release invalidate leases by contract;
  newMachineEmitterIn rebinds the stream for every emitter lease, and fragments
  copy their instructions before reuse. Scratch ownership, retry, recurring
  demand and concurrent-lowering tests pass normally and under scratch poison.
  No live compiler handle crossing a lease boundary was found; regrowth alone
  was not treated as evidence of correctness.


## Scheduling and prologue follow-ups recovered during consolidation (2026-11-05)

- [x] **Investigate pressure-aware DAG scheduling before replacing the current schedule.**
  The 2026-10-26 allocation balance study rejected a creation-order schedule:
  it reduced `chain` spills from 170 to 2 but raised `pressure` from zero to
  about 4,000. A pressure-aware list scheduler was identified as the needed
  direction. Re-check the current selector before implementation; this is
  not a request to resume the separately stopped online-allocation port.
  Evidence: JOURNAL.md, "Allocations down 42–99%, and a frozen corpus that
  had stopped meaning anything"; `compile/` selection/scheduling.
  Investigated: current selection preserves effect/scope ordering, folding and
  a dependency-first worklist. In 31,176 frozen target/stack outcomes, a
  tree-pressure prototype added 180 spill instructions and grew 37 bodies;
  restricting it to closed trees changed nothing. Retain the existing schedule.
  These results reject the tested heuristics, not every possible DAG scheduler;
  a replacement would need shared-use frontiers, register groups, fixed-register
  constraints, folding and effect/scope boundaries in its pressure model.
- [ ] **Resolve the RISC-V/LoongArch C-thread prologue signal-window decision.**
  The 2026-10-30 baseline-parity work changed `FrameEnter` to store RA below
  SP before moving SP, matching Go's riscv64 prologue. It changed 1,722
  snapshot entries and explicitly left the one-instruction signal window for
  C-ABI frames on C threads to the user. Check the current prologues and
  document or propose the intended contract before changing their order.
  Evidence: JOURNAL.md, "Baseline parity items, and an entry-block loop that
  crashed"; `backend/target/riscv64/`, `backend/target/loong64/`.

## POWER target requirements (2026-11-07)

Requirements the [archived POWER roadmap](.agents/docs/ARCHITECTURE.md#power-validation-record)
left pending or in progress at its last validation (2026-10-13). The 2026-11-06
sweep closed the roadmap audit without implementing them; the user asked for
them to be tracked here again. Each needs its own acceptance. Re-check the
current tree before starting one: later work may have completed parts.

- [x] **managed-stacks:** split checks and frames beyond 640 bytes.
  Verified recursion, GC, panic unwinding, spill layout, area bridges
  and caller pointers under QEMU POWER8 and POWER10. (2026-12-14)
- [ ] **managed-stacks:** pointer maps for generated frames and their
  runtime compatibility. The current contract requires pointer-free
  generated frames even when callers retain Go pointers (docs/ir.md).
- [ ] **abi-shapes:** native aggregate, variadic and stack arguments, wider
  call results, and twelve Go entry arguments. Scalar FP passing exists
  (2026-11-06 recheck).
- [ ] **foreign-callbacks:** native FP and aggregate callback signatures.
  Callbacks on C-created threads work when real cgo supplies TLS and runtime
  attachment (e2e/ppc64cgo).
- [ ] **memory-and-allocation:** better addressing and C callee-saved
  allocation; C allocation still uses r3-r10. Native narrow loads and stores
  exist (2026-11-06 recheck).
- [ ] **far-branches:** flag-preserving branches beyond the direct branch range.
- [ ] **openbsd-port:** OpenBSD/ppc64 implementation and VM acceptance.
- [ ] **aix-port:** AIX/ppc64 implementation and execution acceptance.

## Register views and overlays (2026-11-07)

- [x] Implement the [register views and overlays plan](.agents/docs/ARCHITECTURE.md#register-views-and-overlays-plan):
  one field-aware table per target for validation and listing names, covering
  aliased register files (ppc64 FPR/VSR/VR, LoongArch f/vr/xr, arm64 S/D/Q/V)
  and overlaid registers (arm64 31, ppc64 r0 in RA fields, x86 byte codes
  4-7). This supersedes the 2026-11-06 closure of the raw-assembler register
  31/R0 entry, which kept `X31` in arm64 listings. The plan's behavior changes
  were approved on 2026-11-07. Implemented and accepted on 2026-11-07.
- [x] Complete the register-view plan's no-workload-over-1% compile-time gate.
  The 210-case sweep's outliers were rechecked in balanced independent
  processes; the five remaining short-run exceptions and two controls pass
  six two-second pairs per case on a quiet CPU5. The maximum accepted median
  ratio is 1.0087 (0.87% slower), loong64/base/scopes.
  See the [implementation and acceptance record](.agents/docs/JOURNAL.md#2026-11-07--register-views-and-overlays-implementation)
  and `.agents-workspace/tmp/register-views-20261107/report.txt` for all
  samples, recheck provenance, profiles and commands. Independent review
  later accepted two narrow binary-layout exceptions: amd64 baseline
  outer-values (+1.0-1.1%) and loong64 baseline tiny (+1.0-1.3%). The changed
  target code was faster; extra time was in unchanged compile functions.

## Review follow-ups (2026-11-07)

Acceptance and measurements: [JOURNAL.md](.agents/docs/JOURNAL.md#2026-11-07--review-follow-ups-final-performance-and-acceptance).

- [x] Clear stale predicate facts after 386 paired comparisons; cover And/Or/Not/Carry.
- [x] Keep loong64/riscv64 atomic fixed registers out of baseline Var homes.
- [x] Separate predicate traversal scratch from lazy dominator construction.
- [x] Bound predicate-planning trials by input size and a 64-step ceiling; reuse and decay scratch maps. Superseded later on 2026-11-07 by the optional `opt.SharedPredicates` pass, whose work bound has no fixed ceiling.
- [x] Restrict fast-fragment reserved slots to 386 NoUse pair trials.
- [x] Preserve managed 386 C callees until bridge rewriting, retaining direct Go/native-call narrowing and documented low-32-bit address semantics.
- [x] Cache arm64 baseline CPU selection per engine lease and keep it off sizing queries.
- [x] Remove the no-CallGo Template allocation and measure optimized arm64 costs against HEAD.
- [x] Avoid full facts in the amd64 mask callback; remove unused stackvm callbacks and formatting churn.
- [x] Correct AppendMeasured performance history, skip the invisible JIT spin lock under race, and handle Pressure(1).
- [x] Resolve the arm64 tiny setup-cost follow-up. Reusing the validated
  target CPU contract brings optimized/baseline tiny to 0.9825x/1.0024x HEAD
  in the followups2 ten-process alternating/reversed comparison. Remaining
  amd64 costs are listed under Register-view review follow-ups 2 below.

## Optional IR passes (2026-11-07)

- [x] Move the shared-predicate decision-graph planner out of `compile` into
  the new optional pass layer `opt` (`opt.Pass`, `opt.Pipeline`,
  `opt.SharedPredicates`; API approved 2026-11-07). `compile` goes back to
  node-by-node predicate lowering by default; the planner's in-compile
  64-step cap disappears. Handoff:
  `.agents-workspace/tmp/opt-pipeline-20261107/handoff.md`.

- [ ] Reduce value-transfer overhead for optional shared-predicate decision blocks.
  The 2026-11-07 pass meets the aggregate code-size gate (largest increase
  versus uncapped in-lowering planning: optimized 386 +1.174%), but its
  transformed 386 subset grows 26.3%. Feature seed 2611070144 at C/Plat grows
  from 4,964 to 41,056 bytes and from a 400-byte to a 2,464-byte frame, with
  5,136 additional moves. Investigate threading live values through empty
  decision blocks more cheaply while preserving default compiler output.
  Evidence: `.agents-workspace/tmp/opt-pipeline-20261107/size-examples/` and
  [the optional-pass reference](docs/opt.md).

- [x] Independently review the optional-pass handoff's default compile-time
  acceptance gap. The 2026-11-08 review attributes the residual timing to
  object-field offsets and code placement, with optimized compilation
  slightly faster. Padding the trial to the earlier struct sizes reduces
  31 rows over +1% to 8 (geomeans 0.996-1.004); hot code differs only in
  field offsets. PPC baseline calls (+1.1%) is placement; LoongArch optimized
  outer-values-threaded (+1.0%) is within noise. Accepted; no padding added.
  Original raw measurements remain under
  `.agents-workspace/tmp/opt-pipeline-20261107/`; the independent evidence is
  under `.agents-workspace/tmp/review-opt-20261107/perf/`.

## Register-view review follow-ups 2 (2026-11-07)

- [x] Reuse the validated CPU contract throughout lowering, including arm64
  emitter/assembler setup and baseline reporting; verify unchanged output
  and the arm64 tiny compile-time gate against HEAD a1fb01f.
- [x] Reject mixed SP/ZR operands in arm64 zero-count, select, saturating
  shift, all-ones division and flag-preserving decrement forms. Cover byte,
  text and size queries and document rejected forms.
- [x] Complete the review's documentation, register-table and naming cleanup.
- [x] Investigate narrower paired-predicate flag invalidation. The emitted
  i386 comparisons overwrite every tracked Sign/Zero/Carry fact, so a
  modified-mask invalidation preserves nothing additional; retain the
  conservative fix. Path-sensitive replacement facts are a different change.
- [ ] Isolate remaining pre-existing compiler costs relative to HEAD:
  amd64 optimized many-vars (about +4%); arm64 baseline loops,
  deep-scope-loops and nested-loops (+1.0-1.6%); amd64 optimized chain and
  pressure (about +1%). These review measurements predate this follow-up
  and are separate from the optional-pass round's default timing gate.
- [ ] Obtain user approval before making POWER literal-zero RA listing
  operands consistent: isel/ldx/ldbrx currently spell them `r0`, while
  dcbt/ldarx spell them `0`. This follow-up changes no POWER spelling.
- [x] Isolated the 386 software libm fma mismatch to x87 precision.
  TestBaselineFloatLibm selects extended precision on a locked thread
  and restores the saved environment. Both tiers retain exact result
  checks on qemu32 with and without SSE3 and on max. (2026-12-14)
- [x] Differential execution harnesses compare memory modulo NaN payload and
  sign (docs/ir.md). The review's 764 random memory differences
  were all NaN-derived, pre-existing and identical on every reviewed tree.

## Opt review follow-ups 3 (2026-11-08)

- [x] Expand the optional-pass caveats and fallback advice: rewritten IR can
  grow optimized code and frames, hit the callable-frame or allocation limit,
  and need more registers even where the original compiled. Verify the 386
  allocation repro reports ErrBackendLimit on a native-width 386 builder.
- [x] Reject ARM ORR/EOR immediate SP destinations through byte/text/size
  paths, name the overlaid register separately from the register count, and
  document rejected forms.
- [x] Replace the PPC reservation encoder's per-instruction map with a switch
  and fast-path canonical baseline register names while preserving aliases.
- [x] Reuse per-Run predicate-planning scratch; avoid planner maps for trees
  without sharing and an extra clone of built-in pass output. Detach rewritten
  edge argument arrays and strengthen ownership/error/import-layer checks.
- [ ] Decide whether to adopt the pass-through home-sharing design after the
  scratch-only investigation. No threading, coalescing or edge-copy codegen
  change is included in this round. Evidence and constraints are in
  `.agents-workspace/tmp/review-opt-20261107/followups3/report.txt`.
- [x] Add shared-predicates to `workload.All()` and measure the optional
  pipeline and compilation of the original and rewritten programs separately
  in `BenchmarkPrepare`.

## Review follow-ups 4 (2026-11-08)

- [x] Shed oversized optional predicate-planner maps between large and small
  trials; preserve ordinary same-size map reuse and pass output.
- [x] Scan no-op pass control steps by pointer and set up planning scratch only
  for a compound branch candidate. Reject typed nil passes with an indexed error.
- [x] Remove the PPC Record encoder's conditional defer. Measure FP construction
  and canonical register-parser candidates separately; retain neither because
  the ablations show no clear benefit. Preserve both candidates in the work dir.
- [x] Correct optional-pass allocation-limit wording and wrapping, move the planner
  comment/remove its test-only wrapper, name remaining ARM overlaid-register uses,
  and add the differential-execution checkbox.
- [x] Resolve ARM BranchZero/BranchBit target-alignment size/assembly agreement.
  Size queries currently accept misaligned target PCs rejected by byte assembly.
  An unconditional Imm alignment check also rejects valid pre-layout label IDs;
  distinguish query phases before adding address validation. A discarded probe
  and its native test failures are in the followups4 work dir.
  PhysicalSize checks final arm64 branch alignment. The compiler sizes unresolved labels with an aligned placeholder.
- [ ] Profile later PPC costs: optimized physicalNames string-map lookups in
  allocateAndEmitMode (review: 9.7% of opt/calls), FP/special clobber queries,
  verifySelectedProgram (9.6% flat on opt/fp), and cachedCallEffect access
  (3.3% of baseline/calls). The follow-ups 4 review's later baseline profiles
  put ppc64EncodeOp at 19%, ppc64.Encode at 13% and ppcOut.emit at 9% on
  base/fp; baselineEngine.call at 13%, ppc64.Encode at 11% and
  ppc64BaselineArch.register at 7% on base/calls. Keep emitted bytes/reports
  unchanged when investigating both tiers.
- [ ] Investigate a cheap numeric call-register path for PPC baseline calls.
  The follow-ups 4 parser split still parses names and measures within noise;
  avoid adding a cross-target effect/cache protocol without evidence of a win.

## Review follow-ups 5 (2026-11-08)

- [x] Preserve predicate scratch-map allocation peaks across smaller trials and
  keep the expanded-node work budget unchanged. The follow-ups 5 distinct-node
  predictor for memo/unique was superseded in follow-ups 6: BDD work can require
  much larger maps, so their own last use, capped by proven next-trial work
  bounds, supplies the next reuse estimate.
  DAG and gradual-shrink regressions cover the replacement policy.
- [x] Rewrap the optional-pass reference and planner/pipeline comments; record
  the review's PPC encoder layout case and later PPC profile percentages.
- [x] Verify unchanged pass IR and compiler listings/reports, unchanged exports,
  and native Go 1.26/1.27, scratch-poison, race, vet and QEMU opt gates.
- [x] Settle the follow-ups 5 diamond120 timing reading. The independent review
  measured W1/W0 at 0.9991-1.0040 over 16-20 quiet-host pairs and bounds the
  changed instructions' cost at 0.05%; it attributes the earlier +0.36-0.72%
  reading to placement/noise and requires no diamond120 code change. The
  prescribed predictor's newly discovered repeated-predicate churn is addressed
  in follow-ups 6. The original raw measurements remain in
  `.agents-workspace/tmp/review-fu4-20261108/followups5/report.txt`; review evidence
  is under `.agents-workspace/tmp/review-fu5-20261108/`.

## Review follow-ups 6 (2026-11-09)

- [x] Stop memo/unique-map churn on repeated budget-exhausting predicates.
  Reuse their previous usage, bounded by the next trial's work allowance and
  initial leaves. The cap also avoids an extra large-table clear for small
  bounded trials; the expanded-node planning allowance is unchanged.
- [x] Remove padding from the private memo key by keeping its kind at word
  size. The key still occupies three words; Go hashes it in one block instead
  of generating two hash calls. IR kinds and public signatures are unchanged.
- [x] Test exhausted-trial allocations and steady map identity, the two-small-
  trial retention window, early shedding under a small work budget, and both
  seen-map mark resets after copying. Both requested mark-reset mutants fail.
- [x] Reflow the Pipeline comment and document resetPredicateMap's purpose,
  threshold and need parameter; record the review's diamond120 disposition.
- [x] Verify unchanged exported API, pass output and compiler listing/report
  records, native Go 1.26/1.27 normal/workspace-off/poison/race/vet gates, and
  twelve QEMU opt runs including POWER8 and POWER10.
- [x] Check predicate presence/kind before branch metadata when scanning pass
  candidates; keep the no-control path small in a separate private method.
  Candidate selection, transformations and exported signatures are unchanged.
- [x] Complete the 58-comparison quiet-CPU5 timing sweep and all required
  20-pair confirmations. Raw attempts, intervals and rejected alternatives are
  in `.agents-workspace/tmp/review-fu5-20261108/followups6/report.txt`.
- [x] Resolve `BenchmarkZZOptPass/wl-sha256-scalar` timing: 1.010531x W1 in 40 pairs
  (paired-bootstrap 95%: 1.009144-1.011509); the strict gate remains open.
  Independent review (2026-11-09): 1.0079x over three 20-pair blocks; the
  nil-control path runs only `Pipeline.Run` and `SharedPredicates.Run`, the
  same 19 instructions on both sides. `SharedPredicates.Run` moved 16 bytes
  and the benchmark closure 144 bytes. Padding either back brings the
  unchanged source to 1.0000x (40 pairs each), so this is code placement.
  The user accepted it as placement on 2026-11-09; closed.
- [x] Reuse BDD maps across one small trial if the work and leaf
  bounds permit. Two small trials drop oversized maps. On alternating
  self-DAG 12 and chain 300, allocations fell from 53 to 16 per pair.
  See JOURNAL for other mixes and regressions. (2026-12-14)
- [x] No test covers the `len(leaves)` term of the unique-map cap: the mutants
  `uniqueNeed = limit` and a cap of `limit` alone pass `go test ./opt`.
  TestPredicateUniqueLeafBudget detects both mutations.
- [x] Release node buffers above 2,048 entries after two consecutive
  trials using less than a quarter of capacity. (2026-12-14)
- [x] `opt/shared_predicates.go:50`: `stepsPerNode < 0` in `run` cannot be
  reached because `Run` rejects negative values; drop it.
  Removed the duplicate guard. Run still rejects negative work budgets.
- [x] Recheck the review's bdd1 cost against W0: 0.893852x; the earlier +0.94%
  does not persist with the final planner and scanner.

## Requests from the wao front end (2026-11-09)

- [x] Emit `ContextExternal` units for a non-host architecture and CPU profile.
  Done 2026-11-10: external units encode for any target and profile in both
  tiers, `Bind` still refuses them, and they embed the 4/π table
  (`machine.OpLiteralAddress`); 592,800 cross-emitted rows on six hosts,
  386 included, equal each target's own output (JOURNAL 2026-11-10).
- [ ] ppc64le POWER10: form `OpLiteralAddress` with `PADDI` (R=1) instead of the
  24-byte BCL/MFLR sequence every level uses now, once code placement
  guarantees that a prefixed instruction never crosses a 64-byte boundary
  (hardened entries and `LinkAt` bases are only 16-byte aligned).
- [x] `TestVariableSlotsWarmSortAndCalls` panics on 386 (QEMU) with
  `ErrInvalidFunction` from `slotCallProgram`, already at 4284df3: the test
  builds its call program for a 64-bit host. Found by the cross-emission
  round's QEMU gates; the rest of that shard passes without it.
  Fixed 2026-11-10: `slotCallProgram` now builds the call target with
  `builder.NativeBits`; the slot tests pass on 386 under QEMU.
- [ ] Decide and build apartments: a compiler-owned interface for generated
  functions that call each other, with bodies placed by their dependencies
  (calls, tail calls, address-taken functions). Design and open questions:
  [apartments-design.md](.agents/docs/apartments-design.md). Section 3's API is
  approved; order is slot-layout round 6, cross-emission, then step 1.
- [x] Add `OpOnesCount`: inline lowering (phase 1) and native forms (phase 2,
  option B, 13 more identifiers) in both tiers on all six targets; verified
  2026-11-10 (12.6M inputs against `irinterp` on ba510e5, 7.0M on the port onto
  c166eda; API exactly 4 + 13).
- [ ] OnesCount follow-ups:
  - 386: `i386.PhysicalSize` has no CPU input. It reports 0 for CPU-gated forms
    (now POPCNT); compile sizes them with a constant checked against a profiled
    assembler. Consider a CPU-aware size function (needs API approval) if more 386
    forms become CPU-gated.
  - Native OnesCount on amd64, 386, riscv64 and ppc64 does not let the destination
    reuse the source (`CanReuse`), so one MOV may follow the count (amd64 baseline:
    `popcnt RCX, RDI; mov RAX, RCX`). `amd64Target.CanReuse` and
    `i386Target.CanReuse` are compile-side wrappers and can allow reuse for
    `Arithmetic == OpOnesCount` without an exported change; riscv64 and ppc64 can get
    the same kind of wrapper.
  - POPCNT's false output dependency (Intel Sandy Bridge to Coffee Lake): consider
    `xor d, d` when d != s if profiling shows it matters.
  - arm64 FEAT_CSSC scalar CNT needs a "cssc" CPU extension name (API/profile
    decision).
  - The optimized 386 64-bit count with popcnt reloads its parameters and keeps a
    dead `mov ECX, 0` before the two POPCNTs (pair-splitting code; correct).
  - The 386 baseline lists XMM0-XMM3 (XMM4 for a 64-bit LeadingZeros) in
    `ClobberedFPRegisters` for every function, more than its code writes;
    `TestOnesCountFPClobbersAgreeAcrossTiers` drops them before comparing.
  - The out-of-tree frozen listing corpus needs an Op >= 54 remap before replay.
  - `TestVariableSlotsSortScaling` (wall-clock) failed once in the poison build
    while sharing cores with other tests; passed three times alone. Make it robust
    to load (for example compare allocation or operation counts, or retry).
- [x] Fix a compare-fused select with FP-resident operands in the optimized tier:
  `Lower` succeeds, then `Listing` and `Template` fail on arm64, amd64, ppc64le and
  32-bit 386 selects. `assignFloatResidency` (`compile/fp_residency.go`) rewrites a
  select's `A`/`B`/`C` but not the `Args` a fused select reads. Fixed in
  `compile/fp_residency.go`, with `TestFPResidencySelectOnCompare` and irconform
  `float/select-compare-*` cases, which fail without the fix. Native gates pass
  (root, backend, poison, race, vet); QEMU execution has not been run for it.
- [x] `variableSlotMemory` allocated one 128-byte buffer per call op. Fixed with a
  fixed `callWords` array in `homeBuffers`; `TestVariableSlotsWarmSortAndCalls` covers
  it. `Lower` on sibling programs with one C call per scope and promotion off is
  still +2.2 to +2.8% (was +2.7 to +3.5%), inside the +5% scaling limit; promotion
  on is unchanged. The remainder is the classification work itself (see the
  2026-11-10 JOURNAL entry).
- [x] Scaling test for the per-scope sort in `layoutVariableSlots`:
  `TestVariableSlotsSortScaling`. Only renumbered IR reaches the sort.
- [ ] `ir.ProgramBuilder` cannot declare `StackAreas`, so an SSA front end has to
  clone a sealed program, patch `OpStackAddress` in and seal it again (reported by
  wao, which does this for its stack-limit check; not requested yet).
- [x] Check f64 `FTrunc` and `FRoundToEven` on a signalling NaN. From reading
  `builder/math_functions.go`, not run: both return it through integer
  operations, so it stays signalling, which Wasm does not allow.
  Confirmed for both functions and FRound. The rounding recipes now quiet signaling NaNs.
- [ ] Performance findings from wao (2026-11-10; arm64, optimized tier, C ABI,
  `ContextExternal`; wao is 1.5-1.6x slower than wazero on Emscripten C benchmarks).
  IR and hot-loop disassembly: `.agents-workspace/tmp/wao-perf-20261110/`. Most
  costly first:
  1. Loop-head register rotation. With about 15 live values, a Branch whose cold arm
     leaves the loop gets a one-step rotation of 14 registers on both edges (a cycle
     through a scratch register), plus a reverse rotation before the compare: about
     30 moves per iteration. The block-parameter homes are assigned rotated against
     their incoming values. Mostly fixed 2026-11-12 by value-based label homes
     (rotation-ssa hot loop 92 -> 37 instructions, no stack accesses). Left: the
     back edge's in-order rotation (13-14 moves in rotation-ssa, the floor of this
     approach) and Var-form loops (vars/rotation: 48 instructions, 26 moves), which
     need loop-carried Var promotion under the per-block allocator.
  2. Float loads and stores go through GPRs: `ldr w15; fmov s0, w15` and
     `fmov w19, s0; str w19` for `OpLoad32`/`OpStore32` feeding or fed by FP ops.
     Fixed 2026-11-17 (JOURNAL "FP data registers in loads and stores").
  3. Address arithmetic is not folded: `OpAdd(base, index)` then a load gives
     `add; ldr` instead of `ldr [x1, x14]`; a constant offset as well gives two adds.
  4. `OpShiftLeftBy` with a count `OpAnd(b, 31)` keeps the `cmp #32; csel` for
     saturation, although the AND bounds the count below the width.
  wao's later data: the rotation persists on both edges of a branch with no join
  below it, so joins do not cause it. These four are now the bulk of the remaining
  gap (2026-11-10 JOURNAL entry).
- [ ] wao's requested priority (2026-11-10, relayed from its session: "We shouldn't
  lose against wazero"; scheduling is the user's call). Even with no bounds checks,
  wao trails wazero 1.5x on memory-heavy and 1.26x on SQLite, so the gap is code
  generation. In order:
  1. (Mostly fixed 2026-11-12; see finding 1 above. fib's loop: 20 -> 16
     instructions, 6 -> 3 moves.) Value threading and block-parameter homes: the
     loop-head rotation above, and in
     fib's loop (`bench_named.wasm` function 24) 5 moves between caller-saved
     (x0-x4) and callee-saved (x19-x23) homes before and after every call, plus the
     head shuffle. wao measured rematerializing its context loads at each use instead
     of keeping them live 4-10% faster, so fewer values live across blocks and calls
     pays more than the extra L1 loads.
  2. (Fixed 2026-11-17.) FP loads and stores through GPRs (finding 2 above).
  3. A conditional trap or exit that does not end the block, so bounds checks stop
     splitting blocks. New IR, so new API. Upper bound from wao's no-check run:
     -6% memory-heavy, -9% SQLite.
- [x] Diagnosis of wao's priorities (2026-11-10, report and prototype diff in
  `.agents-workspace/tmp/codegen-diag-20261110/` (its worktree was removed 2026-12-30; its diff is in `.agents-workspace/tmp/worktree-archive-20261230/`); static arm64 counts only, nothing
  executed or timed). No-API fixes, ranked:
  1. Preserved Var homes when the function calls (prototype P2): `compile/scoped_variables.go`
     offers preserved registers only when Vars outnumber volatile ones, and the
     "preserved first when calling" ordering needs `PreservesRegister`, which the arm64
     and amd64 policies lack. -20 to -25% code on wao's large functions (start 39,840 ->
     29,888 bytes). Needs a gate on calls in hot paths: it grew a riscv64 managed frame
     past `TestVariableSlotsManagedFrame`'s limit.
  2. Value-based label-parameter homes (P1): `compile/program_control.go` gives label
     parameter i the i-th volatile register, and threading orders parameters
     differently per label, so edges permute (rotation-ssa: about 70 -> 38 instructions
     per iteration). Parameters past the volatile registers get unshared slots, the
     cause of balance-ssa's `LimitSpillWords`. -10 to -13% alone, -24 to -28% with P2
     and P3. Prototype handles one-word integers only.
  3. Two-part branch conditions with a constant outside +-4095 leave the register path
     (`compile/emitter_control.go:1978`), so wao's back edge stages 7 values through the
     stack (P3: particle loop 122 -> 107 instructions, stack accesses 15 -> 2).
     wao has since moved its preemption poll out of the loop condition (back edge
     `Branch(cond)`, then a separate `guard == StackPreempt` branch; calls 426 -> 422
     ms, memory-heavy 337 -> 332), so its loops no longer produce this case. The fix
     still matters for two-part conditions with large constants in general.
  Done 2026-11-12: P1, P2 and P3 in production code, with `LimitCrossBlockValues`
  (JOURNAL 2026-11-12). Still open, and still needing API (signatures in the
  report): FP loads and stores in FP registers
  (`compile/fp_residency.go` never places a load there; no machine FP load/store with
  an arbitrary address); address folding for 8/16/32-bit accesses
  (`compile/select.go:1240`); masked shift counts. Update 2026-11-17: address
  folding for 8/16/32-bit accesses landed (JOURNAL 2026-11-17), and FP loads and
  stores in FP registers landed the same day (JOURNAL 2026-11-17 "FP data
  registers in loads and stores"). Masked shift counts are still open.
- [x] The optimized tier returns a bare `ErrInvalidFunction` for an amd64 C call with 7
  arguments, where the baseline tier returns `ErrBackendLimit` ("amd64 7 arguments (C
  call), limit 6"). Reproduced on wao's arm64 Var-form `start.json` and `balance.json`
  lowered for amd64 (`.agents-workspace/tmp/wao-perf-20261110/zz_waodump_test.go`).
  Validated IR rejected as invalid function is a required fix. Fixed 2026-11-12: both
  tiers return a `LimitArguments` `*LimitError` for every target and call kind.
- [ ] Spill quality on very large functions: on SQLite's largest functions (arm64,
  optimized tier) wao measured all locals in stack memory 8% faster than keeping
  only the most-merged locals in memory and the rest SSA, which still needed 56 of
  57 locals in memory for `sqlite3_step`. Spills and moves around SSA values cost
  more there than plain loads and stores. For normal functions SSA is 13-60% faster.
  The same functions hit `LimitArguments` and `LimitSpillWords` (4096); wao retries
  them with every local in memory. Correction from wao: the 8% compares keeping only
  the most-merged locals in memory against all locals in memory, over 14 functions;
  `sqlite3_step` compiles only with 56 or more of its 57 locals in memory. Its
  `LimitArguments` is not an argument count but the cross-block threading budget,
  `8 * len(Instructions) + 1<<16` (398,113 > 398,112), which counts each block a
  value is threaded through plus its predecessors. Update 2026-11-12: the budget is
  now reported as `LimitCrossBlockValues` (docs/ir.md §10), and all-SSA balance
  compiles (183,672 bytes on arm64, against 145,124 with 20 locals in memory);
  `sqlite3_step`-ssa still exceeds the budget. The loop-head
  rotation above probably comes from the same mechanism: values threaded through
  label parameters whose homes differ from their sources.
  Reproducers (from wao; read `README.txt` first, the dumps need the
  `OpStackAddress` patch): `.agents-workspace/tmp/wao-perf-20261110/repro/`,
  `rotation-ssa.json` (195 instructions) and `sqlite3_step-{ssa,memory}.json`.
  Current-form Var dumps (2026-11-10, `ProgramBuilder.Var`, polls on their own
  branch): `repro/vars2/` (rotation, fib, start, balance).
  Spill-quality case: SQLite's `balance` (`balance-{ssa,partial20,memory}.json`).
  All SSA fails with `LimitSpillWords` (4097 > 4096); with 20 of 44 locals in memory
  it compiles 13,000 instructions to 145,124 bytes of code; with all 44 in memory,
  14,774 instructions to 53,440 bytes. Keeping 24 locals as SSA nearly triples the
  code.
- [ ] Stack-limit checks: wao declares an 8-byte stack area only to get the stack
  address for its limit compare, and every such function zeroes the area at entry
  (one add and one store per call). An operation that yields the stack pointer
  without an area would remove both; it would be new API.
- [ ] Native vectors for Wasm SIMD (planning input from wao, 2026-11-10; started 2026-11-30).
  wao lowers each v128 to two i64 words: correct (50,028 v2 spec assertions incl. all
  simd_* scripts, both tiers), but 8-15x slower than wazero/wasmtime on vectorized
  loops (three loops of 4096 elements x 20,000 steps: 318 ms vs 40 / 21; the same
  loops as scalar wasm take 278). nyanjit today lowers vectors natively only in
  straight-line programs without Vars (`docs/ir.md` §vectors), has no float lanes,
  no reinterpret between vector shapes, and no vector Param/Return/call ABI. wao's
  priorities: (a) native vectors in control programs: vector Vars, vector label
  parameters, vectors crossing blocks in registers; (b) a reinterpret between
  vector types of equal width; (c) float lane ops (add, sub, mul, div, sqrt, min/max
  with Wasm NaN rules or raw plus fixup, compare to mask, int<->float, f32<->f64 low
  half); (d) mask to vector and select/bitselect; (e) more integer lane ops
  (saturating add/sub, min/max, avgr_u, saturating narrow, abs, 8-bit popcnt,
  q15mulr, i16->i32 dot, swizzle, any_true/all_true); (f) a vector ABI for
  OpCallC/TailCall/Return, or a cheap vector <-> scalar-pair move. Reproducer on
  request: wao/bench/guest/bench.c, lowering in wao/lower/simd.go. Every item is
  new API and needs a design and the user's approval.
  ppc64le: the vector file is 64 ordinals and ppc64 names V0-V31 (JOURNAL
  2026-11-30 "The vector register file is 64 ordinals"); the VSX/VMX forms
  come next, for approval.
  Started 2026-11-30 (plan: phase 1, native 128-bit values in the baseline
  engine on arm64 and amd64, needs no API; phases 2-6 are items (b)-(f)).
  Phase 1 step 1 done (JOURNAL 2026-11-30 "Baseline engine: native 128-bit
  vector pieces on arm64, amd64 and loong64"): straight-line programs
  without Vars at TierBaseline. ppc64le done (JOURNAL 2026-11-30 "The vector
  register file is 64 ordinals" and "ppc64le VSX/VMX forms and native
  vectors in the baseline engine"): VMX registers v3-v19, POWER8/9/10 forms;
  the optimized tier and VectorInfo still scalarize ppc64le vectors.
  wao's static counts (2026-11-30, bench.wasm, 2,951 SIMD instructions):
  stores 847, consts 592, lane moves ~270 and lane loads/stores ~335 lead;
  the hot vector workload needs reinterpret, f32x4 mul/add, u8->u16 extend
  with saturating narrow, and i32x4 max; i8x16.shuffle (128) maps to
  OpVShuffle on Vec(16,8). wao's API order: reinterpret, float lanes,
  extend/narrow_sat, min/max, then shuffle and lane loads/stores.
  Next:
  - step 2, item (a), first milestone done (JOURNAL 2026-11-30 "Baseline
    engine: native vectors across blocks, in label parameters and in
    Vars"): compile.Lower keeps vectors of whole 128-bit pieces native in
    control programs and Vars, at TierBaseline and (programs with control
    flow or Vars, every ppc64le program) at TierOptimized. Left: Streams
    (the engine's per-segment legalizer runs with native false, so a
    Builder's streamed function scalarizes its vectors); masks across
    blocks and in Vars (lanes); vectors whose width is not a multiple of
    128 bits across blocks (lanes);
  - batch A done (JOURNAL 2026-11-30 "Vector API batch A"): every new
    operation is lowered lane by lane on every target, OpVReinterpret is
    native (free) in the engine. FORMS batch B approved 2026-12-01
    (forms-batch-b.md): native masks on arm64, amd64 and loong64, and
    float lanes, narrowing, min/max and 8/16/64-bit shifts on arm64 and
    amd64, done (JOURNAL 2026-12-01, milestones 1 to 5; float lanes moved
    ahead of ppc64le masks for wao). Left: float lanes, narrowing and
    min/max on loong64 and ppc64le; masks on ppc64le; on amd64 the forms
    beyond SSE2's single instructions: byte shifts, 64-bit arithmetic
    right shifts, unsigned 16/32/64-bit and signed 64-bit min/max,
    PACKUSDW (sequences or SSE4.1 rows), and i32x4 multiply (PMULLD is
    SSE4.1; wao has 5 sites);
  - loop-invariant vector constants (VConst and splats of constants) are
    pinned on arm64 and amd64, done (JOURNAL 2026-12-01 "Pinned vector
    constants in the baseline engine"). Left: loong64 and ppc64le, once
    their VConst is native; splats of non-constant loop-invariant values;
    a pinned constant's uses outside loops still load their own literal;
  - vector Var parts stay in registers through loops that call, done
    (JOURNAL 2026-12-02 "Baseline engine: vector Vars stay in registers
    through loops that call"). Left: pinning vector parts
    (`.agents/docs/vector-var-registers-design.md`, rejected for now) if
    a front end's layout defeats the entry-state rules; a vector part
    read in blocks outside loops is still reloaded from its home in each
    block that reads it;
  - wao's vector profile (JOURNAL 2026-12-02 "wao's vector benchmark:
    vector Vars measured, then profiled"; wao 27.4 ms, wasmtime 20):
    lane-0 loads into zero vectors on arm64 and amd64 and arm64 narrow
    destinations, done (JOURNAL 2026-12-02 "Baseline engine: lane-0 loads
    and narrow destinations"). Left:
    - register-offset LDR Q and STR Q on arm64, done (JOURNAL 2026-12-02
      "arm64 vector loads and stores with an index register"); amd64's
      MOVDQU with a base and an index is not folded yet;
    - a 32-bit ADD with a shifted register on arm64, done (JOURNAL
      2026-12-02 "arm64 ADD with a shifted register in the baseline
      engine"). Left: a shift with several readers (wao's L1) stays an
      LSL; a shift into an address that folds into its load could use
      LDR's scaled index instead;
    - wao's sqlite (1.75 s against wasmtime's 1.37 s, profile in the same
      entry; instruction mix in JOURNAL 2026-12-02 "wao's sqlite
      instruction mix from Arm SPE"), by share of executed operations:
      - sign extensions: merged extensions and compare casts, then
        sign-extending loads on six targets and arm64's SXTB/SXTH W, done
        (JOURNAL 2026-12-03 "Baseline engine: merged sign extensions and
        compare casts" and "Sign-extending narrow loads on six targets,
        arm64 W-form sign extension"). Left, by static sites in wao's
        code: `ldr w` then `sxtw` where the loaded word has other readers
        that need it zero-extended (540; the engine would need both
        images, or a reader-by-reader choice); `ldrsb`/`ldrsh x` then
        `ubfx #0,#32` for 32-bit extensions of loads (0.70% of guest
        operations in wao's histogram of main 6dbc783), done with the
        arm64 assemblers' `SignedLoad32` (JOURNAL 2026-12-04 "Baseline
        engine: 32-bit sign-extending loads into W registers"; amd64's
        `movsx r64` plus a 32-bit move would need a machine field, not
        proposed); saturating 32-bit shifts by a
        masked count, `cmp; lslv; csel; ubfx` (204, form D, needs
        approval: `ShiftByInstruction` on arm64);
      - `ubfx #0,#16` before `strh`, because OpStore16 takes only 16- or
        64-bit values (about 0.6%; an IR change, needs approval);
      - register moves before addresses: widening casts forwarded to their
        readers, done (JOURNAL 2026-12-03 "Baseline engine: readers of a
        widening cast read its operand"; 10,245 fewer moves statically).
        Left: moves at block edges and before calls (a backward register
        preference per block, as Go's regalloc computes desired
        registers); the 163 functions that the forwarding made longer
        through shifted register choices; values saved around a
        comparator call in f412's loop;
      - from wao's Arm SPE breakdown of 2026-12-03 (shares of guest
        operations): callee-saved registers and the frame record saved
        one register at a time, `str/ldr x19..x28` 7.16% and the separate
        x29 parts 2.54%: X19-X28 in STP/LDP pairs, done (JOURNAL
        2026-12-03 "Baseline engine: callee-saved registers in STP/LDP
        pairs"). The frame record in AAPCS64's layout for C frames,
        done (JOURNAL 2026-12-04 "Baseline engine: the AAPCS64 frame
        record for arm64 C frames"). Left: D8-D15 (28 of wao's functions),
        pairs beyond 504 bytes of SP (89 in wao); inlining the smaller
        epilogues at more returns paid and is done (JOURNAL 2026-12-04
        "Baseline engine: an LDP counts its own bytes for inline
        epilogues"); i32 arguments zero-extended on entry (`ubfx` x1..x7, 1.93%)
        and after call results (0.31%): `Func.ZeroExtendedNarrow` and
        `CallEffect.ZeroExtendedNarrow`, done (JOURNAL 2026-12-03
        "ZeroExtendedNarrow: a zero-extension promise for narrow arguments
        and results"; left: tail calls carry no CallEffect, so riscv64 and
        loong64 keep the entry extension, and the optimized tier's SSA
        lowering does not use the promise); `cmp xN, #0` before `b.eq`/`b.ne` (0.53%) and before
        `b.lt`/`b.ge` (0.20%), done: CBZ/CBNZ and TBZ/TBNZ #63 (JOURNAL
        2026-12-03 "Baseline engine: zero and sign tests branch on the
        register"). Left: riscv64 zero tests (BEQ/BNE against x0) and
        loong64 sign tests (BLT/BGE against r0), which no measured
        consumer needs yet;
      - from wao's Arm SPE histogram of 2026-12-03 on main 6dbc783: a
        sign test of a sign extension, `sxtb x1, w1; tbz x1, #63` for
        `sext(x, 8->64) < 0`, which could be `tbz w1, #7` on the narrow
        source with the extension dropped when it has no other reader
        (1.08% of guest operations; f340, sqlite's varint decoder); and a
        mask of a sign extension, `and(sext(x, 8->32), 0xff)` as `sxtb;
        and #0xff`, which is x zero-extended: the register itself (0.65%):
        both done (JOURNAL 2026-12-04 "Baseline engine: sign tests and
        masks of narrow sign extensions"). Left: the sign test on loong64,
        which has no bit branch (an ANDI and BNEZ would replace EXT.W.B and
        BLTZ, the same count);
      - prologue zeros for Wasm locals (`mov xN, #0` 5,280 and their
        stores 2,010 before the first branch, stores 0.67-0.95% of guest
        operations), done without new API (JOURNAL 2026-12-04 "Baseline
        engine: dead initial zeros"), and opt-in since 2026-12-06
        (`Func.SkipDeadVarInitializers`; JOURNAL "Dead initial zeros
        become opt-in"): wao sets it to keep the saving. Left: 528 zeros,
        most for locals that some path reads before writing; a stored
        constant zero could use the zero register (`str xzr`) where a
        target has one;
      - from wao's poll experiment of 2026-12-04 (all polls dropped, in a
        scratch build only): sqlite 6.4% slower in cycles, f77 (the VDBE
        interpreter, about 185 cases branching back to its loop head) 32%
        slower and 11% larger. wao's guess: with a poll's cold call on each
        back edge the Vars stay in homes there, and without it promotion
        keeps them in registers and every edge pays moves. f77 with polls
        may pay part of this today (dumps da.RH and da.NP in wao's
        scratchpad); for example promotion off for so many back edges.
        Listed with main 13d5add, f77 without polls has 2,430 stores to SP
        against 742 with them (loads 2,119 against 2,094, register moves
        1,690 against 1,984): the edges then store what the polls' cold
        exits kept in homes. Matters only if wao drops its polls;
    - loop-invariant scalar Vars in call-free loops enter them in
      registers, done (JOURNAL 2026-12-02 "Baseline engine: scalar Vars
      enter call-free loops in registers"). Loops that call take pins
      chosen per loop, done (JOURNAL 2026-12-02 "Baseline engine: pins
      chosen per loop"; no measured gain in wao). Left: swaps for FP and
      vector parts, and loops that are not innermost;
    - the zero extension of a pinned Var's Get emitted as a MOV
      (`mov x1, x19` in L3);
    - lane-0 loads on loong64 and ppc64le, whose FP loads leave the rest of
      the vector register undefined;
    - under SSE2, the Builder's InsertLane into a constant is built lane by
      lane, extracting the constant's lanes at run time;
    - an all-zero VConst whose only use became a lane-0 load stays pinned
      and loaded at entry;
    masks across blocks and in Vars (lanes today); amd64 SSE4.1/4.2 rows
    (PCMPEQQ, PCMPGTQ, PBLENDVB) under a CPU profile, which the SSE2
    sequences stand in for;
  - On a native Windows/amd64 host (vienne.local), where nyanjit does not
    execute generated code, 13 tests that need execution fail with
    "native execution is unsupported on this platform" instead of
    skipping: TestStackDataBothTiers (root), TestAMD64AdditionWithDeadFlagsUsesLEA,
    TestBaselineManagedAcceptance, TestControlStepEdgeMutationMatrix,
    TestCrossBlockThreadingBudget, TestCrossBlockManyValuesIntoOneBlock,
    TestFloatPredicateTreeRandomDifferential, TestLoopAlignmentExecution,
    TestVectorReportSnapshotsAreIndependent,
    TestRound12MemoryOrderValidationAndLowering,
    TestBaselineEngineKeepsRecurringDemand, TestStackAreaPlacement and
    TestStackAreaAlignedAddress (compile); found 2026-12-03, main
    cffd22f. Windows execution itself is not supported (README);
  - TestBatchALoop's loong64 failure (2026-12-03) and
    TestBaselineScalarVarRun's (2026-12-04): test buffers on the goroutine
    stack, handed to generated code and irinterp as integers, moved when
    the stack grew; fixed (JOURNAL 2026-12-04 "Tests: Go buffers handed to
    generated code live on the heap");
  - a 2,000-seed scoped-variable sweep (`NYANJIT_VAR_SWEEP=2000`) found a
    miscompile three days after it landed (JOURNAL 2026-12-05 "Miscompile:
    loop pins swapped out one of two owners sharing a register") that the
    default sweep and the corpus missed: run it (about 20 minutes on 4 jobs)
    for rounds that change register pinning or loop handling, and consider
    raising the default size or adding it to the landing gate;
  - unconditional jumps on hot paths (wao 2026-12-04: 1.78% of guest
    operations against wasmtime's 0.47%): one-instruction edge stubs now
    run before their branch on arm64 (JOURNAL 2026-12-05 "Baseline engine:
    a taken edge's moves before its branch"). Left: jumps that end a block
    whose successor is not next (55% of the jump samples: joins, switch
    compare-tree bottoms, wao's out-of-line poll blocks, which wao places),
    and stubs of more than two moves. The hoisting runs on all targets
    (JOURNAL 2026-12-05 "Baseline engine: edge-move hoisting on every
    target"); amd64 and 386 keep a constant in its stub while the block has
    a flag source, because their `flagsKept` refuses every constant: one
    that is not zero is a MOV that keeps the flags and could be hoisted if
    flagsKept told them apart;
  - wao's sqlite profile on main 50b79fb (2026-12-05), f77 and f412:
    - compares of 32->64 SignExtends compare the 32-bit values (JOURNAL
      2026-12-06 "Baseline engine: compares of sign-extended 32-bit values
      at 32 bits"; wao arm64 sxtw 4,854 -> 575). Left: a sign extension
      compared with a 64-bit register (`cmp x0, w3, sxtw`, 141 static
      sites, a new FORMS row), extensions in another block than their
      compare, and OpCompare values (not branches);
    - `mov x7, #42; cmp w6, w7` where `cmp w6, #42` would do: done for
      compare values on arm64 and amd64 (JOURNAL 2026-12-06 "Baseline
      engine: compare values with an immediate"; wao arm64 movz+cmp+cset
      1,149 -> 72). Left: the other targets' compare values, and 8 and
      16-bit ones (CompareSet's sign extension);
    - a dead `cset w6, cc` right before `csel x6, x7, x8, cc` on the same
      flags: done on arm64, amd64 and 386 (JOURNAL 2026-12-06 "Baseline
      engine: a compare read only by a select sets no register"; wao CSET
      1,711 -> 1,021, sqlite -0.3%). Left: ppc64le, whose plain compare
      takes its signedness from the branch after it;
    - shifted ORR/EOR/AND done (JOURNAL 2026-12-06 "arm64: shifted-register
      ORR, EOR and AND"). The cap on the shift-into-add fold (k <= 4) was
      timed and dropped (JOURNAL 2026-12-06 "wao's timings of the compare
      and shifted-logical rounds, and the add-fold cap dropped"): memory 4.2%
      slower, and only 4 of wao's 2,343 such sites are fed by a load;
    - sqlite's sensitivity to layout: tree g (the dropped cap) changed 417
      functions and cut L1i refills from 40.6M to 13.9M with sqlite 0.94%
      faster, which the cap's own rule cannot explain. Worth a look at
      function placement and alignment for wao's hot functions;
    - re-time the 32-bit compares round (955bca9, +0.65% on a loaded host)
      once the host is quiet;
    - folding a constant shift into a later and/or/xor in the same block
      (not just the next record), as in sqlite's get2byte, where the second
      byte's load sits between: measured negative. wao re-emitted the shift
      before its reader on 0bf01db: -1.49% instructions but sqlite about
      0.9% slower in both ABBA orders (1205.1 -> 1214.5, 1190.5 -> 1202.0
      ms), so folding a just-loaded byte's shift into ORR does not pay on
      Cortex-X925. Not to be done; wao dropped the re-emission;
    - in f412's b-tree search loop, the loop-invariant key is reloaded from
      `[sp, #16]` twice per iteration: the second reload belongs to a
      repeated compare in a fall-through block. Reusing the flags across
      such edges was built, verified and timed a tie (JOURNAL 2026-12-06
      "Baseline engine: flags reused across a fall-through edge, measured
      and dropped"); not landed. The first reload stays: the key is spilled
      because every callee-saved register is taken;
    - the VDBE dispatch (TermSwitch, 185 cases, 152 targets) is an 8-deep
      compare tree: 2.4% of guest operations, 1.1% of guest cycles, about
      1% of branch misses. wao's bound for a table, at most ~1%, matches
      the two measurements that dropped baseline jump tables (JOURNAL
      2026-11-27 and 2026-12-04);
  - arm64 C frames above 496 bytes kept Go's layout (FP below SP, which a
    native callee overwrites); fixed (JOURNAL 2026-12-06 "arm64: the frame
    record for C frames above 496 bytes"). Left: a runtime test of R29
    across such a frame needs an assembly probe whose two helpers would be
    new exported identifiers in compile/testdata/fpprobe (a scratch one
    showed the bug on main);
  - riscv64 and loong64 C frames store the return address before SP moves
    (`sd ra, -N(sp)` then `addi sp`; `st.d r1` then `addi.d r3`), so wao's
    guard region sees the frame's bottom written first; neither psABI has a
    red zone, so a signal handled on the same stack in the one instruction
    between could overwrite it. Moving SP first closes the window but gives
    up that order: a decision for the user and wao (found 2026-12-04, while
    weighing the arm64 frame record);
  - TestVariableSlotsSortScaling fails now and then under a parallel full
    suite (a 16x timing ratio near its bound) and passes alone; seen
    2026-11-30 and 2026-12-01 on this host, and on 2026-12-04 in every
    full `./compile` run (66-68x) on a quiet host, on main as well;
  - native shifts and rotates of 8-, 16- and 64-bit lanes on arm64 and
    amd64 (both encoders and the SSA pipeline do 32-bit lanes only): a
    16x8 loop that rotates lanes runs 1.7x faster native than by lanes
    but still extracts and inserts every lane for the rotate. FORMS rows,
    need approval;
  - VConst, shuffles and widening extends are native in the engine
    (JOURNAL 2026-11-30 "Baseline engine: vector constants, shuffles and
    widening extends"), constants on arm64 and amd64 only: loong64's
    engine has no literal pool and ppc64 no 128-bit literal form (a FORMS
    row), and ppc64 has no lane-move forms;
  - the allocation checker (8-byte slots and 64-bit values) and Harden
    (constant blinding and the shift rewrite are lane-blind), under which
    the engine keeps vectors scalar;
  - native forms for the operations wao uses that both encoders still
    scalarize (signed shifts, compares other than 8-bit equality, wider
    multiplies), which are FORMS.md rows and need approval;
  - ppc64le (after the 2026-11-30 follow-ups: vmulld on POWER10,
    TierOptimized keeping straight-line vector programs on the engine, and
    VectorInfo/VectorsRequire("vsx") describing the engine's VSX):
    compares, which the encoder has for every condition, wait for a mask
    consumer: batch A's MaskVector and SelectLanes, or a MaskBits form
    (vbpermq), which needs FORMS approval. The engine has no mask records
    on any target yet, and arm64's MaskBits clobbers V30, which the engine
    allocates. The SSA
    pipeline has no ppc64 vector homes (its FP and vector values share one
    register list, which ppc64 would have to split), so control programs
    stay scalar until step 2 keeps them on the engine. The report lists
    v0, v1 and the FPR views of the vector registers (F3) as clobbered
    whether or not they were written.
- [x] Document the existing static Linux opt-out. With CGO_ENABLED=0 and
  nyanjit_no_fakecgo, examples/add runs without a dynamic loader on all
  six targets. TestCgoProviderCoexistence checks the provider-free ELF.
  Default builds retain the foreign-call runtime. (2026-12-14)
- [ ] Revisit the OnesCount phase-2 compile-time cost (accepted for now by the user,
  2026-11-10, to be revisited): amd64/base/scopes +1.1% and amd64/base/small +1.0%
  in two 20-pair blocks, with identical instruction counts (callgrind 5,091,263 vs
  5,091,266 per op) and the new code never executed on those rows. 16 padded layouts
  do not average it out (+0.4% to +1.7%). Needs hardware counters (`perf` is
  unavailable on this host) or another host to name the mechanism. Evidence:
  `.agents-workspace/tmp/onescount2-review-20261110/timing/report.txt`.

## Codegen fixes for wao: follow-ups (2026-11-12)

- [ ] Large functions still trail the diagnosis prototype: balance-ssa and
  balance-partial20 are 15-20% larger on arm64. A cheap global order for label
  classes (interference across labels) could close it.
- [x] Bound rotating SSA label frames by simultaneous slot demand.
  The amd64 16 x 1,024 and 32 x 256 reproductions now lower with 80
  and 208 frame bytes. A class reuses its additional slots across labels
  while keeping simultaneous parameters distinct. (2026-12-14)
- [x] Forward 386 label pairs in their reserved slots, staging only
  transfers that may overlap. A 40-value chain from two to 300 blocks
  stays at 5,681 code bytes and a 976-byte frame in direct SSA. (2026-12-14)
- [x] The tagged checker carries Online call summaries independently
  of the direct-walk snapshot. Check the selected and emitted call
  order before accepting the witnesses. (2026-12-14)
- [x] Reserve incoming Online register groups before assigning new ones.
  Forced SSA passes TestLabelHomesFollowValues for 386, including the
  rotated edge that previously fell back to the direct walk. (2026-12-14)
- [ ] Compile time: Go maps are still 19% of compile instructions on the
  all-rotating shape and about 7.6% on the `loops` rows. Largest users:
  `regalloc.PlanEdgeTransfer` reading its `homes map[int]Home`;
  `edgeCanUseHomes` building `byValue`; `Emitter.lowerPass` (`exportHomes`,
  `currentHomes`; `compile/emitter_control.go`); `loweringInput.controlSegment`
  deduplicating exports and `lowerControlProgram`'s used-value map
  (`compile/program_control.go`); smaller: `verifySelectedProgram`,
  `memoAllocationRegisters`. Replacing the exported map parameter or
  `EdgePlan.Snapshots map[int]int` needs API approval.
- [x] `TestCrowdedLabelClassSlots` does not cover two parameters of the same class
  in one crowded label.
  Added two simultaneous stack parameters from one class and checked that they have distinct homes.
- [x] `.agents/docs/ARCHITECTURE.md` (about line 30) says the baseline tier uses
  `PlanEdgeTransfer`; the baseline branch returns before the optimized edge
  planner. Check and correct.
  Corrected the baseline edge resolution description.
- [x] N1: an external C-ABI entry calling Go returns ErrExternalCallOnly
  on all six targets at both tiers. TestExternalCEntryRejectsGoCall
  pins the error. (2026-12-14)
- [x] N2: the ppc64le shared engine now omits the restored TOC (R2)
  from the clobber report for returning calls. Tail calls retain the
  callee's R2 clobber. (2026-12-14)
- [x] N4: TestPredicateFirstPassPreservation checks the up-front
  reservation of a preserved predicate temporary on amd64 and arm64
  before a repeated lowering pass can hide its omission. (2026-12-14)
- [ ] wao's JSON dumps taken before OnesCount need `Op >= OpOnesCount` shifted by
  one (or regenerating) to load on 785a6e4 and later.
- [x] wao's amd64 SQLite miscompile (function 818): the call-argument cycle scan used a
  preserved Var home as its temporary; fixed 2026-11-13 (JOURNAL).
- [x] Reuse already spilled Var homes to break SSA call-argument
  cycles when ordinary temporaries run out. Of 2,816 listings, 357
  lost a store/load pair and 178 also used a smaller frame. The changes
  were confined to riscv64 and loong64 in this sweep. (2026-12-14)
- [x] Bring the call-cycle execution generator in-tree: `compile/scenariofuzz`
  (test-only), landed 2026-11-14 (JOURNAL).
- [x] Test gaps from the 2026-11-13 baseline: the default `compile/scenariofuzz`
  run on arm64 now fails on M03 (a call-cycle temporary holding a live SSA value)
  and M09 (a modified Var home not stored on scope exit), and the allocation
  checker flags both (JOURNAL 2026-11-14).
- [x] TestCallLinkPreservation checks platform frame saves, workspace call
  rejection and the per-call allocator fallback on all four link-register
  targets. Only a constructed frame policy needs the fallback. (2026-12-14)
- [x] TestBinary32DirectEdge constructs an integer slot to FP register move
  and checks the emitted transfer on three targets. (2026-12-14)

## Broader compiler checks: follow-ups (2026-11-14)

Context: [JOURNAL.md](.agents/docs/JOURNAL.md) "Allocation checker and test-only
scenario package" and `.agents/docs/test-scenarios-plan.md`.

- [x] Check two-word ABI moves in `finishPair` after the allocation walk and
  destructive x86 OpBinary overlap on 386 and amd64. (2026-12-14)
- [x] Check binary32 representation on direct SSA edges for riscv64,
  ppc64le and loong64. The tagged checker now detects the missing conversion
  from the 2026-11-15 edge bug in the guest execution suites. (2026-12-14)
- [x] Check for incompatible binary32 images reaching FP instructions
  inside finalized SSA blocks and across online transfers. Exercise both
  allocators with a branch that passes integers to FP parameters. (2026-12-14)
- [x] Check selected binary32 FP-to-integer transfers before SSA types
  disappear, including online transfers to integer-only consumers. Ignore
  findings from discarded online control allocations. (2026-12-14)
- [x] New `compile/scenariofuzz` shapes 17-21: an entry canary for callee-saved
  GPRs and FPRs, two-word results, 8- and 16-bit arithmetic fed by wide values,
  a constant Var set while its old value is live, and binary32 values and
  constants under FP register pressure. On the held-out faults G01-G13 the
  default run went from 5 of 11 to 11 of 11. (2026-11-16)
- [x] Complement shape 17 with a managed C entry caller that reads all
  C-preserved FPRs after a Go call at both tiers and through forced SSA.
  TestManagedCEntrySavedFP runs with nyanjit_no_split_prologue to isolate
  the entry saves from the stack growth path. (2026-12-14)
- [x] Reduce scenario setup copies while retaining every seed. Four
  alternating QEMU 386 pairs reduced median `^TestScenario` elapsed time
  from 15.92 s to 15.22 s on a little core. (2026-12-14)
- [ ] Revisit the 15 s budget for `go test ./compile/scenariofuzz` on 386.
  The two trace suites took 6.21 s combined and fault injection took 8.64 s.
  The full QEMU run timed out in the six-target frame oracle after 180 s.
  Track these workloads separately before changing seed counts. Cutting
  shape 8 trace seeds alone cannot bring the package under budget.
- [x] Reduce the tagged checker's many-vars-loop cost. On amd64 output
  with 2,000 Vars, six alternating runs reduced median lowering time from
  2,655 ms to 160 ms and allocations from 60.0 M to 41.6 k. The untagged
  reference took 19.9 ms. See JOURNAL for controls. (2026-12-14)
- [x] Reduce the remaining live SSA scan cost in the tagged checker.
  A dense live list and memoized expected spill word reduced the 2,000-Var
  loop from 155 ms to 78 ms in a separate alternating run. (2026-12-14)
- [ ] Outside the checker's model: flags, store effects, slot aliasing after
  encoding, encoders and `Stream` rewrites, the Online allocator, 386 paired and
  vector operand reads, baseline SSA/Var identity, and the obligations it still
  takes from `regalloc.Residency` and the home plan.
- [ ] A new held-out fault set before the next review. M01-M17, H01-H13 and
  G01-G13 are all development faults now (G01-G13 were scored on 2026-11-16).

## Requests from wao: arm64 peepholes (2026-11-14)

Reported by wao on `8b530db`, optimized tier, over all 2,256 functions of
`bench/guest/bench.wasm` (about 985k instructions). Function 1053 is wao's
memory loop (328 ms against wazero 238 and wasmtime 172); its IR, code and
objdump are in `.agents-workspace/tmp/wao-peephole-20261114/`.

- [x] Redundant `ubfx xN, xN, #0, #32` after an instruction that already
  zeroes the upper half: `lsl w` 2,380, `lsr w` 540, `ror w` 334, `cset w` 222,
  `asr w` 30 (f1053 at 0x6b40 and 0x6b58). Another 2,700 follow a 64-bit form
  where the 32-bit form would do: `madd x` 1,685 (i32 mul then add, f1053 at
  0x6a1c), `sxth x, w` 638, `sxtb x, w` 409. The 2026-11-01 fix for native
  32-bit writes does not cover these. Changes listings.
- [x] A conditional branch over an unconditional one, `cbnz w4, .+8 ; b L`,
  where one inverted branch (`cbz w4, L`) would do: 4,506 sites (f1053 at
  0x6ad4 and 0x6b0c). Changes listings.
  Both landed on 2026-11-17 (JOURNAL "arm64: redundant zero-extensions and
  branches over jumps"): the targeted mask pairs and 7,847 branch-over-jump
  sites are gone from the optimized tier; f1053 goes from 7,416 to 7,353
  instructions.
- [ ] 146 `b.cond` over `b` sites remain on arm64: another edge also jumps to
  the `b`, so it cannot go. A layout that gives that edge its own branch
  would remove them.
- [ ] Recheck the `sign-aliases` compile time on the landed arm64 peephole
  commit: the review measured +1.5% to +2.7% against e079a27 with identical
  output code, and the reverse under profiling, so it was inconclusive.
- [ ] Float compares cannot feed a predicate (`BranchCondition` is integer
  only), so a float compare that drives a branch becomes `fcmp ; cset ; ubfx ;
  cbz` (97 sites in SQLite), and an `||` of two becomes `fcmp ; cset ; fcmp ;
  cset ; orr ; cbnz ; b`. Float conditions in `PredicateCompare`, combinable
  with `PredicateOr`, would give `fcmp ; b.mi ; fcmp ; b.ge`. Update
  2026-11-17: no new API is needed. wao's IR now branches on
  `Compare(fcmp != 0, Immediate 0)` with no cast, and the existing fusion
  takes every single compare; the And/Or case is filed under "Requests from
  wao: arm64 gap to Cranelift".

## binary32 edge transfers to integer homes (2026-11-15)

Context: [JOURNAL.md](.agents/docs/JOURNAL.md) "binary32 edge transfers to
integer homes; scenario shapes 17-21". Round and review files are in
`.agents-workspace/tmp/ppc-edge-fix-20261115/`.

- [x] Optimized tier, ppc64le, riscv64 and loong64: a binary32 value moving at
  a label edge from an FP register or FP spill slot to an integer home (a GPR
  label home or an overflow label slot) is now converted to its zero-extended
  binary32 bits. These targets keep binary32 in FP homes as something other
  than its bits: ppc64le in double format, riscv64 NaN-boxed (and `fsd` keeps
  the box), loong64 with an unspecified upper word (and `fst.d` keeps it). The
  unexported `binary32FloatHomeNotBits` on each target selects the conversion
  in `emitEdgeArgs`. A conversion into an overflow slot goes through the edge
  scratch register, which is saved in the edge scratch slot when it still
  holds a source of the same edge. Regressions: `TestFloat32SlotToGeneralLabelHome`,
  `TestFloat32EdgeOverflowSlots` and `TestFloat32EdgeOverflowScratchSource`.
  The ppc64le reload was present since a1fb01f. (2026-11-16)
- [x] Break mixed binary32 cycles on the GPR side on ppc64le, riscv64 and
  loong64. TestBinary32DirectEdge constructs both temporary-register and
  spill layouts. No public IR reproducer is known. (2026-12-14)
- [x] Cover edge scratch reservation without any FP label registers and
  snapshot same-slot FP sources before converting to overflow label bits.
  Include fan-out, cycle and live scratch combinations. (2026-12-14)
- [x] Raw-IR `OpCallC` and `OpCallGo` with an 8-, 16- or 32-bit integer result:
  both tiers return the callee's whole register (27/54 wrong on arm64 and
  amd64), while `irinterp` truncates. `docs/ir.md` line 98 says narrow values
  in registers are kept zero-extended; line 268 says such results "are not
  specified". Decide between rejecting them in validation and narrowing after
  the call, then make `ir.md` and `irinterp` agree. Fixed 2026-11-17: call
  and system call results are zero-extended in both tiers (JOURNAL
  2026-11-17).
- [x] The arm64 "V29 lost Var0" report came from seeding a slot-only
  binary32 home at register width. The checker now uses its declared
  width. All 56 forced SSA reproducer cases pass. (2026-12-14)

## Requests from wao: arm64 gap to Cranelift (2026-11-17)

Reported by wao on `6b40759`, arm64 optimized tier, against wasmtime 34 on the
same `bench.wasm` (calls/memory/vector/SQLite: wao 384/303/308/2,046 ms,
wasmtime 501/168/20/1,372). Bounds checks are wao's and not counted. Report,
hot-function IR and code, and wasmtime's module:
`.agents-workspace/tmp/wao-arm64-gap-20261117/` (`wao-report.md` first). Hot
SQLite functions are f412 (27% of samples, 2.2x wasmtime's size) and f77
(21%, 2.05x); stack loads and stores are the largest excess in both.

- [ ] Values live across calls are kept in caller-saved registers and saved
  and reloaded around each call: f412's indirect call at 0x6f0 has 10 stores
  and 10 loads. The 2026-11-12 preserved Var homes (P2) cover Vars only.
- [ ] Vars in large functions get one function-wide home, so hot regions load
  and store them: f77 reloads a slot written three instructions earlier and
  updates a Var in place on the stack; f1053 reloads two loop-invariant bases
  every iteration. Needs live-range splitting or loop-weighted homes.
- [x] Address folding for 8/16/32-bit accesses (about 8 instructions per
  iteration of wao's memory loop, most of SQLite's ALU excess). The user
  approved `Instruction.Bits` 8/16/32 on the four folded memory forms on
  2026-11-17; landed the same day (JOURNAL 2026-11-17). f1053's loop paths
  105/101/96/92 -> 94/91/86/83 instructions.
- [x] FP loads and stores in FP registers (about 6 instructions per iteration
  of the memory loop). The user approved FP-class data registers in
  `OpLoad32/64`, `OpStore32/64` and the folded forms on 2026-11-17; landed
  the same day (JOURNAL 2026-11-17 "FP data registers in loads and stores").
  f1053 6,940 -> 6,931 instructions, each loop path 4 shorter; f77 52,419 ->
  52,401; f891 1,020 -> 991.
- [ ] Register moves: three-move swaps through a temporary (f77 0x19a9c), a
  copy and its reverse (f1053 `mov x23,x1 ; mov x1,x23`), and `fmov s2,s0`
  before an fcmp that could read s0.
- [x] Small arm64 selections: `cmp x, #0x1000` materializes the constant
  (encodable as `#1, lsl #12`); a binary32 constant is loaded from the literal
  pool twice per iteration where `fmov s, #imm` or `movi` would do. Done
  2026-11-19 (JOURNAL "arm64: +0.0 by MOVI, compares with LSL #12
  immediates"): +0.0 is `movi`, and compares take `#imm, lsl #12`. f1053
  6,927 -> 6,919 instructions. wao has not remeasured.
- [x] Float constants are rematerialized inside loops every iteration
  (f1053's 255.0; the 1.0/0.5/2.0 and 64.0/100.0 benchmark loops). Pool
  loads stay the form for constants outside `FMOV #imm8`: `MOVZ/MOVN X17 ;
  FMOV` was timed twice and is 2.6-2.8% slower in loops with three in-loop
  constants (JOURNAL 2026-11-19 "arm64: MOVZ/MOVN float constants
  measured, dropped" and 2026-11-20 "... retimed, dropped again"). Keeping
  loop-invariant constants in registers across the loop would remove the
  per-iteration cost for every form.
  Done 2026-11-24 for arm64 (JOURNAL "arm64: loop-invariant float constants
  in constant homes"): innermost loops with a call-free iteration keep their
  FP constants in reserved registers. fp64loop and nest1 -29%, clamp -5%;
  f1053's loop 532 74 -> 68 instructions. Follow-ups in "Loop constant
  homes: follow-ups (2026-11-24)".
- [ ] Reused code addresses run some loops 7-10x slower on arm64 (found
  2026-11-20, `.agents-workspace/tmp/hoist-probe/`): in one process, a
  `fp64loop`-shaped loop compiled into memory freed by an earlier
  `Code.Close` that held different code ran at 287-308 µs instead of 43 µs,
  with identical results; with every `Code` kept open all runs were 43 µs.
  `flushICache` (`backend/execution/memory_linux_arm64.go`) looks complete.
  Not investigated; in-process benchmarks must not reuse code addresses.
- [ ] FMOV #imm8 leftovers (`.agents-workspace/tmp/fmov-imm-20261120/verify/b`):
  - [x] `machine.FloatWrites`'s doc comment did not cover the FP `OpConst`
    it now reports, nor `OpIntToFloat`, `OpOnesCount` or `OpX87Result`.
    Reworded 2026-11-20 (approved): destinations, expansion temporaries,
    OpVector not covered, nil or a new slice.
  - `machine.Visit` sends an FP-destination `OpConst` to the optional
    `Float(Instruction)` hook; which operations go to which optional hook is
    not documented anywhere.
- [ ] Float-constant and shifted-compare leftovers
  (`.agents-workspace/tmp/float-const-20261119/`, `verify/a`, `verify/b`):
  - The online allocator's scratch decision for shifted compares
    (`allocation_online_control.go`) has no failing test when reverted to
    -4095..4095, because the online allocator is off by default; only the
    listing comparison in online mode shows it (248 rows).
  - The `!Harden` guards in `baseline_lower.go` for the shifted compare are
    redundant: hardening blinds the constant before that point.
  - The LiteralMask V16+n operand path, the online LiteralMask path and
    `mConst` never reach `literalValue` with a float zero on arm64 in the
    review's 6,000 random programs; they share the code but are verified
    by reading only.
  - `CompareValue` (compare-set) against a shifted-encodable constant
    such as 0x800000 still materializes it (`movz ; cmp ; cset`) in both
    tiers; only branch predicates select the shifted form.
- [x] Float compares inside `PredicateAnd`/`PredicateOr` trees do not fuse
  into the branch, because only a compare that is the block's last
  instruction fuses (f1053 0x6964 and 0x6998, after wao's IR change). No API.
  The 93 single-compare sites fuse once wao's IR uses `Immediate 0` with no
  cast (wao's change, 2026-11-17). Two-float-leaf trees fuse fully, and the
  last compare of any tree fuses, on arm64 and amd64 (JOURNAL 2026-11-18
  "Float compares in And/Or predicates branch on their own flags"); f1053
  6,932 -> 6,928 instructions. wao has not remeasured.
- [ ] Float And/Or fusion leftovers. Round files:
  `.agents-workspace/tmp/float-andor-20261118/` (`report2.txt`,
  `verify/a`, `verify/b`).
  - Trees of three or more leaves fuse only their last compare.
  - amd64 keeps `setcc` between `ucomis` and the branch; dropping it needs a
    flags-only float compare in `machine` (new API).
  - The motion guards (edge argument homes on either side, reserved Var
    homes) never fire on over 330,000 generated programs and are covered
    only by `TestFloatPairMotionGuards`. A generated shape that reaches
    them would test the skip-path argument end to end.
  - The allocation checker's edge model starts from the uncut fragment's
    snapshot, so it cannot see instructions moved past a branch. Any later
    motion of this kind is unchecked by it.

## Narrow address folding: follow-ups (2026-11-17)

Found by the review of the narrow folding round (JOURNAL 2026-11-17); all three
predate it or are outside its contract. Round and review files are in
`.agents-workspace/tmp/narrow-fold-20261117/`.

- [x] PPC64 CTR fusion now leaves counters in the reserved expansion
  registers R11 and R12 alone. Tested hand-built loops containing scaled
  arithmetic, division and narrow arithmetic shifts. (2026-12-14)
- [x] `FuzzSecurityRawIR` input `c8a204124ce8e72e`: scoped scalar
  `OpVShuffle` is rejected by Validate and Seal. Added a regression
  independent of the fuzz seed ordering and opcode numbers. (2026-12-14)
- [x] Hardened x86 code grew with narrow folds: hardening blinded every
  folded displacement, so a +1 that selection had made an unblinded `inc`
  became `mov k1 ; mov k2 ; xor ; add` (amd64 +2,168 XORs, 386 +2,138 over
  the listing corpus). Fixed 2026-11-17: hardening decodes a register-width
  displacement of +-1 with `inc` (x86) or `dec` (all targets), and a scale of
  1 with a plain add (JOURNAL 2026-11-17).
- [x] `TestVariableSlotsSortScaling/wide` takes 39x as long for 16x the Vars
  on one X925 core, against a limit of 64x, and fails at 67-69x when
  `go test` runs on CPUs 10-19 (little and big cores mixed). It times
  `layoutVariableSlots` only, which this round does not touch. Widen the
  bound, or compare against a measured n log n reference.
  Paired adjacent layout measurements and retained the 64x limit.

## FP data registers in loads and stores: follow-ups (2026-11-17)

Found by the review of the FP data register round (JOURNAL 2026-11-17). Files:
`.agents-workspace/tmp/fp-memory-20261117/` (`verify-rev/`, `verify-sem/`,
`verify2/`).

- [x] Fixed the hardened riscv64 baseline Go call that lost its X31
  target to a binary32 argument reload. TestBaselineGoFloatArgumentReload
  keeps the input live across the call. (2026-12-14)
- [x] Shape 21 now mixes the stored bytes of single and double results
  into the trace and result. Forced SSA catches F5, F8 and F9. (2026-12-14)
- [x] Default trace seeds exercise SSA FP memory through shape 21 and
  binary32 edge transfers through shape 22. Mutations F2, F3, F5, F8
  and F9 produce result or trace mismatches. (2026-12-14)
- [ ] The wao corpus still compares only results and call traces. Extend
  the external corpus oracle to mutable memory (verify-sem/verify.md).
- [x] Added indexed arm64 FP load clobber tests at both widths, SSA
  pressure listing checks on six targets, and a mixed-bank call using
  the same load in both argument classes. (2026-12-14)

## Narrow call results: follow-ups (2026-11-17)

Found by the review of the narrow call result round (JOURNAL 2026-11-17); both
predate it. Files: `.agents-workspace/tmp/narrow-call-results-20261117/`
(`verify/verify.md`, `verify2/verify.md`).

- [x] The former `Effect.Floats` and call `Imm` mismatch is covered by
  signature validation before tier selection. TestCallSignatureValidation
  checks a missing float signature, a float effect on an integer call and
  a nonzero call immediate. (2026-12-14)
- [x] The 386 baseline rejects the `Effect` that `compile.PreflightCall`
  returns, unchanged, for a one-argument C call ("call effect does not match
  the 386 calling convention"). Find which side is wrong, and add a
  regression.
  Current HEAD accepts these effects. Test386PreflightCallEffect covers all four 32/64-bit argument and result combinations.
- [x] wao tried `Bits 32` on its i32 calls after 70e4746 (arm64): no faster,
  and code 0.1% larger (3,641,900 -> 3,645,636 bytes; `ubfx #0,#32` 8,468 ->
  9,937), so it keeps its `OpCastUnsigned` after a 64-bit call. Causes:
  (1) the optimized tier narrows a call result that has no uses (about 1,400
  sites; f83: `blr ; ... ; ubfx x0,x0,#0,#32` then `x0` overwritten), where
  a dead cast was dropped; (2) some 32-bit first uses keep a `ubfx` the
  castU form did not. In both forms, about 3,500 extensions of call results
  are read only as `w` registers (`cbz w`, `cbnz w`, `sub w`, `add w`; f1055
  0x58, f1052 0x60, f448 0x90), so the extension could go when every use
  reads 32 bits; the arm64 redundant-extension elision does not cover call
  results. wao switches to `Bits 32` once (1) and the all-uses-32-bit case
  are done. Dumps: `.agents-workspace/tmp/wao-call-narrow-20261117/`
  (`castU/`, `bits32/`). No API.
  Done 2026-11-17 (JOURNAL "Narrow call result uses"): the optimized tier
  drops the extension for dead results and for uses that read only the low
  bits. wao retracted cause (2): the extra extensions were results with no IR
  use. Still conservative: branch-only uses outside arm64's register-home
  `cbz/cbnz W` case, and results set into Vars or passed to labels that never
  read them.

## Loop header alignment: follow-ups (2026-11-18)

From the loop alignment round (JOURNAL 2026-11-18 "Opt-in loop header
alignment"). Files: `.agents-workspace/tmp/loop-align-20261117/`
(`report.txt`, `report2.txt`, `verify/verify.md`, `verify-perf/perf.md`,
`verify3/verify.md`).

- [ ] Pads executed on loop entry cost runtime: nested-loops optimized runs
  1.25x at 64 (about 1,200 nops per call), while deep-scope-loops runs 0.75x.
  Measure a cap on the pad (skip alignment past N bytes) or innermost-only
  alignment on wao and `workload.All()`. Either changes documented behaviour
  of `LoopAlignment`, so it needs the user's approval.
- [ ] Labels targeted only from out-of-line code after the epilogue (the
  baseline move stubs, `baseline_lower.go` and `baseline_switch.go`) count as
  headers under the approved rule and get pads on a fall-through path that is
  not a loop. At 64 in the listing corpus, baseline: arm64 9,507 headers /
  281,520 bytes, amd64 12,561 / 379,917, 386 6,355 / 201,745, riscv64
  9,144 / 273,900, loong64 8,923 / 270,364, ppc64le 8,684 / 236,796
  (`report2.txt`; the optimized figures there are only a proxy). Excluding
  them changes the documented rule.
- [ ] Compile cost with the option on: many-vars-loop optimized is 1.23x
  Lower time and 5x bytes at 64 (1.6 -> 8.1 MB). Most of the bytes come from
  `reserveLoopPadding` building a new stream (`make(..., 0, len(code))`,
  then regrown by `append`). Sizing it exactly cut many-vars-loop to 4.8 MB
  but made loops and nested-loops larger and about 3% slower, so it was not
  landed. Find what appends to the stream afterwards, or insert pads in
  place.
- [ ] With the option off, baseline chain/1 compiles 0.9% slower than
  a5d0935 in two independent ABBA runs (allocations and bytes identical;
  other workloads 0.98-1.01). Check whether it is Go code placement in
  `finish` or a real cost.
- [ ] Hardened entries are only 16-byte aligned (`backend/execution/
  hardening.go`), so header alignment above 16 is relative only. Aligning
  them to 64 changes `CodeOptions` placement and needs approval.
- [ ] No near-limit test on amd64, riscv64, loong64 or ppc64le literal and
  table references (about 2 GiB). They have no short-or-long choice
  that depends on the distance to the end of the code, and their encoders
  check the final displacement, so a function over the limit should get a
  clean limit error. Untested.
- [ ] The 16 MiB arm64 reach test is a synthetic machine stream: the IR's
  16,384-case switch budget makes a public-IR program of that size
  expensive. The `Lower` stage of the error relies on `trimLoopPadding`
  being the only trim.

## Loop constant homes: follow-ups (2026-11-24)

From the constant homes rounds (JOURNAL 2026-11-24 "arm64: loop-invariant
float constants in constant homes"). Files:
`.agents-workspace/tmp/loop-homes-claude-20261124/` (`report.txt`,
`verify/`).

- [x] Wrong code, also on 7cf79e1 before constant homes: a loop whose header
  is the entry block re-executed `OpParam` on every iteration. Fixed
  2026-11-25 (ff25334): `ir.Validate` rejects an edge into the entry block of a
  function with parameters (`docs/ir.md` §5.2, JOURNAL 2026-11-25).
- [ ] FP swaps go through the stack: label homes skip reserved registers, so
  a loop header's FP parameter can move from D29 to D7 and form a D4/D7
  cycle on the latch, which the mover breaks through a stack slot (base does
  so too, 10 times in the same function). Of the 1,547 changed arm64
  listing rows, 13 gain 2 FP spill/reload instructions and 8 lose 2. Repro:
  generator fp+narrow+switch+big seed 36, ext/C/Plat. Break FP cycles
  through a free FP register when one exists; the candidate must pass
  `functionClaims.edgeTemporary(r, destination homes)`, which today only
  matters for GP temporaries (stage 5 of the block-entry design).
- [ ] Graph built without homes: functions with an FP constant operand
  outside any call-free loop, or with more than 64 blocks or 256 labels,
  still build the promotion graph and get no homes (8.8% of generated and
  1.8% of wao compiles; no `workload.All()` cell). Untimed. Time it, and if
  it costs, find a cheaper screen (wider bit sets, or an FP test per cycle).

## Block-entry records and a reservation ledger: follow-ups (2026-11-24)

From the block-entry/ledger round (JOURNAL 2026-11-24 "Block-entry records
and a reservation ledger"; design `.agents/docs/block-entry-and-reservations-design.md`).
Files: `.agents-workspace/tmp/ledger-20261124/` (`report.txt`).

- [x] Use the same claims-filtered registers and scratch for direct jump
  and branch export retries, edge sizing and emission (stage 5, 2026-12-22).
- [ ] Two replanted fault classes are caught only under QEMU: a call-argument
  cycle temporary in a Var home (f818, amd64/ppc64le; arm64 always has a
  spare register) and an unconverted binary32 edge transfer
  (ppc64le/riscv64/loong64). A round touching either must run those
  targets' compile suites under `nyanjit-qemu`.
- [ ] The edge checker skips the hardened bounds clamp on a branch's success
  side (the edge passes the clamped index), so the predicate code of such an
  edge is modelled only through the failure side.
- [ ] `optimized` compile 1.6-2.3x slower than Cranelift speed on loop
  kernels: plan `.agents/docs/optimized-compile-speed-plan.md`; levers 2-5
  approved 2026-11-24, lever 1 (an `ir` entry point) and the target open.

## Per-block pipeline restructuring: follow-ups (2026-11-25)

- [x] Land S1-S3 and in-place threading: landed 2026-11-25 (8ee93f4).
- [ ] S6 as designed was not built: promotion creates no cross-block values
  on the measured programs (see the design doc, "S6 as implemented"). What
  is left in preparation:
  - the reseal (D2, done);
  - a promotion pass that promotes nothing: 3.5-3.7% on the loop kernels,
    0.8-2.3% after ce72d99 (JOURNAL 2026-11-25). The rest is the per-Var
    liveness walks; sharing one block graph between promotion and threading
    would remove more;
  - the Builder's own seal (5.7%), which validates the program again before
    threading.
- [x] D1: the selection verifier cost 6-18% of straight-line optimized
  compiles (JOURNAL 2026-11-25). Landed 2026-11-25 (f3ae626): it runs in the checker
  build (`nyanjit_alloc_check`) and package compile's tests, not in
  production. Consumers that want it, such as wao's runs, build with the
  checker tag.
- [x] D2: landed 2026-11-25 with the existing `ir.Analyze`, no new API.
- [x] Write barriers (2026-11-25): mostly the cost of measuring with
  `GOMAXPROCS=1`, see JOURNAL. GC time against `GOGC=off`:
  - one P: 10-18% on the jitbench kernels;
  - two Ps: 5-9%.

  The lever is bytes per compile, not pointer-free copies. Pooling
  threading's output landed 2026-11-25 (22c184c, JOURNAL 2026-11-25):
  -1.3..-2.1% where it applies, 14-29% fewer bytes. Large programs that
  never thread were +1-3% on CPU 19 with equal instruction counts, a
  code-placement effect accepted at landing. The Builder's sealed program (25% of the
  bytes) must stay: the `Unit` re-lowers from it for `ListingSymbolic`.
- [ ] `allocateAndEmitMode` and `selectProgramBuffers` lose 1-3% to small
  edits (see JOURNAL 2026-11-25). Those results had no instruction counts;
  the pooled threading output showed the same size of change from code
  placement alone. Count `inst_retired` before splitting them.
- [ ] Target (user, 2026-11-25): optimized-tier compile time at or below
  Cranelift `speed` on the jitbench kernels (ratio 1.0; today 1.4-2.1 on
  the loop kernels). See JOURNAL 2026-11-25 "Target set"; the direction
  (rebuild on the baseline engine, or restructure the optimized pipeline)
  awaits the user. Direction A chosen and its design approved
  (`.agents/docs/optimized-on-baseline-design.md`).
- [ ] Optimized-on-baseline: wao at the baseline tier on arm64, against
  the optimized tier, after call-join entry states (JOURNAL 2026-11-26
  "Baseline entry states at call joins keep only the parts the join
  reads"), inline epilogues (JOURNAL 2026-11-27 "Baseline returns carry
  small epilogues"), cold-call pins (JOURNAL 2026-11-27 "Baseline Vars
  take caller-saved registers when the calls are cold"), the smaller
  callee-saved reserve (JOURNAL 2026-11-27 "Baseline Vars take all but one
  callee-saved register in functions that call, on arm64"), scaled
  address folds (JOURNAL 2026-11-27 "Baseline accesses fold
  OpAddScaled-by-1 addresses") and ANDS and shifted-add multiplies
  (JOURNAL 2026-11-27 "Baseline ANDS and shifted-add multiplies on
  arm64"): calls 1.019, memory 0.905, vector 0.950, sqlite 0.994. calls is
  f24 alone, whose remaining differences were measured before.
  The fbench run kernels (JOURNAL 2026-11-28 "Baseline Vars live in
  different blocks share pinned registers"): the baseline is at or below
  the optimized tier on 31 of 34 and, since shared pinned registers, on
  loops too. Left above it:
  - pressure 3.55: an XOR chain that reads 4,000 values computed before
    it; the optimized tier schedules each XOR after its value;
  - many-vars 1.73: 1,000 Vars from `x + i` live together; the optimized
    tier rematerializes them.
  Neither shape is in wao. The optimized tier runs callloop 4 times and the
  workload fp 8 times slower than the baseline; not looked into.
  Left from the profiles (JOURNAL 2026-11-26 "Integer compare peepholes"
  and "f77 stack traffic"):
  - f24's loop iteration is 19 instructions against 15: the back edge's
    stub moving the context from x21 to x0 (moving it to x21 at entry or at
    the call join was slower, JOURNAL 2026-11-27), `sub w0; ...; mov x1, x0`
    where the optimized tier computes the call argument in place, `movn;
    cmp` against `cmn`, and the zero extension of the call result before a
    32-bit use, which the optimized tier drops. The last two are done
    (JOURNAL 2026-11-30 "Baseline compares take negative 64-bit constants,
    and narrow call results skip unobserved extensions"); wao measured the
    first as two extra taken branches per poll on the not-preempted path
    (2026-11-30, calls +2% against a5d0935);
  - sqlite's gap is f340 (cycles +17% before the cold-call pins, -7% since)
    and f412 (+6%: it has 17 Var parts and a call in its hot loop; the
    optimized tier keeps about 16 in registers and saves about 10 around
    each call, the baseline pins 8 since the smaller reserve and leaves the
    rest in their homes; caller-saved overflow pins stored at every call
    cost text +9.5 to +18% and gained less), not
    f77, which runs fewer instructions and cycles than at the optimized
    tier (JOURNAL 2026-11-27). Jump tables for f77's dispatch were tried and
    are time-neutral: the misses stay;
  - `sxtb x; ubfx` against `sxtb w` in f340 and f412 (needs a 32-bit form
    the arm64 assemblers do not export), `mov #k; mul` against `madd`;
  - wao reads an i32 local as `CastUnsigned(Get v)`, used by the bounds
    check and, past its branch, by the address: the baseline copies it
    (`mov x3, x20`) for the next block, where the optimized tier reads the
    pinned register. Treating the cast as the engine's copy did not reach
    the next block and cost a move elsewhere (f864 +16 bytes);
  - OpAddScaled by the access size (`[x, x, lsl #k]` on arm64, `*k` on
    amd64) does not fold; wao does not build it.
  - amd64's baseline tier still emits `mov 3; imul` in collatz, where the
    optimized tier has `lea [x+x*2]`; its `and; cmp 0; jnz` is `and; jnz`
    since 2026-11-28 (every baseline AND form is the ALU AND, which sets
    ZF). Run time unmeasured (arm64 host). On arm64 a 32-bit multiply by 2^k+1
    stays MUL: `Scaled` is 64-bit only and would leave the upper half set.
  - f412 and f77 move by 2-3% with placement alone (byte-identical code when
    only the code before them changes), which hides changes smaller than
    that in their run time.

  Compare immediates by `cmn` and `cbz`/`cbnz` were tried and are correct
  (text -2.4%) but measured time-neutral once placement was held fixed;
  not landed (`.agents-workspace/tmp/icmp-20261126/work`). Address folds cover arm64, amd64 and loong64 (JOURNAL
  2026-11-26 "Address folds on amd64 and loong64"), for OpAdd and, since
  2026-11-27, OpAddScaled by 1; their run time on amd64 and loong64 is
  unmeasured (arm64 host). riscv64, ppc64le and 386 do not fold yet.
- [ ] Shared pinned registers (JOURNAL 2026-11-28 "Baseline Vars live in
  different blocks share pinned registers"): a part's span is a range of
  block indexes, so a part live in two distant blocks holds its register
  in every block between; the liveness walk now covers the parts that get pinned too
  (nested-loops compiles 5.6% slower with identical code); no test fills a
  bank, so the bitset of fully taken blocks is untested (a fault there
  only rejects more parts). Homes are still one slot per part (see "Share
  sibling Var storage in the baseline tier").
- [ ] Flag branches on arithmetic (JOURNAL 2026-11-28 "Baseline branches on
  the flags of arithmetic (arm64, amd64)"): arm64 and amd64 only. Open:
  - the SSA pipeline's flag peepholes not ported yet, whose tests opt into
    that pipeline at the tier switch: the flags of an LSE CAS (arm64),
    CBZ/CBNZ for zero tests (the UnreachableFlags report), and 386's flag
    branches (`TestI386FlagListings`);
  - OR and XOR set ZF and SF on amd64 but are no flag sources (`xor; cmp
    0; je` remains); a 32-bit signed comparison of a SUB's operands never
    fuses, because the Builder sign-extends them first;
  - an overflow test whose anchor's flags are gone recomputes the
    operation into the transit register (one instruction, against the
    XOR chain and compare before);
  - amd64 run time unmeasured (arm64 host).
- [x] Tier switch, C2 of the triage (`sw-20261128/triage/triage.md`): the
  switch prototype sets `u.baseline.program` for every engine-lowered
  unit, so TierBaseline units start answering RegisterScopes, which
  docs/dual-tier-design.md and TestBaselineUnitViews say returns
  ErrUnsupported. Set it only for TierOptimized units.
  Done with the switch (JOURNAL 2026-11-28 "TierOptimized lowers with the
  baseline engine").
- [ ] PreferCompactLoops at the baseline tier (JOURNAL 2026-11-28
  "PreferCompactLoops at the baseline tier"): amd64 LOOP is not ported.
  The optimized tier emits it only for `dec rcx ; jnz` after moving a
  label-parameter counter to RCX, and no test checks it; the baseline
  would need to steer counters into RCX, which its pins avoid for shift
  counts. Port it only if a consumer asks; LOOP is slower than DEC/JNZ on
  current Intel cores. The CTR pass's register check is conservative (any
  field naming the counter counts).
- [ ] Callee-saved registers outside the allocator (JOURNAL 2026-11-28
  "Baseline C entries save callee-saved registers their calls clobber"): a
  custom call effect that clobbers a callee-saved register the allocator
  never uses (riscv64 X8 and X9) is not saved by either pipeline: the
  baseline engine saves only the callee-saved registers it allocates (and
  reports X9 as clobbered), and the SSA pipeline's check covers allocatable
  registers only (its report omits X9, so it claims the register is
  preserved). Reject such an effect, or save the register.
- [ ] Pinned FP constants (stage 2, JOURNAL 2026-11-26 "Stage 2: pinned FP
  constants"): arm64 only. Open: amd64 and loong64 (a 64-bit FP constant
  costs a GP materialization and a move there; measure first, amd64 can use
  a memory operand); uses at depth 0 of a pinned key still load the
  literal; a binary64 and a binary32 constant with equal bits take two
  registers; GP constants that do not fold (`mov x17, #-1314; cmp`) are not
  pinned.
- [ ] Deferred FP compares (stage 3, JOURNAL 2026-11-26 "Stage 3: deferred
  FP compares"): arm64 only. Open: integer compares (design section 2.4
  item 3; little to gain on wao, where they already fuse with their branch,
  JOURNAL 2026-11-26 "Integer compare peepholes"); amd64 and loong64; no test
  catches one lock per leaf instead of one per branch in `loadDeferred`
  (it needs a reload at the branch to evict another leaf's operand).
- [ ] Call-join entry states (JOURNAL 2026-11-26 "Baseline entry states at
  call joins keep only the parts the join reads"): the rule runs on every
  target, but run time is measured on arm64 only. No test catches dropping
  callee-saved parts as well (it costs stores on the other path, not the
  reloads the listing test counts). Cross-block values keep every live-in
  register (the same rule for them was slower). Joins without a call stay
  as they are: a rule by predecessor count also changed call-free joins
  and slowed memory.
- [x] `TestVariableSlotsSortScaling/wide` (optimized tier) failed twice at
  about 66x in full instrumented `./compile` runs (poison, alloc_check), once
  on a tree without the stage 2 change; it passes alone and on reruns. Make
  its timing robust to the heap the earlier tests leave. With inline
  epilogues (JOURNAL 2026-11-27) it failed in 3 of 4 full uninstrumented
  runs at 65x: the small case ran faster (27 against 61.6 µs), the large
  one took the same 1.75 ms.
  See the paired timing fix above and the 2026-12-14 journal entry.
- [ ] Cold-call pins (JOURNAL 2026-11-27 "Baseline Vars take caller-saved
  registers when the calls are cold"): arm64 only; the other targets keep
  callee-saved pins in functions that call. The limit of 4 calls was chosen
  within about 0.4% of noise. Each call stores and reloads every pinned
  register it writes, live or not: storing only parts live after the call,
  and skipping a reload the function's return follows, would trim the error
  paths. FP Vars keep callee-saved registers. A value read before a cold
  call and used after it still moves to a callee-saved register, which then
  costs a save in every invocation.
- [ ] Callee-saved reserve (JOURNAL 2026-11-27 "Baseline Vars take all but
  one callee-saved register in functions that call, on arm64"): arm64 only;
  the other targets keep three free (amd64's C ABI has five callee-saved
  general registers here, where the trade differs; measure before
  changing).
  wao memory and vector moved +0.2 to +0.3% in f1053, whose hot loop is the
  same code in other registers (placement, unexplained beyond that).
  Caller-saved overflow pins would pay only with a per-call liveness of
  pinned parts, storing and reloading the ones live across each call.
- [ ] Inline epilogues (JOURNAL 2026-11-27 "Baseline returns carry small
  epilogues"): the 36-byte cap was chosen on arm64, and run time is
  measured there only. The restores are one load each; paired loads and
  stores (`ldp`/`stp` on arm64) would halve the epilogue and the prologue.
  Also measured in that round and not taken up: a cross-block value live
  out of a block that calls prefers a callee-saved register where it is
  defined, as `liveAcrossCall` does within a block: wao text -2.1%, calls
  -0.2%, sqlite about -1% on a loaded host. Measure it on a quiet host with
  instruction counts.
- [x] LoongArch byte emission skips listing operands. Only TextAssembler
  exposes Text(), as on the other five targets. TestAssemblerParity covers
  the common output contract in backend CI. Baseline scalar SHA-256 dropped
  from 81,478 to 852 allocations per compile. (2026-12-14)
- [x] CI checks that each of the seven project tags selects an expected
  Go file. The review setup also checks scratch_poison.go before building
  the poison and race variants. (2026-12-14)
- [ ] The jitbench `tiny` kernel is +0.2% after the round (within the CPU 19
  control); recheck at landing.

## TierOptimized on the baseline engine: follow-ups (2026-11-28)

JOURNAL 2026-11-28 "TierOptimized lowers with the baseline engine".
`compile.Lower` at TierOptimized lowers with the baseline engine and passes
programs with vector operations, and programs the engine refuses, to the
SSA pipeline. Tests of SSA peepholes the engine does not have opt into the
SSA pipeline with `compile.WithSSAPipeline(t)` and a comment naming the
peephole; porting one removes its opt-ins.

- [ ] SSA peepholes and allocation choices the baseline engine lacks, with
  the tests that opt in for them:
  - arm64: FMOV #imm8 and MOVI #0 float constants
    (`TestARM64FMOVImmediateFloatPair`, `TestARM64FMOVImmediateReportedClobber`,
    `TestARM64FloatConstantPoolForms`); flags kept across an LSE CAS
    (`TestARM64LSECASPreservesEarlierArithmetic`); 32-bit immediates for
    signed literals (`TestARM64NarrowAndLogicalImmediates`); W-form sign
    extensions and MADD (`TestARM64WordSignResultWidth`,
    `TestARM64MulAddResultWidth`); CBZ/CBNZ zero tests outside
    PreferCompactLoops (`TestVarSumListingMatchesLabelLoop`) and W-form
    branches on narrow call results (`TestNarrowCallARM64BranchOnly`);
    fused float predicate trees (`TestFloatPredicateTreeKeepFlagWrites`,
    `TestFloatPredicateTreeKeepsSharedBoolean`,
    `TestFloatPredicateTreeTrailingCompare`);
  - amd64: LEA for additions with dead flags
    (`TestAMD64AdditionWithDeadFlagsUsesLEA`) and multiplies by 3, 5 and 9
    (`TestConstantMultiplyUsesAddressArithmetic`); immediate operand forms
    (`TestAMD64BinaryImmediateSelectionAndExecution`,
    `TestAMD64NarrowBinaryImmediates`); carries kept across INC and DEC
    (`TestAMD64CarrySurvivesDecrement`); branches on 8- and 16-bit flags
    (`TestSignedArithmeticFlagsAcrossWidening`); FP value residency
    (`TestFPResidencyChainKeepsValuesInFPRegisters`);
  - 386: FP Vars in XMM (`Test386FPVarLoopStaysInXMM`); the FP literal pool
    (`Test386FloatLiteralInstructionBudget`, `TestFloatLiteralPoolListings`,
    `Test386LiteralPoolRebinding`); LEA for dead-flag additions
    (`TestI386AdditionWithDeadFlagsUsesLEA`); byte registers and stores
    (`TestI386BytePreference`, `TestI386ByteStore`); branches on arithmetic
    flags and AND (`TestI386FlagListings`, `TestI386MaskListings`);
    zero-extension elision after masks (`TestI386NarrowAfterMask`); shifts
    for 64-bit scaled multiplies (`TestWideScaled386`); immediate forms
    (`Test386BinaryImmediateSelectionAndExecution`); exact XMM clobber
    reports (`Test386ScalarFloat`; the engine reports XMM0-XMM3 scratch);
  - ppc64le: branches on record-form CR0 and XER carries
    (`TestPPC64CRResultPredicates`, `TestPPC64DecrementLoopReusesCR0`,
    `TestPPC64XERCarryAndBorrowPredicates`, `TestPPC64ImmediateBorrowWidthRules`,
    `TestPPC64LogicalOperationPreservesCarryPredicate`,
    `TestPPC64ComparePreservesIndependentCarry`,
    `TestPPC64ComposedZeroSignCarryPredicates`,
    `TestPPC64WideHighWordResultFlags`); native carry chains
    (`TestPPC64WideNativeCarryChainsAndProducts`); MADDLD
    (`TestPPC64CPUAssemblyFusion`); indexed address folds
    (`TestPPC64IndexedAddressingAndSpecialReportSnapshots`); FP register
    choice (`TestPPC64FloatingArithmeticAndFMA`);
  - riscv64: Zbb ANDN (`TestProfileInstructionSelection`); FP Var residency
    (`TestFPVarAndLabelHomes`); indexed loads that reuse a dead base
    (`TestRISCV64IndexedLoadReusesDeadBase`);
  - loong64: FP leaves without the general transit register
    (`TestLoong64FloatingArithmeticAndFMA`);
  - all targets: FMA contraction (`TestCPUProfileCompatibilityOptions`,
    `TestCPUProfileCrossEmission`, `TestCrossAssemblyAMD64FMAFeatures`,
    `TestLoong64FMAContraction`,
    `TestPPC64DeferredMultiplyAddContractsWithOneRounding`); FP data loads
    and stores off arm64 (`TestFPDataMemoryExactBits`); the inline math
    instruction budgets on riscv64 and loong64
    (`TestInlineMathInstructionBudgets`); sibling Var and label slot
    sharing (`TestVariableSlotsManagedFrame`, `TestLabelSlotsShared`; see
    "Share sibling Var storage in the baseline tier").
- [x] 386 frames and `Code.Call`: `Code.Call` on 386 runs a frame of at most
  240 bytes. The engine's frames are larger than the SSA pipeline's for
  some programs (336 against at most 240 bytes in `TestNarrowMemoryDataPressure`
  and `TestVarEdgeAcrossForeignCall`), so a TierOptimized program that ran
  through `Code.Call` before the switch can fail there now; Lower succeeds
  and the error comes from the call. The two tests opt into the SSA
  pipeline. Open: whether TierOptimized falls back for such frames, or the
  engine's 386 frames shrink.
  Done 2026-11-28 by the fallback (JOURNAL "TierOptimized keeps frames Bind
  accepts"): a goroutine-stack entry whose engine frame Bind refuses takes
  the SSA pipeline's unit when that one fits, on every target; the two
  tests run on the engine's tier again.
- [ ] Smaller baseline frames, which would leave the fallback above to fewer
  functions (176 corpus rows on the six targets take it, all scaling
  workloads and Go-managed `calls+vars+big` programs):
  - 386 slots are 8 bytes for every value ("Engine slots are 8 bytes on
    every target", baseline_stack.go), so a 32-bit value takes twice the
    SSA pipeline's frame space; 4-byte slots for narrow values touch stack
    areas, Templates, the allocation checker, x87 scratch and XMM spill
    widths;
  - entry-state slots of block-local label parameters are never shared
    between blocks (24 of the 40 slots in `TestVarEdgeAcrossForeignCall`);
    like registers, they could be, since such a parameter is dead outside
    its block (cross-block parameters use the slot as their home);
  - a function that fits neither pipeline's frame compiles twice.
- [x] Streams at TierOptimized still record for the SSA pipeline, and a
  Builder bound to a TierOptimized Target seals a program and lowers it, so
  the tier compiles a Builder's function 1.5 to 2 times slower than
  TierBaseline streams it (jitbench tiny 2.58 against 1.71 us, chain1000
  462 against 225). Streaming into the engine while keeping the program
  for the SSA fallback would close most of it.
  Done 2026-11-29 (JOURNAL "TierOptimized Streams lower with the engine as
  segments arrive"): the engine lowers each segment as it arrives and the
  recording is still sealed, since the engine does not check what sealing
  does (next item). jitbench 0.86-0.97x (tiny 2.07, chain1000 391 us); the
  tier is now 1.3 to 1.9 times slower than TierBaseline, the rest being
  the recording (20% of chain1000) and validation (21%).
- [x] The baseline engine does not check what ir.Seal checks, though the
  Stream documentation says Segment and Unit check what they receive
  (JOURNAL 2026-11-29). Of 213,619 mutated segment streams (workloads and
  irconform, three targets) that sealing rejects, TierBaseline Streams
  lower 114,511: 99,523 carry a value in a field the operation does not
  use, and 14,988 break a rule (operand widths, undefined or undominated
  values, unbound labels, Vars out of scope, edge fields on returns).
  TierOptimized Streams seal and are not affected. Checking in the engine
  what sealing checks would also let TierOptimized Streams skip the
  whole-program validation (21% of chain1000's compile).
  Done 2026-11-30 (JOURNAL "TierBaseline Streams check every IR rule with
  Func.CheckSegments"): exact checks cost too much to run always, so
  `Func.CheckSegments` (approved) turns them on, and the Stream
  documentation says a TierBaseline Stream otherwise checks what the
  engine relies on.
- [ ] `Func.CheckSegments` costs 1.02 to 1.5 times a TierBaseline Stream's
  compile time (JOURNAL 2026-11-30): 1.06 to 1.14 on straight-line code,
  1.3 to 1.5 on functions with many Vars and scopes, where the Var, scope
  and label tracking alone is 1.28 to 1.46. Folding the Var and scope rules
  into the engine's own Get, Set and scope handling would remove most of
  the second, and would also speed up TierOptimized Streams, which run
  the checker while their engine lowers (JOURNAL 2026-11-30 "TierOptimized
  Streams check with the engine's checker instead of sealing").
- [x] The arm64 and amd64 baseline engines panic on valid programs, at both
  tiers ("baseline: value 3 has no location"; HEAD's `compile.Lower` too):
  an overflow test the engine fuses into its branch (an OpMul's high
  product against its sign word on amd64, an OpAdd's or OpSub's XORs and
  AND on both) whose value is also passed to a successor, or read by
  another leaf of the predicate. The value gets no code. irconform
  `control/overflow-mul-64-check` with the overflow block's Result set to
  3 or 4 is one. Raw IR only: the Builder never shares those values.
  Done 2026-11-29 (JOURNAL "A fused overflow test's values used
  elsewhere keep their code"): markOverflowLeaves leaves such a value
  unmarked; listings unchanged elsewhere.
- [ ] Jump tables: TierOptimized lowers switches as compare trees outside
  the SSA pipeline (baseline jump tables were measured time-neutral on wao
  and dropped, JOURNAL 2026-11-27).
- [ ] The fbench run kernels above the former optimized tier, now
  TierOptimized's own: pressure 3.55 and many-vars 1.73 (see
  "Optimized-on-baseline" above).

## Checkpoints: follow-ups (2026-12-06)

Phase 1 (resume records, the sequence layer, the control primitives) is in
(JOURNAL 2026-12-06 "Checkpoints: resume records, the sequence layer and the
control primitives"). Open:
- phase 2 (ReturnAddress and FrameAddress) is in (JOURNAL 2026-12-06
  "Frame values: return and frame addresses (checkpoints phase 2)").
  Phases 3 and 4 need their own approval and wait for nyancc's numbers:
  ThreadPointer and TP-offset relocations for executables; frame
  descriptions for `.eh_frame`;
- a Go-ABI or ContextNative function with ReturnAddress never takes the SSA
  fallback a frame above the goroutine-stack Bind limit would otherwise
  take: the engine's unit is returned as is;
- floating-point control state is not saved across a resume (MXCSR control
  bits and the x87 control word, FPCR, fcsr, FPSCR), as glibc's setjmp does
  not; decide whether to save it;
- ppc64le VRSAVE is saved following glibc; the ELFv2 text on preserving it
  was not found;
- a checkpointing function reuses no spill slot at all, not only for values
  live across a checkpoint: larger frames than needed;
- the allocation checker treats a sequence record as having no effects, so
  checkpoints are not checked in the `nyanjit_alloc_check` build;
- 386 operands built at 64 bits (the low 32 bits count) are covered by
  lowering tests only, not by execution;
- a program with vectors and checkpoints is scalarized at both tiers.

## Go pointer stores: follow-ups (2026-12-06)

The write barrier is in (JOURNAL 2026-12-06 "Go pointer stores with Go's
write barrier (for Ekuma)"). Open:
- each new Go release: re-verify `gcWriteBarrier`'s register convention and
  clobbers, re-measure the barrier chain's frames, then widen the
  `go1.27 && !go1.28` constraint;
- entry through `Code.Call` into a ContextNative function with
  OpStorePointer is untested (the frame cap budgets for its gateway);
- the online allocator (an internal switch) falls back to the direct walk
  for programs with OpStorePointer;
- a lost type descriptor through an interface's type word cannot be shown
  by the tests (reflect caches the types they build).

## Go-ABI requests from nyancc: follow-ups (2026-12-06)

The user's decisions (JOURNAL 2026-12-06 "Stack areas in Go-managed
functions that call (R1 step 1)"): R1 including by-value records and
outbound blocks; R2 (generated split prologues and generated-to-generated
Go calls, reversing V1) after the write barrier; R3 general multi-results
(Go callers may receive an error interface); R4 full Go assembler text.
Open:
- R1 step 2, the area bridge, is in (JOURNAL 2026-12-07 "The area bridge:
  C calls with stack addresses from Go-managed functions (R1 step 2)").
  Open: the prologue-growth test cannot show that the bridge's own
  `morestack` fired; the alignment fault is caught only off arm64; narrow
  stack-derived C arguments are rejected rather than passed;
- R2 is in (JOURNAL 2026-12-07 "Split prologues and generated-to-generated
  Go calls (R2; V1 reversed)"). Open: Go 1.26 unverified (other releases
  keep the pre-R2 behaviour); the split-entry registry keeps one small
  entry per bound split Code for the process lifetime (security review I8);
  a concurrent stress test of Close against Bind and BindGroup; the
  fallback tested off arm64 only by the tagged suites; leaf exemption from
  the check, measured first; a slow path beyond the 1 MiB branch reach
  fails to encode instead of relaxing; profiling signals inside the slow
  path untested;
- R3 (call-boundary Signatures, r3-20261207/proposal.md rev 2, approved):
  stage 1, the byte-identical refactor, is in (JOURNAL 2026-12-07
  "Call-boundary Signatures (R3 stage 1: the byte-identical refactor)").
  Stage 2, extension by kind, is in (JOURNAL 2026-12-07 "Call-boundary
  Signatures, stage 2: extension by kind at C boundaries"). The 386
  CallWithEffect refusal and nyancc's 2026-12-07 items are fixed (JOURNAL
  2026-12-07 "Small fixes: 386 call effects, custom clobbers, error wording,
  rounded stack addresses, over-aligned areas"). Open: about 40 internal SSA
  register-shape checks still return bare ErrBackendLimit; stage 3, multiple
  results (OpCallResult, Return/Results/Call of N words, per-word float
  lists, 386 ABI0 packing, the Bind signature encoding with kinds, Func and
  LeafFunc accepting by-value aggregates), the WordPointer width rule (a
  non-pointer-width WordPointer lowers as an integer today) and the 386
  result-location shape; the pointer-liveness check for WordPointer
  results; removing the derivable *Registers string lists;
- R4 (Go assembler text, r4-20261207/proposal.md, approved with the hybrid
  WORD form): after R3;
- OpStorePointer's stack-address ban follows Vars and label parameters but
  not memory: a stack address stored and loaded back in a non-managed or
  leaf function is not caught;
- the ppc64le C-context managed execution test is skipped: the entry's
  saves exceed the 640-byte managed frame limit (R2 lifts the cap).

## SSA-pipeline arm64 C frames: follow-ups (2026-12-07)

The SSA pipeline's arm64 C frames use the frame record (JOURNAL 2026-12-07
"Miscompile: SSA-pipeline arm64 C frames kept X29 below SP"). Open:
- frame invariants are checked per pipeline by dedicated tests only: a
  corpus-wide check (every arm64 C frame: X29 equals SP after the prologue,
  nothing stored below SP across a call) would have caught this class at
  both tiers; the CFI round's per-instruction oracle can serve.

## Multiple results: follow-ups (2026-12-08)

Stage 3 of R3 is in (JOURNAL 2026-12-08 "Call-boundary Signatures, stage 3:
multiple results and by-value Go aggregates"). Open:
- the SSA pipeline spills and reloads every further result word and routes
  every multi-word return through one exit: correct, not fast;
- 386 programs with packed words or several results take the baseline
  engine at both tiers; the SSA 386 path keeps one word per stack slot;
- a 128-bit C result through the Go-managed gateway is still a backend
  limit;
- engineOnlyInput validates 386 Go programs twice in Lower;
- the derivable *Registers string lists (R3 decision 7) are still to be
  removed.

## Stack probes: follow-ups (2026-12-08)

Frames over 4 KiB are probed (JOURNAL 2026-12-08 "Stack probes for frames
over 4 KiB"). Open:
- an end-to-end test of a probed ContextExternal frame in a C-linked
  executable (Docker with GCC), as the design proposed;
- 386's GoFrame records no SP change for the pushes during the probes
  (pre-existing; the runtime enters frames only at call-return PCs);
- the ppc64 Go layout with frames over 32,764 bytes uses r12 for the LR
  offset (pre-existing).

## Frame tables: follow-ups (2026-12-08)

Unit.FrameTable is in (JOURNAL 2026-12-08 "Frame tables for unwinding
through generated code (Unit.FrameTable)"). Open:
- `-tags nyanjit_no_goregister`: the compile tests no longer build
  (split_stack_linux_test.go and the multi-result tests assume the split
  gate); fix, and add the tag to the landing gate;
- ppc64le BCL windows in frameless functions are Undefined rows; describing
  them needs a register-in-register rule (DW_CFA_register), a separate API;
- workspace (StackNoUse) units keeping callee-saved registers in the
  workspace are refused (all of them on 386);
- rebuild R2's goUnwind tables on the frame-table walker (decision 9);
- libgcc's treatment of the ppc64le CR fields matters only for raise and
  forced unwind, which no test covers.

## Native IR type: remaining stages (2026-12-08)

Stages 1-2 are in (JOURNAL 2026-12-08 "Width-neutral native IR type, stages
1-2"). Open, in order:
- in-engine resolution: done for the baseline engine (JOURNAL 2026-12-09
  "Native widths resolved in the baseline engine, not by copy"); still
  copied on the SSA pipeline, the whole-program vector legalizer, a
  Stream's scalarizer, RegisterScopes and Emitter fragments; convert them
  if native vector or Min/Max programs become common;
- stage 3: done (JOURNAL 2026-12-09 "Native IR type, stage 3: the Builders
  emit native values"); compile.SelectProgram does not resolve native
  widths, so its callers must Resolve first (document or resolve there);
- stage 4: done (JOURNAL 2026-12-10 "Native IR type, stage 4: 386 code
  from native programs"); 386 saved-register frames done for the engine's
  C frames (JOURNAL 2026-12-10 "386 frames push only the callee-saved
  registers they use"). Open: stage 2, the SSA pipeline (still four pushes,
  leaves included) and optionally Go-managed/Go-ABI frames
  (GoFrameSaved); the host optimized tier's +1-2% compile time on small
  kernels with equal instruction counts (re-measure on a quiet host);
- stage 5: the remaining docs.

## nyancc: spill-storage cap (2026-12-08)

compile/compiler.go maxSpillSlots caps spill storage, stack areas and
Var/parameter reservations included, at 4,096 words per function on every
target: 16 KiB on 386, 32 KiB on the 64-bit targets. nyancc hits it on 386
with two 16 KiB local arrays. Frames up to 1 MiB are probed now, so raise
the cap (a design round: what the word count protects per target, offsets
and encodings) or document it as intended. Needs the user's decision.

## Async-safe scopes: follow-ups (2026-12-09)

Stage 1 is in (JOURNAL 2026-12-09 "Async-safe scopes: asynchronous
preemption of marked managed code (stage 1)"). Open:
- stage 2: done (JOURNAL 2026-12-09 "Async-safe scopes, stage 2: the SSA
  pipeline honours the mark");
- ppc64le vector and CTR-loop code: done (JOURNAL 2026-12-10 "Async-safe
  scopes on ppc64le vector and CTR-loop code"); open: power8 X-form vector
  home accesses cost an extra li each (use a base register); hardware
  preemption latency of vector-heavy marked loops is unmeasured;
- Go 1.26 (the user: later, if easy): asyncPreempt matches 1.27.4 on these
  paths (1.26 does not save loong64 FCSR0, which nyanjit never writes), but
  managed frames themselves are gated to Go 1.27 since R2;
- optional: a report bit for marked code the compiler left unsafe (ppc64le
  vector and CTR-loop functions, SSA-lowered code);
- the dynamic tests do not catch prologue, out-of-line or write-barrier
  windows marked safe; the static checks are the guard and must stay on.

## Examples round: findings (2026-12-10)

From writing examples/vectors (JOURNAL 2026-12-10 "Examples for vectors,
write barriers, preemption, checkpoints and unwinding"):
- docs/simd-design.md says floating vector lanes are unsupported; README
  says they are supported: reconcile;
- float32 lane multiply and add scalarize on loong64 and ppc64le, and the
  int32 lane multiply on amd64 (SSE2 has no pmulld): candidates for native
  or expanded forms;
- 386 keeps vectors native only in straight-line programs; vector loops
  scalarize there;
- Report.VectorOperations lists an OpLabelParam entry under VectorsOff.

## purego dependency (2026-12-10)

backend/execution still depends on github.com/ebitengine/purego on Linux:
- every Go-to-C transition uses purego.SyscallN: CallForeign
  (foreign_words_linux.go, the ContextGoManaged C gateway and foreign
  calls), float-argument calls (float_foreign_linux.go) and the riscv64 and
  loong64 aligned-stack entry (foreign_aligned_linux.go);
- C-to-Go callbacks: RegisterForeignCallback is purego.NewCallback
  (foreign_linux.go);
- implicitly, purego's fake-cgo runtime hooks: in a CGO_ENABLED=0 binary
  runtime.cgocall and callbacks from C threads work only because importing
  purego installs them;
- incidental: go_target.go's list of forbidden Go call targets names the
  purego package, and tests use purego.Dlopen/Dlsym.
The fast-call design round (fc-20261210) replaces SyscallN on the hot paths
with a runtime.cgocall thunk, as ../pythago/py/ccall.go does, which still
needs the fake-cgo hooks. Removing purego entirely means also replacing
NewCallback and providing our own fake-cgo hooks: assess separately (more
runtime coupling, version-gated like goregister).

## examples/vectors under nyanjit_alloc_check (2026-12-10)

- [x] TestVectorsExample verifies scalar loads under nyanjit_alloc_check and
  native SIMD loads on supported hosts in regular builds.

## Spin hints and test flakes (2026-12-10)

- Hints (JOURNAL 2026-12-10 "Spin hints"): Yield was left out (arm64 yield
  measured as a nop); add it if a front end needs an SMT yield distinct
  from SpinPause.
- [x] TestBaselineDeadInitialListing replays the same blinding keys and
  compares full hardened listings.

## Performance queue from nyancc and nyanvm (2026-12-10)

nyancc's arm64 gaps (its docs/PERF-GAPS.md) and nyanvm's code-quality
findings (its TestCodeQuality yardstick), scheduled by the user:
- H2 switch jump tables: done (JOURNAL 2026-12-10 "Jump tables for dense
  switches in the baseline engine"); 8-case tables grow 5-15% on riscv64
  and ppc64le;
- H4 dead Var homes zeroed in leaf frames, add+ldr instead of ldr [sp,#n],
  with nyanvm's B6 and F3 (address and vector-offset folding);
- H3 32-bit compares, parameters and results sign/zero-extended, with
  nyanvm's B2 and B7;
- peepholes: B4 subs flag reuse, B8 ubfx, B9 tbz, Add(x, 0);
- B3 loop-invariant values spilled on back edges;
- H1 [direct symbol calls](README.md#direct-calls-in-object-code) are
  implemented for external code on arm64, amd64 and 386. The separate
  arm64 adrp+add data-address form remains open.

## Go releases (2026-12-10)

Go-managed code supports Go 1.26 and 1.27 (JOURNAL 2026-12-10 "Go 1.26 for
Go-managed code"); the nyanjit_no_goregister test build is fixed. Open: the
landing gate should run a Go 1.26.11 lane (host suites, the write-barrier
build, vet, a 1.26/1.27 listing comparison), with GOROOT set explicitly
(mise exports 1.27's); the e2e image still carries 1.26.9 and 1.27.2; for
Go 1.28 follow the per-release checklist in ARCHITECTURE.md ("Verified Go
releases").

## Fault maps: stage 2 and follow-ups (2026-12-10)

Stage 1 is in (JOURNAL 2026-12-10 "Fault maps: loads and stores that resume
at a handler"). Open: split vector accesses (a TierBaseline Stream
scalarizes vectors, so nyanvm's streamed SIMD functions are refused),
atomics, folding a following extension into the access, destination hints
(nyanvm's memcpy keeps 4 vector moves on the back edge), the SSA pipeline;
nyanvm's F2 (cheap address expressions recomputed in a TermAccess
successor, and ldp q pairing) and F3 (vector offset folding, with B6).

## Call effects and Wrap (2026-12-10)

Done (JOURNAL 2026-12-10 "Call effects: callee-saved registers restored,
reserved ones rejected, foreign.Wrap"). Open: ppc64le VRSAVE in an effect is
refused (Wrap cannot save it without a machine operation); the listing
corpus has no program with a widened effect, so only the dedicated tests
cover these paths; vet for linux/ppc64 (big-endian) fails on some test files
(undefined Emit, scenarioTraceBuffer, bfCode, scenarioWidths), on main too.

## Calls between Go and generated code (2026-12-11)

Done (JOURNAL 2026-12-11 "Faster calls into and out of generated code;
Code.Call1..Call4 and Lease"). execution.Batch landed 2026-12-11. Open: purego removal stages A (callbacks)
and B (own cgo hooks, the nyanjit_no_fakecgo tag; nopg-20261210); a
callback round trip is still ~235 ns, mostly purego's reflect dispatch
(stage A of the purego work targets it); _cgo_topofstack verified on Go
1.27.4 only: check under 1.26 in the gate's 1.26 lane.

## Compile cost of nyanvm translations (2026-12-11)

Done: small-function fixed cost (JOURNAL 2026-12-11). Open: regions (10 of
166 nyanvm translations) are about half of its compile time, mostly edge
state transfer (forEachEndPart); the replay corpus is in
.agents-workspace/tmp/smallfn-20261211/corpus. The listing harness is not
deterministic under NYANJIT_INTERNAL_OPTIMIZED=ssa: five arm64 rows
(gm/Go/Plat scenario/7/*/arity6) embed a runtime address in a movz/movk pair
that changes per process; find where it comes from and make the rows stable.

## Baseline loops: back-edge stubs (2026-12-11)

Open (JOURNAL 2026-12-11 "B3: tail calls and natural loops"): blocks entered
only by back edges in layout order get fixDefault's all-homes entry state,
so every edge into them stores each dirty part and the loop reloads them
(nyanvm qsort 0x401de0: a 10-store stub and ~13 reloads per iteration, up to
10% of qsort). Needs a design round (predicted entry states for blocks no
forward edge reaches, or emitting a loop header before its back edges),
building on the block-entry ledger. OpParam values (nyanvm's cpu, mem) are
never pinned and are reloaded inside loops; the variants tried gained
nothing.

## Peepholes: open items (2026-12-11)

From JOURNAL 2026-12-11 "Peepholes": B8 and S2's compare-with-zero landed
with their FORMS rows (JOURNAL "Bit-field extract, vector compare with
zero"); B9 (tbz/tbnz) landed in the arm64 SSA pipeline in 6b0c3b9.
Targets without a single-bit branch form still use separate tests. `mov vd.8b, vn.8b`
for clearing the upper half landed too. nyanvm's S1 (pairwise min as uminp) awaits the user's choice between
a lowering pattern and new Builder operations.

## Loop alignment default: costs (2026-12-11)

The 16-byte default (JOURNAL 2026-12-11) costs compile time (jitbench loop
kernels +2 to +5.4%, the nyanvm small-function corpus +1.7%), code size
(+0.9 to +3%) and two placement-sensitive run cells (jitbench pressure
64-bit +1%, nyanvm memcpy +2% against no padding). The user accepted them
and asked for them to be worked on: the compile cost of small functions is
gone (JOURNAL 2026-12-11 "Loop alignment: compile cost"); loop kernels keep
+1 to 2%; the run cells are X925 header placement (4 mod 8 fastest), which
no 16-byte multiple reaches without changing the approved rule.
nyancc must map -fno-align-loops to LoopAlignment 1.

## 32-bit compares: open items (2026-12-11)

SSA word-width predicate leaves and value comparisons landed in 6b0c3b9.
Remaining work on merged extensions and allocation follows.

amd64 and ppc64le keep 64-bit compares for a SignExtend(64<-32)
merged with an inner SignExtend(32<-8) (amd64 would need a movsx r32 FORMS
row); one generated program's amd64 listing grew by an allocator reshuffle
(gen/calls+sys+vars+wide+fp+narrow+switch/1).

## Flaky tests (2026-12-11)

Five arm64 listing rows under NYANJIT_INTERNAL_OPTIMIZED=ssa
(gm/Go/Plat scenario/7/*/arity6) differ between two runs of the same tree,
and gm/Go/Plat rows differ between binaries: a Go function's absolute
address appears in the listing.

## purego removal: stage B (2026-12-11)

Stage A (own callbacks) landed (JOURNAL 2026-12-11 "Own foreign callbacks").
Stage B supplies Linux cgo hooks on all six targets. Builds without cgo
that link a second provider must use `nyanjit_no_fakecgo`. The modules no
longer depend on purego. Its trampolines remain excluded from CallGo when
another provider is present. See the runtime notes in
[the backend guide](backend/README.md).

Flake to watch: once, the full 386 compile suite
under QEMU died with "fatal error: index out of range" in the GC's stack
scan (stackScanState.getPtr) of a goroutine ~24,000 frames deep in
TestStackAddressManagedCalls (GOGC=1); no callback or C frame was on any
stack involved, and 13 full runs of the stage A tree and 10 of the previous
main then passed. A full 386 compile run takes ~13 minutes: give run.sh
NYANJIT_TIMEOUT=3600 or more.

## Register preservation under nyanjit_go_write_barrier (2026-12-11)

- [x] Investigated under load in 4ee1c0d. The raw preservation probe now
  rejects split managed entries. The original transient did not recur in
  4,000 targeted repetitions or 20 passing full suites.

## Signed 32-bit values: open items (2026-12-12)

SSA signed word comparisons and parameter extension work landed in 6b0c3b9.
amd64 keeps `movsx r64,[m]; mov
r32,r32` for a sign-extended byte load feeding a word compare (a movsx r32
load form would need a FORMS row). nyancc's
signed_compare.c is bound by branch mispredicts where gcc if-converts to
csel: a lead for if-conversion in the baseline engine.

- [x] Fold signed 32-bit indices into arm64 scaled adds and naturally
  scaled 32- and 64-bit integer loads in the shared engine (2026-12-13).
  See JOURNAL "Arm64 signed array indices".

## Shared-engine compile speed (2026-12-12)

- [x] Evaluate the [compile speed plan](.agents/docs/shared-engine-compile-speed-plan.md).
  One-word liveness, shared Unit options and compact recording landed.
  See the follow-up below and JOURNAL "Shared-engine compilation measurements".
  The combined trial missed the three proposed time goals.

## Shared-engine performance follow-up (2026-12-12)

- [x] Evaluate cross-block use deduplication, one-word liveness, Unit size
  and optimized Stream recording. See [Performance](README.md#optimized-stream-compilation).
- [x] Profile late SSA fallback and first and repeated RegisterScopes calls.
  Decode compact rows directly into fresh instructions.
- [x] Trace TestPrepareScaling growth. Skip owner scans when a loop has no
  swap candidates and dependency scans above the highest move source.
- [x] Repeat deep-scope-loops and outer-values-threaded on a quiet host.
  Both passed twice at 1510633 with the unchanged 2.3x limit.
- [x] Reduce repeated work in nested-loops. Reuse single-entry loop
  summaries, propagate long live ranges by word and collect out-of-order
  alignment sites in layout order. See [nested loops](README.md#nested-loop-compilation).

## Second compile speed experiments (2026-12-12)

- [x] Validate the three scratch trials from JOURNAL "Second compile speed
  experiments" before adoption. Separate vector scratch reuse from skipping
  capacity estimation and compaction. Check high expansion, retention after
  alternating sizes, fallback and concurrent ownership. Split operand
  unrolling from the entry-value shortcut and retest single-use fan-out.
  Verify arm64 branch boundaries with padding and compare retired instructions
  to control for placement. Run six-target output and scaling comparisons.
  Validated on arm64. Keep engine-only bounded
  reuse without compaction, both operand changes and the arm64 scan guard.
  Keep capacity estimation and leave PGO optional. Measurements and
  regressions are in [.agents/docs/second-compile-speed.md](.agents/docs/second-compile-speed.md).

## Third compile speed experiments (2026-12-12)

- [x] Validate the candidates in JOURNAL "Third compile speed experiments
  on 9e155ad". Start with alloc.diff and mem.diff independently and together.
  Check label parameter rejection including native vectors, isolate unused
  parameter widths from frame reporting, and control for placement on the
  weaker candidates. Measure validation on functions without outer uses,
  check bounded retention and target lifetime, and run six-target parity,
  race, poison, allocation checks, both integer widths and scaling before
  adopting the combined prototype. See [third-round results](.agents/docs/third-compile-speed.md).
- [x] Restore TestSealedProgramRetention by moving Op and Bits before Data
  in ir.Instruction. The arm64 chain retained 1,163,952 to 1,163,957 bytes
  per program against the unchanged 1,163,984-byte budget.

## Inline intrinsics (2026-12-12)

- [x] Prototype the tagged CRC32C and SHA-1/SHA-256 functions and evaluate SIMD and scalar FP candidates.
- [x] Land scalar math, carryless multiplication and tagged crypto with [the intrinsic reference](docs/intrinsics.md).
- [ ] Assess a separate SHA-512 design if needed. The amd64 instructions need 256-bit register handling beyond the 128-bit engine pieces.
- [x] Migrate carryless multiplication in a review copy and compare output, reporting and compile cost. See [the pilot](.agents/docs/carryless-pilot.md).
- [x] Evaluate a bounded math expansion experiment with shared dependencies. See [composed intrinsics](.agents/docs/composed-intrinsics.md).
- [x] Evaluate FExp with FSinh, FCosh and FTanh and reuse bounded compiler storage for synchronous math expansion in the review copy.
- [x] Reduce optimized bound math recording and replay overhead while preserving validation and mixed SIMD fallback.
- [x] Evaluate binary recipe operands and expansion limits and migrate the scalar math batch including FPow in the review copy.
- [x] Measure cold math compilation and avoid flattening unused recipes in the review copy.
- [x] Measure generated recipe footprint and test direct decoding into ordinary IR in the review copy.
- [x] Route strict scalar arithmetic, signs, conversions and comparisons through intrinsic IDs in the review copy. Preserve deferred contraction and explicit FMA.
- [x] Reduce operand allocations for strict arithmetic and expansion costs for small sign chains. See [scalar measurements](.agents/docs/fourth-compile-speed.md).
- [x] Investigate TestBaselineManagedCorpus wide-pair result width mismatch in both managed and native calls, reproduced before the scalar selector migration.

## Packed estimates and AVX register effects (2026-12-12)

- [x] Add RCPPS and RSQRTPS for four or eight binary32 lanes, with native amd64 halves and a portable integer expansion.
- [x] Add ordered VZEROUPPER and VZEROALL with AVX guards, XMM clobber reporting and live-value preservation. See [the integration reference](docs/intrinsics.md#packed-estimates-and-register-clears).

## Compile speed follow-up for scalar intrinsics (2026-12-12)

- [x] Test returning short math instruction buffers separately from bounded reuse of expansion scratch. Preserve existing large expansions that start with vectors. Check mixed recipes, error paths, cleared references and retained capacity.
- [x] Test segment operand storage after materialization and direct leaf validation independently. Check staged, copied, deferred, sealed and invalid-scope inputs and large segment retention. Evaluate the typed strict path only for incremental gains.
- [x] Repeat on a quiet core with integer controls and check emitted bytes across all six targets. See the fourth compile speed experiments in the journal for scratch overlays and screening results.

## Review of de0737a (2026-12-14)

- [x] Keep an incoming scalar from stranding an earlier stack pair in
  Online. Verify one and sixteen spill slots and retain the fan-out test.
- [x] Resolve inferred multi-result widths consistently across sealing,
  Stream and Lower. Keep explicit widths strict. Exercise both arms,
  the 386 ABI0 offsets, the SSA join and the C result-count refusal.
- [x] Preserve shape 22's 44-value LoongArch spill case and observe the
  arithmetic sum in the 49-value case. Check all three planted faults.
- [x] Handle either incoming parameter order under mixed-bank pressure.
- [x] Join inferred C halves at 64 bits even when the widest values
  arrive on different arms. Reject pairs with a short inferred half.

### 2026-12-14 — ARM64 optimized SQLite dispatch

- [x] Weigh wide loop switches by their distinct successors and avoid
  reloads just to write a home back at a calling dispatch header.
- [x] Retain mandatory frame initialization and remove proven redundant
  prefix stores. Fold literal zero tests, reuse assigned byte addresses
  and extend single-use shifted operands across independent byte loads.
- [x] Check both outcomes, mixed register pressure through a call, fresh
  and overwritten stack data, shift-source reuse and SQLite verification.

### 2026-12-14 — ARM64 division by one

- [x] Test quotient identity for signed and unsigned division against
  2b0da45 without the byte threshold trial. Exercise all division
  policies, widths and non-unit controls. Measure SQLite separately.

### 2026-12-14 — Optimized arm64 entry stores and FP branches

- [x] Extend entry zero-store elimination to narrow stores within the prologue-cleared stack area. Test the last bytes and intervening writes.
- [x] Forward redundant Boolean tests to the original floating-point comparison. Cover both branch polarities, unordered inputs, signed zero and shared results.

### 2026-12-15 — Optimized arm64 word reloads

- [x] Omit a redundant 32-bit reload after an unsigned narrowing and
  matching store. Check that a full-width source retains the reload.

### 2026-12-15 — Review follow-ups

- [x] Decide whether non-rounding scalar math recipes must quiet
  signaling NaNs. Test the chosen behavior at both precisions, including
  signed zero, subnormals and the existing rounding guarantees. Both:
  compile.Func.MathNaN selects Go's results (the zero value) or quiet
  NaNs (2026-12-23).
- [x] Cover immediate selection, incoming ABI0 homes, provider-free
  builds, crypto interpretation and optimized dispatch regressions.

### 2026-12-15 — Intrinsic representation

- [x] Use core IR for primitive FP operations and validate the same
  crypto IDs in both builds. Keep code generation gated.

### 2026-12-15 — Entry loops and dispatch regression coverage

- [x] Keep stack-area initialization outside all back edges into the entry
  block. Preserve valid entry loops and check both tiers against irinterp.
- [x] Exercise high halves in division and entry stores and runtime
  operands in nested floating-point comparisons.
- [x] Validate crypto IDs in both builds, clarify untagged lowering errors
  and document CPU profiles independently of the code generation tag.
- [ ] Optional. Recheck the roughly 1.8-1.9% optimized SHA-256 Prepare
  residual against ed83a42 with alternating runs and layout controls
  before changing allocation policy.

### 2026-12-15 — Stack-area entry split coverage

- [x] Check parameterless entry back edges, aliases, branch arms, switch
  cases and default, raw TermJump and the TermAccess fault destination.

### 2026-12-15 — Optimized arm64 indexed loads

- [x] Fold adjacent single-use scaled addresses into native 32- and
  64-bit integer and FP loads. Cover sign extension, address reuse,
  FP register pressure and fallbacks. Account for the SQLite code-size
  delta and measure compilation separately from execution.
- [x] Check raw constant indices at scales four and eight against
  irinterp. Verify that removing the constant-index guard fails the test.

### 2026-12-15 — Optimized ARM64 checked word arithmetic

- [x] Reuse Add/Sub overflow flags for materialized predicates, fold
  a single-use arithmetic shift into CMP, preserve result stores and
  select simple register returns. Test shared values, clobbers and
  side effects. Measure both predictable and mixed overflow inputs.

### 2026-12-15 — Return and switch choices

- [x] Retain a predictable return branch by default and let the caller
  opt into selection for mixed outcomes. Check the two variants against
  the branch and select controls.
- [x] Pin live return shifts, compound predicates and arithmetic on
  stored overflow results. Exercise the guards with the approved option.
- [x] Separate the minimum jump-table run count from the minimum
  constant-return table size. Check both tiers, all six targets,
  streams, hardening and boundaries at the selector width.

### 2026-12-15 — Value-table symbols

- [x] Allocate a separate private symbol slot after existing relocations.
  Cover a symbolic entry store, the external math table and a preceding call.

### 2026-12-15 — Indexed value-table loads

- [x] Fold the private lookup address on arm64 and targets with existing
  shorter indexed forms. Check every natural scale and the index clamp.

### 2026-12-15 — SQLite arm64 optimized tier

- [x] Pair mandatory area clears within STP reach. Check the platform
  header, workspace, odd tails, hardening and back edges.
- [ ] Split callback and Column live ranges under full register
  pressure. Preserve the call reserve and check hot-path loads against
  the sealed functions. The reduced loops alone keep state in registers.
- [ ] Evaluate loop-local reciprocal and table-address materialization
  without adding function-wide saves on paths that skip the digit loop.
- [x] Fold a single-use signed 32-bit byte offset into an adjacent
  optimized arm64 halfword load. Keep other scales, big endian,
  hardening and address reuse on their existing paths.

### 2026-12-16 — SQLite arm64 register sharing and confined locals

- [x] Exclude dead entry initializers from pin spans, protect computed
  initializers and share saved registers across disjoint switch cases.
  Cover overlapping layout, clobbering calls and bitmap boundaries.
- [x] Keep the sorter decode temporary out of memory before a terminal
  C call. Test a successor that still needs the last value.
- [ ] Establish nonvolatile access information with the frontend before
  scalar replacement of stack areas. Check qualified fields, partial
  overlaps, escapes and Kahan summation. For VdbeExec's rc, also prove
  vdbeIndexKeyCompare cannot retain or alias the pointer and preserve
  the old value when the callee skips its write.

## 2026-12-16 ARM64 SQLite checked products and loop pins

- [x] Fold an adjacent dead arithmetic shift into a 64-bit equality
  branch comparison. Check both successor arguments and live-ins.
- [x] Replay the IndexMoveto lower bound in X23. Measure a general
  loop pin policy that accounts for live transfers and exit-only blocks.
- [ ] Before changing pin priorities again, attribute the remaining
  IndexMoveto lower-bound traffic and the increase in whole-run memory
  accesses. Compare with a second workload containing call-heavy loops.

## 2026-12-16 ARM64 cold calls

- [x] Filter GP pin saves and restores at each cold call using one word
  of Var-part liveness. Check shared owners, overwrites, snapshots,
  arguments and successor reads. Replay SQLite sqlite3FpDecode.

## 2026-12-17 ARM64 loop placement and comparisons

- [x] Trial guarded countdown rotation and straight-path fall-through in
  both substrFunc loops. Review patch in layout17/countdown.patch.
- [x] Measure long-arm and unpredictable splits. Duplicate the countdown
  latch in layout18 and compare the listings against layout17.
- [ ] Before enabling the countdown trial, check layout sensitivity on
  independent workloads. Mixed UTF-8 results varied between scan runs.
- [ ] For vdbeSorterMerge, prove a truncated C result has only a local
  32-bit compare use before bypassing the Var. For pcache1FetchNoMutex,
  prove the tested pointer is unchanged on both routes to the null test
  and its Get has no escaping uses before redirecting those edges.

- [x] Land the guarded countdown layout with the early latch label on
  the slow path. The independent workload check above remains open for
  the enabled layout.

## 2026-12-18 — Optimized arm64 SQLite follow-ups

- [ ] When revisiting byte threshold branches, investigate the replicated
  0.26% rise in memory accesses across 12 pairs. The changed sites add no
  loads or stores. Isolate code layout and speculative traffic.
- [x] Expose shared-engine instruction rejections in checked builds.
  Under nyanjit_alloc_check, Lower and optimized Streams report invalid
  instructions and unsupported machine operations at encoding time.
  Keep deliberate refusals and resource limits eligible for retry.

## 2026-12-18 — Profile-guided arm64 block placement

- Assess opt-in edge weights keyed by a stable function and pre-layout graph
  fingerprint. Reject mismatches before moving blocks. Keep the default path
  independent of profiles. Validate switch legs, labels, literals, loop padding,
  frame transitions and fault ranges after final layout. Measure compile cost
  and held-out workloads separately. Seek API approval before exposing options.

## 2026-12-21 — Scope exit validation

- [x] Reject a no-result call listed only in ScopeExit.Exports during
  sealing, matching checked Streams. Keep Hidden metadata valid.

## 2026-12-21 — Stream validation follow-ups

- [x] Check entry signatures before reporting an unspecified call result
  on control-flow returns, matching sealing and straight-line returns.
- [x] Reject unused terminator fields on a single unlabeled return before
  converting it to a straight-line program.

## 2026-12-22 — Shared-engine layout diagnostics

- [x] Reject late trial-sizing failures before encoding in ordinary
  builds. Preserve the optimized retry and checked failure distinction.
  TestBaselineEncodeErrorClassification covers an epilogue failure.
- [x] Keep missing loop back edges visible under nyanjit_alloc_check
  across optimized Lower and Stream retries. TestLoopAlignmentEmittedTargets
  clears the analysis flag after allocation in a checked Stream.
- [x] Preserve encoded-size mismatches across optimized retries in
  checked builds. Cover total, record, table and sequence byte counts
  in TestBaselineEncodeErrorClassification/size_mismatch.

## 2026-12-22 — Stream entry metadata

- [x] Reject nonempty ParameterTypes after the first segment in both
  optimized Stream paths, matching the baseline engine.

## 2026-12-22 — Stream label validation

- [x] Apply the existing inclusive label limit before growing Stream
  binding tables and before narrowing edge destinations to int32.
- [x] Audit remaining engine-only segment and variable checks for errors
  that optimized fallback cannot reconstruct from the recorded program.
- [x] Share destination validation with fault access continuations and handlers.
- [x] Reject late mutable Var declarations before recording loses their
  segment boundaries. Keep late immutable captures and early Var listings.
- [x] Reject incoming edges to the synthetic entry in the checker and
  recorder. Preserve edges to explicitly labeled entries.
- [x] Evaluate sparse storage for Stream labels near the inclusive limit.
  Measure peak allocation and keep dense-ID compilation costs stable.
- [x] Check capture reads, stack addresses and scope exit placement before
  optimized recording loses segment boundaries.
- [x] Assess whether raw Program validation should also require each
  ScopeExit in the control step containing its Leave. Check existing
  markerless programs before changing Seal acceptance. Seal now requires
  it, and both tiers and every Stream accept unmarked exits.
- [x] Reconcile docs/ir.md, which gives `Enter < Position`, with Seal,
  which accepts an unmarked exit with `Enter == Position`. Seal rejects
  it; the checker and the baseline engine accepted it, and now reject it.
- [x] Reject a Var whose region is an unmarked scope. Seal accepted a
  never-read capture there, which the checker rejects.
- [x] Release the recorder on terminal Stream errors and test scope
  exits listed before the segment containing their Leave.
- [x] Compare sparse label storage on large reverse-order layouts across
  multiple segments and on the two-block optimized Stream.
- [x] Check the two-block optimized Stream compile cost on real small
  functions. The jitbench kernels show no cost beyond layout noise.

## 2026-12-23 — General constants pinned in loops

- [ ] Decide whether a C-ABI function in ContextExternal may allocate
  arm64 X28 (Go's g). nyancc's match finder leaves it unused while its
  second hash multiplier is still rebuilt in every round. A contract
  question for the owner.
- [ ] Time lz4 decompress on a quiet host: +1.4..+2.1% cycles with equal
  instructions and branch misses after pinning general constants. Check
  the code addresses for placement.
- [ ] Measure the size of the zstd compress gain on a quiet host
  (-1.1..-3.6% under load).
- [ ] Consider general constant pinning for riscv64, loong64 and ppc64,
  where 64-bit constants take up to five or six instructions. Needs a
  build-cost function per target and its own measurement.

## 2026-12-24 — Match finder selection

- [ ] Decide on `machine.OpCompareIf` (approved API, arm64 CCMP), built in
  `.agents-workspace/tmp/sel-20261223/r-ccmp`: +3.1% cycles on nyancc's
  match finder over the landed selection changes despite -4.9%
  instructions. Find the allocation or layout cause, or have nyancc time
  its codecs and SQLite with it. Port the `narrowOperation` sole-reader
  fix first.
- [ ] Tell nyancc that masking the count, `(64 - b) & 63`, removes the
  range guard on `x >> (64 - bits)` in the match finder (b72a1c6).
- [ ] Match finder allocation defects: dead spill stores, repeated
  reloads, re-stores before calls, and the loop-edge block.
- [ ] `TestZeroExtendedNarrowRun` and `TestZeroExtendedNarrowListing` fail
  under `NYANJIT_INTERNAL_OPTIMIZED=ssa` (seen on 0e72ef6).
- [ ] Measure the compile time of the scaled-store and 32-bit operation
  selection with jitbench.

## 2026-12-24 — Memory orders and multiply-add

- [ ] In some processes of the arena copy benchmark, JIT ordered loops ran
  up to 35x slower (acquire/release 8650 ns, normally 248) with code
  identical to fast runs, while the reference assembly was not slowed. Find
  the cause before nyanheft relies on the numbers (scratch
  morder-20261224, BenchmarkZZOrderCopy and mixed/).
- [ ] An atomic load whose result register equals its address register
  is computed in a spare register and moved (`ldapr X5; mov X4, X5`).
- [x] Time the amd64 scaled-add LEA fold and the `Sub(z, Mul(x, y))`
  register choice (madd-20261224) on the Windows amd64 host; land only if
  faster. 2026-12-25: the LEA fold is neutral, the Sub rule makes lz4
  decompression 8% slower (journal); neither landed.
- [x] Find why the amd64 Sub destination rule (fewer moves) makes nyancc's
  lz4 decompression 8% slower on a Ryzen 7 8745HS. 2026-12-25: it lets
  `hoistableMoves` put a reload and a home store before two hot bail-out
  branches (journal).
- [x] Decide whether `hoistableMoves` should keep moves that read or write a
  stack slot in their stubs. 2026-12-25: on forward edges, reloads stay in
  stubs and home stores still hoist (journal: arm64 neutral, amd64 zstd d
  -1.2%).
- [x] Re-time the amd64 Sub destination rule and the scaled-add LEA fold
  (scratch lea-20261225) on top of the forward-edge reload rule.
  2026-12-25: the Sub rule is neutral and stays out; the LEA fold landed on
  a microbenchmark (journal).
- [ ] amd64 `(acc << 2) + i` with a loop-carried `acc` keeps `mov; shl` and
  an unscaled LEA: the scaled-add fold does not fire (scratch
  retime-20261225/leabench, shape "chain").
- [ ] MADD might pay where the addend is not loop-carried; it lost on XXH64.
- [ ] Seen during the madd work: amd64 results land in RCX and then move to
  RAX; XXH64's rotate is `lsl; lsr; orr` on arm64, not `ror`; a 32-bit
  `(x << 2) + z` through a cast is not folded at the baseline tier.

## 2026-12-25 — Baseline loop entry

- [x] ppc64le baseline panics "baseline: no register to evict" on some
  pscope differential programs (17 of seeds 0-2999, 13 of 10000-12999), in
  every ppc64le configuration, since at least ca62e13. Reproduce with the
  review harness's `TestZZDiff` (`ZZDIFF_GEN=pscope`, for example seed 251).
  Fixed: FP pins leave `pinFree` vector-capable registers free (journal).
- [x] The one-block loop entry rule leaves a loop-invariant SSA value (a
  pointer parameter in a slot) reloaded on every iteration. Fixed: such a
  value is loaded once on entry (`loadLoopValues`, journal).
- [ ] Multi-block loops (decoder goto loops, a software page table's
  branches) do not get the one-block loop entry rule, and widening it
  slowed amd64 zlib and lz4 decompression (journal).
- [x] `blockDemand` does not count constants, so where a loop body
  materializes a 64-bit constant (arm64 `movz`/`movk`), the body can reuse
  the register a kept loop value entered in and the back edge reloads it:
  5 of 23 changed one-block loops in a varfuzz sample moved the load
  rather than removing it (for example varfuzz 32333, arm64 C/Plat).
  Fixed: `constDemand` counts the constants each record reads into a
  register (journal).
- [ ] `constDemand` counts a constant only at each read, but `use` binds it,
  so a constant read at several records of a loop body holds its register
  between them. Not seen in the varfuzz sample (each read there is its own
  constant record); model it if a consumer's loop shows a back-edge reload
  beside a shared constant.
- [x] `TestLeafTailListing` fails under QEMU user mode on every non-arm64
  target (it needs native execution on the host); skip it there.
  The cause was its `foreign` subtest asking for an arm64 template, which
  only a linux/arm64 host can emit; off that host it now checks the frame
  from the report and skips the template.

## 2026-12-26 — Lazy frames

- [ ] Lazy frames on all six targets and contexts, staged as in
  `.agents/docs/lazy-frames-design.md` (stage 0, arm64 `ContextExternal`
  frameless tail exits, is done). Its open questions Q1-Q7 need the user,
  Q1 an exported `GoFrame` signature change.
- [x] After `wrapColdCalls` turns a body jump to a tail epilogue into the
  tail itself, the out-of-line tail epilogue can stay unreachable (4 bytes,
  for example SQLite's `sqlite3DbFreeNN`). Drop it once no conditional
  branch or stub targets its label. Fixed: `inlineExits` copies each tail
  epilogue into its jumps and drops the shared one (journal).
- [x] A function that leaves only through tail calls still emits the
  ordinary epilogue and a `b` over it (nyancc PERF-GAPS.md, "tail calls
  without a result, and an unused epilogue", item 2). Not measured.
  Fixed: no epilogue without a return; SQLite text -0.44% (journal).
- [ ] Past 17 exits (`baselineInlineExits`), `inlineExits` leaves the
  rest shared, and the last tail can end in a jump to the next
  instruction (`b` to the following epilogue). Drop such a jump if
  functions with many tail targets matter.

## 2026-12-26 — Stack area zeroing

- [ ] With `Func.SkipStackAreaZeroing` the vector legalizer (`zeroStack`)
  still stores zero to the last area slot, because the optimized tier
  sizes its frame from the highest slot an instruction names. Replace it
  with a frame floor of the area size (computed in `compiler.go`,
  `emitter_control.go` and `allocation_online*.go`). Since the entry
  below, only the SSA pipeline keeps the store; the baseline engine sizes
  its frame from the areas.
- [x] Programs with native vectors that take the baseline engine path zero
  their areas twice: the legalizer's stores and the prologue's (nyancc
  PERF-GAPS.md, "stack areas cleared twice in functions with vectors").
  Fixed: the legalizer stores no zeros when the baseline engine consumes
  its result (journal).
- [ ] On 386 a program that goes through the vector legalizer for the
  baseline engine gets one 4-byte area per word, and the engine gives
  each area an 8-byte slot of its own: twice the frame bytes and the zero
  stores of the same program without vectors
  (`TestStackAreaVectorZeroOnce`). Merge the words into the original
  areas, or let the engine pack 4-byte areas, if 386 vector code with
  stack areas matters.

## 2026-12-28 — Loop-carried pins

- [x] lz4 decompression lost the 1.5% that pinning the temporaries on a
  load-carried cycle gave (nyancc: 1.057 against 1.072 times GCC).
  Closed 2026-12-28: placement, not pins. The hot function's code is
  identical up to register names in every build, retired instructions
  agree, and over 16 pad offsets the builds differ by 0.3 percent
  (journal).
- [ ] `loadCarried` checks liveness only at the header of the loop of a
  part's heaviest Set: a value an outer loop carries but an inner loop
  sets most takes no bonus. Check the enclosing headers if a consumer
  shows one.
- [ ] `loadCarried` considers at most 64 nodes, the heaviest loop-set
  parts; zstd's larger sequence decoders (278 and 326 parts) find no
  cycle at all.
- [ ] `innerDiscount` needs the inner loop's reads to fit the caller-saved
  registers less `pinFree`: 11 on arm64, 8 on loong64, 6 on riscv64,
  3 on ppc64le, 2 on amd64, so it rarely applies on amd64 and ppc64le.
  `loopPins` keeps undiscounted weights and can swap the discounted
  parts back in inside the inner loop.
- [x] amd64 lz4 fast compression is 1.6% slower with d862a7f (all four
  pads, journal "Loop-carried pins on native amd64"). Closed 2026-12-28:
  `h` is a Var holding the pinned `forwardH`'s content, and `fixState`
  kept no part in another part's pinned register, so it crossed each edge
  to its home and was reloaded after the Set. Such a part now crosses in a
  free register (journal "A copy of a pinned part crosses edges in a free
  register").
- [ ] The rule above applies only to parts set anew in each iteration (not
  live into their loop's header). A carried copy still crosses in its
  home; moving it as well cost a move and kept the store elsewhere (arm64
  `ZSTD_insertBt1`, `LZ4HC_compress_hashChain`), and even in the narrowed
  form `sqlite3_str_vappendf` gains six stack accesses where a later edge
  stores the part anyway. arm64 SQLite speedtest1 (size 20, core 5,
  pads 0/16/32/48, minimum of three, 2026-12-29): +0.12% cycles against
  d862a7f, faster at two of four pads, within the noise; instructions
  -0.15% in every run.
- [ ] The clean loop entry (`fixState`) stores a part at a loop's entry
  even where the allocator then keeps it across the loop's calls in a
  callee-saved register and never evicts it: one wasted store and, if the
  part had no home, a new slot. In the differential, 6 programs then
  exceed the 128-byte budget of `C/Plat128` (for example scope 39147
  arm64, frame 128 to 144). Store on entry only for parts the loop's
  calls will evict, if tight stack budgets matter to a consumer.
  2026-12-29: entering such parts in a free callee-saved register instead
  (journal "Callee-saved clean loop entries, rejected") cut static stack
  accesses but made amd64 zstd and lz4 decompression about 2% slower;
  not adopted. The arm64 case (scope 39147) is a part the loop never
  reads, which the calls move to a callee-saved register and back on
  every iteration instead of dropping it: an eviction rule, untried.

## 2026-12-28 — Faulting accesses

- [x] scenariofuzz's `TestScenarioFaults` fails under QEMU on riscv64,
  loong64 and ppc64le (20 errors each, at c18dad6 too). Closed
  2026-12-28: a lowering bug, the docs were right. The vector legalizer's
  narrow fallback split a faulting narrow access (big-endian on every
  target, unaligned on these three) in any function it legalized; it now
  leaves the access to the baseline engine (journal "Faulting narrow
  accesses survive vector legalization").
- [x] The gates run varfuzz under QEMU but not scenariofuzz, whose
  float32 programs were the only ones that combined faulting accesses
  with legalization. Closed 2026-12-28: the review rounds' QEMU step
  already cross-builds every package; the ad-hoc gate scripts of this
  session ran compile and varfuzz only. nyanjit-qemu's SKILL.md now lists
  the packages a gate runs.
- [x] `SCENARIO_FAULT_SEEDS=0:64` failed shape 21 (seeds 20, 21, 26, 42,
  43, 49, 63; 19 of 256). Closed 2026-12-30: an oracle bug, the code was
  right. The fault injector hashed the stack slot's address into the
  handler's result, and irinterp's stack areas are host buffers. It now
  skips values and Vars that carry a frame-chosen address;
  `TestFaultInjectFrameAddresses` covers it, and 0:256 passes (journal
  "scenariofuzz shape 21 fault results").
- [ ] The fault injector does not follow an address stored to memory and
  loaded back; no shape stores one today. A shape that does needs that
  rule, or its handlers will hash a frame address again.
- [ ] The default `SCENARIO_FAULT_SEEDS` (0:6) did not reach the failing
  seeds. Consider a wider range in the review rounds' fault step.


## 2026-12-29 — Frameless tails, WebAssembly and eBPF, software floating point

- [x] arm64 tail-only functions without a frame at both tiers, in
  `ContextForeign` too, with faulting accesses through the fault carrier
  (NyanVM). Landed 2acf9bb (journal).
- [ ] No fuzzer generates a tail-only C function, so the differential
  cannot see the frameless path (875,650 identical rows at the landing).
  Add a scenariofuzz shape: a `ContextForeign` C function that leaves only
  through register tail calls, with faulting accesses whose handlers read
  `FaultAddress`.
- [ ] Bring nyanheft's WebAssembly and eBPF backends into NyanJIT (user,
  2026-12-29), from nyanheft f862c89 or e9c8b57. eBPF becomes a
  register-allocated target on the ordinary path (`backend/target/ebpf`,
  `FORMS.md`, softfloat as its FP lowering). Wasm becomes an emitter of the
  optimized tier's `SelectedProgram` with a stackifier (`backend/target/wasm`).
  Plan: `.agents/docs/wasm-ebpf-port-plan.md`. Designs approved by the user
  on 2026-12-29, APIs included: `.agents/docs/ebpf-target-design.md` and
  `.agents/docs/wasm-target-design.md`. nyanheft asked that a lowered
  function keep no reference to its input program. Step 1, the softfloat
  recipes, landed 7f19c8e (`builder/softfloat.go`, journal "Software
  floating-point recipes"). Step 2, direct calls in the optimized tier,
  landed d6968c4: the shared engine already made them, so it was the SSA
  pipeline (journal "Direct calls in the SSA pipeline"). Step 3, the eBPF
  target: 3a, the encoder, `FORMS.md`, the test interpreter and the two
  relocations, landed 977d9e8 (journal "eBPF encoder, interpreter and
  relocations"). 3b, the optimized tier in `compile` (SSA pipeline, integer
  code, early refusals), landed (journal "eBPF in the optimized tier").
  3e, `ebpf.Link` and floating point through generated softfloat functions,
  landed (journal "eBPF floating point and linking"). 3c, the baseline
  engine table, with `Stream` on eBPF at both tiers, landed (journal "eBPF
  in the baseline tier (step 3c)"). 3d, `RegionBits` and the `atomics` and
  `v4` extensions, built (journal "eBPF regions, v4 and atomics (step
  3d)"); it adds `func (e *ByteAssembler) Atomic(i machine.Instruction)
  error` to `backend/target/ebpf`, the method `machine.Visit` encodes
  `OpAtomic` through, approved by the user on 2026-12-29; 3d landed
  2e0713b. Step 4, the Wasm
  target: 4a, `backend/target/wasm` (encoder, text form, policy, FORMS.md,
  relocations, module and object writer), landed (journal "WebAssembly
  encoder and module writer"). 4b, the emitter in `compile` (both tiers,
  locals, stackifier, scalar FP, direct calls, multi-value), landed
  (journal "The WebAssembly emitter (step 4b)"). 4c and 4d (SIMD128,
  softfloat FMA, the math table as a data symbol, the shadow stack,
  `call_indirect` and table indices, tail calls with `"tail-call"`, atomics
  as plain accesses, `Stream`, direct `min`/`max`/`neg`/`abs`, RegStackify,
  the size comparison with wasmgen and the scale test) built with the six
  approved names `ByteAssembler.Err`, `TextAssembler.Err`, `Module.Declare`,
  `Opcode.String`, `ValType.String` and `Policy.Barrier` (journal "Wasm
  steps 4c and 4d"; design section 13). The rounding functions
  natively, `copysign` directly, stack slot offsets in `memarg.offset` and
  RegStackify's moves built (journal "Wasm rounding, slot folds and
  RegStackify moves"; design section 14). `FRound` natively (trunc, a
  compare and a copysign, with a scratch local) and aligned stack areas'
  offsets (the prologue aligns the frame itself) built (journal "Wasm
  FRound and aligned area folds"; design section 14). Open for Wasm: an
  aligned area still takes the legalizer's slack slots (align - 4 bytes),
  which entry zeroing stores to, although with the frame aligned the
  layout could place it at an aligned offset instead; `"memory64"` (refused; the user decided on 2026-12-30 that the emitters
  are complete without it, since the design lists it as optional and
  nyanheft does not need it); vector programs in varfuzz (nyanheft's irgen programs stand in); the
  shadow stack is unchecked; a nyanheft test that runs its random programs
  through NyanJIT's Wasm target, as the scratch copy did. The rbpf cross-check landed (journal "eBPF against rbpf"). Not done,
  as not applicable (2026-12-30): scenariofuzz programs on eBPF (the
  design's section 5). They make six-argument calls through native
  addresses into recorders that write host-memory trace buffers, which
  eBPF refuses (direct calls only, five arguments); varfuzz (both tiers,
  `RegionBits`, `v4`+`atomics`, floating point, calls), the per-operation
  and shape tests, and rbpf cover eBPF instead. Reopen if the generator
  gains a direct-call mode.
- [x] eBPF engine compare immediates (3c): the engine branches on any
  constant of 0..0x7fffffff with the jump's immediate (journal "eBPF
  engine against SSA" and "eBPF engine compare immediates"). On nyanheft's
  translated blocks, every wide compare was a window bounds check, 1.4% of
  the engine's instructions. Measured there against SSA, the engine has
  6-11% fewer instructions, 6.5-7 times fewer spills and compiles 7-11
  times faster, so eBPF `TierOptimized` keeps the engine.
- [ ] eBPF engine registers across calls (low priority): the transit and
  cycle registers leave R6 and R7, not R6-R8, for values live across calls
  (R6 alone under `RegionBits`, where R7 keeps the base). On nyanheft's
  blocks only softfloat-calling blocks (10%) are affected: the engine
  reloads 1,357 more values across calls than SSA there, 0.22% of the
  corpus's code, and SSA still spills more overall. A third register is
  worth about 1.5% of those blocks' code. (Stack areas at constant offsets
  fold onto R10 since 3d, the frame subtracted at encoding.)
- [ ] eBPF SSA compare immediates: SSA's eBPF selection compares a wide
  constant through R9 as the engine did, 4,995 times on nyanheft's
  integer blocks (journal "eBPF engine against SSA"). Low priority while
  `TierOptimized` takes the engine; it matters for the vector programs SSA
  lowers (no `RegionBits`).
- [ ] eBPF 3d follow-ups: rbpf accepts no atomic but the legacy add, so the
  `"atomics"` forms are checked only in the test interpreter (one thread);
  under `RegionBits` the 8- and 16-bit atomic loops need the region's base
  4-byte aligned, which is documented in the design only; the SSA
  pipeline's `BranchFits` lets a jump beyond 16 bits fit at v3, where the
  encoder then refuses it with an encoding error instead of
  `LimitBranchRange` (no test reaches a lone long jump: the branch fold
  makes it conditional); `movsx` and the unconditional byte swap are
  unused.
- [ ] Software floating point: proposal in
  `.agents/docs/softfloat-intrinsics-design.md`, not approved. Q0-Q6 need
  the user, Q1 being whether `OpFMA` on 386 and amd64 without FMA3 expands
  in software instead of returning `ErrBackendLimit`. Native out-of-line
  helpers (in-process calls, sharing across units, a light convention)
  belong with the apartments step. The recipes themselves (nearest-even,
  no flags) landed 7f19c8e; rounding modes, flags and the ISA models are
  layer 2.

## 2026-12-30 — Loop alignment of rejoin labels

- [x] `TargetSpec.LoopAlignment` pads labels that are not loop headers
  (NyanVM, 2026-12-30). Fixed: only labels that dominate their backward
  branch are headers (journal "Loop alignment pads only natural loop
  headers"); about 1% of baseline compile time on loop kernels, code
  unchanged for them. Both tiers treat every
  label a later branch in layout order targets as a header, exempting only
  the compiler's own cold rejoins (`bColdRejoin` in the engine, `cold` in
  `reserveLoopPadding`). A front end that puts a rare path after the body
  and jumps back into a hot loop gets up to 15 nops in the loop at
  alignment 64: NyanVM's strlen loop on the Cortex-X925 ran in 11.9 ms
  padded to 64, 9.7 ms at 16, and 10.2 ms with the rare path inline and
  jumped over. Shape: `loop: ...; branch miss`, `back: ...; branch loop`,
  and after the body `miss: ...; jump back`. Proposed fix without API:
  pad only a natural loop's header, a label that dominates the source of
  the backward branch; `back` does not dominate `miss` (reached from
  `loop`), so `miss -> back` is not a back edge. The engine's blocks have
  predecessors, but a dominator pass per function costs compile time,
  so measure that. The alternative, a mark on a label or jump, is new API.

## 2026-12-30 — darwin/arm64 port

Design: `.agents/docs/darwin-arm64-port-design.md` (approved 2026-12-30). Stage 1 is built (journal "darwin/arm64 stage 1") and ran on the Mac; stage 2 is built (journal "darwin/arm64 stage 2").

- [x] Stage 1 on the Mac (2026-12-30): NyanVM ran the darwin test binaries on dengaku.local (M1 Max, macOS 26.5.2, 16 KiB pages): all five runs pass after round 1b fixed `TestForeignFrameRecord`'s alignment check. NyanVM's `./bt`, `./vm` and real guests pass against the stage 1 tree; landed.
- [x] Stage 2 on the Mac (2026-12-30): NyanVM ran `.agents-workspace/tmp/darwin-2-bin/RUN.md` on the M1 Max; every run passes after round 2b ported `instrument/abicheck` to darwin/arm64 (it refused darwin, so `TestManagedLeafPreservesAllocatedRegisters` failed). NyanVM's `./bt`, `./vm` and guests pass with `nyanjit_no_fakecgo`; its default build does not link, because nyanheft's hwfault imports purego on darwin (a second `_cgo_init`). Landed.
- [ ] darwin with `CGO_ENABLED=1` (real `runtime/cgo`): `cgo.go` and `iscgo.go` build for it and C calls take `runtime.cgocall`, but no such build was made (no darwin C toolchain here).
- [ ] darwin with `nyanjit_no_fakecgo` and another provider (purego's fake cgo): C calls still take the libSystem path and callbacks stay refused, as the stage 2 brief decided; using `runtime.cgocall` when `runtime.iscgo` is set, as Linux does, would give that build callbacks.
- [ ] darwin compile tests: stage 2 moved or retagged 24 `compile` test files to `*_host_test.go` (Go-managed binds, tracebacks, split stacks, float and multi-result entries, callbacks through gateways, the area bridge, `foreign` wrappers); the other Linux-tagged execution tests in `compile` still build for Linux only. Their darwin `dlOpen`/`dlSym` (`compile/dl_darwin_test.go`, `foreign/dl_darwin_test.go`) use `dlsym(RTLD_DEFAULT)` through `compile/testdata/dlprobe`, so the library name is ignored.
- [x] Stage 3 on the Mac (2026-12-30): NyanVM ran `.agents-workspace/tmp/darwin-3-bin/RUN.md` on the M1 Max. Runs 1-8 pass: the reference fault handler with and without fake cgo, the fault tests of compile, integration, varfuzz and scenariofuzz, the host profile (crc32, lrcpc, lse, pmull, sha1, sha2, no SVE), and the tests moved off `runtime.GOOS == "linux"`. `si_addr` matched everywhere it is checked. Landed.
- [x] Hardened runtime (2026-12-30, probe run 9): the RW-then-RX scheme runs with `com.apple.security.cs.allow-unsigned-executable-memory`, alone or with `allow-jit`. With no entitlements, or with `allow-jit` alone, macOS kills the process (SIGKILL), so there is no error to fall back on. Documented in README and `e2e/README.md`; `MAP_JIT` is not needed and not implemented.
- [ ] `MAP_JIT` for programs that can hold only `allow-jit` (for example, sandboxed App Store apps, if Apple refuses them `allow-unsigned-executable-memory`; unchecked): the per-thread write windows of design section 3.1. Choosing it by an option would be new API. No consumer needs it today.
- [x] Which signal a fault raises on darwin (round 4, 2026-12-30, M1 Max): `SIGBUS` for a guard page and for a store to a read-only page, in every fault of runs 1-6 and 9. Recorded in `docs/fault-tables.md`.
- [x] darwin with async preemption and many Go-managed codes registered (2026-12-30): scenariofuzz's pair took 61-74 s on the M1 Max at 2,560 registered modules; goregister now packs its moduledata mirrors into shared 256 KiB mappings, and the pair takes 2 s (journal "darwin preemption with registered modules").
- [ ] goregister keeps every registered module linked forever: each signal landing in generated code or outside Go walks them all (2,560 in scenariofuzz's pair), and the 4096-registration budget is never freed. Unlinking a closed Go-managed code's module cut the managed phase from 1.46 to 1.12 s on the Mac (round 5, run 7) and its per-signal cost to 0.3 µs, but needs new API (for example `func Unregister(code []byte) error` in `goregister`, unapproved) and a rule for raw `EntryAddress` users of a closed code. Alternatives: one module per `BindAll`/`Batch.Flush`, or a merged module over a goregister-owned text region.
- [ ] `compile/varfuzz` and `compile/scenariofuzz` now build for darwin/arm64 whole (their tags were Linux-only, but nothing in them was), so their fault tests run there; only those tests are in the Mac runs. Their other tests (the generators, the corpus, the frame oracle) have not run on darwin. Round 4 (2026-12-30) built them: `.agents-workspace/tmp/darwin-4-bin/RUN.md` runs 4-9 (all of varfuzz but its eBPF and Wasm tests, which run no host code; all of scenariofuzz, with the wao SQLite corpus packaged beside the binary, and wider seed ranges in runs 5 and 9). Left: the Mac run.
- [x] The four copies of the reference fault handler (integration, compile, compile/scenariofuzz, compile/varfuzz: `fault_handler_host_test.go`, `fault_signal_linux_test.go`, `fault_signal_darwin_test.go`) must stay identical but for the package line; a shared test-support package (as `compile/testdata/dlprobe`) would remove the copies. Done 2026-12-30 (round 4): `compile/testdata/faulthandler`, imported by all four; no production identifier added.
- [ ] `TestScenarioFaults` fails beyond its default seeds (found 2026-12-30, round 4, on the pristine 834475d tree too): with `SCENARIO_FAULT_SEEDS=0:64`, shape 21 (binary32 under pressure) at seeds 20, 21, 26, 42, 43, 49 and 63 (one variant each) returns a result other than the interpreter's after a resumed fault, at both tiers, with and without hardening, the same set on arm64 natively and amd64 under QEMU. Seeds 0-19 pass (the default is 0:6). Not investigated: whether the compiler, the fault injection or the oracle is wrong. The darwin runs use 0:20.
- [ ] `TestArenaPageReuseWhileNeighboursRun` does not fail on the Cortex-X925 host even without the I-cache flush (its caches are coherent there), so it is a check for the M1 only.

## 2026-12-31 — Baseline compile time for small foreign units

- [x] NyanVM to measure the call-plan change (`.agents-workspace/tmp/ctime/tree`, journal "baseline compile time for small foreign units") on its cold import workload, by instruction count. Done 2026-12-31: cold imports -7.6% of all instructions (journal "NyanVM's measurement of the call plans").
- [ ] Per-unit output copies on the baseline tier: `finish` clones the physical program (3.7% of the stand-in), labels, symbols and relocations for the Unit, and `Template` copies the code and Signature again (`execution.NewTemplateWithResolver` copies by contract). Fewer copies would need the Unit to own engine buffers, or a template constructor that adopts its input (new API).

## 2026-12-31 — arm64 zero stores use XZR

- [x] Release and sequentially consistent stores of zero (`OpAtomicStore`, STLR{B,H}) still materialize the zero: `validAtomic` rejects register 31 and FORMS documents `B=4 C=31 Bits=64 Arith=OpAtomicStore` as rejected. `.agents-workspace/tmp/xzr/xzr-atomic.patch` accepts 31 as a store's C (STLR XZR/WZR), folds the zero, and changes that row to 4 bytes with the Atomics prose; it needs the FORMS change approved. nyancc's corpus has 2 such stores (`atomic_flag_clear`). Done 2026-12-31: the user approved the FORMS row; landed with the patch.
- [ ] FORMS does not name the store data field among register 31's XZR fields ("Register views and overlays"), though the encoders take it and the engine now emits it; a documenting row (for example `OpStoreOffset` `A=1 B=31 Disp=8`, STR XZR) needs approval.
- [ ] The SSA pipeline (the TierOptimized fallback, and `NYANJIT_INTERNAL_OPTIMIZED=ssa`) still materializes zeros for stores.
- [ ] Zeros that reach a store through a label parameter (a merge of a zero and another value) keep their register: 43 of the remaining stores in nyancc's library and test corpus.
- [ ] Big-endian zero stores (REV or the byte loop through X16/X17) could read XZR too; left out as rare.

## 2026-12-31 — nyanheft's Wasm report

- [ ] The eBPF target at TierOptimized refuses `RotateLeftBy` and `RotateRightBy` on vectors, by a scalar or a vector count ("assembler does not support operation"); TierBaseline accepts them (nyanheft uses that). Not blocking.

## 2026-12-31 — Entry functions without a result

- [x] nyancc to adopt the form: `Results()` of no words and `Return()` with no value for C `void` functions, instead of returning a constant 0 (on arm64 a `mov x0, #0` before 8,898 of 20,531 `ret`s in its Linux objects). Front-end change on nyancc's side. Done 2026-12-31 (journal "nyancc's measurement of void returns"): kernel text -0.27%, SQLite text -2,504 bytes; amd64 and 386 execution runs still to come on nyancc's side.
- [x] WebAssembly: a `TermTailCall` in a function without a result lowered as a `return_call` typed with the caller's (empty) results, so a callee that returns a value failed Wasm's type check. The user chose a call, a `drop` and a `return` (no real tail call there); done 2026-12-31, `TestWasmResultlessTailCall`.
- [ ] A function without a result that never returns (it only tail calls) is lowered as one whose derived Results are empty: `compile.Lower`'s sealed view cannot tell the two apart (`viewSignature`, `resultlessReturns`), so its report lists the result register and Wasm gives it an i64 result.
- [ ] `compile.Emitter` fragments always carry a value: `AppendProgram` accepts a program without a result, and `Emit`/`EmitAssembly` then return `ErrInvalidFunction` (386: `ErrBackendLimit`, "invalid or wide branch result"). Reject it in `AppendProgram`, or give `Exit` a void form (API decision).
- [ ] The online control allocator (`NYANJIT_INTERNAL_ONLINE_ALLOCATION=1`) declines a void exit and the direct walk lowers the function; under the switch a void function can be longer than the same function returning 0 there (`TestResultlessListings` fails amd64 and 386 `ssa/branch` under the switch, besides the 26 tests that fail under it on base too).
- [ ] Every program needs an instruction, so an empty `void f(void) {}` needs a placeholder (an unused `OpConst`) from the front end.
- [ ] loong64 under QEMU 10: a `ContextGoManaged` C function that stores through its pointer parameter sometimes leaves no store, or fewer than its calls, in a fresh heap cell (base 671d2e8 too, returning 0: 1 to 3 failures in 2,160 subtest runs of `TestResultlessRun`'s functions with `-test.count 40`, always in the cell's first round, on the engine at either tier and on the SSA pipeline; the first `TestResultlessRun` run failed once that way). Other contexts and targets, and ppc64le at power8 and power10, did not show it. QEMU or code: unknown.

## 2026-12-31 — arm64 narrow stores, W-form MOVN, MVN and BIC

- [ ] Other targets: the narrow-store rule (`storedLow`) has counterparts that read only the low bits on amd64 (`mov m8/m16/m32`), riscv64 (`sb`/`sh`/`sw`), loong64 (`st.b`/`st.h`/`st.w`) and ppc64le (`stb`/`sth`/`stw`), but a variant that ran it there (native order) made most changed rand listings longer on riscv64, loong64 and ppc64le (+0.11% to +0.30% by listing length), left amd64 even, and pushed 16 C/Plat128 rows over the 128-byte frame budget: the value before the narrowing lives longer. 386 needs a byte register for an 8-bit store and Wasm picks `i32`/`i64` store forms by the value's type. Needs a lifetime condition first (next item).
- [ ] `storedLow` bypasses a cast even where the value before it would otherwise die at the cast: on arm64 29 of the 384 changed rand listings (baseline tier) grew, by 48 instructions in all, from the longer live range. A condition such as "the cast dies at the store, or its operand is live past the store anyway" would keep the wins (UBFM -187) without those spills; it needs next-use information that record construction does not have (a block-time rule beside `forwardCasts`).
- [ ] `lowUser` and `lowReader` accept a narrow store as a low reader only with `ByteOrderNative`, but nyancc writes `ByteOrderLittleEndian` (ord 1), the same order on every target NyanJIT has. So the existing `forwardCasts` low-word rule and `markLowVars` never see nyancc's stores as low readers; with `storedLow`, `memset_explicit` gained an entry `ubfx x1,x1,#0,#32` for the 32-bit Var its STRB now reads. Treating little-endian as native there (any target) would fix both; it changes listings on every target, so it was left out.
- [ ] `bOpAndNot` is not a `lowReader`/`lowUser` and `forwardCasts` does not forward widening casts into it, unlike OpAnd: 3 of the 253 BIC listings in the differential gained a UBFM. A 32-bit BIC reads only the low words, so it could join OpAnd in those lists.
- [ ] A mask (`OpAnd` with a constant whose low store-width bits are all ones, such as `x & 0xff` under STRB) is as redundant under a narrow store as a cast is. Not in the approved scope; `storedLow` stops at it.
- [ ] A 32-bit store of a 64-to-32 `OpCastUnsigned` is left to `forwardCasts` (`lowReader`), which skips the cast only when every reader takes its low word, so that a word reload of the stored local can still read the cast's register (`reloadsStore`, `TestDispatchReloadWord`). Where the cast has another reader, the store still reads the cast; a store-forwarding rule that narrows on the reload instead would lift this.
- [ ] TODO "`ubfx #0,#16` before `strh`, because OpStore16 takes only 16- or 64-bit values (about 0.6%; an IR change, needs approval)" (wao): `storedLow` now drops that UBFX in the baseline engine without an IR change when the cast has no other reader. Re-measure on wao and close or narrow the item.
- [ ] The SSA pipeline (the TierOptimized fallback) does not apply the narrow-store rule (it already omitted the narrowing in the shapes tested) or the XZR zero folds. It does take MVN (through `Policy.CanBinaryImmediate`) and BIC (`arm64Target.CanAndNot`, 32 and 64 bits).
- [ ] An XOR whose constant is its first operand (`-1 ^ x`) is not folded into MVN: the engine folds a constant only as an operation's second operand. The same holds for every binary immediate.
- [ ] A 64-bit constant whose low word has an all-ones half could start with a W-form MOVN and add MOVKs for the upper halves (for example `0x1234_0000_ffff_abcd`: three moves to two). Not in the approved scope.
- [ ] BIC is not used where the AND's other operand is a constant that AND encodes as an immediate (either operand order), so `x & ~y` with a single-bit constant keeps `bitTest`'s TBZ and an immediate AND keeps its form. BICS (a flag-setting BIC for a branch on `a & ~b`) has no FORMS row.
- [ ] `TestResultlessRun` (compile, from aec8520) fails now and then on 386 under QEMU on base as well (1 of 30 runs: "context 2, 0: stored 0, want 9"; in a full shard "stored 7, want 8"). Its `cell := new(uint64)` is only passed as a `uintptr`, so it may stay on the goroutine stack, which can move during a call; the other run tests allocate through `onHeap`. Likely a test bug, not checked further.
- [ ] `TestSizeAgreesWithEncoding` (backend/target) runs past 28 minutes under QEMU on a loaded host (amd64 and 386 timed out); the package was rerun under QEMU with that test skipped. It passes natively.
- [ ] `TestEBPFRegionRefusals`, `TestEBPFRegionShapes`, `TestEBPFShapes` (v3 baseline stack rows) and `TestAllocationCheckerDisabledProgramLayout` ("disabled baselineEngine size4020 original4016") fail on 386 (QEMU) on base as well; for the eBPF ones: on a 32-bit host the eBPF region programs are refused for embedding 32-bit layouts ("the program embeds the layouts or addresses of a process with 32-bit pointers") before the expected "native execution is unsupported on this platform".

## 2026-12-31 — Bit-field inserts

- [ ] BFXIL from a shift: a later access of a field that spans several storage units merges `And(ShiftRight(w, n), mask)` at bit 0, which stays `lsr; bfxil`; `bfxil Wd, Wn, #n, #k` would do both. Needs an `OpBitFieldInsert` form whose source field is not at bit 0 (a new field or Arithmetic). Not measured.
- [ ] Kept masks that are a strict subset of the cleared bits (`And(old, K)` with K & E == 0 and K | E short of old's possible bits) could become `and` + `bfi`. No front end emits it.
- [ ] Add or Xor of the two disjoint halves (`(old & ~M) + field`, `^ field`) is the same insert; not matched. nyancc's bit-field code uses Or only, but C source that combines halves itself is lowered as written.
- [ ] The SSA fallback keeps the And/Or form; selecting `OpBitFieldInsert` in its arm64, loong64 and ppc64le lowering is a separate change.
- [ ] A field reaching above a zero-extended narrow source (`Cast64(v32) & lowMask(40)`) could still be an insert (the register image is zero above 32 bits); `fieldMerge` limits the field to the source's width. No front end needs it.
- [ ] nyancc to measure: static `bfi` counts and the header-field microbenchmark of the design (`.agents-workspace/tmp/arm64gaps/bfi/design.md` section 5).

## 2026-12-31 — Wasm parameters that are the same as a value

- [x] nyanheft: a value read in a later block was a parameter of every block on the way, with a local and a copy per block (54 locals a function against LLVM's 7). Parameters that receive one value on every edge (or themselves) now read that value's local (`compile/wasm_params.go`, journal "Wasm: parameters that are the same as a value"). Prototype in `.agents-workspace/tmp/wasmparams/wasmparams.patch`, not landed.
- [x] Review: the first version's optimistic fixpoint looped forever on raw programs with real block parameters (590 of 20,000 per tier); replaced by Braun et al.'s removal of redundant phi SCCs, whose termination follows from its structure, with a work budget that falls back to no sharing (`TestWasmSameParamsEnd`, `TestWasmSameParamsBudget`, `TestWasmRawParams`).
- [ ] A pinned local (a value of a block that later blocks read through shared parameters) lives for the whole function and is never reused. Releasing it after its last use on every path (nyanheft's suggestion as worded) needs cross-block liveness in the emitter, and the release point is the bug class of 7932532; measure first whether the locals left matter (busybox: mean 6.95 locals a function, maximum 191).
- [ ] A parameter that is the same as a constant or a symbol keeps its local and its copies, since a constant has no local (2.2% of the parameters of the Builder fuzz programs). Pushing the constant where the parameter is read would remove them; it means rewriting the parameter's selected value as a constant after selection. A switch that passes such a parameter still branches through one Wasm block per target instead of its `br_table`. A cheaper step: parameters the same as one constant could read the local of one of them whose block dominates theirs, which keeps its own. Planting a broken Tarjan low link (journal) stumbled on that sharing and made 3,638 of 40,000 raw-generator bodies smaller (e.g. seed 7136: a loop header's parameters, all the same as one constant, and the latch's pass-throughs of them).
- [ ] The dominance and type checks of `sameParams` were never reached by any generated program (planting their removal changes nothing; 0 type mismatches over 5,000 raw and 5,000 vector programs). `SelectedSignExtend` and `SelectedInc` do give I64 locals, but on Wasm a narrow sign extension selects as a 64-bit one plus a `SelectedNarrow` (`compile/select.go:1287-1298`) and `SelectedInc` is amd64/386 only, so no narrow value gets one. Kept as guards; a shape that reaches them would make them tested.
- [ ] A broken Tarjan low link in `removeRedundant` is caught by no test (every replacement stays right; only sharing is lost, 18,698 of 40,000 raw bodies larger). A size check on the raw generator against a recorded total, or a direct unit test of `removeRedundant` on hand-made graphs against a brute-force answer, would catch it.
- [ ] Wasm promotes no Vars, so a Var read in a later block is still a `local.get` of the Var part's local, copied into a pinned local when its value crosses blocks. Fine as it is; noted for the Var promotion question on Wasm.
- [ ] Raw-IR fuzzing found what Builder fuzzing could not (Builder programs on Wasm have no real phis). `TestWasmRawParams` and `TestWasmVectorFuzz` run 400 and 300 seeds by default; wider runs (`WASM_RAW_SEEDS`, `WASM_VEC_SEEDS`) belong in the review procedure for Wasm changes.
- [ ] The `sameParams` work budget falls back for the whole function, and a loop-carried parameter across d nested loops costs about 1.25·d² (the recursion strips about two parameters per level; modelled by the reviewer: d = 400 exceeds the budget). Past it every parameter keeps its own local, as before the change; correct, but a per-cluster fallback would lose less. Needs hundreds of nested loops with real phis, which Builder programs on Wasm do not have.

## 2026-12-31 — AES round intrinsics on arm64

- [x] A run-time check that this build lowers crypto IDs (the user's request): `compile.CryptoLowering`, a constant, true with `-tags nyanjit_crypto` (approved 2027-01-01). Whether one ID lowers natively for a given Target and Func is still `ID.Native` plus the lowering result.
- [ ] TierBaseline Streams (a bound Builder at TierBaseline) scalarize vectors, so each AES key or data load becomes 16 byte loads (`ldrb; movz #0; orr`) and 16 `ins` before the AES step: an AES-128 CTR loop is 984 instructions there and 47 in a sealed program at either tier. A native `VLoad` for loads whose only readers are hardware crypto operations (or native vectors in Streams generally) would close most of it. The same holds for NyanVM's SHA code in Streams. Until then NyanVM gets the native form through `compile.Lower` of a sealed program.
- [ ] `vectorLegalizer.scalarLoad` of a byte starts from a constant 0 and ORs the byte in (`movz X2, #0x0; orr W1, W2, W1` after each `ldrb`): for an 8-bit lane the OR with zero is useless. Seen in the AES Stream listings; affects every scalarized byte vector load.
- [ ] Fusion of AESE+AESMC (AESD+AESIMC) is not enforced: it falls out of program order and the allocator reusing the dying source's register. A front end that interleaves other work between the two, or a later scheduling change, can separate them; no test pins it beyond the listings of `TestAESExecution`.
- [ ] Inserting the AES IDs before `rounds4` renumbered `SHA1Rounds4(0..3)` from 18-21 to 22-25 (approved placement). Check that no consumer stores raw intrinsic numbers (sealed program JSON dumps such as wao's `WAO_DUMP_DIR`, NyanVM caches); names in listings are unchanged.
- [ ] The darwin host profile now lists `aes` (`TestHostProfileDarwin` wants it); not run on a Mac yet.
- [ ] Bound Builder errors: the root Builder now reports the Stream's first segment refusal (`segmentErr`). The inner `builder` package still answers later operations with bare `ErrInvalidFunction` ("Bind: segment emission failed"); a direct user of `builder.NewSegmentBuilder` sees the refusal only from `End`.
- [ ] amd64 AES-NI (`AESENC`, `AESENCLAST`, `AESDEC`, `AESDECLAST`, `AESIMC`, `AESKEYGENASSIST`) has different round semantics (MixColumns inside, key xor last); separate IDs would need their own approval. Key expansion (arm64 has no AESKEYGENASSIST) stays in the front end.

## 2026-12-31 — Native carryless multiplication in the baseline engine (follow-ups)

- [ ] **amd64 Stream lane packing.** A Builder bound to a TierBaseline amd64 Target packs each 64-bit lane with the SSE2 mask, AND-NOT and OR sequence of `OpVInsertZero`: one PCLMULQDQ costs about 44 instructions in straight-line code (arm64: 17). MOVQ of each lane and one PUNPCKLQDQ would pack a 128-bit chunk in three. The same packing serves the Stream's SHA and estimate paths. Measure on the Stream SHA and carryless rows before changing it.
- [ ] **Stream lane loads below 64 bits go byte by byte.** `vectorLegalizer.scalarLoad` loads 8-, 16- and 32-bit lanes with `OpLoad8` and ORs (`compile/vector_legalize.go`). A bound TierBaseline arm64 `SHA256H` of two loaded `Vec(4, 32)` takes 122 instructions (NyanVM's table), against 6 sealed. Carryless products use 64-bit lanes and are not affected.
- [ ] **386 still expands carryless products in programs with labels or Vars.** The baseline engine has no native vectors on 386 (`baselineNativeVectors`), and the SSA pipeline scalarizes vectors in control-flow programs. That's about 450 instructions per 128-bit chunk, even with `pclmulqdq`.
- [ ] **Mixed arm64 selectors in loops repeat the EXT.** In a loop that multiplies by a loop-invariant operand with selector 10 (y's high lane), the EXT into V31 runs every iteration. Hoisting it needs a vector record for the swapped operand, not an encoder expansion. It's one instruction a product, so it's low priority.

## 2027-01-01 — Review of the AES and carryless round

- [ ] Dead guards the review found: the type and lane checks and the piece count in `compile/carryless_stream.go` (validation and `streamCarryless` already ensure them), the operand checks of the engine's carryless record after legalization (`compile/baseline_engine.go`), and `aesPlan`'s `default` (the caller filters the ID range). Kept as guards.
- [ ] The amd64 FORMS.md text names the AES IDs by number (18 through 21); it goes stale at the next renumbering.

## 2027-01-01 — nyanheft: Wasm locals of dead values

- [ ] Wasm keeps a local for every value that crosses blocks for the whole function, though few are alive at once: in python's largest function through nyanheft's `aot.Units` (8,036 locals), 8,009 are written once and read 1-3 times, median 37 instructions later, and at most about 8 are alive at once in linear order. Reproducers, importing only nyanjit, in `.agents-workspace/tmp/wasm-dead-locals/` (from nyanheft, 2984c0e): (1) constants(n), an integer constant used after a branch is an `f64.const` in an f64 local read once through `i64.reinterpret_f64` (2 locals per call; why it gets the f64 type is unknown, and looks like a bug of its own); (2) copies(n), each round's copies of three Vars are dead before the next round's, but each takes 3 new locals (6 would do for any n). Locals: constants 6/22/202 and copies 9/33/303 at n = 2/10/100. Reusing a local once its value is dead (the pinned locals of 2984c0e included) would cover both.

## 2026-12-31 — Constant entries and dead pinned Sets (nyancc kernel findings)

- [x] **Re-measure on nyancc's kernel corpus.** The landed rule for constant entries is
  not nyancc's trial: in a function that calls, a constant takes only a free
  callee-saved register. nyancc's 630-file text and executed-instruction
  numbers were for the trial (any free register), which grew SQLite's text by
  1,640 bytes where the final rule shrinks it by 1,200. enqueue_task_fair's
  growth (+8 instructions) is unconfirmed under the final rule.
  Done 2027-01-01 (journal "nyancc's measurement of constant entries and
  dead pinned Sets"): kernel text -0.7%, enqueue_task_fair unchanged.
- **A constant entry competes for callee-saved registers.** In SQLite,
  sqlite3Insert grows 72 bytes (+32 loads, -16 stores): the constant's
  callee-saved register is one that a value live across calls would have
  taken (arm64 leaves one callee-saved register, then memory, for those).
  A rule that weighs the part's reads after the join against the values
  live across calls could avoid it; nothing in fixState knows those weights.
- **A callee-saved register the function did not save before costs a
  save and a restore.** Most rows that grow under the constant-entry rule
  on amd64 that we inspected (rand seed 81748: frame 56 -> 72 bytes) gain
  a prologue save; taking only callee-saved registers already in `a.used`
  first, or charging the save, may avoid it. Unmeasured.
- **amd64 loses LEA folds next to a constant entry** (scope seed 24537:
  -6 `lea`, +23 `mov`, +6 `add` in skip mode): the constant now in a
  register no longer folds as an immediate into the dead-flag LEA.
- **The join's register is the lowest free one, not the one its reader
  wants.** b1 ends `movz X1, #0x1; mov X0, X1; ret`: a join that returns the
  part could take the result register (as def's return hint does for
  values), saving the move on every path.
- **An edge that enters a part both in a register and in its home
  materializes a constant twice** (`movz X3, ...; movz X16, ...; str X16`)
  instead of storing the register it just set (edge move scheduling).
  Seen in varfuzz seed 539 with nyancc's trial rule, through the clean
  entry of a calling loop; the final rule gives a constant no caller-saved
  register there, but the loop-entry path of fixState (parts a call-free
  loop reads and never sets enter stored) can still do it. Unmeasured.
- **def's hint for a dead Set's value.** def still hints a pinned register
  for a value whose next use is a dead Set outside the entry block (only the
  entry block with shared pins drops the hint). The value then lands in the
  pin, which is harmless (the part owns its pin wherever it is set) but can
  displace the part's entry content when that is still read later in the
  block. No listing in the differential showed a cost; unmeasured.
- **deadPinnedSets scans every block with Var accesses** under
  SkipDeadVarInitializers: +1.2-1.9% instructions in Lower on a synthetic
  of 200 blocks each setting pinned Vars, +0.1-0.2% on instrument/workload.
  A per-block "sets a pinned part" bit from the analysis pass would skip
  blocks that only read Vars.
- **The loop-reads path of fixState takes the GP bank unless fpVotes says
  FP**, as the constant-entry rule did before its wide-model guard: on 386
  a 64-bit part belongs in the FP bank (`defFP`). It cannot fire on 386
  today (never more than pinFree registers free); using `defFP` for the
  bank, or the same guard, would remove the trap.
- **The 386 scenariofuzz suite runs past an hour under QEMU** on base as
  well: TestFrameTableOracle and TestFrameTableOracleSSA compile the whole
  corpus for six targets inside the emulated process (about 90 s
  natively). QEMU gates should run them with `FRAMEORACLE_ARCH` limited, or
  skip them under emulation; a killed TestFrameTableOracleSSA's child,
  started through binfmt, can outlive it.
