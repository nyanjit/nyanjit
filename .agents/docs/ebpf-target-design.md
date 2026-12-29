# eBPF as a NyanJIT target (design draft, 2026-12-29)

Status: approved by the user on 2026-12-29, including the API of section 6.
Steps 3a-3e built; the "As built" notes record where the code differs from
or adds to the design. Anything exported beyond section 6 still needs
approval.

## 1. Scope

- **Code:** eBPF per RFC 9669, little-endian, for userspace virtual machines
  (rbpf and the like). The aim is cpu version 3. Atomic instructions are an
  extension (section 3, "Atomics"). Version 4 forms
  (signed division and remainder, sign extension, unconditional byte swap,
  `gotol`) are a CPU extension, like the native targets'
  ISA extensions (user, 2026-12-29).
- **Tiers:** both, like every target (user, 2026-12-29): a baseline engine
  table and an optimized selection target.
- **Not in scope:** helper calls, maps, kfuncs, and making the kernel
  verifier accept the output. Nothing is loaded into a kernel.
- **Execution:** `ContextExternal` only. A unit gives bytes and relocations,
  never a `Bind`. Tests run the code in an interpreter (section 5).

## 2. The machine

| | eBPF | Native analogue |
|---|---|---|
| Registers | r0-r9, 64-bit; r10 read-only frame pointer | a small RISC |
| Calling convention | r1-r5 arguments, r0 result, r6-r9 preserved across calls; the kernel and the userspace VMs keep r6-r9 for the caller themselves (to be verified on rbpf and ubpf), so a callee needn't save them | C ABI, but with saves done by the VM |
| 32-bit forms | ALU32 and JMP32 zero the upper half | arm64 W registers |
| Flags | none; compare-and-branch only | riscv64, loong64 |
| Conditional move | none | riscv64 without Zicond |
| Memory | `[reg + off16]` only, 1/2/4/8 bytes, zero-extending | no indexed form |
| Immediates | 32-bit, sign-extended; `lddw` gives 64 bits in two slots | |
| Division | unsigned only (v3); `x/0 = 0`, `x%0 = x` | `DivisionZero` exactly |
| Shifts by register | count masked to the width | `OpShiftByModulo` |
| Byte swap | `BPF_END` to big-endian | |
| Atomics | add, or, and, xor (with fetch), xchg, cmpxchg (r0 implicit), 32 and 64 bits | |
| Jumps | 16-bit instruction offsets (32-bit `gotol` in v4); no indirect jumps | |
| Calls | `call` with src=1: PC-relative to a function of the program; no indirect calls in v3 | direct symbol calls |
| Stack | below r10, set per call by the VM; no stack pointer to move. The size is the VM's: the kernel allows 512 bytes for a whole call chain, and so does rbpf 0.4.3 (a call moves r10 down by the caller's frame; checked against its source and by `TestEBPFRBPF`, 2026-12-30) | fixed frame |
| FP, vectors | none | |

## 3. Lowering decisions

