package compile_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// stackFixture builds a raw program with two stack areas for the
// stack-address rule (docs/ir.md §4.5).
type stackFixture struct {
	r     rawIR
	bits  uint8
	entry ir.Block
	x     int
}

// sa appends the address of area. ProgramBuilder takes no stack areas, so
// it appends a marked constant that stackFixtureProgram replaces.
func (f *stackFixture) sa(b ir.Block, area int) int {
	return f.r.pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: f.bits, Imm: uint64(area), Symbol: stackFixtureMark})
}

const stackFixtureMark = "stack area address"

func (f *stackFixture) constant(b ir.Block, v uint64) int { return f.r.constant(b, f.bits, v) }

func (f *stackFixture) op(b ir.Block, code ir.Opcode, a, c int) int {
	return f.r.op(b, code, f.bits, a, c)
}

func (f *stackFixture) load(b ir.Block, address int) int { return f.r.load(b, f.bits, address) }

func (f *stackFixture) store(b ir.Block, address, value int) {
	ins := ir.Instruction{Op: ir.OpStore64, A: address, B: value}
	if f.bits == 32 {
		ins.Op, ins.Bits = ir.OpStore32, 32
	}
	f.r.pb.Append(b, ins)
}

func (f *stackFixture) call(b ir.Block, op ir.Opcode, args ...int) int {
	target := f.r.pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: f.bits, Symbol: "callee"})
	return f.r.pb.Append(b, ir.Instruction{Op: op, Args: append([]int{target}, args...)})
}

func (f *stackFixture) callGo(b ir.Block, args ...int) int { return f.call(b, ir.OpCallGo, args...) }

func (f *stackFixture) selectValue(b ir.Block, c, x, y int) int {
	return f.r.pb.Append(b, ir.Instruction{Op: ir.OpSelect, Bits: f.bits, A: c, B: x, C: y})
}

func (f *stackFixture) below(v int, n int64) *ir.PredicateExpr {
	return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: v, Immediate: n}
}

func stackFixtureProgram(t testing.TB, bits uint8, build func(f *stackFixture)) *ir.SealedProgram {
	t.Helper()
	areas := []ir.StackArea{{Bytes: 64, Align: 8}, {Bytes: 16, Align: 8}}
	if bits == 32 {
		areas[0].Align, areas[1].Align = 4, 4
	}
	return stackFixtureProgramAreas(t, bits, areas, build)
}

