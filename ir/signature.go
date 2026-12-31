package ir

import "github.com/nyanjit/nyanjit/backend/abi"

// validWord reports whether w is a well-formed boundary word: an integer of
// 8 to 64 bits or native, a binary32 or binary64 float, or a native, 32-bit
// or 64-bit pointer. Lowering checks a fixed pointer width against the
// target's.
func validWord(w abi.Word) bool {
	switch w.Kind {
	case abi.WordUnsigned, abi.WordSigned:
		return w.Bits == 8 || w.Bits == 16 || w.Bits == 32 || w.Bits == 64 || w.Bits == NativeWidth
	case abi.WordFloat:
		return w.Bits == 32 || w.Bits == 64
	case abi.WordPointer:
		return addressWidth(w.Bits)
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

// MaxResultWords bounds the result words of a return or a call: a Go
// function returns at most 32 words in this IR (the targets' register
// conventions allow fewer, which lowering checks).
const maxResultWords = 32

// entrySignature returns p's entry Signature with nil lists derived: one
// word per OpParam at its width, and WordUnsigned results of the returned
// values' widths (the widest at each position over the returns; a 128-bit
// result is its two 64-bit halves). A program without a return has no
// result words.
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

// returnValues returns the values a return with result and parts returns:
// parts, result alone, or none for result -1 (a return in a function
// without a result).
func returnValues(result int, parts []int) []int {
	if len(parts) != 0 {
		return parts
	}
	if result == -1 {
		return nil
	}
	return []int{result}
}

// resultless reports whether p's Signature lists empty Results: p returns
// no value, and its returns name none.
func resultless(p *Program) bool {
	return p.Signature.Results != nil && len(p.Signature.Results) == 0
}

// derivedResults returns the WordUnsigned result words of p's returns: at
// each position the widest returned value's width.
func derivedResults(p *Program) []abi.Word {
	width := func(id int) uint8 {
		if id < 0 || id >= len(p.Instructions) {
			return 0
		}
		return instructionWidth(&p.Instructions[id])
	}
	var words []abi.Word
	add := func(result int, parts []int) {
		values := returnValues(result, parts)
		if len(values) > len(words) {
			words = append(words, make([]abi.Word, len(values)-len(words))...)
		}
		for i, id := range values {
			words[i].Bits = max(words[i].Bits, width(id))
		}
	}
	if p.Control == nil {
		add(p.Result, p.ResultParts)
	} else {
		returns := false
		for _, step := range p.Control.Steps {
			if step.IsLabel || step.Term != TermReturn {
				continue
			}
			returns = true
			add(step.Result, step.ResultParts)
		}
		if !returns && p.Result >= 0 {
			add(p.Result, p.ResultParts)
		}
	}
	for i := range words {
		if words[i].Bits == 0 {
			return []abi.Word{}
		}
	}
	if words == nil {
		return []abi.Word{}
	}
	return words
}

// validateEntrySignature checks a listed p.Signature against the IR: one
// well-formed parameter word per OpParam at its width, WordPointer where
// ParameterTypes has an entry, and result words of every return's widths:
// one per returned value (two 64-bit words for a 128-bit result). params are
// the widths of the OpParams in order, zero for a vector parameter.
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
	if len(sig.Results) > maxResultWords {
		return invalidRule("Signature lists %d result words; a function returns at most %d", len(sig.Results), maxResultWords)
	}
	for i, w := range sig.Results {
		if !validWord(w) {
			return invalidRule("Signature result %d (kind %d, %d bits) is not a valid word", i, w.Kind, w.Bits)
		}
	}
	check := func(result int, parts []int) error {
		values := returnValues(result, parts)
		if len(values) != len(sig.Results) {
			if len(values) == 0 {
				return invalidRule("a return names no value, but Signature lists %d result words", len(sig.Results))
			}
			return invalidRule("a return of %d values does not match the %d result words of Signature", len(values), len(sig.Results))
		}
		for i, id := range values {
			if id < 0 || id >= len(p.Instructions) || instructionWidth(&p.Instructions[id]) != sig.Results[i].Bits {
				return invalidRule("returned value %d's width differs from the %d-bit result word %d of Signature", id, sig.Results[i].Bits, i)
			}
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

// integerPair reports whether words are the two 64-bit WordUnsigned halves
// of a 128-bit integer.
func integerPair(words []abi.Word) bool {
	return len(words) == 2 && words[0] == abi.Word{Bits: 64} && words[1] == abi.Word{Bits: 64}
}

// validateCallSignature checks an OpCallC or OpCallGo's Signature and Effect
// against its arguments: one well-formed word per argument at its width,
// result words of which the first has the call's width, an OpCallResult for
// each further one directly after the call, a C call returning one word or
// a 128-bit integer's two halves, no WordPointer for C, and an Effect whose
// Signature, when it lists one (required when the call passes a WordFloat
// or returns more than one word), equals the call's.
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
		for n, w := range sig.Results {
			if !validWord(w) {
				return invalidAt(instructions, index, "call Signature result %d (kind %d, %d bits) is not a valid word", n, w.Kind, w.Bits)
			}
		}
		switch {
		case len(sig.Results) > maxResultWords:
			return invalidAt(instructions, index, "call Signature lists %d result words; a call returns at most %d", len(sig.Results), maxResultWords)
		case ins.Op == OpCallC && len(sig.Results) > 1 && !integerPair(sig.Results):
			return invalidAt(instructions, index, "C call Signature lists %d result words; a C call returns one word or a 128-bit integer's two 64-bit WordUnsigned halves", len(sig.Results))
		case len(sig.Results) != 0 && sig.Results[0].Bits != instructionWidth(ins):
			return invalidAt(instructions, index, "call Signature result (kind %d, %d bits) differs from the call's %d bits", sig.Results[0].Kind, sig.Results[0].Bits, instructionWidth(ins))
		}
		for k := 1; k < len(sig.Results); k++ {
			if at := index + k; at >= len(instructions) || instructions[at].Op != OpCallResult || instructions[at].A != index || instructions[at].Imm != uint64(k) {
				return invalidAt(instructions, index, "call result %d has no OpCallResult at %d, directly after the call and its earlier results", k, index+k)
			}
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
		if listed && !effect.Signature.Equal(sig) || !listed && (hasFloat(sig) || len(sig.Results) > 1) {
			return invalidAt(instructions, index, "call Effect's Signature differs from the call's")
		}
	}
	return nil
}

// validateCallResult checks OpCallResult ins at index: result Imm ≥ 1 of
// the OpCallC or OpCallGo A = index-Imm, whose Signature lists it, with
// that result word's width. validateCallSignature checks the converse, that
// every result of a call has its projection.
func validateCallResult(instructions []Instruction, index int) error {
	ins := &instructions[index]
	if ins.Imm == 0 || ins.Imm > maxResultWords || ins.A != index-int(ins.Imm) || ins.A < 0 {
		return invalidAt(instructions, index, "call result %d does not directly follow its call %d and the call's earlier results", ins.Imm, ins.A)
	}
	call := &instructions[ins.A]
	if call.Op != OpCallC && call.Op != OpCallGo || call.Signature == nil || ins.Imm >= uint64(len(call.Signature.Results)) {
		return invalidAt(instructions, index, "call result %d names no result of a call's Signature", ins.Imm)
	}
	if w := call.Signature.Results[ins.Imm]; w.Bits != instructionWidth(ins) || ins.Type != (Type{}) && ins.Type != Scalar(w.Bits) {
		return invalidAt(instructions, index, "call result %d has %d bits; the call's Signature lists %d", ins.Imm, instructionWidth(ins), w.Bits)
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
	// Lowering materializes exports at the scope boundary, even when
	// no later instruction reads them. Hidden IDs are metadata only.
	for _, exit := range p.ScopeExits {
		if err := used(exit.Exports...); err != nil {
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
		if step.Term == TermBranch || step.Term == TermReturn {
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
