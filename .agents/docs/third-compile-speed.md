# Third compile-speed round

Reference 5b80bc7, Go 1.27.4, Linux arm64, core 5, GOMAXPROCS=1. The screening patches came from 9e155ad. Each separate diff was applied to fresh HEAD sources. The six-way build used all six individual diffs once. The other three rejected experiments were excluded.

## Independent experiments

Negative values mean less time or fewer retired instructions. Time changes are medians of paired ratios, with separate medians for absolute values. Each round reversed process order. The normal layout used eight pairs per comparison. Two more builds randomized function placement with linker seeds 17 and 83, six pairs each. The instruction counts include process startup and 96 passes per process, six pairs under perf stat instructions:u. The replay covers all 166 nyanvm functions including Template, FaultTable and vector clone and seal. Timing waited for an idle core and no active builds or emulators.

| Change | Full replay | Region | Tiny replay | Layout 17 full | Layout 83 full | Instructions | Allocs/pass |
| --- | --- | --- | --- | --- | --- | --- | --- |
| alloc | -0.71% | -0.54% | -0.05% | -1.43% | -0.48% | -0.83% | 3474 |
| mem | -0.15% | -0.47% | -0.17% | -1.06% | +0.14% | -0.53% | 3474 |
| alloc + mem | -1.07% | -1.45% | -0.29% | -2.24% | -0.95% | -1.33% | 3474 |
| outer | -0.29% | +0.47% | +1.09% | -1.88% | -0.25% | -0.38% | 3428 |
| label | -0.28% | +0.29% | +0.15% | -0.62% | -0.46% | -0.32% | 3474 |
| widths only | +0.25% | +0.42% | +0.53% | -1.16% | +1.19% | -0.06% | 3308 |
| frame metadata only | -0.15% | +0.24% | -0.86% | -1.15% | +0.03% | -0.12% | 3308 |
| frame | +0.03% | +0.24% | -1.46% | -1.20% | +0.52% | -0.18% | 3142 |
| pool | +0.32% | +0.79% | -0.52% | -1.67% | -0.05% | -0.13% | 3474 |
| original six | -2.34% | -1.69% | -3.45% | -3.48% | -1.59% | -2.06% | 3096 |
| final | -2.55% | -1.71% | -3.21% | -1.75% | -2.00% | -2.16% | 3110 |

The normal-layout full replay comparison used eight pairs for the prototypes and ten for the final implementation. The two randomized full-replay cells for the final implementation are independent reruns. Scalar replay tiny and jitbench tiny are different workloads.

- Skip constants and dead pure records after the allocation checker. Keep the shared lowering path for faulting access handling.
- Dispatch non-indexed arm64 Load64 and Store64 straight to the existing byte assembler. The separate memory change helped regions in all eight normal-layout pairs. The full-replay effect depends on layout.
- Skip the parameter scan only on blocks where the existing vars flag is clear. Scalar and native-vector parameter recording both set it.
- Removing the unused widths and simplifying frame metadata each saved 166 allocations per replay. The isolated width change had mixed timings. Stack checks and ordinary templates now avoid result-location construction. Managed templates and full reports keep it.
- Put the engine pool on the resolved target. The old global map held uncached targets after repeated GC. In isolation the full replay result varied with layout, but 64-bit baseline jitbench tiny improved under both randomized layouts.
- Acquire dominance scratch on the fifth cross-block use, and retain at most 2,048 integer-only records per pooled slice. The cap is per buffer. Pool hits and aggregate retention depend on concurrency and GC.

## Validation

Two-block control flow with the specified number of uses of an entry constant in the successor. Eight final pairs. The original eager pool added one allocation and cost 42.81% at zero uses. Delaying the lookup until the first use removed the allocation but still cost 15.26% with deferred cleanup. Returning buffers after successful validation avoids that defer. Invalid input can discard a borrowed buffer.