// stackFixtureProgramAreas is stackFixtureProgram with the given areas.
func stackFixtureProgramAreas(t testing.TB, bits uint8, areas []ir.StackArea, build func(f *stackFixture)) *ir.SealedProgram {
	t.Helper()
	f := &stackFixture{r: newRawIR(), bits: bits}
	f.entry = f.r.pb.Entry()
	f.x = f.r.pb.Param(f.entry, abi.Word{Bits: bits})
	build(f)
	sealed, err := f.r.pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	p := sealed.Clone()
	for i := range p.Instructions {
		if ins := &p.Instructions[i]; ins.Op == ir.OpConst && ins.Symbol == stackFixtureMark {
			ins.Op, ins.Symbol = ir.OpStackAddress, ""
		}
	}
	p.StackAreas = areas
	out, err := ir.SealOwned(p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type stackAddressCase struct {
	name string
	// want is the error, nil for an accepted program.
	want  error
	build func(f *stackFixture)
}

var stackAddressCases = []stackAddressCase{
	{"live across a call", compile.ErrUnsupported, func(f *stackFixture) {
		a := f.sa(f.entry, 0)
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, a))
	}},
	{"live across a call in a later block", compile.ErrUnsupported, func(f *stackFixture) {
		a := f.sa(f.entry, 0)
		next := f.r.pb.NewBlock()
		f.r.pb.Jump(f.entry, next)
		f.callGo(next, f.x)
		f.r.pb.Return(next, f.load(next, a))
	}},
	{"live around a loop", compile.ErrUnsupported, func(f *stackFixture) {
		a := f.sa(f.entry, 0)
		head, exit := f.r.pb.NewBlock(ir.Scalar(f.bits)), f.r.pb.NewBlock()
		f.r.pb.Jump(f.entry, head, f.constant(f.entry, 0))
		i := f.r.pb.BlockParam(head, 0)
		f.store(head, a, i)
		f.callGo(head, i)
		next := f.op(head, ir.OpAdd, i, f.constant(head, 1))
		f.r.pb.Branch(head, f.below(next, 4), head, []int{next}, exit, nil)
		f.r.pb.Return(exit, f.x)
	}},
	{"live through a Select", compile.ErrUnsupported, func(f *stackFixture) {
		s := f.selectValue(f.entry, f.x, f.sa(f.entry, 0), f.x)
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, s))
	}},
	{"label parameter live across a call", compile.ErrUnsupported, func(f *stackFixture) {
		next := f.r.pb.NewBlock(ir.Scalar(f.bits))
		f.r.pb.Jump(f.entry, next, f.sa(f.entry, 0))
		p := f.r.pb.BlockParam(next, 0)
		f.callGo(next, f.x)
		f.r.pb.Return(next, f.load(next, p))
	}},
	{"stored as a value", compile.ErrUnsupported, func(f *stackFixture) {
		f.store(f.entry, f.x, f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.x)
	}},
	{"Var initial value", compile.ErrUnsupported, func(f *stackFixture) {
		v := f.r.pb.Var(f.entry, ir.Scalar(f.bits), f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpGet, Variable: v, Bits: f.bits}))
	}},
	{"set in a Var", compile.ErrUnsupported, func(f *stackFixture) {
		v := f.r.pb.Var(f.entry, ir.Scalar(f.bits), f.x)
		f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpSet, Variable: v, Bits: f.bits, A: f.sa(f.entry, 1)})
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.x)
	}},
	{"passed to a Go call", compile.ErrUnsupported, func(f *stackFixture) {
		f.callGo(f.entry, f.sa(f.entry, 0))
		f.r.pb.Return(f.entry, f.x)
	}},
	{"the target of a C call", compile.ErrUnsupported, func(f *stackFixture) {
		f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpCallC, Args: []int{f.sa(f.entry, 0), f.x}})
		f.r.pb.Return(f.entry, f.x)
	}},
	{"a narrow argument of a C call", compile.ErrUnsupported, func(f *stackFixture) {
		narrow := f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: f.bits / 2, A: f.sa(f.entry, 0)})
		f.call(f.entry, ir.OpCallC, narrow)
		f.r.pb.Return(f.entry, f.x)
	}},
	{"passed to a C call and live after it", compile.ErrUnsupported, func(f *stackFixture) {
		a := f.sa(f.entry, 0)
		f.call(f.entry, ir.OpCallC, a)
		f.r.pb.Return(f.entry, f.load(f.entry, a))
	}},
	{"passed to a system call", compile.ErrUnsupported, func(f *stackFixture) {
		f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpSyscall, Args: []int{f.constant(f.entry, 39), f.sa(f.entry, 0)}})
		f.r.pb.Return(f.entry, f.x)
	}},
	{"returned", compile.ErrUnsupported, func(f *stackFixture) {
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 8)))
	}},
	{"maybe-stack minus stack across a call", compile.ErrUnsupported, func(f *stackFixture) {
		m := f.selectValue(f.entry, f.x, f.sa(f.entry, 0), f.x)
		d := f.op(f.entry, ir.OpSub, m, f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), d)))
	}},
	{"stack minus heap across a call", compile.ErrUnsupported, func(f *stackFixture) {
		d := f.op(f.entry, ir.OpSub, f.sa(f.entry, 0), f.x)
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, f.op(f.entry, ir.OpAdd, f.x, d)))
	}},
	{"heap minus stack across a call", compile.ErrUnsupported, func(f *stackFixture) {
		d := f.op(f.entry, ir.OpSub, f.x, f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, f.op(f.entry, ir.OpSub, f.sa(f.entry, 0), d)))
	}},
	{"product across a call", compile.ErrUnsupported, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpMul, f.sa(f.entry, 0), f.constant(f.entry, 2))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpCompare, Bits: f.bits, A: m, B: f.x, Imm: uint64(ir.BranchEqual)}))
	}},
	{"bit 4 of the address across a call", compile.ErrUnsupported, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpAnd, f.sa(f.entry, 0), f.constant(f.entry, 0x10))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAdd, m, f.x))
	}},
	{"address rounded down across a call", compile.ErrUnsupported, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpAnd, f.constant(f.entry, ^uint64(15)&(uint64(1)<<f.bits-1)), f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, m))
	}},
	{"maybe-stack alignment bits across a call", compile.ErrUnsupported, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpAnd, f.selectValue(f.entry, f.x, f.sa(f.entry, 0), f.x), f.constant(f.entry, 7))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAdd, m, f.x))
	}},
	{"alignment bits returned", nil, func(f *stackFixture) {
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAnd, f.sa(f.entry, 1), f.constant(f.entry, 15)))
	}},
	{"alignment bits across a call", nil, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpAnd, f.constant(f.entry, 7), f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 3)))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAdd, m, f.load(f.entry, f.sa(f.entry, 0))))
	}},
	{"address rounded to 64 live across a call", compile.ErrUnsupported, func(f *stackFixture) {
		r := f.op(f.entry, ir.OpAnd, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 63)), f.constant(f.entry, ^uint64(63)&(uint64(1)<<f.bits-1)))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, r))
	}},
	{"address rounded to 32 returned", compile.ErrUnsupported, func(f *stackFixture) {
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAnd, f.constant(f.entry, ^uint64(31)&(uint64(1)<<f.bits-1)), f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 31))))
	}},
	{"low bits of an address rounded to 4096 across a call", compile.ErrUnsupported, func(f *stackFixture) {
		// A move may change bit 11 of the address, so rounding to 4096
		// does not keep the position.
		r := f.op(f.entry, ir.OpAnd, f.sa(f.entry, 0), f.constant(f.entry, ^uint64(4095)&(uint64(1)<<f.bits-1)))
		low := f.op(f.entry, ir.OpAnd, r, f.constant(f.entry, 15))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, low)
	}},
	{"stored by StorePointer", compile.ErrInvalidFunction, func(f *stackFixture) {
		f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpStorePointer, A: f.sa(f.entry, 0), B: f.r.constant(f.entry, 64, 0)})
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.x)
	}},

	{"recomputed after the call", nil, func(f *stackFixture) {
		f.store(f.entry, f.sa(f.entry, 0), f.x)
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, f.sa(f.entry, 0)))
	}},
	{"compared before the call", nil, func(f *stackFixture) {
		c := f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpCompare, Bits: f.bits, A: f.sa(f.entry, 0), B: f.x, Imm: uint64(ir.BranchBelow)})
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, c)
	}},
	{"stack minus stack across a call", nil, func(f *stackFixture) {
		d := f.op(f.entry, ir.OpSub, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 24)), f.sa(f.entry, 0))
		e := f.op(f.entry, ir.OpSub, f.sa(f.entry, 1), f.sa(f.entry, 0))
		f.callGo(f.entry, f.x)
		f.store(f.entry, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), e), f.x)
		f.r.pb.Return(f.entry, f.load(f.entry, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), d)))
	}},
	{"label parameter used before the call", nil, func(f *stackFixture) {
		next := f.r.pb.NewBlock(ir.Scalar(f.bits))
		f.r.pb.Jump(f.entry, next, f.sa(f.entry, 0))
		v := f.load(next, f.r.pb.BlockParam(next, 0))
		f.callGo(next, v)
		f.r.pb.Return(next, v)
	}},
	{"pointer loop before the call", nil, func(f *stackFixture) {
		head, exit := f.r.pb.NewBlock(ir.Scalar(f.bits)), f.r.pb.NewBlock()
		f.r.pb.Jump(f.entry, head, f.sa(f.entry, 0))
		p := f.r.pb.BlockParam(head, 0)
		f.store(head, p, f.x)
		next := f.op(head, ir.OpAdd, p, f.constant(head, uint64(f.bits/8)))
		end := f.op(head, ir.OpAdd, f.sa(head, 0), f.constant(head, 64))
		f.r.pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchBelow, Value: next, Other: end, WithValue: true}, head, []int{next}, exit, nil)
		f.callGo(exit, f.x)
		f.r.pb.Return(exit, f.load(exit, f.op(exit, ir.OpAdd, f.sa(exit, 0), f.constant(exit, 8))))
	}},
	{"passed to a C call", nil, func(f *stackFixture) {
		f.call(f.entry, ir.OpCallC, f.sa(f.entry, 0))
		f.r.pb.Return(f.entry, f.x)
	}},
	{"passed to C calls with clean and maybe arguments", nil, func(f *stackFixture) {
		m := f.selectValue(f.entry, f.x, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 1), f.constant(f.entry, 8)), f.x)
		r := f.call(f.entry, ir.OpCallC, f.x, m, f.op(f.entry, ir.OpSub, f.sa(f.entry, 1), f.sa(f.entry, 0)))
		// r is 64 bits: two words on 386.
		f.call(f.entry, ir.OpCallC, f.sa(f.entry, 1), r, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 64)))
		f.r.pb.Return(f.entry, f.load(f.entry, f.sa(f.entry, 1)))
	}},
	{"rounded address recomputed after the call, its low bits returned", nil, func(f *stackFixture) {
		round := func() int {
			return f.op(f.entry, ir.OpAnd, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 0), f.constant(f.entry, 31)), f.constant(f.entry, ^uint64(31)&(uint64(1)<<f.bits-1)))
		}
		f.store(f.entry, round(), f.x)
		f.callGo(f.entry, f.x)
		r := round()
		f.store(f.entry, r, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAnd, r, f.constant(f.entry, 15)))
	}},
	{"low bits of a rounded address across a call", nil, func(f *stackFixture) {
		r := f.op(f.entry, ir.OpAnd, f.constant(f.entry, ^uint64(1023)&(uint64(1)<<f.bits-1)), f.sa(f.entry, 1))
		low := f.op(f.entry, ir.OpAnd, r, f.constant(f.entry, 15))
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, f.op(f.entry, ir.OpAdd, low, f.x))
	}},
	{"product used before the call", nil, func(f *stackFixture) {
		m := f.op(f.entry, ir.OpMul, f.sa(f.entry, 0), f.constant(f.entry, 2))
		c := f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpCompare, Bits: f.bits, A: m, B: f.x, Imm: uint64(ir.BranchEqual)})
		f.callGo(f.entry, f.x)
		f.r.pb.Return(f.entry, c)
	}},
}

