# amd64 instruction forms

This file lists the `machine.Instruction` forms that the amd64 byte assembler
accepts. For each form it gives the operand constraints and the encoded size.
`backend/target/forms_test.go` assembles every example row.

The table makes these assumptions:

- The assembler is `NewByteAssembler(abi.StackPlatform, 0)`. Spill slots are
  addressed from RSP, and there are no Go argument homes.
- The CPU is the baseline x86-64 profile (SSE2), with no optional ISA
  extensions. With a `WithCPU` profile that has `bmi1`, `bmi2` or `lzcnt`,
  `OpShift` rotates, `OpShiftBy`, `OpMulHigh` and `OpCountZeros` use shorter
  forms. These rows do not cover those forms.
- Each example is assembled alone at PC 0. Branch targets and literal pool
  addresses are absolute PCs, given in `Imm` (branches) or `Disp` (literals).
- `OpCallC` follows the System V AMD64 C ABI. It sets AL to 0 for varargs and
  calls through R11. The byte assembler takes no ABI flavor. Argument and
  result registers come from `Policy`.

Registers are physical ordinals. `Policy.RegisterName` gives their names:
0=RAX, 1=RCX, 2=RDX, 3=RBX, 4=RSP, 5=RBP, 6=RSI, 7=RDI, and 8–15=R8–R15.
Vector and FP registers are `backend.VectorRegister(n)` for XMMn, n 0–15.
Examples write them as `V=A:n,B:m`. A GP operand of 16 or more, and a vector
number of 16 or more, is rejected. XMM0–XMM2 are expansion temporaries, and
allocator homes are XMM3–XMM14. RAX, RCX, RDX and R11 are implicit in some expansions,
as noted in the rows. A width of `Bits=0` means 64 bits wherever the
assembler accepts it. `PhysicalSize` is the authority for the size of any
form not listed here.

## Register views and overlays

GP views at 64, 32, 16 and 8 bits address the corresponding part of
one register. XMM scalar and vector uses are aliased register files. Byte
codes 4-7 are overlaid registers: without REX they address AH/CH/DH/BH,
and with REX they address SPL/BPL/SIL/DIL. Instructions requesting a low
byte select the `gp8rex` view and force REX where needed; they never
silently select a high byte. Size queries consult the same validity data
without constructing names.

## Constants and moves

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpConst` | `A=0 Imm=3` | 5 | `MOV r32, imm32` for values up to 0xFFFFFFFF (zero-extends). |
| `OpConst` | `A=8 Imm=3` | 6 | R8–R15 add a REX prefix. |
| `OpConst` | `A=0 SImm=-1` | 7 | A negative value that fits a sign-extended imm32 uses `MOV r64, simm32`. |
| `OpConst` | `A=9 SImm=-2147483648` | 7 | Lowest sign-extended imm32. |
| `OpConst` | `A=0 Imm=0x123456789` | 10 | Any other value uses `MOV r64, imm64`. |
| `OpConst` | `A=16 Imm=0` | rejected | A must be a GP register (0–15). |
| `OpSymbol` | `A=0 Sym=memcpy` | 10 | `MOV r64, imm64` with a `RelocAMD64Immediate` relocation at the instruction start. Always 10 bytes. |
| `OpSymbol` | `A=12 Sym=memcpy` | 10 | Any GP destination. |
| `OpSymbol` | `A=16 Sym=memcpy` | rejected | A must be a GP register. |
| `OpMove` | `A=0 B=1` | 3 | 64-bit `MOV A, B`. Always has REX.W. |
| `OpMove` | `A=8 B=15` | 3 | Extended registers fit in the same REX byte. |
| `OpMove` | `A=3 B=3` | 0 | A self-move emits nothing. |
| `OpMove` | `V=A:3 B=0` | rejected | GP only. Use `OpFloatMove` or `OpVectorMove` for XMM registers. |

## Integer arithmetic

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBinary` | `A=0 B=0 C=1 Bits=64 Arith=OpAdd` | 3 | Two-address form: `A = B op C`. Arith is OpAdd, OpSub, OpAnd, OpOr, OpXor or OpMul. |
| `OpBinary` | `A=0 B=7 C=6 Bits=64 Arith=OpAdd` | 6 | When A differs from B, a 3-byte `MOV A, B` comes first. A must not alias C unless A is B. |
| `OpBinary` | `A=0 B=0 C=1 Arith=OpSub` | 3 | Bits=0 is the 64-bit form. |
| `OpBinary` | `A=0 B=0 C=1 Bits=32 Arith=OpXor` | 3 | 32-bit form. The result is zero-extended. |
| `OpBinary` | `A=0 B=0 C=1 Bits=16 Arith=OpAnd` | 4 | The 16-bit form adds a 0x66 prefix. Bits above 16 keep their old value. |
| `OpBinary` | `A=0 B=0 C=1 Bits=8 Arith=OpOr` | 3 | 8-bit form, with a REX prefix so SPL–DIL are addressable. Bits above 8 keep their old value. |
| `OpBinary` | `A=0 B=0 C=1 Bits=64 Arith=OpMul` | 4 | `IMUL A, C` (0F AF). Bits 0, 8 and 64 use the 64-bit multiply. |
| `OpBinary` | `A=0 B=0 C=1 Bits=32 Arith=OpMul` | 4 | 32-bit IMUL. |
| `OpBinary` | `A=0 B=0 C=1 Bits=16 Arith=OpMul` | 5 | 16-bit IMUL with a 0x66 prefix. |
| `OpBinary` | `A=0 B=0 C=1 Bits=8 Arith=OpMul` | 4 | No 8-bit IMUL form exists, so this uses the 64-bit multiply. The low 8 bits are correct. |
| `OpBinary` | `A=0 B=0 C=1 Bits=12 Arith=OpAdd` | rejected | Bits must be 0, 8, 16, 32 or 64. |
| `OpBinary` | `A=0 B=0 C=1 Bits=64 Arith=OpShiftLeft` | rejected | Shifts use `OpShift` or `OpShiftBy`. |
| `OpBinary` | `A=0 B=7 C=6 Bits=64 Arith=OpAdd PreserveFlags` | 4 | `LEA A, [B + C]` leaves flags alone. Only OpAdd at 32 or 64 bits. RSP is never the index, and an RBP or R13 base is avoided when the other operand allows. |
| `OpBinary` | `A=0 B=5 C=13 Bits=32 Arith=OpAdd PreserveFlags` | 5 | 32-bit `LEA`, zero-extended. RBP and R13 together need a zero disp8. |
| `OpBinary` | `A=0 B=4 C=4 Bits=64 Arith=OpAdd PreserveFlags` | rejected | RSP cannot be both base and index. |
| `OpBinary` | `A=0 B=1 C=2 Bits=64 Arith=OpSub PreserveFlags` | rejected | No flag-preserving form for other operations. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=64 Arith=OpAdd Imm=1` | 4 | `op A, simm8` (0x83) when the immediate fits a signed 8-bit value. Arith is OpAdd, OpSub, OpAnd, OpOr or OpXor. |
| `OpBinaryImmediate` | `A=0 B=1 Bits=64 Arith=OpAdd Imm=1` | 7 | When A differs from B, a 3-byte `MOV A, B` comes first. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=64 Arith=OpAnd Imm=0x7fffffff` | 7 | `op A, imm32` (0x81). For 64 bits the immediate must fit a sign-extended imm32. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=32 Arith=OpXor Imm=0xffffffff` | 7 | Below 64 bits, values up to 0xFFFFFFFF (or a sign-extended imm32) are accepted. The 32-bit result zero-extends. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=8 Arith=OpSub SImm=-1` | 4 | Bits 8 and 16 use the 32-bit operation. Bits above the width are not normalized. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=64 Arith=OpOr Imm=0x80000000` | rejected | A 64-bit immediate outside the signed imm32 range is rejected. |
| `OpBinaryImmediate` | `A=0 B=0 Arith=OpAdd Imm=1` | rejected | Bits must be 8, 16, 32 or 64. Bits=0 is not accepted here. |
| `OpBinaryImmediate` | `A=0 B=0 Bits=64 Arith=OpMul Imm=3` | rejected | OpMul has no immediate form. |
| `OpBinaryImmediate` | `A=0 B=1 Bits=64 Arith=OpAdd Imm=1 PreserveFlags` | 4 | `LEA A, [B + Imm]` leaves flags alone. OpAdd and OpSub only. |
| `OpBinaryImmediate` | `A=0 B=1 Bits=32 Arith=OpSub Imm=0x1000 PreserveFlags` | 6 | `LEA A32, [B - Imm]` with disp32. Bits 8, 16 and 32 use the 32-bit form, as the flag-writing form does. |
| `OpBinaryImmediate` | `A=0 B=1 Bits=64 Arith=OpSub SImm=-2147483648 PreserveFlags` | rejected | The negated immediate must fit a signed 32-bit displacement. |
| `OpInc` | `A=0 B=0` | 3 | 64-bit `INC A`. CF is preserved. |
| `OpInc` | `A=0 B=1` | 6 | When A differs from B, a 3-byte `MOV A, B` comes first. |
| `OpInc` | `A=16 B=16` | rejected | GP only. |
| `OpInc` | `A=0 B=1 PreserveFlags` | 4 | `LEA A, [B + 1]` leaves flags alone. |
| `OpInc` | `A=0 B=0 PreserveFlags` | 4 | Also valid when A is B, but one byte longer than `INC`. |
| `OpDec` | `A=8 B=8` | 3 | 64-bit `DEC A`. CF is preserved. |
| `OpDec` | `A=0 B=1` | 6 | When A differs from B, a 3-byte `MOV A, B` comes first. |
| `OpDec` | `A=1 B=12 PreserveFlags` | 5 | `LEA A, [B - 1]`. An RSP or R12 base needs a SIB byte. |
| `OpBinaryCarry` | `A=0 B=0 C=1` | unsupported | Canonicalized to 32-bit `OpWordCarry`, which amd64 rejects. Use 64-bit `OpWordCarry`. |
| `OpWordCarry` | `A=0 B=0 C=1 D=2 Bits=64 Arith=OpAdd Carry=0` | 8 | `A = B ± C ± carry`. Carry=0 or 1: `BT D, 0` loads the carry from bit 0 of D, then `ADC`/`SBB`. Bits must be 64. |
| `OpWordCarry` | `A=0 B=0 C=1 D=2 Bits=64 Arith=OpSub Carry=1` | 8 | `SBB` with the borrow taken from bit 0 of D. |
| `OpWordCarry` | `A=0 B=3 C=1 D=2 E=6 Bits=64 Arith=OpAdd Carry=2` | 12 | Carry=2 recomputes the carry from `D + E` (or `D - E`) in R11, then `MOV A, B` and `ADC`. R11 is clobbered. |
| `OpWordCarry` | `A=0 B=0 C=1 Bits=64 Arith=OpSub Carry=3` | 3 | Carry=3 uses CF from the preceding flag writer. A must not alias C unless A is B. |
| `OpWordCarry` | `A=0 B=0 C=1 Bits=32 Arith=OpAdd Carry=3` | rejected | Only Bits=64 is accepted. |
| `OpWordCarry` | `A=0 B=0 C=1 Bits=64 Arith=OpMul Carry=3` | rejected | Arith must be OpAdd or OpSub. |
| `OpCarryBit` | `A=0 B=1 C=2 Bits=64 Arith=OpAdd Carry=2` | 15 | A = carry out of `B + C` (or borrow of `B - C`), computed in R11, then `MOV A32, 0` and `SETB`. R11 is clobbered. |
| `OpCarryBit` | `A=8 B=11 C=2 Bits=64 Arith=OpAdd Carry=0` | 13 | Any mode other than 3 recomputes from B and C. The copy to R11 is skipped when B is R11. |
| `OpCarryBit` | `A=0 Bits=64 Arith=OpSub Carry=3` | 9 | Carry=3 materializes the current CF. |
| `OpCarryBit` | `A=0 B=1 C=2 Bits=32 Arith=OpAdd Carry=2` | rejected | Only Bits=64 is accepted. |
| `OpMulHigh` | `A=2 B=0 C=1 Bits=64` | 3 | 64-bit: `MUL C` with B in RAX, and A taken from RDX. RAX and RDX are clobbered. |
| `OpMulHigh` | `A=3 B=6 C=1 Bits=64` | 9 | Adds `MOV RAX, B` and `MOV A, RDX`. C must not be RAX unless B is RAX. |
| `OpMulHigh` | `A=0 B=0 C=1 Bits=32` | 8 | Bits 8, 16 and 32 use 64-bit `IMUL` and then `SHR A, Bits`. B and C must be zero-extended. A must not alias C unless A is B. |
| `OpMulHigh` | `A=3 B=6 C=7 Bits=16` | 11 | Narrow form with a leading `MOV A, B`. |
| `OpMulHigh` | `A=0 B=0 C=1 Bits=12` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpMulHighSigned` | `A=2 B=0 C=1 Bits=64` | 3 | 64-bit: one-operand `IMUL C` with B in RAX, and A taken from RDX. RAX and RDX are clobbered. |
| `OpMulHighSigned` | `A=3 B=6 C=1 Bits=64` | 9 | Adds `MOV RAX, B` and `MOV A, RDX`. |
| `OpMulHighSigned` | `A=3 B=6 C=0 Bits=64` | rejected | C must not be RAX unless B is RAX. |
| `OpMulHighSigned` | `A=3 B=6 C=1 Bits=32` | 14 | Bits 8, 16 and 32: `MOVSX`/`MOVSXD` C into R11, then B into A, 64-bit `IMUL A, R11` and `SHR A, Bits`. Any operand may alias. Clobbers R11. |
| `OpMulHighSigned` | `A=3 B=6 C=1 Bits=16` | 20 | 8 and 16 bits end with `MOVZX` of the high half. |
| `OpMulHighSigned` | `A=3 B=11 C=1 Bits=32` | rejected | B must not be R11, which C's extension writes first. |
| `OpMulHighSigned` | `A=0 B=0 C=1 Bits=12` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpMulWide` | `A=1` | rejected | 386 only: `machine.Visit` returns `ErrUnsupportedOperation`. Use `OpMulHigh`. |
| `OpMulAdd` | `A=0 B=1 C=2 D=3` | unsupported | No fused multiply-add for integers (`Policy.CanMulAdd` is false). |
| `OpAndNot` | `A=0 B=1 C=2 Bits=64` | unsupported | Not implemented. Lowering uses NOT and AND. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpTrailingZeros` | 14 | Baseline: `BSF`, `MOV R11D, Bits` and `CMOVZ A, R11`. A zero input yields Bits. R11 is clobbered. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpLeadingZeros` | 21 | Baseline: `BSR`, `XOR A, Bits-1`, `TEST B, B`, `MOV R11D, Bits` and `CMOVZ`. A must not alias B. B must be zero-extended from Bits. |
| `OpCountZeros` | `A=0 B=1 Bits=32 Arith=OpLeadingZeros` | 21 | Bits 8, 16 and 32 differ from 64 only in the immediates. |
| `OpCountZeros` | `A=8 B=9 Bits=16 Arith=OpTrailingZeros` | 14 | Extended registers use the REX byte that is already present. |
| `OpCountZeros` | `A=0 B=1 Bits=12 Arith=OpLeadingZeros` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpAdd` | rejected | Arith must be OpLeadingZeros or OpTrailingZeros. |
| `OpOnesCount` | `CPU=popcnt A=0 B=1 Bits=64` | 5 | `POPCNT RAX, RCX` (F3 REX.W 0F B8 /r). Needs `popcnt` in the `WithCPU` profile. Writes ZF (set when B is zero) and clears CF, OF, SF, AF and PF. |
| `OpOnesCount` | `CPU=popcnt A=0 B=1 Bits=32` | 4 | `POPCNT EAX, ECX`. Bits 8 and 16 use the same 32-bit form, so B must be zero-extended from Bits. |
| `OpOnesCount` | `CPU=popcnt A=8 B=9 Bits=16` | 5 | R8–R15 add REX. |
| `OpOnesCount` | `A=0 B=1 Bits=64` | rejected | Without `popcnt` (x86-64-v1); compile counts inline instead. |
| `OpOnesCount` | `CPU=popcnt A=0 B=1 Bits=12` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpDivide` | `A=1 B=6 C=7 Bits=64 Arith=OpDiv Imm=0` | 20 | `A = B / C`. Arith is OpDiv, OpDivSigned, OpRem or OpRemSigned; Imm is the `op.DivisionSemantics`. `DIV C` with B in RAX and RDX cleared; the quotient comes from RAX and the remainder from RDX. RAX and RDX are clobbered, and C must be neither. A checked semantics (Imm 0 or 1) first tests C and branches to the zero-divisor result: 0 for DivisionZero, all ones for DivisionAllOnes, B for a remainder. A may alias B or C. |
| `OpDivide` | `A=1 B=6 C=7 Bits=64 Arith=OpDivSigned Imm=1` | 39 | Signed 32- and 64-bit forms also branch on C = -1, where `IDIV` would trap on MIN: the quotient is `NEG B` (MIN stays MIN) and the remainder is 0. `CQO` sign-extends RAX into RDX. |
| `OpDivide` | `A=6 B=6 C=7 Bits=32 Arith=OpRemSigned Imm=0` | 20 | 32-bit form with `CDQ`; the result is zero-extended. A zero divisor leaves A = B in place. |
| `OpDivide` | `A=9 B=6 C=7 Bits=8 Arith=OpDivSigned Imm=1` | 28 | Bits 8 and 16 divide in 32 bits. Signed: `MOVSX EAX, B`, `MOVSX R11D, C`, `CDQ`, `IDIV R11D` and `MOVZX A, AL` (AX, or DL/DX for a remainder). R11 is clobbered too. MIN / -1 cannot overflow at 32 bits, so there is no -1 branch. B and C must be zero-extended from Bits, and so is A. |
| `OpDivide` | `A=9 B=6 C=7 Bits=16 Arith=OpRem Imm=2` | 9 | DivisionUnchecked emits the bare division, which raises #DE (SIGFPE) on a zero divisor or signed MIN / -1. |
| `OpDivide` | `A=3 B=0 C=1 Bits=64 Arith=OpDiv Imm=2` | 8 | B in RAX needs no move. |
| `OpDivide` | `A=1 B=6 C=2 Bits=64 Arith=OpDiv Imm=0` | rejected | C must not be RAX or RDX. |
| `OpDivide` | `A=1 B=6 C=7 Bits=12 Arith=OpDiv Imm=0` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpDivide` | `A=1 B=6 C=7 Bits=64 Arith=OpDiv Imm=3` | rejected | Imm must be a defined `op.DivisionSemantics`. |
| `OpDivide` | `A=1 B=6 C=7 Bits=64 Arith=OpMul Imm=0` | rejected | |

