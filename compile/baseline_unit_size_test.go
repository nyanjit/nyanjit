package compile

import (
	"testing"
	"unsafe"
)

// TestBaselineUnitSizeClass keeps a baseline unit's storage, which every
// engine lowering allocates, in the 1152-byte size class: objects with
// pointers above 512 bytes carry an 8-byte allocation header, so additional
// bytes of fields would move every unit to the 1280-byte class.
func TestBaselineUnitSizeClass(t *testing.T) {
	t.Run("source", checkStreamSource)
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the allocation header applies to 64-bit size classes checked here")
	}
	if size := unsafe.Sizeof(sourceRow{}); size > 32 {
		t.Errorf("recorded source row is %d bytes, want at most 32", size)
	}
	if size := unsafe.Sizeof(baselineUnitStorage{}); size+8 > 1152 {
		t.Errorf("baselineUnitStorage is %d bytes, which with its allocation header exceeds the 1152-byte size class", size)
	}
}
