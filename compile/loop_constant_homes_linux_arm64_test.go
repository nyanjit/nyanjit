//go:build linux && arm64

package compile_test

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// fpClobberingLeaf returns raw arm64 code for leaf(x) = 3x+7 that first
// fills every caller-saved V register (V0-V7, V16-V31) with x. A constant
// home not rebuilt after a call to it then holds x's bits.
func fpClobberingLeaf(t *testing.T) uint64 {
	t.Helper()
	var words []uint32
	for r := uint32(0); r < 32; r++ {
		if r < 8 || r >= 16 {
			words = append(words, 0x4E080C00|r) // DUP Vr.2D, X0
		}
	}
	words = append(words, 0x8B000400, 0x91001C00, 0xD65F03C0) // ADD X0, X0, X0, LSL #1; ADD X0, X0, #7; RET
	code := make([]byte, 0, 4*len(words))
	for _, w := range words {
		code = append(code, byte(w), byte(w>>8), byte(w>>16), byte(w>>24))
	}
	c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C, Signature: wordsSignature(1, 64)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if got, err := c.Call(5); err != nil || got != 22 {
		t.Fatalf("leaf(5) = %d, %v; want 22", got, err)
	}
	address, err := c.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return uint64(address)
}

// homeGen generates programs with FP constants in loops of the shapes that
// constant homes handle: calls on and off the hot path, several entry edges,
// second latches, FP header parameters, nested loops and loops that enter
// each other directly.
type homeGen struct {
	r        *rand.Rand
	pb       *ir.ProgramBuilder
	cur      ir.Block
	leaf     uint64
	trip     int    // entry parameter: the trip counts
	fp       [2]int // entry parameters: a binary64 and a binary32 input
	fvars    []homeGenVar
	acc      int   // the sum of call results
	counters []int // one Var per loop
	loops    int
	shapes   map[string]int
}

type homeGenVar struct {
	v    int
	bits uint8
}

func (g *homeGen) add(ins ir.Instruction) int { return g.pb.Append(g.cur, ins) }

func (g *homeGen) iconst(x uint64) int {
	return g.add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: x})
}

// fconst makes an FP constant. Some immediates are reused at the other
// width, so groups must key on width and bits together.
func (g *homeGen) fconst(bits uint8) int {
	values := []float64{0.5, 0.25, 1.5, -0.75, 2, 3, 0, -1, 1.25}
	shared := []uint64{0x3f800000, 0x3e800000, 0x40490fdb}
	var imm uint64
	switch {
	case g.r.Intn(6) == 0:
		imm = shared[g.r.Intn(len(shared))]
	case bits == 32:
		imm = uint64(math.Float32bits(float32(values[g.r.Intn(len(values))])))
	default:
		imm = math.Float64bits(values[g.r.Intn(len(values))])
	}
	return g.add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: imm})
}

func (g *homeGen) get(v homeGenVar) int {
	return g.add(ir.Instruction{Op: ir.OpGet, Variable: v.v, Type: ir.Scalar(v.bits), Bits: v.bits})
}

func (g *homeGen) set(v homeGenVar, x int) {
	g.add(ir.Instruction{Op: ir.OpSet, Variable: v.v, Type: ir.Scalar(v.bits), Bits: v.bits, A: x})
}

func (g *homeGen) fvar(bits uint8) homeGenVar {
	for {
		if v := g.fvars[g.r.Intn(len(g.fvars))]; v.bits == bits {
			return v
		}
	}
}

// fvalue reads an FP Var or input; extra holds values the current block may
// also use, such as loop header parameters.
func (g *homeGen) fvalue(bits uint8, extra map[uint8]int) int {
	switch x := g.r.Intn(5); {
	case x == 0 && extra[bits] != 0:
		return extra[bits]
	case x == 1:
		v := g.fp[0]
		if bits == 32 {
			v = g.fp[1]
		}
		return v
	}
	return g.get(g.fvar(bits))
}

