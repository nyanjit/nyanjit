// Package intrinsic describes pure inline functions for target-independent IR.
package intrinsic

import (
	"strconv"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// ID is the full value stored in Instruction.Imm. Zero is invalid.
type ID uint64

const carryless ID = 32

// Portable unary math evaluates in binary64 and rounds once for binary32.
const (
	FSin ID = 40 + iota
	FCos
	FLog
	FLog10
)

// FExp and the hyperbolic functions use the same binary64 evaluation rule.
const (
	FExp ID = 44 + iota
	FSinh
	FCosh
	FTanh
)

// FAtan takes one scalar. FAtan2 takes y and x in that order.
const (
	FAtan ID = 48 + iota
	FAtan2
)

// Scalar floating-point functions take equally wide arguments.
// FProductError requires three binary64 operands.
const (
	FTan ID = 50 + iota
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
	FAdd
	FSub
	FMul
	FDiv
	FSqrt
	FMin
	FMax
	FProductError
)

// VCarrylessMul selects one 64-bit polynomial from each 128-bit chunk
// of the left and right operands. Invalid lane selectors return zero.
func VCarrylessMul(left, right uint16) ID {
	if left > 1 || right > 1 {
		return 0
	}
	return carryless + ID(left) + 2*ID(right)
}

// RCPPS and RSQRTPS estimate reciprocals and reciprocal square roots
// of four or eight packed binary32 lanes. The portable and hardware
// implementations may differ within the estimate error bound.
const (
	RCPPS ID = 106 + iota
	RSQRTPS
)

func (id ID) String() string {
	if id == RCPPS {
		return "RCPPS"
	}
	if id == RSQRTPS {
		return "RSQRTPS"
	}
	if id >= FNeg && id < scalarEnd {
		return id.scalarName()
	}
	if id >= FSin && id <= FProductError {
		return [...]string{"FSin", "FCos", "FLog", "FLog10", "FExp", "FSinh", "FCosh", "FTanh", "FAtan", "FAtan2", "FTan", "FAsin", "FAcos", "FAsinh", "FAcosh", "FAtanh", "FExp2", "FExpm1", "FLog2", "FLog1p", "FCbrt", "FFloor", "FCeil", "FTrunc", "FRound", "FRoundToEven", "FPow", "FHypot", "FAdd", "FSub", "FMul", "FDiv", "FSqrt", "FMin", "FMax", "FProductError"}[id-FSin]
	}
	if id-carryless < 4 {
		return [...]string{"VCarrylessMul(0,0)", "VCarrylessMul(1,0)", "VCarrylessMul(0,1)", "VCarrylessMul(1,1)"}[id-carryless]
	}
	if name := id.cryptoName(); name != "" {
		return name
	}
	return "intrinsic(" + strconv.FormatUint(uint64(id), 10) + ")"
}

// Result checks the input signature and returns its result type on success.
func (id ID) Result(args ...abi.ValueType) (abi.ValueType, bool) {
	if id == RCPPS || id == RSQRTPS {
		if len(args) == 1 {
			t := args[0]
			if t.Kind == abi.VectorKind && t.LaneBits == 32 && (t.Lanes == 4 || t.Lanes == 8) {
				return t, true
			}
		}
		return abi.ValueType{}, false
	}
	if id >= FNeg && id < scalarEnd {
		return id.scalarResult(args)
	}
	if id >= FSin && id <= FProductError {
		arity := 1
		switch id {
		case FAtan2, FPow, FHypot, FAdd, FSub, FMul, FDiv, FMin, FMax:
			arity = 2
		case FProductError:
			arity = 3
		}
		if len(args) != arity {
			return abi.ValueType{}, false
		}
		t := args[0]
		if !t.Valid() || t.Kind != abi.ScalarKind || t.LaneBits != 64 && (t.LaneBits != 32 || id == FProductError) {
			return abi.ValueType{}, false
		}
		for _, x := range args[1:] {
			if x != t {
				return abi.ValueType{}, false
			}
		}
		return t, true
	}
	if id-carryless >= 4 {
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
	if id == RCPPS || id == RSQRTPS {
		return cpu.Architecture() == "amd64" && cpu.Has("sse2")
	}
	if id >= FAdd && id <= FSqrt || id == FProductError || id == FConvert {
		switch cpu.Architecture() {
		case "amd64":
			return cpu.Has("sse2") && (id != FProductError || cpu.Has("fma"))
		case "386":
			return cpu.Has("sse2") && id != FProductError
		case "arm64":
			return cpu.Has("fp")
		case "riscv64":
			return cpu.Has("d")
		case "loong64", "ppc64le":
			return true
		}
		return false
	}
	if id-carryless >= 4 {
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
