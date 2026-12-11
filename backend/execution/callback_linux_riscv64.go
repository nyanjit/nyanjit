//go:build linux && riscv64

package execution

import "encoding/binary"

// LP64D: a0-a7 and fa0-fa7; floats beyond fa7 use the integer registers and
// then the stack. 32-bit results are sign-extended, binary32 results
// NaN-boxed.
const (
	callbackIntRegs         = 8
	callbackFloatRegs       = 8
	callbackWordSize        = 8
	callbackSlots           = false
	callbackFloatInInt      = true
	callbackFloat32AsDouble = false
	callbackSignExtend32    = true
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) {
	return 0xffffffff00000000 | uint64(bits), 2
}

// writeCallbackStub writes the stub of callback index: X5 = index, then a
// jump to entry through X6.
//
//	auipc x6, 0; ld x5, 16(x6); ld x6, 24(x6); jr x6; .quad index; .quad entry
func writeCallbackStub(stub []byte, index, entry uintptr) {
	le := binary.LittleEndian
	le.PutUint32(stub[0:], 0x00000317)
	le.PutUint32(stub[4:], 0x01033283)
	le.PutUint32(stub[8:], 0x01833303)
	le.PutUint32(stub[12:], 0x00030067)
	le.PutUint64(stub[16:], uint64(index))
	le.PutUint64(stub[24:], uint64(entry))
}
