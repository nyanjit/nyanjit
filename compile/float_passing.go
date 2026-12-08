package compile

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

// Float passing (the WordFloat words of the entry Signature and of OpCallC
// and OpCallGo Signatures) is a boundary property: the IR is untyped and its
// values are bit patterns. The optimized tier lowers an entry's body with
// the integer convention and converts at the boundary: a prologue moves the
// ABI's FP and integer argument registers into the integer layout the body
// expects, and every return moves the integer result into the FP result
// register (on 386, a C result into x87 ST(0)). Calls place float arguments
// in FP registers directly (see the call lowering in allocateAndEmitMode).
// WordSigned and WordPointer words lower as integer words (signed_words.go
// extends narrow WordSigned ones at C boundaries).

// validateEntrySignature checks the entry Signature sig against what
// lowering for options supports: at most eight float parameters, no
// pointer result in a C entry, and WordPointer words of the target's
// pointer width (checkPointerWidth). The IR validation has checked the
// words against the program's widths. typed reports the parameters with a
// ParameterTypes entry.
func validateEntrySignature(sig abi.Signature, options compileOptions, typed func(int) bool) error {
	if err := checkPointerWidths(options, sig, typed); err != nil {
		return err
	}
	if n := floatWordCount(sig.Params); n > 8 {
		return fmt.Errorf("%d float parameters exceed 8: %w", n, ErrBackendLimit)
	}
	if options.ABI == abi.C && len(sig.Results) != 0 && sig.Results[0].Kind == abi.WordPointer {
		return fmt.Errorf("a C entry returns a WordPointer: %w", ErrInvalidFunction)
	}
	return nil
}

// entryParamBits returns the widths of the OpParams in ops, in order.
func entryParamBits(ops []instruction) []uint8 {
	var bits []uint8
	for i := range ops {
		if ops[i].Op == opParam {
			bits = append(bits, instructionBits(ops[i]))
		}
	}
	return bits
}

// floatRegisterNamed returns the FP register an abi register name denotes
// on architecture: XMMn on amd64 and 386, Vn on arm64, Fn elsewhere.
func floatRegisterNamed(architecture, name string) (physReg, bool) {
	prefix := "F"
	switch architecture {
	case "amd64", "386":
		prefix = "XMM"
	case "arm64":
		prefix = "V"
	}
	number, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(number)
	if err != nil || n < 0 || n >= 32 {
		return 0, false
	}
	return backend.VectorRegister(uint8(n)), true
}

// floatCall is cachedCall for a call with float passing floats, mapping a
// malformed float passing to ErrBackendLimit as the argument limits it
// breaks.
func floatCall(architecture string, kind abi.CallKind, flavor abi.Flavor, count int, words []int, floats floatPassing) (abi.CallEffect, error) {
	effect, err := cachedCall(architecture, kind, flavor, count, words, floats)
	if err != nil && floats != 0 && errors.Is(err, abi.ErrInvalidSpec) {
		return effect, fmt.Errorf("float passing %#x for %d arguments: %w", uint64(floats), count, ErrBackendLimit)
	}
	return effect, err
}

// entryFloatEffect returns the entry convention with float passing floats
// as an outbound call describes it: an entry's float convention is the
// call convention of its flavor.
func entryFloatEffect(target machineTarget, floats floatPassing, argumentWords []int) (abi.CallEffect, error) {
	return floatCall(target.Architecture(), abi.FunctionCall, target.ABIFlavor(), len(argumentWords), argumentWords, floats)
}

// floatEntryMoves returns the prologue that moves the entry's arguments
// from their float-passing ABI registers into the integer layout the body
// was lowered for, and the registers it writes. paramBits holds each
// parameter's width. 386 arguments stay in stack words.
func floatEntryMoves(target machineTarget, floats floatPassing, paramBits []uint8) ([]physicalInsn, error) {
	if floats&floatArgumentMask == 0 || target.Architecture() == "386" {
		return nil, nil
	}
	for i := range 62 {
		if floats.Argument(i) && (i >= len(paramBits) || paramBits[i] != 32 && paramBits[i] != 64) {
			return nil, fmt.Errorf("float parameter %d is not a 32- or 64-bit parameter: %w", i, ErrInvalidFunction)
		}
	}
	words := make([]int, len(paramBits))
	for i := range words {
		words[i] = 1
	}
	effect, err := entryFloatEffect(target, floats, words)
	if err != nil {
		return nil, err
	}
	names := physicalRegistersByArchitecture[target.Architecture()]
	var moves []physicalInsn
	// Integer argument k moves to slot i ≥ k, so a descending walk writes
	// each destination after every move that reads it.
	for i := len(paramBits) - 1; i >= 0; i-- {
		dst, ok := target.ParamRegister(i)
		if !ok {
			return nil, ErrBackendLimit
		}
		name := effect.ArgumentRegisters[i]
		if floats.Argument(i) {
			src, ok := floatRegisterNamed(target.Architecture(), name)
			if !ok {
				return nil, ErrBackendLimit
			}
			moves = append(moves, physicalInsn{Op: machine.OpFloatMove, Bits: paramBits[i], A: dst, B: src})
			continue
		}
		src, ok := names[name]
		if !ok {
			return nil, ErrBackendLimit
		}
		if src != dst {
			moves = append(moves, physicalInsn{Op: pMove, A: dst, B: src})
		}
	}
	return moves, nil
}

