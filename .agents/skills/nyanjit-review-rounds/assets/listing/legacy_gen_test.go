// Package zzverify is the codegen-fix-review-20261110 correctness
// reviewer's harness: a randomized raw-IR generator stressing label
// parameter homes, Var homes around calls and two-part branch conditions
// with large immediates. Not for landing.
package scenariofuzz

import (
	"math"
	"math/rand"
	"syscall"

	"github.com/moriyoshi/nyanjit/ir"
)

// Env supplies call targets for generated programs.
type Env struct {
	Leaf [5]uint64 // C leaf by arity 0..4; zero disables C calls
	GoFn [5]uint64 // Go function code pointers by arity; zero disables Go calls
}

// Knobs selects what a program may contain.
type Knobs struct {
	Calls, Syscalls, GoCalls bool
	Vars, WideVars           bool
	FP, Narrow               bool
	Switch                   bool
	Tail, EarlyReturn        bool
	MaxSlots                 int
	MaxBlocks                int
}

// Meta describes a generated program.
type Meta struct {
	Seed                         int64
	HasCall, HasSyscall, HasGo   bool
	HasTail, Returns             int
	Blocks, Slots, Vars, Loops   int
	LargeImms, TwoPart, Switches int
}

const (
	clsI64 = iota
	clsI32
	clsF64
)

type slot struct {
	id     int
	cls    int
	locked bool // loop counter: read-only, never swapped
}

type state []slot

func (s state) clone() state { return append(state(nil), s...) }

type variable struct {
	v    int
	wide bool
}

type gen struct {
	r      *rand.Rand
	pb     *ir.ProgramBuilder
	env    Env
	k      Knobs
	m      Meta
	cls    map[int]int // value class
	pool   []int       // dominating i64 values usable anywhere below
	vars   []variable
	blocks int
	depth  int
	orders map[ir.Block][]int
}

// Boundary immediates around every target's compare/immediate encodings.
var boundaries = []int64{
	0, 1, -1, 2047, 2048, -2048, -2049, 4095, 4096, -4095, -4096, 4097, -4097,
	0xfff, 0x1000, 0xfff000, 0xfff001, 0x1000000, 0x7fff, 0x8000, -0x8000, -0x8001,
	0xffff, 0x10000, 0x10001, -0x10000, 0x7ffff, 0x80000, 0x7fffffff, 0x80000000,
	-0x80000000, -0x80000001, 0xffffffff, 0x100000000, 1 << 40, -(1 << 40),
	0x123456789, math.MaxInt64, math.MinInt64, 0x7ffffffffffff, 0x12345678,
	-0x12345678, 0xffff0000, 0xffff_ffff_0000, 1 << 52, 0x800, 0x1001, 0xfffff,
}

func (g *gen) boundary() int64 {
	b := boundaries[g.r.Intn(len(boundaries))]
	switch g.r.Intn(4) {
	case 0:
		b += int64(g.r.Intn(5)) - 2
	}
	return b
}

func (g *gen) add(b ir.Block, ins ir.Instruction) int {
	id := g.pb.Append(b, ins)
	return id
}

func (g *gen) konst(b ir.Block, bits uint8, v uint64) int {
	if bits < 64 {
		v &= 1<<bits - 1
	}
	id := g.add(b, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: v})
	if bits == 32 {
		g.cls[id] = clsI32
	} else {
		g.cls[id] = clsI64
	}
	return id
}

func (g *gen) typeOf(c int) ir.Type {
	if c == clsI32 {
		return ir.Scalar(32)
	}
	return ir.Scalar(64)
}

// anyI64 returns an i64 value usable in block b given state s.
func (g *gen) anyI64(b ir.Block, s state) int {
	var cands []int
	for _, sl := range s {
		if sl.cls == clsI64 {
			cands = append(cands, sl.id)
		}
	}
	if len(g.pool) != 0 && (len(cands) == 0 || g.r.Intn(3) == 0) {
		return g.pool[g.r.Intn(len(g.pool))]
	}
	if len(cands) == 0 {
		return g.konst(b, 64, uint64(g.boundary()))
	}
	return cands[g.r.Intn(len(cands))]
}

