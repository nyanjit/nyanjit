//go:build linux || (darwin && (cgo || !nyanjit_no_fakecgo))

package execution

import "encoding/binary"

// AAPCS64: x0-x7 and d0-d7 (v0-v7); the rest on the stack in 8-byte slots.
const (
	callbackIntRegs         = 8
	callbackFloatRegs       = 8
	callbackWordSize        = 8
	callbackSlots           = false
	callbackFloatInInt      = false
	callbackFloat32AsDouble = false
	callbackSignExtend32    = false
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) { return uint64(bits), 2 }

// writeCallbackStub writes the 32-byte stub of callback index: X9 = index,
// then a jump to entry through X16.
//
//	ldr x9, #16; ldr x16, #20; br x16; nop; .quad index; .quad entry
func writeCallbackStub(stub []byte, index, entry uintptr) {
	le := binary.LittleEndian
	le.PutUint32(stub[0:], 0x58000089)
	le.PutUint32(stub[4:], 0x580000b0)
	le.PutUint32(stub[8:], 0xd61f0200)
	le.PutUint32(stub[12:], 0xd503201f)
	le.PutUint64(stub[16:], uint64(index))
	le.PutUint64(stub[24:], uint64(entry))
}
