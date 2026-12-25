package compile_test

import (
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineVectorPinsLeaveVectorRegisters checks that pinned FP Vars
// leave vectors registers. On ppc64le a vector never takes the
// callee-saved FPRs (vectorLock), and pins counted against the whole FP
// bank once took every other one: at the default tier, which keeps these
// vectors native, the baseline engine panicked ("no register to evict",
// pscope differential seed 251) from 20 live FP Vars on.
func TestBaselineVectorPinsLeaveVectorRegisters(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "riscv64", "loong64", "ppc64le"} {
		for _, live := range []int{16, 20, 24, 28} {
			tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
			if err != nil {
				t.Fatal(err)
			}
			b := n.NewBuilderFor(tg, compile.Func{ABI: abi.C, Context: compile.ContextForeign,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			p := b.Param()
			vars := make([]n.Var, live)
			for i := range vars {
				vars[i] = b.Var(b.Float64(float64(i) + 0.5))
			}
			loop, done := b.NewLabel(), b.NewLabel()
			count := b.Var(b.Const(8))
			vec := b.Var(b.VLoad(ir.Vec(4, 32), b.Add(p, b.Const(32))))
			b.Bind(loop)
			for k := range 2 {
				for i := range vars {
					b.Set(vars[i], b.FAdd(b.Get(vars[i]), b.Get(vars[(i+k+1)%live])))
				}
			}
			load := func(off uint64) n.Value { return b.VLoad(ir.Vec(4, 32), b.Add(p, b.Const(off))) }
			x, y, z, w := load(48), load(64), load(80), load(96)
			b.Set(vec, b.FAdd(b.Get(vec), b.FAdd(b.FMul(x, y), b.FMul(z, w))))
			b.VStore(b.Add(p, b.Const(16)), b.Get(vec))
			left := b.Sub(b.Get(count), b.Const(1))
			b.Set(count, left)
			b.Branch(b.Compare(left, ir.BranchNotEqual, b.Const(0)), loop)
			b.Bind(done)
			sum := b.Get(vars[0])
			for i := 1; i < live; i++ {
				sum = b.FAdd(sum, b.Get(vars[i]))
			}
			b.Store64(p, b.FToSigned(sum, 64))
			b.Return(b.Const(0))
			name := fmt.Sprintf("%s/%d", arch, live)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s: %v", name, r)
					}
				}()
				if _, err := b.Lower(); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			}()
		}
	}
}
