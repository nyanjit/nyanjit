# eBPF instruction forms

This table lists the `machine.Instruction` forms that the eBPF byte assembler
accepts, with their operand constraints and encoded sizes.

The table makes these assumptions:

- The assembler is `NewByteAssembler(abi.StackPlatform, 0)`. eBPF has no Go
  ABI, so the Go argument homes are always 0.
- The code is RFC 9669 eBPF, little-endian, at cpu version 3, except for
  the forms marked cpu v4 (signed division and remainder, sign-extending
  loads and `gotol`) and the atomic forms. The assembler encodes those
  whenever they are asked for; compile asks for them only with the CPU
  extensions `"v4"` and `"atomics"`. Every slot is 8 bytes; `lddw` takes
  two.
- Each example is assembled alone at PC 0. Branch targets are absolute PCs in
  `Imm`, multiples of 8, and a branch reaches 16 bits of slots from the slot
  after it.

GP register numbers are r0..r10, and the listing prints them as `r<n>` (`w<n>`
for 32-bit ALU and JMP32 operands). r10 is the read-only frame pointer: it may
be an address base, never a destination or a value. Expansions use r9 as their
scratch register, and the allocator never assigns it. There are no flags:
`OpCompareImmediate` and `OpCompareRegister` record their operands, and the
next `OpJumpIf` encodes them into its compare-and-branch. There are no FP or
vector registers. Frame slot `n` of an `f`-byte frame is at `8n - f` from r10 (`f` from the
last `OpFrameEnter`, 512 before one), within the 512 bytes the VM gives a
function, so there is no prologue. Calls are direct, to
functions of the program, with `RelocEBPFCall`; the VM keeps r6-r9 and r10 for
the caller. An expansion that builds a value in r9 rejects r9 among the
operands it reads afterwards. `PhysicalSize` is the authority for the sizes of forms that are
not listed here.

