package compile

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
	"testing"
)

func TestCrowdedLabelClassSlots(t *testing.T) {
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
	regs := []physReg{0, 1}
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
		if homes[0] != 0 || homes[1] != 1 || homes[2] != -1 {
			t.Fatalf("label %d registers %v, want positional [0 1 -1]", label, homes)
		}
		if entry.slots[2] != 0 {
			t.Fatalf("label %d slots %v, want shared class slot 0", label, entry.slots)
		}
	}
	if count < 2 || e.reservedSlots != 1 {
		t.Fatalf("%d crowded labels use %d slots, want at least two labels sharing one", count, e.reservedSlots)
	}
}
