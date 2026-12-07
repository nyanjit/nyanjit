package abi_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

func TestSignatureEqualAndClone(t *testing.T) {
	sig := abi.Signature{
		Params:  []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordPointer, Bits: 64}},
		Results: []abi.Word{{Kind: abi.WordSigned, Bits: 8}},
	}
	clone := sig.Clone()
	if !sig.Equal(clone) || !clone.Equal(sig) {
		t.Fatalf("clone %+v differs from %+v", clone, sig)
	}
	clone.Params[0].Bits = 32
	clone.Results[0].Kind = abi.WordUnsigned
	if sig.Params[0].Bits != 64 || sig.Results[0].Kind != abi.WordSigned || sig.Equal(clone) {
		t.Fatal("clone shares storage with its source")
	}
	clone = sig.Clone()
	clone.Params = append(clone.Params, abi.Word{Bits: 8})
	if len(clone.Results) != 1 || clone.Results[0] != sig.Results[0] {
		t.Fatal("appending to the cloned parameters overwrote its results")
	}
	for name, other := range map[string]abi.Signature{
		"kind":          {Params: []abi.Word{{Bits: 64}, {Bits: 32}, {Kind: abi.WordPointer, Bits: 64}}, Results: sig.Results},
		"width":         {Params: []abi.Word{{Bits: 32}, {Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordPointer, Bits: 64}}, Results: sig.Results},
		"count":         {Params: sig.Params[:2], Results: sig.Results},
		"results":       {Params: sig.Params},
		"params moved":  {Params: sig.Params[:2], Results: append(slices.Clone(sig.Params[2:]), sig.Results...)},
		"signed result": {Params: sig.Params, Results: []abi.Word{{Bits: 8}}},
	} {
		if sig.Equal(other) || other.Equal(sig) {
			t.Errorf("%s: %+v equals %+v", name, other, sig)
		}
	}
	// Nil and empty lists list the same (no) words.
	if !(abi.Signature{}).Equal(abi.Signature{Params: []abi.Word{}, Results: []abi.Word{}}) {
		t.Fatal("nil and empty lists differ")
	}
	if empty := (abi.Signature{}).Clone(); empty.Params != nil || empty.Results != nil {
		t.Fatal("clone of an empty signature allocated")
	}
	if c := (abi.Signature{Params: []abi.Word{}}).Clone(); c.Params == nil || c.Results != nil {
		t.Fatal("clone changed nil versus empty shape")
	}
}