| Workload | HEAD ns | Final ns | Time | Wins | HEAD B | Final B | HEAD allocs | Final allocs |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | 120.0 | 122.9 | +2.42% | 0/8 | 0 | 0 | 0 | 0 |
| 1 | 399.6 | 399.8 | +0.03% | 4/8 | 656 | 656 | 8 | 8 |
| 16 | 882.5 | 785.6 | -11.07% | 8/8 | 1616 | 848 | 12 | 10 |
| 512 | 13,598.0 | 10,724.5 | -21.15% | 8/8 | 33360 | 848 | 17 | 10 |
| 4096 | 121,395.0 | 122,978.5 | +1.37% | 0/8 | 511184 | 511211 | 23 | 23 |

## Final replay

| Workload | HEAD ns | Final ns | Time | Wins | HEAD B | Final B | HEAD allocs | Final allocs |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| all | 2,693,270.0 | 2,629,944.5 | -2.55% | 10/10 | 1185485 | 1138003 | 3474 | 3110 |
| stream | 961,768.0 | 934,380.0 | -2.82% | 10/10 | 486135 | 482583 | 2236 | 1940 |
| tiny | 67,853.5 | 65,635.0 | -3.21% | 10/10 | 61576 | 60832 | 403 | 341 |
| mid | 438,598.5 | 425,096.0 | -2.99% | 10/10 | 249955 | 247843 | 1363 | 1187 |
| big | 405,598.5 | 394,654.5 | -2.83% | 10/10 | 174603 | 173906 | 470 | 412 |
| region | 1,153,080.0 | 1,133,814.0 | -1.71% | 10/10 | 276636 | 276396 | 376 | 356 |
| lower | 314,399.5 | 302,368.5 | -3.68% | 10/10 | 422659 | 378950 | 861 | 813 |

## Builder through Lower

Eight paired runs per jitbench kernel and width. Each tier summary is the geometric mean of its seven median time ratios.

- 32-bit baseline -0.88%, from -2.08% (chain1000) to +0.52% (collatz).
- 32-bit optimized -0.86%, from -2.80% (tiny) to +0.52% (pressure).
- 64-bit baseline -1.20%, from -2.99% (tiny) to -0.06% (collatz).
- 64-bit optimized -1.11%, from -4.00% (tiny) to -0.30% (fp).

