//go:build linux

package compile_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestPairedComparisonInvalidatesFollowingPredicateFacts(t *testing.T) {
	for _, operation := range []string{"add", "sub", "mul"} {
		for _, combine := range []string{"and", "or", "not-and", "not-or"} {
			for _, leaf := range []string{"false", "true", "value", "carry"} {
				b := n.NewBuilder()
				x, y := b.Param(), b.Param()
				constant := b.Const(126)
				value := b.Add(constant, x)
				if operation == "sub" {
					value = b.Sub(constant, x)
				}
				if operation == "mul" {
					value = b.Mul(constant, x)
				}
				first := b.Overflow(value)
				var second n.Predicate
				switch leaf {
				case "false":
					second = b.IsNegative(b.SignExtend(b.ConstBits(16, 0x406d), 16))
				case "true":
					second = b.IsNegative(b.SignExtend(b.ConstBits(16, 0xc06d), 16))
				case "value":
					second = b.CompareImmediate(y, ir.BranchEqual, 5)
				case "carry":
					second = b.Compare(value, ir.BranchBelow, x)
				}
				var predicate n.Predicate
				switch combine {
				case "and":
					predicate = first.And(second)
				case "or":
					predicate = first.Or(second)
				case "not-and":
					predicate = first.Not().And(second)
				case "not-or":
					predicate = first.Not().Or(second)
				}
				yes := b.NewLabel()
				b.Branch(predicate, yes)
				b.Return(b.Const(11))
				b.Bind(yes)
				b.Return(b.Const(29))
				program, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					for _, harden := range []bool{false, true} {
						t.Run(fmt.Sprintf("%s/%s/%s/tier%d/harden%v", operation, combine, leaf, tier, harden), func(t *testing.T) {
							code, err := n.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Harden: harden})
							if harden && errors.Is(err, compile.ErrUnsupported) {
								t.Skip(err)
							}
							if err != nil {
								t.Fatal(err)
							}
							defer code.Close()
							for _, x := range []uint64{0, 1, 125, 126, 127, 1<<63 - 1, 1 << 63, ^uint64(0)} {
								for _, y := range []uint64{0, 5, ^uint64(0)} {
									want, err := irinterp.Run(program, []uint64{x, y}, nil)
									if err != nil {
										t.Fatal(err)
									}
									lo, hi, err := code.CallPair(execution.Words(x, y)...)
									got := uint64(lo)
									if strconv.IntSize == 32 {
										got = execution.Wide(lo, hi)
									}
									if err != nil || !want.Matches(got, 0) {
										t.Fatalf("x %#x y %#x: got %d, error %v; want %s", x, y, got, err, want)
									}
								}
							}
						})
					}
				}
			}
		}
	}
}
