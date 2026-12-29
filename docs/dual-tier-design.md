# Compilation tiers

NyanJIT provides two compilation tiers behind one Builder API. Choose `compile.TargetSpec.Tier`; its zero value is `compile.TierOptimized`.

Both tiers accept `TargetSpec.LoopAlignment` of 0, 1, 16, 32 or 64. The value
pads loop headers relative to the function body; zero, the default, means 16
and 1 leaves their placement unchanged. `NewTarget` treats 0 and 16 as one
Target, and `Spec` reports the 16. The caller placing `Bytes` or `LinkAt` output must align
the body start to the same boundary. Bindings are at least 64-byte aligned
except hardened entries, whose placement is only 16-byte aligned.

| Tier | Use |
|------|-----|
| `compile.TierOptimized` | `compile.Lower` lowers with the baseline engine; programs with vector operations, which it lowers natively, and programs the engine refuses (a backend limit or an operation it does not implement) take the SSA pipeline, as does a `ContextNative` entry (a goroutine-stack entry without the split prologue of `ContextGoManaged`) whose engine frame is over the limit `Bind` enforces (640 bytes, 240 on 386) when the SSA pipeline's frame fits. A Stream at this tier lowers each block with the engine as it arrives, checks every Program rule as Func.CheckSegments does, and also records the function; when the engine refuses the function or its frame, Unit seals the recording, which validates it as Lower's callers do, and lowers it as Lower would. |
| `compile.TierBaseline` | The baseline engine alone, for Lower and Streams: vector operations are scalarized, and the engine's limits are the tier's. A Stream lowers each block as it arrives. |

