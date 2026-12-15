//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// edgeImmediates are constants at the edges of every target's compare, add,
// sub and logical immediate encodings, including those whose negation or
// complement is not representable or not encodable (MinInt64, MinInt32,
// -4096 and -0xfff000 for cmn/sub, 0x8000 and -0x8000 for si16/ui16).
var edgeImmediates = []uint64{
	0, 1, 2, 0x7ff, 0x800, 0xfff, 0x1000, 0x1001, 0xfff000, 0x1000000, 0x1234 << 48,
	^uint64(0), ^uint64(0x7ff), ^uint64(0x800), ^uint64(0xfff), ^uint64(0xfff) - 1, ^uint64(0xfff000) + 1, ^uint64(0x1000000) + 1,
	0x7fff, 0x8000, 0xffff, 0x10000, ^uint64(0x7fff), ^uint64(0x8000), ^uint64(0xffff),
	0x7fffffff, 0x80000000, 0x80000001, 0xffffffff, 0x100000000, 0xffffffff00000000, ^uint64(0x7fffffff), ^uint64(0x80000000),
	1<<63 - 1, 1 << 63, 1<<63 + 1, 1<<63 + 0x1000, 0xffff0000ffff0000,
}

var edgeInputs = []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 1<<63 - 1, 1 << 63, 1<<63 + 1, ^uint64(0), 0x1234 << 48, 0xfff, 0x1000, 0xffffffff00000000}

type edgeTier struct {
	name string
	spec compile.TargetSpec
	ssa  bool
}

