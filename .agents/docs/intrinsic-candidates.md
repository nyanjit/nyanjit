# Which arithmetic and SIMD operations belong in intrinsics?

A small public IR can represent pure arithmetic as named functions. The compiler still needs to recognize some functions individually. Start with operations that already expand in one place or have a distinct hardware contract. Keep all existing operations available in default builds. The optional crypto tag would gate only crypto IDs if the common mechanism becomes permanent.

## Migration order

| Candidates | Recommendation | Contract to preserve |
|---|---|---|
| Scalar and vector MinSigned, MinUnsigned, MaxSigned, MaxUnsigned | First pilot. The same two input types determine the result for scalars and vectors. The legalizer already handles all four together. | Preserve signedness, narrow widths and native-width resolution. Keep native vector instructions where available and compare/select elsewhere. |
| OnesCount, LeadingZeros, TrailingZeros | Strong unary candidates. Each already has hardware selection and a portable expansion. | Count only the declared width. Zero yields zero for population count and the width for both zero counts. Preserve POPCNT gating and register-pair lowering on 386. |
| ReverseBytes | Small independent pilot. The selector already chooses an instruction or shifts and masks. | Preserve 16-, 32- and 64-bit widths and RISC-V with and without Zbb. Keep memory byte order on loads and stores. |
| Scalar and vector FMin, FMax | The scalar legalizer already expands these and the vector legalizer can reuse it. | IEEE 754-2019 minimum/maximum. Either NaN produces a quiet NaN. Minimum chooses -0 and maximum +0 on opposite zeros. A direct host min/max instruction may differ. |
| VCarrylessMul | Strongest SIMD candidate. Encode four selectors as distinct function IDs. | 64-bit lanes in independent 128-bit chunks, including wide vectors. Keep PCLMULQDQ on amd64 and 386, PMULL on arm64, and bounded expansion elsewhere. |
| VNarrowSigned, VNarrowUnsigned | Good second SIMD pilot. Input shape determines result shape. | Saturate signed inputs to the specified output range, preserving concatenation order, arm64 register constraints and wide splitting. |
| VExtendSigned, VExtendUnsigned | Reconsider as a family with three forms per signedness. An ID specifying whole, low half or high half resolves the shape ambiguity. | Double lane width, preserve all lanes or the selected half, enforce the 512-bit limit and handle halves across 128-bit boundaries. |
| FConvert | Straightforward scalar unary function. The earlier review grouped it too broadly with integer conversions. | Binary32 input implies binary64 output and vice versa. Preserve exact widening and current-mode rounding on narrowing. |
| Vector FFromSigned, FFromUnsigned, FToSigned, FToUnsigned | Shapes are fixed by the input. Encode saturating and native float-to-integer conversions separately. | Keep width and lane count, signedness, NaN handling and out-of-range behavior. Scalar forms need a result-width choice. |
| FProductError | Strong scalar candidate. The math builder uses it for compensated products. | Binary64 residual with a rounded product and finite, scaled inputs. Keep FMA and Dekker paths, including selection verification. |
| FSqrt and FDiv | Plausible once scalar and vector forms share a descriptor. Little simplification on their own. | Current rounding environment, signed zero, NaNs, exceptions and FP status reporting. |
| MulHigh, MulHighSigned | Later candidates. Decode before overflow recognition. | Keep the upper half of the full product, including narrow and split-register cases. Both selectors recognize signed high products in overflow checks. |
| CarryAdd, BorrowSub, AddWithCarry, SubWithBorrow | Consider as one family only after proving carry chains still fuse. | Carry and borrow results are zero or one. Three-input forms consume only bit zero of the last argument. Avoid materializing intermediate flags on native chains. |

## Keep distinct for now

| Operations | Reason | Contract to preserve |
|---|---|---|
| Explicit FMA | Keep in core IR. | One rounding and a hardware requirement remain distinct from optional contraction. |
| FAdd, FSub, FMul | Keep directly recognizable. A smaller public IR could use IDs if selection still sees the operations. | FAdd.Contract permits fusion only with a qualifying single-use multiply. Preserve strict separate rounding otherwise. FSub has no such permission. |
| Scalar FFromSigned/Unsigned, FToSigned/Unsigned | Defer until the result width and conversion policy can be specified. | The same scalar input can yield either width. Saturating and target-native out-of-range behavior differ. |
| FCompare, VFCompare, VCompare, masks and selects | Keep structural. | Ordered/unordered predicates, mask production, branch folding and lane width are shared across consumers. |
| Vector memory, constants, lane construction, reinterpretation and shuffle | Keep structural. | Memory effects, literal bytes, destination shape and per-lane indices need more than an ordered input list. |
| Div, DivSigned, Rem, RemSigned | Unchecked operations may trap. | Preserve zero-divisor policy and signed minimum divided by minus one. |
| Shifts, rotations, AddScaled and basic arithmetic | Frequent operations participate in address formation or immediate selection. | Preserve scalar and vector count rules and avoid extra argument storage on common paths. |
| Calls, memory, atomics, fences, hints, prefetch, scopes, checkpoints and frame or fault values | These depend on ordering, execution context or control flow. | An ordinary pure function description would omit essential information. |

A separate opportunity to shrink the public IR is VInsertZero. It has the same public semantics as VInsert, even when the vector is nonzero. The legalizer uses it when packing lanes, and allocation and clobber reporting distinguish it on x86. Investigate making that distinction private while retaining the existing packing sequence. It does not need a new function ID.

## How to make the public IR smaller

Keep the typed Builder conveniences. If approved, emit a single untagged intrinsic node for the selected operations. Decode the ID to a private operation before allocation and selection. Preserve fixed operand slots for frequent arities to avoid allocating an Args slice per common arithmetic operation. Keep FP status and register bank information explicit. Do not introduce helper calls. Keep the machine arithmetic representation independent of how the public IR spells the expression.

A general migration needs an answer for per-operation diagnostics. VectorInfo.Lowering takes an opcode and shape, and VectorOperation records the opcode and source position. A common opcode loses the identity of a function without the source. Resolve this before retiring existing vector opcodes. No API or opcode changes for these candidates are included in this experiment.

## Evidence and acceptance checks

- See docs/ir.md sections 4.4 and 4.7, builder/expression.go, builder/math_functions.go, compile/select.go and compile/select_verify.go for arithmetic semantics and contraction.
- See compile/vector_batch_a.go, compile/vector_features.go, compile/vector_capacity.go and compile/baseline_lower.go for portable expansions, feature tests, budgets and operand constraints. Carryless multiplication currently reserves 571 scalar instructions per lane pair plus constants and packing.
- See compile/report_fp.go for status and clobber accounting. An FP intrinsic can modify status even if it has no memory effects.
- Compare strict and contractible products with single and multiple consumers, fused cancellation, subnormals, both zero signs, NaNs, conversion endpoints and unsupported profiles. Compare all lane selectors and widths across six targets, both tiers, checked segments and sealed input. Measure build time, allocations, code size and execution before changing common arithmetic.
- Integer checks should include zero and single-bit inputs at each width, signed extrema, byte reversal twice, wide products near overflow and carry chains with multiple users. Compare emitted instructions with features enabled and disabled, including 386 word pairs. See compile/select_ones_count.go, compile/select_compare.go, compile/select.go, compile/flag_overflow.go and compile/baseline_flags.go.
- For widening, exercise whole, low and high forms on multi-piece input. For conversions, ir/program.go enforces opposite scalar widths for FConvert while ir/vector.go requires equal shapes for vector integer conversions.
