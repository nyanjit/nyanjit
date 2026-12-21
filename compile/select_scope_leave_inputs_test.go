package compile

import (
	"errors"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

func TestSelectRejectsScopeLeaveInputsBeforeReachability(t *testing.T) {
	t.Run("handoff reference counts", func(t *testing.T) {
		ops := []ir.Instruction{
			{Op: op.OpConst, Imm: 1},
			{Op: op.OpConst, Imm: 2},
			{Op: op.OpScopeEnter, Args: []int{1}},
			{Op: op.OpAdd, A: 0, B: 0},
			{Op: op.OpScopeLeave, Args: []int{3}},
			{Op: op.OpSelect, A: 0, B: 1, C: 3},
		}
		var buffers selectionBuffers
		target := incSelectionTarget{arch: "amd64", bits: 64}
		if _, err := selectProgramBuffers(ops, nil, 0, 5, nil, 0, target, &buffers); err != nil {
			t.Fatal(err)
		}
		// The entry consumes value 1. The exit hands off value 3 without
		// adding a second use alongside the select.
		if want := []int{3, 2, 0, 1, 0, 0}; !slices.Equal(buffers.refs, want) {
			t.Fatalf("reference counts = %v, want %v", buffers.refs, want)
		}
	})
	for _, target := range []incSelectionTarget{{arch: "amd64", bits: 64}, {arch: "386", bits: 32}} {
		for _, input := range []int{-1, 1, 2, int(^uint(0) >> 1)} {
			ops := []ir.Instruction{
				{Op: op.OpConst, Imm: 1},
				{Op: op.OpScopeLeave, Args: []int{input}},
			}
			if _, err := testSelectProgram(ops, nil, 0, 0, nil, 0, target); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Fatalf("%s input %d: %v", target.arch, input, err)
			}
		}
	}
}
