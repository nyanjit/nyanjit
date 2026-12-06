package compile_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// checkpointPrograms are one-segment programs of each checkpoint form, with
// operands of width bits: a Checkpoint returned, a CheckpointStart, a
// Resume, and a Checkpoint beside a vector operation.
func checkpointPrograms(bits uint8) map[string]*ir.Program {
	params := func(n int) []ir.Instruction {
		code := make([]ir.Instruction, n)
		for i := range code {
			code[i] = ir.Instruction{Op: ir.OpParam, Bits: bits}
		}
		return code
	}
	program := func(code []ir.Instruction, arity int, step ir.ControlStep) *ir.Program {
		step.End, step.Arity, step.To, step.Other = len(code), arity, -1, -1
		return &ir.Program{Arity: arity, Instructions: code, Result: -1, Control: &ir.Control{
			Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
			Steps: []ir.ControlStep{{IsLabel: true}, step},
		}}
	}
	checkpoint := append(params(2), ir.Instruction{Op: ir.OpCheckpoint, A: 0, B: 1, Bits: bits})
	start := append(params(4), ir.Instruction{Op: ir.OpCheckpointStart, Args: []int{0, 1, 2, 3}})
	vector := append(params(2), ir.Instruction{Op: ir.OpVLoad, A: 0, Type: ir.Vec(4, 32), Bits: 32},
		ir.Instruction{Op: ir.OpVStore, A: 0, B: 2, Type: ir.Vec(4, 32), Bits: 32},
		ir.Instruction{Op: ir.OpCheckpoint, A: 0, B: 1, Bits: bits})
	return map[string]*ir.Program{
		"Checkpoint":      program(checkpoint, 2, ir.ControlStep{Term: ir.TermReturn, Result: 2}),
		"CheckpointStart": program(start, 4, ir.ControlStep{Term: ir.TermReturn, Result: 0}),
		"Resume":          program(params(3), 3, ir.ControlStep{Term: ir.TermResume, Result: -1, Args: []int{0, 1, 2}}),
		"vector":          program(vector, 2, ir.ControlStep{Term: ir.TermReturn, Result: 4}),
	}
}

// TestCheckpointLowers checks that Lower and a Stream lower every
// checkpoint form on every target and tier, with the C ABI in
// ContextForeign, and that their listings agree; the Emitter, which takes
// the SSA pipeline, still refuses one.
func TestCheckpointLowers(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		bits := uint8(64)
		if arch == "386" {
			bits = 32
		}
		for name, p := range checkpointPrograms(bits) {
			program, err := ir.Seal(p)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, program, tailForeign)
				if err != nil {
					t.Errorf("%s tier %d %s: Lower returned %v", arch, tier, name, err)
					continue
				}
				want, err := u.Listing()
				if err != nil {
					t.Errorf("%s tier %d %s: Listing returned %v", arch, tier, name, err)
					continue
				}
				// A Stream scalarizes vectors segment by segment, so only
				// the scalar programs' listings agree with Lower's.
				for _, check := range []bool{false, true} {
					f := tailForeign
					f.CheckSegments = check
					stream, err := compile.NewStream(target, f)
					if err != nil {
						t.Fatal(err)
					}
					control := program.Control()
					err = stream.Segment(&ir.Segment{Labels: []ir.Label{0}, Code: program.Instructions(), Step: control.Steps[1]})
					var su *compile.Unit
					if err == nil {
						su, err = stream.Unit()
					}
					if err != nil {
						t.Errorf("%s tier %d %s CheckSegments %t: Stream returned %v", arch, tier, name, check, err)
						continue
					}
					if got, _ := su.Listing(); got != want && name != "vector" {
						t.Errorf("%s tier %d %s CheckSegments %t: Stream listing differs from Lower's:\n%s\nwant\n%s", arch, tier, name, check, got, want)
					}
				}
			}
		}
	}
	// The Emitter takes straight-line fragments through the SSA pipeline.
	fragment, err := ir.Seal(&ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpConst, Imm: 0x1000}, {Op: ir.OpLoad64, A: 0}, {Op: ir.OpCheckpoint, A: 0, B: 1},
	}, Result: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := compile.NewEmitter().AppendProgram(fragment); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("Emitter.AppendProgram returned %v", err)
	}
}