## Extension and shifts

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpNarrow` | `A=0 B=1 Imm=8` | 4 | Zero-extends the low Imm bits: `MOVZX r32, r8` (with REX). Imm is the source width. |
| `OpNarrow` | `A=0 B=1 Imm=16` | 4 | `MOVZX r32, r16`. |
| `OpNarrow` | `A=0 B=0 Imm=32` | 3 | `MOV r32, r32`. Clears the upper half even when A is B. |
| `OpNarrow` | `A=0 B=1 Imm=64` | 3 | A plain 64-bit move. |
| `OpNarrow` | `A=0 B=0 Imm=64` | 0 | Emits nothing. |
| `OpNarrow` | `A=0 B=1 Imm=12` | rejected | Imm must be 8, 16, 32 or 64. |
| `OpNarrow` | `A=0 B=1 Imm=256` | rejected | Imm above 255 is rejected by `machine.Visit`. |
| `OpNarrow` | `A=0 B=1 Imm=8 Disp=4` | rejected | No bit-field extract: Disp must be 0. |
| `OpSignExtend` | `A=0 B=1 Imm=8` | 4 | `MOVSX r64, r8`. Imm is the source width. |
| `OpSignExtend` | `A=8 B=9 Imm=16` | 4 | `MOVSX r64, r16`. |
| `OpSignExtend` | `A=0 B=1 Imm=32` | 3 | `MOVSXD r64, r32`. |
| `OpSignExtend` | `A=0 B=1 Imm=64` | 3 | A plain move. A self-move is 0 bytes. |
| `OpSignExtend` | `A=0 B=1 Imm=0` | rejected | Imm must be 8, 16, 32 or 64. |
| `OpSignExtend` | `A=0 B=1 Bits=32 Imm=8` | 4 | `MOVSX r32, r8`: Bits 32 sign-extends to 32 bits and zeroes bits 32-63 of A. Imm is 8 or 16. |
| `OpSignExtend` | `A=8 B=9 Bits=32 Imm=16` | 4 | `MOVSX r32, r16`. |
| `OpSignExtend` | `A=0 B=1 Bits=32 Imm=32` | rejected | Bits 32 takes an Imm of 8 or 16. |
| `OpSignExtend` | `A=0 B=1 Bits=16 Imm=8` | rejected | Bits is 0, 32 or 64. |
| `OpShift` | `A=0 B=0 Bits=64 Imm=3 Arith=OpShiftLeft` | 4 | Immediate shift (C1 /n ib). Imm is the count and must be below Bits. Arith is OpShiftLeft, OpShiftRight, OpShiftRightArithmetic, OpRotateLeft or OpRotateRight. |
| `OpShift` | `A=0 B=1 Bits=64 Imm=3 Arith=OpShiftRight` | 7 | When A differs from B, a 3-byte `MOV A, B` comes first. |
| `OpShift` | `A=0 B=0 Bits=16 Imm=3 Arith=OpShiftRightArithmetic` | 5 | The 16-bit form adds a 0x66 prefix. Bits 8 and 16 act on the low register part only. |
| `OpShift` | `A=0 B=0 Bits=8 Imm=7 Arith=OpRotateLeft` | 4 | The 8-bit form uses C0 /n ib with REX. |
| `OpShift` | `A=0 B=0 Bits=32 Imm=0 Arith=OpRotateRight` | 4 | A count of 0 is still encoded. The 32-bit form zero-extends. |
| `OpShift` | `A=0 B=0 Bits=32 Imm=32 Arith=OpShiftLeft` | rejected | Imm must be below Bits. |
| `OpShift` | `A=0 B=0 Imm=3 Arith=OpShiftLeft` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpShift` | `A=0 B=0 Bits=64 Imm=3 Arith=OpAdd` | rejected | Arith must be a shift or rotate. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=64 Arith=OpShiftLeft` | 17 | `A = B shift C`. C is copied to RCX. Shifts use a 64-bit `SHL/SHR/SAR A, CL`, then `CMP RCX, Bits` and `CMOVAE` from R11, so that a count of Bits or more gives 0 (or the sign fill). RCX and R11 are clobbered. A must not be RCX. |
| `OpShiftBy` | `A=0 B=2 C=3 Bits=32 Arith=OpShiftRight` | 26 | Adds `MOV RCX, C`, `MOV A, B`, and a final `MOV A32, A32` for the zero extension. B must be zero-extended. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=64 Arith=OpShiftRightArithmetic` | 18 | R11 receives the sign fill (`MOV R11, A` and `SAR R11, 63`). |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=8 Arith=OpShiftRightArithmetic` | 26 | Narrow arithmetic shifts sign-extend first and zero-extend the result. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=64 Arith=OpRotateRight` | 3 | Rotates use the hardware count mask (`ROR A, CL`). RCX is clobbered, but R11 is not. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=32 Arith=OpRotateLeft` | 6 | A 32-bit rotate is followed by `MOV A32, A32`. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=16 Arith=OpRotateRight` | 8 | A 16-bit rotate (0x66) is followed by `MOVZX`. |
| `OpShiftBy` | `A=0 B=0 C=1 Bits=64 Arith=OpAdd` | rejected | Arith must be a shift or rotate. |
| `OpShiftBy` | `A=0 B=0 C=1 Arith=OpShiftLeft` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpShiftByModulo` | `A=0 B=0 C=1 Bits=64 Arith=OpShiftLeft` | 3 | `A = B shift C` modulo Bits. C is copied to RCX and `SHL/SHR/SAR A, CL` takes it modulo 64 (the 32-bit form modulo 32). No R11. Writes the flags unless the count is 0. |
| `OpShiftByModulo` | `A=0 B=2 C=3 Bits=32 Arith=OpShiftRight` | 8 | Adds `MOV RCX, C` and `MOV A, B`; the 32-bit shift zero-extends. B must be zero-extended. |
| `OpShiftByModulo` | `A=0 B=0 C=1 Bits=8 Arith=OpShiftRightArithmetic` | 13 | Below 32, `AND ECX, Bits-1` masks the count; arithmetic shifts sign-extend first, and shifts other than a logical right one zero-extend the result. |
| `OpShiftByModulo` | `A=0 B=0 C=1 Bits=64 Arith=OpRotateRight` | rejected | Arith must be a shift. |

## Bit-field insert

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=4 Disp=4 Bits=32` | unsupported | No bit-field insert instruction; compile keeps the And/Or. |

