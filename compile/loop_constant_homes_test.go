package compile

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/cryptotest"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// homeLoopShape places calls in homeLoopProgram's loop; the flags below
// vary the program around it.
type homeLoopShape int

const (
	homeLoopPlain      homeLoopShape = iota // no call
	homeLoopRareCall                        // a call on one arm of a branch in the body
	homeLoopYield                           // a call in a latch of its own, as wao's poll
	homeLoopHotCall                         // a call on every iteration
	homeLoopBothCalls                       // calls on both arms of a branch
	homeLoopHeaderCall                      // a call in the loop header

	// homeLoopAfterLoop puts a loop without calls before the shape's loop,
	// so the program has a cycle without calls and builds the graph.
	homeLoopAfterLoop homeLoopShape = 1 << 4
	// homeLoopGoCalls makes the calls Go calls, which clobber every V
	// register.
	homeLoopGoCalls homeLoopShape = 1 << 5
	// homeLoopThenLoop exits the loop straight into a second loop with other
	// constants, so one edge leaves a loop's homes and writes another's.
	homeLoopThenLoop homeLoopShape = 1 << 6
)

var homeLoopShapes = []struct {
	name    string
	shape   homeLoopShape
	install bool // the call gate admits the loop
	graph   bool // the program has a cycle without calls
}{
	{"plain", homeLoopPlain, true, true},
	{"rare-call", homeLoopRareCall, true, true},
	{"yield", homeLoopYield, true, true},
	{"hot-call", homeLoopHotCall, false, false},
	{"both-calls", homeLoopBothCalls, false, false},
	{"header-call", homeLoopHeaderCall, false, false},
	{"hot-call-after", homeLoopHotCall | homeLoopAfterLoop, false, true},
	{"both-calls-after", homeLoopBothCalls | homeLoopAfterLoop, false, true},
	{"header-call-after", homeLoopHeaderCall | homeLoopAfterLoop, false, true},
	{"rare-go-call", homeLoopRareCall | homeLoopGoCalls, true, true},
	{"yield-go", homeLoopYield | homeLoopGoCalls, true, true},
	{"plain-then-loop", homeLoopPlain | homeLoopThenLoop, true, true},
	{"rare-call-then-loop", homeLoopRareCall | homeLoopThenLoop, true, true},
}

// homeLoopProgram computes x = (x + 1) * 0.5 + 2 in a loop that counts its
// parameter down, with the FP constants at bits wide, and calls callee with
// the counter where shape says.
func homeLoopProgram(t *testing.T, shape homeLoopShape, bits uint8, callee uint64) *ir.Program {
	b := builder.NewBuilder()
	n := must(b.Param())
	target := must(b.ConstBits(builder.NativeBits, callee))
	constant := func(v float64) builder.Value {
		if bits == 32 {
			return must(b.Float32(float32(v)))
		}
		return must(b.Float64(v))
	}
	x, k, acc := must(b.Var(constant(1))), must(b.Var(n)), must(b.Var(must(b.Const(0))))
	goCalls, thenLoop := shape&homeLoopGoCalls != 0, shape&homeLoopThenLoop != 0
	shape &^= homeLoopGoCalls | homeLoopThenLoop
	call := func() {
		callee := b.CallC
		if goCalls {
			callee = b.CallGo
		}
		mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(callee(target, must(b.Get(k))))))))
	}
	var j builder.Var
	if thenLoop {
		j = must(b.Var(n))
	}
	sometimes := func() builder.Predicate {
		return must(b.CompareImmediate(must(b.And(must(b.Get(k)), must(b.Const(3)))), ir.BranchNotEqual, 0))
	}
	if shape&homeLoopAfterLoop != 0 {
		shape &^= homeLoopAfterLoop
		j := must(b.Var(n))
		pre, out := b.NewLabel(), b.NewLabel()
		mustDo(b.Jump(pre))
		mustDo(b.Bind(pre))
		mustDo(b.Branch(must(b.IsZero(must(b.Get(j)))), out))
		mustDo(b.Set(j, must(b.Sub(must(b.Get(j)), must(b.Const(1))))))
		mustDo(b.Jump(pre))
		mustDo(b.Bind(out))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	mustDo(b.Jump(loop))
	mustDo(b.Bind(loop))
	if shape == homeLoopHeaderCall {
		call()
	}
	mustDo(b.Branch(must(b.IsZero(must(b.Get(k)))), done))
	v := must(b.FAdd(must(b.Get(x)), constant(1)))
	v = must(b.FMul(v, constant(0.5)))
	mustDo(b.Set(x, must(b.FAdd(v, constant(2)))))
	switch shape {
	case homeLoopHotCall:
		call()
	case homeLoopRareCall, homeLoopBothCalls:
		other, join := b.NewLabel(), b.NewLabel()
		mustDo(b.Branch(sometimes(), other))
		call()
		mustDo(b.Jump(join))
		mustDo(b.Bind(other))
		if shape == homeLoopBothCalls {
			call()
		}
		mustDo(b.Bind(join))
	}
	mustDo(b.Set(k, must(b.Sub(must(b.Get(k)), must(b.Const(1))))))
	if shape == homeLoopYield {
		mustDo(b.Branch(sometimes(), loop))
		call()
	}
	mustDo(b.Jump(loop))
	mustDo(b.Bind(done))
	if thenLoop {
		// done heads the second loop; the first one's exit branch enters it.
		out := b.NewLabel()
		mustDo(b.Branch(must(b.IsZero(must(b.Get(j)))), out))
		mustDo(b.Set(x, must(b.FAdd(must(b.FMul(must(b.Get(x)), constant(0.25))), constant(3)))))
		mustDo(b.Set(j, must(b.Sub(must(b.Get(j)), must(b.Const(1))))))
		mustDo(b.Jump(done))
		mustDo(b.Bind(out))
	}
	scaled := must(b.FMul(must(b.Get(x)), constant(1<<20)))
	mustDo(b.Return(must(b.Xor(must(b.FToSigned(scaled, 64)), must(b.Get(acc))))))
	return codegenFinish(t, b)
}

