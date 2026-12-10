package compile

import (
	"errors"
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
)

type abiEntryLayout struct {
	arguments []abi.ValueLocation
	result    abi.ValueLocation
	// results lists every result word's location for an entry of several
	// result words (result is the first), nil for one.
	results []abi.ValueLocation
}

func rootEntryLayout(layout abi.EntryLayout, err error) (abiEntryLayout, error) {
	switch {
	case errors.Is(err, abi.ErrBackendLimit):
		return abiEntryLayout{}, fmt.Errorf("%w: %w", ErrBackendLimit, err)
	case errors.Is(err, abi.ErrUnsupportedABI):
		return abiEntryLayout{}, fmt.Errorf("%w: %w", ErrUnsupportedABI, err)
	case err != nil:
		return abiEntryLayout{}, fmt.Errorf("%w: %w", ErrInvalidFunction, err)
	}
	var result abi.ValueLocation
	if len(layout.Results) != 0 {
		result = layout.Results[0]
	}
	return abiEntryLayout{arguments: layout.Arguments, result: result}, nil
}

// entryLayout classifies an entry of target's convention whose parameters
// occupy argumentWords native words, as integer words, and its scalar
// result. The body is lowered for this layout; a float passing rewrites the
// reported one (applyFloatReport).
func entryLayout(target machineTarget, argumentWords []int) (abiEntryLayout, error) {
	return entryLayoutFor(target.Architecture(), target.ABIFlavor(), argumentWords)
}

// entryLayoutFor is entryLayout from the architecture and flavor alone.
func entryLayoutFor(architecture string, flavor abi.Flavor, argumentWords []int) (abiEntryLayout, error) {
	spec := callSpec(architecture, abi.FunctionCall, flavor, len(argumentWords), argumentWords, 0)
	layout, err := abi.ClassifyEntry(architecture, flavor, spec.Signature)
	return rootEntryLayout(layout, err)
}

func c386EntryLayout(argumentWords []int) (abiEntryLayout, error) {
	spec := callSpec("386", abi.FunctionCall, abi.C, len(argumentWords), argumentWords, 0)
	layout, err := abi.ClassifyEntry("386", abi.C, spec.Signature)
	return rootEntryLayout(layout, err)
}

func registerABIValue(name string) abi.ValueLocation   { return abi.RegisterValue(name) }
func singleABIRegister(value abi.ValueLocation) string { return abi.SingleRegister(value) }

// entryWordsFromIR includes unused parameters; the entry layout is a signature,
// independent of liveness or instruction selection.
func entryWordsFromIR(ops []instruction, registerBits uint8) []int {
	return entryWordsFromIRInto(ops, registerBits, nil)
}
func entryWordsFromIRInto(ops []instruction, registerBits uint8, words []int) []int {
	for index := range ops {
		ins := &ops[index]
		if ins.Op == opParam {
			words = append(words, (int(instructionBits(*ins))+int(registerBits)-1)/int(registerBits))
		}
	}
	return words
}

func selectedArgumentWordsInto(program machineProgram, args []int, words []int) []int {
	for _, id := range args {
		words = append(words, max(1, int(program.Values[id].Words)))
	}
	return words
}

func selectedArgumentWords(program machineProgram, args []int) []int {
	words := make([]int, len(args))
	for i, id := range args {
		words[i] = max(1, int(program.Values[id].Words))
	}
	return words
}

func argumentLocationWords(locations []abi.ValueLocation) []int {
	words := make([]int, len(locations))
	for i, location := range locations {
		words[i] = len(location.Words)
	}
	return words
}

// The SSA pipeline's 386 call lowering uses whole-word slots. Adjacent
// subword Go params instead share a word in ABI0, which only the baseline
// engine packs (go386Offsets), so the SSA pipeline rejects this shape before
// emitting a call.
func validate386GoSubwords(bits []uint8) error {
	for i := 1; i < len(bits); i++ {
		if bits[i-1] != 0 && bits[i] != 0 && bits[i-1] < 32 && bits[i] < 32 {
			return fmt.Errorf("386 CallGo arguments %d (%d bits) and %d (%d bits) require packed Go ABI0 subword slots, which the SSA pipeline does not lay out; the baseline engine does: %w", i-1, bits[i-1], i, bits[i], ErrBackendLimit)
		}
	}
	return nil
}

// Entry widths are immutable source facts. Avoid rescanning the complete IR
// when the lowering input already carries its validated signature.
func entryWordsWithFacts(ops []instruction, registerBits uint8, words []int, facts *programFacts) []int {
	if facts != nil {
		scalar := true
		for _, bits := range facts.EntryParamBits() {
			scalar = scalar && bits != 0
		}
		if scalar {
			for _, bits := range facts.EntryParamBits() {
				words = append(words, (int(bits)+int(registerBits)-1)/int(registerBits))
			}
			return words
		}
	}
	return entryWordsFromIRInto(ops, registerBits, words)
}