func stackManagedFunc() compile.Func {
	return compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
}

// stackPipelines are the lowering paths the stack-address rule must hold
// on: the baseline engine at both tiers, and the SSA pipeline.
var stackPipelines = []struct {
	name string
	tier compile.Tier
	ssa  bool
}{{"baseline", compile.TierBaseline, false}, {"optimized", compile.TierOptimized, false}, {"ssa", compile.TierOptimized, true}}

func checkStackAddressError(t *testing.T, name string, err, want error) {
	t.Helper()
	switch {
	case want == nil && err != nil:
		t.Errorf("%s: %v", name, err)
	case want != nil && (!errors.Is(err, want) || !strings.Contains(fmt.Sprint(err), "stack address")):
		t.Errorf("%s: %v, want %v", name, err, want)
	case want == compile.ErrUnsupported && (strings.Contains(err.Error(), execution.ErrUnsupported.Error()) || !strings.HasSuffix(err.Error(), ": nyanjit: unsupported")):
		// ErrUnsupported's own text speaks of native execution.
		t.Errorf("%s: %q reads as a host refusal", name, err)
	}
}

// In a Go-managed function that calls, every rejected use of a stack
// address returns its error, and every accepted one lowers, on every target
// and lowering path.
func TestStackAddressRule(t *testing.T) {
	run := func(t *testing.T, ssa bool) {
		for _, arch := range stackArchitectures {
			for _, c := range stackAddressCases {
				p := stackFixtureProgram(t, pointerBits(arch), c.build)
				for _, pipeline := range stackPipelines {
					if pipeline.ssa != ssa {
						continue
					}
					_, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: pipeline.tier}, stackManagedFunc())
					checkStackAddressError(t, fmt.Sprintf("%s/%s/%s", c.name, arch, pipeline.name), err, c.want)
				}
			}
		}
	}
	run(t, false)
	compile.WithSSAPipeline(t)
	run(t, true)
}

