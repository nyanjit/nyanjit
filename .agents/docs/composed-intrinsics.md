# Composed math intrinsics

## Existing examples and measurements

The current builder already composes its portable math algorithms. FLog10 scales FLog, FSinh and FCosh evaluate FExp of the absolute value, FTanh uses FExp of twice the absolute value and FAtan2 adjusts FAtan of a quotient. FHypot rescales a square root. FSin and FCos each use trigReduce and both sine and cosine polynomials. These are private functions of mathEmitter in builder/math_functions.go. Distinguish a dependency on another named operation from a shared implementation detail such as range reduction, which returns two values.

Measured sealed instruction counts for a scalar parameter and a returned expression, including the parameter, using the current Builder before any math migration.

| Expression | binary32 | binary64 |
|---|---:|---:|
| FSin(x) | 227 | 225 |
| FCos(x) | 211 | 209 |
| FSin(x) + FCos(x) | 438 | 434 |
| FTan(x) | 207 | 205 |
| FExp(x) | 78 | 76 |
| FLog(x) | 95 | 93 |
| FSqrt(x) | 2 | 2 |

These are source sizes. Delaying expansion can shrink source and skip unused work. It does not by itself make a used expression cheaper to compile or run. Scalar square root already maps to hardware on all six targets. Vector square root has lane fallback. Keep FSqrt and explicit FMA in core IR.

## Proposed lowering rule

1. Keep one source node with typed inputs. Validate all source IDs, shapes, dominance, scopes and argument lists even for dead results. Run existing legality and liveness rules before expensive expansion where possible. Do not treat changes to FP status, exceptional inputs or rounding as irrelevant.
2. For each required operation, choose a native implementation only when the target, policy, shape and numerical contract all permit it. Otherwise expand a private recipe. Resolve every child using the same decision process. A software parent may use native children. A native parent does not require the features of its unused fallback. Report only instructions and feature requirements actually emitted.
3. Build recipes from core operations, named child operations and private helpers. Use a small, closed set of dependencies. Check all fallback edges for cycles independently of host features. Use a bounded active expansion stack for defensive checking and report the path on failure. Repeated completed children are legal. User-written FSin(FSin(x)) is an acyclic graph of two calls. Resolve its operand before entering the outer recipe so it cannot trigger a false cycle.
4. Charge every emitted instruction, literal and nested expansion to the same function-wide work limit. Check before growing buffers, including in incremental Streams. Do not reset the limit on a nested call or segment. A depth bound alone misses exponential duplication. Size the limit against existing workloads before adopting it. For example, applying the current vector expansion ratio mechanically to a long chain of 225-row sine expansions would reject formerly valid functions.
5. Preserve ordered inputs, source position and result identity. An implementation may use a private map of source values to expanded values and instruction boundaries. Remap branches, labels, scope exits, captures, Vars, predicates and return values together. Never edit borrowed sealed rows or retain a segment's slices. Use a single expansion implementation across both tiers and input routes.
6. Share a computed child within a recipe by referring to the same value. Do not globally cache computed values by function ID. Restrict any additional reuse to identical operands, precision and FP environment with proven dominance and visibility. Cached recipes must be immutable, detached from Builder and compiler workspaces, and independent of runtime values. Keep widening and rounding explicit. The current binary32 math path evaluates in binary64 and rounds once on return. A child must not round its intermediate to binary32 by accident.

## Low-risk next experiment

Use FLog10 and FLog to test a real parent and child, and FSin and FCos to measure source compaction. Retain the existing algorithms as reference outputs. Keep range reduction private. Evaluate shared reduction for two live calls with the same input in a separate experiment. Preserve signed zero and the distinct NaN and infinity handling of sine and cosine. Check the embedded 4/pi table and 386 relocation path.

Test software-only, mixed and native paths, a repeated child, nested source calls, a diamond dependency, direct and indirect recipe cycles, budget exhaustion, invalid dead input, scopes and multiple segments. Compare actual result bits or the existing accuracy contract, FP status, feature reports, stack and workspace, literal relocations, code size and time across tiers. No math identifiers or recipes were added in the carryless multiplication pilot.

## Four-function scratch implementation

