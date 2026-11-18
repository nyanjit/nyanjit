# Apartments: design note

Status: design (2026-11-09). Nothing here is implemented or prototyped. The user
approved the API in section 3 on 2026-11-09. Any exported identifier not listed
there, including a changed `machine` or assembler name and anything later steps
add, still needs the user's approval.

## 1. Problem

The first consumer to ask for this is wao, a Wasm AOT compiler that lowers each
Wasm function to IR and concatenates the results into one image. Its requests
were a cross-architecture image and direct calls, but direct calls are one case
of a wider gap: nyanjit has no notion of generated functions that know about
each other.

- A callee is always an address value. A symbol becomes a fixed-size absolute
  load: every `machine.RelocationEncoding` patches such a load. Calls, tail
  calls and function addresses therefore all take the long form.
- Every boundary is the C ABI: 6 arguments on amd64, 8 elsewhere, one scalar
  result, and every caller-saved register clobbered. `ir.Instruction.Effect`
  can narrow the clobbers, but the consumer must compute every transitive
  callee's effects by hand.
- Each function has a fixed compile cost (about 1.5-2 us in the baseline tier,
  measured 2026-10-29).
- Placement is left to the consumer, which has neither the sizes nor the
  allocator's facts.

The result is pressure to build large function bodies. A generic interface
should make splitting cheap, and should let the compiler place bodies according
to how they depend on each other.

## 2. Direction

An apartment is a set of generated functions lowered together and placed in one
image, as a building holds units (`compile.Unit` is one lowered function). The
consumer declares which functions belong together. The compiler owns the
boundary between them: how functions refer to each other, the convention they
use, and where their bodies go.

Decided by the user:

- Lay out emitted bodies according to their inter-dependencies.
- Those dependencies include address-taken functions.
- A generic interface rather than a direct-call operation.
- Cross-architecture emission for external units, a prerequisite for wao
  (`TODO.md`, "Requests from the wao front end").
- `ir.MaxPredicateNodes` and its accounting stay as they are for now.
- A compiler-owned apartment, rather than conventions defined by consumers.
- `ContextExternal` first. Binding an apartment in-process raises lifetime questions
  (one mapping, many entries).
- Tail-call adjacency and reach first, then clustering, with hot/cold splitting
  later.
- amd64 and arm64 first. Each of riscv64, loong64 and ppc64le needs its own
  relocation forms, and 386 has no PC-relative address form.
- Step 1 covers both the optimized and the baseline tier.

Remaining questions are in section 11.

## 3. API

```go
package compile

// ApartmentFunction is one function of an apartment.
type ApartmentFunction struct {
	// Name identifies the function. In any function of the apartment, an OpConst
	// Symbol equal to Name refers to this function.
	Name    string
	Program ir.Input
	Func    Func
	// AddressTaken declares that the function's address leaves the apartment by a
	// route the IR does not show, such as a table filled at load time or an
	// entry called from assembly. Address uses visible in the IR need no
	// declaration.
	AddressTaken bool
}

// Apartment is a set of lowered functions placed in one image.
type Apartment struct{ /* unexported */ }

// LowerApartment lowers functions that may call one another into one image.
func LowerApartment(t Target, functions []ApartmentFunction) (*Apartment, error)

// Template returns the whole image. References between functions are already
// resolved; only symbols outside the apartment remain as relocations.
func (a *Apartment) Template() (*execution.Template, error)

// Offset returns the byte offset of a function's C-ABI entry in the image.
func (a *Apartment) Offset(name string) (int, bool)

// Report returns a function's emission report.
func (a *Apartment) Report(name string) (abi.Report, bool)

// Listing renders the image in placement order.
func (a *Apartment) Listing() (string, error)

// ApartmentError reports the function that failed. LowerApartment returns the failure of
// the first failing function in declared order, whatever the concurrency.
type ApartmentError struct {
	Function string
	Err      error
}

func (e *ApartmentError) Error() string
func (e *ApartmentError) Unwrap() error
```

The IR does not change. Lower-level additions, needed because `machine` and the
target packages are public:

```go
package machine

// Appended after RelocLoong64Constant.
const (
	RelocAMD64PCRel32     RelocationEncoding = ... // CALL, JMP or RIP-relative LEA
	RelocARM64Branch26                             // BL or B
	RelocARM64PageAddress                          // ADRP + ADD
)

// Appended to the selected and physical opcode lists.
const (
	OpCallSymbol     // direct call to Symbol
	OpTailCallSymbol // direct tail call to Symbol
	OpSymbolAddress  // PC-relative address of Symbol into A
)

// package backend/target/amd64 and backend/target/arm64, on ByteAssembler and
// TextAssembler
func (e *ByteAssembler) CallSymbol(name string)
func (e *ByteAssembler) JumpSymbol(name string)
func (e *ByteAssembler) SymbolAddress(dst backend.Register, name string)
```

The machine and assembler names are provisional: they follow the existing
`OpSymbol`, `OpTailCall` and `ByteAssembler.Symbol`, and may change when the
implementation is planned. The relocation constants never reach a consumer of
`Apartment.Template`; they are exported only because the type lives in `machine`.

## 4. References between functions

A reference is an `OpConst` whose `Symbol` names a function of the apartment.

| Use of the constant | Result |
|---|---|
| `Args[0]` of `OpCallC` | Direct call. |
| `Args[0]` of `TermTailCall` | Direct jump, or nothing when the callee is placed next. |
| Anything else | Address-taken (section 5). Any later indirect call stays indirect. |

One constant can have both kinds of use, and is treated as both.

Validation, all reported by `LowerApartment`:

- Names must be non-empty, unique, and not `ir.MathPi4Symbol`. A name must not
  also be bound in the function's `Func.Constants`, and function names are exempt
  from the rule that a non-empty `Constants` binds every used symbol.
- A direct call's argument count, widths and `abi.FloatPassing` marks must
  match the callee's parameters and `Func.Floats`. The compiler can see both
  sides, so a mismatch is an error (`ErrInvalidFunction`), not undefined.
