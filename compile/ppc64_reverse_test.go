package compile_test

import (
	"fmt"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func ppcReverseInput(t *testing.T, width uint8, keepSource bool) *ir.Program {
	t.Helper()
	b := n.NewBuilder()
	x := b.ParamBits(width)
	y := b.CastUnsigned(b.ReverseBytes(x), 64)
	if keepSource {
		y = b.Xor(y, b.CastUnsigned(x, 64))
	}
	b.Return(y)
	return finishCrossAssembly(t, b)
}

func TestPPC64ReverseProfilesBothTiers(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
			for _, level := range []string{"power8", "power9", "power10"} {
				for _, w := range []uint8{16, 32, 64} {
					for _, keepSource := range []bool{false, true} {
						t.Run(fmt.Sprintf("tier%d/stack%d/%s/%d/keep%v", tier, stack, level, w, keepSource), func(t *testing.T) {
							target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: tier, CPU: abi.CPUProfile{Level: level}})
							if err != nil {
								t.Fatal(err)
							}
							unit, err := compile.Lower(target, ppcReverseInput(t, w, keepSource), compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack}})
							if err != nil {
								t.Fatal(err)
							}
							text, err := unit.Listing()
							if err != nil {
								t.Fatal(err)
							}
							for _, name := range []string{"brd ", "brw ", "brh "} {
								want := level == "power10" && (w == 64 && name == "brd " || w == 32 && name == "brw " || w == 16 && name == "brh ")
								if strings.Contains(text, name) != want {
									t.Fatalf("wrong reversal:\n%s", text)
								}
							}
							if unit.Report().CPU().Level != level {
								t.Fatal("incorrect reported CPU")
							}
						})
					}
				}
			}
		}
	}
}