// TestPreflightFloatRegisters checks f(a int, x float, b int, y float) with
// a float result on every convention: independent sequences, ppc64le C
// positional GPRs, and 386 stack words with a C result in ST(0).
func TestPreflightFloatRegisters(t *testing.T) {
	sig := abi.Signature{
		Params:  []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 64}, {Bits: 64}, {Kind: abi.WordFloat, Bits: 32}},
		Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}},
	}
	for _, test := range []struct {
		architecture string
		flavor       abi.Flavor
		arguments    []string
		result       string
	}{
		{"amd64", abi.C, []string{"RDI", "XMM0", "RSI", "XMM1"}, "XMM0"},
		{"amd64", abi.Go, []string{"RAX", "XMM0", "RBX", "XMM1"}, "XMM0"},
		{"arm64", abi.C, []string{"X0", "V0", "X1", "V1"}, "V0"},
		{"arm64", abi.Go, []string{"X0", "V0", "X1", "V1"}, "V0"},
		{"riscv64", abi.C, []string{"X10", "F10", "X11", "F11"}, "F10"},
		{"riscv64", abi.Go, []string{"X10", "F10", "X11", "F11"}, "F10"},
		{"ppc64le", abi.C, []string{"R3", "F1", "R5", "F2"}, "F1"},
		{"ppc64le", abi.Go, []string{"R3", "F1", "R4", "F2"}, "F1"},
		{"loong64", abi.C, []string{"R4", "F0", "R5", "F1"}, "F0"},
		{"loong64", abi.Go, []string{"R4", "F0", "R5", "F1"}, "F0"},
	} {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: test.architecture, Kind: abi.FunctionCall, ABI: test.flavor, Signature: sig})
		if err != nil {
			t.Fatalf("%s/%d: %v", test.architecture, test.flavor, err)
		}
		if !slices.Equal(effect.ArgumentRegisters, test.arguments) || !slices.Equal(effect.ResultRegisters, []string{test.result}) || !effect.Signature.Equal(sig) ||
			abi.SingleRegister(effect.ArgumentLocations[1]) != test.arguments[1] || abi.SingleRegister(effect.ResultLocations[0]) != test.result {
			t.Errorf("%s/%d: arguments %v results %v, want %v %s", test.architecture, test.flavor, effect.ArgumentRegisters, effect.ResultRegisters, test.arguments, test.result)
		}
		entry, err := abi.ClassifyEntry(test.architecture, test.flavor, sig)
		if err != nil {
			t.Fatalf("%s/%d entry: %v", test.architecture, test.flavor, err)
		}
		if !slices.EqualFunc(entry.Arguments, effect.ArgumentLocations, func(a, b abi.ValueLocation) bool { return abi.SingleRegister(a) == abi.SingleRegister(b) }) ||
			abi.SingleRegister(entry.Results[0]) != test.result {
			t.Errorf("%s/%d: entry %+v disagrees with the call", test.architecture, test.flavor, entry)
		}
	}
	sig386 := abi.Signature{Params: []abi.Word{{Bits: 32}, {Kind: abi.WordFloat, Bits: 32}, {Bits: 32}, {Kind: abi.WordFloat, Bits: 64}}, Results: sig.Results}
	c386, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", Kind: abi.FunctionCall, ABI: abi.C, Signature: sig386})
	if err != nil || abi.SingleRegister(c386.ResultLocations[0]) != "ST0" || c386.ResultRegisters[0] != "ST0" || len(c386.ArgumentLocations[3].Words) != 2 || c386.ArgumentLocations[3].Words[0].Storage != abi.Stack {
		t.Errorf("386 C: %+v, %v", c386, err)
	}
	go386, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", Kind: abi.FunctionCall, ABI: abi.Go, Signature: sig386})
	if err != nil || go386.ResultLocations[0].Words[0].Storage != abi.Stack || go386.ResultRegisters[0] != "" {
		t.Errorf("386 Go: %+v, %v", go386, err)
	}
}

