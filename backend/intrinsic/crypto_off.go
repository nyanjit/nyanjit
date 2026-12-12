//go:build !nyanjit_crypto

package intrinsic

import "github.com/nyanjit/nyanjit/backend/abi"

func (ID) cryptoName() string                                  { return "" }
func (ID) cryptoNative(abi.ResolvedCPU) bool                   { return false }
func (ID) cryptoResult(...abi.ValueType) (abi.ValueType, bool) { return abi.ValueType{}, false }