The source is one ordinary OpIntrinsic per call. The four IDs have the same scalar input and output type. FLog10 calls FLog with a binary64 argument, then multiplies by 1/ln(10). The implementation reuses the Builder algorithms and their coefficients. The generator in builder/math_recipe_test.go checks both generated files against the original algorithms. Regenerate with `go generate ./builder`. Sharing an exported recipe accessor would enlarge the API. Importing builder from compile creates a test import cycle. The cost of keeping both packages independent is two generated copies of the same 546-line table. The interpreter executes the unflattened graph under its own step and symbol policy.

The compiler checks the complete graph once, with at most 16 active recipes and a 256-row work allowance per source call, including two conversion slots. All nested edges consume that same allowance. Only flattened immutable IR rows are cached. Arguments, values and results remain local to their call. At most 256 rows per math node can be added to a function. The incremental legalizer tracks actual extra rows across segments so unrelated vector operations retain their original budget. The SSA path computes all boundaries before allocating expanded rows. This is a linear expansion bound. Large untrusted programs still require caller resource limits.

The expansion produces standard IR in the caller's block. The normal engine consumes it before analysis, either for the complete source or incrementally. On the SSA route it precedes cast rewrites, symbol binding, promotion and threading. An explicit table binding also triggers expansion before the baseline binder checks symbol names. The compiler retains ordinary tier selection. Explicit source-level opt.Pipeline passes still see the compact calls. All four recipes are software-only. Native selection within a mixed parent and child pair remains untested.

## Checks and results

Each binary64 single-parameter program now has two rows, including the parameter. FSin, FCos, FLog and FLog10 previously had 225, 209, 93 and 95 respectively. Binary32 had two more per program. FSin(x) + FCos(x) fell from 434 rows to four at binary64 and from 438 to four at binary32. FSqrt and explicit FMA remain core operations.

Compared with the carryless copy for six targets, two tiers, two widths, sealed and bound input, and six expressions (the four calls, the sine and cosine sum and nested FLog10). All 288 cases matched on linked bytes at 0x10000000, listing, vector operations and FP-status modification. Repeating with SSA selected for optimized functions also matched. This adds 144 distinct optimized checks. The baseline half repeats. A separate scoped cross-block test exposed the failure to remap Args when threading an intrinsic. Promotion had the same operand handling. Both now remap Args and a carryless product across a block and a Var exercises the later legalization path.

Arm64 binary64 FSin(x), ContextExternal, C ABI, CheckSegments enabled. Includes Builder construction through Template. GOMAXPROCS=1 on core 5. Medians of three alternating pairs and median paired time changes. A fourth pair overlapped an unrelated build and was excluded. Timing is for this one function. No execution speedup is implied.

| Tier and input | Before ns | After ns | Time change | Bytes before / after | Allocations before / after |
|---|---:|---:|---:|---:|---:|
| Baseline sealed | 44,831 | 30,797 | -31.3% | 177,330 / 57,037 | 93 / 102 |
| Baseline bound | 28,533 | 26,492 | -7.1% | 12,596 / 68,987 | 71 / 78 |
| Optimized sealed | 44,896 | 30,712 | -31.6% | 177,329 / 57,030 | 93 / 102 |
| Optimized bound | 31,383 | 31,612 | +0.7% | 21,239 / 56,839 | 75 / 104 |

The bound path now materializes expanded rows in compiler storage. The allocation regression matters for small functions. The ordinary optimized measurement can use the shared engine.

## Candidate ranking

FExp (76 source rows at binary64) is reused by FSinh (117), FCosh (89) and FTanh (120). The latter computes a different child argument. These make a good second dependency family. FTan (205) uses shared range reduction. FAtan2 (179) would require a binary recipe and calls FAtan (79). FPow (401) exceeds this pilot's limit. No additional IDs are included.

## Exponential family and expansion storage

The next four approved IDs use the same standard IR path. FSinh and FCosh invoke FExp on abs(x). FTanh invokes FExp on 2*abs(x). Each parent has one child and uses the result wherever needed. No intermediate conversion to binary32 occurs. Calls in the source remain separate even when inputs match. The compiler and interpreter each have a 730-line generated table. The Builder algorithms are the source of both.

A single parameter and returned FExp, FSinh, FCosh or FTanh now occupy two rows at either width. Previously they occupied 76, 117, 89 and 120 rows at binary64 and two more at binary32. Four individual expressions plus FSinh(x)+FCosh(x) and FTanh(FExp(x)) matched the previous copy for linked bytes, listing, vector operations and FP status across six targets, two widths, two tiers and two input routes. All 288 normal cases and 144 separate optimized SSA fallback cases matched. The first four functions also passed their previous comparison matrix. Tier selection is unchanged.

