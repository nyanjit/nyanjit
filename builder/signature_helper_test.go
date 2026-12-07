package builder

import (
	"strconv"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// nativeCallSignature is n native-width WordUnsigned arguments and one
// native-width WordUnsigned result.
func nativeCallSignature(n int) abi.Signature {
	word := abi.Word{Bits: uint8(strconv.IntSize)}
	sig := abi.Signature{Params: make([]abi.Word, n), Results: []abi.Word{word}}
	for i := range sig.Params {
		sig.Params[i] = word
	}
	return sig
}
