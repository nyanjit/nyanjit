package compile_test

import (
	"strconv"

	n "github.com/moriyoshi/nyanjit"
)

// hostBits is this process's pointer width: the width of the Go words and
// addresses that host-run tests pass and read.
const hostBits = uint8(strconv.IntSize)

// loadNative reads the host word at address as a native Value.
func loadNative(b *n.Builder, address n.Value) n.Value {
	return b.CastNative(b.LoadBits(address, hostBits))
}

// storeNative writes native value v to the host word at address.
func storeNative(b *n.Builder, address, v n.Value) {
	b.StoreBits(address, b.CastUnsigned(v, hostBits))
}

// addressParam adds an IndexedAddress operand parameter of bits: a fixed
// 64-bit one, or a native one for the host's width on a 32-bit host
// (IndexedAddress takes native or 64-bit operands).
func addressParam(b *n.Builder, bits uint8) n.Value {
	if bits == 64 {
		return b.ParamBits(64)
	}
	return b.ParamNative()
}
