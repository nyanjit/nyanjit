// Package intrinsic describes pure inline functions for target-independent IR.
package intrinsic

import (
	"strconv"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// ID is the full value stored in Instruction.Imm. Zero is invalid.
type ID uint64

// Family ranges are half-open. Keep holes left by retired IDs unused.
const (
	carrylessStart ID = 32
	carrylessEnd      = carrylessStart + 4
	mathStart      ID = 40
	estimateStart  ID = 106
)

// Portable unary math evaluates in binary64 and rounds once for binary32.
const (
	FSin ID = mathStart + iota
	FCos
	FLog
	FLog10
	FExp
	FSinh
	FCosh
	FTanh
	FAtan
	FAtan2
	FTan
	FAsin
	FAcos
	FAsinh
	FAcosh
	FAtanh
	FExp2
	FExpm1
	FLog2
	FLog1p
	FCbrt
	FFloor
	FCeil
	FTrunc
	FRound
	FRoundToEven
	FPow
	FHypot
	mathEnd
)

// VCarrylessMul selects one 64-bit polynomial from each 128-bit chunk
// of the left and right operands. Invalid lane selectors return zero.
func VCarrylessMul(left, right uint16) ID {
	if left > 1 || right > 1 {
		return 0
	}
	return carrylessStart + ID(left) + 2*ID(right)
}

// RCPPS and RSQRTPS estimate reciprocals and reciprocal square roots
// of four or eight packed binary32 lanes. The portable and hardware
// implementations may differ within the estimate error bound.
const (
	RCPPS ID = estimateStart + iota
	RSQRTPS
	estimateEnd
)

func (id ID) String() string {
	if id == RCPPS {
		return "RCPPS"
	}
	if id == RSQRTPS {
		return "RSQRTPS"
	}
	if id >= signStart && id < signEnd {
		return id.scalarName()
	}
	if id >= mathStart && id < mathEnd {
		return [...]string{"FSin", "FCos", "FLog", "FLog10", "FExp", "FSinh", "FCosh", "FTanh", "FAtan", "FAtan2", "FTan", "FAsin", "FAcos", "FAsinh", "FAcosh", "FAtanh", "FExp2", "FExpm1", "FLog2", "FLog1p", "FCbrt", "FFloor", "FCeil", "FTrunc", "FRound", "FRoundToEven", "FPow", "FHypot"}[id-mathStart]
	}
	if id >= carrylessStart && id < carrylessEnd {
		return [...]string{"VCarrylessMul(0,0)", "VCarrylessMul(1,0)", "VCarrylessMul(0,1)", "VCarrylessMul(1,1)"}[id-carrylessStart]
	}
	if name := id.cryptoName(); name != "" {
		return name
	}
	return "intrinsic(" + strconv.FormatUint(uint64(id), 10) + ")"
}

// Result checks the input signature and returns its result type on success.
func (id ID) Result(args ...abi.ValueType) (abi.ValueType, bool) {
	if id >= estimateStart && id < estimateEnd {
		if len(args) == 1 {
			t := args[0]
			if t.Kind == abi.VectorKind && t.LaneBits == 32 && (t.Lanes == 4 || t.Lanes == 8) {
				return t, true
			}
		}
		return abi.ValueType{}, false
	}
	if id >= signStart && id < signEnd {
		return id.scalarResult(args)
	}
	if id >= mathStart && id < mathEnd {
		arity := 1
		switch id {
		case FAtan2, FPow, FHypot:
			arity = 2
		}
		if len(args) != arity {
			return abi.ValueType{}, false
		}
		t := args[0]
		if !t.Valid() || t.Kind != abi.ScalarKind || t.LaneBits != 64 && t.LaneBits != 32 {
			return abi.ValueType{}, false
		}
		for _, x := range args[1:] {
			if x != t {
				return abi.ValueType{}, false
			}
		}
		return t, true
	}
	if id < carrylessStart || id >= carrylessEnd {
		return id.cryptoResult(args...)
	}
	if len(args) == 2 && args[0] == args[1] {
		t := args[0]
		if t.Valid() && t.Kind == abi.VectorKind && t.LaneBits == 64 && t.Lanes%2 == 0 {
			return t, true
		}
	}
	return abi.ValueType{}, false
}

// Native reports CPU support. Vector policy and lowering can still force expansion.
func (id ID) Native(cpu abi.ResolvedCPU) bool {
	if id >= estimateStart && id < estimateEnd {
		return cpu.Architecture() == "amd64" && cpu.Has("sse2")
	}
	if id < carrylessStart || id >= carrylessEnd {
		return id.cryptoNative(cpu)
	}
	switch cpu.Architecture() {
	case "amd64", "386":
		return cpu.Has("pclmulqdq")
	case "arm64":
		return cpu.Has("pmull")
	}
	return false
}
