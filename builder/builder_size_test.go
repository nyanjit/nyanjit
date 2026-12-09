package builder

import (
	"testing"
	"unsafe"
)

// TestBuilderSizeClass keeps a Builder in the 768-byte allocation class on
// 64-bit hosts. A pointer-carrying object over 512 bytes gets an 8-byte
// allocation header, so 761 bytes or more allocate 896 bytes, and every
// NewSegmentBuilder (every streamed function) pays the difference: a
// one-byte field placed without regard to padding once cost the smallest
// jitbench kernel 3% of its compile time. Place new fields in existing
// padding, or raise the limit knowingly.
func TestBuilderSizeClass(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the allocation header applies to 64-bit size classes checked here")
	}
	if size := unsafe.Sizeof(Builder{}); size+8 > 768 {
		t.Errorf("Builder is %d bytes, which with its allocation header exceeds the 768-byte size class", size)
	}
}