## Constants, symbols and moves

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpConst` | `A=1 Imm=3` | 8 | `mov r1, imm`: a sign-extended 32-bit value |
| `OpConst` | `A=1 Imm=0xffffffffffffffff` | 8 | -1 fits |
| `OpConst` | `A=1 Imm=0x80000000` | 8 | `mov w1, imm`: a zero-extended 32-bit value |
| `OpConst` | `A=1 Imm=0x123456789` | 16 | wider values: `lddw` |
| `OpConst` | `A=10 Imm=1` | rejected | A must be r0..r9 |
| `OpSymbol` | `A=1 Sym=foo` | 16 | `lddw` patched by `RelocEBPFImm64` |
| `OpMove` | `A=1 B=2` | 8 | `mov r1, r2` |
| `OpMove` | `A=1 B=1` | 0 | a self-move emits nothing |
| `OpMove` | `A=1 B=10` | rejected | r10 is not a value |

## Integer arithmetic

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBinary` | `A=1 B=1 C=2 Bits=64 Arith=OpAdd` | 8 | two-address: A = A op C when A is B |
| `OpBinary` | `A=1 B=2 C=3 Bits=64 Arith=OpSub` | 16 | otherwise `mov A, B` first |
| `OpBinary` | `A=2 B=1 C=2 Bits=64 Arith=OpMul` | 8 | a commutative op takes A = A op B when A is C |
| `OpBinary` | `A=2 B=1 C=2 Bits=64 Arith=OpSub` | 24 | a subtraction into C goes through r9 |
| `OpBinary` | `A=2 B=9 C=2 Bits=64 Arith=OpSub` | rejected | B must not be r9 there |
| `OpBinary` | `A=1 B=1 C=2 Bits=32 Arith=OpXor` | 8 | Bits below 64 use the 32-bit ALU, which zeroes the upper half |
| `OpBinary` | `A=1 B=1 C=2 Bits=64 Arith=OpAdd PreserveFlags` | 8 | there are no flags to preserve |
| `OpBinary` | `A=1 B=2 C=3 Bits=12 Arith=OpAdd` | rejected | Bits is 0, 8, 16, 32 or 64 |
| `OpBinary` | `A=1 B=2 C=3 Bits=64 Arith=OpShiftLeft` | rejected | Arith is OpAdd, OpSub, OpMul, OpAnd, OpOr or OpXor |
| `OpBinaryImmediate` | `A=1 B=1 Imm=5 Bits=64 Arith=OpAdd` | 8 | Imm is a sign-extended 32-bit value |
| `OpBinaryImmediate` | `A=1 B=2 SImm=-1 Bits=64 Arith=OpAnd` | 16 | |
| `OpBinaryImmediate` | `A=1 B=1 Imm=3 Bits=64 Arith=OpMul` | 8 | multiply takes an immediate too |
| `OpBinaryImmediate` | `A=1 B=1 Imm=0x100000000 Bits=64 Arith=OpAdd` | rejected | beyond 32 bits |
| `OpBinaryImmediate` | `A=1 B=1 Imm=5 Bits=64 Arith=OpAdd PreserveFlags` | 8 | there are no flags to preserve |
| `OpBinaryCarry` | `A=1 B=2 C=3 Arith=OpAdd` | unsupported | no carry flags |
| `OpInc` | `A=1 B=1` | unsupported | use `OpBinaryImmediate` |
| `OpDec` | `A=1 B=1` | 8 | `add r1, -1` |
| `OpDec` | `A=1 B=2` | 16 | |
| `OpDec` | `A=1 B=1 PreserveFlags` | 8 | |
| `OpMulAdd` | `A=1 B=2 C=3 D=4` | 32 | A = B + C*D, the product in r9 |
| `OpMulAdd` | `A=1 B=9 C=3 D=4` | rejected | B and D must not be r9 |
| `OpMulHigh` | `A=1 B=2 C=3 Bits=64` | unsupported | no multiply-high; selection expands it |
| `OpMulHighSigned` | `A=1 B=2 C=3 Bits=64` | unsupported | |
| `OpMulWide` | `A=1` | unsupported | 386 only |
| `OpCarryBit` | `A=1 B=2 C=3 Bits=64 Arith=OpAdd` | 48 | A = carry of B+C: the sum in r9, below B exactly when it carried |
| `OpCarryBit` | `A=1 B=2 C=3 Bits=64 Arith=OpSub` | 32 | A = borrow of B-C: B below C |
| `OpCarryBit` | `A=1 B=2 C=3 Bits=32 Arith=OpAdd` | rejected | Bits must be 64 |
| `OpCarryBit` | `A=1 B=2 C=3 Bits=64 Arith=OpAdd Carry=1` | rejected | no carry flags or operands to read |
| `OpWordCarry` | `A=1 B=2 C=3 D=4 Bits=64 Arith=OpAdd` | unsupported | |
| `OpAndNot` | `A=1 B=2 C=3 Bits=64` | unsupported | no and-not |
| `OpCountZeros` | `A=1 B=2 Bits=64 Arith=OpLeadingZeros` | unsupported | no bit counts; selection counts inline |
| `OpOnesCount` | `A=1 B=2 Bits=64` | unsupported | |
| `OpDivide` | `A=1 B=1 C=2 Bits=64 Arith=OpDiv Imm=0` | 8 | DivisionZero is what eBPF computes: x/0 is 0 |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpRem Imm=0` | 16 | x%0 is x |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpDiv Imm=2` | 16 | DivisionUnchecked is the same instruction |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpDiv Imm=1` | 40 | DivisionAllOnes: the divisor in r9, then `mov r1, -1` when it was 0 |
| `OpDivide` | `A=1 B=2 C=3 Bits=8 Arith=OpDiv Imm=1` | 40 | x/0 gives all ones at Bits |
| `OpDivide` | `A=2 B=1 C=2 Bits=32 Arith=OpRem Imm=0` | 24 | a divisor that is A goes through r9 |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpDivSigned Imm=0` | 16 | cpu v4 `sdiv`: x/0 is 0 and MIN / -1 is MIN |
| `OpDivide` | `A=1 B=1 C=2 Bits=32 Arith=OpRemSigned Imm=0` | 8 | cpu v4 `smod` on the low halves: x%0 is x and MIN % -1 is 0 |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpDivSigned Imm=1` | 40 | DivisionAllOnes guards as the unsigned division does |
| `OpDivide` | `A=1 B=2 C=3 Bits=16 Arith=OpDivSigned Imm=0` | unsupported | narrower signed division would read zero-extended operands: compile expands it |
| `OpDivide` | `A=1 B=2 C=3 Bits=64 Arith=OpMul Imm=0` | rejected | Arith is OpDiv or OpRem |

## Width changes and shifts

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpNarrow` | `A=1 B=2 Imm=32` | 8 | `mov w1, w2` zero-extends |
| `OpNarrow` | `A=1 B=1 Imm=8` | 8 | `and r1, 0xff` |
| `OpNarrow` | `A=1 B=2 Imm=16` | 16 | |
| `OpNarrow` | `A=1 B=2 Imm=12` | 24 | other widths: a shift pair |
| `OpNarrow` | `A=1 B=2 Imm=0` | rejected | Imm is 1..64 |
| `OpNarrow` | `A=1 B=2 Imm=8 Disp=4` | unsupported | no bit-field extract: Disp must be 0 |
| `OpSignExtend` | `A=1 B=1 Imm=32` | 16 | `lsh` + `arsh` by 64-Imm |
| `OpSignExtend` | `A=1 B=2 Imm=8` | 24 | |
| `OpSignExtend` | `A=1 B=2 Imm=65` | rejected | |
| `OpShift` | `A=1 B=1 Bits=64 Imm=3 Arith=OpShiftLeft` | 8 | Imm < Bits |
| `OpShift` | `A=1 B=2 Bits=32 Imm=3 Arith=OpShiftRight` | 16 | 32-bit and narrower logical shifts use the 32-bit ALU; the source is zero-extended |
| `OpShift` | `A=1 B=1 Bits=16 Imm=3 Arith=OpShiftRightArithmetic` | 16 | narrow arithmetic shifts: `lsh` by 64-Bits, `arsh` by 64-Bits+Imm |
| `OpShift` | `A=1 B=2 Bits=64 Imm=5 Arith=OpRotateLeft` | 40 | two shifts through r9 and an `or` |
| `OpShift` | `A=1 B=2 Bits=8 Imm=3 Arith=OpRotateRight` | 48 | narrow rotations mask the left shift |
| `OpShift` | `A=1 B=1 Bits=32 Imm=0 Arith=OpRotateRight` | 0 | a zero count in place emits nothing |
| `OpShift` | `A=1 B=2 Bits=64 Imm=64 Arith=OpShiftLeft` | rejected | Imm must be < Bits |
| `OpShiftBy` | `A=1 B=2 C=3 Bits=64 Arith=OpShiftLeft` | 40 | count in r9; counts of Bits or more give 0 |
| `OpShiftBy` | `A=1 B=2 C=3 Bits=64 Arith=OpShiftRightArithmetic` | 40 | the count is clamped to Bits-1: sign fill |
| `OpShiftBy` | `A=1 B=2 C=3 Bits=16 Arith=OpShiftRightArithmetic` | 64 | narrow arithmetic shifts sign-extend first and zero-extend the result |
| `OpShiftBy` | `A=1 B=2 C=3 Bits=64 Arith=OpRotateLeft` | unsupported | rotations by a register: selection rewrites them |
| `OpShiftBy` | `A=1 B=2 C=3 Bits=12 Arith=OpShiftLeft` | rejected | Bits is 8, 16, 32 or 64 |
| `OpShiftByModulo` | `A=1 B=2 C=3 Bits=64 Arith=OpShiftLeft` | 24 | the count modulo Bits: eBPF masks it at 64 and 32 bits |
| `OpShiftByModulo` | `A=1 B=1 C=3 Bits=32 Arith=OpShiftRight` | 16 | |
| `OpShiftByModulo` | `A=1 B=2 C=3 Bits=8 Arith=OpShiftLeft` | 40 | narrower widths mask the count and the result |

