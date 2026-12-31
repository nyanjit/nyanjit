package compile_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// Raw ProgramBuilder programs with real block parameters: phis, pass
// throughs, swaps, irreducible cycles, switches, mixed widths, floats.

type rgVal struct {
	id    int
	bits  uint8
	float bool
	param bool
	idx   int // parameter index when param
}

type rgGen struct {
	r      *rand.Rand
	pb     *ir.ProgramBuilder
	vals   map[int][]rgVal // by node
	fuel   int
	acc    int
	nB     int
	sigs   [][]uint8
	sigOf  []int
	blk    []ir.Block // by node
	pref   map[[2]int]rgVal
	idom   []int
	opts   rgOpts
	consts map[int]bool
}

type rgOpts struct {
	floats, narrow, vars, swaps bool
}

func (g *rgGen) node(kind, i int) int {
	switch kind {
	case 0:
		return 0
	case 1:
		return 1 + i
	case 2:
		return 1 + g.nB + i
	}
	return 1 + 2*g.nB
}

func (g *rgGen) avail(x int) []rgVal {
	var out []rgVal
	for d := x; d >= 0; d = g.idom[d] {
		out = append(out, g.vals[d]...)
		if d == 0 {
			break
		}
	}
	return out
}

func (g *rgGen) add(x int, ins ir.Instruction, float bool) rgVal {
	id := g.pb.Append(g.blk[x], ins)
	bits := ins.Bits
	v := rgVal{id: id, bits: bits, float: float}
	g.vals[x] = append(g.vals[x], v)
	return v
}

func (g *rgGen) konst(x int, bits uint8) rgVal {
	v := g.r.Uint64() >> g.r.IntN(64)
	if bits < 64 {
		v &= 1<<bits - 1
	}
	c := g.add(x, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: v}, false)
	g.consts[c.id] = true
	return c
}

// of returns an available value of x of the width, making a cast when there
// is none.
func (g *rgGen) of(x int, bits uint8, preferFloat bool) rgVal {
	var cands, floats []rgVal
	for _, v := range g.avail(x) {
		if v.bits == bits {
			cands = append(cands, v)
			if v.float {
				floats = append(floats, v)
			}
		}
	}
	if preferFloat && len(floats) != 0 && g.r.IntN(3) != 0 {
		return floats[g.r.IntN(len(floats))]
	}
	if len(cands) != 0 && g.r.IntN(6) != 0 {
		return cands[g.r.IntN(len(cands))]
	}
	all := g.avail(x)
	if len(all) == 0 || g.r.IntN(5) == 0 {
		return g.konst(x, bits)
	}
	src := all[g.r.IntN(len(all))]
	return g.add(x, ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: src.id}, false)
}

func (g *rgGen) widths() []uint8 {
	if g.opts.narrow {
		return []uint8{64, 64, 32, 32, 16, 8}
	}
	return []uint8{64, 64, 32}
}

func (g *rgGen) body(x int, count int) {
	r := g.r
	for range count {
		w := g.widths()[r.IntN(len(g.widths()))]
		switch k := r.IntN(10); {
		case k < 4:
			ops := []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpXor, ir.OpAnd, ir.OpOr}
			a, b := g.of(x, w, false), g.of(x, w, false)
			g.add(x, ir.Instruction{Op: ops[r.IntN(len(ops))], Bits: w, A: a.id, B: b.id}, false)
		case k == 4:
			a := g.of(x, g.widths()[r.IntN(len(g.widths()))], false)
			g.add(x, ir.Instruction{Op: ir.OpCastUnsigned, Bits: w, A: a.id}, false)
		case k < 8 && g.opts.floats:
			fw := uint8(64)
			if r.IntN(2) == 0 {
				fw = 32
			}
			switch r.IntN(3) {
			case 0:
				a := g.of(x, 64, false)
				g.add(x, ir.Instruction{Op: ir.OpFFromUnsigned, Bits: fw, A: a.id}, true)
			case 1:
				a, b := g.of(x, fw, true), g.of(x, fw, true)
				if a.float && b.float {
					g.add(x, ir.Instruction{Op: ir.OpFAdd, Bits: fw, A: a.id, B: b.id}, true)
				}
			case 2:
				a := g.of(x, fw, true)
				if a.float {
					g.add(x, ir.Instruction{Op: ir.OpFToUnsigned, Bits: 64, A: a.id}, false)
				}
			}
		case k == 8 && g.opts.vars:
			if r.IntN(2) == 0 {
				g.add(x, ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: g.acc}, false)
			} else {
				a := g.of(x, 64, false)
				g.pb.Append(g.blk[x], ir.Instruction{Op: ir.OpSet, Bits: 64, Type: ir.Scalar(64), Variable: g.acc, A: a.id})
			}
		default:
			g.konst(x, w)
		}
	}
}

