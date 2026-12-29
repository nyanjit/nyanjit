package target_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// TestNoRegisterRejected checks that no target encodes backend.NoRegister
// as a register: each instruction encodes with registers 5 and 6 and is
// rejected with NoRegister in any one of its register fields.
func TestNoRegisterRejected(t *testing.T) {
	type field func(*machine.Instruction) *backend.Register
	a := func(i *machine.Instruction) *backend.Register { return &i.A }
	b := func(i *machine.Instruction) *backend.Register { return &i.B }
	c := func(i *machine.Instruction) *backend.Register { return &i.C }
	cases := []struct {
		ins    machine.Instruction
		fields []field
	}{
		{machine.Instruction{Op: machine.OpMove, A: 5, B: 6}, []field{a, b}},
		{machine.Instruction{Op: machine.OpConst, A: 5, Imm: 1}, []field{a}},
		{machine.Instruction{Op: machine.OpBinary, Arithmetic: op.OpXor, Bits: 64, A: 5, B: 5, C: 6}, []field{a, b, c}},
		{machine.Instruction{Op: machine.OpLoadOffset, A: 5, B: 6, Disp: 8}, []field{a, b}},
		{machine.Instruction{Op: machine.OpStoreOffset, A: 5, B: 6, Disp: 8}, []field{a, b}},
		{machine.Instruction{Op: machine.OpStackPointer, A: 5}, []field{a}},
		{machine.Instruction{Op: machine.OpSetStackPointer, A: 5}, []field{a}},
		{machine.Instruction{Op: machine.OpLocalAddress, A: 5, Imm: 64}, []field{a}},
		{machine.Instruction{Op: machine.OpJumpRegister, A: 5}, []field{a}},
	}
	for _, target := range formTargets(t) {
		for _, tc := range cases {
			ins := tc.ins
			if target.dir == "i386" && ins.Op == machine.OpBinary {
				ins.Bits = 32
			}
			if target.dir == "ebpf" && ins.Op >= machine.OpStackPointer {
				continue // no stack pointer, local addresses or indirect jumps
			}
			if _, err := target.assemble(ins); err != nil {
				t.Fatalf("%s: %+v does not encode: %v", target.dir, ins, err)
			}
			for _, f := range tc.fields {
				bad := ins
				*f(&bad) = backend.NoRegister
				if code, err := target.assemble(bad); err == nil {
					t.Errorf("%s: %+v encodes as % x", target.dir, bad, code)
				}
			}
		}
	}
}
