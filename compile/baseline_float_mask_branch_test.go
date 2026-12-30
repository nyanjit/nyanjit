package compile_test

import (
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// floatMaskBranch builds f(p, q) = (*p > *q) & mask != 0 (== 0 when equal),
// the branch C compiled at -O0 gives a float comparison: 1 or 0.
func floatMaskBranch(t *testing.T, ptrBits, width uint8, mask uint64, equal bool) *ir.SealedProgram {
	t.Helper()
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	p := pb.Param(entry, abi.Word{Bits: ptrBits})
	q := pb.Param(entry, abi.Word{Bits: ptrBits})
	load := ir.OpLoad64
	if width == 32 {
		load = ir.OpLoad32
	}
	x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: p, Aligned: width == 32})
	y := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: q, Aligned: width == 32})
	c := pb.Append(entry, ir.Instruction{Op: ir.OpFCompare, Bits: width, A: x, B: y, Imm: uint64(ir.FloatGreater)})
	m := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: width, Imm: mask})
	a := pb.Append(entry, ir.Instruction{Op: ir.OpAnd, Bits: width, A: c, B: m})
	cond := ir.BranchNotEqual
	if equal {
		cond = ir.BranchEqual
	}
	yes, no := pb.NewBlock(), pb.NewBlock()
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: cond, Value: a}, yes, nil, no, nil)
	pb.Return(yes, pb.Append(yes, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 1}))
	pb.Return(no, pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 0}))
	pb.Results(abi.Word{Bits: 32})
	prog, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

var floatMaskBranchMasks = []uint64{1, 2, 1 << 31}

// TestFloatMaskBranchLowers lowers a branch on one bit of an FP compare on
// every target at both tiers. arm64 deferred the compare into the branch
// after bitTest had made the leaf a bit test of it, so the bit test read a
// value that had no location ("baseline: value 4 has no location").
func TestFloatMaskBranchLowers(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		ptrBits := uint8(64)
		if arch == "386" {
			ptrBits = 32
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, width := range []uint8{32, 64} {
				for _, mask := range floatMaskBranchMasks {
					for _, equal := range []bool{false, true} {
						name := fmt.Sprintf("%s/tier%v/f%d/mask%#x/equal=%v", arch, tier, width, mask, equal)
						prog := floatMaskBranch(t, ptrBits, width, mask, equal)
						func() {
							defer func() {
								if r := recover(); r != nil {
									t.Errorf("%s: panic: %v", name, r)
								}
							}()
							if _, err := compile.Lower(tg, prog, compile.Func{ABI: abi.C}); err != nil {
								t.Errorf("%s: %v", name, err)
							}
						}()
					}
				}
			}
		}
	}
}