// homeLoopFunc is the Func homeLoopProgram(shape) lowers with: Go calls
// need the Go ABI.
func homeLoopFunc(shape homeLoopShape, harden bool) Func {
	f := Func{ABI: abi.C, Context: ContextExternal, Harden: harden, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
	if shape&homeLoopGoCalls != 0 {
		f.ABI = abi.Go
	}
	return f
}

// homeListings lowers p with and without constant homes. Hardening blinds
// constants with random keys, so hardened lowerings start from the same
// random stream.
func homeListings(t *testing.T, p ir.Input, spec TargetSpec, f Func) (with, without string) {
	t.Helper()
	lower := func() string {
		if f.Harden {
			cryptotest.SetGlobalRandom(t, 1)
		}
		listing, err := lowerListing(p, spec, f)
		if err != nil {
			t.Fatal(err)
		}
		return listing
	}
	with = lower()
	old := loopHomesOn
	loopHomesOn = false
	defer func() { loopHomesOn = old }()
	return with, lower()
}

var (
	arm64ListingRow = regexp.MustCompile(`^([0-9a-f]+)\s+(\S+)\s*(.*)$`)
	arm64BranchTo   = regexp.MustCompile(`[ ,]0x([0-9a-f]+)$`)
	// An FP constant materialization: FMOV #imm8, MOVI or a literal load.
	arm64FPConstant  = regexp.MustCompile(`^(fmov [DS]\d+, #|movi V\d+\.|ldr [DS]\d+, 0x[0-9a-f]+ # literal)`)
	arm64StackReload = regexp.MustCompile(`^ldu?r [XWDSQ]\d+, \[SP`)
)

// arm64LoopRows returns the rows of the listing's loops: each backward
// branch spans the rows from its target to itself.
func arm64LoopRows(listing string) []string {
	type row struct {
		pc   uint64
		text string
	}
	var rows []row
	for _, line := range strings.Split(listing, "\n") {
		m := arm64ListingRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || m[2] == ".byte" {
			continue
		}
		pc, err := strconv.ParseUint(m[1], 16, 64)
		if err != nil {
			continue
		}
		rows = append(rows, row{pc, strings.TrimSpace(m[2] + " " + m[3])})
	}
	in := make([]bool, len(rows))
	for i, r := range rows {
		if !strings.HasPrefix(r.text, "b") && !strings.HasPrefix(r.text, "cb") && !strings.HasPrefix(r.text, "tb") {
			continue
		}
		m := arm64BranchTo.FindStringSubmatch(r.text)
		if m == nil {
			continue
		}
		to, _ := strconv.ParseUint(m[1], 16, 64)
		for j := range rows[:i+1] {
			if rows[j].pc >= to && to <= r.pc {
				in[j] = true
			}
		}
	}
	var out []string
	for i, r := range rows {
		if in[i] {
			out = append(out, r.text)
		}
	}
	return out
}

// loopConstantRebuilds counts the FP constant materializations in the
// listing's loops, and those that directly follow a call.
func loopConstantRebuilds(listing string) (all, afterCall int) {
	rows := arm64LoopRows(listing)
	for i, text := range rows {
		if !arm64FPConstant.MatchString(text) {
			continue
		}
		all++
		// Skip the other rebuilds and the reloads of values the call spilled.
		j := i - 1
		for j >= 0 && (arm64FPConstant.MatchString(rows[j]) || arm64StackReload.MatchString(rows[j])) {
			j--
		}
		if j >= 0 && strings.HasPrefix(rows[j], "blr ") {
			afterCall++
		}
	}
	return all, afterCall
}

// TestLoopConstantHomesInstalled checks the code constant homes give each
// admitted loop: no FP constant is rebuilt in the loop except right after a
// call, where all three are. Without homes every iteration rebuilds them.
func TestLoopConstantHomesInstalled(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's loop constant homes
	spec := TargetSpec{Architecture: "arm64", Tier: TierOptimized}
	for _, c := range homeLoopShapes {
		// The edge into a second loop is laid out inside the first, so its
		// writes would count as rebuilds here; the other tests lower it.
		if !c.install || c.shape&homeLoopThenLoop != 0 {
			continue
		}
		for _, bits := range []uint8{32, 64} {
			p := homeLoopProgram(t, c.shape, bits, 0x1000)
			with, without := homeListings(t, p, spec, homeLoopFunc(c.shape, false))
			name := c.name + "/" + strconv.Itoa(int(bits))
			if n, _ := loopConstantRebuilds(without); n < 3 {
				t.Fatalf("%s: without homes the loop rebuilds %d constants, want at least 3:\n%s", name, n, without)
			}
			all, afterCall := loopConstantRebuilds(with)
			calls := strings.Count(strings.Join(arm64LoopRows(with), "\n"), "blr ")
			if all != afterCall || afterCall != 3*calls {
				t.Errorf("%s: loop rebuilds %d constants, %d after its %d calls; want 3 after each call and none elsewhere:\n%s", name, all, afterCall, calls, with)
			}
		}
	}
	// The six-instruction body of the plain binary64 loop.
	with, _ := homeListings(t, homeLoopProgram(t, homeLoopPlain, 64, 0x1000), spec, homeLoopFunc(homeLoopPlain, false))
	if rows := arm64LoopRows(with); len(rows) != 6 {
		t.Errorf("plain binary64 loop has %d rows, want 6:\n%s", len(rows), with)
	}
}

// TestLoopConstantHomesScope checks that constant homes change nothing
// outside their scope: loops whose every iteration calls, hardened code, the
// baseline tier and the other targets.
func TestLoopConstantHomesScope(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's loop constant homes
	arm64 := TargetSpec{Architecture: "arm64", Tier: TierOptimized}
	type config struct {
		name string
		spec TargetSpec
		f    Func
	}
	for _, c := range homeLoopShapes {
		f := homeLoopFunc(c.shape, false)
		configs := []config{
			{"arm64/hardened", arm64, homeLoopFunc(c.shape, true)},
			{"arm64/baseline", TargetSpec{Architecture: "arm64", Tier: TierBaseline}, f},
		}
		for _, arch := range []string{"amd64", "386", "riscv64", "ppc64le", "loong64"} {
			configs = append(configs, config{arch, TargetSpec{Architecture: arch, Tier: TierOptimized}, f})
		}
		for _, bits := range []uint8{32, 64} {
			p := homeLoopProgram(t, c.shape, bits, 0x1000)
			name := c.name + "/" + strconv.Itoa(int(bits))
			with, without := homeListings(t, p, arm64, f)
			if (with != without) != c.install {
				t.Errorf("%s: arm64 listing changed %v, want %v:\n%s", name, with != without, c.install, with)
			}
			for _, config := range configs {
				with, without := homeListings(t, p, config.spec, config.f)
				if with != without {
					t.Errorf("%s %s: listing changed:\n%s\nwithout homes:\n%s", name, config.name, with, without)
				}
			}
		}
	}
}

// TestDirectFPReports checks that arm64DirectFPWrite's shortcut reports the
// same FP clobbers, in the same order, as FloatWrites on whole functions.
func TestDirectFPReports(t *testing.T) {
	spec := TargetSpec{Architecture: "arm64", Tier: TierOptimized}
	compared := 0
	for _, c := range homeLoopShapes {
		for _, bits := range []uint8{32, 64} {
			p := homeLoopProgram(t, c.shape, bits, 0x1000)
			for _, f := range []Func{homeLoopFunc(c.shape, false), homeLoopFunc(c.shape, true)} {
				direct, err := lowerReport(p, spec, f)
				if err != nil {
					t.Fatal(err)
				}
				directFPReports = false
				general, err := lowerReport(p, spec, f)
				directFPReports = true
				if err != nil {
					t.Fatal(err)
				}
				d, g := direct.ClobberedFPRegisters(), general.ClobberedFPRegisters()
				if len(g) == 0 || !slices.Equal(d, g) {
					t.Errorf("%s/%d: direct FP report %v, FloatWrites %v", c.name, bits, d, g)
				}
				compared++
			}
		}
	}
	if compared != 2*2*len(homeLoopShapes) {
		t.Fatalf("compared %d reports", compared)
	}
}

// TestLoopConstantHomesRejectEarly checks the order of the screens: a
// program with no FP constant operand builds no graph, and a loop the call
// gate rejects never reaches use classification.
func TestLoopConstantHomesRejectEarly(t *testing.T) {
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	plan := func(p *ir.Program, shape homeLoopShape) (graph, classified bool, blocks int) {
		options := target.options(homeLoopFunc(shape, false))
		b, err := inputForLowering(p, true, options)
		if err != nil {
			t.Fatal(err)
		}
		g := loopHomeGraph(b, options)
		if g == nil {
			return false, false, 0
		}
		defer g.release()
		g.scratch.loopHomes.uses = g.scratch.loopHomes.uses[:0]
		blockOf := make([]int, len(b.control.Labels))
		block := 0
		for _, step := range b.control.Steps {
			if step.IsLabel {
				blockOf[step.Label] = block
			} else {
				block++
			}
		}
		for _, homes := range g.loopHomePlan(b, floatRegisters("arm64"), blockOf) {
			if homes != nil {
				blocks++
			}
		}
		return true, len(g.scratch.loopHomes.uses) != 0, blocks
	}
	if graph, _, _ := plan(codegenSum(t, 64, false), homeLoopPlain); graph {
		t.Error("an integer loop built a graph for constant homes")
	}
	for _, c := range homeLoopShapes {
		graph, classified, blocks := plan(homeLoopProgram(t, c.shape, 64, 0x1000), c.shape)
		if graph != c.graph || classified != c.install || (blocks != 0) != c.install {
			t.Errorf("%s: graph %v, uses classified %v, %d blocks with homes; want graph %v, classification and homes %v", c.name, graph, classified, blocks, c.graph, c.install)
		}
	}
}

// TestLoopConstantHomesBudget checks the register budget of design step 7
// on a loop with more constants than registers: with free registers left
// after the label homes, the loop takes min(free-4, free-peak-2) homes.
func TestLoopConstantHomesBudget(t *testing.T) {
	b := builder.NewBuilder()
	n := must(b.Param())
	x, k := must(b.Var(must(b.Float64(1)))), must(b.Var(n))
	loop, done := b.NewLabel(), b.NewLabel()
	mustDo(b.Jump(loop))
	mustDo(b.Bind(loop))
	mustDo(b.Branch(must(b.IsZero(must(b.Get(k)))), done))
	v := must(b.Get(x))
	for i := range 40 {
		v = must(b.FMul(v, must(b.Float64(1+float64(i)/64))))
	}
	mustDo(b.Set(x, v))
	mustDo(b.Set(k, must(b.Sub(must(b.Get(k)), must(b.Const(1))))))
	mustDo(b.Jump(loop))
	mustDo(b.Bind(done))
	mustDo(b.Return(must(b.FToSigned(must(b.Get(x)), 64))))
	p := codegenFinish(t, b)

	options := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized}).options(homeLoopFunc(homeLoopPlain, false))
	input, err := inputForLowering(p, true, options)
	if err != nil {
		t.Fatal(err)
	}
	g := loopHomeGraph(input, options)
	if g == nil {
		t.Fatal("no graph")
	}
	defer g.release()
	blockOf := make([]int, len(input.control.Labels))
	block := 0
	for _, step := range input.control.Steps {
		if step.IsLabel {
			blockOf[step.Label] = block
		} else {
			block++
		}
	}
	fpBank := floatRegisters("arm64")
	var homes *loopConstantHomes
	for _, h := range g.loopHomePlan(input, fpBank, blockOf) {
		if h != nil {
			homes = h
		}
	}
	if len(g.headers) != 1 || homes == nil {
		t.Fatalf("%d loops, homes %v", len(g.headers), homes)
	}
	row := g.scratch.loopHomes.budgets[g.headers[0]]
	free := len(fpBank) - row.labels
	if want := min(free-4, free-row.peak-2); want <= 0 || want >= 40 || len(homes.homes) != want {
		t.Errorf("%d homes; want %d of %d FP registers, %d label homes, peak %d", len(homes.homes), want, len(fpBank), row.labels, row.peak)
	}
}

