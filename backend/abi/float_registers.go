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

// resultLocations places results in a register convention: a float word in
// the FP result register, an integer or pointer word in the integer result
// register, and the second word of a 128-bit integer in its high register.
func resultLocations(architecture string, flavor Flavor, results []Word) ([]string, []ValueLocation) {
	if len(results) == 0 {
		return nil, nil
	}
	_, fp, _ := floatConvention(architecture, flavor)
	integer := integerResults(architecture)
	names := make([]string, len(results))
	locations := make([]ValueLocation, len(results))
	words := make([]WordLocation, len(results))
	for i, w := range results {
		name := integer[min(i, 1)]
		if w.Kind == WordFloat {
			name = fp
		}
		names[i] = name
		words[i] = WordLocation{Storage: Register, Register: name}
		locations[i] = ValueLocation{Words: words[i : i+1 : i+1]}
	}
	return names, locations
}
