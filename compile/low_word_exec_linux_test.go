//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// TestMergedSignExtensionCompare runs a compare of a 64-bit extension of a
// 32-bit sign extension of the low 8 or 16 bits (which merge, and feed a word
// compare) against the interpreter, with the boundary values of both widths
// and undefined upper register bits.
func TestMergedSignExtensionCompare(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("64-bit extensions")
	}
	conds := []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchLessEqual, ir.BranchGreater, ir.BranchGreaterEqual, ir.BranchBelow, ir.BranchBelowEqual, ir.BranchAbove, ir.BranchAboveEqual}
	var inputs [][]uint64
	vals := []uint64{0, 1, 0x7f, 0x80, 0xff, 0x100, 0x7fff, 0x8000, 0xffff, 0x10000, 0x7fffffff, 0x80000000, 0xffffffff, 0xffffff80, 0xffff8000, 0xffffff7f}
	for _, a := range vals {
		for _, b := range vals {
			inputs = append(inputs, []uint64{a, b}, []uint64{0xdeadbeef00000000 | a, 0x12345678_00000000 | b}, []uint64{a | 0xffffffff00000000, b})
		}
	}
	for _, from := range []uint64{8, 16} {
		for _, c := range conds {
			for _, side := range []string{"left", "right", "both", "value"} {
				t.Run(fmt.Sprintf("%d/%d/%s", from, c, side), func(t *testing.T) {
					pb := ir.NewProgramBuilder()
					e := pb.Entry()
					add := func(ins ir.Instruction) int { return pb.Append(e, ins) }
					c0, x := pb.Param(e, abi.Word{Bits: 32}), pb.Param(e, abi.Word{Bits: 32})
					q := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: c0, Imm: from})
					ext := func(v int) int { return add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: v, Imm: 32}) }
					l, r := ext(q), ext(x)
					switch side {
					case "right":
						l, r = r, l
					case "both":
						r = ext(add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: x, Imm: from}))
					}
					if side == "value" {
						// The 32-bit extension is read again as a value.
						cmp := add(ir.Instruction{Op: ir.OpCompare, Bits: 64, Imm: uint64(c), A: l, B: r})
						sum := add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cmp}), B: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: q})})
						pb.Return(e, sum)
					} else {
						tb, fb := pb.NewBlock(), pb.NewBlock()
						pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: l, WithValue: true, Other: r}, tb, nil, fb, nil)
						pb.Return(tb, pb.Append(tb, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}))
						pb.Return(fb, pb.Append(fb, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
					}
					p, err := pb.Seal()
					if err != nil {
						t.Fatal(err)
					}
					peepDiff(t, p, inputs)
				})
			}
		}
	}
}