// floatResultMoves returns the instructions that move an integer result in
// the target's result register (EAX:EDX on 386) to the FP result location
// of floats. A 386 C result goes through slot to x87 ST(0); a 386 Go result
// stays in the stack result slot.
func floatResultMoves(target machineTarget, floats floatPassing, slot int) []physicalInsn {
	bits := floats.ResultBits()
	if bits == 0 {
		return nil
	}
	if target.Architecture() == "386" {
		if target.ABIFlavor() != abi.C {
			return nil
		}
		xmm0 := backend.VectorRegister(0)
		move := physicalInsn{Op: machine.OpFloatMove, Bits: bits, A: xmm0, B: 0}
		if bits == 64 {
			move.HighB = 2
		}
		return []physicalInsn{move, {Op: machine.OpX87Result, Bits: bits, A: xmm0, Slot: slot}}
	}
	effect, err := entryFloatEffect(target, floats&^floatArgumentMask, nil)
	if err != nil {
		return nil
	}
	dst, ok := floatRegisterNamed(target.Architecture(), resultRegister(&effect))
	if !ok {
		return nil
	}
	return []physicalInsn{{Op: machine.OpFloatMove, Bits: bits, A: dst, B: target.ResultRegister()}}
}

// x87ResultSlots is the frame storage a 386 C float result needs.
func x87ResultSlots(target machineTarget, floats floatPassing) int {
	if target.Architecture() == "386" && target.ABIFlavor() == abi.C && floats.ResultBits() != 0 {
		return 2
	}
	return 0
}

// applyFloatReport rewrites an entry report's argument and result
// locations for the float passing of its Signature sig, and records sig.
func applyFloatReport(report *abi.EmissionReport, sig abi.Signature) error {
	report.Signature = sig
	floats := signatureFloats(sig)
	if floats == 0 {
		return nil
	}
	words := argumentLocationWords(report.ArgumentLocations)
	var argumentWords []int
	if report.Architecture == "386" {
		argumentWords = words
	}
	effect, err := floatCall(report.Architecture, abi.FunctionCall, report.ABI, len(words), argumentWords, floats)
	if err != nil {
		return err
	}
	if report.Architecture != "386" {
		report.ArgumentLocations = make([]abi.ValueLocation, len(effect.ArgumentRegisters))
		report.ArgumentRegisters = append([]string(nil), effect.ArgumentRegisters...)
		for i, name := range effect.ArgumentRegisters {
			report.ArgumentLocations[i] = abi.RegisterValue(name)
		}
	}
	if floats.ResultBits() != 0 && len(sig.Results) == 1 && (report.Architecture != "386" || report.ABI == abi.C) {
		result := resultLocation(&effect)
		report.ResultLocations = []abi.ValueLocation{result}
		report.ResultRegisters = []string{abi.SingleRegister(result)}
	}
	return nil
}

// targetPointerBits is the pointer width of the target of options.
func targetPointerBits(options compileOptions) uint8 {
	if targetArchitecture(options) == "386" {
		return 32
	}
	return 64
}

// checkPointerWidths rejects a WordPointer word of sig that is not the
// target's pointer width or native (which the baseline engine reads as
// that width; the SSA pipeline sees resolved words only), except a parameter typed reports (one with a
// ParameterTypes entry, from PointerParam, ValueParam or SliceParam), which
// a 64-bit host records at its width and a 32-bit target then lowers as a
// 64-bit integer word: such a program, cross-lowered, runs only where it
// was built.
func checkPointerWidths(options compileOptions, sig abi.Signature, typed func(int) bool) error {
	bits := targetPointerBits(options)
	for k, w := range sig.Params {
		if w.Kind == abi.WordPointer && w.Bits != bits && w.Bits != ir.NativeWidth && (typed == nil || !typed(k)) {
			return fmt.Errorf("parameter %d is a %d-bit WordPointer; %s pointers have %d bits: %w", k, w.Bits, targetArchitecture(options), bits, ErrInvalidFunction)
		}
	}
	for k, w := range sig.Results {
		if w.Kind == abi.WordPointer && w.Bits != bits && w.Bits != ir.NativeWidth {
			return fmt.Errorf("result word %d is a %d-bit WordPointer; %s pointers have %d bits: %w", k, w.Bits, targetArchitecture(options), bits, ErrInvalidFunction)
		}
	}
	return nil
}

// checkCallPointerWidths applies checkPointerWidths to call ins's
// Signature, whose every word must have the target's pointer width.
func checkCallPointerWidths(options compileOptions, ins *ir.Instruction) error {
	if ins.Signature == nil || ins.Op != ir.OpCallGo && ins.Op != ir.OpCallC {
		return nil
	}
	if err := checkPointerWidths(options, *ins.Signature, nil); err != nil {
		return fmt.Errorf("call: %w", err)
	}
	return nil
}
