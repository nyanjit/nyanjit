package ir

import (
	"errors"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"testing"
)

// checkpointProgram is f(record, key, value, top, entry): a Checkpoint and a
// CheckpointStart of record, then a Resume of it with value. edit adjusts it
// before validation.
func checkpointProgram(bits uint8, edit func(p *Program, step *ControlStep)) *Program {
	p := &Program{Instructions: []Instruction{
		{Op: OpParam, Bits: bits}, {Op: OpParam, Bits: bits}, {Op: OpParam, Bits: bits}, {Op: OpParam, Bits: bits}, {Op: OpParam, Bits: bits},
		{Op: OpCheckpoint, A: 0, B: 1, Bits: bits},
		{Op: OpCheckpointStart, Args: []int{0, 3, 4, 1}},
	}, Control: &Control{
		Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
		Steps: []ControlStep{{IsLabel: true}, {Term: TermResume, End: 7, Arity: 5, Result: -1, To: -1, Other: -1, Args: []int{0, 2, 1}}},
	}}
	if edit != nil {
		edit(p, &p.Control.Steps[1])
	}
	return p
}

func TestCheckpointValidation(t *testing.T) {
	for _, bits := range []uint8{32, 64} {
		if err := checkpointProgram(bits, nil).Validate(); err != nil {
			t.Fatalf("%d bits: %v", bits, err)
		}
	}
	if err := checkpointProgram(0, nil).Validate(); err != nil {
		t.Fatalf("Bits 0 (64): %v", err)
	}
	if err := checkpointProgram(64, func(_ *Program, s *ControlStep) { s.Result, s.To = 0, 0 }).Validate(); err != nil {
		t.Errorf("zero Result and To: %v", err)
	}
	// A key loaded from a constant address is the intended pattern.
	loaded := checkpointProgram(64, func(p *Program, s *ControlStep) {
		p.Instructions = append(p.Instructions[:5], append([]Instruction{{Op: OpConst, Imm: 0x1000}, {Op: OpLoad64, A: 5}}, p.Instructions[5:]...)...)
		p.Instructions[7].B = 6
		p.Instructions[8].Args = []int{0, 3, 4, 6}
		s.End, s.Args = 9, []int{0, 2, 6}
	})
	if err := loaded.Validate(); err != nil {
		t.Fatalf("loaded key: %v", err)
	}
	constant := func(symbol string, key func(p *Program, s *ControlStep)) func(*Program, *ControlStep) {
		return func(p *Program, s *ControlStep) {
			p.Instructions = append(p.Instructions[:5], append([]Instruction{{Op: OpConst, Imm: 7, Symbol: symbol}}, p.Instructions[5:]...)...)
			p.Instructions[6].B = 1
			p.Instructions[7].Args = []int{0, 3, 4, 1}
			s.End = 8
			key(p, s)
		}
	}
	for name, edit := range map[string]func(*Program, *ControlStep){
		"constant checkpoint key":    constant("", func(p *Program, _ *ControlStep) { p.Instructions[6].B = 5 }),
		"symbol checkpoint key":      constant("key", func(p *Program, _ *ControlStep) { p.Instructions[6].B = 5 }),
		"constant start key":         constant("", func(p *Program, _ *ControlStep) { p.Instructions[7].Args[3] = 5 }),
		"symbol start key":           constant("key", func(p *Program, _ *ControlStep) { p.Instructions[7].Args[3] = 5 }),
		"constant resume key":        constant("", func(_ *Program, s *ControlStep) { s.Args[2] = 5 }),
		"symbol resume key":          constant("key", func(_ *Program, s *ControlStep) { s.Args[2] = 5 }),
		"narrow checkpoint":          func(p *Program, _ *ControlStep) { p.Instructions[5].Bits = 32 },
		"16-bit checkpoint":          func(p *Program, _ *ControlStep) { p.Instructions[1].Bits = 16; p.Instructions[5].Bits = 16 },
		"narrow checkpoint key":      func(p *Program, _ *ControlStep) { p.Instructions[1].Bits = 32 },
		"vector checkpoint":          func(p *Program, _ *ControlStep) { p.Instructions[5].Type = Vec(2, 64) },
		"checkpoint immediate":       func(p *Program, _ *ControlStep) { p.Instructions[5].Imm = 1 },
		"checkpoint Args":            func(p *Program, _ *ControlStep) { p.Instructions[5].Args = []int{0} },
		"narrow start operand":       func(p *Program, _ *ControlStep) { p.Instructions[3].Bits = 32 },
		"start with width":           func(p *Program, _ *ControlStep) { p.Instructions[6].Bits = 64 },
		"start with three operands":  func(p *Program, _ *ControlStep) { p.Instructions[6].Args = []int{0, 3, 1} },
		"start with five operands":   func(p *Program, _ *ControlStep) { p.Instructions[6].Args = []int{0, 3, 4, 2, 1} },
		"start with A":               func(p *Program, _ *ControlStep) { p.Instructions[6].A = 1 },
		"start using a non-value":    func(p *Program, _ *ControlStep) { p.Instructions[6].Args[1] = 6 },
		"resume with two operands":   func(_ *Program, s *ControlStep) { s.Args = []int{0, 1} },
		"resume with four operands":  func(_ *Program, s *ControlStep) { s.Args = []int{0, 2, 1, 1} },
		"resume narrow value":        func(p *Program, _ *ControlStep) { p.Instructions[2].Bits = 32 },
		"resume using a non-value":   func(_ *Program, s *ControlStep) { s.Args[1] = 6 },
		"resume edge":                func(_ *Program, s *ControlStep) { s.To = 1 },
		"resume Result":              func(_ *Program, s *ControlStep) { s.Result = 2 },
		"resume other edge":          func(_ *Program, s *ControlStep) { s.Other = 1 },
		"resume result parts":        func(_ *Program, s *ControlStep) { s.ResultParts = []int{0, 2} },
		"resume branch payload":      func(_ *Program, s *ControlStep) { s.OtherArgs = []int{0} },
		"resume predicate values":    func(_ *Program, s *ControlStep) { s.Values = []int{0} },
		"resume cases":               func(_ *Program, s *ControlStep) { s.Cases = []int{0} },
		"resume selector":            func(_ *Program, s *ControlStep) { s.Selector = 2 },
		"resume undefined operand":   func(_ *Program, s *ControlStep) { s.Args[0] = 9 },
		"resume predicate":           func(_ *Program, s *ControlStep) { s.Predicate = &PredicateExpr{Kind: PredicateCompare} },
		"checkpoint using non-value": func(p *Program, _ *ControlStep) { p.Instructions[5].A = 6 },
	} {
		if err := checkpointProgram(64, edit).Validate(); !errors.Is(err, ErrInvalidProgram) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestCheckpointOperands(t *testing.T) {
	if OpCheckpointStart.ProducesValue() || !OpCheckpoint.ProducesValue() {
		t.Fatal("OpCheckpoint defines a value and OpCheckpointStart none")
	}
	var buffer [4]int
	if got := (Instruction{Op: OpCheckpoint, A: 3, B: 4}).InputsInto(buffer[:0]); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Errorf("Checkpoint inputs %v", got)
	}
	if got := (Instruction{Op: OpCheckpointStart, Args: []int{1, 2, 3, 4}}).InputsInto(buffer[:0]); len(got) != 4 {
		t.Errorf("CheckpointStart inputs %v", got)
	}
	// A Checkpoint can repeat the code after it.
	sealed, err := Seal(checkpointProgram(64, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !sealed.Analysis().HasLoop() {
		t.Error("a program with a Checkpoint has no loop")
	}
}

func TestProgramBuilderResume(t *testing.T) {
	pb := NewProgramBuilder()
	entry := pb.Entry()
	record := pb.Param(entry, abi.Word{Bits: 64})
	value := pb.Param(entry, abi.Word{Bits: 64})
	address := pb.Append(entry, Instruction{Op: OpConst, Imm: 0x1000})
	key := pb.Append(entry, Instruction{Op: OpLoad64, A: address})
	resumed := pb.NewBlock()
	start := pb.NewBlock()
	checkpoint := pb.Append(entry, Instruction{Op: OpCheckpoint, A: record, B: key})
	pb.Branch(entry, &PredicateExpr{Kind: PredicateCompare, Value: checkpoint, Condition: BranchEqual}, start, nil, resumed, nil)
	pb.Append(start, Instruction{Op: OpCheckpointStart, Args: []int{record, value, value, key}})
	pb.Resume(start, record, value, key)
	pb.Return(resumed, checkpoint)
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	ins := sealed.Instructions()
	var resume *ControlStep
	for i := range sealed.Control().Steps {
		if step := &sealed.Control().Steps[i]; !step.IsLabel && step.Term == TermResume {
			resume = step
		}
	}
	if resume == nil || len(resume.Args) != 3 {
		t.Fatalf("no TermResume step with three operands: %+v", sealed.Control().Steps)
	}
	if ins[resume.Args[0]].Op != OpParam || ins[resume.Args[2]].Op != OpLoad64 {
		t.Errorf("resume operands %v name %v and %v", resume.Args, ins[resume.Args[0]].Op, ins[resume.Args[2]].Op)
	}
	for _, i := range ins {
		if i.Op == OpCheckpointStart && (len(i.Args) != 4 || ins[i.Args[3]].Op != OpLoad64) {
			t.Errorf("CheckpointStart operands %v", i.Args)
		}
	}

	// The ProgramBuilder checks operands as it goes, and Seal validates the key.
	pb = NewProgramBuilder()
	entry = pb.Entry()
	record = pb.Param(entry, abi.Word{Bits: 64})
	pb.Resume(entry, record, record, 7)
	if _, err := pb.Seal(); !errors.Is(err, ErrInvalidProgram) {
		t.Errorf("undefined key: %v", err)
	}
	pb = NewProgramBuilder()
	entry = pb.Entry()
	record = pb.Param(entry, abi.Word{Bits: 64})
	constant := pb.Append(entry, Instruction{Op: OpConst, Imm: 7})
	pb.Resume(entry, record, record, constant)
	if _, err := pb.Seal(); !errors.Is(err, ErrInvalidProgram) {
		t.Errorf("constant key: %v", err)
	}
}
