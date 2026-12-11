package execution

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
)

func TestGoCallTrampolinesRejected(t *testing.T) {
	if !goregister.Supported() {
		t.Skip("runtime lookup disabled")
	}
	// Force callbackasm and reflect.makeFuncStub into the executable; never call
	// these entry points with a fabricated signature.
	if _, err := RegisterForeignCallback(func() uintptr { return 0 }); err != nil {
		t.Fatal(err)
	}
	names := []string{"github.com/nyanjit/nyanjit/backend/execution.call", "github.com/nyanjit/nyanjit/backend/execution.callPair", "github.com/nyanjit/nyanjit/backend/execution.call386", "runtime.call16", "runtime.asmcgocall", "runtime.systemstack", "runtime.morestack", "runtime.morestack_noctxt", "reflect.makeFuncStub", "callbackasm"}
	checked := 0
	for _, name := range names {
		pc, err := goregister.RuntimeEntry(name)
		if err != nil {
			continue
		}
		checked++
		t.Run(name, func(t *testing.T) {
			code, err := NewCode([]byte{0}, CodeOptions{GoCallTargets: []GoCallTarget{{Address: uint64(pc)}}}, nil)
			if code != nil {
				code.Close()
			}
			if !errors.Is(err, backend.ErrInvalidFunction) {
				t.Fatalf("trampoline accepted: %v", err)
			}
		})
	}
	if checked < 3 {
		t.Fatalf("only %d trampoline fixtures found", checked)
	}
	pc, err := goregister.RuntimeEntry("runtime.GC")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = validateGoCallTarget(uint64(pc), nil, nil); err != nil {
		t.Fatalf("ordinary Go function rejected: %v", err)
	}
}

// The exported call helpers reach an address chosen at run time, so a fixed
// CallGo target must not name them (security audit 2026-10-25, L24).
func TestGoCallTargetRejectsExecutionHelpers(t *testing.T) {
	helpers := map[string]any{
		"Call":        Call,
		"CallForeign": CallForeign, "CallForeignPair": CallForeignPair,
		"(*Code).Call": (*Code).Call, "(*Callee).Call": (*Callee).Call, "(*Callee).CallResults": (*Callee).CallResults, "(*Code).CallPair": (*Code).CallPair, "Map": Map, "Unmap": Unmap,
	}
	for name, fn := range helpers {
		if _, _, err := validateGoCallTarget(uint64(reflect.ValueOf(fn).Pointer()), nil, nil); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s accepted as a CallGo target: %v", name, err)
		}
	}
}

// TestCallSignatureEncoding checks that the Bind encoding of a boundary
// tells apart every difference in its words: counts, kinds, widths, the
// split between parameters and results, and the pointer-parameter mark;
// and that equal Signatures encode equally.
func TestCallSignatureEncoding(t *testing.T) {
	ptr := abi.Word{Kind: abi.WordPointer, Bits: 64}
	base := abi.Signature{
		Params:  []abi.Word{{Bits: 64}, {Kind: abi.WordSigned, Bits: 8}, {Kind: abi.WordFloat, Bits: 32}, ptr},
		Results: []abi.Word{{Kind: abi.WordSigned, Bits: 64}, ptr, ptr},
	}
	want := callSignature(base, false)
	if got := callSignature(base.Clone(), false); !slices.Equal(got, want) {
		t.Fatalf("equal signatures encode %#x and %#x", got, want)
	}
	variants := map[string]abi.Signature{
		"result count":   {Params: base.Params, Results: base.Results[:2]},
		"param count":    {Params: base.Params[:3], Results: base.Results},
		"result kind":    {Params: base.Params, Results: []abi.Word{{Bits: 64}, ptr, ptr}},
		"param kind":     {Params: []abi.Word{{Bits: 64}, {Bits: 8}, {Kind: abi.WordFloat, Bits: 32}, ptr}, Results: base.Results},
		"param width":    {Params: []abi.Word{{Bits: 64}, {Kind: abi.WordSigned, Bits: 16}, {Kind: abi.WordFloat, Bits: 32}, ptr}, Results: base.Results},
		"float width":    {Params: []abi.Word{{Bits: 64}, {Kind: abi.WordSigned, Bits: 8}, {Kind: abi.WordFloat, Bits: 64}, ptr}, Results: base.Results},
		"moved boundary": {Params: append(slices.Clone(base.Params), base.Results[0]), Results: base.Results[1:]},
	}
	for name, sig := range variants {
		if got := callSignature(sig, false); slices.Equal(got, want) {
			t.Errorf("%s: encodes like the base, %#x", name, got)
		}
	}
	if got := callSignature(base, true); slices.Equal(got, want) || got[0]&(1<<16) == 0 {
		t.Errorf("pointer mark: %#x", got)
	}
	// Seventeen words take a second word of marks.
	long := abi.Signature{Params: make([]abi.Word, 8), Results: make([]abi.Word, 9)}
	for i := range long.Params {
		long.Params[i] = abi.Word{Bits: 64}
	}
	for i := range long.Results {
		long.Results[i] = abi.Word{Bits: 32}
	}
	if got := callSignature(long, false); len(got) != 3 {
		t.Fatalf("17 words encode in %d words", len(got))
	}
}

// TestCallSignatureBindings checks the reserved bindings Bind takes the
// call-site signatures from, and that it refuses forged or malformed ones.
func TestCallSignatureBindings(t *testing.T) {
	sig := callSignature(abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Bits: 32}}}, false)
	resolved := map[string]uint64{"f": 1, goCallSignaturePrefix + "0.0.0": sig[0], goCallSignaturePrefix + "0.0.1": sig[1], goCallPointerLive: 1}
	out, signatures, live, err := takeCallSignatures(map[string]uint64{"f": 1}, resolved, 1)
	if err != nil || !live || len(out) != 1 || len(signatures) != 1 || len(signatures[0]) != 1 || !slices.Equal(signatures[0][0], sig) {
		t.Fatalf("takeCallSignatures = %v, %v, %v, %v", out, signatures, live, err)
	}
	if _, _, _, err := takeCallSignatures(map[string]uint64{goCallPointerLive: 1}, resolved, 1); err == nil {
		t.Fatal("a forged reserved binding was accepted")
	}
	truncated := map[string]uint64{goCallSignaturePrefix + "0.0.0": sig[0]}
	if _, _, _, err := takeCallSignatures(nil, truncated, 1); err == nil {
		t.Fatal("a signature without its words was accepted")
	}
	if _, _, _, err := takeCallSignatures(nil, map[string]uint64{goCallSignaturePrefix + "0.0": sig[0]}, 1); err == nil {
		t.Fatal("an old-form name was accepted")
	}
}
