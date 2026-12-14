package compile

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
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
		// All parameters rotate through the same class. Each overflow
		// can reuse its slot across labels, but simultaneous values must not alias.
		for i := len(regs); i < len(homes); i++ {
			slot := entry.slots[i]
			if homes[i] != -1 || slot != i-len(regs) {
				t.Fatalf("label %d: registers %v slots %v with %d reserved", label, homes, entry.slots, e.reservedSlots)
			}
		}
	}
	if count < 2 || e.reservedSlots != 3-len(regs) {
		t.Fatalf("%d crowded labels use %d slots with registers %v", count, e.reservedSlots, regs)
	}
}

// An existing pair can still be reused when the frame is full. Its
// record index is independent of the words reserved for Vars.
func TestLabelSlotReuseAtLimit(t *testing.T) {
	e := &Emitter{reservedSlots: maxSpillSlots - 4}
	c := labelClasses{home: make([]int32, 1), slotStart: make([]int32, 0, 2),
		slotNext: make([]int32, 2), slotStamp: make([]int32, 2), slotLast: make([]int32, 2)}
	for stamp, count := range []int{2, 1, 2} {
		for i := range count {
			slot, err := c.takeSlot(e, 0, 2, int32(stamp+1))
			if err != nil || slot != maxSpillSlots-4+2*i {
				t.Fatalf("label %d pair %d: slot %d, error %v", stamp, i, slot, err)
			}
		}
	}
	_, err := c.takeSlot(e, 0, 2, 3)
	var limit *LimitError
	if !errors.As(err, &limit) || limit.Kind != LimitSpillWords || limit.Needed != maxSpillSlots+2 {
		t.Fatalf("third simultaneous pair: %v", err)
	}
}