// fexpr combines FP values with constants. It multiplies only by
// constants of magnitude at most 3, so values stay finite.
func (g *homeGen) fexpr(bits uint8, extra map[uint8]int) int {
	a := g.fvalue(bits, extra)
	switch g.r.Intn(6) {
	case 0:
		return g.add(ir.Instruction{Op: ir.OpFSub, Bits: bits, A: g.fconst(bits), B: a})
	case 1:
		return g.add(ir.Instruction{Op: ir.OpFMul, Bits: bits, A: a, B: g.fconst(bits)})
	case 2:
		return g.add(ir.Instruction{Op: ir.OpFMA, Bits: bits, A: a, B: g.fconst(bits), C: g.fvalue(bits, extra)})
	case 3:
		return g.add(ir.Instruction{Op: ir.OpFAdd, Bits: bits, A: a, B: g.fvalue(bits, extra)})
	}
	return g.add(ir.Instruction{Op: ir.OpFAdd, Bits: bits, A: a, B: g.fconst(bits)})
}

func (g *homeGen) stmt(extra map[uint8]int) {
	v := g.fvars[g.r.Intn(len(g.fvars))]
	if g.r.Intn(5) != 0 {
		g.set(v, g.fexpr(v.bits, extra))
		return
	}
	// A diamond on an FP comparison with a constant.
	c := g.add(ir.Instruction{Op: ir.OpFCompare, Bits: v.bits, A: g.get(v), B: g.fconst(v.bits), Imm: uint64(ir.FloatLess)})
	yes, join := g.pb.NewBlock(), g.pb.NewBlock()
	g.pb.Branch(g.cur, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: c}, yes, nil, join, nil)
	g.cur = yes
	g.set(v, g.fexpr(v.bits, extra))
	g.pb.Jump(yes, join)
	g.cur = join
}

func (g *homeGen) call(counter int) {
	r := g.add(ir.Instruction{Op: ir.OpCallC, Args: []int{g.iconst(g.leaf), counter}})
	acc := homeGenVar{g.acc, 64}
	g.set(acc, g.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: g.get(acc), B: r}))
	if g.r.Intn(2) == 0 {
		v := g.fvars[g.r.Intn(len(g.fvars))]
		g.set(v, g.add(ir.Instruction{Op: ir.OpFMul, Bits: v.bits, A: g.get(v), B: g.fconst(v.bits)}))
	}
}

// sometimes is true on three of every four iterations.
func (g *homeGen) sometimes(counter int) *ir.PredicateExpr {
	return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Immediate: 0,
		Value: g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: counter, B: g.iconst(3)})}
}

// enter reaches header from the current block: by a jump, from two outside
// predecessors, or by a branch that may skip the loop. It reports whether
// exit can be reached without passing header.
func (g *homeGen) enter(header, exit ir.Block, args []int) bool {
	switch g.r.Intn(4) {
	case 0:
		g.shapes["two-entries"]++
		a, b := g.pb.NewBlock(), g.pb.NewBlock()
		g.pb.Branch(g.cur, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.trip, B: g.iconst(8)})}, a, nil, b, nil)
		g.cur = a
		g.stmt(nil)
		g.pb.Jump(g.cur, header, args...)
		g.pb.Jump(b, header, args...)
		return false
	case 1:
		g.shapes["guarded"]++
		g.pb.Branch(g.cur, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.trip, B: g.iconst(16)})}, header, args, exit, nil)
		return true
	}
	g.pb.Jump(g.cur, header, args...)
	return false
}

// callShape picks where the loop calls.
func (g *homeGen) callShape() string {
	shapes := []string{"none", "none", "none", "rare", "yield", "yield", "hot", "both", "header"}
	s := shapes[g.r.Intn(len(shapes))]
	g.shapes["call-"+s]++
	return s
}

// body emits the loop body from the current block; counter is the trip
// counter's value in this block.
func (g *homeGen) body(shape string, counter int, depth int, extra map[uint8]int) {
	for range 1 + g.r.Intn(4) {
		g.stmt(extra)
	}
	if depth == 0 && g.r.Intn(5) == 0 {
		g.shapes["nested"]++
		g.varLoop(1, nil)
		counter = g.get(homeGenVar{g.counters[g.loops-2], 64}) // the outer counter, read again after the inner loop
	}
	switch shape {
	case "hot":
		g.call(counter)
	case "rare", "both":
		other, calls, join := g.pb.NewBlock(), g.pb.NewBlock(), g.pb.NewBlock()
		g.pb.Branch(g.cur, g.sometimes(counter), other, nil, calls, nil)
		g.cur = calls
		g.call(counter)
		g.pb.Jump(g.cur, join)
		g.cur = other
		if shape == "both" {
			g.call(counter)
		}
		g.pb.Jump(g.cur, join)
		g.cur = join
	}
	for range g.r.Intn(2) {
		g.stmt(extra)
	}
}

