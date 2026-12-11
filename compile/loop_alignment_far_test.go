package compile

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestLoopAlignmentFarLiteralAddress exercises the real 16 MiB ARM64 address
// boundary. A max-pad layout can fit while the final aligned layout does not.
func TestLoopAlignmentFarLiteralAddress(t *testing.T) {
	options := mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{})
	target, emitter := newMachineTarget(options), newMachineEmitter(options)
	filler := make([]byte, (1<<24)+128)
	found := false
	for adjust := -96; adjust <= 96; adjust += 4 {
		s := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
		s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 8)})
		head := s.PC()
		s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 4)})
		s.Append(machine.Instruction{Op: machine.OpJump, Imm: 0})
		s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 8)})
		s.Append(machine.Instruction{Op: machine.OpLiteralAddress, A: 3, Imm: 8, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}})
		s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: filler[:(1<<24)+adjust]})
		s.Append(machine.Instruction{Op: machine.OpReturn})
		original := append([]machine.Instruction(nil), s.Instructions()...)
		labels, bound := []int{head}, []bool{true}
		pads, err := reserveLoopPadding(s, labels, bound, nil, "arm64", 64)
		if err != nil {
			t.Fatal(err)
		}
		labels, err = relaxControlLayoutPadding(s, labels, bound, target, true)
		if err != nil {
			continue
		}
		distance := func() int {
			for i, ins := range s.Instructions() {
				if ins.Op == machine.OpLiteralAddress {
					return ((s.PC() + 15) &^ 15) - s.Layout().PC(i)
				}
			}
			t.Fatal("missing address")
			return 0
		}
		maxDelta := distance()
		labels, err = trimLoopPadding(s, labels, bound, pads, "arm64", 64)
		finalDelta := distance()
		if maxDelta > 4095<<12+4095 || finalDelta <= 4095<<12+4095 {
			if err != nil && !errors.Is(err, ErrBackendLimit) {
				t.Fatal(err)
			}
			continue
		}
		if !errors.Is(err, ErrBackendLimit) {
			t.Fatalf("final displacement %d: got %v, want ErrBackendLimit", finalDelta, err)
		}
		resolved, err := machine.ResolveBranches(s, labels, bound, target.BranchFits)
		if err != nil {
			t.Fatal(err)
		}
		physical := physicalProgram{codeBytes: s.PC()}
		for _, ins := range resolved {
			physical.code.add(&ins.Instruction, ins.PC)
		}
		finishLiterals(&physical)
		if _, err := assembleProgram(physical, newMachineAssembler(options, emitNative)); !errors.Is(err, ErrBackendLimit) {
			t.Fatalf("final encoder: got %v, want ErrBackendLimit", err)
		}
		control := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
		for _, ins := range original {
			control.Append(ins)
		}
		cl, err := relaxControlLayout(control, []int{head}, bound, target)
		if err != nil {
			t.Fatalf("alignment-0 control relaxation: %v", err)
		}
		cr, err := machine.ResolveBranches(control, cl, bound, target.BranchFits)
		if err != nil {
			t.Fatal(err)
		}
		cp := physicalProgram{codeBytes: control.PC()}
		for _, ins := range cr {
			cp.code.add(&ins.Instruction, ins.PC)
		}
		finishLiterals(&cp)
		if _, err := assembleProgram(cp, newMachineAssembler(options, emitNative)); err != nil {
			t.Fatalf("alignment-0 control: %v", err)
		}
		// The same unaligned shape with a little more code must fail during
		// layout relaxation, as the final trimmed check now does for alignment.
		over := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
		for _, ins := range original {
			if ins.Op == machine.OpLiteralData && len(ins.Data) > 1<<20 {
				ins.Data = filler[:len(ins.Data)+64]
			}
			over.Append(ins)
		}
		if _, err := relaxControlLayout(over, []int{head}, bound, target); !errors.Is(err, ErrBackendLimit) {
			t.Fatalf("alignment-0 over-limit layout: got %v, want ErrBackendLimit", err)
		}
		t.Logf("max-pad delta %d; final delta %d gives ErrBackendLimit before encoding; alignment-0 assembles and over-limit alignment-0 fails layout", maxDelta, finalDelta)
		found = true
		break
	}
	if !found {
		t.Fatal("16 MiB witness not found")
	}
}