func (g *gen) i32Of(b ir.Block, s state) int {
	for _, i := range g.r.Perm(len(s)) {
		if s[i].cls == clsI32 {
			return s[i].id
		}
	}
	x := g.add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: g.anyI64(b, s)})
	g.cls[x] = clsI32
	return x
}

// newBlock creates a block whose params are a permutation of the slots of
// s (with duplicates, and, when omit, with omitted slots), and returns the
// block, the args to pass and the state inside the block.
func (g *gen) newBlock(s state, omit bool) (ir.Block, []int, state) {
	var order []int
	for i := range s {
		if omit && !s[i].locked && g.r.Intn(5) == 0 {
			continue
		}
		order = append(order, i)
	}
	g.r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	// duplicates: the same slot passed to several params
	if len(order) > 0 && g.r.Intn(3) == 0 {
		for n := g.r.Intn(3) + 1; n > 0; n-- {
			d := order[g.r.Intn(len(order))]
			at := g.r.Intn(len(order) + 1)
			order = append(order[:at], append([]int{d}, order[at:]...)...)
		}
	}
	return g.blockWithOrder(s, order)
}

func (g *gen) blockWithOrder(s state, order []int) (ir.Block, []int, state) {
	types := make([]ir.Type, len(order))
	args := make([]int, len(order))
	for j, i := range order {
		types[j] = g.typeOf(s[i].cls)
		args[j] = s[i].id
	}
	blk := g.pb.NewBlock(types...)
	g.blocks++
	g.orders[blk] = order
	inner := s.clone()
	seen := map[int]bool{}
	var dups [][2]int
	for j, i := range order {
		p := g.pb.BlockParam(blk, j)
		g.cls[p] = s[i].cls
		if !seen[i] {
			seen[i] = true
			inner[i].id = p
		} else {
			dups = append(dups, [2]int{i, p})
		}
	}
	// Fold duplicate params into their slot so both copies matter.
	for _, d := range dups {
		i, p := d[0], d[1]
		if inner[i].locked {
			continue
		}
		inner[i].id = g.combine(blk, inner[i].cls, inner[i].id, p)
	}
	return blk, args, inner
}

// combine mixes two values of class c into one (non-cancelling).
func (g *gen) combine(b ir.Block, c int, x, y int) int {
	switch c {
	case clsF64:
		r := g.add(b, ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: x, B: y})
		r = g.add(b, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: r, B: g.fconst(b, 0.5)})
		g.cls[r] = clsF64
		return r
	case clsI32:
		r := g.add(b, ir.Instruction{Op: ir.OpRotateLeft, Bits: 32, A: x, Imm: 7})
		r = g.add(b, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: r, B: y})
		g.cls[r] = clsI32
		return r
	}
	r := g.add(b, ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: x, Imm: 13})
	r = g.add(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: r, B: y})
	g.cls[r] = clsI64
	return r
}

func (g *gen) fconst(b ir.Block, f float64) int {
	id := g.add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: math.Float64bits(f)})
	g.cls[id] = clsF64
	return id
}

func (g *gen) unlockedOf(s state, c int) []int {
	var out []int
	for i, sl := range s {
		if !sl.locked && (c < 0 || sl.cls == c) {
			out = append(out, i)
		}
	}
	return out
}

func (g *gen) call(b ir.Block, s state) int {
	var ar int
	for {
		ar = g.r.Intn(5)
		if g.env.Leaf[ar] != 0 {
			break
		}
	}
	g.m.HasCall = true
	args := []int{g.konst(b, 64, g.env.Leaf[ar])}
	for i := 0; i < ar; i++ {
		args = append(args, g.anyI64(b, s))
	}
	r := g.add(b, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: args})
	g.cls[r] = clsI64
	return r
}