- Tail calls keep their existing rules (register arguments only, and on 386 no
  more argument words than the entry's own).
- `Func.Harden` returns `ErrUnsupported`: random entry placement contradicts a
  stable `Offset`.
- Self-references and call cycles are allowed.

An explicit `Effect` on a direct call is honoured as given.

## 5. Address-taken functions

A function is address-taken if the IR uses its address as a value in any function,
or if `ApartmentFunction.AddressTaken` is set. The declaration is needed because a
table filled at load time from `Offset` is invisible to the compiler, and
placement happens before any `Offset` call.

- **Materialization.** PC-relative (`LEA` on amd64, `ADRP` + `ADD` on arm64),
  so the image needs no absolute relocation for it.
- **Entry.** An address-taken function keeps a C-ABI entry at its start. Indirect
  callers use the C ABI with the default effect: clobber summaries never narrow
  an indirect call site, and a private convention never replaces that entry.
- **Identity.** Distinct functions have distinct addresses. Identical bodies are
  not folded, so function-reference equality stays meaningful.
- **Retention.** Every function is emitted in the first version. If unreferenced
  functions are ever dropped, address-taken functions are roots.
- **Placement.** See section 7.

## 6. Pipeline

1. Validate the apartment and collect references.
2. Lower and encode functions, concurrently. Each function's references to other
   functions are recorded as relocations. `Target` is already safe for concurrent
   use, and output does not depend on concurrency.
3. Build the dependency graph from the references and the encoded sizes.
4. Choose the placement (section 7) and assign offsets.
5. Copy the bodies into the image and patch the references.

`LowerApartment` does all of this, so `Offset` is valid as soon as it returns.
Concurrency is bounded by `runtime.GOMAXPROCS`.

Encoding before placement is possible because amd64 and arm64 call and address
forms have fixed sizes. It makes both tiers follow one path: the baseline tier
already encodes during lowering (`compile/baseline_emit.go`). It also means a
apartment need not retain each function's physical program, which matters at 22,209
functions.

A `Target` has one tier, so all functions of an apartment are in the same tier.

Limits stay per function: the predicate budget, spill words and frame size are
never summed across an apartment.

## 7. Placement

Edges, strongest class first:

| Class | Weight | Goal |
|---|---|---|
| Tail call | Highest; ranked by `8^min(loop depth, 7)` within the class | The callee immediately follows, and the jump is dropped when it can be (below). |
| Direct call | `16 * 8^min(loop depth, 7)` per site | Reach, then cache and TLB locality. |
| Address taken in the IR | 1 | Weak: keeps a function near the code that takes its address, and never outranks a call. |

Declared `AddressTaken` adds no edge, because nothing says who uses the address.

Algorithm (near-linear, `O(V + E log E)`):

1. **Tail chains.** Take tail-call edges strongest first. Each function has at
   most one successor and one predecessor, and a cycle is broken at its weakest
   edge.
2. **Clustering.** Call-chain clustering (C3, as in lld's call-graph sort) over
   those chains: in descending hotness, append a chain to its strongest
   predecessor's cluster if the result stays under a size cap. The starting cap
   is 1 MiB, to be tuned. The cap never splits a tail chain.
3. **Order.** Clusters by descending density, then the address-taken region.
4. **Offsets and reach.** Apply function alignment and check every direct edge.

The address-taken region holds clusters led by an address-taken function with no
incoming direct call. Their callers are unknown, so call edges cannot place
them. They keep declared order, so a consumer can sort functions by table index
or signature to put likely indirect targets next to each other.

Being address-taken does not otherwise constrain placement: such a function can
join a cluster through its direct callers, and can be a tail-call successor,
since falling into its entry is equivalent to jumping to it.

The final jump can be dropped only when it is the last thing in the function: the
tail call must end the last block, and no literal pool may follow it. Otherwise
the callee is still placed next and the jump stays. Dropping it removes already
encoded bytes, which is sound only because nothing follows that jump in the
function.

Reach:

| Target | Direct call | Address |
|---|---|---|
| amd64 | ±2 GiB | ±2 GiB |
| arm64 | ±128 MiB | ±4 GiB |

In step 1 an edge out of range returns `LimitBranchRange`, wrapped in
a `ApartmentError` for the caller, with the callee in `LimitError.Detail`. The
failure comes after every function has been lowered, so a consumer falling back to
table calls must lower the whole apartment again.

Step 2 adds arm64 veneers, because ffmpeg's 32 MB of Wasm could approach the
±128 MiB reach. Placement inserts islands of `ADRP` + `ADD` + `BR X16` sequences
about every 100 MiB, and an out-of-range `BL` or `B` targets a veneer in the
nearest island. X16 is already clobbered by every call and is not an argument
register, so tail calls can use them too. Islands are decided during placement,
before bodies are copied, so they stay deterministic. amd64 and arm64 call sizes do not depend on distance, so
placement does not need to iterate with sizing. riscv64 will (`JAL` reaches
±1 MiB, otherwise `AUIPC` + `JALR`).

Literal pools stay with their function, so ordering does not affect literal reach.

Invariants:

- The same apartment gives the same image, regardless of map order, concurrency or
  a warm `Target`.
- Ties break on declared function order, never on names: renaming a function cannot
  move code.
- On amd64 and arm64 the image is position-independent: no base-dependent
  relocation exists, and `Offset` is relative to the image start. Only symbols outside
  the apartment remain as relocations, and a consumer that uses none gets
  an image needing no linking.
- Entries are aligned to at least 16 bytes within the image.

## 8. Private convention

Functions call each other through a convention that consumers do not choose, so
it can improve without an API change. It starts as the C ABI. Later steps add
callee clobber summaries and then more register arguments and a pinned instance
pointer. Each function lowers separately, so the compiler stays online; there is
no whole-program allocator.

Summaries replace the default effect only on direct calls with no explicit
`Effect`, and only when the callee is compiled first. Calls inside a cycle stay
conservative. Calls through a loaded address, or to a symbol outside the
apartment, keep working exactly as they do today, with the default effect.

Every convention keeps the rules generated code is entered under: C-ABI entries
preserve X19-X27 on arm64, and X28 is never allocated or clobbered, because the
Go signal path trusts it as `g` while generated code runs.

## 9. Steps

| Step | Content | Exported API |
|---|---|---|
| 0 | Cross-architecture emission for external units (done 2026-11-10) | `machine.OpLiteralAddress`, and documented behaviour changes |
| 1 | `LowerApartment`, direct calls and jumps, PC-relative addresses, tail chains, reach check; amd64 and arm64, both tiers, `ContextExternal`, C ABI | Section 3 |
| 2 | Clustering, the address-taken region and arm64 veneers | None |
| 3 | Callee clobber summaries (whether the baseline tier uses them is decided then) | None |
| 4 | More register arguments, pinned instance pointer | None, or a small `Func` field |
| 5 | Multiple results | IR needs a way to read them |
| Later | Other targets, in-process binding, hot/cold splitting inside a body | To be decided |

From step 3 on, summaries require callees to be lowered first. Functions are then
lowered level by level over the call graph, concurrently within a level, so a
deep call chain lowers less concurrently. Levels are computed from the graph, so
output still does not depend on concurrency.

## 10. Acceptance

- A one-function apartment produces the same body as `Lower` and `Template` for the
  same program.
- Output of existing entry points is byte-identical. The exported API diff is
  exactly the approved list. `BenchmarkZZX` passes the 1% gate: only apartments may
  pay for this.
- The same image from repeated and concurrent `LowerApartment` calls, and after
  renaming functions. Permuting functions changes only tie-breaks.
- Execution against `instrument/irinterp` semantics on generated call graphs:
  mutual recursion, tail-call cycles, address-taken functions called indirectly,
  and values preserved across calls.
- Cross-emitted images byte-identical to images emitted natively under QEMU.
- Placement scales near-linearly with functions and edges, up to at least the
  22,209 functions of ffmpeg-core.
- The same image and the same `ApartmentError` at `GOMAXPROCS` 1 and N.
- A new multi-function workload of Wasm size, since `workload.All()` holds only
  single programs.
- Any locality claim must hold across several paddings of the image.
  `wl-sha256-scalar` moved up to 0.9% from shifts of 16-144 bytes with identical
  instructions, so one layout proves nothing. Static weights are guesses without
  a profile, and the benefit of clustering is unproven until measured.

## 11. Open questions

wao's requirements (2026-11-09) are folded into the sections above. It needs a
position-independent image, an offset for every function reached by address (it
declares these with `AddressTaken`), calls through loaded addresses, per-function
limits, failures that name the function, and concurrent lowering.

1. What `Offset` means from step 4. A function that is neither address-taken nor
   entered from outside needs no C-ABI entry. Either every function keeps an
   adapter, or `Offset` returns false for functions without one, which would make
   `AddressTaken` mandatory for anything entered from outside.
2. Function alignment, per target. `TargetSpec.LoopAlignment` aligns loop
   headers relative to a body; a future apartment placing bodies must align each
   body to its requested boundary for absolute loop alignment. It does not
   decide function placement or the alignment policy for apartments, which
   still affects size and remains to be measured.
3. Whether a consumer needs to supply call-frequency hints. The static weights
   may be enough, and a hint field can be added later.

## 12. Alternatives rejected

- **A direct-call opcode, or `Symbol` on `OpCallC`.** Covers calls only: tail
  calls and addresses would each need their own form.
- **Rewriting `OpCallC` on a constant symbol under `ContextExternal`.** Changes
  the output of existing programs, and needs a code base they do not supply.
- **`Func.NearSymbols`, a per-function list of symbols in reach.** Handles reach
  but leaves every call on the C ABI, every link step and all placement with the
  consumer. It keeps the pressure towards large function bodies.
- **Conventions defined by consumers.** Exposes register assignment as API, and
  each improvement would become an API change.
- **A whole-program allocator.** Contradicts the decision that compilation stays
  online, per function.
- **The names `Group`, `Image` and `Module`.** `Group` is too generic, `Image`
  describes only the output, and `Module` collides with Go and Wasm modules.
- **Placement by declared order, or by compile order.** Ignores the dependencies
  the apartment exists to express.