## Bit-field insert

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBitFieldInsert` | `A=1 B=1 C=2 Imm=4 Disp=4 Bits=32` | unsupported | no bit-field insert |

## Addressing and selection

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpScaled` | `A=1 B=2 C=3 Imm=1` | 16 | A = B + C*Imm; scale 1 is an add |
| `OpScaled` | `A=1 B=2 C=3 Imm=8` | 32 | a power-of-two scale: C shifted in r9 |
| `OpScaled` | `A=1 B=2 C=3 Imm=3` | 32 | other scales multiply in r9 |
| `OpScaled` | `A=1 B=9 C=3 Imm=8` | rejected | B must not be r9 |
| `OpScaled` | `A=1 B=2 C=3 Imm=8 Disp=8` | rejected | Disp must be 0 |
| `OpScaled` | `A=0 B=1 C=2 Imm=4 Bits=64 SignedIndex` | unsupported | SignedIndex requires arm64 |
| `OpSelect` | `A=1 B=2 C=3 D=4` | 32 | A = B != 0 ? C : D (`jeq`, `mov`, `ja`, `mov`) |
| `OpSelectFlags` | `A=1 C=3 D=4 Cond=Equal` | unsupported | no flags; use `OpSelect` |

## Memory

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpLoad64` | `A=1 B=2` | 8 | `ldxdw r1, [r2+0]` |
| `OpLoad64` | `A=1 B=2 BigEndian` | rejected | little-endian only; an explicitly little-endian access is the native one |
| `OpStore64` | `A=2 B=1` | 8 | `stxdw [r2+0], r1`: A is the address, B the value |
| `OpLoad8` | `A=1 B=2` | 8 | `ldxb` zero-extends |
| `OpStore8` | `A=2 B=1` | 8 | |
| `OpLoad16` | `A=1 B=2` | 8 | `ldxh` |
| `OpLoad16` | `A=1 B=2 Arith=OpSignExtend` | 8 | cpu v4 `ldxsh` sign-extends to 64 bits |
| `OpStore16` | `A=2 B=1` | 8 | |
| `OpStore16` | `A=2 B=1 Arith=OpAdd` | unsupported | |
| `OpLoad32` | `A=1 B=10` | 8 | `ldxw`; r10 may be the base |
| `OpLoad32` | `A=1 B=2 Arith=OpSignExtend` | 8 | cpu v4 `ldxsw` |
| `OpStore32` | `A=2 B=1` | 8 | |
| `OpStore32` | `A=2 B=10` | rejected | r10 is not a value |
| `OpStore32` | `A=2 B=1 Arith=OpAdd` | unsupported | |
| `OpLoadOffset` | `A=1 B=2 Disp=32767` | 8 | Disp is signed; 16 bits fit the instruction |
| `OpLoadOffset` | `A=1 B=2 Disp=0xffffffffffff8000` | 8 | |
| `OpLoadOffset` | `A=1 B=2 Disp=32768` | 24 | farther: Disp in r9, `add r9, B`, the access at r9 |
| `OpLoadOffset` | `A=1 B=2 Disp=0x123456789` | 32 | |
| `OpLoadOffset` | `A=1 B=2 Disp=8 Bits=16` | 8 | narrow offset accesses zero-extend |
| `OpLoadOffset` | `A=1 B=2 Disp=8 Bits=8 Arith=OpSignExtend` | 8 | cpu v4 `ldxsb` |
| `OpLoadOffset` | `A=1 B=2 Disp=32768 Bits=16 Arith=OpSignExtend` | 24 | |
| `OpLoadOffset` | `A=1 B=2 Disp=8 Arith=OpSignExtend` | rejected | a 64-bit load has nothing to extend |
| `OpLoadOffset` | `A=1 B=2 Disp=8 Bits=12` | rejected | Bits is 0, 8, 16, 32 or 64 |
| `OpStoreOffset` | `A=2 B=1 Disp=8` | 8 | `stxdw [r2+8], r1` |
| `OpStoreOffset` | `A=2 B=1 Disp=65536` | 24 | |
| `OpStoreOffset` | `A=2 B=1 Disp=8 Bits=32` | 8 | `stxw` |
| `OpStoreOffset` | `A=2 B=1 Disp=8 Bits=12` | rejected | |
| `OpStoreOffset` | `A=2 B=1 Disp=8 Arith=OpAdd` | unsupported | |
| `OpStoreOffset` | `A=2 B=9 Disp=65536` | rejected | a far store's value must not be r9 |
| `OpLoadAddress` | `A=1 B=2 C=3 Imm=8 Disp=16` | 32 | from B + C*Imm + Disp, the address in r9 |
| `OpLoadAddress` | `A=1 B=2 C=3 Imm=1` | 24 | |
| `OpLoadAddress` | `A=1 B=9 C=3 Imm=1` | rejected | the base must not be r9 |
| `OpLoadAddress` | `A=1 B=2 C=3 Imm=8 Disp=65536` | 40 | a far Disp is added in r9 |
| `OpLoadAddress` | `A=0 B=1 C=2 Imm=4 Bits=32 SignedIndex` | unsupported | SignedIndex requires arm64 |
| `OpLoadAddress` | `A=1 B=2 C=3 Imm=8 Bits=8` | 32 | narrow indexed accesses zero-extend |
| `OpLoadAddress` | `A=1 B=2 C=3 Imm=8 Bits=8 Arith=OpSignExtend` | 32 | cpu v4 |
| `OpStoreAddress` | `A=2 B=3 C=1 Imm=8 Disp=16` | 32 | A base, B index, C value |
| `OpStoreAddress` | `A=2 B=3 C=9 Imm=8` | rejected | the value must not be r9 |
| `OpStoreAddress` | `A=2 B=3 C=1 Imm=8 Bits=16` | 32 | |
| `OpStoreAddress` | `A=2 B=3 C=1 Imm=8 Bits=12` | rejected | |
| `OpStoreAddress` | `A=2 B=3 C=1 Imm=8 Arith=OpAdd` | unsupported | |

## Stack frame, slots and calls

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpSpill` | `A=1 Slot=0` | 8 | `stxdw [r10-512], r1`: slot n of an f-byte frame is at `r10 + 8n - f`, so slots ascend in memory; f is the last `OpFrameEnter`'s, and 512 before one |
| `OpSpill` | `A=1 Slot=63` | 8 | the last of the 512 bytes, `[r10-8]` |
| `OpSpill` | `A=1 Slot=64` | rejected | beyond the frame |
| `OpReload` | `A=1 Slot=2` | 8 | `ldxdw r1, [r10-496]` |
| `OpSlotAddress` | `A=1 Slot=1` | 16 | `mov r1, r10` + `add r1, -504` |
| `OpFrameEnter` | `Imm=64` | 0 | the VM gives the frame; later slots are addressed in its 64 bytes |
| `OpFrameEnter` | `Imm=520` | rejected | beyond 512 bytes |
| `OpFrameEnter` | `Imm=64 CallArea=8` | unsupported | no outgoing area: arguments are in registers |
| `OpFrameLeave` | `Imm=64` | 0 | |
| `OpReturn` | — | 8 | `exit` returns r0 |
| `OpCallSymbol` | `Sym=callee` | 8 | `call` src 1, patched by `RelocEBPFCall` |
| `OpCallC` | — | unsupported | calls are direct: use `OpCallSymbol` |
| `OpCallGo` | — | unsupported | no Go ABI |
| `OpSyscall` | — | unsupported | |
| `OpSaveLink` | `Slot=0` | unsupported | no link register |
| `OpRestoreLink` | `Slot=0` | unsupported | |
| `OpLoadIncoming` | `A=1 Imm=0` | unsupported | arguments arrive in r1-r5 |
| `OpSaveCFloat` | `A=0 Slot=0` | unsupported | no FP registers |
| `OpRestoreCFloat` | `A=0 Slot=0` | unsupported | |
| `OpSaveCVector` | `A=0 Slot=0` | unsupported | |
| `OpRestoreCVector` | `A=0 Slot=0` | unsupported | |
| `OpSaveCondition` | `Slot=0` | unsupported | |
| `OpRestoreCondition` | `Slot=0` | unsupported | |