The initial migration increased baseline bound FExp allocation from 4,930 to 61,322 bytes and time by 17.4%. A math-first Stream reserved 256 extra output rows and 64 extra source rows before seeing the actual expansion. The retained change starts with eight extra source rows and grows output for the actual recipe. A synchronous scalar fallback can borrow the existing engine instruction pool independently of native vector policy. Return storage only after consumption, clear used rows and discard arrays beyond the existing 4,096-row or 1 MiB cap. SSA keeps independent storage. Race tests exercise delayed listings and templates during concurrent compiler reuse.

### Compile cost

Binary64 on arm64, core 5, GOMAXPROCS=1. Four alternating pairs per experiment with a 350 ms benchmark duration per case. Each case builds a one-parameter C function in ContextExternal with CheckSegments and produces its Template. The table uses the medians for the old Builder and final implementation and the median paired time change. The host was shared and briefly active near startup. Treat small timing differences as inconclusive.

| Function | Tier | Input | Before / after ns | Change | Before / after bytes | Before / after allocations |
|---|---|---|---:|---:|---:|---:|
| FExp | Baseline | Sealed | 18,272 / 12,370 | -32.2% | 67,260 / 8,439 | 41 / 52 |
| FExp | Baseline | Bound | 11,573 / 10,525 | -9.1% | 4,930 / 8,297 | 21 / 28 |
| FTanh | Baseline | Sealed | 25,787 / 18,210 | -29.4% | 75,116 / 10,139 | 41 / 52 |
| FTanh | Baseline | Bound | 17,605 / 15,569 | -11.6% | 6,643 / 10,010 | 21 / 28 |
| FExp | Optimized | Sealed | 18,229 / 12,378 | -32.1% | 67,260 / 8,425 | 41 / 52 |
| FExp | Optimized | Bound | 12,673 / 13,515 | +6.6% | 7,907 / 8,226 | 24 / 54 |
| FTanh | Optimized | Sealed | 25,886 / 18,224 | -29.6% | 75,116 / 10,138 | 41 / 52 |
| FTanh | Optimized | Bound | 19,213 / 19,430 | +1.1% | 11,028 / 9,939 | 24 / 54 |

Optimized bound calls still take the recording and replay path. Keeping that route preserves validation and mixed vector selection. The benchmark measures compilation only. No machine code speedup is claimed.

## Incremental optimized math

A checked optimized Stream can consume scalar math expansions as segments arrive. When the engine first sees a math call, the checker takes ownership of source value types before expanded IDs diverge. It validates the original segment. The engine consumes the ordinary scalar IR expansion. The recorder keeps a unary operand in the existing A slot when the original A is zero and the operand fits. All other fields survive decoding. Conflicting or oversized inputs use full rows. RegisterScopes reconstructs a private source graph and applies the existing binding rules.

Vector or mask Vars, vector instructions, scalar operations that require vector legalization and other intrinsics still trigger whole-program replay. This preserves target-dependent selection, CPU requirements and vector reports. Retaining the source also supports SSA fallback. The direct path neither requests SSA nor changes the tier.

The two matrices together matched 576 normal cases and 288 additional optimized SSA fallback cases across six architectures. The comparisons cover linked bytes, listings, vector operations and FP-status modification. Separate tests cover invalid dead arguments, mutation after Segment, delayed RegisterScopes, mixed math and carryless multiplication in the same or a later segment, scoped live values and concurrent compilation.

### Incremental versus replay

Same arm64 microbenchmarks as above, four alternating pairs on core 5 with GOMAXPROCS=1. Times include Builder construction through Template. Sealed and baseline control measurements moved by at most 0.4%.

| Optimized bound | Replay ns | Incremental ns | Paired change | Bytes before / after | Allocations before / after |
|---|---:|---:|---:|---:|---:|
| FExp | 13,554 | 10,851 | -20.0% | 8,226 / 8,650 | 54 / 31 |
| FTanh | 19,394 | 15,935 | -17.8% | 9,939 / 10,363 | 54 / 31 |

Incremental compilation uses 424 more allocated bytes per function in both cases. It removes 23 allocations per compile. Functions that need replay after math can still incur the work of both paths.

### Direct comparison with the original inline exponential family

