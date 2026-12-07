package abi_test

import "github.com/moriyoshi/nyanjit/backend/abi"

// unsignedWords returns n WordUnsigned words of bits each.
func unsignedWords(n int, bits uint8) []abi.Word {
	words := make([]abi.Word, n)
	for i := range words {
		words[i] = abi.Word{Bits: bits}
	}
	return words
}

// callSignature is n 64-bit integer arguments and one 64-bit integer result.
func callSignature(n int) abi.Signature {
	return abi.Signature{Params: unsignedWords(n, 64), Results: unsignedWords(1, 64)}
}