## Selection

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSelect` | `A=0 B=1 C=2 D=0` | 7 | `A = B != 0 ? C : D`, built from `TEST B, B` and `CMOVNE A, C`. Writes flags. |
| `OpSelect` | `A=0 B=1 C=2 D=3` | 10 | When A differs from D, a 3-byte `MOV A, D` comes first. A must not alias B or C unless A is D. |
| `OpSelect` | `A=8 B=9 C=10 D=11` | 10 | Extended registers add no bytes. |
| `OpSelect` | `A=0 B=1 C=2 D=16` | rejected | GP only. |
| `OpSelectFlags` | `A=0 C=1 D=2 Cond=Less` | 7 | `A = flags satisfy Cond ? C : D`: `MOV A, D` (which keeps the flags) and `CMOVcc A, C`, both 64-bit. Cond is an integer condition, Sign or NotSign. Reads flags and writes none. |
| `OpSelectFlags` | `A=0 C=1 D=0 Cond=Below` | 4 | When A is D, only the `CMOVcc`. |
| `OpSelectFlags` | `A=0 C=0 D=2 Cond=Equal` | 4 | When A is C, `CMOVcc` of D on the negated condition (`CMOVNE A, D`). |
| `OpSelectFlags` | `A=8 C=9 D=10 Cond=Sign` | 7 | Extended registers fit in the same REX byte. |
| `OpSelectFlags` | `A=0 C=1 D=2 Cond=NotOverflow` | 7 | `CMOVNO`; Overflow is `CMOVO`. |
| `OpSelectFlags` | `A=0 C=1 D=2 Cond=Carry` | rejected | The Carry, NotCarry, Carry32 and NotCarry32 conditions are not encoded. |
| `OpSelectFlags` | `A=0 C=1 D=16 Cond=Less` | rejected | GP only. |

## Memory

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLoad64` | `A=0 B=1` | 3 | `MOV A, [B]`. |
| `OpLoad64` | `A=0 B=4` | 4 | A base of RSP or R12 needs a SIB byte. |
| `OpLoad64` | `A=0 B=13` | 4 | A base of RBP or R13 needs a zero disp8. |
| `OpLoad64` | `A=8 B=9` | 3 | Extended registers fit in the same REX byte. |
| `OpLoad64` | `A=0 B=1 BigEndian` | rejected | Only native (little-endian) order is supported. |
| `OpLoad64` | `A=0 B=16` | rejected | GP only. |
| `OpStore64` | `A=1 B=0` | 3 | `MOV [A], B`. A is the address and B is the value. |
| `OpStore64` | `A=12 B=0` | 4 | R12 base adds a SIB byte. |
| `OpStore64` | `A=5 B=0` | 4 | RBP base adds a zero disp8. |
| `OpLoad8` | `A=0 B=1` | 4 | `MOVZX A, byte [B]`. Zero-extends to 64 bits. |
| `OpLoad8` | `A=0 B=12` | 5 | RSP/R12 bases add a SIB byte, and RBP/R13 bases add a disp8. |
| `OpLoad8` | `A=0 B=1 BigEndian` | 4 | Byte order does not apply to a single byte. |
| `OpStore8` | `A=1 B=6` | 3 | `MOV byte [A], B8`. A REX prefix is always present, so SPL–DIL are addressable. |
| `OpStore8` | `A=5 B=0` | 4 | RBP base adds a zero disp8. |
| `OpLoad16` | `A=0 B=1` | 3 | `MOVZX A32, word [B]`. Zero-extends. There is no REX when both registers are below 8. |
| `OpLoad16` | `A=8 B=1` | 4 | An extended register adds REX. |
| `OpLoad16` | `A=0 B=13` | 5 | R13 base: REX plus a zero disp8. |
| `OpLoad16` | `A=0 B=1 BigEndian` | rejected | Only native order is supported. |
| `OpStore16` | `A=1 B=0` | 3 | `MOV word [A], B16` (0x66 prefix). A is the address and B is the value. |
| `OpStore16` | `A=12 B=0` | 5 | R12 base: REX plus SIB. |
| `OpLoad32` | `A=0 B=1` | 2 | `MOV A32, [B]`. Zero-extends. |
| `OpLoad32` | `A=0 B=5` | 3 | RBP base adds a zero disp8. |
| `OpLoad32` | `A=9 B=1` | 3 | An extended register adds REX. |
| `OpStore32` | `A=1 B=0` | 2 | `MOV dword [A], B32`. |
| `OpStore32` | `A=1 B=8` | 3 | An extended register adds REX. |
| `OpLoadOffset` | `A=0 B=1 Disp=0` | 3 | `MOV A, [B + Disp]`. A zero Disp uses the `OpLoad64` encoding. |
| `OpLoadOffset` | `A=0 B=1 Disp=8` | 4 | disp8 for a signed Disp in -128..127. |
| `OpLoadOffset` | `A=0 B=1 Disp=0xfffffffffffffff8` | 4 | Disp is a two's-complement signed value (here -8). |
| `OpLoadOffset` | `A=0 B=4 Disp=8` | 5 | RSP/R12 bases add a SIB byte. |
| `OpLoadOffset` | `A=0 B=1 Disp=0x100` | 7 | disp32 otherwise. |
| `OpLoadOffset` | `A=0 B=4 Disp=0x100` | 8 | SIB plus disp32. |
| `OpLoadOffset` | `A=0 B=1 Disp=0x80000000` | rejected | Disp must fit a signed 32-bit value. |
| `OpStoreOffset` | `A=1 B=0 Disp=16` | 4 | `MOV [A + Disp], B`. A is the base and B is the value. |
| `OpStoreOffset` | `A=12 B=0 Disp=0x200` | 8 | SIB plus disp32. |
| `OpStoreOffset` | `A=1 B=0 Disp=0x100000000` | rejected | Disp must fit a signed 32-bit value. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=4 Bits=32 SignedIndex` | unsupported | SignedIndex requires arm64. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=8` | 4 | `MOV A, [B + C*Imm + Disp]`. Imm (the scale) is 1, 2, 4 or 8. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=8 Disp=8` | 5 | disp8 for a signed Disp in -128..127. |
| `OpLoadAddress` | `A=0 B=5 C=2 Imm=1` | 5 | RBP/R13 bases always carry a displacement. |
| `OpLoadAddress` | `A=8 B=9 C=10 Imm=4 Disp=0x80` | 8 | disp32 otherwise. |
| `OpLoadAddress` | `A=0 B=1 C=4 Imm=1` | rejected | The index C cannot be RSP. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=3` | rejected | Imm must be 1, 2, 4 or 8. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=1 Disp=0x80000000` | rejected | Disp must fit a signed 32-bit value. |
| `OpStoreAddress` | `A=1 B=2 C=0 Imm=8` | 4 | `MOV [A + B*Imm + Disp], C`. A is the base, B the index and C the value. |
| `OpStoreAddress` | `A=13 B=2 C=0 Imm=8` | 5 | R13 base adds a zero disp8. |
| `OpStoreAddress` | `A=1 B=2 C=0 Imm=8 Disp=8` | 5 | A disp8. |
| `OpStoreAddress` | `A=1 B=4 C=0 Imm=8` | rejected | The index B cannot be RSP. |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Bits=64 SignedIndex` | unsupported | SignedIndex requires arm64. |
| `OpScaled` | `A=0 B=1 C=2 Imm=8` | 4 | `LEA A, [B + C*Imm + Disp]`. Does not write flags. Imm is 1, 2, 4 or 8, C is not RSP, and Disp fits in signed 32 bits (see `Policy.CanScaled`). |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Disp=16` | 5 | disp8. |
| `OpScaled` | `A=0 B=13 C=2 Imm=1` | 5 | RBP/R13 bases always carry a displacement. |
| `OpScaled` | `A=0 B=1 C=2 Imm=2 Disp=0x1000` | 8 | disp32. |
| `OpScaled` | `A=0 B=16 C=2 Imm=1` | rejected | GP only. |
| `OpScaled` | `A=0 B=1 C=2 Imm=3` | rejected | The scale is 1, 2, 4 or 8. |
| `OpScaled` | `A=0 B=1 C=4 Imm=1` | rejected | RSP cannot be an index. |
| `OpScaled` | `A=0 B=1 C=2 Imm=1 Disp=0x80000000` | rejected | Disp is a signed 32-bit value. |

## Calls and frames

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSyscall` | — | 2 | `SYSCALL`. Register setup is the caller's job. |
| `OpCallC` | — | 5 | `XOR EAX, EAX` (AL=0 vector arguments) then `CALL R11`. The target address must be in R11 (`Policy.CallTargetRegister`). |
| `OpCallGo` | — | 3 | `CALL R11`. |
| `OpSaveLink` | `Slot=0` | 0 | No link register. CALL pushes the return address. |
| `OpRestoreLink` | `Slot=0` | 0 | Emits nothing. |
| `OpSpill` | `A=0 Slot=0` | 8 | `MOV [RSP + Slot*8], A`. Always uses SIB plus disp32. |
| `OpSpill` | `A=15 Slot=100` | 8 | Same size for every slot and register. |
| `OpSpill` | `A=0 Slot=0x10000000` | rejected | Slot*8 must fit a signed 32-bit displacement (Slot ≤ 0x0FFFFFFD). |
| `OpSpill` | `A=16 Slot=0` | rejected | GP only. Use `OpFloatSpill` or `OpVectorSpill`. |
| `OpReload` | `A=0 Slot=0` | 8 | `MOV A, [RSP + Slot*8]`. |
| `OpReload` | `A=9 Slot=3` | 8 | Same size for every slot and register. |
| `OpReload` | `A=0 Slot=0x10000000` | rejected | Slot out of range. |
| `OpLoadIncoming` | `A=0 Imm=0` | unsupported | Not implemented. Incoming stack words are read with `OpLoadOffset`. |
| `OpFrameEnter` | `Imm=16` | 7 | `SUB RSP, imm32`. Imm is the frame size, from 0 to 1 MiB. Always uses imm32. |
| `OpFrameEnter` | `Imm=4096` | 7 | The largest frame without stack probes. |
| `OpFrameEnter` | `Imm=4097` | 23 | Above 4096 bytes, `mov qword ptr [RSP - d], RSP` (8 bytes) probes the stack at d = 4096, 8192, ... below Imm and at d = Imm, the frame's bottom, with RSP unchanged, then `SUB RSP, imm32` moves RSP once. |
| `OpFrameEnter` | `Imm=0x100000` | 2055 | The maximum frame adjustment: 256 probes. |
| `OpFrameEnter` | `Imm=0x100001` | rejected | Above 1 MiB. |
| `OpFrameEnter` | `Imm=16 CallArea=16` | rejected | A separate call area is not supported. Fold it into Imm. |
| `OpFrameLeave` | `Imm=16` | 7 | `ADD RSP, imm32`. |
| `OpFrameLeave` | `Imm=0x100001` | rejected | Above 1 MiB. |
| `OpReturn` | — | 1 | `RET`. |
| `OpSaveCFloat` | `V=A:8 Slot=0` | unsupported | arm64-only. |
| `OpRestoreCFloat` | `V=A:8 Slot=0` | unsupported | arm64-only. |
| `OpSaveCVector` | `V=A:8 Slot=0` | unsupported | Not implemented. |
| `OpRestoreCVector` | `V=A:8 Slot=0` | unsupported | Not implemented. |
| `OpSaveCondition` | `Slot=0` | unsupported | Not implemented. |
| `OpRestoreCondition` | `Slot=0` | unsupported | Not implemented. |

