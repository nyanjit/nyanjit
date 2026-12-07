package ir

import "github.com/moriyoshi/nyanjit/backend/abi"

// validWord reports whether w is a well-formed boundary word: an integer of
// 8 to 64 bits, a binary32 or binary64 float, or a 32- or 64-bit pointer.
// Lowering checks a pointer's width against the target's.
func validWord(w abi.Word) bool {
	switch w.Kind {
	case abi.WordUnsigned, abi.WordSigned:
		return w.Bits == 8 || w.Bits == 16 || w.Bits == 32 || w.Bits == 64
	case abi.WordFloat, abi.WordPointer:
		return w.Bits == 32 || w.Bits == 64
	}
	return false
}

// parameterWord derives the word of entry parameter i, an OpParam of width
// bits: a WordPointer for a parameter with a ParameterTypes entry, else a
// WordUnsigned.
func parameterWord(p *Program, i int, bits uint8) abi.Word {
	if i < len(p.ParameterTypes) && p.ParameterTypes[i] != nil {
		return abi.Word{Kind: abi.WordPointer, Bits: bits}
	}
	return abi.Word{Bits: bits}
}

// entrySignature returns p's entry Signature with nil lists derived: one
// word per OpParam at its width, and WordUnsigned results of the returned
// values' width (the widest return, or the two 64-bit halves of a 128-bit
// result). A program without a return has no result words.
func entrySignature(p *Program) abi.Signature {
	sig := p.Signature.Clone()
	if sig.Params == nil {
		sig.Params = []abi.Word{}
		for index := range p.Instructions {
			if ins := &p.Instructions[index]; ins.Op == OpParam {
				sig.Params = append(sig.Params, parameterWord(p, len(sig.Params), instructionWidth(ins)))
			}
		}
	}
	if sig.Results == nil {
		sig.Results = derivedResults(p)
	}
	return sig
}

// derivedResults returns the WordUnsigned result words of p's returns.
func derivedResults(p *Program) []abi.Word {
	width := func(id int) uint8 {
		if id < 0 || id >= len(p.Instructions) {
			return 0
		}
		return instructionWidth(&p.Instructions[id])
	}
	pair := len(p.ResultParts) != 0
	bits := uint8(0)
	if p.Control == nil {
		bits = width(p.Result)
	} else {
		for _, step := range p.Control.Steps {
			if step.IsLabel || step.Term != TermReturn {
				continue
			}
			pair = pair || len(step.ResultParts) != 0
			bits = max(bits, width(step.Result))
		}
		if bits == 0 && !pair {
			bits = width(p.Result)
		}
	}
	switch {
	case pair:
		return []abi.Word{{Bits: 64}, {Bits: 64}}
	case bits == 0:
		return []abi.Word{}
	}
	return []abi.Word{{Bits: bits}}
}

// validateEntrySignature checks a listed p.Signature against the IR: one
// well-formed parameter word per OpParam at its width, WordPointer where
// ParameterTypes has an entry, and result words of every return's widths
// (two 64-bit WordUnsigned words for a 128-bit result). params are the
// widths of the OpParams in order, zero for a vector parameter.
func validateEntrySignature(p *Program, params []uint8) error {
	sig := p.Signature
	if sig.Params != nil {
		if len(sig.Params) != len(params) {
			return invalidRule("Signature lists %d parameter words for %d parameters", len(sig.Params), len(params))
		}
		for i, w := range sig.Params {
			if !validWord(w) || w.Bits != params[i] {
				return invalidRule("Signature parameter %d (kind %d, %d bits) does not describe a %d-bit parameter", i, w.Kind, w.Bits, params[i])
			}
			if i < len(p.ParameterTypes) && p.ParameterTypes[i] != nil && w.Kind != abi.WordPointer {
				return invalidRule("Signature parameter %d has a ParameterTypes entry but is not a WordPointer", i)
			}
		}
	}
	if sig.Results == nil {
		return nil
	}
	for i, w := range sig.Results {
		if !validWord(w) {
			return invalidRule("Signature result %d (kind %d, %d bits) is not a valid word", i, w.Kind, w.Bits)
		}
	}
	pair := len(sig.Results) == 2 && sig.Results[0] == abi.Word{Bits: 64} && sig.Results[1] == abi.Word{Bits: 64}
	if len(sig.Results) > 1 && !pair {
		return invalidRule("Signature lists %d result words; a function returns one word or a 128-bit result's two 64-bit WordUnsigned halves", len(sig.Results))
	}
	check := func(result int, parts []int) error {
		switch {
		case len(parts) != 0 && !pair:
			return invalidRule("a 128-bit return does not match the %d result words of Signature", len(sig.Results))
		case len(parts) == 0 && len(sig.Results) != 1:
			return invalidRule("a return of one value does not match the %d result words of Signature", len(sig.Results))
		case len(parts) == 0 && (result < 0 || result >= len(p.Instructions) || instructionWidth(&p.Instructions[result]) != sig.Results[0].Bits):
			return invalidRule("a returned value's width differs from the %d-bit result word of Signature", sig.Results[0].Bits)
		}
		return nil
	}
	if p.Control == nil {
		return check(p.Result, p.ResultParts)
	}
	for _, step := range p.Control.Steps {
		if step.IsLabel || step.Term != TermReturn {
			continue
		}
		if err := check(step.Result, step.ResultParts); err != nil {
			return err
		}
	}
	return nil
}

