# Second compile-speed round

Tested on 2026-12-12 against a fresh archive of c39c66b. The patch changes only private compiler code and tests. No build configuration, API, opcode or encoding form changes.

The retained changes reduced full nyanvm replay time by **4.27%** in eight of eight pairs. Separate medians were 2.801 and 2.685 ms. Allocated bytes fell from 1,587,330 to 1,185,483 per pass (25.32%), and allocation counts from 3,476 to 3,474. Retired instructions fell 3.69%. Scalar blocks saved 2.11%, regions 2.82% and vectors 9.86%. These are compile-time results on one host.

## Decisions

- Reuse instruction storage only for a whole-program vector legalization consumed synchronously by the shared engine. Returning a borrowed array clears its pointer-bearing rows. The upper bound per pooled array is the smaller of 4,096 rows and the 1 MiB pointer scratch limit. This separate sync.Pool can hold multiple buffers, and GC may drop entries. Legalization errors discard their buffer. Later errors and SSA retries return eligible buffers by defer. Pass-through inputs are never returned. SSA owns and compacts its programs as before.
- Reuse alone failed to save vector time. Excess-capacity compaction replaced reusable backing storage with a smaller copy, so the next conservative reservation often had to allocate again. Omitting compaction only for temporary engine output produced a repeatable gain. Keep the reservation pass. Enough space for the source does not imply enough for the legalization, particularly with carryless multiplication. Skipping the estimate improved the eight vector functions a further 2.93% in direct pairs, but lost 0.16% on the full replay.
- Check the three record operands in order. A reachable entry definition already assigned a cross-block ID dominates all reachable users. Append each such use directly, retaining duplicates. First uses, non-entry dominance, arguments, capture and predicate paths retain their checks. Fault-edge checks still run after collection.
- Skip the arm64 relaxation scan below 32 KiB after reserving all loop padding and accounting for long loads and tables. Even TBZ and TBNZ can span the body. Trimming padding can only reduce distances. Exactly 32 KiB stays on the general path because the positive reach ends at 32,764 bytes. Other targets retain their scans.
- Leave Go PGO optional. On unchanged HEAD trained with the supplied all.cpu, full replay saved 1.42% in six of six pairs, with 26 fewer allocations. The vector subset lost 0.18%. On held-out jitbench tiny, pressure and loop the savings were 1.73%, 1.39% and 1.59%. The replay test executable grew by 98,592 bytes. The replay shares its workload with training, so the held-out results are more informative for other users. PGO and source changes were measured separately.

## Method

Linux arm64, Go 1.27.4, Cortex-X925 core 5, GOMAXPROCS=1. Host load and processes checked before timing. Builds and validation ran outside timing windows. Adjacent pairs alternate order AB then BA. Positive percentages mean lower cost. Percentages are medians of paired reductions, so ratios of the displayed separate medians may differ. The scratch overlays were rebuilt from HEAD. The full prototype row includes the risky estimate shortcut. The final row keeps estimation, bounds retained bytes and factors the repeated entry check into a local helper.

The nyanvm replay covers 148 scalar blocks, 10 regions and eight cloned and sealed vector functions. It includes Template and FaultTable. The isolated tests used six pairs with 105 ms per replay cell and 85 ms per jitbench cell. The final comparison used eight 145 ms pairs across every replay group and six 75 ms pairs across the jitbench matrix. Jitbench measures Builder through Lower. The independent trials use BenchmarkPhase on baseline tiny, pressure and loop. The final matrix uses the same kernels through both bound tiers at both widths. No generated-code runtime claims.

The instructions column counts userspace retired instructions using perf stat for a fixed number of full replays, including process startup and corpus loading. Independent comparisons use four pairs of 36 passes, the final comparison six pairs of 64. These are a check on code placement effects, not isolated compiler counts.

## Independent results