## Compares and branches

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCompareImmediate` | `A=0 Imm=1` | 7 | `CMP A, simm32` (64-bit). Always uses imm32. Bits is 0, 32 or 64. Cmp may be Equality, Signed or Unsigned; the encoding is the same. |
| `OpCompareImmediate` | `A=8 SImm=-1 Cmp=Signed` | 7 | Imm is two's-complement. |
| `OpCompareImmediate` | `A=0 Imm=0x7fffffff Bits=64 Cmp=Unsigned` | 7 | The largest positive immediate. |
| `OpCompareImmediate` | `A=0 Imm=0x80000000` | rejected | Imm must fit a signed 32-bit value. |
| `OpCompareImmediate` | `A=0 Imm=1 Bits=32` | 3 | `CMP A32, imm8` (83 /7 ib): A's low 32 bits as a 32-bit value, signed conditions as two's complement. R8-R15 add REX. |
| `OpCompareImmediate` | `A=12 SImm=-2147483648 Bits=32 Cmp=Signed` | 7 | Outside -128..127, `CMP A32, imm32` (81 /7 id); REX here. |
| `OpCompareImmediate` | `A=0 Imm=1 Bits=16` | rejected | Bits is 0, 32 or 64. Normalize narrower operands first. |
| `OpCompareRegister` | `A=0 B=1` | 3 | `CMP A, B` (flags of A - B). |
| `OpCompareRegister` | `A=8 B=15 Bits=64 Cmp=Unsigned` | 3 | Extended registers fit in the same REX byte. |
| `OpCompareRegister` | `A=0 B=1 Bits=32` | 2 | `CMP A32, B32` (39 /r): the low 32 bits compared as 32-bit values. |
| `OpCompareRegister` | `A=3 B=9 Bits=32 Cmp=Signed` | 3 | R8-R15 add REX. |
| `OpCompareRegister` | `A=0 B=1 Bits=16` | rejected | Bits is 0, 32 or 64. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=64 Cond=Less` | 9 | A = 1 when the Bits-wide integers in B and C satisfy Cond, else 0: `CMP B, C`, `SETcc A8` and `MOVZX A32, A8`. A may alias B or C. Writes flags; no register other than A. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=32 Cond=Equal` | 8 | 32-bit `CMP`. Equality and unsigned conditions compare narrower zero-extended operands at 32 bits too. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=8 Cond=Below` | 8 | Same as 32 bits. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=16 Cond=Less` | 9 | Signed 8- and 16-bit conditions compare at their width: `CMP B16, C16`. |
| `OpCompareSet` | `A=6 B=1 C=2 Bits=8 Cond=Less` | 10 | `CMP B8, C8`; `SETcc SIL` and `MOVZX ESI, SIL` need REX. |
| `OpCompareSet` | `A=0 B=6 C=7 Bits=8 Cond=Greater` | 9 | `CMP SIL, DIL` needs REX. |
| `OpCompareSet` | `A=8 B=9 C=10 Bits=64 Cond=Above` | 11 | R8–R15 add REX to `SETcc` and `MOVZX`. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=12 Cond=Less` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=64 Cond=Sign` | rejected | Cond must be an integer comparison, Equal through Above. |
| `OpCompareSet` | `A=0 B=1 C=16 Bits=64 Cond=Less` | rejected | GP only. |
| `OpReverseBytes` | `A=0 B=1 Bits=64` | 6 | A = B with its Bits/8 bytes reversed: `MOV A, B` (omitted when A is B) and `BSWAP A`. Bits 32 use the 32-bit forms. Writes no flags. |
| `OpReverseBytes` | `A=0 B=0 Bits=64` | 3 | |
| `OpReverseBytes` | `A=0 B=1 Bits=32` | 4 | |
| `OpReverseBytes` | `A=8 B=9 Bits=32` | 6 | R8–R15 add REX. |
| `OpReverseBytes` | `A=0 B=1 Bits=16` | 6 | `MOV A32, B32` and `ROL A16, 8`, which keeps the zero upper bits. Writes flags. |
| `OpReverseBytes` | `A=0 B=1 Bits=8` | rejected | Bits must be 16, 32 or 64. |
| `OpReverseBytes` | `A=0 B=16 Bits=64` | rejected | GP only. |
| `OpJump` | `Imm=0` | 5 | `JMP rel32` to the absolute PC in Imm. There is no short form, and Long is ignored. |
| `OpJump` | `Imm=0x10000 Long` | 5 | Same encoding. |
| `OpJump` | `Imm=0x80000005` | rejected | The displacement from the end of the instruction must fit rel32. |
| `OpJumpIf` | `Cond=Equal Imm=0` | 6 | `Jcc rel32`. Cond is Equal, NotEqual, Less, GreaterEqual, LessEqual, Greater, Below, AboveEqual, BelowEqual, Above, Sign or NotSign. |
| `OpJumpIf` | `Cond=Above Imm=64` | 6 | Unsigned conditions map to JA/JAE/JB/JBE. |
| `OpJumpIf` | `Cond=Overflow Imm=64` | 6 | `JO` (NotOverflow: `JNO`), the signed overflow of the last ADD, SUB or IMUL. |
| `OpJumpIf` | `Cond=NotSign Imm=64` | 6 | JNS. |
| `OpJumpIf` | `Cond=Less Imm=64 Long Far` | 6 | Long and Far are ignored. rel32 always reaches. |
| `OpJumpIf` | `Cond=Carry Imm=64` | rejected | The Carry, NotCarry, Carry32 and NotCarry32 conditions are not encoded. |
| `OpJumpIf` | `Cond=Equal Imm=0x80000006` | rejected | The displacement must fit rel32. |
| `OpBranchZero` | `A=1 Bits=64 Cond=Equal Imm=100` | 2 | `JRCXZ rel8`. Only A=RCX, Bits=64 and Cond=Equal (branch if zero) are accepted. |
| `OpBranchZero` | `A=1 Bits=64 Imm=129` | 2 | The short form reaches -128..127 from the end of the instruction. |
| `OpBranchZero` | `A=1 Bits=64 Imm=130` | rejected | Out of rel8 range. Set Long. |
| `OpBranchZero` | `A=1 Bits=64 Imm=0x10000 Long` | 12 | `JRCXZ +5`, `JMP +5` and `JMP rel32`. Preserves flags. |
| `OpBranchZero` | `A=1 Bits=64 Cond=NotEqual Imm=100` | rejected | Branch-if-nonzero is not encoded. |
| `OpBranchZero` | `A=0 Bits=64 Imm=100` | rejected | A must be RCX. |
| `OpBranchZero` | `A=1 Bits=32 Imm=100` | rejected | Bits must be 64. |
| `OpBranchBit` | `A=0 Bits=64 Disp=3 Cond=Equal Imm=100` | unsupported | Not implemented. |
| `OpLoop` | `A=1 Imm=0` | 2 | `LOOP rel8`: decrements RCX and branches if it is nonzero. A is ignored, because RCX is implicit. |
| `OpLoop` | `A=1 Imm=0x10000 Long` | 11 | `LEA RCX, [RCX-1]`, `JRCXZ +5` and `JMP rel32`. Preserves flags. |
| `OpLoop` | `A=1 Imm=200` | rejected | Out of rel8 range. Set Long. |
| `OpJumpTable` | `A=0 B=1 Table=64,128,192` | 41 | Bounded switch: `MOV b32, n` (n = len(Table)-1), `CMP a, b`, `CMOVB b, a` clamps the index so entry n is the default, `LEA a, [RIP+table]`, `MOVSXD b, [a+b*4]`, `ADD b, a`, `NOTRACK JMP b` (the 3E prefix keeps a CET-IBT build valid), then one 32-bit table-relative entry per target. A is overwritten; the flags are written. |
| `OpJumpTable` | `A=9 B=12 Table=64,128` | 39 | R8–R15 in B add a REX prefix to the MOV and the JMP. |
| `OpJumpTable` | `A=0 B=0 Table=64,128` | rejected | A and B must differ. |
| `OpJumpTable` | `A=13 B=1 Table=64,128` | rejected | RBP and R13 need a displacement as a base. |
| `OpJumpTable` | `A=0 B=4 Table=64,128` | rejected | RSP cannot be an index. |
| `OpJumpTable` | `A=0 B=1 Table=64` | rejected | The table needs a case and the default. |
| `OpSetCount` | `A=1 Bits=64` | unsupported | No dedicated loop-count register setup. `OpLoop` uses RCX directly. |

The byte and text assemblers also have `SetCondition`, which no machine
operation selects: it sets a GP register to 1 when the flags satisfy an
integer branch condition and to 0 otherwise, `SETcc d8; MOVZX d32, d8` (6
bytes; 8 for RSP to R15, which need REX in both). It reads the flags, keeps
them and writes only that register. The baseline engine emits it after an
immediate `Compare` for an integer compare value with a constant operand.

## Floating point

Scalar FP operands may be XMM registers or GP registers that hold the raw bit
pattern. A GP input is copied into an expansion temporary with `MOVD`/`MOVQ`
(XMM0, XMM1 or XMM2, by operand position). A GP destination is computed in
XMM0 and copied back. When any operand is a GP register, the XMM operands
must avoid XMM0–XMM2. Bits is 32 (single) or 64 (double).

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpFloatBinary` | `V=A:3,B:3,C:4 Bits=64 Arith=OpFAdd` | 4 | `ADDSD A, C` when A is B. Arith is OpFAdd, OpFSub, OpFMul or OpFDiv. |
| `OpFloatBinary` | `V=A:3,B:4,C:5 Bits=32 Arith=OpFSub` | 8 | When A differs from B, a 4-byte `MOVAPD A, B` comes first. A must not alias C unless A is B. |
| `OpFloatBinary` | `V=A:8,B:8,C:9 Bits=64 Arith=OpFMul` | 5 | XMM8–XMM15 add REX. |
| `OpFloatBinary` | `V=A:3,B:3 C=0 Bits=64 Arith=OpFDiv` | 9 | A GP right operand is moved into XMM1 (`MOVQ`, 5 bytes). |
| `OpFloatBinary` | `A=0 B=1 C=2 Bits=64 Arith=OpFAdd` | 19 | All GP: two `MOVQ` loads, the operation in XMM0, and `MOVQ` back. |
| `OpFloatBinary` | `A=0 B=1 C=2 Bits=32 Arith=OpFAdd` | 16 | 32-bit transfers use `MOVD` (4 bytes without REX). |
| `OpFloatBinary` | `V=A:3,B:3,C:4 Bits=16 Arith=OpFAdd` | rejected | Bits must be 32 or 64. |
| `OpFloatBinary` | `V=A:3,B:3,C:4 Bits=64 Arith=OpAdd` | rejected | Integer arithmetic is not accepted here. |
| `OpFloatBinary` | `V=A:16,B:3,C:4 Bits=64 Arith=OpFAdd` | rejected | Only XMM0–XMM15 exist. |
| `OpFloatFMA` | `V=A:3,B:3,C:4,D:5 Bits=64` | 5 | `A = B*C + D` as VEX `VFMADD213SD` when A is B or C, or `VFMADD231SD` when A is D. Arith is ignored. Encoded whatever the CPU profile, so lowering emits it only when the CPU has FMA3 (`Policy.SupportsFloatFMA` is false on the baseline). |
| `OpFloatFMA` | `V=A:3,B:4,C:5,D:3 Bits=64` | 5 | A is D: the 231 form. |
| `OpFloatFMA` | `V=A:3,B:4,C:5,D:6 Bits=32` | 9 | When A is none of the inputs, `MOVAPD A, D` comes first. |
| `OpFloatFMA` | `A=0 B=1 C=2 D=3 Bits=64` | 25 | GP inputs D, B and C go to XMM0, XMM1 and XMM2. The result is copied from XMM0. |
| `OpFloatFMA` | `V=A:3,B:3,C:4,D:5 Bits=16` | rejected | Bits must be 32 or 64. |
| `OpFloatUnary` | `V=A:3,B:4 Bits=64 Arith=OpFSqrt` | 4 | `SQRTSD A, B`. Arith is OpFSqrt or OpFConvert. |
| `OpFloatUnary` | `V=A:9,B:10 Bits=32 Arith=OpFSqrt` | 5 | `SQRTSS` with REX. |
| `OpFloatUnary` | `V=A:3,B:4 Bits=64 Arith=OpFConvert` | 4 | Bits is the result width: 64 means `CVTSS2SD` and 32 means `CVTSD2SS`. |
| `OpFloatUnary` | `A=0 B=1 Bits=32 Arith=OpFSqrt` | 12 | GP input and output use `MOVD` transfers through XMM0. |
| `OpFloatUnary` | `V=A:3,B:4 Bits=64 Arith=OpFAdd` | rejected | Only OpFSqrt and OpFConvert are accepted. |
| `OpFloatMove` | `V=A:3,B:4 Bits=64` | 4 | XMM to XMM `MOVAPD`. Bits is 32 or 64. |
| `OpFloatMove` | `V=A:3,B:3 Bits=64` | 0 | A self-move emits nothing. |
| `OpFloatMove` | `V=A:3 B=0 Bits=64` | 5 | GP to XMM: `MOVQ`. |
| `OpFloatMove` | `V=A:3 B=0 Bits=32` | 4 | GP to XMM: `MOVD` (the upper lanes are zeroed). |
| `OpFloatMove` | `A=0 V=B:3 Bits=64` | 5 | XMM to GP: `MOVQ`. |
| `OpFloatMove` | `V=A:11 B=9 Bits=64` | 5 | Extended registers fit in the same REX byte. |
| `OpFloatMove` | `A=0 B=1 Bits=64` | rejected | At least one operand must be an XMM register. |
| `OpFloatMove` | `V=A:3,B:4 Bits=16` | rejected | Bits must be 32 or 64. |
| `OpIntToFloat` | `V=A:3 B=6 Bits=64 Imm=64 Arith=OpFFromSigned` | 8 | `XORPS A, A` and `CVTSI2SD A, B`. Bits is the float width and Imm the integer width, 32 or 64. The conversion rounds in the MXCSR mode and does not write flags. A must be an XMM register and B a GP register. |
| `OpIntToFloat` | `V=A:9 B=12 Bits=32 Imm=32 Arith=OpFFromSigned` | 9 | `CVTSI2SS` from a 32-bit register, with REX. |
| `OpIntToFloat` | `V=A:3 B=6 Bits=64 Imm=32 Arith=OpFFromUnsigned` | 8 | A zero-extended unsigned 32-bit B converts with the 64-bit signed form. |
| `OpIntToFloat` | `V=A:3 B=6 Bits=64 Imm=64 Arith=OpFFromUnsigned` | 40 | Unsigned 64-bit: a nonnegative B converts directly. Otherwise R11 = (B>>1) OR (B AND 1) is converted and doubled with `ADDSD A, A`, which rounds as B would in every mode. R11 is clobbered, B must not be R11, and flags are written. No XMM register other than A is written. |
| `OpIntToFloat` | `V=A:3 B=6 Bits=16 Imm=64 Arith=OpFFromSigned` | rejected | Bits must be 32 or 64. |
| `OpIntToFloat` | `A=1 B=6 Bits=64 Imm=64 Arith=OpFFromSigned` | rejected | A GP destination is not accepted. |
| `OpIntToFloat` | `V=A:3 B=11 Bits=64 Imm=64 Arith=OpFFromUnsigned` | rejected | The unsigned 64-bit sequence uses R11. |
| `OpFloatToInt` | `A=9 V=B:10 Bits=64 Disp=32 Imm=1 Arith=OpFToSigned` | 5 | `CVTTSS2SI A, B` (`CVTTSD2SI` for Disp=64). Bits is the integer width and Disp the float width, 32 or 64. Imm is the `op.ConversionSemantics`; ConversionNative returns the integer indefinite value (MIN) for NaN and out-of-range input and does not write flags. A 32-bit result is zero-extended. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=32 Disp=64 Imm=0 Arith=OpFToSigned` | 34 | ConversionSaturate: a MIN result (`CMP A, 1` overflows) is checked with `UCOMISD B, B` for NaN (0), and else the sign of B, moved into A with `MOVQ`, selects MIN or MAX. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=64 Disp=32 Imm=0 Arith=OpFToSigned` | 40 | 64-bit saturation forms MAX or MIN with `NOT A` and `BTC A, 63`. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=32 Disp=64 Imm=1 Arith=OpFToUnsigned` | 7 | Unsigned 32-bit: the 64-bit conversion, then `MOV A32, A32`. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=32 Disp=64 Imm=0 Arith=OpFToUnsigned` | 39 | Saturating: when the 64-bit result's high half is not zero, B is NaN or negative (0) or too large (0xFFFFFFFF). |
| `OpFloatToInt` | `A=9 V=B:10 Bits=64 Disp=32 Imm=1 Arith=OpFToUnsigned` | 24 | Unsigned 64-bit: a negative signed result means B may be in [2^63, 2^64), whose value is its bits shifted left (40 for binary32, 11 for binary64) with bit 63 set. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=64 Disp=64 Imm=0 Arith=OpFToUnsigned` | 62 | Saturating: the sign and exponent of B pick the shifted bits, MAX (`SBB A, A`) or 0. Only A and flags are written. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=16 Disp=64 Imm=0 Arith=OpFToSigned` | rejected | Bits must be 32 or 64. |
| `OpFloatToInt` | `A=1 V=B:3 Bits=64 Disp=64 Imm=2 Arith=OpFToSigned` | rejected | Imm must be a defined `op.ConversionSemantics`. |
| `OpFloatToInt` | `V=A:1,B:3 Bits=64 Disp=64 Imm=0 Arith=OpFToSigned` | rejected | A must be a GP register. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=64 Imm=6` | 9 | A = 1 when the Bits-wide floats in XMM B and C satisfy the `op.FloatCondition` in Imm, else 0: `XOR A32, A32; UCOMISD B, C; SETcc A8` (`UCOMISS` for Bits=32). FloatGreater is `SETA`, GreaterEqual `SETAE`, UnorderedLessEqual `SETBE`, UnorderedLess `SETB`, OrderedNotEqual `SETNE`, UnorderedEqual `SETE`, Ordered `SETNP` and Unordered `SETP`. Writes flags; no register other than A. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=32 Imm=2` | 8 | FloatLess, LessEqual, UnorderedGreaterEqual and UnorderedGreater compare C with B (`UCOMISS C, B`) and use `SETA`, `SETAE`, `SETBE` and `SETB`. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=64 Imm=0` | 12 | FloatEqual is (CF or ZF) minus CF: `SETBE A8; SBB A32, 0`. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=64 Imm=1` | 12 | FloatNotEqual is (neither CF nor ZF) plus CF: `SETA A8; ADC A32, 0`. |
| `OpFloatCompare` | `A=6 V=B:9,C:3 Bits=64 Imm=11` | 11 | `SETcc SIL` needs REX, as do XMM8–XMM15. |
| `OpFloatCompare` | `A=11 V=B:12,C:15 Bits=64 Imm=0` | 16 | There is no temporary: A may be any GP register, R11 included. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=16 Imm=0` | rejected | Bits must be 32 or 64. |
| `OpFloatCompare` | `A=1 V=B:2,C:3 Bits=64 Imm=14` | rejected | Imm must be an `op.FloatCondition`. |
| `OpFloatCompare` | `V=A:1,B:2,C:3 Bits=64 Imm=0` | rejected | A must be a GP register. |
| `OpFloatCompare` | `A=1 B=2 V=C:3 Bits=64 Imm=0` | rejected | B and C must be XMM registers. |
| `OpFloatBits` | `V=A:3,B:3 Bits=64 Arith=OpXor` | 4 | `XORPD A, XMM0` (or `ANDPD` for OpAnd). The mask must already be in XMM0, and lowering loads it with `OpLiteralLoad`. Imm is not read. A must be an XMM register from XMM3 up. |
| `OpFloatBits` | `V=A:3,B:4 Bits=32 Arith=OpAnd` | 8 | When A differs from B, `MOVAPD A, B` comes first. |
| `OpFloatBits` | `V=A:3 B=0 Bits=64 Arith=OpXor` | 13 | A GP input is moved to XMM1 and then to A. |
| `OpFloatBits` | `V=A:3,B:3 Bits=64 Arith=OpOr` | rejected | Arith must be OpAnd or OpXor. |
| `OpFloatBits` | `A=3 V=B:4 Bits=64 Arith=OpXor` | rejected | A GP destination would overwrite the XMM0 mask. |
| `OpFloatBits` | `V=A:0,B:4 Bits=64 Arith=OpXor` | rejected | |
| `OpFloatSpill` | `V=A:3 Slot=0` | 5 | `MOVSD [RSP + Slot*8], A`. Always stores 64 bits. Bits is 0, 32 or 64. |
| `OpFloatSpill` | `V=A:3 Slot=1 Bits=32` | 6 | disp8 for offsets up to 127. |
| `OpFloatSpill` | `V=A:9 Slot=1 Bits=64` | 7 | XMM8–XMM15 add REX. |
| `OpFloatSpill` | `V=A:3 Slot=16` | 9 | disp32 from offset 128. |
| `OpFloatSpill` | `A=0 Slot=0` | rejected | A must be an XMM register. |
| `OpFloatSpill` | `V=A:3 Slot=0 Bits=16` | rejected | Bits must be 0, 32 or 64. |
| `OpFloatReload` | `V=A:3 Slot=0` | 5 | `MOVSD A, [RSP + Slot*8]`. |
| `OpFloatReload` | `V=A:12 Slot=40 Bits=64` | 10 | REX plus SIB plus disp32. |
| `OpFloatReload` | `V=A:3 Slot=0x10000000` | rejected | Slot out of range. |

## Literals

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLiteralLoad` | `V=A:3 Bits=64 Disp=64` | 8 | `MOVSD A, [RIP + rel32]`. Disp is the absolute PC of the pool entry. Bits 32 (`MOVSS`), 64 (`MOVSD`) or 128 (`MOVDQU`). |
| `OpLiteralLoad` | `V=A:3 Bits=32 Disp=64` | 8 | `MOVSS`. |
| `OpLiteralLoad` | `V=A:9 Bits=128 Disp=64` | 9 | `MOVDQU`. XMM8–XMM15 add REX. |
| `OpLiteralLoad` | `V=A:3 Bits=16 Disp=64` | rejected | Bits must be 32, 64 or 128. |
| `OpLiteralLoad` | `A=0 Bits=64 Disp=64` | rejected | A must be an XMM register. |
| `OpLiteralLoad` | `V=A:3 Bits=64 Disp=0x80000008` | rejected | The RIP-relative displacement must fit rel32. |
| `OpLiteralAddress` | `A=0 Disp=64` | 7 | `LEA A, [RIP + rel32]`: A receives the absolute address of the pool bytes at PC Disp. Writes no flags. Data and Imm place the entry in the pool and are not read here. |
| `OpLiteralAddress` | `A=13 Disp=0x80000006` | 7 | R8–R15 set REX.R. The farthest forward reach: rel32 = 2^31 - 1 from the next PC, 7. |
| `OpLiteralAddress` | `A=0 Disp=0x80000007` | rejected | The RIP-relative displacement must fit rel32. |
| `OpLiteralAddress` | `A=4 Disp=64` | rejected | A must not be RSP. |
| `OpLiteralAddress` | `V=A:3 Disp=64` | rejected | A must be a general register. |
| `OpLiteralData` | `Data=000000000000f03f` | 8 | Raw pool bytes, emitted as given. The size is `len(Data)`. |
| `OpLiteralData` | `Data=00000080` | 4 | Any length. |