## Compares and branches

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpCompareRegister` | `A=1 B=2` | 0 | records A, B for the next `OpJumpIf` |
| `OpCompareRegister` | `A=1 B=2 Cmp=Unsigned` | 0 | any comparison mode: the branch's condition is signed or unsigned |
| `OpCompareRegister` | `A=1 B=2 Bits=32` | rejected | Bits is 0 or 64; operands are compared whole |
| `OpCompareImmediate` | `A=1 Imm=5` | 0 | a nonnegative 32-bit immediate is the branch's own |
| `OpCompareImmediate` | `A=1 SImm=-5` | 8 | a negative one: `mov r9, imm`, compared as a register, since rbpf 0.4.3 zero-extends a 64-bit jump's immediate for the equality and unsigned conditions where RFC 9669 sign-extends it; A must not be r9 |
| `OpCompareImmediate` | `A=1 Imm=0x123456789` | 16 | wider ones: `lddw r9`, compared as a register |
| `OpCompareImmediate` | `A=1 Imm=5 Cmp=Signed` | 0 | |
| `OpCompareImmediate` | `A=1 Imm=5 Bits=32` | rejected | |
| `OpCompareSet` | `A=1 B=2 C=3 Bits=64 Cond=Less` | 32 | A = 1 when B and C satisfy Cond, else 0 (`j<cond>`, `mov 0`, `ja`, `mov 1`); A may alias B or C |
| `OpCompareSet` | `A=1 B=2 C=3 Bits=32 Cond=Greater` | 32 | 32-bit compares use JMP32 |
| `OpCompareSet` | `A=1 B=2 C=3 Bits=16 Cond=Below` | 32 | narrower unsigned and equality conditions compare the zero-extended operands |
| `OpCompareSet` | `A=1 B=2 C=3 Bits=8 Cond=Less` | 72 | a signed 8- or 16-bit condition compares unsigned with the sign bits flipped: `r9 = B ^ sign`, C flipped in place and back on both paths; B and C must not be r9 |
| `OpJump` | `Imm=16` | 8 | `ja`, ±32767 slots |
| `OpJump` | `Imm=262144` | 8 | the farthest forward: 32767 slots |
| `OpJump` | `Imm=262160` | rejected | out of reach |
| `OpJump` | `Imm=12` | rejected | the target must be a multiple of 8 |
| `OpJump` | `Imm=16 Long` | 8 | cpu v4 `gotol`: 32 bits of slots |
| `OpJump` | `Imm=0x10000000 Long` | 8 | |
| `OpJump` | `Imm=12 Long` | rejected | |
| `OpJump` | `Imm=16 Far` | 8 | Far is ignored |
| `OpJumpIf` | `Cond=Equal Imm=16` | 8 | `j<cond>` on the recorded pair |
| `OpJumpIf` | `Cond=AboveEqual Imm=8` | 8 | |
| `OpJumpIf` | `Cond=Equal Imm=16 Long` | 16 | the inverted condition over a cpu v4 `gotol` |
| `OpJumpIf` | `Cond=Less Imm=0x10000000 Long` | 16 | |
| `OpJumpIf` | `Cond=Equal Imm=16 Far` | rejected | no far form |
| `OpJumpIf` | `Cond=Equal Imm=16 Long Far` | rejected | |
| `OpJumpIf` | `Cond=Sign Imm=8` | rejected | conditions Equal..Above only |
| `OpBranchZero` | `A=1 Bits=64 Cond=Equal Imm=16` | 8 | `jeq A, 0` / `jne A, 0`; tests the whole register |
| `OpBranchZero` | `A=1 Bits=32 Cond=NotEqual Imm=16 Long` | 16 | the inverted test over a cpu v4 `gotol` |
| `OpBranchBit` | `A=1 Bits=64 Disp=3 Cond=NotEqual Imm=16` | unsupported | |
| `OpLoop` | `Imm=16` | unsupported | |
| `OpSetCount` | `A=1` | unsupported | |
| `OpJumpTable` | `A=1 B=2 Table=64,128` | unsupported | no indirect jumps |
| `OpReverseBytes` | `A=1 B=1 Bits=32` | 8 | `be32 r1` |
| `OpReverseBytes` | `A=1 B=2 Bits=64` | 16 | |
| `OpReverseBytes` | `A=1 B=2 Bits=8` | rejected | Bits is 16, 32 or 64 |

## Floating point and vectors

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpFloatBinary` | `V=A:1 V=B:2 V=C:3 Bits=64 Arith=OpFAdd` | unsupported | no FP: compile expands floating point in integers |
| `OpFloatFMA` | `V=A:1 V=B:2 V=C:3 V=D:4 Bits=64` | unsupported | |
| `OpFloatUnary` | `V=A:1 V=B:2 Bits=64 Arith=OpFSqrt` | unsupported | |
| `OpFloatMove` | `V=A:1 V=B:2` | unsupported | |
| `OpFloatBits` | `A=1 V=B:2 Bits=64` | unsupported | |
| `OpFloatSpill` | `V=A:1 Slot=0` | unsupported | |
| `OpFloatReload` | `V=A:1 Slot=0` | unsupported | |
| `OpFloatCompare` | `A=1 V=B:2 V=C:3 Bits=64` | unsupported | |
| `OpIntToFloat` | `V=A:1 B=2 Bits=64` | unsupported | |
| `OpFloatToInt` | `A=1 V=B:2 Bits=64` | unsupported | |
| `OpX87Result` | `V=A:1 Bits=64` | unsupported | |
| `OpLiteralLoad` | `V=A:1 Bits=64 Disp=64` | unsupported | no data in a program |
| `OpLiteralData` | `Data=0011223344556677` | unsupported | |
| `OpLiteralAddress` | `A=1 Disp=64` | unsupported | |
| `OpVector` | `V=A:1 V=B:2 V=C:3 Bits=64` | unsupported | no vectors: compile scalarizes them |
| `OpVectorMove` | `V=A:1 V=B:2` | unsupported | |
| `OpVectorSpill` | `V=A:1 Slot=0` | unsupported | |
| `OpVectorReload` | `V=A:1 Slot=0` | unsupported | |
| `OpIntrinsic` | `V=A:1 V=B:2` | unsupported | |
| `OpVZeroUpper` | — | unsupported | |
| `OpVZeroAll` | — | unsupported | |

