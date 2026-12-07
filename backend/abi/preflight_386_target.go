package abi

// preflightI386Call describes native words on the caller stack before CALL
// pushes the return address. C results occupy EAX:EDX. A Linux system call
// is INT 0x80: the number in EAX, the arguments in EBX, ECX, EDX, ESI, EDI
// and EBP, and the result in EAX; the kernel preserves the other registers.

func preflightI386Call(spec CallSpec) (CallEffect, error) {
	count := len(spec.Signature.Params)
	results := len(spec.Signature.Results) != 0
	if spec.Kind == SystemCall {
		effect := CallEffect{
			Architecture: "386", Kind: SystemCall, ABI: spec.ABI,
			NumberRegister:     "EAX",
			ArgumentRegisters:  append([]string(nil), []string{"EBX", "ECX", "EDX", "ESI", "EDI", "EBP"}[:count]...),
			ClobberedRegisters: []string{"EAX"},
			FlagsClobbered:     true, MayReadMemory: true, MayWriteMemory: true,
			Precision: EffectPlatformGuaranteed,
		}
		if results {
			effect.ResultLocations = []ValueLocation{registerValue("EAX")}
		}
		return effect, nil
	}
	if spec.Kind != FunctionCall {
		return CallEffect{}, ErrUnsupported
	}
	if spec.ABI != C && spec.ABI != Go {
		return CallEffect{}, ErrUnsupportedABI
	}
	fp := []string{"XMM0", "XMM1", "XMM2", "XMM3", "XMM4", "XMM5", "XMM6", "XMM7"}
	words := make([]int, count)
	for i, w := range spec.Signature.Params {
		words[i] = nativeWords("386", w)
	}
	arguments, _, err := stack386Arguments(words, 0, MaxGoCallArgumentsFor("386"))
	if err != nil {
		return CallEffect{}, err
	}
	if spec.ABI == Go {
		// ABI0 packs narrow words (go386Layout).
		arguments, resultLocations, _ := go386Layout(spec.Signature, 0)
		effect := CallEffect{
			Architecture: "386", Kind: FunctionCall, ABI: Go,
			ArgumentRegisters:    make([]string, count),
			ArgumentLocations:    arguments,
			ClobberedRegisters:   []string{"EAX", "EBX", "ECX", "EDX", "EBP", "ESI", "EDI"},
			ClobberedFPRegisters: append([]string(nil), fp...),
			FlagsClobbered:       true, MayReadMemory: true, MayWriteMemory: true,
			RequiresCallStack: true, StackAlignment: 4, Precision: EffectConservative,
		}
		if results {
			effect.ResultLocations = resultLocations
		}
		return effect, nil
	}
	effect := CallEffect{
		Architecture:         "386",
		Kind:                 FunctionCall,
		ABI:                  C,
		ArgumentRegisters:    make([]string, count),
		ArgumentLocations:    arguments,
		ClobberedRegisters:   []string{"EAX", "ECX", "EDX"},
		ClobberedFPRegisters: append([]string(nil), fp...),
		FlagsClobbered:       true,
		MayReadMemory:        true,
		MayWriteMemory:       true,
		RequiresCallStack:    true,
		StackAlignment:       16,
		Precision:            EffectConservative,
	}
	if results {
		effect.ResultLocations = []ValueLocation{{Words: []WordLocation{
			{Storage: Register, Register: "EAX"},
			{Storage: Register, Register: "EDX"},
		}}}
	}
	return effect, nil
}