## Vectors

`OpVector` acts on whole 128-bit SSE2 registers. Bits gives the lane width
(8, 16, 32 or 64) and `VectorType` is not read. XMM0 is an expansion
temporary for extract, insert-zero and rotate.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpVectorMove` | `V=A:3,B:4` | 4 | `MOVDQA A, B`. |
| `OpVectorMove` | `V=A:3,B:12` | 5 | XMM8–XMM15 add REX. |
| `OpVectorMove` | `V=A:3,B:3` | 0 | A self-move emits nothing. |
| `OpVectorMove` | `V=A:3 B=0` | rejected | Both operands must be XMM registers. |
| `OpVectorSpill` | `V=A:3 Slot=0` | 5 | `MOVDQU [RSP + Slot*8], A`. The slot spans 16 bytes (two 8-byte slots). |
| `OpVectorSpill` | `V=A:3 Slot=2` | 6 | disp8. |
| `OpVectorSpill` | `V=A:10 Slot=32` | 10 | REX plus SIB plus disp32. |
| `OpVectorSpill` | `A=0 Slot=0` | rejected | A must be an XMM register. |
| `OpVectorReload` | `V=A:3 Slot=0` | 5 | `MOVDQU A, [RSP + Slot*8]`. |
| `OpVectorReload` | `V=A:3 Slot=0x10000000` | rejected | Slot out of range. |
| `OpVector` | `V=A:3 B=1 Arith=OpVLoad` | 4 | `MOVDQU A, [B]`. Alignment is not required. Bits is not read. |
| `OpVector` | `V=A:3 B=4 Arith=OpVLoad` | 5 | RSP/R12 bases add a SIB byte. |
| `OpVector` | `V=A:3 B=13 Arith=OpVLoad` | 6 | R13 base: REX plus a zero disp8. |
| `OpVector` | `V=A:3 B=1 Disp=16 Arith=OpVLoad` | rejected | Disp must be 0. |
| `OpVector` | `V=A:3 B=1 C=2 Indexed Arith=OpVLoad` | rejected | Indexed addressing is not supported. |
| `OpVector` | `A=1 V=B:3 Arith=OpVStore` | 4 | `MOVDQU [A], B`. A is the GP address and B is the vector. |
| `OpVector` | `V=A:3 Arith=OpVZero` | 4 | `PXOR A, A`. |
| `OpVector` | `A=0 V=B:3 Arith=OpVMaskBits` | 4 | `PMOVMSKB A32, B`: the byte sign mask. Imm is the mask's lane width: 0 or 8 is bytes. |
| `OpVector` | `A=0 V=B:3 Imm=16 Arith=OpVMaskBits` | 16 | 16-bit lanes: `MOVDQA XMM0, B`, `PACKSSWB XMM0, XMM0`, `PMOVMSKB` and `MOVZX A32, A8`. B must not be XMM0. |
| `OpVector` | `A=0 V=B:3 Imm=32 Arith=OpVMaskBits` | 3 | `MOVMSKPS A32, B`. |
| `OpVector` | `A=0 V=B:3 Imm=64 Arith=OpVMaskBits` | 4 | `MOVMSKPD A32, B`. |
| `OpVector` | `A=0 V=B:3 Imm=24 Arith=OpVMaskBits` | rejected | Imm must be 0, 8, 16, 32 or 64. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Arith=OpFAdd` | 3 | Float lanes (FORMS batch B): `ADDPS`, or `ADDPD` (prefix 66) for Bits=64; OpFSub `SUBPS`, OpFMul `MULPS`, OpFDiv `DIVPS`. Every aliasing of A with B and C is accepted; XMM0 is the temporary and must not be an operand. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Arith=OpFAdd` | 8 | `MOVDQA A, B` first when A differs from B. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=32 Arith=OpFSub` | 11 | A non-commutative operation into A holding C is built in XMM0. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Arith=OpFMin` | 32 | IEEE 754-2019 minimum: `MINPS` in both operand orders, `ORPS` (keeps -0 and NaN), then NaN lanes become the default quiet NaN (`CMPPS` UNORD, `ORPS`, `PSRLD 10`, `ANDNPS`). |
| `OpVector` | `V=A:3,B:3,C:4 Bits=64 Arith=OpFMax` | 42 | Maximum: `MAXPD` both ways, then `XORPD`, `ORPD` and `SUBPD` (+0 from -0 and +0; NaN kept), and the NaN canonicalization with `PSRLQ 13`. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=32 Arith=OpFMax` | 34 | A holding C: XMM0 takes B's order first. |
| `OpVector` | `V=A:3,B:4 Bits=64 Arith=OpFSqrt` | 4 | `SQRTPD`. |
| `OpVector` | `V=A:3,B:4 Bits=32 Arith=OpFFromSigned` | 3 | `CVTDQ2PS`; only 32-bit lanes. |
| `OpVector` | `V=A:3,B:4 Bits=32 Arith=OpFFromUnsigned` | 39 | Low halfwords and the halved high part convert exactly; `ADDPS` doubles and joins them with one rounding. |
| `OpVector` | `V=A:3,B:4 Bits=32 Arith=OpFToSigned` | 36 | ConversionSaturate (Imm 0): `CVTTPS2DQ` with NaN lanes cleared first and positive overflow turned from 0x80000000 into 0x7fffffff. |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=1 Arith=OpFToSigned` | 4 | ConversionNative: `CVTTPS2DQ` alone (0x80000000 for NaN and out of range). |
| `OpVector` | `V=A:3,B:4 Bits=64 Arith=OpFFromSigned` | rejected | SSE2 has no 64-bit lane conversions. |
| `OpVector` | `V=A:3,B:4 Bits=32 Arith=OpFToUnsigned` | rejected | No unsigned conversion to integer lanes. |
| `OpVector` | `V=A:3,B:0,C:4 Bits=32 Arith=OpFAdd` | rejected | XMM0 is the temporary. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=8 Arith=OpAdd` | 4 | `PADDB/W/D/Q` by Bits. OpSub selects `PSUBB/W/D/Q`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Arith=OpSub` | 8 | When A differs from B, `MOVDQA A, B` comes first. A must not alias C unless A is B. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=64 Arith=OpAnd` | 4 | `PAND`, `POR` or `PXOR` for any valid Bits. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=16 Arith=OpMul` | 4 | `PMULLW`. Only Bits=16 is supported for OpMul. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Arith=OpMul` | rejected | No 8-, 32- or 64-bit lane multiply in SSE2. |
| `OpVector` | `V=A:3,B:3,C:4 Arith=OpXor` | rejected | Element operations need Bits of 8, 16, 32 or 64. |
| `OpVector` | `V=A:16,B:3,C:4 Bits=8 Arith=OpAdd` | rejected | Only XMM0–XMM15 exist. |
| `OpVector` | `V=A:3 B=0 Bits=8 Arith=OpVSplat` | 18 | `MOVD`, `PUNPCKLBW`, `PSHUFLW` and `PSHUFD`: broadcast the low Bits of the GP register B. |
| `OpVector` | `V=A:3 B=0 Bits=16 Arith=OpVSplat` | 14 | `MOVD`, `PSHUFLW` and `PSHUFD`. |
| `OpVector` | `V=A:3 B=0 Bits=32 Arith=OpVSplat` | 9 | `MOVD` and `PSHUFD`. |
| `OpVector` | `V=A:3 B=0 Bits=64 Arith=OpVSplat` | 9 | `MOVQ` and `PUNPCKLQDQ`. |
| `OpVector` | `A=0 V=B:3 Bits=64 Imm=0 Arith=OpVExtract` | 9 | Lane Imm of B into the GP register A, through XMM0 (`MOVDQA`, an optional `PSRLDQ` and `MOVQ`). |
| `OpVector` | `A=0 V=B:3 Bits=32 Imm=1 Arith=OpVExtract` | 17 | A nonzero lane adds `PSRLDQ`. Narrow lanes are zero-extended in A. |
| `OpVector` | `A=0 V=B:3 Bits=8 Imm=15 Arith=OpVExtract` | 18 | Imm must be below 128/Bits. |
| `OpVector` | `A=0 V=B:3 Bits=32 Imm=4 Arith=OpVExtract` | rejected | The lane index is out of range. |
| `OpVector` | `V=A:3,B:3 C=0 Bits=16 Imm=2 Arith=OpVInsert` | 5 | `PINSRW A, C32, Imm`: replace lane Imm of B with the GP register C. Only Bits=16 is supported. |
| `OpVector` | `V=A:3,B:3 C=0 Bits=32 Imm=1 Arith=OpVInsert` | rejected | OpVInsert accepts only 16-bit lanes. Use OpVInsertZero. |
| `OpVector` | `V=A:3,B:3 C=0 Bits=32 Imm=0 Arith=OpVInsertZero` | 25 | Clears lane Imm with a mask built in XMM0, then ORs in the low Bits of C. Any Bits from 8 to 64 is accepted. |
| `OpVector` | `V=A:3,B:4 C=0 Bits=8 Imm=3 Arith=OpVInsertZero` | 49 | A nonzero lane and a narrow scalar add byte-shift steps. |
| `OpVector` | `V=A:3,B:3 C=0 Bits=64 Imm=1 Arith=OpVInsertZero` | 36 | 64-bit scalars use `MOVQ`. |
| `OpVector` | `V=A:3,B:3 Bits=32 Imm=3 Arith=OpShiftLeft` | 5 | `PSLLD A, Imm`. Immediate lane shifts of 16-, 32- and 64-bit lanes: `PSLLW/D/Q`, `PSRLW/D/Q`, `PSRAW/D` (OpShiftLeft, OpShiftRight, OpShiftRightArithmetic, OpRotateLeft and OpRotateRight). |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=3 Arith=OpShiftRight` | 9 | `MOVDQA A, B` then `PSRLD`. |
| `OpVector` | `V=A:3,B:3 Bits=32 Imm=32 Arith=OpShiftRight` | 4 | A logical shift count of Bits or more becomes `PXOR A, A`. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=40 Arith=OpShiftRightArithmetic` | 9 | An arithmetic count of Bits or more shifts by Bits-1: `PSRAW 15`. |
| `OpVector` | `V=A:3,B:3 Bits=32 Imm=7 Arith=OpRotateLeft` | 18 | A rotate is two shifts and `POR`, with XMM0 as a temporary. The count is taken mod Bits. |
| `OpVector` | `V=A:3,B:4 Bits=64 Imm=9 Arith=OpRotateLeft` | 22 | `PSLLQ` and `PSRLQ`. |
| `OpVector` | `V=A:3,B:3 Bits=16 Imm=3 Arith=OpShiftLeft` | 5 | `PSLLW`. |
| `OpVector` | `V=A:3,B:3 Bits=8 Imm=3 Arith=OpShiftLeft` | rejected | SSE2 has no byte shifts. |
| `OpVector` | `V=A:3,B:3 Bits=32 Imm=3 Arith=OpShiftRightArithmetic` | 5 | `PSRAD`. |
| `OpVector` | `V=A:3,B:3 Bits=64 Imm=3 Arith=OpShiftRightArithmetic` | rejected | SSE2 has no `PSRAQ`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Arith=OpVNarrowSigned` | 8 | Saturating narrow (FORMS batch B): A = B's lanes then C's, narrowed to Bits. `PACKSSWB`; Bits=16 `PACKSSDW`; OpVNarrowUnsigned with Bits=8 `PACKUSWB`. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=8 Arith=OpVNarrowUnsigned` | 12 | A holding C: built in XMM0. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Arith=OpVNarrowUnsigned` | rejected | `PACKUSDW` is SSE4.1. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=16 Arith=OpMaxSigned` | 4 | `PMAXSW`; OpMinSigned `PMINSW`; Bits=8 OpMinUnsigned/OpMaxUnsigned `PMINUB`/`PMAXUB`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Arith=OpMaxSigned` | 28 | Signed 8- and 32-bit lanes: `PCMPGTB/D` into XMM0, then B ^ ((B ^ C) & mask) with `PXOR`, `PAND`/`PANDN` and `PXOR`. Every aliasing. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Arith=OpMinUnsigned` | rejected | Unsigned 16-, 32- and 64-bit and signed 64-bit lanes are not encoded (SSE4.1 or longer sequences). |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Arith=OpShiftLeftBy` | rejected | Variable-count lane shifts are not implemented. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=64 Imm=1 Arith=OpVCarrylessMul` | 6 | `PCLMULQDQ A, C, sel`. Imm bit 0 selects the qword of B and bit 1 the qword of C. Encoded whatever the CPU profile, so it requires PCLMULQDQ. |
| `OpVector` | `V=A:3,B:4,C:11 Bits=64 Imm=3 Arith=OpVCarrylessMul` | 11 | `MOVDQA A, B` comes first. REX for XMM11. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Imm=1 Arith=OpVCarrylessMul` | rejected | Bits must be 64, and Imm must be 0–3. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=8 Imm=0 Arith=OpVCompare` | 4 | Lanes of all ones where the BranchCondition in Imm holds, else zero: `PCMPEQB/W/D`. Every aliasing of A with B and C is accepted; XMM0 is the temporary and must not be an operand of a plan that writes it. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=16 Imm=1 Arith=OpVCompare` | 12 | NotEqual inverts with `PCMPEQD XMM0, XMM0` and `PXOR`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=2 Arith=OpVCompare` | 8 | Less is `PCMPGT` with B and C swapped; Greater takes them as is, and GreaterEqual and LessEqual invert. |
| `OpVector` | `V=A:4,B:4,C:5 Bits=32 Imm=3 Arith=OpVCompare` | 20 | A swapped compare into A holding B is built in XMM0. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=6 Arith=OpVCompare` | 29 | Unsigned conditions flip both sign bits with a bias built in XMM0 (`PCMPEQD`, `PSLLW`/`PSLLD`, and `PACKSSWB` for bytes) and compare signed. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Imm=7 Arith=OpVCompare` | 33 | AboveEqual: the bias, `PCMPGTD`, and inversion. |
| `OpVector` | `V=A:3,B:4,C:4 Bits=32 Imm=3 Arith=OpVCompare` | 4 | Equal operands make a constant: `PCMPEQD A, A` or `PXOR A, A`. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=64 Imm=0 Arith=OpVCompare` | 13 | 64-bit equality without SSE4.1: `PCMPEQD`, `PSHUFD XMM0, A, 0xb1` and `PAND`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=5 Arith=OpVCompare` | 38 | 64-bit ordering without SSE4.2: `PSUBQ` in XMM0, three logic operations giving the sign of the difference or of an operand, `PSRAD` and `PSHUFD`. Signed and unsigned. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=64 Imm=6 Arith=OpVCompare` | 34 | Below: no copy when A holds B. |
| `OpVector` | `V=A:3,B:0,C:4 Bits=8 Imm=1 Arith=OpVCompare` | rejected | XMM0 is the temporary of NotEqual. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=8 Imm=10 Arith=OpVCompare` | rejected | Not a BranchCondition. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=32 Imm=0 Arith=OpVFCompare` | 4 | Float lanes (Bits 32 or 64) by the FloatCondition in Imm: `CMPPS`/`CMPPD` with predicate EQ, NEQ, LT, NLT, LE, NLE, ORD or UNORD. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=6 Arith=OpVFCompare` | 9 | Greater, GreaterEqual and their negations swap B and C. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=12 Arith=OpVFCompare` | 20 | OrderedNotEqual: ORD in XMM0, NEQ in A, `PAND`. UnorderedEqual: UNORD, EQ, `POR`. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=64 Imm=13 Arith=OpVFCompare` | 18 | A symmetric predicate into A holding C swaps the operands. |
| `OpVector` | `V=A:3,B:3,C:4 Bits=16 Imm=0 Arith=OpVFCompare` | rejected | Bits must be 32 or 64. |
| `OpVector` | `V=A:3,B:4,C:5,D:6 Bits=8 Arith=OpSelect` | 20 | Mask select: lanes of C where mask B is set, else of D, as D ^ (B & (C ^ D)) built in XMM0. Any lane width and every aliasing. |
| `OpVector` | `V=A:6,B:4,C:5,D:6 Bits=32 Arith=OpSelect` | 16 | No copy when A holds D. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Arith=OpSelect` | rejected | D is required. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0001 Arith=OpVShuffle` | 5 | Shuffles (§11): lane i of A is lane Imm byte i (Disp byte i-8 from lane 8) of B‖C; unused bytes must be zero. One source: `PSHUFD`. Any A/B/C aliasing is accepted; XMM0 is the temporary. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0300 Arith=OpVShuffle` | 9 | Two 64-bit sources: `MOVDQA A, B` and `SHUFPD A, C, sel`. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=64 Imm=0x0300 Arith=OpVShuffle` | 13 | When A holds the second source, the result is built in XMM0 and moved to A. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0302 Arith=OpVShuffle` | 4 | The identity of one source is `MOVDQA A, C`. |
| `OpVector` | `V=A:4,B:4,C:5 Bits=32 Imm=0x03020100 Arith=OpVShuffle` | 0 | It is empty when A is that source. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x00010203 Arith=OpVShuffle` | 5 | Every 32-bit pattern is native. One source: `PSHUFD`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x06040301 Arith=OpVShuffle` | 8 | Lanes 0–1 from one source and 2–3 from the other: `SHUFPS`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x05010400 Arith=OpVShuffle` | 20 | Other two-source patterns: `SHUFPS` builds lanes 2–3 in XMM0 and lanes 0–1 in A, and a final `SHUFPS A, XMM0` picks them. |
| `OpVector` | `V=A:11,B:12,C:13 Bits=32 Imm=0x05010400 Arith=OpVShuffle` | 25 | XMM8–XMM15 add REX. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0100030205040706 Arith=OpVShuffle` | 5 | Patterns moving aligned lane pairs lower as the wider lanes (here a 32-bit reversal). |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0001020304050607 Arith=OpVShuffle` | 15 | One 16-bit source with each output quadword from one source quadword: `PSHUFD`, `PSHUFLW`, `PSHUFHW` (identity steps omitted). |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0606060606060606 Arith=OpVShuffle` | 10 | Halfword broadcast: `PSHUFHW` (or `PSHUFLW`) then `PSHUFD`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0b030a0209010800 Arith=OpVShuffle` | 8 | Interleaves: `PUNPCKLWD`, or `PUNPCKHWD` for the high halves, in either source order. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x070f060e050d040c Arith=OpVShuffle` | 8 | `MOVDQA A, C` and `PUNPCKHWD A, B`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0809000102030405 Arith=OpVShuffle` | rejected | Other halfword patterns need SSSE3 `PSHUFB`; selection scalarizes them. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0505050505050505 Disp=0x0505050505050505 Arith=OpVShuffle` | 18 | Byte broadcast: `PUNPCKLBW` (or `PUNPCKHBW`) doubles the byte, then a halfword broadcast. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x1303120211011000 Disp=0x1707160615051404 Arith=OpVShuffle` | 8 | `PUNPCKLBW`; `PUNPCKHBW` for the high halves. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0b0b0a0a09090808 Disp=0x0f0f0e0e0d0d0c0c Arith=OpVShuffle` | 8 | One source interleaved with itself: `PUNPCKHBW A, A`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0f0e0d0c0b0a0908 Disp=0x0706050403020100 Arith=OpVShuffle` | 5 | Reduced to 64-bit lanes: `PSHUFD`. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x08090a0b0c0d0e0f Disp=0x0001020304050607 Arith=OpVShuffle` | rejected | A general byte shuffle needs SSSE3 `PSHUFB` (open decision 11-A); selection scalarizes it. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x08 Arith=OpVShuffle` | rejected | Each index must be below twice the lane count. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x010000 Arith=OpVShuffle` | rejected | Index bytes past the last lane must be zero. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=0 Arith=OpVExtendUnsigned` | 12 | Widening extend: Bits is the result lane width; Imm 0 widens B's low quadword and Imm 1 its high one. Unsigned: `PXOR XMM0, XMM0`, `MOVDQA A, B` and `PUNPCKLBW A, XMM0`. |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=1 Arith=OpVExtendUnsigned` | 12 | `PUNPCKHWD` for the high half of 16-bit lanes. |
| `OpVector` | `V=A:3,B:3 Bits=64 Imm=0 Arith=OpVExtendUnsigned` | 8 | `PUNPCKLDQ` in place. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=1 Arith=OpVExtendSigned` | 16 | Signed: `PXOR XMM0, XMM0` and `PCMPGTB XMM0, B` make the sign mask, then `MOVDQA A, B` and `PUNPCKHBW A, XMM0`. |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=0 Arith=OpVExtendSigned` | 16 | `PCMPGTW` and `PUNPCKLWD`. |
| `OpVector` | `V=A:3,B:3 Bits=64 Imm=1 Arith=OpVExtendSigned` | 12 | `PCMPGTD` and `PUNPCKHDQ`. |
| `OpVector` | `V=A:3,B:4 Bits=8 Imm=0 Arith=OpVExtendSigned` | rejected | Bits must be 16, 32 or 64. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=2 Arith=OpVExtendUnsigned` | rejected | Imm must be 0 or 1. |

## Barriers

`OpBarrier` reads and writes no registers or flags. `Barrier` names the
guarantee; `Policy.Barrier` reports whether the target's instruction rests on
the instruction set or also on host configuration.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBarrier` | `Barrier=Speculation` | 3 | `LFENCE`. Platform: the host must make LFENCE dispatch-serializing. |
| `OpBarrier` | `Barrier=Memory` | 3 | `MFENCE`. |
| `OpBarrier` | `Barrier=Instruction` | unsupported | Code written by another thread needs a serializing instruction, and none leaves registers intact. |
| `OpBarrier` | `Barrier=Load` | 0 | No instruction: x86 keeps loads before later loads and stores. |
| `OpBarrier` | `Barrier=Store` | 0 | No instruction: x86 keeps stores before later stores. |
| `OpBarrier` | — | rejected | Barrier must name a guarantee. |