func TestPreflightSignatureValidation(t *testing.T) {
	nine := abi.Signature{Params: make([]abi.Word, 9), Results: unsignedWords(1, 64)}
	for i := range nine.Params {
		nine.Params[i] = abi.Word{Kind: abi.WordFloat, Bits: 64}
	}
	pointer := abi.Word{Kind: abi.WordPointer, Bits: 64}
	for name, test := range map[string]struct {
		spec abi.CallSpec
		err  error
	}{
		"nine floats":       {abi.CallSpec{Architecture: "loong64", ABI: abi.Go, Signature: nine}, abi.ErrBackendLimit},
		"system call float": {abi.CallSpec{Architecture: "amd64", Kind: abi.SystemCall, Signature: abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}}, abi.ErrInvalidSpec},
		"zero width":        {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Params: []abi.Word{{}}}}, abi.ErrInvalidSpec},
		"128-bit word":      {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Params: []abi.Word{{Bits: 128}}}}, abi.ErrInvalidSpec},
		"narrow float":      {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Results: []abi.Word{{Kind: abi.WordFloat, Bits: 16}}}}, abi.ErrInvalidSpec},
		"narrow pointer":    {abi.CallSpec{Architecture: "arm64", ABI: abi.Go, Signature: abi.Signature{Params: []abi.Word{{Kind: abi.WordPointer, Bits: 32}}}}, abi.ErrInvalidSpec},
		"wide 386 pointer":  {abi.CallSpec{Architecture: "386", ABI: abi.Go, Signature: abi.Signature{Params: []abi.Word{pointer}}}, abi.ErrInvalidSpec},
		"C pointer":         {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Params: []abi.Word{pointer}}}, abi.ErrInvalidSpec},
		"C pointer result":  {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Results: []abi.Word{pointer}}}, abi.ErrInvalidSpec},
		"unknown kind":      {abi.CallSpec{Architecture: "arm64", Signature: abi.Signature{Params: []abi.Word{{Kind: 9, Bits: 64}}}}, abi.ErrInvalidSpec},
		"Go eight integers": {abi.CallSpec{Architecture: "amd64", ABI: abi.Go, Signature: abi.Signature{Results: unsignedWords(8, 64)}}, abi.ErrBackendLimit},
		"Go nine floats":    {abi.CallSpec{Architecture: "arm64", ABI: abi.Go, Signature: abi.Signature{Results: nine.Params}}, abi.ErrBackendLimit},
		"386 Go ten words":  {abi.CallSpec{Architecture: "386", ABI: abi.Go, Signature: abi.Signature{Results: unsignedWords(10, 32)}}, abi.ErrBackendLimit},
		"Go system call":    {abi.CallSpec{Architecture: "amd64", Kind: abi.SystemCall, ABI: abi.Go, Signature: abi.Signature{Results: unsignedWords(2, 64)}}, abi.ErrInvalidSpec},
		"386 pair":          {abi.CallSpec{Architecture: "386", Signature: abi.Signature{Results: unsignedWords(2, 64)}}, abi.ErrInvalidSpec},
		"narrow pair":       {abi.CallSpec{Architecture: "amd64", Signature: abi.Signature{Results: unsignedWords(2, 32)}}, abi.ErrInvalidSpec},
		"three results":     {abi.CallSpec{Architecture: "amd64", Signature: abi.Signature{Results: unsignedWords(3, 64)}}, abi.ErrInvalidSpec},
		"system call pair":  {abi.CallSpec{Architecture: "amd64", Kind: abi.SystemCall, Signature: abi.Signature{Results: unsignedWords(2, 64)}}, abi.ErrInvalidSpec},
	} {
		if _, err := abi.PreflightCall(test.spec); !errors.Is(err, test.err) {
			t.Errorf("%s: %v, want %v", name, err, test.err)
		}
	}
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "arm64", ABI: abi.Go, Signature: abi.Signature{Params: []abi.Word{pointer, {Kind: abi.WordSigned, Bits: 8}}, Results: []abi.Word{pointer}}})
	if err != nil || !slices.Equal(effect.ArgumentRegisters, []string{"X0", "X1"}) || !slices.Equal(effect.ResultRegisters, []string{"X0"}) {
		t.Fatalf("Go pointer words: %+v, %v", effect, err)
	}
	for _, test := range []struct{ architecture, low, high string }{
		{"amd64", "RAX", "RDX"}, {"arm64", "X0", "X1"}, {"riscv64", "X10", "X11"}, {"loong64", "R4", "R5"}, {"ppc64le", "R3", "R4"},
	} {
		sig := abi.Signature{Params: unsignedWords(1, 64), Results: unsignedWords(2, 64)}
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: test.architecture, Signature: sig})
		if err != nil || !slices.Equal(effect.ResultRegisters, []string{test.low, test.high}) {
			t.Errorf("%s pair: %v, %v", test.architecture, effect.ResultRegisters, err)
		}
		entry, err := abi.ClassifyEntry(test.architecture, abi.C, sig)
		if err != nil || len(entry.Results) != 2 || abi.SingleRegister(entry.Results[0]) != test.low || abi.SingleRegister(entry.Results[1]) != test.high {
			t.Errorf("%s entry pair: %+v, %v", test.architecture, entry, err)
		}
	}
	// Results are optional: an effect without them names no result.
	effect, err = abi.PreflightCall(abi.CallSpec{Architecture: "amd64", Signature: abi.Signature{Params: unsignedWords(2, 64)}})
	if err != nil || effect.ResultRegisters != nil || effect.ResultLocations != nil {
		t.Fatalf("no results: %+v, %v", effect, err)
	}
}

