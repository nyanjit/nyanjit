//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestLateBlockExecution runs region-late at both tiers, every search depth
// that changes its code, with and without the dead initial values, and at
// several sizes, and compares each result with the interpreter's. Its guest
// blocks are entered through budget blocks the layout puts after them, so
// the run goes through every block the engine allocates out of layout order
// and every spliced declaration store.
func TestLateBlockExecution(t *testing.T) {
	ran := 0
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{24, 12, 8} {
			p := lateWorkload(t, "region-late", n)
			for _, depth := range []int{0, 1, 2, 4, 6} {
				for _, skip := range []bool{false, true} {
					name := fmt.Sprintf("tier%d/n%d/depth%d/skip%v", tier, n, depth, skip)
					f := lateFunc(depth)
					f.SkipDeadVarInitializers = skip
					u, err := compile.Lower(target, p, f)
					if err != nil {
						t.Errorf("%s: %v", name, err)
						continue
					}
					template, err := u.Template()
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					code, err := template.Bind(nil)
					if errors.Is(err, compile.ErrBackendLimit) && n > 8 {
						continue // 386 bounds a native frame at 240 bytes: only the smallest size runs there
					}
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					ran++
					for a := uint64(0); a < 40; a++ {
						args := []uint64{a*0x9e3779b97f4a7c15 + 1, a * 5}
						if p.Arity() != 2 {
							t.Fatalf("arity %d", p.Arity())
						}
						words := execution.Words(uintptr(args[0]), uintptr(args[1]))
						if bits := paramBits(p); bits[0] == 64 && bits[1] == 64 {
							words = execution.Words(args[0], args[1])
						}
						lo, hi, err := code.CallPair(words...)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						want, err := irinterp.Run(p, args, nil)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						if got := execution.Wide(lo, hi); !want.Matches(got, 0) {
							t.Errorf("%s args %#x: native %#x, interpreter %v", name, args, got, want)
							break
						}
					}
					code.Close()
				}
			}
		}
	}
	if ran == 0 {
		t.Fatal("nothing ran")
	}
}

func paramBits(p interface{ Instructions() []ir.Instruction }) []uint8 {
	var bits []uint8
	for _, i := range p.Instructions() {
		if i.Op == ir.OpParam {
			bits = append(bits, i.ValueType().LaneBits)
		}
	}
	return bits
}