// varLoop is a loop over Vars. With next, the header's exit edge enters
// next directly with nextArgs instead of falling out of the loop.
func (g *homeGen) varLoop(depth int, next *homeGenEdge) {
	g.loops++
	k := homeGenVar{g.counters[g.loops-1], 64}
	g.set(k, g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.trip, B: g.iconst(uint64(3 + 2*(1-depth)))}))
	shape := g.callShape()
	header, exit := g.pb.NewBlock(), g.pb.NewBlock()
	g.enter(header, exit, nil)
	g.cur = header
	if shape == "header" {
		g.call(g.get(k))
	}
	body := g.pb.NewBlock()
	done := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: g.get(k)}
	if next != nil {
		g.pb.Branch(header, done, next.to, next.args(g), body, nil)
		g.cur = exit
		g.pb.Jump(exit, next.to, next.args(g)...)
	} else {
		g.pb.Branch(header, done, exit, nil, body, nil)
	}
	g.cur = body
	g.body(shape, g.get(k), depth, nil)
	counter := g.add(ir.Instruction{Op: ir.OpSub, Bits: 64, A: g.get(k), B: g.iconst(1)})
	g.set(k, counter)
	g.latch(header, shape, counter, nil, func() {
		v := g.fvars[g.r.Intn(len(g.fvars))]
		g.set(v, g.fexpr(v.bits, nil))
	})
	g.cur = exit
}

// homeGenEdge is an edge into a loop header with FP parameters.
type homeGenEdge struct {
	to    ir.Block
	trips int
}

// args reads the parameters in the current block. A constant argument
// may share a home of the loop the edge leaves.
func (e *homeGenEdge) args(g *homeGen) []int {
	trip := g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.trip, B: g.iconst(uint64(e.trips))})
	args := []int{trip, g.fvalue(64, nil), g.fvalue(32, nil)}
	for n, bits := range []uint8{64, 32} {
		if g.r.Intn(3) == 0 {
			args[n+1] = g.fconst(bits)
		}
	}
	return args
}

// latch closes the loop: a jump, a second latch that updates FP state, or
// wao's poll, a conditional latch block that calls. args gives the header's
// arguments on each latch, from the current block.
func (g *homeGen) latch(header ir.Block, shape string, counter int, args func(second bool) []int, second func()) {
	jumpArgs := func(s bool) []int {
		if args == nil {
			return nil
		}
		return args(s)
	}
	switch {
	case shape == "yield":
		yield := g.pb.NewBlock()
		g.pb.Branch(g.cur, g.sometimes(counter), header, jumpArgs(false), yield, nil)
		g.cur = yield
		g.call(counter)
		g.pb.Jump(yield, header, jumpArgs(true)...)
	case g.r.Intn(4) == 0:
		g.shapes["second-latch"]++
		l2 := g.pb.NewBlock()
		g.pb.Branch(g.cur, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: g.add(ir.Instruction{Op: ir.OpAnd, Bits: 64, A: counter, B: g.iconst(1)})}, header, jumpArgs(false), l2, nil)
		g.cur = l2
		second()
		g.pb.Jump(l2, header, jumpArgs(true)...)
	default:
		g.pb.Jump(g.cur, header, jumpArgs(false)...)
	}
}

// paramLoop carries its counter and two FP values in header parameters.
// With entered, an earlier loop's exit edge already enters header.
func (g *homeGen) paramLoop(entry *homeGenEdge, entered bool) {
	g.loops++
	g.shapes["param-loop"]++
	header, exit := entry.to, g.pb.NewBlock()
	skips := false
	if !entered {
		skips = g.enter(header, exit, entry.args(g))
	}
	shape := g.callShape()
	g.cur = header
	i, a, b := g.pb.BlockParam(header, 0), g.pb.BlockParam(header, 1), g.pb.BlockParam(header, 2)
	if shape == "header" {
		g.call(i)
	}
	body := g.pb.NewBlock()
	g.pb.Branch(header, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: i}, exit, nil, body, nil)
	g.cur = body
	extra := map[uint8]int{64: a, 32: b}
	na := g.add(ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: a, B: g.fconst(64)})
	nb := g.add(ir.Instruction{Op: ir.OpFMul, Bits: 32, A: b, B: g.fconst(32)})
	ni := g.add(ir.Instruction{Op: ir.OpSub, Bits: 64, A: i, B: g.iconst(1)})
	g.body(shape, i, 1, extra)
	g.latch(header, shape, ni, func(second bool) []int {
		if !second {
			return []int{ni, na, nb}
		}
		// The second latch passes a constant into a header parameter.
		return []int{ni, g.fconst(64), g.add(ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: nb, B: g.fconst(32)})}
	}, func() {})
	g.cur = exit
	if !skips && !entered {
		// The header's parameters dominate the exit.
		g.set(g.fvar(64), g.add(ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: a, B: g.fconst(64)}))
		g.set(g.fvar(32), g.add(ir.Instruction{Op: ir.OpFSub, Bits: 32, A: b, B: g.fconst(32)}))
	}
}

