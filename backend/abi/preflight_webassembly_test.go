package abi

import (
	"errors"
	"testing"
)

// TestPreflightWasm checks the WebAssembly call preflight: a C function
// call places no word in a register and clobbers none, a native word is 32
// bits, and Go and system calls are refused.
func TestPreflightWasm(t *testing.T) {
	sig := Signature{
		Params:  []Word{{Bits: 64}, {Kind: WordFloat, Bits: 64}, {Kind: WordSigned, Bits: 8}, {Bits: NativeWidth}},
		Results: []Word{{Bits: 64}, {Bits: 64}},
	}
	e, err := PreflightCall(CallSpec{Architecture: "wasm", Kind: FunctionCall, ABI: C, Signature: sig})
	if err != nil {
		t.Fatal(err)
	}
	if e.Architecture != "wasm" || len(e.ClobberedRegisters) != 0 || len(e.ClobberedFPRegisters) != 0 || e.RequiresCallStack {
		t.Errorf("effect %+v", e)
	}
	if len(e.ArgumentRegisters) != 4 || len(e.ResultRegisters) != 2 {
		t.Errorf("registers %q, %q", e.ArgumentRegisters, e.ResultRegisters)
	}
	for _, r := range append(e.ArgumentRegisters, e.ResultRegisters...) {
		if r != "" {
			t.Errorf("a word in register %q", r)
		}
	}
	if e.Signature.Params[3].Bits != NativeWidth {
		t.Errorf("the effect's signature is not the listed one: %+v", e.Signature)
	}
	if !validWord("wasm", Word{Kind: WordPointer, Bits: 32}) || validWord("wasm", Word{Kind: WordPointer, Bits: 64}) {
		t.Error("a wasm pointer is not 32 bits")
	}
	if w := resolveWord("wasm", Word{Bits: NativeWidth}); w.Bits != 32 {
		t.Errorf("native word resolves to %d bits", w.Bits)
	}
	for _, spec := range []CallSpec{
		{Architecture: "wasm", Kind: FunctionCall, ABI: Go, Signature: Signature{Params: []Word{{Bits: 64}}}},
		{Architecture: "wasm", Kind: SystemCall, ABI: C, Signature: Signature{Params: []Word{{Bits: 64}}}},
	} {
		if _, err := PreflightCall(spec); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%v %v: %v, want ErrUnsupported", spec.Kind, spec.ABI, err)
		}
	}
}
