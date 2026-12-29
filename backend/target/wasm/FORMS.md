# WebAssembly instruction forms

This table lists the instruction forms that the WebAssembly byte assembler
(`ByteAssembler`) accepts, by immediate kind, with their operand constraints
and encoded sizes. `TestDocumentedForms` assembles every row and checks its
size, or that it is rejected.

The table makes these assumptions:

- Each example is one call, written as the Go call with the `Opcode`
  constant's name and the `wasm.` prefix left out. It is assembled after the
  locals and inside 200 open blocks, the innermost an `if`, so branch depths
  up to 200 are valid and an `else` may follow. The size is that call's
  bytes alone; a `Locals` row is assembled first in a fresh assembler.
  Where the Go argument is a slice or an array, the example abbreviates
  it: `BrTable(0 1 2, 3)` lists the targets (`-` for none), `V128Const(0)`
  and `Shuffle(31)` give all 16 bytes or lanes one value, and
  `Locals(1 i32, 200 i64)` lists the runs as count and type.
- WebAssembly has no registers. The caller keeps the operand stack and the
  structure: the assembler checks immediates, branch depths against the
  open blocks, and that `else` is in an `if`; it does not type the stack. An
  engine's validation does that.
- `Opcode` values follow the specification's binary format. An instruction
  of the 0xFC or 0xFD prefix is the prefix and the subopcode as a LEB128
  u32: the SIMD subopcodes from 0x80 and relaxed SIMD's (0x100 to 0x113)
  take two bytes, so such an instruction is 3 bytes before its immediates.
- An index or offset is a LEB128 u32 (u64 for a memory64 offset), 1 to 5
  bytes (10). `i32.const` and `i64.const` take a LEB128 s32 or s64, 1 to 5
  or 1 to 10 bytes. A relocated operand is always a padded 5-byte LEB128,
  so its size does not depend on the value the module writer puts there.
- A rejected call records the assembler's first error; `Bytes` and
  `Relocations` then return nil.

There is no size function like the native `PhysicalSize`: Wasm branches by
structure depth and has no branch relaxation, so nothing needs a size
before encoding.

## Size ranges by kind

| Kind | Methods | Bytes |
| --- | --- | --- |
| none | `Op` | 1 to 3 |
| index | `Index` | 2 to 7 |
| two indices | `Indices` | 3 to 12 |
| block type | `Block` | 2, or 6 with a type index |
| branch table | `BrTable` | 3 and up: 1 to 5 per target |
| memarg | `Memory` | 3 to 12, memory64 offsets up to 17 |
| lane | `Lane` | 3 |
| memarg and lane | `MemoryLane` | 5 to 13, memory64 offsets up to 18 |
| constant | `I32Const`, `I64Const`, `F32Const`, `F64Const`, `V128Const` | 2 to 6, 2 to 11, 5, 9, 18 |
| shuffle | `Shuffle` | 18 |
| typed select | `SelectTyped`, `RefNull` | 3, 2 |
| relocated | `Symbol` | 6, or 7 for `call_indirect` |
| locals | `Locals` | 1 and up: 2 to 6 per run |

## No immediate

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Op(I32Add)` | 1 | one-byte opcode |
| `Op(Unreachable)` | 1 | |
| `Op(Else)` | 1 | in an `if` without an `else` yet |
| `Op(End)` | 1 | closes the innermost block; with none open, the function body, after which nothing may follow |
| `Op(I32TruncSatF32S)` | 2 | 0xFC prefix |
| `Op(I8x16Add)` | 2 | 0xFD prefix, subopcode below 0x80 |
| `Op(I16x8Abs)` | 3 | subopcode 0x80: a two-byte LEB128 |
| `Op(I8x16RelaxedSwizzle)` | 3 | relaxed SIMD, subopcode 0x100 |
| `Op(Call)` | rejected | `call` takes an index: `Index` or `Symbol` |
| `Op(I32Const)` | rejected | constants have their own methods |

## One index

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Index(LocalGet, 0)` | 2 | local, global, label, function, table, element or data index |
| `Index(LocalGet, 127)` | 2 | |
| `Index(LocalGet, 128)` | 3 | |
| `Index(LocalGet, 16384)` | 4 | |
| `Index(LocalSet, 4294967295)` | 6 | |
| `Index(Br, 200)` | 3 | a depth of at most the open blocks |
| `Index(BrIf, 201)` | rejected | beyond the open blocks |
| `Index(Call, 3)` | 2 | a plain function index; `Symbol` relocates one |
| `Index(MemorySize, 0)` | 2 | memory index |
| `Index(MemoryFill, 0)` | 3 | 0xFC prefix |
| `Index(DataDrop, 1)` | 3 | |
| `Index(TableSize, 0)` | 3 | |
| `Index(RefFunc, 2)` | 2 | |
| `Index(I32Add, 0)` | rejected | `i32.add` has no immediate |