// homeProgram generates one program for seed.
func homeProgram(seed int64, leaf uint64, shapes map[string]int) (*ir.SealedProgram, error) {
	g := &homeGen{r: rand.New(rand.NewSource(seed)), pb: ir.NewProgramBuilder(), leaf: leaf, shapes: shapes}
	e := g.pb.Entry()
	g.cur = e
	g.trip = g.pb.Param(e, abi.Word{Bits: 64})
	g.fp = [2]int{g.pb.Param(e, abi.Word{Bits: 64}), g.pb.Param(e, abi.Word{Bits: 32})}
	nf := 2 + g.r.Intn(4)
	if g.r.Intn(6) == 0 {
		g.shapes["pressure"]++
		nf = 14 + g.r.Intn(10)
	}
	for n := range nf {
		bits := uint8(64)
		if n%2 == 1 {
			bits = 32
		}
		init := g.fp[0]
		if bits == 32 {
			init = g.fp[1]
		}
		if g.r.Intn(2) == 0 {
			init = g.fconst(bits)
		}
		g.fvars = append(g.fvars, homeGenVar{g.pb.Var(e, ir.Scalar(bits), init), bits})
	}
	g.acc = g.pb.Var(e, ir.Scalar(64), g.iconst(0))
	for range 6 {
		g.counters = append(g.counters, g.pb.Var(e, ir.Scalar(64), g.iconst(0)))
	}
	loops := 1 + g.r.Intn(2)
	var entered *homeGenEdge
	for n := range loops {
		var next *homeGenEdge
		if n+1 < loops && g.r.Intn(2) == 0 {
			g.shapes["loop-to-loop"]++
			next = &homeGenEdge{to: g.pb.NewBlock(ir.Scalar(64), ir.Scalar(64), ir.Scalar(32)), trips: 5}
		}
		switch {
		case entered != nil:
			g.paramLoop(entered, true)
		case g.r.Intn(3) == 0:
			g.paramLoop(&homeGenEdge{to: g.pb.NewBlock(ir.Scalar(64), ir.Scalar(64), ir.Scalar(32)), trips: 7}, false)
		default:
			g.varLoop(0, next)
			entered, next = next, nil
			continue
		}
		entered = nil
		if next != nil {
			g.pb.Jump(g.cur, next.to, next.args(g)...)
			entered = next
		}
	}
	if entered != nil {
		g.paramLoop(entered, true)
	}
	result := g.get(homeGenVar{g.acc, 64})
	for n, v := range g.fvars {
		x := g.get(v)
		if v.bits == 32 {
			x = g.add(ir.Instruction{Op: ir.OpFConvert, Bits: 64, A: x})
		}
		x = g.add(ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: x, Imm: uint64(n*7%63 + 1)})
		result = g.add(ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: x})
	}
	g.pb.Return(g.cur, result)
	return g.pb.Seal()
}