| Workload | HEAD ns | Final ns | Time | Wins | HEAD B | Final B | HEAD allocs | Final allocs |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 64/baseline/tiny | 1,484.5 | 1,438.5 | -2.99% | 8/8 | 2264 | 2256 | 13 | 12 |
| 64/baseline/chain100 | 27,114.0 | 26,474.0 | -2.35% | 8/8 | 10580 | 10571 | 13 | 12 |
| 64/baseline/chain1000 | 260,519.5 | 254,891.5 | -2.08% | 8/8 | 92284 | 92144 | 13 | 12 |
| 64/baseline/loop | 4,211.0 | 4,194.5 | -0.18% | 5/8 | 3464 | 3464 | 15 | 14 |
| 64/baseline/pressure | 11,789.5 | 11,797.5 | -0.23% | 6/8 | 4713 | 4713 | 15 | 14 |
| 64/baseline/collatz | 7,008.0 | 6,999.5 | -0.06% | 4/8 | 3824 | 3824 | 15 | 14 |
| 64/baseline/fp | 11,793.0 | 11,728.0 | -0.48% | 7/8 | 4568 | 4560 | 37 | 36 |
| 64/optimized/tiny | 2,129.0 | 2,046.5 | -4.00% | 7/8 | 2648 | 2640 | 17 | 16 |
| 64/optimized/chain100 | 39,264.0 | 39,041.0 | -0.35% | 5/8 | 31326 | 31317 | 17 | 16 |
| 64/optimized/chain1000 | 371,083.5 | 366,782.5 | -1.24% | 8/8 | 287753 | 282949 | 17 | 16 |
| 64/optimized/loop | 6,667.0 | 6,628.0 | -0.68% | 8/8 | 7377 | 7377 | 43 | 42 |
| 64/optimized/pressure | 18,682.5 | 18,630.5 | -0.41% | 6/8 | 15622 | 15622 | 43 | 42 |
| 64/optimized/collatz | 11,741.5 | 11,652.5 | -0.75% | 6/8 | 12147 | 12147 | 63 | 62 |
| 64/optimized/fp | 15,931.0 | 15,855.0 | -0.30% | 5/8 | 10794 | 10794 | 71 | 70 |
| 32/baseline/tiny | 1,640.0 | 1,576.5 | -1.79% | 5/8 | 2288 | 2280 | 13 | 12 |
| 32/baseline/chain100 | 27,211.0 | 26,648.5 | -1.76% | 8/8 | 10559 | 10569 | 13 | 12 |
| 32/baseline/chain1000 | 258,834.0 | 253,468.5 | -2.08% | 8/8 | 88803 | 92055 | 13 | 12 |
| 32/baseline/loop | 4,300.0 | 4,298.0 | -0.12% | 5/8 | 3496 | 3496 | 15 | 14 |
| 32/baseline/pressure | 11,856.5 | 11,774.5 | -0.33% | 7/8 | 4712 | 4713 | 15 | 14 |
| 32/baseline/collatz | 7,069.5 | 7,079.5 | +0.52% | 2/8 | 3824 | 3824 | 15 | 14 |
| 32/baseline/fp | 11,925.0 | 11,827.5 | -0.61% | 6/8 | 4712 | 4704 | 37 | 36 |
| 32/optimized/tiny | 2,193.5 | 2,129.5 | -2.80% | 6/8 | 2672 | 2664 | 17 | 16 |
| 32/optimized/chain100 | 39,093.0 | 38,843.0 | -0.64% | 5/8 | 31347 | 31317 | 17 | 16 |
| 32/optimized/chain1000 | 370,465.0 | 366,020.0 | -1.33% | 8/8 | 292513 | 282943 | 17 | 16 |
| 32/optimized/loop | 6,737.0 | 6,674.5 | -0.51% | 6/8 | 7409 | 7409 | 43 | 42 |
| 32/optimized/pressure | 18,667.5 | 18,700.0 | +0.52% | 3/8 | 15622 | 15622 | 43 | 42 |
| 32/optimized/collatz | 11,823.0 | 11,759.0 | -0.55% | 5/8 | 12147 | 12147 | 63 | 62 |
| 32/optimized/fp | 16,060.5 | 15,971.0 | -0.70% | 5/8 | 10938 | 10938 | 71 | 70 |

## Scaling

Median growth per doubling from five interleaved four-size fits. The limit is 2.30x.

| Workload | HEAD Prepare | Final Prepare | HEAD Builder | Final Builder |
| --- | --- | --- | --- | --- |
| chain | 1.968 | 1.968 | 1.945 | 1.947 |
| pressure | 2.001 | 1.994 | 1.835 | 1.837 |
| fp | 1.928 | 1.929 | 1.878 | 1.876 |
| loops | 2.024 | 2.003 | 1.969 | 1.973 |
| calls | 1.975 | 1.975 | 1.925 | 1.931 |
| vectors | 1.997 | 1.996 | 1.888 | 1.882 |
| scopes | 2.016 | 2.009 | 2.007 | 2.016 |
| many-vars | 2.023 | 2.024 | 2.019 | 2.024 |
| many-vars-loop | 2.009 | 2.004 | 2.026 | 2.026 |
| region-tail | 1.393 | 1.392 | 1.381 | 1.37 |
| region-late | 1.255 | 1.257 | 1.141 | 1.137 |
| deep-scopes | 2.041 | 2.039 | 2.075 | 2.09 |
| deep-scope-loops | 2.141 | 2.142 | 2.132 | 2.093 |
| nested-loops | 2.213 | 2.233 | 2.11 | 2.126 |
| outer-values | 1.969 | 1.964 | 1.741 | 1.73 |
| outer-values-threaded | 1.962 | 1.962 | 1.851 | 1.844 |

## Checks and remaining risks

