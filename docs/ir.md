# The NyanJIT IR

This document specifies `github.com/nyanjit/nyanjit/ir`: the program form that every front end, the `Builder` or a front end that emits IR directly, hands to `compile`. It covers program structure, value numbering, types, every opcode, blocks and control flow, the dominance rule, scopes and variables, ordering of effects, validation and backend limits.

The modules are unpublished and the exported API may still change. This document specifies the current IR. Where behaviour depends on the target architecture or CPU, this document says so; anything it does not specify is unspecified, even if one backend happens to behave consistently today.

Use keyed literals when constructing `ir.Instruction`. The compact layout places `Op` and `Bits` before `Data`. Code that uses positional literals or fixed field offsets must account for that change. Field order has no effect on IR semantics.

Contents:

1. [Programs](#1-programs)
2. [Values and numbering](#2-values-and-numbering)
3. [Types](#3-types)
4. [Opcodes](#4-opcodes)
5. [Blocks and control flow](#5-blocks-and-control-flow)
6. [The dominance rule](#6-the-dominance-rule)
7. [Scopes and variables](#7-scopes-and-variables)
8. [Effects, ordering and snapshots](#8-effects-ordering-and-snapshots)
9. [Validation](#9-validation)
10. [Backend limits](#10-backend-limits)

## 1. Programs

A `Program` is a mutable, target-independent function:

| Field | Meaning |
|---|---|
| `Instructions` | The instruction sequence. An instruction's index is its value ID (§2). |
| `Signature` | The entry's `abi.Signature` (§1.1): `Params`, one word per `OpParam` in order, and `Results`, the words every return returns. A nil list is derived. |
| `Result` | Straight-line programs: the value returned, or `-1` in a function without a result (below). Control programs: `-1`, or any value-producing instruction (it is not what the function returns; `TermReturn` steps are). |
| `ResultParts` | Straight-line programs only: the values of a return of several result words, 2 to 32 with `ResultParts[0] == Result`: a 128-bit result's `[low, high]` 64-bit halves, or a Go-ABI function's results (§1.1). Empty for a single-word result. |
| `Control` | Labeled control flow (§5), or nil for a straight-line program. |
| `Variables`, `ScopeExits` | Scoped mutable storage and nested scopes (§7). Both are optional. |
| `StackAreas` | Fixed-size stack areas that `OpStackAddress` addresses by index (§4.5). Optional. |
| `Finalizers` | Optional `backend.Finalizers` that release host resources the code reaches through compiled-in addresses, such as memory pinned by `nyanjit.ValueCell`. Every Code built from the program shares one count: the list runs once, last registered first, when the last of those Codes is closed, and binding afterwards returns `execution.ErrClosed`. `Clone` shares the list rather than copying it. Each `Segment` carries the Finalizers registered in it, and the function's list appends them in order. Not part of any wire format. |
| `ParameterTypes` | Optional host Go aggregate types for the entry parameters (`reflect.Type` of a struct, array, slice or pointer; nil entries are raw scalars). When present it has exactly one entry per `OpParam`. It describes how an executable `Func` wrapper passes arguments, and is not part of any wire format. |
| `HostPointerBits` | 0 for a program valid for every target, or the pointer width, 32 or 64, of the Go process whose type layouts or addresses the program embeds. Resolving, lowering or interpreting it at another pointer width is an invalid function (§3.1). `(*SealedProgram).HostPointerBits()` returns it. |

A straight-line program (`Control == nil`) is one block. It returns the scalar value `Result` (or the values `ResultParts`), or nothing in a function without a result (§1.1).

### 1.1 Signatures

An `abi.Signature` lists the words of a call boundary, its `Params` and `Results`, each an `abi.Word{Kind, Bits}`:

| Kind | Meaning |
|---|---|
| `abi.WordUnsigned` | An integer of 8, 16, 32 or 64 bits, or `abi.NativeWidth` (§3.1), that C conventions zero-extend. The zero value. |
| `abi.WordSigned` | An integer of 8, 16, 32 or 64 bits, or `abi.NativeWidth`, that C conventions sign-extend. |
| `abi.WordFloat` | An IEEE binary32 or binary64 bit pattern (32 or 64 bits) that travels in a floating point register. |
| `abi.WordPointer` | A Go pointer, nil or to a live Go object, of the target's pointer width: `abi.NativeWidth`, or 32 or 64 bits. It travels in an integer register (on 386 an ABI0 stack word). C calls and C entry results reject it; a `ContextGoManaged` function keeps it under the pointer rules of §4.6. Lowering returns `ErrInvalidFunction` for a `WordPointer` word of another width, at an entry or a call, except an entry parameter with a `ParameterTypes` entry (`PointerParam`, `ValueParam`, `SliceParam`), which a 64-bit host records at 64 bits and a 32-bit target lowers as a 64-bit integer word (such a cross-lowered program runs only where it was built). |

A 128-bit integer is two 64-bit `WordUnsigned` words, low first. A `NativeWidth` word describes a native value (§3.1); the `abi` functions that take an architecture (`PreflightCall`, `ClassifyEntry`) read it as that architecture's pointer width, and an effect's `Signature` keeps the words as listed. The IR stays untyped: a word's kind changes only the boundary, never what the body sees. Every entry parameter arrives zero-extended in its register whatever its kind (§3).

`Program.Signature` describes the entry. A nil `Params` is derived as one `WordUnsigned` word per `OpParam` at its width, or a `WordPointer` word for a parameter with a `ParameterTypes` entry; a nil `Results` as one `WordUnsigned` word per returned value, of the widest value at its position over the returns (a 128-bit result is its two halves), or no word for a program without a return. When returns differ in width at a position with an inferred result, the narrower unsigned values are zero-extended to that position's widest width. A listed `Params` has one word per `OpParam` of the parameter's width, and a `WordPointer` for each parameter with a `ParameterTypes` entry. A listed `Results` has at most 32 words, which every return (`Result`/`ResultParts`, or each `TermReturn` step) matches in count and width; every return returns as many values. `(*SealedProgram).Signature()` returns the signature with nil lists derived, and a lowering's `abi.Report.Signature()` and `execution.CodeOptions.Signature` carry it to execution. `ProgramBuilder.Param(entry, word)` and `ProgramBuilder.Results` list the words as they are declared.

**Functions without a result.** A listed but empty `Results` (`[]abi.Word{}`, not nil) declares a function without a result, such as a C `void` function: each `TermReturn` names no value, with `Result` `-1` and `ResultParts` empty, and a straight-line program's `Result` is `-1`. Validation rejects a return that names a value in such a function, and a return that names none (`Result` `-1`) in any other, including one whose `Results` is nil. A `TermTailCall` in it ignores the callee's result. Lowering moves nothing into the result registers before such a return and the report lists no result register, at both tiers and on every target; eBPF alone sets `R0` to 0 before `exit`, since its verifier rejects an exit with `R0` unset. A WebAssembly function without a result has a function type without results, and its tail calls to a callee with a result are calls followed by a return (`TermTailCall`, §5.1). A Go caller of `execution.Code` (`Call`, `CallPair`, `CallResults`) still receives one 64-bit `WordUnsigned` result word, of unspecified value, as for an entry whose derived `Results` is empty (`CallResults` takes it as two native words on 386); `irinterp` returns a 64-bit 0 marked `Unspecified`. The Builders declare it with `Results()` of no words, after which `Return()` takes no values (`ProgramBuilder.Results`, `ProgramBuilder.Return`, `builder.Builder.Return`). One that never returns, leaving only through tail calls, lowers as a program whose derived `Results` is empty: its tail calls pass the callee's result on, and its report lists the result register. A function without a result has at least one instruction, as every program does.

**Several result words.** A C boundary (a C entry, `OpCallC`) returns one word, or on a 64-bit target a 128-bit integer's two 64-bit `WordUnsigned` halves in the integer result pair. A Go boundary (a Go-ABI entry, `OpCallGo`) returns as many words as Go's register ABI (ABIInternal) returns in registers, in Go's order: integer and pointer words take the Go integer argument registers from the first, float words the FP ones from the first, each word the next register of its class, exactly as Go returns a function's results (a struct, string, slice or interface result is its words, §4.6). The limits are the target's Go call arguments for integer words (7 on amd64, 9 on arm64 and riscv64, 12 on ppc64le, 16 on loong64) and 8 float words; more is `ErrBackendLimit`. On 386 a Go boundary passes everything in its ABI0 stack frame: the arguments at their natural offsets (adjacent 8- and 16-bit words share a stack word, as Go packs them), then the results from the next 4-byte boundary, at most 9 words each way; one result keeps the 8-byte slot after the arguments, which a generated entry writes whole. Go's ABIInternal is declared unstable, so several Go result words are verified for Go 1.26 and 1.27 only, like split prologues: other releases and the `nyanjit_no_split_prologue` tag keep Go boundaries at one result word (`ErrUnsupported`). `OpCallResult` (§4.6) names a call's further results.

**Extension by kind.** Inside a body every narrow integer is zero-extended in its register, which is the C form of a `WordUnsigned` word. At C boundaries (`OpCallC`, including Go-managed calls through the C gateway and the area bridge, and C-ABI entries) lowering adds what each psABI requires of a narrow `WordSigned` word, at both tiers. The rules follow the psABIs and what GCC 14 and Clang 19 emit for `signed char`, `short` and `int` on each target:

| Target | `OpCallC` arguments (the caller extends) | C entry results (the callee extends) |
|---|---|---|
| amd64 | 8 and 16 bits sign-extended to 64 (Clang's callees rely on the extension to 32 bits) | 8 and 16 bits sign-extended to 64; a 32-bit result is left as the body has it (the upper half is unspecified) |
| 386 | 8 and 16 bits sign-extended to the 32-bit stack word | 8 and 16 bits sign-extended in `EAX` |
| arm64 | none (AAPCS64: the callee extends) | 8 and 16 bits sign-extended to 64; a 32-bit result is left as the body has it (the upper half is unspecified) |
| riscv64, loong64 | 8 and 16 bits sign-extended to 64; every 32-bit argument, of either kind, sign-extended from bit 31 | 8, 16 and 32 bits sign-extended to 64, and a 32-bit `WordUnsigned` result too (callers rely on it) |
| ppc64le | 8, 16 and 32 bits sign-extended to 64 (callees rely on it) | 8, 16 and 32 bits sign-extended to 64 (callers rely on it) |

A `WordUnsigned` argument keeps its zero extension (riscv64 and loong64 sign-extend 32-bit ones, as their psABIs extend `unsigned int`), and a `WordUnsigned` result leaves zero-extended, except a 32-bit one on riscv64 and loong64, which leaves sign-extended from bit 31 for the same reason. `execution.Code.Call` and `CallPair` return a narrow integer result extended by its kind whatever the register holds: a `WordUnsigned` one zero-extended, a `WordSigned` one sign-extended (on 386, `CallPair`'s high word extends it to 64 bits). `Code.CallResults` returns every result word of a Go-ABI function of several results the same way, one native word each (two for a 64-bit word on 386). Where a psABI leaves upper bits unspecified (amd64 and arm64 results, arm64 arguments) the extension is not required: a 32-bit result on those two targets is not extended, and `Code.Call` extends it by the word's kind, so the result a Go caller sees is the same on every target. Incoming values need nothing: a C entry's narrow parameters and an `OpCallC`'s narrow result are zero-extended at their width whatever the other side left above them, so a word's kind never changes what the body sees. Go boundaries (`OpCallGo`, Go-ABI entries) extend nothing: Go's ABI leaves the upper bits unspecified and Go extends at use.

`compile.Func.ZeroExtendedNarrow` and a `CallEffect` that sets `ZeroExtendedNarrow` replace these rules between functions that agree on them: such a function returns narrow results of either kind zero-extended (also 32-bit ones on riscv64 and loong64), and such a call passes narrow arguments of either kind zero-extended (also 32-bit ones on riscv64 and loong64).

**Sealing.** Compilers read programs through `ir.Input`:

- `ir.Seal(p)` validates a detached copy of `p` and returns an immutable `*SealedProgram`. Later edits to `p` have no effect on it.
- `ir.SealOwned(p)` validates `p` and takes ownership without copying. Don't use `p`, or any slice reachable from it, afterwards.
- `(*SealedProgram).Clone()` returns an independent, editable `*Program`.
- `SealedProgram` accessors (`Instructions`, `Variables`, `ScopeExits`, `Control`, `ResultParts`, `ParameterTypes`, `Finalizers`, `StackAreas`) return borrowed storage. Read it, never modify it.
- A `SealedProgram` is safe for concurrent use. A `*Program` passed directly to a compiler entry point is sealed afresh on each call.

**Analysis.** `(*SealedProgram).Analysis()` provides `ScopeAt`, `Scopes`, `ScopeIndex`, `ScopeBounds`, `Parent`, `Bounds`, `Locals`, `VarUses`, `VarSets`, `VariableUsed`, `Uses`, `LastUse`, `ParamIndex`, `EntryParamBits`, `HasLoop`, `IsFloating`, `FloatingVariables`, `LabelFloating` and `Dominates`. Some analyses are computed lazily and cached on first use. Positions are instruction indices, and position `len(Instructions)` is the end of the program. Slice and map results are borrowed. `ir.Analyze(p)` provides the same analyses without validating `p`; the program must already be valid and must not change while the analysis is in use.

`Dominates(a, b)` reports whether instruction `a` dominates instruction `b`:

- within one block, `a <= b`;
- for an unreachable `b` (§6), always true;
- otherwise, whether `a`'s block dominates `b`'s.

**Building programs.** A front end can fill in a `Program` directly, use the `nyanjit.Builder` (which scopes values and Vars for it), or use `ir.ProgramBuilder`, a thin appender for SSA-style front ends. The Builder gives labels no parameters: its programs merge values that differ by path through Vars, and use block parameters only internally (§5.2). `ProgramBuilder` keeps block parameters:

- `NewProgramBuilder()` starts a program with an empty entry block, `Entry()`.
- `Param(entry, type)` declares a scalar function parameter in the entry block.
- `NewBlock(paramTypes...)` creates a block with parameters, and `BlockParam(block, i)` returns the ID of parameter `i`.
- `Var(entry, type, initial...)` declares a mutable root-scope Var, set to its initial value IDs (one per part) at the current end of the open entry block, and returns its index.
- `Append(block, instruction)` adds an instruction to any open block and returns its ID. Operands are earlier IDs. `OpGet` and `OpSet` may name Vars declared with `Var`; nested scopes are not available.
- `Jump`, `Branch` (with a `PredicateExpr` over IDs), `Switch`, `Return` (one value, or a 128-bit low/high pair), `TailCall` (a `TermTailCall` of a target and its arguments) and `Resume` (a `TermResume` of a record, a value and a key, §4.9) terminate a block.
- `Seal()` drops the blocks unreachable from the entry, lays the rest out in reverse postorder so dominators come first, numbers the instructions in that order and seals the program. A `*ValidationError` from it carries the builder's ID in `Index`.

The builder checks operand IDs and edge argument counts as it goes; `Seal` returns the first error.

## 2. Values and numbering

- **Value IDs.** Every instruction occupies one index, and an instruction that produces a value is referred to by that index. `Opcode.ProducesValue` says which opcodes produce one. Every opcode does except `OpSet`, `OpScopeEnter`, `OpScopeLeave`, `OpStore8`, `OpStore16`, `OpStore32`, `OpStore64`, `OpVStore`, `OpAtomicStore`, `OpFence`, `OpPrefetch`, `OpCheckpointStart` and `OpHint`.
- **Operands.** `A`, `B`, `C` and `Args` hold operand value IDs. Each operand must name a value-producing instruction with a lower index than the user. Where the user is in a different block from the definition, the dominance rule (§6) also applies.
- **Defined once.** Values are immutable. Mutable state lives in Vars (§7) or, in raw IR, is passed between blocks as label parameters (§5).
- **Unused fields.** An opcode's unused fields must be zero or empty. This covers `A`, `B`, `C`, `Imm`, `Args`, `Data`, `Symbol`, `Variable`, `Effect`, `Contract`, `Aligned` and a non-native `ByteOrder`. `EntryReg` must be 0, or -1 on `OpLabelParam`. The compiler assigns registers; source IR never names them.

## 3. Types

`ir.Type` (`abi.ValueType`) is `{Kind, Lanes, LaneBits}`:

| Kind | Valid shapes |
|---|---|
| `ScalarKind` | `Lanes == 1`, `LaneBits` of 8, 16, 32, 64 or 128, or `NativeWidth` (§3.1) |
| `VectorKind` | `Lanes >= 2`, `LaneBits` of 8, 16, 32 or 64, and at most 512 bits in total |
| `MaskKind` | `2 <= Lanes <= 64`, `LaneBits == 1`: one boolean per lane, with a private physical representation |

`ir.Scalar(bits)`, `ir.Vec(lanes, bits)` and `ir.Mask(lanes)` construct them, and return the zero `Type` for an invalid shape. `ir.Native()` is `Scalar(NativeWidth)`.

**Instruction types.**
- **Scalars:** an instruction's type is `Type` if set; otherwise it is `Scalar(Bits)`, where `Bits == 0` means 64. A scalar instruction has `Bits` of 0, 8, 16, 32 or 64, or `NativeWidth` on the integer operations of §3.1, and an explicit scalar `Type` must equal `Scalar(width)`. No instruction produces a 128-bit scalar.
- **Vectors and masks:** these need an explicit `Type`.
  - For a vector, `Bits` is the lane width.
  - `OpVCompare` and `OpVFCompare` are the exceptions: their `Type` is the mask, and their `Bits` is the lane width of their input vectors.
  - A mask label parameter has `Bits == 64`.
- **128-bit integers.** These exist only as pairs of 64-bit values, low word first:
  - `ResultParts` for a 128-bit return;
  - two `Initial` values and two `OpGet`/`OpSet` parts for a 128-bit Var;
  - two entry parameters.

**Integers and floats.** Scalars are untyped bit patterns. Integer operations treat them as unsigned or two's complement as each opcode says. Floating-point operations treat 32- and 64-bit scalars as IEEE 754 binary32 and binary64 bit patterns. There is no separate float type, and the register bank is chosen by lowering.

**Narrow values in registers.** Values narrower than the target register are kept zero-extended. Comparisons in branch predicates read that register image (§5.3).

### 3.1 Native values

A native value is an integer scalar of the target's pointer width: 32 bits on 386, 64 bits on the other targets. It lets one program, built on any host, lower correctly for every target. Its width is the marker `ir.NativeWidth` (`abi.NativeWidth`, 255): `Bits == NativeWidth`, type `ir.Native()`. The marker is not a number of bits, and `Native().Bits()` is 0. `Bits == 0` keeps meaning 64 bits.

**Where it is accepted.** Native is accepted wherever an integer operation accepts both 32 and 64 bits, and it is the same width only as another native value: `OpAdd` of a native and a 64-bit value is invalid on every host and target. That covers:
- entry parameters, constants, label parameters, scalar Vars, `OpGet`/`OpSet`, results (`Result`, `ResultParts`, `TermReturn`), entry and call words (`Signature`), call arguments and results, `OpCallResult` and `OpSyscall` results;
- `OpAdd`, `OpSub`, `OpMul`, `OpAddScaled`, `OpAnd`, `OpOr`, `OpXor`, the shifts and rotates (immediate and by a value; a native count is accepted too), `OpCompare` and branch predicates, `OpSelect`, the `TermSwitch` selector, minimum and maximum, division and remainder, `OpMulHigh`/`OpMulHighSigned`, the carry operations, the bit counts and `OpReverseBytes`;
- atomics of `Bits == NativeWidth` (pointer-sized atomics);
- addresses: memory operations, atomics, `OpPrefetch`, `OpVLoad`/`OpVStore`, the address of `OpStorePointer` and tail-call targets; and the values that are addresses: `OpStackAddress`, `OpReturnAddress`, `OpFrameAddress`, checkpoint operands (§4.9). The value `OpStorePointer` stores may be native or 64 bits.

Floating-point operations and conversions, vector lanes, the access widths of `OpLoad8/16/32/64` and `OpStore8/16/32/64` (a stored value too) and the lane widths of `OpVCompare`/`OpVFCompare` reject native: a front end casts first. Every fixed 32- and 64-bit form the IR accepts stays valid, for example a 64-bit `OpStackAddress`; lowering checks those against the target as before. A result word is native in every return or in none.

**Casts.** `OpCastUnsigned` truncates or zero-extends to or from native as the width resolves: `CastUnsigned(x, NativeWidth)` gives 32 bits on 386 and 64 elsewhere, `CastUnsigned(native, 64)` zero-extends on 386 and is a no-op elsewhere. `OpSignExtend` to a native result takes `Imm` 8, 16 or 32. `OpSignExtend` with `Imm == NativeWidth` sign-extends a native input to a 64-bit result: `Imm` 32 on 386, a no-op elsewhere.

**Immediates.** A native constant's `Imm` is a 64-bit pattern, and validation accepts any value. At 32 bits it must be the zero or the sign extension of its low 32 bits, which become the constant; so `-8` and `0xffffffff` are portable, and a 64-bit host address is rejected on 386 rather than truncated. The same rule applies to the `Immediate` of a predicate comparison with a native operand (it becomes the low 32 bits, zero-extended for an equality or unsigned condition and sign-extended for a signed one) and to a value `compile.Func.Constants` binds to a native symbol constant. An immediate shift or rotate count of a native value is below 32, so it is valid at both widths. A native value fills its register at its width on every target, so signed comparisons of native operands agree everywhere (§5.3).

**Resolution.** `(*SealedProgram).Resolve(pointerBits)` returns the program with every native width replaced by `pointerBits`, 32 or 64: `Bits`, a `Native()` `Type` (it becomes `Scalar(pointerBits)`), Vars, label `ParamBits` and `ParamTypes`, the entry, call and `Effect` signature words, the `OpSignExtend` from `NativeWidth` and the immediates above. It returns a `*ValidationError` for an immediate that does not fit, or when `HostPointerBits` is set and differs from `pointerBits`. A program without native values is returned itself; other results are cached per width, so repeated resolutions copy once. `compile` does not copy a native program for the baseline engine, which lowers `compile.Lower` at `TierBaseline`, `TierOptimized` programs it accepts and `compile.Stream` segments: the engine reads a native width as the target's pointer width as it reads the program, with the same checks and errors as `Resolve` (a constant, bound value or comparison immediate that does not fit 32 bits is `ErrInvalidFunction`), and a Stream's checker and recording read the segments as written, so the native rules hold for them. A native program costs what the same program of the target's width costs there. The paths that read widths throughout lower a resolved copy: the SSA pipeline (the `TierOptimized` fallback, taken by programs with vector operations on most targets and by operations the engine does not lower), the vector legalizer of the baseline tier (whole programs with vector operations or the integer and float minimum and maximum, which it expands, and a Stream's segments from its first vector on), `Unit.RegisterScopes` and `compile.Emitter` fragments. `irinterp.Options.PointerBits` resolves for the interpreter.

**Host-tied programs.** `Program.HostPointerBits` records that a program embeds the Go layouts or addresses of a process with that pointer width. The Builders set it when they create a `Data` view (`ValueParam`, `PointerParam`, `SliceParam`), a `StackData` area or a `ValueCell` or `SliceCell`, and validation requires it when `ParameterTypes` has an entry. Resolving it for another width fails, so `compile.Lower`, `compile.Emitter` and `irinterp.Run` reject it with `ErrInvalidFunction` (`ir.ErrInvalidProgram` for the interpreter). A `compile.Stream` cannot see it: segments do not carry it. Instead a Builder bound to a target (`nyanjit.NewBuilderFor`) whose pointer width differs from the process's refuses those views with `ErrInvalidFunction`.

## 4. Opcodes

The opcodes, branch conditions and byte orders are defined in package `op`, which the backend layers share. `ir` re-exports the source operations (`ir.OpAdd` is `op.OpAdd`), so IR code needs only `ir`.

`OpVZeroUpper` and `OpVZeroAll` are [ordered amd64 AVX register effects](intrinsics.md#avx-register-effects). They have no inputs, result or immediate. Leave all instruction fields except `Op` zero. They preserve logical values and cannot be discarded as unused expressions.

[Inline functions](intrinsics.md) use `OpIntrinsic`, with the full function ID in `Imm` and ordered inputs in `Args`. This representation covers packed estimates, carryless multiplication, portable math, sign operations, CRC32C, SHA and AES rounds. Only lowering CRC32C, SHA and AES requires `nyanjit_crypto`; AES has no portable expansion. Floating-point arithmetic, conversions and comparisons use their core opcodes for strict and deferred expressions. The contraction flag remains specific to eligible deferred operations.

### Conventions

- `w` is the instruction's width: `Bits`, or 64 when `Bits == 0`.
- "Same width" means the operand's width must equal `w`. Validation checks these widths.
- Arithmetic wraps modulo 2^w. There is no checked overflow. No operation traps, except a division with `DivisionUnchecked` semantics on the inputs it excludes (§4.2). Atomic operations require a naturally aligned address; a misaligned one is a validity rule broken, like an invalid address, not an operation that traps (§4.5).

### 4.1 Parameters and constants

| Opcode | Operands | Result | Semantics |
|---|---|---|---|
| `OpParam` | none | scalar `w` | The next entry parameter: the k-th `OpParam` in instruction order is parameter k. In a control program, every `OpParam` must be in the entry block's segment, that step's `Arity` counts them, and no edge may enter the entry block (§5.2). Vector parameters are invalid. A 128-bit parameter is two consecutive 64-bit parameters, low first. |
| `OpConst` | `Imm`, optional `Symbol` | scalar `w` | The constant `Imm`, which must fit in `w` bits. With `Symbol` set, the value is supplied at compile time from `compile.Func.Constants`, or when a template is linked. `ir.MathPi4Symbol` is provided by the compiler when unbound: this process's table, or in a `ContextExternal` function a copy embedded in its code, whose template then refuses a link-time binding for the symbol. |
| `OpLabelParam` | `Imm` = parameter index | the label parameter's type | Parameter `Imm` of the label that begins this block (§5.2). `EntryReg` must be 0 or -1. |

### 4.2 Integer arithmetic and bitwise operations

| Opcode | Operands | Semantics |
|---|---|---|
| `OpAdd`, `OpSub`, `OpMul` | `A`, `B` same width | `A+B`, `A−B` and the low `w` bits of `A×B`, modulo 2^w. |
| `OpAnd`, `OpOr`, `OpXor` | `A`, `B` same width | Bitwise. |
| `OpAddScaled` | `A`, `B` same width, `Imm` | `A + B×Imm` modulo 2^w. This is the canonical form of a multiply-and-add, so selection can use addressing modes. |
| `OpMulHigh` | `A`, `B` same width | The upper `w` bits of the full unsigned 2w-bit product. |
| `OpMulHighSigned` | `A`, `B` same width | The upper `w` bits of the full signed 2w-bit product. |
| `OpCarryAdd` | `A`, `B` same width | 1 if the unsigned `A+B` overflows `w` bits, else 0, at width `w`. |
| `OpBorrowSub` | `A`, `B` same width | 1 if `A < B` unsigned, else 0, at width `w`. |
| `OpAddWithCarry` | `A`, `B`, `C` same width | `A + B + (C & 1)` modulo 2^w. Only the low bit of `C` is used. |
| `OpSubWithBorrow` | `A`, `B`, `C` same width | `A − B − (C & 1)` modulo 2^w. |
| `OpLeadingZeros`, `OpTrailingZeros` | `A` same width, `w <= 64` | The number of zero bits above the highest set bit, or below the lowest set bit. A zero operand gives `w`. |
| `OpOnesCount` | `A` same width, `w <= 64` | The number of set bits of `A` (population count). A zero operand gives 0. Pure; defined for every input. |
| `OpSelect` | `A` any scalar; `B`, `C` same width | `B` if `A != 0`, else `C`. All three operands are evaluated. |
| `OpDiv`, `OpDivSigned` | `A`, `B` same width, `Imm` = `DivisionSemantics` | `A÷B`, unsigned or signed, truncated toward zero. |
| `OpRem`, `OpRemSigned` | `A`, `B` same width, `Imm` = `DivisionSemantics` | The remainder of `A÷B`, unsigned or signed; a signed remainder has `A`'s sign. |
| `OpCompare` | `A`, `B` same width (`w <= 64`); `Imm` = `BranchCondition` | 1 if `A cond B`, else 0, at width `w`. Unsigned and equality conditions compare the `w`-bit patterns. Signed conditions treat them as `w`-bit two's complement, so the register-image caveat of predicates (§5.3) does not apply. Pure; it never traps. |
| `OpMinSigned`, `OpMinUnsigned`, `OpMaxSigned`, `OpMaxUnsigned` | `A`, `B` same width (`w <= 64`) | The signed or unsigned minimum or maximum. |

**Division semantics.** `Imm` says what a division does for a zero divisor and for the signed `MIN ÷ −1`, whose quotient does not fit:

| `DivisionSemantics` | `x ÷ 0` | `x % 0` | `MIN ÷ −1` | `MIN % −1` |
|---|---|---|---|---|
| `DivisionZero` (0, the Builder's default) | 0 | `x` | `MIN` | 0 |
| `DivisionAllOnes` (1) | all ones (`−1` signed) | `x` | `MIN` | 0 |
| `DivisionUnchecked` (2) | unspecified, may trap | unspecified, may trap | unspecified, may trap | unspecified, may trap |

`DivisionZero` gives arm64's results and `DivisionAllOnes` RISC-V's; other targets add a guard. `DivisionUnchecked` emits the bare instruction: the front end promises a nonzero divisor and no signed `MIN ÷ −1`, and x86 raises SIGFPE when the promise is broken. Division is defined at 8, 16, 32 and 64 bits; 128-bit values have none.

### 4.3 Shifts, rotations and width changes

| Opcode | Operands | Semantics |
|---|---|---|
| `OpShiftLeft`, `OpShiftRight` | `A` same width, `Imm < w` | Logical shift by `Imm`. Validation rejects `Imm >= w` for scalars. |
| `OpShiftRightArithmetic` | `A` same width, `Imm < w` | Shift right by `Imm`, filling with the sign bit (bit `w−1`). |
| `OpRotateLeft`, `OpRotateRight` | `A` same width, `Imm < w` | Rotate by `Imm`. |
| `OpShiftLeftBy`, `OpShiftRightBy` | `A` same width; `B` an unsigned scalar of at most 64 bits | Logical shift by `B`. Counts of `w` or more give 0. |
| `OpShiftRightArithmeticBy` | as above | Counts of `w` or more fill every bit with the sign bit. |
| `OpRotateLeftBy`, `OpRotateRightBy` | as above | Rotate by `B mod w`. |
| `OpCastUnsigned` | `A` any scalar of at most 64 bits | Truncate, or zero-extend, to `w` bits. |
| `OpSignExtend` | `A`; `Imm` of 8, 16 or 32, with `Imm <= w` and `Imm <=` width of `A` | Sign-extend the low `Imm` bits of `A` to `w` bits. The Builder's `SignExtend` emits `w == 64`; its comparisons emit native `w` (§5.3). |
| `OpReverseBytes` | `A` same width, `w` of 16, 32 or 64 | `A` with its `w/8` bytes in reverse order. Pure. Targets without a byte-reverse instruction (riscv64 without Zbb) expand it to shifts and masks. |

The Builder folds immediate counts of `w` or more before emitting IR: zero for logical shifts, `w−1` for arithmetic shifts, and `count mod w` for rotations.

### 4.4 Floating point

All floating-point opcodes need `Bits` of 32 or 64 and operands of that width, except `OpFConvert` and the integer conversions. Results are IEEE 754 operations rounded in the target's current floating-point environment, which by default rounds to nearest, ties to even. The IR does not change that environment. Whether subnormals are flushed depends on the environment the host leaves in place.

| Opcode | Operands | Semantics |
|---|---|---|
| `OpFAdd`, `OpFSub`, `OpFMul`, `OpFDiv` | `A`, `B` | `A+B`, `A−B`, `A×B`, `A÷B`, each rounded once. |
| `OpFAdd` with `Contract` | `A`, `B`, at least one of them an `OpFMul` | Permits contracting a single-use `FMul` operand into one fused multiply-add when the target has FMA. The result can then differ from separate rounding, and depends on the CPU. |
| `OpFMA` | `A`, `B`, `C` | `A×B + C` with one rounding. It needs a hardware FMA: there is none on 386, and amd64 needs FMA3 in the CPU profile. Otherwise lowering returns `ErrBackendLimit`. |
| `OpFSqrt` | `A` | Square root. −0 gives −0, and a negative nonzero operand gives NaN. |
| `OpFConvert` | `A` of `96 − Bits` bits | Converts binary64 to binary32 (`Bits == 32`, rounding in the current mode) or binary32 to binary64 (`Bits == 64`, exact). |
| `OpFFromSigned`, `OpFFromUnsigned` | integer `A` of 32 or 64 bits | Converts the signed or unsigned integer to binary32 or binary64 (`Bits`), rounding in the current mode. |
| `OpFToSigned`, `OpFToUnsigned` | float `A` of 32 or 64 bits, `Imm` = `ConversionSemantics` | Truncates toward zero to a signed or unsigned integer of `Bits` (32 or 64). |
| `OpFCompare` | `A`, `B`; `Imm` = `FloatCondition` | 1 when the condition holds and 0 otherwise, at width `Bits`. |
| `OpFMin`, `OpFMax` | `A`, `B` | The IEEE 754-2019 minimum or maximum: a NaN when either operand is a NaN, and −0 orders below +0. |
| `OpFProductError` | `A`, `B`, `C`, `Bits == 64` | The exact residual `A×B − C`, where `C` must be `A×B` rounded to binary64, and `A` and `B` must be finite and scaled so that no intermediate of a Dekker split overflows or underflows. Validation checks only references and widths. Results outside this contract are unspecified and may differ by CPU profile: targets with FMA use it, and others use Dekker's algorithm. |

**Conversion semantics.** For `OpFToSigned` and `OpFToUnsigned`, `Imm` says what a NaN or a value outside the result's range gives. `ConversionSaturate` (0, the Builder's default) clamps to the range (0 to the maximum for unsigned results) and gives 0 for NaN, as Wasm's saturating truncation does. `ConversionNative` (1) gives what the target's conversion instruction gives: it never traps, but the result depends on the target.

**Comparisons.** `FloatCondition` names IEEE 754 relations in pairs, each the negation of the other (`c^1`): `FloatEqual` and `FloatNotEqual` (Go's `==` and `!=`), `FloatLess` and `FloatUnorderedGreaterEqual`, `FloatLessEqual` and `FloatUnorderedGreater`, `FloatGreater` and `FloatUnorderedLessEqual`, `FloatGreaterEqual` and `FloatUnorderedLess`, `FloatOrdered` and `FloatUnordered`, `FloatOrderedNotEqual` and `FloatUnorderedEqual`. An ordered relation is false when either operand is NaN, and an unordered one is then true. −0 equals +0. Whether a quiet NaN raises the invalid-operation flag depends on the target.

**NaNs.** A NaN result is a quiet NaN. Its payload and sign bit depend on the target, so front ends that NaN-box must canonicalize. Signed zeros follow IEEE 754.

**Status flags.** Floating-point status flags may change. `abi.Report.FPStatusModified()` says whether code can modify them.

**Target notes.**
- All six targets emit scalar floating point. 386 requires SSE2.
- RISC-V keeps binary32 values NaN-boxed in FP registers.
- POWER keeps binary32 values in double format in FP registers.

These representation differences are invisible at the IR level.

### 4.5 Memory

**Addresses.** An address is a scalar value of 32 or 64 bits (`A`) that holds a valid address for the target. On a 64-bit target, a 32-bit address is zero-extended.

**Byte order.**
- `ByteOrderNative` uses the target's order; all six targets are little-endian.
- `ByteOrderLittleEndian` and `ByteOrderBigEndian` fix the order explicitly. Big-endian is valid at every width; a big-endian `OpLoad64` or `OpStore64` is a little-endian access with its bytes reversed (`ldbrx`/`stdbrx` on ppc64le, `revb.d` on loong64).

**Ordering and validity.** Memory operations are ordered (§8). The program must supply valid addresses, and keep Go-owned memory alive for the whole access. Stores emit no write barrier, so they must not store Go pointers; `OpStorePointer` (§4.11) stores one with the barrier.

| Opcode | Operands | Semantics |
|---|---|---|
| `OpLoad8` | `A`; `Bits` of 8 or 64 | Loads a byte, zero-extended to `w`. |
| `OpLoad16`, `OpLoad32` | `A`; `Bits` = 16 or 32; `Aligned`; `ByteOrder` | Loads a zero-extended value of the access width. |
| `OpLoad64` | `A`; `Bits` = 64; `ByteOrder` | Loads 64 bits. |
| `OpStore8` | `A`, `B` any scalar | Stores the low byte of `B`. |
| `OpStore16`, `OpStore32` | `A`; `B` of the access width or 64 bits; `Aligned`; `ByteOrder` | Stores the low 16 or 32 bits of `B`. |
| `OpStore64` | `A`, `B` of 64 bits; `ByteOrder` | Stores 64 bits. |
| `OpPrefetch` | `A`; `Imm` = `PrefetchRead` (0) or `PrefetchWrite` (1); `Bits` = 0 | Hints that `A` will soon be read or written. It defines no value, never faults, even for an invalid address, and has no architectural effect. |

**Alignment.**
- `Aligned` promises natural alignment for a 16- or 32-bit access. Without it, any byte alignment is permitted. Lowering can expand an access into byte operations when the target cannot use a suitable native access.
- `OpLoad64`/`OpStore64` addresses should be 8-byte aligned. Behaviour on misaligned 64-bit accesses is target-dependent.

**Atomics.** Atomic operations access `Bits` (8, 16, 32 or 64) bits at address `A` with the `MemoryOrder` in `Imm`. Loads, read-modify-writes and compare-and-swap return the old value, zero-extended at width `Bits`.

| Opcode | Operands | Semantics |
|---|---|---|
| `OpAtomicLoad` | `A`; `Bits` | Returns the value at `A`. |
| `OpAtomicStore` | `A`; `B` of width `Bits` | Stores `B`. It produces no value. |
| `OpAtomicAdd`, `OpAtomicAnd`, `OpAtomicOr`, `OpAtomicXor` | `A`; `B` of width `Bits` | Replaces the value at `A` with value op `B` (modulo 2^Bits) and returns the old value. |
| `OpAtomicSwap` | `A`; `B` of width `Bits` | Stores `B` and returns the old value. |
| `OpAtomicCompareSwap` | `A`; `B`, `C` of width `Bits` | Stores `C` if the value at `A` equals `B`, and returns the old value in either case: the store happened exactly when the result equals `B`. |
| `OpFence` | `Imm` only; `Bits` and `Type` zero | Orders memory by `Imm` without accessing it. It produces no value. |

- **Ordering.** `MemoryOrderSequential` (0) is the order of every atomic operation and fence that does not name another: all sequentially consistent operations of all threads have one total order consistent with each thread's program order. An atomic load acquires and an atomic store releases, as Go's `sync/atomic` does: plain loads and stores before a release are visible to a thread whose atomic load reads that store.
- **One-way orders.** `OpAtomicLoad` also takes `MemoryOrderAcquire` (1): later loads and stores of the thread are ordered after the load, but unlike a sequentially consistent load it may be ordered before an earlier store to another address, whatever that store's order. `OpAtomicStore` also takes `MemoryOrderRelease` (2): earlier loads and stores are ordered before the store, but unlike a sequentially consistent store a later load from another address, whatever its order, may be ordered before it (on x86 a release store followed by a sequentially consistent load is two plain moves). `OpFence` also takes `MemoryOrderAcquire`, which orders earlier loads before later loads and stores, and `MemoryOrderStoreStore` (3), which orders earlier stores before later stores. Read-modify-writes and compare-and-swap take only `MemoryOrderSequential`; any other pairing, and any other value of `Imm`, is invalid. Every order is a full barrier to the compiler: no tier moves a memory access across an atomic operation or fence. On x86 an acquire or release access is a plain move and the one-way fences emit nothing; arm64 uses `LDAPR` (with the `lrcpc` CPU extension, `LDAR` otherwise), `STLR`, `DMB ISHLD` and `DMB ISHST`. The builders' `AtomicLoadOrder`, `AtomicStoreOrder` and `FenceOrder` take the order.
- **Widths and alignment.** Atomic operations additionally require natural alignment; a misaligned atomic address is invalid. Depending on the target it may raise SIGBUS (arm64, riscv64, ppc64le, loong64) or be non-atomic (x86 split locks, which also fault under Linux `split_lock_detect=fatal`, and 386 64-bit accesses). Validation rejects `Aligned`, which atomics never need, and every byte order but native. 128-bit atomics are not available.
- **Races.** A plain access that races with another access to the same bytes gives an unspecified value, byte by byte. It never faults on that account.
- **Lowering.** Every target encodes every width; there is no software fallback. Each atomic is one target expansion, so a load-reserved/store-conditional loop never contains a spill. Selection returns `ErrBackendLimit` for a form a target's `Policy.CanAtomic` rejects.

**Stack areas.** `Program.StackAreas` lists fixed-size storage that lives for one invocation of the function. A `Segment` declares its own areas in `Segment.StackAreas`, and their indices continue those of earlier segments. List each area by the segment containing its first `OpStackAddress`.

| Opcode | Operands | Semantics |
|---|---|---|
| `OpStackAddress` | `Imm` = area index; `Bits` = 32 or 64, the target's pointer width | The address of `StackAreas[Imm]`. Pure: lowering may compute it again, but in a `ContextGoManaged` function never across a call. |

- `StackArea{Bytes, Align}`: `Bytes` is 1 to 65,536 and `Align` a power of two from 1 to 65,536. The areas of a function total at most 65,536 bytes.
- Each area is one instance per call, laid out statically. An address taken in a loop is the same on every iteration, and the area keeps its contents until the function returns.
- Every area is zeroed when the function is entered, before any instruction runs, so a program never reads earlier frames' data. A function lowered with `compile.Func.SkipStackAreaZeroing` (ignored under `Harden`) leaves its areas' bytes unspecified instead: they hold whatever the frame or workspace held until the program stores to them, and a program that reads them first reads that.
- With `abi.StackPlatform` the areas live in the frame; with `abi.StackNoUse` they live in the workspace that `Code.Call` supplies (`Report.WorkspaceBytes`). Either way their words count as spill words, and in the frame as frame bytes (§10).
- An address may be passed to a C callee that does not keep it, or returned, except from a `ContextGoManaged` function (below); it dangles once the function returns. Stores emit no write barrier, so an area must not hold Go pointers. `nyanjit.StackData[T]` accepts only pointer-free `T` and exposes an area as a `Data` view, with bounds-checked `Index`.
- Lowering checks the target rules: `Bits` must be the pointer width, `Align` at most 2,048, the alignment a goroutine stack move keeps, otherwise `ErrBackendLimit`. Slots are 8-byte aligned (4 on 386, whose frames are 4-byte aligned); an area aligned above that takes the slots its alignment's slack needs, up to `Align` minus the slot alignment more bytes, and `OpStackAddress` rounds its address up at run time. A stack move shifts the frame by a multiple of 2,048, so the address computed again after a move points at the same bytes.
- **Pointer stores.** In every context, an `OpStorePointer` (§4.11) whose address or value is derived from a stack address (below) makes the function invalid (`ErrInvalidFunction`): areas hold no Go pointers and the collector never scans them.
- **Go-managed functions.** A `ContextGoManaged` function, with calls or without, never returns a stack-derived value (below), not even through `ResultParts`: it would dangle once the function returns, and the Go caller could take it for a pointer. Lowering (both tiers) returns `ErrUnsupported`.
- **Go-managed functions that call.** A call can move the goroutine stack. The areas' contents move with the frame, but the frame has no pointer map, so an address it kept across the call, in a register, a spill, a home or memory, would still point into the old stack. In a `ContextGoManaged` function with areas and an `OpCallC`, `OpCallGo` or `OpSyscall`, lowering (both tiers) checks the provenance of every value and returns `ErrUnsupported` unless:
  - no stack-derived value is live across a call, on any path of the control-flow graph (a loop's back edge included); the function computes `OpStackAddress` again after the call instead;
  - a stack-derived value is used only as the address of a load, store, vector access, atomic or prefetch, an operand of an arithmetic operation, `OpSelect`, `OpCompare` or a branch predicate, a switch selector, a label argument, or an argument (`Args[1:]`) of `OpCallC` at the pointer width (below). Storing it as a value, setting it in a Var (or using it as an initial value or a scope capture), exporting it from a scope, passing it to `OpCallGo` or to a system call, using it as an `OpCallC` target, and passing a narrower value derived from it to `OpCallC` are rejected.
  - Provenance has three states. A value is *stack* if it is an `OpStackAddress`, a stack value plus or minus a clean one (`OpAdd`, `OpSub`, `OpAddScaled` with a clean or scale-1 index), a truncating `OpCastUnsigned` of one, a stack value masked (`OpAnd`) by a constant that clears only bits below 2,048 and keeps every bit from 2,048 up (an address rounded down to an alignment of at most 2,048, such as `address & ^63`: a move adds a multiple d of 2,048, and `(a + d) & m = (a & m) + d`), or an `OpSelect` or label parameter all of whose inputs are stack. It is *maybe* if a `Select` or label parameter mixes stack and other values, or any other operation (a widening cast, a product, a shift, a clean value minus a stack one) has a stack or maybe operand. Results of loads, atomics, calls and comparisons are clean, and so is a stack value masked (`OpAnd`) by a constant with no bit at or above 16, such as an alignment test `address & 15`: a goroutine stack moves by a multiple of its size, at least 2 KiB, so those low bits never change. The difference of two stack values is clean: an offset between two addresses of the frame, which may live across calls and index an area afterwards. Every other mix, such as a stack address minus a heap address or a maybe value minus a stack one, stays tainted.
  - **C calls with stack-derived arguments.** The C callee never sees the goroutine stack, which a Go callback could move under it. Such a call (both tiers, on every target with Go-managed calls) copies the function's stack areas into a buffer and passes each *stack* argument translated into the buffer, and each *maybe* argument translated if it lies within the areas (from the first area's start to the last one's end, inclusive) and as it is otherwise, so that a `Select` that picked a heap pointer passes it unchanged. Clean arguments pass as they are. The buffer keeps every address's offset modulo the areas' largest `Align`, and at least 16, so an aligned area stays aligned, and so does an address the program rounds up to 16 at run time. When the callee returns, the buffer is copied back over the areas, wherever the stack has moved meanwhile. So:
    - the address a C callee receives is valid only for the duration of that call. An object whose address a callee keeps across calls must live in heap or C memory;
    - the callee reads the areas' contents as they were at the call, and its writes through the address reach the function's areas only when the call returns. Until then the frame keeps the contents of the call: a Go callback sees the callee's writes only through the address the callee hands it, which is the copy, and an address kept from an earlier call points into a recycled buffer, not into the areas;
    - each such call copies the areas twice, at a cost in proportion to their size, and needs a call record in the frame (three 8-byte words plus one per argument), which counts toward the managed-frame limit. A call whose arguments are all clean takes the plain gateway at no extra cost. A hardened function (`compile.Func.Harden`) takes a fresh buffer for every call; the others reuse pooled buffers, which are cleared when they return to the pool.
  - Go-managed functions without calls, and other contexts, keep the rules above, apart from the return rule and the pointer-store rule.

### 4.6 Calls and system calls

| Opcode | Operands | Semantics |
|---|---|---|
| `OpCallC` | `Args[0]` = native code address; `Args[1:]` = arguments; optional `Effect`; optional `Signature` | Calls through the platform C ABI and returns the integer result register, or the FP result register for a float result. |
| `OpCallGo` | `Args[0]` = Go function code pointer; `Args[1:]`; optional `Effect`; optional `Signature` | Calls a Go function through the Go register ABI (ABI0 stack slots on 386), and returns its first result word. |
| `OpCallResult` | `A` = the call; `Imm` = result index, 1 or more; `Bits` | Result word `Imm` of the `OpCallC` or `OpCallGo` `A`, whose `Signature` lists it. Every further result of a call has one, directly after the call in index order (the call is result 0), in its block; it is kept even when unused. A narrow integer result is its low bits, zero-extended; a `WordFloat` one its bit pattern. |
| `OpSyscall` | `Args[0]` = system call number; up to 6 more `Args` | Makes a raw Linux system call and returns its result, with errors as negative values. A result of 8, 16 or 32 bits is zero-extended (see Results and stacks). |

Call addresses must be valid for the target. A call address is native (§3.1) or
a fixed 64 bits; on 386 a call uses the low 32 bits of a 64-bit address. Native
arguments take one register or stack word on every target; 64-bit arguments
take two stack words on 386.

**Arguments.**
- Call arguments are scalars of at most 64 bits, or native.
- For C calls, 8- and 16-bit `WordUnsigned` values are zero-extended. 32-bit values are extended as the psABI says: loong64 and riscv64 sign-extend them, including unsigned ones. Narrow `WordSigned` values are sign-extended where the psABI has the caller do it (§1.1).
- On 386, a 64-bit argument takes two stack words.
- Go calls and Go-ABI entries on 386 pack adjacent arguments narrower than 32 bits into one stack word, as ABI0 does, in the baseline engine; the SSA pipeline, which places one argument per stack word, returns `ErrBackendLimit` for them (and for several result words on 386), so `TierOptimized` takes them through the engine.
- An `OpSyscall` on 386 is `INT 0x80`: it passes the low 32 bits of the number and of each argument (EAX, then EBX, ECX, EDX, ESI, EDI and EBP), and its 64-bit result (`Bits` 0 or 64) is EAX sign-extended, so `-errno` reads as on the 64-bit targets.

**Results and stacks.** A call's `Bits` is its result word's width: the Builder's `CallC` and `CallGo` emit 64-bit results (`Bits == 0`), and `Call` the width of the signature's result word. An integer result of 8, 16 or 32 bits, of a call or a system call, is the low `Bits` bits of the result, zero-extended (§3), whatever its kind and whatever the callee left above them. Calls need a platform stack (`abi.StackPlatform`).

**Callable Go targets.** In `ContextGoManaged`, `OpCallGo` must select from a finite set of constants or symbols, through native-width casts, `OpSelect`, or scalar Vars. The proof includes every Var initializer and assignment, including unreachable or later assignments. `Bind` checks every candidate entry: an ordinary Go function, or the exact entry of a bound Go-ABI `ContextGoManaged` `Code` (an `EntryAddress`, or a member of the same `execution.BindGroup`, by its name), which checks the goroutine stack itself. Parameters, loads, arithmetic, label parameters, interior PCs and other generated entries cannot supply callable targets. See the [trust model](../README.md#safety--trust-model).

**Split prologues.** Every `ContextGoManaged` function begins with Go's split prologue at both tiers: at SP delta zero it compares its frame with `g.stackguard0` (`machine.OpStackCheck`) and, when the goroutine stack cannot hold the frame and Go's 800-byte nosplit allowance below it, branches to an out-of-line slow path that stores its register arguments to the caller's spill area in Go's layout (each at its natural size and alignment, in order; 386 passes none in registers), calls `runtime.morestack_noctxt` (`machine.OpMoreStack`), loads them again and restarts at the entry. The registered frame is `goregister.Frame.Splittable`, so its size is bounded only by `StackPolicy.BytesAvailable`, the spill words and a 1 MiB sanity bound, and recursion through `OpCallGo` grows the goroutine stack as Go code does. The protocol is verified for Go 1.26 and 1.27 only. Built with another Go release (or with the `nyanjit_no_split_prologue` build tag), Go-managed functions keep their behaviour without it: no stack check, frames limited to 640 bytes (240 on 386, a `*LimitError` from `Template`), and generated entries rejected as `OpCallGo` targets; `execution.BindGroup` then returns `ErrInvalidCodeOptions`, naming the member and saying why. Bind checks that each call's `Signature` (or the one derived for a call without one) equals a generated target's entry Signature, word by word, kinds and widths included, and refuses a generated target whose `WordPointer` parameter is live across a call (below), which a generated caller cannot root.

**Go pointers.** A `ContextGoManaged` function's frame has no pointer map, and nothing roots a Go pointer only it holds. Lowering (both tiers) therefore treats a value as pointer-bound when it is a `WordPointer` result of an `OpCallGo` (the call or an `OpCallResult`), or flows from one through `OpSelect`, label parameters, Vars, casts, `OpAdd`, `OpSub` and `OpAddScaled`, or reaches a `WordPointer` word of an `OpCallGo` argument or of a return through `OpSelect`, label parameters, Vars and casts; constants are never pointer-bound. It returns `ErrUnsupported`, naming the value, when a pointer-bound value is live across any call or system call, stored by a plain store (`OpStorePointer` stores Go pointers), set in a Var or exported from a scope in a function that calls, passed to `OpCallC`, a system call or a tail call, or passed or returned at a word that is not a `WordPointer`. A pointer obtained and returned or passed on with no call in between is safe: no collection runs while generated code holds it, except at an async-safe point (§7.1), where the collector scans the registers and the frame conservatively, and the caller's frame has the maps. `WordPointer` entry parameters, and what flows from them, are rooted by the caller (`Code.Func`'s wrapper, `execution.Words`) and exempt; one that is live across a call makes Bind refuse the entry as a generated `OpCallGo` target.

**Signatures and float passing.** A call's `Signature` (`*abi.Signature`, §1.1; `Builder.Call`) describes its boundary. Nil passes every argument as a `WordUnsigned` word at its width and returns one `WordUnsigned` word of the call's `Bits`, which is what `CallC` and `CallGo` emit. A `WordFloat` word travels in a floating point register. The IR stays untyped: a float word is the IEEE bit pattern, and lowering converts at the boundary to the target's representation (riscv64 NaN-boxes binary32; ppc64le holds it in double format). The entry's `Program.Signature` describes the generated function's own parameters and results the same way. `Imm` is 0.
- Validation requires one word per argument of the argument's width, at most 32 result words of which the first has the call's `Bits`, an `OpCallResult` for each further one (above), at most one result word or a 128-bit integer's two halves on `OpCallC`, and no `WordPointer` on `OpCallC`. With no result word the call's value is unspecified, and validation rejects a use of it. Other opcodes, `OpSyscall` included, take no `Signature`. Lowering applies the result limits of §1.1; a Go-managed C call goes through the gateway, which returns one word, so its 128-bit result is `ErrBackendLimit`.
- Integer and float arguments take their own register sequences, except that a ppc64le C float argument skips its positional GPR. On 386 every argument stays in stack words; only a C result changes, arriving in x87 `ST(0)`.
- **386 x87:** `FLD` turns a signaling NaN into a quiet NaN, so a 386 C float result (of a call, or of a C entry) is the one exception to bit-exact float passing, in line with "NaN payloads are target-dependent".
- The 386 C call boundary inherits the thread's x87 precision. Go sets 53-bit precision on 386. A C library routine that assumes extended precision can compute a different result in that environment. For example, the i386 glibc software `fma` can lose low bits on cancellation. If a callee requires extended precision, arrange for it in a C wrapper that restores the incoming environment before returning.
- A signature describes a prototyped callee. For a variadic C callee, amd64 sets `AL` to the number of XMM argument registers used, so variadic `double`s passed as `WordFloat` words are correct there. On riscv64 and loong64 a variadic `double` travels in integer registers: pass it as a `WordUnsigned` word. ppc64le passes variadic floats in both register files; pass them as `WordUnsigned` words there too.
- At most 8 arguments may be `WordFloat` words, within the target's argument count (§10); no argument is passed on the stack except on 386.
- A Go-managed C call with float passing goes through a generated adapter, so it takes one argument fewer than an integer one.

**`Effect`.** An `abi.CallEffect` replaces the conservative effect the ABI would otherwise assume. It may narrow the clobbered registers and the memory effects, and it must include every transitive callee's effects.
- Validation requires a `FunctionCall` effect for the call's ABI, naming an architecture, with no number register, describing each result word the call has, and clobbering each result register (an FP one for a float result). An effect whose `Signature` lists words must list the call's signature (derived when the call has none); an effect without one fits only a call without `WordFloat` words and of one result word.
- Lowering rejects an effect that differs from the selected target's convention; `Builder.CallWithEffect` takes the call's convention and signature from it.
- An effect may also widen the clobbers to registers the C convention preserves; a C-ABI function then saves and restores them in its frame, at both tiers. Lowering returns `ErrInvalidFunction`, naming the call and the register, for an effect that clobbers a register a call may not change, at every tier and in every context: the stack pointer, the thread and global pointers, g, the frame pointer and the registers lowering reserves (amd64 RSP, RBP and R14; 386 ESP and EBP; arm64 SP, X28 and X29; riscv64 X2, X3, X4, X8, X9 and X27; loong64 R2, R3, R22, R23, R29 and R30; ppc64le R1, R13, R29, R30 and R31). To call a C function that clobbers g, the frame pointer or a register lowering reserves, wrap it with `foreign.Wrap`, which generates a wrapper that saves and restores the preserved registers its effect declares clobbered, and call the wrapper with the conventional effect.
- `OpSyscall` takes no `Effect`.

**Argument limits.** Argument counts are limited per target (§10).

**Tail calls.** `TermTailCall` (§5.1) ends a block with a C call whose result is the function's result. The callee may also return nothing (a C `void` function): the function's result is then unspecified, as an `OpCallC` value without a result word is, so a front end uses such a tail call only where the function's callers ignore its result (a `void` function calling a `void` function). Lowering accepts it only for a `Func` with the C ABI in `ContextForeign` or `ContextExternal`, and returns `ErrUnsupported` otherwise: in a Go-ABI or Go-managed function the callee would run on the goroutine stack outside the C gateway, in place of a frame the Go runtime unwinds. Its arguments must fit in argument registers; on 386 the callee's argument words must not exceed the entry's own, which it reuses. The interpreter runs it as `OpCallC` followed by a return.

### 4.7 Vectors and masks

Every vector operation is valid on every target. Native lowering happens on amd64 and 386 (SSE2), arm64 (NEON), loong64 (LSX), ppc64le (VSX) and WebAssembly (SIMD128). The SSA pipeline lowers vectors natively only in straight-line programs without Vars, on amd64, 386, arm64 and loong64. The baseline engine lowers fewer operations natively, on arm64, amd64, loong64 and ppc64le, but also in programs with control flow and Vars: a vector of whole 128-bit pieces stays native across blocks, in label parameters and in Vars. `compile.TierBaseline` uses the engine; `compile.TierOptimized` uses it for programs with control flow or Vars, and for every program on ppc64le, when it has a native piece. On WebAssembly, at both tiers, 128-bit pieces stay `v128` values across blocks, in label parameters and in Vars, as in the baseline engine; SIMD128 has every operation of the tables below natively except the 8-bit lane multiply, the 64-bit lane minimum and maximum, float conversions other than between `i32x4` and `f32x4`, narrowing from 64-bit lanes, and shifts by a vector of counts, which are scalarized. Lowering processes the vector in 128-bit chunks, so wider vectors are split.

The operations of the second vector batch (`OpVReinterpret`, float lanes, `OpVFCompare`, `OpVMaskVector`, mask `OpSelect`, `OpVNarrow*` and the integer minimum and maximum) are lowered lane by lane on every target, except on WebAssembly (as above) and in the baseline engine: `OpVReinterpret` costs no instruction there, and on arm64, amd64 and loong64 (with LSX) integer and float compares, mask `OpSelect`, `OpVMaskVector` and `OpVMaskBits` are native when every use of the mask is one of these in the same straight-line code (a mask is then a vector of all-ones or zero lanes). Float lane arithmetic, `OpFSqrt`, `OpFMin`, `OpFMax` and the conversions are native in the engine on arm64, and on amd64 except the conversions of 64-bit lanes and `OpFToUnsigned`. The integer minimum and maximum and `OpVNarrow*` are native in the engine on arm64, and on amd64 for the lane widths SSE2 has. Scalar `OpFMin`, `OpFMax` and the minimum and maximum are expanded to compares and selects, except `OpFMin` and `OpFMax` on WebAssembly, whose `min` and `max` are the same operations.

Everything else is scalarized lane by lane with the same results: riscv64, vectors whose width is not a multiple of 128 bits across blocks, masks across blocks, Streams (except on WebAssembly), and operations a target has no native form for. `abi.Report` lists how each vector operation was lowered.

**Lane order.** Lane 0 is at the lowest address. Within a lane, bytes follow the instruction's byte order.

| Opcode | Operands | Result | Semantics |
|---|---|---|---|
| `OpVLoad` | `A` address | vector `Type` | Loads `Type.Bits()/8` bytes from any alignment, in memory lane order. `ByteOrder` must be native: validation rejects other byte orders on vector memory operations. |
| `OpVStore` | `A` address; `B` of `Type` | none | Stores exactly the vector's bytes, at any alignment. |
| `OpVConst` | `Data` of `Type.Bits()/8` bytes | vector | Lane 0 first, each lane little-endian. |
| `OpVZero` | none | vector | All lanes zero. |
| `OpVSplat` | `A` = `Scalar(LaneBits)` | vector | `A` in every lane. |
| `OpVExtract` | `A` vector; `Imm < Lanes` | `Scalar(LaneBits)` | Lane `Imm`. |
| `OpVInsert` | `A` of `Type`; `B` = `Scalar(LaneBits)`; `Imm < Lanes` | `Type` | `A` with lane `Imm` replaced by `B`. |
| `OpVInsertZero` | as `OpVInsert` | `Type` | Same result as `OpVInsert`. The scalarizer emits it to build a vector up from `OpVZero`, but any vector `A` is valid. |
| `OpAdd`, `OpSub`, `OpMul`, `OpAnd`, `OpOr`, `OpXor` | `A`, `B` of `Type` | `Type` | Lane-wise, modulo 2^LaneBits. |
| `OpShiftLeft`, `OpShiftRight`, `OpShiftRightArithmetic`, `OpRotateLeft`, `OpRotateRight` | `A` of `Type`; `Imm` | `Type` | Lane-wise. Unlike the scalar forms, `Imm` may be `>= LaneBits`: logical shifts then give 0, arithmetic shifts fill with the sign bit, and rotations reduce the count modulo `LaneBits`. |
| `…By` shifts and rotations | `A` of `Type`; `B` a scalar of at most 64 bits, or a vector of `Type` | `Type` | Lane-wise, with the scalar `…By` semantics at `LaneBits`. A scalar `B` counts for every lane, and a vector `B` gives a per-lane count. |
| `OpVCompare` | `A`, `B` of the same vector type; `Imm` = `BranchCondition`; `Bits` = lane width | `Mask(Lanes)` | Lane-wise integer comparison at the lane width. Signed conditions treat each lane as two's complement. |
| `OpVMaskBits` | `A` mask | scalar of `Bits >= Lanes` (at most 64) | Bit i is lane i's boolean; higher bits are zero. |
| `OpMinSigned`, `OpMinUnsigned`, `OpMaxSigned`, `OpMaxUnsigned` | `A`, `B` of `Type` | `Type` | Lane-wise minimum or maximum. |
| `OpFAdd`, `OpFSub`, `OpFMul`, `OpFDiv`, `OpFMin`, `OpFMax` | `A`, `B` of `Type`, 32- or 64-bit lanes | `Type` | Lane-wise, as on scalars. |
| `OpFSqrt` | `A` of `Type`, 32- or 64-bit lanes | `Type` | Lane-wise. |
| `OpFFromSigned`, `OpFFromUnsigned`, `OpFToSigned`, `OpFToUnsigned` | `A` of `Type`, 32- or 64-bit lanes; `Imm` as on scalars | `Type` | Lane-wise between integer and float lanes of the same width. |
| `OpSelect` | `A` = `Mask(Lanes)`; `B`, `C` of `Type` | `Type` | Lane i of `B` where mask lane i is true, else of `C`. |
| `OpVFCompare` | `A`, `B` of the same vector type with 32- or 64-bit lanes; `Imm` = `FloatCondition`; `Bits` = lane width | `Mask(Lanes)` | Lane-wise IEEE 754 comparison, as `OpFCompare`. |
| `OpVMaskVector` | `A` = `Mask(Lanes)` | vector of `Lanes` lanes | All ones in lane i where mask lane i is true, else zero. |
| `OpVReinterpret` | `A` a vector of `Type.Bits()` bits | `Type` | The same bytes in memory lane order, viewed as `Type`. |
| `OpVNarrowSigned`, `OpVNarrowUnsigned` | `A`, `B` = `Vec(L, 2w)`, `w` 8, 16 or 32 | `Vec(2L, w)` | `A`'s lanes, then `B`'s, each read as a signed integer and saturated to the signed or unsigned `w`-bit range. |
| `OpIntrinsic` with `intrinsic.RCPPS` or `intrinsic.RSQRTPS` | One entry in `Args`, type `Vec(4,32)` or `Vec(8,32)` | Same vector | [Packed reciprocal or reciprocal square root estimate](intrinsics.md#packed-estimates-and-register-clears). |
| `OpIntrinsic` with `intrinsic.VCarrylessMul(left, right)` | Two `Args` of `Type` with 64-bit lanes and an even lane count | `Type` | For each 128-bit chunk, multiply the selected lanes as polynomials over GF(2), without reduction. Each selector is 0 or 1. Store the low word followed by the high word. |
| `OpVShuffle` | `A`, `B` of `Type`; `Data` = one index byte per lane, each `< 2·Lanes` | `Type` | Lane i is lane `Data[i]` of the concatenation `A‖B`: indices from `Lanes` on select from `B`. A broadcast is a shuffle with every index equal (and `A` = `B`). |
| `OpVExtendUnsigned`, `OpVExtendSigned` | `A` = `Vec(L, w)` with `w` ≤ 32 and `Imm` 0; or `A` = `Vec(2L, w)` with `Imm` 0 or 1 | `Vec(L, 2w)`, at most 512 bits; `Bits` = `2w` | Each lane of `A` (or of its low half, `Imm` 0, or high half, `Imm` 1) zero- or sign-extended to `2w` bits. |

Native shuffles and extends work per 128-bit chunk too. A shuffle chunk whose lanes come from at most two input chunks is one target sequence; SSE2 has no general byte shuffle (no SSSE3 `PSHUFB` in the baseline), so 8- and 16-bit shuffles it cannot express with `PSHUFD`, `PSHUFLW`/`PSHUFHW` and `PUNPCK*` are built lane by lane. A widening extend is native when its input is at least 128 bits wide.

Only `OpVCompare` and `OpVFCompare` create masks, and masks have no memory form. They can pass through label parameters and Vars, `OpSelect` selects lanes by one, `OpVMaskVector` turns one into a vector, and `OpVMaskBits` turns one into a scalar.

### 4.8 Variables and scope markers

| Opcode | Operands | Semantics |
|---|---|---|
| `OpGet` | `Variable`; `Imm` = part (0, or 0/1 for a 128-bit Var); `Bits` = lane width of the Var's type | Reads a snapshot of the Var's current value (§8). |
| `OpSet` | `Variable`; `Imm` = part; `A` of the Var's type | Replaces the stored value. It produces no value. |
| `OpScopeEnter` | `Imm` = scope ID; `Args` = the scope's captured values | Enters a scope (§7). It produces no value, and its `Type` and `Bits` must be zero. |
| `OpScopeLeave` | `Imm` = scope ID | Leaves the innermost scope. It produces no value. |

These four opcodes need a scoped program, one with at least one Var or `ScopeExit`.

### 4.9 Checkpoints

A checkpoint is a `setjmp`/`longjmp`-style resume point. `OpCheckpoint` or `OpCheckpointStart` fills a *resume record*, and a later `TermResume` (§5.1) of the record transfers control to it.

| Opcode | Operands | Result | Semantics |
|---|---|---|---|
| `OpCheckpoint` | `A` = record address; `B` = key | scalar `w`, the native width | Fills the record and returns 0. After a later `TermResume` of the record, it returns a second time, with the Resume's value. |
| `OpCheckpointStart` | `Args` = record address, stack top, entry address, key; `Bits` and `Type` zero | none | Fills the record so that a `TermResume` of it calls the C function at the entry address on a fresh stack that starts below the stack top, with the Resume's value as its one argument. |

`TermResume` takes `Args` = record address, value, key. The Builders spell these `Checkpoint(record, key)`, `CheckpointStart(record, stackTop, entry, key)` and `Resume(record, value, key)`, and `ProgramBuilder.Resume(block, record, value, key)`.

**Operands.** Every operand is a scalar of the target's pointer width, and all operands of one operation, and an `OpCheckpoint`'s result, share that width. Validation requires one width: native (§3.1), which lowering resolves, or a fixed 32 or 64 bits, which lowering checks against the target: a fixed width other than the target's pointer width returns an error wrapping `ErrBackendLimit`, as for frame values (§4.10). The Builders require native operands, the width of `ParamNative` and `ConstNative` values, so a program they build lowers for every target.

**Returns twice.** `OpCheckpoint` returns 0 when it executes. Each `TermResume` of its record makes it return again, with the Resume's value delivered verbatim: a value of 0 returns 0, unlike C's `longjmp`, which turns 0 into 1. The program tells the two returns apart itself, for example by never resuming with 0.

**The key.** Every checkpoint operation takes a key, and the key is mandatory. It is a per-process secret that the program supplies, and it is never a compile-time constant: validation rejects a key whose defining instruction is an `OpConst`, a number or a symbol address. Load it from memory at run time instead: a load from a constant address is fine. A `TermResume` must pass the key the record was filled with, or it traps: `BRK` (`SIGTRAP`) on arm64, `UD2` (`SIGILL`) on amd64 and 386, `EBREAK` (`SIGTRAP`) on riscv64, `BREAK` (`SIGTRAP`) on loong64 and `TRAP` (`SIGTRAP`) on ppc64le. The key keeps a corrupted or forged record from becoming a jump to an arbitrary address.

**The record** is three native words, 24 bytes on the 64-bit targets and 12 on 386, aligned to a word. It may live anywhere the program can write: a stack area, a heap object or global memory. Its contents are nyanjit's (a scrambled PC, a scrambled stack pointer and a check word) and change between versions; the program must not read or write it except through these operations.

**Where it is supported.** The baseline engine lowers checkpoints on every target, at both tiers, in functions with the C ABI in `ContextForeign` or `ContextExternal` that have a stack (`abi.StackPlatform`), hardened or not. Elsewhere `compile.Lower` and `compile.Stream` return an error wrapping `ErrUnsupported`. A program with a checkpoint operation never takes the SSA pipeline: at `TierOptimized` the engine lowers it, scalarizing any vector operations, and its errors are final; `compile.Emitter`, which builds on the SSA pipeline, refuses one. The IR interpreter (`instrument/irinterp`) rejects them with its `ErrUnsupported`.

**What a checkpointing function costs.** A function with an `OpCheckpoint` saves every callee-saved register of the C convention in its prologue and restores them in its epilogues (on ppc64le also CR2-CR4, V20-V31 and VRSAVE, as glibc's `setjmp` does), since a `TermResume` reaches it without the epilogues of the frames it skips; it keeps no Var or constant pinned to a register; it has a frame (on arm64 with the AAPCS64 frame record); each `OpCheckpoint` acts as a call that clobbers every register, so the values live across it wait in stack slots, which no other value reuses. A hardened function has a speculation barrier at each `OpCheckpoint`'s second return.

**The contract the program keeps.** A `TermResume` is valid only while:
- the frame of the function that executed the `OpCheckpoint` is live: that function has not returned, and no tail call has replaced its frame;
- it runs on the thread that filled the record;
- the transfer crosses no Go frames, no `Code.Call` gateway, no cgo or system-stack transition and no signal frame, unless the program has already left them.

Vars set after an `OpCheckpoint` have unspecified values after it returns a second time. The entry of an `OpCheckpointStart` is a C function of one native-width argument that never returns. Breaking the contract is undefined behavior, as for an invalid address.

**Unwinding.** `Unit.FrameTable` ([frame tables](frame-tables.md)) describes a checkpointing function like any other; its rows are `Undefined` from the instruction of a `TermResume` that moves the stack pointer to the resumed stack (or that zeroes a frame pointer or link register the frame did not save) through the jump, and an `OpCheckpoint`'s second return runs with the frame state of its first.

### 4.10 Frame values

The frame values read where the running function was called from. Neither takes an operand.

| Opcode | Operands | Result | Semantics |
|---|---|---|---|
| `OpReturnAddress` | none | scalar `w`, the native width | The address the function returns to. |
| `OpFrameAddress` | none | scalar `w`, the native width | The canonical frame address (DWARF's CFA): the stack pointer at the function's call site just before the call instruction. |

The Builders spell these `ReturnAddress()` and `FrameAddress()`; a program appends `ir.Instruction{Op: ir.OpReturnAddress, Bits: ir.NativeWidth}` (§3.1), or a fixed 64 bits (32 on 386). Validation requires native, 32 or 64 bits, and lowering a fixed width equal to the target's pointer width, as for checkpoints (§4.9). Both are pure and touch no memory: lowering drops an unused one and may compute one again, and every evaluation in one call of the function gives the same value.

**Per target.** The frame address is the stack pointer at the function's entry on arm64, riscv64, loong64 and ppc64le, and the entry stack pointer plus one word on amd64 and 386, whose call pushed the return address, which is the word just below the frame address there. On the link-register targets, a function that calls saves the link register in its prologue and `OpReturnAddress` reads the saved copy, so the value is right after any call: at `[SP+8]` in the AAPCS64 frame record and at `[SP]` in Go's layout on arm64, at the bottom of the frame on riscv64 and loong64, and in the ELFv2 LR save word of the caller's frame, 16 bytes above the frame address, on ppc64le. A function without a frame reads the link register itself.

The frame address is the CFA that `Unit.FrameTable` describes ([frame tables](frame-tables.md)).

**Where they are supported.** The baseline engine lowers both on every target, at both tiers; as with checkpoints, a program with one never takes the SSA pipeline, and `compile.Emitter` and the IR interpreter refuse them.

- `OpReturnAddress` lowers in every ABI and context. In a function entered through the `Code.Call` gateway it points into the gateway, and in Go-ABI code it is a Go return PC.
- `OpFrameAddress` lowers where checkpoints do: in functions with the C ABI in `ContextForeign` or `ContextExternal` that have a stack (`abi.StackPlatform`), hardened or not, since a goroutine stack moves. Elsewhere `compile.Lower` and `compile.Stream` return an error wrapping `ErrUnsupported`.

### 4.11 Pointer stores

| Opcode | Operands | Semantics |
|---|---|---|
| `OpStorePointer` | `A` = address, 32 or 64 bits; `B` of 64 bits; `Bits` = 0 or 64, `Type` zero; native byte order | Stores `B`, a Go pointer or nil, at `A` with Go's write barrier. It defines no value. |

`OpStorePointer` stores a Go pointer into Go heap memory as compiled Go code does (`cmd/compile/internal/ssa/writebarrier.go`): when the runtime's flag `runtime.writeBarrier` is set, while the garbage collector marks, it reserves two slots of the write-barrier buffer with `runtime.gcWriteBarrier2`, writes `B` to the first and the old value at `A` (loaded after the call) to the second, and then stores `B`. Ordinary stores (§4.5) emit no barrier. The Builders spell it `StorePointer(address, value)`.

- **Operands.** `A` must be 8-byte aligned and writable; `B` is nil or a pointer to a live Go object, as Go's own stores require. The old value at `A` is read, so it must be nil or such a pointer too. A Go interface is two pointer words, both stored with `OpStorePointer` (types built with `reflect` live in the GC heap); a string or slice barriers only its data pointer.
- **Where it is supported.** Validation accepts it everywhere. Lowering exists only in builds with the `nyanjit_go_write_barrier` tag on linux/amd64 and linux/arm64, without `nyanjit_no_goregister`, with a Go release whose barrier protocol nyanjit has verified (Go 1.26 and 1.27), for amd64 and arm64 targets, in Go-ABI functions of `ContextNative` or `ContextGoManaged` with `abi.StackPlatform`. Both the baseline engine and the SSA pipeline lower it, so it follows the usual tier rules, and `compile.Emitter` fragments may contain it. Elsewhere `compile.Lower`, `compile.Stream` and `compile.Emitter` return an error wrapping `ErrUnsupported`. The IR interpreter performs it as a Go pointer store.
- **Code.** The fast path materializes the flag's address (a symbol the Template links, or with the SSA pipeline the address itself in native code), loads its first 32-bit word, branches on it and stores. The slow path, out of line after the function's epilogue, saves every register the barrier call may clobber that holds a value (on arm64 X25, X27 and the FP and SIMD registers; on amd64 the XMM registers), calls `gcWriteBarrier2`, fills the two slots, restores the registers and jumps back to the store. No GC safe point lies between the flag's load and the store. A function with `OpStorePointer` has a frame; in `ContextNative`, which has no stack check, its stack use is limited to 464 bytes on arm64 and 576 on amd64 (§10), while a `ContextGoManaged` function's split prologue leaves Go's nosplit allowance below its frame for the barrier.

### 4.12 Hints

| Opcode | Operands | Semantics |
|---|---|---|
| `OpHint` | `Imm` = `HintSpinPause` (1) or `HintNop` (2); `Bits` and `Type` zero | Emits the target's instruction for the hint. It produces no value and reads and writes no register, flag or memory the program can observe. |

- `HintSpinPause` marks one poll of a spin-wait loop. Each target emits its spin-loop hint ([backend-parity](backend-parity.md#hints)). The hint may delay the thread for a short, unspecified time and release shared core resources to sibling hardware threads, or it may do nothing. It orders no memory, so the loop must still read the polled word with an atomic load (or order it with a fence).
- `HintNop` is the target's canonical no-operation instruction.
- A hint is ordered (§8). It is never removed, runs once each time control reaches it, and keeps its place among the other ordered instructions. Pure instructions may be evaluated on either side of it. It is not a call: it clobbers no register and expires no Data view.
- Other values of `Imm` are invalid.

### 4.13 Faulting accesses

A *faulting access* is a load, store or atomic operation whose fault the program handles itself: when it faults, the program's own signal handler resumes the function at a handler block instead of letting the fault kill the process. The access ends its segment with a `TermAccess` (§5.1), whose `To` edge is taken when the access completes and whose `Other` edge, the *fault edge*, is taken when it faults. Lowering records where each access lies and where its fault edge starts in the unit's fault table (`compile.Unit.FaultTable`); nyanjit installs no signal handler. [Fault tables](fault-tables.md) gives the table, the handler's contract and the reference handler.

| Opcode | Operands | Result | Semantics |
|---|---|---|---|
| `OpFaultAddress` | none | scalar `w`, the native width | The native word the signal handler that resumed the function placed in the fault table's `AddressRegister`: by contract the fault address, `siginfo`'s `si_addr`. |

**The access.** The last instruction of a `TermAccess` segment is `OpLoad8`, `OpLoad16`, `OpLoad32`, `OpLoad64`, `OpStore8`, `OpStore16`, `OpStore32`, `OpStore64`, `OpVLoad` or `OpVStore`, with any byte order and alignment its opcode accepts, or an atomic operation (§4.5): `OpAtomicLoad`, `OpAtomicStore`, `OpAtomicAdd`, `OpAtomicAnd`, `OpAtomicOr`, `OpAtomicXor`, `OpAtomicSwap` or `OpAtomicCompareSwap`, at any width and in any memory order it takes. `OpFence` and `OpStorePointer` cannot end one. The Builders spell it `OnFault(handler)` right after the access, which ends the block there and continues in a fresh block; `ProgramBuilder.Access(from, next, nextArgs, onFault, faultArgs)` ends a block with one.

**The fault edge leaves before the access.** On the fault edge the access's value does not exist, so `OtherArgs` cannot pass it and only `To`'s block and the blocks it dominates may use it (§6). Several accesses may share a handler; values defined before an access are usable in the handler where the access's block dominates it, as for any edge.

**What the handler sees.**

- Every value live into the handler block (used there or passed in `OtherArgs`) and every Var has its value at the access: Sets before the access happened, Sets after it did not.
- A faulting load wrote nothing the program can see.
- A faulting store wrote nothing when the access lies in one page. A store that crosses into an inaccessible page, a vector store, and a store a target splits (an unaligned 16- or 32-bit store on riscv64 without `Aligned`, a 64-bit store on 386) may have written any of its bytes that lie in accessible memory; all other memory is unchanged. This is what the architectures permit for such stores in hardware.
- A faulting atomic operation wrote nothing. A read-modify-write or compare-and-swap may have read the memory before its store faulted (a load-reserved/store-conditional loop on memory that is readable but not writable); its value does not exist on the fault edge either way. On such memory a compare-and-swap whose comparison fails faults on amd64 and 386, whose locked compare-exchange always writes; elsewhere it may complete without a store and return the old value, as without `OnFault`.
- `OpFaultAddress` returns what the resuming handler wrote into `AddressRegister`; the contract asks for `si_addr` unchanged, at the kernel's precision. A byte or halfword read-modify-write or compare-and-swap on riscv64 and loong64 accesses its aligned 32-bit word, whose address the kernel may report instead.

`OpFaultAddress` must be the first instruction of its block after any `OpLabelParam`, in a block that only fault edges enter. Its width is native, 32 or 64 bits, and lowering requires the target's pointer width (`ErrBackendLimit` otherwise), as for frame values (§4.10).

**Ordering.** The access is an ordered instruction like any load or store (§8): nothing after it in program order executes before it faults, and lowering never moves, merges or drops it, even when its value is unused. An atomic access keeps its memory order; when it faults, the barrier its order puts before the access may have executed, and none after it has.

**Where they are supported.** The baseline engine lowers faulting accesses on every target, at both tiers, in every context but `ContextGoManaged`, hardened or not; a Go-managed function returns an error wrapping `ErrUnsupported`. As with checkpoints (§4.9), a program with one never takes the SSA pipeline and `compile.Emitter` refuses it. A vector access is supported where lowering keeps it one native 128-bit instruction (arm64, amd64, loong64, ppc64le); an access that lowering would split into several (no native vectors on 386 and riscv64, a `TierBaseline` Stream, which scalarizes vectors lane by lane, or the allocation-check build) returns an error wrapping `ErrUnsupported`. No access lies in an async-safe range (§7.1), which only `ContextGoManaged` functions have. The IR interpreter (`instrument/irinterp`) asks `Options.Fault` before each such access whether it faults.

## 5. Blocks and control flow

### 5.1 Structure

`Control` describes labeled control flow:

| Field | Meaning |
|---|---|
| `Labels` | One entry per label, each `true`. |
| `LabelScopes` | The scope each label belongs to. |
| `Params` | Each label's parameter count. |
| `ParamBits` | Each label's parameter widths, of 8, 16, 32 or 64; `len(ParamBits[l]) == Params[l]`. |
| `ParamTypes` | Optional, but either empty or present for every label. Full parameter types, including vectors and masks. Each must agree with `ParamBits`, which holds 64 for a mask. |
| `Steps` | The program's layout, in order. |

Each `ControlStep` is either a label or a segment.

**A label step** (`IsLabel`) binds `Label` at the current position. Its other fields must be zero or empty, except `To` and `Other`, which may be `-1`.

**A segment step** covers instructions `[Start, End)` and scope exits `[LeaveStart, LeaveEnd)`, then ends with a terminator:
- Segments are contiguous: the first starts at 0, each starts where the previous ended, and together they cover every instruction and every `ScopeExit`.
- A segment lists exactly the exits whose leave, the instruction at `Position - 1`, lies in `[Start, End)`, whether or not that instruction is an `OpScopeLeave`.
- Every segment follows at least one label step, and several labels may precede the same segment. Such labels name one block, so they must declare the same parameters.
- Every label is bound exactly once.

**Terminators:**

| `Term` | Fields used | Meaning |
|---|---|---|
| `TermJump` | `To`, `Args` | Continue at label `To`, passing `Args`. |
| `TermBranch` | `Predicate`, `Values`, `Result`, `To`/`Args`, `Other`/`OtherArgs` | If the predicate holds, continue at `To` with `Args`; otherwise at `Other` with `OtherArgs`. |
| `TermReturn` | `Result`, optional `ResultParts` | Return the scalar value `Result`, or the values `ResultParts` (2 to 32 scalars of at most 64 bits, `ResultParts[0] == Result`): a 128-bit result's `[low, high]` halves, or a Go-ABI function's results (§1.1). In a function without a result (its `Signature` lists empty `Results`, §1.1) return no value: `Result` is `-1` and `ResultParts` empty, and only there. |
| `TermTailCall` | `Args` | Call the native address `Args[0]` with `Args[1:]` through the C ABI, as `OpCallC` does, and return the callee's integer result as the function's own, an unspecified value when the callee returns nothing (§4.6); the callee reuses the caller's frame. `Args[0]` is a 32- or 64-bit scalar and each argument a scalar of at most 64 bits. `Result` is ignored. A program with a tail call returns scalars, never `ResultParts`; in a function without a result (§1.1) the callee's result is ignored. On WebAssembly, whose `return_call` needs the callee's results to be the caller's, such a tail call to a callee that returns a value lowers as a `call` (or `call_indirect`) whose results are dropped, then a `return`: it is no tail call there, and the callee does not reuse the frame. A tail call whose callee's results match the caller's stays a `return_call`. |
| `TermSwitch` | `Selector`, `Cases`, `To`, `Args` | Continue at `Cases[Selector]` when `Selector` is below `len(Cases)`, and at `To` otherwise; every edge passes `Args`. |
| `TermResume` | `Args` | Resume the record at `Args[0]` with the value `Args[1]` and the key `Args[2]` (§4.9): its `OpCheckpoint` returns again, or its `OpCheckpointStart` entry is called. It never falls through. `Args` holds exactly these three native-width scalars, the key is not an `OpConst`, and `Result` is 0 or -1. |
| `TermAccess` | `To`/`Args`, `Other`/`OtherArgs` | The segment's last instruction is a load, a store or an atomic operation other than `OpFence` (§4.13). Continue at `To` with `Args` when it completes, and at `Other` with `OtherArgs` when it faults and the program's signal handler resumes the function at its fault target. The fault edge leaves before the access. `To`'s block has no other incoming edge and is not the entry, `To` differs from `Other`, `Predicate` and `Values` are empty, and `Result` is 0 or -1. |

Fields a terminator doesn't use must be empty. This also applies to a single unlabeled return segment that becomes a straight-line program. Unused label fields must be 0 or -1. `Result` is ignored on jumps. Every return of a program returns as many values.

**Switch.** `TermSwitch` is a dense, bounded table, like Wasm's `br_table`; there are no label addresses or computed jumps. `Selector` is a step value (§6), a scalar of at most 64 bits, compared unsigned on its zero-extended register image, so a narrow selector needs no extension. `Cases` holds at least one label, and labels may repeat; an empty switch is a `TermJump`. `To` (the default) and every case receive `Args`, so their parameter types must be identical. `Other`, `OtherArgs`, `Predicate`, `Values` and `ResultParts` must be empty, and `Result` 0 or -1. Other terminators leave `Selector` 0 and `Cases` empty. Each case counts as one predicate node (§5.3). Lowering coalesces runs of equal targets, sends selectors at or above `len(Cases)` to the default with one comparison, and picks the case with a binary search on the run bounds. By default both the baseline engine and the SSA pipeline use a jump table instead when there are at least 8 runs and they start at least 40% of the cases the selector's width can reach (on 386, for selectors of at most 32 bits): one entry per reachable case, holes included, and the default last. The table's index is clamped to `len(Cases)` without a branch, so even a mispredicted bounds check reads an entry of the table, and the last entry is the default. The table follows the indirect jump in the code; it is data, never executed, and no asynchronous preemption point. Hardened functions (`compile.Func.Harden`) always use compare trees, so their code has no indirect jump. On arm64 and ppc64le the engine also keeps a tree when no allocatable register is free at the switch for the table's temporary, or for its index when the selector is not in a register.

Two independent `compile.Func` settings control switch lowering. A value below -1 is invalid for either setting.

- `MinJumpTableRanges` replaces the minimum of eight runs with a positive threshold. Zero keeps eight and -1 disables jump tables. Density, selector width and register requirements still apply.
- A positive `MinValueTableCases` lets the baseline engine at either tier try a data lookup first. Zero and -1 leave it off. Count indices the selector can reach, including repeated labels and holes, excluding the extra default entry. For example, seven reachable indices targeting A, A, default, B, C, D, E count as seven cases and six runs.

The lookup applies to a simple entry switch with no edge arguments and only single, same-width integer constant returns (8, 16, 32 or 64 bits). The selector must fit in one general register. The engine keeps the entry computation, clamps the unsigned index to the default slot and loads the result from a read-only table in the code. The report records a memory read. This requires readable code pages. An ordinary symbolic address in the entry can coexist with the lookup. An entry call, an external function that embeds the math table, or an arm with effects or computation keeps normal switch lowering. The SSA pipeline uses the jump-table setting alone. Hardened code keeps comparison trees regardless of either setting.


**Fallthrough.** The IR has no implicit fallthrough: every edge names its label. Step order is the code layout, and the emitter drops a jump to the next block. The Builder's implicit edges, `Bind` after open code and the false edge of `Branch`, become explicit steps. A Builder `Branch(p, a)` followed directly by `Jump(c)` becomes one `TermBranch` step with `To == a` and `Other == c`.

### 5.2 Blocks and label parameters

**Blocks.** A block is a segment together with the label steps that precede it. The entry block is the first segment, and the first step's label is the entry label. Edges come from `TermJump` (`To`), `TermBranch` and `TermAccess` (`To` and `Other`) and `TermSwitch` (`To` and each of `Cases`); `TermReturn`, `TermTailCall` and `TermResume` have none.

**Label parameters** are SSA block parameters. A label with `Params[l] > 0` receives, along every incoming edge, exactly `Params[l]` arguments. Each argument's type must equal the parameter's type: `ParamTypes[l][i]`, or `Scalar(ParamBits[l][i])`. Inside the block, `OpLabelParam` with `Imm == i` reads parameter `i`. Its type must equal the parameter's type, and for a mask parameter `Bits` is 64. Phis map directly onto label parameters.

Label parameters belong to raw IR (`ProgramBuilder`, or a `Program` filled in directly) and to lowering, which adds them to carry cross-block values (§6). The Builder's labels take no parameters; its only parameterized label is the private in-bounds continuation of `IndexedAddress` and `Data.Index`, which receives the checked base and index on its one edge so that a hardened bounds check can clamp the index.

Two rules apply:
- The entry label takes no parameters.
- A block with parameters needs at least one incoming edge, to any of its labels.
- In a function with entry parameters (any `OpParam`), no edge enters the entry block: its `OpParam`s read the arguments as passed. A loop that starts at the top of the function needs its own header label after the entry block.

**Scope boundaries.** When the program has Vars, every edge's target label must belong to the scope active at the end of the jumping segment (`LabelScopes[l] == ScopeAt(step.End)`), so a branch can't cross a scope boundary. Programs without Vars don't check `LabelScopes`.

### 5.3 Predicates

`Predicate` is a `*PredicateExpr` tree, or a DAG, since subtrees may be shared:

| Kind | Meaning |
|---|---|
| `PredicateCompare` | `Value <Condition> Other` when `WithValue`, else `Value <Condition> Immediate`. |
| `PredicateAnd`, `PredicateOr` | Short-circuit conjunction or disjunction of `Left` and `Right`. |
| `PredicateNot` | Negation of `Left`. `Right` must be nil. |

`Condition` is a `BranchCondition`:

| Kind of comparison | Conditions |
|---|---|
| Equality | `BranchEqual`, `BranchNotEqual` |
| Signed | `BranchLess`, `BranchGreaterEqual`, `BranchLessEqual`, `BranchGreater` |
| Unsigned | `BranchBelow`, `BranchAboveEqual`, `BranchBelowEqual`, `BranchAbove` |

**Operands.** Comparison operands must be scalars of at most 64 bits, and `Other` must have the same type as `Value`. Every operand of a comparison (`Value`, `Other`, `Anchor`) must be listed in the step's `Values`. `HasAnchor`/`Anchor` names the arithmetic value whose flags the comparison mirrors (for example, the carry of an `OpAdd`), so a target may reuse those flags. It doesn't change the result. `Builder.Carry` anchors an unsigned `Below`/`AboveEqual` comparison; `Builder.Overflow` anchors `IsNegative((a^s)&(b^s))` for a sum `s = a+b`, `IsNegative((a^b)&(a^s))` for a difference and `MulHighSigned(a,b) != p>>(w−1)` for a product `p` (narrower than 64 bits, `0 − (p >> (w−1))` with a logical shift). A target reuses the anchor's overflow flag (`machine.BranchOverflow`) only after checking that shape against the anchor's operands.

**Comparison width.** Comparisons read the operands' register image: narrow values zero-extended, compared at the target's register width (64 bits, or 32 on 386, where 64-bit values are compared as pairs, and on WebAssembly, whose native width is 32 bits: an operand of up to 32 bits is compared as an i32, a 64-bit one as an i64). A signed condition on an operand narrower than 64 bits therefore depends on the target. Sign-extend such operands to 64 bits (`OpSignExtend` with `Bits == 0`) or to native width (`Bits == NativeWidth`, which fills the register on every target) first; `Builder.Compare` and `CompareImmediate` extend to native width, so on 386 a 32-bit operand stays one register. Unsigned and equality conditions on zero-extended narrow values agree everywhere.

**Immediates.** `Immediate` is used as its 64-bit two's-complement pattern. Keep immediates within the operand's range: for equality and unsigned conditions on an operand narrower than 64 bits, validation rejects an immediate outside `[0, 2^w−1]`; the Builder turns unsigned immediates above 4095 on narrow operands into constants. Any immediate is accepted: when a target cannot encode it in a compare, lowering loads it into a free register (or, if none is free, stages the comparison's operands through the stack).

**Values.** `Builder.PredicateValue(p, w)` turns a predicate into a 0/1 value of `w` bits: each comparison node becomes an `OpCompare` at its operands' width, `And`/`Or` become `OpAnd`/`OpOr` and `Not` an `OpXor` with 1. Both sides of a short circuit are evaluated, which is unobservable because comparison leaves are pure (§8). `Builder.CompareValue` emits one `OpCompare`. Selection fuses an `OpSelect` whose condition is a single-use `OpCompare` into the comparison and a flag-reading select (`CMOVcc`, `CSEL`, `isel`) on the targets that have one.

**Size limit.** A predicate's expanded size counts each use of a shared subtree. It is limited to `MaxPredicateNodes` (16,384), both per predicate and summed over all of a program's predicates. Each case of a `TermSwitch` counts as one node, in the switch and in the program's sum. A larger program fails validation with `ErrPredicateLimit`, and compiling it, or building it with a Builder, returns a `compile.LimitError` of kind `LimitPredicateNodes`. Cycles are invalid. Predicate walks use explicit worklists, so depth is unlimited. Lowering expands shared subtrees node by node. The optional [`opt.SharedPredicates`](opt.md) pass can share comparison blocks or simplify a shared predicate to a constant before compilation. Validation precedes every pass, so the expanded-size budget applies to the program as written.

## 6. The dominance rule

Values cross blocks by dominance.

- **Same block.** A value may be used in the block that defines it, after its definition.
- **Other blocks.** A value may be used in any other block that its defining block dominates, provided the value's index is lower than the use's position.
  - A block D dominates a block U when every path from the entry to U passes through D.
  - Because definitions precede uses in instruction order, a front end lays blocks out so that dominators come first. Reverse postorder does this.
- **Unreachable blocks.** Blocks unreachable from the entry are dominated by every block, so they may use any earlier value.
- **Where it applies.** The rule covers every value reference:
  - instruction operands;
  - call and scope `Args`;
  - Var `Initial` values;
  - a step's `Values`, `Args`, `OtherArgs`, `Result`, `ResultParts` and `Selector`;
  - predicate operands;
  - scope `Exports`.
- **Faulting accesses.** The value of the access that ends a `TermAccess` segment (§4.13) is defined on its normal edge only, as if at the start of `To`'s block, which that edge alone enters. It may be used in `To`'s block and in the blocks `To`'s block dominates, never on the fault edge or in the handler, even where the access's block dominates the handler. The access's other values follow the ordinary rule.
- **Merges.** A value defined in one arm of a branch doesn't dominate the merge block. Keep it in a Var, or, in raw IR, pass it as a label argument.
- **Allowed shapes.** Irreducible control flow (loops with several entries) is supported, and so are critical edges: a `TermBranch` whose edges both pass arguments. Block parameters and dominance-scoped values mix freely: a label parameter is itself a value defined in its block.
- **Lowering.** Lowering passes cross-block values through internal label parameters: it computes where each such value is live and appends a parameter for it to every block that needs it. Programs without cross-block uses lower exactly as they did before this rule. In an unreachable block, references to values from other blocks, and the arguments it would pass along its edges, become zero values of the right type; that code never runs. `Unit.RegisterScopes` still reports source value IDs.

`Analysis.Dominates(a, b)` answers the same question for any two instructions (§1).

**Scope expiry.** The Builder makes values defined inside a scope expire at its `Leave` unless they are exported, and rejects later uses. `ir` validation does not enforce expiry. Both `Hidden` and `Exports` must name earlier values. Exports must dominate the leaving segment or be defined earlier in it. Exporting a call whose signature lists no result counts as a use of its unspecified value and is rejected. `Hidden` is descriptive metadata that lowering doesn't use.

## 7. Scopes and variables

### 7.1 Scopes

A `ScopeExit{ID, Parent, Enter, Position, Hidden, Exports, AsyncSafe}` describes one nested scope. Scope 0 is the implicit root.

| Field | Rule |
|---|---|
| `ID` | `> 0` and unique. |
| `Parent` | 0 or an existing scope with a lower `ID`. A child lies within its parent: `parent.Enter <= Enter` and `Position <= parent.Position`. |
| `Enter` | The index of the scope's `OpScopeEnter`, whose `Imm` is `ID`. |
| `Position` | One past the scope's `OpScopeLeave`, whose `Imm` is `ID`. `Enter < Position <= len(Instructions)`. Exits are listed in nondecreasing `Position`. |
| `Hidden` | Values that cease to be visible at the exit. Metadata only; see §6. |
| `Exports` | Values that stay usable after the exit. Lowering materializes them at the leave boundary. |
| `AsyncSafe` | In a `ContextGoManaged` function, lets the Go runtime preempt the scope's code asynchronously; nested scopes inherit it. Lowering makes safe the code of each block that lies wholly inside the scope, except frame entry and exit, write-barrier fast paths and out-of-line paths, and may leave the rest unsafe (see README, Go runtime contract). Ignored in other contexts, so no faulting access (§4.13), which `ContextGoManaged` refuses, is in an async-safe range. A marked scope's `Enter` and `Position - 1` must hold its `OpScopeEnter` and `OpScopeLeave`. |

**Nesting.** `OpScopeEnter`/`OpScopeLeave` pairs must nest properly in instruction order: an enter's scope has the current innermost scope as its parent, a leave closes the innermost scope, and every scope is closed by the end. Leaving a scope belongs to the segment that holds the instruction at `Position - 1` and lists the `ScopeExit`.

**Unmarked scopes.** A `ScopeExit` that is not `AsyncSafe` may have neither marker: no `OpScopeEnter` or `OpScopeLeave` carries its `ID`. Such a scope is never entered, so no Var may have it as its `Region`, though `Analysis.ScopeAt` still reports it. It only carries `Hidden` and `Exports`. Both tiers and every Stream accept it.

**Active scope.** The scope active at position p (`Analysis.ScopeAt`) is the innermost scope with `Enter < p < Position`.

### 7.2 Variables

A `Variable{Type, Scope, Region, Declaration, Initial, Immutable}` is mutable storage for its region's lifetime. Its semantics are those of one home: loops need no merge copies. How a tier stores it is the compiler's choice; the baseline engine, which both tiers use, keeps them in homes, and the SSA pipeline promotes most of them to SSA values.

- **`Type`.** Any valid type. A 128-bit scalar Var has two 64-bit parts.
- **`Region`.** The scope whose lifetime the Var has: the root, or a scope whose `OpScopeEnter` is at its `Enter`. `Declaration` lies inside it.
- **`Initial`.** Required: one value per part, each of the part's type, defined before `Declaration`.
- **Mutable Vars** (`Immutable == false`):
  - `Scope == Region`;
  - the instructions at `Declaration + n` are `OpSet{Variable: v, A: Initial[n], Imm: n}`, executed in the scope `Scope`;
  - the declaration must come before the region's first terminating step. That is the entry-sequence rule: declare Vars before the scope's first `Jump`, `Branch` or `Return`. A jump immediately after the scope's `OpScopeEnter` doesn't count.
- **Immutable Vars** are the captures of a scope:
  - `Region != 0`;
  - `Scope` is the region's parent;
  - `Declaration == Region.Enter`;
  - `Set` is invalid;
  - the `Args` of the region's `OpScopeEnter` are the concatenated `Initial` values of the region's immutable Vars, in Var order. The Builder creates captures when a nested scope uses a value from an earlier block.
- **`OpGet` and `OpSet`** are valid only while the Var's region is entered, at or after `Declaration`, and inside the region's bounds. `Bits` equals the part's lane width, and `Type` is the part's type.

## 8. Effects, ordering and snapshots

**Ordered instructions** execute in instruction order relative to each other. Lowering never removes them, even when their result is unused. They are:

- `OpGet` and `OpSet`;
- `OpScopeEnter` and `OpScopeLeave`;
- every load and store, including `OpVLoad` and `OpVStore`;
- the atomic operations and `OpFence`, even when their result is unused;
- `OpPrefetch`;
- `OpHint`;
- `OpSyscall`, `OpCallC` and `OpCallGo`, and the call of a `TermTailCall`, which follows every ordered instruction of its block;
- `OpCheckpoint` and `OpCheckpointStart`, which write their record, and the transfer of a `TermResume`, which follows every ordered instruction of its block. An `OpCheckpoint` is at least as strong as a call: it reads and writes memory and clobbers every register, and code after it may run again (§4.9).

Loads are ordered too, so a load after a store to the same address sees the store.

**Every other instruction is pure.** A pure instruction is evaluated at some point after its operands and before its first use. Pure instructions whose results are unused are not evaluated. Selection may also:

- duplicate or rematerialize them, for example by reloading constants in later blocks;
- fold them into users: constants into immediates, `OpAddScaled` into addressing modes, and literal comparison operands into predicate immediates;
- contract `FMul`+`FAdd` when `Contract` permits.

On arm64, the shared engine can fold a single-use `OpSignExtend` from 32 to 64 bits into the following `OpAddScaled` when the extended value is the index and the scale is 1, 2, 4, 8 or 16. If the only use of the address is the next integer load, scale 4 with `OpLoad32` or scale 8 with `OpLoad64` can become one instruction, such as `ldr w0, [x0, w1, sxtw #2]`. On the optimized tier, scale 1 with `OpLoad16` can likewise become `ldrh w0, [x0, w1, sxtw]`. The offset is in bytes, and the address must still satisfy the load’s alignment contract. The sign extension applies to the index before scaling. The load keeps its usual result type.

Machine code producers can request these forms with `machine.Instruction.SignedIndex` on `OpScaled` or `OpLoadAddress`. Other targets reject the flag on those two operations. See the [arm64 encoding forms](../backend/target/arm64/FORMS.md).

For defined inputs, these transformations are unobservable except for floating-point status flags and for a callee that changes the floating-point environment. `DivisionUnchecked` requires the caller to exclude its exceptional inputs (§4.2); those inputs may trap. Pure arithmetic is not ordered with respect to calls.

**`CallEffect` memory flags** (`MayReadMemory`, `MayWriteMemory`) describe the callee, for reports and register planning. They don't relax ordering: calls stay ordered with all memory operations.

**Snapshots.** `OpGet` returns a snapshot. It is an ordinary value, and a later `OpSet` does not change it.

## 9. Validation

`Program.Validate`, and through it `Seal` and `SealOwned`, checks everything in this document that is independent of the target:

- field usage;
- widths and types;
- operand references and the dominance rule;
- control structure;
- label parameters and edge arguments;
- predicates;
- scopes and Vars;
- call effects;
- stack areas: each area's size and alignment, their total, and each `OpStackAddress` index and width.
- atomic memory orders, and the address and operand widths of atomics;
- checkpoints: operand counts, one pointer width (native, 32 or 64 bits), and a key that is not an `OpConst` (§4.9).
- frame values: no operands and a native, 32-bit or 64-bit width (§4.10).
- faulting accesses (§4.13): a `TermAccess` segment is nonempty and ends with a plain load or store or an atomic operation (not `OpFence` or `OpStorePointer`); its `OtherArgs` do not pass the access's value; `To`'s block has exactly one incoming edge, differs from `Other`'s and is not the entry; the access's value is used only in blocks `To`'s block dominates; `OpFaultAddress` has a native, 32-bit or 64-bit width, comes first in its block after any `OpLabelParam`, needs `Control`, and only fault edges enter its block, which is not the entry.
- native values (§3.1): where they are accepted, native only with native, shift counts below 32, and `HostPointerBits` of 0, 32 or 64.

**Errors.**
- An invalid program returns an `*ir.ValidationError{Index, Op, Rule}`, which wraps `ErrInvalidProgram`:
  - `Index` is the offending instruction, or -1 when the rule concerns a control step, label, scope or Var;
  - `Op` is that instruction's opcode;
  - `Rule` describes the broken rule. Its wording is not part of the API.
- Predicates above the node budget return an error wrapping `ErrPredicateLimit` instead.

**After validation.** Compiler entry points accept only validated programs. Target-specific rules are checked when lowering, which can return `ErrBackendLimit`, a `compile.LimitError`, `ErrUnsupported` or `ErrCPUUnsupported`. These rules include:

- an `Effect` that must match the target convention, at most 8 `WordFloat` entry parameters and no `WordPointer` result of a C entry;
- FMA availability;
- call and syscall argument limits;
- immediate ranges;
- stack area alignment and address width, and the Go-managed rules on returns and calls (§4.5);
- native widths (§3.1): resolution checks native immediates against 32 bits and `HostPointerBits` against the target; fixed checkpoint, frame-value and `OpFaultAddress` widths must be the target's pointer width (`ErrBackendLimit`);
- faulting accesses (§4.13): `ContextGoManaged` and accesses lowering would split return `ErrUnsupported`.

## 10. Backend limits

Lowering reports numeric limits as `*compile.LimitError{Kind, Needed, Limit, Arch, Detail}`, which wraps `ErrBackendLimit`. `Needed` may be a lower bound, and 0 means unknown, for `Limit` as well.

| Kind | What it counts | What a front end can do |
|---|---|---|
| `LimitSpillWords` | Spill storage in words, including the homes reserved for Vars and parameters and the stack areas. The limit is 4,096 words. | Split the function. Shorten live ranges, for example by ending scopes or recomputing values. Use fewer or smaller Vars. |
| `LimitFrameBytes` | A stack frame's bytes, for example a Go-managed frame above the 1 MiB split-frame bound, stack areas included, the stack of a `ContextNative` function with `OpStorePointer` above 464 bytes on arm64 or 576 on amd64 (§4.11), or an arm64 checkpoint frame. | Reduce spills, outgoing call space and stack areas, or use another context. |
| `LimitPredicateNodes` | A branch predicate's expanded nodes, and a switch's cases (`MaxPredicateNodes`, 16,384 per predicate or switch and per program). | Split the condition across several branches, or compute part of it as a value. Split a large switch into a switch on the high part of the selector and switches on the low part. |
| `LimitBranchRange` | A branch or literal-pool displacement beyond the instruction's reach (arm64 literals; control branches on some targets). | Split the function into smaller ones. |
| `LimitArguments` | Entry parameters, raw-IR label parameters, or an outbound call's arguments. Both tiers report the same counts. | Pass extra values through memory, or split the call. |
| `LimitCrossBlockValues` | The work of carrying values across blocks (§6): one unit per block a value is live into, plus one per edge into that block (a value a switch passes to a successor only because another successor needs it counts one unit). The limit is 8 per instruction of the lowered program plus 65,536. | Keep long-lived state in a Var, or pass fewer values through long chains of blocks. |

The argument counts are:

- **Entry parameters:** at most `abi.MaxArgumentsFor(arch)`, which is 6 on amd64 and 8 elsewhere.
- **C calls:** the same limit as entry parameters, one fewer for a Go-managed C call with float passing. A tail call has the same limit and, on 386, at most as many argument words as the entry's parameters.
- **Float arguments:** at most 8 marked arguments per call or entry, within the counts above.
- **Go calls:** `abi.MaxGoCallArgumentsFor(arch)`, which is 7 on amd64, 9 on 386, arm64 and riscv64, 12 on ppc64le, and 16 on loong64.
- **System calls:** 6 arguments.
- **Label parameters:** up to 4,096 words.

The cross-block values that lowering carries in label parameters and edge arguments (§6) may total at most 8 units per instruction of the lowered program (after Var promotion and switch lowering, which can add instructions) plus 65,536, reported as `LimitCrossBlockValues`. A value live through many blocks costs one unit per block and one per edge into it; a value a switch passes to a successor only because another successor needs it costs one unit.

Limits without a number return `ErrBackendLimit` itself, for example an operation a target can't lower.

**Frames and the stack budget.** A frame and its outgoing call space above `StackPolicy.BytesAvailable` return an error wrapping `ErrStackRequired` that names both, for example "call frame 4160 exceeds the 4000 bytes StackPolicy.BytesAvailable allows", at both tiers. Every target bounds a frame at 1 MiB, and the 4,096 spill words bound a function's spills and stack areas well below that. A frame above 4096 bytes probes the stack as it opens, at both tiers and in every context: it stores at most 4096 bytes below the lowest address it has touched (on riscv64 and loong64 first 2032 bytes below the entry, then every 4064 bytes), down to its bottom, with the stack pointer unchanged, and then moves the stack pointer once. An overflow of a thread stack, or of a `CheckpointStart` stack with a guard (§4.9), therefore faults in a guard of 4 KiB or more instead of writing below it. Frames of 4096 bytes or less have no probes. Bind accepts `ContextForeign` frames up to 1 MiB.
