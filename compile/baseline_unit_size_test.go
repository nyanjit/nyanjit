package compile

import (
	"testing"
	"unsafe"
)

// TestBaselineUnitSizeClass keeps a baseline unit's storage, which every
// engine lowering allocates, in the 1280-byte size class: objects with
// pointers above 512 bytes carry an 8-byte allocation header, so a few
// more bytes of fields would move every unit to the 1408-byte class.
func TestBaselineUnitSizeClass(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the allocation header applies to 64-bit size classes checked here")
	}
	if size := unsafe.Sizeof(baselineUnitStorage{}); size+8 > 1280 {
		t.Errorf("baselineUnitStorage is %d bytes, which with its allocation header exceeds the 1280-byte size class", size)
	}
}
