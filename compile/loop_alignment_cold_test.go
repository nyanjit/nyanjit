package compile_test

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// The default loop alignment pads the label that a later backward branch
// targets. The rejoin label of a compiler generated out-of-line path (the
// write barrier's slow path, the split prologue's) is not a loop header:
// these tests list every construct that emits out-of-line code, without and
// with a real loop in the same function, and count the padding in the listing.

var (
	padOffsetRE = regexp.MustCompile(`^\s*[0-9a-f]{4,}:?\s+`)
	padNopRE    = regexp.MustCompile(`^(?:(?:1f 20 03 d5|00 00 00 60|13 00 00 00|00 00 40 03|90|66 90|0f 1f[0-9a-f ]*|66 2e 0f 1f[0-9a-f ]*|2e 0f 1f[0-9a-f ]*|66 66[0-9a-f ]*|66 0f 1f[0-9a-f ]*) ?)+$`)
)

// padLines counts the listing's padding runs: consecutive data lines of
// nops only (one per word on the fixed-width targets).
func padLines(listing string) int {
	n, in := 0, false
	for _, line := range strings.Split(listing, "\n") {
		text := strings.TrimSpace(padOffsetRE.ReplaceAllString(line, ""))
		pad := false
		if strings.HasPrefix(text, ".byte ") {
			bytes := strings.Join(strings.Fields(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(text, ".byte "), "0x", ""), ",", " ")), " ")
			pad = padNopRE.MatchString(bytes)
		}
		if pad && !in {
			n++
		}
		in = pad
	}
	return n
}

// coldKind is one construct with out-of-line code.
type coldKind struct {
	name string
	// add emits the construct after the prefix; av holds the running value.
	add     func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var)
	managed bool
	harden  bool
	// handler emits code after the final return (a fault handler).
	handler func(b *nyanjit.Builder, label nyanjit.Label)
	loop    bool // the construct is a loop placed after a return
}

var coldKinds = []coldKind{
	{name: "plain", add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {}},
	// The split prologue's slow path jumps back to the entry.
	{name: "split-prologue", managed: true, add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {}},
	{name: "split-prologue-hardened", managed: true, harden: true, add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {}},
	{name: "async-safe", managed: true, add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {
		b.Enter(builder.AsyncSafe)
		inner := b.Var(y)
		b.Set(inner, b.Add(b.Get(inner), x))
		b.Leave()
	}},
	{name: "division", add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {
		b.Set(av, b.Add(b.Get(av), b.DivSigned(x, y)))
	}},
	{name: "narrow-memory", add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {
		b.Store8(y, b.Load8(x))
		b.Store16(y, b.Load16(x))
	}},
	{name: "fault-handler", add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {}},
	{name: "long-branch", add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {
		// A forward conditional branch over a body past the short ranges.
		far := b.NewLabel()
		b.Branch(b.CompareImmediate(x, ir.BranchEqual, 7), far)
		for i := 0; i < 3000; i++ {
			b.Set(av, b.Add(b.Get(av), b.Const(uint64(i+1))))
		}
		b.Bind(far)
	}},
}

// coldProgram builds f(x, y): prefix adds, the construct, optionally a real
// loop (at the end, or in code after an early return), then the result.
func coldProgram(t *testing.T, k coldKind, prefix int, loop, afterReturn bool) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	x, y := b.Param(), b.Param()
	av := b.Var(x)
	kv := b.Var(b.Const(3))
	acc := x
	for i := 0; i < prefix; i++ {
		acc = b.Add(acc, b.Const(uint64(i+1)))
	}
	var handler nyanjit.Label
	if k.name == "fault-handler" {
		handler = b.NewLabel()
		v := b.Load64(x)
		b.OnFault(handler)
		acc = b.Add(acc, v)
	}
	b.Set(av, acc)
	k.add(b, x, y, av)
	if loop {
		head, done := b.NewLabel(), b.NewLabel()
		if afterReturn {
			body := b.NewLabel()
			b.Branch(b.CompareImmediate(y, ir.BranchNotEqual, 0), body)
			b.Return(b.Get(av))
			b.Bind(body)
		}
		b.Jump(head)
		b.Bind(head)
		b.Branch(b.CompareImmediate(b.Get(kv), ir.BranchEqual, 0), done)
		b.Set(av, b.Add(b.Get(av), y))
		b.Set(kv, b.Sub(b.Get(kv), b.Const(1)))
		b.Jump(head)
		b.Bind(done)
	}
	b.Return(b.Get(av))
	if k.name == "fault-handler" {
		b.Bind(handler)
		_ = b.FaultAddress()
		b.Return(b.Get(av))
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func coldFunc(k coldKind) compile.Func {
	if k.managed {
		f := asyncManaged(abi.Go)
		f.Harden = k.harden
		return f
	}
	return compile.Func{ABI: abi.C, Context: compile.ContextExternal, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
}

// coldPads lowers p at the target with the given alignment and returns the
// listing's padding line count and the listing.
func coldPads(t *testing.T, arch string, tier compile.Tier, alignment int, p *ir.SealedProgram, f compile.Func) (int, string, bool) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier, LoopAlignment: alignment})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		if errors.Is(err, compile.ErrUnsupported) || errors.Is(err, compile.ErrBackendLimit) {
			return 0, "", false
		}
		t.Fatal(err)
	}
	listing := asyncListing(t, u)
	return padLines(listing), listing, true
}

