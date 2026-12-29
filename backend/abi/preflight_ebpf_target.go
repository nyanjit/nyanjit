package abi

import "strconv"

// eBPF (RFC 9669): a call to a function of the program takes its arguments
// in R1-R5 and returns in R0; the VM keeps R6-R9 and R10 for the caller, so
// a call clobbers R0-R5 only. There are no system calls, no Go ABI and no FP
// registers, and the frame is the VM's, so a call needs no stack.
func preflightEBPFCall(s CallSpec) (CallEffect, error) {
	if s.Kind != FunctionCall || s.ABI != C {
		return CallEffect{}, ErrUnsupported
	}
	if len(s.Signature.Params) > 5 {
		return CallEffect{}, ErrUnsupported
	}
	e := CallEffect{Architecture: "ebpf", Kind: s.Kind, ABI: s.ABI, MayReadMemory: true, MayWriteMemory: true, Precision: EffectConservative}
	for i := range s.Signature.Params {
		e.ArgumentRegisters = append(e.ArgumentRegisters, "R"+strconv.Itoa(1+i))
	}
	for i := 0; i <= 5; i++ {
		e.ClobberedRegisters = append(e.ClobberedRegisters, "R"+strconv.Itoa(i))
	}
	return e, nil
}

// integerWords is sig with its WordFloat words placed as WordUnsigned ones.
func integerWords(sig Signature) Signature {
	if floatWords(sig.Params)+floatWords(sig.Results) == 0 {
		return sig
	}
	sig = sig.Clone()
	for _, words := range [][]Word{sig.Params, sig.Results} {
		for i := range words {
			if words[i].Kind == WordFloat {
				words[i].Kind = WordUnsigned
			}
		}
	}
	return sig
}