| Experiment | Full | Wins | Blocks | Regions | Vectors | Instructions | Tiny | Pressure | Loop |
|---|---|---|---|---|---|---|---|---|---|
| Reuse only | +0.13% | 3/6 | +0.20% | -0.57% | -0.40% | -0.14% | -0.81% | +0.18% | -0.31% |
| Skip compaction only | +0.06% | 3/6 | +0.15% | -0.21% | +1.48% | -0.03% | +0.03% | -0.02% | +0.01% |
| Skip compaction given reuse | +1.61% | 6/6 | -0.09% | -0.18% | +11.34% | +0.90% | +0.00% | -0.00% | -0.36% |
| Skip estimate with reuse | +0.36% | 4/6 | -0.20% | +0.17% | +3.92% | +0.41% | +0.13% | +0.23% | -0.22% |
| Reuse plus no compaction | +1.61% | 6/6 | +0.16% | -0.53% | +10.91% | +0.86% | -1.05% | -0.09% | -0.55% |
| Also skip estimate | -0.16% | 2/6 | +0.10% | -0.06% | +2.93% | +0.06% | +0.37% | -0.11% | -0.07% |
| All three vector changes | +2.09% | 6/6 | +0.03% | -0.39% | +12.71% | +0.93% | -2.30% | +0.06% | -1.04% |
| Unroll only | +0.59% | 4/6 | +0.57% | +1.11% | +0.12% | +1.06% | -0.41% | +0.66% | -1.19% |
| Entry shortcut only | +0.84% | 5/6 | +1.05% | +0.59% | +0.71% | +0.75% | -1.50% | -1.15% | -1.44% |
| Both operand changes | +1.52% | 6/6 | +2.40% | +2.40% | -0.16% | +2.16% | -3.43% | +1.31% | -0.56% |
| arm64 branch scan | +0.71% | 4/6 | +0.65% | +0.80% | +0.18% | +0.32% | -0.10% | +0.63% | +0.53% |
| Full prototype | +3.98% | 6/6 | +2.08% | +3.06% | +13.47% | +3.40% | -0.27% | +1.45% | +1.33% |
| Go PGO on HEAD | +1.42% | 6/6 | +2.09% | +1.11% | -0.18% | +2.32% | +1.73% | +1.39% | +1.59% |
| Final candidate | +4.27% | 8/8 | +2.11% | +2.82% | +9.86% | +3.69% | +0.11% | +1.92% | +0.61% |

## Final timing details

| Workload | HEAD ns | Candidate ns | Time saved | Wins | HEAD B | Candidate B | HEAD allocs | Candidate allocs |
|---|---|---|---|---|---|---|---|---|
| compile distinctfalse-repeat1 | 15032 | 9090 | +39.54% | 6/6 | 7 | 4 | 0 | 0 |
| compile distinctfalse-repeat4 | 58582 | 33944 | +42.09% | 6/6 | 168 | 98 | 0 | 0 |
| compile distincttrue-repeat1 | 21968 | 21446 | +2.38% | 6/6 | 23 | 23 | 0 | 0 |
| compile distincttrue-repeat4 | 66048 | 45784 | +30.63% | 6/6 | 229 | 160 | 0 | 0 |
| replay all | 2800527 | 2684608 | +4.27% | 8/8 | 1587330 | 1185483 | 3476 | 3474 |
| replay big | 413232 | 399686 | +3.43% | 8/8 | 174603 | 174603 | 470 | 470 |
| replay lower | 352339 | 317316 | +9.86% | 8/8 | 824519 | 422659 | 863 | 861 |
| replay mid | 441801 | 433184 | +1.95% | 8/8 | 249956 | 249956 | 1363 | 1363 |
| replay region | 1185913 | 1151360 | +2.82% | 8/8 | 276636 | 276636 | 376 | 376 |
| replay stream | 971548 | 949187 | +2.11% | 8/8 | 486135 | 486135 | 2236 | 2236 |
| replay tiny | 68077 | 67950 | +0.39% | 5/8 | 61576 | 61576 | 403 | 403 |
| speed 32/baseline/chain100 | 27218 | 27307 | -0.24% | 2/6 | 10549 | 10549 | 13 | 13 |
| speed 32/baseline/chain1000 | 256928 | 258003 | -0.30% | 2/6 | 86430 | 86430 | 13 | 13 |
| speed 32/baseline/collatz | 7190 | 7053 | +1.16% | 5/6 | 3824 | 3825 | 15 | 15 |
| speed 32/baseline/fp | 9990 | 9880 | +0.34% | 5/6 | 4408 | 4408 | 18 | 18 |
| speed 32/baseline/loop | 4343 | 4310 | +0.90% | 6/6 | 3496 | 3496 | 15 | 15 |
| speed 32/baseline/pressure | 12050 | 11865 | +1.75% | 6/6 | 4713 | 4713 | 15 | 15 |
| speed 32/baseline/tiny | 1710 | 1713 | -0.00% | 3/6 | 2288 | 2288 | 13 | 13 |
| speed 32/optimized/chain100 | 38900 | 38363 | +0.00% | 3/6 | 31342 | 31434 | 17 | 17 |
| speed 32/optimized/chain1000 | 367662 | 366049 | -0.20% | 3/6 | 284358 | 301865 | 17 | 17 |
| speed 32/optimized/collatz | 11971 | 11672 | +1.40% | 6/6 | 12147 | 12149 | 63 | 63 |
| speed 32/optimized/fp | 13982 | 13714 | +0.95% | 6/6 | 10642 | 10643 | 52 | 52 |
| speed 32/optimized/loop | 6902 | 6792 | +1.52% | 5/6 | 7410 | 7410 | 43 | 43 |
| speed 32/optimized/pressure | 18968 | 18713 | +1.39% | 5/6 | 15624 | 15624 | 43 | 43 |
| speed 32/optimized/tiny | 2212 | 2136 | +3.07% | 5/6 | 2672 | 2672 | 17 | 17 |
| speed 64/baseline/chain100 | 26940 | 27018 | -0.29% | 2/6 | 10617 | 10617 | 13 | 13 |
| speed 64/baseline/chain1000 | 260980 | 262400 | -0.52% | 0/6 | 98476 | 98836 | 13 | 13 |
| speed 64/baseline/collatz | 7040 | 7044 | -0.28% | 2/6 | 3824 | 3824 | 15 | 15 |
| speed 64/baseline/fp | 9792 | 9822 | -0.42% | 3/6 | 4264 | 4264 | 18 | 18 |
| speed 64/baseline/loop | 4246 | 4221 | +0.61% | 4/6 | 3464 | 3464 | 15 | 15 |
| speed 64/baseline/pressure | 12000 | 11825 | +1.92% | 6/6 | 4713 | 4713 | 15 | 15 |
| speed 64/baseline/tiny | 1523 | 1496 | +0.11% | 3/6 | 2264 | 2264 | 13 | 13 |
| speed 64/optimized/chain100 | 38548 | 38882 | -0.42% | 1/6 | 31426 | 31342 | 17 | 17 |
| speed 64/optimized/chain1000 | 369101 | 367786 | +0.87% | 4/6 | 300864 | 292574 | 17 | 17 |
| speed 64/optimized/collatz | 11889 | 11767 | +1.06% | 6/6 | 12147 | 12147 | 63 | 63 |
| speed 64/optimized/fp | 13848 | 13770 | +0.68% | 6/6 | 10498 | 10498 | 52 | 52 |
| speed 64/optimized/loop | 6781 | 6732 | +0.79% | 6/6 | 7378 | 7378 | 43 | 43 |
| speed 64/optimized/pressure | 18958 | 18696 | +1.15% | 6/6 | 15624 | 15624 | 43 | 43 |
| speed 64/optimized/tiny | 2042 | 2140 | -2.67% | 1/6 | 2648 | 2648 | 17 | 17 |

