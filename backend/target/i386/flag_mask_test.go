package i386

import (
	"github.com/moriyoshi/nyanjit/backend"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestMaskOnlyFlagsMatchFacts(t *testing.T) {
	widths := []uint8{0, 8, 16, 32, 64, 128}
	counts := []uint64{0, 1, 7, 8, 16, 31, 32, 63, 64, 127, 128, 255, ^uint64(0)}
	arithmetic := []op.Opcode{op.OpAdd, op.OpSub, op.OpMul, op.OpAnd,
		op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight,
		op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned,
		op.OpAtomicLoad, op.OpAtomicStore, op.OpAtomicSwap, op.OpAtomicCompareSwap, op.OpAtomicAdd}
	for opcode := 0; opcode < 256; opcode++ {
		if !flagForms[opcode] {
			ins := machine.Instruction{Op: machine.Opcode(opcode)}
			if got := ModifiedFlags(ins); got != 0 {
				t.Errorf("opcode %d: unused flags %v", opcode, got)
			}
			continue
		}
		for _, width := range widths {
			for _, count := range counts {
				for _, a := range arithmetic {
					for carry := 0; carry < 3; carry++ {
						for _, preserve := range []bool{false, true} {
							for _, reg := range []uint8{0, 5} {
								ins := machine.Instruction{Op: machine.Opcode(opcode), Arithmetic: a, Bits: width, Imm: count,
									CarryMode: machine.CarryMode(carry), PreserveFlags: preserve, A: backend.Register(reg), B: 0, C: 1}
								if got, want := ModifiedFlags(ins), FlagFacts(ins).Modified; got != want {
									t.Fatalf("%+v: mask %v, facts %v", ins, got, want)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestMaskStreamsMatchAllFactStates(t *testing.T) {
	options := maskStreamOptions()
	before := machine.NewStream(options)
	options.ModifiedFlags = ModifiedFlags
	after := machine.NewStream(options)
	random := rand.New(rand.NewPCG(20261106, 7))
	widths := []uint8{0, 8, 16, 32, 64}
	arithmetic := []op.Opcode{op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic,
		op.OpRotateLeft, op.OpRotateRight, op.OpAtomicLoad, op.OpAtomicAdd, op.OpAtomicCompareSwap, op.OpFFromSigned, op.OpFToUnsigned}
	for n := range 4096 {
		ins := machine.Instruction{Op: machine.Opcode(random.IntN(256)), Arithmetic: arithmetic[random.IntN(len(arithmetic))],
			Bits: widths[random.IntN(len(widths))], Imm: uint64(random.IntN(65)), A: 0, B: 1, C: 2, D: 3,
			CarryMode: machine.CarryMode(random.IntN(3)), PreserveFlags: random.IntN(2) != 0}
		before.Append(ins)
		after.Append(ins)
		for _, s := range []*machine.Stream{before, after} {
			s.BindFlagValue(n+1, 1, 2, ins.Arithmetic, false)
			s.AliasFlagValue(n+10000, n+1, 32)
		}
		if !reflect.DeepEqual(before.Flags(), after.Flags()) || before.PC() != after.PC() || before.SizeAt(n) != after.SizeAt(n) ||
			before.ModifiedFlagsAt(n) != after.ModifiedFlagsAt(n) || before.FlagsClobbered() != after.FlagsClobbered() {
			t.Fatalf("instruction %d (%+v) changed cached state", n, ins)
		}
	}
}
