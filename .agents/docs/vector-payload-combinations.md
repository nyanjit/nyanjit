# Combining vector payload optimizations (2026-12-13)

This follows the [inline experiment](vector-payload-experiment.md). The goal was to retain the benefit of shared byte storage without enlarging scalar builders or tying sealed data to temporary metadata.

The implementation uses 256-byte chunks for vector data and separate batches of 32 temporary instruction metadata records after the 384-row prefix. It starts a cursor on adjacent vector payloads, stores exact-capacity slices and skips the compaction index for these owned payloads. Reordering private flags makes room for one pointer inside the existing builder allocation class. Control flow, streams and non-owning builders use the ordinary append path. The builder clips cloned data on by-value builder detachment to preserve exact slice capacities.

## Method

Measured on arm64 core 5 with GOMAXPROCS=1 after idle checks. Each benchmark constructs and seals a program. Time changes are medians of paired ratios with reversed ordering each round. Negative values are faster. The three tail variants used six rounds at 90 ms per cell. The other six prototypes used six rounds at 95 ms. Confirmation used eight paired rounds at 125 ms per cell plus five pairs per randomized linker layout at 95 ms. Absolute figures are independent medians. Retained bytes per program come from one 48-program batch per variant after two garbage collections.

The original workloads are 16 and 384 constants (tiny, prefix), 2048 constants or two-input shuffle rows (c and s, suffix in bytes), a mix of constants and broadcasts, and an integer add chain. Sparse inserts a vector constant every 32 rows among integer constants. Scatter uses adjacent pairs every 32 rows. Edge builds 387 vector constants near the compact block boundary. The isolated and paired sparse inputs test the batching threshold. These synthetic workloads do not measure machine code execution.

The tail variants reuse spare capacity in the preceding compact payload. The numeric suffix is the chunk size. The Astra family batches bytes and metadata separately. a128 and a512 change the byte chunk size from the 256-byte default (astra). Small starts with a 64-byte chunk and four metadata rows. Solo allocates metadata individually. Exact allocates byte slices individually.

## Screening

| Variant | tiny | prefix | c16 | c64 | s16 | s64 | mix | scalar | sparse | edge | scatter |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| tail128 | +0.21% | +0.21% | -4.91% | -0.78% | -2.28% | +2.03% | -3.26% | +0.12% | - | - | - |
| tail256 | -0.02% | +0.84% | -5.47% | -1.79% | -2.84% | +0.67% | -3.16% | +0.21% | - | - | - |
| tail512 | -0.04% | -0.02% | -5.71% | -1.92% | -2.68% | +0.60% | -3.46% | +0.26% | - | - | - |
| a128 | -6.92% | -7.73% | -6.18% | -13.94% | -3.68% | -9.23% | -5.62% | -0.25% | -0.22% | -9.27% | -2.39% |
| astra | -7.15% | -8.75% | -7.97% | -16.55% | -5.27% | -10.49% | -7.41% | -0.18% | +0.21% | -11.17% | -2.73% |
| a512 | -6.58% | -8.31% | -8.08% | -18.03% | -5.33% | -12.12% | -7.13% | -0.18% | +0.20% | -12.03% | -2.74% |
| small | -6.41% | -8.90% | -7.02% | -15.80% | -5.86% | -9.96% | -7.59% | -0.38% | +0.20% | -10.63% | -2.34% |
| solo | -7.71% | -8.92% | -1.62% | -13.50% | -0.48% | -8.04% | -1.86% | +0.11% | +0.27% | -10.75% | -2.03% |
| exact | -3.22% | -3.62% | +0.35% | -12.81% | +1.57% | -9.71% | +0.24% | -0.50% | +0.21% | -5.13% | -1.15% |

## Confirmation

| Case | Before ns | After ns | Change | Wins | Allocs before | Allocs after | Bytes before | Bytes after | Retained before | Retained after |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| tiny | 3323 | 3088 | -7.07% | 8 | 39 | 21 | 16496 | 16312 | 3616 | 3632 |
| prefix | 46103 | 42168 | -8.61% | 8 | 419 | 51 | 297992 | 289872 | 64160 | 64176 |
| c16 | 253259 | 233712 | -7.71% | 8 | 3754 | 210 | 911032 | 857730 | 336544 | 336560 |
| c64 | 280577 | 234855 | -16.34% | 8 | 3754 | 594 | 1009336 | 956082 | 434848 | 434912 |
| s16 | 316422 | 302441 | -4.44% | 8 | 3754 | 210 | 911032 | 857730 | 336544 | 336560 |
| s64 | 394638 | 355872 | -10.29% | 8 | 3754 | 594 | 1009336 | 956082 | 434848 | 434912 |
| mix | 286755 | 268290 | -6.42% | 8 | 3754 | 210 | 911032 | 857730 | 336544 | 336560 |
| scalar | 162095 | 161901 | -0.06% | 5 | 31 | 31 | 685144 | 685144 | 303792 | 303792 |
| sparse | 159398 | 159911 | +0.44% | 0 | 151 | 144 | 691320 | 690304 | 304800 | 304800 |
| edge | 47190 | 42131 | -10.80% | 8 | 425 | 53 | 298280 | 292816 | 64208 | 64432 |
| scatter | 164341 | 160966 | -2.21% | 7 | 268 | 42 | 697528 | 697984 | 305824 | 305840 |

## Linker placement checks

| Seed | tiny | c16 | c64 | s16 | s64 | scalar | sparse |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 17 | -6.97% | -6.83% | -15.41% | -4.93% | -9.10% | -0.05% | -0.41% |
| 83 | -7.01% | -7.65% | -15.30% | -4.64% | -9.22% | -0.04% | -0.15% |

## Recommendation and limitations

Choose 256-byte chunks with 32 separate metadata records as the general-purpose compromise. For short constants the combined change saved 7.97% in screening. Without metadata batching the gain was 1.62%, and without byte batching time rose 0.35%. The 512-byte option won on wide vectors but retained an extra 256 bytes over the 256-byte option in both tiny and edge. The 128-byte option had smaller wide-vector gains. No single variant dominated every case.

All five dense vector workloads improved in every confirmation pair. The selected prototype retained 16 to 64 additional bytes in those cases, and 224 additional bytes just beyond the prefix. Unused space can accumulate for mixed payload widths. Scatter used 456 more allocated bytes per build. Sparse was slower in every default pair, but the direction reversed on both other layouts. The earlier scalar regression did not recur. These results apply to building sealed functions. Streaming takes its existing path and was not timed.

The builder suite passed for each variant. The confirmation copy passed focused race checks for compact round trips, segment behavior, cloned data and copied builders. The ownership probe mutated input constants and shuffle indices across 1100 pairs of widths 2 to 64, cleared a clone and checked exact capacities and independence in both sealed snapshots. The unchanged retention suite passed with 1,163,960 bytes per chain. TestVectorPayloadOwnership preserves this check in the builder suite.

The measurements include the concurrent compile-speed work and the instruction layout change in both the reference and the candidate. The vector builder change also passed builder and IR tests in isolation on 5b80bc7. The retention numbers describe the combined tree.
