package compile

import (
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// callLoop is wao's fib shape: two Vars that a loop carries around one C
// call. With inLoop false the loop has no call; the function calls once
// before it.
func callLoop(t *testing.T, inLoop bool) *ir.Program {
	b := builder.NewBuilder()
	// The call target has the emitting process's width, as on a 386 host.
	target, n := must(b.ConstBits(builder.NativeBits, 0x1000)), must(b.Param())
	a, k := must(b.Var(n)), must(b.Var(must(b.Const(0))))
	if !inLoop {
		mustDo(b.Set(a, must(b.CallC(target, must(b.Get(a))))))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	mustDo(b.Jump(loop))
	mustDo(b.Bind(loop))
	mustDo(b.Branch(must(b.IsZero(must(b.Get(a)))), done))
	step := must(b.Sub(must(b.Get(a)), must(b.Const(1))))
	if inLoop {
		step = must(b.CallC(target, step))
	}
	mustDo(b.Set(k, must(b.Add(must(b.Get(k)), step))))
	mustDo(b.Set(a, must(b.Sub(must(b.Get(a)), must(b.Const(1))))))
	mustDo(b.Jump(loop))
	mustDo(b.Bind(done))
	mustDo(b.Return(must(b.Get(k))))
	return codegenFinish(t, b)
}

// TestVarHomesAroundCallsInLoops checks that Vars live across a C call in a
// loop take preserved registers on every target, and that they stay in
// volatile registers when the only call is outside the loop or a managed
// call bridges it through Go, which clobbers the preserved registers.
func TestVarHomesAroundCallsInLoops(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "riscv64", "ppc64le", "loong64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C, Context: ContextExternal}))
		preserved := preservedAllocatable(target)
		for _, c := range []struct {
			inLoop, managed, want bool
		}{{true, false, true}, {false, false, false}, {true, true, false}} {
			p := callLoop(t, c.inLoop)
			plan := planVariableHomesWithCalls(p, target, nil, nil, false, c.managed, false, abi.StackPlatform)
			for id := range p.Variables {
				home := testVariableHome(t, plan, 0, id)
				if got := slices.Contains(preserved, physReg(home.Register)); got != c.want {
					t.Errorf("%s call in loop %v, managed %v: Var %d home %s, want preserved %v",
						arch, c.inLoop, c.managed, id, target.RegisterName(physReg(home.Register)), c.want)
				}
			}
		}
	}
}