// TestLoopConstantHomesDifferential runs generated programs natively
// against irinterp. The C callee clobbers every caller-saved V register, so
// a constant home that a call path does not rebuild changes the result.
func TestLoopConstantHomesDifferential(t *testing.T) {
	requireForeign(t)
	compile.WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's loop constant homes
	leaf := fpClobberingLeaf(t)
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
	options := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return 3*c.Args[0] + 7, nil }}
	inputs := [][3]uint64{
		{0, math.Float64bits(1.5), uint64(math.Float32bits(-0.5))},
		{1, math.Float64bits(-2), uint64(math.Float32bits(3))},
		{0x13, math.Float64bits(0.125), uint64(math.Float32bits(1))},
		{0x1d, math.Float64bits(7), uint64(math.Float32bits(-2.5))},
		{0x0f, math.Float64bits(-0.25), uint64(math.Float32bits(0.75))},
	}
	programs, runs, changed, calling := 1000, 0, 0, 0
	if testing.Short() {
		programs = 200
	}
	shapes := map[string]int{}
	for seed := range int64(programs) {
		p, err := homeProgram(seed, leaf, shapes)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		with, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			compile.WithoutLoopConstantHomes(t)
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatal(err)
			}
			without, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if with != without {
				changed++
				if u.Report().HasFunctionCalls() {
					calling++
				}
			}
		})
		t.Run(fmt.Sprint(seed, "/report"), func(t *testing.T) {
			compile.WithoutDirectFPReports(t)
			general, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatal(err)
			}
			if d, g := u.Report().ClobberedFPRegisters(), general.Report().ClobberedFPRegisters(); !slices.Equal(d, g) {
				t.Errorf("direct FP report %v, FloatWrites %v", d, g)
			}
		})
		template, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range inputs {
			want, err := irinterp.Run(p, in[:], options)
			if err != nil {
				code.Close()
				t.Fatalf("seed %d: irinterp: %v", seed, err)
			}
			got, err := code.Call(uintptr(in[0]), uintptr(in[1]), uintptr(in[2]))
			runs++
			if err != nil || !want.Matches(uint64(got), 0) {
				code.Close()
				t.Fatalf("seed %d input %x: got %#x, want %#x (%v)\n%s", seed, in, got, want.Lo, err, with)
			}
		}
		code.Close()
	}
	t.Logf("programs=%d runs=%d homes changed %d (%d with calls); shapes %v", programs, runs, changed, calling, shapes)
	// The run must exercise homes, including loops that call.
	if changed < programs/3 || calling < programs/10 {
		t.Fatalf("homes changed %d programs, %d with calls, of %d", changed, calling, programs)
	}
}

// TestLoopConstantHomesEntryHeader runs a loop headed at the function's
// first block, whose homes only the function-entry write sets up. The loop
// keeps its state in memory: x = x*0.5 + 2, five times from 1. It returns
// its parameter, which keeps the parameter's register live: base re-reads
// that register when the loop re-enters the entry block (see TODO.md).
// entryHeaderState is TestLoopConstantHomesEntryHeader's memory, at an
// address its code embeds.
var entryHeaderState [2]uint64

func TestLoopConstantHomesEntryHeader(t *testing.T) {
	requireForeign(t)
	compile.WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's loop constant homes
	// The loop's header is the entry block, so the function entry writes
	// its homes. The function takes no parameters: an edge into the entry
	// block of a function with parameters does not restore them (TODO).
	state := &entryHeaderState // a global, which does not move
	*state = [2]uint64{math.Float64bits(1), 5}
	address := uintptr(unsafe.Pointer(state))
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	head, done := b.NewLabel(), b.NewLabel()
	check(b.Bind(head))
	ptr := must(b.Const(uint64(address)))
	x := must(b.FAdd(must(b.FMul(must(b.Load64(ptr)), must(b.Float64(0.5)))), must(b.Float64(2))))
	check(b.Store64(ptr, x))
	at := must(b.Add(ptr, must(b.Const(8))))
	count := must(b.Sub(must(b.Load64(at)), must(b.Const(1))))
	check(b.Store64(at, count))
	zero, err := b.CompareImmediate(count, ir.BranchEqual, 0)
	check(err)
	check(b.Branch(zero, done))
	check(b.Jump(head))
	check(b.Bind(done))
	check(b.Return(must(b.Const(7))))
	p, err := b.Finish()
	check(err)
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized})
	check(err)
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	lower := func() (*compile.Unit, string) {
		u, err := compile.Lower(target, p, f)
		check(err)
		listing, err := u.Listing()
		check(err)
		return u, listing
	}
	u, with := lower()
	t.Run("without", func(t *testing.T) {
		compile.WithoutLoopConstantHomes(t)
		if _, without := lower(); without == with {
			t.Fatalf("the loop got no homes:\n%s", with)
		}
	})
	template, err := u.Template()
	check(err)
	code, err := template.Bind(nil)
	check(err)
	defer code.Close()
	got, err := code.Call()
	runtime.KeepAlive(state)
	check(err)
	if x := math.Float64frombits(state[0]); x != 3.90625 || got != 7 {
		t.Errorf("x = %v, returned %d; want 3.90625 and 7:\n%s", x, got, with)
	}
}