// args picks the arguments of an edge from x to B j.
func (g *rgGen) args(x, j int) []int {
	sig := g.sigs[g.sigOf[j]]
	out := make([]int, len(sig))
	// Pass through: x is C k, whose B k has parameters.
	var own []rgVal
	if x > g.nB && x <= 2*g.nB {
		own = g.vals[g.idom[x]]
	}
	for i, bits := range sig {
		var choice *rgVal
		switch c := g.r.IntN(10); {
		case c < 4:
			// The same index of the own block's parameters, or a
			// swap with another of the width.
			var ps []rgVal
			for _, v := range own {
				if v.param && v.bits == bits && (v.idx == i || g.opts.swaps && g.r.IntN(3) == 0) {
					ps = append(ps, v)
				}
			}
			if len(ps) != 0 {
				v := ps[g.r.IntN(len(ps))]
				choice = &v
			}
		case c < 7:
			if v, ok := g.pref[[2]int{j, i}]; ok {
				choice = &v
			}
		}
		if choice == nil {
			v := g.of(x, bits, g.r.IntN(2) == 0)
			choice = &v
		}
		out[i] = choice.id
	}
	return out
}

func (g *rgGen) pick(x int, bits uint8) rgVal { return g.of(x, bits, false) }

type rgTerm struct {
	kind    int // 0 jump, 1 branch, 2 switch, 3 return
	targets []int
	other   int
}