func (g *gen) goCall(b ir.Block, s state) int {
	var ar int
	for {
		ar = g.r.Intn(4)
		if g.env.GoFn[ar] != 0 {
			break
		}
	}
	g.m.HasGo = true
	args := []int{g.konst(b, 64, g.env.GoFn[ar])}
	for i := 0; i < ar; i++ {
		args = append(args, g.anyI64(b, s))
	}
	r := g.add(b, ir.Instruction{Op: ir.OpCallGo, Bits: 64, Args: args})
	g.cls[r] = clsI64
	return r
}

func (g *gen) sys(b ir.Block) int {
	g.m.HasSyscall = true
	var args []int
	switch g.r.Intn(3) {
	case 0:
		args = []int{g.konst(b, 64, syscall.SYS_GETPID)}
	case 1:
		args = []int{g.konst(b, 64, syscall.SYS_GETPPID)}
	default:
		args = []int{g.konst(b, 64, syscall.SYS_CLOSE), g.konst(b, 64, ^uint64(0))}
	}
	r := g.add(b, ir.Instruction{Op: ir.OpSyscall, Bits: 64, Args: args})
	g.cls[r] = clsI64
	return r
}

func (g *gen) getVar(b ir.Block, v variable, part int) int {
	r := g.add(b, ir.Instruction{Op: ir.OpGet, Variable: v.v, Imm: uint64(part), Bits: 64, Type: ir.Scalar(64)})
	g.cls[r] = clsI64
	return r
}

func (g *gen) setVar(b ir.Block, v variable, part int, x int) {
	g.add(b, ir.Instruction{Op: ir.OpSet, Variable: v.v, Imm: uint64(part), Bits: 64, Type: ir.Scalar(64), A: x})
}

// ops appends 1..n random operations to b, updating s in place.
func (g *gen) ops(b ir.Block, s state, n int) {
	for ; n > 0; n-- {
		idx := g.unlockedOf(s, -1)
		if len(idx) == 0 {
			return
		}
		i := idx[g.r.Intn(len(idx))]
		sl := &s[i]
		switch k := g.r.Intn(20); {
		case k < 6: // arithmetic in class
			switch sl.cls {
			case clsI64:
				opc := []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpXor, ir.OpMul, ir.OpOr}[g.r.Intn(5)]
				var y int
				if g.r.Intn(3) == 0 {
					y = g.konst(b, 64, uint64(g.boundary()))
				} else {
					y = g.anyI64(b, s)
				}
				if opc == ir.OpMul {
					y = g.add(b, ir.Instruction{Op: ir.OpOr, Bits: 64, A: y, B: g.konst(b, 64, 1)})
				}
				r := g.add(b, ir.Instruction{Op: opc, Bits: 64, A: sl.id, B: y})
				g.cls[r] = clsI64
				sl.id = r
			case clsI32:
				y := g.i32Of(b, s)
				r := g.add(b, ir.Instruction{Op: []ir.Opcode{ir.OpAdd, ir.OpXor, ir.OpSub}[g.r.Intn(3)], Bits: 32, A: sl.id, B: y})
				g.cls[r] = clsI32
				sl.id = r
			case clsF64:
				var y int
				switch g.r.Intn(3) {
				case 0:
					y = g.fconst(b, float64(g.r.Intn(64))/8)
				case 1:
					x := g.add(b, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.anyI64(b, s), B: g.konst(b, 64, 0xffff)})
					y = g.add(b, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: x})
				default:
					others := g.unlockedOf(s, clsF64)
					y = s[others[g.r.Intn(len(others))]].id
				}
				r := g.add(b, ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: sl.id, B: y})
				if g.r.Intn(2) == 0 {
					r = g.add(b, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: r, B: g.fconst(b, 0.75)})
				}
				g.cls[r] = clsF64
				sl.id = r
			}
		case k < 8: // swap two slots of one class
			others := g.unlockedOf(s, sl.cls)
			j := others[g.r.Intn(len(others))]
			s[i].id, s[j].id = s[j].id, s[i].id
		case k < 9: // copy: the same value in two slots
			others := g.unlockedOf(s, sl.cls)
			j := others[g.r.Intn(len(others))]
			s[j].id = s[i].id
		case k < 12 && g.k.Calls && sl.cls == clsI64:
			r := g.call(b, s)
			sl.id = g.combine(b, clsI64, sl.id, r)
		case k < 13 && g.k.Syscalls && sl.cls == clsI64:
			r := g.sys(b)
			sl.id = g.combine(b, clsI64, sl.id, r)
		case k < 14 && g.k.GoCalls && sl.cls == clsI64:
			r := g.goCall(b, s)
			sl.id = g.combine(b, clsI64, sl.id, r)
		case k < 18 && len(g.vars) != 0:
			v := g.vars[g.r.Intn(len(g.vars))]
			part := 0
			if v.wide {
				part = g.r.Intn(2)
			}
			x := g.getVar(b, v, part)
			switch g.r.Intn(3) {
			case 0: // read into a slot
				if sl.cls == clsI64 {
					sl.id = g.combine(b, clsI64, sl.id, x)
				} else if sl.cls == clsI32 {
					y := g.add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})
					g.cls[y] = clsI32
					sl.id = g.combine(b, clsI32, sl.id, y)
				}
			default: // update the Var
				y := g.anyI64(b, s)
				nv := g.add(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: g.add(b, ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: x, Imm: 5}), B: y})
				g.cls[nv] = clsI64
				g.setVar(b, v, part, nv)
			}
		default:
			if sl.cls == clsI64 && g.r.Intn(2) == 0 {
				// mix an FP slot's bits into an integer slot
				fs := g.unlockedOf(s, clsF64)
				if len(fs) != 0 {
					r := g.add(b, ir.Instruction{Op: ir.OpXor, Bits: 64, A: sl.id, B: s[fs[g.r.Intn(len(fs))]].id})
					g.cls[r] = clsI64
					sl.id = r
				}
			}
		}
	}
}