// loopToLoopProgram runs loop A, x = x*0.5 + 2, then loop B, x = x*0.25 + 3.
// A's exit edge enters B directly and passes label arguments, so it writes
// B's constant homes into registers A reserves.
func loopToLoopProgram(t *testing.T) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	n, x := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	a, b := pb.NewBlock(ir.Scalar(64), ir.Scalar(64)), pb.NewBlock(ir.Scalar(64), ir.Scalar(64))
	bodyA, bodyB, exit := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
	loop := func(header, body ir.Block, scale, offset float64) (counter, value int) {
		counter, value = pb.BlockParam(header, 0), pb.BlockParam(header, 1)
		c := func(v float64) int {
			return pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: math.Float64bits(v)})
		}
		scaled := pb.Append(body, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: value, B: c(scale)})
		next := pb.Append(body, ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: scaled, B: c(offset)})
		one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
		pb.Jump(body, header, pb.Append(body, ir.Instruction{Op: ir.OpSub, Bits: 64, A: counter, B: one}), next)
		return counter, value
	}
	zero := func(v int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: v}
	}
	pb.Jump(e, a, n, x)
	i, av := loop(a, bodyA, 0.5, 2)
	pb.Branch(a, zero(i), b, []int{n, av}, bodyA, nil)
	j, bv := loop(b, bodyB, 0.25, 3)
	pb.Branch(b, zero(j), exit, nil, bodyB, nil)
	pb.Return(exit, bv)
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestLoopConstantHomesLoopToLoop lowers loopToLoopProgram, where both loops
// get homes. With the allocation checker on, the check of A's exit edge must
// accept B's home writes there.
func TestLoopConstantHomesLoopToLoop(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's loop constant homes
	with, without := homeListings(t, loopToLoopProgram(t), TargetSpec{Architecture: "arm64", Tier: TierOptimized}, homeLoopFunc(homeLoopPlain, false))
	if with == without || strings.Count(with, "fmov D29, #") != 2 {
		t.Errorf("both loops should hold a home in D29:\n%s", with)
	}
}