## Two indices

The indices are in the binary format's order: type and table, element
segment and table, data segment and memory, destination and source.

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Indices(CallIndirect, 0, 0)` | 3 | type index, table index |
| `Indices(CallIndirect, 200, 0)` | 4 | |
| `Indices(ReturnCallIndirect, 1, 0)` | 3 | the tail-call extension |
| `Indices(MemoryCopy, 0, 0)` | 4 | destination and source memories |
| `Indices(MemoryInit, 1, 0)` | 4 | data segment, memory |
| `Indices(TableCopy, 0, 1)` | 4 | destination and source tables |
| `Indices(TableInit, 0, 0)` | 4 | element segment, table |
| `Indices(LocalGet, 0, 0)` | rejected | |

## Block type

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Block(Block, empty)` | 2 | the empty type, 0x40 |
| `Block(Loop, i64)` | 2 | one result of a value type |
| `Block(If, v128)` | 2 | |
| `Block(Block, type:i64,i64->i64)` | 6 | a type index, padded and relocated by `RelocWasmTypeIndex` with the canonical type name |
| `Block(Block, type:i64)` | rejected | not a canonical type name |
| `Block(Br, empty)` | rejected | only `block`, `loop` and `if` |

## Branch table

| Example | Bytes | Constraints |
| --- | --- | --- |
| `BrTable(-, 0)` | 3 | no targets: always the default |
| `BrTable(0 1 2, 3)` | 6 | the targets, then the default |
| `BrTable(200 128, 0)` | 7 | depths of 128 and more take two bytes |
| `BrTable(0, 201)` | rejected | every depth at most the open blocks |

## Memory access

The alignment is log2 of the alignment in bytes, at most the access's
natural one.

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Memory(I32Load, 2, 0)` | 3 | natural alignment |
| `Memory(I32Load, 0, 0)` | 3 | unaligned: alignment is a hint |
| `Memory(I64Store, 3, 128)` | 4 | |
| `Memory(I32Load8U, 0, 4294967295)` | 7 | the largest 32-bit offset |
| `Memory(I64Load, 3, 1099511627776)` | 8 | a 64-bit offset, for memory64 |
| `Memory(I32Load, 3, 0)` | rejected | beyond the natural alignment |
| `Memory(V128Load, 4, 0)` | 4 | 0xFD prefix |
| `Memory(V128Load64Zero, 3, 16)` | 4 | |
| `Memory(V128Load8Lane, 0, 0)` | rejected | a lane access: `MemoryLane` |

## Lanes

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Lane(I8x16ExtractLaneS, 15)` | 3 | a lane below the lane count |
| `Lane(F64x2ReplaceLane, 1)` | 3 | |
| `Lane(I32x4ExtractLane, 4)` | rejected | |
| `MemoryLane(V128Load8Lane, 0, 0, 15)` | 5 | memarg, then the lane |
| `MemoryLane(V128Store64Lane, 3, 8, 1)` | 5 | |
| `MemoryLane(V128Load8Lane, 0, 0, 16)` | rejected | |
| `MemoryLane(V128Load16Lane, 2, 0, 0)` | rejected | beyond the natural alignment |

## Constants and shuffles