Both tiers support amd64, arm64, 386, riscv64, loong64 and ppc64le, and ebpf for `ContextExternal` integer code. They share value, scope, Var and operation semantics. Generated code and resource use can differ; a valid program can hit a tier-specific backend limit. See the [README performance tables](../README.md#performance) for measurements.

On arm64, the baseline engine at `TierOptimized` gives extra register
priority to variables used by wide switches inside loops. It can also
reuse an updated pointer for a byte load and fold a shift into a later
arithmetic or logical operation. Signed and unsigned integer division by
a local literal one can reuse the dividend. A branch that tests whether
a floating-point comparison produced a nonzero result can use the original
comparison directly, even through an unsigned cast of the Boolean. Other
uses of the Boolean keep their value. The engine can also skip a 32-bit
reload after a store to the same address when the preceding unsigned
narrowing already cleared the upper half of the same register.
For 64-bit `AddScaled` with a stride of the form `(2^n ± 1) × 2^k`,
the engine can use two shifted adds or two shifted subtracts. For example,
a stride of 56 uses two subtracts with a shift of three each. Neither
instruction changes the condition flags.
These optimizations are disabled under `Func.Harden`.

Stack areas start zeroed regardless of `Func.SkipDeadVarInitializers`;
`Func.SkipStackAreaZeroing` leaves them unzeroed, except under `Func.Harden`.
The optimized arm64 engine can omit repeated 8-, 16-, 32- and 64-bit zero stores
at entry when
it proves the prologue already cleared those bytes and no intervening
operation could have changed them.

## Selecting a tier

Bind a Builder to a target and function options, then call Lower:

```go
target, err := compile.NewTarget(compile.TargetSpec{
    Tier: compile.TierBaseline,
})
if err != nil {
    return err
}
b := nyanjit.NewBuilderFor(target, compile.Func{ABI: abi.C})
x := b.Param()
b.Return(b.Add(x, b.Const(1)))
unit, err := b.Lower()
```

Targets can be shared across independent lowerings; Builders and Streams hold one function's state and are not safe for concurrent use. NewBuilderFor ends with Lower; Finish on it returns ErrInvalidFunction. An unbound NewBuilder ends with Finish; Lower on it is invalid.

To compile one function at multiple tiers or targets, use NewBuilder and Finish to obtain a sealed program, then `compile.Lower(target, program, functionOptions)` for each target. Sealed programs permit concurrent compilation; see [sealed programs](sealed-programs.md).

## Shared control-flow rules

Builder labels take no arguments. `Branch(predicate, label)` has a fallthrough path; follow it with Jump for a two-way branch. Values are usable in blocks their definitions dominate, within their lexical scope. Initialized Vars carry path-dependent values and loop state. Get returns a snapshot that later Set does not change. Declare Vars in the scope's entry sequence, before the first branch. See [values, blocks and scopes](virtual-register-design.md#values-blocks-and-scopes).

Raw IR front ends retain block parameters and edge arguments as specified in [the IR reference](ir.md). Selecting a tier does not change that contract.

## Segment front ends

Create `compile.NewStream(target, functionOptions)`, send `*ir.Segment` blocks to `Stream.Segment`, then finish with `Stream.Unit`. IDs are program-wide coordinates and the complete stream follows Program's type, scope, dominance and control-flow rules. The first segment carries the function's `ParameterTypes` and its entry `Signature` (as `Program.Signature`, nil lists derived); a later segment that lists either is invalid, so a segment Builder declares `Results` before its entry block ends. `builder.NewSegmentBuilder(stream.Segment)` provides Builder recording; call End before requesting the Stream's Unit.

List each mutable Var in `Segment.Variables` by the segment containing its initializing Sets. You can list Vars earlier, including all of them on the first segment. An immutable capture can arrive after its scope entry, up to and including the segment that first reads it. In that case the consumer adds its initial values to the entry's arguments.

List each stack area by the segment containing its first `OpStackAddress`. Put each `ScopeExit` in the segment that contains its leave, the instruction at `Position - 1`, even when the scope has no `OpScopeLeave`.

Bind every jump destination explicitly, including the entry if an edge returns to it. Stream label IDs range from 0 through 2^24 inclusive. Use consecutive IDs starting at zero. Checked and optimized Streams require every ID through the highest binding to be bound by the end of the function. Label tables grow with the number of labels bound, not with the highest ID, so a layout may bind IDs in any order. Front ends that accept untrusted input should still bound the number of labels and segments.

A TierOptimized Stream rejects what Seal rejects. A TierBaseline Stream checks what the baseline engine relies on; with Func.CheckSegments it checks every Program rule as the segments arrive, at 1.02 to 1.5 times its compile time, and rejects what Seal would. It may report ErrUnsupported or a backend limit for a gap it meets before a violation later in the function. Front ends whose segments may break the rules, such as raw-IR front ends fed by end users, set CheckSegments or seal the program and call Lower; Builders produce valid segments.

While the shared engine lowers a `TierOptimized` Stream, it keeps a compact,
lossless copy of the source. Instructions that do not fit the compact form
are stored in full. Validation still runs as segments arrive. If the engine
cannot finish, the compiler expands the recording before sealing and
lowering it. A late fallback therefore pays for both recording and expansion.
When the engine succeeds, `RegisterScopes` can reconstruct the source in
private storage without changing the Unit or retaining a second copy.

Segment storage may be reused after Segment returns. The compiler retains neither the Segment nor its borrowed buffers; the Finalizers list is shared with the resulting program's Codes. Errors are sticky. Unit consumes the Stream; a second call returns ErrInvalidFunction. Consult Godoc for the current Segment fields.

## Results and limits

Both tiers return a `compile.Unit` with Report, Listing and Template operations. Reports describe actual code; byte identity between tiers is not promised. RegisterScopes of a TierBaseline unit returns ErrUnsupported. When the SSA pipeline lowers a unit, managed cross-target listings require ListingSymbolic because concrete runtime gateways belong to the target process; the baseline engine's Listing is always symbolic (its gateway loads have a fixed length, so offsets still match the template) and works for any target.

Both tiers support ContextGoManaged and the same [hardening guarantees](optional-hardening-design.md), subject to target restrictions. Baseline vectors/masks use scalar legalization, except the native 128-bit pieces that the engine encodes on arm64, amd64, loong64 (LSX) and ppc64le (VSX/VMX), which stay whole across blocks, in label parameters and in Vars of `compile.Lower`'s programs (a Stream scalarizes its vectors). Hardened control flow is unsupported on riscv64/loong64; 386 lacks FMA and 128-bit C results. Both tiers return several Go-ABI result words and call Go functions of several results (docs/ir.md §1.1); on 386 only the baseline engine lays out Go's packed ABI0 words and several results, so `TierOptimized` lowers those programs with it, as it lowers checkpoints, and the SSA pipeline alone returns `ErrBackendLimit` for them. A baseline Stream rejects raw vector/mask label parameters. Frame requirements differ and must satisfy execution limits at Template/Bind.

Misuse returns ErrInvalidFunction, unsupported functionality ErrUnsupported, and resource limits ErrBackendLimit with a LimitError for numeric limits. ValidationError uses program-wide instruction coordinates. Cross-block checks complete at End, Finish, Lower or Stream.Unit as appropriate.

## Recompiling at another tier

There is no automatic tier-up or execution-state transfer. Re-run a generator with a different target, or lower the same sealed program again, then bind its Template. Manage the Codes independently. `execution.Arena.BindAll` batches bindings while preserving strict writable-to-executable transitions.
