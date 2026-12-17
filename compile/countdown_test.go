package compile

import (
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

func TestARM64GuardedCountdownSafety(t *testing.T) {
	// Both paths update x20 before the shared decrement of x21.
	ps := []bPhys{
		{k: pkLabel},
		{k: pkCmpImm, sub: uint8(ir.BranchLessEqual), w: 64, b: 21, sz: 4},
		{k: pkJumpIf, sub: uint8(ir.BranchLessEqual), imm: 5, sz: 4},
		{k: pkLabel, imm: 1},
		{k: pkCmpImm, sub: uint8(ir.BranchBelow), w: 64, b: 20, imm: 100, sz: 4},
		{k: pkJumpIf, sub: uint8(ir.BranchAboveEqual), imm: 3, sz: 4},
		{k: pkLabel, imm: 2},
		{k: pkOpImm, sub: uint8(ir.OpAdd), w: 64, a: 20, b: 20, c: -1, imm: 1, sz: 4},
		{k: pkJump, imm: 4, sz: 4},
		{k: pkLabel, imm: 3},
		{k: pkOpImm, sub: uint8(ir.OpAdd), w: 64, a: 20, b: 20, c: -1, imm: 2, sz: 4},
		{k: pkLabel, imm: 4},
		{k: pkOpImm, sub: uint8(ir.OpSub), w: 64, a: 21, b: 21, c: -1, imm: 1, sz: 4},
		{k: pkJump, imm: 0, sz: 4},
		{k: pkLabel, imm: 5},
		{k: pkRet, sz: 4},
	}
	for _, tc := range []struct {
		name string
		edit func([]bPhys)
	}{
		{"eligible", nil},
		{"nonzero-bound", func(p []bPhys) { p[1].imm = 1 }},
		{"unsigned", func(p []bPhys) { p[2].sub = uint8(ir.BranchBelowEqual) }},
		{"counter-write", func(p []bPhys) { p[7].a = 21 }},
		{"slow-counter-write", func(p []bPhys) { p[10].a = 21 }},
		{"call", func(p []bPhys) { p[10] = bPhys{k: pkCall, sz: 4} }},
		{"guard-register", func(p []bPhys) { p[1].b = 20 }},
		{"wrong-source", func(p []bPhys) { p[12].b = 20 }},
		{"step-two", func(p []bPhys) { p[12].imm = 2 }},
		{"word-decrement", func(p []bPhys) { p[12].w = 32 }},
		{"side-entry", func(p []bPhys) { p[15] = bPhys{k: pkJump, imm: 2, sz: 4} }},
		{"table-entry", func(p []bPhys) { p[15] = bPhys{k: pkJumpTable, sz: 4} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e baselineEngine
			e.alloc.labels = 6
			e.seqs = []bSequence{{ins: []machine.Instruction{{Op: machine.OpJumpTable, Table: []int{0, 4}}}}}
			input := slices.Clone(ps)
			if tc.edit != nil {
				tc.edit(input)
			}
			got := e.arm64Countdown(slices.Clone(input))
			if slices.Equal(got, input) == (tc.edit == nil) {
				t.Fatalf("unexpected countdown selection: %+v", got)
			}
		})
	}
}