A separate four-pair run compared the final implementation directly with the first math copy, where these four functions still expanded inside Builder. The optimized bound regression was recovered for both measured functions. Optimized bound FExp went from 12,518 to 10,825 ns (-13.6% paired), and FTanh from 19,096 to 15,950 ns (-16.6%). FExp allocated 743 more bytes and FTanh 665 fewer bytes. Each went from 24 to 31 allocations. Baseline bound compilation improved by 8.0% and 11.1% respectively. The sealed paths improved by 29-32%. Results describe compilation through Template on arm64.

## Scalar batch

The review copy covers all 28 portable math functions and eight arithmetic IDs. FAtan2, FPow and FHypot are binary. Recipe value IDs start with the ordered parameters. Flattening reserves a slot for each input conversion and one output conversion. The caller remaps each argument independently, including repeated values. FAtan2 calls FAtan, FAcos calls FAsin, FAtanh calls FLog1p and FCeil calls FFloor which calls FTrunc. The 399-row binary64 power body required raising the shared per-call budget to 512. The depth bound stays at 16.

Typed arithmetic retains the primitive forms that carry contraction permission and support vector operands. Generic arithmetic uses strict source calls and recovers primitive operands before selection. FProductError retains AMD64 FMA selection and the software split fallback. FMA stays explicit. The interpreter uses the same generated primitive mapping and independently executes unflattened recipes. Each generated table now occupies 2,662 lines. Plans are built once as a group on first use. Warm benchmarks exclude most of that startup cost.

The 35-function matrix covers 28 portable calls and seven primitives with typed Builder methods, two widths, six targets, both tiers and two input paths. Each of the typed and generic versions matched all 1,680 original output cases and 840 additional optimized SSA cases. Checked linked bytes, listings, vector operations and FP status. The generic comparison exposed 40 FMin/FMax mismatches caused by skipping the whole-function policy of scalar min/max. Restoring the same policy fixed them. Separate checks cover FProductError, swapped and repeated operands, signed zeros, exceptional inputs, nesting, scope handling and budget exhaustion.

### Binary64 compile measurements

Arm64 core 5, GOMAXPROCS=1, four alternating pairs, 350 ms per case. Includes building through Template with ContextExternal, C ABI and CheckSegments. Compared with the incremental math copy before migrating FAtan and FAtan2. Median paired changes.

| Function | Input | Baseline | Optimized |
|---|---|---:|---:|
| FAtan2 | Sealed | -27.6% | -27.6% |
| FAtan2 | Bound | -8.0% | -14.9% |
| FPow | Sealed | -38.4% | -39.3% |
| FPow | Bound | -14.5% | -20.7% |

Allocation counts increased by 4 to 9. Bound baseline FAtan2 went from 7,950 to 11,435 bytes and FPow from 13,872 to 17,340. Bound optimized fell from 14,384 to 11,820 and from 27,736 to 17,726 respectively. Sealed FAtan2 fell from about 85 KB to 11 KB and FPow from 318 KB to 17 KB. No runtime speedup is inferred.

## First-use cost

The previous cache flattened all 28 math recipes on first use. The revised cache has one sync.Once per portable function. Leaves use the generated immutable rows directly. Composite recipes still flatten their entire dependency tree with one shared budget and cycle guard. They do not recursively acquire another cache slot. A test compares every result with the full checked expansion, checks mutation after emission and races concurrent first calls to FCeil. Full-graph verification remains in tests.

Arm64 optimized bound binary64 functions, core 5, GOMAXPROCS=1. Each sample used a fresh process, with alternating binaries over 21 pairs. Timing starts after target creation and covers Builder construction through Template. Allocation counts come from runtime.ReadMemStats outside the timed interval. Process startup and package initialization are excluded.

| First function | Eager µs | On demand µs | Allocated bytes before / after | Allocations before / after |
|---|---:|---:|---:|---:|
| FSin | 421.5 | 111.7 | 1,663,848 / 113,400 | 3,754 / 202 |
| FAtan2 | 388.3 | 111.6 | 1,637,424 / 185,056 | 3,698 / 337 |
| FPow | 450.2 | 142.4 | 1,742,240 / 191,792 | 3,720 / 168 |
| FCeil | 376.2 | 72.2 | 1,584,728 / 45,976 | 3,683 / 179 |

The cold work for each additional composite function now occurs on that function's first use. These numbers measure first compilation of one function per process. The generated tables still occupy the same binary space.

