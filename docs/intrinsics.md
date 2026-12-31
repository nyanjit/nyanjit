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

#### NaN rules

`compile.Func.MathNaN` chooses what these functions do with a signaling NaN. Both rules give the same results for every other input, including quiet NaNs, signed zeros and subnormals.

- `compile.MathNaNGo`, the zero value, gives the results of Go's `math` package. At binary64, FSin, FTan, FAsinh, FExp, FExp2, FExpm1, FLog, FLog2, FLog1p and FCbrt can return a signaling NaN input unchanged, as can FPow(x, 1). FPow(x, ±0) and FPow(1, y) are 1, and FHypot(±Inf, y) and FHypot(y, ±Inf) are +Inf, for any NaN. Binary32 inputs widen to binary64, which quiets them, so the other binary32 results are quiet.
- `compile.MathNaNQuiet` follows IEEE 754, and C with `FE_SNANS_ALWAYS_SIGNAL`: every NaN result is quiet, and a signaling NaN operand of FPow or FHypot gives a quiet NaN in the cases above, while a quiet NaN still gives 1 or +Inf. It adds 1 to 8 instructions to the binary64 functions that would return their input, and about 18 to 40 to FPow and FHypot at either width (up to 88 on 386 at binary64), which test their operands for a signaling NaN before widening.

The randomized binary64 unary math tests allow up to 4 ulp relative to
Go math. They exclude Acos inputs with absolute value above 0.9 and
Log2 inputs within 0.25 of 1 to avoid cancellation in the reference.
A separate high-precision comparison measured at most 2 ulp on its
sample. Neither test establishes a bound for all inputs.

### Scalar arithmetic

Use the typed Builder methods for FAdd, FSub, FMul, FDiv, FSqrt, FMin and FMax. Each records its own [core opcode](ir.md). FMin and FMax retain their NaN and signed-zero rules. The binary64 product residual in math recipes uses OpFProductError.

Strict FMul and FAdd are separate operations. Use deferred expressions to permit contraction or explicit FMA to require fused execution.

### Sign, conversion and comparison

- The intrinsic IDs FNeg, FAbs and FCopySign operate on sign bits and preserve NaN payloads. FCopySign takes the sign from its second argument.
- The typed Builder method `FConvert(x, bits)` switches between binary32 and binary64 and returns x unchanged for the same width.
- `FFromSigned(x, bits)` and `FFromUnsigned(x, bits)` select the floating result width. `FToSigned(x, bits)` and `FToUnsigned(x, bits)` use the current conversion policy. Use FToSignedWith or FToUnsignedWith to override it.
- `FCompare(x, condition, y)` returns 0 or 1 at the matching operand width.

Conversions and comparisons use core opcodes. Source and destination widths must be 32 or 64.

### Source representation

For scalar `OpIntrinsic` rows, set `Type` and `Bits` to the scalar result type and width, `Imm` to the full function ID, and `Args` to the ordered input IDs. Leave A, B, C and Contract zero. Source passes see the compact calls. Floating-point operations can modify FP status.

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

## Crypto functions

Every build can name, validate and interpret these functions. CPU profiles and `Report().CPU()` describe hardware features, including `crc32`, `sha1`, `sha2` and `aes`, even in an untagged build. `ID.Native` reports support on the specified CPU.

Build with `-tags nyanjit_crypto` to lower the calls to machine code, including portable expansions. Without the tag, lowering returns an error naming the tag that matches `compile.ErrUnsupported` via `errors.Is`. The constant `compile.CryptoLowering` is true in a build with the tag, so a program can check it before lowering.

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
| arm64 aes | AESMC, AESIMC (1), AESE, AESD (2) |

SHA1Rounds4 takes a mode from 0 through 3. The second vector supplies the first message word with E already added. SHA256Rounds2 takes the message and constant sums as its third vector. SHA1H rotates lane 0 right by two and clears the other lanes.

AES arguments and results are `ir.Vec(16, 8)`, with byte 0 the lowest lane, as the Arm instructions define the state: byte `r+4c` is row `r` of column `c` (FIPS-197 3.4). Each function is one Arm instruction:

| Function | Result |
|---|---|
| `AESE(state, key)` | `ShiftRows(SubBytes(state ^ key))` |
| `AESD(state, key)` | `InvSubBytes(InvShiftRows(state ^ key))` |
| `AESMC(x)` | `MixColumns(x)` |
| `AESIMC(x)` | `InvMixColumns(x)` |

AES-128 encryption is nine rounds of `AESMC(AESE(state, k[i]))`, then `AESE(state, k[9]) ^ k[10]`. Decryption with AESD and AESIMC uses the equivalent inverse cipher (FIPS-197 5.3.5), whose middle round keys are `AESIMC` of the encryption keys. The functions do not expand keys. When AESMC (AESIMC) reads an AESE (AESD) result that has no other use, the two are usually adjacent in the listing and AESMC writes the register it reads, the pair Arm cores fuse. The compiler does not schedule for it. A TierBaseline Stream scalarizes vectors, as it does for SHA: it packs the arguments of each AES step into a register, and an AES result that feeds another AES step stays in its register.

The AES functions have no portable expansion. Only arm64 with `aes` and a native vector lowering lowers them. On an arm64 profile without `aes`, on every other target, with vectors off, under `Func.Harden` and with the allocation checker, lowering returns an error that matches `compile.ErrUnsupported` in place of an expansion. amd64 AES-NI rounds order their steps differently, so the amd64 target has no form for these IDs. The IR interpreter evaluates them on every host.

`ID.Result` checks arity and types. `ID.Native` reports CPU support. Vector policy, hardening, allocation checking or the selected lowering path can still require expansion, which the AES functions refuse. Expansion uses integer instructions and may substantially increase code size. No external call, symbol or runtime registry is involved.

For raw IR use `OpIntrinsic`, the full ID in `Imm`, ordered input IDs in `Args`, and the result type and lane width in `Type` and `Bits`. Invalid IDs, including zero, are rejected. SHA and AES vector reports identify the source position and common opcode. Inspect the source ID for the specific function.
