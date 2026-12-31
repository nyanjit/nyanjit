package compile_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// zvGen: Builder programs whose values of every kind (64-, 32-, 16- and
// 8-bit integers, binary32 and binary64 floats, vectors, reinterpreted
// vectors, Var reads) cross nested branches, loops and switches.

type zvKind int

const (
	zvI64 zvKind = iota
	zvI32
	zvI16
	zvI8
	zvF32
	zvF64
	zvV32x4
	zvV64x2
	zvV8x16
	zvKinds
)

var zvVecType = map[zvKind]ir.Type{zvV32x4: ir.Vec(4, 32), zvV64x2: ir.Vec(2, 64), zvV8x16: ir.Vec(16, 8)}
var zvBits = map[zvKind]uint8{zvI64: 64, zvI32: 32, zvI16: 16, zvI8: 8, zvF32: 32, zvF64: 64}

type zvVal struct {
	v n.Value
	k zvKind
}

type zvGen struct {
	b      *n.Builder
	r      *rand.Rand
	vals   []zvVal
	vars   []zvVal // initial kind; Var in varv
	varv   []n.Var
	ctrs   []n.Var
	budget int
}

func (g *zvGen) pickKind(k zvKind) (zvVal, bool) {
	var c []zvVal
	for _, v := range g.vals {
		if v.k == k {
			c = append(c, v)
		}
	}
	if len(c) == 0 {
		return zvVal{}, false
	}
	if g.r.IntN(2) == 0 {
		return c[g.r.IntN(min(len(c), 3))], true
	}
	return c[g.r.IntN(len(c))], true
}

func (g *zvGen) int64v() n.Value {
	v, _ := g.pickKind(zvI64)
	return v.v
}

// as returns a value of kind k made from what there is.
func (g *zvGen) as(k zvKind) n.Value {
	if v, ok := g.pickKind(k); ok && g.r.IntN(4) != 0 {
		return v.v
	}
	b := g.b
	x := g.int64v()
	switch k {
	case zvI64:
		return x
	case zvI32, zvI16, zvI8:
		return b.CastUnsigned(x, zvBits[k])
	case zvF32:
		return b.FFromUnsigned(x, 32)
	case zvF64:
		return b.FFromUnsigned(x, 64)
	}
	t := zvVecType[k]
	return b.Splat(t, b.CastUnsigned(x, uint8(t.LaneBits)))
}

func (g *zvGen) toI64(v zvVal) n.Value {
	b := g.b
	switch v.k {
	case zvI64:
		return v.v
	case zvI32, zvI16, zvI8:
		return b.CastUnsigned(v.v, 64)
	case zvF32, zvF64:
		return b.FToUnsigned(v.v, 64)
	}
	return b.CastUnsigned(b.ExtractLane(v.v, uint16(g.r.IntN(int(zvVecType[v.k].Lanes)))), 64)
}

func (g *zvGen) step() {
	b, r := g.b, g.r
	k := zvKind(r.IntN(int(zvKinds)))
	var v n.Value
	switch {
	case k <= zvI8:
		x, y := g.as(k), g.as(k)
		switch r.IntN(6) {
		case 0:
			v = b.Add(x, y)
		case 1:
			v = b.Mul(x, y)
		case 2:
			v = b.Xor(x, y)
		case 3:
			v = b.Sub(x, y)
		case 4:
			v = b.Select(b.CompareValue(x, ir.BranchCondition(r.IntN(10)), y), x, y)
		default:
			// A narrowing to the value's own width, or another.
			v = b.CastUnsigned(g.toI64(g.anyVal()), zvBits[k])
		}
	case k <= zvF64:
		x, y := g.as(k), g.as(k)
		if r.IntN(2) == 0 {
			v = b.FAdd(x, y)
		} else {
			v = b.FMax(x, y)
		}
	default:
		t := zvVecType[k]
		switch r.IntN(4) {
		case 0:
			v = b.Add(g.as(k), g.as(k))
		case 1:
			v = b.Xor(g.as(k), g.as(k))
		case 2:
			// A reinterpretation of another vector: a copy.
			other := zvV32x4 + zvKind(r.IntN(3))
			v = b.Reinterpret(t, g.as(other))
		default:
			v = b.InsertLane(g.as(k), uint16(r.IntN(int(t.Lanes))), b.CastUnsigned(g.int64v(), uint8(t.LaneBits)))
		}
	}
	if r.IntN(5) == 0 && len(g.varv) != 0 {
		i := r.IntN(len(g.varv))
		g.vals = append(g.vals, zvVal{b.Get(g.varv[i]), g.vars[i].k})
	}
	g.vals = append(g.vals, zvVal{v, k})
	g.budget--
}

func (g *zvGen) anyVal() zvVal { return g.vals[g.r.IntN(len(g.vals))] }

func (g *zvGen) setVar() {
	if len(g.varv) == 0 {
		return
	}
	i := g.r.IntN(len(g.varv))
	g.b.Set(g.varv[i], g.as(g.vars[i].k))
}

func (g *zvGen) cond() n.Value {
	b, r := g.b, g.r
	k := zvKind(r.IntN(4))
	_ = b
	return g.as(k)
}

func (g *zvGen) arm(depth int) bool {
	before := len(g.vals)
	g.body(depth)
	if g.r.IntN(3) == 0 {
		g.setVar()
	}
	returned := false
	if g.r.IntN(6) == 0 {
		g.b.Return(g.result())
		returned = true
	}
	g.vals = g.vals[:before]
	return returned
}

func (g *zvGen) result() n.Value {
	b := g.b
	res := g.int64v()
	for range 3 {
		res = b.Add(b.Mul(res, b.ConstBits(64, 31)), g.toI64(g.anyVal()))
	}
	return res
}

