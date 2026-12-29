package abi

// maxFloatArguments bounds the WordFloat parameters of one boundary (v1).
const maxFloatArguments = 8

// FP argument and result registers of each convention, in assignment order.
var (
	floatArgumentsAMD64C  = []string{"XMM0", "XMM1", "XMM2", "XMM3", "XMM4", "XMM5", "XMM6", "XMM7"}
	floatArgumentsARM64   = []string{"V0", "V1", "V2", "V3", "V4", "V5", "V6", "V7"}
	floatArgumentsRISCV64 = []string{"F10", "F11", "F12", "F13", "F14", "F15", "F16", "F17"}
	floatArgumentsPPC64   = []string{"F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8"}
	floatArgumentsLoong64 = []string{"F0", "F1", "F2", "F3", "F4", "F5", "F6", "F7"}
)

// floatConvention returns the FP argument registers and result register of a
// register convention, and whether a float argument consumes the positional
// integer register it would otherwise use (ppc64le ELFv2). 386 has none.
func floatConvention(architecture string, flavor Flavor) (arguments []string, result string, positional bool) {
	switch architecture {
	case "amd64":
		return floatArgumentsAMD64C, "XMM0", false
	case "arm64":
		return floatArgumentsARM64, "V0", false
	case "riscv64":
		return floatArgumentsRISCV64, "F10", false
	case "ppc64le":
		return floatArgumentsPPC64, "F1", flavor == C
	case "loong64":
		return floatArgumentsLoong64, "F0", false
	}
	return nil, "", false
}

// integerResults returns the integer result registers of a register
// convention: the scalar result and, for C, the high word of a 128-bit
// integer. 386 has none.
func integerResults(architecture string) [2]string {
	switch architecture {
	case "amd64":
		return [2]string{"RAX", "RDX"}
	case "arm64":
		return [2]string{"X0", "X1"}
	case "riscv64":
		return [2]string{"X10", "X11"}
	case "ppc64le":
		return [2]string{"R3", "R4"}
	case "loong64":
		return [2]string{"R4", "R5"}
	case "ebpf":
		return [2]string{"R0", ""}
	}
	return [2]string{}
}

// floatRegisters reassigns integer argument registers to the words of
// params: integer and pointer words take the convention's integer registers
// in order (or their positional one), and float words the next FP register.
func floatRegisters(architecture string, flavor Flavor, integer []string, params []Word) []string {
	fp, _, positional := floatConvention(architecture, flavor)
	arguments := make([]string, len(integer))
	nextGP, nextFP := 0, 0
	for i := range integer {
		float := params[i].Kind == WordFloat
		switch {
		case float:
			arguments[i] = fp[nextFP]
			nextFP++
		case positional:
			arguments[i] = integer[i]
		default:
			arguments[i] = integer[nextGP]
		}
		if !float || positional {
			nextGP++
		}
	}
	return arguments
}

// goIntegerResults returns the integer registers of Go's register ABI
// (ABIInternal) on architecture, in assignment order, as far as nyanjit
// passes Go words in them (MaxGoCallArgumentsFor): arguments and results
// both take them from the first. 386 has none.
func goIntegerResults(architecture string) []string {
	switch architecture {
	case "amd64":
		return []string{"RAX", "RBX", "RCX", "RDI", "RSI", "R8", "R9"}
	case "arm64":
		return registerNamesX[:9]
	case "riscv64":
		return []string{"X10", "X11", "X12", "X13", "X14", "X15", "X16", "X17", "X8"}
	case "ppc64le":
		return []string{"R3", "R4", "R5", "R6", "R7", "R8", "R9", "R10", "R14", "R15", "R16", "R17"}
	case "loong64":
		return []string{"R4", "R5", "R6", "R7", "R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15", "R16", "R17", "R18", "R19"}
	}
	return nil
}

// goResultsFit reports whether a Go boundary on architecture can return
// results: integer and pointer words within the Go integer registers
// nyanjit uses (goIntegerResults), at most eight float words, and on 386
// at most nine words in the ABI0 result area. One word always fits.
func goResultsFit(architecture string, results []Word) bool {
	if len(results) <= 1 {
		return true
	}
	if architecture == "386" {
		return len(results) <= maxGo386Words
	}
	floats := floatWords(results)
	return floats <= maxFloatArguments && len(results)-floats <= len(goIntegerResults(architecture))
}

// resultLocations places results in a register convention: a float word in
// the FP result register, an integer or pointer word in the integer result
// register, and the second word of a 128-bit integer in its high register.
// Go results take the Go integer and FP sequences from their first
// registers, each word the next register of its class.
func resultLocations(architecture string, flavor Flavor, results []Word) ([]string, []ValueLocation) {
	return resultLocationsNamed(architecture, flavor, results, true)
}

// resultLocationsNamed is resultLocations; without wantNames it returns no
// names.
func resultLocationsNamed(architecture string, flavor Flavor, results []Word, wantNames bool) ([]string, []ValueLocation) {
	if len(results) == 0 {
		return nil, nil
	}
	fpArguments, fp, _ := floatConvention(architecture, flavor)
	integer := integerResults(architecture)
	goIntegers := goIntegerResults(architecture)
	var names []string
	if wantNames {
		names = make([]string, len(results))
	}
	locations := make([]ValueLocation, len(results))
	words := make([]WordLocation, len(results))
	nextGP, nextFP := 0, 0
	for i, w := range results {
		name := integer[min(i, 1)]
		if w.Kind == WordFloat {
			name = fp
		}
		if flavor == Go && len(results) > 1 {
			if w.Kind == WordFloat {
				name = fpArguments[nextFP]
				nextFP++
			} else {
				name = goIntegers[nextGP]
				nextGP++
			}
		}
		if wantNames {
			names[i] = name
		}
		words[i] = WordLocation{Storage: Register, Register: name}
		locations[i] = ValueLocation{Words: words[i : i+1 : i+1]}
	}
	return names, locations
}