## Hints

`OpHint` emits the target's instruction for the `op.HintKind` in Imm. It
reads and writes no register, flag or memory.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpHint` | `Imm=1` | 2 | `PAUSE` (`F3 90`) for HintSpinPause. Cores before PAUSE run it as `REP NOP`. |
| `OpHint` | `Imm=2` | 1 | `NOP` (`90`) for HintNop. |
| `OpHint` | `Imm=0` | rejected | Imm must be an `op.HintKind`. |
| `OpHint` | `Imm=3` | rejected | Imm must be an `op.HintKind`. |

## Stack areas

`OpSlotAddress` writes to GP register A the address of spill slot Slot, as
`OpSpill` addresses it: 8*Slot(RSP), above the Go homes when there are any,
or 8*Slot(R10) without a platform stack. LEA writes no flags.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSlotAddress` | `A=0 Slot=0` | 8 | LEA RAX, [RSP+disp32]. |
| `OpSlotAddress` | `A=9 Slot=3` | 8 | LEA R9, [RSP+24]. |
| `OpSlotAddress` | `A=15 Slot=268435453` | 8 | The largest slot: the displacement stays below 2^31. |
| `OpSlotAddress` | `A=0 Slot=268435454` | rejected | Beyond the slot limit. |
| `OpSlotAddress` | `A=4 Slot=0` | rejected | A must not be RSP. |
| `OpSlotAddress` | `V=A:0 Slot=0` | rejected | A is a GP register. |

