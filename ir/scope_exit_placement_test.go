package ir

import (
	"errors"
	"strings"
	"testing"
)

// exitPlacementProgram computes 40+2 in two blocks with one scope exit,
// listed by the first or the second segment step. With marked, the first
// block holds the scope's OpScopeEnter and OpScopeLeave.
func exitPlacementProgram(marked bool, position, listedBy int) *Program {
	k := func(v uint64) Instruction { return Instruction{Op: OpConst, Bits: 64, Imm: v} }
	code := []Instruction{k(40), k(2), {Op: OpAdd, Bits: 64, A: 0, B: 1}}
	exit := ScopeExit{ID: 1, Enter: 0, Position: position, Exports: []int{1}}
	end := 2
	if marked {
		code = []Instruction{{Op: OpScopeEnter, Imm: 1}, k(40), k(2), {Op: OpScopeLeave, Imm: 1}, {Op: OpAdd, Bits: 64, A: 1, B: 2}}
		exit.Exports = []int{1, 2}
		end = 4
	}
	first := min(1, 1-listedBy)
	return &Program{
		Instructions: code, Result: -1, ScopeExits: []ScopeExit{exit},
		Control: &Control{
			Labels: []bool{true, true}, LabelScopes: []int{0, 0}, Params: []int{0, 0},
			ParamBits: make([][]uint8, 2), ParamTypes: make([][]Type, 2),
			Steps: []ControlStep{
				{IsLabel: true, Label: 0},
				{Term: TermJump, Start: 0, End: end, LeaveEnd: first, To: 1, Other: -1, Result: -1},
				{IsLabel: true, Label: 1},
				{Term: TermReturn, Start: end, End: len(code), LeaveStart: first, LeaveEnd: 1, Result: len(code) - 1, Other: -1},
			},
		},
	}
}

// TestScopeExitPlacement checks that a segment step lists exactly the exits
// whose Leave it holds, with or without scope markers.
func TestScopeExitPlacement(t *testing.T) {
	for _, tc := range []struct {
		name               string
		marked             bool
		position, listedBy int
		valid              bool
	}{
		{"unmarked", false, 2, 0, true},
		{"marked", true, 4, 0, true},
		{"unmarked in the second block", false, 3, 1, true},
		{"unmarked listed late", false, 2, 1, false},
		{"marked listed late", true, 4, 1, false},
		{"unmarked listed early", false, 3, 0, false},
		{"unmarked at the segment start", false, 2, 1, false},
	} {
		err := exitPlacementProgram(tc.marked, tc.position, tc.listedBy).Validate()
		if tc.valid && err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if !tc.valid && (!errors.Is(err, ErrInvalidProgram) || !strings.Contains(err.Error(), "outside the segment's instructions")) {
			t.Errorf("%s: %v, want the placement rule", tc.name, err)
		}
	}
}
