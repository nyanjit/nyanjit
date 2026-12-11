//go:build linux && loong64

package execution

import "encoding/binary"

// LP64D: a0-a7 and fa0-fa7; floats beyond fa7 use the integer registers and
// then the stack. 32-bit results are sign-extended.
const (
	callbackIntRegs         = 8
	callbackFloatRegs       = 8
	callbackWordSize        = 8
	callbackSlots           = false
	callbackFloatInInt      = true
	callbackFloat32AsDouble = false
	callbackSignExtend32    = true
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) { return uint64(bits), 2 }

// writeCallbackStub writes the stub of callback index: R12 = index, then a
// jump to entry through R13.
//
//	pcaddi r13, 0; ld.d r12, r13, 16; ld.d r13, r13, 24; jr r13; .quad index; .quad entry
func writeCallbackStub(stub []byte, index, entry uintptr) {
	le := binary.LittleEndian
	le.PutUint32(stub[0:], 0x1800000d)
	le.PutUint32(stub[4:], 0x28c041ac)
	le.PutUint32(stub[8:], 0x28c061ad)
	le.PutUint32(stub[12:], 0x4c0001a0)
	le.PutUint64(stub[16:], uint64(index))
	le.PutUint64(stub[24:], uint64(entry))
}