func rgProgram(seed uint64, opts rgOpts) (*ir.SealedProgram, error) {
	r := rand.New(rand.NewPCG(seed, 0x5eed))
	g := &rgGen{r: r, pb: ir.NewProgramBuilder(), vals: map[int][]rgVal{}, pref: map[[2]int]rgVal{}, opts: opts, consts: map[int]bool{}}
	pb := g.pb
	g.nB = 2 + r.IntN(8)
	nSig := 1 + r.IntN(3)
	for range nSig {
		var sig []uint8
		for range r.IntN(6) {
			sig = append(sig, g.widths()[r.IntN(len(g.widths()))])
		}
		g.sigs = append(g.sigs, sig)
	}
	nodes := 2 + 2*g.nB
	g.blk = make([]ir.Block, nodes)
	g.blk[0] = pb.Entry()
	x := pb.Param(g.blk[0], abi.Word{Bits: 64})
	y := pb.Param(g.blk[0], abi.Word{Bits: 64})
	z := pb.Param(g.blk[0], abi.Word{Bits: 32})
	g.vals[0] = []rgVal{{id: x, bits: 64}, {id: y, bits: 64}, {id: z, bits: 32}}
	g.sigOf = make([]int, g.nB)
	for i := range g.nB {
		g.sigOf[i] = r.IntN(nSig)
		var types []ir.Type
		for _, b := range g.sigs[g.sigOf[i]] {
			types = append(types, ir.Scalar(b))
		}
		g.blk[g.node(1, i)] = pb.NewBlock(types...)
	}
	for i := range g.nB {
		g.blk[g.node(2, i)] = pb.NewBlock()
	}
	exit := g.node(3, 0)
	g.blk[exit] = pb.NewBlock(ir.Scalar(64))
	// Terminators of the entry and the Cs.
	terms := map[int]rgTerm{}
	bySig := map[int][]int{}
	for i := range g.nB {
		bySig[g.sigOf[i]] = append(bySig[g.sigOf[i]], i)
	}
	mk := func(canReturn bool) rgTerm {
		k := r.IntN(20)
		switch {
		case k < 6:
			return rgTerm{kind: 0, targets: []int{r.IntN(g.nB)}}
		case k < 13:
			return rgTerm{kind: 1, targets: []int{r.IntN(g.nB), r.IntN(g.nB)}}
		case k < 17 || !canReturn:
			s := g.sigOf[r.IntN(g.nB)]
			list := bySig[s]
			var ts []int
			for range 1 + r.IntN(12) {
				ts = append(ts, list[r.IntN(len(list))])
			}
			return rgTerm{kind: 2, targets: ts, other: list[r.IntN(len(list))]}
		}
		return rgTerm{kind: 3}
	}
	terms[0] = mk(false)
	for i := range g.nB {
		terms[g.node(2, i)] = mk(true)
	}
	succ := make([][]int, nodes)
	for n, t := range terms {
		for _, j := range t.targets {
			succ[n] = append(succ[n], g.node(1, j))
		}
		if t.kind == 2 {
			succ[n] = append(succ[n], g.node(1, t.other))
		}
	}
	for i := range g.nB {
		succ[g.node(1, i)] = []int{exit, g.node(2, i)}
	}
	// Dominators (Cooper, Harvey, Kennedy).
	order := []int{}
	seen := make([]bool, nodes)
	var dfs func(n int)
	dfs = func(n int) {
		seen[n] = true
		for _, s := range succ[n] {
			if !seen[s] {
				dfs(s)
			}
		}
		order = append(order, n)
	}
	dfs(0)
	rpo := make([]int, len(order))
	num := make([]int, nodes)
	for i := range num {
		num[i] = -1
	}
	for i, n := range order {
		rpo[len(order)-1-i] = n
	}
	for i, n := range rpo {
		num[n] = i
	}
	preds := make([][]int, nodes)
	for n := range succ {
		if num[n] < 0 {
			continue
		}
		for _, s := range succ[n] {
			preds[s] = append(preds[s], n)
		}
	}
	idom := make([]int, nodes)
	for i := range idom {
		idom[i] = -1
	}
	idom[0] = 0
	for changed := true; changed; {
		changed = false
		for _, n := range rpo[1:] {
			nd := -1
			for _, p := range preds[n] {
				if idom[p] < 0 {
					continue
				}
				if nd < 0 {
					nd = p
					continue
				}
				a, b := p, nd
				for a != b {
					for num[a] > num[b] {
						a = idom[a]
					}
					for num[b] > num[a] {
						b = idom[b]
					}
				}
				nd = a
			}
			if idom[n] != nd {
				idom[n], changed = nd, true
			}
		}
	}
	g.idom = idom
	// Entry body, Vars and preferred values.
	g.fuel = pb.Var(g.blk[0], ir.Scalar(64), g.add(0, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(1 + r.IntN(40))}, false).id)
	g.acc = pb.Var(g.blk[0], ir.Scalar(64), x)
	g.body(0, 2+r.IntN(6))
	for j := range g.nB {
		for i, bits := range g.sigs[g.sigOf[j]] {
			if r.IntN(2) == 0 {
				g.pref[[2]int{j, i}] = g.of(0, bits, r.IntN(2) == 0)
			}
		}
	}
	for _, n := range rpo {
		if n == 0 {
			continue
		}
		if n >= 1 && n <= g.nB {
			i := n - 1
			for k, b := range g.sigs[g.sigOf[i]] {
				g.vals[n] = append(g.vals[n], rgVal{id: pb.BlockParam(g.blk[n], k), bits: b, param: true, idx: k})
			}
		}
		if n == exit {
			g.vals[n] = append(g.vals[n], rgVal{id: pb.BlockParam(g.blk[n], 0), bits: 64, param: true})
		}
		g.body(n, r.IntN(5))
	}
	// Terminators.
	emitTerm := func(n int, t rgTerm) {
		b := g.blk[n]
		switch t.kind {
		case 0:
			pb.Jump(b, g.blk[g.node(1, t.targets[0])], g.args(n, t.targets[0])...)
		case 1:
			w := g.widths()[r.IntN(len(g.widths()))]
			a := g.pick(n, w)
			p := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchCondition(r.IntN(10)), Value: a.id, Immediate: int64(r.IntN(5))}
			if r.IntN(2) == 0 {
				c := g.pick(n, w)
				p.WithValue, p.Other = true, c.id
			}
			ta := g.args(n, t.targets[0])
			fa := g.args(n, t.targets[1])
			pb.Branch(b, p, g.blk[g.node(1, t.targets[0])], ta, g.blk[g.node(1, t.targets[1])], fa)
		case 2:
			w := g.widths()[r.IntN(len(g.widths()))]
			a := g.pick(n, w)
			sel := g.add(n, ir.Instruction{Op: ir.OpAnd, Bits: w, A: a.id, B: g.konst(n, w).id}, false)
			var cases []ir.Block
			for _, j := range t.targets {
				cases = append(cases, g.blk[g.node(1, j)])
			}
			// Every edge takes the same arguments.
			args := g.args(n, t.other)
			pb.Switch(b, sel.id, cases, g.blk[g.node(1, t.other)], args...)
		case 3:
			pb.Return(b, g.pick(n, 64).id)
		}
	}
	for _, n := range rpo {
		switch {
		case n == 0:
			emitTerm(0, terms[0])
		case n >= 1 && n <= g.nB:
			f := g.add(n, ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: g.fuel}, false)
			one := g.add(n, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}, false)
			f1 := g.add(n, ir.Instruction{Op: ir.OpSub, Bits: 64, A: f.id, B: one.id}, false)
			pb.Append(g.blk[n], ir.Instruction{Op: ir.OpSet, Bits: 64, Type: ir.Scalar(64), Variable: g.fuel, A: f1.id})
			out := g.pick(n, 64)
			p := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: f1.id}
			pb.Branch(g.blk[n], p, g.blk[exit], []int{out.id}, g.blk[g.node(2, n-1)], nil)
		case n == exit:
			e := g.vals[n][0]
			a := g.add(n, ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: g.acc}, false)
			res := g.add(n, ir.Instruction{Op: ir.OpXor, Bits: 64, A: e.id, B: a.id}, false)
			pb.Return(g.blk[n], res.id)
		default:
			emitTerm(n, terms[n])
		}
	}
	return pb.Seal()
}

