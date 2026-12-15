//go:build !nyanjit_crypto

package compile_test

import "testing"

const testCryptoEnabled = false

func checkCryptoListings(*testing.T) {}
