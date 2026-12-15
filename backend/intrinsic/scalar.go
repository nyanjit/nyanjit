package intrinsic

import "github.com/nyanjit/nyanjit/backend/abi"

const signStart ID = 76

// Sign operations preserve NaN payloads.
const (
	FNeg ID = signStart + iota
	FAbs
	FCopySign
	signEnd
)

func (id ID) scalarName() string { return [...]string{"FNeg", "FAbs", "FCopySign"}[id-signStart] }

func (id ID) scalarResult(args []abi.ValueType) (abi.ValueType, bool) {
	n := 1
	if id == FCopySign {
		n = 2
	}
	if len(args) != n || n == 2 && args[0] != args[1] {
		return abi.ValueType{}, false
	}
	t := args[0]
	if !t.Valid() || t.Kind != abi.ScalarKind || t.LaneBits != 32 && t.LaneBits != 64 {
		return abi.ValueType{}, false
	}
	return t, true
}
