//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package opt_test

import (
	"fmt"
	"strconv"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
	"github.com/moriyoshi/nyanjit/opt"
)

func TestSharedPredicatesNative(t *testing.T) {
	for _, anchor := range []string{"random", "carry-first", "carry-later", "overflow-first", "overflow-later", "always", "never"} {
		for _, vars := range []bool{false, true} {
			p := predicateProgram(41, vars, true)
			if anchor != "random" {
				b := n.NewBuilder()
				x, y := b.Param(), b.Param()
				var v n.Var
				if vars {
					v = b.Var(x)
				}
				sum := b.Add(x, y)
				c := b.Carry(sum)
				if anchor == "overflow-first" || anchor == "overflow-later" {
					c = b.Overflow(sum)
				}
				a := b.CompareImmediate(x, ir.BranchBelow, 17)
				pred := c.And(a).Or(c.And(a))
				if anchor == "carry-later" || anchor == "overflow-later" {
					a = b.IsZero(sum)
					pred = a.And(c).Or(a.And(c))
				}
				if anchor == "always" {
					pred = c.Or(c.Not())
				}
				if anchor == "never" {
					pred = c.And(c.Not())
				}
				b.Enter()
				_ = b.Add(x, b.Const(1))
				b.Leave()
				yes := b.NewLabel()
				b.Branch(pred, yes)
				b.Return(b.Const(11))
				b.Bind(yes)
				if vars {
					b.Set(v, sum)
					b.Return(b.Get(v))
				} else {
					b.Return(b.Const(29))
				}
				s, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				p = s.Clone()
			}
			sealed, err := ir.Seal(p)
			if err != nil {
				t.Fatal(err)
			}
			after, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(sealed)
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
					for _, passed := range []bool{false, true} {
						t.Run(fmt.Sprintf("%s/vars%v/tier%d/stack%d/pass%v", anchor, vars, tier, stack, passed), func(t *testing.T) {
							input := sealed
							if passed {
								input = after
							}
							code, err := n.Compile(input, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack, BytesAvailable: 65536}})
							if err != nil {
								t.Fatal(err)
							}
							defer code.Close()
							cases := []uint64{0, 1, 16, 17, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
							if anchor == "random" {
								cases = []uint64{0, 1, 2, 7, 31, 63}
							}
							for _, x := range cases {
								for _, y := range []uint64{0, 1, ^uint64(0)} {
									args := []uint64{x, y}
									if anchor == "random" {
										args = []uint64{x & 1, (x >> 1) & 1, (x >> 2) & 1, (x >> 3) & 1, (x >> 4) & 1, (x >> 5) & 1}
									}
									want, err := irinterp.Run(sealed, args, nil)
									if err != nil {
										t.Fatal(err)
									}
									raw := make([]any, len(args))
									for i, x := range args {
										raw[i] = x
									}
									lo, hi, err := code.CallPair(execution.Words(raw...)...)
									got := uint64(lo)
									if strconv.IntSize == 32 {
										got = execution.Wide(lo, hi)
									}
									if err != nil || !want.Matches(got, 0) {
										t.Fatalf("args %v: got %#x err=%v want %v", args, got, err, want)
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

func TestSharedPredicatesParameterizedConstantsNative(t *testing.T) {
	for _, kind := range []ir.PredicateKind{ir.PredicateAnd, ir.PredicateOr} {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		x := pb.Param(entry, abi.Word{Bits: 64})
		left, right := pb.NewBlock(ir.Scalar(64)), pb.NewBlock(ir.Scalar(64))
		a := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Imm: 11})
		b := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Imm: 29})
		leaf := &ir.PredicateExpr{Value: x, Condition: ir.BranchNotEqual}
		pb.Branch(entry, &ir.PredicateExpr{Kind: kind, Left: leaf, Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: leaf}}, left, []int{a}, right, []int{b})
		pb.Return(left, pb.BlockParam(left, 0))
		pb.Return(right, pb.BlockParam(right, 0))
		input, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		output, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(input)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
				for _, program := range []*ir.SealedProgram{input, output} {
					code, err := n.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack, BytesAvailable: 65536}})
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range []uint64{0, 1, ^uint64(0)} {
						want, err := irinterp.Run(input, []uint64{x}, nil)
						if err != nil {
							t.Fatal(err)
						}
						lo, hi, err := code.CallPair(execution.Words(x)...)
						got := uint64(lo)
						if strconv.IntSize == 32 {
							got = execution.Wide(lo, hi)
						}
						if err != nil || !want.Matches(got, 0) {
							t.Fatalf("kind %d tier %d stack %d x %d: %#x %v want %v", kind, tier, stack, x, got, err, want)
						}
					}
					code.Close()
				}
			}
		}
	}
}

func TestSharedPredicatesFloatNative(t *testing.T) {
	for _, bits := range []uint8{32, 64} {
		for _, first := range []bool{false, true} {
			for _, vars := range []bool{false, true} {
				b := n.NewBuilder()
				x, y := b.ParamBits(bits), b.ParamBits(bits)
				if vars {
					v := b.Var(x)
					x = b.Get(v)
				}
				p := b.FComparePredicate(x, ir.FloatLess, y)
				q := b.CompareImmediate(x, ir.BranchNotEqual, 0)
				pair := q.And(p)
				if first {
					pair = p.And(q)
				}
				yes := b.NewLabel()
				b.Branch(pair.Or(pair), yes)
				b.Return(b.Const(11))
				b.Bind(yes)
				b.Return(b.Const(29))
				input, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				output, err := (opt.Pipeline{opt.SharedPredicates{}}).Run(input)
				if err != nil {
					t.Fatal(err)
				}
				cases := []uint64{0, 1 << 63, 0x3ff0000000000000, 0x4000000000000000, 0xbff0000000000000, 0x7ff0000000000000, 0xfff0000000000000, 0x7ff8123456789abc, 0x7ff0000000000001}
				if bits == 32 {
					cases = []uint64{0, 0x80000000, 0x3f800000, 0x40000000, 0xbf800000, 0x7f800000, 0xff800000, 0x7fc01234, 0x7f800001}
				}
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
						for _, program := range []*ir.SealedProgram{input, output} {
							code, err := n.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack, BytesAvailable: 65536}})
							if err != nil {
								t.Fatal(err)
							}
							for _, x := range cases {
								for _, y := range cases {
									want, err := irinterp.Run(input, []uint64{x, y}, nil)
									if err != nil {
										t.Fatal(err)
									}
									args := []any{x, y}
									if bits == 32 {
										args = []any{uint32(x), uint32(y)}
									}
									lo, hi, err := code.CallPair(execution.Words(args...)...)
									got := uint64(lo)
									if strconv.IntSize == 32 {
										got = execution.Wide(lo, hi)
									}
									if err != nil || !want.Matches(got, 0) {
										t.Fatalf("bits%d first%v vars%v tier%d stack%d x%#x y%#x: %#x %v want %v", bits, first, vars, tier, stack, x, y, got, err, want)
									}
								}
							}
							code.Close()
						}
					}
				}
			}
		}
	}
}
