# WebAssembly as a NyanJIT target (design draft, 2026-12-29)

Status: approved by the user on 2026-12-29, including the API of section 7.
Step 4a (`backend/target/wasm`) landed as 2feadcb; step 4b (the emitter in
`compile`) landed as ce05bba, with what it decided and deferred in section
12; steps 4c and 4d (the rest of section 3, RegStackify, the size and
scale checks) are built, as section 13 records. The user approved, on
2026-12-29, the exported names 4a and 4b asked for: `ByteAssembler.Err`,
`TextAssembler.Err`, `Module.Declare`, `Opcode.String`, `ValType.String` and
`Policy.Barrier`. Anything exported beyond those and section 7 still needs
approval.

## 1. Scope

- **Code:** WebAssembly 2.0 (multi-value, SIMD128, saturating conversions,
  sign extension, bulk memory), as raptormark needs. Wasm 3.0 features are
  CPU extensions, like the native targets' (section 5): tail calls,
  memory64, relaxed SIMD.
- **Execution:** `ContextExternal` only. A unit is one function body with
  relocations, and a module writer in `backend/target/wasm` collects units
  into a module or a relocatable object for wasm-ld. There is no `Bind`.
- **Pointer width:** 32 bits. `NativeWidth` resolves to 32, as on 386, so
  native values, `WordPointer` words and addresses are i32. Explicitly
  64-bit values stay i64, so nyanheft's `(i64, i64) -> i64` blocks are
  unchanged. Under `"memory64"`, the width is 64.
- **Threads:** single-threaded. Wasm 2.0 has no atomics, so atomics,
  ordered accesses and fences become plain accesses and nothing, as on eBPF
  by default and as in wasmgen.

## 2. Where it sits in the pipeline

The optimized tier lowers a function block by block. `lowerControlProgram`
(`compile/program_control.go:110`) walks `ir.Control`'s steps and, for each
block, selects the segment (`selectProgramBuffers`, `compile/select.go:43`,
giving a `machine.SelectedProgram` over virtual values), then allocates and
emits physical code. There is no whole-function selected form.

The Wasm emitter is a second driver beside it, sharing everything up to
selection:

1. **The common front:** sealing, the vector legalizer, the expansions
   (math intrinsics, division and count fallbacks) and threading of
   cross-block uses into label parameters. Var promotion is skipped, since
   a Var's home is simply a local: selection already emits Var reads and
   writes as `SelectedHomeGet` and `SelectedHomeSet` naming the Var
   (`compile/select.go:901-907`), and the emitter maps each Var part to a
   local, ignoring the `HomePlan`.
2. **Per-block selection** with a Wasm selection target, whose policy hooks
   in section 3 say what Wasm has.
3. **Locals:**
   - a local per selected value. Its type comes from the instruction that
     produces it: i32 or i64 by width for integer results, f32 or f64 for
     FP ones, v128 for vectors;
   - IR values are bit patterns, so a value produced as an integer and
     consumed as a float, or the reverse, gets a `reinterpret` at the
     consumer. A Var or label parameter used both ways gets the integer
     type, with reinterprets at the FP uses;
   - one local per Var part and per label parameter, except a parameter
     that receives one value on every edge (or itself, around a loop), as
     threading passes a value through every block between its definition
     and its use: it reads that value's local, and no edge copies to it
     (`compile/wasm_params.go`, 2026-12-31);
   - an edge with label arguments assigns the parameter locals as a
     parallel copy, through temporaries when a cycle needs them.

   Wasm engines allocate registers themselves, so there is no register
   allocation and nothing spills. Engines do limit a function's locals,
   though (V8 and others to 50,000), and a large function, at SQLite's
   scale, could have more values than that. So locals of one type are
   reused once their values are dead, by a linear pass over each block's
   liveness, which also keeps the local count near the live maximum. Only
   values local to a block are reused this way; Var parts and label
   parameters keep their own locals.
4. **Structure:**
   - the stackifier turns `ir.Control`'s graph into `block`, `loop`, `br`,
     `br_if` and `br_table`, after Ramsey's "Beyond Relooper", as wasmgen
     does;
   - an irreducible graph gets one `loop` around a `br_table` on a state
     local;
   - this ports wasmgen's `cfg.go` and nyanheft's `internal/irgraph`,
     unexported, in `compile`.
