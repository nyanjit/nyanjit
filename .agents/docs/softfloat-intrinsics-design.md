# Software floating point as platform-independent intrinsics (design, 2026-12-29)

Status: proposal, not approved. No code exists. The exported identifiers in
section 4 need the user's approval as exact signatures before anything is
written.

Implemented so far (2026-12-29, 7f19c8e): the recipes of section 3.5 at
nearest-even without flags, in `builder/softfloat.go`, with the rewrites of
division (hardware division steps) and square root (Newton steps and one
Karatsuba step). Every recipe fits the 512-row budget; FMA, the largest, is
360 rows. Layer 2 (models, modes, flags) is not built.

## 1. Problem

NyanJIT's floating point is the target's: core FP opcodes round in the
host's current environment, and a NaN result's sign and payload depend on the
target (`docs/ir.md` section 4.4). That is right for compiled programs, and
wrong for three consumers:

- **Targets without the operation.** The WebAssembly package (taken from
  nyanheft's wasmgen) has no fused multiply-add. The eBPF package (bpfgen)
  has no floating point at all. Natively, `OpFMA` fails with
  `ErrBackendLimit` on 386, and on amd64 without FMA3.
- **Emulators that must give a guest's bits.** nyanheft's lifters, and NyanVM,
  need the guest's NaN (x86's negative default NaN, Arm's operand priority),
  its rounding mode (MXCSR.RC, FPCR.RMode), flush to zero, and exception
  flags. nyanheft stops translation on a non-default mode, and never sets
  flags (its design note, "Not exact").
- **Reproducible results.** The same bits on every target, Wasm and eBPF
  included, whatever the host's environment.

nyanheft's `internal/softfloat` already does the arithmetic: IEEE binary32
and binary64 in integer IR, nearest-even only, with no flags and nyanheft's
own NaN choice. Measured at f862c89, in IR rows:

| binary64 (binary32 is the same) | rows |
|---|---|
| add, sub | 171 |
| mul | 148 |
| div | 176, a bit-by-bit loop |
| sqrt | 141, a bit-by-bit loop |
| fma | 360 |
| compare | 46 |
| conversions | 56-94 |

## 2. Constraints from earlier decisions

- **One IR encoding per FP operation** (intrinsic shape decision A1,
  2026-12-15). Intrinsic IDs that duplicated core FP opcodes were deleted,
  because the dual encoding lost FP facts and cost 10-29% of FP compile time.
  So a software intrinsic must not be a second spelling of `OpFAdd`. It must
  mean something a core opcode cannot: a fixed environment and fixed NaN
  bits. A "target default" variant is therefore not offered.
- **ID ranges are explicit and disjoint** (A3), with a test.
- **Inline functions are branch-free IR** expanded within the caller's
  block, generated once by `go generate ./builder` into `compile` and
  `instrument/irinterp` (the math recipes, `maxMathRows` 512).
- No `internal/` packages, and no exported identifier without approval.

## 3. Design

### 3.1 Two layers

1. **Lowering strategy, with no new IR.** A backend that lacks a core FP
   operation expands it from the softfloat recipes, keeping the core
   opcode's own semantics (target-dependent NaN, nearest-even):
   - eBPF: every scalar FP opcode;
   - Wasm: `OpFMA`;
   - 386 and amd64 without FMA3: `OpFMA`, instead of `ErrBackendLimit`.
     A contracted `OpFAdd` stays unfused there: contraction only permits
     fusing, and a 360-row expansion is no speedup. On 386 the 64-bit
     integer recipe runs in 32-bit pairs, so one `OpFMA` costs several times
     its row count in instructions (the math functions already pay this).

   This changes what those targets accept, which is a user decision, but it
   adds no API.
2. **Softfloat intrinsics.** One `OpIntrinsic` family whose ID fixes the
   operation, the format and a floating-point environment. Their results are
   the same bits on every target, independent of the host's environment.
   This is the platform-independent part.

### 3.2 What an ID fixes

The same packing precedent as `VCarrylessMul`: a constructor returns an ID
in a range of its own, and `ID.Result`, `ID.String` and `ID.Native` decode
it.

- **Operation:** add, sub, mul, div, sqrt, fma, minimum, minimum number,
  maximum, maximum number, compare (with a `FloatCondition`), convert between
  the formats, from signed or unsigned integer, to signed or unsigned integer
  (in the rounding mode; truncation is toward zero), and round to integral.
  - Minimum and maximum are IEEE 754-2019's operations: `minimum` propagates
    a NaN (Arm `FMIN`, `OpFMin`), and `minimumNumber` prefers the number
    (Arm `FMINNM`, RISC-V `fmin`). x86 `MINSD` is neither: it returns the
    second operand when either is a NaN, or when both are zeros. It is exact
    as a compare and select, which a consumer can write, so it is not in the
    family.
  - FMA carries two negation bits, for the negated product and the negated
    addend (Arm `FMSUB`/`FNMADD`, x86 `VFNMADD` and its kin). Whether a
    propagated NaN's sign is flipped is part of the model: Arm negates the
    operands before choosing the NaN; x86 is to be checked.
  - Under X86, which NaN an FMA propagates follows the instruction's operand
    order, and the addend is the first operand in the 231 form, the second in
    132, and the third in 213. The FMA ID therefore carries the addend's
    position, which the other models ignore.
- **Format:** 32 or 64, with room for 16 (binary16, which nyanheft also
  lacks).
- **Model:** the behaviour that differs between ISAs, named for the ISA it
  reproduces, as the crypto IDs are:

  | Model | NaN propagation | Default NaN | To signed, NaN or out of range | To unsigned | Tininess |
  |---|---|---|---|---|---|
  | X86 (SSE/AVX) | first NaN operand in operand order, quieted | 0xFFF8... (negative) | 0x80...0 | all ones (AVX-512 `VCVTTSD2USI`; SSE has no unsigned conversion) | after rounding |
  | Arm64 (FPCR.DN=0) | signaling first in operand order, then quiet; for FMA the addend first | 0x7FF8... | saturate, NaN gives 0 | saturate, NaN and negatives give 0 | before rounding |
  | Arm64DefaultNaN (FPCR.DN=1) | always the default NaN | 0x7FF8... | as Arm64 | as Arm64 | as Arm64 |
  | RISCV | always canonical | 0x7FF8... | saturate, NaN gives the maximum | saturate, NaN gives the maximum, negatives 0 | after rounding |

  LoongArch and POWER are not listed: their rules are unverified, and
  nothing needs them yet. Arm's alternate handling (FEAT_AFP, FPCR.AH=1),
  which behaves more like x86, would be a later model.

  Each cell is to be confirmed against hardware or QEMU before it's
  documented. An edge such as Arm's `0×∞ + qNaN` giving the default NaN goes
  in the model's documented rules.
- **Rounding:** nearest-even, nearest-away, toward zero, toward −∞, toward
  +∞, or Dynamic. Nearest-away applies to every operation: RISC-V's RMM
  rounds arithmetic that way, and Arm's `FCVTAS` and `FRINTA` use it.
  Dynamic takes the mode as a trailing argument word with values 0 to 4, so
  an emulator can pass the guest's FPCR or MXCSR field, mapped, without one
  function per mode. Values above 4 round to nearest-even, so every input
  has a defined result. A consumer that must trap on an invalid mode (RISC-V
  `frm` 5 to 7) tests the mode itself.
- **Subnormals:** flush subnormal results to zero (x86 FTZ, Arm FZ) and treat
  subnormal inputs as zero (x86 DAZ; Arm FZ does both). Two bits.
- **Result:** the value, or the exception flags.

### 3.3 Exception flags

IR instructions have one result. `OpCarryAdd` is separate from `OpAdd`, and
`OpMulHigh` from `OpMul`. Following that, a flags ID is the same operation
returning a mask:

- 1 invalid, 2 divide-by-zero, 4 overflow, 8 underflow, 16 inexact;
- 32 input denormal, for Arm's IDC and x86's DE. When it is set is part of
  the model: Arm sets IDC only when FZ flushes an input; x86 sets DE for a
  denormal operand. Whether DAZ changes that is Q4.

The consumer ORs the mask into its guest state; nothing is sticky in
NyanJIT. When a value ID and its flags ID have the same arguments in one
block, the expansion computes both from one recipe, so the pair costs one
expansion, not two. Trapping on unmasked exceptions stays with the consumer:
test the mask, then branch.

### 3.4 Types

The arguments and results are `Scalar(32)` or `Scalar(64)` bit patterns, the
same types core FP values have. A compare gives 0 or 1, a flags ID a
`Scalar(8)` mask, and conversions the integer's width. No new type is
needed. The value results are marked floating through the existing
`floatingIntrinsicResult` hook in `ir/facts.go`, as the sign IDs are, so a
fast path gets FP homes. The software path then pays moves between banks
at its edges, which is small against its 150 to 400 rows. Compare, flags and
integer results are not marked.

### 3.5 Recipes

- **One source:** the port of nyanheft's softfloat onto `builder`
  primitives, branch-free, generated by `go generate ./builder` into
  unexported tables in `compile`, `instrument/irinterp`, and the Wasm and
  eBPF packages. That is the math recipes' pattern, and it needs no exported
  expansion API.
- **Rewrites:**
  - div and sqrt become straight-line: an integer reciprocal and a
    reciprocal square root estimate by `MulHigh` Newton steps, then a
    remainder correction for exact rounding. This replaces the bit-by-bit
    loops, which can't be expanded inside a block.
  - Rounding becomes one shared subroutine taking the mode as a value, which
    Dynamic needs anyway.
- **Budget:** the math recipes accept 512 rows, and FPow uses 399. FMA is
  360 rows before flags, a Dynamic mode or the negation bits, so its fullest
  form may not fit. Measure after the port. If it doesn't fit, raise the
  limit for this family or bring the native helpers of 3.7 forward.
- **The ID range:** a disjoint range above every existing family, with the
  fields packed in the low bits below a fixed base, and the A3 disjointness
  test extended to cover it.

### 3.6 Lowering

- **Software path:** expand the recipe inline, at both tiers, on every target.
  Correct everywhere.
- **Hardware fast path:** taken when the rounding is nearest-even, there are
  no subnormal bits and no flags are wanted, and the host environment is the
  default (see Q3).
  - **The model matches the hardware:** a single instruction, for X86 on
    amd64 and 386, Arm64 on arm64, and RISCV on riscv64. POWER and
    LoongArch use the fix-up until their rules are verified.
    Operand order must be kept exactly: commuting a NaN-priority operation
    changes its result, so these lowerings must not canonicalize operands.
  - **Any other model:** the hardware operation, then a NaN fix-up,
    `select(isNaN(r), model's NaN of the operands, r)`, about 10 to 15
    integer instructions. This also covers Wasm, whose f32/f64 NaNs are
    nondeterministic.
  - **Conversions to integer:** the fix-up must also cover out-of-range
    results, which differ between ISAs as much as NaNs do.
  - FMA without hardware FMA, and directed rounding of arithmetic, take the
    software path. Conversions and round to integral can use the hardware's
    instructions where the target encodes the mode in the instruction.
- **`ID.Native(cpu)`:** reports whether the fast path exists for that CPU.

### 3.7 Out-of-line helpers (later)

Inline expansion costs 150 to 400 rows per use. That's fine for FMA in a
loop, and too much for eBPF float code: rbpf can't take jumps beyond
instruction 32767. The Wasm and eBPF packages have functions of their own,
so each can emit one helper per used ID and call it, as nyanheft does today.

The emulators are the main native consumers, and they are the other heavy
case. A lifted guest block with a dozen FP instructions under a Dynamic mode
or with flags would expand to thousands of rows. That costs compile time,
which matters at the baseline tier NyanVM uses, and code size. So native
helpers are likely needed as soon as an emulator uses the software path.

What already exists for them (checked 2026-12-29):

- **Direct calls:** `machine.OpCallSymbol` with `RelocARM64Branch26`,
  `RelocAMD64PCRel32` and `Reloc386PCRel32`, from
  `compile.Func.PCRelativeSymbols`, with `LinkAt` checking reach. Only in
  `ContextExternal`: `Bind` rejects direct relocations with
  `ErrInvalidCodeOptions`.
- **Apartments:** compiler-owned groups of functions, placed by their
  dependencies (`.agents/docs/apartments-design.md`). The section 3 API was
  approved on 2026-11-09, but nothing is built (`TODO.md`), and the design is
  `ContextExternal` first, leaving in-process binding open.
- **`CallEffect`:** describes a callee's registers. The baseline engine and
  the SSA pipeline accept only the platform convention, though: argument
  registers, the call stack and alignment must match, and a custom effect
  can only add clobbers, never remove them. So a helper call today is a full
  C call. On arm64 that also means the frame record, which ends the frameless
  tails NyanVM just gained.
- **Reports:** a lowered function reports the registers it clobbers
  (`abi.Report.ClobberedRegisters`), which is what a narrowed convention
  would need from its callee.
- **Out-of-line stubs:** these are within one function, reached by a branch
  and returning by a branch. They are per use, not shared.

So the pieces are the direct-call encodings and the clobber reports.
NyanVM needs three things that don't exist:
- **Calls that work after `Bind`,** in process.
- **Sharing across units.** NyanVM lowers one unit per guest block, so a
  helper copied into each unit saves nothing.
- **A light convention:** fixed registers, only the helper's own clobbers,
  and no frame in the caller. On arm64 that means not `BL`, since X30 would
  need saving. A return address in X16 or X17, with the helper returning by
  `BR`, fits the frameless rules.

That is a design of its own, best done as an apartments step, not inside
softfloat.

### 3.8 Vectors

These are scalar only at first. A vector form is a per-lane expansion, and
can follow when a consumer needs it, for example nyanheft's lifted SSE under
a guest MXCSR.

## 4. Proposed exported API (for approval, not added)

In `backend/intrinsic`:

```go
// FloatModel names the NaN, conversion and tininess rules of an ISA.
type FloatModel uint8

const (
	ModelX86 FloatModel = iota + 1
	ModelArm64
	ModelArm64DefaultNaN
	ModelRISCV
)

// Rounding is a rounding direction. RoundDynamic takes the direction as a
// trailing argument word, one of the other values.
type Rounding uint8

const (
	RoundNearestEven Rounding = iota
	RoundNearestAway
	RoundTowardZero
	RoundTowardNegative
	RoundTowardPositive
	RoundDynamic
)

// SoftOp is an operation of the software floating-point family.
type SoftOp uint8

const (
	SoftAdd SoftOp = iota + 1
	SoftSub
	SoftMul
	SoftDiv
	SoftSqrt
	SoftFMA
	SoftMinimum       // IEEE 754-2019 minimum: a NaN propagates
	SoftMinimumNumber // IEEE 754-2019 minimumNumber: the number wins
	SoftMaximum
	SoftMaximumNumber
	SoftCompare
	SoftConvert
	SoftFromSigned
	SoftFromUnsigned
	SoftToSigned
	SoftToUnsigned
	SoftRoundIntegral
)

// SoftFloat describes one software floating-point function.
type SoftFloat struct {
	Op       SoftOp
	Bits     uint8 // format: 32 or 64
	IntBits  uint8 // integer width of the integer conversions: 32 or 64
	Cond     op.FloatCondition // of SoftCompare; ir.FloatCondition is this type
	Model    FloatModel
	Rounding Rounding
	FlushToZero, DenormalsAreZero bool
	// SoftFMA only: negate the product, negate the addend, and the
	// addend's operand position (0, 1 or 2) for ModelX86's NaN priority.
	NegateProduct, NegateAddend bool
	AddendPosition              uint8
	Flags                       bool // the function returns the exception mask instead
}

// ID returns the function's intrinsic ID, or 0 for an invalid combination.
func (f SoftFloat) ID() ID

// Soft decodes a software floating-point ID.
func (id ID) Soft() (SoftFloat, bool)

// The exception mask of a Flags function.
const (
	FlagInvalid uint8 = 1 << iota
	FlagDivideByZero
	FlagOverflow
	FlagUnderflow
	FlagInexact
	FlagInputDenormal
)
```

The existing `Builder.Intrinsic(id, args...)` builds the call, so no new
Builder method is needed. A typed wrapper such as
`Builder.SoftFloat(f, args...)` is optional (Q6).

## 5. Testing

- **An independent oracle:** a pure-Go reference that computes the exact
  result with `math/big` and rounds it to the format itself, subnormals and
  each mode included. Arithmetic is exact in `big.Rat`; square root uses
  `big.Int.Sqrt` on the significand scaled by an even power of two, plus a
  test of the remainder for the sticky bit. `big.Float` has no subnormals, so
  it can't round alone. The reference also derives the flags. It must not
  share code with the recipes.
- **Against hardware,** for the nearest-even models:
  - Arm64, natively on this host;
  - X86, on vienne.local or the Windows host, natively, not only under QEMU,
    whose softfloat is the thing being imitated;
  - RISCV, under QEMU, cross-checked on a sample.
- **Berkeley TestFloat vectors,** generated offline by `testfloat_gen`, as an
  extra golden set (BSD licence; check before committing any vectors).
- **Fast path against software path:** for random operands, the fast path
  must give the same bits, which is the check that the commuted-operand
  hazard is guarded.
- **`irinterp`** evaluates the recipes, like the math functions. The
  differential and fuzz harnesses then cover the expansion in compile.

## 6. Phases

1. Port the recipes, branch-free, with the oracle tests. No API.
2. Layer 1: `OpFMA` on 386 and amd64 without FMA3, Wasm FMA, and eBPF core
   FP. Needs the user's decision on accepting `OpFMA` there (Q1).
3. Layer 2: the intrinsics of section 4, after approval, with the fast paths.
4. Out-of-line helpers in the Wasm and eBPF packages. Vectors and binary16
   on demand.

## 7. Open questions

- Q0. The surface is about 40 exported identifiers in `backend/intrinsic`.
  Is that acceptable for one family, or should the models, operations and
  modes be fewer (for example nearest-even and Dynamic only, since a fixed
  directed mode is Dynamic with a constant)?

- Q1. Should `OpFMA` on 386 and amd64 without FMA3 expand in software
  (around 360 rows, several times that in instructions on 386) instead of
  failing? A consumer could no longer tell from an error that it got the slow
  form. Telling it otherwise would need a report entry, which is new API.
- Q2. Should the models be ISA-named (proposed), or should their rules be
  separate fields (NaN rule, default NaN, conversion rule, tininess)?
  Separate fields are more general, with more invalid combinations.
- Q3. May the hardware fast path assume the host's default environment?
  Go keeps it, but `ContextForeign` C code may call `fesetround`. The
  alternatives:
  - `compile.Func` gains a switch that forces the software path, which is
    new API;
  - the fast path is taken only for Go-ABI and Go-managed code;
  - there is no fast path.
- Q4. Does the flags ID's mask include the input-denormal bit always, or
  only under the subnormal bits?
- Q5. Should compare be in the family at all? Its result is already
  platform-independent; only its invalid flag differs by quiet or signaling
  compare. Keeping it gives emulators the flags. Dropping it shrinks the
  family by one operation.
- Q6. Is a typed Builder wrapper worth an exported method?

## 8. Self-review (2026-12-29)

Corrected in the text above:

- **Min and max:** the first draft left their meaning to the model. Now they
  are IEEE minimum and minimumNumber, and x86's MINSD is left to the consumer
  as a compare and select.
- **x86 FMA:** the NaN priority depends on the 132, 213 or 231 form. The
  negated FMA forms were missing, and whether a NaN's sign flips under
  negation is model-specific.
- **Nearest-away:** it is not only for round to integral; RISC-V RMM uses it
  for arithmetic.
- **Dynamic modes 5 to 7:** these had no defined result.
- **The input-denormal flag:** its rule was stated in 3.3 while Q4 left it
  open.
- **Q1's check:** it named `ID.Native` for `OpFMA`, which is not an
  intrinsic.
- **Contraction:** contracted adds must stay unfused on targets without FMA.
  386's cost is several times the row count.
- **Bank placement:** it was left to the allocator. It goes through
  `floatingIntrinsicResult`.
- **The fast-path fix-up:** it covered NaNs but not out-of-range
  conversions.
- **The models table:** it named LoongArch without evidence, and had no
  unsigned conversion column.
- **The square-root oracle:** `big.Rat` can't take a square root.
- **The ID range and the 512-row budget:** the range was unspecified, and
  the budget is at risk for FMA's fullest form.
- **Native out-of-line helpers:** they are needed for the emulators
  natively, not only for eBPF. 3.7 now lists what exists (direct-call
  relocations in `ContextExternal`, the approved but unbuilt apartments,
  `CallEffect`, which only adds clobbers) and what doesn't (in-process
  calls, sharing across units, a light convention).