Warm FAtan2 and FPow compilation through Template on the same core measured 1.2-2.2% faster across both tiers and input routes in four alternating pairs. Allocation counts were unchanged. The first-use savings are the reason to keep this change.

## Compact generated recipes

The generated tables and flattened plans use 16-byte rows with a one-byte opcode, one flag byte, three uint16 recipe-local operand IDs and a full uint64 immediate. The low flag bits encode arity. Other flags restore the explicit scalar type, implicit width or 4/pi symbol. Recipe-local IDs stay below the 512-row work bound plus arguments. Caller IDs remain full-width ints. Generation checks the Builder fields. Both packages retain separate generated tables so the interpreter can evaluate child calls independently.

The first trial reconstructed an instruction by value and then copied it into the output. Warm compilation slowed roughly 5-6%. The retained version decodes directly into the reserved output and then remaps the operands. It fully overwrites the destination, including any old pointer fields. A regression test checks every row's arity and operand bounds, compares decoding over dirty and empty destinations and checks the row size.

The same arm64 benchmark executable shrank from 15,131,616 to 14,803,696 bytes (-327,920 bytes, 2.2%). The compiler's generated source fell from 123,354 to 98,357 bytes. The linked executable measurement includes the compiler, with no interpreter dependency.

On core 5 with GOMAXPROCS=1, four alternating warm pairs of FAtan2 and FPow measured 0.6-2.0% faster across both tiers and input routes with equal allocation counts. In 21 alternating fresh-process pairs, first optimized bound FAtan2 compilation used 100,976 bytes instead of 185,056. FCeil used 37,544 instead of 45,976 and one additional allocation. FSin and FPow allocated unchanged bytes. Median first-call times in microseconds were FSin 103.2 to 104.5, FAtan2 103.8 to 83.9, FPow 136.4 to 127.8 and FCeil 60.9 to 55.9. Treat small timing changes as inconclusive. The binary size reduction is the main reason to keep this change.

## Remaining scalar operations

Strict typed scalar calls share the generic ID encoding. The selector includes the destination width and, where applicable, the conversion semantics or comparison condition. FConvert has only one possible different destination width. The typed identity conversion returns the original value. Sign changes expand into ordinary bit operations so NaN payloads survive. Deferred expression materialization preserves the multiply-add contraction opportunity. Explicit FMA and vector forms stay in core IR.

Baseline validates single-row arithmetic and conversions before decoding them into local instructions. This avoids invoking the vector legalizer for a single primitive. Sign operations still need expansion and input remapping. The interpreter decodes the same selectors. Source analysis classifies floating results before legalization so variables and label parameters remain eligible for FP register homes.

### Compile cost

Arm64, core 5, GOMAXPROCS=1, four alternating pairs, 350 ms per sample. Each iteration builds a binary64 function and requests its template. The reference is the compact recipe copy. Entries show median nanoseconds and allocations per operation. Percentages are median paired changes. These measurements preceded the source floating-home correction. Neither benchmark uses variables or labels.

| Expression | Tier | Input | ns before / after | Change | Allocations before / after |
|---|---|---|---:|---:|---:|
| Strict multiply then add | Baseline | Sealed | 3279 / 3484 | +6.3% | 35 / 37 |
| Strict multiply then add | Baseline | Bound | 2663 / 2922 | +9.8% | 19 / 21 |
| Strict multiply then add | Optimized | Sealed | 3293 / 3495 | +6.2% | 35 / 37 |
| Strict multiply then add | Optimized | Bound | 2938 / 3208 | +9.1% | 22 / 24 |
| CopySign(Abs(y), Neg(x)) | Baseline | Sealed | 3436 / 4888 | +42.2% | 35 / 55 |
| CopySign(Abs(y), Neg(x)) | Baseline | Bound | 2510 / 4260 | +69.8% | 19 / 32 |
| CopySign(Abs(y), Neg(x)) | Optimized | Sealed | 3460 / 4905 | +41.7% | 35 / 55 |
| CopySign(Abs(y), Neg(x)) | Optimized | Bound | 2861 / 4556 | +59.4% | 22 / 35 |

The extra two arithmetic operand slices cost 32 B per compilation. For the sign chain, baseline bound allocation rose from 2816 to 11298 B and optimized bound from 3456 to 11747 B. The linked bytes remained identical in the comparison corpus.