## Float passing

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCallC` | `Imm=2` | 8 | Imm counts the XMM argument registers the call uses (its signature's `abi.WordFloat` arguments), at most 8: `MOV EAX, Imm` sets AL for a variadic System V callee, then `CALL R11`. Imm=0 is the 5-byte `XOR EAX, EAX` form. |
| `OpCallC` | `Imm=8` | 8 | All eight XMM argument registers. |
| `OpCallC` | `Imm=9` | rejected | There are eight XMM argument registers. |
| `OpX87Result` | `V=A:3 Bits=64 Slot=0` | unsupported | 386 only: `machine.Visit` returns `ErrUnsupportedOperation`. C FP results already arrive in XMM0. |

## Prefetch

`OpPrefetch` hints an access at the address in GP register A, by the
`op.PrefetchKind` in Imm. It never faults, writes no register or flag, and has
no architectural effect.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpPrefetch` | `A=0 Imm=0` | 3 | `PREFETCHT0 [RAX]` (`0F 18 /1`) for PrefetchRead. |
| `OpPrefetch` | `A=0 Imm=1` | 3 | PrefetchWrite is also `PREFETCHT0`: `PREFETCHW` needs the PRFCHW CPUID bit. |
| `OpPrefetch` | `A=4 Imm=0` | 4 | RSP takes a SIB byte. |
| `OpPrefetch` | `A=5 Imm=0` | 4 | RBP takes a zero disp8. |
| `OpPrefetch` | `A=9 Imm=0` | 4 | R8-R15 add REX.B. |
| `OpPrefetch` | `A=12 Imm=1` | 5 | R12: REX.B and a SIB byte. |
| `OpPrefetch` | `A=13 Imm=0` | 5 | R13: REX.B and a zero disp8. |
| `OpPrefetch` | `A=0 Imm=2` | rejected | Imm must be an `op.PrefetchKind`. |
| `OpPrefetch` | `A=16 Imm=0` | rejected | A must be a GP register. |
| `OpPrefetch` | `V=A:1 Imm=0` | rejected | A must be a GP register. |


## Tail calls

`OpTailCall` ends a function with a C tail call. The arguments are in place
and the target is in the call-target register, as for `OpCallC`. It leaves
a frame of Imm bytes, as `OpFrameLeave` does (none when Imm is zero), and
jumps to the target, so the callee returns to this function's caller.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCallSymbol` | `Sym=callee` | 5 | CALL rel32 with a `RelocAMD64PCRel32` relocation at the displacement. The caller sets AL separately. |
| `OpTailCall` | `Imm=0` | 5 | `xor EAX, EAX; jmp R11`: AL = 0, as `OpCallC` sets it for a variadic callee. |
| `OpTailCall` | `Imm=32` | 12 | `add RSP, 32` first. Writes flags. |
| `OpTailCall` | `Imm=2097152` | rejected | Frame adjustments are bounded to 1 MiB. |

## Control

These operations read and write no flags. A is a GP register other than
RSP (4).

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpStackPointer` | `A=0` | 3 | `MOV RAX, RSP` (`48 89 E0`): A gets the stack pointer. |
| `OpStackPointer` | `A=9` | 3 | `MOV R9, RSP` (`49 89 E1`): R8-R15 set REX.B. |
| `OpStackPointer` | `A=4` | rejected | A must not be RSP. |
| `OpStackPointer` | `A=16` | rejected | A must be a GP register. |
| `OpSetStackPointer` | `A=0` | 3 | `MOV RSP, RAX` (`48 89 C4`): RSP gets A. |
| `OpSetStackPointer` | `A=12` | 3 | `MOV RSP, R12` (`4C 89 E4`): R8-R15 set REX.R. |
| `OpSetStackPointer` | `A=4` | rejected | A must not be RSP. |
| `OpLocalAddress` | `A=0 Imm=16` | 7 | `LEA RAX, [RIP+9]` (`48 8D 05 09 00 00 00`): A gets this instruction's address plus the signed byte offset Imm. RIP-relative addressing counts from the next instruction, so disp32 is Imm-7. |
| `OpLocalAddress` | `A=13 SImm=-2147483641` | 7 | `LEA R13, [RIP-0x80000000]` (`4C 8D 2D 00 00 00 80`): the most negative offset. |
| `OpLocalAddress` | `A=0 Imm=2147483654` | 7 | The largest offset: disp32 is 0x7fffffff. |
| `OpLocalAddress` | `A=0 SImm=-2147483642` | rejected | Imm-7 must fit in a signed 32-bit displacement. |
| `OpLocalAddress` | `A=0 Imm=2147483655` | rejected | Imm-7 must fit in a signed 32-bit displacement. |
| `OpLocalAddress` | `A=4 Imm=0` | rejected | A must not be RSP. |
| `OpJumpRegister` | `A=0` | 2 | `JMP RAX` (`FF E0`, FF /4): execution continues at the address in A. |
| `OpJumpRegister` | `A=11` | 3 | `JMP R11` (`41 FF E3`). |
| `OpJumpRegister` | `A=4` | rejected | A must not be RSP. |
| `OpTrap` | `Imm=0` | 2 | `UD2` (`0F 0B`): an invalid-opcode fault (SIGILL on Linux). |
| `OpTrap` | `Imm=1` | rejected | Imm must be 0. |

## Split prologue

These operations make Go's split prologue (`OpStackCheck`, see the
machine.OpStackCheck doc) and its slow path's call of
`runtime.morestack_noctxt` (`OpMoreStack`). `OpStackCheck` reads Imm, the
frame's stack-pointer drop F (0 to 1 MiB), and Disp, the PC of its branch
target (the doc's Label), relative to the code as branch targets are. Its size
depends on Imm alone, in three classes; an encoder rejects a Disp out of
reach. With x = Imm-128, it branches when `SP-x` (or `SP` when Imm <= 128) is below or
equal to `g.stackguard0`, unsigned, and for the large class also when the
subtraction wraps. g is R14 and `g.stackguard0` is at `[R14+16]`. R11, scratch
in both the Go and the C ABI, holds `SP-x`. The sequence writes the flags. The
branches are JBE/JB rel32, so Disp reaches anywhere in the rel32 range.
`OpMoreStack` is `CALL A`, which pushes the return address `morestack` reads;
it writes the flags and every register the runtime clobbers.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpStackCheck` | `Imm=128 Disp=64` | 10 | Small (Imm <= 128): `cmp RSP, [R14+16]; jbe Label` (`49 3B 66 10 0F 86 rel32`). |
| `OpStackCheck` | `Imm=0 Disp=64` | 10 | A frameless function takes the small class. |
| `OpStackCheck` | `Imm=4096 Disp=64` | 18 | Medium (Imm <= 4096): `lea R11, [RSP-x]; cmp R11, [R14+16]; jbe Label` (`4C 8D 9C 24 disp32`, `4D 3B 5E 10`, `0F 86 rel32`); the LEA always takes a disp32. |
| `OpStackCheck` | `Imm=4097 Disp=64` | 26 | Large: `mov R11, RSP; sub R11, x; jb Label; cmp R11, [R14+16]; jbe Label` (`49 89 E3`, `49 81 EB imm32`, `0F 82 rel32`, `4D 3B 5E 10`, `0F 86 rel32`). |
| `OpStackCheck` | `Imm=1048576 Disp=64` | 26 | The largest frame, 1 MiB. |
| `OpStackCheck` | `Imm=1048577 Disp=64` | rejected | Imm is bounded to 1 MiB. |
| `OpStackCheck` | `Imm=128 Disp=4294967296` | rejected | Label must be within the rel32 reach. |
| `OpMoreStack` | `A=11` | 3 | `call R11` (`41 FF D3`): A holds `runtime.morestack_noctxt`'s address. |
| `OpMoreStack` | `A=0` | 2 | `call RAX` (`FF D0`). |
| `OpMoreStack` | `A=4` | rejected | A must not be RSP. |
| `OpMoreStack` | `A=16` | rejected | A must be a GP register. |

## Atomics

`OpAtomic` performs the atomic `Arith` (`OpAtomicLoad` … `OpAtomicCompareSwap`)
at the naturally aligned address in B, `Bits` (8, 16, 32 or 64) wide, with the
`op.MemoryOrder` in Imm: a load also takes `MemoryOrderAcquire` (1) and a store `MemoryOrderRelease` (2); read-modify-writes and compare-and-swap take only `MemoryOrderSequential` (0). C is the operand (the
value of a store, the expected value of a compare-and-swap) and D the
replacement. A receives the old value zero-extended to 64 bits; a store does
not read A. Locked instructions, `XCHG` with memory included, are full
barriers, so every form is sequentially consistent. x86 loads acquire and
stores release, so an acquire load is the same `MOV` and a release store a
plain `MOV`, which does not write R11. Every form writes A only
in its last instruction, after reading its inputs, so A may equal B, C or D.
Neither A nor an input may be a fixed temporary of the form:

- Load has none.
- Store, Add and Swap use R11.
- And/Or/Xor uses RAX and R11.
- Compare-and-swap uses RAX.

