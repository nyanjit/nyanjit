package compile

import (
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	targetarm64 "github.com/moriyoshi/nyanjit/backend/target/arm64"
)

func TestARM64LSEEffectsFollowCPU(t *testing.T) {
	for _, lse := range []bool{false, true} {
		o := compileOptions{Architecture: "arm64", ABI: abi.C, Stack: abi.StackPlatform}
		if lse {
			o.CPU.Extensions = []string{"lse"}
		}
		target := newARM64MachineTarget(o).(*arm64Target)
		for operation := op.OpAtomicLoad; operation <= op.OpAtomicCompareSwap; operation++ {
			e := new(physicalEmitter)
			initARM64MachineEmitter(e, o)
			ins := physicalInsn{Op: machine.OpAtomic, Arithmetic: operation, Bits: 64, A: 3, B: 4, C: 5, D: 6}
			e.append(ins)
			wantFlags := !lse && operation == op.OpAtomicCompareSwap
			if e.flagsClobbered() != wantFlags {
				t.Fatalf("lse %v, %v: FlagsClobbered %v", lse, operation, e.flagsClobbered())
			}
			if lse {
				var want []backend.Register
				if operation == op.OpAtomicAnd {
					want = []backend.Register{16}
				}
				if got := target.ImplicitWrites(ins); !slices.Equal(got, want) {
					t.Fatalf("%v implicit writes %v, want %v", operation, got, want)
				}
			}
		}
		e := new(physicalEmitter)
		initARM64MachineEmitter(e, o)
		e.append(physicalInsn{Op: machine.OpBinary, Arithmetic: op.OpSub, Bits: 64, A: 0, B: 1, C: 2})
		e.bindFlagValue(7, 1, 2, op.OpSub, false)
		emitAtomic(e, &machineInstruction{Op: mAtomic, Arithmetic: op.OpAtomicCompareSwap, Bits: 64, Dst: 8}, 3, []physReg{4, 5, 6})
		if e.currentFlags().Zero.MatchesValue(7) != lse {
			t.Fatalf("lse %v: CAS flag provenance %+v", lse, e.currentFlags())
		}
	}
}

func TestARM64LSESizeCallbacksMatchEncoder(t *testing.T) {
	for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
		for _, homes := range []int{0, 9} {
			for operation := op.OpAtomicLoad; operation <= op.OpAtomicCompareSwap; operation++ {
				for _, width := range []uint8{8, 16, 32, 64} {
					ins := physicalInsn{Op: machine.OpAtomic, Arithmetic: operation, Bits: width, A: 3, B: 4, C: 5, D: 6}
					b := targetarm64.NewByteAssembler(stack, homes).WithCPU(arm64LSEProfile)
					if err := b.Atomic(ins); err != nil {
						t.Fatal(err)
					}
					if got := arm64LSESizeFunc(stack, homes)(ins); got != len(b.Bytes()) {
						t.Fatalf("%v/%d stack %d homes %d: size %d, bytes %d", operation, width, stack, homes, got, len(b.Bytes()))
					}
				}
			}
		}
	}
}

func TestARM64BaselineEncoderRebindsCPU(t *testing.T) {
	e := &baselineEngine{options: compileOptions{Architecture: "arm64", Stack: abi.StackNoUse}}
	arch := arm64BaselineArch{}
	ins := physicalInsn{Op: machine.OpAtomic, Arithmetic: op.OpAtomicAdd, Bits: 64, A: 3, B: 4, C: 5}
	var original *targetarm64.ByteAssembler
	for _, lse := range []bool{false, true, false, true} {
		e.options.CPU = abi.CPUProfile{}
		want := 20
		if lse {
			e.options.CPU.Extensions = []string{"lse"}
			want = 4
		}
		b := arch.encoder(e, false).(*targetarm64.ByteAssembler)
		if original != nil && original != b {
			t.Fatal("CPU switch discarded reusable byte storage")
		}
		original = b
		sizer := e.emit.scratch(e)
		sizer.Reset()
		text := arch.encoder(e, true).(*targetarm64.TextAssembler)
		for _, enc := range []interface {
			Atomic(machine.Instruction) error
		}{b, sizer, text} {
			if err := enc.Atomic(ins); err != nil {
				t.Fatal(err)
			}
		}
		if len(b.Bytes()) != want || len(sizer.Bytes()) != want || text.AssembledSize() != want {
			t.Fatalf("lse %v: bytes %d, size %d, text %d; want %d", lse, len(b.Bytes()), len(sizer.Bytes()), text.AssembledSize(), want)
		}
	}
}
