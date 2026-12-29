# Porting nyanheft's WebAssembly and eBPF backends (plan, 2026-12-29)

Status: plan. The user decided on 2026-12-29 to take both backends, each as a
package of its own that reads `ir`. The API below is a proposal: it goes to
nyanheft for comment, then to the user for approval. Nothing is exported
before that.

Source: nyanheft at f862c89. HEAD is e9c8b57; its two later commits do not
touch wasmgen, bpfgen, internal/softfloat, legalize, irgraph, irgen,
wasmrun, bpfrun or wasm.

## 1. What moves

| nyanheft | lines | here |
|---|---|---|
| wasmgen | about 2,300 | the Wasm package |
| bpfgen | about 1,400 | the eBPF package |
| internal/softfloat | about 550 | generated, unexported recipe tables in both packages, written against `builder` (see the softfloat design) |
| internal/legalize | about 600 | unexported, in the eBPF package |
| internal/irgraph | the control-flow helpers | unexported, in each package, or a shared unexported copy generated into both |
| internal/irgen | the random program generator | the tests; or NyanJIT's scenariofuzz and varfuzz generators |
| internal/wasmrun (run.mjs), internal/bpfrun with its rbpf crate | the runners | the tests |

What stays in nyanheft: its lifters, aot, and its `wasm` decoder and
validator, unless its tests need it here (asked).

softfloat, legalize and irgen are written against nyanheft's `emit`. They are
ported onto NyanJIT's own builders.

## 2. Proposed API

Package names and places are a user decision (Q1). The sketch assumes
root-module packages `wasm` and `ebpf`, beside `foreign` and `opt`. They
import `ir`, which `backend` can't.

Changes from nyanheft's API:

- **Input:** `Lower` takes `ir.Input`, as `compile.Lower` and
  `irinterp.Run` do. A `*ir.Program` is still accepted.
- **Errors:** refusals wrap the shared sentinels, checked with `errors.Is`:
  - forms not compiled: `compile.ErrUnsupported` (that is,
    `execution.ErrUnsupported`);
  - size limits, eBPF's stack frame and its jump range alike:
    `backend.ErrBackendLimit`;
  - invalid IR: `backend.ErrInvalidFunction`.

  This drops `UnsupportedError` and `ErrStack`. nyanheft's aot retries a
  shorter block on `ErrBackendLimit`, which now also covers a jump out of
  range.
- **Options by value,** like `compile.Func`.
- **Dropped,** because nyanheft uses them only in tests or not at all:
  - Wasm: `ValType`, `Func.Params`, `Func.Results`, `Module.Data` and
    `Options` (whose one field, `Dispatch`, is for tests and becomes
    unexported);
  - eBPF: `Func.Params`, `Func.Stack` and `Program.Len`.

  The project is unpublished, so any of them can come back when a consumer
  needs it.

```go
// Package wasm compiles NyanJIT IR to WebAssembly 2.0 functions, with
// SIMD128, and collects them into a module or a relocatable object for
// wasm-ld.
package wasm

// Func is a compiled function.
type Func struct{ /* unexported */ }

// Lower compiles program. Its parameters and results become i32 (up to 32
// bits) or i64. A form it does not compile wraps compile.ErrUnsupported.
func Lower(program ir.Input) (*Func, error)

// Module collects functions into one WebAssembly module.
type Module struct {
	// Pages is the initial size of the memory, in 64 KiB pages.
	Pages uint32
	// unexported fields
}

// Add appends f, exported under name, with the library functions it calls,
// and returns its index.
func (m *Module) Add(name string, f *Func) (uint32, error)

// Encode returns a module that has its own memory, exported as "memory",
// and exports every function by its name.
func (m *Module) Encode() []byte

// Object returns a relocatable object, as wasm-ld links (the WebAssembly tool
// conventions, "Linking"): the functions are global symbols under their
// names, and the memory is the linker's (env.__linear_memory).
func (m *Module) Object() []byte

// Dispatcher returns a function (cpu i64, mem i64, pc i64) -> i64: while the
// 64-bit word at cpu+exitOffset is 0, it calls the function blocks maps pc
// to, of type (cpu i64, mem i64) -> i64, and takes its result as the next
// pc. It returns the pc it stops at.
func Dispatcher(blocks map[uint64]uint32, exitOffset uint32) *Func
```

