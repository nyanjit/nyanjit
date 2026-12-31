# arm64 instruction forms

This table is the arm64 (AArch64) contract for allocated `machine.Instruction`
values. Every example row is assembled by `backend/target/forms_test.go`.

The table assumes the following:

- The byte assembler is built with `NewByteAssembler(abi.StackPlatform, 0)`:
  the platform stack is in use and there are no Go argument homes. The link
  register is stored at 0(SP). Spill slot n is at 8*(n+1)(SP).
- The baseline CPU is ARMv8.0-A with FP and Advanced SIMD (NEON). The only
  optional extension encoded is PMULL, for `OpVCarrylessMul`; compilation
  selects it only for a CPU profile with `pmull`. Every instruction word is 4
  bytes, so all sizes are multiples of 4.
- Each example is assembled alone at PC 0. Branch and literal targets are
  absolute PCs: in `Imm` for branches, and in `Disp` for literal loads.
- The encoder is the same for the C and Go ABI flavors. Frames follow the
  AAPCS64 and Go layout: LR at 0(SP), and the caller's FP stored just below the
  incoming SP.
- `Bits` is the semantic width. A `Bits` value of 8, 16 or 32 selects the
  32-bit (W) register view, and 64 selects the X view. Where noted, `Bits=0`
  means the native 64-bit width.

GP registers are numbered 0..30 for X0..X30 (see `Policy.RegisterName`).
Encoders accept number 31, but it encodes SP or XZR depending on the
instruction field, so the allocator never assigns it. Registers 32 and above
are rejected wherever a GP operand is expected. X8 is the workspace register.
X16 and X17 are expansion temporaries (IP0/IP1), and X16 holds the target of
`OpCallC` and `OpCallGo`. X29 is the frame pointer and X30 the link register.

FP and vector registers are `backend.VectorRegister(n)`, which is 64+n, for
V0..V31 (written `V=A:n` in the examples). V16, V17 and V18 are expansion
temporaries for FP forms that take GP operands. V30 and V31 are vector
expansion temporaries. The allocatable vector homes are V0..V7 and V19..V29.

`PhysicalSize(ins, stack, goHomes)` is the authority for the size of any form
not listed here. It returns 0 for a form it rejects, and also for an empty move.

## Register views and overlays

Scalar S/D and vector Q/V views are aliased register files: S n, D n and
Q n address the low part of V n. X/W views address the same GP storage.
Number 31 is an overlaid register: memory bases and arithmetic-immediate
sources name SP (WSP for a W field), while shifted-register sources and
discard destinations name XZR/WZR. Logical-immediate destinations name SP
unless their encoding sets flags. Listings follow each encoded field.
`Policy.RegisterName(31)` returns the descriptive name `SP/XZR`; number 31
never belongs to a register set. Forms that require an ordinary GP register
reject 31 with an `overlaid register` error naming the `xn` field.

## Constants and moves

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpConst` | `A=0 Imm=0` | 4 | A is GP. One MOVZ/MOVN, plus one MOVK for each further 16-bit half. MOVN is chosen when more halves are 0xffff than zero. A value below 2^32 with a 0xffff half, which would take MOVZ and MOVK, is one 32-bit MOVN (W form) instead, which zeroes bits 32-63; 0xffff and 0xffff0000 stay one MOVZ. |
| `OpConst` | `A=0 Imm=0xffff` | 4 | One MOVZ. |
| `OpConst` | `A=0 Imm=0x12345` | 8 | MOVZ plus MOVK. |
| `OpConst` | `A=0 Imm=0xffffffffffff1234` | 4 | One MOVN. |
| `OpConst` | `A=0 Imm=0xffffffff` | 4 | One 32-bit MOVN (W form), which zeroes bits 32-63. |
| `OpConst` | `A=0 Imm=0xffff1234` | 4 | MOVN W0, #0xedcb. |
| `OpConst` | `A=0 Imm=0x1234ffff` | 4 | MOVN W0, #0xedcb, LSL #16. |
| `OpConst` | `A=0 Imm=0x1ffffffff` | 8 | Not below 2^32: MOVN plus MOVK. |
| `OpConst` | `A=0 Imm=0x123456789abcdef0` | 16 | Four halves: MOVZ plus three MOVK. |
| `OpConst` | `V=A:0 Bits=64 Imm=0x3ff0000000000000` | 4 | A is an FP register: FMOV Dd, #imm8 (Sd for Bits=32), which also zeroes the rest of the vector register. Imm is the Bits-wide bit pattern; only patterns FMOV's 8-bit immediate encodes are accepted: ±(16+m)/16 × 2^e for m 0..15 and e -3..4 (magnitudes 0.125 to 31.0). |
| `OpConst` | `V=A:1 Bits=32 Imm=0xc1f80000` | 4 | FMOV S1, #-31.0. |
| `OpConst` | `V=A:0 Bits=64 Imm=0x406fe00000000000` | rejected | 255.0 has no 8-bit FMOV immediate. |
| `OpConst` | `V=A:0 Bits=64 Imm=0` | rejected | 0.0 has no FMOV immediate; use `OpVector` `OpVZero`. |
| `OpConst` | `V=A:0 Bits=32 Imm=0x3ff0000000000000` | rejected | Imm must fit in Bits. |
| `OpConst` | `V=A:0 Imm=0x3ff0000000000000` | rejected | Bits must be 32 or 64 for an FP register. |
| `OpSymbol` | `A=0 Sym=callee` | 16 | A is GP. Always MOVZ plus three MOVK, with a `RelocARM64WideMoves` relocation at the first word. |
| `OpSymbol` | `A=32 Sym=callee` | rejected | A must be a GP register (0..31). |
| `OpMove` | `A=0 B=1` | 4 | A = B, as ORR from XZR. A and B are GP. |
| `OpMove` | `A=3 B=3` | 0 | A move to itself emits nothing. |
| `OpMove` | `A=0 V=B:1` | rejected | GP only. Use `OpFloatMove` or `OpVectorMove` for the vector bank. |

## Integer arithmetic

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBinary` | `A=0 B=1 C=2 Bits=64 Arith=OpAdd` | 4 | A = B op C. Arith is OpAdd, OpSub, OpMul, OpAnd, OpOr or OpXor. Bits is 0 (native 64), 8, 16, 32 or 64. OpAdd, OpSub and OpAnd use the flag-setting ADDS/SUBS/ANDS forms. Any aliasing is allowed. |
| `OpBinary` | `A=0 B=1 C=2 Bits=32 Arith=OpSub PreserveFlags` | 4 | Plain ADD/SUB/AND, leaving NZCV unchanged. Dead-flag elision selects it where no path reads the flags. OpMul, OpOr and OpXor never write flags. |
| `OpBinary` | `A=0 B=0 C=1 Bits=32 Arith=OpMul` | 4 | MADD with XZR. Widths below 64 use the W form. |
| `OpBinary` | `A=0 B=1 C=2 Arith=OpXor` | 4 | Bits=0 is the native 64-bit form. |
| `OpBinary` | `A=0 B=1 C=2 Bits=64 Arith=OpShiftLeft` | rejected | Only the six arithmetic and logical operations are accepted. |
| `OpBinary` | `A=0 B=1 C=2 Bits=24 Arith=OpAdd` | rejected | Bits must be 0, 8, 16, 32 or 64. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=4095 Bits=64 Arith=OpAdd` | 4 | A = B op Imm. OpAdd and OpSub take an unsigned imm12, optionally shifted left by 12, and set flags (ADDS/SUBS) unless PreserveFlags. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0x7ff000 Bits=64 Arith=OpSub` | 4 | An imm12 shifted left by 12. |
| `OpBinaryImmediate` | `A=0 B=1 SImm=-16 Bits=32 Arith=OpAdd` | 4 | A negative immediate swaps ADD and SUB. The magnitude must still fit imm12 or imm12<<12. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=4097 Bits=64 Arith=OpAdd` | rejected | Fits neither imm12 nor imm12<<12. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0xff00 Bits=64 Arith=OpAnd` | 4 | OpAnd (ANDS), OpOr and OpXor take an AArch64 logical bitmask immediate. Widths below 64 try the 32-bit pattern first. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0xff00 Bits=64 Arith=OpAnd PreserveFlags` | 4 | Plain ADD/SUB/AND, leaving NZCV unchanged. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=1 Bits=64 Arith=OpAdd PreserveFlags` | rejected | Without the S bit register 31 is SP as the destination, so XZR keeps ADDS/SUBS/ANDS. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0x5555555555555555 Bits=64 Arith=OpOr` | 4 | A repeating 2-bit pattern is encodable. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0x1234 Bits=64 Arith=OpXor` | rejected | Not a rotated run of ones. Use a register `OpBinary`. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0 Bits=64 Arith=OpAnd` | rejected | 0 and all-ones are never logical immediates. |
| `OpBinaryImmediate` | `A=0 B=1 SImm=-1 Bits=64 Arith=OpXor` | 4 | An XOR with all ones, which has no logical immediate, is MVN Xd, Xn (ORN Xd, XZR, Xn). Below 64 bits Imm's low 32 bits are read, as for a logical immediate: all ones there is MVN Wd, Wn (W form), unless Imm also encodes, as 0xffffffff does. It writes no flags. |
| `OpBinaryImmediate` | `A=0 B=1 SImm=-1 Bits=32 Arith=OpXor` | 4 | MVN W0, W1, which zeroes bits 32-63. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=0xffffffff Bits=32 Arith=OpXor` | 4 | The 64-bit pattern of 32 ones: EOR X0, X1, #0xffffffff. |
| `OpBinaryImmediate` | `A=0 B=1 SImm=-1 Bits=64 Arith=OpOr` | rejected | Only OpXor takes MVN. |
| `OpBinaryImmediate` | `A=0 B=1 Imm=3 Bits=64 Arith=OpMul` | rejected | There is no multiply-immediate form. |
| `OpBinaryCarry` | `A=0 B=1 C=2 Arith=OpAdd` | 4 | Compatibility form. Visit rewrites it to `OpWordCarry` with Bits=32 and CarryFlags, which emits a single ADCS/SBCS W. Arith is OpAdd or OpSub. |
| `OpBinaryCarry` | `A=0 B=1 C=2 Arith=OpMul` | rejected | Arith must be OpAdd or OpSub. |
| `OpInc` | `A=0 B=0` | unsupported | Not implemented. Use `OpBinaryImmediate` OpAdd. |
| `OpDec` | `A=0 B=1` | 4 | A = B - 1 with SUBS, which writes NZCV. |
| `OpDec` | `A=0 B=1 PreserveFlags` | 4 | Plain SUB, leaving NZCV unchanged. |
| `OpDec` | `A=0 B=32` | rejected | GP registers only. |
| `OpNarrow` | `A=0 B=1 Imm=8` | 4 | A = zero-extended low Imm bits of B (UBFM). Imm is 1..64. |
| `OpNarrow` | `A=0 B=1 Imm=0` | rejected | Imm must be 1..64. |
| `OpNarrow` | `A=0 B=1 Imm=27 Disp=12` | 4 | A = the Imm bits of B starting at bit Disp, zero-extended (UBFX, a UBFM alias). Imm 1..64, Disp+Imm <= 64. Disp 0 is the existing form. |
| `OpNarrow` | `A=0 B=1 Imm=1 Disp=63` | 4 | The top bit alone. |
| `OpNarrow` | `A=0 B=1 Imm=60 Disp=5` | rejected | Disp+Imm is above 64. |
| `OpNarrow` | `A=0 B=1 Imm=0 Disp=5` | rejected | Imm must be 1..64. |
| `OpSignExtend` | `A=0 B=1 Imm=32` | 4 | A = sign-extended low Imm bits of B (SBFM). Imm is 1..64. |
| `OpSignExtend` | `A=0 B=1 Imm=65` | rejected | Imm must be 1..64. |
| `OpSignExtend` | `A=0 B=1 Imm=8 Bits=32` | 4 | Bits 32: SBFM of the W registers (`sxtb w`), which zeroes bits 32-63. Imm is 1..31. |
| `OpSignExtend` | `A=0 B=1 Imm=16 Bits=32` | 4 | `sxth w`. |
| `OpSignExtend` | `A=0 B=1 Imm=32 Bits=32` | rejected | Imm must be below Bits. |
| `OpSignExtend` | `A=0 B=1 Imm=8 Bits=16` | rejected | Bits is 0, 32 or 64. |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Bits=64 SignedIndex` | 4 | ADD X0, X1, W2, SXTW #2 (8B22C820). |
| `OpScaled` | `A=0 B=1 C=2 Imm=8` | 4 | A = B + C*Imm (ADD with shifted register). Imm is a nonzero power of two. Disp must be 0. |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Bits=32` | 4 | ADD W(A), W(B), W(C), LSL #2: the 32-bit form, whose result is zero-extended. Imm is at most 1<<31. Bits 0 or 64 is the X form. |
| `OpScaled` | `A=0 B=1 C=2 Imm=256 Arith=OpOr` | 4 | ORR A, B, C, LSL #8: Arithmetic selects ADD (OpAdd, or unset), SUB (OpSub, X only), AND (OpAnd), ORR (OpOr) or EOR (OpXor), each with C shifted left by log2(Imm). |
| `OpScaled` | `A=0 B=1 C=2 Imm=128 Arith=OpXor Bits=32` | 4 | EOR W(A), W(B), W(C), LSL #7: the W form, whose result is zero-extended. |
| `OpScaled` | `A=0 B=1 C=2 Imm=8 Arith=OpAnd` | 4 | AND A, B, C, LSL #3. It sets no flags. |
| `OpScaled` | `A=0 B=1 C=2 Imm=8 Arith=OpSub` | 4 | SUB X0, X1, X2, LSL #3. X form only. Flags unchanged. |
| `OpScaled` | `A=0 B=1 C=2 Imm=8 Arith=OpSub Bits=32` | rejected | Shifted SUB requires the X form. |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Bits=16` | rejected | Bits is 0, 32 or 64. |
| `OpScaled` | `A=0 B=1 C=2 Imm=3` | rejected | The scale must be a power of two. |
| `OpScaled` | `A=0 B=1 C=2 Imm=8 Disp=8` | rejected | No displacement. |
| `OpMulAdd` | `A=0 B=1 C=2 D=3` | 4 | A = B + C*D (MADD, 64-bit). All operands are GP. |
| `OpMulHigh` | `A=0 B=1 C=2 Bits=64` | 4 | A = high Bits of unsigned B*C. Bits=64 is UMULH. |
| `OpMulHigh` | `A=0 B=1 C=2 Bits=32` | 8 | For 8, 16 and 32, MUL then LSR by Bits. The operands must already be zero-extended to Bits. |
| `OpMulHigh` | `A=0 B=1 C=2 Bits=24` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpMulHighSigned` | `A=0 B=1 C=2 Bits=64` | 4 | A = high Bits of signed B*C. Bits=64 is SMULH. |
| `OpMulHighSigned` | `A=0 B=1 C=2 Bits=32` | 8 | SMULL of the W registers, then LSR X by 32. |
| `OpMulHighSigned` | `A=0 B=1 C=2 Bits=16` | 16 | For 8 and 16, SXTB/SXTH of B and C into W16 and W17, a 32-bit MUL, then UBFX of bits [Bits, 2*Bits). Clobbers X16 and X17. |
| `OpMulHighSigned` | `A=0 B=1 C=2 Bits=24` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpMulWide` | `A=1` | rejected | 386 only: `machine.Visit` returns `ErrUnsupportedOperation`. Use `OpMulHigh`. |
| `OpCarryBit` | `A=0 B=1 C=2 Bits=64 Arith=OpAdd` | 8 | A = carry out of B+C (ADDS into X16, then CSET HS). For OpSub, A = borrow of B-C (SUBS, then CSET LO). Bits is 32 or 64. Clobbers X16. |
| `OpCarryBit` | `A=0 Bits=64 Arith=OpAdd Carry=3` | 4 | CarryFlags: CSET from the live NZCV only. |
| `OpCarryBit` | `A=0 B=1 C=2 Bits=16 Arith=OpAdd` | rejected | Bits must be 32 or 64. |
| `OpWordCarry` | `A=0 B=1 C=2 Bits=64 Arith=OpAdd Carry=3` | 4 | CarryFlags: A = B + C + C-flag (ADCS). For OpSub, SBCS uses the AArch64 no-borrow convention. |
| `OpWordCarry` | `A=0 B=1 C=2 D=3 E=4 Bits=64 Arith=OpAdd Carry=2` | 8 | CarryOperands: first ADDS/SUBS X16, D, E recomputes the carry from the low words. Clobbers X16. |
| `OpWordCarry` | `A=0 B=1 C=2 D=3 Bits=32 Arith=OpSub Carry=0` | 12 | CarryValue or CarryBitValue (Carry=0 or 1): AND X16, D, #1, then a CMP that sets C, then SBCS/ADCS. Clobbers X16. |
| `OpWordCarry` | `A=0 B=1 C=2 Bits=64 Arith=OpAdd Carry=4` | rejected | CarryMode must be 0..3. |
| `OpAndNot` | `A=0 B=1 C=2 Bits=64` | 4 | A = B &^ C: BIC (shifted register), which writes no flags. Bits is 8, 16, 32 or 64; 32 or less is the W form. |
| `OpAndNot` | `A=0 B=1 C=2 Bits=32` | 4 | BIC W0, W1, W2, which zeroes bits 32-63. |
| `OpAndNot` | `A=0 B=1 C=2 Bits=0` | rejected | Bits required. |
| `OpDivide` | `A=0 B=1 C=2 Bits=64 Arith=OpDiv` | 4 | A = B / C (UDIV; OpDivSigned is SDIV). Arith is OpDiv, OpDivSigned, OpRem or OpRemSigned. Bits is 8, 16, 32 or 64, and 32 or less uses the W form. Imm is the `op.DivisionSemantics`; DivisionZero (0) and DivisionUnchecked (2) are the bare instructions, which give x/0 = 0 and MIN/-1 = MIN. Any aliasing is allowed. |
| `OpDivide` | `A=1 B=1 C=2 Bits=32 Arith=OpRem` | 8 | A = B - (B/C)*C: UDIV into X16, then MSUB, which gives x%0 = x and MIN%-1 = 0. Clobbers X16. |
| `OpDivide` | `A=0 B=1 C=2 Bits=64 Arith=OpDivSigned Imm=1` | 12 | DivisionAllOnes: CMP C, #0 before the division, then CSINV A, A, ZR, NE writes all ones for a zero divisor. Writes NZCV. Remainders need no fixup. |
| `OpDivide` | `A=0 B=1 C=2 Bits=16 Arith=OpDiv Imm=1` | 16 | Below 32, a final UXTB/UXTH trims the all-ones quotient to Bits. |
| `OpDivide` | `A=0 B=1 C=0 Bits=8 Arith=OpRemSigned` | 20 | Narrow signed: SXTB/SXTH B and C into W16 and W17, 32-bit SDIV and MSUB into A, then UXTB/UXTH. The operands must be zero-extended. Clobbers X16 and X17. |
| `OpDivide` | `A=0 B=1 C=2 Bits=8 Arith=OpDivSigned Imm=1` | 24 | Narrow signed all-ones quotient: CMP, two sign extensions, SDIV, CSINV and UXTB. |
| `OpDivide` | `A=0 B=1 C=2 Bits=64 Arith=OpDiv Imm=3` | rejected | Imm must be a defined `op.DivisionSemantics`. |
| `OpDivide` | `A=0 B=1 C=2 Bits=24 Arith=OpDiv` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpDivide` | `A=0 B=1 C=2 Bits=64 Arith=OpMul` | rejected | Arith must be a division or remainder. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpLeadingZeros` | 4 | CLZ. Bits=32 uses the W form. |
| `OpCountZeros` | `A=0 B=1 Bits=16 Arith=OpLeadingZeros` | 8 | Below 32: CLZ W, then SUB #(32-Bits). The input must be zero-extended. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpTrailingZeros` | 8 | RBIT then CLZ. |
| `OpCountZeros` | `A=0 B=1 Bits=8 Arith=OpTrailingZeros` | 20 | Below 32: RBIT, CLZ, CMP, MOV W16 and CSEL clamp the count to Bits. Clobbers X16 and writes NZCV. |
| `OpCountZeros` | `A=0 B=1 Bits=64 Arith=OpAdd` | rejected | Arith must be OpLeadingZeros or OpTrailingZeros. |

