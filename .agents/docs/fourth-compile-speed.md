# Fourth compile speed round (2026-12-13)

Compared with 5b80bc7 plus the uncommitted third-round work present at snapshot time. That tree already needed 144 allocations for 64 strict multiply/add pairs. The original screening used 146. All measurements here include building the function, lowering it and creating its template. They measure compilation on this arm64 host, not execution of generated code.

## Method

Used the handoff phase harness in separate source copies with freshly built binaries, GOMAXPROCS=1 and CPU 5. Each round started after an idle check and reversed the previous order. The independent baseline trials used eight rounds at 115 ms per cell. The selected version used eight paired rounds at 130 ms per cell for each mode, six paired fixed-work user instruction counts for baseline and six additional baseline pairs per layout at 125 ms. The placement controls use the default Go linker layout and two randomized layouts. Treat small differences as uncertain, especially when they vary by layout.

Strict builds one FMul/FAdd pair. Long builds 64 dependent pairs. Sign uses FCopySign(FAbs(y), FNeg(x)). Exp builds FExp. FP, tiny, pressure and loop use jitbench generators. The last three are integer controls. Checked enables baseline segment checking. Sealed measures Finish followed by Lower. Targets are reused across functions in each mode.

## Results and tradeoffs

Keep all five changes. Each baseline scalar workload improved in all eight pairs. The largest improvements were the sign chain (-27.93% time, -23.00% instructions) and 64 strict pairs (-16.43% time, -12.74% instructions, 144 to 15 allocations). Sealed functions own their operands, so that mode saves only one allocation on the long chain. The independent fixed-work comparisons (four pairs) showed -12.75% sign instructions for rows and -18.89% for work. Leaf validation alone reduced long-chain instructions by 4.63%.

The integer loop regressed in all three placement checks (+0.34% to +1.23%). In the main run it took 0.65% longer and retired 1.86% more instructions. Sealed loop time rose 1.24%. Baseline pressure was layout-sensitive, with four wins out of eight. Optimized and checked pressure rose 0.75% and 0.79%, and sealed Exp rose 0.85%, each slower in all eight pairs. Tiny took less time but retired 0.49% more instructions. These measurements support a scalar-specific improvement. They do not establish a whole-application speedup.

## Independent comparisons

| Change | Strict pair | Sign chain | 64 pairs | FP | Exp | Tiny | Pressure | Loop |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| rows | -0.23% | -15.93% | -0.82% | -0.04% | -0.06% | -0.29% | +0.02% | -0.36% |
| work | -0.29% | -24.93% | +0.02% | +0.40% | -4.04% | -0.06% | +0.27% | +0.37% |
| slab | -1.25% | -0.46% | -3.92% | -2.36% | +0.17% | +0.14% | +0.68% | +0.21% |
| leaf | -3.45% | -1.97% | -7.47% | -4.20% | -0.31% | -0.11% | +0.23% | -0.24% |
| typed | -2.54% | +0.00% | -8.43% | -0.15% | -0.13% | -0.40% | +0.72% | +0.70% |
| core | -4.24% | -27.97% | -12.13% | -7.12% | -5.02% | -1.18% | -0.07% | -0.18% |
| mix | -5.11% | -28.25% | -15.67% | -6.55% | -5.20% | +0.14% | -0.01% | +0.09% |
| work vs rows | -0.08% | -10.85% | +0.18% | +0.44% | -4.06% | +0.23% | +0.17% | +0.73% |
| mix vs core | -0.96% | -0.31% | -4.90% | +0.65% | +0.06% | +1.29% | +0.02% | +0.15% |

Rows returns short recipe buffers. Work includes rows and reuses bounded expansion scratch. Slab and leaf isolate segment operand storage and leaf validation. Typed alone uses the segment slab for eligible arithmetic. Core combines work, slab and leaf. Mix adds the typed path. The last two rows show incremental changes in the same alternating rounds.

## Selected implementation

Time changes are medians of paired ratios. Absolute times and allocations are separate medians. The instruction column compares fixed work including startup and the byte checksum. Negative numbers are reductions.

