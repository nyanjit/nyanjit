package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
	"testing"
)

func TestCrowdedLabelClassSlots(t *testing.T) {
	t.Run("one overflow", func(t *testing.T) { checkCrowdedLabelSlots(t, []physReg{0, 1}) })
	t.Run("two overflows", func(t *testing.T) { checkCrowdedLabelSlots(t, []physReg{0}) })
}

func checkCrowdedLabelSlots(t *testing.T, regs []physReg) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	typ := ir.Scalar(64)
	head, body := pb.NewBlock(typ, typ, typ), pb.NewBlock(typ, typ, typ)
	pb.Jump(entry, head, x, x, x)
	hp := []int{pb.BlockParam(head, 0), pb.BlockParam(head, 1), pb.BlockParam(head, 2)}
	pb.Jump(head, body, hp...)
	bp := []int{pb.BlockParam(body, 0), pb.BlockParam(body, 1), pb.BlockParam(body, 2)}
	pb.Jump(body, head, bp[1], bp[2], bp[0])
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	options := uncheckedTarget(TargetSpec{Architecture: "arm64"}).options(Func{ABI: abi.C})
	options.plainHomes = true
	input, err := inputForLowering(p, variablePromotion, options)
	if err != nil {
		t.Fatal(err)
	}
	n := len(input.control.Labels)
	e := NewEmitter()
	e.blockOf = make([]int, n)
	e.entries = make([]blockEntry, n)
	for i := range e.blockOf {
		e.blockOf[i] = i
	}
	aliases := make([]int, n)
	for i := range aliases {
		aliases[i] = i
	}
	var ints []int
	var bytes []uint8

	err = assignLabelHomes(e, input, options, newMachineTarget(options), regs, nil, func(int) []bool { return nil }, aliases, new(controlBuffers), &ints, &bytes)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for label, entry := range e.entries {
		homes := entry.registers
		if len(homes) != 3 {
			continue
		}
		count++
		for i, reg := range regs {
			if homes[i] != int(reg) {
				t.Fatalf("label %d registers %v, want prefix %v", label, homes, regs)
			}
		}
		// All parameters rotate through the same class. Its first overflow
		// can reuse slot 0 across labels, but simultaneous values must not alias.
		for i := len(regs); i < len(homes); i++ {
			slot := entry.slots[i]
			if homes[i] != -1 || slot < 0 || slot >= e.reservedSlots || (i == len(regs)) != (slot == 0) {
				t.Fatalf("label %d: registers %v slots %v with %d reserved", label, homes, entry.slots, e.reservedSlots)
			}
		}
	}
	if count < 2 || e.reservedSlots < 3-len(regs) || len(regs) == 2 && e.reservedSlots != 1 {
		t.Fatalf("%d crowded labels use %d slots with registers %v", count, e.reservedSlots, regs)
	}
}