func TestLoopAlignmentColdRejoinConstructs(t *testing.T) {
	run := func(t *testing.T, tiers []compile.Tier) {
		checked := 0
		for _, k := range coldKinds {
			for _, arch := range asyncArchitectures {
				if k.harden && (arch == "riscv64" || arch == "loong64") {
					continue // hardened control flow is refused there
				}
				for _, tier := range tiers {
					name := fmt.Sprintf("%s/%s/tier%d", k.name, arch, tier)
					f := coldFunc(k)
					loopTotal, afterTotal, cells := 0, 0, 0
					for prefix := 0; prefix < 6; prefix++ {
						n, def, ok := coldPads(t, arch, tier, 0, coldProgram(t, k, prefix, false, false), f)
						if !ok {
							break
						}
						_, one, _ := coldPads(t, arch, tier, 1, coldProgram(t, k, prefix, false, false), f)
						if n != 0 || !k.harden && def != one {
							t.Errorf("%s prefix %d: loop-free function has %d padding lines, or differs from LoopAlignment 1:\n%s", name, prefix, n, def)
						}
						loops, _, _ := coldPads(t, arch, tier, 0, coldProgram(t, k, prefix, true, false), f)
						after, _, _ := coldPads(t, arch, tier, 0, coldProgram(t, k, prefix, true, true), f)
						if loops > 1 || after > 1 {
							t.Errorf("%s prefix %d: one loop got %d and %d padding lines", name, prefix, loops, after)
						}
						loopTotal += loops
						afterTotal += after
						checked++
						cells++
					}
					if cells != 0 && (loopTotal == 0 || afterTotal == 0) {
						t.Errorf("%s: real loops were never padded (%d, %d): a real back edge counted as cold", name, loopTotal, afterTotal)
					}
				}
			}
		}
		if checked == 0 {
			t.Fatal("nothing checked")
		}
	}
	t.Run("engine", func(t *testing.T) { run(t, []compile.Tier{compile.TierBaseline, compile.TierOptimized}) })
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		run(t, []compile.Tier{compile.TierOptimized})
	})
}

// edgeStubProgram builds f(x, y) whose branch edges carry swapped arguments,
// so the baseline engine lays their moves out in stubs after the body. With
// loop false every edge goes forward to a join block: no loop, whatever the
// stubs jump back over. With loop true the edge back to the loop head swaps
// its arguments: a real loop whose back edge is in a stub.
func edgeStubProgram(t *testing.T, prefix int, loop bool) *ir.SealedProgram {
	t.Helper()
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x, y := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
	for i := 0; i < prefix; i++ {
		c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(i + 1)})
		x = pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: x, B: c})
	}
	eq := func(v int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: v}
	}
	ne := func(v int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: v}
	}
	if loop {
		head, done := pb.NewBlock(ir.Scalar(64), ir.Scalar(64)), pb.NewBlock(ir.Scalar(64))
		pb.Jump(entry, head, x, y)
		a, b := pb.BlockParam(head, 0), pb.BlockParam(head, 1)
		one := pb.Append(head, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
		next := pb.Append(head, ir.Instruction{Op: ir.OpSub, Bits: 64, A: a, B: one})
		pb.Branch(head, ne(next), head, []int{b, next}, done, []int{b})
		pb.Return(done, pb.BlockParam(done, 0))
	} else {
		mid := pb.NewBlock(ir.Scalar(64), ir.Scalar(64))
		join := pb.NewBlock(ir.Scalar(64), ir.Scalar(64))
		pb.Branch(entry, eq(x), join, []int{y, x}, mid, []int{x, y})
		p, q := pb.BlockParam(mid, 0), pb.BlockParam(mid, 1)
		pb.Branch(mid, eq(q), join, []int{q, p}, join, []int{p, q})
		a, b := pb.BlockParam(join, 0), pb.BlockParam(join, 1)
		pb.Return(join, pb.Append(join, ir.Instruction{Op: ir.OpSub, Bits: 64, A: a, B: b}))
	}
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestLoopAlignmentEdgeStubs: an edge stub (code after the body that holds a
// branch edge's moves) jumps to a block placed earlier. A forward edge's
// target is not a loop header; a loop's back edge through a stub still is.
func TestLoopAlignmentEdgeStubs(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
	for _, arch := range asyncArchitectures {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			loops := 0
			for prefix := 0; prefix < 6; prefix++ {
				n, def, ok := coldPads(t, arch, tier, 0, edgeStubProgram(t, prefix, false), f)
				if !ok {
					break
				}
				_, one, _ := coldPads(t, arch, tier, 1, edgeStubProgram(t, prefix, false), f)
				if n != 0 || def != one {
					t.Errorf("%s tier %d prefix %d: forward edges have %d padding lines:\n%s", arch, tier, prefix, n, def)
				}
				l, _, _ := coldPads(t, arch, tier, 0, edgeStubProgram(t, prefix, true), f)
				if l > 1 {
					t.Errorf("%s tier %d prefix %d: one loop got %d padding lines", arch, tier, prefix, l)
				}
				loops += l
			}
			if loops == 0 {
				t.Errorf("%s tier %d: a loop whose back edge is in a stub was never padded", arch, tier)
			}
		}
	}
}
