// Package wasm encodes WebAssembly function bodies and writes them into
// modules and relocatable objects. It is the reusable form of the target:
// an encoder (ByteAssembler), a text form for listings (TextAssembler), a
// policy for instruction selection (Policy), the documented instruction
// forms (FORMS.md) and the module writer (Module).
//
// WebAssembly has no registers, so unlike the native targets the
// assemblers are not machine.Assembler: their methods append one Wasm
// instruction each, named by Opcode, and the caller keeps the structure
// (block depths) and the operand stack. References to other functions,
// types, globals and data are padded 5-byte LEB128 fields with a
// machine.Relocation each, as the WebAssembly tool conventions' "Linking"
// needs, so the same bytes go into a module (Module.Encode, which resolves
// them) or a relocatable object for wasm-ld (Module.Object, which records
// them).
//
// # Relocations
//
// A relocation names its target by Symbol:
//
//   - RelocWasmFunctionIndex: the name of a function (call, return_call);
//   - RelocWasmTableIndex: the name of a function whose table index the
//     code takes (i32.const). Encode places every such function in table 0,
//     from index 1: index 0 stays null, as wasm-ld leaves it;
//   - RelocWasmTypeIndex: a canonical type name (call_indirect,
//     return_call_indirect, and the block type of a block, loop or if);
//   - RelocWasmGlobalIndex: a global. Only "__stack_pointer" is known: Encode
//     defines it at the end of the module's reserved area, and Object
//     imports it from "env";
//   - RelocWasmMemoryAddress: a data symbol's address (i32.const). The data
//     symbols are NyanJIT's own: the math functions' table,
//     "__nyanjit_math_pi4". Encode places each one the code addresses at
//     the start of the reserved area, and Object defines it, weak and
//     hidden; another name is an Encode error and, in an object, an
//     undefined data symbol.
//
// # NyanJIT's own functions
//
// A call of a software floating-point function, "__nyanjit_softfloat_fma32"
// or "__nyanjit_softfloat_fma64" (OpFMA's lowering), makes Module.Add bring
// the function into the module, once and unexported; Object defines it,
// weak and hidden, so that several objects may carry it. Names beginning
// "__nyanjit_" are refused for other functions.
//
// # Canonical type names
//
// A function type is named "type:" followed by its parameter types, "->"
// and its result types, each list separated by commas and written with the
// text format's names (i32, i64, f32, f64, v128, funcref, externref). For
// example "type:i64,i64->i64", "type:->i32" and "type:i32->". There are no
// spaces, and the names are lower case.
//
// A Function's abi.Signature gives its Wasm type word by word: a
// WordUnsigned or WordSigned of 8, 16 or 32 bits or of NativeWidth is i32,
// one of 64 bits i64; a WordFloat of 32 bits is f32, of 64 bits f64; a
// WordPointer of 32 bits or NativeWidth is i32, one of 64 bits i64. Words of
// up to 32 bits travel zero- or sign-extended to 32 as their kind says; the
// Wasm type does not record the narrow width.
//
// # Errors
//
// The first invalid call to an assembler, with an opcode of the wrong
// immediate kind or an operand out of range, records an error and makes
// the assembler ignore every later call. Err returns it; Bytes and
// Relocations then return nil, and Module.Add refuses a Function without
// code. A TextAssembler's listing ends with the error, as a comment.
package wasm