// Without calls, a Go-managed function, and a function in any other context,
// keeps the old rules, except that StorePointer never takes a stack address
// and a Go-managed function never returns one.
func TestStackAddressRuleWithoutManagedCalls(t *testing.T) {
	// managedReturns are the cases a Go-managed leaf rejects and the other
	// contexts lower.
	managedReturns := map[string]bool{"returned": true, "returned through a Select": true}
	leaf := []stackAddressCase{
		{"returned", nil, func(f *stackFixture) { f.r.pb.Return(f.entry, f.sa(f.entry, 0)) }},
		{"returned through a Select", nil, func(f *stackFixture) {
			f.r.pb.Return(f.entry, f.selectValue(f.entry, f.x, f.op(f.entry, ir.OpAdd, f.sa(f.entry, 1), f.constant(f.entry, 8)), f.x))
		}},
		{"stored", nil, func(f *stackFixture) {
			f.store(f.entry, f.x, f.sa(f.entry, 0))
			f.r.pb.Return(f.entry, f.x)
		}},
		{"StorePointer address", compile.ErrInvalidFunction, func(f *stackFixture) {
			f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpStorePointer, A: f.sa(f.entry, 0), B: f.x})
			f.r.pb.Return(f.entry, f.x)
		}},
		{"StorePointer value", compile.ErrInvalidFunction, func(f *stackFixture) {
			f.r.pb.Append(f.entry, ir.Instruction{Op: ir.OpStorePointer, A: f.x, B: f.op(f.entry, ir.OpAdd, f.sa(f.entry, 1), f.constant(f.entry, 8))})
			f.r.pb.Return(f.entry, f.x)
		}},
		{"StorePointer through a label parameter", compile.ErrInvalidFunction, func(f *stackFixture) {
			next := f.r.pb.NewBlock(ir.Scalar(f.bits))
			f.r.pb.Jump(f.entry, next, f.selectValue(f.entry, f.x, f.sa(f.entry, 0), f.x))
			f.r.pb.Append(next, ir.Instruction{Op: ir.OpStorePointer, A: f.x, B: f.r.pb.BlockParam(next, 0)})
			f.r.pb.Return(next, f.x)
		}},
	}
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}
	funcs := map[string]compile.Func{
		"managed leaf": stackManagedFunc(),
		"native":       {ABI: abi.Go, Stack: stack},
		"foreign":      {ABI: abi.C, Context: compile.ContextForeign, Stack: stack},
	}
	run := func(t *testing.T, ssa bool) {
		for _, arch := range []string{"amd64", "arm64"} {
			for _, c := range leaf {
				p := stackFixtureProgram(t, 64, c.build)
				for name, f := range funcs {
					for _, pipeline := range stackPipelines {
						if pipeline.ssa != ssa {
							continue
						}
						_, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: pipeline.tier}, f)
						want := c.want
						if managedReturns[c.name] && name == "managed leaf" {
							want = compile.ErrUnsupported
						}
						checkStackAddressError(t, fmt.Sprintf("%s/%s/%s/%s", c.name, name, arch, pipeline.name), err, want)
					}
				}
			}
		}
	}
	run(t, false)
	compile.WithSSAPipeline(t)
	run(t, true)
}

