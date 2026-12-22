package compile

import (
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

// TestUnmarkedScopeExitChecker feeds exits without scope markers to a bare
// checker, which reports each of Seal's rules itself, before the engine.
func TestUnmarkedScopeExitChecker(t *testing.T) {
	k := func(v uint64) ir.Instruction { return ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v} }
	segments := func(first, second []ir.ScopeExit, code ...ir.Instruction) []ir.Segment {
		tail := append(code, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: 1})
		return []ir.Segment{
			{Code: []ir.Instruction{k(40), k(2)}, ScopeExits: first,
				Step: ir.ControlStep{Term: ir.TermJump, End: 2, LeaveEnd: len(first), Other: -1, Result: -1}},
			{Base: 2, Labels: []ir.Label{0}, Code: tail, ScopeExits: second,
				Step: ir.ControlStep{Term: ir.TermReturn, Start: 2, End: 2 + len(tail), LeaveStart: len(first), LeaveEnd: len(first) + len(second), Result: 1 + len(tail), Other: -1}},
		}
	}
	for _, tc := range []struct {
		name, rule string
		segs       []ir.Segment
	}{
		{"valid", "", segments([]ir.ScopeExit{{ID: 1, Position: 2, Exports: []int{1}}}, nil)},
		{"parent after child", "", segments([]ir.ScopeExit{{ID: 2, Parent: 1, Enter: 1, Position: 2}}, []ir.ScopeExit{{ID: 1, Position: 3}})},
		{"empty", "scope 1 has invalid instruction bounds", segments([]ir.ScopeExit{{ID: 1, Enter: 1, Position: 1}}, nil)},
		{"repeated", "scope 1: duplicate ID", segments([]ir.ScopeExit{{ID: 1, Position: 2}, {ID: 1, Position: 2}}, nil)},
		{"AsyncSafe", "an AsyncSafe scope needs its OpScopeEnter", segments([]ir.ScopeExit{{ID: 1, Position: 2, AsyncSafe: true}}, nil)},
		{"entered later", "scope 1 entry does not match", segments([]ir.ScopeExit{{ID: 1, Position: 2}}, nil, ir.Instruction{Op: ir.OpScopeEnter, Imm: 1}, ir.Instruction{Op: ir.OpScopeLeave, Imm: 1})},
		{"at its segment's start", "its exit does not match its entry and leave", segments(nil, []ir.ScopeExit{{ID: 1, Position: 2}})},
		{"not nested", "scope 2: not nested in parent scope 1", segments([]ir.ScopeExit{{ID: 2, Parent: 1, Position: 2}}, []ir.ScopeExit{{ID: 1, Enter: 1, Position: 3}})},
		{"missing parent", "scope 2: not nested in parent scope 1", segments([]ir.ScopeExit{{ID: 2, Parent: 1, Position: 2}}, nil)},
		{"marked exit repeated", "scope 1: its exit does not match its entry and leave", []ir.Segment{{
			Code:       []ir.Instruction{{Op: ir.OpScopeEnter, Imm: 1}, k(40), {Op: ir.OpScopeLeave, Imm: 1}},
			ScopeExits: []ir.ScopeExit{{ID: 1, Position: 3}, {ID: 1, Position: 3}},
			Step:       ir.ControlStep{Term: ir.TermReturn, End: 3, LeaveEnd: 2, Result: 1, Other: -1},
		}}},
	} {
		c := getStreamChecker()
		var err error
		for i := range tc.segs {
			if err = c.segment(&tc.segs[i]); err != nil {
				break
			}
		}
		if err == nil {
			err = c.finish()
		}
		putStreamChecker(c)
		if tc.rule == "" && err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if tc.rule != "" && (!errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), tc.rule)) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.rule)
		}
	}
}
