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
	key := loadedKey(b, address)
	returned, err := b.Checkpoint(record, key)
	if err != nil || returned.Type() != ir.Native() {
		t.Fatalf("Checkpoint: type %v, %v", returned.Type(), err)
	}
	if err := b.CheckpointStart(record, value, address, key); err != nil {
		t.Fatal(err)
	}
	// Constant keys and operands other than native scalars, 64-bit ones
	// included, are rejected when the operation is built.
	narrow, _ := b.ParamBits(16)
	wide, _ := b.Param()
	for name, err := range map[string]error{
		"constant key":         func() error { _, err := b.Checkpoint(record, address); return err }(),
		"constant start key":   b.CheckpointStart(record, value, address, address),
		"narrow record":        func() error { _, err := b.Checkpoint(narrow, key); return err }(),
		"64-bit record":        func() error { _, err := b.Checkpoint(wide, key); return err }(),
		"64-bit key":           func() error { _, err := b.Checkpoint(record, wide); return err }(),
		"64-bit entry":         b.CheckpointStart(record, value, wide, key),
		"64-bit resume value":  b.Resume(record, wide, key),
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
	if last.Term != ir.TermResume || len(last.Args) != 3 || code[last.Args[1]].Op != ir.OpCheckpoint || !loaded(code, last.Args[2]) {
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
	key := loadedKey(b, address)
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
	key := loadedKey(b, address)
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

// loadedKey loads a native key from address, as a program does with its
// secret: a 64-bit load cast to the native width.
func loadedKey(b *Builder, address Value) Value {
	word, _ := b.LoadBits(address, 64)
	key, _ := b.CastNative(word)
	return key
}

// loaded reports whether value id of code is a loaded native key.
func loaded(code []ir.Instruction, id int) bool {
	ins := code[id]
	return ins.Op == ir.OpCastUnsigned && ins.Bits == ir.NativeWidth && code[ins.A].Op == ir.OpLoad64
}