| Mode | Workload | Before ns | After ns | Time | Wins | B before | B after | Allocs before | Allocs after | Instructions |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| baseline | strict | 2601.0 | 2474.0 | -4.79% | 8/8 | 2848 | 2784 | 18 | 15 | -5.73% |
| baseline | sign | 3995.0 | 2884.0 | -27.93% | 8/8 | 11265 | 2840 | 29 | 17 | -23.00% |
| baseline | long | 42045.5 | 35084.5 | -16.43% | 8/8 | 11841 | 9760 | 144 | 15 | -12.74% |
| baseline | fp | 12022.5 | 11262.0 | -6.44% | 8/8 | 5192 | 4856 | 39 | 19 | -5.03% |
| baseline | exp | 10104.0 | 9637.0 | -4.89% | 8/8 | 8449 | 4952 | 25 | 18 | -4.60% |
| baseline | tiny | 1736.0 | 1725.5 | -0.60% | 8/8 | 2656 | 2656 | 15 | 15 | +0.49% |
| baseline | pressure | 11788.5 | 11823.0 | +0.23% | 4/8 | 5416 | 5416 | 17 | 17 | -0.13% |
| baseline | loop | 4373.5 | 4404.0 | +0.65% | 1/8 | 3912 | 3912 | 17 | 17 | +1.86% |
| optimized | strict | 3227.0 | 3086.5 | -4.23% | 8/8 | 3272 | 3208 | 22 | 19 | - |
| optimized | sign | 4684.0 | 3558.5 | -24.05% | 8/8 | 11723 | 3297 | 33 | 21 | - |
| optimized | long | 46453.5 | 40006.5 | -13.65% | 8/8 | 17003 | 14922 | 148 | 19 | - |
| optimized | fp | 15916.0 | 15184.0 | -4.63% | 8/8 | 11418 | 11090 | 73 | 53 | - |
| optimized | exp | 10658.0 | 10226.0 | -3.96% | 8/8 | 8842 | 5345 | 29 | 22 | - |
| optimized | tiny | 2249.5 | 2223.0 | -0.87% | 5/8 | 3040 | 3040 | 19 | 19 | - |
| optimized | pressure | 18564.5 | 18691.5 | +0.75% | 0/8 | 16331 | 16331 | 45 | 45 | - |
| optimized | loop | 6627.5 | 6659.5 | +0.39% | 2/8 | 7833 | 7833 | 45 | 45 | - |
| checked | strict | 2885.5 | 2752.5 | -4.68% | 8/8 | 2856 | 2792 | 19 | 16 | - |
| checked | sign | 4358.0 | 3192.5 | -26.78% | 8/8 | 11274 | 2848 | 30 | 18 | - |
| checked | long | 44414.5 | 37996.5 | -14.35% | 8/8 | 11849 | 9769 | 145 | 16 | - |
| checked | fp | 13948.5 | 13207.5 | -5.39% | 8/8 | 6056 | 5728 | 60 | 40 | - |
| checked | exp | 10403.0 | 9916.0 | -4.69% | 8/8 | 8457 | 4961 | 26 | 19 | - |
| checked | tiny | 1959.0 | 1931.0 | -1.40% | 8/8 | 2656 | 2656 | 16 | 16 | - |
| checked | pressure | 15241.0 | 15364.5 | +0.79% | 0/8 | 7057 | 7057 | 32 | 32 | - |
| checked | loop | 5510.5 | 5517.0 | +0.12% | 4/8 | 4512 | 4512 | 33 | 33 | - |
| sealed | strict | 3586.5 | 3483.5 | -3.52% | 8/8 | 7448 | 7416 | 35 | 34 | - |
| sealed | sign | 5016.0 | 4992.5 | -0.51% | 6/8 | 9217 | 9185 | 53 | 52 | - |
| sealed | long | 51522.0 | 46196.0 | -10.39% | 8/8 | 82363 | 82331 | 165 | 164 | - |
| sealed | fp | 20081.5 | 19683.5 | -1.96% | 8/8 | 39281 | 39249 | 104 | 103 | - |
| sealed | exp | 12415.5 | 12510.0 | +0.85% | 0/8 | 8137 | 8105 | 49 | 48 | - |
| sealed | tiny | 2189.5 | 2178.0 | -0.34% | 4/8 | 4328 | 4328 | 29 | 29 | - |
| sealed | pressure | 28903.0 | 28956.0 | +0.01% | 4/8 | 92196 | 92196 | 72 | 72 | - |
| sealed | loop | 9394.5 | 9516.0 | +1.24% | 2/8 | 25809 | 25809 | 66 | 66 | - |

