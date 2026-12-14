# Optional IR passes

Package `opt` runs explicitly requested IR-to-IR rewrites before compilation.
The compiler runs none of these passes by default. Both compiler tiers expand
predicate subtrees node by node, including shared subtrees.

A pass implements:

```go
type Pass interface {
    Run(p *ir.SealedProgram) (*ir.Program, error)
}
```

The input is validated, immutable and borrowed. Read it through its accessors
and `Analysis`; never modify their storage. Return an independent mutable
`Program`, or `nil, nil` when nothing changes. A pass must preserve the input's
semantics. Validation checks structure and types, not semantic equivalence.

`opt.Pipeline` is an ordered slice of passes. Its `Run(in ir.Input)` seals a
clone of a mutable input, so the caller may keep using that `Program`. A sealed
input reuses its validation and analysis. Each non-nil custom pass output is
cloned and sealed before the next pass sees it. The built-in pass already
returns owned storage, so its output is sealed without another clone. The
result therefore owns its storage independently of pass state. An empty
pipeline or a sequence of unchanged results returns the same `SealedProgram`
pointer. A nil pass entry is an error, including a typed nil pointer, map,
slice, function or channel held in a `Pass` interface. A nil pipeline slice
is an empty pipeline.

Pass errors and invalid outputs identify the pass's zero-based index and Go
type. The wrapped error remains available through `errors.Is` and `errors.As`,
including `*ir.ValidationError`. An invalid initial input fails before any pass
runs. The input's expanded predicate budget applies before rewriting: a pass
cannot rescue a program that already exceeds it.

A pipeline may run concurrently when its passes may. `SharedPredicates` has no
shared mutable state and is safe for concurrent use. A custom pass that caches
mutable state must synchronize its own accesses. As with sealed programs
elsewhere, the finalizer list is shared according to the program's lifetime
contract; cloning does not duplicate ownership of external resources.

## Shared predicates

`opt.SharedPredicates{}` rewrites branches whose predicates share subtrees to
ordered decision graphs only when the comparison count drops. Comparison
variables follow first-appearance order.
The rewrite uses terminals, a unique node table and iterative, memoized Boolean
operations. A shared comparison is evaluated at most once on any path. Trees
are left alone, and the pass returns nil if no branch is reduced.

`StepsPerNode` bounds Boolean-operation work per predicate, multiplied by its
expanded node count. Zero selects 4. There is no fixed ceiling. An exhausted
trial leaves that branch unchanged; increasing the allowance can permit more
reductions, with more pass time and temporary memory. Negative allowances
permit no Boolean-operation work. Input validation's expanded-node limit
remains independent of this work allowance.

Each decision becomes a single-comparison branch. The first stays in the
original segment; later decisions use new blocks in the scope active at that
segment's end, even when it leaves scopes. Operands reach those blocks by
dominance and are listed in each branch's `Values`. Original edge arguments
appear only on edges reaching the original targets. An always-true or
always-false predicate becomes a jump with the selected edge's arguments.
Switches and return values, including `ResultParts`, are preserved. If folding
removes the only predecessor of a parameterized block, an unreachable jump
keeps that block's parameter declarations valid. The reachable branch still
becomes a jump to the selected target.

Carry and overflow comparisons retain `HasAnchor` and `Anchor`. A target can
still reuse arithmetic flags when the comparison stays in the original
segment. Moving a comparison to a later block can lose flag reuse and add
operand transfers. Code size depends on block layout, allocation and target
behavior as well as comparison count. In the SSA pipeline, values that
stay live across the new decision blocks can need more registers, larger
frames and extra transfers. Code can shrink overall while individual
programs grow several-fold, especially on 386; the baseline tier can shrink
on those same programs.

A rewritten program can exceed the stack budget, `nyanjit.Compile`'s separate
call-frame limit for `ContextNative` entries (640 bytes, or 240 on 32-bit
hosts; Go-managed frames have split prologues), or an allocation
limit where the original compiled. `Lower` accepting a program does not
establish that `nyanjit.Compile` can make it callable. An allocation limit
reports `compile.ErrBackendLimit`. Compile the original when the rewritten
program is rejected, or compare both versions and keep the original when
the rewrite is larger. The pass does not guarantee that a particular target
can compile its output or that it produces smaller code.

Run `go test ./compile -run '^$' -bench '^BenchmarkPrepare$/shared-predicates' -benchmem`
to measure the pipeline on a generated opcode dispatcher. The `pass` case
includes sealing the rewritten output. The `original` and `rewritten` cases
measure compilation alone, with both inputs prepared outside the timed loops.

## Compiling a rewritten program

Apply the pipeline after building or sealing IR, then compile its result:

```go
original, err := builder.Finish()
if err != nil {
    return err
}
program, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(original)
if err != nil {
    return err
}
spec, fn := compile.TargetSpec{}, compile.Func{ABI: abi.C}
code, err := nyanjit.Compile(program, spec, fn)
if err != nil {
    code, err = nyanjit.Compile(original, spec, fn)
    if err != nil {
        return err
    }
}
defer code.Close()
```

Import `github.com/nyanjit/nyanjit/opt` alongside `nyanjit`, `compile` and
`backend/abi`. The same sealed result may be compiled for different targets
and tiers. `compile` does not import `opt`; passes belong to the caller's
front end, rather than to `compile.Func`.