func (g *zvGen) body(depth int) {
	b, r := g.b, g.r
	for range 1 + r.IntN(4) {
		if g.budget <= 0 || depth >= 4 || r.IntN(3) == 0 {
			for range 1 + r.IntN(3) {
				g.step()
			}
			continue
		}
		switch r.IntN(4) {
		case 0:
			other, join := b.NewLabel(), b.NewLabel()
			x := g.cond()
			b.Branch(b.CompareImmediate(x, ir.BranchCondition(r.IntN(10)), int64(r.IntN(4))), other)
			if !g.arm(depth + 1) {
				b.Jump(join)
			}
			b.Bind(other)
			g.arm(depth + 1)
			b.Bind(join)
		case 1:
			skip := b.NewLabel()
			x := g.cond()
			b.Branch(b.CompareImmediate(x, ir.BranchCondition(r.IntN(10)), int64(r.IntN(4))), skip)
			g.arm(depth + 1)
			b.Bind(skip)
		case 2:
			if depth >= len(g.ctrs) {
				g.step()
				continue
			}
			c := g.ctrs[depth]
			b.Set(c, b.ConstBits(64, 0))
			head, done := b.NewLabel(), b.NewLabel()
			b.Bind(head)
			b.Branch(b.CompareImmediate(b.Get(c), ir.BranchAboveEqual, int64(1+r.IntN(4))), done)
			before := len(g.vals)
			g.body(depth + 1)
			g.setVar()
			g.vals = g.vals[:before]
			b.Set(c, b.Add(b.Get(c), b.ConstBits(64, 1)))
			b.Jump(head)
			b.Bind(done)
		case 3:
			cases := 2 + r.IntN(4)
			if r.IntN(2) == 0 {
				cases = 8 + r.IntN(6)
			}
			sel := b.And(g.int64v(), b.ConstBits(64, 15))
			var labels []n.Label
			targets := make([]n.Label, cases)
			for i := range targets {
				if i > 0 && r.IntN(4) == 0 {
					targets[i] = targets[r.IntN(i)]
					continue
				}
				labels = append(labels, b.NewLabel())
				targets[i] = labels[len(labels)-1]
			}
			otherwise, join := b.NewLabel(), b.NewLabel()
			b.Switch(sel, targets, otherwise)
			for _, l := range labels {
				b.Bind(l)
				if !g.arm(depth + 1) {
					b.Jump(join)
				}
			}
			b.Bind(otherwise)
			g.arm(depth + 1)
			b.Bind(join)
		}
	}
}

func zvProgram(seed uint64) (*ir.SealedProgram, error) {
	r := rand.New(rand.NewPCG(seed, 77))
	b := n.NewBuilder()
	g := &zvGen{b: b, r: r, budget: 20 + r.IntN(30)}
	for range 3 {
		g.vals = append(g.vals, zvVal{b.ParamBits(64), zvI64})
	}
	for range 2 + r.IntN(4) {
		g.step()
	}
	for range r.IntN(4) {
		k := zvKind(r.IntN(int(zvKinds)))
		g.vars = append(g.vars, zvVal{k: k})
		g.varv = append(g.varv, b.Var(g.as(k)))
	}
	for range 3 {
		g.ctrs = append(g.ctrs, b.Var(b.ConstBits(64, 0)))
	}
	g.body(0)
	res := g.result()
	for i, v := range g.varv {
		res = b.Add(res, g.toI64(zvVal{b.Get(v), g.vars[i].k}))
	}
	b.Return(res)
	return b.Finish()
}

// TestWasmVectorFuzz runs Builder programs whose values of every kind
// (narrow integers, floats, vectors, Var reads) cross blocks, at both tiers
// in node against irinterp: 300 seeds, or WASM_VEC_SEEDS=from:to.
func TestWasmVectorFuzz(t *testing.T) {
	lo, hi := rgEnvRange("WASM_VEC_SEEDS", 0, 300)
	type item struct {
		name string
		p    *ir.SealedProgram
		args [][3]uint64
	}
	compared, wrong, buildErr := 0, 0, 0
	var bad []string
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target := wasmTarget(t, tier)
		var items []item
		for seed := lo; seed < hi; seed++ {
			p, err := zvProgram(seed)
			if err != nil {
				buildErr++
				if os.Getenv("WASM_FUZZ_VERBOSE") != "" {
					t.Logf("seed %d: %v", seed, err)
				}
				continue
			}
			r := rand.New(rand.NewPCG(seed, 9))
			var args [][3]uint64
			for range 5 {
				args = append(args, [3]uint64{r.Uint64() >> r.IntN(64), r.Uint64() >> r.IntN(64), r.Uint64() >> r.IntN(64)})
			}
			args = append(args, [3]uint64{0, 0, 0}, [3]uint64{1, 2, 3}, [3]uint64{r.Uint64() & 7, r.Uint64() & 7, r.Uint64() & 7})
			items = append(items, item{fmt.Sprintf("%d/%d", tier, seed), p, args})
		}
		for i := 0; i < len(items); i += 150 {
			chunk := items[i:min(i+150, len(items))]
			m := &wasm.Module{Pages: 1}
			var groups []wasmGroup
			var kept []item
			for k, it := range chunk {
				name := fmt.Sprintf("f%d", k)
				l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{name, it.p})
				if err != nil {
					t.Logf("%s: lower: %v", it.name, err)
					continue
				}
				if os.Getenv("WASM_FUZZ_SHOW") == it.name {
					t.Logf("%s listing:\n%s", it.name, l.listing)
				}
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
	t.Logf("%d calls compared, %d wrong; build errors %d; bad: %v", compared, wrong, buildErr, bad)
	if wrong != 0 || len(bad) != 0 {
		t.Errorf("%d wrong calls in %d programs", wrong, len(bad))
	}
}
