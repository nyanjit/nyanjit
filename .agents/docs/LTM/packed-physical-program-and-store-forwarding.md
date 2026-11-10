# Packed Physical Program and Store Forwarding

## Summary

The optimized Unit stores a pointer-free physical program with side tables, reducing durable output size. The successful representation decodes in place and in batches to avoid store-to-load forwarding stalls introduced by narrow-field stores followed by wide struct copies.

## Key Facts

- Packed instructions are 56 bytes versus 136-byte located instructions on a 64-bit host (52 versus 88 on a 32-bit host).
- Data, Symbol, Table and CallAreaBytes use side tables. PC and Slot use signed 32-bit inline fields with full-width side-table outliers, preserving every int value through add, replacement and PC mutation.
- Unwind generation reads frame, return and last instructions rather than decoding the whole stream.
- Whole-instruction passes decode batches of 16 on the stack; narrow queries read packed fields directly.
- The located output is owned by the Unit and cannot be returned to compile scratch.

## Details

The 2026-11-06 TODO sweep reduced the earlier 64-byte packed form to 56
bytes without changing the batch/in-place decoding strategy. Explicit
wide/compact transitions supplement the existing exhaustive field and random
mutation tests. The historical percentages below describe the earlier
64-byte representation, not an additional measured gain from the width change.
See [the sweep record](../JOURNAL.md#todo-sweep-2026-11-06) for local allocation and
timing measurements and their limits.

The initial compact change lowered memory per optimized compile 10-26% but slowed compile time 1.8% on ppc64le through 9.2% on 386. A three-way benchmark (before / small fixes only / everything) isolated this: the loong64 assembler improvement of 11.6% would otherwise have hidden its compact regression.

386 many-vars put `(*physicalCode).at` at 15% of CPU. Its consumers included FP clobber reporting, per-instruction spill scanning and implicit-write reports; some wrapped each instruction in a one-element slice. Narrow stores built a struct that was then returned/copied as a 136-byte value using wide loads, defeating store forwarding. Both packInsn and at, and their callee argument copies, repeated the pattern.

The rework changed movement rather than pass order:

- pack writes fields directly to the reserved packed slot.
- decode writes into caller-provided instruction storage.
- Passes needing whole instructions decode 16 per stack batch.
- The FP report constructs only the seven FloatWrites cache-key fields.
- Spill scanning reads op, bits and slot directly.

Every pass still observes instructions at the same stage. Against the tree without compact storage, optimized compile improved:

| Target | Change |
|---|---|
| 386 | -5.9% |
| amd64 | -3.0% |
| arm64 | -2.4% |
| riscv64 | -1.5% |
| ppc64le | -1.3% |
| loong64 | -0.5% |

386 many-vars fell 10.1 -> 7.4 ms. The work-summary comparison reports memory down 18-38% against 537ae6f; that baseline differs from the initial compact-only 10-26% measurement. The period used BenchmarkZZW8/jitbench on one Cortex-X925 core, with core-5/GOMAXPROCS=1 alternating comparisons where specified; the journal does not give a separate round count for every compact comparison.

A separate vector pool regression arose because sync.Pool outputs were capped at 4 MiB, while vector workloads exceeded the cap. An exact-size result copy added cost without any reuse (+7-20% both tiers). Initially, unpoolable outputs transferred directly; the 2026-11-06 continuation removed the global buffer pool and reserves owned output using operation bounds instead. At the time of the original review the loong64 size-query guarantee was only fewer allocations than a fresh assembler, because large constants still boxed listing arguments. The first TODO sweep split word emission from description and the test now requires zero allocations. See [the sweep](../JOURNAL.md#todo-sweep-2026-11-06) and [its continuation](../JOURNAL.md#todo-continuation-2026-11-06) for those separate measurements.

## Files

- `compile/physical_code.go`, `compile/physical_code_test.go`: representation and decoding.
- `compile/report_fp.go`, `compile/report_special.go`, `compile/report_writes.go`: reports and field access.
- `compile/vector_legalize.go`, `compile/vector_capacity.go`: owned output reservation and excess-capacity compaction.

## Test Coverage

Representation tests and deterministic six-target/two-tier snapshots cover decoding and identical listings/reports. `TestFloatWriteKeyCoversInputs` pins narrow FP query inputs. Native gates, poison/retention/race checks and the QEMU matrix passed after the initially unverified work. Performance required the separate three-way benchmark; equivalent output did not reveal regressions.

## Pitfalls

Do not infer that fewer fields or bytes necessarily means faster execution. Inspect generated loads/stores and copies between representations. The implemented 56-byte form uses 32-bit inline PC/Slot with full-width side entries; its round-trip and transition tests must preserve every int value. Control fragments still use located bodies.

## Sources

Consolidated from these headings in `.agents/docs/JOURNAL.md`:

- 2026-11-05 — The located copy is the Unit's output, and what could be removed instead
- 2026-11-05 — Unverified fixes, and the benchmark that caught two regressions
- 2026-11-05 — Store forwarding, not field count, made the compact form slow
- 2026-11-05 — Work summary: 386 parity and compile cost, 2026-10-30 to 2026-11-05
