# Carryless multiplication pilot

The current Builder emits a single OpIntrinsic for carryless multiplication. Its two Args are the operands and Imm is the full function ID. The typed deferred expression and the generic call agree at materialization. The source IR no longer accepts the old backend selector, which remains the operation for machine selection, capability queries and reports. No FORMS changes in the pilot. Explicit FMA stays in core IR.

## Evidence

Compared with 9e155ad using the same Builder source. All 960 combinations matched on Template bytes, assembly listing, VectorOperations and FPStatusModified. Each test loads two vectors, multiplies them and stores the complete result. The matrix includes 128/256/384/512 bits, four selectors, two tiers, sealed and bound construction, default and disabled vector policy on all six targets and required hardware on amd64/386/arm64. This compares lowering, not runtime results on every target.

Execution checks on native arm64 and QEMU amd64 and 386 covered all selectors, all output words and three chained products. On 386 some Go entries reject the scalar expansion's oversized frame as expected. C foreign entries execute those cases. No Docker or cross-gcc e2e runs.

## Small-function cost

One 128-bit product on arm64 with PMULL required. Includes building the function and producing a Template. GOMAXPROCS=1, core 5, alternating order. This is a microbenchmark of a single function. Original medians and final medians in ns, median paired time change, and additional allocated bytes and allocations per compile over four pairs.

| Tier | Input | Original | Pilot | Time | Bytes | Allocations |
|---|---|---:|---:|---:|---:|---:|
| Baseline | Sealed | 50,165 | 50,291 | +0.24% | +16 | +1 |
| Baseline | Bound | 52,993 | 52,969 | -0.05% | +16 | +1 |
| Optimized | Sealed | 10,816 | 10,919 | +0.90% | +32 | +2 |
| Optimized | Bound | 12,170 | 12,322 | +1.21% | +48 | +3 |

An earlier six-pair trial showed +0.83%, -0.27%, +1.28% and +1.81% respectively. Skipping compaction bookkeeping for exact owned Args and storing two input IDs in a compact Stream row saved one allocation on sealed input and 48 bytes on optimized bound input relative to that trial. Noncanonical fields still survive replay and validation. The extra costs are small but consistent on the optimized tier. The pilot demonstrates a uniform extension mechanism, with no claim of a compile-speed win. Avoid generalizing this change to common operations based on these results.
