package abi

import (
	"errors"
	"runtime"
)

// MaxArguments returns the supported scalar entry arity and C call arity.
func MaxArguments() int {
	if !nativeHost() {
		return 8
	}
	return MaxArgumentsFor(runtime.GOARCH)
}

// nativeHost reports whether an empty Architecture names this host: Linux,
// and darwin on arm64.
func nativeHost() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

// MaxArgumentsFor returns the supported scalar entry and C call arity for
// an architecture. Unknown architectures retain the Builder's eight-slot limit.
func MaxArgumentsFor(architecture string) int {
	switch architecture {
	case "amd64":
		return 6
	case "ebpf":
		return 5
	}
	return 8
}

// MaxGoCallArguments returns the supported scalar argument count for an
// outbound Go ABI call. It can exceed the generated function's entry arity.
func MaxGoCallArguments() int {
	if !nativeHost() {
		return 8
	}
	return MaxGoCallArgumentsFor(runtime.GOARCH)
}

// MaxGoCallArgumentsFor returns the outbound Go call arity for an architecture.
func MaxGoCallArgumentsFor(architecture string) int {
	switch architecture {
	case "loong64":
		return 16
	case "amd64":
		return 7
	case "386", "arm64", "riscv64":
		return 9
	case "ppc64le":
		return 12
	default:
		return 8
	}
}

var (
	ErrInvalidSpec    = errors.New("abi: invalid call specification")
	ErrBackendLimit   = errors.New("abi: argument count exceeds backend limit")
	ErrUnsupportedABI = errors.New("abi: unsupported calling convention")
	ErrUnsupported    = errors.New("abi: unsupported platform")
)

// PreflightCall describes a call or syscall's conservative machine effects
// before the operation is lowered. It does not inspect the callee body. The
// effect's Signature is a copy of spec.Signature, and its argument and
// result locations follow it word by word, a NativeWidth word at the
// architecture's pointer width.
func PreflightCall(spec CallSpec) (CallEffect, error) {
	architecture := spec.Architecture
	if architecture == "" {
		architecture = runtime.GOARCH
	}
	listed := spec.Signature
	if nativeWord(spec.Signature.Params) || nativeWord(spec.Signature.Results) {
		spec.Signature = resolveSignature(architecture, spec.Signature)
	}
	if spec.Kind != FunctionCall && spec.Kind != SystemCall {
		return CallEffect{}, ErrInvalidSpec
	}
	limit := MaxArgumentsFor(architecture)
	if spec.Architecture == "" {
		limit = MaxArguments()
	}
	if spec.Kind == FunctionCall && spec.ABI == Go {
		limit = MaxGoCallArgumentsFor(architecture)
		if spec.Architecture == "" {
			limit = MaxGoCallArguments()
		}
	}
	count := len(spec.Signature.Params)
	if count > limit || spec.Kind == SystemCall && count > 6 {
		return CallEffect{}, ErrBackendLimit
	}
	if err := validCallSignature(architecture, spec); err != nil {
		return CallEffect{}, err
	}
	if spec.Kind == FunctionCall {
		if spec.ABI != C && spec.ABI != Go {
			return CallEffect{}, ErrUnsupportedABI
		}
	} else if spec.ABI != C {
		return CallEffect{}, ErrUnsupportedABI
	}
	if spec.Architecture == "" && !nativeHost() {
		return CallEffect{}, ErrUnsupported
	}
	var effect CallEffect
	var err error
	switch architecture {
	case "amd64":
		effect, err = preflightAMD64Call(spec)
	case "arm64":
		effect, err = preflightARM64Call(spec)
	case "386":
		effect, err = preflightI386Call(spec)
	case "loong64":
		effect, err = preflightLoong64Call(spec)
	case "riscv64":
		effect, err = preflightRISCV64Call(spec)
	case "ebpf":
		effect, err = preflightEBPFCall(spec)
	case "wasm":
		// Wasm calls pass their words on the operand stack: there are no
		// registers to place them in.
		return preflightWasmCall(spec, listed)
	case "ppc64le":
		var profile PPC64Profile
		profile, err = NewPPC64Profile(architecture, spec.ABI)
		if err == nil {
			return profile.PreflightCall(spec.Kind, listed)
		}
	default:
		return CallEffect{}, ErrUnsupported
	}
	if err != nil {
		return CallEffect{}, err
	}
	placed := spec.Signature
	if architecture == "ebpf" {
		// eBPF has no FP registers: a float word travels in the next
		// integer register, as in a soft-float C ABI.
		placed = integerWords(placed)
	}
	finishEffect(&effect, architecture, placed)
	effect.Signature = listed.Clone()
	return effect, nil
}

