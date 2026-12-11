//go:build linux && ppc64le

package execution

import "encoding/binary"

// clobberVectorsCode is a function that sets V20-V31 to all ones, as Go code
// may: Go does not preserve them, C requires a callee to.
var clobberVectorsCode = func() []byte {
	var code []byte
	for r := uint32(20); r < 32; r++ {
		code = binary.LittleEndian.AppendUint32(code, 0x1000030c|r<<21|0x1f<<16) // vspltisb vr, -1
	}
	return binary.LittleEndian.AppendUint32(code, 0x4e800020) // blr
}()
