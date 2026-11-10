package machine

import (
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestMeasuredAppendSkipsCallbacksAndTracksLayout(t *testing.T) {
	failSize := func(Instruction) int { t.Fatal("measured append queried Size"); return 0 }
	failEffect := func(Instruction) FlagMask { t.Fatal("measured append queried ModifiedFlags"); return 0 }
	failFacts := func(Instruction) FlagState { t.Fatal("measured append queried FlagFacts"); return FlagState{} }
	s := NewStream(StreamOptions{Size: failSize, ModifiedFlags: failEffect, FlagFacts: failFacts})
	pc := 0
	for i := range 1024 {
		mask := FlagMask(i % 16)
		size := i % 5
		ins := Instruction{Op: OpMove, Imm: uint64(i)}
		s.AppendMeasured(ins, size, mask)
		pc += size
		if s.PC() != pc || s.SizeAt(i) != size || s.ModifiedFlagsAt(i) != mask || !reflect.DeepEqual(s.Instructions()[i], ins) {
			t.Fatalf("append %d lost cached layout", i)
		}
	}
	if !s.FlagsClobbered() {
		t.Fatal("missing flag writers")
	}
	s.Replace(nil)
	s.AppendMeasured(Instruction{Op: OpMove}, 4, 0)
	if s.FlagsClobbered() || s.SizeAt(0) != 4 || s.PC() != 4 {
		t.Fatal("Replace retained measured state")
	}
}

func TestMeasuredAppendRejectsNegativeSizeBeforeMutation(t *testing.T) {
	s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }})
	s.Append(Instruction{Op: OpMove, Imm: 7})
	defer func() {
		if recover() == nil {
			t.Fatal("negative measured size did not panic")
		}
		if s.PC() != 4 || len(s.Instructions()) != 1 || s.FlagsClobbered() || s.SizeAt(0) != 4 {
			t.Fatal("invalid measured append changed the stream")
		}
	}()
	s.AppendMeasured(Instruction{Op: OpBinary}, -1, FlagSign|FlagZero|FlagCarry)
}

func TestMeasuredAppendInvalidatesOnlyModifiedFacts(t *testing.T) {
	for mask := FlagMask(0); mask < 16; mask++ {
		s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }, ModifiedFlags: func(Instruction) FlagMask { return FlagSign | FlagZero | FlagCarry }, FlagFacts: func(Instruction) FlagState {
			fact := FlagFact{Valid: true, Width: 64, Value: -1, Left: -1, Right: -1}
			return FlagState{Sign: fact, Zero: fact, Carry: fact, Modified: FlagSign | FlagZero | FlagCarry}
		}})
		s.Append(Instruction{Op: OpBinary, Arithmetic: op.OpAdd})
		s.BindFlagValue(9, 1, 2, op.OpAdd, false)
		s.AliasFlagValue(10, 9, 64)
		before := s.Flags()
		s.AppendMeasured(Instruction{Op: OpBinary, Arithmetic: op.OpSub}, 4, mask)
		s.BindFlagValue(99, 3, 4, op.OpSub, false)
		after := s.Flags()
		expected := before
		expected.Modified = mask
		if mask&FlagSign != 0 {
			expected.Sign = FlagFact{}
		}
		if mask&FlagZero != 0 {
			expected.Zero = FlagFact{}
		}
		if mask&FlagCarry != 0 {
			expected.Carry = FlagFact{}
		}
		if !reflect.DeepEqual(after, expected) {
			t.Fatalf("mask %v: facts %+v; want %+v", mask, after, expected)
		}
	}
}

func TestMeasuredAppendRewriteAndWorkspaceReuse(t *testing.T) {
	var w Workspace
	options := StreamOptions{Size: func(i Instruction) int {
		if i.Long {
			return 8
		}
		return 4
	}, ModifiedFlags: func(i Instruction) FlagMask {
		if i.Op == OpBinary && !i.PreserveFlags {
			return FlagSign | FlagZero | FlagCarry
		}
		return 0
	}, FlagFacts: func(i Instruction) FlagState {
		if i.Op == OpBinary && !i.PreserveFlags {
			return FlagState{Modified: FlagSign | FlagZero | FlagCarry}
		}
		return FlagState{}
	}}
	for round := range 3 {
		s := w.Stream(options)
		s.AppendMeasured(Instruction{Op: OpBinary}, 4, FlagSign|FlagZero|FlagCarry)
		s.AppendMeasured(Instruction{Op: OpMove}, 4, 0)
		s.ReplaceAt(0, Instruction{Op: OpMove, Long: true})
		if s.PC() != 12 || s.FlagsClobbered() || s.ModifiedFlagsAt(0) != 0 {
			t.Fatalf("round %d: stale rewrite state", round)
		}
		s.ReplaceKeepingFacts([]Instruction{{Op: OpMove}})
		if s.PC() != 4 || s.FlagsClobbered() {
			t.Fatal("retained measured writer after removal")
		}
		w.Reset()
	}
}
