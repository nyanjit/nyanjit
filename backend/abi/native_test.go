package abi_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// TestNativeWidthWords checks that the Architecture-taking functions read a
// NativeWidth word as the architecture's pointer width: the same locations
// as the fixed words, with the listed Signature kept in the effect.
func TestNativeWidthWords(t *testing.T) {
	native := func(kind abi.WordKind) abi.Word { return abi.Word{Kind: kind, Bits: abi.NativeWidth} }
	for _, arch := range []string{"386", "amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		bits := uint8(64)
		if arch == "386" {
			bits = 32
		}
		fixed := func(kind abi.WordKind) abi.Word { return abi.Word{Kind: kind, Bits: bits} }
		for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
			pointer := abi.WordUnsigned
			if flavor == abi.Go {
				pointer = abi.WordPointer
			}
			listed := abi.Signature{Params: []abi.Word{native(abi.WordUnsigned), {Bits: 64}, native(abi.WordSigned), native(pointer)}, Results: []abi.Word{native(abi.WordUnsigned)}}
			want := abi.Signature{Params: []abi.Word{fixed(abi.WordUnsigned), {Bits: 64}, fixed(abi.WordSigned), fixed(pointer)}, Results: []abi.Word{fixed(abi.WordUnsigned)}}
			got, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: flavor, Signature: listed})
			if err != nil {
				t.Fatalf("%s %v: %v", arch, flavor, err)
			}
			expected, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: flavor, Signature: want})
			if err != nil {
				t.Fatalf("%s %v: %v", arch, flavor, err)
			}
			if !got.Signature.Equal(listed) {
				t.Errorf("%s %v: effect Signature %+v, want the listed %+v", arch, flavor, got.Signature, listed)
			}
			got.Signature = expected.Signature
			if !reflect.DeepEqual(got, expected) {
				t.Errorf("%s %v: native effect\n%+v\nwant\n%+v", arch, flavor, got, expected)
			}
			layout, err := abi.ClassifyEntry(arch, flavor, listed)
			if err != nil {
				t.Fatalf("%s %v: ClassifyEntry: %v", arch, flavor, err)
			}
			wantLayout, err := abi.ClassifyEntry(arch, flavor, want)
			if err != nil {
				t.Fatalf("%s %v: ClassifyEntry: %v", arch, flavor, err)
			}
			if !reflect.DeepEqual(layout, wantLayout) {
				t.Errorf("%s %v: native entry %+v, want %+v", arch, flavor, layout, wantLayout)
			}
			float := abi.Signature{Params: []abi.Word{native(abi.WordFloat)}}
			if _, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: flavor, Signature: float}); !errors.Is(err, abi.ErrInvalidSpec) {
				t.Errorf("%s %v: a native float word returned %v", arch, flavor, err)
			}
			if _, err := abi.ClassifyEntry(arch, flavor, float); !errors.Is(err, abi.ErrInvalidSpec) {
				t.Errorf("%s %v: a native float entry word returned %v", arch, flavor, err)
			}
		}
		syscall := abi.Signature{Params: []abi.Word{native(abi.WordUnsigned)}, Results: []abi.Word{native(abi.WordSigned)}}
		if _, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.SystemCall, ABI: abi.C, Signature: syscall}); err != nil {
			t.Errorf("%s: native system call words: %v", arch, err)
		}
	}
}

// TestNativeValueType checks the native scalar shape: valid, without a
// fixed width, and only as a scalar.
func TestNativeValueType(t *testing.T) {
	n := abi.ValueType{Kind: abi.ScalarKind, Lanes: 1, LaneBits: abi.NativeWidth}
	if !n.Valid() || n.Bits() != 0 {
		t.Errorf("native scalar: Valid %v, Bits %d", n.Valid(), n.Bits())
	}
	for _, typ := range []abi.ValueType{{Kind: abi.VectorKind, Lanes: 2, LaneBits: abi.NativeWidth}, {Kind: abi.ScalarKind, Lanes: 2, LaneBits: abi.NativeWidth}} {
		if typ.Valid() {
			t.Errorf("%+v is valid", typ)
		}
	}
}
