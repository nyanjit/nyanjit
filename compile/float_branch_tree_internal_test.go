package compile

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
	"testing"
)

func TestTrailingTreeFloatBranchGuards(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 1}
	other := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: 0}
	root := &ir.PredicateExpr{Kind: ir.PredicateOr, Left: other, Right: leaf}
	ops := []instruction{{Op: ir.OpParam, Bits: 32}, {Op: ir.OpFCompare, Bits: 32, Imm: uint64(ir.FloatLess)}}
	homes := map[int]exportLocation{1: {Register: 1, Slot: -1}}
	fragment := []physicalInsn{{Op: machine.OpFloatCompare, Bits: 32, A: 1, B: backend.VectorRegister(0), C: backend.VectorRegister(1), Imm: uint64(ir.FloatLess)}}
	branch := emissionStep{kind: stepBranch, predicate: root}
	if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), branch); !ok {
		t.Fatal("eligible leaf rejected")
	}
	for _, side := range []bool{false, true} {
		b := branch
		if side {
			b.args = []int{1}
		} else {
			b.otherArgs = []int{1}
		}
		if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), b); ok {
			t.Fatalf("edge side %v exports candidate", side)
		}
	}
	root.Right = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: leaf, Right: leaf}
	if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), branch); ok {
		t.Fatal("shared leaf accepted")
	}
	root.Right = leaf
	other.WithValue = true
	other.Other = 1
	if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), branch); ok {
		t.Fatal("other leaf reads candidate")
	}
	other.WithValue = false
	other.HasAnchor = true
	other.Anchor = 1
	if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), branch); ok {
		t.Fatal("other leaf anchors candidate")
	}
}

func TestFloatPairMotionGuards(t *testing.T) {
	a := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 0}
	b := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 2}
	root := &ir.PredicateExpr{Kind: ir.PredicateOr, Left: a, Right: b}
	ops := []instruction{{Op: ir.OpFCompare, Bits: 32, Imm: uint64(ir.FloatLess)}, {Op: ir.OpConst, Bits: 32}, {Op: ir.OpFCompare, Bits: 32, A: 3, B: 4, Imm: uint64(ir.FloatLess)}}
	homes := map[int]exportLocation{0: {Register: 1}, 2: {Register: 2}, 3: {Register: 67}}
	frag := []physicalInsn{{Op: machine.OpFloatCompare, Bits: 32, A: 1, B: 64, C: 65, Imm: uint64(ir.FloatLess)}, {Op: machine.OpLiteralLoad, Bits: 32, A: 67, Data: []byte{0, 0, 0, 0}}, {Op: machine.OpFloatCompare, Bits: 32, A: 2, B: 66, C: 67, Imm: uint64(ir.FloatLess)}}
	branch := emissionStep{kind: stepBranch, predicate: root}
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); !ok {
		t.Fatal("safe pair rejected")
	}
	savedLiteral := frag[1]
	frag[1] = physicalInsn{Op: machine.OpConst, Bits: 32, A: 67, Imm: 0x3f800000}
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); !ok {
		t.Fatal("safe FP constant rejected")
	}
	branch.args = []int{3}
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); ok {
		t.Fatal("exported FP constant accepted")
	}
	branch.args = nil
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, &machine.HomePlan{Reserved: map[backend.Register]bool{67: true}}); ok {
		t.Fatal("reserved FP constant accepted")
	}
	frag[1] = physicalInsn{Op: machine.OpVector, Arithmetic: ir.OpVZero, A: 67}
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); !ok {
		t.Fatal("safe zeroing rejected")
	}
	if _, ok := selectFloatPair("amd64", ops, homes, located(frag), branch, nil); ok {
		t.Fatal("arm64-specific zeroing enabled on another target")
	}
	frag[1].Arithmetic = ir.OpVStore
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); ok {
		t.Fatal("vector store accepted")
	}
	frag[1] = savedLiteral
	for _, tc := range []struct {
		name   string
		mutate func()
	}{
		{"store", func() { frag[1].Op = machine.OpStore64 }},
		{"load", func() { frag[1].Op = machine.OpLoad64 }},
		{"unused", func() { frag[1].A = 68 }},
		{"unused zero", func() { frag[1] = physicalInsn{Op: machine.OpVector, Arithmetic: ir.OpVZero, A: 68} }},
		{"edge", func() { branch.args = []int{3} }},
		{"boolean edge", func() { branch.args = []int{0} }},
		{"other edge", func() { branch.otherArgs = []int{3} }},
		{"other boolean edge", func() { branch.otherArgs = []int{0} }},
		{"reverse", func() { root.Left, root.Right = root.Right, root.Left }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := frag[1]
			oldBranch := branch
			left, right := root.Left, root.Right
			tc.mutate()
			if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, nil); ok {
				t.Fatal("unsafe motion accepted")
			}
			frag[1] = saved
			branch = oldBranch
			root.Left, root.Right = left, right
		})
	}
	if _, ok := selectFloatPair("arm64", ops, homes, located(frag), branch, &machine.HomePlan{Reserved: map[backend.Register]bool{67: true}}); ok {
		t.Fatal("fixed home accepted")
	}
}

func TestFloatPairDeepPredicateNoAllocation(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 0}
	root := leaf
	for i := 0; i < 64; i++ {
		root = &ir.PredicateExpr{Kind: ir.PredicateAnd, Left: root, Right: leaf}
	}
	ops := []instruction{{Op: ir.OpFCompare, Bits: 32}}
	frag := []physicalInsn{{Op: machine.OpFloatCompare}, {Op: machine.OpFloatCompare}}
	branch := emissionStep{kind: stepBranch, predicate: root}
	if n := testing.AllocsPerRun(100, func() {
		if _, ok := selectFloatPair("arm64", ops, nil, located(frag), branch, nil); ok {
			t.Fatal("deep tree accepted")
		}
	}); n != 0 {
		t.Fatalf("deep predicate analysis allocates: %g", n)
	}
}

func TestTrailingTreeFloatBranchDeepPredicateNoAllocation(t *testing.T) {
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 1}
	other := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: 0}
	root := leaf
	for i := 0; i < 64; i++ {
		root = &ir.PredicateExpr{Kind: ir.PredicateOr, Left: root, Right: other}
	}
	ops := []instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpFCompare, Bits: 32, Imm: uint64(ir.FloatLess)}}
	homes := map[int]exportLocation{1: {Register: 1, Slot: -1}}
	fragment := []physicalInsn{{Op: machine.OpFloatCompare, Bits: 32, A: 1, B: backend.VectorRegister(0), C: backend.VectorRegister(1), Imm: uint64(ir.FloatLess)}}
	branch := emissionStep{kind: stepBranch, predicate: root}
	if n := testing.AllocsPerRun(100, func() {
		if _, _, ok := trailingTreeFloatBranch("arm64", ops, 0, homes, located(fragment), branch); ok {
			t.Fatal("deep tree accepted")
		}
	}); n != 0 {
		t.Fatalf("deep predicate analysis allocates: %g", n)
	}
}

// located gives a hand-written fragment the form the control pass builds.
func located(fragment []physicalInsn) []locatedInsn {
	out := make([]locatedInsn, len(fragment))
	for n := range fragment {
		out[n].ins = fragment[n]
	}
	return out
}
