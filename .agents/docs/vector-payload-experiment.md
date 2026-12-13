# Inline vector payload experiment (2026-12-13)

The builder stores the first 384 instructions directly. Later instructions use compact blocks and allocate optional metadata when they have data, arguments, calls or symbols. The experiment kept the public IR and the 768-byte builder allocation class unchanged. All variants were scratch copies of the working tree after the instruction field reorder.

- Inline 16 and inline 64 co-allocate the optional metadata with a fixed byte array for eligible compact vector rows. The 16-byte version falls back to ordinary slices for wider payloads. Both preserve the prefix, control-flow and stream paths.
- Chunks use separate 256-byte backing arrays and give each payload an exact-capacity slice. The cursor lives in a compact block descriptor. A cursor directly in Builder failed TestBuilderSizeClass at 784 bytes, so that version was discarded before timing.
- The scalar control uses dependent integer adds. Tiny and prefix build 16 and 384 vector constants. Other cases build 2048 rows of constants, two-input shuffles or a mix of one constant per eight rows with broadcasts. Vector programs finish with a scalar extraction. Numbers in workload names give payload bytes. No lowering or execution is timed.

Eight alternating rounds on arm64 CPU 5 with GOMAXPROCS=1, 115 ms per cell after idle checks. Times cover construction through Finish. Changes are medians of paired ratios. Lower is better. Heap figures measure 48 sealed programs after two garbage collections in one separate run per variant.

| Workload | Variant | Median ns | Time change | Faster pairs | B/op | Allocs/op | Retained B/program |
| --- | --- | --- | --- | --- | --- | --- | --- |
| tiny | Original | 3334 | - | - | 16496 | 39 | 3616 |
| tiny | Inline 16 | 3368 | +0.51% | 0/8 | 16496 | 39 | 3616 |
| tiny | Inline 64 | 3349 | +0.32% | 1/8 | 16496 | 39 | 3616 |
| tiny | Chunks | 3305 | -0.86% | 7/8 | 16496 | 39 | 3616 |
| prefix | Original | 46682 | - | - | 297992 | 419 | 64160 |
| prefix | Inline 16 | 47365 | +1.34% | 0/8 | 297992 | 419 | 64160 |
| prefix | Inline 64 | 47102 | +0.87% | 2/8 | 297992 | 419 | 64160 |
| prefix | Chunks | 46462 | -0.81% | 7/8 | 298016 | 419 | 64160 |
| c16 | Original | 255755 | - | - | 911032 | 3754 | 336544 |
| c16 | Inline 16 | 252196 | -1.46% | 7/8 | 859192 | 2086 | 469664 |
| c16 | Inline 64 | 249222 | -2.37% | 8/8 | 939064 | 2086 | 549536 |
| c16 | Chunks | 237864 | -6.73% | 8/8 | 911120 | 2195 | 336560 |
| c64 | Original | 280855 | - | - | 1009336 | 3754 | 434848 |
| c64 | Inline 16 | 286903 | +2.58% | 1/8 | 1009336 | 3754 | 434848 |
| c64 | Inline 64 | 273015 | -3.09% | 8/8 | 957496 | 2086 | 567968 |
| c64 | Chunks | 274733 | -2.23% | 8/8 | 1009472 | 2507 | 434912 |
| s16 | Original | 315976 | - | - | 911032 | 3754 | 336544 |
| s16 | Inline 16 | 313922 | -0.67% | 8/8 | 859192 | 2086 | 469664 |
| s16 | Inline 64 | 314268 | -0.52% | 7/8 | 939064 | 2086 | 549536 |
| s16 | Chunks | 293715 | -7.03% | 8/8 | 911120 | 2195 | 336560 |
| s64 | Original | 389395 | - | - | 1009336 | 3754 | 434848 |
| s64 | Inline 16 | 410351 | +5.00% | 0/8 | 1009336 | 3754 | 434848 |
| s64 | Inline 64 | 393328 | +0.62% | 0/8 | 957496 | 2086 | 567968 |
| s64 | Chunks | 380360 | -2.35% | 7/8 | 1009472 | 2507 | 434912 |
| mix | Original | 287155 | - | - | 911032 | 3754 | 336544 |
| mix | Inline 16 | 283188 | -1.30% | 8/8 | 859192 | 2086 | 469664 |
| mix | Inline 64 | 281404 | -2.05% | 8/8 | 939064 | 2086 | 549536 |
| mix | Chunks | 275043 | -4.23% | 8/8 | 911120 | 2195 | 336560 |
| scalar | Original | 161035 | - | - | 685144 | 31 | 303792 |
| scalar | Inline 16 | 161636 | +0.24% | 0/8 | 685144 | 31 | 303792 |
| scalar | Inline 64 | 161395 | +0.23% | 1/8 | 685144 | 31 | 303792 |
| scalar | Chunks | 164989 | +2.45% | 0/8 | 685216 | 31 | 303794 |

## Decision

Keep the current implementation. Inline allocation cuts the count for 2048 short constants by 1668, yet a sealed Data slice points into the combined object and keeps the metadata alive too. The 16-byte and 64-byte variants respectively retain 133120 and 212992 additional bytes per program. Even the faster 64-byte version regresses on wide shuffles. Prefix workloads cannot benefit from the compact storage change.

Chunks avoid keeping metadata alive and improved all five large vector cases, with the strongest result on 16-byte shuffles. They also increased scalar build time by 2.45% in all eight pairs and added 72 allocated bytes per scalar program. That comparison used one binary layout. It does not distinguish source effects from code placement. Sparse payloads can also leave unused space in the final chunk. No candidate was installed.

All four scratch trees passed the builder suite. Focused race runs included compact round trips, segment tests and a snapshot test with 1100 constant/shuffle pairs at widths from 2 to 64 bytes. The latter changed the caller buffers after use, finished a by-value builder copy and the original, then cleared cloned data and checked both snapshots for exact contents, independent storage and slice capacity. These synthetic programs isolate construction costs. They do not establish improvements in end-to-end compilation.
