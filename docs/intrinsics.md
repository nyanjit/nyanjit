# Inline functions

Use `Builder.Intrinsic` with a function ID from `github.com/nyanjit/nyanjit/backend/intrinsic`. The compiler selects an inline implementation. `ID.Result` checks the operand types. `ID.Native` reports CPU support independently of vector policy.

## Scalar math

Use scalar IEEE 754 bit patterns of the same width (32 or 64 bits). The result has the input width except for conversions. The two calls below produce the same source instruction. FAtan2 takes y first.

```go
angle := b.FAtan2(y, x)
other := b.Intrinsic(intrinsic.FAtan2, y, x)
```

### Portable functions

Each name below is both a Builder method and a constant in the intrinsic package. These calls expand into ordinary IR within the caller's block. Binary32 inputs widen to binary64 and the final result rounds to binary32 once. Intermediate calls retain binary64 precision. For example, FAtan2 uses FAtan of the quotient and handles the quadrant and special values in the parent. FLog10 scales FLog. Trigonometric range reduction uses the existing `ir.MathPi4Symbol` table and binding rules.

| Family | Functions |
|---|---|
| Trigonometric | FSin, FCos, FTan, FAsin, FAcos, FAtan, FAtan2(y, x) |
| Hyperbolic | FSinh, FCosh, FTanh, FAsinh, FAcosh, FAtanh |
| Exponential and logarithmic | FExp, FExp2, FExpm1, FLog, FLog2, FLog10, FLog1p |
| Powers and lengths | FCbrt, FPow(x, y), FHypot(x, y) |
| Rounding | FFloor, FCeil, FTrunc, FRound, FRoundToEven |

The rounding functions preserve the sign of zero and return a quiet NaN for a signaling NaN input. NaN payloads and signs can vary by target.

The randomized binary64 unary math tests allow up to 4 ulp relative to
Go math. They exclude Acos inputs with absolute value above 0.9 and
Log2 inputs within 0.25 of 1 to avoid cancellation in the reference.
A separate high-precision comparison measured at most 2 ulp on its
sample. Neither test establishes a bound for all inputs.

### Scalar arithmetic

The generic IDs FAdd, FSub, FMul, FDiv, FSqrt, FMin and FMax use the existing [IR semantics](ir.md) at the supplied precision. FSqrt takes one argument. The others take two. FMin and FMax preserve the existing NaN and signed-zero rules. FProductError takes three binary64 arguments (x, y, rounded product) and requires the same finite, scaled domain as OpFProductError.

Strict typed FAdd, FSub, FMul, FDiv and FCompare record primitive instructions directly. Explicit `Builder.Intrinsic` calls record `OpIntrinsic` and lower to the same primitives. Generic FAdd and FMul are separate operations. Use deferred typed expressions to permit contraction or explicit FMA to require fused execution. Explicit FMA remains in core IR. Scalar IDs reject vectors.

### Sign, conversion and comparison

- `FNeg(x)`, `FAbs(x)` and `FCopySign(x, y)` change only the sign bit, preserving NaN payloads. CopySign takes the sign from y.
- `intrinsic.FConvert` switches between binary32 and binary64. The typed Builder returns its operand unchanged for the same width.
- `FFromSigned(bits)` and `FFromUnsigned(bits)` select the floating result width. `FToSigned(s, bits)` and `FToUnsigned(s, bits)` select the integer result width and conversion semantics. The typed Builder captures its current default or an explicit override at the call site.
- `FCompare(condition)` takes two matching inputs and returns 0 or 1 at their width. Use the same floating conditions as the typed Builder.

The selector functions return ID zero for unsupported widths, semantics or conditions. Both source and destination widths must be 32 or 64.

### Source representation

For raw IR set `Type` and `Bits` to the scalar result type and width, `Imm` to the full function ID, and `Args` to the ordered input IDs. Leave A, B, C and Contract zero. Source passes see the compact calls. Floating-point operations can modify FP status.

## Carryless multiplication

Available in every build. For two matching vectors with an even number of 64-bit lanes, this expression multiplies the low lane of x and the high lane of y in each 128-bit chunk.

```go
product := b.Intrinsic(intrinsic.VCarrylessMul(0, 1), x, y)
```