## Placement controls

| Link layout | Strict pair | Sign chain | 64 pairs | FP | Tiny | Pressure | Loop |
| --- | --- | --- | --- | --- | --- | --- | --- |
| default | -5.08% | -28.45% | -16.33% | -6.44% | -0.78% | +0.68% | +1.23% |
| seed 17 | -5.11% | -27.82% | -15.15% | -5.91% | -0.37% | -0.21% | +0.34% |
| seed 83 | -3.88% | -28.35% | -15.78% | -6.84% | -0.80% | +0.20% | +0.79% |

## Mixed recipes

Eight alternating rounds at 145 ms per cell. Each iteration compiles one of the functions below and then 16 sign chains. Times are median ns per batch. The last column compares clearing used lengths with clearing the entire capacity in an otherwise identical implementation.

| First function | Before | Clear capacity | Clear used | Paired vs before | Paired vs capacity |
| --- | --- | --- | --- | --- | --- |
| 212 integer adds then FNeg | 96593 | 73236 | 73060 | -24.37% | -0.37% |
| Splat, extract then FTanh | 83656 | 71739.5 | 71752 | -14.33% | -0.21% |
| FExp after FCopySign | 76349.5 | 57541.5 | 57399 | -24.78% | -0.34% |

Clearing used lengths avoids redundant work after a longer recipe. The differences between clearing methods were small. Both reference-bearing slices grow monotonically during a use and all written entries are cleared before reuse.

## Ownership and limits

- Return math-first output rows even when the expansion charge is zero. Keep the charge check for vector-first functions that later expand a large recipe. A scratch probe observed three rows with zero charge and 120 rows with charge 55 for vector-first FTanh. It also checked release on an error and a subsequent successful short expansion.
- Pool the math-first workspace separately. Retain at most 256 source rows, 256 value entries, 257 boundaries and 512 lane integers per pooled workspace. Reset reference-bearing elements over their used lengths and detach all other state. Fresh allocations keep the original sizing. Pool reuse depends on the Go runtime.
- Materialize operands before borrowing segment storage. A staged branch can flush on append, so it needs independently owned operands. Copied and sealed builders also take the owned path. Drop segment slabs exceeding 4096 integers on recycle. A probe saw capacity 64, 8192, 8192 and 64 over successive small, large, large and small functions.
- Ordinary leaves use the builder's existing validity checks. Only validated plain strict scalar operands on the owning builder outside capture use direct construction. Deferred expressions, composite operands, control flow and vector cases retain their existing paths.

## Verification

Compared linked template bytes with the starting tree in 528 cases per implementation. All matched across arm64, amd64, 386, ppc64le, riscv64 and loong64, both scalar widths, four modes and eleven workloads. The additional workloads covered mixed math, vector-first and math-first recipes. A common link address resolved local literal references. This checks code generation across targets without claiming execution on other CPUs.

The isolated slab experiment cut long-chain allocations from 144 to 16. Leaf validation brought the combined count to 15. Direct strict construction saved another 4.90% of long-chain time versus the combined generic path at the same allocation count. A first cleanup that used slice growth for fresh buffers as well as recycled buffers cost 1.71% on baseline pressure. The selected implementation uses the original sizing for fresh buffers.

Focused tests passed normally and under the race detector (103 each), with allocation checks and scratch poisoning, and separately with nyanjit_crypto. Builder and compile vet checks passed. The installed tree also passed the focused intrinsic and math storage tests. The root, builder, ir and compile package suites passed with TestBaselineManagedCorpus run separately. Its unmodified params/wide-pair case failed on both trees with the same result-width error. The earlier test-only overlay that uses signature-sized CallResults passed the corpus. No managed test changes are included.