## Shifts

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpShift` | `A=0 B=1 Imm=3 Bits=64 Arith=OpShiftLeft` | 4 | A = B shifted by the constant Imm (a UBFM/SBFM/EXTR alias). Arith is OpShiftLeft, OpShiftRight, OpShiftRightArithmetic, OpRotateLeft or OpRotateRight. Bits is 8, 16, 32 or 64. Imm < Bits. |
| `OpShift` | `A=0 B=0 Imm=31 Bits=32 Arith=OpShiftRightArithmetic` | 4 | Widths below 64 use the W form, except arithmetic right shifts of 8 and 16 bits, which use a 64-bit SBFM. |
| `OpShift` | `A=0 B=1 Imm=5 Bits=32 Arith=OpRotateRight` | 4 | ROR (EXTR). Bits 32 uses the W form. Bits 8, 16 and 64 use the 64-bit X form. |
| `OpShift` | `A=0 B=1 Imm=64 Bits=64 Arith=OpShiftLeft` | rejected | Imm must be less than Bits. |
| `OpShift` | `A=0 B=1 Imm=1 Bits=64 Arith=OpAdd` | rejected | Arith must be a shift or rotate. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=64 Arith=OpShiftLeft` | 12 | A = B shifted by register C, saturating: a count of Bits or more gives 0. Emits CMP, LSLV and CSEL. Writes NZCV. A may alias B or C. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=32 Arith=OpShiftRight` | 16 | Below 64, a trailing UBFM narrows the result to Bits. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=64 Arith=OpShiftRightArithmetic` | 16 | ASR X17 makes the sign fill for counts of Bits or more. Clobbers X17. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=32 Arith=OpShiftRightArithmetic` | 24 | Below 64, the value is first sign-extended into X16. Clobbers X16 and X17. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=64 Arith=OpRotateRight` | 4 | Rotates are taken modulo Bits. RORV. Flags are unchanged. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=64 Arith=OpRotateLeft` | 8 | NEG X17, then RORV. Clobbers X17. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=8 Arith=OpRotateLeft` | 24 | Below 32, the value is replicated into W16 (a MOV plus one ORR per doubling) and narrowed after the rotate. Clobbers X16 and X17. |
| `OpShiftBy` | `A=0 B=1 C=2 Bits=24 Arith=OpShiftLeft` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpShiftByModulo` | `A=0 B=1 C=2 Bits=64 Arith=OpShiftLeft` | 4 | A = B shifted by register C modulo Bits. LSLV (LSRV, ASRV), which takes the count modulo 64. Flags are unchanged. A may alias B or C. |
| `OpShiftByModulo` | `A=0 B=1 C=2 Bits=32 Arith=OpShiftRightArithmetic` | 4 | The W form takes the count modulo 32 and zero-extends the result. |
| `OpShiftByModulo` | `A=0 B=1 C=2 Bits=8 Arith=OpShiftRightArithmetic` | 16 | Below 32, `AND W17, C, #Bits-1` masks the count; arithmetic shifts sign-extend into X16 first, and shifts other than a logical right one narrow the result. Clobbers X16 and X17. |
| `OpShiftByModulo` | `A=0 B=1 C=2 Bits=16 Arith=OpShiftRight` | 8 | B must be zero-extended. |
| `OpShiftByModulo` | `A=0 B=1 C=2 Bits=64 Arith=OpRotateLeft` | rejected | Arith must be a shift. |

## Bit-field insert

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=4 Disp=4 Bits=8` | 4 | A = B with its Imm bits from bit Disp replaced by the low Imm bits of C: BFI, a BFM alias. Bits is 8, 16, 32 or 64; 8, 16 and 32 use the W form, which zero-extends. Imm is 1..Bits and Disp+Imm at most Bits. B must be zero-extended; C's other bits are ignored. Flags are unchanged. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=3 Disp=0 Bits=32` | 4 | Disp 0 is the BFXIL alias. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=8 Disp=40 Bits=64` | 4 | Bits 64 is the X form. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=1 Disp=63 Bits=64` | 4 | The top bit alone. |
| `OpBitFieldInsert` | `A=0 B=0 C=31 Imm=4 Disp=4 Bits=32` | 4 | Register 31 is WZR/XZR in every field, so C=31 clears the field. |
| `OpBitFieldInsert` | `A=0 B=2 C=1 Imm=4 Disp=4 Bits=32` | 8 | When A differs from B, MOV A, B (X form) comes first. |
| `OpBitFieldInsert` | `A=1 B=2 C=1 Imm=4 Disp=4 Bits=32` | 12 | A is C and not B: MOV X16, C, then MOV A, B and BFI from X16. Clobbers X16. |
| `OpBitFieldInsert` | `A=1 B=16 C=1 Imm=4 Disp=4 Bits=32` | 12 | When B or C is X16, C goes to X17 instead. Clobbers X17. |
| `OpBitFieldInsert` | `A=16 B=1 C=16 Imm=4 Disp=4 Bits=32` | 12 | MOV X17, X16, then MOV X16, X1 and BFI from X17. |
| `OpBitFieldInsert` | `A=17 B=16 C=17 Imm=4 Disp=4 Bits=32` | rejected | A is C and not B, and B and C are X16 and X17: no scratch register is left. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=0 Disp=4 Bits=32` | rejected | Imm must be 1..Bits. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=8 Disp=28 Bits=32` | rejected | Disp+Imm is above Bits. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=4 Disp=4 Bits=24` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpBitFieldInsert` | `A=0 B=0 C=1 Imm=4 Disp=4 Bits=0` | rejected | Bits is required. |
| `OpBitFieldInsert` | `A=0 B=0 V=C:1 Imm=4 Disp=4 Bits=32` | rejected | GP registers only. |