Both selectors must be 0 or 1. Invalid selectors give the invalid ID zero. The typed `b.CarrylessMul(x, y, 0, 1)` and deferred `x.CarrylessMul(y, 0, 1)` produce the same operation. See [SIMD](simd-design.md#9-carryless-multiplication) for the polynomial semantics and hardware paths.

Use `op.OpVCarrylessMul` from `backend/op` for `VectorInfo.Lowering` and when interpreting `VectorOperation.Operation`. This selector is invalid in source IR. For raw instructions set `Op` to `ir.OpIntrinsic`, `Bits` to 64, `Type` to the operand type, `Imm` to the full function ID and `Args` to the two operand IDs. Leave A, B and C zero.

## Packed estimates and register clears

These operations are available in the default build. For an eight-lane binary32 input `x` of type `ir.Vec(8, 32)`, use the following root Builder calls.

| Source operation | Builder call | Effect |
|---|---|---|
| `_mm256_rcp_ps` | `b.Intrinsic(intrinsic.RCPPS, x)` | Lane-wise reciprocal estimate |
| `_mm256_rsqrt_ps` | `b.Intrinsic(intrinsic.RSQRTPS, x)` | Lane-wise reciprocal square root estimate |
| `_mm256_zeroupper` | `b.VZeroUpper()` | Clear bits above bit 127 of amd64 vector registers 0 through 15 |
| `_mm256_zeroall` | `b.VZeroAll()` | Clear amd64 vector registers 0 through 15, including XMM contents |

The estimates also accept `ir.Vec(4, 32)` and return the input shape. On amd64 the native path uses one SSE instruction per 128-bit piece. This needs no AVX or YMM allocation. `VectorOperations()` reports `Native` or `Split`. Other targets, disabled SIMD and scalar-only lowering paths use integer operations and report `Scalarized`. The interpreter models this portable result. Exact low bits can vary by implementation. Do not use these functions when correctly rounded division is required.

On 386, use the builder intrinsics to get the portable estimates. The i386 encoder rejects a raw `machine.OpIntrinsic`, `machine.OpVZeroUpper` or `machine.OpVZeroAll` with `machine.ErrUnsupportedOperation`, even if the instruction also carries an arithmetic opcode.

For normal finite inputs with normal results, the relative error bound is 1.5 times 2^-12. Zero and subnormal inputs return signed infinity. NaNs are quieted. Positive infinity returns zero. Reciprocal preserves sign and flushes tiny results to signed zero. The portable reciprocal maps magnitude 2^126 to the smallest normal and larger magnitudes to zero. Hardware can differ near the underflow boundary. Reciprocal square root of a negative normal or negative infinity returns the x86 indefinite quiet NaN.

### AVX register effects

The two clears require an amd64 target with AVX enabled. For object output, specify the intended CPU explicitly, for example:

```go
spec := compile.TargetSpec{
    Architecture: "amd64",
    CPU: abi.CPUProfile{Extensions: []string{"avx"}},
}
```

The clears execute in program order and carry no result. They are neither memory fences nor secure erasure of logical values. Live values survive, including through spills and reloads. `VZeroUpper` preserves all XMM allocations. The report has no separate upper-lane register class. `VZeroAll` reports XMM0 through XMM15 in `ClobberedFPRegisters()`. The amd64 C convention is System V. A Windows x64 wrapper must preserve the caller's nonvolatile XMM6 through XMM15 when they are clobbered. Targets without amd64 AVX reject either clear. The IR interpreter has no physical register file and preserves all values.

## Tagged crypto functions

Build with `-tags nyanjit_crypto` and import `github.com/nyanjit/nyanjit/backend/intrinsic`. The tag makes the functions available. The selected target CPU profile controls which instructions may execute. A baseline target can use the same source.

```go
// acc is a 32-bit scalar and word is an 8-, 16-, 32- or 64-bit scalar.
next := b.Intrinsic(intrinsic.CRC32C, acc, word)
```

CRC32C updates the accumulator with the low byte first, using the reflected Castagnoli polynomial 0x82f63b78 and no initial or final complement. The result is a 32-bit scalar.

SHA arguments and results are `ir.Vec(4, 32)`. Each function follows its named ISA instruction's lane order, including when expanded on a different target. Arguments start with the old destination if the instruction reads it. Lane 0 is the low word. These primitives do not pad messages or compute whole digests.

| CPU feature | Functions grouped by argument count |
|---|---|
| amd64 sse4.2 or arm64 crc32 | CRC32C (2) |
| amd64 sha | SHA1Rounds4(mode), SHA1NextE, SHA1Msg1, SHA1Msg2, SHA256Msg1, SHA256Msg2 (2), SHA256Rounds2 (3) |
| arm64 sha1 | SHA1H (1), SHA1SU1 (2), SHA1C, SHA1P, SHA1M, SHA1SU0 (3) |
| arm64 sha2 | SHA256SU0 (2), SHA256H, SHA256H2, SHA256SU1 (3) |

SHA1Rounds4 takes a mode from 0 through 3. The second vector supplies the first message word with E already added. SHA256Rounds2 takes the message and constant sums as its third vector. SHA1H rotates lane 0 right by two and clears the other lanes.

`ID.Result` checks arity and types. `ID.Native` reports CPU support. Vector policy, hardening, allocation checking or the selected lowering path can still require expansion. Expansion uses integer instructions and may substantially increase code size. No external call, symbol or runtime registry is involved.

For raw IR use `OpIntrinsic`, the full ID in `Imm`, ordered input IDs in `Args`, and the result type and lane width in `Type` and `Bits`. Invalid IDs, including zero, are rejected. SHA vector reports identify the source position and common opcode. Inspect the source ID for the specific function.
