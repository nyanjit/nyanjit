package intrinsic

import (
	"strconv"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Sign operations preserve NaN payloads. FConvert switches binary32 and binary64.
const (
	FNeg ID = 76 + iota
	FAbs
	FCopySign
	FConvert
)

// Each pair has a 32-bit and a 64-bit result, in that order.
const (
	fromSigned ID = 80 + 2*iota
	fromUnsigned
	toSigned
	toSignedNative
	toUnsigned
	toUnsignedNative
	compare
)
const scalarEnd = compare + ID(op.FloatUnorderedEqual) + 1

func converted(base ID, bits uint8) ID {
	switch bits {
	case 32:
		return base
	case 64:
		return base + 1
	}
	return 0
}

// FFromSigned converts a signed integer to the requested floating width.
func FFromSigned(bits uint8) ID { return converted(fromSigned, bits) }

// FFromUnsigned converts an unsigned integer to the requested floating width.
func FFromUnsigned(bits uint8) ID { return converted(fromUnsigned, bits) }

// FToSigned truncates to a signed integer using s for exceptional values.
func FToSigned(s op.ConversionSemantics, bits uint8) ID {
	if !s.Valid() {
		return 0
	}
	return converted(toSigned+2*ID(s), bits)
}

// FToUnsigned truncates to an unsigned integer using s for exceptional values.
func FToUnsigned(s op.ConversionSemantics, bits uint8) ID {
	if !s.Valid() {
		return 0
	}
	return converted(toUnsigned+2*ID(s), bits)
}

// FCompare selects a floating comparison. Invalid conditions return zero.
func FCompare(condition op.FloatCondition) ID {
	if condition > op.FloatUnorderedEqual {
		return 0
	}
	return compare + ID(condition)
}

func (id ID) scalarName() string {
	switch {
	case id < fromSigned:
		return [...]string{"FNeg", "FAbs", "FCopySign", "FConvert"}[id-FNeg]
	case id < compare:
		name := [...]string{"FFromSigned(", "FFromUnsigned(", "FToSigned(Saturate,", "FToSigned(Native,", "FToUnsigned(Saturate,", "FToUnsigned(Native,"}[(id-fromSigned)/2]
		return name + strconv.Itoa(32+32*int(id&1)) + ")"
	default:
		return "FCompare(" + strconv.Itoa(int(id-compare)) + ")"
	}
}

func (id ID) scalarResult(args []abi.ValueType) (abi.ValueType, bool) {
	n := 1
	if id == FCopySign || id >= compare {
		n = 2
	}
	if len(args) != n || n == 2 && args[0] != args[1] {
		return abi.ValueType{}, false
	}
	t := args[0]
	if !t.Valid() || t.Kind != abi.ScalarKind || t.LaneBits != 32 && t.LaneBits != 64 {
		return abi.ValueType{}, false
	}
	if id == FConvert {
		t.LaneBits = 96 - t.LaneBits
	} else if id >= fromSigned && id < compare {
		t.LaneBits = 32 + 32*uint8(id&1)
	}
	return t, true
}