## Fan-out and expansion

| Pair | Case | Base ns | Trial ns | Saved | Wins | Base B | Trial B |
|---|---|---|---|---|---|---|---|
| Skip estimate | Expansion | 436094 | 1356644 | -211.55% | 0/6 | 1519540 | 7774212 |
| Entry | Shared x1 | 15054 | 9202 | +38.85% | 6/6 | 10 | 6 |
| Entry | Shared x4 | 58603 | 33977 | +42.06% | 6/6 | 232 | 135 |
| Entry | Distinct x1 | 21980 | 22504 | -2.46% | 0/6 | 32 | 33 |
| Entry | Distinct x4 | 66080 | 47069 | +28.77% | 6/6 | 314 | 226 |
| Final | Shared x1 | 15032 | 9090 | +39.54% | 6/6 | 7 | 4 |
| Final | Shared x4 | 58582 | 33944 | +42.09% | 6/6 | 168 | 98 |
| Final | Distinct x1 | 21968 | 21446 | +2.38% | 6/6 | 23 | 23 |
| Final | Distinct x4 | 66048 | 45784 | +30.63% | 6/6 | 229 | 160 |
| Unroll | Shared x1 | 15055 | 14090 | +6.45% | 6/6 | 10 | 9 |
| Unroll | Shared x4 | 58654 | 54470 | +7.08% | 6/6 | 232 | 216 |
| Unroll | Distinct x1 | 21981 | 21040 | +4.40% | 6/6 | 32 | 31 |
| Unroll | Distinct x4 | 66322 | 61750 | +6.80% | 6/6 | 316 | 295 |
| Both | Shared x1 | 15059 | 9096 | +39.61% | 6/6 | 10 | 6 |
| Both | Shared x4 | 58572 | 33855 | +42.23% | 6/6 | 232 | 135 |
| Both | Distinct x1 | 21974 | 21318 | +2.99% | 6/6 | 32 | 32 |
| Both | Distinct x4 | 66232 | 45500 | +31.30% | 6/6 | 314 | 219 |

## Verification and interpretation

