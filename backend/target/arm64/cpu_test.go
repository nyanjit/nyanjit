package arm64

import (
	"bytes"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func lseTestProfile(t testing.TB) abi.ResolvedCPU {
	t.Helper()
	p, err := (abi.CPUProfile{Extensions: []string{"lse"}}).Resolved("arm64")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestCPUProfileAtomicSizesAndBytes(t *testing.T) {
	for _, p := range []abi.ResolvedCPU{{}, lseTestProfile(t)} {
		for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
			for o := op.OpAtomicLoad; o <= op.OpAtomicCompareSwap; o++ {
				for _, w := range atomicWidths {
					ins := atomicForm(o, w)
					b := NewByteAssembler(stack, 0).WithCPU(p)
					if err := machine.Visit(ins, b); err != nil {
						t.Fatal(err)
					}
					want := NewByteAssembler(stack, 0)
					want.lse = p.Has("lse")
					if err := machine.Visit(ins, want); err != nil {
						t.Fatal(err)
					}
					text := NewTextAssembler(stack, 0).WithCPU(p)
					if err := machine.Visit(ins, text); err != nil {
						t.Fatal(err)
					}
					size := PhysicalSizeWithCPU(ins, stack, p, 0)
					if !bytes.Equal(b.Bytes(), want.Bytes()) || size != 4*atomicWords(o, p.Has("lse")) || size != text.AssembledSize() {
						t.Fatalf("%v/%d lse=%v: size=%d text=%d", o, w, p.Has("lse"), size, text.AssembledSize())
					}
				}
			}
		}
	}
}
func TestCPUProfileSwitchAndReset(t *testing.T) {
	ins := atomicForm(op.OpAtomicAdd, 64)
	b := NewByteAssembler(abi.StackNoUse, 0).WithCPU(lseTestProfile(t))
	b.Reset()
	if err := b.Atomic(ins); err != nil || len(b.Bytes()) != 4 {
		t.Fatalf("Reset lost LSE: %v", err)
	}
	b.Reset()
	b.WithCPU(abi.ResolvedCPU{})
	if err := b.Atomic(ins); err != nil || len(b.Bytes()) != 20 {
		t.Fatalf("zero profile did not restore exclusives: %v", err)
	}
	text := NewTextAssembler(abi.StackNoUse, 0)
	text.Move(1, 2)
	text.WithCPU(lseTestProfile(t))
	if err := text.Atomic(ins); err != nil {
		t.Fatal(err)
	}
	text.WithCPU(abi.ResolvedCPU{})
	if err := text.Atomic(ins); err != nil {
		t.Fatal(err)
	}
	if text.AssembledSize() != 28 || len(text.encoder().Bytes()) != 28 {
		t.Fatalf("text validator profile diverged: %d/%d", text.AssembledSize(), len(text.encoder().Bytes()))
	}
}
func TestCPUProfileRejectsForeignBeforeMutation(t *testing.T) {
	p, err := (abi.CPUProfile{}).Resolved("amd64")
	if err != nil {
		t.Fatal(err)
	}
	b := NewByteAssembler(abi.StackNoUse, 0).WithCPU(lseTestProfile(t))
	text := NewTextAssembler(abi.StackNoUse, 0).WithCPU(lseTestProfile(t))
	text.Move(1, 2)
	for _, f := range []func(){func() { b.WithCPU(p) }, func() { text.WithCPU(p) }, func() { PhysicalSizeWithCPU(atomicForm(op.OpAtomicAdd, 64), abi.StackNoUse, p, 0) }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("foreign profile did not panic")
				}
			}()
			f()
		}()
	}
	if !b.lse || !text.lse || !text.encoder().lse {
		t.Fatal("foreign profile changed assembler state")
	}
}
func TestCPUProfileRetainsOperandValidation(t *testing.T) {
	p := lseTestProfile(t)
	for _, ins := range []machine.Instruction{
		{Op: machine.OpAtomic, Arithmetic: op.OpAtomicAdd, Bits: 12, A: 3, B: 4, C: 5},
		{Op: machine.OpAtomic, Arithmetic: op.OpAtomicAdd, Bits: 64, A: 3, B: 3, C: 5},
		{Op: machine.OpAtomic, Arithmetic: op.OpAtomicAdd, Bits: 64, A: 3, B: 4, C: 5, Imm: 1},
	} {
		if PhysicalSizeWithCPU(ins, abi.StackNoUse, p, 0) != 0 {
			t.Fatal("invalid atomic sized")
		}
		if err := NewByteAssembler(abi.StackNoUse, 0).WithCPU(p).Atomic(ins); err == nil {
			t.Fatal("invalid atomic encoded")
		}
	}
}

func TestLSECASDoesNotKillFlagsInElider(t *testing.T) {
	for _, lse := range []bool{false, true} {
		profile := abi.ResolvedCPU{}
		if lse {
			profile = lseTestProfile(t)
		}
		s := machine.NewStream(machine.StreamOptions{
			Size: func(ins machine.Instruction) int {
				return PhysicalSizeWithCPU(ins, abi.StackPlatform, profile, 0)
			},
			// The public baseline facts conservatively invalidate CAS flags
			// even when LSE preserves them. They are not a definite kill.
			ModifiedFlags: ModifiedFlags, FlagFacts: FlagFacts,
		})
		s.Append(machine.Instruction{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 64, A: 0, B: 1, C: 2})
		s.Append(atomicForm(op.OpAtomicCompareSwap, 64))
		s.Append(machine.Instruction{Op: machine.OpJumpIf})
		label := s.PC()
		s.Append(machine.Instruction{Op: machine.OpReturn})
		if _, err := (Policy{}).ElideDeadFlags(s, []int{label}, []bool{true}); err != nil {
			t.Fatal(err)
		}
		if s.Instructions()[0].PreserveFlags == lse {
			t.Fatalf("lse %v: preceding ADD PreserveFlags %v", lse, s.Instructions()[0].PreserveFlags)
		}
	}
}

func TestLSECASDoesNotHideLoopExitFlags(t *testing.T) {
	for _, lse := range []bool{false, true} {
		profile := abi.ResolvedCPU{}
		if lse {
			profile = lseTestProfile(t)
		}
		s := machine.NewStream(machine.StreamOptions{
			Size: func(ins machine.Instruction) int {
				return PhysicalSizeWithCPU(ins, abi.StackPlatform, profile, 0)
			}, ModifiedFlags: ModifiedFlags, FlagFacts: FlagFacts,
		})
		s.Append(machine.Instruction{Op: machine.OpDec, Bits: 64, A: 0, B: 0})
		s.Append(machine.Instruction{Op: machine.OpJumpIf, Condition: op.BranchNotEqual})
		s.Append(atomicForm(op.OpAtomicCompareSwap, 64))
		s.Append(machine.Instruction{Op: machine.OpSelectFlags, A: 7, C: 8, D: 9, Condition: op.BranchEqual})
		s.Append(machine.Instruction{Op: machine.OpReturn})
		if _, _, err := (Policy{}).FuseLoops(s, []int{0}, []bool{true}); err != nil {
			t.Fatal(err)
		}
		if (s.Instructions()[1].Op == machine.OpBranchZero) == lse {
			t.Fatalf("lse %v: fused loop despite live exit flags", lse)
		}
	}
}