## Barriers, hints and prefetch

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpBarrier` | `Barrier=Memory` | 0 | the target runs one thread: ordering barriers emit nothing; with the `"atomics"` extension compile emits a fence (`OpAtomic` above) instead |
| `OpBarrier` | `Barrier=Load` | 0 | |
| `OpBarrier` | `Barrier=Store` | 0 | |
| `OpBarrier` | `Barrier=Instruction` | unsupported | code cannot change while it runs |
| `OpBarrier` | `Barrier=Speculation` | unsupported | |
| `OpHint` | `Imm=1` | 0 | eBPF has no hints: a spin pause or a nop emits nothing |
| `OpPrefetch` | `A=1 Imm=0` | 0 | no prefetch |

## Atomics

`OpAtomic` performs `Arith` (`OpAtomicLoad` … `OpAtomicCompareSwap`) at width
`Bits` at the address B + Disp, Disp a signed 16-bit offset: A receives the
old value, C is the operand (the expected value of a compare-and-swap) and D
the replacement. These are the BPF_ATOMIC forms of the `"atomics"` extension;
without it compile makes atomics plain accesses and never asks for them.
Every form is fully ordered, as the kernel's value-returning atomics are,
whatever the memory order in Imm. The 8- and 16-bit read-modify-writes and
compare-and-swaps are a `cmpxchg` loop on the naturally aligned 32-bit word
that holds the field: the address in r9, the field's bit offset in A, and
r0, r4 and r5 as temporaries, which no operand may be in; A must differ from
C and D. The 8- and 16-bit loads and stores are plain accesses between two
fences, a fence being a fetch-or of 0 on `[r10-8]` through r0.

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpAtomic` | `A=1 B=2 Bits=64 Arith=OpAtomicLoad` | 16 | `mov r1, 0` + `atomic_fetch_or` |
| `OpAtomic` | `A=1 B=2 Bits=32 Imm=1 Arith=OpAtomicLoad` | 16 | Acquire is the same form |
| `OpAtomic` | `A=2 B=2 Bits=64 Arith=OpAtomicLoad` | rejected | A must not be B |
| `OpAtomic` | `A=1 B=2 Bits=8 Arith=OpAtomicLoad` | 40 | a fence, `ldxb`, a fence |
| `OpAtomic` | `A=0 B=2 Bits=16 Arith=OpAtomicLoad` | rejected | the fences use r0 |
| `OpAtomic` | `B=2 C=3 Bits=64 Arith=OpAtomicStore` | 16 | `mov r0, r3` + `xchg` |
| `OpAtomic` | `B=2 C=3 Bits=32 Imm=2 Disp=8 Arith=OpAtomicStore` | 16 | Release is the same form; Disp is the instruction's offset |
| `OpAtomic` | `B=0 C=3 Bits=64 Arith=OpAtomicStore` | rejected | B must not be r0 |
| `OpAtomic` | `B=2 C=3 Bits=16 Arith=OpAtomicStore` | 40 | a fence, `stxh`, a fence |
| `OpAtomic` | `A=1 B=2 C=3 Bits=64 Arith=OpAtomicAdd` | 16 | `mov r1, r3` + `atomic_fetch_add` |
| `OpAtomic` | `A=1 B=2 C=3 Bits=32 Arith=OpAtomicAnd` | 16 | 32-bit forms return the old value zero-extended |
| `OpAtomic` | `A=1 B=2 C=1 Bits=64 Arith=OpAtomicOr` | 8 | A may be C |
| `OpAtomic` | `A=1 B=2 C=3 Bits=64 Disp=0xfffffffffffffff8 Arith=OpAtomicXor` | 16 | |
| `OpAtomic` | `A=1 B=2 C=3 Bits=64 Disp=32768 Arith=OpAtomicXor` | rejected | Disp is 16 bits |
| `OpAtomic` | `A=1 B=2 C=3 Bits=64 Arith=OpAtomicSwap` | 16 | `xchg` |
| `OpAtomic` | `A=2 B=2 C=3 Bits=64 Arith=OpAtomicSwap` | rejected | A must not be B |
| `OpAtomic` | `A=1 B=2 C=3 D=6 Bits=64 Arith=OpAtomicCompareSwap` | 24 | `mov r0, r3`, `cmpxchg`, `mov r1, r0` |
| `OpAtomic` | `A=1 B=2 C=3 D=0 Bits=32 Arith=OpAtomicCompareSwap` | rejected | D must not be r0 |
| `OpAtomic` | `A=1 B=2 C=3 Bits=8 Arith=OpAtomicAdd` | 192 | the word loop: A takes the bit offset |
| `OpAtomic` | `A=1 B=9 C=3 Bits=16 Disp=6 Arith=OpAtomicSwap` | 192 | the address may be in r9; Disp is added to it |
| `OpAtomic` | `A=1 B=2 C=3 D=6 Bits=16 Arith=OpAtomicCompareSwap` | 200 | a mismatch leaves the loop |
| `OpAtomic` | `A=1 B=2 C=4 Bits=8 Arith=OpAtomicOr` | rejected | no operand in r0, r4 or r5 |
| `OpAtomic` | `A=3 B=2 C=3 Bits=8 Arith=OpAtomicXor` | rejected | A must differ from C |
| `OpAtomic` | `A=1 B=2 C=3 Bits=12 Arith=OpAtomicAdd` | rejected | |

## Tail calls and control

| Opcode | Example | Bytes | Constraints |
| --- | --- | --- | --- |
| `OpTailCall` | `Imm=0` | unsupported | eBPF tail calls need a helper and a program array |
| `OpStackPointer` | `A=1` | unsupported | the frame pointer is r10, not a stack pointer |
| `OpSetStackPointer` | `A=1` | unsupported | |
| `OpLocalAddress` | `A=1 Imm=0` | unsupported | |
| `OpJumpRegister` | `A=1` | unsupported | no indirect jumps |
| `OpTrap` | — | unsupported | |
| `OpStackCheck` | — | unsupported | no split prologues |
| `OpMoreStack` | — | unsupported | |