// compare returns a leaf comparison over s.
func (g *gen) compare(b ir.Block, s state) *ir.PredicateExpr {
	ints := g.unlockedOf(s, clsI64)
	i32s := g.unlockedOf(s, clsI32)
	if len(i32s) != 0 && g.r.Intn(4) == 0 {
		v := s[i32s[g.r.Intn(len(i32s))]].id
		c := []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchBelow, ir.BranchAboveEqual, ir.BranchBelowEqual, ir.BranchAbove}[g.r.Intn(6)]
		imm := uint64(g.boundary()) & 0xffffffff
		if g.r.Intn(3) == 0 {
			k := g.konst(b, 32, imm)
			return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v, Other: k, WithValue: true}
		}
		g.m.LargeImms++
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v, Immediate: int64(imm)}
	}
	var v int
	if len(ints) != 0 && g.r.Intn(4) != 0 {
		v = s[ints[g.r.Intn(len(ints))]].id
	} else {
		v = g.anyI64(b, s)
	}
	c := ir.BranchCondition(g.r.Intn(10))
	imm := g.boundary()
	switch g.r.Intn(6) {
	case 0: // value vs a constant operand (folded to an immediate)
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v, Other: g.konst(b, 64, uint64(imm)), WithValue: true}
	case 1: // value vs value
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v, Other: g.anyI64(b, s), WithValue: true}
	case 2: // masked value vs immediate so both outcomes happen
		m := g.add(b, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: v, B: g.konst(b, 64, 7)})
		m = g.add(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: m, B: g.konst(b, 64, uint64(imm-3))})
		g.cls[m] = clsI64
		v = m
	}
	if imm < -4095 || imm > 4095 {
		g.m.LargeImms++
	}
	return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: v, Immediate: imm}
}

func (g *gen) predicate(b ir.Block, s state, depth int) *ir.PredicateExpr {
	if depth > 2 || g.r.Intn(3) == 0 {
		return g.compare(b, s)
	}
	switch g.r.Intn(5) {
	case 0:
		return &ir.PredicateExpr{Kind: ir.PredicateNot, Left: g.predicate(b, s, depth+1)}
	case 1, 2:
		g.m.TwoPart++
		return &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: g.predicate(b, s, depth+1), Right: g.predicate(b, s, depth+1)}
	default:
		g.m.TwoPart++
		return &ir.PredicateExpr{Kind: ir.PredicateOr, Left: g.predicate(b, s, depth+1), Right: g.predicate(b, s, depth+1)}
	}
}

