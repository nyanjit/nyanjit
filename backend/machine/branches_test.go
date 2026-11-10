package machine

import (
	"reflect"
	"testing"
)

func TestCompactBranchesReachesAlternatePathsAndBackedges(t *testing.T) {
	s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }})
	code := []Instruction{
		{Op: OpMove, Imm: 10},
		{Op: OpBranchZero, Imm: 0},
		{Op: OpReturn},
		{Op: OpMove, Imm: 13},
		{Op: OpMove, Imm: 14},
		{Op: OpJumpTable, Table: []int{1, 2}},
		{Op: OpMove, Imm: 16},
		{Op: OpReturn},
		{Op: OpMove, Imm: 18},
		{Op: OpJump, Imm: 3},
		{Op: OpMove, Imm: 20},
		{Op: OpTailCall},
		{Op: OpMove, Imm: 22},
	}
	for _, ins := range code {
		s.Append(ins)
	}
	labels, err := CompactBranches(s, []int{16, 32, 40, 0}, []bool{true, true, true, true})
	if err != nil {
		t.Fatal(err)
	}
	want := []Instruction{code[0], code[1], code[2], code[4], code[5], code[8], code[9], code[10], code[11]}
	if !reflect.DeepEqual(s.Instructions(), want) || !reflect.DeepEqual(labels, []int{12, 20, 28, 0}) {
		t.Fatalf("compacted stream = %+v, labels = %v", s.Instructions(), labels)
	}
}

func TestCompactBranchesRejectsReachableFallthroughPastEnd(t *testing.T) {
	for _, branch := range []Opcode{OpJumpIf, OpBranchZero, OpBranchBit, OpLoop} {
		s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }})
		s.Append(Instruction{Op: branch})
		_, err := CompactBranches(s, []int{0}, []bool{true})
		if err != ErrInvalidBranch || len(s.Instructions()) != 1 || s.PC() != 4 {
			t.Fatalf("opcode %d: error %v, stream %+v, PC %d", branch, err, s.Instructions(), s.PC())
		}
	}
}

func TestCompactBranchesKeepsZeroSizedCompareAtLabel(t *testing.T) {
	stream := NewStream(StreamOptions{
		Size: func(ins Instruction) int {
			if ins.Op == OpCompareImmediate {
				return 0
			}
			return 4
		},
		ModifiedFlags: func(Instruction) FlagMask { return 0 },
	})
	stream.Append(Instruction{Op: OpJump, Imm: 0})
	stream.Append(Instruction{Op: OpCompareImmediate, A: 11})
	stream.Append(Instruction{Op: OpJumpIf, Imm: 1})
	stream.Append(Instruction{Op: OpReturn})
	labels, err := CompactBranches(stream, []int{4, 8}, []bool{true, true})
	if err != nil {
		t.Fatal(err)
	}
	insns := stream.Instructions()
	if len(insns) != 3 || insns[0].Op != OpCompareImmediate || insns[1].Op != OpJumpIf || insns[2].Op != OpReturn || labels[0] != 0 {
		t.Fatalf("compacted stream = %+v, labels = %v", insns, labels)
	}
}

func TestCompactBranchesInvertsConditionalOverJump(t *testing.T) {
	stream := NewStream(StreamOptions{
		Size:          func(Instruction) int { return 4 },
		ModifiedFlags: func(Instruction) FlagMask { return 0 },
	})
	stream.Append(Instruction{Op: OpBinary})
	stream.Append(Instruction{Op: OpJumpIf, Condition: 0, Imm: 1})
	stream.Append(Instruction{Op: OpJump, Imm: 0})
	stream.Append(Instruction{Op: OpReturn})
	labels, err := CompactBranches(stream, []int{0, 12}, []bool{true, true})
	if err != nil {
		t.Fatal(err)
	}
	insns := stream.Instructions()
	if len(insns) != 3 || insns[1].Op != OpJumpIf || insns[1].Condition != 1 || insns[1].Imm != 0 || labels[1] != 8 {
		t.Fatalf("direct loop backedge=%+v labels=%v", insns, labels)
	}
}

func TestCompactBranchesKeepsReferencedSelfJump(t *testing.T) {
	stream := NewStream(StreamOptions{
		Size:          func(Instruction) int { return 4 },
		ModifiedFlags: func(Instruction) FlagMask { return 0 },
	})
	stream.Append(Instruction{Op: OpJumpIf, Condition: 0, Imm: 1})
	stream.Append(Instruction{Op: OpJump, Imm: 0})
	stream.Append(Instruction{Op: OpReturn})
	_, err := CompactBranches(stream, []int{4, 8}, []bool{true, true})
	if err != nil {
		t.Fatal(err)
	}
	insns := stream.Instructions()
	if len(insns) != 3 || insns[1].Op != OpJump || insns[1].Imm != 0 {
		t.Fatalf("independent infinite loop was changed: %+v", insns)
	}
}