// Builder programs: Data.Index passes a stack area's base to its in-bounds
// block, a call later lowers, and a fresh Index after it reads the area;
// a stack address exported from a scope is rejected.
func TestStackAddressRuleBuilder(t *testing.T) {
	if builder.NativeBits != 64 {
		t.Skip("cross-target fixture uses 64-bit builder addresses")
	}
	indexed := finished(t, func(b *nyanjit.Builder) {
		x := b.Param()
		area := nyanjit.StackData[[4]uint64](b)
		oob := b.NewLabel()
		area.Index(b.And(x, b.Const(3)), oob).Store(x)
		r := b.CallC(b.Symbol("callee"), x)
		b.Return(b.Add(r, area.Index(b.ConstNative(1), oob).Load()))
		b.Bind(oob)
		b.Return(b.Const(0))
	})
	exported := finished(t, func(b *nyanjit.Builder) {
		x := b.Param()
		area := nyanjit.StackData[uint64](b)
		b.Enter()
		a := area.Addr()
		b.Leave(a)
		b.Store64(a, x)
		b.Return(b.CallGo(b.Symbol("callee"), x))
	})
	run := func(t *testing.T, ssa bool) {
		for _, arch := range []string{"amd64", "arm64", "riscv64", "ppc64le", "loong64"} {
			for _, pipeline := range stackPipelines {
				if pipeline.ssa != ssa {
					continue
				}
				spec := compile.TargetSpec{Architecture: arch, Tier: pipeline.tier}
				_, err := lowerUnit(indexed, spec, stackManagedFunc())
				checkStackAddressError(t, "Index/"+arch+"/"+pipeline.name, err, nil)
				_, err = lowerUnit(exported, spec, stackManagedFunc())
				checkStackAddressError(t, "export/"+arch+"/"+pipeline.name, err, compile.ErrUnsupported)
			}
		}
	}
	run(t, false)
	compile.WithSSAPipeline(t)
	run(t, true)
}