| Example | Bytes | Constraints |
| --- | --- | --- |
| `I32Const(0)` | 2 | LEB128 s32 |
| `I32Const(63)` | 2 | |
| `I32Const(64)` | 3 | |
| `I32Const(-64)` | 2 | |
| `I32Const(-65)` | 3 | |
| `I32Const(2147483647)` | 6 | |
| `I32Const(-2147483648)` | 6 | |
| `I64Const(-9223372036854775808)` | 11 | LEB128 s64 |
| `I64Const(9223372036854775807)` | 11 | |
| `F32Const(0x3f800000)` | 5 | the bit pattern, little-endian |
| `F64Const(0x7ff8000000000000)` | 9 | NaN payloads are kept |
| `V128Const(0)` | 18 | 16 bytes in memory order |
| `Shuffle(31)` | 18 | 16 lanes, each below 32 |
| `Shuffle(32)` | rejected | |

## Typed select and references

| Example | Bytes | Constraints |
| --- | --- | --- |
| `SelectTyped(i64)` | 3 | `select (result i64)`: a vector of one type |
| `SelectTyped(v128)` | 3 | |
| `RefNull(funcref)` | 2 | |
| `RefNull(externref)` | 2 | |
| `RefNull(i32)` | rejected | a reference type |

## Relocated operands

`Symbol` appends an instruction whose operand is a padded 5-byte LEB128
zero, with a `machine.Relocation` at its first byte. The module writer
resolves it (`Encode`) or records it for wasm-ld (`Object`).

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Symbol(Call, RelocWasmFunctionIndex, f)` | 6 | the function's index |
| `Symbol(ReturnCall, RelocWasmFunctionIndex, f)` | 6 | the tail-call extension |
| `Symbol(CallIndirect, RelocWasmTypeIndex, type:i32->i32)` | 7 | the type index, then table 0 |
| `Symbol(ReturnCallIndirect, RelocWasmTypeIndex, type:->)` | 7 | |
| `Symbol(GlobalGet, RelocWasmGlobalIndex, __stack_pointer)` | 6 | |
| `Symbol(GlobalSet, RelocWasmGlobalIndex, __stack_pointer)` | 6 | |
| `Symbol(I32Const, RelocWasmTableIndex, f)` | 6 | a function's table index, padded SLEB |
| `Symbol(I32Const, RelocWasmMemoryAddress, d)` | 6 | a data symbol's address, padded SLEB |
| `Symbol(I64Const, RelocWasmMemoryAddress, d)` | rejected | no 64-bit address relocation |
| `Symbol(Call, RelocWasmTypeIndex, f)` | rejected | the encoding must fit the instruction |
| `Symbol(CallIndirect, RelocWasmTypeIndex, f)` | rejected | not a canonical type name |
| `Symbol(Call, RelocEBPFCall, f)` | rejected | only the WebAssembly relocations |

## Locals

`Locals` comes before any instruction; without it, the first instruction
declares no locals (one byte).

| Example | Bytes | Constraints |
| --- | --- | --- |
| `Locals()` | 1 | no locals |
| `Locals(1 i32)` | 3 | the run count, then each run's count and type |
| `Locals(1 i32, 200 i64)` | 6 | |
| `Locals(1 funcref)` | 3 | |
| `Locals(1 0x40)` | rejected | a value type |

## Canonical type names

A function type is named `type:` followed by its parameter types, `->` and
its result types, each list separated by commas, with the text format's
names: `type:i64,i64->i64`, `type:->i32`, `type:i32->`, `type:->`. A
`Function`'s `abi.Signature` gives its type word by word:

| Word | Wasm type |
| --- | --- |
| `WordUnsigned`, `WordSigned` of 8, 16 or 32 bits or `NativeWidth` | `i32` |
| `WordUnsigned`, `WordSigned` of 64 bits | `i64` |
| `WordFloat` of 32 bits | `f32` |
| `WordFloat` of 64 bits | `f64` |
| `WordPointer` of 32 bits or `NativeWidth` | `i32` |
| `WordPointer` of 64 bits | `i64` |