## Selects

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSelect` | `A=0 B=1 C=2 D=3` | 8 | A = B != 0 ? C : D. Emits CMP B, #0 and CSEL NE. Writes NZCV. |
| `OpSelect` | `A=0 B=1 C=2 D=40` | rejected | All operands are GP. |
| `OpSelectFlags` | `A=0 C=2 D=3 Cond=Less` | 4 | A = condition ? C : D, from the live NZCV (CSEL). B is ignored. Cond is Equal through Above, Sign or NotSign. |
| `OpSelectFlags` | `A=0 C=2 D=3 Cond=Sign` | 4 | Sign and NotSign map to MI and PL. |
| `OpSelectFlags` | `A=0 C=2 D=3 Cond=Overflow` | 4 | Overflow and NotOverflow map to VS and VC. |
| `OpSelectFlags` | `A=0 C=2 D=3 Cond=Carry` | rejected | The Carry and Carry32 conditions are not accepted (condition < 12). |

## Memory

All plain memory forms use the native little-endian order. `BigEndian` is
rejected; `OpLoad8` and `OpStore8` ignore the byte order.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLoad64` | `A=0 B=1` | 4 | A = [B] (LDR X). There is no displacement. |
| `OpLoad64` | `A=0 B=1 BigEndian` | rejected | Native order only. |
| `OpStore64` | `A=1 B=0` | 4 | [A] = B (STR X). |
| `OpLoad8` | `A=0 B=1` | 4 | A = zero-extended byte [B] (LDRB). |
| `OpStore8` | `A=1 B=0` | 4 | [A] = low byte of B (STRB). |
| `OpStore8` | `A=1 V=B:0` | rejected | GP registers only. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=1 Bits=16 SignedIndex` | 4 | LDRH W0, [X1, W2, SXTW] (7862C820). |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=4 Bits=32 SignedIndex` | 4 | LDR W0, [X1, W2, SXTW #2] (B862D820). |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=8 Bits=64 SignedIndex` | 4 | LDR X0, [X1, W2, SXTW #3] (F862D820). |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=8` | 4 | A = [B + C*Imm] (LDR X, register offset). Imm is 1 or 8. Disp must be 0. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=1` | 4 | An unscaled index. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=4` | rejected | Only scales 1 and 8 exist for a 64-bit access. |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=8 Disp=8` | rejected | No displacement. |
| `OpStoreAddress` | `A=1 B=2 C=0 Imm=8` | 4 | [A + B*Imm] = C. Imm is 1 or 8. Disp must be 0. |
| `OpStoreAddress` | `A=1 B=2 C=0 Imm=2` | rejected | Only scales 1 and 8. |
| `OpStoreAddress` | `A=1 B=2 C=0 Imm=8 Disp=8` | rejected | No displacement form. |
| `OpLoadOffset` | `A=0 B=1 Disp=32760` | 4 | A = [B + Disp]. Disp is a multiple of 8 in 0..32760 (scaled LDR), or a signed value in -256..255 (LDUR). |
| `OpLoadOffset` | `A=0 B=1 Disp=0xffffffffffffff00` | 4 | Disp = -256, the most negative LDUR offset. |
| `OpLoadOffset` | `A=0 B=1 Disp=255` | 4 | An unaligned offset within -256..255 uses LDUR. |
| `OpLoadOffset` | `A=0 B=1 Disp=32768` | rejected | Beyond the scaled range. |
| `OpLoadOffset` | `A=0 B=1 Disp=260` | rejected | Not a multiple of 8, and outside -256..255. |
| `OpStoreOffset` | `A=1 B=0 Disp=8` | 4 | [A + Disp] = B. Same ranges as `OpLoadOffset`. |
| `OpStoreOffset` | `A=1 B=0 Disp=0xfffffffffffffefc` | rejected | Disp = -260 is below -256. |

## Narrow memory

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLoad16` | `A=0 B=1` | 4 | A = zero-extended halfword [B] (LDRH). There is no displacement. The address must be naturally aligned. |
| `OpLoad16` | `A=0 B=1 BigEndian` | rejected | Native little-endian order only. |
| `OpStore16` | `A=1 B=0` | 4 | [A] = low 16 bits of B (STRH). |
| `OpLoad32` | `A=0 B=1` | 4 | A = zero-extended word [B] (LDR W). |
| `OpLoad32` | `V=A:0 B=1` | 4 | Binary32 FP load (LDR S). |
| `OpStore32` | `A=1 B=0` | 4 | [A] = low 32 bits of B (STR W). |

## Calls, frames and slots

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSyscall` | — | 4 | SVC #0. `ModifiedFlags` treats it as writing NZCV. |
| `OpCallC` | — | 4 | BLR X16. The caller loads the target into X16. |
| `OpCallGo` | — | 4 | BLR X16, the same encoding as `OpCallC`. |
| `OpSaveLink` | `Slot=0` | 4 | STR X30, [SP]. On the platform stack, LR always goes to 0(SP) and Slot is ignored. |
| `OpRestoreLink` | `Slot=0` | 4 | LDR X30, [SP]. |
| `OpSpill` | `A=0 Slot=0` | 4 | STR A, [SP, #8*(Slot+1)]. A is GP. |
| `OpSpill` | `A=0 Slot=4094` | 4 | The largest slot: the scaled offset field holds 4095 words. |
| `OpSpill` | `A=0 Slot=4095` | rejected | Slot+1 exceeds the 12-bit scaled offset. There is no expansion. |
| `OpSpill` | `V=A:0 Slot=0` | rejected | GP only. Use `OpFloatSpill` or `OpVectorSpill` for the vector bank. |
| `OpReload` | `A=0 Slot=3` | 4 | LDR A, [SP, #8*(Slot+1)]. Slot is 0..4094. |
| `OpReload` | `A=0 Slot=4095` | rejected | Same limit as `OpSpill`. |
| `OpSaveCFloat` | `A=8 Slot=2` | 4 | STR D(A), [SP, #8*(Slot+1)]: saves the low 64 bits of an AAPCS64 callee-saved V8..V15. A is the plain FP ordinal 0..31, not `backend.VectorRegister`. Slot is 0..4094. |
| `OpSaveCFloat` | `V=A:8 Slot=2` | rejected | A must be the plain ordinal (0..31). |
| `OpRestoreCFloat` | `A=8 Slot=2` | 4 | LDR D(A), [SP, #8*(Slot+1)]. |
| `OpRestoreCFloat` | `A=8 Slot=4095` | rejected | Slot+1 exceeds the 12-bit scaled offset. |
| `OpSaveCVector` | `V=A:8 Slot=2` | unsupported | Not implemented for arm64. C only preserves the low halves (see `OpSaveCFloat`). |
| `OpRestoreCVector` | `V=A:8 Slot=2` | unsupported | Not implemented for arm64. |
| `OpSaveCondition` | `A=0 Slot=0` | unsupported | Not implemented for arm64. NZCV is not saved across calls. |
| `OpRestoreCondition` | `A=0 Slot=0` | unsupported | Not implemented for arm64. |
| `OpLoadIncoming` | `A=0 Imm=0` | unsupported | Not implemented for arm64. Incoming stack arguments are not read through this opcode. |
| `OpFrameEnter` | `Imm=0` | 12 | Imm is the frame size, 0..1 MiB, and must be 16-byte aligned (see `FrameBytes`). Up to 240: STR X30, [SP, #-Imm]!, then STUR X29, [SP, #-8] and SUB X29, SP, #8. |
| `OpFrameEnter` | `Imm=240` | 12 | The largest single pre-indexed form. |
| `OpFrameEnter` | `Imm=256` | 24 | Above 240: the frame is built in X17, using one SUB per 4080 bytes, before SP moves. Size is `AdjustSize(Imm)+20`. Clobbers X17. |
| `OpFrameEnter` | `Imm=4096` | 28 | The largest frame without stack probes. |
| `OpFrameEnter` | `Imm=4112` | 32 | Above 4096: one `STR XZR, [X17]` after each SUB step but the last probes the stack, and the LR store probes the bottom; SP still moves once. Size `2·AdjustSize(Imm)+16`. |
| `OpFrameEnter` | `Imm=1048576` | 2080 | The 1 MiB maximum (258 SUB steps, 257 probes). |
| `OpFrameEnter` | `Imm=1048577` | rejected | Above the 1 MiB frame bound. |
| `OpFrameEnter` | `Imm=40` | rejected | Not 16-byte aligned. |
| `OpFrameEnter` | `Imm=64 CallArea=16` | rejected | `CallAreaBytes` must be 0: arm64 has no separate outgoing-area form. |
| `OpFrameLeave` | `Imm=0` | 8 | Up to 240: LDUR X29, [SP, #-8], then LDR X30, [SP], #Imm. |
| `OpFrameLeave` | `Imm=256` | 12 | Above 240: LDUR X29, LDR X30, then one ADD SP per 4080 bytes. Size is `AdjustSize(Imm)+8`. |
| `OpFrameLeave` | `Imm=1048576` | 1040 | The 1 MiB maximum. |
| `OpFrameLeave` | `Imm=1048577` | rejected | Above the 1 MiB frame bound. |
| `OpFrameLeave` | `Imm=40` | rejected | Not 16-byte aligned. |
| `OpReturn` | — | 4 | RET (X30). |

The byte and text assemblers also have `SpillPair` and `ReloadPair`, which no
machine operation selects: one STP or LDP stores or loads two general
registers to or from slots Slot and Slot+1, addressed as `OpSpill` addresses
them, while Slot's offset is within 63 words (504 bytes). LDP takes two
different registers. The baseline engine saves and restores X19-X28 with them.

`FrameRecordEnter`, `FrameRecordLeave` and `TailCallRecord` on the same
assemblers, which no machine operation selects either, open and close a frame
of 16 bytes to 1 MiB (16-byte aligned) with the AAPCS64 frame record at its
bottom. Up to 496 bytes: `STP X29, X30, [SP, #-N]!; MOV X29, SP` (8 bytes),
`LDP X29, X30, [SP], #N` (4), and that LDP followed by `BR X16`. Above 496
bytes SP moves first, one `SUB SP, SP, #step` per 4080 bytes, then
`STP X29, X30, [SP]; MOV X29, SP` (`AdjustSize(N)+8` bytes, so the record is
never below SP); leaving is `LDP X29, X30, [SP]` then one `ADD SP, SP, #step`
per 4080 bytes (`AdjustSize(N)+4`). Above 4096 bytes the frame is built in
X17 with stack probes, and SP moves once: `SUB X17, SP, #4080`, one
`SUB X17, X17, #step` per further 4080 bytes, `STR XZR, [X17]` after each
step but the last, then `ADD SP, X17, #0; STP X29, X30, [SP]; MOV X29, SP`
(`2·AdjustSize(N)+8` bytes; X17 is clobbered). `FrameRecordEnterSize` and
`FrameRecordLeaveSize` return these sizes. FP is then at 0(SP) and LR at
8(SP), spill slot 0's address, which the caller leaves unused (compile's SSA
pipeline encodes these forms in place of `OpFrameEnter`, `OpFrameLeave` and a
framed `OpTailCall` for such frames, and addresses its slots one word higher,
as with one Go home). `OpFrameEnter` keeps Go's layout
(LR at 0(SP), FP at -8(SP), below SP), which the Go runtime's unwinder needs.

`SetCondition` on the same assemblers, which no machine operation selects
either, sets W d to 1 when NZCV satisfies an integer branch condition and to
0 otherwise: `CSET Wd, cond` (CSINC Wd, WZR, WZR with the inverse code, 4
bytes). It reads NZCV and writes only d. The baseline engine emits it after
an immediate `Compare` for an integer compare value with a constant operand.

## Compares and branches

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCompareImmediate` | `A=0 Imm=4095` | 4 | CMP A, #Imm (SUBS XZR). This is a 64-bit compare. Bits is 0, 32 or 64. Cmp may be Equality, Signed or Unsigned, because all three read the same NZCV. |
| `OpCompareImmediate` | `A=0 SImm=-4095 Cmp=Signed` | 4 | A negative immediate uses CMN. Larger multiples of 4096 up to 4095<<12 in magnitude use the shifted form. |
| `OpCompareImmediate` | `A=0 Imm=4096` | 4 | CMP A, #1, LSL #12. An immediate with its low 12 bits zero and a magnitude up to 4095<<12 uses the shifted form. |
| `OpCompareImmediate` | `A=0 SImm=-16773120 Cmp=Signed` | 4 | CMN A, #4095, LSL #12. |
| `OpCompareImmediate` | `A=0 Imm=4097` | rejected | Neither in -4095..4095 nor a multiple of 4096 up to 4095<<12 in magnitude. Use `OpCompareRegister`. |
| `OpCompareImmediate` | `A=0 Imm=16777216` | rejected | 4096<<12 is out of range. |
| `OpCompareImmediate` | `A=0 Imm=1 Bits=32` | 4 | CMP WA, #Imm (SUBS WZR): A's low 32 bits as a 32-bit value, signed conditions as two's complement. A negative Imm uses CMN, and the shifted form is as at 64 bits. |
| `OpCompareImmediate` | `A=0 Imm=1 Bits=16` | rejected | Bits is 0, 32 or 64. Normalize narrower operands first. |
| `OpCompareRegister` | `A=0 B=1 Cmp=Unsigned` | 4 | CMP A, B (SUBS XZR, 64-bit). Bits is 0, 32 or 64. |
| `OpCompareRegister` | `A=0 B=1 Bits=64 Arith=OpShiftRightArithmetic Imm=63` | 4 | CMP X0, X1, ASR #63. Imm is the shift (0 through 63). |
| `OpCompareRegister` | `A=0 B=1 Bits=32 Cmp=Signed` | 4 | CMP WA, WB (SUBS WZR): the low 32 bits compared as 32-bit values. |
| `OpCompareRegister` | `A=0 B=1 Bits=16` | rejected | Bits is 0, 32 or 64. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=64 Cond=Less` | 8 | A = 1 when the Bits-wide integers in B and C satisfy Cond, else 0 (zero-extended W): CMP Xb, Xc (Wb, Wc below 64 bits), then CSET Wa, cond. Equality and unsigned conditions compare zero-extended narrow operands at 32 bits. A may alias B or C. Writes NZCV. |
| `OpCompareSet` | `A=3 B=4 C=5 Bits=16 Cond=Below` | 8 | CMP W4, W5; CSET W3, LO. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=8 Cond=Greater` | 12 | Signed 8 and 16 bits: SXTB (SXTH) Wa, Wb, then CMP Wa, Wc, SXTB (SXTH), then CSET. No register other than A is written. |
| `OpCompareSet` | `A=2 B=1 C=2 Bits=16 Cond=Less` | 12 | When A is C, C is extended into A and compared with B, and the condition is swapped (GT). |
| `OpCompareSet` | `A=0 B=31 C=2 Bits=8 Cond=Less` | rejected | The signed narrow form takes X0–X30: register 31 is SP in an extended-register compare. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=12 Cond=Less` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpCompareSet` | `A=0 B=1 C=2 Bits=64 Cond=Sign` | rejected | Cond must be Equal through Above. |
| `OpReverseBytes` | `A=0 B=1 Bits=64` | 4 | A = B with its bytes reversed: REV Xa, Xb. |
| `OpReverseBytes` | `A=0 B=1 Bits=32` | 4 | REV Wa, Wb. |
| `OpReverseBytes` | `A=3 B=3 Bits=16` | 4 | REV16 Wa, Wb swaps the bytes of each halfword, so a zero-extended value stays zero-extended. |
| `OpReverseBytes` | `A=0 B=1 Bits=8` | rejected | Bits must be 16, 32 or 64. |
| `OpJump` | `Imm=134217724` | 4 | B to the absolute PC in Imm. The target is 4-byte aligned and within ±128 MiB. `Long` and `Far` are ignored. |
| `OpJump` | `Imm=134217728` | rejected | Outside the B range. |
| `OpJump` | `Imm=6` | rejected | The target must be 4-byte aligned. |
| `OpJumpIf` | `Imm=1048572 Cond=Less` | 4 | B.cond within ±1 MiB. Cond is Equal through Above, Sign or NotSign. |
| `OpJumpIf` | `Imm=64 Cond=Overflow` | 4 | B.VS (NotOverflow: B.VC), the V flag of the last ADDS or SUBS. |
| `OpJumpIf` | `Imm=1048576 Cond=Less` | rejected | Outside the B.cond range. Layout must set `Long`. |
| `OpJumpIf` | `Imm=1048576 Cond=NotSign Long` | 8 | Long: the inverted B.cond skips a B (±128 MiB from the second word). Flags are preserved. |
| `OpJumpIf` | `Imm=8 Cond=Equal Far` | 4 | `Far` is ignored. Only `Long` selects the expanded form. |
| `OpJumpIf` | `Imm=8 Cond=Carry` | rejected | Carry and Carry32 are not encodable conditions here. |
| `OpBranchZero` | `A=0 Bits=64 Imm=1048572 Cond=Equal` | 4 | CBZ (Equal) or CBNZ (NotEqual) within ±1 MiB. Bits is 8, 16, 32 or 64. Below 64 the W form is used, so the value must be zero-extended. |
| `OpBranchZero` | `A=0 Bits=32 Imm=1048576 Cond=NotEqual Long` | 8 | Long: an inverted CBZ/CBNZ skips a B. |
| `OpBranchZero` | `A=0 Imm=8 Cond=Equal` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpBranchZero` | `A=0 Bits=64 Imm=8 Cond=Less` | rejected | Cond must be Equal or NotEqual. |
| `OpBranchBit` | `A=0 Bits=64 Disp=63 Imm=32764 Cond=NotEqual` | 4 | TBNZ (NotEqual) or TBZ (Equal) on bit Disp, within ±32 KiB. Disp < Bits. Bits is 8, 16, 32 or 64. |
| `OpBranchBit` | `A=0 Bits=64 Disp=3 Imm=32768 Cond=Equal` | rejected | Outside the TBZ range. Layout must set `Long`. |
| `OpBranchBit` | `A=0 Bits=64 Disp=3 Imm=32768 Cond=Equal Long` | 8 | Long: an inverted TBZ/TBNZ skips a B. |
| `OpBranchBit` | `A=0 Bits=32 Disp=32 Imm=8 Cond=Equal` | rejected | The bit must be below Bits. |
| `OpLoop` | `Imm=0` | unsupported | arm64 has no dedicated loop counter. Loops use compares and branches. |
| `OpJumpTable` | `A=0 B=1 Table=64,128,192` | 40 | Bounded switch: MOVZ Xb, #n (n = len(Table)-1, MOVK for counts above 0xffff); CMP Xa, Xb; CSEL Xb, Xa, Xb, LO clamps the index, so entry n is the default; ADR X16, table; LDRSW X17, [X16, Xb, LSL 2]; ADD X16, X16, X17; BR X16; then one 32-bit table-relative entry per target. Writes NZCV, X16 and X17. A and B are distinct GP registers other than X16, X17 and register 31; A is preserved. Targets are 4-byte aligned. |
| `OpJumpTable` | `A=0 B=1 Table=64,130` | rejected | Targets must be 4-byte aligned. |
| `OpJumpTable` | `A=0 B=0 Table=64,128` | rejected | A and B must differ. |
| `OpJumpTable` | `A=16 B=1 Table=64,128` | rejected | X16 and X17 are the sequence's temporaries. |
| `OpJumpTable` | `A=0 B=1 Table=64` | rejected | The table needs a case and the default. |
| `OpSetCount` | `A=0` | unsupported | arm64 has no dedicated loop counter. |

## Floating point

FP operands A, B, C and D are each either a vector register (`V=A:n`, using
lane 0 as S or D) or a GP register holding the bit pattern. Each GP input adds
an FMOV into V16, V17 or V18. A GP destination adds an FMOV out of V16. Bits is
32 (single) or 64 (double).

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpFloatBinary` | `V=A:0,B:1,C:2 Bits=64 Arith=OpFAdd` | 4 | A = B op C. Arith is OpFAdd, OpFSub, OpFMul or OpFDiv. |
| `OpFloatBinary` | `A=0 B=1 C=2 Bits=32 Arith=OpFMul` | 16 | All GP: two FMOVs in, the operation, and one FMOV out. |
| `OpFloatBinary` | `V=A:0,B:1 C=2 Bits=64 Arith=OpFDiv` | 8 | One GP input. |
| `OpFloatBinary` | `V=A:0,B:1,C:2 Bits=64 Arith=OpFMA` | rejected | Fused multiply-add is `OpFloatFMA`. |
| `OpFloatBinary` | `V=A:0,B:1,C:2 Bits=16 Arith=OpFAdd` | rejected | Bits must be 32 or 64. |
| `OpFloatFMA` | `V=A:0,B:1,C:2,D:3 Bits=64` | 4 | A = B*C + D (FMADD, fused). |
| `OpFloatFMA` | `A=0 B=1 C=2 D=3 Bits=32` | 20 | All GP: three FMOVs in, FMADD, and one FMOV out. |
| `OpFloatFMA` | `V=A:0,B:1,C:2 D=40 Bits=64` | rejected | Each operand must be GP 0..31 or V0..V31. |
| `OpFloatUnary` | `V=A:0,B:1 Bits=64 Arith=OpFSqrt` | 4 | FSQRT. |
| `OpFloatUnary` | `V=A:0,B:1 Bits=32 Arith=OpFConvert` | 4 | FCVT. Bits is the destination width, and the source is the other width (64 to 32 here). |
| `OpFloatUnary` | `A=0 B=1 Bits=64 Arith=OpFConvert` | 12 | GP in and out: the source is moved as 32-bit, the result as 64-bit. |
| `OpFloatUnary` | `V=A:0,B:1 Bits=64 Arith=OpFAdd` | rejected | Arith must be OpFSqrt or OpFConvert. |
| `OpFloatBits` | `V=A:0,B:1 Bits=64 Arith=OpAnd` | 4 | OpAnd clears the sign bit (FABS). OpXor flips it (FNEG). |
| `OpFloatBits` | `A=0 B=1 Bits=32 Arith=OpXor` | 12 | GP in and out. |
| `OpFloatBits` | `V=A:0,B:1 Bits=64 Arith=OpOr` | rejected | Arith must be OpAnd or OpXor. |
| `OpIntToFloat` | `V=A:0 B=1 Bits=64 Imm=64 Arith=OpFFromSigned` | 4 | SCVTF Dd, Xn; OpFFromUnsigned is UCVTF. A is an FP register and B a GP register. Bits is the float width and Imm the integer width, 32 (a W source) or 64. Rounds in the FPCR mode. |
| `OpIntToFloat` | `V=A:0 B=1 Bits=32 Imm=32 Arith=OpFFromUnsigned` | 4 | UCVTF Sd, Wn. |
| `OpIntToFloat` | `A=0 B=1 Bits=64 Imm=64 Arith=OpFFromSigned` | rejected | A must be an FP register. |
| `OpIntToFloat` | `V=A:0 B=1 Bits=64 Imm=16 Arith=OpFFromSigned` | rejected | Imm must be 32 or 64. |
| `OpFloatToInt` | `A=0 V=B:1 Bits=64 Disp=32 Arith=OpFToSigned` | 4 | FCVTZS Xd, Sn; OpFToUnsigned is FCVTZU. A is GP and B an FP register. Bits is the integer width, 32 (zero-extended W) or 64, and Disp the float width. FCVTZ* truncate, saturate and give 0 for NaN, so ConversionSaturate (Imm=0) and ConversionNative (Imm=1) are the same instruction. |
| `OpFloatToInt` | `A=0 V=B:1 Bits=32 Disp=64 Arith=OpFToUnsigned Imm=1` | 4 | FCVTZU Wd, Dn. |
| `OpFloatToInt` | `A=0 B=1 Bits=64 Disp=64 Arith=OpFToSigned` | rejected | B must be an FP register. |
| `OpFloatToInt` | `A=0 V=B:1 Bits=64 Disp=64 Arith=OpFToSigned Imm=2` | rejected | Imm must be a defined `op.ConversionSemantics`. |
| `OpFloatCompare` | `A=0 V=B:1,C:2 Bits=64 Imm=0` | 8 | A = 1 when the Bits-wide floats in FP registers B and C satisfy the `op.FloatCondition` in Imm, else 0 (zero-extended W). FCMP Dn, Dm (Sn, Sm for Bits=32), then CSET Wd, cond. Writes NZCV. After FCMP, less is N, equal ZC, greater C and unordered CV, so the conditions in `op.FloatCondition` order are EQ, NE, MI, PL, LS, HI, GT, LE, GE, LT, VC and VS. |
| `OpFloatCompare` | `A=3 V=B:4,C:5 Bits=32 Imm=3` | 8 | FCMP S4, S5; CSET W3, PL (UnorderedGreaterEqual). |
| `OpFloatCompare` | `A=31 V=B:1,C:2 Bits=64 Imm=0` | 4 | FCMP only: WZR discards the boolean result. NZCV is unchanged by omitting CSET/CSINC. |
| `OpFloatCompare` | `A=0 V=B:1,C:2 Bits=64 Imm=12` | 12 | OrderedNotEqual: CSET Wd, MI, then CSINC Wd, Wd, WZR, LE, which gives 1 when greater. |
| `OpFloatCompare` | `A=0 V=B:1,C:2 Bits=32 Imm=13` | 12 | UnorderedEqual: CSET Wd, EQ, then CSINC Wd, Wd, WZR, VC, which gives 1 when unordered. |
| `OpFloatCompare` | `A=0 V=B:1,C:2 Bits=16 Imm=0` | rejected | Bits must be 32 or 64. |
| `OpFloatCompare` | `A=0 V=B:1,C:2 Bits=64 Imm=14` | rejected | Imm must be a defined `op.FloatCondition`. |
| `OpFloatCompare` | `A=0 B=1 V=C:2 Bits=64 Imm=0` | rejected | B and C must be FP registers. |
| `OpFloatMove` | `V=A:0,B:1 Bits=64` | 4 | FMOV between vector registers. At least one operand must be a vector register. Bits is 32 or 64. |
| `OpFloatMove` | `V=A:2 B=3 Bits=64` | 4 | GP to FP (FMOV Dd, Xn). |
| `OpFloatMove` | `A=3 V=B:2 Bits=32` | 4 | FP to GP (FMOV Wd, Sn). |
| `OpFloatMove` | `V=A:1,B:1 Bits=64` | 0 | A move to itself emits nothing. |
| `OpFloatMove` | `A=0 B=1 Bits=64` | rejected | GP to GP is `OpMove`. |
| `OpFloatSpill` | `V=A:0 Slot=0` | 4 | STR D(A), [SP, #8*(Slot+1)]. A is a vector register. Bits is 0, 32 or 64, and 64 bits are stored either way. |
| `OpFloatSpill` | `V=A:0 Slot=4095` | 12 | Offsets above 32760 are formed in X16: ADD X16, SP, #0, then ADD X16, #imm, LSL #12 steps. Clobbers X16. |
| `OpFloatSpill` | `V=A:0 Slot=20970494` | 48 | The largest slot: ten ADD LSL #12 steps. |
| `OpFloatSpill` | `V=A:0 Slot=20970495` | rejected | Beyond the expansion limit. |
| `OpFloatSpill` | `A=0 Slot=0` | rejected | A must be a vector register. |
| `OpFloatSpill` | `V=A:0 Slot=0 Bits=16` | rejected | Bits must be 0, 32 or 64. |
| `OpFloatReload` | `V=A:0 Slot=1 Bits=64` | 4 | LDR D(A), [SP, #8*(Slot+1)]. The same expansion and limits as `OpFloatSpill`. |
| `OpFloatReload` | `V=A:0 Slot=0 Bits=16` | rejected | Bits must be 0, 32 or 64. |

## Vectors

`OpVector` operations act on whole 128-bit NEON registers. Bits is the lane
width (8, 16, 32 or 64) where it matters. `VectorType` is not consulted by the
encoder.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpVector` | `V=A:0 B=1 Arith=OpVLoad` | 4 | LDR Q(A), [B]. B is GP. Any alignment. |
| `OpVector` | `V=A:0 B=1 C=2 Arith=OpVLoad Indexed` | 4 | LDR Q(A), [B, C]: B plus the unscaled GP index C. |
| `OpVector` | `V=A:0 B=1 Disp=16 Arith=OpVLoad` | 4 | LDR Q(A), [B, #Disp]: the scaled unsigned offset, a multiple of 16. |
| `OpVector` | `V=A:0 B=1 Disp=65520 Arith=OpVLoad` | 4 | The largest offset, 4095*16. |
| `OpVector` | `V=A:0 B=1 Disp=8 Arith=OpVLoad` | rejected | Disp must be a multiple of 16: no unscaled vector memory form. |
| `OpVector` | `V=A:0 B=1 Disp=65536 Arith=OpVLoad` | rejected | Disp above 65520. |
| `OpVector` | `V=A:0 B=1 C=2 Disp=16 Arith=OpVLoad Indexed` | rejected | An index takes no Disp. |
| `OpVector` | `A=1 V=B:0 Arith=OpVStore` | 4 | STR Q(B), [A]. A is GP. |
| `OpVector` | `A=1 V=B:0 C=2 Arith=OpVStore Indexed` | 4 | STR Q(B), [A, C]: A plus the unscaled GP index C. |
| `OpVector` | `A=1 V=B:0 Disp=32 Arith=OpVStore` | 4 | STR Q(B), [A, #Disp]: Disp as for OpVLoad. |
| `OpVector` | `A=1 V=B:0 Disp=18446744073709551600 Arith=OpVStore` | rejected | The offset is unsigned: -16 has no form. |
| `OpVector` | `V=A:0 Arith=OpVZero` | 4 | MOVI A.16B, #0. |
| `OpVector` | `V=A:0 B=1 Bits=32 Arith=OpVSplat` | 4 | DUP A.<lanes>, B (GP). |
| `OpVector` | `V=A:0 B=1 Arith=OpVSplat` | rejected | Lane-wise operations need Bits of 8, 16, 32 or 64. |
| `OpVector` | `A=0 V=B:1 Bits=64 Imm=1 Arith=OpVExtract` | 4 | UMOV A (GP), B lane Imm. Imm < 128/Bits. |
| `OpVector` | `A=0 V=B:1 Bits=32 Imm=4 Arith=OpVExtract` | rejected | The lane index is out of range. |
| `OpVector` | `V=A:0,B:0 C=1 Bits=16 Imm=7 Arith=OpVInsert` | 4 | A = B with lane Imm replaced by GP C (INS). Imm < 128/Bits. |
| `OpVector` | `V=A:0,B:1 C=2 Bits=8 Imm=15 Arith=OpVInsertZero` | 8 | When A differs from B, a MOV A.16B, B.16B comes first. OpVInsertZero is encoded like OpVInsert. |
| `OpVector` | `V=A:0,B:1 C=31 Bits=64 Imm=1 Arith=OpVInsert` | 4 | Register 31 is XZR here, so A = B with the upper 64 bits cleared. When A differs from B the copy and the clear are one `MOV A.8B, B.8B` (ORR, which writes a D view and so zeroes bits 64-127). In place (A is B) it is `INS A.D[1], XZR`, also 4 bytes. |
| `OpVector` | `V=A:0,B:0 C=31 Bits=64 Imm=1 Arith=OpVInsert` | 4 | `INS A.D[1], XZR`. |
| `OpVector` | `V=A:0,B:1 C=31 Bits=64 Imm=0 Arith=OpVInsert` | 8 | Only lane 1 of 64-bit lanes takes the `MOV A.8B` form; lane 0 keeps the upper half, so it is a full copy and `INS A.D[0], XZR`. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=3 Arith=OpShiftLeft` | 4 | A constant shift of Bits-wide lanes (SHL, USHR or SSHR). Arith is OpShiftLeft, OpShiftRight, OpShiftRightArithmetic, OpRotateLeft or OpRotateRight; Bits is 8, 16, 32 or 64. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=32 Arith=OpShiftRight` | 4 | A logical shift count of Bits or more gives zero (MOVI). |
| `OpVector` | `V=A:0,B:0 Bits=32 Imm=0 Arith=OpShiftLeft` | 0 | A zero shift in place emits nothing. A zero shift into another register is one MOV. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=8 Arith=OpRotateLeft` | 8 | A rotate into a distinct destination: a shift, then SRI/SLI. Counts are taken modulo Bits. |
| `OpVector` | `V=A:0,B:0 Bits=32 Imm=8 Arith=OpRotateRight` | 12 | A rotate in place: the complementary half goes through V30, then ORR. Clobbers V30. |
| `OpVector` | `V=A:0,B:1 Bits=16 Imm=3 Arith=OpShiftLeft` | 4 | SHL .8H. |
| `OpVector` | `V=A:0,B:1 Bits=8 Imm=7 Arith=OpRotateRight` | 8 | USHR and SLI .16B. |
| `OpVector` | `V=A:0,B:1 Bits=64 Imm=3 Arith=OpShiftRightArithmetic` | 4 | SSHR .2D. A count of Bits or more is SSHR by Bits, every lane its sign. |
| `OpVector` | `V=A:0,B:1 Bits=12 Imm=3 Arith=OpShiftLeft` | rejected | Bits must be a lane width. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Arith=OpShiftLeftBy` | rejected | No variable vector shifts or rotates. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=8 Imm=0 Arith=OpVCompare` | 4 | Lanes of all ones where the BranchCondition in Imm holds, else zero. CMEQ (Equal). |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Imm=1 Arith=OpVCompare` | 8 | NotEqual is CMEQ and MVN. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=16 Imm=2 Arith=OpVCompare` | 4 | Less is CMGT with B and C swapped; LessEqual CMGE swapped, Greater CMGT, GreaterEqual CMGE. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=6 Arith=OpVCompare` | 4 | Unsigned: Below is CMHI swapped; BelowEqual CMHS swapped, Above CMHI, AboveEqual CMHS. Every width. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=8 Imm=10 Arith=OpVCompare` | rejected | Not a BranchCondition. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=0 Disp=1 Arith=OpVCompare` | 4 | Compare against zero (Disp 1 marks it, C unused): CMEQ A.4S, B.4S, #0. Imm Equal, Greater, GreaterEqual, Less or LessEqual gives CMEQ/CMGT/CMGE/CMLT/CMLE #0, signed. NotEqual is 8 bytes (CMEQ, MVN). Unsigned conditions are rejected, and the compiler maps them to eq/ne. |
| `OpVector` | `V=A:0,B:1 Bits=8 Imm=2 Disp=1 Arith=OpVCompare` | 4 | CMLT A.16B, B.16B, #0. The lane width is Bits, as for the register form: 8, 16, 32 or 64. |
| `OpVector` | `V=A:0,B:1 Bits=64 Imm=4 Disp=1 Arith=OpVCompare` | 4 | CMLE A.2D, B.2D, #0. |
| `OpVector` | `V=A:0,B:1 Bits=16 Imm=5 Disp=1 Arith=OpVCompare` | 4 | CMGT A.8H, B.8H, #0. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=3 Disp=1 Arith=OpVCompare` | 4 | CMGE A.4S, B.4S, #0. |
| `OpVector` | `V=A:0,B:0 Bits=32 Imm=1 Disp=1 Arith=OpVCompare` | 8 | CMEQ then MVN, in place. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=6 Disp=1 Arith=OpVCompare` | rejected | Unsigned condition (Below, AboveEqual, BelowEqual, Above). |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=0 Disp=2 Arith=OpVCompare` | rejected | Disp is 0 or 1. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Imm=0 Arith=OpVFCompare` | 4 | Float lanes (Bits 32 or 64) by the FloatCondition in Imm: FCMEQ. Less and LessEqual swap FCMGT and FCMGE; Greater and GreaterEqual take them as is. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=3 Arith=OpVFCompare` | 8 | Each odd condition negates its even partner with MVN (UnorderedGreaterEqual = not Less). |
| `OpVector` | `V=A:1,B:1,C:2 Bits=32 Imm=10 Arith=OpVFCompare` | 12 | Ordered: FCMGT V31 (C > B), FCMGE A (B >= C), ORR. A may alias B or C. Clobbers V31. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=13 Arith=OpVFCompare` | 16 | UnorderedEqual: OrderedNotEqual (two FCMGT and ORR) and MVN. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=16 Imm=0 Arith=OpVFCompare` | rejected | Bits must be 32 or 64. |
| `OpVector` | `A=0 V=B:1 Arith=OpVMaskBits` | 40 | A (GP) = a 16-bit mask of the byte lanes' high bits. Builds the bit weights in X16 and works in V30/V31. Clobbers X16, V30 and V31. Imm is the mask's lane width: 0 or 8 is bytes. |
| `OpVector` | `A=0 V=B:1 Imm=32 Arith=OpVMaskBits` | 48 | Wider lanes narrow to bytes in V31 first (XTN per halving): 16-bit lanes 44, 64-bit 52. |
| `OpVector` | `V=A:0,B:1,C:2,D:3 Bits=8 Arith=OpSelect` | 8 | Mask select: lanes of C where mask B is set, else of D. MOV A, B and BSL. |
| `OpVector` | `V=A:1,B:1,C:2,D:3 Bits=32 Arith=OpSelect` | 4 | BSL when A is the mask; BIT when A is D; BIF when A is C. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=8 Arith=OpSelect` | rejected | D is required. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=8 Arith=OpVNarrowSigned` | 8 | Saturating narrow (FORMS batch B): A = B's lanes then C's, each narrowed to Bits (8, 16 or 32) with signed saturation: SQXTN and SQXTN2. OpVNarrowUnsigned reads the lanes as signed and saturates to the unsigned range: SQXTUN and SQXTUN2. |
| `OpVector` | `V=A:2,B:1,C:2 Bits=16 Arith=OpVNarrowUnsigned` | 12 | A holding C: the narrow goes through V31, then MOV. Clobbers V31. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Arith=OpVNarrowSigned` | rejected | Bits is the narrow width: 8, 16 or 32. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=16 Arith=OpMinSigned` | 4 | SMIN; OpMaxSigned SMAX, OpMinUnsigned UMIN, OpMaxUnsigned UMAX, for 8-, 16- and 32-bit lanes. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Arith=OpMaxUnsigned` | 12 | 64-bit lanes: CMHI (CMGT when signed) into V31, MOV A, C and BIT. Clobbers V31. |
| `OpVector` | `V=A:2,B:1,C:2 Bits=64 Arith=OpMinSigned` | 8 | BIT when A holds C, BIF when A holds B. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Arith=OpFAdd` | 4 | Float lanes (FORMS batch B), binary32 (.4S) or binary64 (.2D) by Bits: FADD; OpFSub FSUB, OpFMul FMUL, OpFDiv FDIV. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Arith=OpFMin` | 4 | FMIN; OpFMax FMAX. Both are the IEEE 754-2019 minimum and maximum (a NaN when either operand is one, -0 below +0). |
| `OpVector` | `V=A:0,B:1 Bits=32 Arith=OpFSqrt` | 4 | FSQRT. |
| `OpVector` | `V=A:0,B:1 Bits=64 Arith=OpFFromSigned` | 4 | SCVTF from integer lanes of the same width; OpFFromUnsigned UCVTF. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=1 Arith=OpFToSigned` | 4 | FCVTZS to integer lanes of the same width; OpFToUnsigned FCVTZU. They saturate and give 0 for NaN, so Imm (the ConversionSemantics) may be 0 or 1. |
| `OpVector` | `V=A:0,B:1 Bits=32 Imm=2 Arith=OpFToSigned` | rejected | Not a ConversionSemantics. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=16 Arith=OpFAdd` | rejected | Bits must be 32 or 64. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Arith=OpAdd` | 4 | Lane-wise ADD, SUB or MUL. OpAnd, OpOr and OpXor ignore the lane width. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=8 Arith=OpXor` | 4 | EOR 16B. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Arith=OpMul` | rejected | NEON has no 64-bit lane multiply. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=0 Arith=OpVCarrylessMul` | 4 | PMULL A.1Q, B.1D, C.1D. Imm bit 0 selects the doubleword of B and bit 1 that of C. Encoded whatever the CPU profile, so it requires FEAT_PMULL (`pmull`). |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=3 Arith=OpVCarrylessMul` | 4 | PMULL2 A.1Q, B.2D, C.2D: both high doublewords. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=64 Imm=1 Arith=OpVCarrylessMul` | 8 | A mixed selector first swaps the halves of one input (EXT V31.16B, #8), then uses PMULL. Clobbers V31. |
| `OpVector` | `V=A:0,B:1,C:2 Bits=32 Imm=0 Arith=OpVCarrylessMul` | rejected | Bits must be 64, and Imm must be 0–3. |
| `OpVector` | `A=0 B=1 C=2 Bits=32 Arith=OpAdd` | rejected | Lane operands must be vector registers. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x03020100 Arith=OpVShuffle` | 4 | Shuffle: lane i of A is lane idx_i of B‖C, with idx_i in byte i of Imm, then of Disp from lane 8 (Bits=8). Index bytes past the last lane must be zero, and idx_i < 2·128/Bits. Every index set encodes. B's identity is MOV A.16B, B.16B. |
| `OpVector` | `V=A:4,B:4,C:5 Bits=32 Imm=0x03020100 Arith=OpVShuffle` | 0 | An identity in place emits nothing. |
| `OpVector` | `V=A:3,B:4,C:4 Bits=32 Imm=0x07060504 Arith=OpVShuffle` | 4 | When B is C, indices are taken modulo the lane count. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0505050505050505 Disp=0x0505050505050505 Arith=OpVShuffle` | 4 | A broadcast is DUP A.16B, B.B[5]. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0b0b0b0b0b0b0b0b Arith=OpVShuffle` | 4 | DUP A.8H, C.H[3]. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0303 Arith=OpVShuffle` | 4 | DUP A.2D, C.D[1]. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x1303120211011000 Disp=0x1707160615051404 Arith=OpVShuffle` | 4 | ZIP1 A, B, C. ZIP1/ZIP2, UZP1/UZP2 and TRN1/TRN2 match with sources B,C, C,B, B,B or C,C. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x01050004 Arith=OpVShuffle` | 4 | ZIP1 A, C, B. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0301 Arith=OpVShuffle` | 4 | ZIP2 A.2D. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x06040200 Arith=OpVShuffle` | 4 | UZP1 A.4S. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0f0d0b0907050301 Arith=OpVShuffle` | 4 | UZP2 A.8H. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=16 Imm=0x0e060c040a020800 Arith=OpVShuffle` | 4 | TRN1 A.8H. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x07030501 Arith=OpVShuffle` | 4 | TRN2 A.4S. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0a09080706050403 Disp=0x1211100f0e0d0c0b Arith=OpVShuffle` | 4 | A rotation of B‖C is EXT A, B, C, #3 (bytes). |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0003 Arith=OpVShuffle` | 4 | EXT A, C, B, #8: a rotation of C‖B. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x08090a0b0c0d0e0f Disp=0x0001020304050607 Arith=OpVShuffle` | 44 | Any other single-source set builds the byte index table in V31 from X16 (MOVZ/MOVK and INS for each doubleword), then TBL A.16B, {B.16B}, V31.16B. Clobbers X16 and V31. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x00010001 Arith=OpVShuffle` | 24 | Equal doublewords of the table use one DUP V31.2D, X16. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=8 Imm=0x0f18011a030a1103 Disp=0x1c130500170e0712 Arith=OpVShuffle` | 56 | Two sources: TBL from B (C's table entries are out of range and give zero), MOVI V30.16B, #16, EOR V31 with V30, then TBX from C. Clobbers X16, V30 and V31. |
| `OpVector` | `V=A:5,B:4,C:5 Bits=8 Imm=0x0f18011a030a1103 Disp=0x1c130500170e0712 Arith=OpVShuffle` | 56 | When A is C, the table is built for C first and TBX fills B's lanes. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x08020100 Arith=OpVShuffle` | rejected | An index is not below 2·128/Bits. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=32 Imm=0x0100000003020100 Arith=OpVShuffle` | rejected | A byte past the last lane is nonzero. |
| `OpVector` | `V=A:3,B:4,C:5 Bits=64 Imm=0x0100 Disp=1 Arith=OpVShuffle` | rejected | Disp must be zero unless Bits=8. |
| `OpVector` | `V=A:3,B:30,C:5 Bits=32 Imm=0x03020100 Arith=OpVShuffle` | rejected | V30 and V31 are reserved for the table. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=0 Arith=OpVExtendUnsigned` | 4 | UXTL A.8H, B.8B (USHLL #0): zero-extend the low half of B to Bits-wide lanes. Bits is the result width: 16, 32 or 64. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=1 Arith=OpVExtendUnsigned` | 4 | Imm=1 widens the high half: UXTL2 A.8H, B.16B. |
| `OpVector` | `V=A:3,B:3 Bits=32 Imm=0 Arith=OpVExtendUnsigned` | 4 | UXTL A.4S, B.4H. A may be B. |
| `OpVector` | `V=A:3,B:4 Bits=64 Imm=1 Arith=OpVExtendUnsigned` | 4 | UXTL2 A.2D, B.4S. |
| `OpVector` | `V=A:3,B:4 Bits=16 Imm=0 Arith=OpVExtendSigned` | 4 | SXTL A.8H, B.8B (SSHLL #0). |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=1 Arith=OpVExtendSigned` | 4 | SXTL2 A.4S, B.8H. |
| `OpVector` | `V=A:3,B:4 Bits=64 Imm=0 Arith=OpVExtendSigned` | 4 | SXTL A.2D, B.2S. |
| `OpVector` | `V=A:3,B:4 Bits=8 Imm=0 Arith=OpVExtendSigned` | rejected | Bits is the result lane width: 16, 32 or 64. |
| `OpVector` | `V=A:3,B:4 Bits=32 Imm=2 Arith=OpVExtendUnsigned` | rejected | Imm selects the low (0) or high (1) half. |
| `OpVectorMove` | `V=A:0,B:1` | 4 | MOV A.16B, B.16B (the whole register). |
| `OpVectorMove` | `V=A:2,B:2` | 0 | A move to itself emits nothing. |
| `OpVectorMove` | `A=0 V=B:1` | rejected | Both operands must be vector registers. |
| `OpVectorSpill` | `V=A:0 Slot=1` | 4 | STR Q(A), [SP, #8*(Slot+1)]. The offset must be 16-byte aligned, so Slot is odd here, and Slot+1 is at most 8190. |
| `OpVectorSpill` | `V=A:0 Slot=0` | rejected | The offset 8 is not 16-byte aligned. |
| `OpVectorSpill` | `V=A:0 Slot=8191` | rejected | Beyond the scaled 12-bit offset (65520 bytes). |
| `OpVectorReload` | `V=A:3 Slot=8189` | 4 | LDR Q(A), [SP, #8*(Slot+1)]. The largest slot. |
| `OpVectorReload` | `A=3 Slot=1` | rejected | A must be a vector register. |

## Literals

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLiteralLoad` | `V=A:0 Bits=64 Disp=8` | 4 | LDR D(A), literal. Disp is the absolute pool PC. The distance is 4-byte aligned and within ±1 MiB. Bits is 32 (S), 64 (D) or 128 (Q). A is a vector register. |
| `OpLiteralLoad` | `V=A:0 Bits=128 Disp=1048576` | rejected | Outside the literal range without `Long`. |
| `OpLiteralLoad` | `V=A:0 Bits=128 Disp=1048576 Long` | 20 | Long: ADR X16, then MOVZ/MOVK W17 and ADD X16, X16, W17, SXTW, then LDR [X16]. The distance must fit in a signed 32-bit value. Clobbers X16 and X17. |
| `OpLiteralLoad` | `V=A:0 Bits=64 Disp=6` | rejected | The distance must be a multiple of 4. |
| `OpLiteralLoad` | `A=0 Bits=64 Disp=8` | rejected | A must be a vector register. |
| `OpLiteralLoad` | `V=A:0 Bits=16 Disp=8` | rejected | Bits must be 32, 64 or 128. |
| `OpLiteralData` | `Data=0000803f` | 4 | Raw pool bytes, emitted as little-endian words. The length must be a multiple of 4. |
| `OpLiteralData` | `Data=000102030405060708090a0b0c0d0e0f` | 16 | A 128-bit constant. |
| `OpLiteralData` | `Data=001122` | rejected | The length is not a multiple of 4. |
| `OpLiteralAddress` | `A=3 Disp=8` | 4 | ADR X(A), literal: X(A) gets the address of the pool bytes at absolute PC Disp. The distance is within ±1 MiB and needs no alignment. Data and Imm only place the bytes in the pool. Writes no flags. |
| `OpLiteralAddress` | `A=3 Disp=1048575` | 4 | The farthest forward distance of the short form. |
| `OpLiteralAddress` | `A=3 Disp=1048576` | rejected | Outside ADR's range without `Long`. |
| `OpLiteralAddress` | `A=3 Disp=1048576 Long` | 8 | Long: ADR X(A) to the low 12 bits of the distance, then ADD (or SUB for a negative distance) X(A), X(A), #pages, LSL #12. It is relative to the code, so it holds wherever the code is placed (ADRP would need a page-aligned mapping), and it writes only X(A): X16 may hold a call target. The distance must lie within -4095 pages and +4095 pages plus 4095 bytes. |
| `OpLiteralAddress` | `A=3 Disp=16777215 Long` | 8 | The farthest forward distance of the long form. |
| `OpLiteralAddress` | `A=3 Disp=16777216 Long` | rejected | Beyond the long form's reach. |
| `OpLiteralAddress` | `A=31 Disp=8` | rejected | Register 31 would be XZR. |
| `OpLiteralAddress` | `V=A:0 Disp=8` | rejected | A must be a general register. |

## Barriers

`OpBarrier` reads and writes no registers or flags. `Barrier` names the
guarantee; `Policy.Barrier` reports whether the target's instruction rests on
the instruction set or also on host configuration.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBarrier` | `Barrier=Speculation` | 8 | `DSB SY; ISB`. |
| `OpBarrier` | `Barrier=Memory` | 4 | `DMB ISH`. |
| `OpBarrier` | `Barrier=Instruction` | 4 | `ISB`. |
| `OpBarrier` | `Barrier=Load` | 4 | `DMB ISHLD`. |
| `OpBarrier` | `Barrier=Store` | 4 | `DMB ISHST`. |
| `OpBarrier` | — | rejected | Barrier must name a guarantee. |

## Hints

`OpHint` emits the target's instruction for the `op.HintKind` in Imm. It
reads and writes no register, flag or memory.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpHint` | `Imm=1` | 4 | `ISB` (`d5033fdf`) for HintSpinPause, as PostgreSQL's spin_delay and Rust's spin_loop use. `YIELD` runs as a NOP on cores without SMT. |
| `OpHint` | `Imm=2` | 4 | `NOP` (`d503201f`) for HintNop. |
| `OpHint` | `Imm=0` | rejected | Imm must be an `op.HintKind`. |
| `OpHint` | `Imm=3` | rejected | Imm must be an `op.HintKind`. |

## Stack areas

`OpSlotAddress` writes to GP register A the address of spill slot Slot, as
`OpSpill` addresses it: 8*(Slot+1)(SP), above the Go homes when there are any,
or 8*Slot(X8) without a platform stack. It writes no flags.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSlotAddress` | `A=0 Slot=0` | 4 | ADD X0, SP, #8. |
| `OpSlotAddress` | `A=3 Slot=510` | 4 | The largest single ADD: #4088. |
| `OpSlotAddress` | `A=3 Slot=511` | 4 | ADD X3, SP, #1, LSL #12: a low part of zero needs no second ADD. |
| `OpSlotAddress` | `A=3 Slot=600` | 8 | ADD X3, SP, #1, LSL #12, then ADD X3, X3, #712. |
| `OpSlotAddress` | `A=30 Slot=2097150` | 8 | The largest offset, 16777208 bytes. |
| `OpSlotAddress` | `A=0 Slot=2097151` | rejected | The offset exceeds the two-ADD range. |
| `OpSlotAddress` | `A=31 Slot=0` | rejected | Register 31 names SP in ADD; A must be X0-X30. |
| `OpSlotAddress` | `V=A:0 Slot=0` | rejected | A is a GP register. |

## Float passing

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpX87Result` | `V=A:3 Bits=64 Slot=0` | unsupported | 386 only: `machine.Visit` returns `ErrUnsupportedOperation`. FP results already travel in an FP register. |

## Prefetch

`OpPrefetch` hints an access at the address in GP register A, by the
`op.PrefetchKind` in Imm. It never faults, writes no register or flag, and has
no architectural effect.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpPrefetch` | `A=0 Imm=0` | 4 | `PRFM PLDL1KEEP, [X0]` for PrefetchRead. |
| `OpPrefetch` | `A=9 Imm=1` | 4 | `PRFM PSTL1KEEP, [X9]` for PrefetchWrite. |
| `OpPrefetch` | `A=31 Imm=0` | 4 | A base of 31 is SP, as for the other memory forms. |
| `OpPrefetch` | `A=0 Imm=2` | rejected | Imm must be an `op.PrefetchKind`. |
| `OpPrefetch` | `V=A:1 Imm=0` | rejected | A must be a GP register. |


## Tail calls

`OpTailCall` ends a function with a C tail call. The arguments are in place
and the target is in the call-target register, as for `OpCallC`. It leaves
a frame of Imm bytes, as `OpFrameLeave` does (none when Imm is zero), and
jumps to the target, so the callee returns to this function's caller.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCallSymbol` | `Sym=callee` | 4 | BL with a `RelocARM64Branch26` relocation at the instruction. |
| `OpTailCall` | `Imm=0 Sym=callee` | 4 | B with a `RelocARM64Branch26` relocation. A nonzero valid Imm leaves the frame first, as for BR X16. |
| `OpTailCall` | `Imm=0` | 4 | `BR X16`. LR stays the caller's return address. |
| `OpTailCall` | `Imm=32` | 12 | `LDUR X29, [SP, #-8]; LDR X30, [SP], #32; BR X16`: the frame restores FP and LR first. |
| `OpTailCall` | `Imm=4096` | 20 | A frame above 240 bytes reloads LR, then adds to SP in steps. |
| `OpTailCall` | `Imm=24` | rejected | Frames are 16-byte multiples. |

## Control

These operations read and write no flags. A is a GP register X0-X30:
register 31 would encode SP or XZR in these fields.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpStackPointer` | `A=0` | 4 | `ADD X0, SP, #0` (`MOV X0, SP`): A gets the stack pointer. |
| `OpStackPointer` | `A=31` | rejected | Register 31 is not a GP destination here. |
| `OpStackPointer` | `V=A:0` | rejected | A must be a GP register. |
| `OpSetStackPointer` | `A=9` | 4 | `ADD SP, X9, #0` (`MOV SP, X9`): SP gets A. |
| `OpSetStackPointer` | `A=31` | rejected | Register 31 is not a GP source here. |
| `OpLocalAddress` | `A=0 Imm=1048575` | 4 | `ADR X0, .+Imm`: A gets this instruction's address plus the signed byte offset Imm, position-independent. Imm need not be aligned. |
| `OpLocalAddress` | `A=7 SImm=-1048576` | 4 | The most negative offset, -1 MiB. |
| `OpLocalAddress` | `A=0 Imm=1048576` | rejected | Outside ADR's ±1 MiB reach. |
| `OpLocalAddress` | `A=0 SImm=-1048577` | rejected | Outside ADR's ±1 MiB reach. |
| `OpLocalAddress` | `A=31 Imm=0` | rejected | Register 31 would be XZR. |
| `OpJumpRegister` | `A=16` | 4 | `BR X16`: execution continues at the address in A. |
| `OpJumpRegister` | `A=31` | rejected | Register 31 would be XZR. |
| `OpTrap` | `Imm=0` | 4 | `BRK #0`: a breakpoint fault (SIGTRAP on Linux). Imm is the 16-bit comment field. |
| `OpTrap` | `Imm=65535` | 4 | `BRK #0xffff`. |
| `OpTrap` | `Imm=65536` | rejected | Imm must fit in 16 bits. |

## Split prologue

These operations make Go's split prologue (`OpStackCheck`, see the
machine.OpStackCheck doc) and its slow path's call of
`runtime.morestack_noctxt` (`OpMoreStack`). `OpStackCheck` reads Imm, the
frame's stack-pointer drop F (0 to 1 MiB), and Disp, the PC of its branch
target (the doc's Label), relative to the code as branch targets are. Its size
depends on Imm alone, in three classes; an encoder rejects a Disp out of
reach. With x = Imm-128, it branches when `SP-x` (or `SP` when Imm <= 128) is lower or
same than `g.stackguard0`, unsigned, and for the large class also when the
subtraction borrows. g is X28 and `g.stackguard0` is at `[X28, #16]`. X16
holds the guard and X17 `SP-x`; both are scratch in the Go and the C ABI. The
sequence writes NZCV. The branches are B.cond, so Label must be within
±1 MiB of each. `OpMoreStack` is `mov X3, X30; blr A`: X3 carries the
caller's return address to `morestack`, and BLR writes X30. It clobbers the
flags and every register the runtime clobbers.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpStackCheck` | `Imm=128 Disp=64` | 12 | Small (Imm <= 128): `ldr X16, [X28, #16]; cmp SP, X16; b.ls Label` (`F9400B90`, `EB3063FF`, B.LS). |
| `OpStackCheck` | `Imm=0 Disp=64` | 12 | A frameless function takes the small class. |
| `OpStackCheck` | `Imm=4096 Disp=64` | 16 | Medium (Imm <= 4096): `ldr X16, [X28, #16]; sub X17, SP, #x; cmp X17, X16; b.ls Label`. |
| `OpStackCheck` | `Imm=4097 Disp=64` | 28 | Large: `ldr X16, [X28, #16]; movz X17, #x[0:16]; movk X17, #x[16:32], lsl #16; subs X17, SP, X17, uxtx; b.lo Label; cmp X17, X16; b.ls Label`. |
| `OpStackCheck` | `Imm=1048576 Disp=64` | 28 | The largest frame, 1 MiB. |
| `OpStackCheck` | `Imm=1048577 Disp=64` | rejected | Imm is bounded to 1 MiB. |
| `OpStackCheck` | `Imm=128 Disp=2097152` | rejected | Label must be within ±1 MiB of the B.LS. |
| `OpStackCheck` | `Imm=128 Disp=62` | rejected | Label must be word-aligned. |
| `OpMoreStack` | `A=16` | 8 | `mov X3, X30; blr X16` (`AA1E03E3`, `D63F0200`): A holds `runtime.morestack_noctxt`'s address. |
| `OpMoreStack` | `A=3` | rejected | The link move overwrites X3 first. |
| `OpMoreStack` | `A=30` | rejected | A must not be the link register. |
| `OpMoreStack` | `A=31` | rejected | Register 31 is not a GP source here. |

## Atomics

`OpAtomic` performs the atomic `Arith` (`OpAtomicLoad`
… `OpAtomicCompareSwap`) at width `Bits` on the naturally aligned address in
B. A receives the old value, zero-extended; C is the operand (the value of a
store, the expected value of a compare-and-swap) and D the replacement. `Imm`
is the `op.MemoryOrder`: a load also takes `MemoryOrderAcquire` (1) and a store `MemoryOrderRelease` (2); read-modify-writes and compare-and-swap take only `MemoryOrderSequential` (0). A
release store is the same `STLR`. An acquire load is `LDAPR{B,H}` when
`WithCPU` selects a profile with `lrcpc` (FEAT_LRCPC), and `LDAR{B,H}`
otherwise (`CPU=lrcpc` in an example selects that profile). A
store reads no A. B, C and D are GP registers 0..30 other than X16 and X17,
but a store's C may be 31, XZR (WZR), which stores zero; and A, where it is written, differs from every input.

Without an LSE CPU profile the assembler emits the ARMv8.0 forms below. Loads are
`LDAR{B,H}` and stores `STLR{B,H}`. A read-modify-write is an exclusive loop:
`LDAXR{B,H} X16, [B]`, the operation into X17, `STLXR{B,H} WA, X17, [B]`,
`CBNZ WA` back, then `MOV A, X16`; the status register is A, so the loop
writes only X16, X17 and A and has no memory access between the exclusive
pair. A compare-and-swap compares X16 with C and branches out with `B.NE`
before the store-exclusive; it is the only form that writes NZCV. The
FEAT_LSE forms (`LDADDAL`, `MVN X16, C` then `LDCLRAL`, `LDSETAL`, `LDEORAL`,
`SWPAL`, and `MOV A, C; CASAL A, D, [B]`, with B/H variants) are selected by `WithCPU` when the resolved arm64 profile enables `lse`.
`PhysicalSizeWithCPU` measures the same selected forms. These LSE operations
preserve NZCV; the baseline `FlagFacts`, `ModifiedFlags` and `ImplicitWrites`
queries remain conservative for an LSE encoder.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpAtomic` | `A=3 B=4 Bits=8 Arith=OpAtomicLoad` | 4 | `LDARB W3, [X4]`; zero-extends. |
| `OpAtomic` | `A=3 B=4 Bits=16 Arith=OpAtomicLoad` | 4 | `LDARH`. |
| `OpAtomic` | `A=3 B=4 Bits=32 Arith=OpAtomicLoad` | 4 | `LDAR W3`. |
| `OpAtomic` | `A=3 B=4 Bits=64 Arith=OpAtomicLoad` | 4 | `LDAR X3`. |
| `OpAtomic` | `A=3 B=4 Bits=64 Imm=1 Arith=OpAtomicLoad` | 4 | Acquire without FEAT_LRCPC: `LDAR X3`. |
| `OpAtomic` | `CPU=lrcpc A=3 B=4 Bits=8 Imm=1 Arith=OpAtomicLoad` | 4 | Acquire with FEAT_LRCPC: `LDAPRB W3, [X4]`; zero-extends. |
| `OpAtomic` | `CPU=lrcpc A=3 B=4 Bits=16 Imm=1 Arith=OpAtomicLoad` | 4 | `LDAPRH`. |
| `OpAtomic` | `CPU=lrcpc A=3 B=4 Bits=32 Imm=1 Arith=OpAtomicLoad` | 4 | `LDAPR W3`. |
| `OpAtomic` | `CPU=lrcpc A=3 B=4 Bits=64 Imm=1 Arith=OpAtomicLoad` | 4 | `LDAPR X3`. |
| `OpAtomic` | `CPU=lrcpc A=3 B=4 Bits=64 Arith=OpAtomicLoad` | 4 | Sequential stays `LDAR`. |
| `OpAtomic` | `B=4 C=5 Bits=8 Arith=OpAtomicStore` | 4 | `STLRB W5, [X4]`. |
| `OpAtomic` | `B=4 C=5 Bits=16 Arith=OpAtomicStore` | 4 | `STLRH`. |
| `OpAtomic` | `B=4 C=5 Bits=32 Arith=OpAtomicStore` | 4 | `STLR W5`. |
| `OpAtomic` | `A=4 B=4 C=5 Bits=64 Arith=OpAtomicStore` | 4 | `STLR X5`. A is not read, so it may name an input. |
| `OpAtomic` | `B=4 C=5 Bits=64 Imm=2 Arith=OpAtomicStore` | 4 | Release: the same `STLR X5`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=8 Arith=OpAtomicAdd` | 20 | `LDAXRB W16; ADD W17, W16, W5; STLXRB W3, W17; CBNZ W3; MOV X3, X16`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=16 Arith=OpAtomicAdd` | 20 | Halfword exclusives. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=32 Arith=OpAtomicAdd` | 20 | Word exclusives. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=64 Arith=OpAtomicAdd` | 20 | `ADD X17, X16, X5`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=8 Arith=OpAtomicAnd` | 20 | `AND` in the loop. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=64 Arith=OpAtomicAnd` | 20 | |
| `OpAtomic` | `A=3 B=4 C=5 Bits=16 Arith=OpAtomicOr` | 20 | `ORR` in the loop. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=32 Arith=OpAtomicOr` | 20 | |
| `OpAtomic` | `A=3 B=4 C=5 Bits=8 Arith=OpAtomicXor` | 20 | `EOR` in the loop. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=64 Arith=OpAtomicXor` | 20 | |
| `OpAtomic` | `A=3 B=4 C=5 Bits=8 Arith=OpAtomicSwap` | 16 | `LDAXRB W16; STLXRB W3, W5; CBNZ W3; MOV X3, X16`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=16 Arith=OpAtomicSwap` | 16 | |
| `OpAtomic` | `A=3 B=4 C=5 Bits=32 Arith=OpAtomicSwap` | 16 | |
| `OpAtomic` | `A=3 B=4 C=5 Bits=64 Arith=OpAtomicSwap` | 16 | |
| `OpAtomic` | `A=3 B=4 C=5 D=6 Bits=8 Arith=OpAtomicCompareSwap` | 24 | `LDAXRB W16; CMP W16, W5; B.NE done; STLXRB W3, W6; CBNZ W3; done: MOV X3, X16`. Writes NZCV. |
| `OpAtomic` | `A=3 B=4 C=5 D=6 Bits=16 Arith=OpAtomicCompareSwap` | 24 | |
| `OpAtomic` | `A=3 B=4 C=5 D=6 Bits=32 Arith=OpAtomicCompareSwap` | 24 | `CMP W16, W5`. |
| `OpAtomic` | `A=3 B=4 C=5 D=6 Bits=64 Arith=OpAtomicCompareSwap` | 24 | `CMP X16, X5`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=12 Arith=OpAtomicAdd` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=32 Imm=1 Arith=OpAtomicAdd` | rejected | Read-modify-writes take only `MemoryOrderSequential`. |
| `OpAtomic` | `A=3 B=4 Bits=64 Imm=2 Arith=OpAtomicLoad` | rejected | A load takes Sequential or Acquire. |
| `OpAtomic` | `B=4 C=5 Bits=32 Imm=1 Arith=OpAtomicStore` | rejected | A store takes Sequential or Release. |
| `OpAtomic` | `A=3 B=4 Bits=64 Imm=4 Arith=OpAtomicLoad` | rejected | Imm must be a defined `op.MemoryOrder`. |
| `OpAtomic` | `A=3 B=4 C=5 Bits=32 Arith=OpAdd` | rejected | Arith must be an atomic operation. |
| `OpAtomic` | `A=3 V=B:1 Bits=64 Arith=OpAtomicLoad` | rejected | The address must be a GP register. |
| `OpAtomic` | `A=5 B=4 C=5 Bits=32 Arith=OpAtomicAdd` | rejected | A must differ from the inputs. |
| `OpAtomic` | `A=6 B=4 C=5 D=6 Bits=32 Arith=OpAtomicCompareSwap` | rejected | A must differ from the replacement. |
| `OpAtomic` | `A=3 B=16 Bits=64 Arith=OpAtomicLoad` | rejected | X16 and X17 are the loop temporaries. |
| `OpAtomic` | `A=3 B=4 C=17 Bits=64 Arith=OpAtomicSwap` | rejected | |
| `OpAtomic` | `B=4 C=31 Bits=64 Arith=OpAtomicStore` | 4 | `STLR XZR, [X4]`: register 31 in a store's C is XZR (WZR), a store of zero. |


### LSE CPU-profile forms

`CPU=lse` in an example means that the assembler uses
`WithCPU(profile)` with `(abi.CPUProfile{Extensions: []string{"lse"}}).Resolved("arm64")`.
The zero profile restores the ARMv8.0 forms. `Reset` retains the selected profile;
changing it updates subsequent instructions and a text assembler's validator.
A profile resolved for another architecture panics before changing the assembler.
Operands and memory orders have the same contracts
as the baseline forms. Only atomic AND needs X16 as a temporary; other LSE
forms write no implicit general register. AND and CAS have two instructions;
the other LSE forms have one.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpAtomic` | `CPU=lse A=3 B=4 Bits=8 Arith=OpAtomicLoad` | 4 | `LDAR`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 Bits=16 Arith=OpAtomicLoad` | 4 | `LDAR`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 Bits=32 Arith=OpAtomicLoad` | 4 | `LDAR`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 Bits=64 Arith=OpAtomicLoad` | 4 | `LDAR`; 64-bit value. |
| `OpAtomic` | `CPU=lse B=4 C=5 Bits=8 Arith=OpAtomicStore` | 4 | `STLR`; 8-bit value. |
| `OpAtomic` | `CPU=lse B=4 C=5 Bits=16 Arith=OpAtomicStore` | 4 | `STLR`; 16-bit value. |
| `OpAtomic` | `CPU=lse B=4 C=5 Bits=32 Arith=OpAtomicStore` | 4 | `STLR`; 32-bit value. |
| `OpAtomic` | `CPU=lse B=4 C=5 Bits=64 Arith=OpAtomicStore` | 4 | `STLR`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=8 Arith=OpAtomicAdd` | 4 | `LDADDAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=16 Arith=OpAtomicAdd` | 4 | `LDADDAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=32 Arith=OpAtomicAdd` | 4 | `LDADDAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=64 Arith=OpAtomicAdd` | 4 | `LDADDAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=8 Arith=OpAtomicAnd` | 8 | `MVN; LDCLRAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=16 Arith=OpAtomicAnd` | 8 | `MVN; LDCLRAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=32 Arith=OpAtomicAnd` | 8 | `MVN; LDCLRAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=64 Arith=OpAtomicAnd` | 8 | `MVN; LDCLRAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=8 Arith=OpAtomicOr` | 4 | `LDSETAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=16 Arith=OpAtomicOr` | 4 | `LDSETAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=32 Arith=OpAtomicOr` | 4 | `LDSETAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=64 Arith=OpAtomicOr` | 4 | `LDSETAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=8 Arith=OpAtomicXor` | 4 | `LDEORAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=16 Arith=OpAtomicXor` | 4 | `LDEORAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=32 Arith=OpAtomicXor` | 4 | `LDEORAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=64 Arith=OpAtomicXor` | 4 | `LDEORAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=8 Arith=OpAtomicSwap` | 4 | `SWPAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=16 Arith=OpAtomicSwap` | 4 | `SWPAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=32 Arith=OpAtomicSwap` | 4 | `SWPAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=64 Arith=OpAtomicSwap` | 4 | `SWPAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 D=6 Bits=8 Arith=OpAtomicCompareSwap` | 8 | `MOV; CASAL`; 8-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 D=6 Bits=16 Arith=OpAtomicCompareSwap` | 8 | `MOV; CASAL`; 16-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 D=6 Bits=32 Arith=OpAtomicCompareSwap` | 8 | `MOV; CASAL`; 32-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 D=6 Bits=64 Arith=OpAtomicCompareSwap` | 8 | `MOV; CASAL`; 64-bit value. |
| `OpAtomic` | `CPU=lse A=3 B=3 C=5 Bits=64 Arith=OpAtomicAdd` | rejected | The result aliases an input. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=16 Bits=64 Arith=OpAtomicAnd` | rejected | X16 remains reserved. |
| `OpAtomic` | `CPU=lse A=3 B=4 C=5 Bits=12 Arith=OpAtomicAdd` | rejected | Invalid width. |

## Mixed SP/ZR expansions (2026-11-07)

Narrow zero-count destinations, select conditions, saturating shift counts,
all-ones quotient divisors and flag-preserving decrement destinations use
strict `xn` fields. Register 31 would select SP in an immediate instruction
and ZR in another part of the operation (or unexpectedly write SP). The byte
and text assemblers reject these forms; size queries return zero. CountZeros
at 32/64 bits, rotation counts and zero/unchecked division keep their
consistent ZR fields.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCountZeros` | `A=31 B=1 Bits=16 Arith=OpLeadingZeros` | rejected | Narrow destination A must be xn. |
| `OpCountZeros` | `A=31 B=1 Bits=8 Arith=OpTrailingZeros` | rejected | Narrow destination A must be xn. |
| `OpOnesCount` | `A=0 B=1 Bits=64` | 16 | `FMOV D31, X1`, `CNT V31.8B, V31.8B`, `ADDV B31, V31.8B` and `FMOV W0, S31`: AdvSIMD, in every profile. Writes V31 (reported by `ImplicitWrites`), not NZCV. |
| `OpOnesCount` | `A=0 B=1 Bits=32` | 16 | Below 64 bits `FMOV S31, W1` starts it, so B must be zero-extended from Bits. |
| `OpOnesCount` | `A=0 B=1 Bits=12` | rejected | Bits must be 8, 16, 32 or 64. |
| `OpOnesCount` | `A=0 B=32 Bits=64` | rejected | GP only. |
| `OpSelect` | `A=0 B=31 C=2 D=3` | rejected | Condition B must be xn. |
| `OpShiftBy` | `A=0 B=1 C=31 Bits=32 Arith=OpShiftRightArithmetic` | rejected | Saturating count C must be xn. |
| `OpDivide` | `A=0 B=1 C=31 Bits=64 Arith=OpDivSigned Imm=1` | rejected | DivisionAllOnes quotient divisor C must be xn. |
| `OpDec` | `A=31 B=1 PreserveFlags` | rejected | Flag-preserving destination A must be xn. |

## Logical-immediate SP destinations (2026-11-08)

ORR and EOR immediate always encode SP at destination 31, including when
PreserveFlags is unset. AND immediate uses XZR only in its ANDS form;
flag-preserving AND uses SP. All SP destinations require the strict xn view
and are rejected; sources that consistently encode ZR remain valid.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=64 Arith=OpOr` | rejected | ORR immediate destination 31 is SP. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=64 Arith=OpXor` | rejected | EOR immediate destination 31 is SP. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=32 Arith=OpOr PreserveFlags` | rejected | ORR immediate destination 31 is WSP. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=32 Arith=OpXor PreserveFlags` | rejected | EOR immediate destination 31 is WSP. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=64 Arith=OpAnd PreserveFlags` | rejected | Plain AND immediate destination 31 is SP. |
| `OpBinaryImmediate` | `A=31 B=1 Imm=0xff Bits=64 Arith=OpAnd` | 4 | ANDS destination 31 is XZR. |

### Folded narrow integer memory accesses

`Bits` 8, 16 or 32 selects a byte, halfword or word access; loads
zero-extend and stores truncate. Indexed forms accept scale 1 or the access
size and no displacement. Offset forms accept -256..255 or a nonnegative
multiple of the access size through 4095 times that size. A byte access is
byte-order independent; wider accesses require native byte order.

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=4095` | 4 | byte scaled maximum |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=4096` | rejected | byte offset too large |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8190` | 4 | halfword scaled maximum |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8192` | rejected | halfword offset too large |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=16380` | 4 | word scaled maximum |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=16384` | rejected | word offset too large |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=255` | 4 | unaligned signed offset |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=257` | rejected | unaligned and outside signed range |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xffffffffffffff00` | 4 | signed minimum -256 |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xfffffffffffffeff` | rejected | -257 outside range |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=1` | 4 | byte indexed |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2` | 4 | scaled halfword index |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=4` | 4 | scaled word index |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=4` | 4 | scaled word index |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=2` | rejected | wrong scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=1 Disp=1` | rejected | indexed form has no displacement |

#### Narrow offset boundary matrix

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=255` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=4095` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=4096` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=255` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=4095` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Disp=4096` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=255` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8190` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8191` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=255` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=8190` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=16 Disp=8191` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=255` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=16380` | 4 | boundary |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=16381` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=0xfffffffffffffeff` | rejected | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=0xffffffffffffff00` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=255` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=16380` | 4 | boundary |
| `OpStoreOffset` | `A=1 B=0 Bits=32 Disp=16381` | rejected | boundary |

#### Narrow indexed scale and byte-order matrix

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=1` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=2` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=1` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=2` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=8 BigEndian` | 4 | byte order |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=1` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=4` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=1` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=2` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=16 Imm=4` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=16 BigEndian` | rejected | byte order |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=1` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=4` | 4 | accepted scale |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=2` | rejected | unsupported scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=1` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=4` | 4 | accepted scale |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=32 Imm=2` | rejected | unsupported scale |
| `OpLoadOffset` | `A=0 B=1 Bits=32 BigEndian` | rejected | byte order |

### Sign-extending narrow loads

`Arith=OpSignExtend` on a general load sign-extends the loaded Bits to 64
bits: LDRSB, LDRSH or LDRSW (LDURS* for the signed unscaled offsets) of the
X register. Offsets, scales and byte orders are those of the zero-extending
loads above.

| operation | fields | bytes | notes |
|---|---|---:|---|
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=4095 Arith=OpSignExtend` | 4 | `ldrsb x`, scaled offset |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8190 Arith=OpSignExtend` | 4 | `ldrsh x` |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=16380 Arith=OpSignExtend` | 4 | `ldrsw` |
| `OpLoadOffset` | `A=0 B=1 Bits=32 Disp=255 Arith=OpSignExtend` | 4 | `ldursw`, signed unscaled offset |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Disp=0xffffffffffffff00 Arith=OpSignExtend` | 4 | `ldursb`, -256 |
| `OpLoadOffset` | `A=0 B=1 Bits=16 Disp=8192 Arith=OpSignExtend` | rejected | offset too large |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=8 Imm=1 Arith=OpSignExtend` | 4 | `ldrsb x`, register offset |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=16 Imm=2 Arith=OpSignExtend` | 4 | `ldrsh x`, scaled index |
| `OpLoadAddress` | `A=0 B=1 C=2 Bits=32 Imm=4 Arith=OpSignExtend` | 4 | `ldrsw`, scaled index |
| `OpLoadOffset` | `A=0 B=1 Bits=8 Arith=OpShiftLeft` | rejected | Arith is 0 or OpSignExtend |
| `OpLoadOffset` | `V=A:1 B=1 Bits=32 Arith=OpSignExtend` | rejected | general destinations only |
| `OpLoadOffset` | `A=0 B=1 Bits=16 BigEndian Arith=OpSignExtend` | rejected | byte order, as for zero-extending loads |
| `OpStoreOffset` | `A=1 B=0 Bits=8 Arith=OpSignExtend` | rejected | loads only |
| `OpStoreAddress` | `A=1 B=2 C=0 Bits=8 Imm=1 Arith=OpSignExtend` | rejected | loads only |
| `OpLoadOffset` | `A=0 B=1 Arith=OpSignExtend` | rejected | 8, 16 or 32 bits |

The byte and text assemblers also have `SignedLoad32`, which no machine
operation selects: it takes the byte and halfword forms above and loads the
W register instead, LDRSB or LDRSH W (LDURSB or LDURSH W for the signed
unscaled offsets), which sign-extends to 32 bits and leaves bits 32-63 zero.
The baseline engine uses it for a narrow load sign-extended to 32 bits.

### Scalar floating-point data memory

| Operation | Operands | Bytes | Encoding |
| --- | --- | --- | --- |
| `OpStore32` | `A=1 V=B:0` | 4 | STR S. |
| `OpLoad64` | `V=A:0 B=1` | 4 | LDR D. |
| `OpStore64` | `A=1 V=B:0` | 4 | STR D. |
| `OpLoadOffset` | `V=A:0 B=1 Bits=32 Disp=16380` | 4 | Scaled maximum, LDR S. |
| `OpLoadOffset` | `V=A:0 B=1 Bits=32 Disp=16384` | rejected | Above scaled range. |
| `OpStoreOffset` | `A=1 V=B:0 Bits=64 Disp=0xffffffffffffff00` | 4 | Signed minimum, STUR D. |
| `OpStoreOffset` | `A=1 V=B:0 Bits=64 Disp=0xfffffffffffffeff` | rejected | Below signed range. |
| `OpLoadAddress` | `V=A:0 B=1 C=2 Bits=32 Imm=4` | 4 | Indexed LDR S. |
| `OpStoreAddress` | `A=1 B=2 V=C:0 Bits=64 Imm=8` | 4 | Indexed STR D. |
| `OpLoadOffset` | `V=A:0 B=1 Bits=16 Disp=0` | rejected | FP 16-bit loads are not supported. |
| `OpStore32` | `A=1 V=B:0 BigEndian` | rejected | FP data is native byte order only. |

### FP displacement boundary cases

| Operation | Operands | Bytes | Meaning |
| --- | --- | --- | --- |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0xffffffffffffff00` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0xffffffffffffff00` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=0xfffffffffffffeff` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=0xfffffffffffffeff` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=255` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=255` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=16380` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=16380` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=32 Disp=16384` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=32 Disp=16384` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0xffffffffffffff00` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0xffffffffffffff00` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=0xfffffffffffffeff` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=0xfffffffffffffeff` | rejected | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=255` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=255` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=32760` | 4 | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=32760` | 4 | FP displacement boundary. |
| `OpLoadOffset` | `V=A:1 B=2 Bits=64 Disp=32768` | rejected | FP displacement boundary. |
| `OpStoreOffset` | `A=2 V=B:1 Bits=64 Disp=32768` | rejected | FP displacement boundary. |

### FP indexed scale and bank cases

| Operation | Operands | Bytes | Meaning |
| --- | --- | --- | --- |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=1` | 4 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=1` | 4 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=2` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=2` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=4` | 4 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=4` | 4 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=32 Imm=8` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=32 Imm=8` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=1` | 4 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=1` | 4 | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=2` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=2` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=4` | rejected | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=4` | rejected | FP indexed scale. |
| `OpLoadAddress` | `V=A:1 B=2 C=3 Bits=64 Imm=8` | 4 | FP indexed scale. |
| `OpStoreAddress` | `A=2 B=3 V=C:1 Bits=64 Imm=8` | 4 | FP indexed scale. |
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
| `OpIntrinsic` | `V=A:3,B:4 Bits=32 Imm=106` | unsupported | Packed x86 estimates require amd64. |
| `OpVZeroUpper` | `-` | unsupported | Requires amd64 AVX. |
| `OpVZeroAll` | `-` | unsupported | Requires amd64 AVX. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=crc32 A=0 B=1 C=2 Bits=8 Imm=1` | 4 | CRC32CB W0, W1, W2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=crc32 A=0 B=1 C=2 Bits=16 Imm=1` | 4 | CRC32CH W0, W1, W2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=crc32 A=0 B=1 C=2 Bits=32 Imm=1` | 4 | CRC32CW W0, W1, W2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=crc32 A=0 B=1 C=2 Bits=64 Imm=1` | 4 | CRC32CX W0, W1, X2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto A=0 B=1 C=2 Bits=32 Imm=1` | rejected | Requires crc32. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3,C:4,D:5 Bits=32 Imm=8` | 4 | SHA1C. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3,C:4,D:5 Bits=32 Imm=9` | 4 | SHA1P. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3,C:4,D:5 Bits=32 Imm=10` | 4 | SHA1M. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3 Bits=32 Imm=11` | 4 | SHA1H. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3,C:4,D:5 Bits=32 Imm=12` | 4 | SHA1SU0. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha1 V=A:3,B:3,C:4 Bits=32 Imm=13` | 4 | SHA1SU1. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha2 V=A:3,B:3,C:4,D:5 Bits=32 Imm=14` | 4 | SHA256H. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha2 V=A:3,B:3,C:4,D:5 Bits=32 Imm=15` | 4 | SHA256H2. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha2 V=A:3,B:3,C:4 Bits=32 Imm=16` | 4 | SHA256SU0. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha2 V=A:3,B:3,C:4,D:5 Bits=32 Imm=17` | 4 | SHA256SU1. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:3,C:4 Bits=8 Imm=18` | 4 | AESE V3.16B, V4.16B: the state in A, which must equal B, and the key in C. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:3,C:4 Bits=8 Imm=19` | 4 | AESD V3.16B, V4.16B. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:4 Bits=8 Imm=20` | 4 | AESMC V3.16B, V4.16B. A may differ from B. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:4 Bits=8 Imm=21` | 4 | AESIMC V3.16B, V4.16B. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:4,C:5 Bits=8 Imm=18` | rejected | AESE and AESD write their state: A must equal B. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=aes V=A:3,B:3,C:4 Bits=32 Imm=18` | rejected | AES works on bytes: Bits must be 8. |
| `OpIntrinsic` | `Tag=nyanjit_crypto CPU=sha2 V=A:3,B:3,C:4 Bits=8 Imm=18` | rejected | Requires aes. |
