package i386

import (
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func maskStreamOptions() machine.StreamOptions {
	return machine.StreamOptions{Size: func(i machine.Instruction) int { return PhysicalSize(i, abi.StackNoUse, 0) }, FlagFacts: FlagFacts, ModifiedFlags: func(ins machine.Instruction) machine.FlagMask { return FlagFacts(ins).Modified }}
}
func TestMaskStreamKeepsProvenance(t *testing.T) {
	options := maskStreamOptions()
	options.ModifiedFlags = ModifiedFlags
	baseline, fast := machine.NewStream(maskStreamOptions()), machine.NewStream(options)
	sequence := []machine.Instruction{
		{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 32, A: 0, B: 1, C: 2},
		{Op: machine.OpMove, A: 3, B: 0},
		{Op: machine.OpConst, A: 2, Imm: 7},
		{Op: machine.OpInc, A: 0, B: 0, Bits: 32},
		{Op: machine.OpShift, Arithmetic: op.OpRotateLeft, Bits: 32, A: 0, B: 0, Imm: 7},
		{Op: machine.OpMove, A: 1, B: 0},
		{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 32, A: 3, B: 0, C: 1, PreserveFlags: true},
		{Op: machine.OpNarrow, A: 0, B: 0, Imm: 8},
		{Op: machine.OpShift, Arithmetic: op.OpShiftLeft, Bits: 32, A: 0, B: 0, Imm: 0},
		{Op: machine.OpSignExtend, A: 1, B: 0, Imm: 8},
	}
	for trial := range 16 {
		for n, ins := range sequence {
			baseline.Append(ins)
			fast.Append(ins)
			id := trial*len(sequence) + n
			baseline.BindFlagValue(id, 1, 2, ins.Arithmetic, false)
			fast.BindFlagValue(id, 1, 2, ins.Arithmetic, false)
			baseline.AliasFlagValue(id+1000, id, 32)
			fast.AliasFlagValue(id+1000, id, 32)
			if !reflect.DeepEqual(baseline.Flags(), fast.Flags()) || baseline.PC() != fast.PC() || baseline.FlagsClobbered() != fast.FlagsClobbered() || baseline.ModifiedFlagsAt(id) != fast.ModifiedFlagsAt(id) {
				t.Fatalf("instruction %d: state differs", id)
			}
		}
	}
}
func BenchmarkMaskStream(b *testing.B) {
	for _, fast := range []bool{false, true} {
		name := "facts"
		if fast {
			name = "mask-zero"
		}
		b.Run(name, func(b *testing.B) {
			var w machine.Workspace
			seq := []machine.Instruction{
				{Op: machine.OpMove, A: 0, B: 1}, {Op: machine.OpConst, A: 1, Imm: 7},
				{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 32, A: 0, B: 0, C: 1},
				{Op: machine.OpMove, A: 3, B: 0}, {Op: machine.OpShift, Arithmetic: op.OpShiftLeft, Bits: 32, A: 0, B: 0, Imm: 0},
			}
			b.ReportAllocs()
			for b.Loop() {
				options := maskStreamOptions()
				if fast {
					options.ModifiedFlags = ModifiedFlags
				}
				s := w.Stream(options)
				for range 64 {
					for _, ins := range seq {
						s.Append(ins)
					}
				}
				if len(s.Instructions()) != 320 {
					b.Fatal("lost instructions")
				}
				w.Reset()
			}
		})
	}
}