// region generates control from cur and returns where control continues
// with its state. The slot structure of the returned state equals s's.
func (g *gen) region(cur ir.Block, s state, budget int) (ir.Block, state) {
	for budget > 0 && g.blocks < g.k.MaxBlocks {
		g.ops(cur, s, g.r.Intn(4)+1)
		switch k := g.r.Intn(10); {
		case k < 2: // split into a single-predecessor block
			nb, args, ns := g.newBlock(s, true)
			g.pb.Jump(cur, nb, args...)
			cur, s = nb, ns
			budget--
		case k < 5:
			cur, s = g.diamond(cur, s, budget/2)
			budget -= 3
		case k < 8 && g.depth < 3:
			cur, s = g.loop(cur, s, budget/2)
			budget -= 4
		case k < 9 && g.k.Switch:
			cur, s = g.switchRegion(cur, s, budget/2)
			budget -= 4
		default:
			budget--
		}
	}
	return cur, s
}

func (g *gen) diamond(cur ir.Block, s state, budget int) (ir.Block, state) {
	p := g.predicate(cur, s, 0)
	t, targs, ts := g.newBlock(s, true)
	if g.r.Intn(3) == 0 {
		// critical edge: cur -> join directly
		j, _, js := g.newBlock(s, false)
		g.pb.Branch(cur, p, t, targs, j, g.argsFor(j, s))
		saved := len(g.pool)
		te, tst := g.region(t, ts, budget)
		g.pool = g.pool[:saved]
		g.pb.Jump(te, j, g.argsFor(j, tst)...)
		return j, js
	}
	f, fargs, fs := g.newBlock(s, true)
	g.pb.Branch(cur, p, t, targs, f, fargs)
	saved := len(g.pool)
	if g.k.EarlyReturn && g.r.Intn(4) == 0 {
		te, tst := g.region(t, ts, budget)
		g.pool = g.pool[:saved]
		g.finish(te, tst)
		fe, fst := g.region(f, fs, budget)
		g.pool = g.pool[:saved]
		j, _, js := g.newBlock(s, false)
		g.pb.Jump(fe, j, g.argsFor(j, fst)...)
		return j, js
	}
	te, tst := g.region(t, ts, budget)
	g.pool = g.pool[:saved]
	fe, fst := g.region(f, fs, budget)
	g.pool = g.pool[:saved]
	j, _, js := g.newBlock(s, false)
	g.pb.Jump(te, j, g.argsFor(j, tst)...)
	g.pb.Jump(fe, j, g.argsFor(j, fst)...)
	return j, js
}

