package compile

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"testing"
)

func TestLoopAlignmentLiteralTrimReach(t *testing.T) {
	for _, mode := range []string{"aligned", "maxpad-control"} {
		t.Run(mode, func(t *testing.T) {
			options := mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{})
			target, emitter := newMachineTarget(options), newMachineEmitter(options)
			s := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
			load := machine.Instruction{Op: machine.OpLiteralLoad, A: backend.VectorRegister(3), Bits: 64, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}}
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 8)}) // 0..8
			head := s.PC()
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 4)}) // header body
			s.Append(machine.Instruction{Op: machine.OpJump, Imm: 0})                       // back edge
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 8)}) // F
			s.Append(load)
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, (1<<20)-12)}) // G
			end := s.PC()
			s.Append(machine.Instruction{Op: machine.OpReturn})
			labels, bound := []int{head, end}, []bool{true, true}
			pads, err := reserveLoopPadding(s, labels, bound, nil, "arm64", 64)
			if err != nil {
				t.Fatal(err)
			}
			if labels, err = relaxControlLayoutPadding(s, labels, bound, target, true); err != nil {
				t.Fatal(err)
			}
			for n, i := range s.Instructions() {
				if i.Op == machine.OpLiteralLoad {
					pool := (s.PC() + 15) &^ 15
					t.Logf("max layout: load at %d long=%t delta=%d (limit %d)", s.Layout().PC(n), i.Long, pool-s.Layout().PC(n), 1<<20)
				}
			}
			if mode == "aligned" {
				if labels, err = trimLoopPadding(s, labels, bound, pads, "arm64", 64); err != nil {
					t.Fatal(err)
				}
			}
			resolved, err := machine.ResolveBranches(s, labels, bound, target.BranchFits)
			if err != nil {
				t.Fatal(err)
			}
			physical := physicalProgram{codeBytes: s.PC()}
			for _, i := range resolved {
				physical.code.add(&i.Instruction, i.PC)
			}
			finishLiterals(&physical)
			for n := 0; n < physical.code.count(); n++ {
				if i := physical.code.at(n); i.Op == machine.OpLiteralLoad {
					t.Logf("final: load at %d disp %d delta=%d header=%d", physical.code.pcAt(n), i.Disp, int(i.Disp)-physical.code.pcAt(n), labels[0])
				}
			}
			if _, err := assembleProgram(physical, newMachineAssembler(options, emitNative)); err != nil {
				t.Fatalf("assembly after trimming: %v", err)
			}
		})
	}
}
