package machine

import (
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestModifiedMaskIsTheOnlyAuthority(t *testing.T) {
	for _, snapshotMask := range []FlagMask{0, FlagSign | FlagZero | FlagCarry, FlagOther} {
		masks, facts := 0, 0
		s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }, ModifiedFlags: func(i Instruction) FlagMask { masks++; return FlagMask(i.Imm) }, FlagFacts: func(Instruction) FlagState {
			facts++
			f := FlagFact{Valid: true, Width: 64, Value: -1, Left: -1, Right: -1}
			return FlagState{Modified: snapshotMask, Sign: f, Zero: f, Carry: f}
		}})
		s.Append(Instruction{Op: OpBinary, Imm: uint64(FlagSign | FlagZero | FlagCarry)})
		s.BindFlagValue(9, 1, 2, op.OpAdd, false)
		s.AliasFlagValue(10, 9, 64)
		original := s.Flags()
		original.Modified = 0
		s.Append(Instruction{Op: OpMove})
		s.BindFlagValue(99, 1, 2, op.OpSub, false)
		if !reflect.DeepEqual(s.Flags(), original) || masks != 2 || facts != 1 {
			t.Fatal("zero mask lost facts or queried provenance")
		}
		s.Append(Instruction{Op: OpDec, Imm: uint64(FlagZero)})
		s.BindFlagValue(11, 1, 2, op.OpSub, false)
		state := s.Flags()
		if state.Modified != FlagZero || !state.Zero.MatchesValue(11) || !state.Sign.MatchesValue(10) || !state.Carry.MatchesValue(10) {
			t.Fatalf("callback Modified influenced authority: %+v", state)
		}
		before := s.Flags()
		before.Modified = FlagOther
		s.Append(Instruction{Op: OpJumpIf, Imm: uint64(FlagOther)})
		s.BindFlagValue(100, 1, 2, op.OpSub, false)
		if !reflect.DeepEqual(s.Flags(), before) || !s.ChangesFlags(Instruction{Imm: uint64(FlagOther)}) || s.ModifiedFlagsAt(3) != FlagOther {
			t.Fatal("opaque writer changed arithmetic facts or disappeared")
		}
		if facts != 3 {
			t.Fatalf("nonzero masks require provenance callback: %d", facts)
		}
	}
}

func TestNilMaskIgnoresProvenance(t *testing.T) {
	s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }, FlagFacts: func(Instruction) FlagState { t.Fatal("nil mask queried facts"); return FlagState{Modified: FlagZero} }})
	s.Append(Instruction{Op: OpBinary})
	s.BindFlagValue(9, 1, 2, op.OpAdd, false)
	if s.FlagsClobbered() || s.ChangesFlags(Instruction{}) || s.ModifiedFlags(Instruction{}) != 0 || s.ModifiedFlagsAt(0) != 0 || s.Flags().Zero.Valid {
		t.Fatal("nil mask manufactured flags")
	}
}

func TestMaskOnlyStreamsCreateNoProvenance(t *testing.T) {
	for mask := FlagMask(0); mask < 16; mask++ {
		s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }, ModifiedFlags: func(Instruction) FlagMask { return mask }})
		s.Append(Instruction{Op: OpBinary})
		s.BindFlagValue(9, 1, 2, op.OpAdd, false)
		got := s.Flags()
		if got.Modified != mask || got.Sign.Valid || got.Zero.Valid || got.Carry.Valid || s.FlagsClobbered() != (mask != 0) {
			t.Fatalf("mask %v: %+v", mask, got)
		}
	}
}

func TestMaskQueriesAndRewritesDoNotQueryProvenance(t *testing.T) {
	facts := 0
	s := NewStream(StreamOptions{Size: func(Instruction) int { return 4 }, ModifiedFlags: func(i Instruction) FlagMask { return FlagMask(i.Imm) }, FlagFacts: func(Instruction) FlagState { facts++; return FlagState{} }})
	s.Append(Instruction{Op: OpBinary, Imm: uint64(FlagZero)})
	for range 3 {
		if !s.ChangesFlags(Instruction{Imm: uint64(FlagOther)}) || s.ModifiedFlags(Instruction{Imm: uint64(FlagCarry)}) != FlagCarry {
			t.Fatal("query ignored mask")
		}
		s.ReplaceAt(0, Instruction{Op: OpJumpIf, Imm: uint64(FlagOther)})
		s.ReplaceKeepingFacts([]Instruction{{Op: OpJumpIf, Imm: uint64(FlagOther)}})
		if s.ModifiedFlagsAt(0) != FlagOther || !s.FlagsClobbered() {
			t.Fatal("rewrite lost opaque writer")
		}
	}
	if facts != 1 {
		t.Fatalf("query/rewrite called facts %d times", facts)
	}
	s.AppendMeasured(Instruction{Op: OpMove}, 4, FlagOther)
	if facts != 1 || s.ModifiedFlagsAt(1) != FlagOther {
		t.Fatal("measured append queried provenance")
	}
}

func TestWorkspaceMaskCallbackRebindsAndReleases(t *testing.T) {
	var w Workspace
	for range 3 {
		options := StreamOptions{Size: func(Instruction) int { return 4 }, ModifiedFlags: func(Instruction) FlagMask { return FlagOther }}
		s := w.Stream(options)
		s.Append(Instruction{Op: OpJumpIf})
		if !s.FlagsClobbered() || s.ModifiedFlagsAt(0) != FlagOther {
			t.Fatal("lease lost mask")
		}
		w.Reset()
		if s.modifiedFlags != nil {
			t.Fatal("release retained caller mask callback")
		}
		plain := w.Stream(StreamOptions{Size: func(Instruction) int { return 4 }, FlagFacts: func(Instruction) FlagState { t.Fatal("stale callback survives reset"); return FlagState{} }})
		plain.Append(Instruction{Op: OpMove})
		if plain.FlagsClobbered() || plain.ModifiedFlagsAt(0) != 0 {
			t.Fatal("lease retained preceding writer")
		}
		w.Rewind(0)
	}
	w.Release()
}
