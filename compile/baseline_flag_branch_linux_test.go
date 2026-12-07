//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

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
)

// TestBaselineFlagBranch runs flagBranchCases at the baseline tier, plain
// and, where control flow hardens, hardened, against the IR interpreter, on
// values at the edges of carry, overflow, sign and zero.
func TestBaselineFlagBranch(t *testing.T) {
	inputs := []uint64{0, 1, 2, 5, 7, 8, 9, 10, 0x7fffffff, 0x80000000, 0xfffffffb, 0xffffffff, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(4), ^uint64(0)}
	for _, c := range flagBranchCases() {
		p := c.program(t)
		mask := ^uint64(0) >> (64 - c.bits)
		for _, harden := range []bool{false, true} {
			if harden && !hardensControl() {
				continue
			}
			code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C, Harden: harden})
			if err != nil {
				t.Fatalf("%v: %v", c, err)
			}
			for _, x := range inputs {
				for _, y := range inputs {
					x, y := x&mask, y&mask
					want, err := irinterp.Run(p, []uint64{x, y}, nil)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if err != nil {
						t.Fatal(err)
					}
					got := uint64(lo)
					if strconv.IntSize == 32 {
						got |= uint64(hi) << 32
					}
					if got != want.Lo {
						t.Errorf("%v harden=%v (%#x, %#x) = %d, want %d", c, harden, x, y, got, want.Lo)
					}
				}
			}
			code.Close()
		}
	}
}

// TestBaselineFlagBranchNarrowImage runs raw-IR branches on 32-bit
// arithmetic at the baseline tier against the IR interpreter. A predicate
// reads the zero-extended register image, so the 32-bit operation's sign and
// signed order do not decide it: a signed comparison of a SUB's operands, the
// sign of a sum, and the overflow shape without its sign extension.
func TestBaselineFlagBranchNarrowImage(t *testing.T) {
	inputs := []uint64{0, 1, 2, 0x7ffffffe, 0x7fffffff, 0x80000000, 0x80000001, 0xfffffffe, 0xffffffff}
	conds := []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchLessEqual, ir.BranchGreater, ir.BranchGreaterEqual,
		ir.BranchBelow, ir.BranchBelowEqual, ir.BranchAbove, ir.BranchAboveEqual}
	type narrowCase struct {
		name string
		// build returns the 32-bit value the result keeps and the branch's
		// predicate.
		build func(r rawIR, b ir.Block, x, y int) (int, *ir.PredicateExpr)
	}
	var cases []narrowCase
	for _, c := range conds {
		cases = append(cases,
			narrowCase{fmt.Sprintf("sub-compare/%d", c), func(r rawIR, b ir.Block, x, y int) (int, *ir.PredicateExpr) {
				return r.op(b, ir.OpSub, 32, x, y), &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: x, WithValue: true, Other: y}
			}},
			narrowCase{fmt.Sprintf("add-zero/%d", c), func(r rawIR, b ir.Block, x, y int) (int, *ir.PredicateExpr) {
				s := r.op(b, ir.OpAdd, 32, x, y)
				return s, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: s}
			}})
	}
	for _, sub := range []bool{false, true} {
		cases = append(cases, narrowCase{fmt.Sprintf("overflow-shape/sub=%v", sub), func(r rawIR, b ir.Block, x, y int) (int, *ir.PredicateExpr) {
			if !sub {
				s := r.op(b, ir.OpAdd, 32, x, y)
				and := r.op(b, ir.OpAnd, 32, r.op(b, ir.OpXor, 32, x, s), r.op(b, ir.OpXor, 32, y, s))
				return s, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: and}
			}
			s := r.op(b, ir.OpSub, 32, x, y)
			and := r.op(b, ir.OpAnd, 32, r.op(b, ir.OpXor, 32, x, y), r.op(b, ir.OpXor, 32, x, s))
			return s, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: and}
		}})
	}
	for _, c := range cases {
		r := newRawIR()
		pb := r.pb
		entry := pb.Entry()
		x, y := pb.Param(entry, abi.Word{Bits: 32}), pb.Param(entry, abi.Word{Bits: 32})
		v, p := c.build(r, entry, x, y)
		yes, no := pb.NewBlock(ir.Scalar(32)), pb.NewBlock(ir.Scalar(32))
		pb.Branch(entry, p, yes, []int{v}, no, []int{v})
		wide := pb.Append(yes, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: pb.BlockParam(yes, 0)})
		pb.Return(yes, r.op(yes, ir.OpAdd, 64, wide, r.constant(yes, 64, 1<<32)))
		pb.Return(no, pb.Append(no, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: pb.BlockParam(no, 0)}))
		prog := r.seal()
		code, err := n.Compile(prog, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, a := range inputs {
			for _, b := range inputs {
				want, err := irinterp.Run(prog, []uint64{a, b}, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call(uintptr(a), uintptr(b))
				if err != nil {
					t.Fatal(err)
				}
				if uint64(got) != want.Lo {
					t.Errorf("%s (%#x, %#x) = %#x, want %#x", c.name, a, b, got, want.Lo)
				}
			}
		}
		code.Close()
	}
}

// TestBaselineOverflowValueUsesRun runs overflowUseCases at both tiers
// against the IR interpreter.
func TestBaselineOverflowValueUsesRun(t *testing.T) {
	inputs := []uint64{0, 1, 2, 5, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 32, 3 << 31, 1<<63 - 1, 1 << 63, ^uint64(0)}
	for _, c := range overflowUseCases() {
		mask := ^uint64(0) >> (64 - c.bits)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(c.prog, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s %v: %v", c.name, tier, err)
			}
			for _, x := range inputs {
				for _, y := range inputs {
					x, y := x&mask, y&mask
					want, err := irinterp.Run(c.prog, []uint64{x, y}, nil)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if err != nil {
						t.Fatal(err)
					}
					got := uint64(lo)
					if strconv.IntSize == 32 {
						got |= uint64(hi) << 32
					}
					if got != want.Lo {
						t.Errorf("%s %v (%#x, %#x) = %#x, want %#x", c.name, tier, x, y, got, want.Lo)
					}
				}
			}
			code.Close()
		}
	}
}

// TestBaselineCompareNegativeConstantRun runs compareConstantCases at the
// baseline tier against the IR interpreter.
func TestBaselineCompareNegativeConstantRun(t *testing.T) {
	inputs := []uint64{0, 1, 4095, 4096, 1 << 31, 0xfffff000, 0xfffffade, 0xfffffffe, 0xffffffff, 1 << 32,
		1<<63 - 1, 1 << 63, ^uint64(4096), ^uint64(4095), ^uint64(4094), 0xfffffffffffffade, ^uint64(0)}
	for _, c := range compareConstantCases() {
		p := c.program()
		code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatalf("%v: %v", c, err)
		}
		mask := ^uint64(0) >> (64 - c.bits)
		for _, x := range inputs {
			x &= mask
			want, err := irinterp.Run(p, []uint64{x}, nil)
			if err != nil {
				t.Fatal(err)
			}
			lo, hi, err := code.CallPair(execution.Words(x)...)
			if err != nil {
				t.Fatal(err)
			}
			got := uint64(lo)
			if strconv.IntSize == 32 {
				got |= uint64(hi) << 32
			}
			if got != want.Lo {
				t.Errorf("%v (%#x) = %d, want %d", c, x, got, want.Lo)
			}
		}
		code.Close()
	}
}
