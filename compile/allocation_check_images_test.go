//go:build nyanjit_alloc_check

package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

func TestAllocationCheckerBinary32Frame(t *testing.T) {
	f, g := backend.VectorRegister(4), backend.VectorRegister(5)
	lit := func(bits uint8) allocationFrameOp {
		return allocationFrameOp{ins: physicalInsn{Op: machine.OpLiteralLoad, A: f, Bits: bits}}
	}
	read := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatUnary, Arithmetic: ir.OpFSqrt, Bits: 32, A: g, B: f}}
	raw := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatMove, Bits: 64, A: f, B: 5}}
	move := raw
	move.ins.Bits = 32
	branch := allocationFrameOp{ins: physicalInsn{Op: machine.OpJumpIf}, targets: []int{3}}
	loop := allocationFrameOp{ins: physicalInsn{Op: machine.OpJumpIf}, targets: []int{1}}
	spill := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatSpill, A: f, Bits: 64}, words: 1}
	reload := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatReload, A: f, Bits: 64}, words: 1}
	convert := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatUnary, Arithmetic: ir.OpFConvert, Bits: 64, A: g, B: f}}
	narrow := convert
	narrow.ins.Bits, narrow.ins.A = 32, f
	fma := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatFMA, Bits: 32, A: g, B: g, C: g, D: f}}
	compare := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatCompare, Bits: 32, A: 5, B: g, C: f}}
	toInt := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatToInt, Bits: 64, Disp: 32, A: 5, B: f}}
	extract := allocationFrameOp{ins: physicalInsn{Op: machine.OpFloatMove, Bits: 32, A: 5, B: f}}
	rawExtract := extract
	rawExtract.ins.Bits = 64
	call := allocationFrameOp{ins: physicalInsn{Op: machine.OpCallC}, call: &allocationCallSummary{clobbers: []physReg{f}}}
	for _, arch := range []string{"ppc64le", "riscv64", "loong64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, tc := range []struct {
			name string
			bad  bool
			ops  []allocationFrameOp
		}{
			{"native", false, []allocationFrameOp{lit(32), read}},
			{"wide", true, []allocationFrameOp{lit(64), read}},
			{"redefined", false, []allocationFrameOp{lit(64), move, read}},
			{"join", true, []allocationFrameOp{lit(32), branch, raw, read}},
			{"backedge", true, []allocationFrameOp{lit(32), read, raw, loop}},
			{"slot", true, []allocationFrameOp{lit(64), spill, lit(32), reload, read}},
			{"overwrite-slot", false, []allocationFrameOp{lit(64), spill, lit(32), spill, reload, read}},
			{"widen", true, []allocationFrameOp{lit(64), convert}},
			{"narrow", false, []allocationFrameOp{lit(64), narrow, read}},
			{"fma-addend", true, []allocationFrameOp{lit(64), fma}},
			{"compare-right", true, []allocationFrameOp{lit(64), compare}},
			{"convert-to-integer", true, []allocationFrameOp{lit(64), toInt}},
			{"extract", true, []allocationFrameOp{lit(64), extract}},
			{"raw-round-trip", false, []allocationFrameOp{lit(32), rawExtract, raw, read}},
			{"call-clobber", false, []allocationFrameOp{lit(64), call, read}},
		} {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				err := checkAllocationFrame(target, tc.ops, 1, nil)
				if tc.bad {
					if !allocationCheckFailure(err) || !strings.Contains(err.Error(), "binary32") {
						t.Fatalf("want binary32 finding, got %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// Feed integer parameters into FP block parameters. Corrupt the finalized
// stream so this exercises the same check with either allocator.
func TestAllocationCheckerBinary32Branch(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 32})
	y := pb.Param(entry, abi.Word{Bits: 32})
	then := pb.NewBlock(ir.Scalar(32))
	other := pb.NewBlock(ir.Scalar(32))
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, then, []int{y}, other, []int{x})
	for _, b := range []ir.Block{then, other} {
		a := pb.BlockParam(b, 0)
		pb.Return(b, pb.Append(b, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: a, B: a}))
	}
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"ppc64le", "riscv64", "loong64"} {
		t.Run(arch, func(t *testing.T) {
			target, err := resolveTarget(TargetSpec{Architecture: arch})
			if err != nil {
				t.Fatal(err)
			}
			target.ssa = true
			u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			code := u.physical.code.decoded()
			changed := false
			for i := range code {
				ins := &code[i].ins
				if ins.Op == machine.OpFloatMove && ins.Bits == 32 && backend.IsVectorRegister(ins.A) && !backend.IsVectorRegister(ins.B) {
					ins.Bits = 64
					changed = true
				}
			}
			if !changed {
				t.Fatal("expected a binary32 bank transfer")
			}
			u.physical.code = codeOf(code...)
			if err := checkAllocationUnit(u); !allocationCheckFailure(err) || !strings.Contains(err.Error(), "binary32") {
				t.Fatalf("raw copy into FP bank accepted: %v", err)
			}
		})
	}
}
