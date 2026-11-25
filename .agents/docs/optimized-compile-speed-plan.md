# Optimized-tier compile time against Cranelift: plan (proposal, 2026-11-24)

Status: the user approved levers 2-5 (internal) on 2026-11-24 ("start the
four internal levers"); lever 1 (an `ir` entry point) and the target ratio
are still open.

## Measurement

Core 5 (Cortex-X925), one kernel per process, `instrument/jitbench`
harnesses, NyanJIT at the block-entry/ledger candidate (identical code to
6bf010c), Cranelift 0.137 from `.build/cranelift`. Compile includes IR
construction on both sides (NyanJIT `compile`; Cranelift `build` +
`compile`), µs, medians of two alternating rounds:

| Kernel | NyanJIT optimized | Cranelift speed | Ratio | Cranelift fast |
|---|---|---|---|---|
| tiny | 5.12 | 6.81 | 0.75 | 4.04 |
| chain100 | 195 | 307 | 0.64 | 132 |
| chain1000 | 1,993 | 3,161 | 0.63 | 1,313 |
| loop | 31.1 | 15.8 | 1.97 | 8.55 |
| pressure | 100 | 63.4 | 1.58 | 28.8 |
| collatz | 55.1 | 24.0 | 2.30 | 13.2 |
| fp | 65.0 | 34.3 | 1.89 | 18.0 |

Run time is equal or better than Cranelift speed (loop 2.57 ms against
3.22, collatz 9.01 against 9.26, fp 1.38 against 1.65, pressure 1.29
against 1.26). Straight-line code compiles faster than Cranelift; code with
blocks and loops compiles 1.6 to 2.3 times slower (collatz at the top,
pressure at the bottom). The block-entry/ledger round moves these by -0.3%
to +1.5%; the gap predates it (README tables, w9).

## Where the time goes

CPU profile of loop, collatz, fp and pressure on core 5 (16 s of samples;
shares of the whole process, which also binds and closes code):

| Phase | Share |
|---|---|
| per-block lowering (`lowerPass`) | 45% |
| of which: allocate and emit (`allocateBranchBlock`, `allocateBlock`) | 17% |
| of which: instruction selection (`selectProgramExports`) | 7.5% |
| of which: branch compaction, flag elision, relaxation, edges | 6% |
| preparation: Var promotion, threading, resealing | 8-11% |
| `ir.SealOwned` re-validation and facts after promotion and threading | 5-8% |
| Var home planning (`planVariableHomesWithCalls`) | 5-9% |
| segment recording (`segmentRecorder.program`) | 3-7% |
| bind and close (mmap, mprotect; not in the compile figure) | 8-13% |
| malloc and GC write barriers | about 20% (overlaps the rows above) |

GC is not the main lever: with `GOGC=400` compile drops 2-6%. Allocation
counts per compile are 131 (loop) to 226 (fp), 24-86 KB. Every block is
allocated once on these kernels (no retries). Write barriers come from
copying instruction structs that carry slices and strings
(`machine.Stream.Append`, `controlSegment`, selection, threading).

## Levers, cheapest first

1. **Seal once.** The program is validated and its facts computed at
   `Finish`, then again after promotion and again after threading
   (`ir.SealOwned`), although both rewrites are the compiler's own.
   Recomputing only the facts the rewrite changed, and validating compiler
   rewrites only in tagged builds, needs an `ir` entry point that compile can
   call: a new exported identifier, so it needs the user's approval
   (signature to be presented). Expected 5-8%.
2. **Threading and promotion scratch.** `threadCrossBlockValues` makes 15%
   of the allocations; promotion and threading rebuild block graphs that
   validation also builds. Reuse one graph and pooled buffers. Internal.
   Expected 3-5%.
3. **Home planning.** `planVariableHomesWithCalls` allocates 15% of the
   objects; most loop kernels have few Vars. Internal. Expected 2-4%.
4. **Per-block lowering.** Selection and allocation run per block with a
   fresh `Residency.Reset`, register tables and emitter lease each time; the
   fast-flags path selects and allocates a block twice when it fails. Pool
   per-compile state across blocks and skip the speculative pass when the
   predicate cannot be flag-only. Internal. Expected 5-10%.
5. **Pointer-free copies.** Instruction copies pay write barriers while GC
   runs. Passing indices instead of copying instructions in
   `controlSegment` and selection removes most of them. Internal. Expected
   2-4%.

Together these are about 20-30%: enough to bring the loop kernels to about
1.4-1.7 times Cranelift speed, not to parity. Parity would need fewer
passes (a single allocation over the function instead of per block, which
the Online port measured at +5-14% compile and was stopped), so it is not
proposed here.

## Measured so far (2026-11-24, core 5, alternating base/candidate, noise about 0.3%)

- Lever 2, threading's working lists pooled (about 10 fewer allocations per
  compile): tiny +0.56%, chain100 +0.28%, loop +0.09%, pressure +0.25%,
  collatz -0.09%, fp -0.19%: no gain. GC is not the cost, so allocation
  levers (2, 3) do not move time.
- Lever 1 probe (scratch copy only: the threaded program sealed without
  validation): loop -2.50%, pressure -2.92%, collatz -3.19%, fp -2.22%,
  tiny and chain100 unchanged.
- The profile is flat: per-block lowering is 41% of the samples, spread
  over selection scheduling, the allocator's per-block setup and walk, and
  four layout passes over the stream, none above 2-3%. The estimate of
  20-30% above was too high; levers 1-5 together look like 5-10%.
- Where the gap is: one block costs about 6-8 µs (tiny, one block, 5.1 µs;
  loop, four blocks, 31 µs). Closing much of it needs fewer per-block passes
  (selection and allocation in one walk, no per-block allocator setup,
  merged stream passes), a design of its own.

## Rules

Each step keeps generated code byte-identical (listing corpus, six targets,
both tiers) and is timed alone against the previous step with the
`nyanjit-jit-bench` procedure and the ABBA compile benchmark on core 19.
The baseline tier must not get slower.

## Open questions for the user

1. Proceed with levers 2-5 (internal) as one round, measured step by step?
2. Approve an `ir` entry point for lever 1? The exact signature will be
   presented first.
3. Is 1.4-1.7 times Cranelift speed on loop kernels the target, or is
   parity required (which reopens the whole-function allocator)?