// CallSignature returns the effective signature of call: its Signature, or
// for nil, WordUnsigned arguments at their widths and one WordUnsigned
// result of the call's Bits.
func callSignature(instructions []Instruction, call *Instruction) abi.Signature {
	if call.Signature != nil {
		return *call.Signature
	}
	sig := abi.Signature{Params: make([]abi.Word, 0, max(0, len(call.Args)-1)), Results: []abi.Word{{Bits: instructionWidth(call)}}}
	for _, id := range call.Args[1:] {
		sig.Params = append(sig.Params, abi.Word{Bits: instructionWidth(&instructions[id])})
	}
	return sig
}

// hasFloat reports whether sig has a WordFloat word.
func hasFloat(sig abi.Signature) bool {
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			if w.Kind == abi.WordFloat {
				return true
			}
		}
	}
	return false
}

// validateCallSignature checks an OpCallC or OpCallGo's Signature and Effect
// against its arguments: one well-formed word per argument at its width, at
// most one result word, of the call's width, no WordPointer for C, and an
// Effect whose Signature, when it lists one (required when the call passes a
// WordFloat), equals the call's.
func validateCallSignature(instructions []Instruction, index int) error {
	ins := &instructions[index]
	if sig := ins.Signature; sig != nil {
		if len(sig.Params) != len(ins.Args)-1 {
			return invalidAt(instructions, index, "Signature lists %d argument words for %d arguments", len(sig.Params), len(ins.Args)-1)
		}
		for n, w := range sig.Params {
			if width := instructionWidth(&instructions[ins.Args[n+1]]); !validWord(w) || w.Bits != width {
				return invalidAt(instructions, index, "Signature argument %d (kind %d, %d bits) does not describe a %d-bit argument", n, w.Kind, w.Bits, width)
			}
		}
		switch {
		case len(sig.Results) > 1:
			return invalidAt(instructions, index, "call Signature lists %d result words; a call returns at most one", len(sig.Results))
		case len(sig.Results) == 1 && (!validWord(sig.Results[0]) || sig.Results[0].Bits != instructionWidth(ins)):
			return invalidAt(instructions, index, "call Signature result (kind %d, %d bits) differs from the call's %d bits", sig.Results[0].Kind, sig.Results[0].Bits, instructionWidth(ins))
		}
		if ins.Op == OpCallC {
			for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
				for _, w := range words {
					if w.Kind == abi.WordPointer {
						return invalidAt(instructions, index, "C call passes or returns a WordPointer")
					}
				}
			}
		}
	}
	if effect := ins.Effect; effect != nil {
		sig := callSignature(instructions, ins)
		listed := len(effect.Signature.Params) != 0 || len(effect.Signature.Results) != 0
		if listed && !effect.Signature.Equal(sig) || !listed && hasFloat(sig) {
			return invalidAt(instructions, index, "call Effect's Signature differs from the call's")
		}
	}
	return nil
}

// validateUnspecifiedCallUses rejects a use of the value of a call whose
// Signature lists no result word, which is unspecified.
func validateUnspecifiedCallUses(p *Program) error {
	var unspecified map[int]bool
	for index := range p.Instructions {
		ins := &p.Instructions[index]
		if (ins.Op == OpCallC || ins.Op == OpCallGo) && ins.Signature != nil && len(ins.Signature.Results) == 0 {
			if unspecified == nil {
				unspecified = map[int]bool{}
			}
			unspecified[index] = true
		}
	}
	if unspecified == nil {
		return nil
	}
	used := func(ids ...int) error {
		for _, id := range ids {
			if unspecified[id] {
				return invalidAt(p.Instructions, id, "the call's Signature lists no result, but its value is used")
			}
		}
		return nil
	}
	var buffer [4]int
	for index := range p.Instructions {
		if err := used(p.Instructions[index].InputsInto(buffer[:0])...); err != nil {
			return err
		}
	}
	if p.Control == nil {
		if err := used(p.Result); err != nil {
			return err
		}
		return used(p.ResultParts...)
	}
	for _, step := range p.Control.Steps {
		if step.IsLabel {
			continue
		}
		if step.Term == TermReturn {
			if err := used(step.Result); err != nil {
				return err
			}
		}
		for _, ids := range [][]int{step.ResultParts, step.Values, step.Args, step.OtherArgs} {
			if err := used(ids...); err != nil {
				return err
			}
		}
		if step.Term == TermSwitch {
			if err := used(step.Selector); err != nil {
				return err
			}
		}
	}
	for _, v := range p.Variables {
		if err := used(v.Initial...); err != nil {
			return err
		}
	}
	return nil
}
