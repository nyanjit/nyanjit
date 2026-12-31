package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestWasmBranchReuse is nyanheft's reproducer and its switch variants: a
// block's later way out reads v after an earlier way's code reused v's
// released local. Every way out must start from the block's own
// definitions, or RegStackify drops v's local.set.
func TestWasmBranchReuse(t *testing.T) {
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
	b := builder.NewBuilder()
	p := must(b.ParamBits(64))
	q := must(b.ParamBits(64))
	v := must(b.Xor(p, q))
	m := must(b.And(v, must(b.ConstBits(64, 4095))))
	big := b.NewLabel()
	pred, err := b.Compare(m, ir.BranchAboveEqual, must(b.ConstBits(64, 4096)))
	check(err)
	check(b.Branch(pred, big))
	check(b.Return(must(b.Add(v, must(b.ConstBits(64, 8))))))
	check(b.Bind(big))
	x := must(b.Mul(m, m))
	check(b.Return(must(b.Mul(x, x))))
	branch, err := b.Finish()
	check(err)
	// A switch of n cases whose code reuses released locals, and a
	// default that reads v: three cases lower to a chain of branches,
	// eight to a br_table.
	switched := func(n int) *ir.SealedProgram {
		b := builder.NewBuilder()
		p := must(b.ParamBits(64))
		q := must(b.ParamBits(64))
		v := must(b.Xor(p, q))
		m := must(b.And(v, must(b.ConstBits(64, 15))))
		var labels []builder.Label
		for range n + 1 {
			labels = append(labels, b.NewLabel())
		}
		check(b.Switch(m, labels[:n], labels[n]))
		for k, label := range labels[:n] {
			check(b.Bind(label))
			x := must(b.Mul(m, must(b.Add(m, must(b.ConstBits(64, uint64(k)+1))))))
			check(b.Return(must(b.Mul(x, x))))
		}
		check(b.Bind(labels[n]))
		check(b.Return(must(b.Add(v, must(b.ConstBits(64, 8))))))
		program, err := b.Finish()
		check(err)
		return program
	}
	operands := [][2]uint64{{0, 0}, {0xfff, 0x1000}}
	for k := range uint64(16) {
		operands = append(operands, [2]uint64{0x1122334455667780 + k, 0})
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		wasmCheck(t, tier, []wasmCase{
			{name: "branch", program: branch, operands: operands},
			{name: "switch3", program: switched(3), operands: operands},
			{name: "switch8", program: switched(8), operands: operands},
		})
	}
}