- **Floating point: calls to softfloat functions, not inline expansion**
  (nyanheft's review, 2026-12-29). Before selection, each FP opcode becomes
  a direct call to a softfloat function of the program, named for its
  operation and width, with the operands as integer words. After that the
  pipeline sees no FP value, so eBPF needs no FP bank. Why not inline:
  - nyanheft's code measures a 64-bit add at about 700 instructions and an
    FMA at about 1,500, so a block with a few vector float operations runs
    past v3's 16-bit jumps;
  - a one-instruction guest block can't be shortened to fit;
  - inline recipes' values would also each need a home, growing frames,
    while a called function has its own frame from the VM.

  The functions are bytecode generated once: `go generate` lowers the
  softfloat recipes with NyanJIT's own eBPF target, into unexported data
  in `backend/target/ebpf`. `Link` adds the ones a program calls. They are
  pure: they take their operands in r1-r3, touch no memory, and take no
  region base even under `RegionBits`.
- **Vectors and masks:** the shared vector legalizer scalarizes them, as
  in the baseline tier. A vector float lane goes on to softfloat.
- **Division:** unsigned division and remainder at `DivisionZero` are one
  instruction. `DivisionAllOnes` adds a guard. Signed division in v3 is
  built from unsigned division with sign fix-ups; v4 has `sdiv` and `smod`.
  As built (3b): the shared scalarizing legalizer expands it for eBPF
  (`compile/ebpf_legalize.go`), the magnitudes dividing unsigned and the
  sign applied branch-free, so both tiers get it. As built (3d): with `"v4"`
  the legalizer leaves 32- and 64-bit signed division and remainder alone
  and both tiers encode `sdiv` and `smod` (`ebpfExpands` reads the CPU);
  8- and 16-bit ones keep the expansion, since `sdiv` on zero-extended
  narrow operands would be wrong.
- **Narrow values:** ALU32 gives 32-bit operations their zero-extended
  form. 8- and 16-bit values are kept zero-extended. Sign extension in v3
  is a shift pair; v4 has `movsx` and the sign-extending loads. As built
  (3d): with `"v4"` the baseline engine's signed loads are the
  sign-extending loads; selection never asks for one, and `movsx` and the
  unconditional byte swap are not used (`be16`/`be32`/`be64` already swap
  on this little-endian target).
- **Select:** a branch around a move. Arithmetic forms where selection
  already has them (masks from compares) are tried first.
- **Multiply high, bit counts, rotations:** the existing selection
  fallbacks (`appendMulHighFallback`, `appendCountZerosFallback`,
  `appendOnesCount`), plus shift-or rotations. As built (3b): rotations by
  a constant were shift pairs in selection already; rotations by a register
  are expanded by the legalizer, with the count taken mod the width.
- **Switch:** compare trees, never jump tables. The jump table minimums
  are forced out of reach on this target.
- **Long branches:** v3 jumps reach 16 bits of instructions and has no long
  form, so a function whose branches don't fit is `ErrBackendLimit`. With v4,
  an out-of-range conditional branch becomes the inverted condition over a
  `gotol`. As built (3d): the encoder's `JumpForm`, `JumpIfRange` and
  `BranchZero` take `Long` as those forms whenever asked. The engine makes
  a conditional branch long through `longBranch` with v4 only and encodes a
  jump out of reach as `gotol` (8 bytes, like `ja`); the SSA pipeline emits
  conditional branches long and relaxes them (`longJumpIf`), and the
  adapter turns a jump out of reach into `gotol` (`ebpfTarget.BranchFits`
  lets it fit). Without v4 both stay `LimitBranchRange`.
- **Loop alignment:** `LoopAlignment` is accepted and ignored (user,
  2026-12-29).
- **Atomics** (user, 2026-12-29). rbpf 0.4.3 rejects every atomic
  instruction except the legacy add without fetch (nyanheft, from its
  `src/verifier.rs`), and eBPF has no 8- or 16-bit atomics.
  - **Without an extension,** the target's execution model is
    single-threaded. Atomic operations, compare-and-swap, ordered loads and
    stores and fences become plain accesses (fences nothing). This is
    documented as correct for one thread only, as bpfgen did. As built
    (3b): the legalizer rewrites them before selection.
  - **With the CPU extension `"atomics"`,** they are real `BPF_ATOMIC`
    instructions at 32 and 64 bits. 8- and 16-bit ones become
    compare-and-swap loops on the containing aligned 32-bit word. Ordered
    loads, stores and fences use fully ordered atomic forms.
  - As built (3d), `backend/target/ebpf/atomic.go` (encoded whenever
    asked; `ebpfExpands`, `CanAtomic` and the engine's `lower` ask only
    with the extension): read-modify-writes are one fetch atomic into A; a
    32/64-bit load is a fetch-or of 0 into A and a store an exchange
    through r0; compare-and-swap is `cmpxchg` with r0. The 8- and 16-bit
    read-modify-writes and compare-and-swaps are a `cmpxchg` loop on the
    aligned word at r9, the bit offset in A, r0, r4 and r5 temporaries
    (`atomicFixedRegisters`: FixedClobbers at SSA, `lowerAtomic`'s fixed
    mask and `pinAvoid` in the engine), about 200 bytes. 8- and 16-bit
    loads and stores are plain accesses between two fences. A fence is a
    fetch-or of 0 on `[r10-8]` (the frame's top word, which it leaves as it
    was), emitted by compile in place of `OpBarrier` (`ebpfFence`); the
    encoder's own `Barrier` still emits nothing. The atomic forms take a
    16-bit `Disp`, which the fence needs. Every form is fully ordered,
    whatever the memory order. The region's base must be 4-byte aligned for
    the narrow loops' words to be the hardware's aligned words.
- **Calls:** only direct calls to symbols, as `ContextExternal` with
  `PCRelativeSymbols` emits them on arm64 and amd64, with a new relocation
  for `call` imm (section 6). A call through an address is refused, as are
  Go calls and system calls. A call clobbers r0-r5; the VM keeps r6-r9 (see
  section 2), so values live across a call prefer r6-r9 and are never saved
  around it.
- **Float words in signatures:** with no FP registers, a `WordFloat`
  argument or result travels in the next integer register, as in a
  soft-float C ABI. As built (3e): `abi.PreflightCall` places eBPF calls
  that way, and lowering makes the words `WordUnsigned`
  (`compile/ebpf_softfloat.go`), where the legalizer also turns every FP
  operation into a call of a generated `__nyanjit_softfloat_` function.
- **Portable math intrinsics** (`FSin`, `FPow` and the rest) are refused.
  Their recipes are hundreds of FP operations, each a softfloat call, and
  their tables (`ir.MathPi4Symbol`) are data the program cannot hold.
- **Tail calls:** refused. eBPF's tail calls need the `bpf_tail_call`
  helper and a program array.
- **Frames:** r10 is fixed, so there is no prologue that moves a stack
  pointer. Spills and stack areas get r10-relative slots within 512 bytes
  per function (as built in 3b: slot n of an f-byte frame is at
  `r10 + 8n - f`, f from the last `OpFrameEnter`, so slots ascend in memory
  and a stack area's address is its lowest slot, as on every target), and more is `ErrBackendLimit` (nyanheft's aot retries with a
  shorter block). Whether a call chain fits the VM's total is the
  consumer's question, so `Link` reports each function's frame. Nothing is
  saved in the prologue: r6-r9 are the VM's to keep.
- **Memory addresses:** a target option (user, 2026-12-29). Without it, IR
  addresses are emitted as given. With it, every function confines its
  accesses to one region of `1<<bits` bytes, as bpfgen does. The proposed
  mechanics, to be settled in section 6:
  - the region's base comes in r1, as a hidden first argument, so IR
    parameters take r2-r5, at most four;
  - the body keeps the base in r8, which the VM preserves across calls.
    r9 is the encoder's scratch register (977d9e8), so that leaves eight
    allocatable registers, r0-r7, against nine without a region;
  - an access computes `base + (address & mask)`. Base+offset folding must
    then fold the offset into the address before the mask, not after it:
    `[base + (address & mask) + off]` could reach up to 32 KiB beyond the
    region;
  - stack areas: an access selection can fold onto r10 stays unmasked. A
    stack area's address used as a value is refused, since masking would
    send it into the region;
  - atomics are masked like any access;
  - a direct call passes the base on in r1;
  - an access that starts within 7 bytes of the region's end runs past it,
    so the consumer sizes the region 8 bytes larger, as with bpfgen.
  - As built (3d), `compile/ebpf_region.go`. The approved field is
    `TargetSpec.RegionBits` (section 6); `NewTarget` takes 3 to 31 on ebpf
    and 0 elsewhere, and the field is part of the Target's key. The tiers
    keep the base differently:
    - baseline engine: in **R7**, which the prologue moves from R1 (one
      record reserved before the body). R8 (transit) and R9 (cycle) stay
      as 3c chose them, free within records: the masking needs R9 and a
      big-endian store R8 at once, and the atomic loops R9. So R7 is
      neither allocated nor a Var pin (Vars pin to R6 only), parameters
      are R2-R5, and the report names them so (`adjustReport`). Each
      access not at R10 is `r9 = b + disp; r9 &= mask; r9 += r7` then the
      access at `[r9+0]`, the displacement before the mask; a call to a
      function that is not a softfloat one (by the `__nyanjit_softfloat_`
      prefix) is `r1 = r7; call` (16 bytes), and its arguments move up a
      register (`ebpfRegionCall`). Rejected: R8 for the base with transit
      moved to R7 (the same count, more change); the base in a slot,
      reloaded per access.
    - SSA pipeline: no fixed register. `lowerSSA` rewrites the source
      before anything else (`ebpfRegionSource`): a hidden first `OpParam`,
      `base + (address & mask)` for every access, the base as each
      non-softfloat call's first argument (its Signature and a custom
      effect gain the word and R1), and the report drops the hidden
      parameter again (`ebpfRegionReport`). The pipeline then lowers an
      ordinary eBPF function: whole-function allocation keeps the base, a
      value live across calls, in r6-r8 where it can, so nothing is
      reserved without a region and r8 is not taken from the allocator
      with one. Rejected: reserving r8 and patching the SSA call and entry
      conventions in place, which every call-effect consumer (two
      allocators, the checker, selection) would have needed.
    - Stack areas: both tiers run `checkEBPFRegion`. An access whose
      address is an `OpStackAddress`, or that plus a constant within
      ±16 KiB, stays unmasked; any other use of the address (stored,
      returned, compared, passed, indexed by a value, an atomic on it, a
      big-endian access, an area aligned above 8) is `ErrUnsupported`. The
      engine now folds such accesses onto R10 with or without a region:
      the record's displacement is 8n plus the offset and encoding
      subtracts the frame (`ebpfEmitState.frame`, 512 before a frame),
      which replaces 3c's no-fold rule. SSA leaves them on the slot
      address register, unmasked.
    - Vector accesses would wrap as a whole in the SSA rewrite and lane by
      lane in the engine, which scalarizes first, so under a region a
      program with `OpVLoad`/`OpVStore` is the engine's at both tiers
      (`ebpfRegionEngineOnly`) and the SSA rewrite refuses one.