func TestClassifyEntryValidation(t *testing.T) {
	pointer := abi.Word{Kind: abi.WordPointer, Bits: 64}
	layout, err := abi.ClassifyEntry("amd64", abi.C, abi.Signature{Params: []abi.Word{pointer, {Kind: abi.WordSigned, Bits: 16}}, Results: unsignedWords(1, 32)})
	if err != nil || abi.SingleRegister(layout.Arguments[0]) != "RDI" || abi.SingleRegister(layout.Arguments[1]) != "RSI" || abi.SingleRegister(layout.Results[0]) != "RAX" {
		t.Fatalf("C entry with a pointer parameter: %+v, %v", layout, err)
	}
	for name, test := range map[string]struct {
		architecture string
		flavor       abi.Flavor
		sig          abi.Signature
		err          error
	}{
		"seventh amd64": {"amd64", abi.Go, abi.Signature{Params: unsignedWords(7, 64)}, abi.ErrBackendLimit},
		"ninth arm64":   {"arm64", abi.Go, abi.Signature{Params: unsignedWords(9, 64)}, abi.ErrBackendLimit},
		"ninth 386":     {"386", abi.C, abi.Signature{Params: unsignedWords(9, 32)}, abi.ErrBackendLimit},
		"C pointer":     {"arm64", abi.C, abi.Signature{Results: []abi.Word{pointer}}, abi.ErrInvalidSpec},
		"bad width":     {"riscv64", abi.C, abi.Signature{Params: []abi.Word{{Bits: 12}}}, abi.ErrInvalidSpec},
		"bad flavor":    {"arm64", abi.Flavor(7), abi.Signature{}, abi.ErrUnsupportedABI},
		"unknown":       {"mips", abi.C, abi.Signature{}, abi.ErrUnsupported},
	} {
		if _, err := abi.ClassifyEntry(test.architecture, test.flavor, test.sig); !errors.Is(err, test.err) {
			t.Errorf("%s: %v, want %v", name, err, test.err)
		}
	}
}

func Test386MixedWidthLayouts(t *testing.T) {
	widths := []uint8{32, 64, 16, 8, 64}
	sig := abi.Signature{Results: unsignedWords(1, 64)}
	for _, bits := range widths {
		sig.Params = append(sig.Params, abi.Word{Bits: bits})
	}
	for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
		entry, err := abi.ClassifyEntry("386", flavor, sig)
		if err != nil {
			t.Fatal(err)
		}
		call, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", ABI: flavor, Signature: sig})
		if err != nil {
			t.Fatal(err)
		}
		// cdecl gives each word its own stack words; Go ABI0 packs the
		// 16- and 8-bit words into one.
		offsets := [][]int{{0}, {4, 8}, {12}, {16}, {20, 24}}
		result := 28
		if flavor == abi.Go {
			offsets = [][]int{{0}, {4, 8}, {12}, {14}, {16, 20}}
			result = 24
		}
		for i, want := range offsets {
			if len(entry.Arguments[i].Words) != len(want) || len(call.ArgumentLocations[i].Words) != len(want) {
				t.Fatalf("argument %d: entry=%+v call=%+v", i, entry, call)
			}
			for w, offset := range want {
				if entry.Arguments[i].Words[w].StackOffset != 4+offset || call.ArgumentLocations[i].Words[w].StackOffset != offset {
					t.Fatalf("ABI %d argument %d word %d: entry=%+v call=%+v", flavor, i, w, entry, call)
				}
			}
		}
		if flavor == abi.Go && (entry.Results[0].Words[0].StackOffset != 4+result || call.ResultLocations[0].Words[0].StackOffset != result) {
			t.Fatalf("Go result: entry=%+v call=%+v", entry.Results, call.ResultLocations)
		}
	}
}

func Test386NativeWordsUseNativeSlots(t *testing.T) {
	for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
		for _, count := range []int{0, 1, 3, 8} {
			effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", ABI: flavor, Signature: abi.Signature{Params: unsignedWords(count, 32), Results: unsignedWords(1, 32)}})
			if err != nil {
				t.Fatal(err)
			}
			if len(effect.ArgumentLocations) != count {
				t.Fatalf("count%d: %+v", count, effect)
			}
			for i, location := range effect.ArgumentLocations {
				if len(location.Words) != 1 || location.Words[0].Storage != abi.Stack || location.Words[0].StackOffset != 4*i {
					t.Fatalf("ABI%d argument%d: %+v", flavor, i, location)
				}
			}
			if flavor == abi.Go && (effect.ResultLocations[0].Words[0].StackOffset != 4*count || effect.ResultLocations[0].Words[1].StackOffset != 4*count+4) {
				t.Fatalf("Go result count%d: %+v", count, effect.ResultLocations)
			}
		}
	}
}

func Test386CallClobbersAllXMMRegisters(t *testing.T) {
	want := []string{"XMM0", "XMM1", "XMM2", "XMM3", "XMM4", "XMM5", "XMM6", "XMM7"}
	for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", ABI: flavor})
		if err != nil || !slices.Equal(effect.ClobberedFPRegisters, want) {
			t.Fatalf("ABI%d clobbers=%v error=%v", flavor, effect.ClobberedFPRegisters, err)
		}
	}
}