The full replay produced 68,160 bytes with SHA-256 `5d92160aedb6383991dba71854378b8da63e0fff3ef437cc9dbc89713f3a7c7c` on both sides. The comparison also matched all 71,496 rows from 2,979 programs, six target architectures, two tiers and two input paths (Stream and sealed). It compared listings, report snapshots, frame and fault tables, register scopes, relocations and linked bytes or errors. Of these rows, 358 reported matching lowering errors. Cross-target parity checks compilation on arm64, not execution on every CPU.

The normal and race runs passed 562 top-level tests each, scratch poisoning passed 565 and allocation checking passed 572. The corresponding skip counts were 15, 15, 12 and 27. The root, builder, compile and ir packages passed in full on arm64. Package vet passed for compile and ir. The focused working-tree tests included native-vector and scalar label rejection, concurrent valid and invalid dominance checks, target collection and frame budgets.

Two pre-existing failures matter for interpreting these results.

- TestBaselineManagedCorpus failed on the unmodified reference and the initial combined build in params/wide-pair. The full and focused suite counts above use the earlier managed-width test-only overlay in scratch. It sizes result storage from the derived signature and uses CallResults. All 338 entries passed. The overlay is excluded from this round's code.
- With NYANJIT_PERF_RETAINED=1 all seven scratch budget and decay tests passed. TestSealedProgramRetention exceeded the chain limit of 1,163,984 B/program on both sides (HEAD 1,221,300, final 1,221,296). The other seven sealed workloads passed. No limits were raised.

The uncached-target test failed against the previous global map and passed with the target-owned pool. A scratch probe checked the outer-use buffer cap at 2,048 and 2,049 records and with 65,536 records. Validation still costs about 3 ns more at zero outer uses, with no extra allocation. A 4,096-use program exceeds the pool cap and slowed by 1.37%. The benefit is concentrated in medium-sized cross-block lists.

## Longer checks for possible regressions

In the main matrix 32-bit baseline Collatz and optimized pressure each cost 0.52% more. The 64-bit baseline Collatz regression seen during development did not reproduce in the final matrix. These are eight additional alternating pairs per cell with 450 ms per benchmark. A small ratio with mixed direction across samples is weak evidence.

| Workload | HEAD ns | Final ns | Time | Wins | HEAD B | Final B | HEAD allocs | Final allocs |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 64/baseline/pressure | 11,707.5 | 11,646.0 | -0.36% | 8/8 | 4714 | 4714 | 15 | 14 |
| 64/baseline/collatz | 6,836.0 | 6,852.5 | +0.35% | 2/8 | 3824 | 3824 | 15 | 14 |
| 64/optimized/pressure | 18,225.5 | 18,255.5 | +0.08% | 3/8 | 15621 | 15621 | 43 | 42 |
| 64/optimized/collatz | 11,402.0 | 11,362.5 | -0.43% | 7/8 | 12146 | 12146 | 63 | 62 |
| 32/baseline/pressure | 11,710.5 | 11,652.0 | -0.58% | 7/8 | 4713 | 4713 | 15 | 14 |
| 32/baseline/collatz | 6,960.5 | 6,994.0 | +0.30% | 0/8 | 3824 | 3824 | 15 | 14 |
| 32/optimized/pressure | 18,306.0 | 18,309.0 | -0.05% | 5/8 | 15621 | 15621 | 43 | 42 |
| 32/optimized/collatz | 11,486.0 | 11,433.0 | -0.47% | 8/8 | 12146 | 12146 | 63 | 62 |

Longer samples put baseline Collatz at +0.30% for 32 bits (eight losses) and +0.35% for 64 bits (six losses). The 32-bit optimized pressure result was effectively flat. The repeatable small Collatz cost is a tradeoff for the larger aggregate improvement. These ratios are specific to this arm64 host. The replay reductions for other CPUs have not been timed.

Raw artifacts for this run are in `.agents-workspace/tmp/codex-20261212/round3/`. The reference and selected trees are `base` and `final`. The digest, hash, timing samples and test logs remain separate from the source changes.
