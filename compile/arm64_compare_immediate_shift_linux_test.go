//go:build linux && arm64

package compile_test

import (
	"fmt"
	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
	"strings"
	"testing"
)

func TestARM64CompareImmediateShiftExecution(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, k := range []int64{4096, 4095 << 12, -4096, -(4095 << 12)} {
			for cond := ir.BranchEqual; cond <= ir.BranchAbove; cond++ {
				t.Run(fmt.Sprintf("%v/%d/%d", tier, k, cond), func(t *testing.T) {
					b := n.NewBuilder()
					x := b.ParamBits(64)
					yes := b.NewLabel()
					b.Branch(b.CompareImmediate(x, cond, k), yes)
					b.Return(b.Const(0))
					b.Bind(yes)
					b.Return(b.Const(1))
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
					if err != nil {
						t.Fatal(err)
					}
					listing, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					op := "cmp "
					if k < 0 {
						op = "cmn "
					}
					if !strings.Contains(listing, op) || !strings.Contains(listing, "lsl #12") {
						t.Fatalf("missing shifted compare:\n%s", listing)
					}
					tpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					for _, v := range []uint64{uint64(k - 1), uint64(k), uint64(k + 1), 0, 1 << 63, ^uint64(0)} {
						want, err := irinterp.Run(p, []uint64{v}, nil)
						if err != nil {
							t.Fatal(err)
						}
						got, err := code.Call(uintptr(v))
						if err != nil || !want.Matches(uint64(got), 0) {
							t.Fatalf("input=%x got=%x want=%+v err=%v\n%s", v, got, want, err, listing)
						}
					}
				})
			}
		}
	}
}
