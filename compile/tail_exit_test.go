package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// An unconditional jump inside the function: arm64, loong64 and ppc64le b,
// amd64 and 386 jmp, riscv64 jal x0.
var localJump = regexp.MustCompile(`(?m)\s(b|jmp|jal x0,) 0x[0-9a-f]+$`)

// TestTailExitsInline checks that each tail call carries its own copy of
// the tail-call epilogue, and that a function leaving only through tail
// calls has no epilogue: no jump inside the function, and one frame leave
// per exit in the frame table.
func TestTailExitsInline(t *testing.T) {
	shapes := []struct {
		name  string
		exits int
		jumps bool // past baselineInlineExits, the rest stay shared
		build func(b *n.Builder)
	}{
		{"callThenTail", 1, false, func(b *n.Builder) {
			x := b.Param()
			v := b.CallC(b.Symbol("helper"), x)
			b.TailCallC(b.Symbol("other"), b.Add(v, x))
		}},
		{"twoTails", 2, false, func(b *n.Builder) {
			x := b.Param()
			l := b.NewLabel()
			v := b.CallC(b.Symbol("helper"), x)
			b.Branch(b.IsZero(v), l)
			b.TailCallC(b.Symbol("other"), b.Add(v, x))
			b.Bind(l)
			b.TailCallC(b.Symbol("third"), x)
		}},
		{"tailAndReturn", 2, false, func(b *n.Builder) {
			x := b.Param()
			l := b.NewLabel()
			v := b.CallC(b.Symbol("helper"), x)
			b.Branch(b.IsZero(v), l)
			b.TailCallC(b.Symbol("other"), b.Add(v, x))
			b.Bind(l)
			b.Return(x)
		}},
		{"manyTails", 18, true, func(b *n.Builder) {
			x := b.Param()
			v := b.CallC(b.Symbol("helper"), x)
			for k := range 17 {
				skip := b.NewLabel()
				b.Branch(b.CompareImmediate(v, ir.BranchNotEqual, int64(k)), skip)
				b.TailCallC(b.Symbol(fmt.Sprintf("tail%d", k)), x)
				b.Bind(skip)
			}
			b.TailCallC(b.Symbol("last"), v)
		}},
	}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, ctx := range []compile.Context{compile.ContextExternal, compile.ContextForeign} {
				for _, s := range shapes {
					b := n.NewBuilder()
					s.build(b)
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					f := compile.Func{ABI: abi.C, Context: ctx, PCRelativeSymbols: ctx == compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
					u, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: tier}, f)
					if err != nil {
						t.Errorf("%s %v %v %s: %v", arch, tier, ctx, s.name, err)
						continue
					}
					l, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					ft, err := u.FrameTable()
					if err != nil {
						t.Fatal(err)
					}
					leaves := 0
					for _, r := range ft.Rows[1:] {
						if r.CFAOffset == ft.Rows[0].CFAOffset {
							leaves++
						}
					}
					if jump := localJump.FindString(l); jump != "" && !s.jumps || leaves != s.exits {
						t.Errorf("%s %v %v %s: jump %q, %d frame leaves for %d exits\n%s", arch, tier, ctx, s.name, jump, leaves, s.exits, l)
					}
				}
			}
		}
	}
}