func (g *gen) loop(cur ir.Block, s state, budget int) (ir.Block, state) {
	g.m.Loops++
	g.depth++
	defer func() { g.depth-- }()
	bound := g.boundary()
	trip := g.add(cur, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.anyI64(cur, s), B: g.konst(cur, 64, 3)})
	trip = g.add(cur, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: trip, B: g.konst(cur, 64, 1)})
	c0 := g.add(cur, ir.Instruction{Op: ir.OpSub, Bits: 64, A: g.konst(cur, 64, uint64(bound)), B: trip})
	g.cls[c0] = clsI64
	s = append(s.clone(), slot{id: c0, cls: clsI64, locked: true})
	ci := len(s) - 1
	h, hargs, hs := g.newBlock(s, false)
	g.pb.Jump(cur, h, hargs...)
	g.ops(h, hs, g.r.Intn(3))
	c1 := g.add(h, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: hs[ci].id, B: g.konst(h, 64, 1)})
	g.cls[c1] = clsI64
	hs[ci].id = c1
	if bound < -4095 || bound > 4095 {
		g.m.LargeImms++
	}
	cont := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: c1, Immediate: bound}
	if g.r.Intn(3) != 0 {
		g.m.TwoPart++
		extra := g.predicate(h, hs, 1)
		if g.r.Intn(2) == 0 {
			cont = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: cont, Right: extra}
		} else {
			cont = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: extra, Right: cont}
		}
	}
	// header values dominate the body and the exit
	saved := len(g.pool)
	for _, sl := range hs {
		if sl.cls == clsI64 && g.r.Intn(3) == 0 {
			g.pool = append(g.pool, sl.id)
		}
	}
	var exitBlock ir.Block
	var exitArgs []int
	var es state
	if g.r.Intn(4) == 0 {
		// self loop: the header jumps back to itself
		exitBlock, exitArgs, es = g.newBlock(hs, true)
		back := g.argsFor(h, hs)
		if g.r.Intn(2) == 0 {
			g.pb.Branch(h, cont, h, back, exitBlock, exitArgs)
		} else {
			g.pb.Branch(h, &ir.PredicateExpr{Kind: ir.PredicateNot, Left: cont}, exitBlock, exitArgs, h, back)
		}
	} else {
		body, bargs, bs := g.newBlock(hs, true)
		exitBlock, exitArgs, es = g.newBlock(hs, true)
		if g.r.Intn(2) == 0 {
			g.pb.Branch(h, cont, body, bargs, exitBlock, exitArgs)
		} else {
			g.pb.Branch(h, &ir.PredicateExpr{Kind: ir.PredicateNot, Left: cont}, exitBlock, exitArgs, body, bargs)
		}
		inner := len(g.pool)
		be, bst := g.region(body, bs, budget)
		g.pool = g.pool[:inner]
		g.ops(be, bst, g.r.Intn(3))
		g.pb.Jump(be, h, g.argsFor(h, bst)...)
	}
	_ = saved
	es = es[:ci]
	return exitBlock, es
}

func (g *gen) switchRegion(cur ir.Block, s state, budget int) (ir.Block, state) {
	g.m.Switches++
	var sel int
	ncases := g.r.Intn(10) + 1
	if g.r.Intn(4) == 0 {
		x := g.add(cur, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: g.anyI64(cur, s)})
		sel = x
		ncases = 100 + g.r.Intn(60)
	} else {
		sel = g.add(cur, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: g.anyI64(cur, s), B: g.konst(cur, 64, 15)})
	}
	targets := g.r.Intn(4) + 1
	// one block shape for every case
	tmpl, args, ts := g.newBlock(s, false)
	blocks := []ir.Block{tmpl}
	states := []state{ts}
	for t := 1; t <= targets; t++ {
		nb, _, inner := g.blockWithOrder(s, g.orders[tmpl])
		blocks = append(blocks, nb)
		states = append(states, inner)
	}
	cases := make([]ir.Block, ncases)
	for i := range cases {
		cases[i] = blocks[g.r.Intn(len(blocks))]
		if i < len(blocks) {
			cases[i] = blocks[i]
		}
	}
	if ncases >= 100 {
		for i := range cases {
			cases[i] = blocks[i%len(blocks)]
		}
	}
	def := blocks[g.r.Intn(len(blocks))]
	g.pb.Switch(cur, sel, cases, def, args...)
	j, _, js := g.newBlock(s, false)
	saved := len(g.pool)
	for i, b := range blocks {
		be, bst := g.region(b, states[i], budget/(targets+1))
		g.pool = g.pool[:saved]
		g.pb.Jump(be, j, g.argsFor(j, bst)...)
	}
	return j, js
}

// argsFor returns the args a jump to join block j passes from state st,
// following j's recorded parameter order.
func (g *gen) argsFor(j ir.Block, st state) []int {
	order := g.orders[j]
	args := make([]int, len(order))
	for k, i := range order {
		args[k] = st[i].id
	}
	return args
}

