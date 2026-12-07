//go:build linux && arm64

package arm64

import (
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"golang.org/x/sys/cpu"
)

func TestLSEFlagLivenessExecutes(t *testing.T) {
	if !cpu.ARM64.HasATOMICS {
		t.Skip("host lacks LSE")
	}
	for _, loop := range []bool{false, true} {
		for _, expected := range []uint64{0, 5} {
			profile := lseTestProfile(t)
			s := machine.NewStream(machine.StreamOptions{Size: func(i machine.Instruction) int { return PhysicalSizeWithCPU(i, abi.StackNoUse, profile, 0) }, ModifiedFlags: ModifiedFlags, FlagFacts: FlagFacts})
			for _, i := range []machine.Instruction{
				{Op: machine.OpMove, A: 10, B: 0},
				{Op: machine.OpConst, A: 11, Imm: expected}, {Op: machine.OpConst, A: 12, Imm: 13},
				{Op: machine.OpConst, A: 15, Imm: 1}, {Op: machine.OpCompareImmediate, A: 15, Imm: 0},
			} {
				s.Append(i)
			}
			var labels []int
			var bound []bool
			if loop {
				s.Append(machine.Instruction{Op: machine.OpConst, A: 0, Imm: 2})
				labels, bound = []int{s.PC()}, []bool{true}
				s.Append(machine.Instruction{Op: machine.OpDec, Bits: 64, A: 0, B: 0})
				s.Append(machine.Instruction{Op: machine.OpJumpIf, Condition: op.BranchNotEqual})
			} else {
				s.Append(machine.Instruction{Op: machine.OpConst, A: 4, Imm: ^uint64(0)})
				s.Append(machine.Instruction{Op: machine.OpConst, A: 5, Imm: 1})
				s.Append(machine.Instruction{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 64, A: 3, B: 4, C: 5})
			}
			s.Append(machine.Instruction{Op: machine.OpAtomic, Arithmetic: op.OpAtomicCompareSwap, Bits: 64, A: 9, B: 10, C: 11, D: 12})
			s.Append(machine.Instruction{Op: machine.OpConst, A: 13, Imm: 7})
			s.Append(machine.Instruction{Op: machine.OpConst, A: 14, Imm: 9})
			s.Append(machine.Instruction{Op: machine.OpSelectFlags, A: 0, C: 13, D: 14, Condition: op.BranchEqual})
			s.Append(machine.Instruction{Op: machine.OpReturn})
			policy := NewPolicy(abi.C, abi.StackNoUse)
			var err error
			labels, bound, err = policy.FuseLoops(s, labels, bound)
			if err != nil {
				t.Fatal(err)
			}
			labels, err = policy.ElideDeadFlags(s, labels, bound)
			if err != nil {
				t.Fatal(err)
			}
			located, err := machine.ResolveBranches(s, labels, bound, policy.BranchFits)
			if err != nil {
				t.Fatal(err)
			}
			asm := NewByteAssembler(abi.StackNoUse, 0).WithCPU(profile)
			for _, ins := range located {
				asm.SetPC(ins.PC)
				if err := machine.Visit(ins.Instruction, asm); err != nil {
					t.Fatal(err)
				}
			}
			code, err := execution.NewCode(asm.Bytes(), execution.CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: slices.Repeat([]abi.Word{{Bits: 64}}, 1)}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			memory := uint64(5)
			got, err := code.Call(execution.Words(&memory)...)
			code.Close()
			wantMemory := uint64(5)
			if expected == 5 {
				wantMemory = 13
			}
			if err != nil || got != 7 || memory != wantMemory {
				t.Fatalf("loop %v expected %d: got %d, memory %d, error %v", loop, expected, got, memory, err)
			}
		}
	}
}
