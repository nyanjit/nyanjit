//go:build linux && amd64

package execution

import "encoding/binary"

// SysV AMD64: rdi rsi rdx rcx r8 r9 and xmm0-xmm7; the rest on the stack in
// 8-byte slots.
const (
	callbackIntRegs         = 6
	callbackFloatRegs       = 8
	callbackWordSize        = 8
	callbackSlots           = false
	callbackFloatInInt      = false
	callbackFloat32AsDouble = false
	callbackSignExtend32    = false
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) { return uint64(bits), 2 }

// writeCallbackStub writes the stub of callback index: R11 = index, then a
// jump to entry through R10.
//
//	movabs r11, index; movabs r10, entry; jmp r10
func writeCallbackStub(stub []byte, index, entry uintptr) {
	stub[0], stub[1] = 0x49, 0xbb
	binary.LittleEndian.PutUint64(stub[2:], uint64(index))
	stub[10], stub[11] = 0x49, 0xba
	binary.LittleEndian.PutUint64(stub[12:], uint64(entry))
	stub[20], stub[21], stub[22] = 0x41, 0xff, 0xe2
}