- **Refused, with `ErrUnsupported`:**
  - fault edges (`OnFault`), since there are no signals;
  - `Harden`, checkpoints and resume, and frame observers;
  - Go ABI and managed contexts, and `Bind`;
  - stack probes and split prologues;
  - literal data (`OpLiteralAddress`). There is no data in a program, so
    constants are `lddw` immediates.
- **Frame tables and unwinding:** not produced.

## 4. Linking

A unit is one function with relocations naming its callees. A program is
several units placed in one instruction stream, with each call's immediate
resolved. `backend/target/ebpf` gets a small linker (section 6). It places
units, adds the softfloat functions they call, resolves calls, and reports
each function's start and stack size, which rbpf-style runners need.

nyanheft's dispatcher becomes a function built from NyanJIT IR and lowered
like any other. A `TermSwitch` can't do it: it is a dense table indexed by
its selector (`docs/ir.md` "Switch"), and block pcs are sparse 64-bit
addresses (nyanheft's correction). So it is a binary search of compares
and branches over the pcs, ending in direct calls. The entry is an IR
function without parameters that loads cpu, mem and pc from the region's
first words and calls the dispatcher. rbpf sets only r1, to the memory's
address, which is the hidden region base.

## 5. Testing

- **`FORMS.md`** and `TestDocumentedForms`, as on every target.
- **A Go eBPF interpreter in the target's tests** (perhaps 500 lines; RFC
  9669 semantics for every class including JMP32, the atomics and the v4
  forms, plus the frame and call stack with the VM keeping r6-r9). It runs the differential,
  varfuzz and scenariofuzz programs through `compile.Lower` and checks them
  against `irinterp`. The tests then need no cargo, network or QEMU.
