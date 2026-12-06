package irinterp_test

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

var storePointerSink any

// TestStorePointer checks that the interpreter performs OpStorePointer as a
// store of the pointer, here one the collector then has to keep alive
// through the slot alone.
func TestStorePointer(t *testing.T) {
	type payload struct{ magic uint64 }
	p := &ir.Program{Arity: 2, Result: 0, Instructions: []ir.Instruction{
		{Op: ir.OpParam}, {Op: ir.OpParam}, {Op: ir.OpStorePointer, A: 0, B: 1},
	}}
	// Heap objects: the uintptr arguments alone would let the compiler keep
	// them on the stack, and it reloads the box's field.
	box := &struct{ slot *payload }{}
	object := &payload{magic: 0x5eed}
	storePointerSink = []any{box, object}
	storePointerSink = box
	if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(box))), uint64(uintptr(unsafe.Pointer(object)))}, nil); err != nil {
		t.Fatal(err)
	}
	object = nil
	runtime.GC()
	if box.slot == nil || box.slot.magic != 0x5eed {
		t.Fatalf("slot = %v", box.slot)
	}
	runtime.KeepAlive(box)
}
