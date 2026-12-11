package workload

import (
	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

// regionLateChains is the number of budget blocks on the way into each guest
// block of regionLate: block i is entered through regionLateChains[i] blocks
// laid out after every guest block, so the baseline engine reaches it only
// after searching that many predecessors back (Func.LateBlockSearchDepth,
// one less than the length).
var regionLateChains = [...]int{1, 1, 2, 3, 4, 5}

// regionLate is the shape of a translated region whose guest blocks are
// entered only through budget blocks that the layout puts after them, as a
// guest back edge becomes a jump to a block at the end of the function: n
// guest registers held in Vars, six guest blocks in a ring, each of which ends
// in a jump (and a branch two blocks on) to the first of a chain of one to
// five budget blocks that ends in the next guest block, a counter that every
// guest block decrements to end the run, and Vars declared with a constant in
// the guest blocks and the budget blocks. Every guest block but the first has
// only predecessors that come later in layout order. It takes two arguments,
// the second of which bounds the run to at most 16 guest blocks.
func regionLate(n int) *ir.SealedProgram {
	b := nyanjit.NewBuilder()
	p0, p1 := b.Param(), b.Param()
	m := max(n, 8)
	vars := make([]nyanjit.Var, m)
	for i := range vars {
		vars[i] = b.Var(b.Xor(b.Mul(p0, b.Const(uint64(2*i+3))), b.Add(p1, b.Const(uint64(i)))))
	}
	count := b.Var(b.Add(b.And(p1, b.Const(15)), b.Const(1)))
	budget := b.Var(b.Const(1 << 20))
	g := make([]nyanjit.Label, len(regionLateChains))
	chains := make([][]nyanjit.Label, len(g))
	for i := range g {
		g[i] = b.NewLabel()
		for k := 0; k < regionLateChains[i]; k++ {
			chains[i] = append(chains[i], b.NewLabel())
		}
	}
	exit := b.NewLabel()
	b.Jump(g[0])
	for i := range g {
		b.Bind(g[i])
		// The even blocks read every guest register first (a guest block's
		// dispatch), which a late entry state may cache; the odd ones leave
		// out the last two, which the entry state must then not cache.
		sum := b.Get(vars[0])
		for k, v := range vars[1:] {
			if i%2 == 0 || k+1 < m-2 {
				sum = b.Xor(sum, b.Get(v))
			}
		}
		b.Set(vars[(i+4)%m], b.Add(b.Get(vars[(i+4)%m]), b.And(sum, b.Const(1))))
		b.Set(count, b.Sub(b.Get(count), b.Const(1)))
		b.Branch(b.CompareImmediate(b.Get(count), ir.BranchEqual, 0), exit)
		x, y, z := vars[i%m], vars[(i+3)%m], vars[(i+5)%m]
		b.Set(z, b.Add(b.Get(z), b.Xor(b.Get(x), b.Get(y))))
		b.Set(x, b.Add(b.Get(x), b.Const(uint64(i+1))))
		if i >= 1 {
			// A declaration store in a block no edge reaches first, with
			// its own constant: the stores' order shows in their homes.
			b.Enter()
			d := b.Var(b.Const(uint64(0x1230 + 7*i)))
			b.Set(y, b.Add(b.Get(y), b.Get(d)))
			b.Leave()
		}
		b.Branch(b.CompareImmediate(b.And(b.Get(z), b.Const(3)), ir.BranchEqual, 0), chains[(i+2)%len(g)][0])
		b.Set(vars[(i+1)%m], b.Sub(b.Get(vars[(i+1)%m]), b.Get(z)))
		b.Jump(chains[(i+1)%len(g)][0])
	}
	b.Bind(exit)
	acc := b.Get(vars[0])
	for _, v := range vars[1:] {
		acc = b.Add(b.Xor(acc, b.Get(v)), b.Const(1))
	}
	b.Return(acc)
	// The budget blocks, after every guest block.
	for i := range g {
		for k, l := range chains[i] {
			b.Bind(l)
			b.Set(budget, b.Sub(b.Get(budget), b.Const(1)))
			v := vars[(i+k+1)%m]
			if k == 0 {
				// The first budget block of a chain has a declaration too,
				// allocated before the guest blocks laid out ahead of it.
				b.Enter()
				d := b.Var(b.Const(uint64(0x5670 + 11*i)))
				b.Set(v, b.Xor(b.Get(v), b.Get(d)))
				b.Leave()
			}
			b.Set(v, b.Add(b.Get(v), b.Get(vars[(i+k+2)%m])))
			if k+1 < len(chains[i]) {
				b.Jump(chains[i][k+1])
			} else {
				b.Jump(g[i])
			}
		}
	}
	return finish(b)
}