- **rbpf** (nyanheft's runner) as a cross-check where cargo exists, so the
  interpreter is not the only judge of semantics.
- **The softfloat recipes** against their `math/big` oracle (softfloat
  design), and the generated functions against the recipes in the
  interpreter.

## 5a. Pipeline integration (from the inventory of 2026-12-29)

What a seventh architecture touches, with loong64 as the template
(`compile/backend_loong64_target.go`, `backend/target/loong64`):

- **Resolution:**
  - the architecture list (`compile/backend_target.go:37`);
  - `abi.CPUProfile.resolve` (`backend/abi/cpu_profile.go:262-345`): level
    v3, extension v4;
  - the register name tables (`compile/register_tables.go:166`);
  - `baselineArchFor` (`compile/baseline_arch.go:215`) for the baseline
    tier.
- **Construction:** `newMachineTarget`, `newMachineEmitterIn` and
  `newMachineAssembler` (`compile/backend_target.go:72`, `:93`, `:146`).
  For the baseline tier:
  - a `baseline_ebpftarget.go` (loong64's is 1,018 lines) implementing
    `baselineArch`, `baselineTableArch` and `baselineJumpTabler`, the last
    refusing every table;
  - a folder (`compile/baseline_engine.go:345-356`).
  - As built (3c, `compile/baseline_ebpftarget.go`): R0-R7 allocated, R8
    the transit register, R9 (the encoder's scratch) the cycle breaker,
    Vars pinned to R6 and R7 across calls and nothing saved; both R8 and R9
    are free temporaries within one record's code. Stack areas do not fold
    into R10-relative accesses, since a slot's offset depends on the
    frame's size. The engine refuses what `checkEBPFLowering` refuses
    (`ebpfRefusal`, `ebpfStepRefusal`, `checkEBPFFunc`), so Streams refuse
    it at both tiers, and hands the operations `ebpfExpands` names to the
    legalizer as it hands it vectors. No value tables. A branch out of
    reach is a `LimitBranchRange`.
- **ABI** (`backend/abi`):
  - `entryRegisters` r1-r5, `MaxArgumentsFor` 5 (4 with a region), the
    integer result r0;
  - a `preflight_ebpf_target.go`;
  - `call_effect_reserved.go` lists r10.
- **Selection:**
  - base+offset folds within ±32 KiB (`compile/select.go:713-732`);
  - byte reversal for big-endian accesses (`:836`);
  - eBPF as flagless in `mayEstablishBranchFlags`
    (`compile/emitter_control.go:2514`);
  - argument and result extension: zero, since eBPF has no sign-extending
    convention (`compile/signed_words.go`).
- **No FP bank:**
  - both allocators read `floatRegisters(arch)` and the baseline numbering
    reserves 32-63 for FP;
  - softfloat must therefore remove every FP value before either tier runs.
    It is then a pre-pass in `Lower` and `Stream` for targets without FP,
    and a leftover FP value is an internal error;
  - vector values are scalarized first, with the vector feature
    requirement rejected (`compile/vector_features.go:162`).
- **Calls:**
  - the shared path calls through `CallTargetRegister()` after `OpSymbol`;
  - direct calls exist only in the baseline engine
    (`compile/baseline_lower.go:2361`: arm64, amd64, 386), and `lowerSSA`
    refuses `PCRelativeSymbols` (`compile/unit.go:155-157`);
  - eBPF needs direct calls at both tiers, for every call: an `OpCallC`
    whose target is an `OpConst` symbol. Done for the SSA pipeline in
    d6968c4 (the engine had them already on arm64, amd64 and 386); eBPF
    adds its architecture to `directCalls` and the engine's
    `directSymbol`.
- **Control:** jump tables off (`compile/switch_lower.go:268`), and loop
  alignment ignored (`compile/loop_alignment.go:12-50`).
- **Refused:**
  - `Unit.FrameTable` (`compile/frame_table.go:57`);
  - fault tables (`compile/fault_access.go:118`, no fault register);
  - hardening (`compile/hardening.go:231`);
  - Go ABI and managed contexts;
  - checkpoints (`compile/checkpoint.go:163`).
- **Relocations:** new encodings in `backend/machine/instruction.go:310`,
  with patch cases in `link.go:81-190`.
- **Shared target tests:** append eBPF to `formTargets`
  (`backend/target/forms_test.go:88`); appending keeps the index-based
  uses valid. Add it to `agreementTargets`, the size-rejection map, and the
  ones-count and register-name lists. The Go-frame and split-prologue
  tests exclude it.

## 6. Exported API (proposal, for approval)

**`compile`:**
- `TargetSpec.Architecture` accepts `"ebpf"` (a contract change, no new
  identifier).
- The region option (Q4), proposed as a field of `TargetSpec`:

```go
	// RegionBits, on "ebpf", confines every memory access to one region of
	// 1<<RegionBits bytes (3 to 31): each function takes the region's base
	// in r1 as a hidden first argument, passes it on to the functions it
	// calls, and accesses base + (address & (1<<RegionBits - 1)). A
	// symbol's value is then an offset into the region. Zero emits
	// addresses as given. Other architectures reject a nonzero value.
	RegionBits uint8
```

**`backend/abi`:**
- `CPUProfile` for `"ebpf"` accepts level `"v3"` (the default) and two
  extensions: `"atomics"` (section 3) and `"v4"` (signed division and
  remainder, `movsx`, sign-extending loads, unconditional byte swap,
  `gotol`). These are string values; no new identifier.

**`backend/machine`,** appended after the last `RelocationEncoding`:

```go
	RelocEBPFCall  RelocationEncoding = ... // call imm: instruction offset to the symbol
	RelocEBPFImm64                          // lddw: the symbol's 64-bit value in both slots
```

**`backend/target/ebpf`,** the same pattern as the other targets:
- `NewPolicy(f abi.Flavor, s abi.StackPractice) Policy`, with the
  `machineTarget` method set;
- `NewByteAssembler(s abi.StackPractice, goHomes int) *ByteAssembler` and
  `NewTextAssembler(...) *TextAssembler`;
- `PhysicalSize`, `ImplicitWrites`, `ModifiedFlags`, `FrameBytes` and
  `BarrierSize`;
- `FORMS.md`.

There is no `GoFrame`, `Sequences` or `VectorWrites`, as none applies. And a
linker:

```go
// LinkFunction is one lowered function of a program.
type LinkFunction struct {
	Name        string
	Code        []byte              // a Unit's bytes
	Relocations []machine.Relocation
	StackBytes  int                 // its frame: the unit's abi.Report.StackBytes()
}

// Function is where a function of a linked program starts and the stack
// it needs, as rbpf-style runners take them.
type Function struct {
	Name       string
	Start      int // instruction index
	StackBytes int
}

// Program is a linked program.
type Program struct {
	Code      []byte // little-endian instructions
	Functions []Function
}

// Link places functions in order, the first being the entry, resolves the
// calls between them, and patches other symbols from bindings, as
// machine.LinkRelocations does. A call to a name outside the set, an
// unbound symbol, or a call out of range is an error wrapping
// backend.ErrInvalidFunction or backend.ErrBackendLimit.
func Link(functions []LinkFunction, bindings map[string]uint64) (*Program, error)
```

nyanheft's `Dispatcher` is not ported as an API. It becomes an ordinary IR
function a consumer builds: a binary search on pc whose leaves are direct
calls (section 4).

That is about 16 new top-level names (one `compile` field, two relocations,
and 13 in the target package), plus the fields and the interface method
sets, comparable to one native target.

## 7. Decisions and open questions

Decided by the user (2026-12-29): both tiers; v3 as the base with v4 as a
CPU extension; address masking as a target option; and the following:

- Q4, decided by the user: the masking option is `TargetSpec.RegionBits`,
  as section 6 proposes. It fixes the calling convention of every function
  lowered for the target, so masked and unmasked functions can't be mixed.
- Q5, decided by the user: direct calls in the optimized tier are built
  generally, not for eBPF alone. arm64 and amd64 `ContextExternal` code with
  `PCRelativeSymbols` gets them at that tier too, which wao asked for and the
  apartments build on. eBPF uses them for every call.
- Q6, decided by the user: `LoopAlignment` is ignored on eBPF.
- Q7, decided by the user: under `RegionBits`, a symbol's value is an offset
  into the region. The consumer binds each symbol to its region offset, and
  an access adds the base like any other address. `RegionBits` and `Link`'s
  bindings document it.
- Q8, decided by the user: atomics are plain accesses by default (a
  single-threaded execution model), and real ones under the `"atomics"`
  extension, with narrow ones as compare-and-swap loops.

## 8. Self-review (2026-12-29)

Corrected above:

- **Callee-saved registers:** r6-r9 were "saved in the frame like any
  target's". In eBPF the kernel and the userspace VMs keep them for the
  caller at a call, so the prologue saves nothing (to be verified on rbpf).
- **Frame size:** "512 bytes per frame" was the kernel's limit for a whole
  call chain; userspace VMs choose their own.
- **The region and folding:** folding a base+offset after the mask would
  reach up to 32 KiB past the region. Stack-area addresses can't be masked
  either.
- **`callx`** is not part of version 4, and indirect calls stay refused.
- **Missing rules, now stated:**
  - `WordFloat` words in signatures go in integer registers;
  - portable math intrinsics are refused, being tens of thousands of rows;
  - v3's lack of long branches, and `gotol` under v4;
  - literal data refused, where the draft said literal pools were
    "replaced".
- **`Link`:** it lacked bindings for symbols outside the program, and its
  stack sizes now come from `abi.Report.StackBytes()`, which exists.
- **Smaller fixes:** the interpreter's size (about 500 lines, not 300), the
  API count (16, not a dozen), and Q8 (whether rbpf runs atomics).
- **From nyanheft's review:**
  - softfloat became called functions, not inline, for code size and jump
    range;
  - the dispatcher can't be a `TermSwitch`;
  - its peak frames fit: 21 live 8-byte slots in x86/aot's functions and
    32 in a64/aot's, so registers plus 512 bytes suffice;
  - `Link` needs nothing for the entry, since rbpf's r1 is the hidden base.
