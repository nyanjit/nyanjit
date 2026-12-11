//go:build linux && 386

package execution

import "encoding/binary"

// cdecl: every argument is on the stack in 4-byte words, 64-bit values in
// two; results in EAX:EDX or ST0.
const (
	callbackIntRegs         = 0
	callbackFloatRegs       = 0
	callbackWordSize        = 4
	callbackSlots           = false
	callbackFloatInInt      = false
	callbackFloat32AsDouble = false
	callbackSignExtend32    = false
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) { return uint64(bits), 1 }

// writeCallbackStub writes the stub of callback index: ECX = index, then a
// jump to entry through EAX.
//
//	mov ecx, index; mov eax, entry; jmp eax
func writeCallbackStub(stub []byte, index, entry uintptr) {
	stub[0] = 0xb9
	binary.LittleEndian.PutUint32(stub[1:], uint32(index))
	stub[5] = 0xb8
	binary.LittleEndian.PutUint32(stub[6:], uint32(entry))
	stub[10], stub[11] = 0xff, 0xe0
}