// finish ends block end with a hash of state es and the Vars, returned or
// passed to a tail call.
func (g *gen) finish(end ir.Block, es state) {
	h := g.konst(end, 64, 0x1234)
	for _, sl := range es {
		x := sl.id
		if sl.cls == clsI32 {
			x = g.add(end, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: x})
		}
		h = g.add(end, ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: h, Imm: 11})
		h = g.add(end, ir.Instruction{Op: ir.OpXor, Bits: 64, A: h, B: x})
	}
	for _, v := range g.vars {
		parts := 1
		if v.wide {
			parts = 2
		}
		for part := 0; part < parts; part++ {
			h = g.add(end, ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: h, Imm: 17})
			h = g.add(end, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: h, B: g.getVar(end, v, part)})
		}
	}
	g.m.Returns++
	if g.k.Tail && g.env.Leaf[2] != 0 && g.r.Intn(2) == 0 {
		g.m.HasTail++
		g.m.HasCall = true
		target := g.konst(end, 64, g.env.Leaf[2])
		g.pb.TailCall(end, target, h, g.anyI64(end, es))
		return
	}
	g.pb.Return(end, h)
}

// Generate builds a program from seed.
func Generate(seed int64, env Env, k Knobs) (*ir.SealedProgram, Meta, error) {
	g := &gen{r: rand.New(rand.NewSource(seed)), pb: ir.NewProgramBuilder(), env: env, k: k, cls: map[int]int{}, orders: map[ir.Block][]int{}}
	g.m.Seed = seed
	if k.MaxBlocks == 0 {
		g.k.MaxBlocks = 40
	}
	if k.MaxSlots == 0 {
		g.k.MaxSlots = 12
	}
	if env.Leaf == [5]uint64{} {
		g.k.Calls = false
	}
	if env.GoFn == [5]uint64{} {
		g.k.GoCalls = false
	}
	pb := g.pb
	entry := pb.Entry()
	var params []int
	for i := 0; i < 3; i++ {
		p := pb.Param(entry, ir.Scalar(64))
		g.cls[p] = clsI64
		params = append(params, p)
	}
	g.pool = append(g.pool, params...)
	nslots := g.r.Intn(g.k.MaxSlots-1) + 2
	var s state
	for i := 0; i < nslots; i++ {
		c := clsI64
		if g.k.FP && g.r.Intn(4) == 0 {
			c = clsF64
		} else if g.k.Narrow && g.r.Intn(5) == 0 {
			c = clsI32
		}
		base := params[g.r.Intn(3)]
		var id int
		switch c {
		case clsI64:
			id = g.add(entry, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: base, B: g.konst(entry, 64, uint64(i)*0x9e3779b97f4a7c15+1)})
		case clsI32:
			id = g.add(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: base})
		case clsF64:
			x := g.add(entry, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: base, B: g.konst(entry, 64, 0xfffff)})
			id = g.add(entry, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: x})
		}
		g.cls[id] = c
		s = append(s, slot{id: id, cls: c})
	}
	if g.k.Vars {
		nv := g.r.Intn(6)
		for i := 0; i < nv; i++ {
			init := g.anyI64(entry, s)
			if g.k.WideVars && g.r.Intn(3) == 0 {
				v := pb.Var(entry, ir.Scalar(128), init, g.anyI64(entry, s))
				g.vars = append(g.vars, variable{v: v, wide: true})
			} else {
				v := pb.Var(entry, ir.Scalar(64), init)
				g.vars = append(g.vars, variable{v: v})
			}
		}
		g.m.Vars = len(g.vars)
	}
	g.m.Slots = len(s)
	end, es := g.region(entry, s, g.k.MaxBlocks)
	g.finish(end, es)
	g.m.Blocks = g.blocks
	p, err := pb.Seal()
	return p, g.m, err
}

// Inputs returns n argument triples near the boundaries.
func Inputs(seed int64, n int) [][]uint64 {
	r := rand.New(rand.NewSource(seed ^ 0x5eed))
	out := make([][]uint64, 0, n)
	for len(out) < n {
		var in []uint64
		for i := 0; i < 3; i++ {
			var x uint64
			switch r.Intn(4) {
			case 0:
				x = r.Uint64()
			case 1:
				x = uint64(int64(r.Intn(64)) - 32)
			default:
				x = uint64(boundaries[r.Intn(len(boundaries))] + int64(r.Intn(9)) - 4)
			}
			in = append(in, x)
		}
		out = append(out, in)
	}
	return out
}