```go
// Package ebpf compiles NyanJIT IR to eBPF (RFC 9669, cpu version 3) for a
// userspace virtual machine: no helpers or maps, one memory region, floating
// point and vectors done in integers.
package ebpf

// Options say how a program is compiled.
type Options struct {
	// MemoryBits is the size of the memory region, a power of two from 1<<3
	// to 1<<31 bytes.
	MemoryBits uint8
	// ScratchAt and ScratchBytes are a part of the region that the program
	// may use for values, below 32 KiB. Floating point needs SoftfloatScratch
	// bytes of it.
	ScratchAt, ScratchBytes uint16
}

// SoftfloatScratch is the scratch a softfloat function's frame may take, the
// first part of the area.
const SoftfloatScratch = 1024

// Func is a compiled function.
type Func struct{ /* unexported */ }

// Lower compiles program. A function whose live values do not fit, or whose
// jumps are out of range, wraps backend.ErrBackendLimit; a form it does not
// compile wraps compile.ErrUnsupported.
func Lower(program ir.Input, o Options) (*Func, error)

// Linker collects functions into a program.
type Linker struct{ /* unexported */ }

// Add appends f and returns its index.
func (l *Linker) Add(f *Func) int

// Dispatcher adds a function of (cpu, mem, pc) that calls the function blocks
// maps pc to while the 64-bit word at cpu+exitOffset is 0, and returns its
// index. The kernel's verifier refuses its loop, which nothing bounds.
func (l *Linker) Dispatcher(blocks map[uint64]int, exitOffset int16, o Options) (int, error)

// Link returns a program whose entry calls function main.
func (l *Linker) Link(main int) (*Program, error)

// Program is a linked program: an entry followed by functions.
type Program struct{ /* unexported */ }

// Bytes returns the program's instructions, little-endian.
func (p *Program) Bytes() []byte

// Functions returns the entry, at 0, and the others.
func (p *Program) Functions() []Function

// Function is where a function of a program starts and the stack it needs.
type Function struct {
	Start int // the instruction index
	Stack int // bytes of stack
}
```

That is 8 exported identifiers in `wasm` and 16 in `ebpf`, counting fields
and methods.

## 3. Order of work

(Superseded by the target designs' order: softfloat recipes, landed
7f19c8e; direct calls in the optimized tier; the eBPF target; the Wasm
target.)


1. **softfloat:** port it onto `builder` primitives, branch-free (div and
   sqrt rewritten), generated into the packages' unexported tables, with a
   `math/big` oracle (softfloat design, phase 1). No API.
2. **Wasm:** wasmgen, with `irgraph` unexported, and its tests: random
   programs against `irinterp`, run on node, and `TestObject` linked by
   wasm-ld. The tests skip without the tools, as in nyanheft.
3. **eBPF:** legalize and bpfgen, with the rbpf runner. Cargo builds the
   crate into the user cache, so the tests skip without cargo or the network.
4. **docs:** `docs/` gets one reference per package: what is compiled, what
   is refused, and the semantic notes. These cover single-threaded atomics,
   nearest-even only, Wasm 2.0 with no proposals, and eBPF's region and
   verifier. Each new `ir` opcode then needs a lowering or a named refusal
   in both packages, as `docs/backend-parity.md` asks of the native targets.
5. **Then nyanheft** switches its imports and deletes its copies.

## 4. Points to settle while porting

- **IR newer than the backends:** memory orders, `OpShiftByModulo`, the
  `MathNaN` modes, fault edges on atomics, `OpIntrinsic` IDs (the math
  functions expand through the builder, but an `OpIntrinsic` row in a
  hand-built program does not). Each gets a lowering or a named refusal.
- **Validation:** `Lower` seals its input like `compile.Lower`, so invalid IR
  returns `ErrInvalidFunction` before lowering.
- **Licences:** both repositories are Apache-2.0; keep nyanheft's notices if
  it has any for these files.

## 5. Open questions

- Q1 (user): the layout.
  - The user asked (2026-12-29) why not `backend/target`. That holds for
    the encoders, the counterpart of the native targets: Wasm's module and
    object writer and instruction encoder, eBPF's encoder, `Linker` and
    `Program`, and both dispatchers.
  - `Lower` and the softfloat recipes read `ir`. No `backend` package
    imports `ir` today, and the `backend` module does not depend on the root
    module, so those stay in the root module.
  - The split exports more: the encoders' instruction surface becomes the
    public, stable target API, as the native assemblers are.
