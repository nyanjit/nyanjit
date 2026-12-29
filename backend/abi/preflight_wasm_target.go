package abi

// WebAssembly: a call is a Wasm call, which takes its words on the operand
// stack and returns them there, as many as its type has. The engine keeps
// everything else, so a call clobbers no register, and it needs no stack.
// There are no system calls and no Go ABI.
func preflightWasmCall(s CallSpec, listed Signature) (CallEffect, error) {
	if s.Kind != FunctionCall || s.ABI != C {
		return CallEffect{}, ErrUnsupported
	}
	e := CallEffect{Architecture: "wasm", Kind: s.Kind, ABI: s.ABI, MayReadMemory: true, MayWriteMemory: true, Precision: EffectConservative}
	e.Signature = listed.Clone()
	// No word has a register: "" names a word that is not in one.
	e.ArgumentRegisters = make([]string, len(s.Signature.Params))
	e.ArgumentLocations = make([]ValueLocation, len(s.Signature.Params))
	if len(s.Signature.Results) != 0 {
		e.ResultRegisters = make([]string, len(s.Signature.Results))
		e.ResultLocations = make([]ValueLocation, len(s.Signature.Results))
	}
	return e, nil
}
