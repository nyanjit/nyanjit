package abi

// EntryLayout describes the words at a generated function boundary: one
// location per parameter word and one per result word.
type EntryLayout struct {
	Arguments, Results []ValueLocation
}

// ClassifyEntry assigns the words of sig to the entry locations of a
// generated function with convention flavor on architecture. Integer and
// pointer parameters take the integer argument registers in order and
// float parameters the FP ones (ppc64le C floats skip their positional
// integer register); a result is in the result register of its class, the
// two words of a 128-bit C result in the integer result pair, and several
// Go results in Go's argument registers, each class from its first (at most
// MaxGoCallArgumentsFor integer words and eight float words). 386 passes C
// parameters in stack words (two for a 64-bit word) and returns a C result
// in EAX:EDX (a float in x87 ST(0)); a Go entry's words are in Go's ABI0
// frame, narrow ones packed at their natural offsets, one result in the
// two-word slot after the arguments and several results (at most nine)
// each at its own offset. More parameters than MaxArgumentsFor allows, more
// than eight float parameters, or more results than fit return
// ErrBackendLimit; malformed words ErrInvalidSpec. A NativeWidth word has
// the architecture's pointer width.
func ClassifyEntry(architecture string, flavor Flavor, sig Signature) (EntryLayout, error) {
	if architecture == "ppc64le" {
		profile, err := NewPPC64Profile(architecture, flavor)
		if err != nil {
			return EntryLayout{}, err
		}
		return profile.classifyEntry(sig, MaxArgumentsFor(architecture))
	}
	if nativeWord(sig.Params) || nativeWord(sig.Results) {
		sig = resolveSignature(architecture, sig)
	}
	return classifyEntry(architecture, flavor, sig, MaxArgumentsFor(architecture), entryRegisters(architecture, flavor))
}

// entryRegisters returns the integer argument registers of an entry
// convention, in order.
func entryRegisters(architecture string, flavor Flavor) []string {
	switch architecture {
	case "amd64":
		if flavor == Go {
			return []string{"RAX", "RBX", "RCX", "RDI", "RSI", "R8"}
		}
		return []string{"RDI", "RSI", "RDX", "RCX", "R8", "R9"}
	case "arm64":
		return registerNamesX[:8]
	case "riscv64":
		return []string{"X10", "X11", "X12", "X13", "X14", "X15", "X16", "X17"}
	case "loong64":
		return []string{"R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11"}
	case "ebpf":
		return []string{"R1", "R2", "R3", "R4", "R5"}
	}
	return nil
}

func classifyEntry(architecture string, flavor Flavor, sig Signature, maxArgs int, registers []string) (EntryLayout, error) {
	if flavor != C && flavor != Go {
		return EntryLayout{}, ErrUnsupportedABI
	}
	for _, words := range [2][]Word{sig.Params, sig.Results} {
		for _, w := range words {
			if !validWord(architecture, w) {
				return EntryLayout{}, ErrInvalidSpec
			}
		}
	}
	if len(sig.Results) > 1 && flavor != Go && (architecture == "386" || !integerPair(sig.Results)) ||
		flavor == C && len(sig.Results) != 0 && sig.Results[0].Kind == WordPointer {
		return EntryLayout{}, ErrInvalidSpec
	}
	if flavor == Go && !goResultsFit(architecture, sig.Results) {
		return EntryLayout{}, ErrBackendLimit
	}
	if floatWords(sig.Params) > maxFloatArguments {
		return EntryLayout{}, ErrBackendLimit
	}
	if architecture == "386" {
		words := make([]int, len(sig.Params))
		for i, w := range sig.Params {
			words[i] = nativeWords(architecture, w)
		}
		arguments, _, err := stack386Arguments(words, 4, 8)
		if err != nil {
			return EntryLayout{}, err
		}
		layout := EntryLayout{Arguments: arguments}
		switch {
		case flavor == Go:
			// ABI0 packs narrow words (go386Layout).
			layout.Arguments, layout.Results, _ = go386Layout(sig, 4)
		case len(sig.Results) == 0:
		case sig.Results[0].Kind == WordFloat:
			layout.Results = []ValueLocation{registerValue("ST0")}
		default:
			layout.Results = []ValueLocation{{Words: []WordLocation{
				{Storage: Register, Register: "EAX"},
				{Storage: Register, Register: "EDX"},
			}}}
		}
		return layout, nil
	}
	arity := len(sig.Params)
	if registers == nil {
		return EntryLayout{}, ErrUnsupported
	}
	if arity > maxArgs || arity > len(registers) {
		return EntryLayout{}, ErrBackendLimit
	}
	names := registers[:arity]
	if floatWords(sig.Params) != 0 {
		names = floatRegisters(architecture, flavor, names, sig.Params)
	}
	layout := EntryLayout{Arguments: make([]ValueLocation, arity)}
	data := make([]WordLocation, arity)
	for i, name := range names {
		data[i] = WordLocation{Storage: Register, Register: name}
		layout.Arguments[i] = ValueLocation{Words: data[i : i+1 : i+1]}
	}
	_, layout.Results = resultLocationsNamed(architecture, flavor, sig.Results, false)
	return layout, nil
}

// maxGo386Words bounds the result words of a 386 Go ABI0 boundary.
const maxGo386Words = 9

// go386Layout places sig's words in a 386 Go ABI0 frame from offset (the
// first argument's): each word at its natural alignment, at most 4, after
// the previous one, so adjacent narrow words share a stack word; the
// results follow from the next 4-byte boundary. A 64-bit word has two
// stack words. One result keeps the 8-byte slot generated entries write
// (both words); several are each at their own offset. end is the 4-byte
// aligned end of the results.
func go386Layout(sig Signature, offset int) (arguments, results []ValueLocation, end int) {
	place := func(words []Word, at int) ([]ValueLocation, int) {
		locations := make([]ValueLocation, len(words))
		for i, w := range words {
			size := max(1, int(w.Bits)/8)
			align := min(size, 4)
			at = (at + align - 1) &^ (align - 1)
			locations[i] = stackValue(at)
			if size == 8 {
				locations[i] = stackValue(at, at+4)
			}
			at += size
		}
		return locations, at
	}
	arguments, end = place(sig.Params, offset)
	end = (end + 3) &^ 3
	switch len(sig.Results) {
	case 0:
	case 1:
		results = []ValueLocation{stackValue(end, end+4)}
		end += 8
	default:
		results, end = place(sig.Results, end)
		end = (end + 3) &^ 3
	}
	return arguments, results, end
}

func stack386Arguments(argumentWords []int, offset, limit int) ([]ValueLocation, int, error) {
	if len(argumentWords) > limit {
		return nil, 0, ErrBackendLimit
	}
	arguments := make([]ValueLocation, len(argumentWords))
	for i, words := range argumentWords {
		if words != 1 && words != 2 {
			return nil, 0, ErrInvalidSpec
		}
		arguments[i] = stackValue(offset)
		if words == 2 {
			arguments[i] = stackValue(offset, offset+4)
		}
		offset += 4 * words
	}
	return arguments, offset, nil
}

// RegisterValue describes a single register location.
func RegisterValue(name string) ValueLocation { return registerValue(name) }

// SingleRegister returns a register name only for a one-word register value.
func SingleRegister(value ValueLocation) string {
	if len(value.Words) != 1 || value.Words[0].Storage != Register {
		return ""
	}
	return value.Words[0].Register
}
