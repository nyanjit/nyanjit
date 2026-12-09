package nyanjit_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// buildCheckpoint fills a record with a Checkpoint and a CheckpointStart,
// then resumes it on the first return and returns the Checkpoint's value on
// the second. key gives the key value.
func buildCheckpoint(b *nyanjit.Builder, key func(b *nyanjit.Builder) nyanjit.Value) {
	record, value, top, entry := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	k := key(b)
	returned := b.Checkpoint(record, k)
	b.CheckpointStart(record, top, entry, k)
	second := b.NewLabel()
	b.Branch(b.CompareImmediate(returned, ir.BranchNotEqual, 0), second)
	b.Resume(record, value, k)
	b.Bind(second)
	b.Return(returned)
}

// loadedKey loads the key from memory, as a program does with its secret: a
// native Value, the low word of a 64-bit load on 386.
func loadedKey(b *nyanjit.Builder) nyanjit.Value {
	return b.CastNative(b.Load64(b.ConstNative(0x1000)))
}

func TestBuilderCheckpoint(t *testing.T) {
	b := nyanjit.NewBuilder()
	buildCheckpoint(b, loadedKey)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	code := program.Instructions()
	var checkpoint, start bool
	for _, ins := range code {
		switch ins.Op {
		case ir.OpCheckpoint:
			checkpoint = ins.Bits == ir.NativeWidth && code[ins.A].Op == ir.OpParam && loaded(code, ins.B)
		case ir.OpCheckpointStart:
			start = len(ins.Args) == 4 && loaded(code, ins.Args[3])
		}
	}
	resumes := 0
	for _, step := range program.Control().Steps {
		if !step.IsLabel && step.Term == ir.TermResume {
			resumes++
			if len(step.Args) != 3 || code[step.Args[0]].Op != ir.OpParam || !loaded(code, step.Args[2]) {
				t.Errorf("Resume operands %v", step.Args)
			}
		}
	}
	if !checkpoint || !start || resumes != 1 {
		t.Errorf("Checkpoint %t, CheckpointStart %t, %d Resumes", checkpoint, start, resumes)
	}

	// The root Builder defers errors to Finish.
	for name, key := range map[string]func(*nyanjit.Builder) nyanjit.Value{
		"constant key": func(b *nyanjit.Builder) nyanjit.Value { return b.ConstNative(7) },
		"narrow key":   func(b *nyanjit.Builder) nyanjit.Value { return b.LoadBits(b.ConstNative(0x1000), 16) },
	} {
		b := nyanjit.NewBuilder()
		buildCheckpoint(b, key)
		if _, err := b.Finish(); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("%s: Finish returned %v", name, err)
		}
	}
}

// TestBuilderCheckpointLowers checks that a bound Builder and compile.Lower
// lower checkpoints at both tiers in a C function of ContextForeign, and
// refuse them with ErrUnsupported in ContextNative.
func TestBuilderCheckpointLowers(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	native := f
	native.Context = compile.ContextNative
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		b := nyanjit.NewBuilderFor(target, f)
		buildCheckpoint(b, loadedKey)
		if _, err := b.Lower(); err != nil {
			t.Errorf("tier %d: Lower returned %v", tier, err)
		}
		b = nyanjit.NewBuilder()
		buildCheckpoint(b, loadedKey)
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(target, program, f); err != nil {
			t.Errorf("tier %d: compile.Lower returned %v", tier, err)
		}
		if _, err := compile.Lower(target, program, native); !errors.Is(err, compile.ErrUnsupported) {
			t.Errorf("tier %d: compile.Lower in ContextNative returned %v", tier, err)
		}
		b = nyanjit.NewBuilderFor(target, native)
		buildCheckpoint(b, loadedKey)
		if _, err := b.Lower(); !errors.Is(err, compile.ErrUnsupported) {
			t.Errorf("tier %d: Lower in ContextNative returned %v", tier, err)
		}
	}
}

// loaded reports whether value id of code is a native key cast from a load.
func loaded(code []ir.Instruction, id int) bool {
	ins := code[id]
	if ins.Op != ir.OpCastUnsigned || ins.Bits != ir.NativeWidth {
		return false
	}
	o := code[ins.A].Op
	return o == ir.OpLoad32 || o == ir.OpLoad64
}
