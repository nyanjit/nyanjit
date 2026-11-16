package compile

import (
	"fmt"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestARM64FoldBranchOverJump(t *testing.T) {
	for _, kind := range []machine.Opcode{machine.OpBranchZero, machine.OpBranchBit, machine.OpJumpIf} {
		t.Run("different-target-"+fmt.Sprint(kind), func(t *testing.T) {
			s := machine.NewStream(machine.StreamOptions{Size: arm64SizeFunc(abi.StackPlatform, 0)})
			s.Append(machine.Instruction{Op: kind, Bits: 32, A: 1, Condition: op.BranchEqual, Imm: 0})
			s.Append(machine.Instruction{Op: machine.OpJump, Imm: 1})
			s.Append(machine.Instruction{Op: machine.OpReturn})
			s.Append(machine.Instruction{Op: machine.OpReturn})
			_, err := foldARM64BranchOverJump(s, []int{12, 8}, []bool{true, true}, newARM64MachineTarget(compileOptions{}))
			if err != nil {
				t.Fatal(err)
			}
			if ins := s.Instructions(); len(ins) != 4 || ins[0].Imm != 0 || ins[0].Condition != op.BranchEqual || ins[1].Op != machine.OpJump {
				t.Fatalf("different target was folded: %+v", ins)
			}
		})
		for _, labeled := range []bool{false, true} {
			s := machine.NewStream(machine.StreamOptions{Size: arm64SizeFunc(abi.StackPlatform, 0)})
			s.Append(machine.Instruction{Op: kind, Bits: 32, A: 1, Condition: op.BranchEqual, Imm: 0})
			s.Append(machine.Instruction{Op: machine.OpJump, Imm: 1})
			s.Append(machine.Instruction{Op: machine.OpReturn})
			s.Append(machine.Instruction{Op: machine.OpReturn})
			labels, bound := []int{8, 12, 4}, []bool{true, true, labeled}
			target := newARM64MachineTarget(compileOptions{})
			labels, err := foldARM64BranchOverJump(s, labels, bound, target)
			if err != nil {
				t.Fatal(err)
			}
			if labeled {
				if len(s.Instructions()) != 4 {
					t.Fatalf("%v: independently labeled jump removed", kind)
				}
				continue
			}
			ins := s.Instructions()
			if len(ins) != 3 || ins[0].Condition != op.BranchNotEqual || ins[0].Imm != 1 || labels[0] != 4 || labels[1] != 8 {
				t.Fatalf("%v: instructions %+v, labels %v", kind, ins, labels)
			}
		}
	}
}

func TestARM64FoldBranchOverJumpOutOfRange(t *testing.T) {
	s := machine.NewStream(machine.StreamOptions{Size: arm64SizeFunc(abi.StackPlatform, 0)})
	s.Append(machine.Instruction{Op: machine.OpBranchBit, Bits: 32, A: 1, Condition: op.BranchEqual, Imm: 0})
	s.Append(machine.Instruction{Op: machine.OpJump, Imm: 1})
	for range 8192 {
		s.Append(machine.Instruction{Op: machine.OpMove, A: 1, B: 2})
	}
	s.Append(machine.Instruction{Op: machine.OpReturn})
	labels, bound := []int{8, s.PC() - 4}, []bool{true, true}
	_, err := foldARM64BranchOverJump(s, labels, bound, newARM64MachineTarget(compileOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Instructions()) != 8195 || s.Instructions()[0].Imm != 0 || s.Instructions()[1].Op != machine.OpJump {
		t.Fatal("out-of-range branch was folded")
	}
}
