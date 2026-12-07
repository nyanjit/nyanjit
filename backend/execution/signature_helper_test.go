package execution

import "github.com/moriyoshi/nyanjit/backend/abi"

// signatureFor describes parameters of widths bits, those marked in marks
// (bit i, as floatMarks packs them) WordFloat and the others WordUnsigned,
// with a float result when marks has floatResult32 or floatResult64 and
// one 64-bit WordUnsigned result otherwise.
func signatureFor(bits []uint8, marks uint64) abi.Signature {
	sig := abi.Signature{Params: make([]abi.Word, len(bits)), Results: []abi.Word{{Bits: 64}}}
	for i, b := range bits {
		sig.Params[i] = abi.Word{Bits: b}
		if marks&(1<<i) != 0 {
			sig.Params[i].Kind = abi.WordFloat
		}
	}
	switch {
	case marks&floatResult32 != 0:
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: 32}
	case marks&floatResult64 != 0:
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: 64}
	}
	return sig
}

// nativeSignature is n native-width WordUnsigned parameters and one 64-bit
// WordUnsigned result.
func nativeSignature(n int) abi.Signature {
	return signatureFor(nativeBits(n), 0)
}

func nativeBits(n int) []uint8 {
	bits := make([]uint8, n)
	for i := range bits {
		bits[i] = pointerBits
	}
	return bits
}