8-bit forms always have a byte view: a REX prefix reaches SPL–DIL. Add,
compare-and-swap and And/Or/Xor write the arithmetic flags; loads, stores and
swaps do not. The And/Or/Xor loop branches only within the expansion
(rel8), so its size does not depend on the PC. Inputs hold values
zero-extended at `Bits`.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpAtomic` | `A=3 B=6 Bits=8 Arith=OpAtomicLoad` | 3 | `movzx A32, byte [B]`. A plain load is sequentially consistent on x86. |
| `OpAtomic` | `A=3 B=6 Bits=16 Arith=OpAtomicLoad` | 3 | `movzx A32, word [B]`. |
| `OpAtomic` | `A=3 B=6 Bits=32 Arith=OpAtomicLoad` | 2 | `mov A32, [B]` zero-extends. |
| `OpAtomic` | `A=3 B=6 Bits=64 Arith=OpAtomicLoad` | 3 | `mov A, [B]`. |
| `OpAtomic` | `A=3 B=12 Bits=64 Arith=OpAtomicLoad` | 4 | An R12 base adds a SIB byte. |
| `OpAtomic` | `A=3 B=6 Bits=64 Imm=1 Arith=OpAtomicLoad` | 3 | Acquire: the same `mov A, [B]`. |
| `OpAtomic` | `A=3 B=13 Bits=32 Arith=OpAtomicLoad` | 4 | An R13 base adds REX and a zero disp8. |
| `OpAtomic` | `B=6 C=7 Bits=8 Arith=OpAtomicStore` | 6 | `mov R11, C; xchg byte [B], R11B`. A is not read. |
| `OpAtomic` | `B=6 C=7 Bits=16 Arith=OpAtomicStore` | 7 | `mov R11, C; xchg word [B], R11W`. |
| `OpAtomic` | `B=6 C=7 Bits=32 Arith=OpAtomicStore` | 6 | `mov R11, C; xchg dword [B], R11D`. |
| `OpAtomic` | `B=6 C=7 Bits=64 Arith=OpAtomicStore` | 6 | `mov R11, C; xchg [B], R11`. |
| `OpAtomic` | `B=6 C=7 Bits=8 Imm=2 Arith=OpAtomicStore` | 3 | Release: `mov byte [B], C8`, with REX for DIL. R11 is not written. |
| `OpAtomic` | `B=6 C=7 Bits=16 Imm=2 Arith=OpAtomicStore` | 3 | `mov word [B], C16`. |
| `OpAtomic` | `B=6 C=7 Bits=32 Imm=2 Arith=OpAtomicStore` | 2 | `mov dword [B], C32`. |
| `OpAtomic` | `B=6 C=7 Bits=64 Imm=2 Arith=OpAtomicStore` | 3 | `mov [B], C`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=8 Arith=OpAtomicAdd` | 12 | `mov R11, C; lock xadd byte [B], R11B; movzx A32, R11B`. |
| `OpAtomic` | `A=6 B=3 C=7 Bits=8 Arith=OpAtomicAdd` | 12 | Any A: the `movzx` reads R11B. |
| `OpAtomic` | `A=6 B=6 C=7 Bits=64 Arith=OpAtomicAdd` | 11 | A may equal B, C or D: it is written last. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=16 Arith=OpAtomicAdd` | 13 | `mov R11, C; lock xadd word [B], R11W; movzx A32, R11W`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=32 Arith=OpAtomicAdd` | 11 | `mov R11, C; lock xadd dword [B], R11D; mov A32, R11D`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Arith=OpAtomicAdd` | 11 | `mov R11, C; lock xadd [B], R11; mov A, R11`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=8 Arith=OpAtomicSwap` | 10 | `mov R11, C; xchg byte [B], R11B; movzx A32, R11B`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=16 Arith=OpAtomicSwap` | 11 | `mov R11, C; xchg word [B], R11W; movzx A32, R11W`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=32 Arith=OpAtomicSwap` | 9 | `mov R11, C; xchg dword [B], R11D; mov A32, R11D`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Arith=OpAtomicSwap` | 9 | `mov R11, C; xchg [B], R11; mov A, R11`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=8 Arith=OpAtomicAnd` | 19 | `movzx EAX, byte [B]; L: mov R11, RAX; and R11D, C32; lock cmpxchg byte [B], R11B; jnz L; movzx A32, AL`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=16 Arith=OpAtomicOr` | 20 | The same loop with `or` and word accesses. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=32 Arith=OpAtomicXor` | 17 | The same loop with `xor`, dword accesses and `mov A32, EAX`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Arith=OpAtomicAnd` | 19 | The same loop at 64 bits, ending `mov A, RAX`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Arith=OpAtomicOr` | 19 | `or`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=8 Arith=OpAtomicXor` | 19 | `xor`. |
| `OpAtomic` | `A=3 B=6 C=7 D=8 Bits=8 Arith=OpAtomicCompareSwap` | 11 | `mov RAX, C; lock cmpxchg byte [B], D8; movzx A32, AL`. The swap happened exactly when A equals C. |
| `OpAtomic` | `A=3 B=6 C=7 D=8 Bits=16 Arith=OpAtomicCompareSwap` | 12 | `mov RAX, C; lock cmpxchg word [B], D16; movzx A32, AX`. |
| `OpAtomic` | `A=3 B=6 C=7 D=8 Bits=32 Arith=OpAtomicCompareSwap` | 10 | `mov RAX, C; lock cmpxchg dword [B], D32; mov A32, EAX`. |
| `OpAtomic` | `A=3 B=6 C=7 D=8 Bits=64 Arith=OpAtomicCompareSwap` | 11 | `mov RAX, C; lock cmpxchg [B], D; mov A, RAX`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=12 Arith=OpAtomicAdd` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpAtomic` | `A=3 B=16 C=7 Bits=64 Arith=OpAtomicAdd` | rejected | The address must be a GP register. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Imm=1 Arith=OpAtomicAdd` | rejected | Read-modify-writes take only `MemoryOrderSequential`. |
| `OpAtomic` | `A=3 B=6 Bits=64 Imm=2 Arith=OpAtomicLoad` | rejected | A load takes Sequential or Acquire. |
| `OpAtomic` | `B=6 C=7 Bits=32 Imm=1 Arith=OpAtomicStore` | rejected | A store takes Sequential or Release. |
| `OpAtomic` | `A=3 B=6 Bits=64 Imm=4 Arith=OpAtomicLoad` | rejected | Imm must be a defined `op.MemoryOrder`. |
| `OpAtomic` | `A=3 B=6 C=7 Bits=64 Arith=OpAdd` | rejected | Arith must be an atomic operation. |
| `OpAtomic` | `A=3 B=6 C=11 Bits=64 Arith=OpAtomicAdd` | rejected | R11 is the temporary of Add and Swap. |
| `OpAtomic` | `B=6 C=11 Bits=64 Arith=OpAtomicStore` | rejected | R11 is the store's temporary. |
| `OpAtomic` | `A=0 B=6 C=7 Bits=32 Arith=OpAtomicOr` | rejected | RAX is the loop's temporary. |
| `OpAtomic` | `A=7 B=6 C=7 D=8 Bits=32 Arith=OpAtomicCompareSwap` | 10 | A may equal C: `mov RAX, C` reads it first. |
| `OpAtomic` | `A=3 B=0 C=7 D=8 Bits=32 Arith=OpAtomicCompareSwap` | rejected | RAX holds the expected value. |

### Folded narrow integer memory

`Bits` 8, 16 or 32 selects the access width; loads zero-extend and stores
truncate. A byte access ignores byte order. Wider forms use native order.

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8` | 3 | zero-extending load |
| `OpStoreOffset` | `A=1 B=0 Bits=8` | 2 | truncating store |
| `OpLoadOffset` | `A=0 B=1 Bits=16` | 3 | zero-extending load |
| `OpStoreOffset` | `A=1 B=0 Bits=16` | 3 | truncating store |
| `OpLoadOffset` | `A=0 B=1 Bits=32` | 2 | zero-extending load |
| `OpStoreOffset` | `A=1 B=0 Bits=32` | 2 | truncating store |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2` | 4 | halfword indexed |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=4` | 3 | word indexed |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=2` | rejected | scale not access size |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0x80000000` | rejected | signed 32-bit displacement |

#### Narrow offset boundary matrix

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0xffffffff80000000` | 7 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=2147483647` | 7 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=2147483648` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=0xffffffff80000000` | 6 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=2147483647` | 6 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=2147483648` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=0xffffffff80000000` | 7 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=2147483647` | 7 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=2147483648` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xffffffff80000000` | 7 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=2147483647` | 7 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=2147483648` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=0xffffffff80000000` | 6 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=2147483647` | 6 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=2147483648` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=0xffffffff7fffffff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=0xffffffff80000000` | 6 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=2147483647` | 6 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=2147483648` | rejected | boundary |

#### Narrow indexed scale and byte-order matrix

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=1` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=2` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=1` | 3 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=2` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=8 BigEndian` | 3 | byte order |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=1` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=4` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=1` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=2` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=4` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=16 BigEndian` | rejected | byte order |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=1` | 3 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=4` | 3 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=2` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=1` | 3 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=4` | 3 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=2` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=32 BigEndian` | rejected | byte order |

### Sign-extending narrow loads

`Arith=OpSignExtend` on a general load sign-extends the loaded Bits to 64
bits: `movsx r64, m8/m16` or `movsxd r64, m32`, which always carry REX.W.
Displacements and scales are those of the zero-extending loads above.

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8 Arith=OpSignExtend` | 4 | `movsx r64, byte`; one byte more than `movzx` |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Arith=OpSignExtend` | 4 | `movsx r64, word` |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Arith=OpSignExtend` | 3 | `movsxd r64, dword` |
| `OpLoadOffset` | `A=8 B=13 Bits=8 Arith=OpSignExtend` | 5 | R13 base adds a zero disp8 |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=0x80000000 Arith=OpSignExtend` | rejected | signed 32-bit displacement |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2 Arith=OpSignExtend` | 5 | `movsx r64, word [B + C*2]` |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=4 Arith=OpSignExtend` | 4 | `movsxd r64, dword [B + C*4]` |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Arith=OpShiftLeft` | rejected | Arith is 0 or OpSignExtend |
| `OpLoadOffset` | `V=A:1 B=1 Bits=32 Arith=OpSignExtend` | rejected | general destinations only |
| `OpLoadOffset` | `A=0 B=1 Bits=16 BigEndian Arith=OpSignExtend` | rejected | byte order, as for zero-extending loads |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Arith=OpSignExtend` | rejected | loads only |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=1 Arith=OpSignExtend` | rejected | loads only |
| `OpLoadOffset` | `A=0 B=1 Arith=OpSignExtend` | rejected | 8, 16 or 32 bits |

### Scalar FP data memory

| Operation | Operands | Bytes | Encoding |
| --- | --- | --- | --- |
| `OpLoad32` | `V=A:1 B=2` | 4 | MOVSS load. |
| `OpStore32` | `A=2 V=B:1` | 4 | MOVSS store. |
| `OpLoad64` | `V=A:1 B=2` | 4 | MOVSD load. |
| `OpStore64` | `A=2 V=B:1` | 4 | MOVSD store. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=127` | 5 | Signed byte displacement. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=128` | 8 | Signed word displacement. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0x80000000` | rejected | Beyond signed 32-bit displacement. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=4` | 5 | Scaled indexed MOVSS. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=8` | 5 | Scaled indexed MOVSD. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=16` | rejected | No FP halfword form. |
| `OpLoad64` | `V=A:1 B=2 BigEndian` | rejected | Native byte order only. |

### FP displacement boundary cases

| Operation | Operands | Bytes | Meaning |
| --- | --- | --- | --- |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0xffffffff80000000` | 8 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0xffffffff80000000` | 8 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0xffffffff7fffffff` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0xffffffff7fffffff` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0x7fffffff` | 8 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0x7fffffff` | 8 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0x80000000` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0x80000000` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0xffffffff80000000` | 8 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0xffffffff80000000` | 8 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0xffffffff7fffffff` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0xffffffff7fffffff` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0x7fffffff` | 8 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0x7fffffff` | 8 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0x80000000` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0x80000000` | rejected | FP displacement boundary. |

### FP indexed scale and bank cases

| Operation | Operands | Bytes | Meaning |
| --- | --- | --- | --- |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=1` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=1` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=2` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=2` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=4` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=4` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=8` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=8` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=1` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=1` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=2` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=2` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=4` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=4` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=8` | 5 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=8` | 5 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 V=B:2 C=3 Bits=32 Imm=1` | rejected | Base must be general. |
| `OpStoreAddress` | `A=2 V=B:3 V=C:1 Bits=32 Imm=1` | rejected | Index must be general. |

### FP memory review coverage

| Operation | Operands | Bytes | Meaning |
| --- | --- | --- | --- |
| `OpLoadOffset` | `V=A:1 B=2 Bits=8` | rejected | Narrow FP data is not supported. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=16` | rejected | Narrow FP data is not supported. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 BigEndian` | rejected | FP memory requires native byte order. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 BigEndian` | rejected | FP memory requires native byte order. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=8` | rejected | Narrow FP data is not supported. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=16` | rejected | Narrow FP data is not supported. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 BigEndian` | rejected | FP memory requires native byte order. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 BigEndian` | rejected | FP memory requires native byte order. |
| `OpLoad32` | `V=A:1 V=B:2` | rejected | An FP base is invalid. |
| `OpLoadOffset` | `V=A:1 V=B:2 Bits=32` | rejected | An FP base is invalid. |

## Packed estimates, AVX register clears and optional crypto intrinsics

| Op | Operands | Bytes | Meaning |
|---|---|---|---|
| `OpIntrinsic` | `V=A:3,B:4 Bits=32 Imm=106` | 3 | RCPPS XMM3, XMM4. |
| `OpIntrinsic` | `V=A:3,B:4 Bits=32 Imm=107` | 3 | RSQRTPS XMM3, XMM4. |
| `OpVZeroUpper` | `CPU=avx` | 3 | VZEROUPPER. |
| `OpVZeroAll` | `CPU=avx` | 3 | VZEROALL. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sse4.2 A=0 B=0 C=1 Bits=8 Imm=1` | 5 | CRC32 EAX, CL. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sse4.2 A=0 B=0 C=1 Bits=16 Imm=1` | 6 | CRC32 EAX, CX. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sse4.2 A=0 B=0 C=1 Bits=32 Imm=1` | 5 | CRC32 EAX, ECX. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sse4.2 A=0 B=0 C=1 Bits=64 Imm=1` | 6 | CRC32 RAX, RCX. |
| `OpIntrinsic` | `Tag=nyanjit_crypto A=0 B=0 C=1 Bits=32 Imm=1` | rejected | Requires sse4.2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=22` | 5 | SHA1RNDS4. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=2` | 4 | SHA1NEXTE. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=3` | 4 | SHA1MSG1. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=4` | 4 | SHA1MSG2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4,D:5 Bits=32 Imm=5` | 8 | MOVDQA XMM0, XMM5 followed by SHA256RNDS2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=6` | 4 | SHA256MSG1. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha V=A:3,B:3,C:4 Bits=32 Imm=7` | 4 | SHA256MSG2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sse4.2,sha,pclmulqdq V=A:3,B:3,C:4 Bits=8 Imm=18` | rejected | The AES IDs (18 through 21) follow the Arm instructions and have no amd64 form; AES-NI rounds differ. |
