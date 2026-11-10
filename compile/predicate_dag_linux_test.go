//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestSharedPredicateDAGExecution(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, harden := range []bool{false, true} {
			for _, shape := range []string{"repeated", "diamond", "compare-diamond", "true", "false", "wide", "float", "overflow"} {
				t.Run(fmt.Sprintf("tier%d/harden%v/%s", tier, harden, shape), func(t *testing.T) {
					b := n.NewBuilder()
					x, y := b.Param(), b.Param()
					a, c := b.IsZero(b.And(x, b.Const(1))), b.IsZero(b.And(x, b.Const(2)))
					p := b.IsZero(b.And(x, b.Const(4)))
					switch shape {
					case "repeated":
						for range 10 {
							p = p.And(p)
						}
					case "diamond":
						p = a.And(p).Or(c.And(p))
					case "compare-diamond":
						p = b.CompareImmediate(x, ir.BranchAbove, 7)
						p = b.CompareImmediate(x, ir.BranchBelow, 3).And(p).Or(b.CompareImmediate(y, ir.BranchAbove, 5).And(p))
					case "true":
						p = p.Or(p.Not())
					case "false":
						p = p.And(p.Not())
					case "wide":
						p = b.Compare(x, ir.BranchAbove, y)
						p = p.And(p)
					case "float":
						p = b.FComparePredicate(x, ir.FloatLess, y)
						p = p.Or(p)
					case "overflow":
						p = b.Overflow(b.Add(x, y))
						p = p.And(p)
					}
					yes := b.NewLabel()
					b.Branch(p, yes)
					b.Return(b.Const(0))
					b.Bind(yes)
					b.Return(b.Const(1))
					program, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					code, err := n.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Harden: harden})
					if harden && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") {
						if err == nil {
							code.Close()
							t.Fatal("hardened control flow accepted")
						}
						t.Skip("target has no speculation barrier")
					}
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					for _, x := range []uint64{0, 1, 2, 3, 4, 7, 8, 1 << 40, ^uint64(0), 1<<63 - 1} {
						for _, y := range []uint64{0, 1, 1 << 40, ^uint64(0)} {
							want := uint64(0)
							truth := false
							switch shape {
							case "repeated":
								truth = x&4 == 0
							case "diamond":
								truth = (x&1 == 0 || x&2 == 0) && x&4 == 0
							case "compare-diamond":
								truth = (x < 3 || y > 5) && x > 7
							case "true":
								truth = true
							case "false":
								truth = false
							case "wide":
								truth = x > y
							case "float":
								truth = math.Float64frombits(x) < math.Float64frombits(y)
							case "overflow":
								sum := x + y
								truth = (^(x^y)&(x^sum))>>63 != 0
							}
							if truth {
								want = 1
							}
							checkedIndexResult(t, code, want, x, y)
						}
					}
				})
			}
		}
	}
}

func BenchmarkSharedPredicateDAG(b *testing.B) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, depth := range []int{0, 10} {
			b.Run(fmt.Sprintf("tier%d/depth%d", tier, depth), func(b *testing.B) {
				builder := n.NewBuilder()
				p := builder.CompareImmediate(builder.Param(), ir.BranchAbove, 7)
				for range depth {
					p = p.And(p)
				}
				yes := builder.NewLabel()
				builder.Branch(p, yes)
				builder.Return(builder.Const(0))
				builder.Bind(yes)
				builder.Return(builder.Const(1))
				source, err := builder.Finish()
				if err != nil {
					b.Fatal(err)
				}
				target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := compile.Lower(target, source, compile.Func{ABI: abi.C}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