func rgEnvRange(k string, lo, hi uint64) (uint64, uint64) {
	if v := os.Getenv(k); v != "" {
		var a, b uint64
		fmt.Sscanf(strings.ReplaceAll(v, ":", " "), "%d %d", &a, &b)
		return a, b
	}
	return lo, hi
}

// TestWasmRawParams runs raw programs with real block parameters at both
// tiers in node against irinterp: 400 seeds, or WASM_RAW_SEEDS=from:to.
// sameParams once looped forever on some of them (journal "Wasm: parameters
// that are the same as a value"). WASM_FUZZ_SHOW=tier/seed prints one
// listing.
func TestWasmRawParams(t *testing.T) {
	lo, hi := rgEnvRange("WASM_RAW_SEEDS", 0, 400)
	optsOf := rgOptsOf
	type item struct {
		name string
		seed uint64
		p    *ir.SealedProgram
		args [][3]uint64
	}
	compared, wrong, sealErr, lowerErr := 0, 0, 0, 0
	var bad []string
	tiers := []compile.Tier{compile.TierBaseline, compile.TierOptimized}
	for _, tier := range tiers {
		target := wasmTarget(t, tier)
		var items []item
		for seed := lo; seed < hi; seed++ {
			p, err := rgProgram(seed, optsOf(seed))
			if err != nil {
				sealErr++
				if os.Getenv("WASM_FUZZ_VERBOSE") != "" {
					t.Logf("seed %d: %v", seed, err)
				}
				continue
			}
			r := rand.New(rand.NewPCG(seed, 7))
			var args [][3]uint64
			for range 5 {
				args = append(args, [3]uint64{r.Uint64() >> r.IntN(64), r.Uint64() >> r.IntN(64), uint64(r.Uint32())})
			}
			args = append(args, [3]uint64{0, 0, 0}, [3]uint64{1, 2, 3}, [3]uint64{r.Uint64() & 7, r.Uint64() & 7, r.Uint64() & 7})
			items = append(items, item{fmt.Sprintf("%d/%d", tier, seed), seed, p, args})
		}
		for i := 0; i < len(items); i += 150 {
			chunk := items[i:min(i+150, len(items))]
			m := &wasm.Module{Pages: 1}
			var groups []wasmGroup
			var kept []item
			listings := map[string]string{}
			for k, it := range chunk {
				name := fmt.Sprintf("f%d", k)
				l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{name, it.p})
				if err != nil {
					lowerErr++
					t.Logf("%s: lower: %v", it.name, err)
					continue
				}
				if os.Getenv("WASM_FUZZ_SHOW") == it.name {
					t.Logf("%s listing:\n%s", it.name, l.listing)
				}
				listings[it.name] = l.listing
				if _, err := m.Add(l.function); err != nil {
					t.Errorf("%s: add: %v", it.name, err)
					bad = append(bad, it.name)
					continue
				}
				g := wasmGroup{}
				for _, a := range it.args {
					g.Calls = append(g.Calls, wasmCallOf(name, l.function.Signature, a[0], a[1], a[2]))
				}
				groups = append(groups, g)
				kept = append(kept, it)
			}
			module, err := m.Encode()
			if err != nil {
				t.Fatal(err)
			}
			replies := wasmRun(t, [][]byte{module}, groups)
			for k, it := range kept {
				if replies[k].Error != "" {
					t.Errorf("%s: %s", it.name, replies[k].Error)
					bad = append(bad, it.name)
					continue
				}
				failed := false
				for j, a := range it.args {
					want, err := irinterp.Run(it.p, a[:], &irinterp.Options{PointerBits: 32})
					if err != nil {
						continue
					}
					compared++
					got, err := replies[k].Calls[j].value(0)
					if err != nil || !want.Matches(got, 0) {
						wrong++
						if !failed {
							t.Logf("%s(%#x, %#x, %#x): got %#x (%v), want %v", it.name, a[0], a[1], a[2], got, err, want)
						}
						failed = true
					}
				}
				if failed {
					bad = append(bad, it.name)
				}
			}
		}
	}
	t.Logf("%d calls compared, %d wrong; seal errors %d, lower errors %d; bad: %v", compared, wrong, sealErr, lowerErr, bad)
	if wrong != 0 || len(bad) != 0 {
		t.Errorf("%d wrong calls in %d programs", wrong, len(bad))
	}
}

func rgOptsOf(seed uint64) rgOpts {
	m := seed % 4
	return rgOpts{floats: m&1 == 0 || seed%7 == 0, narrow: m&2 == 0, vars: seed%3 != 0, swaps: seed%5 != 0}
}