5. **Encoding:**
   - each selected instruction becomes its Wasm instructions:
     `local.get` operands, the operation, `local.set` the result;
   - a second pass keeps a single-use value on the operand stack when its
     consumer comes next (LLVM's RegStackify). It only shrinks the code,
     since engines don't depend on it, so it is phase 2; the size
     comparison with wasmgen (section 6) applies after it;
   - the encoding (opcode bytes and LEB128 immediates) goes through the
     exported, reusable assembler of `backend/target/wasm` (section 7), as
     the native targets' encoders do (user, 2026-12-29, Q1);
   - references to other functions, types, globals and data are padded
     5-byte LEBs with relocations, as wasm-ld's object format needs. A
     relocation names its target by `Symbol`: a function or data symbol, the
     global `__stack_pointer`, or for a type index a canonical signature
     name (for example `type:i64,i64->i64`), which the module writer turns
     into an index. `machine.Relocation` has no addend, so a data address
     plus an offset is the symbol's address and an `i32.add`.

Selection runs per block in both drivers, so a new IR operation that
selection covers needs only an encoding in each, as with the native targets.

## 3. Lowering decisions

- **Integers:**
  - i32 for values of up to 32 bits, kept zero-extended at 8 and 16 bits, as
    in wasmgen; i64 for 64 bits;
  - division traps on a zero divisor and on signed `MIN ÷ −1` in Wasm, and
    remainder on a zero divisor only (`rem_s` of `MIN, −1` gives 0, as the
    IR wants). So `DivisionZero` and `DivisionAllOnes` add a zero guard, and
    signed division also a `MIN ÷ −1` guard. `DivisionUnchecked` is the bare
    instruction;
  - shifts by register mask the count, which is `OpShiftByModulo` exactly;
    `OpShiftLeftBy` and its kin add the count test;
  - `select` is Wasm's `select`;
  - rotations, the bit counts and sign extension are direct;
  - multiply high, byte reversal and the carry operations use the existing
    selection fallbacks.
- **Floating point:**
  - add, sub, mul, div, sqrt, abs, neg, copysign, the compares, and
    `f64.min`/`f64.max` (IEEE minimum and maximum, exactly `OpFMin` and
    `OpFMax`) are direct;
  - `trunc_sat` is `ConversionSaturate` exactly, and `ConversionNative` gets
    the same;
  - the rounding functions `FFloor`, `FCeil`, `FTrunc` and `FRoundToEven`
    are Wasm's `floor`, `ceil`, `trunc` and `nearest`, through a selection
    hook that only Wasm answers (`floatIntrinsicTarget`, section 14), which
    arm64's `FRINT*` and SSE4.1's `ROUNDSD` could answer later. `FRound`
    (ties away from zero) has no instruction; the same hook takes it whole
    and the emitter gives it an exact short form of `trunc`, a compare and
    `copysign` (section 14). Native targets keep its math recipe;
  - NaN bits of arithmetic are nondeterministic in Wasm, which the IR
    already allows;
  - `OpFConvert` keeps a NaN's payload with explicit integer code, as
    wasmgen's `convertFormat` does, because `f64.promote_f32` and
    `f32.demote_f64` may not. This is a target choice, not an IR promise:
    the IR leaves payloads to the target (`docs/ir.md` "NaNs"). x86 and
    arm64 keep them, and riscv64 returns the canonical NaN. nyanheft's
    lifters rely on it, and its differential tests compare payloads with
    the CPU (nyanheft's review). eBPF's softfloat conversions keep it too;
  - `OpFMA` has no instruction in 2.0, so it calls a softfloat function
    emitted into the module, as wasmgen does. The function is generated
    once, like eBPF's (`ebpf-target-design.md` section 3);
  - contracted adds stay unfused;
  - the portable math intrinsics expand as usual, since Wasm has the FP
    operations they need. Their table (`ir.MathPi4Symbol`) becomes a data
    symbol, which the module writer places in memory (section 4).
- **Vectors:** SIMD128 for 128-bit vectors. The legalizer splits wider ones
  into 128-bit halves, which is how nyanheft lifts AVX. An operation SIMD128
  lacks uses the legalizer's scalar form.
- **Memory:**
  - linear memory 0;
  - an IR address's low 32 bits are the offset, since memory64 is an
    extension;
  - base+offset folding uses `memarg.offset` only when it is safe (user,
    2026-12-29, Q3): a constant offset on a base known to be in range.
    Otherwise the address is formed first with an `i32.add`, which wraps
    like the IR, because Wasm adds `memarg.offset` without wrapping and
    traps beyond the memory;
  - big-endian accesses are byte-reversed after a little-endian access;
  - unaligned accesses are fine, and `memarg.align` is a hint.
- **Stack areas:**
  - Wasm has no addressable stack, so an `OpStackArea` lives on a shadow
    stack in linear memory, through the `__stack_pointer` global (the tool
    conventions; wasm-ld defines it);
  - a function with stack areas adjusts that global in its prologue and at
    every return. The shadow stack is not checked for overflow; it grows
    down into the area the module writer reserves (section 4);
  - a function whose aligned areas' addresses fold rounds its frame's base
    down to their alignment in the prologue, and restores the stack
    pointer of the entry from a local, so nothing depends on the caller's
    stack pointer being aligned (section 14);
  - spill slots don't exist.
- **Calls:**
  - a direct call to a symbol is `call`, with a function index relocation.
    Direct calls in the optimized tier are being built generally (eBPF Q5);
  - a call through an address is `call_indirect` through table 0. The
    address is a table index, and the call's signature gives the type
    index. That means function addresses are table indices: every function
    symbol constant used as a value gets a table index relocation and an
    entry in the table (Q5), so an address that escapes, through memory for
    instance, still works;
  - several results come back as Wasm multi-value results, up to the
    signature's word count;
  - Go calls and system calls are refused.
- **Tail calls:** refused in 2.0. With the `"tail-call"` extension they are
  `return_call` and `return_call_indirect`.
- **Switch:** `br_table` for a dense `TermSwitch`. This is the one target
  where a jump table is the natural form. `br_table` takes an i32, so a
  64-bit selector first tests its upper half, which sends a large selector
  to the default.
- **Faults:**
  - an out-of-bounds access traps in Wasm, and the trap can't be resumed;
  - `OnFault` edges are refused, and `FaultTable` isn't produced.
- **Refused, with `ErrUnsupported`:**
  - Go ABI and managed contexts;
  - `Harden`, checkpoints and resume, and frame observers;
  - executing a unit (`Unit.Bind` and templates), and the frame tables;
  - stack probes and split prologues.
- **Ignored:** `LoopAlignment`, as on eBPF.
- **Tiers:**
  - the baseline engine has no form before allocation, so the emitter
    belongs to the optimized tier's front;
  - `TierBaseline` is accepted and uses the same emitter, which is already
    cheap without register allocation (user, 2026-12-29, Q2). The code is
    the same at both tiers, and the docs say so;
  - a `Stream` needs care: at `TierBaseline` it feeds the baseline engine
    and keeps no IR (`compile/stream.go`), while the emitter needs the whole
    function for its stackifier. On Wasm, a `Stream` at either tier records
    its segments, as an optimized-tier `Stream` already does, and runs the
    emitter at `Unit`.

## 4. Modules and linking

`backend/target/wasm` holds the module writer (section 7). It takes
functions with their signatures, body bytes and relocations, and gives:

- **A module:**
  - its own memory, exported as "memory";
  - a table for indirect calls, with an element segment listing every
    address-taken function;
  - a `__stack_pointer` global when a function needs one;
  - every function exported by name;
  - softfloat functions added when called;
  - data segments for NyanJIT's own data symbols, such as the math
    functions' table.

  The memory is shared with the consumer, whose addresses are offsets into
  it (nyanheft's guest window, for one). NyanJIT's data and the shadow
  stack therefore go in an area the consumer reserves, which `Module`
  takes as an offset and a size (section 7). Without data or stack areas,
  none is needed.
- **A relocatable object** for wasm-ld, after the tool conventions'
  "Linking": symbols, `linking` and `reloc.*` sections, with the memory and
  `__stack_pointer` imported from `env`, as wasmgen's `Object` does.

nyanheft's dispatcher is ordinary IR here too: a binary search over the
pcs, ending in direct calls. At the scale of a whole program it has
thousands of arms (nyanheft's test programs reach 7,557 blocks), which
bounds two things:

- **The predicate limit:** each branch's predicate counts against the
  program's `ir.MaxPredicateNodes` (16,384 in all). A search over N pcs
  needs about N branches, so a dispatcher of more than several thousand
  blocks must be split into several functions, a top level choosing among
  them, as bpfgen split its table every 1,000 blocks. This holds for eBPF
  too.
- **Compile time:** per-block selection is linear, and the stackifier's
  dominator tree and loop nesting are near-linear. A scale test, a
  10,000-arm search compiled for both targets, checks that neither goes
  quadratic (nyanheft's request).

## 5. CPU profile

Architecture `"wasm"`. Level `"2.0"`, the default. The extensions are all
optional, and none is needed by nyanheft:
- `"tail-call"`: `return_call`;
- `"memory64"`: 64-bit addresses;
- `"relaxed-simd"`: relaxed SIMD. Its multiply-add may or may not be fused,
  depending on the engine, so it never serves `OpFMA`, which must round once.

## 6. Testing

- **Running modules:** node runs them where it exists (v26.5.1 on this host),
  and wasm-ld links the objects. The tests skip without the tools, as in
  nyanheft. A batch runner, one node process for many modules, keeps the
  differential fast.
- **The differential:** varfuzz, scenariofuzz and the differential programs
  go through `compile.Lower` for `"wasm"`, with the results checked
  against `irinterp`.
- **Against wasmgen:** nyanheft's random programs, to check this emitter
  against wasmgen's results, and its code size, which should not be larger
  than wasmgen's after the stackifying pass.
- **Tools:** the tests stay on node and wasm-ld, skipping without them
  (Q4). A pure-Go runtime (wazero) could come later in a separate test-only
  module, so the main `go.mod` gains no requirement.
- **`FORMS.md`** and `TestDocumentedForms`, as on every target: each
  documented form is assembled and its size checked (section 7).

## 7. Exported API (proposal, for approval)

**`compile`:**
- `TargetSpec.Architecture` accepts `"wasm"`. That is a contract change, with
  no new identifier.

**`backend/abi`:**
- `CPUProfile` for `"wasm"` accepts level `"2.0"` and the extensions of
  section 5. These are string values only.

**`backend/machine`,** appended to `RelocationEncoding`, after the
WebAssembly tool conventions' relocation types:

```go
	RelocWasmFunctionIndex // call: a function index, padded LEB
	RelocWasmTableIndex    // i32.const: a function's table index, padded SLEB
	RelocWasmTypeIndex     // call_indirect: a type index, padded LEB
	RelocWasmGlobalIndex   // global.get/set: a global index, padded LEB
	RelocWasmMemoryAddress // i32.const: a data symbol's address, padded SLEB
```

**`backend/target/wasm`,** in the native targets' reusable form (user,
2026-12-29, Q1): an encoder, a text form for listings, a policy for
selection, `FORMS.md`, and the module writer.

```go
// Opcode is a WebAssembly instruction: the opcode byte, or for prefixed
// instructions (0xFC, 0xFD) the prefix in the high byte and the subopcode's
// value (encoded as a LEB128 u32) in the low 24 bits.
type Opcode uint32

// One constant per instruction of WebAssembly 2.0 and the CPU extensions,
// named after the spec's text format: Unreachable, Nop, Block, Loop, If,
// Else, End, Br, BrIf, BrTable, Return, Call, CallIndirect, Drop, Select,
// LocalGet, LocalSet, LocalTee, GlobalGet, GlobalSet, I32Load ... I64Store32,
// MemorySize, MemoryGrow, I32Const ... F64Const, I32Eqz ... F64ReinterpretI64,
// I32Extend8S ... I64Extend32S, I32TruncSatF32S ... I64TruncSatF64U,
// MemoryCopy, MemoryFill, the V128 instructions, ReturnCall,
// ReturnCallIndirect.
const (
	Unreachable Opcode = 0x00
	// ...
)

// ValType is a value type: I32, I64, F32, F64, V128, FuncRef, ExternRef.
type ValType byte

// BlockType is a block's type: empty, one value type, or a type index.
type BlockType struct {
	Value ValType // when Type is not set
	Type  string  // a canonical signature name, relocated to a type index
}

// Local is a run of locals of one type, as a function body declares them.
type Local struct {
	Count uint32
	Type  ValType
}

// ByteAssembler encodes one function body. Its methods append one
// instruction each; relocated operands are padded 5-byte LEBs.
type ByteAssembler struct{ /* unexported */ }

func NewByteAssembler() *ByteAssembler
// Locals declares the function's locals; it comes before any instruction.
func (a *ByteAssembler) Locals(locals []Local)
func (a *ByteAssembler) Op(op Opcode) // no immediate
// Index appends an instruction with one index: local.get/set/tee,
// global.get/set, br, br_if, call, ref.func, the table and data
// instructions with one index, and memory.size/grow/fill (memory index).
func (a *ByteAssembler) Index(op Opcode, index uint32)
// Indices appends one with two: call_indirect (type, table), table.copy,
// table.init, memory.copy and memory.init.
func (a *ByteAssembler) Indices(op Opcode, first, second uint32)
func (a *ByteAssembler) Block(op Opcode, t BlockType) // block, loop, if
func (a *ByteAssembler) BrTable(targets []uint32, otherwise uint32)
func (a *ByteAssembler) RefNull(t ValType)
func (a *ByteAssembler) SelectTyped(t ValType)
// Memory appends a load or store; align is log2 of the alignment, and the
// offset is 64 bits wide for memory64.
func (a *ByteAssembler) Memory(op Opcode, align uint32, offset uint64)
// MemoryLane appends a v128 lane load or store, Lane an extract or replace.
func (a *ByteAssembler) MemoryLane(op Opcode, align uint32, offset uint64, lane uint8)
func (a *ByteAssembler) Lane(op Opcode, lane uint8)
func (a *ByteAssembler) I32Const(v int32)
func (a *ByteAssembler) I64Const(v int64)
func (a *ByteAssembler) F32Const(bits uint32)
func (a *ByteAssembler) F64Const(bits uint64)
func (a *ByteAssembler) V128Const(bytes [16]byte)
func (a *ByteAssembler) Shuffle(lanes [16]byte)
// Symbol appends op with a relocated operand: a call or return_call
// (function index), call_indirect through table 0 (type index of the named
// signature), global.get/set, or i32.const (table index or data address).
// The structure (the depths of br targets) is the caller's to track.
func (a *ByteAssembler) Symbol(op Opcode, encoding machine.RelocationEncoding, symbol string)
func (a *ByteAssembler) Bytes() []byte // locals and body, without the size
func (a *ByteAssembler) Relocations() []machine.Relocation

// TextAssembler renders the same calls as WebAssembly text, for listings.
type TextAssembler struct{ /* unexported */ }

func NewTextAssembler() *TextAssembler
// with the same methods as ByteAssembler, and String() string

// Policy answers selection's questions for WebAssembly: which operations,
// widths and folds it has.
type Policy struct{ /* unexported */ }

func NewPolicy(cpu abi.ResolvedCPU) Policy
// with the selection subset of the machine target methods (CanAndNot,
// CanBinaryImmediate, CanCountZeros, CanFoldBaseOffset, CanMulHigh,
// CanReverseBytes, CanShiftBy, CanWordCarry, CanAtomic, NativeByteOrder,
// RegisterBits, ...): the register methods don't apply.

// Function is one lowered function of a module.
type Function struct {
	Name        string
	Signature   abi.Signature // the unit's signature: its words give the Wasm types
	Code        []byte        // the unit's bytes: locals and body, without the size
	Relocations []machine.Relocation
}

// Module collects functions into a WebAssembly module.
type Module struct {
	// Pages is the memory's initial size, in 64 KiB pages.
	Pages uint32
	// ReservedAt and ReservedBytes are the part of memory where the module
	// may place NyanJIT's data and the shadow stack, which grows down from
	// its end. A function that needs either fails to encode without one.
	ReservedAt, ReservedBytes uint32
	// unexported fields
}

// Add appends f, exported under its name, with the softfloat functions it
// calls, and returns its index.
func (m *Module) Add(f Function) (uint32, error)

// Encode returns a module with its own memory, exported as "memory".
func (m *Module) Encode() ([]byte, error)

// Object returns a relocatable object for wasm-ld.
func (m *Module) Object() ([]byte, error)
```

`FORMS.md` lists the instruction forms by immediate kind (none, index, two
indices, block type, branch table, memarg, lane, memarg and lane,
constant, shuffle, typed select, relocated), with their size ranges.
`TestDocumentedForms` assembles every row.

There is no size function like the native `PhysicalSize`. The native
targets need sizes before encoding, for branch relaxation. Wasm branches
by structure depth, and relocated operands are a fixed 5 bytes, so nothing
needs a size before encoding.

**Size of the surface:**
- outside the opcodes: the five relocations, about 15 types and functions,
  and the assembler and module methods;
- the `Opcode` constants: about 200 for WebAssembly 2.0 without SIMD, about
  236 for SIMD128, and a few for the extensions.

The opcode names are mechanical, taken from the spec, so they stay stable.

## 8. Decisions

Decided by the user on 2026-12-29:

- **Q1:** the encoder is exported in reusable form, as the native targets'
  are ("the nyanjit policy"): `ByteAssembler`, `TextAssembler`, `Policy`,
  `FORMS.md` (section 7).
- **Q2:** `TierBaseline` is accepted and uses the same emitter.
- **Q3:** offsets are folded only when safe.
- **Q4:** the tests stay on node and wasm-ld, with wazero perhaps later in a
  separate test-only module.
- **Q5:** every function symbol constant used as a value gets a table
  entry.
- **Q6:** NyanJIT's data and shadow stack go in a consumer-reserved area,
  `Module.ReservedAt` and `ReservedBytes`.

The API in section 7 still needs approval as a whole.

## 9. nyanheft's review (2026-12-29)

- `Function{Name, Signature, Code, Relocations}` covers aot. Blocks are
  `(i64, i64) -> i64` named `b_<pc>`, and the dispatcher `run` is
  `(i64, i64, i64) -> i64`, with calls by symbol.
- `Module.Bind` isn't needed by nyanheft, and `Data` was never used. Bind
  is dropped: the module writer places NyanJIT's own data itself, in the
  reserved area.
- Q3's rule is safe for it: guest addresses are masked into a window, and
  their sums stay far below 2^32.
- Its test runner already batches many modules into one node process, with
  a fresh instance per case.
- Corrected: `OpFConvert` keeps NaN payloads (section 3). Added: the
  dispatcher's predicate limit and the scale test (section 4).

## 10. Self-review (2026-12-29)

Corrected above:

- **The pointer width was missing.** It is 32 bits (`NativeWidth`), and 64
  under memory64.
- **Bit patterns:** IR values are bit patterns, so a value made as an
  integer and used as a float needs a `reinterpret`. Typing locals "by bank"
  hid that.
- **Locals:** one local per value can pass engines' limit of 50,000, so
  dead locals are reused.
- **Remainder** doesn't trap on `MIN % −1`, so it needs only the zero guard.
- **Rounding:** the functions don't map to Wasm's rounding instructions
  today, because selection keeps no rounding intrinsic. They expand through
  their recipes, and a native hook is a separate change.
- **Memory layout:** the math table and the shadow stack need memory that
  the consumer also uses. That is now a reserved area in `Module` (Q6), and
  `Bind` is dropped.
- **Smaller fixes:**
  - relocations for type indices and globals needed a naming rule;
  - `br_table` takes an i32, so 64-bit selectors are tested first;
  - `LoopAlignment` was listed among the refusals while being ignored;
  - the stackifying pass was "may" while the size test depended on it;
  - the API count was muddled;
  - "Bind" was ambiguous between executing a unit and the module method.
- nyanheft, on the self-review: its translators use no math intrinsics, no
  stack areas, no native-width values and no `WordPointer` words (it
  searched a64/, x86/, aot/ and emit). So `ReservedAt` and `ReservedBytes`
  stay zero for it, a 32-bit `NativeWidth` changes nothing, and dropping
  `Bind` is fine.

## 11. Second self-review (2026-12-29)

Corrected above:

- **The encoder now covers the whole instruction set,** as a reusable form
  must:
  - two-index instructions (`call_indirect`, `memory.copy`, `table.copy`,
    `table.init`, `memory.init`);
  - `ref.null` and typed `select`;
  - lane accesses with a memarg, now apart from extract and replace, which
    the first sketch conflated;
  - 64-bit memarg offsets, for memory64;
  - log2 alignment, now stated;
  - `call` and `ref.func` by plain index.
- **`Opcode`** said it held the LEB128 subopcode's bytes. It holds the
  subopcode's value, which LEB128 encodes.
- **`Size` is dropped:** Wasm has no branch relaxation to need it.
- **A baseline-tier `Stream` keeps no IR,** so on Wasm a `Stream` records
  at both tiers.
- **Relaxed SIMD's multiply-add may be unfused,** so it never serves
  `OpFMA`.
- **`machine.Relocation` has no addend,** so data offsets are an `i32.add`
  after the address.
- **Local reuse applies to block-local values only.**

## 12. Step 4b, the emitter (2026-12-29)

Implemented in `compile/wasm_*.go`; no exported identifier added.

**How it sits beside `lowerSSA`.** `Lower` sends every `"wasm"` program to
`lowerWasm` at both tiers, before the tier logic. It shares `lowerSSA`'s
front: `resolveInput` at 32 bits, the math expansion, identity casts,
symbol binding, and `inputForLowering` with promotion off (switch
desugaring, threading, the legalizer). It then builds each block's
`builderSegment` with `controlSegment` and selects it with
`selectProgramBuffers` and a selection target of its own (`wasmSelection`:
the `Policy` and the population count). It never builds a `HomePlan`, a
register target or an emitter. The unit is a third kind of `Unit`
(`Unit.wasm`) beside the baseline and optimized ones.

**Locals and reinterprets** are decided in `wasm_emit.go`, after selection:
a value's local takes its type from the instruction that defines it, a
constant has none and is pushed in its use's type, and `coerce` converts at
each use. Block parameters and Var parts start as float types and are
demoted to the integer type by a fixed point as soon as one value they
receive is not a float of their width. Block locals return to a per-type
free list at their last use, never before their instruction's result has
its own local. The locals a terminator reads are freed before it: on each
path through it they are read before the code of any block nested in it.
Copies take over a dying source's local, or borrow a parameter's or a Var
part's local when nothing writes it while the copy is live.

**Parameters that are the same as a value** (2026-12-31,
`compile/wasm_params.go`). Threading gives every block between a value's
definition and its use a parameter for it, which was a local and a copy per
block (nyanheft: 54 locals a function against LLVM's 7). `allocateParams`
finds the parameters whose every edge that can run passes one value, another
such parameter or the parameter itself, by Braun et al.'s removal of
redundant phi SCCs (Tarjan's components of the parameters, taken in order;
a component with one outer value is that value, one with several is taken
again on its inner parameters; a work budget falls back to no sharing; an
optimistic fixpoint tried first did not always end), checks that the value's
block strictly dominates the parameter's and that the types agree, and gives them
the value's local: an entry parameter's, a parameter's of its own, or for a
value of a block a pinned local, which is never released, never borrowed by
a copy and whose reads in later blocks name its definition for RegStackify.
Constants keep their parameters. A switch whose edges then copy nothing uses
its `br_table` directly. The native targets keep such parameters in the
value's register, so the shared threading stays as it is.

**The stackifier's graph** is `ir.Control`'s blocks in step order, with the
successors of each terminator (`wasmGraph`, a port of nyanheft's
`internal/irgraph`). A block entered from a `br_table` is a merge even with
one forward edge, so the table can branch to the end of a Wasm block. A
switch that passes arguments (after threading, the jump-table landing blocks
get them) and every switch in the dispatch loop of an irreducible graph
branch through one Wasm block per target instead.

**Decided while building:**
- Comparisons of a branch predicate compare operands of up to 32 bits as
  i32 and 64-bit ones as i64, as 386 compares at its register width:
  `NativeWidth` is 32, so `Builder.Compare`'s sign extension to native
  width stops at 32 bits. `docs/ir.md` says so.
- `Template.Bytes` leaves a WebAssembly relocation's padded field as it is
  for the module writer and needs no binding for it; it refused them
  before, so a unit's body was unreachable. `LinkAt` and `Bind` still
  refuse.
- `Policy.CanShiftBy` and `CanCountZeros` hold at 8 and 16 bits too: the
  emitter's forms are shorter than selection's barrel network and its
  count fallbacks.
- `signExtendsArgument` sign-extends 8- and 16-bit `WordSigned` C
  arguments, and a return sign-extends such a result, as the canonical
  types say a narrow word travels.
- `multiResultSource` leaves calls and returns of several words alone on
  Wasm: they are multi-value.
- Base+offset folding (Q3) looks through moves and 32-bit narrowings to an
  add of a constant below 2^32, and folds when the block shows that the
  base's low 32 bits plus the offset stay below 2^32 (a constant, an `And`
  with a constant, an 8- or 16-bit load or narrowing, a right shift).

**Deferred, refused with `ErrUnsupported`:** tail calls even with
`"tail-call"`, atomics and fences (the plain accesses of section 1 are not
in the legalizer for Wasm), `OpFMA`, vectors, stack areas, calls through an
address and function symbols as values, the math functions that read
`ir.MathPi4Symbol`, and `"memory64"`.

**Not direct yet:** `FMin`/`FMax` and the sign intrinsics (`FNeg`, `FAbs`,
`FCopySign`) go through the legalizer's expansions, as on the native targets,
instead of `f64.min` and `f64.neg`: selection has no form for them. Correct,
longer.


## 13. Steps 4c and 4d (2026-12-30)

Built in a scratch tree of ce05bba. Exported beyond section 7: only the six
approved names (status above). `text()` became `String()` on `Opcode` and
`ValType`; `declare` became `Declare`; `lowerWasm` reports an encoding
error through `ByteAssembler.Err` instead of re-rendering the text form.

**Vectors.** The legalizer runs in engine mode for `"wasm"`
(`legalizeVectorsWithStorage`), so 128-bit pieces stay whole across blocks,
in label parameters and in Vars, as v128 locals, at both tiers.
`wasmNativeVector` (`compile/wasm_legalize.go`) is the SIMD128 set:
everything the engine set has, plus shuffles of any indices, extends of
either half, every integer compare (i64x2's unsigned ones flip the sign
bits), mask packing (`bitmask`), mask selects (`bitselect`), immediate
shifts and rotations, shifts and rotations by a scalar count, float lanes,
and the conversions between i32x4 and f32x4. Not native, so scalarized:
the 8-bit multiply, the 64-bit minimum and maximum, the other conversions,
narrowing from 64-bit lanes, and shifts by a vector of counts. Selection
gains three things, all inert on the other targets, which never select
vector Vars or these operations: a vector Var's `OpGet`/`OpSet` are home
operations carrying the piece type, a vector `OpSelect` keeps its `C`, and
`machine`'s `vectorInputs` lists the second operand of `OpFMin`, `OpFMax`,
the integer minimum and maximum, `OpVFCompare` and `OpVNarrow*` (missing,
it let selection schedule an operation before its second operand: found
by nyanheft's random vector programs, below). The emitter's forms are in
`compile/wasm_vector.go`. Rejected: keeping vectors in pairs of i64 locals
(two locals and lane shuffling at every use), and SIMD only in
straight-line code as the SSA pipeline has it (nyanheft's lifted AVX code
keeps vectors across blocks).

**`OpFMA`** is a call of `__nyanjit_softfloat_fma32` or `fma64`, made by the
legalizer's eBPF softfloat hook (`wasmSoftfloat`), so scalarized vector
lanes are covered too. builder's `TestWasmSoftfloatFunctions` lowers the two
recipes for Wasm into `backend/target/wasm/softfloat_functions.bin` (5 KB,
embedded; `-update` rewrites it, otherwise it fails when stale), and
`Module.Add` appends each one a function calls, once, unexported. `Object`
includes them, weak and hidden, so several objects may carry them and the
linker keeps one (`TestObjectNyanJITSymbols` links two with rust-lld).
Rejected: leaving them undefined in objects (every consumer would have to
supply them), and `relaxed-simd`'s multiply-add (section 5).
`OpFProductError` keeps selection's Dekker form, whose zero residual may
have the other sign than FMA's, as `docs/ir.md` allows.

**Data symbols.** The emitter pushes `ir.MathPi4Symbol` as an `i32.const`
with `RelocWasmMemoryAddress`, any other symbol as a table index.
`backend/target/wasm` holds its own copy of the table (`data.go`;
compile's `TestWasmMathTable` checks it is the compiler's); `Encode`
places each data symbol the code addresses at the start of the reserved
area at its alignment, as an active data segment, and refuses an area
that cannot hold the data and a stack above it; `Object` defines it in a
segment of its own, weak and hidden. `Template.Bytes` now resolves only
the relocations it links, so a Wasm unit with the table's relocation gives
its body (it failed with `ErrInvalidFunction`).

**Stack areas** take the 386 layout, 4-byte slots (`stackSlotBytes`), with
the legalizer at 32-bit native width on Wasm, which also keeps vector lane
addresses i32. Selection accepts 32-bit `OpStackAddress` on Wasm, and its
verifier masks slot addresses at the value's width. The emitter takes a
frame of the slots rounded up to 16 in the prologue (`global.get`,
`i32.sub`, `local.tee`, `global.set` of `__stack_pointer`) and restores it
before every `return` and tail call; slot `k` is the frame local plus 4k.
The shadow stack is not checked for overflow (section 3). A trap leaves
the stack pointer moved, as C code built by clang does.

**Calls through an address** push the target as an i32 table index and
`call_indirect` through table 0 with the call's canonical type name
(`wasmTypeName`). A function symbol as a value is `i32.const` with
`RelocWasmTableIndex`; `Encode` puts each such function in the table from
slot 1. `Module.Declare` lets an object take the table index of a
function of another object.

**Tail calls** with `"tail-call"` are `return_call` or
`return_call_indirect`: the call that ends a `TermTailCall` segment
(`controlSegment` appends it) is emitted with the caller's results as the
callee's, as Wasm requires. A function that leaves only through tail calls
and declares no results gets one 64-bit result, the callee's, as
`ir.TermTailCall` says. Without the extension they stay refused.

**Atomics, ordered accesses and fences** become plain accesses and nothing
in the legalizer, through eBPF's rewrite, generalized as `plainAtomics`
(eBPF without `"atomics"`, and Wasm always). `Policy.Barrier` answers as
eBPF's single-thread policy.

**`Stream`** on Wasm records at both tiers and lowers the sealed recording
at `Unit` (`NewStream`); `TestWasmStream` checks its code equals `Lower`'s
for 178 functions at both tiers. `nyanjit.NewBuilderFor` takes 32-bit
pointers on Wasm, as on 386.

**Direct float forms.** Scalar `OpFMin` and `OpFMax` skip batch A's
expansion on Wasm (`wasmMinMax`) and are selected as `SelectedFloatBinary`
(selection refuses them on other targets, which never see them), and the
emitter gives them `f32/f64.min` and `max`; the verifier models them. The
sign intrinsics' integer forms (`signOperation`) on a float-typed operand
are `neg` and `abs` (`floatSign`); `copysign` stays two ands and an or. A
narrowing of a value to its own width keeps a float type, so float
parameters no longer round-trip through integer locals. The rounding
functions still expand: they need a selection hook (section 3).

**RegStackify** (`compile/wasm_stackify.go`) drops a value's own
`local.set` and its only `local.get` when the code between, as it is after
the earlier removals, has a net stack effect of 0 and never pops below
its start, so the value is on top where the get was; a definition read
more than once whose first read follows at once becomes `local.tee`. It
moves no instruction, so it cannot reorder a side effect; a span is at
most 512 instructions; unused locals are dropped afterwards. Rejected:
LLVM's tree-based form, which moves definitions to their use and needs the
side-effect and liveness analysis this avoids. On 2,000 random programs
(`TestWasmStackifySize`) it makes bodies 20.7% smaller (578,967 to
459,363 bytes).

**Against wasmgen.** nyanheft's `internal/irgen` programs, lowered by both
in a copy of nyanheft whose `go.mod` points at the scratch tree (an
`internal` package cannot be imported from NyanJIT): NyanJIT's bodies are
0.565x wasmgen's for the integer programs (624), 0.529x for the float ones
(396), 0.550x for the vector ones (540) and 0.462x for the float vector
ones (372). The same programs run under node against irinterp's runs: 0
failures in 12,480 runs at each tier.

**Scale** (`TestWasmScale`): a binary search over 10,000 pcs ending in
direct calls needs about 20,000 predicate nodes, above
`ir.MaxPredicateNodes`, so it is split into sub-dispatchers and a top
level. Lowering 10,000 against 1,000 pcs, best of three: Wasm with
1,000-pc functions 9.5x the time, with 5,000-pc functions 10.2x, eBPF (v4)
with 1,000-pc functions 5.3x.

**Still refused or not done:** `"memory64"` (refused: addresses, the stack
pointer and table indices would be i64, and the module writer has no
memory64 memory); fault edges, checkpoints, frame queries, Go and system
calls, `Harden` and other contexts, as section 3 says; the rounding
functions natively and `copysign` directly; folding a stack slot's offset
into `memarg.offset`; varfuzz has no vector programs, so nyanheft's irgen
programs are the vector differential.

## 14. Rounding, slot folds and RegStackify's moves (2026-12-30)

Built in a scratch tree of 8e81ab2. No exported identifier added or changed.

**The float intrinsic hook.** `compile/float_intrinsic.go`:
`floatIntrinsicTarget`, an unexported interface of one method,
`floatIntrinsic(id intrinsic.ID, bits uint8) bool`, which a selection
target may implement; `nativeFloatIntrinsic(target, ins)` asks it for a
scalar call of either format. Only `wasmSelection` implements it, for
`FFloor`, `FCeil`, `FTrunc`, `FRoundToEven` and `FCopySign`. A call it
answers stays whole through the three places that expand it otherwise:
`expandMathSource` and `bindSymbols` take the target (nil on every native
path), and the legalizer reads it from `compileOptions.floatIntrinsics`,
which `lowerWasm` sets. Selection accepts such a call only when the target
answers it and gives a `SelectedFloatUnary` (or `SelectedFloatBinary` for
`FCopySign`) with `Arithmetic: ir.OpIntrinsic` and the ID in `Imm`;
selection's verifier models both (Go's `math` rounding, and the sign bits).
A native target that answers it later needs its emitter's forms and no
other change. Rejected: an exported `Policy` method (the brief forbids new
API, and the policy describes encodings, not IR); new `machine` selected
opcodes (exported); a Wasm-only arch test in the legalizer and the math
expansion (the hook is the one question all three ask, so another target
answers it in one place); pattern-matching the legalizer's integer
copysign (`(x & ~s) | (y & s)`) in the emitter, as `neg` and `abs` are,
which needs use counts across three instructions.

**`FRound` (second round, 2026-12-30).** `wasmSelection` answers `FRound`
as well, and `wasmEmitter.roundHalfAway` gives, with r = `trunc(x)` in a
scratch local, `r + copysign(f.convert_i32_u(|x - r| >= 0.5), r)`: 12
instructions, 26 bytes at binary64 and 22 at binary32 besides x's two
reads. It is exact. With p the precision (53, 24), every float of
magnitude 2^(p-1) or more is an integer. x - r is exact, x's fractional
part: for |x| >= 1, x and r share a sign and |r| <= |x| < 2|r|
(Sterbenz); for |x| < 1, r is a zero and x - r is x; an integer gives +0.
So the compare is whether ties away from zero rounds |x| up (ties
included), and then |r| < 2^(p-1), so r ± 1 is exact. `trunc` keeps x's
sign, zeros included, so copysign takes it from r, and a sum of two
operands of one sign has that sign: x in (-0.5, -0] gives -0 + -0 = -0.
An infinity gives inf - inf, a NaN, which compares false, so the result
is the infinity plus a zero of its sign; a NaN stays a NaN, its payload
the target's, as for the other rounding functions. Rejected:
`select(r + copysign(1, x), r, cond)`, 11 bytes longer at binary64, and
taking the sign from x - r, which gives +0 for x = -0. Selection's
verifier models it as Go's `math.Round`. One-operation functions (body
bytes, float words / integer words): 28/32 at binary32 and 32/35 at
binary64, from 289/289 and 158/165 with the recipe, at both tiers.

`FCopySign` is `copysign` whatever its operands' types: an integer-typed
operand is reinterpreted, which keeps a NaN's payload, as `copysign` does,
and is shorter than the integer form's two 64-bit masks. `FRound` is taken
whole too (second round, below).

**Stack slot folds.** An access whose address is a stack slot's
(`SelectedSlotAddress` k, the frame's base plus 4k), or such an address plus
a constant c, reads the frame's local with the offset 4k, or (4k + c) mod
2^32, in `memarg.offset`, when that offset is at most the frame's size. The
frame lies below the caller's stack pointer, an i32, so the base plus the
offset never passes 2^32 and equals the wrapped `i32.add` (Q3); a constant
that takes the address below the frame's base would pass 2^32 and trap in
Wasm, so it stays an add. A slot address all of whose accesses fold is not
emitted. An aligned area's address (`(slot + align - 4) & -align`) is not
folded: that would assume the shadow stack pointer is 16-aligned at entry,
which only the tool conventions promise (but see the second round,
below). The frame is now taken before `planBlock`, which reads its size.

**Aligned areas' folds (second round, 2026-12-30).** Option (a): the
prologue aligns the frame itself. When any block rounds a stack slot's
address (or one plus a constant, through moves and narrowings to 32 bits
or more) down with an `and` of -m, m a power of two from 2 to
`stackMoveGuarantee`, `wasmFrameAlign` takes A, the largest such m and at
least 16, and the prologue becomes `global.get`, `local.tee` entry,
`i32.const` frame, `i32.sub`, `i32.const` -A, `i32.and`, `local.tee` fp,
`global.set`; every way out restores entry (`local.get`, `global.set`,
shorter than re-adding the frame). The frame's base is then a multiple of
A whatever the caller's stack pointer, so (fp + x) & -m = fp + (x & -m)
modulo 2^32 for m <= A, and such an address is the frame's base plus a
constant (`frameOffset`): an access to it, or to it plus a constant,
folds as a slot's does, within the frame; any other use is
`local.get fp; i32.const; i32.add` (`frameValues`); and the rounding's
instructions that nothing else reads are not emitted. Section 3's
contracts allow it: a function adjusts `__stack_pointer` in its prologue
and restores it at every return, as clang's realigning prologue does, and
the module writer and wasm-ld only give the global's initial value.
Functions without such a rounding keep the old prologue. Option (b),
leaving the fold off, was rejected: (a) needs no assumption about the
caller and is smaller. On the 300 area programs of `TestWasmSlotFolds`:
81,799 body bytes with the slot folds only, 76,185 with the aligned folds
(6.9% smaller; 102,822 without any fold), 6,187 to 6,667 of 7,407
accesses with an offset; realigning every function with a frame would
give 76,418. The 2,000 programs of `TestWasmStackifySize` have no areas:
439,327 bytes, unchanged. `TestWasmAlignedAreas` calls functions with
areas aligned to 16, 8 and 64 through a hand-written caller that moves
`__stack_pointer` down by 0 to 60 bytes, including odd amounts, at both
tiers: the areas' addresses are aligned, a callee reading through an
escaped address sees what the folded accesses stored, and the stack
pointer comes back exactly. Left: an aligned area still takes the
legalizer's slack slots, which entry zeroing stores to (TODO).

**RegStackify moves.** When the in-place removal fails, the definition's
tree (the shortest run of instructions before its `local.set` that leaves
one value and takes none from beneath) sinks to its only `local.get`, when
every instruction of the tree is pure (`wasmPure`: no memory access, call,
division or remainder, global access or local write), the code between is
pure or local gets and sets only, and that code writes no local the tree
reads. Moving past a load or a division would be sound for a pure tree,
but the rule keeps every effect, a trap included, where it was. The pass
runs on a linked list in program order, so moves cost no copying; sets
never move, so a later get's definition stays before it.

**Sizes.** One-operation functions (body bytes, float words / integer
words): `floor`, `ceil`, `trunc` and `nearest` 7/9 bytes at binary64 and
7/10 at binary32, from 86-198 and 217-325; `copysign` 9/12-13, from
24-33. On the 2,000 programs of `TestWasmStackifySize`, which have no
stack areas or rounding: 578,967 bytes without RegStackify, 459,363 with
it in place only (as before), 439,327 with moves (24.1% smaller in all).
Moving past loads and divisions too would give 438,609. On 300 random
stack area programs (`TestWasmSlotFolds`), the slot folds take the bodies
from 102,822 to 81,799 bytes (20.4%), the entry zeroing of the areas
included. Against wasmgen on nyanheft's irgen programs (the 4d scratch
copy): NyanJIT/wasmgen 0.565x to 0.556x (integer), 0.529x to 0.518x
(float), 0.550x to 0.542x (vector), 0.462x to 0.456x (float vector).
The Wasm softfloat functions (`softfloat_functions.bin`) go from 3,877 to
3,593 bytes, all from the moves.

