package builder

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

func TestCheckpointBuilder(t *testing.T) {
	b := NewBuilder()
	record, _ := b.ParamNative()
	value, _ := b.ParamNative()
	address, _ := b.ConstNative(0x1000)
	key, _ := b.LoadBits(address, NativeBits)
	returned, err := b.Checkpoint(record, key)
	if err != nil || returned.Bits() != NativeBits {
		t.Fatalf("Checkpoint: %d bits, %v", returned.Bits(), err)
	}
	if err := b.CheckpointStart(record, value, address, key); err != nil {
		t.Fatal(err)
	}
	// Constant keys and operands other than native-width scalars are
	// rejected when the operation is built.
	narrow, _ := b.ParamBits(16)
	for name, err := range map[string]error{
		"constant key":         func() error { _, err := b.Checkpoint(record, address); return err }(),
		"constant start key":   b.CheckpointStart(record, value, address, address),
		"narrow record":        func() error { _, err := b.Checkpoint(narrow, key); return err }(),
		"narrow stack top":     b.CheckpointStart(record, narrow, address, key),
		"constant resume key":  b.Resume(record, value, address),
		"narrow resume value":  b.Resume(record, narrow, key),
		"other builder record": func() error { _, err := b.Checkpoint(Value{}, key); return err }(),
	} {
		if !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Resume ends a straight-line function without control flow, as a tail
	// call does.
	if err := b.Resume(record, returned, key); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Checkpoint(record, key); err == nil {
		t.Error("Checkpoint after Resume closed the block")
	}
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	code := program.Instructions()
	steps := program.Control().Steps
	last := steps[len(steps)-1]
	if last.Term != ir.TermResume || len(last.Args) != 3 || code[last.Args[1]].Op != ir.OpCheckpoint || !loaded(code[last.Args[2]].Op) {
		t.Fatalf("Resume step %+v", last)
	}
	start := code[last.Args[1]+1]
	if start.Op != ir.OpCheckpointStart || len(start.Args) != 4 || code[start.Args[2]].Op != ir.OpConst {
		t.Errorf("CheckpointStart %+v", start)
	}
}

func TestCheckpointResumeNeedsRootScope(t *testing.T) {
	b := NewBuilder()
	record, _ := b.ParamNative()
	address, _ := b.ConstNative(0x1000)
	key, _ := b.LoadBits(address, NativeBits)
	if err := b.Enter(); err != nil {
		t.Fatal(err)
	}
	if err := b.Resume(record, record, key); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("Resume in a nested scope: %v", err)
	}
}

// TestCheckpointSegments checks that a segment Builder emits a Resume step
// whose operands from earlier blocks are recorded as cross-block uses.
func TestCheckpointSegments(t *testing.T) {
	var steps []ir.ControlStep
	b := NewSegmentBuilder(func(seg *ir.Segment) error {
		steps = append(steps, seg.Step)
		return nil
	})
	record, _ := b.ParamNative()
	address, _ := b.ConstNative(0x1000)
	key, _ := b.LoadBits(address, NativeBits)
	returned, err := b.Checkpoint(record, key)
	if err != nil {
		t.Fatal(err)
	}
	resume := b.NewLabel()
	if err := b.Jump(resume); err != nil {
		t.Fatal(err)
	}
	if err := b.Bind(resume); err != nil {
		t.Fatal(err)
	}
	if err := b.Resume(record, returned, key); err != nil {
		t.Fatal(err)
	}
	if err := b.End(); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[1].Term != ir.TermResume || len(steps[1].Args) != 3 || steps[1].Args[1] != returned.id {
		t.Fatalf("segment steps %+v", steps)
	}
}

// loaded reports whether o loads a native-width key.
func loaded(o ir.Opcode) bool { return o == ir.OpLoad32 || o == ir.OpLoad64 }