- All 13 rebuilt replay executables emitted the same 68,160 bytes across 166 functions. SHA-256 was 5d92160aedb6383991dba71854378b8da63e0fff3ef437cc9dbc89713f3a7c7c.
- The six-target comparison used 2,966 stream corpus cases, both tiers, both Lower and Stream, for arm64, amd64, 386, riscv64, loong64 and ppc64le. Each run compared 71,184 rows against HEAD. The final candidate and each independent operand variant matched in default and forced SSA modes. Matched rejections were included (358 default, 360 forced SSA). The comparison hashed listings, report snapshots, frame and fault tables, register scopes, relocations and linked bytes or errors. Cross-target checks were compile-only.
- Native root and compile tests passed, including the existing expansion limit tests. Focused race tests and the combined nyanjit_alloc_check and nyanjit_scratch_poison tests passed. New tests check source and SSA ownership, alternating small and heavily expanding vectors, row clearing, retained Units, concurrent lowering of one sealed input, SSA retry, operand order and multiplicity, and forward and backward TBZ/TBNZ reach at 32,764, 32,768 and 32,772 bytes. The forward layout also exercises 64-byte loop padding before trimming.
- With 165 full replays per process, arm64 relaxation alone retired 0.62% fewer instructions in six of six pairs. The elapsed-time effect is small. Individual microbenchmarks also vary with binary placement. For example, the operand prototype lost 3.43% on tiny despite the lack of cross-block operands in that kernel.
- The fan-out microbenchmark directly exercises all three record operands across 20 blocks of 126 inputs. Distinct inputs give each block a different set of entry definitions. Shared inputs use the same 126 definitions across all blocks. Each set appears once or four times per block. An entry shortcut alone slowed single-use inputs 2.46% in all six pairs. Unrolling alone improved them 4.40% and the two together saved 2.99%. The full candidate has its own comparison in the fan-out table.
- The expansion comparison alternates a 67-row function with a 23-row input containing 17 carryless multiplications. Both sides reuse rows and skip engine compaction. Skipping estimation when capacity covered the source raised allocations from 1,519,540 to 7,774,212 bytes and from 70 to 83 allocations per pair of lowerings. Median time went from 436 to 1,357 microseconds. This is why the final version still sizes the buffer for expansion.

## Regressions and longer reruns

The jitbench matrix had 17 positive and 11 negative paired medians across 28 cells. The range was a 2.67% loss on 64-bit optimized tiny through a 3.07% gain on 32-bit optimized tiny. Short measurements can be sensitive to allocation and code placement. Eight additional mirrored pairs per selected kernel ran in separate processes under perf stat with fixed iteration counts.

| Kernel | Iterations | Time saved | Faster pairs | Instructions saved | Median bytes per compile on both sides |
|---|---|---|---|---|---|
| 64-bit optimized tiny | 90,000 | -0.28% | 2/8 | -0.10% | 2,648 |
| 64-bit baseline chain1000 | 720 | -0.35% | 0/8 | -0.01% | 90,999 |
| 32-bit optimized chain1000 | 540 | -0.26% | 2/8 | +0.03% | 290,221 |

The baseline long chain was consistently slower despite essentially unchanged retired instructions. The 32-bit optimized long chain's initial 284,358 versus 301,865 bytes per compile difference disappeared at fixed iteration count. The data do not establish a cause for the remaining small slowdowns. Both versions passed all 16 Prepare and 16 Builder scaling gates. The largest final Prepare multiplier was 2.231 on nested loops, up from 2.219.

## Scaling

Native scaling gate, median of five interleaved four-size fits. Values are time multipliers per doubling, with a 2.30 limit. Builder includes construction and sealing. Prepare excludes them.

| Workload | HEAD Prepare | Final Prepare | HEAD Builder | Final Builder |
|---|---|---|---|---|
| chain | 1.973 | 1.972 | 1.958 | 1.946 |
| pressure | 1.998 | 2.0 | 1.816 | 1.816 |
| fp | 1.93 | 1.928 | 1.763 | 1.768 |
| loops | 2.026 | 2.021 | 1.969 | 1.968 |
| calls | 1.974 | 1.974 | 1.874 | 1.865 |
| vectors | 1.989 | 1.988 | 1.891 | 1.879 |
| scopes | 2.017 | 2.017 | 2.019 | 2.02 |
| many-vars | 2.022 | 2.024 | 2.03 | 2.028 |
| many-vars-loop | 2.0 | 2.008 | 2.026 | 2.033 |
| region-tail | 1.397 | 1.392 | 1.374 | 1.375 |
| region-late | 1.26 | 1.257 | 1.133 | 1.131 |
| deep-scopes | 2.039 | 2.04 | 2.089 | 2.085 |
| deep-scope-loops | 2.127 | 2.137 | 2.123 | 2.138 |
| nested-loops | 2.219 | 2.231 | 2.091 | 2.102 |
| outer-values | 1.975 | 1.976 | 1.738 | 1.737 |
| outer-values-threaded | 1.969 | 1.967 | 1.842 | 1.838 |