// validCallSignature checks spec.Signature's words for a call on
// architecture: well-formed words, at most eight float arguments, integer
// words only for system calls, no WordPointer for C, and at most one
// result word, except the results a Go function call returns in Go's
// registers or, on 386, ABI0 stack words (goResultsFit) and, for a C
// function call on a 64-bit target, the two words of a 128-bit integer.
func validCallSignature(architecture string, spec CallSpec) error {
	sig := spec.Signature
	for _, words := range [2][]Word{sig.Params, sig.Results} {
		for _, w := range words {
			if !validWord(architecture, w) {
				return ErrInvalidSpec
			}
			if spec.Kind == SystemCall && w.Kind != WordUnsigned && w.Kind != WordSigned ||
				spec.ABI == C && w.Kind == WordPointer {
				return ErrInvalidSpec
			}
		}
	}
	if floatWords(sig.Params) > maxFloatArguments {
		return ErrBackendLimit
	}
	if len(sig.Results) > 1 {
		switch {
		case spec.Kind != FunctionCall:
			return ErrInvalidSpec
		case spec.ABI == Go && !goResultsFit(architecture, sig.Results):
			return ErrBackendLimit
		case spec.ABI != Go && (architecture == "386" || !integerPair(sig.Results)):
			return ErrInvalidSpec
		}
	}
	return nil
}

// finishEffect completes a target's integer-register effect for sig: the
// argument locations, float arguments in FP registers, and the result
// locations. On 386 arguments stay in stack words and only a C float
// result moves, to x87 ST(0).
func finishEffect(effect *CallEffect, architecture string, sig Signature) {
	effect.Signature = sig.Clone()
	if architecture == "386" {
		// preflightI386Call placed the result; a C float result is in ST(0).
		if effect.Kind == FunctionCall && effect.ABI == C && len(sig.Results) != 0 && sig.Results[0].Kind == WordFloat {
			effect.ResultLocations = []ValueLocation{registerValue("ST0")}
		}
		if effect.ResultLocations != nil {
			effect.ResultRegisters = make([]string, len(effect.ResultLocations))
			for i, location := range effect.ResultLocations {
				effect.ResultRegisters[i] = SingleRegister(location)
			}
		}
	} else {
		if floatWords(sig.Params) != 0 {
			effect.ArgumentRegisters = floatRegisters(architecture, effect.ABI, effect.ArgumentRegisters, sig.Params)
		}
		effect.ResultRegisters, effect.ResultLocations = resultLocations(architecture, effect.ABI, sig.Results)
	}
	if effect.ArgumentLocations == nil {
		effect.ArgumentLocations = make([]ValueLocation, len(effect.ArgumentRegisters))
		for i, name := range effect.ArgumentRegisters {
			effect.ArgumentLocations[i] = registerValue(name)
		}
	}
}

func registerValue(name string) ValueLocation {
	return ValueLocation{Words: []WordLocation{{Storage: Register, Register: name}}}
}

func stackValue(offsets ...int) ValueLocation {
	value := ValueLocation{Words: make([]WordLocation, len(offsets))}
	for i, offset := range offsets {
		value.Words[i] = WordLocation{Storage: Stack, StackOffset: offset}
	}
	return value
}
