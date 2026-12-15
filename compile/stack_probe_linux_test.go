//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// TestStackProbedForeignFrames binds and runs the 520- and 660-value
// reproducers (manyCallsBuild) as ContextForeign functions, whose frames
// of 4112 to 5300 bytes Bind refused before stack probes, at both tiers
// and through the SSA pipeline. They run on the thread stack, where their
// probes touch the guard page's side of the frame before SP moves.
func TestStackProbedForeignFrames(t *testing.T) {
	requireForeign(t)
	g := func(b *n.Builder) { b.Return(b.Add(b.Mul(b.Param(), b.Const(3)), b.Const(1))) }
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, g))
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
	for _, pipeline := range []string{"baseline", "optimized", "ssa"} {
		t.Run(pipeline, func(t *testing.T) {
			tier := compile.TierOptimized
			switch pipeline {
			case "baseline":
				tier = compile.TierBaseline
			case "ssa":
				compile.WithSSAPipeline(t)
			}
			for _, count := range []int{520, 660} {
				target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				b := n.NewBuilderFor(target, f)
				manyCallsBuild(callee, count)(b)
				u, err := b.Lower()
				if err != nil {
					t.Fatal(err)
				}
				if frame := u.Report().StackBytes(); frame <= 4096 {
					t.Fatalf("%d values: frame %d, want one above 4096", count, frame)
				}
				tmpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := tmpl.Bind(nil)
				if err != nil {
					t.Fatalf("%d values: bind: %v", count, err)
				}
				defer code.Close()
				got, err := code.Call()
				if err != nil {
					t.Fatal(err)
				}
				want := uintptr(0)
				for k := range count {
					want += uintptr(3*k + 1)
				}
				if got != want {
					t.Errorf("%d values: %d, want %d", count, got, want)
				}
			}
		})
	}
}