- Q2 (user): the API of section 2, after the layout.

nyanheft's answers (2026-12-29):

- the API works for it, and `backend.ErrBackendLimit` may replace `ErrStack`:
  aot retries only around a block's `Lower`, by halving, which cures a jump
  out of range too;
- `UnsupportedError` is only used to assert a refusal;
- its `wasm` decoder and validator stay there, since node checks modules;
- the stale package comment is fixed on its side;
- nothing is missing from the kept list;
- port from either commit;
- requested: document that the `Func` from `Lower` keeps no reference to
  its input. aot returns each block's builder to a pool after lowering.
  Accepted, with a test that reuses the input after `Lower`.

## 6. Through NyanJIT's ordinary lowering path? (user, 2026-12-29)

The user asked whether the two should go through NyanJIT's ordinary lowering
path instead of nyanheft's direct IR-to-bytecode compilers. That path, in the
optimized tier, is IR → selection (`machine.SelectedProgram` over virtual
values) → register allocation → layout → a `backend/target` encoder. The
baseline tier has its own engine per architecture.

**eBPF fits it, and gains most.**
- **The machine:** a small RISC-like register machine, with r0-r9 (r1-r5
  arguments, r6-r9 callee-saved), 32-bit forms that zero the upper half, and
  compare-and-branch without flags, as on riscv64.
- **The gain:** bpfgen keeps every value in a stack slot, so its code is
  large, and size is what hits rbpf's 32,767 jump limit. Register allocation
  addresses both.
- **Reused:**
  - selection, including signed division legalized away and the vector
    scalarizer;
  - the PC-relative symbol calls of `ContextExternal`, for bpf-to-bpf calls;
  - softfloat, as the FP lowering (the softfloat design's layer 1).
- **New:**
  - a target with no FP register bank, which no current target has;
  - the fixed read-only frame pointer r10 and 512-byte frames;
  - no indirect jumps or calls;
  - `ContextExternal` only, without `Bind`;
  - a `backend/target/ebpf` encoder with a `FORMS.md`.

  That is a seventh architecture, closer to the loong64 port than to a move.

**Wasm fits up to selection only.**
- **Why not further:** a typed stack machine with structured control and
  unlimited locals gains nothing from allocating registers onto a fixed set
  of locals, since the engine allocates its own. The encoder would also have
  to rebuild structure from a linear stream of jumps.
- **The precedent:** LLVM's WebAssembly backend runs instruction selection,
  skips register allocation, makes virtual registers locals, and then
  stackifies (RegStackify, CFGStackify, ExplicitLocals).
- **Here:** an emitter of the optimized tier's `SelectedProgram`, with the
  encoder and the module writer in `backend/target/wasm`. That shares the
  legalizations and expansions, and new IR operations come through
  selection.
- **The costs:** it is optimized-tier only, since the baseline tier has no
  form before allocation. wasmgen's direct lowering already works and is
  tested. The gain is smaller than eBPF's, because Wasm engines optimize
  anyway.

**Decided by the user (2026-12-29):**
- **eBPF:** through the ordinary path, as a register-allocated target with a
  `backend/target/ebpf` encoder and `FORMS.md`.
- **Wasm:** from selection, as an emitter of the optimized tier's
  `SelectedProgram`, with values as locals and a stackifier. The encoder and
  module writer go in `backend/target/wasm`.
- **What carries over from nyanheft:** the encoders, eBPF's linker and the
  dispatchers, the runners and the tests. Not its IR lowering. softfloat
  becomes the FP lowering of the eBPF target.
- **Superseded:** the section 2 API, which wrapped the direct compilers.
  The new API (target names, `backend/target` exports, any `machine`
  additions such as a bpf-to-bpf call relocation) goes in a design per
  target, with exact signatures for approval.

The user also asked whether native targets could have a direct emission
backend. The baseline tier already is one: IR to compact records, liveness,
next-use allocation, and direct `ByteAssembler` calls, with no selection IR.
Its engine time matches TPDE's compile on the loop kernels. Profiled at
2acf9bb (shares, core 13): liveness is 3-7% of a compile, and allocation and
lowering 29-32%, of which the register decisions are roughly 10-15%. So a
stack-slot emitter without allocation would save at most about 15-25%,
emit more code to encode, and run several times slower, as bpfgen's code
does. The user withdrew the idea (2026-12-29).