// TestGoMultipleResults checks Go's register assignment of several results
// on every target: integer and pointer words restart at the first integer
// argument register, float words at the first FP one, each class in order
// (the probe's (struct{A int64; B float64; C int32}, float32, int64)), and
// 386's ABI0 offsets, packed after the arguments.
func TestGoMultipleResults(t *testing.T) {
	sig := abi.Signature{
		Params: []abi.Word{{Bits: 8}, {Bits: 8}, {Bits: 64}},
		Results: []abi.Word{{Kind: abi.WordSigned, Bits: 64}, {Kind: abi.WordFloat, Bits: 64}, {Kind: abi.WordSigned, Bits: 32},
			{Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordPointer, Bits: 64}},
	}
	for _, test := range []struct {
		architecture string
		results      []string
	}{
		{"amd64", []string{"RAX", "XMM0", "RBX", "XMM1", "RCX"}},
		{"arm64", []string{"X0", "V0", "X1", "V1", "X2"}},
		{"riscv64", []string{"X10", "F10", "X11", "F11", "X12"}},
		{"loong64", []string{"R4", "F0", "R5", "F1", "R6"}},
		{"ppc64le", []string{"R3", "F1", "R4", "F2", "R5"}},
	} {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: test.architecture, Kind: abi.FunctionCall, ABI: abi.Go, Signature: sig})
		if err != nil || !slices.Equal(effect.ResultRegisters, test.results) {
			t.Errorf("%s call: %v, %v", test.architecture, effect.ResultRegisters, err)
		}
		entry, err := abi.ClassifyEntry(test.architecture, abi.Go, sig)
		if err != nil || len(entry.Results) != len(test.results) {
			t.Fatalf("%s entry: %+v, %v", test.architecture, entry, err)
		}
		for i, name := range test.results {
			if abi.SingleRegister(entry.Results[i]) != name {
				t.Errorf("%s entry result %d = %+v, want %s", test.architecture, i, entry.Results[i], name)
			}
		}
	}
	// 386: H(a, b uint8, c int64) packs a and b; the results start at the
	// next 4-byte boundary after c, each at its natural alignment.
	sig386 := sig
	sig386.Results = []abi.Word{{Bits: 8}, {Bits: 8}, {Bits: 64}, {Kind: abi.WordPointer, Bits: 32}, {Bits: 16}}
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: "386", ABI: abi.Go, Signature: sig386})
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := [][]int{{0}, {1}, {4, 8}}
	wantResults := [][]int{{12}, {13}, {16, 20}, {24}, {28}}
	for i, want := range wantArgs {
		for w, offset := range want {
			if got := effect.ArgumentLocations[i].Words[w].StackOffset; got != offset {
				t.Errorf("386 argument %d word %d at %d, want %d", i, w, got, offset)
			}
		}
	}
	for i, want := range wantResults {
		if len(effect.ResultLocations[i].Words) != len(want) {
			t.Fatalf("386 result %d: %+v", i, effect.ResultLocations[i])
		}
		for w, offset := range want {
			if got := effect.ResultLocations[i].Words[w]; got.Storage != abi.Stack || got.StackOffset != offset {
				t.Errorf("386 result %d word %d at %+v, want %d", i, w, got, offset)
			}
		}
	}
	entry, err := abi.ClassifyEntry("386", abi.Go, sig386)
	if err != nil || entry.Arguments[1].Words[0].StackOffset != 5 || entry.Results[1].Words[0].StackOffset != 17 {
		t.Fatalf("386 entry: %+v, %v", entry, err)
	}
	// The limits: seven amd64 integer results, eight float results.
	if _, err := abi.ClassifyEntry("amd64", abi.Go, abi.Signature{Results: unsignedWords(7, 64)}); err != nil {
		t.Fatalf("seven amd64 results: %v", err)
	}
	if _, err := abi.ClassifyEntry("amd64", abi.Go, abi.Signature{Results: unsignedWords(8, 64)}); !errors.Is(err, abi.ErrBackendLimit) {
		t.Fatalf("eight amd64 results: %v", err)
	}
	if _, err := abi.ClassifyEntry("arm64", abi.C, abi.Signature{Results: unsignedWords(3, 64)}); !errors.Is(err, abi.ErrInvalidSpec) {
		t.Fatalf("three C results: %v", err)
	}
}