func TestImmediateEdgeDifferential(t *testing.T) {
	requireForeign(t)
	tiers := []edgeTier{{"baseline", compile.TargetSpec{Tier: compile.TierBaseline}, false}, {"ssa", compile.TargetSpec{}, true}}
	failures, cases := 0, 0
	for _, tier := range tiers {
		if tier.ssa {
			compile.WithSSAPipeline(t)
		}
		for _, width := range []uint8{64, 32} {
			mask := ^uint64(0)
			if width < 64 {
				mask = 1<<width - 1
			}
			type form struct {
				name  string
				build func(b *n.Builder, x n.Value, c n.Value, cond ir.BranchCondition, swap bool) n.Value
			}
			branch := func(b *n.Builder, x, c n.Value, cond ir.BranchCondition, swap bool) n.Value {
				yes, no := b.NewLabel(), b.NewLabel()
				l, r := x, c
				if swap {
					l, r = c, x
				}
				b.Branch(b.Compare(l, cond, r), yes)
				b.Jump(no)
				b.Bind(yes)
				b.Return(b.Const(1))
				b.Bind(no)
				return b.Const(0)
			}
			value := func(b *n.Builder, x, c n.Value, cond ir.BranchCondition, swap bool) n.Value {
				l, r := x, c
				if swap {
					l, r = c, x
				}
				return b.CastUnsigned(b.PredicateValue(b.Compare(l, cond, r), width), 64)
			}
			type job struct {
				name  string
				build func(b *n.Builder, x, c n.Value, cond ir.BranchCondition, swap bool) n.Value
				cond  ir.BranchCondition
				swap  bool
			}
			var jobs []job
			for cond := ir.BranchEqual; cond <= ir.BranchAbove; cond++ {
				for _, swap := range []bool{false, true} {
					jobs = append(jobs, job{fmt.Sprintf("branch/%d/%v", cond, swap), branch, cond, swap}, job{fmt.Sprintf("value/%d/%v", cond, swap), value, cond, swap})
				}
			}
			extra := map[string]func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value{
				"branchAnd": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					yes, no := b.NewLabel(), b.NewLabel()
					b.Branch(b.Compare(x, cond, c).And(b.Compare(x, ir.BranchNotEqual, b.ConstBits(width, 3))), yes)
					b.Jump(no)
					b.Bind(yes)
					b.Return(b.Const(1))
					b.Bind(no)
					return b.Const(0)
				},
				"branchOr": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					yes, no := b.NewLabel(), b.NewLabel()
					b.Branch(b.Compare(x, ir.BranchEqual, b.ConstBits(width, 3)).Or(b.Compare(x, cond, c)), yes)
					b.Jump(no)
					b.Bind(yes)
					b.Return(b.Const(1))
					b.Bind(no)
					return b.Const(0)
				},
				"valueAnd": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					return b.CastUnsigned(b.PredicateValue(b.Compare(x, cond, c).Or(b.Compare(x, ir.BranchEqual, b.ConstBits(width, 3))), width), 64)
				},
				"compareValue": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					return b.CastUnsigned(b.CompareValue(x, cond, c), 64)
				},
				"valueBranch": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					v := b.CompareValue(x, cond, c)
					yes, no := b.NewLabel(), b.NewLabel()
					b.Branch(b.Compare(v, ir.BranchNotEqual, b.ConstBits(width, 0)), yes)
					b.Jump(no)
					b.Bind(yes)
					b.Return(b.Const(1))
					b.Bind(no)
					return b.Const(0)
				},
				"select": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					return b.CastUnsigned(b.Select(b.CompareValue(x, cond, c), x, b.ConstBits(width, 7)), 64)
				},
				"computedBranch": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					y := b.Add(x, b.ConstBits(width, 1))
					yes, no := b.NewLabel(), b.NewLabel()
					b.Branch(b.Compare(y, cond, c), yes)
					b.Jump(no)
					b.Bind(yes)
					b.Return(b.Const(1))
					b.Bind(no)
					return b.Const(0)
				},
				"sharedBranchValue": func(b *n.Builder, x, c n.Value, cond ir.BranchCondition) n.Value {
					p := b.Compare(x, cond, c)
					yes, no := b.NewLabel(), b.NewLabel()
					v := b.CastUnsigned(b.PredicateValue(p, width), 64)
					b.Branch(p, yes)
					b.Jump(no)
					b.Bind(yes)
					b.Return(b.Add(v, b.Const(10)))
					b.Bind(no)
					return v
				},
			}
			for name, f := range extra {
				f := f
				for cond := ir.BranchEqual; cond <= ir.BranchAbove; cond++ {
					jobs = append(jobs, job{fmt.Sprintf("%s/%d", name, cond), func(b *n.Builder, x, c n.Value, cond ir.BranchCondition, _ bool) n.Value {
						return f(b, x, c, cond)
					}, cond, false})
				}
			}
			for name, f := range map[string]func(b *n.Builder, x, y n.Value) n.Value{
				"add": (*n.Builder).Add, "sub": (*n.Builder).Sub, "and": (*n.Builder).And, "or": (*n.Builder).Or, "xor": (*n.Builder).Xor,
			} {
				f := f
				for _, swap := range []bool{false, true} {
					jobs = append(jobs, job{name + fmt.Sprint("/", swap), func(b *n.Builder, x, c n.Value, _ ir.BranchCondition, swap bool) n.Value {
						if swap {
							return b.CastUnsigned(f(b, c, x), 64)
						}
						return b.CastUnsigned(f(b, x, c), 64)
					}, 0, swap})
				}
			}
			for _, j := range jobs {
				for _, k := range edgeImmediates {
					k &= mask
					b := n.NewBuilder()
					x := b.ParamBits(width)
					c := b.ConstBits(width, k)
					b.Return(j.build(b, x, c, j.cond, j.swap))
					program, err := b.Finish()
					if err != nil {
						t.Fatalf("%s %s w%d k=%#x: %v", tier.name, j.name, width, k, err)
					}
					cases++
					tpl, err := lowerTemplate(program, tier.spec, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
					if err != nil {
						failures++
						t.Errorf("%s %s w%d k=%#x: %v", tier.name, j.name, width, k, err)
						continue
					}
					code, err := tpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					for _, in := range edgeInputs {
						in &= mask
						want, err := irinterp.Run(program, []uint64{in}, nil)
						if err != nil {
							t.Fatal(err)
						}
						lo, hi, err := code.CallPair(execution.Words(compareWordArgument(width, in))...)
						if err != nil || !want.Matches(uint64(execution.Wide(lo, hi)), 0) {
							failures++
							t.Errorf("%s %s w%d k=%#x x=%#x: got %#x, %v; want %v", tier.name, j.name, width, k, in, execution.Wide(lo, hi), err, want)
							break
						}
					}
					code.Close()
				}
			}
		}
	}
	t.Logf("%d cases, %d failures", cases, failures)
}
