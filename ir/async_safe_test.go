package ir

import (
	"encoding/json"
	"errors"
	"testing"
)

// asyncProgram is a scoped program: scope 1 around an addition.
func asyncProgram(safe bool) *Program {
	return &Program{
		Instructions: []Instruction{
			{Op: OpConst, Imm: 1},
			{Op: OpScopeEnter, Imm: 1},
			{Op: OpConst, Imm: 2},
			{Op: OpAdd, A: 0, B: 2},
			{Op: OpScopeLeave, Imm: 1},
			{Op: OpAdd, A: 0, B: 3},
		},
		ScopeExits: []ScopeExit{{ID: 1, Enter: 1, Position: 5, Exports: []int{3}, AsyncSafe: safe}},
		Result:     5,
	}
}

func TestScopeExitAsyncSafeCopies(t *testing.T) {
	p := asyncProgram(true)
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if !p.Clone().ScopeExits[0].AsyncSafe {
		t.Error("Clone dropped AsyncSafe")
	}
	sealed, err := Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !sealed.ScopeExits()[0].AsyncSafe {
		t.Error("Seal dropped AsyncSafe")
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var back Program
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !back.ScopeExits[0].AsyncSafe {
		t.Errorf("JSON round trip dropped AsyncSafe: %s", data)
	}
}

// TestScopeExitAsyncSafeValidation checks that an AsyncSafe exit needs its
// scope's OpScopeEnter and OpScopeLeave, which an unmarked exit does not.
func TestScopeExitAsyncSafeValidation(t *testing.T) {
	for _, safe := range []bool{false, true} {
		p := asyncProgram(safe)
		// The same exit without its markers.
		p.Instructions[1] = Instruction{Op: OpConst, Imm: 7}
		p.Instructions[4] = Instruction{Op: OpConst, Imm: 8}
		err := p.Validate()
		if safe && !errors.Is(err, ErrInvalidProgram) {
			t.Errorf("marked exit without markers: %v, want ErrInvalidProgram", err)
		}
		if !safe && err != nil {
			t.Errorf("unmarked exit without markers: %v", err)
		}
	}
	p := asyncProgram(true)
	p.Instructions[4].Imm = 2
	if err := p.Validate(); !errors.Is(err, ErrInvalidProgram) {
		t.Errorf("mismatched leave: %v, want ErrInvalidProgram", err)
	}
}