// TestCallFreeCycleLimits checks callFreeCycle's bit-set bounds on a chain
// of blocks, which has no cycle: within 64 blocks and 256 labels it says so,
// and past either bound it passes the program on to the graph.
func TestCallFreeCycleLimits(t *testing.T) {
	chain := func(blocks, labels int) *loweringInput {
		c := &ir.Control{Labels: make([]bool, labels)}
		for i := range c.Labels {
			c.Labels[i] = true
		}
		label := 0
		for n := range blocks {
			c.Steps = append(c.Steps, ir.ControlStep{IsLabel: true, Label: label})
			label++
			for ; n == 0 && label <= labels-blocks; label++ {
				c.Steps = append(c.Steps, ir.ControlStep{IsLabel: true, Label: label})
			}
			step := ir.ControlStep{Term: ir.TermJump, To: label}
			if n == blocks-1 {
				step = ir.ControlStep{Term: ir.TermReturn}
			}
			c.Steps = append(c.Steps, step)
		}
		return &loweringInput{source: &ir.Program{Control: c}}
	}
	for _, c := range []struct {
		blocks, labels int
		want           bool
	}{{64, 64, false}, {65, 65, true}, {10, 256, false}, {10, 257, true}} {
		if got := callFreeCycle(chain(c.blocks, c.labels)); got != c.want {
			t.Errorf("%d blocks, %d labels: callFreeCycle %v, want %v", c.blocks, c.labels, got, c.want)
		}
	}
}
