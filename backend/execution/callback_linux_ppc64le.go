//go:build linux && ppc64le

package execution

import (
	"encoding/binary"
	"math"
)

// ELFv2: every parameter takes one doubleword slot of the parameter save area
// (the first eight arrive in r3-r10 unless a float takes f1-f13 instead);
// binary32 in a floating point register is in double format.
const (
	callbackIntRegs         = 8
	callbackFloatRegs       = 13
	callbackWordSize        = 8
	callbackSlots           = true
	callbackFloatInInt      = false
	callbackFloat32AsDouble = true
	callbackSignExtend32    = false
)

func callbackFloat32Result(bits uint32) (uint64, uintptr) {
	return math.Float64bits(float64(math.Float32frombits(bits))), 2
}

// writeCallbackStub writes the stub of callback index. The caller of a
// function pointer has set R12 to the stub's address.
//
//	ld r11, 24(r12); ld r12, 16(r12); mtctr r12; bctr; .quad entry; .quad index
func writeCallbackStub(stub []byte, index, entry uintptr) {
	le := binary.LittleEndian
	le.PutUint32(stub[0:], 0xe96c0018)
	le.PutUint32(stub[4:], 0xe98c0010)
	le.PutUint32(stub[8:], 0x7d8903a6)
	le.PutUint32(stub[12:], 0x4e800420)
	le.PutUint64(stub[16:], uint64(entry))
	le.PutUint64(stub[24:], uint64(index))
}
